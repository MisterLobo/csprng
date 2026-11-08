import {
  Inject,
  Injectable,
  Logger,
  Optional,
  type OnModuleDestroy,
} from '@nestjs/common';
import { firstValueFrom, timeout } from 'rxjs';
import type { ClientGrpc } from '@nestjs/microservices';
import {
  AUTH_SERVICE_NAME,
  type AuthServiceClient,
  type MintServiceIdentityResponse,
} from '../proto/csprng/auth/v1/auth';

/**
 * Service-identity token acquisition for `SubmitEvidence` (TKT-293j
 * §3, §6) — the gateway side of the service-identity seam.
 *
 * The gateway fetches the service JWT from the Core
 * `AuthService.MintServiceIdentity` RPC (the §1 `MintServiceIdentity`
 * seam, authz.MintServiceIdentity) over the existing mesh channel at
 * `SubmitEvidence` call time. §6's pinned cache/expiry rule:
 *
 *   - the token is cached in memory only until `exp` minus a safety
 *     margin of `min(30s, 10% of TTL)`;
 *   - at or past `exp - margin` the cached token is discarded and
 *     re-minted on the next call;
 *   - an expired or near-expiry token is NEVER presented, and a stale
 *     credential is NEVER retried with: if no valid token can be
 *     obtained at call time, `getToken()` returns `undefined` and the
 *     call carries no `authorization` metadata (Core denies
 *     `Unauthenticated`) — fail-closed, never stale.
 *
 * A failed mint call is not retried in-band. The token value is never
 * logged (logs carry only `present`/`absent` + issuer + cache state).
 * Unconfigured (no identity env set) also fails closed: `undefined`.
 */

/** ClientsModule token for the Core AuthService gRPC client (mint RPC). */
export const SERVICE_IDENTITY_MINT_CLIENT = 'SERVICE_IDENTITY_MINT_CLIENT';

/** Service-identity mint parameters, read from env in the module. */
export interface ServiceIdentityConfig {
  /** Configured service-identity name (the issuer Core's allowlist expects). */
  issuer: string;
  /** Service subject (opaque deployment-configured identity). */
  subject: string;
  /** Tenant id the minted JWT carries. */
  tenantId: string;
  /** Roles the minted JWT carries. */
  roles: string[];
}

/** Per-call deadline for the mint RPC (fail fast, don't hang callers). */
export const SERVICE_IDENTITY_MINT_DEADLINE_MS = 5000;

interface CachedToken {
  token: string;
  /** Millisecond epoch after which the cached token must not be used. */
  reusableUntilMs: number;
}

/** Parse a JWT's payload WITHOUT verifying it (cache-expiry only — Core verifies). */
function jwtPayload(token: string): { exp?: number; iat?: number } | null {
  const parts = token.split('.');
  if (parts.length !== 3) {
    return null;
  }
  try {
    const json = Buffer.from(parts[1], 'base64url').toString('utf8');
    const parsed: unknown = JSON.parse(json);
    if (typeof parsed !== 'object' || parsed === null) {
      return null;
    }
    const p = parsed as Record<string, unknown>;
    const exp = typeof p.exp === 'number' ? p.exp : undefined;
    const iat = typeof p.iat === 'number' ? p.iat : undefined;
    if (exp === undefined) {
      return null;
    }
    return { exp, iat };
  } catch {
    return null;
  }
}

/**
 * §6 cache rule (pinned): reusable until `exp` minus a safety margin
 * of `min(30s, 10% of TTL)`. Returns the millisecond epoch cutoff, or
 * `null` when the expiry cannot be determined (the caller then mints
 * fresh every call and never caches).
 */
