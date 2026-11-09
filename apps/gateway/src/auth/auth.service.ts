import {
  HttpException,
  HttpStatus,
  Inject,
  Injectable,
  Logger,
  Optional,
} from '@nestjs/common';
import { status } from '@grpc/grpc-js';
import { randomUUID } from 'node:crypto';
import {
  AUTH_FORWARD_DEADLINE_MS,
  BackendError,
  CORE_AUTH_BACKEND,
  SIGNAL_AUTH_BACKEND,
  type BackendCallContext,
  type CoreAuthBackend,
  type CoreToken,
  type ProviderWrappedKeysBlobs,
  type SignalAuthBackend,
  type StoreWrappedKeysBlobs,
  type WrappedKeysBlobs,
} from './backends';
import type { CallerContext } from '../tenant-journey/jwt-hook';
import type { Request } from 'express';
import {
  extractBearerToken,
  readCallerSubject,
} from '../tenant-journey/jwt-hook';
import { toAuthEnvelope } from './dto';

/**
 * Thin auth proxy (TKT-070 Phase 3).
 *
 * Proxy-only: no minting, no PAKE, no JWT state. Every leg is a single
 * backend call with no retry (a failed login must surface, never be
 * replayed by the proxy — replaying PAKE material risks consuming Signal's
 * one-shot attempts and masking Core's reuse/revocation signals). No
 * caching: responses are forwarded and dropped. Logs carry request_id,
 * route, outcome, latency, and the backend code name only — never subs,
 * proofs, assertions, or JWTs.
 */

/** Caller-scoped forward context (request id + optional bearer + deadline). */
export interface AuthForwardContext {
  requestId: string;
  caller: CallerContext;
  deadlineMs: number;
  enrollAudience?: string;
}

export function authContext(
  requestId: string,
  caller: CallerContext,
  enrollAudience?: string,
): AuthForwardContext {
  return {
    requestId,
    caller,
    deadlineMs: AUTH_FORWARD_DEADLINE_MS,
    enrollAudience,
  };
}

function backendContext(ctx: AuthForwardContext): BackendCallContext {
  return {
    requestId: ctx.requestId,
    bearerToken: ctx.caller.bearerToken,
    deadlineMs: ctx.deadlineMs,
    enrollAudience: ctx.enrollAudience,
  };
}

@Injectable()
export class AuthProxyService {
  private readonly logger = new Logger(AuthProxyService.name);

  constructor(
    @Optional()
    @Inject(SIGNAL_AUTH_BACKEND)
    private readonly signal: SignalAuthBackend | null = null,
    @Optional()
    @Inject(CORE_AUTH_BACKEND)
    private readonly core: CoreAuthBackend | null = null,
  ) {
    if (!signal || !core) {
      this.logger.warn(
        'Auth backends not fully wired (Signal/Core): ' +
          'forwards fail with 503 upstream_unavailable until the ' +
          'OpaqueAuth/AuthService gRPC adapters are registered.',
      );
    }
  }

  private unavailable(
    route: string,
    ctx: AuthForwardContext,
    detail: string,
  ): never {
    this.logger.warn(
      `${route} request_id=${ctx.requestId} outcome=unavailable`,
    );
    throw new HttpException(
      toAuthEnvelope('upstream_unavailable', detail, ctx.requestId),
      HttpStatus.SERVICE_UNAVAILABLE,
    );
  }

