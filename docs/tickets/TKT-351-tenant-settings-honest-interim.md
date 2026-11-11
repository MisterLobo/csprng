<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant settings page renders an honest interim state for invite-accepted org seats

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** frontend-doc (author/cutter, 2026-11-11); frontend-dev (implementer, 2026-11-11); (pending) testing; (pending) QA; frontend-lead (closer)
- **Created:** 2026-11-11
- **Linked sessions:** `docs/sessions/2026-11-11.md`
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — the interim page is a deferred-work placeholder; it does NOT satisfy, and does not claim, the ADR-041 D3/D4 enforcement rows.
- **Linked tickets:** TKT-277e (admin UI slice that landed the page), TKT-320 (bootstrap-edge passthrough + `AcceptResult.bootstrap_credential` staging, dormant), TKT-330 (superseded redirect-contract note), TKT-350 (401 recovery affordance — kept and NOT invoked by the interim branch), TKT-316 family (`/tenant-onboard/*` and the integrations/branding/dashboard slices — explicitly out of scope here; they share the same dead-end and owe their own interim treatment, recorded as a follow-up owed to PM, not in this diff).

<!-- template note: bugfix type, so the reproduction section below is REQUIRED -->

## Goal

After an invite-accepted tenant-admin (`b2.org_admin` or `b2.org_member` — the page has no channel to distinguish them) lands on `/settings/tenant?slug=<slug>`, the page renders an **honest interim state** instead of bouncing to `/accept/invite`. The interim state shows ONLY what the page legitimately knows (the slug from the `?slug=` query param; the fact that the ADR-041 enforcement seam is not built) — no tenant field is rendered, no role or seat assertion is made (the page cannot verify either), no session existence claim is made, no Save control is offered, and no tenant-admin data is fetched, fabricated, or displayed as live. When ADR-041 D3/D4/D5 land, the same component renders live data automatically; this page is a render state of the same component, not a separate throwaway.

## Background / context

Verified on the live dev venue (`http://ggwp.csprng.io:3002`), 2026-11-11, with a CLI-minted probe invite accepted in a headless Chromium:

- `GET /accept/invite?token=…` → 200 page; `GET /v1/invitations/{token}` → 200
- `POST /api/v1/auth/enroll` → 200; `POST /v1/invitations/{token}/accept` → 200 (`{"status":"accepted","role":…,"tenant_id":"…","tenant_slug":"ggwp"}`; `csprng.tenant.session` cookie stored for `ggwp.csprng.io`, `HttpOnly; SameSite=Strict; Path=/`)
- Page router pushes to `/settings/tenant?slug=ggwp`; the page immediately fetches `/v1/tenants/ggwp` with no credential (`apps/admin/src/app/settings/tenant/page.tsx` → `tenantJourneyApi.getTenant(slug)`)
- Ops forwards to Core with no `authorization` metadata (`apps/ops/TenantJourney/TenantJourneyGrpcBackend.cs`; `apps/ops/TenantJourney/TenantJourneyService.cs:53-57`); Core denies at `journeySession()` → `authz.ValidateBootstrapCredential` (`apps/core/internal/server/journey_grpc.go:270-281`); ops `MapError` returns **HTTP 401 `{"code":"invalid_or_expired","message":"Authentication failed","request_id":"…"}`** (`apps/ops/TenantJourney/TenantJourneyService.cs:181-183`) — reproduced verbatim in the probe, through the same-origin rewrite.
- TKT-350's recovery wrapper (`apps/admin/src/lib/session-error.ts` `handleTenantJourneyError`) fires on that 401 and pushes to `/accept/invite` — the user experiences the accept → bounce loop. The single-use invite is consumed, so the landing page shows the generic accept denial.

ADR-041 (`docs/adr/ADR-041-tenant-admin-journey-transport.md`, Context line 29) cites this gap at HEAD verbatim: *"At HEAD, a cookie-session tenant cannot complete any D4 operation."* The real fix — origin-scoped predicates in ops (D4), structured tenant binding in the ops session + slug compare (D3 items 1–2), the mesh-internal core caller↔tenant assertion (D3 item 3), and the generic 404-style denial `MapError` mapping — stays **in ADR-041 Deferred with named owners and triggers**; none of it is implemented at HEAD. The user chose (2026-11-11) the honest-interim path over dispatching the enforcement build now. This ticket does NOT touch, claim, or partially satisfy that seam.

