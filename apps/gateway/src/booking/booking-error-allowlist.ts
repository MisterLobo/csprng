import { HttpException, HttpStatus } from '@nestjs/common';

/**
 * Booking-leg error allowlist (TKT-051a AC14, ADR-039 D11/D12/D12a/D12b).
 *
 * The gateway keeps ONE closed, per-leg allowlist. A downstream machine code
 * that is not in this table never reaches the browser as itself: it maps to
 * the generic `upstream_error` / 502 envelope. The five `FORBIDDEN_*` codes
 * fingerprint the rule tree and collapse to ONE browser-visible `forbidden`
 * code; their machine codes stay in the log's `cause` only.
 *
 * The payment refusal has its own collapse rule (D10b(d)): the FOUR
 * attacker-reachable causes — resolver miss, unconfigured verifier, bad
 * signature, malformed tenant hint — are indistinguishable, while the
 * timestamp refusal stays DISTINCT because it is reachable only AFTER a
 * valid signature.
 */

/** Browser-facing error body (no downstream detail, no oracle). */
export interface BrowserErrorEnvelope {
  code: string;
  message: string;
}

/** A closed mapping result: HTTP status + the browser-visible body. */
export interface BrowserError {
  status: number;
  body: BrowserErrorEnvelope;
  /** Present only for the availability leg's fail-closed 429s. */
  retryAfterSeconds?: number;
}

/** The five booking `FORBIDDEN_*` machine codes (ADR-039 D11/D12b). */
export const BOOKING_FORBIDDEN_CODES = [
  'FORBIDDEN_NOT_OWNING_PARTY',
  'FORBIDDEN_ROLE',
  'FORBIDDEN_CROSS_TENANT',
  'FORBIDDEN_TENANT_MISMATCH',
  'FORBIDDEN_ORG_MISMATCH',
] as const;

export type BookingForbiddenCode = (typeof BOOKING_FORBIDDEN_CODES)[number];

/** ONE browser-visible code for every `FORBIDDEN_*` reason. */
export const COLLAPSED_FORBIDDEN: BrowserError = {
  status: HttpStatus.FORBIDDEN,
  body: { code: 'forbidden', message: 'forbidden' },
};

/**
 * The closed booking-leg allowlist. Every entry is a row of ADR-039 D11's
 * booking table that the browser branches on; anything else is generic.
 */
export const BOOKING_ALLOWLIST: Readonly<Record<string, BrowserError>> = {
  AUTH_REQUIRED: {
    status: HttpStatus.UNAUTHORIZED,
    body: {
      code: 'authentication_required',
      message: 'authentication required',
    },
  },
  BOOKING_NOT_FOUND: {
    status: HttpStatus.NOT_FOUND,
    body: { code: 'booking_not_found', message: 'booking not found' },
  },
  IDEMPOTENCY_KEY_CONFLICT: {
    status: HttpStatus.CONFLICT,
    body: {
      code: 'idempotency_key_conflict',
      message: 'idempotency key is already in use',
    },
  },
  ILLEGAL_TRANSITION: {
    status: HttpStatus.CONFLICT,
    body: { code: 'illegal_transition', message: 'illegal booking transition' },
  },
  SLOT_UNAVAILABLE: {
    status: HttpStatus.CONFLICT,
    body: { code: 'slot_unavailable', message: 'slot unavailable' },
  },
  IDEMPOTENCY_KEY_NOT_OPAQUE: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: {
      code: 'idempotency_key_not_opaque',
      message: 'idempotency key is not opaque',
    },
  },
  VALIDATION_FAILED: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'validation_failed', message: 'validation failed' },
  },
  PROVIDER_NOT_FOUND: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'provider_not_found', message: 'provider not found' },
  },
  PROVIDER_INACTIVE: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: { code: 'provider_inactive', message: 'provider inactive' },
  },
  DEPOSIT_EXPECTATION_UNKNOWN: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: {
      code: 'deposit_expectation_unknown',
      message: 'deposit expectation unknown',
    },
  },
  PAYMENT_EVENT_UNSUPPORTED: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: {
      code: 'payment_event_unsupported',
      message: 'payment event unsupported',
    },
  },
  PAYMENT_AMOUNT_MISMATCH: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: {
      code: 'payment_amount_mismatch',
      message: 'payment amount mismatch',
    },
  },
  PAYMENT_CURRENCY_MISMATCH: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: {
      code: 'payment_currency_mismatch',
      message: 'payment currency mismatch',
    },
  },
  PAYMENT_EVENT_ID_INVALID: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: {
      code: 'payment_event_id_invalid',
      message: 'payment event id invalid',
    },
  },
  BOOKING_ENVELOPE_UNSUPPORTED: {
    status: HttpStatus.UNPROCESSABLE_ENTITY,
    body: {
      code: 'booking_envelope_unsupported',
      message: 'booking envelope unsupported',
    },
  },
  PAYMENT_SIGNATURE_INVALID: {
    status: HttpStatus.FORBIDDEN,
    body: {
      code: 'payment_signature_invalid',
      message: 'payment signal signature is not valid',
    },
  },
  PAYMENT_TIMESTAMP_OUT_OF_TOLERANCE: {
    status: HttpStatus.FORBIDDEN,
    body: {
      code: 'payment_timestamp_out_of_tolerance',
      message: 'payment signal timestamp is outside the accepted window',
    },
  },
  BOOKING_STORE_UNAVAILABLE: {
    status: HttpStatus.SERVICE_UNAVAILABLE,
    body: {
      code: 'booking_store_unavailable',
      message: 'booking store unavailable',
    },
  },
  BOOKING_READ_AUDIT_UNAVAILABLE: {
    status: HttpStatus.SERVICE_UNAVAILABLE,
    body: {
      code: 'booking_read_audit_unavailable',
      message: 'booking read audit unavailable',
    },
  },
};