  /**
   * Translate a downstream `BackendError` to a generic upstream HTTP error.
   * The downstream code + machine detail ride along as `cause` (preserved
   * distinctly — e.g. Core reuse-vs-revoked stays distinguishable to
   * downstream observers) while the HTTP body is always generic (no oracle,
   * no envelope internals echoed).
   */
  private translate(
    route: string,
    ctx: AuthForwardContext,
    err: BackendError,
    latencyMs: number,
  ): never {
    const codeName = status[err.grpcCode] ?? String(err.grpcCode);
    this.logger.warn(
      `${route} request_id=${ctx.requestId} outcome=backend_error ` +
        `code=${codeName} latency_ms=${latencyMs}`,
    );
    const requestId = ctx.requestId;
    switch (err.grpcCode) {
      case status.UNAUTHENTICATED:
        throw new HttpException(
          toAuthEnvelope(
            'invalid_or_expired',
            'Authentication failed',
            requestId,
          ),
          HttpStatus.UNAUTHORIZED,
          { cause: err },
        );
      case status.INVALID_ARGUMENT:
        throw new HttpException(
          toAuthEnvelope('invalid_argument', 'Invalid auth request', requestId),
          HttpStatus.BAD_REQUEST,
          { cause: err },
        );
      case status.ALREADY_EXISTS:
        // Cross-identity email duplicate (TKT-331i user ruling): Core
        // answers ALREADY_EXISTS 'email is already taken' when a
        // second, different-credential identity presents an email
        // whose (tenant, blind tag) identity is established — a
        // named 409 conflict, never the generic denial or 502.
        throw new HttpException(
          toAuthEnvelope('email_taken', 'Email is already taken', requestId),
          HttpStatus.CONFLICT,
          { cause: err },
        );
      case status.UNAVAILABLE:
      case status.DEADLINE_EXCEEDED:
        throw new HttpException(
          toAuthEnvelope(
            'upstream_unavailable',
            'Auth backend unreachable',
            requestId,
          ),
          HttpStatus.SERVICE_UNAVAILABLE,
          { cause: err },
        );
      default:
        throw new HttpException(
          toAuthEnvelope('upstream_error', 'Auth backend error', requestId),
          HttpStatus.BAD_GATEWAY,
          { cause: err },
        );
    }
  }

