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
  /**
   * TKT-416f: the distinct refresh credential emitted by the Gateway when
   * Core carried one. Opaque to the client — forwarded transiently to the
   * BFF in the same login POST body, never cached or written to JS storage.
   */
  refresh_token?: string;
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

/**
 * Wrapped key blobs returned by the Gateway (TKT-125i).
 *
 * Edge key names are EXACTLY the gateway DTO's — the Gateway encodes an
 * absent position as `''` (Buffer → base64 of length 0), never omitting
 * the key, so every field is present on every response.
 *
 * TKT-125o: positions 9-11 (`wrapped_own_data_key`,
 * `wrapped_own_data_key_nonce`, `own_data_kek_salt`) are the identity
 * row's own-data bundle, TRANSPORTED on both legs but served OUTSIDE
 * Core's completeness gate — an empty value legitimately means
 * "enrolled, own-data key not yet wrapped", so these three are OPTIONAL
 * here and `''` is the legal pre-wrap state, NOT an error and NOT the
 * generic miss. Positions 6-8 (`wrapped_privkey`,
 * `wrapped_privkey_nonce`, `kek_salt`) are the provider row's bundle,
 * served on the provider leg ONLY, so `''` is likewise their legal
 * consumer-leg state and they are OPTIONAL for exactly the same reason
 * (TKT-257): a consumer caller must not treat an empty value as a blob
 * to unwrap. Nothing here consumes the own-data key yet: the unwrap
 * wiring is TKT-125i's lane.
 */
export interface WrappedKeysResponse {
  wrapped_crk: string;
  wrapped_crk_nonce: string;
  wrapped_rootkek: string;
  wrapped_rootkek_nonce: string;
  rootkek_wrap_salt: string;
  /** TKT-125o position 6; `''` on the consumer leg (provider-leg only). */
  wrapped_privkey?: string;
  /** TKT-125o position 7; `''` on the consumer leg (provider-leg only). */
  wrapped_privkey_nonce?: string;
  /** TKT-125o position 8; `''` on the consumer leg (provider-leg only). */
  kek_salt?: string;
  /** TKT-125o position 9; `''` until the own-data key is wrapped. */
  wrapped_own_data_key?: string;
  /** TKT-125o position 10; `''` until the own-data key is wrapped. */
  wrapped_own_data_key_nonce?: string;
  /** TKT-125o position 11; `''` until the own-data key is wrapped. */
  own_data_kek_salt?: string;
  /**
   * TKT-125r position 12 — `KEK_identity` wrapped under `rootKEK` (ADR-026
   * registry row 5). Served OUTSIDE Core's completeness gate, mirroring the
   * 9-11 precedent: a row sealed before this ticket is NULL on the column,
   * and the Gateway encodes that as `''` (or, until the gateway half lands,
   * omits the key entirely) — so an absent value is the LEGAL pre-seal
   * state, read as DEFERRED by the page and NEVER fabricated into a blob.
   */
  wrapped_kek_identity?: string;
  /** TKT-125r position 13 — the identity wrap's nonce; same absent-leg ruling. */
  wrapped_kek_identity_nonce?: string;
}

/**
 * Enroll-finish response (TKT-125k): the ack plus the enrolled `sub`, the
 * (empty — unbound) tenant id, and the fresh bootstrap credential. The
 * credential is opaque base64 bytes at the edge; like every credential
 * here it is NEVER logged.
 *
 * `tenant_id` is truthfully `''` at finish: no tenant exists yet, so the
 * client sources the real tenantId from the validated login JWT
 * (TKT-125l) and never uses this value as ceremony context.
 */
