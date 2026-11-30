import {
  Body,
  Controller,
  Get,
  Headers,
  HttpCode,
  HttpException,
  HttpStatus,
  Logger,
  Param,
  Post,
  Req,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import type { Request } from 'express';
import { AuthProxyService, authContext } from './auth.service';
import type { CoreToken } from './backends';
import {
  parseLoginBody,
  parseRefreshBody,
  parseValidateBody,
  parseEnrollBody,
  parseInviteToken,
  parseJoinTicketBody,
  parseWrappedKeysBody,
  parseProviderWrappedKeysBody,
  parseIdentityBody,
  toAuthEnvelope,
  toWrappedKeysResponse,
  type AuthErrorEnvelope,
} from './dto';
import { extractBearerToken } from '../tenant-journey/jwt-hook';
import { Public } from './decorators';

/**
 * Browser-facing auth REST surface (TKT-070 Phase 3, proxy only).
 *
 * Mounted at `v1/auth` so the served paths are `/api/v1/auth/*` under the
 * gateway's global `api` prefix (see `main.ts`), matching the ticket's
 * public surface (`/login`, `/validate`, `/logout`, `/refresh`).
 *
 * Thin-controller discipline: boundary validation only (400), request
 * context via the shared TKT-052 JWT hook seam (`extractBearerToken` —
 * extract-only, reused here for downstream metadata, never trusted for
 * authorization), everything else delegated to `AuthProxyService`. The
 * Gateway holds no JWT state: `logout` is a stateless client-clear ack and
 * revocation itself is Core-side (`AuthService.RevokeToken`).
 */
/**
 * TKT-207x: fail-closed `Origin` allowlist for the mint route.
 * Parses the same `CORS_ORIGIN` source as `main.ts:40-44`
 * (comma-separated, default `http://localhost:3000`). This is NOT the
 * `enableCors` surface — it is the route's own check, before any Core
 * call. An absent or non-allowlisted `Origin` is dropped with no Core call;
 * the only legitimate caller (TKT-207y) sets an explicit `Origin` naming
 * the web app's origin.
 */
function mintAllowedOrigins(): string[] {
  return (process.env.CORS_ORIGIN ?? 'http://localhost:3000')
    .split(',')
    .map((o) => o.trim())
    .filter((o) => o.length > 0);
}

@Controller('v1/auth')
export class AuthController {
  private readonly logger = new Logger(AuthController.name);

  constructor(private readonly auth: AuthProxyService) {}

  private fail(
    code: string,
    message: string,
    requestId: string,
    status: HttpStatus,
  ): never {
    this.logger.warn(`${code} request_id=${requestId}`);
    const body: AuthErrorEnvelope = toAuthEnvelope(code, message, requestId);
    throw new HttpException(body, status);
  }

  /**
   * Core JWT bytes → edge JSON. `token` keeps its pinned plain UTF-8
   * framing (TKT-416f F4 correction). The optional TKT-416f refresh
   * credential is emitted ONLY when Core carried one: an empty string
   * would be planted as a credential by the BFF. Unlike `token`, it is
   * strict base64url because `parseRefreshBody` decodes it through
   * `decodeBase64Field`. The Gateway maps the field only — it never
   * mints, validates or revokes.
   */
  private tokenBody(token: CoreToken): Record<string, unknown> {
    return {
      token: token.token.toString(),
      token_type: token.tokenType,
      expires_in: token.expiresIn,
      subject: token.subject,
      tenant_id: token.tenantId,
      roles: [...token.roles],
      ...(token.refreshToken
        ? { refresh_token: token.refreshToken.toString('base64url') }
        : {}),
    };
  }

  @Public()
  @Post('login')
  @HttpCode(200)
  async login(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseLoginBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    if (parsed.input.kind === 'start') {
      const out = await this.auth.loginStart(
        {
          sub: parsed.input.sub,
          credentialRequest: parsed.input.credentialRequest,
        },
        ctx,
      );
      return {
        attempt_id: out.attemptId.toString('base64url'),
        credential_response: out.credentialResponse.toString('base64url'),
      };
    }
    const token = await this.auth.loginFinish(
      {
        attemptId: parsed.input.attemptId,
        credentialFinalization: parsed.input.credentialFinalization,
      },
      ctx,
    );
    return this.tokenBody(token);
  }

  @Public()
  @Post('enroll')
  @HttpCode(200)
  async enroll(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-invite-token') inviteTokenHeader?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseEnrollBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    // TKT-396: the signed auto-release capability is an auth-style HEADER,
    // never a JSON body field. Reuse the DTO's exact boundary rule so a
    // present-but-invalid header (empty or oversized) fails closed with the
    // same 400 envelope; an ABSENT header is optional and simply proxies as
    // absence, leaving the normal consumer enrollment path untouched.
    const invite = parseInviteToken({ invite_token: inviteTokenHeader });
    if ('failure' in invite) {
      this.fail(
        invite.failure.code,
        invite.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const inviteToken = invite.inviteToken;
    if (parsed.input.kind === 'start') {
      const out = await this.auth.enrollStart(
        {
          sub: parsed.input.sub,
          registrationRequest: parsed.input.registrationRequest,
          // TKT-396: the signed auto-release capability is an opaque
          // pass-through from the x-invite-token header — forwarded
          // downstream, never interpreted, verified, logged or echoed here.
          inviteToken,
        },
        ctx,
      );
      return {
        registration_response: out.registrationResponse.toString('base64url'),
      };
    }
    // TKT-125k: the finish leg returns the enrolled sub, the (empty —
    // unbound) tenant id, and the fresh bootstrap credential alongside
    // the ack. The credential is opaque bytes at the edge (base64);
    // like every credential here, it is never logged.
    const out = await this.auth.enrollFinish(
      {
        sub: parsed.input.sub,
        registrationUpload: parsed.input.registrationUpload,
        // TKT-396: same opaque header capability on the finish leg.
        inviteToken,
      },
      ctx,
    );
    return {
      enrolled: true,
      sub: out.sub,
      tenant_id: out.tenantId,
      bootstrap_credential: out.credential.toString('base64url'),
      expires_in: out.expiresIn,
    };
  }

  @Public()
  @Post('validate')
  @HttpCode(200)
  async validate(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseValidateBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const token = await this.auth.validate(
      { assertion: parsed.assertion },
      ctx,
    );
    return this.tokenBody(token);
  }

  @Public()
  @Post('logout')
  @HttpCode(200)
  logout(
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Record<string, unknown> {
    // Stateless client-clear: the Gateway holds no JWT state, so there is
    // nothing to revoke here — revocation is Core-side (`RevokeToken`).
    // The bearer hook is reused for presence-only observability (never the
    // token value).
    const requestId = requestIdHeader?.trim() || randomUUID();
    const caller = extractBearerToken(authorization);
    this.logger.log(
      `logout request_id=${requestId} outcome=ok ` +
        `auth=${caller.hasCredentials ? 'bearer' : 'none'}`,
    );
    return { cleared: true };
  }

  @Public()
  @Post('refresh')
  @HttpCode(200)
  async refresh(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseRefreshBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const token = await this.auth.refresh({ token: parsed.token }, ctx);
    return this.tokenBody(token);
  }

  @Post('public-info')
  @HttpCode(200)
  async publicInfo(
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const out = await this.auth.getPublicInfo(ctx);
    return { publicInfo: out.publicInfo };
  }

  @Post('revoke')
  @HttpCode(200)
  async revoke(
    @Body() body: { token: string },
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const out = await this.auth.revokeToken(body, requestId, authorization);
    return { revoked: out.revoked };
  }

  /**
   * TKT-125g: `POST /api/v1/auth/wrapped-keys` — fetch the caller's eight
   * opaque wrapped-key blobs from Core (`FetchWrappedKeys`) and return them
   * as base64 edge framing. Thin-proxy: boundary validation only (400),
   * identity is the bearer token (Core resolves the tenant from the JWT
   * claims — no bearer reaches Core as UNAUTHENTICATED → generic 401), the
   * blobs are forwarded verbatim (never unwrapped/derived/logged), Core
   * down surfaces as generic 503 `upstream_unavailable`.
   *
   * TKT-125k: the same route multiplexes on `kind` — `kind: 'store'`
   * persists the caller's five sealed positions via Core
   * (`StoreWrappedKeys`). Identity is the bootstrap bearer (Core resolves
   * the tenant from its binding); the row id plus blobs ride the body
   * verbatim (never unwrapped/derived/logged), Core down surfaces as
   * generic 503 `upstream_unavailable`.
   */
  @Public()
  @Post('wrapped-keys')
  @HttpCode(200)
  async wrappedKeys(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseWrappedKeysBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    if (parsed.input.kind === 'store') {
      const out = await this.auth.storeWrappedKeys(
        {
          userId: parsed.input.userId,
          blobs: {
            wrappedCrk: parsed.input.wrappedCrk,
            wrappedCrkNonce: parsed.input.wrappedCrkNonce,
            wrappedRootkek: parsed.input.wrappedRootkek,
            wrappedRootkekNonce: parsed.input.wrappedRootkekNonce,
            rootkekWrapSalt: parsed.input.rootkekWrapSalt,
            // TKT-125r positions 7-8: spread only when the body carried
            // them. A pre-ticket client's five-position store leaves
            // both undefined, and the backend seam then OMITS them from
            // the Core request so COALESCE keeps the sealed values.
            ...(parsed.input.wrappedKekIdentity
              ? { wrappedKekIdentity: parsed.input.wrappedKekIdentity }
              : {}),
            ...(parsed.input.wrappedKekIdentityNonce
              ? {
                  wrappedKekIdentityNonce: parsed.input.wrappedKekIdentityNonce,
                }
              : {}),
            // TKT-125u positions 9-11: spread only when the body
            // carried them, per field. A pre-ticket client's
            // five-position store leaves all three undefined, and the
            // backend seam then OMITS them from the Core request so
            // the one-presence-predicate writer sees an all-absent
            // bundle and keeps the stored values. A PARTIAL body
            // reaches Core partial, which is deliberate: the shape
            // failure belongs to the writer that can see the row.
            ...(parsed.input.wrappedOwnDataKey
              ? { wrappedOwnDataKey: parsed.input.wrappedOwnDataKey }
              : {}),
            ...(parsed.input.wrappedOwnDataKeyNonce
              ? {
                  wrappedOwnDataKeyNonce: parsed.input.wrappedOwnDataKeyNonce,
                }
              : {}),
            ...(parsed.input.ownDataKekSalt
              ? { ownDataKekSalt: parsed.input.ownDataKekSalt }
              : {}),
          },
        },
        ctx,
      );
      return { stored: out.stored };
    }
    const blobs = await this.auth.fetchWrappedKeys(ctx);
    return { ...toWrappedKeysResponse(blobs) };
  }

  /**
   * TKT-051o: `POST /api/v1/auth/provider-wrapped-keys` — store the
   * caller's provider long-term keypair wrap via Core
   * (`StoreProviderWrappedKeys`) and return the stored lengths.
   * Thin-proxy: boundary validation only (400 — the four base64
   * blobs, no kind, no provider id, no tenancy), identity is the
   * bearer (Core resolves the row from the claim), the blobs are
   * opaque/never logged, Core down surfaces as generic 503
   * `upstream_unavailable`. The response carries stored lengths
   * only (no key bytes echoed).
   */
  @Public()
  @Post('provider-wrapped-keys')
  @HttpCode(200)
  async storeProviderWrappedKeys(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseProviderWrappedKeysBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const out = await this.auth.storeProviderWrappedKeys(
      {
        blobs: {
          pubkey: parsed.input.pubkey,
          wrappedPrivkey: parsed.input.wrappedPrivkey,
          wrappedPrivkeyNonce: parsed.input.wrappedPrivkeyNonce,
          kekSalt: parsed.input.kekSalt,
        },
      },
      ctx,
    );
    return {
      pubkey_len: out.pubkeyLen,
      wrapped_privkey_len: out.wrappedPrivkeyLen,
      wrapped_privkey_nonce_len: out.wrappedPrivkeyNonceLen,
      kek_salt_len: out.kekSaltLen,
    };
  }

  /**
   * TKT-125n: `POST /api/v1/auth/identity` — return the caller's own
   * tenant users-row id from Core (`ReadCallerIdentity`) as `{user_id}`.
   * Thin-proxy: boundary validation only (400 — the body must be
   * empty), identity is the bearer credential (Core resolves the
   * tenant from its binding — a denial reads as the generic 401), the
   * id is forwarded verbatim (never derived/logged), Core down
   * surfaces as generic 503 `upstream_unavailable`.
   */
  @Public()
  @Post('identity')
  @HttpCode(200)
  async identity(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseIdentityBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const out = await this.auth.readCallerIdentity(ctx);
    return { user_id: out.userId };
  }

  /**
   * TKT-207x: `POST /api/v1/auth/join-ticket` — mint a wave-1 join ticket
   * via Core `IssueSessionTicket` and return `{ticket, expires_at}`
   * unchanged in shape. Authenticated route (2026-11-05 ruling, option
   * (b)): this handler is NOT `@Public()` — the gateway `AuthMiddleware`
   * verifies the bearer pre-handler (RS256 pubkey verification via
   * Valkey, with HS256 fallback in unarmed mode) because
   * `/api/v1/auth/join-ticket` is absent from its `publicPaths`. The backend method itself holds no join-ticket key and
   * verifies nothing; it forwards the bearer opaquely as gRPC metadata and
   * Core re-validates the mint. Thin-proxy: boundary validation only
   * (400 — `{room_id, peer_id}` only, never a tenant), the bearer rides
   * the non-cookie `Authorization: Bearer *** header and is forwarded
   * opaquely as gRPC metadata (never interpreted/logged/echoed). Before
   * any Core call, the fail-closed `Origin` allowlist (same
   * `CORS_ORIGIN` parse as `main.ts:40`) drops absent/non-allowlisted
   * callers with no Core call. Core refusal or hop failure errors with no
   * ticket returned.
   */
  @Post('join-ticket')
  @HttpCode(200)
  async joinTicket(
    @Body() body: unknown,
    @Req() req: Request,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('origin') origin?: string,
  ): Promise<Record<string, unknown>> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    if (!origin || !mintAllowedOrigins().includes(origin)) {
      this.fail(
        'origin_not_allowed',
        'Origin not allowed',
        requestId,
        HttpStatus.FORBIDDEN,
      );
    }
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const parsed = parseJoinTicketBody(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const out = await this.auth.issueSessionTicket(parsed.input, ctx, req);
    return { ticket: out.ticket, expires_at: out.expiresAt };
  }

  /**
   * TKT-125v: thin proxy for provider pubkey (auth-mounted alias).
   */
  @Get('provider-pubkey/:providerId')
  @HttpCode(200)
  async providerPubkeyAlias(
    @Param('providerId') providerId: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<{ pubkey: string }> {
    return this.providerPubkey(providerId, requestIdHeader, authorization);
  }

  @Get('providers/:providerId/pubkey')
  @HttpCode(200)
  async providerPubkeyAlias2(
    @Param('providerId') providerId: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<{ pubkey: string }> {
    return this.providerPubkey(providerId, requestIdHeader, authorization);
  }

  private async providerPubkey(
    providerId: string,
    requestIdHeader: string | undefined,
    authorization: string | undefined,
  ): Promise<{ pubkey: string }> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const ctx = authContext(requestId, extractBearerToken(authorization));
    const out = await this.auth.fetchProviderPubkey({ providerId }, ctx);
    return { pubkey: out.pubkey.toString('base64') };
  }
}