/** The generic envelope for any code outside the leg's closed allowlist. */
export const BOOKING_GENERIC_ERROR: BrowserError = {
  status: HttpStatus.BAD_GATEWAY,
  body: { code: 'upstream_error', message: 'upstream error' },
};

/** The FOUR attacker-reachable payment causes (ADR-039 D10b(d)). */
export type PaymentAttackerReachableCase =
  | 'resolver_miss'
  | 'unconfigured_verifier'
  | 'bad_signature'
  | 'malformed_tenant_hint';

/** The ONE browser-visible refusal for all attacker-reachable causes. */
export const PAYMENT_COLLAPSED_REFUSAL: BrowserError = {
  status: HttpStatus.FORBIDDEN,
  body: {
    code: 'payment_signature_invalid',
    message: 'payment signal signature is not valid',
  },
};

/**
 * The timestamp refusal is DISTINCT: it is reachable only after a valid
 * signature, so it is not an attacker-reachable oracle (D10b(d)).
 */
export const PAYMENT_TIMESTAMP_REFUSAL: BrowserError = {
  status: HttpStatus.FORBIDDEN,
  body: {
    code: 'payment_timestamp_out_of_tolerance',
    message: 'payment signal timestamp is outside the accepted window',
  },
};

/**
 * Map a downstream machine code (or a gRPC status message beginning with
 * `"<MACHINE_CODE>: ..."`) onto the booking leg's closed browser envelope.
 * The five forbidden codes collapse; anything unknown is generic.
 */
export function mapBookingMachineCode(
  input: string | undefined | null,
): BrowserError {
  const code = machineCodeOf(input);
  if (!code) return BOOKING_GENERIC_ERROR;
  if ((BOOKING_FORBIDDEN_CODES as readonly string[]).includes(code)) {
    return COLLAPSED_FORBIDDEN;
  }
  return BOOKING_ALLOWLIST[code] ?? BOOKING_GENERIC_ERROR;
}

/**
 * Collapse a payment-leg refusal. The FOUR attacker-reachable causes all
 * return the SAME object; the timestamp refusal keeps its own code/message.
 */
export function mapPaymentRefusal(
  reason: string | undefined | null,
): BrowserError {
  const value = (reason ?? '').toLowerCase();
  if (
    value.includes('timestamp') ||
    value.includes('tolerance') ||
    value.includes('outside the accepted window')
  ) {
    return PAYMENT_TIMESTAMP_REFUSAL;
  }
  return PAYMENT_COLLAPSED_REFUSAL;
}

/** Collapse a thrown webhook failure using the same payment rule. */
export function collapsePaymentFailure(err: unknown): BrowserError {
  const message =
    err instanceof Error ? err.message : typeof err === 'string' ? err : '';
  return mapPaymentRefusal(message);
}

/** Turn a mapped result into a Nest `HttpException`. */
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
  // A bare message (no `:` separator) is not a machine code.
  return input.includes(':') ? head : input.trim();
}
