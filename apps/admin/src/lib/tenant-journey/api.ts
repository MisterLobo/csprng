/**
 * Ops API client for the tenant-journey wizard (moved from `apps/web` by
 * TKT-277e; contract frozen by TKT-049, reimplemented in C# by TKT-277d).
 *
 * `apps/ops` is the ONLY backend origin for the admin surface: every path
 * is served under `/v1/*` (the frozen contract paths verbatim, without the
 * gateway's global `api` prefix — ADR-027 D4 recommendation note). Never
 * call core/signal directly from the browser.
 *
 * No-mock-data rule: every function performs a real fetch. Backend-absent
 * (ops 503 `upstream_unavailable`, connection refused, non-JSON body)
 * surfaces as a `JourneyApiError` the pages render honestly — success is
 * never fabricated client-side.
 *
 * Auth (TKT-070 bootstrap row + TKT-080): this module never attaches an
 * `Authorization` header — the tenant-admin leg rides the tenant-scoped
 * session cookie. The limited registration-session token minted at
 * registration completion is attached verbatim as `Authorization: Bearer …`
 * ONLY by the bootstrap-leg client (`lib/bootstrap-tenant-journey/api.ts`),
 * which re-exports the wizard-consumes verbs with the bearer bound at
 * call time (ADR-041 D3 quarantine, TKT-352c) — never logged, never read
 * here. No session scheme is invented — attach-only.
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
  | 'abandoned'
  | 'pending'
  | 'pending_accept'
  | 'waiting_for_payment'
  | 'past_due'
  | 'payment_failed';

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
  /** TKT-316z — the ruling-A class pin (1 = tenant-as-org, 2 = tenant-market-operator).
   *  Carried by the SaaS-lane wizard only; the edge refuses the pin if it is absent or
   *  invalid on the bootstrap leg at this cut (AC22/F-DISPATCH-2). */
  class?: 1 | 2;
}

export interface CreateTenantResponse {
  id: string;
  slug: string;
  name: string;
  status: TenantStatus;
}

/** Booking-fee closed option sets (TKT-316f, ADR-012f D4). */
export const FEE_APPLICATIONS = ['commission', 'surcharge'] as const;
export type FeeApplication = (typeof FEE_APPLICATIONS)[number];
export const FEE_KINDS = ['fixed', 'percent'] as const;
export type FeeKind = (typeof FEE_KINDS)[number];

export interface TenantDetail extends CreateTenantResponse {
  plan: string;
  industry?: string;
  timezone?: string;
  currency?: string;
  website?: string;
  schema_name: string;
  created_at: string;
  updated_at: string;
  /**
   * Additive mask-only projection (TKT-316h, proto field 13): presence
   * of the tenant's platform SaaS Subscription. Never the raw id,
   * never the status cell — `subscription_id` / `subscription_status`
   * do not exist on this DTO.
   */
  subscription_present?: boolean;
  /**
   * Additive mask-only projection (TKT-316g, proto field 14): presence
   * of the tenant's payment method. Never the raw pm reference —
   * `payment_method_id` does not exist on this DTO and never
   * crosses this payload, any log line or any audit row.
   */
  payment_method_present?: boolean;
  /**
   * Booking-fee policy (TKT-316f, revised under ADR-012f): fee_value is an
   * int64 INTEGER-MINOR-UNIT value for BOTH modes, carried as a JS number
   * only at the render edge (the pinned max is far below MAX_SAFE_INTEGER).
   * Never a decimal string or a float artifact. Additive; older cores may
   * omit the trio, hence optional. Options are the closed const sets above;
   * no client-side duplicate validation.
   */
  fee_application?: FeeApplication;
  fee_kind?: FeeKind;
  fee_value?: number;
}

