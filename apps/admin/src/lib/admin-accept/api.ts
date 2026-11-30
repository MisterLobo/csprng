/**
 * Admin-surface invite-accept client (ADR-027 D2/D5/D6(e), TKT-277e).
 *
 * The provider accept (`c.provider`) stays on the marketplace surface
 * (`apps/web/src/app/auth/provider-invite-accept/page.tsx`) and is NOT
 * duplicated here. The wire contract admits exactly the issuable invite
 * roles (`IssuableInviteRoles` in `apps/ops/TenantJourney/TenantJourneyDtos.cs`):
 * `c.provider`, `b2.org_admin`, `b2.org_member`. The client validates against
 * that set and fails closed on anything else.
 *
 * Entry discipline (D6(e)): UNAUTHENTICATED, token-authorized. The invite
 * token IS the capability — no pre-existing session is required or
 * accepted; accept creates the tenant-scoped session server-side, on this
 * (tenant) origin, and the token is consumed at accept (D8
 * accept-to-session transition). All failures collapse to one generic
 * denial (no enumeration): callers render a single message.
 *
 * Endpoints are the frozen-contract sketch (`POST /v1/invitations/{token}
/ * accept`, see `lib/tenant-journey/invite-link.ts`) served by `apps/ops`
 * after TKT-277d; the invite-context read (`GET /v1/invitations/{token}`)
 * returns the token-free view (`{ role, status, expires_at }` — exactly the
 * fields ops emits; no tenant name) the accept page renders. Exact paths
 * are verified against TKT-277d at integration — if 277d's contract
 * differs, this client follows it (recorded in TKT-277e's decision log).
 */

import { JourneyApiError } from '../tenant-journey/api';
import { attachCsrfToken, newRequestId, opsBase } from '../tenant-journey/api';
import { setBootstrapCredential } from '../tenant-journey/bootstrap-credential';
import {
  finishOpaqueRegistration,
  initOpaque,
  startOpaqueRegistration,
} from '../opaque-client';

/**
 * Issuable invite roles — the exact literals of `IssuableInviteRoles`
 * (`apps/ops/TenantJourney/TenantJourneyDtos.cs`). The wire type reuses the
 * RBAC matrix entries; anything else is rejected at the boundary.
 */
export type AdminInviteRole = 'b2.org_admin' | 'b2.org_member' | 'c.provider';

const ISSUABLE_INVITE_ROLES: readonly AdminInviteRole[] = [
  'b2.org_admin',
  'b2.org_member',
  'c.provider',
];

function isIssuableInviteRole(value: unknown): value is AdminInviteRole {
  return (
    typeof value === 'string' &&
    (ISSUABLE_INVITE_ROLES as readonly string[]).includes(value)
  );
}

/**
 * The token-free invite context, exactly as ops emits it on
 * `GET /v1/invitations/{token}`: `{ role, status, expires_at }`. No tenant
 * name and no audience claim exist on the wire — never render what ops
 * does not send.
 */
export interface AdminInviteContext {
  role: AdminInviteRole;
  status: string;
  expires_at: string;
  /**
   * TKT-316o — additive, unvalidated server pass-through. Present exactly
   * when the invite is consumed-and-valid and ops resolved the in-flight
   * walk's resume route (welcome-fresh or furthest saved step). The accept
   * page pushes a usable value verbatim and never re-derives it; a present
   * but unusable value fails closed to the one generic denial. Absent for
   * fresh invites. Typed `unknown` on purpose: the wire value is not
   * trusted, not rendered and not logged — only narrowed.
   */
  resume_route?: unknown;
}

export interface AcceptResult {
  tenant_slug: string;
  bootstrap_credential?: string;
  /**
   * TKT-316o — additive; server-authoritative resume route. When present,
   * the caller pushes it verbatim (never re-derives it); absent ⇒ the
   * pinned role-based landing rules apply. Same `unknown` discipline as
   * `AdminInviteContext.resume_route`.
   */
  resume_route?: unknown;
}

