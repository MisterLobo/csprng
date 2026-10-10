/**
 * Auth API client for the OPAQUE PAKE e2e (TKT-070).
 *
 * The gateway is the ONLY backend origin: every path is served under
 * `/api/v1/auth/*`. Never call core/signal directly from the browser.
 *
 * All byte payloads on the HTTP edge are base64 strings.
 * The `csprng_auth_token` cookie carries the Core JWT for authenticated
 * calls; it is attached verbatim as `Authorization: Bearer …`.
 *
 * No-mock-data rule: every function performs a real fetch. Backend-absent
 * (gateway 503 `upstream_unavailable`, connection refused, non-JSON body)
 * surfaces as a `JourneyApiError`.
 */

export interface ErrorEnvelope {
  code: string;
  message: string;
  request_id?: string;
}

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

/** Core JWT as returned by the Gateway (base64 token, decoded payload fields). */
export interface CoreToken {
  token: string;
  token_type: string;
  expires_in: number;
  subject: string;
  tenant_id: string;
  roles: string[];
}

export interface PublicInfoResponse {
  publicInfo: string;
}

export interface LoginStartResponse {
  attempt_id: string;
  credential_response: string;
}

export interface LoginFinishResponse {
  token: string;
  token_type: string;
  expires_in: number;
  subject: string;
  tenant_id: string;
  roles: string[];
}

export interface LogoutResponse {
  cleared: boolean;
}

export interface RefreshResponse {
  token: string;
  token_type: string;
  expires_in: number;
  subject: string;
  tenant_id: string;
  roles: string[];
}

export interface ValidateResponse {
  token: string;
  token_type: string;
  expires_in: number;
  subject: string;
  tenant_id: string;
  roles: string[];
}

export interface RevokeResponse {
  revoked: boolean;
}

/** Wrapped key blobs returned by the Gateway (TKT-125i). */
export interface WrappedKeysResponse {
  wrapped_crk: string;
  wrapped_crk_nonce: string;
  wrapped_rootkek: string;
  wrapped_rootkek_nonce: string;
  rootkek_wrap_salt: string;
  wrapped_privkey: string;
  wrapped_privkey_nonce: string;
  kek_salt: string;
}

/**
 * Enroll-finish response (TKT-125k): the ack plus the enrolled `sub`, the
 * (empty — unbound) tenant id, and the fresh bootstrap credential. The
 * credential is opaque base64 bytes at the edge; like every credential
 * here it is NEVER logged.
 *
 * `tenant_id` is truthfully `''` at finish: no tenant exists yet, so the
 * client sources the real tenantId from `CreateTenant` (TKT-125l) and
 * never uses this value as ceremony context.
 */
export interface EnrollFinishResponse {
  enrolled: boolean;
  /** The enrolled tenant-local `sub` echoed back by the gateway. */
  sub: string;
  /** Always `''` at finish — the credential is unbound until T1. */
  tenant_id: string;
  /** Fresh registration-session token (TKT-080), opaque base64 bytes. */
  bootstrap_credential: string;
  expires_in: number;
}

/**
 * Identity-read response (TKT-125n): exactly one opaque users-row UUID.
 * The tenant comes strictly from the credential's binding, never the
 * request, so the client sends no tenancy and receives no other fields.
 */
export interface CallerIdentityResponse {
  user_id: string;
}

/**
 * Store-request body for `POST /auth/wrapped-keys` (`kind: 'store'`,
 * TKT-125k). Edge key names are EXACTLY the gateway DTO's
 * (`apps/gateway/src/auth/dto.ts:479-510`) — note the edge spells
 * `wrapped_rootkek` / `rootkek_wrap_salt` WITHOUT the underscore between
 * `root` and `kek`, even though the proto field is `wrapped_root_kek`.
 *
 * The client sends what the ceremony produced; the server decides
 * placement (ADR-001/ADR-026 §3 opaque discipline) — no column names
 * leak into the browser.
 */
export interface StoreWrappedKeysRequest {
  /** The caller's tenant users-row UUID (identity-read, TKT-125n). */
  user_id: string;
  /** CRK wrapped under `KEK_identity`, base64 (from the handoff). */
  wrapped_crk: string;
  wrapped_crk_nonce: string;
  /** `rootKEK` wrapped under the OPAQUE-export-derived KEK, base64. */
  wrapped_rootkek: string;
  wrapped_rootkek_nonce: string;
  /** The exact salt the ceremony consumed, base64 (non-secret). */
  rootkek_wrap_salt: string;
}

/** Store-leg ack (TKT-125k): `{ stored: true }`. */
export interface StoreWrappedKeysResponse {
  stored: boolean;
}