export interface PatchTenantRequest {
  name?: string;
  industry?: string;
  timezone?: string;
  currency?: string;
  website?: string;
  plan?: string;
  /** Booking-fee policy (TKT-316f/ADR-012f): flat body members, sent only
   * when supplied. fee_value is an integer minor-unit number, never a
   * decimal string; absence means unchanged, an explicit 0 sets to zero. */
  fee_application?: FeeApplication;
  fee_kind?: FeeKind;
  fee_value?: number;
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

/**
 * POST /v1/tenants/{slug}/payment/setup-intent → 200 (TKT-316g).
 * Carries the SetupIntent client_secret — the one secret-class value
 * on this surface. Callers must never log it. The idempotency key
 * rides the `Idempotency-Key` header (payload-carried from ops into
 * core), never the body.
 */
export interface SetupIntentResponse {
  client_secret: string;
}

/**
 * POST /v1/tenants/{slug}/payment/save-method → 200 (ack only).
 * The pm reference travels inbound only and never echoes back.
 */
export interface SavePaymentMethodResponse {
  saved: boolean;
}

/**
 * POST /v1/tenants/{slug}/payment/customer-details → 200 (ack only).
 * The opaque ctoken_ ref travels inbound only; billing details are read
 * server-side from the live token and never enter our wire or logs.
 */
export interface UpdateCustomerDetailsResponse {
  updated: boolean;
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

/**
 * POST /v1/tenants/{slug}/market-catalog/save (TKT-316q, Scope item 5).
 * One item of a market-catalog Save batch — pinned byte shape.
 */
export interface SaveMarketCatalogItem {
  rung_key: string;
  interval: 'month' | 'year';
  /** USD minor units; admissible INTEGER upper bound [0, 2147483647]. */
  unit_amount_minor: number;
  currency: 'USD';
}

/** The Save batch — pinned byte shape `{snapshot_id, items}`. */
export interface SaveMarketCatalogBatch {
  snapshot_id: string;
  items: SaveMarketCatalogItem[];
}

/**
 * The closed refusal-class set the client may ever surface (plus the
 * `validation_failed` boundary at 400 and the success verdict). Verbatim
 * from the frozen contract (TKT-316q AC1c).
 */
export type MarketCatalogRefusalClass =
  | 'floor_escalation'
  | 'shape_check'
  | 'subject_rejected'
  | 'override_insert_failed'
  | 'outbox_insert_failed'
  | 'snapshot_mismatch';

/**
 * 200 in-band Save verdict. `snapshot_id` is the server's echo, read
 * verbatim — never re-derived, never re-validated client-side.
 * `failed_rung` is carried through verbatim when present, omitted otherwise.
 */
export interface SaveMarketCatalogResponse {
  accepted: boolean;
  snapshot_id: string;
  /**
   * In-band verdict token. Conformance to the closed
   * `MarketCatalogRefusalClass` set is enforced server-side; the client
   * surfaces the body's token verbatim and never invents one.
   */
  refusal_class: string | null;
  failed_rung?: string;
}

/** Typed fetch failure carrying the frozen `ErrorEnvelope.code`. */
export class JourneyApiError extends Error {
  readonly code: string;
  readonly status: number;
  readonly requestId?: string;
  /**
   * Additive pass-through (TKT-316q): the per-item offending rung from a
   * `floor_escalation`/`shape_check` refusal wire payload, when present.
   * Never populated with a derived or invented value — verbatim from the
   * boundary body only.
   */
  readonly failed_rung?: string;