function cacheCutoffMs(token: string, expiresInSeconds: number): number | null {
  const payload = jwtPayload(token);
  let expSeconds: number;
  let ttlSeconds: number | undefined;
  if (payload) {
    expSeconds = payload.exp as number;
    ttlSeconds =
      payload.iat !== undefined ? expSeconds - payload.iat : undefined;
  } else if (expiresInSeconds > 0) {
    // Fallback: derive expiry from the minter-reported lifetime.
    expSeconds = Math.floor(Date.now() / 1000) + expiresInSeconds;
    ttlSeconds = expiresInSeconds;
  } else {
    return null;
  }
  if (ttlSeconds === undefined || ttlSeconds <= 0) {
    // No usable TTL: never cache (mint fresh every call).
    return null;
  }
  const marginSeconds = Math.min(30, 0.1 * ttlSeconds);
  return (expSeconds - marginSeconds) * 1000;
}

@Injectable()
export class ServiceIdentityProvider implements OnModuleDestroy {
  private readonly logger = new Logger(ServiceIdentityProvider.name);
  private readonly auth!: AuthServiceClient;
  private cache: CachedToken | null = null;
  private inflight: Promise<string | undefined> | null = null;

  constructor(
    @Optional()
    @Inject(SERVICE_IDENTITY_MINT_CLIENT)
    private readonly mintClient: ClientGrpc | null,
    private readonly config: ServiceIdentityConfig,
  ) {
    if (mintClient) {
      this.auth = mintClient.getService<AuthServiceClient>(AUTH_SERVICE_NAME);
    }
  }

  onModuleDestroy(): void {
    try {
      (this.mintClient as unknown as { close?: () => void } | null)?.close?.();
    } catch {
      // Client teardown is best-effort; shutdown must not throw.
    }
  }

  /**
   * Resolve the service token for one `SubmitEvidence` call, per the
   * §6 pinned rule. Returns the cached token while reusable,
   * otherwise mints fresh. Returns `undefined` whenever no valid
   * token can be obtained (unconfigured, mint failure, unparseable
   * response) — the call then carries no `authorization` metadata
   * and Core denies `Unauthenticated`. Never retries stale.
   */
  async getToken(): Promise<string | undefined> {
    if (!this.isConfigured()) {
      return undefined;
    }
    const now = Date.now();
    if (this.cache && now < this.cache.reusableUntilMs) {
      return this.cache.token;
    }
    if (this.cache) {
      // At/past the cutoff: discard — never present, never retry stale.
      this.cache = null;
    }
    if (this.inflight) {
      return this.inflight;
    }
    this.inflight = this.mint().finally(() => {
      this.inflight = null;
    });
    return this.inflight;
  }

  private isConfigured(): boolean {
    const c = this.config;
    return (
      c.issuer.trim() !== '' &&
      c.subject.trim() !== '' &&
      c.tenantId.trim() !== '' &&
      c.roles.length > 0 &&
      this.auth !== undefined
    );
  }

  private async mint(): Promise<string | undefined> {
    if (!this.auth) {
      return undefined;
    }
    let response: MintServiceIdentityResponse;
    try {
      response = await firstValueFrom(
        this.auth
          .mintServiceIdentity({
            issuer: this.config.issuer,
            subject: this.config.subject,
            tenantId: this.config.tenantId,
            roles: [...this.config.roles],
          })
          .pipe(timeout({ each: SERVICE_IDENTITY_MINT_DEADLINE_MS })),
      );
    } catch {
      // Fail-closed: a failed mint call is not retried in-band and
      // never falls back to a stale cached token.
      this.logger.warn('service identity mint failed; presenting no token');
      return undefined;
    }
    const token = Buffer.from(response.token).toString('utf8').trim();
    if (token === '') {
      this.logger.warn('service identity mint returned an empty token');
      return undefined;
    }
    const cutoff = cacheCutoffMs(token, response.expiresIn);
    if (cutoff !== null) {
      if (cutoff <= Date.now()) {
        // Known-expired or within the safety margin already: never
        // presented, never retried with (§6).
        this.logger.warn(
          'service identity mint returned an expired or near-expiry token; presenting no token',
        );
        return undefined;
      }
      this.cache = { token, reusableUntilMs: cutoff };
    }
    // Expiry undeterminable (cutoff null): presented once, never cached.
    return token;
  }
}