export interface EnrollFinishResponse {
  enrolled: boolean;
  /** The enrolled tenant-local `sub` echoed back by the gateway. */
  sub: string;
  /** Always `''` at finish — the credential is unbound until join. */
  tenant_id: string;
  /** Fresh registration-session token (TKT-080), opaque base64 bytes. */
  bootstrap_credential: string;
  expires_in: number;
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
  /**
   * The caller's tenant users-row UUID. On the C-side post-join path this
   * is `LoginFinishResponse.subject` — the server-assigned id the login
   * JWT carries, cross-checked equal to the JWT subject by the landed
   * TKT-125k store leg. Never a literal, never client-derivable (it is a
   * server-side v5 over the anchor id + tenant scope).
   */
  user_id: string;
  /** CRK wrapped under `KEK_identity`, base64 (from the handoff). */
  wrapped_crk: string;
  wrapped_crk_nonce: string;
  /** `rootKEK` wrapped under the OPAQUE-export-derived KEK, base64. */
  wrapped_rootkek: string;
  wrapped_rootkek_nonce: string;
  /** The exact salt the ceremony consumed, base64 (non-secret). */
  rootkek_wrap_salt: string;
  /**
   * TKT-125r positions 12-13 — `KEK_identity` wrapped under `rootKEK`
   * (ADR-026 registry row 5), base64 (from the birth handoff).
   *
   * OPTIONAL per the 2026-10-12 optional-store ruling: an absent position
   * means "do not write this column" (the gateway implements it as
   * COALESCE/conditional SET), so a client built before this ticket — which
   * posts only positions 1-5 — is never refused. The C-side birth ALWAYS
   * sends them: the ceremony produces the wrap at birth
   * (`post-join-ceremony.ts`).
   */
  wrapped_kek_identity?: string;
  wrapped_kek_identity_nonce?: string;
  /**
   * TKT-125u positions 9-11 — the own-data bundle: the own-data key
   * wrapped under the own-data KEK (ADR-026 registry row 8 / S5.2) with its
   * first-class 12-byte nonce, plus the non-secret 32 B salt the own-data
   * KEK derivation consumed (S5.1, ADR-026:480).
   *
   * OPTIONAL per the 2026-10-12 optional-store ruling, exactly like the
   * identity pair above: an ABSENT position means "do not write this
   * column" (the gateway implements it as COALESCE/conditional SET), so a
   * client built before this ticket — which posts only positions 1-5 — is
   * never refused, and a re-store of positions 1-5 alone can never NULL a
   * sealed own-data wrap. The C-side birth ALWAYS sends all three: the
   * ceremony produces the wrap at birth (`post-join-ceremony.ts`).
   *
   * The salt is non-secret and MUST travel — the derivation is HKDF over
   * the CRK with that salt, so a store without it produces a wrap that can
   * never be opened. Only the plaintext KEK is barred from this type; see
   * AC8.
   */
  wrapped_own_data_key?: string;
  /** The own-data wrap's fresh 96-bit nonce, base64. */
  wrapped_own_data_key_nonce?: string;
  /** The exact salt the own-data KEK derivation consumed, base64 (non-secret). */
  own_data_kek_salt?: string;
}

/** Store-leg ack (TKT-125k): `{ stored: true }`. */
export interface StoreWrappedKeysResponse {
  stored: boolean;
}

/**
 * Store request for `POST /api/v1/auth/provider-wrapped-keys` (TKT-051o).
 * All four blobs are required, base64 (standard alphabet, via
 * `bytesToBase64` — no hex anywhere on this leg). The request carries NO
 * provider id and NO `kind` field: the gateway resolves the provider row
 * from the caller's own identity (the bearer), never from a
 * caller-supplied field. The private key is never in this payload — the
 * client posts the wrapped privkey, its nonce, the pubkey, and the
 * non-secret `kek_salt` only.
 */
export interface StoreProviderWrappedKeysRequest {
  /** 32 B provider long-term X25519 pubkey, base64. */
  pubkey: string;
  /** Privkey wrapped under the provider KEK (32 B + 16 B tag = 48 B), base64. */
  wrapped_privkey: string;
  /** The wrap's fresh 96-bit nonce (12 B), base64. */
  wrapped_privkey_nonce: string;
  /** The exact 32 B salt the provider-KEK derivation consumed, base64 (non-secret). */
  kek_salt: string;
}

/**
 * Store ack (TKT-051o): stored lengths only — no key bytes are echoed.
 * `pubkey_len` is 32, `wrapped_privkey_len` is 48,
 * `wrapped_privkey_nonce_len` is 12, and `kek_salt_len` is 32.
 */
export interface StoreProviderWrappedKeysResponse {
  pubkey_len: number;
  wrapped_privkey_len: number;
  wrapped_privkey_nonce_len: number;
  kek_salt_len: number;
}