No channel from the invite-accept hop reaches this page: the `acceptAdminInvite` response carries `tenant_slug` (+ optional, dormant `bootstrap_credential`, TKT-320) — no role, no team-bound-session handle, no `tenant_id` staged, and staging one would widen the change. The query param `?slug=` is the only value the page holds and will ever hold with confidence.

## Scope

- In scope:
  - `apps/admin/src/app/settings/tenant/page.tsx` — restructure `SettingsInner` load handling into three explicit states: **live** (any successful load; behavior identical to HEAD), **interim** (a thrown load failure whose verified status is 401), and **error** (any other failure; behavior identical to HEAD's non-401 path: the alert renders the resolved message, no redirect). The interim state: names the slug from `?slug=`, names the ADR-041 enforcement seam as the reason tenant-admin data flows are not live, and renders NOTHING else about the tenant (no name, plan, status, currency, id, role, session claim). No Save/plan-select/payment/patch affordance renders in interim mode.
  - A pure decision helper (proposed: `apps/admin/src/lib/tenant-journey/settings-state.ts`): maps a load outcome (`{ ok: true, tenant } | { ok: false, error }`) to `{ kind: 'live' } | { kind: 'interim' } | { kind: 'error', message: string }`, with a jest spec beside it. 401 ⇒ interim; anything else ⇒ error; the helper does not branch on anything except the verified-401 verdict from the same `verifiableStatus` reasoning `session-error.ts` uses (re-stated tolerances: numeric `status === 401` on the error object, or `instanceof JourneyApiError` with `status === 401` — NOT "any 4xx", NOT string-matching on the message).
  - Missing-slug (`!slug`) path: stays at HEAD behavior (the early-return error render with the same text, no fetch, helper not involved), unchanged by this ticket.
  - The interim state keeps an explicit recovery anchor: `Re-open the accept page` → `/accept/invite`. It renders the terminal generic denial for consumed invites; that is the recorded, accepted trade-off (ADR-041 D6 requires a recovery affordance that does not strand; operator re-invite is the only dead-session recovery at HEAD).
  - `apps/admin/src/lib/session-error.ts` is NOT modified; `handleTenantJourneyError` keeps governing the other tenant-admin pages (documented by TKT-350) and MUST NOT be invoked on the interim branch.
  - `apps/admin/src/lib/tenant-journey/api.ts` is NOT modified — the frozen client and its byte-compatible contract stay untouched; the live call path is unchanged.
  - Non-401 "error" branch: message resolution follows the ONE recorded Decision-log choice — either helper-local `originalMessage` resolution inside `settings-state.ts`, or reuse of `handleTenantJourneyError(err, router)` for its non-401 `render` outcome (returning `message` unchanged as at HEAD). Which mechanism ships is recorded in the landing Decision-log amendment; exactly one ships, and a second mechanism on the same branch is a review failure. (The interim branch never reaches either — it swallows the verified 401 by design.)
- Out of scope / non-goals:
  - The ADR-041 D3/D4/D5/D6 seam itself — predicates split, session-binding, core assertion, generic-denial `MapError`, client bearer-quarantine, request-id/idempotency pinning — in any partial form, even "temporary".
  - `/tenant-onboard/*` pages (same dead-end shape; owed their own interim treatment under the TKT-316 family — flagged to PM as follow-up, NOT fixed here).
  - Any bootstrap-credential path (no mint, no staging, no `Authorization` header on tenant-admin calls) — D8/Q8 forbidden in this flow.
  - Any fetch other than the existing single `getTenant(slug)` on mount; no retry loop controls; no polling.
  - Any fabricated tenant value (a mocked name/plan/status is a defect, not a fallback) — pinned by AC4.
  - New dependencies; next config changes; ops/core/gateway changes; migrations.

## Reproduction

**Steps to reproduce**

1. Mint a tenant-admin invite on this dev venue: `cd apps/core && OPENBAO_CACERT=…/dev-ca.crt go run ./cmd/admin b1 send-invite --tenant-slug <slug> --email <mail> --app-base-url http://<tenant-host>:3002` (worked variants are recorded in `docs/sessions/2026-11-11.md`).
2. Open `http://<tenant-host>:3002/accept/invite?token=<token>` in a clean browser profile and accept (local OPAQUE enroll; the venue's email sender is a dev noop).
3. Observe landing on `/settings/tenant?slug=<slug>`.

**Expected** (this ticket's after-state): the interim state renders — the slug, the ADR-041 seam-pending statement, the `/accept/invite` recovery anchor; no Save control, no 401 → bounce loop.

**Actual** (at HEAD, verified 2026-11-11): `handleTenantJourneyError` (status 401) pushes the browser to `/accept/invite`; the consumed, single-use invite then renders the generic accept denial there. The user reports: "401 never goes away."

## Acceptance criteria

- [ ] AC1 — Pure helper exists (`apps/admin/src/lib/tenant-journey/settings-state.ts`) and maps: success ⇒ `{ kind: 'live' }`; `JourneyApiError` with numeric `status === 401` ⇒ `{ kind: 'interim' }`; any other error (including `JourneyApiError` `503` and a bare `Error`) ⇒ `{ kind: 'error', message: … }`. Pass bar: `cd apps/admin && npx jest <helper-spec>` exits 0 with all four cases listed in the run output.
- [ ] AC2 — On the 401 branch (or via the page spec's forced-401 stub of `tenantJourneyApi.getTenant`), the page renders the interim state: the slug text is present; the substring `Tenant-admin data flows` is present; the substring `ADR-041` is present; no `Save` / plan `select` / payment control is present; zero tenant-field values render; the recovery anchor text `Re-open the accept page` with `href="/accept/invite"` is present. Pass bar: page spec (renderer) or the helper+smoke spec asserts each of the six substrings/elements above; the spec file path is named in `## Audit`.
- [ ] AC3 — A successful `getTenant` (stubbed) renders the existing live form (inputs for name/industry/timezone/currency/website/plan, Save button) and no interim copy. Pass bar: page spec live-state case passes; the strings `Tenant-admin data flows` and `ADR-041` do NOT appear in the live render.
- [ ] AC4 — In interim mode the page issues no mutation: zero `PATCH`/`POST`/`PUT` fetch calls on mount, and no always-enabled control exists that would trigger one. Pass bar: page spec's interim case asserts zero mutating fetch calls were issued.
- [ ] AC5 — Copy discipline, mechanically pinned: (i) the interim copy consists EXACTLY of the pinned strings in Implementation details — the byte-comparison covers the whole interim user-facing string set, including the chrome lines (`Tenant settings`, `Slug: <slug>`), not just the four `wzAlert` lines; reviewer verifies each rendered string byte-for-byte against the pinned set — any extra user-facing string in the interim branch fails); (ii) the reviewer greps the interim copy for the exact forbidden phrase list `["is live", "now ready", "ready to use", "all set", "good to go", "synced", "provisioned", "verified", "\bactive\b", "\bavailable\b"]` and records ZERO matches outside the pinned negation phrase `not live yet` (that single phrase is expected and is NOT a match for any entry). Because the interim copy lands inside `page.tsx` (which also carries the live-form strings), the reviewer pins the grep scope to the interim branch's pinned strings only and records the exact grep pattern and its result in `## Audit` — a broader "grep the file" is not the bar and must not fail the live-form locus accidentally.
- [ ] AC6 — Regression hygiene: `cd apps/admin && npx tsc --noEmit` exits 0; `cd apps/admin && npx eslint <touched paths>` exits 0; the admin route still builds (`nx run admin:build` or documented equivalent in `## Verification`); the doc-integrity gate exits 0; `git status --porcelain` over the touched paths at review time is empty.

## Implementation details

- Helper (`settings-state.ts`, pure TS, no React import):
  `type SettingsLoadOutcome = { ok: true; tenant: TenantDetail } | { ok: false; error: unknown }`
  `type SettingsState = { kind: 'live' } | { kind: 'interim' } | { kind: 'error'; message: string }`
  Rule: `ok` ⇒ `live`. Otherwise, verified 401 ⇒ `interim` — the same `verifiableStatus` rule as `session-error.ts` (numeric status on the error object; `instanceof JourneyApiError` with `status === 401`; anything without a numeric status is NOT 401). Otherwise `error` with `message: originalMessage(err)` — re-implemented locally (never importing from a page) OR the page keeps HEAD behavior by calling `handleTenantJourneyError`; the implementer picks ONE and records it in the Decision log; both are lawful, mixing both two-message resolvers on the same branch is not.
- Page wiring (`SettingsInner`): one fetch through `tenantJourneyApi.getTenant(slug)` on mount (kept — do NOT strip the call). On outcome, branch on the helper:
  - live ⇒ existing JSX unchanged (including the `PLAN_OPTIONS` guard at the plan field).
  - interim ⇒ `wzPage` chrome; `wzHeaderTitle` `Tenant settings`; `wzHeaderSub` `Slug: <slug>`; a single `wzAlert wzAlertInfo role="status"` containing EXACTLY these four lines (final copy, byte-comparable to the spec):
    - `Tenant-admin data flows (read and write) are not live yet for this tenant.`
    - `They land with the ADR-041 D3/D4 enforcement seam — origin-scoped predicates, a structured session-to-tenant binding, and the core-side caller-to-tenant assertion.`
    - `This page fabricates no tenant field; the read failed and nothing was invented in its place.`
    - a plain anchor `Re-open the accept page` (`href="/accept/invite"`).
    No `Save` button, no inputs/selects, no other links.
  - error ⇒ existing `wzAlertError` block; the message comes from the recorded mechanism (helper-local resolution or `handleTenantJourneyError` per the decision log); no router navigation happens (the error path lands here only for non-401s; at HEAD any navigation case was the 401 case, now handled by interim).
- The live path is reached only through `live`; do not fork the field-setting `setState` calls per branch.
- Tests: spec file chosen at implementation time and recorded ("the implementer picks the testable seam and records the path in `## Audit`"); `jest.mock('@/lib/tenant-journey/api')` stubs `getTenant` for success/401/503 throw cases; bare-`Error` case covers the helper's conservative default.
- No new dependencies; the jest runner already works in `apps/admin` (TKT-320 evidence: `npx jest src/lib/admin-accept/api.spec.ts` exit 0).

## Plan

1. Cut `settings-state.ts` + spec; run the targeted jest box.
2. Rework `SettingsInner` to the three branches; pin the interim copy verbatim from Implementation details.
3. Record the chosen error-message mechanism in the Decision log (helper-local resolution vs `handleTenantJourneyError` reuse).
4. Verification: `tsc`, `eslint` on touched paths, targeted jest, admin build, doc-integrity gate.
5. Lifecycle: implementation (items 1–3) → testing (suite/coverage) → QA statics → frontend-lead code review (`A` floor — mandatory: tenant-origin UI for accepted seats, line count irrelevant) → closer files `## Audit`; flip `qa` → `done`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-11 | Priority P1 | This is the exact failure the invited tenant-admin hits on their FIRST post-accept landing; the bounce loop makes the accepted seat unusable. The device held a session ops minted; the UX breaks before any seam does. | P2 rejected: the journey is fully dead-ended today, not merely degraded. P0 rejected: no data exposure, no fabricated success is served — the failure denies. |
| 2026-11-11 | The interim page renders ONLY the slug (from `?slug=`); no role, no status, no name. The query param is the sole value the page holds with confidence. | Everything else — name/plan/id/seat role/session state — is not staged anywhere this page can read, and inventing it contradicts the ticket's own no-fabrication bar. The middleware classifies the ORIGIN (not the slug); the slug's local authority is the query param the accept router itself wrote (`accept/invite/page.tsx`). | Reading accept results from browser storage (rejected: widens scope, cross-page coupling). Rendering the seat role `b2.org_admin` (rejected: fabrication — `b2.org_member` invitees also land here with the same URL shape, and the page has no channel to distinguish them). Rendering "session exists" (rejected: at HEAD the 401 branch is precisely the wiped-in-memory-store case; the claim would be unfalsifiable-by-the-page and frequently false). |
| 2026-11-11 | The page KEEPS the `getTenant` call on mount even though it 401s at HEAD. | When the ADR-041 D3/D4 seam ships, the same build renders the live form — zero code motion. The interim is a render state of the same component, not a separate page, and no 401-branch behavior depends on removing the call. | Not calling at all (rejected: page never upgrades; the interim becomes permanent by accident). Redirecting on failure (rejected: reproduces the TKT-350 terminal bounce loop). |
| 2026-11-11 | The interim branch bypasses `handleTenantJourneyError`; the TKT-350 helper stays wired elsewhere. | TKT-350 navigates on 401 by design — correct for every other tenant-admin page, wrong here: the consumed invite turns it into a dead-end terminal denial for this exact user, which is the loop the user is stuck in. | Reusing the wrapper on this page (rejected: recreates the loop). Stripping TKT-350 wiring repo-wide (rejected: out of scope; the other pages' bounce behavior is unchanged). |
| 2026-11-11 | Interim trigger is a VERIFIED 401 ONLY; any other load failure lands on the HEAD-identical error branch. | A 503/outage narrated as "the ADR-041 seam isn't built" is a false claim about cause — the seam might be built by then; the failure would be infrastructure, not design. The honest split: 401 ⇒ design-seam pending; everything else ⇒ ordinary failure rendering (HEAD text). | Interim on ANY failure (rejected: false causation and hides real outages from the user). Error branch on 401 too (rejected: the 401 case is this ticket's target and must not collapse into the generic banner). |
| 2026-11-11 | Recovery anchor to `/accept/invite` is offered as the single affordance; TKT-350's redirect stays for other pages. | ADR-041 D6 requires an affordance that does not strand; operator re-invite is the only dead-session recovery at HEAD; the anchor documents it without inventing a re-auth flow. | Retry-button re-issuing the same request (rejected: no recovery exists at HEAD; a Retry button would lie). |
| 2026-11-11 | Supersedes the earlier cut's open positions (all pre-implementation): (a) the interim "any load failure" trigger ⇒ 401-only (per lane A/B); (b) rendering the seat role ⇒ dropped entirely (per lane A/B); (c) AC5's reviewer-grep bar ⇒ quantified forbidden phrase list with byte-match on the pinned copy set (per lane A/B); (d) line-range citation `journey_grpc.go:270-288` ⇒ `270-281` (measured lane A); (e) the misstatement "the middleware classifies the slug" ⇒ origin classification only (recorded here, not re-used). | Promotion pre-flight pass 1 (lanes A/B, this file) found the initial cut self-contradictory and one AC unmechanizable; these five rows are the corrected pins and are the operative ones. Failing to correct would land the ticket below the B− detail floor. | Editing history (rejected: decision log is append-only; supersede by addition). |
| 2026-11-11 | `first_admin` audiences never land here (`accept/invite/page.tsx` routes them to `/onboarding/organization`); `b2.org_member` and `b2.org_admin` DO land here identically, so the interim copy carries no audience claim. | The accept router is the sole audience signal on this origin; branching UI copy on it from this page would require channel that does not exist. ADR-041 D9 routes both audiences through `/accept/invite` → `/settings/tenant` for the non-first_admin path. | Audience-specific copy (rejected: no verified channel; invents facts). |
| 2026-11-11 | Promotion pre-flight pass 1 (lanes A/B) REQUESTED-CHANGES: AC5 unmechanizable, 401/any-failure contradiction, role fabrication, unpinned error-message mechanism, naming drift, citation drift — all fixed by the rows above; re-review owed regardless of self-grade. | Both lanes independently found the same contradictions plus distinct AC-mechanics defects; the house rule (B− floor, fixes then re-review, cap 10 passes, TKT-258) applies before any implementation dispatch. | Dispatching implementation on pass 1 without fixes (rejected: the promotion pre-flight is the gate the user's standing rule imposes). |
| 2026-11-11 | Promotion pre-flight pass 2 — lane A: ACCEPT (B+); lane B: REQUESTED-CHANGES (B+) on Scope-vs-Implementation contradiction only. AC5 chrome-pin added. Re-review owed before dispatch. | Lane B's single gating blocker had to land before dispatch per its verdict; lane A's finding 1 and its own non-blocking finding 3 (AC5 byte scope incl. chrome) were cheap to land in the same pass; recording both lanes' pass-2 grades preserves append-only history. | Dispatching on lane B's ACCEPT-not-granted state (rejected: promotion pre-flight requires dual ACCEPT under TKT-258). |
| 2026-11-11 | Pass-2 fix (lane B blocker 1, lane A finding 1 — resolved in the same edit set): Scope's error-branch bullet now DELEGATES to the recorded Decision-log mechanism (either helper-local `originalMessage` or non-401 `handleTenantJourneyError`), and AC5's byte-match explicitly covers the full interim user-facing string set including the chrome lines (`Tenant settings`, `Slug: <slug>`). | Lane B's pass-2 REQUESTED-CHANGES named exactly Scope L45 ("no re-implemented message logic") vs Implementation details L80 ("both lawful") — two binding, mutually-exclusive instructions; relaxing Scope to defer to the recorded choice removes the contradiction without narrowing the implementation either way. Lane A printed ACCEPT but noted the same tension; folding both corrections in the same edit set keeps the two lanes aligned. | Pinning exactly one mechanism now (rejected: both are lawful and the implementer's pick is recorded in the landing Decision-log row; forcing the pick here would pre-empt the implementer's testable-seam choice without a correctness gain). Removing the either/or clause entirely (rejected: a pinned decision without a recorded carrier is an invisible contract). |
| 2026-11-11 | Promotion pre-flight pass 3 — lane A ACCEPT (B+), lane B ACCEPT (A) after the pass-2→3 fix set (Scope delegation to the recorded Decision-log mechanism; AC5 chrome-pin incl. `Tenant settings`/`Slug: <slug>`; blank-line decision-log table tidy). Dual ACCEPT → Status draft to open. | The passing loop is the mechanical gate (TKT-258); no implementation artifact exists at flipping time, so this row claims promotion only. Append-only history is preserved; the pass-2/pass-3 rows remain verbatim above. | Promoting on a single ACCEPT (rejected: dual ACCEPT required). Staying at draft (rejected: index mirrors reality; the ticket is dispatchable). |
| 2026-11-11 | Implementation (frontend-dev): error-branch message mechanism chosen — helper-local resolution. `settings-state.ts` re-implements `originalMessage` locally (never imports from a page); the `{ kind: 'error', message }` verdict the page renders IS the helper's output, spec-pinned. `handleTenantJourneyError` is NOT called on the load path at all (interim branch bypasses it by design; error branch renders `state.message`). It remains wired in `onSave` (unchanged, as at HEAD) and on the other tenant-admin pages. | One resolver, one verdict object: the helper is a pure, side-effect-free decision point with no router in scope, so the page cannot accidentally navigate from the load catch — no need to reason "error outcomes are non-401 by construction" to rule out a `router.push`. The message resolution is unit-tested by `settings-state.spec.ts` (503 and bare-`Error` cases pin `message`). Option (b) would have left the helper's `message` dead weight (the page would render `handleTenantJourneyError`'s `render` outcome instead), required the same 401-by-construction argument to prove no navigation, and split message authority across two modules on one branch. | (b) — reuse `handleTenantJourneyError(err, router)` on the error branch — rejected: two resolvers on the branch (or a dead `message` field), and a navigating function on a path whose no-navigate guarantee would rest on the helper's classification rather than on construction. Keeping both mechanisms on one branch rejected outright by Scope. |

## Files touched

(filled on landing: `apps/admin/src/app/settings/tenant/page.tsx`, new `apps/admin/src/lib/tenant-journey/settings-state.ts{,.spec.ts}`, optional page spec, this ticket file, `docs/tickets/README.md`, `docs/sessions/2026-11-11.md`)

## Verification

To be filled on landing. Minimum: targeted jest (named spec), `npx tsc --noEmit`, `npx eslint <touched paths>`, admin build exit 0, `node scripts/gate-doc-integrity.mjs` exit 0.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-11 | Cut | frontend-doc | n/a (draft) | — | Ticket cut; promotion pre-flight owed before implementation. |