  constructor(
    code: string,
    message: string,
    status: number,
    requestId?: string,
    failed_rung?: string,
  ) {
    super(message);
    this.name = 'JourneyApiError';
    this.code = code;
    this.status = status;
    this.requestId = requestId;
    this.failed_rung = failed_rung;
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

/** Ops origin override for dev; same-origin by default. */
export function opsBase(): string {
  // Same-origin by construction (CSRF fix, TKT-277): the client always
  // fetches relative paths ('' + '/v1/...') from the page origin. The
  // NEXT_PUBLIC_OPS_URL value, when set, is the server-side rewrite target
  // in next.config.js (`opsRewriteTarget`) — never a client fetch base, so
  // the browser can receive the csprng.tenant.csrf cookie Ops sets on
  // safe-method GET responses. Empty/'' NEXT_PUBLIC_OPS_URL means relative
  // fetch to the page origin with no proxy rewrite.
  return '';
}

/** Tenant-origin CSRF cookie name (D8 namespace; see AdminSurfaceOrigins). */
export const CSRF_COOKIE_NAME = 'csprng.tenant.csrf';

/** Header Ops' AdminCsrfMiddleware expects to echo the CSRF cookie value. */
export const CSRF_HEADER_NAME = 'X-CSRF-Token';

/** Methods Ops treats as state-changing and requires CSRF validation for. */
const STATE_CHANGING_METHODS: ReadonlySet<string> = new Set([
  'POST',
  'PUT',
  'PATCH',
  'DELETE',
]);

/**
 * Read the CSRF token from the (non-HttpOnly) CSRF cookie via
 * `document.cookie`. Returns null outside the browser (SSR/tests) or when
 * the cookie is absent — callers decide whether absence is fatal (the
 * pre-auth invite-accept POST fails closed) or simply "no header to echo"
 * (session-bound wizard mutations, where a session token also validates).
 */
export function readCsrfToken(): string | null {
  if (typeof document === 'undefined' || !document.cookie) return null;
  for (const part of document.cookie.split(';')) {
    const eq = part.indexOf('=');
    if (eq === -1) continue;
    if (part.slice(0, eq).trim() !== CSRF_COOKIE_NAME) continue;
    const raw = part.slice(eq + 1).trim();
    if (!raw) return null;
    try {
      return decodeURIComponent(raw);
    } catch {
      return raw;
    }
  }
  return null;
}

/**
 * Attach `X-CSRF-Token` to `headers` when `method` is state-changing and a
 * CSRF cookie is present. Safe (GET) methods never carry the header, so
 * the GET context load that issues the cookie stays header-free. Returns
 * the echoed token (or null) so strict callers (invite accept) can fail
 * closed before sending when no cookie was issued.
 */
export function attachCsrfToken(
  headers: Record<string, string>,
  method: string,
): string | null {
  if (!STATE_CHANGING_METHODS.has(method.toUpperCase())) return null;
  const token = readCsrfToken();
  if (token) headers[CSRF_HEADER_NAME] = token;
  return token;
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  body?: unknown;
  /**
   * Idempotency-Key for state-changing methods (POST|PUT|PATCH|DELETE).
   * Defaults to a fresh UUID per call; pass a stable key to make
   * retries replay-safe (T4 double-submit guard); pass `null` to opt out
   * explicitly — this wire carries no Idempotency-Key by pin.
   */
  idempotencyKey?: string | null;
  /**
   * Outbound `x-request-id`. Caller-wins: when present it is echoed
   * verbatim; otherwise a fresh UUIDv4 is minted per call (D5).
   */
  requestId?: string;
  signal?: AbortSignal;
  /**
   * Additive (TKT-316q): when set, the `!res.ok` branch reads `code` and
   * `request_id`/`failed_rung` from the boundary envelope but NEVER the
   * `message` field — the pinned 400 validation envelope contract
   * (TKT-316q AC1b). Default false preserves the historical behaviour.
   */
  envelopeCodeOnly?: boolean;
}

function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.floor(Math.random() * 1e9)}`;
}

/**
 * Fresh outbound `x-request-id` — UUIDv4 via `crypto.randomUUID()`, same
 * idiom as `newIdempotencyKey()`.
 */
export function newRequestId(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.floor(Math.random() * 1e9)}`;
}

/**
 * `Idempotency-Key` decision for a method (D5). State-changing methods
 * (`POST|PUT|PATCH|DELETE`) mint a fresh key when the caller supplies
 * none; a caller-supplied key always wins. Safe methods attach a key only
 * when the caller passes one explicitly. Exported as the test seam for
 * the shared state-changing rule (no public PUT/DELETE verb exists at
 * HEAD) — not part of the client API.
 */
export function resolveIdempotencyKey(
  method: string,
  provided?: string | null,
): string | undefined {
  if (provided === null) return undefined;
  if (STATE_CHANGING_METHODS.has(method.toUpperCase())) {
    return provided ?? newIdempotencyKey();
  }
  return provided ?? undefined;
}

/** Shared !res.ok mapper — byte-identical semantics for JSON and raw. */
function codeClassFor(
  res: Response,
  data: unknown,
  envelopeCodeOnly?: boolean,
): {
  code: string;
  message: string;
  status: number;
  requestId?: string;
  failedRung?: string;
} {
  const envelope = data as
    | (Partial<ErrorEnvelope> & { failed_rung?: unknown })
    | null;
  const code =
    typeof envelope?.code === 'string'
      ? envelope.code
      : res.status === 503
        ? 'upstream_unavailable'
        : 'unexpected_error';
  const message =
    !envelopeCodeOnly &&
    typeof envelope?.message === 'string' &&
    envelope.message.length > 0
      ? envelope.message
      : `Request failed (${res.status}). Please try again.`;
  const failedRung =
    typeof envelope?.failed_rung === 'string' && envelope.failed_rung.length > 0
      ? envelope.failed_rung
      : undefined;
  const requestId =
    typeof envelope?.request_id === 'string' ? envelope.request_id : undefined;
  return { code, message, status: res.status, requestId, failedRung };
}

/** Shared fetch seam — identical class flow for both transport branches. */
async function fetchOrThrow(url: string, init: RequestInit): Promise<Response> {
  try {
    return await fetch(url, init);
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err;
    throw new JourneyApiError(
      'gateway_unreachable',
      'Could not reach the server. Check your connection and try again.',
      0,
    );
  }
}

/** Shared header mint for both branches (x-request-id, CSRF echo, Idem-Key). */
function baseHeaders(
  method: string,
  opts: Pick<RequestOptions, 'idempotencyKey' | 'requestId'>,
): Record<string, string> {
  const headers: Record<string, string> = {};
  const idempotencyKey = resolveIdempotencyKey(method, opts.idempotencyKey);
  if (idempotencyKey) headers['Idempotency-Key'] = idempotencyKey;
  headers['x-request-id'] = opts.requestId ?? newRequestId();
  attachCsrfToken(headers, method);
  return headers;
}

/**
 * Shared request helper — module-private; specs exercise the exported
 * surface only. Outbound conventions (D5, TKT-352c):
 * - `x-request-id` rides EVERY call — a caller-supplied
 *   `RequestOptions.requestId` is echoed verbatim (caller-wins); otherwise
 *   a fresh UUIDv4 is minted via `crypto.randomUUID()`.
 * - `Idempotency-Key` auto-mints for state-changing methods
 *   (`POST|PUT|PATCH|DELETE`) when the caller supplies none; a
 *   caller-supplied key always wins.
 * - No `Authorization` is ever attached here — the tenant-admin leg is
 *   session-cookie only; bearer-carrying bootstrap calls live in
 *   `lib/bootstrap-tenant-journey/api.ts`.
 */
async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const method = (opts.method ?? 'GET').toUpperCase();
  const headers = baseHeaders(method, opts);
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json';

