/**
 * TKT-416d / ADR-017b D9 — expiry-only, single-flight refresh seam.
 *
 * The trigger is reactive and narrow: only a 401 whose body carries the
 * byte-stable discriminator emitted by the 416c BFF
 * (`code: 'access_token_expired'`) starts a rotation. A 403, a validation
 * denial, or any other 401 returns `null` without touching the refresh
 * endpoint. There is no timer and no proactive refresh anywhere here.
 *
 * The lock is a per-tab module-level promise named `refreshInFlight`,
 * keyed by the current origin (the named carrier for backend-lead's
 * round-3 REACH residual). Concurrent expiry events await the SAME
 * promise, so the single-use `jti` is presented once, never twice — a
 * second presentation would look like reuse and revoke the whole family.
 * The flag is released in `finally` on both the success and failure path.
 *
 * No replay: the non-idempotent request that produced the 401 is never
 * re-issued. After a rotation the client rehydrates through the existing
 * `GET /api/auth/session` route and uses only its `authenticated`,
 * `subject` and `roles` fields — no token is read from a response, a
 * cookie, or script-readable storage. On any failure both cookies are
 * cleared through the BFF `DELETE /api/auth/session` path and the caller
 * gets one generic outcome with no enumeration.
 */

const REFRESH_PATH = '/api/auth/refresh';
const SESSION_PATH = '/api/auth/session';

/** Session fields only — never a token, an expiry, or a device hint. */
export interface SessionView {
  authenticated: boolean;
  subject: string;
  roles: string[];
}

/** One shared outcome for every caller of an in-flight rotation. */
export interface RefreshOutcome {
  rotated: boolean;
  session: SessionView | null;
  /** Single generic failure value — no reuse/expiry/credential detail. */
  genericFailure: boolean;
}

interface InFlight {
  origin: string;
  promise: Promise<RefreshOutcome>;
}

/** Named single-flight lock seam (per tab, keyed by origin). */
let refreshInFlight: InFlight | null = null;

function currentOrigin(): string {
  if (typeof window === 'undefined' || !window.location) return 'server';
  return window.location.origin;
}

/**
 * The exact trigger predicate. `body.code === 'access_token_expired'` is
 * the contract boundary with 416c; the literal expression is deliberate.
 */
export function isExpiryUnauthorized(
  status: number,
  payload: unknown,
): boolean {
  if (status !== 401 || typeof payload !== 'object' || payload === null) {
    return false;
  }
  const body = payload as { code?: unknown };
  return body.code === 'access_token_expired';
}

/** Rehydrate through the existing session route; echo no token. */
export async function rehydrateSession(): Promise<SessionView | null> {
  try {
    const res = await fetch(SESSION_PATH, {
      method: 'GET',
      credentials: 'same-origin',
    });
    if (!res.ok) return null;
    const data = (await res.json()) as {
      authenticated?: unknown;
      subject?: unknown;
      roles?: unknown;
    };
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
  } catch {
    return null;
  }
}

/** Clear BOTH cookies through the BFF path (best effort, generic). */
export async function clearSessionCookies(): Promise<void> {
  try {
    await fetch(SESSION_PATH, {
      method: 'DELETE',
      credentials: 'same-origin',
    });
  } catch {
    // Best effort: the client outcome stays generic either way.
  }
}

async function performRefresh(): Promise<RefreshOutcome> {
  let rotated = false;
  try {
    const res = await fetch(REFRESH_PATH, {
      method: 'POST',
      credentials: 'same-origin',
    });
    rotated = res.ok;
  } catch {
    rotated = false;
  }

  if (!rotated) {
    await clearSessionCookies();
    return { rotated: false, session: null, genericFailure: true };
  }

  const session = await rehydrateSession();
  if (session === null) {
    await clearSessionCookies();
    return { rotated: false, session: null, genericFailure: true };
  }
  return { rotated: true, session, genericFailure: false };
}

/**
 * Coalesce concurrent expiry events into exactly one rotation. The same
 * promise is returned to every caller until it settles; `finally` clears
 * the flag on success AND failure, so a later expiry can rotate again.
 */
export function runSingleFlightRefresh(): Promise<RefreshOutcome> {
  const origin = currentOrigin();
  if (refreshInFlight !== null && refreshInFlight.origin === origin) {
    return refreshInFlight.promise;
  }

  const promise: Promise<RefreshOutcome> = performRefresh().finally(() => {
    if (refreshInFlight !== null && refreshInFlight.promise === promise) {
      refreshInFlight = null;
    }
  });
  refreshInFlight = { origin, promise };
  return promise;
}

export interface ProtectedResponseOptions {
  /**
   * Injectable guard for session-only mode. Production leaves it absent:
   * the client cannot read the HttpOnly cookie, so it attempts the BFF
   * route and the BFF refuses generically when no refresh credential is
   * present. A caller that knows no credential exists can return false
   * here and no refresh request is made at all.
   */
  hasRefreshCredential?: () => boolean;
  /**
   * Contextual "Remember me" hint. Deliberately NOT an authorization
   * input: a remembered session is treated identically at every gate and
   * never emits a step-up or limiter bypass field.
   */
  remember?: boolean;
}

/**
 * Handle the outcome of a protected request. Returns `null` when the
 * response is not an expiry-caused 401 (no rotation, no replay); the
 * caller keeps the original failure. The failed request is NEVER
 * automatically re-issued — rehydration is the only follow-up.
 */
export async function onProtectedResponse(
  status: number,
  body: unknown,
  options: ProtectedResponseOptions = {},
): Promise<RefreshOutcome | null> {
  if (!isExpiryUnauthorized(status, body)) return null;
  if (
    options.hasRefreshCredential !== undefined &&
    !options.hasRefreshCredential()
  ) {
    return null;
  }
  return runSingleFlightRefresh();
}