export interface RequestOptions {
  method?: 'GET' | 'POST';
  body?: unknown;
  bearer?: string | null;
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

import { getCachedToken } from '@/lib/token-store';

/** Reusable bearer token accessor for authenticated calls. */
function getBearerToken(): string | null {
  return getCachedToken();
}

export const authApi = {
  /** Fetch OPAQUE server public info from the Gateway. */
  async getPublicInfo(): Promise<PublicInfoResponse> {
    return request<PublicInfoResponse>('/auth/public-info', {
      method: 'POST',
      bearer: getBearerToken(),
    });
  },

  /** Start OPAQUE login: send sub + credential_request, receive attempt_id + credential_response. */
  async authLoginStart(
    sub: string,
    credentialRequest: string,
  ): Promise<LoginStartResponse> {
    return request<LoginStartResponse>('/auth/login', {
      method: 'POST',
      body: { sub, credential_request: credentialRequest },
      bearer: getBearerToken(),
    });
  },

  /** Finish OPAQUE login: send attempt_id + credential_finalization, receive Core JWT. */
  async authLoginFinish(
    attemptId: string,
    credentialFinalization: string,
  ): Promise<LoginFinishResponse> {
    return request<LoginFinishResponse>('/auth/login', {
      method: 'POST',
      body: {
        attempt_id: attemptId,
        credential_finalization: credentialFinalization,
      },
      bearer: getBearerToken(),
    });
  },

  /** Logout: clear server-side session state and return ack. */
  async authLogout(): Promise<LogoutResponse> {
    return request<LogoutResponse>('/auth/logout', {
      method: 'POST',
      bearer: getBearerToken(),
    });
  },

  /** Refresh an expiring Core JWT. */
  async authRefresh(token: string): Promise<RefreshResponse> {
    return request<RefreshResponse>('/auth/refresh', {
      method: 'POST',
      body: { token },
      bearer: token,
    });
  },

  /** Validate a Core JWT assertion (base64) and return the token payload. */
  async authValidate(assertion: string): Promise<ValidateResponse> {
    return request<ValidateResponse>('/auth/validate', {
      method: 'POST',
      body: { assertion },
      bearer: assertion,
    });
  },

  /** Revoke a Core JWT (Core-side revocation). */
  async authRevoke(token: string): Promise<RevokeResponse> {
    return request<RevokeResponse>('/auth/revoke', {
      method: 'POST',
      body: { token },
      bearer: token,
    });
  },

  /** Enroll step 1: start OPAQUE registration. */
  async authEnrollStart(
    sub: string,
    registrationRequest: string,
  ): Promise<{ registration_response: string }> {
    return request<{ registration_response: string }>('/auth/enroll', {
      method: 'POST',
      body: { sub, registration_request: registrationRequest },
    });
  },

  /** Enroll step 2: finish OPAQUE registration. */
  async authEnrollFinish(
    sub: string,
    registrationUpload: string,
  ): Promise<EnrollFinishResponse> {
    return request<EnrollFinishResponse>('/auth/enroll', {
      method: 'POST',
      body: { sub, registration_upload: registrationUpload },
    });
  },

  /**
   * Identity read (TKT-125n): the caller's own tenant users-row UUID.
   *
   * Identity is the credential, not the body — the request carries no
   * tenancy and no identity fields; the tenant comes strictly from the
   * bearer's binding server-side. `bearer` MUST be the tenant-bound
   * bootstrap credential (TKT-080), never a Core JWT.
   */
  async fetchCallerIdentity(
    bearer: string | null,
  ): Promise<CallerIdentityResponse> {
    return request<CallerIdentityResponse>('/auth/identity', {
      method: 'POST',
      bearer,
    });
  },

  /** Fetch wrapped key blobs from the Gateway (TKT-125i). */
  async fetchWrappedKeys(): Promise<WrappedKeysResponse> {
    return request<WrappedKeysResponse>('/auth/wrapped-keys', {
      method: 'POST',
      bearer: getBearerToken(),
      body: { kind: 'fetch' },
    });
  },

  /**
   * Store the caller's wrapped key blobs (TKT-125k `kind: 'store'`).
   *
   * `bearer` MUST be the tenant-bound bootstrap credential (TKT-080) —
   * the store authenticates on the credential's binding, never on a
   * Core JWT, and Core resolves the tenant from that binding. The
   * `user_id` is the identity-read value (TKT-125n); the blobs and the
   * salt are exactly what the ceremony produced (the salt MUST be the
   * one the ceremony consumed — a different salt yields an unwrappable
   * `wrapped_rootkek`).
   */
  async storeWrappedKeys(
    input: StoreWrappedKeysRequest,
    bearer: string | null,
  ): Promise<StoreWrappedKeysResponse> {
    return request<StoreWrappedKeysResponse>('/auth/wrapped-keys', {
      method: 'POST',
      bearer,
      body: { kind: 'store', ...input },
    });
  },
};