  /** Login step 1: `sub` + credential request → Signal `StartLogin` (once). */
  async loginStart(
    input: { sub: string; credentialRequest: Buffer },
    ctx: AuthForwardContext,
  ): Promise<{ attemptId: Buffer; credentialResponse: Buffer }> {
    const started = Date.now();
    this.logger.log(`login.start request_id=${ctx.requestId}`);
    if (!this.signal) {
      this.unavailable(
        'login.start',
        ctx,
        'Signal OpaqueAuth backend unreachable (StartLogin): gRPC client not wired',
      );
    }
    try {
      const out = await (this.signal as SignalAuthBackend).startLogin(
        input,
        backendContext(ctx),
      );
      this.logger.log(
        `login.start request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('login.start', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * Login step 2: `attempt_id` + finalization → Signal `FinishLogin` (once)
   * → assertion → Core `ExchangeAssertion` (once) → Core JWT. No retry on
   * either leg: a FinishLogin failure consumes Signal's one-shot attempt,
   * so replaying it would turn a deterministic denial into a misleading
   * second error.
   */
  async loginFinish(
    input: { attemptId: Buffer; credentialFinalization: Buffer },
    ctx: AuthForwardContext,
  ): Promise<CoreToken> {
    const started = Date.now();
    this.logger.log(`login.finish request_id=${ctx.requestId}`);
    if (!this.signal || !this.core) {
      this.unavailable(
        'login.finish',
        ctx,
        'Auth backends unreachable (FinishLogin/ExchangeAssertion): gRPC clients not wired',
      );
    }
    try {
      const { assertion } = await (
        this.signal as SignalAuthBackend
      ).finishLogin(input, backendContext(ctx));
      const token = await (this.core as CoreAuthBackend).exchangeAssertion(
        { assertion },
        backendContext(ctx),
      );
      this.logger.log(
        `login.finish request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return token;
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('login.finish', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * Validate: assertion bytes → Core `ExchangeAssertion` (once) → Core JWT
   * unchanged. The Gateway validates nothing independently.
   */
  async validate(
    input: { assertion: Buffer },
    ctx: AuthForwardContext,
  ): Promise<CoreToken> {
    const started = Date.now();
    this.logger.log(`validate request_id=${ctx.requestId}`);
    if (!this.core) {
      this.unavailable(
        'validate',
        ctx,
        'Core Auth backend unreachable (ExchangeAssertion): gRPC client not wired',
      );
    }
    try {
      const token = await (this.core as CoreAuthBackend).exchangeAssertion(
        input,
        backendContext(ctx),
      );
      this.logger.log(
        `validate request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return token;
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('validate', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * Refresh: presented Core JWT bytes → Core `ExchangeAssertion` (once) →
   * new Core JWT unchanged. Rotation and reuse detection are Core-owned;
   * the Gateway forwards once and maps the result generically upstream.
   */
  async refresh(
    input: { token: Buffer },
    ctx: AuthForwardContext,
  ): Promise<CoreToken> {
    const started = Date.now();
    this.logger.log(`refresh request_id=${ctx.requestId}`);
    if (!this.core) {
      this.unavailable(
        'refresh',
        ctx,
        'Core Auth backend unreachable (ExchangeAssertion): gRPC client not wired',
      );
    }
    try {
      const token = await (this.core as CoreAuthBackend).exchangeAssertion(
        { assertion: input.token },
        backendContext(ctx),
      );
      this.logger.log(
        `refresh request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return token;
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('refresh', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * GetPublicInfo: fetch the server's long-term public key bytes (salt-equivalent).
   * Cacheable-safe: no secrets in the response; clients MAY cache locally.
   * Stateless: the Gateway holds no state between calls.
   */
  async getPublicInfo(
    ctx: AuthForwardContext,
  ): Promise<{ publicInfo: string }> {
    const started = Date.now();
    this.logger.log(`get_public_info request_id=${ctx.requestId}`);
    if (!this.signal) {
      this.unavailable(
        'get_public_info',
        ctx,
        'Signal Auth backend unreachable (GetPublicInfo): gRPC client not wired',
      );
    }
    try {
      const out = await (this.signal as SignalAuthBackend).getPublicInfo(
        {},
        backendContext(ctx),
      );
      this.logger.log(
        `get_public_info request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return { publicInfo: out.publicInfo.toString('base64') };
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('get_public_info', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /** Enroll step 1: `sub` + registration request → Signal `StartRegistration` (salt-serve). */
  async enrollStart(
    input: { sub: string; registrationRequest: Buffer },
    ctx: AuthForwardContext,
  ): Promise<{ registrationResponse: Buffer }> {
    const started = Date.now();
    this.logger.log(`enroll.start request_id=${ctx.requestId}`);
    if (!this.signal) {
      this.unavailable(
        'enroll.start',
        ctx,
        'Signal OpaqueAuth backend unreachable (StartRegistration): gRPC client not wired',
      );
    }
    try {
      const out = await (this.signal as SignalAuthBackend).startRegistration(
        input,
        backendContext(ctx),
      );
      this.logger.log(
        `enroll.start request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('enroll.start', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /** Enroll step 2: `sub` + registration upload → Signal `FinishRegistration` (store record). */
  async enrollFinish(
    input: { sub: string; registrationUpload: Buffer },
    ctx: AuthForwardContext,
  ): Promise<{
    sub: string;
    tenantId: string;
    credential: Buffer;
    expiresIn: number;
  }> {
    const started = Date.now();
    this.logger.log(`enroll.finish request_id=${ctx.requestId}`);
    if (!this.signal) {
      this.unavailable(
        'enroll.finish',
        ctx,
        'Signal OpaqueAuth backend unreachable (FinishRegistration): gRPC client not wired',
      );
    }
    if (!this.core) {
      this.unavailable(
        'enroll.finish',
        ctx,
        'Core Auth backend unreachable (MintBootstrapCredential): gRPC client not wired',
      );
    }
    try {
      await (this.signal as SignalAuthBackend).finishRegistration(
        input,
        backendContext(ctx),
      );
      // Server-assigned registration subject: Core's mint is shape-only
      // but demands a UUID sub, and the enroll sub is an opaque login
      // identifier (email-shaped today — never a UUID), so the Gateway
      // assigns a fresh one. Confinement comes from the credential's own
      // shape (purpose + dedicated aud + short TTL + jti) plus the
      // single-use tenant binding at first create — not from sub
      // provenance (TKT-080 D3). The credential is UNBOUND here (no
      // tenant exists at registration); `tenantId` stays empty until the
      // wizard's tenant step binds it (TKT-125k Risk ruling).
      const credential = await (
        this.core as CoreAuthBackend
      ).mintBootstrapCredential({ userId: randomUUID() }, backendContext(ctx));
      this.logger.log(
        `enroll.finish request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return {
        sub: input.sub,
        tenantId: '',
        credential: credential.token,
        expiresIn: credential.expiresIn,
      };
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('enroll.finish', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /** Core RevokeToken: mark a presented JWT as revoked in the Core denylist.
   *  Idempotent — revoking an already-revoked token is a no-op (returns
   *  revoked:true). The Gateway holds no JWT state; revocation is Core-owned.
   *  Generic 503 while upstream unavailable; generic error envelope on failure.
   *  The `token` field is base64-encoded opaque JWT bytes (never logged or stored). */
  async revokeToken(
    body: { token: string },
    requestId: string,
    authorization?: string,
  ): Promise<{ revoked: boolean }> {
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const started = Date.now();
    if (!this.core) {
      this.unavailable(
        'revoke_token',
        ctx,
        'Core Auth backend unreachable (RevokeToken): gRPC client not wired',
      );
    }
    try {
      const out = await (this.core as CoreAuthBackend).revokeToken(
        { token: Buffer.from(body.token, 'base64') },
        backendContext(ctx),
      );
      this.logger.log(
        `revoke_token request_id=${requestId} outcome=ok ` +
          `revoked=${out.revoked} latency_ms=${Date.now() - started}`,
      );
      return { revoked: out.revoked };
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('revoke_token', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * TKT-125g: fetch the caller's wrapped-key blobs from Core
   * (`FetchWrappedKeys`, once) and return them verbatim. Thin-proxy
   * discipline: the Gateway holds no key material, never
   * unwraps/derives/interprets the bytes (ADR-001 non-unwrap rule), and
   * logs carry request_id/route/outcome/latency only — never blob bytes.
   * Core UNAUTHENTICATED (missing/invalid JWT) surfaces as the generic 401
   * `invalid_or_expired`; Core down surfaces as generic 503.
   *
   * TKT-125o AC3 (ruled shape): the outbound request carries `user_id`
   * populated from the AUTHENTICATED identity — the presented Core JWT's
   * `sub`, transcribed server-side (never a client-carried literal, never
   * derived client-side) — and NO `provider_id` field at all. The provider
   * row is resolved server-side by Core on the provider leg only; a
   * consumer-shaped caller structurally cannot name one (no party row, no
   * users→providers join, no provider claim), so the gateway never
   * fabricates the field. Party determination stays Core's, read from the
   * forwarded `roles[]` claim. A credential that carries no readable `sub`
   * reads as the generic 401 (no oracle about which credential shape it
   * was) — never a fabricated or empty id on the wire.
   */
  async fetchWrappedKeys(ctx: AuthForwardContext): Promise<WrappedKeysBlobs> {
    const started = Date.now();
    this.logger.log(`wrapped_keys.fetch request_id=${ctx.requestId}`);
    if (!this.core) {
      this.unavailable(
        'wrapped_keys.fetch',
        ctx,
        'Core Auth backend unreachable (FetchWrappedKeys): gRPC client not wired',
      );
    }
    const userId = readCallerSubject(ctx.caller.bearerToken);
    if (!userId) {
      // No readable identity on the presented credential: the generic
      // denial, identical to a missing/invalid bearer (Core's own
      // UNAUTHENTICATED surface) — never an invented id, never a 400.
      throw new HttpException(
        toAuthEnvelope(
          'invalid_or_expired',
          'Authentication failed',
          ctx.requestId,
        ),
        HttpStatus.UNAUTHORIZED,
      );
    }
    try {
      const out = await (this.core as CoreAuthBackend).fetchWrappedKeys(
        { userId },
        backendContext(ctx),
      );
      this.logger.log(
        `wrapped_keys.fetch request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      if (err instanceof BackendError) {
        // TKT-254 (leg-scoped): a Core NOT_FOUND on the fetch leg — every
        // one of the six fetchWrappedKeysMiss sites — is a shaped miss, not
        // an upstream error. One generic 404 envelope for all six (C1); the
        // log line matches translate()'s byte-for-byte (C3); translate()
        // itself is untouched (C2) so every other leg keeps its mapping.
        if (err.grpcCode === status.NOT_FOUND) {
          const codeName = status[err.grpcCode] ?? String(err.grpcCode);
          this.logger.warn(
            `wrapped_keys.fetch request_id=${ctx.requestId} ` +
              `outcome=backend_error code=${codeName} ` +
              `latency_ms=${Date.now() - started}`,
          );
          throw new HttpException(
            toAuthEnvelope(
              'keys_not_found',
              'Wrapped keys not found',
              ctx.requestId,
            ),
            HttpStatus.NOT_FOUND,
            { cause: err },
          );
        }
        this.translate('wrapped_keys.fetch', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * TKT-125k: store the caller's five sealed positions via Core
   * (`StoreWrappedKeys`, once) and return the idempotent ack verbatim.
   * Thin-proxy discipline: the row id plus blobs ride the request (no
   * tenancy — Core resolves it from the bootstrap bearer metadata), the
   * Gateway holds no key material, never unwraps/derives/interprets the
   * bytes (ADR-001 non-unwrap rule), and logs carry request_id/route/
   * outcome/latency only — never blob bytes. Core UNAUTHENTICATED
   * (missing/invalid/unbound credential) surfaces as the generic 401
   * `invalid_or_expired`; Core down surfaces as generic 503.
   */
  async storeWrappedKeys(
    input: { userId: string; blobs: StoreWrappedKeysBlobs },
    ctx: AuthForwardContext,
  ): Promise<{ stored: boolean }> {
    const started = Date.now();
    this.logger.log(`wrapped_keys.store request_id=${ctx.requestId}`);
    if (!this.core) {
      this.unavailable(
        'wrapped_keys.store',
        ctx,
        'Core Auth backend unreachable (StoreWrappedKeys): gRPC client not wired',
      );
    }
    try {
      const out = await (this.core as CoreAuthBackend).storeWrappedKeys(
        input,
        backendContext(ctx),
      );
      this.logger.log(
        `wrapped_keys.store request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('wrapped_keys.store', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * TKT-051o: store the provider long-term keypair wrap via Core
   * (`StoreProviderWrappedKeys`, once) and return the stored
   * lengths verbatim. Thin-proxy discipline: the four blobs ride
   * the request (no provider id — Core resolves the row from the
   * bearer's claim), the Gateway holds no key material, never
   * unwraps/derives/interprets the bytes (ADR-001 non-unwrap
   * rule), and logs carry request_id/route/outcome/latency only —
   * never blob bytes. Core UNAUTHENTICATED surfaces as the generic
   * 401 `invalid_or_expired`; Core down surfaces as generic 503.
   */
  async storeProviderWrappedKeys(
    input: { blobs: ProviderWrappedKeysBlobs },
    ctx: AuthForwardContext,
  ): Promise<{
    pubkeyLen: number;
    wrappedPrivkeyLen: number;
    wrappedPrivkeyNonceLen: number;
    kekSaltLen: number;
  }> {
    const started = Date.now();
    this.logger.log(`provider_wrapped_keys.store request_id=${ctx.requestId}`);
    if (!this.core) {
      this.unavailable(
        'provider_wrapped_keys.store',
        ctx,
        'Core Auth backend unreachable (StoreProviderWrappedKeys): gRPC client not wired',
      );
    }
    try {
      const out = await (this.core as CoreAuthBackend).storeProviderWrappedKeys(
        input,
        backendContext(ctx),
      );
      this.logger.log(
        `provider_wrapped_keys.store request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate(
          'provider_wrapped_keys.store',
          ctx,
          err,
          Date.now() - started,
        );
      }
      throw err;
    }
  }

  /**
   * TKT-125n: read the caller's own tenant users-row id via Core
   * (`ReadCallerIdentity`, once) and return it verbatim. Thin-proxy
   * discipline: identity rides the bearer metadata (Core resolves the
   * tenant from the bootstrap binding), the Gateway derives nothing,
   * and logs carry request_id/route/outcome/latency only — never the
   * credential and never the id. Core UNAUTHENTICATED
   * (missing/invalid/unbound credential, unlinked subject) surfaces as
   * the generic 401 `invalid_or_expired`; Core down surfaces as generic
   * 503.
   */
  async readCallerIdentity(
    ctx: AuthForwardContext,
  ): Promise<{ userId: string }> {
    const started = Date.now();
    this.logger.log(`identity.read request_id=${ctx.requestId}`);
    if (!this.core) {
      this.unavailable(
        'identity.read',
        ctx,
        'Core Auth backend unreachable (ReadCallerIdentity): gRPC client not wired',
      );
    }
    try {
      const out = await (this.core as CoreAuthBackend).readCallerIdentity(
        {},
        backendContext(ctx),
      );
      this.logger.log(
        `identity.read request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('identity.read', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * TKT-125v: read a provider's long-term pubkey from Core
   * (`FetchProviderPubkey`) and return the raw 32 bytes. Thin-proxy
   * discipline: identity rides the bearer metadata (Core resolves the
   * tenant from its binding); the provider id is forwarded verbatim;
   * the bytes are never unwrapped/derived/logged. Core UNAUTHENTICATED
   * surfaces as generic 401, NotFound as generic miss (404), UNAVAILABLE
   * as generic 503.
   */
  async fetchProviderPubkey(
    input: { providerId: string },
    ctx: AuthForwardContext,
  ): Promise<{ pubkey: Buffer }> {
    const started = Date.now();
    this.logger.log(`provider_pubkey.fetch request_id=${ctx.requestId}`);
    if (!this.core) {
      this.unavailable(
        'provider_pubkey.fetch',
        ctx,
        'Core Auth backend unreachable (FetchProviderPubkey): gRPC client not wired',
      );
    }
    try {
      const out = await (this.core as CoreAuthBackend).fetchProviderPubkey(
        { providerId: input.providerId },
        backendContext(ctx),
      );
      this.logger.log(
        `provider_pubkey.fetch request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      if (err instanceof BackendError) {
        if (err.grpcCode === status.NOT_FOUND) {
          const codeName = status[err.grpcCode] ?? String(err.grpcCode);
          this.logger.warn(
            `provider_pubkey.fetch request_id=${ctx.requestId} ` +
              `outcome=backend_error code=${codeName} ` +
              `latency_ms=${Date.now() - started}`,
          );
          throw new HttpException(
            toAuthEnvelope(
              'provider_not_found',
              'Provider pubkey not found',
              ctx.requestId,
            ),
            HttpStatus.NOT_FOUND,
            { cause: err },
          );
        }
        this.translate('provider_pubkey.fetch', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * TKT-207x: mint a join ticket via Core `IssueSessionTicket` (once) and
   * return `{ticket, expiresAt}` verbatim. Thin-proxy discipline: the
   * bearer rides as opaque gRPC metadata (never interpreted/logged), the
   * resolved tenant rides as `x-tenant-id` metadata via the backend method's
   * `tenantMetadataFor` merge (Core fails closed when it is absent), and
   * the Gateway verifies nothing locally and holds no join-ticket key.
   * Logs carry request_id/route/outcome/latency only — never the bearer
   * and never the ticket.
   */
  async issueSessionTicket(
    input: { roomId: string; peerId: string },
    ctx: AuthForwardContext,
    req?: Request,
  ): Promise<{ ticket: string; expiresAt: number }> {
    const started = Date.now();
    this.logger.log(`join_ticket.mint request_id=${ctx.requestId}`);
    if (!this.core) {
      this.unavailable(
        'join_ticket.mint',
        ctx,
        'Core Auth backend unreachable (IssueSessionTicket): gRPC client not wired',
      );
    }
    try {
      const out = await (this.core as CoreAuthBackend).issueSessionTicket(
        input,
        backendContext(ctx),
        req,
      );
      this.logger.log(
        `join_ticket.mint request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      if (err instanceof BackendError) {
        this.translate('join_ticket.mint', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }
}
