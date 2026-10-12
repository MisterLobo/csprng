/**
 * Gateway API client for the tenant-journey wizard (TKT-049 Slice D).
 *
 * The gateway is the ONLY backend origin: every path is served under
 * `/api/v1/*` (gateway global `api` prefix + frozen `/v1/*` contract paths).
 * Never call core/signal directly from the browser.
 *
 * No-mock-data rule: every function performs a real fetch. Backend-absent
 * (gateway 503 `upstream_unavailable`, connection refused, non-JSON body)
 * surfaces as a `JourneyApiError` the pages render honestly — success is
 * never fabricated client-side.
 *
 * Auth (TKT-070 bootstrap row + TKT-080): wizard mutations accept the
 * limited registration-session token minted at registration completion.
 * The browser stores it (see `bootstrap-credential.ts`) and attaches it
 * verbatim as `Authorization: Bearer …`; the gateway forwards it with no
 * local verification and core enforces it. No session scheme is invented
 * here — attach-only.
 */

export interface ErrorEnvelope {
  code: string;
  message: string;
  request_id?: string;
}

export type TenantStatus =
  | 'wizard_in_progress'
  | 'provisioning'
  | 'active'
  | 'provisioning_failed'
  | 'suspended'
  | 'deleted'
  | 'abandoned';

export interface SlugAvailabilityResponse {
  slug: string;
  available: boolean;
  reserved_until?: string;
  reservation_ttl: string;
}

export interface CreateTenantRequest {
  name: string;
  slug: string;
  admin_email: string;
  industry?: string;
  timezone?: string;
  currency?: string;
  website?: string;
}

export interface CreateTenantResponse {
  id: string;
  slug: string;
  name: string;
  status: TenantStatus;
}

export interface TenantDetail extends CreateTenantResponse {
  plan: string;
  industry?: string;
  timezone?: string;
  currency?: string;
  website?: string;
  schema_name: string;
  created_at: string;
  updated_at: string;
}

export interface PatchTenantRequest {
  name?: string;
  industry?: string;
  timezone?: string;
  currency?: string;
  website?: string;
  plan?: string;
}

export interface ProvisioningStep {
  name: string;
  status: string;
  error?: string;
}

export interface TenantStatusResponse {
  id: string;
  slug: string;
  status: TenantStatus;
  steps?: ProvisioningStep[];
}

export interface CompleteTenantResponse {
  id: string;
  slug: string;
  status: TenantStatus;
}

export interface RetryTenantResponse {
  id: string;
  slug: string;
  status: TenantStatus;
}

export interface CreateInvitationRequest {
  email: string;
  role: string;
}

export interface InvitationView {
  id: string;
  email: string;
  role: string;
  status: string;
  expires_at: string;
  created_at: string;
}

export interface CreateInvitationResponse {
  invitation: InvitationView;
}

export interface ListInvitationsResponse {
  invitations: InvitationView[];
}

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

/** The booking read seam's view, as a create echoes it back. */
export interface BookingView {
  id: string;
  provider_id: string;
  consumer_id: string;
  org_id?: string;
  created_by?: string;
  slot_start: string;
  slot_end: string;
  status: BookingStatus;
  created_at: string;
  confirmed_at?: string;
  cancelled_at?: string;
  cancel_reason?: string;
  slot_occupied: boolean;
}

/** Typed fetch failure carrying the frozen `ErrorEnvelope.code`. */
export class JourneyApiError extends Error {
  readonly code: string;
  readonly status: number;
  readonly requestId?: string;

  constructor(
    code: string,
    message: string,
    status: number,
    requestId?: string,
  ) {
    super(message);
    this.name = 'JourneyApiError';
    this.code = code;
    this.status = status;
    this.requestId = requestId;
  }

  /** True when the backend is absent (honest 503 / unreachable). */
  get isBackendAbsent(): boolean {
    return (
      this.code === 'upstream_unavailable' ||
      this.code === 'gateway_unreachable' ||
      this.code === 'upstream_error' ||
      this.status === 503 ||
      this.status === 502
    );
  }
}

