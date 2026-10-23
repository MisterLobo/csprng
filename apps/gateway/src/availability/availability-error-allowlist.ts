import { HttpException, HttpStatus } from '@nestjs/common';

/**
 * Availability-leg error allowlist (TKT-051a AC14, ADR-039 D11/D12/D12a).
 *
 * This is a SEPARATE closed set from the booking leg: a code the availability
 * domain never emits must not become browser-visible just because the
 * booking leg knows it, and a slots refusal (including the fail-closed 429
 * limiter) must never collapse to a generic 502 the browser would retry into.
 * The two 429s carry the domain's `Retry-After` (D11).
 */

export interface BrowserErrorEnvelope {
  code: string;
  message: string;
}

export interface BrowserError {
  status: number;
  body: BrowserErrorEnvelope;
  /** Present only for the availability leg's fail-closed 429s. */
  retryAfterSeconds?: number;
}

/** The domain's `RetryAfterSeconds` constant (`availability/ports.go:57`). */
export const AVAILABILITY_RETRY_AFTER_SECONDS = 60;

/** ONE browser-visible code for the availability leg's generic `FORBIDDEN`. */
export const AVAILABILITY_FORBIDDEN: BrowserError = {
  status: HttpStatus.FORBIDDEN,
  body: { code: 'forbidden', message: 'forbidden' },
};

/** The closed availability-leg allowlist (the D11 availability rows). */
export const AVAILABILITY_ALLOWLIST: Readonly<Record<string, BrowserError>> = {
  AUTH_REQUIRED: {
    status: HttpStatus.UNAUTHORIZED,
    body: {
      code: 'authentication_required',
      message: 'authentication required',
    },
  },
  INVALID_WINDOW: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'invalid_window', message: 'invalid window' },
  },
  INVALID_DATE: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'invalid_date', message: 'invalid date' },
  },
  INVALID_PAGE_SIZE: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'invalid_page_size', message: 'invalid page size' },
  },
  PAGE_TOO_LARGE: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'page_too_large', message: 'page too large' },
  },
  PROVIDER_REQUIRED: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'provider_required', message: 'provider required' },
  },
  PROVIDER_TIMEZONE_INVALID: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: {
      code: 'provider_timezone_invalid',
      message: 'provider timezone invalid',
    },
  },
  UNKNOWN_PARAM: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'unknown_param', message: 'unknown parameter' },
  },
  WINDOW_TOO_WIDE: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'window_too_wide', message: 'window too wide' },
  },
  INVALID_CURSOR: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'invalid_cursor', message: 'invalid cursor' },
  },
  RATE_LIMITED: {
    status: HttpStatus.TOO_MANY_REQUESTS,
    body: { code: 'rate_limited', message: 'rate limited' },
    retryAfterSeconds: AVAILABILITY_RETRY_AFTER_SECONDS,
  },
  RATE_LIMIT_UNAVAILABLE: {
    status: HttpStatus.TOO_MANY_REQUESTS,
    body: { code: 'rate_limit_unavailable', message: 'rate limit unavailable' },
    retryAfterSeconds: AVAILABILITY_RETRY_AFTER_SECONDS,
  },
  FORBIDDEN: AVAILABILITY_FORBIDDEN,
  AVAILABILITY_UNAVAILABLE: {
    status: HttpStatus.SERVICE_UNAVAILABLE,
    body: {
      code: 'availability_unavailable',
      message: 'availability unavailable',
    },
  },
};

/** The generic envelope for any code outside the availability allowlist. */
export const AVAILABILITY_GENERIC_ERROR: BrowserError = {
  status: HttpStatus.BAD_GATEWAY,
  body: { code: 'upstream_error', message: 'upstream error' },
};

/** Map a downstream machine code onto the availability leg's envelope. */
export function mapAvailabilityMachineCode(
  input: string | undefined | null,
): BrowserError {
  const code = machineCodeOf(input);
  if (!code) return AVAILABILITY_GENERIC_ERROR;
  return AVAILABILITY_ALLOWLIST[code] ?? AVAILABILITY_GENERIC_ERROR;
}

/**
 * Turn a mapped result into a Nest `HttpException`. Callers that need the
 * fail-closed 429's `Retry-After` read `retryAfterSeconds` from the mapped
 * result and set the response header at the edge.
 */
export function toHttpException(error: BrowserError): HttpException {
  return new HttpException(error.body, error.status);
}

/** Extract the machine code that leads a `"<CODE>: <message>"` string. */
export function machineCodeOf(
  input: string | undefined | null,
): string | undefined {
  if (!input) return undefined;
  const head = input.split(':', 1)[0]?.trim();
  if (!head) return undefined;
  return input.includes(':') ? head : input.trim();
}