  const res = await fetchOrThrow(`${opsBase()}/v1${path}`, {
    method,
    headers,
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
    signal: opts.signal,
    credentials: 'same-origin',
  });

  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    data = null;
  }

  if (!res.ok) {
    const e = codeClassFor(res, data, opts.envelopeCodeOnly);
    throw new JourneyApiError(
      e.code,
      e.message,
      e.status,
      e.requestId,
      e.failedRung,
    );
  }
  return data as T;
}

// TKT-316r dispatch ruling 2026-11-18 (option a): raw-byte sibling of
// request(). Same-origin, same envelope→error mapping on !res.ok, never a
// JSON parse on the 200 path — the caller gets the body byte-verbatim as
// an ArrayBuffer. `accept` pins a fail-closed Content-Type substring; a
// mismatch refuses with code 'unexpected_error' before any byte is read.
// Nothing here widens the JSON surface: this function is additive-only.
export interface RawRequestOptions {
  signal?: AbortSignal;
  /** Outbound x-request-id; caller-wins (echoed verbatim), else fresh UUIDv4. */
  requestId?: string;
  /** Echo behaviour of !res.ok, identical to RequestOptions.envelopeCodeOnly. */
  envelopeCodeOnly?: boolean;
  /**
   * Case-insensitive substring the 200 response Content-Type must contain;
   * a mismatch throws JourneyApiError(code='unexpected_error') before any
   * byte of the body is consumed.
   */
  accept?: string;
}

/**
 * Raw byte transport (TKT-316r) — sibling of request() for binary
 * responses. GET-only by the pinned call sites (the Transit pubkey
 * octet-stream DER read); never sends a body; CSRF echo rides the same
 * rule (GET carries none). Error paths are byte-identical to request()'s
 * !res.ok branch — safe methods, envelope code passthrough, 503→
 * upstream_unavailable, request_id/failed_rung passthrough.
 */
