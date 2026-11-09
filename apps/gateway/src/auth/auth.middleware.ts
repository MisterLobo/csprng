import { Injectable, Logger } from '@nestjs/common';
import type { Request, Response, NextFunction } from 'express';
import Redis, { RedisOptions } from 'ioredis';
import * as jwt from 'jsonwebtoken';
import { readFileSync, existsSync } from 'node:fs';
import { randomUUID } from 'node:crypto';

const logger = new Logger('AuthMiddleware');

const BOOTSTRAP_KID = 'bootstrap-phase1-hs256';
const CORE_KID = 'phase1-hs256';
const BOOTSTRAP_AUDIENCE = 'csprng-bootstrap';
const BOOTSTRAP_PURPOSE = 'tenant-bootstrap';

/**
 * Read the (unverified) JOSE header `kid` of a bearer token. The kid is
 * only used to select which cached public key verifies the signature —
 * verification always follows against a server-cached SPKI PEM, so a forged
 * kid can at most pick the wrong key and fail verification.
 */
function tokenKid(bearerToken: string | undefined): string | undefined {
  if (!bearerToken) return undefined;
  try {
    const decoded = jwt.decode(bearerToken, { complete: true });
    const kid = decoded?.header?.kid;
    return typeof kid === 'string' ? kid : undefined;
  } catch {
    return undefined;
  }
}

/**
 * Wizard / tenant-journey own-row routes on which a bootstrap credential
 * is accepted (TKT-080 own-row set, TKT-310 route scoping, plus the
 * reopened own-row GET reads). Matched against the normalised `req.path`
 * form the middleware sees (`/api/v1/...`, the same form `publicPaths`
 * uses). Bootstrap tokens on any other route get the generic 401 — no
 * distinct denial that would let a caller enumerate which routes accept
 * bootstrap credentials.
 */
function isBootstrapWizardRoute(method: string, path: string): boolean {
  const m = method.toUpperCase();
  if (m === 'POST' && path === '/api/v1/tenants') return true;
  if (m === 'PATCH' && /^\/api\/v1\/tenants\/[^/]+$/.test(path)) return true;
  if (m === 'POST' && /^\/api\/v1\/tenants\/[^/]+\/complete$/.test(path))
    return true;
  if (m === 'POST' && /^\/api\/v1\/tenants\/[^/]+\/retry$/.test(path))
    return true;
  if (m === 'POST' && /^\/api\/v1\/tenants\/[^/]+\/invitations$/.test(path))
    return true;
  if (m === 'GET' && /^\/api\/v1\/tenants\/[^/]+$/.test(path)) return true;
  if (m === 'GET' && /^\/api\/v1\/tenants\/[^/]+\/status$/.test(path))
    return true;
  if (m === 'GET' && /^\/api\/v1\/tenants\/[^/]+\/invitations$/.test(path))
    return true;
  return false;
}

export async function verifyBearerViaValkey(
  bearerToken: string | undefined,
  redisUrl: string,
): Promise<{ verified: boolean; cause?: string; bootstrap?: boolean }> {
  if (!bearerToken || bearerToken.trim().length === 0) {
    return { verified: false, cause: 'missing token' };
  }

  const mintTransit = process.env.CSPRNG_MINT_TRANSIT === '1';

  if (mintTransit) {
    const tlsOptions: RedisOptions['tls'] = { rejectUnauthorized: false };
    const caPath = process.env.VALKEY_TLS_CA;
    if (caPath && existsSync(caPath)) {
      try {
        const ca = readFileSync(caPath);
        tlsOptions.ca = [ca];
      } catch (err) {
        logger.warn(
          `failed to load VALKEY_TLS_CA: ${err instanceof Error ? err.message : String(err)}`,
        );
      }
    }

    let redis: Redis;
    try {
      redis = new Redis(redisUrl, { tls: tlsOptions });
    } catch (err) {
      logger.warn(
        `Valkey connection failed: ${err instanceof Error ? err.message : String(err)}`,
      );
      return { verified: false, cause: 'valkey unreachable' };
    }

    try {
      const kid = tokenKid(bearerToken);
      const isBootstrap = kid === BOOTSTRAP_KID;
      if (!isBootstrap && kid !== CORE_KID) {
        return { verified: false, cause: 'invalid token' };
      }
      const cacheKey = isBootstrap ? 'core:pubkey-bootstrap' : 'core:pubkey';
      const pubkeyPem = await redis.get(cacheKey);
      if (
        !pubkeyPem ||
        typeof pubkeyPem !== 'string' ||
        pubkeyPem.trim().length === 0
      ) {
        return { verified: false, cause: 'missing pubkey' };
      }

      try {
        if (isBootstrap) {
          const payload = jwt.verify(bearerToken, pubkeyPem, {
            algorithms: ['RS256'],
            audience: BOOTSTRAP_AUDIENCE,
          }) as { purpose?: unknown };
          if (payload.purpose !== BOOTSTRAP_PURPOSE) {
            return { verified: false, cause: 'invalid token', bootstrap: true };
          }
        } else {
          jwt.verify(bearerToken, pubkeyPem, { algorithms: ['RS256'] });
        }
        return { verified: true, bootstrap: isBootstrap };
      } catch (err) {
        logger.warn(
          `RS256 verify failed: ${err instanceof Error ? err.message : String(err)}`,
        );
        return {
          verified: false,
          cause: 'invalid token',
          bootstrap: isBootstrap,
        };
      }
    } catch (err) {
      logger.warn(
        `Valkey GET failed: ${err instanceof Error ? err.message : String(err)}`,
      );
      return { verified: false, cause: 'valkey error' };
    } finally {
      redis.disconnect();
    }
  }

  return { verified: false, cause: 'not_armed' };
}

