/**
 * Bootstrap-credential storage (TKT-049 Slice D).
 *
 * Per the ticket's bootstrap row (TKT-070 pick, pointer here): a freshly
 * registered, membership-less user authorizes wizard T1 with the limited
 * registration-session token minted at registration completion. Invited
 * users skip bootstrap via the TKT-050 token-accept path.
 *
 * Store/attach discipline (do not invent a session scheme):
 * - stored in `sessionStorage` (tab-scoped; clears with the session),
 * - attached verbatim as `Authorization: Bearer …` on wizard API calls
 *   (see `../bootstrap-tenant-journey/api.ts` — the bearer quarantine;
 *   `../tenant-journey/api.ts` carries no bearer machinery),
 * - never logged, never read for any other purpose, no local verification
 *   (ops forwards, core enforces; TKT-052 fills verification).
 */

const STORAGE_KEY = 'csprng.bootstrap_credential';

function storage(): Storage | null {
  try {
    if (typeof window !== 'undefined' && window.sessionStorage) {
      return window.sessionStorage;
    }
  } catch {
    // Storage unavailable (SSR / blocked) — callers treat as absent.
  }
  return null;
}

/** Read the stored bootstrap credential, or null when absent. */
export function getBootstrapCredential(): string | null {
  const value = storage()?.getItem(STORAGE_KEY);
  return value && value.length > 0 ? value : null;
}

/** Persist the registration-session token after real auth completes. */
export function setBootstrapCredential(token: string): void {
  if (token.length === 0) return;
  storage()?.setItem(STORAGE_KEY, token);
}

/** Drop the credential (sign-out, wizard abandonment, provisioning done). */
export function clearBootstrapCredential(): void {
  storage()?.removeItem(STORAGE_KEY);
}
