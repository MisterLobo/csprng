/**
 * T2 → P1 invite-link contract (TKT-049 Slice D, coordination by contract).
 *
 * The invite token is a bearer credential (32-byte rand, base64url, UNIQUE)
 * delivered via email/SMS server-side and NEVER present in API responses
 * (contract freeze) — so the step-2 UI cannot and must not render a
 * copy-link. Delivery confirmation ("invite sent") is the complete step-2
 * UX for the link itself.
 *
 * Accept flow (`POST /v1/invitations/{token}/accept` sketch + P1 landing
 * page) is TKT-050's scope. The constant below pins the expected P1 landing
 * path so both slices link the same route; if TKT-050 picks a different
 * path, this constant follows it (record the change in both tickets).
 */

/** Expected TKT-050 P1 landing route for `?token=` invite links. */
export const PROVIDER_INVITE_ACCEPT_PATH = '/providers/invite/accept';

/** Token expiry recommendation (product to confirm in TKT-050): 7 days. */
export const INVITE_EXPIRY_RECOMMENDATION_DAYS = 7;
