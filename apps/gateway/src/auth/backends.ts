import {
  Inject,
  Injectable,
  Logger,
  OnModuleDestroy,
  OnModuleInit,
} from '@nestjs/common';
import { Metadata, status } from '@grpc/grpc-js';
import { firstValueFrom, TimeoutError, timeout } from 'rxjs';
import type { ClientGrpc } from '@nestjs/microservices';
import type { Request } from 'express';
import { tenantMetadataFor } from '../tenant-context.middleware';
import {
  AUTH_SERVICE_NAME,
  type AuthServiceClient,
  type ExchangeAssertionResponse,
  type FetchWrappedKeysResponse,
  type RevokeTokenResponse,
  type StoreWrappedKeysRequest,
} from '../proto/csprng/auth/v1/auth';
import {
  OPAQUE_AUTH_SERVICE_NAME,
  type FinishLoginResponse,
  type GetPublicInfoResponse,
  type OpaqueAuthServiceClient,
  type StartLoginResponse,
  type StartRegistrationResponse,
} from '../proto/csprng/signal/v1/opaque';

/**
 * Auth backend seams (TKT-070 Phase 3, Gateway thin proxy).
 *
 * Mirrors the TKT-049 `TENANT_JOURNEY_BACKEND` pattern: one injectable seam
 * per backend runtime, NestJS adapters built on the generated Observable
 * stubs (`ClientGrpc` service lookup, `firstValueFrom` bridges, per-call
 * `Metadata`, client-side deadline, code-preserving error mapping). No
 * silent mocks — unreachable backends surface as UNAVAILABLE and the service
 * translates that to 503 (never fabricated success).
 */

/** `ClientsModule` token for the Signal `OpaqueAuthService` gRPC client. */
export const SIGNAL_OPAQUE_GRPC_CLIENT = 'SIGNAL_OPAQUE_GRPC_CLIENT';

/** `ClientsModule` token for the Core `AuthService` gRPC client. */
export const CORE_AUTH_GRPC_CLIENT = 'CORE_AUTH_GRPC_CLIENT';

/** DI token for the Signal `OpaqueAuthService` backend seam. */
export const SIGNAL_AUTH_BACKEND = 'SIGNAL_AUTH_BACKEND';

/** DI token for the Core `AuthService` backend seam. */
export const CORE_AUTH_BACKEND = 'CORE_AUTH_BACKEND';

/** Per-call deadline for auth forwards (fail fast, don't hang callers). */
export const AUTH_FORWARD_DEADLINE_MS = 5000;

/** Default Core endpoint (Core `AuthService` on core `:50051`). */
export const DEFAULT_CORE_AUTH_GRPC_URL = 'localhost:50051';

/** Default Signal endpoint (mirrors the Signal-proxy default). */
export const DEFAULT_SIGNAL_AUTH_GRPC_URL = 'localhost:61666';

/** Forward context attached to every backend invocation. */
export interface BackendCallContext {
  requestId: string;
  /** Raw bearer token, forwarded as downstream metadata only when present. */
  bearerToken: string | undefined;
  deadlineMs: number;
}

/**
 * Downstream backend failure with the gRPC canonical code and the backend's
 * machine-code detail preserved distinctly (e.g. Core reuse-vs-revoked
 * machine codes stay distinguishable downstream). The service chains this
 * as the `cause` of the generic upstream HTTP error, so HTTP bodies stay
 * generic while the downstream distinction is never collapsed.
 */
export class BackendError extends Error {
  readonly grpcCode: status;
  readonly detail: string;

  constructor(grpcCode: status, detail: string) {
    super(`auth backend failed (code=${status[grpcCode] ?? grpcCode})`);
    this.name = 'BackendError';
    this.grpcCode = grpcCode;
    this.detail = detail;
  }
}

