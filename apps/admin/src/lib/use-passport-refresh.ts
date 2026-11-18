'use client';

/**
 * TKT-316o / ADR-004b (2026-11-16 persistent-passport amendment) /
 * M-Refresh-Binding (user ruling 2026-11-18): EVERY authentic wizard
 * render refreshes the passport TTL (sliding). One shared hook, mounted
 * at the top of every `/tenant-onboard/*` page component.
 *
 * M-Refresh-Discipline (backend-lead close-stage ratification 2026-11-18,
 * commit d4eb1c5e/2e5d3419 — AMEND): the refresh POST carries the page's
 * closed-set walk token when the caller knows it — `usePassportRefresh(step?)`.
 * The ops seam (`RefreshPassport`, apps/ops/TenantJourney/TenantJourneyEndpoints.cs,
 * ~lines 568-636) reads a JSON object body and takes the `step` string into
 * `RefreshAsync(passportId, slug, step, …)` → the mesh-internal
 * `RefreshPassportRequest.Step` (CorePassportBacking.cs); inside core the
 * single parameterized UPDATE slides `expires_at` by the mint-time lifetime
 * and, when a step is presented and inside the closed vocabulary, advances
 * the `walk_positions` furthest-step marker (forward-only, GREATEST) in the
 * same transaction. Without a step the marker is never fed and
 * BuildResumeRoute (~TenantJourneyEndpoints.cs:996) always falls back to
 * `/tenant-onboard/welcome?slug=…`. When the caller cannot name a step the
 * hook still fires the refresh with an empty body — the sliding TTL is
 * independent of the step feed, so pages with no vocabulary token keep
 * their TTL behaviour.
 *
 * Fire-and-forget by contract: on ANY failure — network unreachable,
 * non-2xx response (including 422 for an out-of-vocabulary step),
 * missing CSRF echo — the hook does nothing. It NEVER blocks rendering,
 * NEVER redirects and NEVER logs tokens or ids. The 422 case is NOT
 * retried: an out-of-vocabulary token is a permanent caller defect, not
 * a transient fault, so the response (and the TTL) simply does not slide
 * for that render.
 *
 * The refresh POST is same-origin and echoes the tenant CSRF cookie
 * (`AdminCsrfMiddleware` requires the echo on state-changing methods;
 * for session-bound renders the cookie mirrors the session token). When
 * the echo cookie is absent there is no authentic session on this
 * origin and the POST would be refused fail-closed, so none is issued.
 *
 * The seam path is defined here exactly once. Ops owns the wire
 * contract; the contract was verified against the code at HEAD on
 * 2026-11-18 (see the decision log): JSON body `{"step":"<token>"}` with
 * `Content-Type: application/json` when a step is presented; empty body
 * otherwise (the handler parses the raw bytes as JSON and treats a
 * missing/unparseable body as "no step", never as an error); an
 * out-of-vocabulary step replies 422 without touching a row; the
 * handler does not inspect Content-Type (the echo above still sends
 * `application/json` when a body is present, for hygiene).
 */
import { useEffect } from 'react';
import {
  attachCsrfToken,
  newRequestId,
  opsBase,
} from '@/lib/tenant-journey/api';

const PASSPORT_REFRESH_PATH = '/v1/passport/refresh';

/**
 * The closed walk vocabulary — the 17 step tokens pinned by the TKT-371
 * walk (user ruling 2026-11-16, welcome before payment): welcome 1 …
 * complete 17; `dashboard` is outside the family and is never a passport
 * position. No admin-side union existed at HEAD; this union is defined
 * from the canonical 17 tokens recorded in the ticket and in the ops
 * carrier `FirstAdminPassportWalk` (apps/ops/AdminEdge/PassportStore.cs —
 * byte-identical to the DDL CHECK in migration 000057 and the Go constant
 * `FirstAdminPassportWalkSteps`). Do NOT extend or reorder it without a
 * vocabulary ruling.
 */
export type TenantOnboardStep =
  | 'welcome'
  | 'payment'
  | 'organization'
  | 'team'
  | 'billing'
  | 'fees'
  | 'market-catalog'
  | 'add-ons'
  | 'cart-preview'
  | 'identity'
  | 'branding'
  | 'certifications'
  | 'public-directory'
  | 'integrations'
  | 'consent'
  | 'settings'
  | 'complete';

export function usePassportRefresh(step?: TenantOnboardStep): void {
  useEffect(() => {
    const headers: Record<string, string> = {
      'x-request-id': newRequestId(),
    };
    let body: string | undefined;
    if (step !== undefined) {
      body = JSON.stringify({ step });
      headers['Content-Type'] = 'application/json';
    }
    if (attachCsrfToken(headers, 'POST') === null) return;
    void fetch(`${opsBase()}${PASSPORT_REFRESH_PATH}`, {
      method: 'POST',
      credentials: 'same-origin',
      headers,
      body,
    }).catch(() => undefined);
  }, [step]);
}
