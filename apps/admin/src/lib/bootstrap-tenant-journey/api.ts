/**
 * Bootstrap-leg (pre-tenant, registration-session) ops client — the bearer
 * quarantine (ADR-041 D3, TKT-352c).
 *
 * The ONLY module in the admin surface importing `getBootstrapCredential`.
 * Every verb the `/onboarding/*` wizard consumes with the limited
 * registration-session token lives here; the tenant-admin leg
 * (`lib/tenant-journey/api.ts`) carries no bearer machinery at all, so an
 * import of the tenant-admin module cannot smuggle an `Authorization`
 * header into a tenant-admin call (enforcement surface:
 * `TenantJourneyApi_NeverSendsAuthorization`).
 *
 * Same wire contract as `tenant-journey/api.ts` — same-origin (`opsBase()`
 * === ''), `/v1/*` frozen paths, `credentials: 'same-origin'`, `x-request-id`
 * on every call (fresh UUIDv4, or the caller-supplied `RequestOptions.requestId`
 * — caller-wins), `Idempotency-Key` auto-minted on state-changing methods
 * when absent, CSRF echo for state-changing methods, identical error
 * mapping (`JourneyApiError`, honest 503/connection-refused surfacing). The
 * ONE delta: `Authorization: Bearer …` from `getBootstrapCredential()`
 * attached verbatim on EVERY call; absent credential → no header (ops
 * rejects fail-closed server-side). The bearer is never logged, never
 * read for any other purpose, and no local verification is invented.
 *
 * The underlying shared helpers (`opsBase`, `attachCsrfToken`,
 * `JourneyApiError`, types) and the shared `resolveIdempotencyKey` /
 * `newRequestId` idioms are re-imported from `tenant-journey/api.ts`, not
 * duplicated. The private `request` replica below is tailored to this
 * pattern and is not part of the public API.
 */

import {
  attachCsrfToken,
  JourneyApiError,
  newRequestId,
  opsBase,
  resolveIdempotencyKey,
  type CompleteTenantResponse,
  type CreateInvitationRequest,
  type CreateInvitationResponse,
  type CreateTenantRequest,
  type CreateTenantResponse,
  type ErrorEnvelope,
  type ListInvitationsResponse,
  type PatchTenantRequest,
  type RequestOptions,
  type RetryTenantResponse,
  type SlugAvailabilityResponse,
  type TenantDetail,
  type TenantStatusResponse,
} from '../tenant-journey/api';
import { getBootstrapCredential } from '../tenant-journey/bootstrap-credential';

const encode = encodeURIComponent;

/**
 * Bootstrap request replica — mirrors `tenant-journey/api.ts`'s private
 * `request` plus the bearer attach. Module-private; specs exercise the
 * exported surface only.
 */
async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const method = (opts.method ?? 'GET').toUpperCase();
  const headers: Record<string, string> = {};
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
  const bearer = getBootstrapCredential();
  if (bearer) headers['Authorization'] = `Bearer ${bearer}`;
  const idempotencyKey = resolveIdempotencyKey(method, opts.idempotencyKey);
  if (idempotencyKey) headers['Idempotency-Key'] = idempotencyKey;
  headers['x-request-id'] = opts.requestId ?? newRequestId();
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

/**
 * The wizard-consumes verb set with identical signatures to
 * `tenant-journey/api.ts`'s `tenantJourneyApi`, with the bootstrap bearer
 * attached at every call. Re-exports nothing that does not exist at HEAD —
 * the first-admin credentialing verbs ship only with that slice, strictly
 * on `tenant-journey/api.ts`.
 */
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