export interface RequestOptions {
  method?: 'GET' | 'POST';
  body?: unknown;
  bearer?: string | null;
  idempotencyKey?: string;
  /**
   * Opaque provider capability (TKT-396). Sent as an auth-style
   * `x-invite-token` header, never in a JSON body. Optional: absent means
   * no header at all (legacy callers keep their original request shape).
   */
  inviteToken?: string;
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
  // TKT-396: the signed auto-release capability is an opaque pass-through
  // carried as `x-invite-token` (Core's gRPC metadata key). Set it only when
  // a token is actually present — no empty header for legacy callers — and
  // never log the value.
  if (opts.inviteToken) headers['x-invite-token'] = opts.inviteToken;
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
import {
  onProtectedResponse,
  type SessionView,
} from '@/lib/auth/refresh-single-flight';

/** Reusable bearer token accessor for authenticated calls. */
function getBearerToken(): string | null {
  return getCachedToken();
}

/**
 * TKT-416d / ADR-017b D9 — the production trigger for a protected 401.
 *
 * `GET /api/auth/session` is the ONLY carrier of the BFF's
 * `code: 'access_token_expired'` discriminator; the Gateway collapses
 * expiry into a generic 401. This read hands the status and body to
 * `onProtectedResponse` ONLY when the BFF answered with a failing status,
 * so a 403, a validation denial and any non-expiry 401 keep their original
 * outcome and start no rotation.
 *
 * The rotation itself stays on the BFF path (`/api/auth/refresh` → Gateway
 * → Core) and rehydrates through one idempotent session GET — that read is
 * the retry of the failed session read. No non-idempotent request is
 * replayed, no token is read or stored here, and no lifetime is pinned.
 */
export async function fetchProtectedSession(): Promise<SessionView | null> {
  let res: Response;
  let body: unknown = null;
  try {
    res = await fetch('/api/auth/session', { method: 'GET' });
    try {
      body = await res.json();
    } catch {
      body = null;
    }
  } catch {
    return null;
  }

  if (!res.ok) {
    const outcome = await onProtectedResponse(res.status, body);
    if (outcome === null || !outcome.rotated) return null;
    // Rehydration already retried the session read and echoed only
    // authenticated/subject/roles — no token and no expiry field.
    return outcome.session;
  }

  const data = body as {
    authenticated?: unknown;
    subject?: unknown;
    roles?: unknown;
  } | null;
  if (data?.authenticated !== true) return null;
  return {
    authenticated: true,
    subject: typeof data.subject === 'string' ? data.subject : '',
    roles: Array.isArray(data.roles)
      ? (data.roles as unknown[]).filter(
          (role): role is string => typeof role === 'string',
        )
      : [],
  };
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

  /**
   * Enroll step 1: start OPAQUE registration.
   *
   * TKT-396: `inviteToken` is the server-signed provider capability the
   * wizard captured from SubmitEvidence. It is echoed opaquely as the
   * `x-invite-token` header on BOTH enroll legs and omitted entirely for
   * legacy callers such as `/auth/register`. It never appears in the body.
   */
  async authEnrollStart(
    sub: string,
    registrationRequest: string,
    inviteToken?: string,
  ): Promise<{ registration_response: string }> {
    return request<{ registration_response: string }>('/auth/enroll', {
      method: 'POST',
      body: { sub, registration_request: registrationRequest },
      inviteToken,
    });
  },

  /** Enroll step 2: finish OPAQUE registration (TKT-396: capability header echo). */
  async authEnrollFinish(
    sub: string,
    registrationUpload: string,
    inviteToken?: string,
  ): Promise<EnrollFinishResponse> {
    return request<EnrollFinishResponse>('/auth/enroll', {
      method: 'POST',
      body: { sub, registration_upload: registrationUpload },
      inviteToken,
    });
  },

  /**
   * Fetch wrapped key blobs from the Gateway (TKT-125i).
   *
   * `bearer` defaults to the cached Core JWT (every existing caller).
   * The C-side post-join read-before-write passes the login JWT
   * explicitly so BOTH legs of that flow authenticate on the same
   * credential the store cross-checks (TKT-125l).
   */
  async fetchWrappedKeys(bearer?: string | null): Promise<WrappedKeysResponse> {
    return request<WrappedKeysResponse>('/auth/wrapped-keys', {
      method: 'POST',
      bearer: bearer ?? getBearerToken(),
      body: { kind: 'fetch' },
    });
  },

  /**
   * Store the caller's wrapped key blobs (TKT-125k `kind: 'store'`).
   *
   * `bearer` MUST be the post-login Core JWT on the C-side path: tenancy
   * comes strictly from the validated token's tenant claim and the
   * request's `user_id` is cross-checked equal to the JWT subject by the
   * landed store leg — so the bearer passed here and the `user_id` in
   * `input` must be the same login response's token/subject pair.
   *
   * The blobs and the salt are exactly what the ceremony produced: the
   * salt MUST be the one the ceremony consumed — a different salt yields
   * an unwrappable `wrapped_rootkek`.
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

  /**
   * Store the caller's provider long-term wrapped key material
   * (TKT-051o): `POST /api/v1/auth/provider-wrapped-keys`.
   *
   * `bearer` MUST be the post-login Core JWT: the gateway resolves the
   * provider row solely from the validated claim (`claims.Subject`) — the
   * request carries no field that selects a row. The body is `{ ...input }`
   * with NO `kind` field (unlike `storeWrappedKeys` above): exactly the
   * four base64 blobs, nothing else. The blobs are opaque bytes and are
   * never logged.
   */
  async storeProviderWrappedKeys(
    input: StoreProviderWrappedKeysRequest,
    bearer: string | null,
  ): Promise<StoreProviderWrappedKeysResponse> {
    return request<StoreProviderWrappedKeysResponse>(
      '/auth/provider-wrapped-keys',
      {
        method: 'POST',
        bearer,
        body: { ...input },
      },
    );
  },
};
