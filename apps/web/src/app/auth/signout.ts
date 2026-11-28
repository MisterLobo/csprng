/**
 * TKT-416d / ADR-017b D5 — sign-out client.
 *
 * Clears BOTH cookies through the BFF `DELETE /api/auth/session` route
 * and reaches Core revoke through the same-origin BFF
 * `POST /api/auth/revoke` route (which forwards through the Gateway
 * proxy). Browser code never calls the Gateway-only revoke client or
 * its upstream proxy path directly.
 *
 * Disclosure (`disclosure_signed_out_only`) says only that the session
 * was signed out — no extra claim beyond that fact.
 * The in-memory token cache is cleared through the existing
 * `setCachedToken` flow; no new JS-readable credential surface is made.
 *
 * Both legs are best effort and the outcome is one generic result, so a
 * caller cannot distinguish a revoke failure from a cookie-clear failure
 * or from success.
 */

import { setCachedToken } from '@/lib/token-store';

/** Narrow copy: signed out only, no account or device hint. */
export const SIGNOUT_COPY = 'You have been signed out.';

export interface SignoutResult {
  signedOut: boolean;
}

export async function signOut(): Promise<SignoutResult> {
  // Revoke first while the HttpOnly cookie is still attached; the BFF
  // route reads it server-side. Then clear both cookies through the BFF.
  try {
    await fetch('/api/auth/revoke', {
      method: 'POST',
      credentials: 'same-origin',
    });
  } catch {
    // Best effort: the outcome stays generic.
  }
  try {
    await fetch('/api/auth/session', {
      method: 'DELETE',
      credentials: 'same-origin',
    });
  } catch {
    // Best effort: the outcome stays generic.
  }
  setCachedToken(null);
  return { signedOut: true };
}
