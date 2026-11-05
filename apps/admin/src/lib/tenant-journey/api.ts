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
 * Auth (TKT-070 bootstrap row + TKT-080): wizard mutations accept the
 * limited registration-session token minted at registration completion.
 * The browser stores it (see `bootstrap-credential.ts`) and attaches it
 * verbatim as `Authorization: Bearer …`; ops forwards it with no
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
  // CSRF double-submit echo (TKT-277): Ops requires X-CSRF-Token to equal
  // the issued csprng.tenant.csrf cookie on POST/PUT/PATCH/DELETE. Safe
  // (GET) methods never carry the header; when no cookie has been issued
  // the request goes without it and Ops rejects it (fail-closed server-side).
  attachCsrfToken(headers, method);

  let res: Response;
  try {
    res = await fetch(`${opsBase()}/v1${path}`, {
      method,
      headers,
      body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
      signal: opts.signal,
      credentials: 'same-origin',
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
};
