import {
  HttpStatus,
  Injectable,
  Logger,
  type NestMiddleware,
} from '@nestjs/common';
import type { NextFunction, Request, Response } from 'express';
import { randomUUID } from 'node:crypto';

/**
 * Oracle deprecation middleware (TKT-277i).
 *
 * The gateway's legacy tenant journey oracle is being retired. This module is
 * its LIFECYCLE responder, and it lives OUTSIDE the oracle's own module on
 * purpose: it must stay committable while the oracle is frozen, and it must
 * survive the oracle's eventual deletion — so it reproduces the frozen error
 * envelope shape INLINE and imports nothing from the oracle.
 *
 * What it does:
 * - Every request that hits an oracle route is logged with a WARNING that
 *   carries the machine-greppable token `ORACLE_DEPRECATION`, so the old
 *   path's traffic is countable while the new home is built.
 * - Once `CSPRNG_ORACLE_RETIRED` is switched ON, the very same requests are
 *   answered 410 Gone with the frozen envelope shape and the lifecycle code
 *   `oracle_deprecated`, and they are NEVER forwarded to the oracle.
 *
 * What it does NOT do: it never touches the oracle. It inspects the request
 * and nothing else — no controller, no service, no DTO, no byte of the
 * oracle's own code.
 *
 * The switch is read PER REQUEST (never cached at module load), so a flip
 * takes effect without a rebuild, and it DEFAULTS OFF.
 */

/** The switch that retires the oracle. Read per request; OFF by default. */
export const ORACLE_RETIRED_ENV = 'CSPRNG_ORACLE_RETIRED';

/** The machine-greppable token every oracle request is logged with. */
export const ORACLE_DEPRECATION_TOKEN = 'ORACLE_DEPRECATION';

/** The lifecycle code a retired oracle answers with. */
export const ORACLE_DEPRECATED_CODE = 'oracle_deprecated';

/**
 * The frozen error envelope shape, reproduced INLINE.
 *
 * The oracle's own DTO module is frozen and must not be edited, and this
 * responder must outlive the oracle — so it declares the three-field shape
 * itself rather than importing it. The two shapes are compared field by
 * field by the path-preservation proof, not by a shared import.
 */
export interface ErrorEnvelope {
  code: string;
  message: string;
  request_id?: string;
}

/**
 * The deprecation message. It names the replacement (the admin surface) and
 * the retirement, and carries NO internal detail — no internal path, no
 * host, no backend, no upstream status.
 */
export const ORACLE_DEPRECATION_MESSAGE =
  'This tenant journey endpoint has been retired. Use the admin surface for tenant onboarding.';

/**
 * The route pattern the responder is registered on.
 *
 * Deliberately BROAD: the responder decides which requests are oracle
 * requests, so the registration does not depend on the oracle's route table
 * and keeps working when the oracle is eventually deleted.
 *
 * `{*path}` is the wildcard syntax of path-to-regexp v8, which is what the
 * gateway's Express 5 uses (`apps/gateway/package.json` pins `express@^5`).
 * Registering the plain `'*'` instead would make NestJS auto-convert it to
 * the same pattern and log a boot-time warning about the conversion.
 */
export const ORACLE_DEPRECATION_ROUTE = '{*path}';

/**
 * The oracle's route segments. The oracle is served under the gateway's `api`
 * global prefix, so its paths look like `/api/v1/tenants…` and
 * `/api/v1/slugs…`. The RULE is anchored on the `/v1/<segment>` pair, so the
 * matcher is indifferent to the prefix — and every other route (`v1/auth`,
 * `v1/discovery`, `v1/audit`, the platform probes) is left alone.
 */
const ORACLE_ROUTE_RE = /(?:^|\/)v1\/(?:tenants|slugs)(?:\/|$)/;

/** The first non-empty string among the candidates, or `''`. */
function firstString(...candidates: unknown[]): string {
  for (const candidate of candidates) {
    if (typeof candidate === 'string' && candidate.length > 0) {
      return candidate;
    }
  }
  return '';
}

/**
 * The request's path, WITHOUT the query string. The query string is dropped
 * on purpose: it can carry a credential, and neither the log line nor the
 * route match may ever see one.
 */
export function requestPath(req: Request): string {
  const raw = firstString(req.originalUrl, req.url);
  const cut = raw.indexOf('?');
  const path = cut >= 0 ? raw.slice(0, cut) : raw;
  return path.length > 0 ? path : '/';
}

/**
 * The request id, resolved exactly as the oracle resolves it: the
 * `x-request-id` header when it is present and non-empty (trimmed), else a
 * fresh `randomUUID()`.
 */
export function resolveRequestId(req: Request): string {
  const header = req.headers?.['x-request-id'];
  const raw = Array.isArray(header) ? header[0] : header;
  const trimmed = typeof raw === 'string' ? raw.trim() : '';
  return trimmed.length > 0 ? trimmed : randomUUID();
}

/**
 * True when the retirement switch is ON. The value `1` or `true`
 * (case-insensitive, surrounding whitespace ignored) means RETIRED; anything
 * else — including the variable being unset — means SERVING. Default OFF.
 */
export function isOracleRetired(env: NodeJS.ProcessEnv = process.env): boolean {
  const raw = env[ORACLE_RETIRED_ENV];
  if (typeof raw !== 'string') {
    return false;
  }
  const normalized = raw.trim().toLowerCase();
  return normalized === '1' || normalized === 'true';
}

/** True when the request targets one of the oracle's routes. */
export function isOracleRequest(path: string): boolean {
  return ORACLE_ROUTE_RE.test(path);
}

/**
 * The oracle's lifecycle responder.
 *
 * Registered for every request under the gateway's global prefix; it warns
 * on the oracle's requests and short-circuits them once the oracle is
 * retired. It never calls into the oracle.
 */
@Injectable()
export class OracleDeprecationMiddleware implements NestMiddleware {
  private readonly logger = new Logger(OracleDeprecationMiddleware.name);

  use(req: Request, res: Response, next: NextFunction): void {
    const path = requestPath(req);
    if (!isOracleRequest(path)) {
      next();
      return;
    }

    // The switch is read per request, so a flip needs no rebuild.
    const retired = isOracleRetired();
    const requestId = resolveRequestId(req);

    // The line is built from the method, the path, the request id and the
    // switch state ONLY — never from a header, a body or a credential.
    this.logger.warn(
      `${ORACLE_DEPRECATION_TOKEN} method=${req.method} path=${path} ` +
        `request_id=${requestId} retired=${retired}`,
    );

    if (!retired) {
      // Still serving: the oracle answers this request as it always did.
      next();
      return;
    }

    // Retired: the request is NOT forwarded to the oracle.
    const body: ErrorEnvelope = {
      code: ORACLE_DEPRECATED_CODE,
      message: ORACLE_DEPRECATION_MESSAGE,
      request_id: requestId,
    };
    res.status(HttpStatus.GONE).json(body);
  }
}