@Injectable()
export class AuthMiddleware {
  private readonly logger = new Logger(AuthMiddleware.name);

  use(req: Request, res: Response, next: NextFunction): void {
    // Middleware runs before routing; Reflector can't access the controller
    // decorator. Fall back to path-based exemption for public auth routes
    // and for the no-token solo provider-join intake evidence route
    // (GET+POST, auth: none by design, TKT-050a).
    const publicPaths = [
      '/api/v1/auth/login',
      '/api/v1/auth/enroll',
      '/api/v1/auth/validate',
      '/api/v1/auth/logout',
      '/api/v1/auth/refresh',
      '/api/v1/auth/wrapped-keys',
      '/api/v1/auth/identity',
      '/api/v1/providers/join/evidence',
    ];
    // TKT-331j wave-2 transport: the token-scoped context GET and
    // decline POST are anonymous (token-is-credential — the URL
    // token is the credential, no bearer exists to verify).
    // publicPaths is exact-match, so the token-bearing shapes are
    // matched here — context is the bare token path, decline its
    // `/decline` suffix. Accept is NOT exempt (TKT-331i pins its
    // session gate on the redemption route), and profile paths get
    // NO entry: the anonymous caller is refused at the proxy
    // already, and a public profile entry would expose an
    // authenticated read/write.
    const invitationsPublic =
      /^\/api\/v1\/invitations\/[^/]+$/.test(req.path) ||
      /^\/api\/v1\/invitations\/[^/]+\/decline$/.test(req.path);
    const isPublic = publicPaths.includes(req.path) || invitationsPublic;

    if (isPublic) {
      next();
      return;
    }

    const authHeader = req.headers.authorization;
    let bearerToken: string | undefined;
    if (typeof authHeader === 'string') {
      const match = /^Bearer\s+(.+)$/i.exec(authHeader.trim());
      bearerToken = match?.[1];
    }

    const redisUrl = process.env.REDIS_URL ?? process.env.VALKEY_URL;
    const jwtSecret = process.env.JWT_SECRET ?? '';

    if (!redisUrl) {
      const requestId =
        typeof req.headers['x-request-id'] === 'string'
          ? req.headers['x-request-id']
          : randomUUID();
      this.logger.warn(
        `auth denied: missing redis url request_id=${requestId}`,
      );
      res.status(401).json({
        code: 'invalid_or_expired',
        message: 'Authentication failed',
        request_id: requestId,
      });
      return;
    }

    (async () => {
      const result = await verifyBearerViaValkey(bearerToken, redisUrl);
      let denialCause = result.cause;
      const succeed = () => {
        // Resolve the consumer identity from the verified bearer (TKT-155b bug 4):
        // the booking leg reads `x-consumer-id`, and the browser cannot mint
        // it (it never holds the JWT). Decode the (already verified) token
        // payload without re-verifying and stamp the subject onto the request.
        if (bearerToken && !req.headers['x-consumer-id']) {
          try {
            const decoded = jwt.decode(bearerToken) as { sub?: unknown } | null;
            const sub =
              typeof decoded?.sub === 'string' ? decoded.sub : undefined;
            if (sub) {
              (req.headers as Record<string, string>)['x-consumer-id'] = sub;
            }
          } catch {
            // leave unset — downstream fails closed
          }
        }
        next();
      };
      if (result.verified) {
        // Bootstrap credentials are accepted only on the wizard own-row
        // write routes; anywhere else they get the generic 401 below —
        // no HS256 fallback either (the bootstrap kid is excluded from
        // it categorically, armed or not).
        if (!result.bootstrap || isBootstrapWizardRoute(req.method, req.path)) {
          succeed();
          return;
        }
        // Verified bootstrap credential on a non-wizard route: denied
        // with the same generic cause as any invalid token.
        denialCause = 'invalid token';
      } else {
        // HS256 fallback only when mint transit is NOT armed, and never
        // for the bootstrap kid (ADR-037: no HS256 residual for any
        // Core-minted token, including the founder-bootstrap credential).
        const mintTransit = process.env.CSPRNG_MINT_TRANSIT === '1';
        if (
          !mintTransit &&
          jwtSecret &&
          tokenKid(bearerToken) !== BOOTSTRAP_KID
        ) {
          try {
            jwt.verify(bearerToken ?? '', jwtSecret, {
              algorithms: ['HS256'],
            });
            succeed();
            return;
          } catch {
            // fall through to fail-closed below
          }
        }
      }

      const requestId =
        typeof req.headers['x-request-id'] === 'string'
          ? req.headers['x-request-id']
          : randomUUID();
      this.logger.warn(
        `auth denied: ${denialCause ?? 'unknown'} request_id=${requestId}`,
      );
      res.status(401).json({
        code: 'invalid_or_expired',
        message: 'Authentication failed',
        request_id: requestId,
      });
    })();
  }
}
