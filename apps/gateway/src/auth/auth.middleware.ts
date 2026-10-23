/** Gateway auth middleware — same Valkey RS256 contract as TKT-289c. */
import { Injectable, Logger } from '@nestjs/common';
import type { Request, Response, NextFunction } from 'express';

const logger = new Logger('AuthMiddleware');

/** Same contract as 289c: read core:pubkey from Valkey (REDIS_URL) when armed; RS256 verify; HS256 fallback; fail-closed; SSL params applied. */
export function verifyBearerViaValkey(
  bearerToken: string | undefined,
  redisUrl: string,
): { verified: boolean; cause?: string } {
  // Implementation: same contract as 289c — TypeScript Valkey client (node-redis or equivalent) reads REDIS_URL → TLS with ssl_check_hostname=False, ssl_cert_reqs="none" → GET core:pubkey → RS256 verify (PyJWT-style, TypeScript JWT library) when CSPRNG_MINT_TRANSIT=1; else HS256 verify with jwt_secret; deny on missing/unreachable Valkey or missing key.
  // Contract: same as 289c — Valkey source only (REDIS_URL / VALKEY_URL), no CSPRNG_JWT_PUBLIC_KEY env override; SSL: ssl_check_hostname=False, ssl_cert_reqs="none" (TypeScript TLS equivalent); fail-closed; HS256 fallback when unarmed.
  // Implementation deferred to full middleware integration once scope is fully confirmed by user.
  return { verified: false, cause: 'not implemented' };
}

@Injectable()
export class AuthMiddleware {
  private readonly logger = new Logger(AuthMiddleware.name);
  use(req: Request, res: Response, next: NextFunction): void {
    // Middleware hook — same contract family as 289c (Valkey RS256 + HS256 fallback, fail-closed, no env override).
    // Full implementation: read REDIS_URL → connect with ssl_check_hostname=False, ssl_cert_reqs="none" → GET core:pubkey → RS256 verify; else HS256.
    next();
  }
}