/** Generic denial — the ONLY message rendered for any accept failure. */
export const GENERIC_ACCEPT_DENIAL =
  'This invite is invalid, expired, or already used. Ask your administrator for a new invite.';

function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.floor(Math.random() * 1e9)}`;
}

/**
 * Load the token-free invite context (`{ role, status, expires_at }`).
 * Throws JourneyApiError on failure; pages collapse it to the generic
 * denial (unknown/expired/consumed are indistinguishable, D6(e)).
 *
 * Fail closed on the claim: a missing or non-issuable `role` throws the
 * same `invalid_or_expired` denial — the raw claim is never returned to
 * the caller and never rendered.
 *
 * Same wrapper posture as the tenant-journey client (TKT-277): same-origin
 * fetch, GET (safe method) so no X-CSRF-Token is sent — this response is
 * what issues the csprng.tenant.csrf cookie the accept POST must echo.
 */
export async function getAdminInviteContext(
  token: string,
  signal?: AbortSignal,
): Promise<AdminInviteContext> {
  let res: Response;
  try {
    res = await fetch(
      `${opsBase()}/v1/invitations/${encodeURIComponent(token)}`,
      { signal, credentials: 'same-origin' },
    );
  } catch {
    throw new JourneyApiError('gateway_unreachable', 'backend unreachable', 0);
  }
  if (!res.ok) {
    throw new JourneyApiError(
      'invalid_or_expired',
      GENERIC_ACCEPT_DENIAL,
      res.status,
    );
  }
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    throw new JourneyApiError(
      'invalid_or_expired',
      GENERIC_ACCEPT_DENIAL,
      res.status,
    );
  }
  const claim =
    body !== null && typeof body === 'object'
      ? (body as Record<string, unknown>)
      : {};
  if (!isIssuableInviteRole(claim.role)) {
    throw new JourneyApiError(
      'invalid_or_expired',
      GENERIC_ACCEPT_DENIAL,
      res.status,
    );
  }
  // Only `role` is fail-closed-validated (against the issuable set).
  // `status`/`expires_at` are passed through as strings when present;
  // a missing/non-string value degrades to '' rather than throwing —
  // ops always emits both, and the page renders neither verbatim.
  // `resume_route` passes through UNVALIDATED (TKT-316o): present ⇒ the
  // page narrows and fail-closes; never validated, rendered or logged here.
  return {
    role: claim.role,
    status: typeof claim.status === 'string' ? claim.status : '',
    expires_at: typeof claim.expires_at === 'string' ? claim.expires_at : '',
    resume_route: 'resume_route' in claim ? claim.resume_route : undefined,
  };
}

/**
 * Accept the invite. The response sets the tenant-scoped session cookie
 * same-origin (server-side session creation, D8); the client only reads
 * the tenant slug it is redirected to. No session identifier is ever
 * sent by or accepted from the client — fixation-safe by construction.
 *
 * CSRF (TKT-277, pre-auth double-submit): the accept POST must echo the
 * csprng.tenant.csrf cookie the GET context load issued in the
 * X-CSRF-Token header. If no cookie was issued (missing client-side), the
 * POST is never sent — the failure collapses to the one generic denial,
 * never to a silent/rejected request.
 */
/**
 * Enroll challenge (TKT-352c / ADR-041 D13): POST the OPAQUE `registration_request`
 * to the ops relay `POST /v1/invitations/{token}/enroll/start` (same-origin;
 * `apps/ops` relays the frame to Signal over the mesh-internal channel).
 * Body `{ sub, registration_request }` — `sub` is the normalized bound
 * email, presented verbatim (ops/Signal validate length-only). Returns the
 * `registration_response` the finish step consumes. Unauthenticated at the
 * session layer (the invite token is the capability — token-authorized
 * exactly as `/accept` is); CSRF-bound like the accept POST.
 *
 * Fail-closed (TKT-277 posture, mirrored): when the `csprng.tenant.csrf`
 * cookie cannot be echoed, `attachCsrfToken` returns null and NO fetch is
 * issued — the failure collapses to the one generic denial, never to a
 * relayed request without the echo. Carries `x-request-id` (fresh); no
 * `Idempotency-Key`, no `Authorization`.
 */
export async function enrollChallenge(
  sub: string,
  registrationRequest: string,
  token: string,
  signal?: AbortSignal,
): Promise<{ registration_response: string }> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    'x-request-id': newRequestId(),
  };
  // Echo the issued CSRF cookie; attachCsrfToken returns the token, or
  // null when state-changing with no cookie present — fail closed.
  if (attachCsrfToken(headers, 'POST') === null) {
    throw new JourneyApiError('invalid_or_expired', GENERIC_ACCEPT_DENIAL, 400);
  }
  let res: Response;
  try {
    res = await fetch(
      `${opsBase()}/v1/invitations/${encodeURIComponent(token)}/enroll/start`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          sub,
          registration_request: registrationRequest,
        }),
        signal,
        credentials: 'same-origin',
      },
    );
  } catch {
    throw new JourneyApiError('gateway_unreachable', 'backend unreachable', 0);
  }
  if (!res.ok) {
    throw new JourneyApiError(
      'invalid_or_expired',
      GENERIC_ACCEPT_DENIAL,
      res.status,
    );
  }
  return (await res.json()) as { registration_response: string };
}

/**
 * Produce the tenant-local OPAQUE `Record` from email + password
 * (TKT-277k / TKT-352c): WASM `startRegistration` → ops enroll challenge →
 * `finishRegistration`. The plaintext password never leaves the client
 * and is never transmitted — only the envelope is returned. The invite
 * `token` threads to the ops relay (`enrollChallenge`) — the token is the
 * relay's capability, exactly as it is for `/accept`.
 */
export async function produceRegistrationRecord(
  email: string,
  password: string,
  token: string,
  signal?: AbortSignal,
): Promise<string> {
  const sub = email.trim().toLowerCase();
  await initOpaque();
  const { clientRegistrationState, registrationRequest } =
    startOpaqueRegistration(password);
  const { registration_response } = await enrollChallenge(
    sub,
    registrationRequest,
    token,
    signal,
  );
  const finishResult = finishOpaqueRegistration(
    clientRegistrationState,
    registration_response,
    password,
  );
  if (!finishResult?.registrationRecord) {
    throw new Error('Opaque finishRegistration failed');
  }
  return finishResult.registrationRecord;
}

export async function acceptAdminInvite(
  token: string,
  email: string,
  record: string,
  signal?: AbortSignal,
): Promise<AcceptResult> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    'Idempotency-Key': newIdempotencyKey(),
  };
  // Echo the issued CSRF cookie; attachCsrfToken returns the token, or
  // null when state-changing with no cookie present.
  if (attachCsrfToken(headers, 'POST') === null) {
    throw new JourneyApiError('invalid_or_expired', GENERIC_ACCEPT_DENIAL, 400);
  }
  let res: Response;
  try {
    res = await fetch(
      `${opsBase()}/v1/invitations/${encodeURIComponent(token)}/accept`,
      {
        method: 'POST',
        headers,
        body: JSON.stringify({
          email: email.trim().toLowerCase(),
          record,
        }),
        signal,
        credentials: 'same-origin',
      },
    );
  } catch {
    throw new JourneyApiError('gateway_unreachable', 'backend unreachable', 0);
  }
  if (!res.ok) {
    throw new JourneyApiError(
      'invalid_or_expired',
      GENERIC_ACCEPT_DENIAL,
      res.status,
    );
  }
  const result = (await res.json()) as AcceptResult;
  // Stage the bootstrap credential (TKT-320 Item 2), mirroring the web
  // register call site: guarded, best-effort — accept success never
  // depends on staging, and this runs before the caller redirects into
  // the onboarding wizard, which reads via getBootstrapCredential().
  try {
    if (result.bootstrap_credential) {
      setBootstrapCredential(result.bootstrap_credential);
    }
  } catch {
    // Staging failed — the wizard reads find nothing and proceed; the
    // accept itself has already succeeded server-side.
  }
  return result;
}
