/**
 * Booking-lane API client — the booking create surface (TKT-125m).
 *
 * OWNERSHIP: this file is the BOOKING journey lane's own client surface. It
 * is deliberately NOT part of `lib/tenant-journey/api.ts` — that file is the
 * FOUNDER (tenant onboarding) journey's surface (TKT-049), and the two
 * journeys are orthogonal. A 2026-10-12 correction (TKT-125m decision log)
 * moved the booking types and `createBooking` out of the founder file and
 * into this one; the founder file is byte-unchanged from its pre-slice state.
 *
 * The gateway is the ONLY backend origin: every path is served under
 * `/api/v1/*` (gateway global `api` prefix + frozen `/v1/*` contract paths).
 * Never call core/signal directly from the browser.
 *
 * No-mock-data rule: every function performs a real fetch. Backend-absent
 * (gateway 503 `upstream_unavailable`, connection refused, non-JSON body)
 * surfaces as a `JourneyApiError` the caller renders honestly — success is
 * never fabricated client-side.
 *
 * TRANSPORT DISCIPLINE — the error class is shared, the discipline body is
 * booking-local. The `JourneyApiError` FOUNDATION that the founder module
 * exports is re-exported below, so the booking lane invents neither an error
 * class nor an origin: every call is same-origin and goes through the
 * `/api/booking` BFF, which reads the durable session cookie server-side.
 * The discipline BODY — `Idempotency-Key` default on POST, the envelope
 * mapping, the no-fabricated-success mapping — is implemented by the
 * booking-local `bookingRequest()` below, because the founder module's
 * `request()` is MODULE-PRIVATE and exporting it would mean editing that
 * lane's file. The duplication is the accepted cost, recorded with its
 * reasoning in `docs/tickets/TKT-125m-booking-ephemeral-dhke-wiring.md`.
 */

import {
  JourneyApiError,
  type ErrorEnvelope,
  type RequestOptions,
} from '../tenant-journey/api';
import { mintIdempotencyKey } from './idempotency';
import { base64ToBytes } from '../crk/ceremony';
export { JourneyApiError };
export type { RequestOptions };

/* ------------------------------------------------------------------ */
/* Booking create — the Phase-0 vehicle (TKT-188) plus the opaque      */
/* DHKE envelope TKT-125m rides through it.                            */
/* ------------------------------------------------------------------ */

/**
 * The booking create surface's OWN fields (TKT-188 `CreateInput`, minus the
 * idempotency token, which travels as the `Idempotency-Key` header this
 * module already attaches on every POST). Deliberately minimal: the
 * counterparty id and the requested window are all a create may name, and
 * no identity/authority field appears here (the server derives the owner,
 * the tenant and the org — `booking/request_fields_test.go`).
 */
export interface BookingCreateFields {
  /** The counterparty being booked. Opaque id, never an authority field. */
  provider_id: string;
  /** Requested window start (RFC 3339). */
  slot_start: string;
  /** Requested window end (RFC 3339); refused unless after `slot_start`. */
  slot_end: string;
}

/** The booking surface's own field names, in one place. */
const BOOKING_CREATE_FIELD_NAMES: readonly (keyof BookingCreateFields)[] = [
  'provider_id',
  'slot_start',
  'slot_end',
];

/**
 * The OPAQUE envelope request fields — the field names of `BookingHandoff`
 * (`crk/booking-leg.ts`), all OPTIONAL so a Phase-0 plaintext booking is a
 * well-formed request that simply carries no envelope. The values are
 * ciphertext, nonces, a salt, and a public key: nothing a server could use
 * to reach a plaintext, a private key, or a shared secret.
 *
 * `alg` / `version` carry the AEAD identifier and the envelope version the
 * booking leg pins; `bookingId` is the CLIENT's booking id — registry row 4's
 * first `lp()` field, bound into the derivation AAD, which the provider side
 * needs back to reconstruct the tuple. The server mints the booking ROW id
 * and owns the placement of every one of these bytes (ADR-026 §3: the
 * server never interprets them).
 */
