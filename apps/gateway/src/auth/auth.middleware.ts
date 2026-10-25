import { Injectable, Logger } from '@nestjs/common';
import type { Request, Response, NextFunction } from 'express';
import Redis, { RedisOptions } from 'ioredis';
import * as jwt from 'jsonwebtoken';
import { readFileSync, existsSync } from 'node:fs';
import { randomUUID } from 'node:crypto';

const logger = new Logger('AuthMiddleware');

export async function verifyBearerViaValkey(
  bearerToken: string | undefined,
  redisUrl: string,
): Promise<{ verified: boolean; cause?: string }> {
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
      const pubkeyPem = await redis.get('core:pubkey');
      if (
        !pubkeyPem ||
        typeof pubkeyPem !== 'string' ||
        pubkeyPem.trim().length === 0
      ) {
        return { verified: false, cause: 'missing pubkey' };
      }

      try {
        jwt.verify(bearerToken, pubkeyPem, { algorithms: ['RS256'] });
        return { verified: true };
      } catch (err) {
        logger.warn(
          `RS256 verify failed: ${err instanceof Error ? err.message : String(err)}`,
        );
        return { verified: false, cause: 'invalid token' };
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
    // decorator. Fall back to path-based exemption for public auth routes.
    const publicPaths = [
      '/api/v1/auth/login',
      '/api/v1/auth/enroll',
      '/api/v1/auth/validate',
      '/api/v1/auth/logout',
      '/api/v1/auth/refresh',
      '/api/v1/auth/wrapped-keys',
      '/api/v1/auth/identity',
    ];
    const isPublic = publicPaths.includes(req.path);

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
        succeed();
        return;
      }

      // HS256 fallback only when mint transit is NOT armed
      const mintTransit = process.env.CSPRNG_MINT_TRANSIT === '1';
      if (!mintTransit && jwtSecret) {
        try {
          jwt.verify(bearerToken ?? '', jwtSecret, { algorithms: ['HS256'] });
          succeed();
          return;
        } catch {
          // fall through to fail-closed below
        }
      }

      const requestId =
        typeof req.headers['x-request-id'] === 'string'
          ? req.headers['x-request-id']
          : randomUUID();
      this.logger.warn(
        `auth denied: ${result.cause ?? 'unknown'} request_id=${requestId}`,
      );
      res.status(401).json({
        code: 'invalid_or_expired',
        message: 'Authentication failed',
        request_id: requestId,
      });
    })();
  }
}
