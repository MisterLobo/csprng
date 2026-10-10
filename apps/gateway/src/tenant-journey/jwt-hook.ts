import { Logger } from '@nestjs/common';

/**
 * JWT validation hook point (TKT-049 gateway slice).
 *
 * TODO(TKT-049-step-2): no gateway auth pattern exists yet — there is no
 * JWT middleware, guard, or session reader anywhere under
 * `apps/gateway/src`. When the TKT-052 JWT-claims middleware lands, replace
 * `extractBearerToken` passthrough with real verification (two-source rule
 * per TKT-049 ticket notes) and enforce authentication on the mutating
 * `/v1/tenants*` routes; keep `GET /v1/slugs/{slug}/available` public
 * (fail-fast UX per ADR-011) behind rate limiting. Until then this hook only
 * extracts the bearer token (if present) so it can be forwarded as backend
 * call metadata and logged (presence only, never the token value).
 */

const logger = new Logger('TenantJourneyAuth');

/** Caller identity resolved at the boundary (placeholder shape). */
export interface CallerContext {
  /** Raw bearer token, if the caller sent one. Never logged. */
  bearerToken: string | undefined;
  /** True when an `Authorization: Bearer …` header was present. */
  hasCredentials: boolean;
}

/** Extract the bearer token from an `Authorization` header value. */
export function extractBearerToken(
  authorizationHeader: string | undefined,
): CallerContext {
  if (!authorizationHeader) {
    return { bearerToken: undefined, hasCredentials: false };
  }
  const match = /^Bearer (.+)$/.exec(authorizationHeader.trim());
  if (!match) {
    logger.warn('Malformed Authorization header (expected "Bearer <token>")');
    return { bearerToken: undefined, hasCredentials: false };
  }
  // TODO(TKT-049-step-2): verify the JWT here (TKT-052 claims middleware);
  // today the token is only forwarded, never trusted for authorization.
  return { bearerToken: match[1], hasCredentials: true };
}

/**
 * TKT-125o: read the caller's tenant users-row id (`sub`) out of a
 * presented Core JWT, server-side.
 *
 * TRANSCRIPTION, NOT VERIFICATION. The Gateway holds no signing key and
 * Core is the sole JWT authority (ADR-017 §0/§3) — this reads the `sub`
 * claim off the presented credential so the outbound request can address
 * the caller's own row, and Core re-validates the token and cross-checks
 * the subject on arrival (the store leg's precedent, TKT-125k). A forged
 * or foreign `sub` therefore buys nothing: it can only name a row inside
 * a token Core already refuses to validate.
 *
 * The value is NEVER taken from the request body (a client-carried
 * literal) and never derived from anything the caller chooses — it comes
 * from the credential the caller itself presented, so it cannot address
 * another tenant's row.
 *
 * Fail-closed: an absent bearer, a non-JWT-shaped value, or a payload
 * with no string `sub` yields `undefined`, and the caller leg must treat
 * that as the generic denial (no oracle about which of those it was).
 * Never logs the token, and never logs the id.
 */
export function readCallerSubject(
  bearerToken: string | undefined,
): string | undefined {
  if (!bearerToken) return undefined;
  const segments = bearerToken.split('.');
  if (segments.length !== 3) return undefined;
  const payload = segments[1];
  if (!payload) return undefined;
  let claims: unknown;
  try {
    claims = JSON.parse(Buffer.from(payload, 'base64url').toString('utf8'));
  } catch {
    return undefined;
  }
  if (typeof claims !== 'object' || claims === null) return undefined;
  const sub = (claims as Record<string, unknown>)['sub'];
  return typeof sub === 'string' && sub.length > 0 ? sub : undefined;
}