export interface BookingEnvelopeFields {
  alg?: 'AES-256-GCM';
  version?: 1;
  bookingId?: string;
  ciphertextEphemeralB64?: string;
  ciphertextEphemeralNonceB64?: string;
  ciphertextLtB64?: string;
  ciphertextLtNonceB64?: string;
  dhSaltB64?: string;
  ephemeralConsumerPubkeyB64?: string;
  ephemeralConsumerWrappedPrivkeyB64?: string;
  ephemeralConsumerWrappedPrivkeyNonceB64?: string;
}

/** The envelope field names, in one place. */
const BOOKING_ENVELOPE_FIELD_NAMES: readonly (keyof BookingEnvelopeFields)[] = [
  'alg',
  'version',
  'bookingId',
  'ciphertextEphemeralB64',
  'ciphertextEphemeralNonceB64',
  'ciphertextLtB64',
  'ciphertextLtNonceB64',
  'dhSaltB64',
  'ephemeralConsumerPubkeyB64',
  'ephemeralConsumerWrappedPrivkeyB64',
  'ephemeralConsumerWrappedPrivkeyNonceB64',
];

/**
 * The booking create request: the surface's own fields plus the OPTIONAL
 * opaque envelope. The two name lists below are the declared key set; each
 * entry is type-checked against the interface it belongs to, so an entry the
 * interface does not have is a compile error and a field the lists omit is a
 * failure of the call-site suite's exact-key assertion. Both directions fail
 * loudly rather than drifting.
 */
export type CreateBookingRequest = BookingCreateFields & BookingEnvelopeFields;

/**
 * Every legal key of {@link CreateBookingRequest}, in one list. Exported so
 * the call-site suite can pin the exact key set without duplicating names.
 */
export function bookingRequestFieldNames(): readonly (keyof CreateBookingRequest)[] {
  return [...BOOKING_CREATE_FIELD_NAMES, ...BOOKING_ENVELOPE_FIELD_NAMES];
}

/** The ADR-007 §2.3 state vocabulary, UPPER_SNAKE as it crosses the wire. */
export type BookingStatus =
  | 'PENDING'
  | 'HELD'
  | 'CONFIRMED'
  | 'EXPIRED'
  | 'CANCELLED'
  | 'RELEASED'
  | 'COMPLETED'
  | 'NO_SHOW';

/**
 * The envelope read view (TKT-051q) — snake_case inner keys verbatim with
 * the proto `BookingEnvelope` field names. This is the READ type; the
 * create-side `BookingEnvelopeFields` above is a different (camelCase)
 * surface for the web→gateway create request and is not edited here.
 */
export interface BookingEnvelopeView {
  alg?: string;
  version?: number;
  booking_id?: string;
  ciphertext_ephemeral_b64?: string;
  ciphertext_ephemeral_nonce_b64?: string;
  ciphertext_lt_b64?: string;
  ciphertext_lt_nonce_b64?: string;
  dh_salt_b64?: string;
  ephemeral_consumer_pubkey_b64?: string;
  ephemeral_consumer_wrapped_privkey_b64?: string;
  ephemeral_consumer_wrapped_privkey_nonce_b64?: string;
}

/**
 * The booking read seam's view. `consumer_id` is a RESPONSE-SIDE carrier only:
 * a verified, entitled detail read may carry the server-derived ConsumerID
 * (TKT-410e). It is absent for every other caller — never an empty string and
 * never fabricated client-side.
 */
export interface BookingView {
  id: string;
  provider_id: string;
  consumer_id?: string;
  org_id?: string;
  created_by?: string;
  slot_start: string;
  slot_end: string;
  status: BookingStatus;
  created_at: string;
  expires_at?: string;
  confirmed_at?: string;
  cancelled_at?: string;
  cancel_reason?: string;
  slot_occupied: boolean;
  booking_envelope?: BookingEnvelopeView;
}

/* ------------------------------------------------------------------ */
/* Transport — the booking-local helper (see the ownership note above) */
/* ------------------------------------------------------------------ */