export interface SignalAuthBackend {
  /** `inviteToken` is the signed auto-release capability (TKT-396): an
   *  opaque pass-through forwarded as gRPC metadata `x-invite-token` —
   *  never interpreted, verified, logged, or echoed by the Gateway. */
  startRegistration(
    input: { sub: string; registrationRequest: Buffer; inviteToken?: string },
    ctx: BackendCallContext,
  ): Promise<{ registrationResponse: Buffer }>;
  finishRegistration(
    input: { sub: string; registrationUpload: Buffer; inviteToken?: string },
    ctx: BackendCallContext,
  ): Promise<void>;
  startLogin(
    input: { sub: string; credentialRequest: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ attemptId: Buffer; credentialResponse: Buffer }>;
  finishLogin(
    input: { attemptId: Buffer; credentialFinalization: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ assertion: Buffer }>;
  /** Server public key / salt fetch — the client derives locally. No secret
   *  material crosses the wire; the bytes are purely the server's long-term
   *  public key (raw serialization), safe to cache client-side. */
  getPublicInfo(
    input: unknown,
    ctx: BackendCallContext,
  ): Promise<{ publicInfo: Buffer }>;
}

/** Core `AuthService` seam (exchange only; Core owns mint/rotation/revoke). */
export interface CoreAuthBackend {
  /** TKT-191: `tenantId` is the opaque tenant id of the channel the
   *  request was presented through — UNTRUSTED ROUTING INPUT that names
   *  WHICH tenant, never WHAT schema (Core resolves it through the tenant
   *  directory and cross-checks the row's own `schema_name`, TKT-141 F3).
   *  Omitting it is the channel-less regime and is byte-identical to the
   *  pre-TKT-191 request: B1/operator and the legacy single-scope rows
   *  resolve server-side exactly as before, no new denial and no new
   *  oracle. It stays optional here because the gateway's tenant
   *  resolution (TKT-129 Gateway B) is another lane's in-flight work —
   *  populating it from a value this file does not resolve is that
   *  lane's change, not this one's. */
  exchangeAssertion(
    input: { assertion: Buffer; tenantId?: string },
    ctx: BackendCallContext,
  ): Promise<CoreToken>;
  /** Core RevokeToken: mark a presented JWT as revoked in the Core denylist.
   *  Idempotent — re-presenting a revoked token still returns `revoked: true`.
   *  Generic 503 while upstream unavailable; generic error envelope on other
   *  failures; the denylist key is a fingerprint of the token bytes, never
   *  the raw JWT string (which is never logged or stored). */
  revokeToken(
    input: { token: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ revoked: boolean }>;
  /** TKT-125g: fetch the caller's opaque wrapped-key blobs from Core.
   *  TKT-125o AC3 (ruled shape): the request carries `userId` — the
   *  caller's own tenant users-row id, taken from the authenticated
   *  identity (the presented Core JWT's `sub`) and NEVER from a
   *  client-carried field — and NO `providerId`. Core resolves the
   *  provider row server-side on the provider leg only and determines
   *  the party from the forwarded `roles[]` claim, so the gateway never
   *  fabricates a provider id a consumer-shaped caller cannot have.
   *  Identity also rides the bearer metadata (Core re-validates the
   *  token and cross-checks the subject). The blobs cross as raw bytes
   *  and are NEVER unwrapped, derived from, or interpreted here (ADR-001
   *  non-unwrap rule) — forwarded verbatim, never logged. */
  fetchWrappedKeys(
    input: { userId: string },
    ctx: BackendCallContext,
  ): Promise<WrappedKeysBlobs>;
  /** TKT-125k: store the five opaque sealed positions onto the caller's
   *  `users` row. Identity comes from `ctx` bearer metadata (the
   *  registration bootstrap credential — Core resolves the tenant from
   *  its binding); the request carries the row id plus the blobs, never
   *  any tenancy. Same opaque discipline as the fetch leg. */
  storeWrappedKeys(
    input: { userId: string; blobs: StoreWrappedKeysBlobs },
    ctx: BackendCallContext,
  ): Promise<{ stored: boolean }>;
  /** TKT-125k: mint the registration-session credential for a freshly
   *  enrolled subject (Core `MintBootstrapCredential`, once). The Gateway
   *  mints nothing itself — the bytes ride back verbatim, never logged. */
  mintBootstrapCredential(
    input: { userId: string },
    ctx: BackendCallContext,
  ): Promise<{ token: Buffer; expiresIn: number; subject: string }>;
  /** TKT-125n: read the caller's own tenant users-row id (Core
   *  `ReadCallerIdentity`, once). Identity comes from `ctx` bearer
   *  metadata (the registration bootstrap credential — Core resolves
   *  the tenant from its binding); the request carries no fields. The
   *  id is an opaque string the Gateway NEVER derives, unwraps, or
   *  interprets — forwarded verbatim, never logged. */
  readCallerIdentity(
    input: unknown,
    ctx: BackendCallContext,
  ): Promise<{ userId: string }>;
  /** TKT-125v: fetch a provider's long-term X25519 public key from Core
   *  (`FetchProviderPubkey`). Identity rides the bearer metadata (Core
   *  resolves the tenant from its binding); the provider id names the row
   *  inside that tenant. Returns the 32 raw bytes. A missing row or an
   *  unprovisioned pubkey collapses onto the generic miss (NotFound → 404);
   *  a malformed id is INVALID_ARGUMENT; infra is UNAVAILABLE. */
  fetchProviderPubkey(
    input: { providerId: string },
    ctx: BackendCallContext,
  ): Promise<{ pubkey: Buffer }>;
  /** TKT-051o: store the provider long-term keypair wrap via Core
   *  (`StoreProviderWrappedKeys`). Identity rides the bearer metadata
   *  (Core resolves the row from the claim — the request carries NO
   *  provider id); the four blobs cross as raw proto `bytes`,
   *  opaque (never unwrapped/derived/logged). The response carries
   *  stored lengths only (no key bytes echoed). */
  storeProviderWrappedKeys(
    input: { blobs: ProviderWrappedKeysBlobs },
    ctx: BackendCallContext,
  ): Promise<{
    pubkeyLen: number;
    wrappedPrivkeyLen: number;
    wrappedPrivkeyNonceLen: number;
    kekSaltLen: number;
  }>;
  /** TKT-207x: mint a wave-1 join ticket via Core `IssueSessionTicket`.
   *  The bearer rides `authorization: Bearer *** `tenantMetadataFor`
   *  carries the resolved `x-tenant-id` (Core ignores the proto
   *  `tenant_id` body field and fails closed when metadata is absent).
   *  The ticket is forwarded verbatim, never verified/parsed/logged. */
  issueSessionTicket(
    input: { roomId: string; peerId: string },
    ctx: BackendCallContext,
    req?: Request,
  ): Promise<{ ticket: string; expiresAt: number }>;
}

/**
 * TKT-125g: the eight opaque wrapped-key blobs Core returns for one caller.
 * Five live on the caller's `users` row (`wrappedCrk`, `wrappedCrkNonce`,
 * `wrappedRootkek`, `wrappedRootkekNonce`, `rootkekWrapSalt`), three on the
 * caller's `providers` row (`wrappedPrivkey`, `wrappedPrivkeyNonce`,
 * `kekSalt`) — see TKT-125f for the Core endpoint that serves them. Every
 * field is ciphertext or non-secret salt/nonce bytes; the Gateway treats
 * all eight as opaque (never unwrapped, never logged, base64 only at the
 * HTTP edge).
 *
 * TKT-125o: positions 9-11 (`wrappedOwnDataKey`, `wrappedOwnDataKeyNonce`,
 * `ownDataKekSalt`) are the identity row's own-data bundle, TRANSPORTED on
 * BOTH legs and deliberately OUTSIDE Core's completeness gate — an empty
 * value legitimately means "enrolled, own-data key not yet wrapped", so
 * these three are OPTIONAL here. Positions 6-8 are likewise optional at
 * this seam: they are served on the provider leg only, so a consumer-leg
 * response legitimately carries them empty (the consumer never reads
 * `providers` and never receives provider-position bytes). Only positions
 * 1-5 are unconditional — Core's gate guarantees them on every served
 * leg — and their absence is the fail-closed case.
 *
 * TKT-125r: positions 12-13 (`wrappedKekIdentity`,
 * `wrappedKekIdentityNonce`) are the identity row's ADR-026 registry-row-5
 * `KEK_identity` wrap, TRANSPORTED on both legs and served OUTSIDE Core's
 * completeness gate — an empty value legitimately means "enrolled,
 * identity wrap not yet sealed" (which is the initial state of EVERY row
 * sealed before this field existed), so these two are OPTIONAL here for
 * the identical reason as 9-11. Same opaque discipline: never unwrapped,
 * never logged, base64 only at the HTTP edge.
 */
export interface WrappedKeysBlobs {
  wrappedCrk: Buffer;
  wrappedCrkNonce: Buffer;
  wrappedRootkek: Buffer;
  wrappedRootkekNonce: Buffer;
  rootkekWrapSalt: Buffer;
  wrappedPrivkey?: Buffer;
  wrappedPrivkeyNonce?: Buffer;
  kekSalt?: Buffer;
  wrappedOwnDataKey?: Buffer;
  wrappedOwnDataKeyNonce?: Buffer;
  ownDataKekSalt?: Buffer;
  wrappedKekIdentity?: Buffer;
  wrappedKekIdentityNonce?: Buffer;
}

/**
 * TKT-125k: the five opaque sealed positions the client ceremony posts
 * for one `users` row (`wrappedCrk`, `wrappedCrkNonce`,
 * `wrappedRootkek`, `wrappedRootkekNonce`, `rootkekWrapSalt`) — the
 * identity-row half of `WrappedKeysBlobs`, with no provider positions
 * (no column target — out of scope). Every field is ciphertext or
 * non-secret salt/nonce bytes; the Gateway treats all five as opaque
 * (never unwrapped, never logged, base64 only at the HTTP edge).
 *
 * TKT-125r: positions 7-8 (`wrappedKekIdentity`,
 * `wrappedKekIdentityNonce`) are the identity row's ADR-026 registry-row-5
 * `KEK_identity` wrap, sent on the SAME store call and OPTIONAL at this
 * seam — a client built before TKT-125r posts only the five above, and
 * Core's COALESCE writer treats an absent identity position as
 * "do not write this column", so an old client's store never clobbers a
 * sealed identity wrap. Never fabricated: an absent position is simply
 * omitted from the request, never sent as an empty byte string.
 *
 * TKT-125u: positions 9-11 (`wrappedOwnDataKey`,
 * `wrappedOwnDataKeyNonce`, `ownDataKekSalt`) are the identity row's
 * own-data wrap, nonce and KEK salt, OPTIONAL at this seam for the same
 * append-only-evolution reason — with ONE difference from 7-8: Core
 * writes the three under a SINGLE presence predicate, not a per-column
 * COALESCE. The three are cryptographically inseparable (the KEK is
 * HKDF over the CRK with that salt, so the wrap alone is unopenable), so
 * a per-column treatment could mint a torn row that is served outside
 * the completeness gate and reads as an unopenable sealed wrap. Hence
 * the gateway's job is to forward what it was given, whole or not at
 * all, and leave the shape judgement to the Core writer — it never
 * substitutes a value for an absent position.
 */
/**
 * TKT-051o: the four opaque provider keypair blobs the client
 * ceremony posts (pubkey, wrapped privkey, wrap nonce, KEK salt).
 * Every field is ciphertext or non-secret salt/nonce bytes; the
 * Gateway treats all four as opaque (never unwrapped, never logged,
 * raw proto `bytes` on the Core leg, base64 only at the HTTP edge).
 */
export interface ProviderWrappedKeysBlobs {
  pubkey: Buffer;
  wrappedPrivkey: Buffer;
  wrappedPrivkeyNonce: Buffer;
  kekSalt: Buffer;
}

export interface StoreWrappedKeysBlobs {
  wrappedCrk: Buffer;
  wrappedCrkNonce: Buffer;
  wrappedRootkek: Buffer;
  wrappedRootkekNonce: Buffer;
  rootkekWrapSalt: Buffer;
  wrappedKekIdentity?: Buffer;
  wrappedKekIdentityNonce?: Buffer;
  wrappedOwnDataKey?: Buffer;
  wrappedOwnDataKeyNonce?: Buffer;
  ownDataKekSalt?: Buffer;
}

/** Core `ExchangeAssertion` result, forwarded to the client unchanged. */
export interface CoreToken {
  token: Buffer;
  tokenType: string;
  expiresIn: number;
  subject: string;
  tenantId: string;
  roles: string[];
  /**
   * TKT-416f / ADR-017b D1: the DISTINCT refresh credential from the
   * additive proto field 7. Optional: absent when Core issued none,
   * so every pre-416f caller keeps its exact token shape. The Gateway
   * forwards the bytes opaquely — it never mints, validates or revokes.
   */
  refreshToken?: Buffer;
}

function metadataFor(ctx: BackendCallContext, inviteToken?: string): Metadata {
  const metadata = new Metadata();
  metadata.set('x-request-id', ctx.requestId);
  if (ctx.bearerToken) {
    metadata.set('authorization', `Bearer ${ctx.bearerToken}`);
  }
  // TKT-396: the signed auto-release capability is an OPAQUE pass-through.
  // Core reads this exact key (`x-invite-token`, enrollment_wiring.go:62)
  // and binds it to `EnrollmentRequest.InviteToken` (:441/:465). The Gateway
  // never interprets, verifies, logs, or echoes the value — absent stays
  // absent on the wire. The token itself is verified fail-closed by Core.
  if (inviteToken) {
    metadata.set('x-invite-token', inviteToken);
  }
  return metadata;
}

/**
 * Copy a Buffer into a plain Uint8Array for proto `bytes` fields.
 * Reasoning: tsc 6 generic typed-array variance rejects passing `Buffer`
 * directly as `Uint8Array` (TS2322); an explicit copy is version-robust and
 * keeps the gateway's bytes discipline (raw bytes on the wire, base64 only
 * at the HTTP edge). Payloads here are small (OPAQUE messages, JWTs), so
 * the copy cost is negligible and avoids aliasing pooled Buffer memory.
 */
function toProtoBytes(value: Buffer): Uint8Array {
  return new Uint8Array(value);
}

function grpcCodeOf(err: unknown): status {
  if (
    typeof err === 'object' &&
    err !== null &&
    'code' in err &&
    typeof err.code === 'number'
  ) {
    return err.code as status;
  }
  // Transport failures may carry no code — fail closed as UNAVAILABLE.
  return status.UNAVAILABLE;
}

function toBackendError(
  method: string,
  ctx: BackendCallContext,
  err: unknown,
): BackendError {
  // No per-call deadline option exists on `ClientGrpc` service methods, so
  // the deadline is enforced with rxjs `timeout`: a `TimeoutError` is the
  // client-side equivalent of a grpc-js deadline-exceeded failure.
  if (err instanceof TimeoutError) {
    return new BackendError(
      status.DEADLINE_EXCEEDED,
      `${method}: deadline exceeded after ${ctx.deadlineMs}ms`,
    );
  }
  const raw = err instanceof Error ? err.message : 'unknown error';
  return new BackendError(grpcCodeOf(err), `${method}: ${raw}`);
}

/**
 * NestJS adapter for Signal `OpaqueAuthService` (TKT-049 adapter pattern:
 * insecure mesh-internal credentials, per-call deadline, request-id/bearer
 * metadata, code-preserving errors, client closed on module destroy).
 */
@Injectable()
export class SignalOpaqueGrpcBackend
  implements SignalAuthBackend, OnModuleInit, OnModuleDestroy
{
  private readonly logger = new Logger(SignalOpaqueGrpcBackend.name);
  private opaque!: OpaqueAuthServiceClient;

  constructor(
    @Inject(SIGNAL_OPAQUE_GRPC_CLIENT) private readonly grpc: ClientGrpc,
  ) {
    this.logger.log(
      `Signal OpaqueAuth backend target: ${process.env.SIGNAL_GRPC_URL || DEFAULT_SIGNAL_AUTH_GRPC_URL}`,
    );
  }

  onModuleInit() {
    this.opaque = this.grpc.getService<OpaqueAuthServiceClient>(
      OPAQUE_AUTH_SERVICE_NAME,
    );
  }

  onModuleDestroy() {
    this.grpc
      .getClientByServiceName<{ close(): void }>(OPAQUE_AUTH_SERVICE_NAME)
      .close();
  }

  async startLogin(
    input: { sub: string; credentialRequest: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ attemptId: Buffer; credentialResponse: Buffer }> {
    try {
      const response: StartLoginResponse = await firstValueFrom(
        this.opaque
          .startLogin(
            {
              sub: input.sub,
              credentialRequest: toProtoBytes(input.credentialRequest),
            },
            metadataFor(ctx),
          )
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        attemptId: Buffer.from(response.attemptId),
        credentialResponse: Buffer.from(response.credentialResponse),
      };
    } catch (err) {
      throw toBackendError('StartLogin', ctx, err);
    }
  }

  async finishLogin(
    input: { attemptId: Buffer; credentialFinalization: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ assertion: Buffer }> {
    try {
      const response: FinishLoginResponse = await firstValueFrom(
        this.opaque
          .finishLogin(
            {
              attemptId: toProtoBytes(input.attemptId),
              credentialFinalization: toProtoBytes(
                input.credentialFinalization,
              ),
            },
            metadataFor(ctx),
          )
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { assertion: Buffer.from(response.assertion) };
    } catch (err) {
      throw toBackendError('FinishLogin', ctx, err);
    }
  }

  /** Signal StartRegistration: enrollment step 1 (salt-serve). */
  async startRegistration(
    input: { sub: string; registrationRequest: Buffer; inviteToken?: string },
    ctx: BackendCallContext,
  ): Promise<{ registrationResponse: Buffer }> {
    try {
      const response: StartRegistrationResponse = await firstValueFrom(
        this.opaque
          .startRegistration(
            {
              sub: input.sub,
              registrationRequest: toProtoBytes(input.registrationRequest),
            },
            metadataFor(ctx, input.inviteToken),
          )
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        registrationResponse: Buffer.from(response.registrationResponse),
      };
    } catch (err) {
      throw toBackendError('StartRegistration', ctx, err);
    }
  }

  /** Signal FinishRegistration: enrollment step 2 (store record). */
  async finishRegistration(
    input: { sub: string; registrationUpload: Buffer; inviteToken?: string },
    ctx: BackendCallContext,
  ): Promise<void> {
    try {
      await firstValueFrom(
        this.opaque
          .finishRegistration(
            {
              sub: input.sub,
              registrationUpload: toProtoBytes(input.registrationUpload),
            },
            metadataFor(ctx, input.inviteToken),
          )
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
    } catch (err) {
      throw toBackendError('FinishRegistration', ctx, err);
    }
  }

  /** Signal GetPublicInfo: return the server's long-term public key bytes. */
  async getPublicInfo(
    _input: unknown,
    ctx: BackendCallContext,
  ): Promise<{ publicInfo: Buffer }> {
    try {
      const response: GetPublicInfoResponse = await firstValueFrom(
        this.opaque
          .getPublicInfo({}, metadataFor(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { publicInfo: Buffer.from(response.publicInfo) };
    } catch (err) {
      throw toBackendError('GetPublicInfo', ctx, err);
    }
  }
}

/**
 * NestJS adapter for Core `AuthService` (same pattern: insecure
 * mesh-internal credentials, per-call deadline, metadata, code-preserving
 * errors). Exchange responses are returned verbatim — the Gateway never
 * interprets claims, never mints, never caches.
 */
@Injectable()
export class CoreAuthGrpcBackend
  implements CoreAuthBackend, OnModuleInit, OnModuleDestroy
{
  private readonly logger = new Logger(CoreAuthGrpcBackend.name);
  private auth!: AuthServiceClient;

  constructor(
    @Inject(CORE_AUTH_GRPC_CLIENT) private readonly grpc: ClientGrpc,
  ) {
    this.logger.log(
      `Core Auth backend target: ${process.env.CORE_GRPC_URL || DEFAULT_CORE_AUTH_GRPC_URL}`,
    );
  }

  onModuleInit() {
    this.auth = this.grpc.getService<AuthServiceClient>(AUTH_SERVICE_NAME);
  }

  onModuleDestroy() {
    this.grpc
      .getClientByServiceName<{ close(): void }>(AUTH_SERVICE_NAME)
      .close();
  }

  async exchangeAssertion(
    input: { assertion: Buffer; tenantId?: string },
    ctx: BackendCallContext,
  ): Promise<CoreToken> {
    try {
      const response: ExchangeAssertionResponse = await firstValueFrom(
        this.auth
          .exchangeAssertion(
            {
              assertion: toProtoBytes(input.assertion),
              pakeProof: toProtoBytes(Buffer.alloc(0)),
              pakeRecord: toProtoBytes(Buffer.alloc(0)),
              // TKT-191: absent stays absent on the wire (proto3 default
              // ""), which is the channel-less regime Core already serves
              // — an empty string here is not a request to "clear" a
              // channel, it is the pre-TKT-191 request, byte for byte.
              tenantId: input.tenantId ?? '',
            },
            metadataFor(ctx),
          )
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        token: Buffer.from(response.token),
        tokenType: response.tokenType,
        expiresIn: response.expiresIn,
        subject: response.subject,
        tenantId: response.tenantId,
        roles: [...response.roles],
        // TKT-416f: field 7 is additive. An absent/empty carrier leaves
        // the CoreToken shape unchanged — no empty credential may reach
        // the edge, where it would be planted by the BFF.
        ...(response.refreshToken && response.refreshToken.length > 0
          ? { refreshToken: Buffer.from(response.refreshToken) }
          : {}),
      };
    } catch (err) {
      throw toBackendError('ExchangeAssertion', ctx, err);
    }
  }

  /** Core RevokeToken: mark a presented JWT as revoked in the Core denylist. */
  async revokeToken(
    input: { token: Buffer },
    ctx: BackendCallContext,
  ): Promise<{ revoked: boolean }> {
    try {
      const response: RevokeTokenResponse = await firstValueFrom(
        this.auth
          .revokeToken({ token: toProtoBytes(input.token) }, metadataFor(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { revoked: response.revoked };
    } catch (err) {
      throw toBackendError('RevokeToken', ctx, err);
    }
  }

  /**
   * TKT-125g/TKT-125o: Core `FetchWrappedKeys` thin client (opaque-bytes
   * proxy), routed through the GENERATED `AuthServiceClient`.
   *
   * The RPC is served (TKT-125o landed positions 9-11 on the proto and
   * Core serves both legs from the caller's `roles[]` claim), so the
   * TKT-125g temp stub is gone: the call goes straight through the
   * regenerated client, exactly like every other RPC on this backend.
   *
   * TKT-125o AC3 (ruled shape): the outbound request carries `userId` —
   * the caller's own tenant users-row id from the authenticated identity,
   * resolved by the service leg from the presented Core JWT's `sub` — and
   * deliberately NO `providerId` field. The provider row is resolved
   * server-side by Core on the provider leg only (party determination from
   * the forwarded `roles[]` claim), so a consumer-shaped caller never
   * needs one and the gateway never fabricates one. Identity also rides
   * the bearer metadata, which Core re-validates and cross-checks.
   *
   * PER-LEG EMPTY SEMANTICS (TKT-125o AC6). Core's completeness gate
   * guarantees positions 1-5 on every served leg, and their absence is
   * the fail-closed case (a generic upstream error, no oracle). Positions
   * 6-8 are served on the PROVIDER leg only, so a consumer-leg response
   * legitimately carries them empty — the consumer never reads `providers`
   * and never receives provider-position bytes. Positions 9-11 ride BOTH
   * legs but sit OUTSIDE the gate, so an empty value legitimately means
   * "enrolled, own-data key not yet wrapped". Neither empty is malformed
   * and neither throws here. Every position is opaque: never unwrapped,
   * derived from, or logged (ADR-001 non-unwrap rule).
   */
  async fetchWrappedKeys(
    input: { userId: string },
    ctx: BackendCallContext,
  ): Promise<WrappedKeysBlobs> {
    try {
      const response: FetchWrappedKeysResponse = await firstValueFrom(
        this.auth
          // The generated request type spells `providerId?: string`
          // (optional) because the proto declares `optional string
          // provider_id = 2` (TKT-125o re-close): the declaration itself
          // carries the presence, so the literal needs no assertion — it
          // carries `userId` and no `providerId` key at all, which is
          // what AC3 pins and what the consumer caller structurally
          // needs.
          .fetchWrappedKeys({ userId: input.userId }, metadataFor(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        wrappedCrk: requiredBytesField(response, 'wrappedCrk'),
        wrappedCrkNonce: requiredBytesField(response, 'wrappedCrkNonce'),
        wrappedRootkek: requiredBytesField(response, 'wrappedRootKek'),
        wrappedRootkekNonce: requiredBytesField(
          response,
          'wrappedRootKekNonce',
        ),
        rootkekWrapSalt: requiredBytesField(response, 'rootKekWrapSalt'),
        wrappedPrivkey: optionalBytesField(response, 'wrappedPrivkey'),
        wrappedPrivkeyNonce: optionalBytesField(
          response,
          'wrappedPrivkeyNonce',
        ),
        kekSalt: optionalBytesField(response, 'kekSalt'),
        wrappedOwnDataKey: optionalBytesField(response, 'wrappedOwnDataKey'),
        wrappedOwnDataKeyNonce: optionalBytesField(
          response,
          'wrappedOwnDataKeyNonce',
        ),
        ownDataKekSalt: optionalBytesField(response, 'ownDataKekSalt'),
        wrappedKekIdentity: optionalBytesField(response, 'wrappedKekIdentity'),
        wrappedKekIdentityNonce: optionalBytesField(
          response,
          'wrappedKekIdentityNonce',
        ),
      };
    } catch (err) {
      if (err instanceof BackendError) {
        throw err;
      }
      throw toBackendError('FetchWrappedKeys', ctx, err);
    }
  }

  /**
   * TKT-125k: Core `StoreWrappedKeys` thin client (opaque-bytes proxy).
   *
   * The row id plus the five sealed positions cross as raw bytes and are
   * NEVER unwrapped, derived from, or interpreted here (ADR-001
   * non-unwrap rule) — forwarded verbatim, never logged. Identity rides
   * the bearer metadata (the registration bootstrap credential; Core
   * resolves the tenant from its binding).
   */
  async storeWrappedKeys(
    input: { userId: string; blobs: StoreWrappedKeysBlobs },
    ctx: BackendCallContext,
  ): Promise<{ stored: boolean }> {
    try {
      const response = await firstValueFrom(
        this.auth
          .storeWrappedKeys(
            {
              userId: input.userId,
              wrappedCrk: toProtoBytes(input.blobs.wrappedCrk),
              wrappedCrkNonce: toProtoBytes(input.blobs.wrappedCrkNonce),
              wrappedRootKek: toProtoBytes(input.blobs.wrappedRootkek),
              wrappedRootKekNonce: toProtoBytes(
                input.blobs.wrappedRootkekNonce,
              ),
              rootKekWrapSalt: toProtoBytes(input.blobs.rootkekWrapSalt),
              // TKT-125r positions 7-8: OMITTED when absent, never sent
              // as an empty byte string. The store ruling makes these
              // optional, and omission is what Core's COALESCE reads as
              // "do not write this column" — a pre-ticket client's
              // five-position store therefore cannot clobber a sealed
              // identity wrap. Sending a zero-length Uint8Array instead
              // would NOT be equivalent: proto3 `bytes` serializes an
              // explicitly-set empty field on the wire, and Core would
              // bind an empty (non-NULL) bytea, so COALESCE would keep
              // the empty value and clobber.
              //
              // The assertion is required because ts-proto renders a
              // non-`optional` proto3 bytes field as a REQUIRED
              // `Uint8Array` on the request type even though grpc-js
              // omits an undefined value from the wire exactly like an
              // absent field. The conditional spread is what makes the
              // value actually absent at runtime.
              ...(input.blobs.wrappedKekIdentity
                ? {
                    wrappedKekIdentity: toProtoBytes(
                      input.blobs.wrappedKekIdentity,
                    ),
                  }
                : {}),
              ...(input.blobs.wrappedKekIdentityNonce
                ? {
                    wrappedKekIdentityNonce: toProtoBytes(
                      input.blobs.wrappedKekIdentityNonce,
                    ),
                  }
                : {}),
              // TKT-125u positions 9-11: OMITTED when absent, for the
              // same reason as 7-8 — a zero-length Uint8Array would
              // serialize as an explicitly-set empty field and Core
              // would bind an empty (non-NULL) bytea. The difference
              // from 7-8 is that Core writes these three under ONE
              // presence predicate, so what crosses here must be
              // exactly what the client posted: each of the three is
              // forwarded iff it is present, never fabricated and
              // never substituted. A PARTIAL bundle (one or two of
              // the three) crosses as a partial bundle and is judged
              // as a shape failure by the Core writer, which must
              // never write a mixed row — the gateway does not
              // normalise it in either direction, because only Core
              // can see the stored row the write would tear.
              ...(input.blobs.wrappedOwnDataKey
                ? {
                    wrappedOwnDataKey: toProtoBytes(
                      input.blobs.wrappedOwnDataKey,
                    ),
                  }
                : {}),
              ...(input.blobs.wrappedOwnDataKeyNonce
                ? {
                    wrappedOwnDataKeyNonce: toProtoBytes(
                      input.blobs.wrappedOwnDataKeyNonce,
                    ),
                  }
                : {}),
              ...(input.blobs.ownDataKekSalt
                ? { ownDataKekSalt: toProtoBytes(input.blobs.ownDataKekSalt) }
                : {}),
            } as StoreWrappedKeysRequest,
            metadataFor(ctx),
          )
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { stored: response.stored };
    } catch (err) {
      throw toBackendError('StoreWrappedKeys', ctx, err);
    }
  }

  /**
   * TKT-125k: Core `MintBootstrapCredential` thin client. The minted
   * registration-session credential crosses as raw bytes and is NEVER
   * interpreted here — forwarded verbatim, never logged. The Gateway
   * mints nothing itself (Core is the sole mint authority).
   */
  async mintBootstrapCredential(
    input: { userId: string },
    ctx: BackendCallContext,
  ): Promise<{ token: Buffer; expiresIn: number; subject: string }> {
    try {
      const response = await firstValueFrom(
        this.auth
          .mintBootstrapCredential({ userId: input.userId }, metadataFor(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        token: Buffer.from(response.token),
        expiresIn: response.expiresIn,
        subject: response.subject,
      };
    } catch (err) {
      throw toBackendError('MintBootstrapCredential', ctx, err);
    }
  }

  /**
   * TKT-125n: Core `ReadCallerIdentity` thin client (opaque-id proxy).
   *
   * The request carries no fields — identity rides the bearer metadata
   * (the registration bootstrap credential; Core resolves the tenant
   * from its binding). The returned id is NEVER derived, unwrapped, or
   * interpreted here — forwarded verbatim, never logged.
   */
  async readCallerIdentity(
    _input: unknown,
    ctx: BackendCallContext,
  ): Promise<{ userId: string }> {
    try {
      const response = await firstValueFrom(
        this.auth
          .readCallerIdentity({}, metadataFor(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { userId: response.userId };
    } catch (err) {
      throw toBackendError('ReadCallerIdentity', ctx, err);
    }
  }

  /**
   * TKT-125v: Core `FetchProviderPubkey` thin client (opaque-bytes proxy).
   * The provider id rides the request; identity rides the bearer metadata
   * (Core resolves the tenant from its binding). The returned pubkey is
   * forwarded verbatim, never logged.
   */
  async fetchProviderPubkey(
    input: { providerId: string },
    ctx: BackendCallContext,
  ): Promise<{ pubkey: Buffer }> {
    try {
      const response = await firstValueFrom(
        this.auth
          .fetchProviderPubkey(
            { providerId: input.providerId },
            metadataFor(ctx),
          )
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { pubkey: Buffer.from(response.pubkey) };
    } catch (err) {
      throw toBackendError('FetchProviderPubkey', ctx, err);
    }
  }

  /**
   * TKT-051o: Core `StoreProviderWrappedKeys` thin client
   * (opaque-bytes proxy). The four blobs cross as raw proto `bytes`
   * and are NEVER unwrapped, derived from, or interpreted here
   * (ADR-001 non-unwrap rule) — forwarded verbatim, never logged.
   * Identity rides the bearer metadata (Core resolves the row from
   * the claim — the request carries NO provider id). The response
   * carries stored lengths only (no key bytes echoed).
   */
  async storeProviderWrappedKeys(
    input: { blobs: ProviderWrappedKeysBlobs },
    ctx: BackendCallContext,
  ): Promise<{
    pubkeyLen: number;
    wrappedPrivkeyLen: number;
    wrappedPrivkeyNonceLen: number;
    kekSaltLen: number;
  }> {
    try {
      const response = await firstValueFrom(
        this.auth
          .storeProviderWrappedKeys(
            {
              pubkey: toProtoBytes(input.blobs.pubkey),
              wrappedPrivkey: toProtoBytes(input.blobs.wrappedPrivkey),
              wrappedPrivkeyNonce: toProtoBytes(
                input.blobs.wrappedPrivkeyNonce,
              ),
              kekSalt: toProtoBytes(input.blobs.kekSalt),
            },
            metadataFor(ctx),
          )
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        pubkeyLen: response.pubkeyLen,
        wrappedPrivkeyLen: response.wrappedPrivkeyLen,
        wrappedPrivkeyNonceLen: response.wrappedPrivkeyNonceLen,
        kekSaltLen: response.kekSaltLen,
      };
    } catch (err) {
      throw toBackendError('StoreProviderWrappedKeys', ctx, err);
    }
  }

  /**
   * TKT-207x: Core `IssueSessionTicket` thin client (opaque-ticket proxy).
   * Metadata is `metadataFor(ctx)` (x-request-id + authorization opaque
   * bearer forward) merged with `tenantMetadataFor(req)` via `metadata.set`
   * — the only metadata assembly on the mint call, and the first auth-backend
   * call site for `tenantMetadataFor`. The proto `tenant_id` body field is
   * the resolved tenant or empty when unresolved; Core ignores it and reads
   * the tenant from `x-tenant-id` metadata, refusing the mint fail-closed
   * when that metadata is absent. The ticket is forwarded verbatim, never
   * verified, parsed, or logged by the Gateway.
   */
  async issueSessionTicket(
    input: { roomId: string; peerId: string },
    ctx: BackendCallContext,
    req?: Request,
  ): Promise<{ ticket: string; expiresAt: number }> {
    const tenantEntries = req ? tenantMetadataFor(req) : {};
    const metadata = metadataFor(ctx);
    for (const [key, value] of Object.entries(tenantEntries)) {
      metadata.set(key, value);
    }
    try {
      const response = await firstValueFrom(
        this.auth
          .issueSessionTicket(
            {
              tenantId: tenantEntries['x-tenant-id'] ?? '',
              roomId: input.roomId,
              peerId: input.peerId,
            },
            metadata,
          )
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { ticket: response.ticket, expiresAt: response.expiresAt };
    } catch (err) {
      throw toBackendError('IssueSessionTicket', ctx, err);
    }
  }
}

/**
 * Read one MANDATORY `bytes` position fail-closed. Core's completeness
 * gate guarantees positions 1-5 on every served leg, so a Core that
 * answers without one violates the seam contract: the adapter raises a
 * backend error (generic upstream, no oracle) instead of forwarding a
 * half-shape. An EMPTY value is the same violation — a served leg never
 * carries an empty position 1-5.
 */
function requiredBytesField(
  response: FetchWrappedKeysResponse,
  field:
    | 'wrappedCrk'
    | 'wrappedCrkNonce'
    | 'wrappedRootKek'
    | 'wrappedRootKekNonce'
    | 'rootKekWrapSalt',
): Buffer {
  const value = response[field];
  if (!(value instanceof Uint8Array) || value.length === 0) {
    throw new BackendError(
      status.INTERNAL,
      `FetchWrappedKeys: Core response missing ${field}`,
    );
  }
  return Buffer.from(value);
}

/**
 * Read one OPTIONAL `bytes` position. Positions 6-8 (provider leg only),
 * 9-11 (own-data bundle, both legs, outside the gate) and 12-13
 * (TKT-125r identity wrap, both legs, outside the gate) legitimately
 * arrive EMPTY: a consumer-leg response carries no provider positions,
 * and an enrolled-but-not-yet-wrapped identity row carries neither an
 * own-data key nor an identity wrap — with 12-13 that empty state being
 * the initial state of every row sealed before the field existed, not an
 * edge case. An empty value maps to `undefined` — absent, NOT an error,
 * and never a fabricated blob. A malformed value (present but not bytes)
 * is the same seam violation as a missing mandatory position and fails
 * closed.
 */
function optionalBytesField(
  response: FetchWrappedKeysResponse,
  field:
    | 'wrappedPrivkey'
    | 'wrappedPrivkeyNonce'
    | 'kekSalt'
    | 'wrappedOwnDataKey'
    | 'wrappedOwnDataKeyNonce'
    | 'ownDataKekSalt'
    | 'wrappedKekIdentity'
    | 'wrappedKekIdentityNonce',
): Buffer | undefined {
  const value = response[field];
  if (value === undefined || value === null) {
    return undefined;
  }
  if (!(value instanceof Uint8Array)) {
    throw new BackendError(
      status.INTERNAL,
      `FetchWrappedKeys: Core response malformed ${field}`,
    );
  }
  return value.length === 0 ? undefined : Buffer.from(value);
}