export async function requestRaw(
  path: string,
  opts: RawRequestOptions = {},
): Promise<ArrayBuffer> {
  const headers = baseHeaders('GET', opts);
  const res = await fetchOrThrow(`${opsBase()}/v1${path}`, {
    method: 'GET',
    headers,
    signal: opts.signal,
    credentials: 'same-origin',
  });

  if (!res.ok) {
    let data: unknown = null;
    try {
      data = await res.json();
    } catch {
      data = null;
    }
    const e = codeClassFor(res, data, opts.envelopeCodeOnly);
    throw new JourneyApiError(
      e.code,
      e.message,
      e.status,
      e.requestId,
      e.failedRung,
    );
  }
  if (opts.accept) {
    const contentType = res.headers.get('Content-Type') ?? '';
    if (!contentType.toLowerCase().includes(opts.accept.toLowerCase())) {
      throw new JourneyApiError(
        'unexpected_error',
        `Request failed (${res.status}). Please try again.`,
        res.status,
      );
    }
  }
  return res.arrayBuffer();
}

export interface StoreMarketWrapRequestBody {
  ct: string;
  wrap_kid: string;
}
export interface StoreMarketWrapResponse {
  wrapped: boolean;
  wrap_kid: string;
}

const encode = encodeURIComponent;

/**
 * TKT-316q — client mapping for the market-catalog Save path (AC1c).
 * Remaps a `JourneyApiError` raised by the shared transport into the
 * closed refusal-class set. Never invents a class outside the closed
 * set — an unrecognised status (or a network-absent signal, status 0)
 * collapses to the 503-class generic `transport`; an unrecognised 422
 * verdict collapses to `shape_check`. Non-JourneyApiError values
 * (e.g. an AbortError) pass through untouched.
 */