function newIdempotencyKey(): string {
  // TKT-155c: opaque 256-bit base64url token, matching engine
  // NewIdempotencyToken() (apps/core/internal/booking/ids.go). UUID-shaped
  // tokens are rejected server-side (IDEMPOTENCY_KEY_NOT_OPAQUE).
  return mintIdempotencyKey();
}

/** The same-origin catch-all BFF that owns the server-side bearer attach. */
const BOOKING_BFF_BASE = '/api/booking';

/**
 * The booking lane's own `request()`: the founder module's discipline,
 * re-implemented because that module's `request()` is private and the
 * founder lane's file is not this lane's to edit. Same-origin BFF transport
 * (`/api/booking` + the `/api/v1` path family), same POST `Idempotency-Key`
 * default, same `JourneyApiError` mapping, same no-fabricated-success
 * posture. No credential is attached here — the BFF owns that.
 */
async function bookingRequest<T>(
  path: string,
  opts: RequestOptions = {},
): Promise<T> {
  const method = opts.method ?? 'GET';
  const headers: Record<string, string> = {};
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
  if (method === 'POST') {
    headers['Idempotency-Key'] = opts.idempotencyKey ?? newIdempotencyKey();
  } else if (opts.idempotencyKey) {
    headers['Idempotency-Key'] = opts.idempotencyKey;
  }

  let res: Response;
  try {
    res = await fetch(`${BOOKING_BFF_BASE}${path}`, {
      method,
      headers,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
      signal: opts.signal,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err;
    throw new JourneyApiError(
      'gateway_unreachable',
      'Could not reach the server. Check your connection and try again.',
      0,
    );
  }

  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    data = null;
  }

  if (!res.ok) {
    const envelope = data as Partial<ErrorEnvelope> | null;
    const code =
      typeof envelope?.code === 'string'
        ? envelope.code
        : res.status === 503
          ? 'upstream_unavailable'
          : 'unexpected_error';
    const message =
      typeof envelope?.message === 'string' && envelope.message.length > 0
        ? envelope.message
        : `Request failed (${res.status}). Please try again.`;
    throw new JourneyApiError(
      code,
      message,
      res.status,
      typeof envelope?.request_id === 'string'
        ? envelope.request_id
        : undefined,
    );
  }
  return data as T;
}

/**
 * Create a booking through the EXISTING Phase-0 surface
 * (`POST /api/v1/bookings`, TKT-188 — 201, 200-on-replay under the
 * `Idempotency-Key` dedupe). Same gateway-only origin and same
 * `JourneyApiError` mapping as every other call in this app: no second
 * origin, no direct fetch, no fabricated booking.
 *
 * The opaque DHKE envelope (TKT-125m) rides this same request as optional
 * fields — there is deliberately no second route for the sealed record.
 */
export interface SlotView {
  provider_id: string;
  start_utc: string;
  end_utc: string;
}

export interface QuerySlotsResponse {
  providerId: string;
  slots: SlotView[];
  nextCursor?: string;
  windowAdjusted?: boolean;
}

export function querySlots(
  providerId: string,
  startDate: string,
  endDate: string,
  cursor?: string,
): Promise<QuerySlotsResponse> {
  const params = new URLSearchParams();
  params.set('provider_id', providerId);
  params.set('start_date', startDate);
  params.set('end_date', endDate);
  if (cursor) params.set('cursor', cursor);
  return bookingRequest<QuerySlotsResponse>(
    `/availability/slots?${params.toString()}`,
    {
      method: 'GET',
    },
  );
}

export function createBooking(
  body: CreateBookingRequest,
  opts: RequestOptions = {},
): Promise<BookingView> {
  return bookingRequest<BookingView>('/bookings', {
    ...opts,
    method: 'POST',
    body,
  });
}

export async function getBooking(bookingId: string): Promise<BookingView> {
  const view = await bookingRequest<BookingView>(
    `/bookings/${encodeURIComponent(bookingId)}`,
    {
      method: 'GET',
    },
  );
  if (view === null || typeof view !== 'object') return view;
  const carried = (view as { consumer_id?: unknown }).consumer_id;
  if (typeof carried === 'string' && carried.length > 0) return view;
  // The read did not carry an authoritative ConsumerID. Omit the key
  // entirely — never surface `""` and never invent a participant id.
  const withoutCarrier: BookingView = { ...view };
  delete withoutCarrier.consumer_id;
  return withoutCarrier;
}

export function confirmBooking(bookingId: string): Promise<BookingView> {
  return bookingRequest<BookingView>(
    `/bookings/${encodeURIComponent(bookingId)}/confirm`,
    {
      method: 'POST',
    },
  );
}

export function rejectBooking(bookingId: string): Promise<BookingView> {
  return bookingRequest<BookingView>(
    `/bookings/${encodeURIComponent(bookingId)}/reject`,
    {
      method: 'POST',
    },
  );
}

/**
 * Dev-only payment simulation (TKT-156g). Uses the same booking-local helper
 * and same-origin BFF as every other booking call, so the durable HttpOnly
 * cookie is resolved server-side into the single upstream bearer. This module
 * attaches no credential and never reads a cached token.
 */
export function simulateBookingPayment(
  id: string,
  signal?: AbortSignal,
): Promise<BookingView> {
  return bookingRequest(
    '/bookings/' + encodeURIComponent(id) + '/payment/simulate',
    { method: 'POST', signal },
  );
}

/* ------------------------------------------------------------------ */
/* Provider public — discovery→booking handoff                         */
/* ------------------------------------------------------------------ */

/** A service option offered by a provider. */
export interface ServiceOption {
  name: string;
  price_cents: number;
  duration_minutes: number;
}

/** Public profile returned by `GET /api/v1/providers/{id}/public`. */
export interface ProviderPublicView {
  providerId: string;
  displayName: string;
  serviceTypes: string[];
  avatarUrl: string;
  slotDurationMinutes: number;
  verified?: boolean;
}

/**
 * Fetch the public profile for a provider.
 * Backend route: `GET /api/v1/providers/{id}/public` (added by backend-api).
 */
export function fetchProviderPublic(
  providerId: string,
): Promise<ProviderPublicView> {
  return bookingRequest<ProviderPublicView>(
    `/providers/${encodeURIComponent(providerId)}/public`,
    { method: 'GET' },
  ).then((data) => {
    if (!data || typeof data !== 'object') {
      throw new JourneyApiError(
        'invalid_provider_response',
        'Provider data unavailable.',
        502,
      );
    }
    const view = data as unknown as Record<string, unknown>;
    if (
      typeof view.displayName !== 'string' ||
      !Array.isArray(view.serviceTypes)
    ) {
      throw new JourneyApiError(
        'invalid_provider_response',
        'Provider data unavailable.',
        502,
      );
    }
    return data as ProviderPublicView;
  });
}

/**
 * Fetch a provider's long-term X25519 public key from the gateway and
 * base64-decode it into the 32 raw bytes the booking DHKE call site
 * (TKT-125m) consumes. The gateway returns `{ pubkey: "<base64>" }`;
 * this helper performs the decode only — no curve arithmetic, no key
 * derivation (that is TKT-125b).
 *
 * The same-origin BFF owns the session credential; the caller passes no
 * token. Typed errors (JourneyApiError) propagate on miss (404) and auth
 * (401) so callers can branch on `code`/`status`.
 */
export interface ProviderPubkeyResponse {
  pubkey: string;
}

export async function fetchProviderPubkey(
  providerId: string,
): Promise<Uint8Array> {
  const data = await bookingRequest<ProviderPubkeyResponse>(
    `/providers/${encodeURIComponent(providerId)}/pubkey`,
    { method: 'GET' },
  );
  if (
    !data ||
    typeof data !== 'object' ||
    typeof (data as { pubkey?: unknown }).pubkey !== 'string'
  ) {
    throw new JourneyApiError(
      'invalid_provider_pubkey',
      'Provider pubkey unavailable.',
      502,
    );
  }
  const bytes = base64ToBytes((data as ProviderPubkeyResponse).pubkey);
  if (bytes.length !== 32) {
    throw new JourneyApiError(
      'invalid_provider_pubkey',
      'Provider pubkey unavailable.',
      502,
    );
  }
  return bytes;
}
