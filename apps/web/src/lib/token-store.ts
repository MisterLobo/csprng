/**
 * In-memory token cache (TKT-070).
 *
 * Stores the Core JWT token in memory so it survives page
 * navigation but not hard refreshes. The cookie (`csprng_auth_token`)
 * is set separately via `setTenantCookie` for middleware/server-side
 * validation.
 */

let cachedToken: string | null = null;

/** Store the token in memory. */
export function setCachedToken(token: string | null): void {
  cachedToken = token;
}

/** Read the token from memory. */
export function getCachedToken(): string | null {
  return cachedToken;
}