function mapMarketCatalogError(err: unknown): unknown {
  if (!(err instanceof JourneyApiError)) return err;
  const keep = (code: string) =>
    new JourneyApiError(
      code,
      err.message,
      err.status,
      err.requestId,
      err.failed_rung,
    );
  switch (err.status) {
    case 400:
      // Boundary validation — the pinned envelope's `code` is the only
      // token the client consumes (AC1b).
      return keep('validation_failed');
    case 404:
      // No slug-shape oracle at the edge; denials carry no identifier.
      return keep('subject_rejected');
    case 409:
      return keep('snapshot_mismatch');
    case 422:
      return keep(
        err.code === 'floor_escalation' || err.code === 'shape_check'
          ? err.code
          : 'shape_check',
      );
    case 503:
      return keep(
        err.code === 'override_insert_failed' ||
          err.code === 'outbox_insert_failed'
          ? err.code
          : 'transport',
      );
    default:
      return keep('transport');
  }
}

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
  /**
   * Create (or replay) the save intent for this tenant's first payment
   * method. `opts.idempotencyKey` MUST be the caller's one stable key
   * per save intent — one per attempt, reused on every retry of the
   * same attempt; ops forwards it verbatim and core passes it to the
   * subscription attach/swap leg as Stripe's request-level
   * `Idempotency-Key`. Never per click, never re-minted per retry.
   */
  createPaymentSetupIntent(slug: string, opts: RequestOptions = {}) {
    return request<SetupIntentResponse>(
      `/tenants/${encode(slug)}/payment/setup-intent`,
      { ...opts, method: 'POST', body: {} },
    );
  },
  /**
   * PRE-confirm Customer-details seam (ADR-027b D15/D16 Deferred row 7):
   * POST the OPAQUE ConfirmationToken ref before `confirmSetup` consumes
   * the single-use token, so the server can read the billing name/email
   * the user entered on the Payment Element and update the founder
   * Customer. The token ref is NOT PII — never logged; billing details
   * never enter this wire. `opts.idempotencyKey` is the same save-intent
   * key used by the rest of the chain.
   */
  updateCustomerDetails(
    slug: string,
    confirmationTokenId: string,
    opts: RequestOptions = {},
  ) {
    return request<UpdateCustomerDetailsResponse>(
      `/tenants/${encode(slug)}/payment/customer-details`,
      {
        ...opts,
        method: 'POST',
        body: { confirmation_token_id: confirmationTokenId },
      },
    );
  },
  /**
   * Persist the pm reference confirmed client-side by the Payment
   * Element. `paymentMethodId` is a pm_…-class reference — never a
   * PAN, never logged. The pm id travels inbound only; the response
   * is an ack, never an echo. `opts.idempotencyKey` must be the same
   * stable key minted at intent creation.
   */
  savePaymentMethod(
    slug: string,
    paymentMethodId: string,
    opts: RequestOptions = {},
  ) {
    return request<SavePaymentMethodResponse>(
      `/tenants/${encode(slug)}/payment/save-method`,
      { ...opts, method: 'POST', body: { payment_method_id: paymentMethodId } },
    );
  },
  /**
   * TKT-316r — client mapping for the opaque market-wrap wire
   * (`POST …/stripe/market-wrap`). The pinned wire carries NO
   * idempotency key by pin (proto: 'no idempotency key on this wire');
   * the session cookie + CSRF double-submit echo ride the shared
   * transport; the body is exactly `{ct, wrap_kid}`; the 200 blob
   * carries `{wrapped, wrap_kid}` — nothing else.
   */
  storeMarketWrap(
    slug: string,
    body: StoreMarketWrapRequestBody,
    opts: RequestOptions = {},
  ): Promise<StoreMarketWrapResponse> {
    return request<StoreMarketWrapResponse>(
      `/tenants/${encode(slug)}/stripe/market-wrap`,
      {
        ...opts,
        method: 'POST',
        body,
        idempotencyKey: null,
      },
    );
  },
  /**
   * Persist the tenant-authored market-catalog Save batch (TKT-316q).
   * One POST; no retry is issued here. `idempotencyKey` MUST be the
   * caller-minted `crypto.randomUUID()` — one key per save intent,
   * reused verbatim on every POST in that intent, never logged, never
   * a telemetry field. The client never mints it and never sends an
   * `Authorization` header — the tenant-admin leg rides the tenant-scoped
   * session cookie under the journey CSRF echo. Body is pinned byte-shape
   * `{snapshot_id, items}` with item keys exactly
   * `rung_key`/`interval`/`unit_amount_minor`/`currency` — no extra
   * fields, no query params. `snapshot_id` echo is read verbatim. The
   * boundary envelope is consumed code-only (AC1b); refusal classes are
   * mapped fail-closed per AC1c — never a fallthrough past the closed
   * set, never a raw body thrown.
   */
  async saveMarketCatalog(
    slug: string,
    batch: SaveMarketCatalogBatch,
    idempotencyKey: string,
  ): Promise<SaveMarketCatalogResponse> {
    let body: unknown;
    try {
      body = await request<unknown>(
        `/tenants/${encode(slug)}/market-catalog/save`,
        {
          method: 'POST',
          body: {
            snapshot_id: batch.snapshot_id,
            items: batch.items.map((item) => ({
              rung_key: item.rung_key,
              interval: item.interval,
              unit_amount_minor: item.unit_amount_minor,
              currency: item.currency,
            })),
          },
          idempotencyKey,
          envelopeCodeOnly: true,
        },
      );
    } catch (err) {
      throw mapMarketCatalogError(err);
    }
    const out = body as {
      accepted?: unknown;
      snapshot_id?: unknown;
      refusal_class?: unknown;
      failed_rung?: unknown;
    } | null;
    const snapshotId =
      typeof out?.snapshot_id === 'string' ? out.snapshot_id : null;
    if (!out || typeof out.accepted !== 'boolean' || snapshotId === null) {
      // 200 OK is verified by body, never by status alone (AC1a) — an
      // off-contract 200 is an honest errant, never a fabricated success.
      throw new JourneyApiError(
        'unexpected_error',
        'Request failed (200). Please try again.',
        200,
      );
    }
    if (out.accepted) {
      return { accepted: true, snapshot_id: snapshotId, refusal_class: null };
    }
    const result: SaveMarketCatalogResponse = {
      accepted: false,
      snapshot_id: snapshotId,
      refusal_class:
        typeof out.refusal_class === 'string' && out.refusal_class.length > 0
          ? out.refusal_class
          : null,
    };
    if (typeof out.failed_rung === 'string' && out.failed_rung.length > 0) {
      result.failed_rung = out.failed_rung;
    }
    return result;
  },
  listInvitations(slug: string, opts: RequestOptions = {}) {
    return request<ListInvitationsResponse>(
      `/tenants/${encode(slug)}/invitations`,
      opts,
    );
  },
};