/** Gateway origin override for dev (`:3001`); same-origin by default. */
export function gatewayBase(): string {
  return process.env['NEXT_PUBLIC_GATEWAY_URL'] ?? '';
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PATCH';
  body?: unknown;
  /** Bootstrap credential value; attached verbatim, never logged. */
  bearer?: string | null;
  /**
   * Idempotency-Key for the four mutating POSTs (create/complete/retry/
   * invite). Defaults to a fresh UUID per call; pass a stable key to make
   * retries replay-safe (T4 double-submit guard).
   */
  idempotencyKey?: string;
  signal?: AbortSignal;
}

function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.floor(Math.random() * 1e9)}`;
}

async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const method = opts.method ?? 'GET';
  const headers: Record<string, string> = {};
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
  if (opts.bearer) headers['Authorization'] = `Bearer ${opts.bearer}`;
  if (method === 'POST') {
    headers['Idempotency-Key'] = opts.idempotencyKey ?? newIdempotencyKey();
  } else if (opts.idempotencyKey) {
    headers['Idempotency-Key'] = opts.idempotencyKey;
  }

  let res: Response;
  try {
    res = await fetch(`${gatewayBase()}/api/v1${path}`, {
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

const encode = encodeURIComponent;

export const tenantJourneyApi = {
  slugAvailable(slug: string, signal?: AbortSignal) {
    return request<SlugAvailabilityResponse>(
      `/slugs/${encode(slug)}/available`,
      {
        signal,
      },
    );
  },
  createTenant(body: CreateTenantRequest, opts: RequestOptions = {}) {
    return request<CreateTenantResponse>('/tenants', {
      ...opts,
      method: 'POST',
      body,
    });
  },
  getTenant(slug: string, opts: RequestOptions = {}) {
    return request<TenantDetail>(`/tenants/${encode(slug)}`, opts);
  },
  patchTenant(
    slug: string,
    body: PatchTenantRequest,
    opts: RequestOptions = {},
  ) {
    return request<TenantDetail>(`/tenants/${encode(slug)}`, {
      ...opts,
      method: 'PATCH',
      body,
    });
  },
  getStatus(slug: string, opts: RequestOptions = {}) {
    return request<TenantStatusResponse>(
      `/tenants/${encode(slug)}/status`,
      opts,
    );
  },
  completeTenant(slug: string, opts: RequestOptions = {}) {
    return request<CompleteTenantResponse>(
      `/tenants/${encode(slug)}/complete`,
      {
        ...opts,
        method: 'POST',
        body: {},
      },
    );
  },
  retryTenant(slug: string, opts: RequestOptions = {}) {
    return request<RetryTenantResponse>(`/tenants/${encode(slug)}/retry`, {
      ...opts,
      method: 'POST',
      body: {},
    });
  },
  createInvitation(
    slug: string,
    body: CreateInvitationRequest,
    opts: RequestOptions = {},
  ) {
    return request<CreateInvitationResponse>(
      `/tenants/${encode(slug)}/invitations`,
      { ...opts, method: 'POST', body },
    );
  },
  listInvitations(slug: string, opts: RequestOptions = {}) {
    return request<ListInvitationsResponse>(
      `/tenants/${encode(slug)}/invitations`,
      opts,
    );
  },
  /**
   * Create a booking through the EXISTING Phase-0 surface
   * (`POST /api/v1/bookings`, TKT-188 — 201, 200-on-replay under the
   * `Idempotency-Key` dedupe). Same gateway-only origin and same
   * `JourneyApiError` mapping as every other method here: no second origin,
   * no direct fetch, no fabricated booking.
   *
   * The opaque DHKE envelope (TKT-125m) rides this same request as optional
   * fields — there is deliberately no second route for the sealed record.
   */
  createBooking(body: CreateBookingRequest, opts: RequestOptions = {}) {
    return request<BookingView>('/bookings', {
      ...opts,
      method: 'POST',
      body,
    });
  },
};
