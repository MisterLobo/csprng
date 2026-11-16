<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316o — Ephemeral passport session: the necessary impl for a resumable, completetable first-admin walk (child of TKT-316)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, frontend, security
- **Status:** draft
- **Responsible agent:** backend-dev (build lane) — dispatch owed the user's explicit ruling; pre-flight first
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); backend-dev (implementation when dispatched); backend-lead (session-store half — buildable); frontend-dev (admin landing pins); security (custody half — passport/revoked/refusal classes — mandatory); frontend-lead/ devops-qa at close
- **Created:** 2026-11-16
- **Created at HEAD:** `f48aac8e7f30795d4140667d30c72ecbc1c73fad` (2026-11-16, measuring at cut)
- **Linked ADRs:** [ADR-004b](../adr/ADR-004b-ephemeral-first-admin-scope.md) — **accepted 2026-11-14** + three 2026-11-16 amendments (resume window = passport validity; reopen/re-invite resumes; persistent passport session; invalidated at completion via the D3 flip) · [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) — accepted 2026-11-14; D-Phase2-Resume-TTL closed by addition 2026-11-16 · [ADR-025](../adr/ADR-025-tenant-isolated-identity.md) — single-use invite semantics (unchanged) · [ADR-027](../adr/ADR-027-b1-admin-surface-separation.md) — two-origins discipline (`/tenant-onboard/*` passport home) · [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — journey transport · [ADR-004b D3](../adr/ADR-004b-ephemeral-first-admin-scope.md) — the flip lands the permanent rotation at `/complete`
- **Depends on:** TKT-316g (`done`) — the payment-step confirm and credentialing exist at HEAD · TKT-371 (`in-progress`) — the walk exists at HEAD and lands the walk entry pins · TKT-369 (`done`) — idempotent confirm exists at HEAD

> **Priority justification (P2).** Without this ticket the first-admin journey is not reproducible end-to-end: no composition at HEAD lets an ephemeral first-admin session persist across refreshes, resumes from the last step, or dies at completion. Not P1 (no exploit; the failure mode is loud dead-end); not P3+ (blocks the live-proof lane and every resumable walk step).

## Goal

Deliver the necessary, minimal trunk that makes the **ephemeral first-admin session resumable and invalidatable at completion** per ADR-004b's 2026-11-16 amendments:

1. The ops lane persists a **tenant-scoped, walk-bound passport record** minted at first-admin accept — survives restarts, refreshed on each walk step, bound to the passport TTL (7 calendar days from first-admin accept) and to the D1 admittance window (`wizard_in_progress`/`provisioning`).
2. While the passport is valid, **reopening the consumed accept page resumes the walk** — no second mint, no duplicate session, no denial/404. A successor invite for the same invitee joins the same passport session — no parallel session, no position reset.
3. Fresh first-admin accept lands at **`/tenant-onboard/welcome`** (not payment); re-entry routes to the **furthest saved step** (welcome for never-advanced).
4. **At `/complete`, the passport record is destroyed** — the resume path refuses forever for that org; the D3 flip rotates to permanent `b2.org_admin` per the accepted ADR-004b D3.
5. Outside validity (expired/revoked/completed), every re-entry fail-closes — the generic denial, no oracle leak.

## Scope

In scope — exactly these paths:

1. `apps/ops` — the passport record shape + the resume seam (carrier chosen at pre-flight: augmented `AdminSessionStore`-equivalent or dedicated record; pinned then, never here): tenant-scoped; persisted; TTL-mapped to the invite TTL; refreshed per authentic wizard step; never read after rotation/completion.
2. `apps/admin/src/app/accept/invite/page.tsx` + spec — accept landing routes pinned (welcome for fresh; resume for consumed-and-valid; oracle-relaxed only at the consumed case; no-oracle elsewhere).
3. `apps/admin/src/app/tenant-onboard/*` — no page bytes edited in this ticket (wrappers for passport refresh hooked at the page family land in a sibling ticket if needed); if any page-family slice is required for refresh-on-render, cut it separately at dispatch — never silently.
4. `apps/admin/src/lib/journey-store.ts` — memory-only remains unchanged; no passport/carrier fields on slices; the store persists nothing.
5. Venue for all proofs: **pgtest (`:15432`) only; never `5432`; never production; `CSPRNG_RLS_TEST_DATABASE_URL` where an RLS posture is exercised.**

Out of scope (never this ticket):
- **The mint lane (TKT-316n)** — out.
- **The live-proof harness (TKT-316p)** — builds on this ticket; out here.
- **`b2.org_admin_first`/`matrix.go`/`ParseRole`** — untouched; the passport is never a matrix resident; the flip is the D3 carrier only.
- **The walk pages byte-wise** — the admin page family is byte-frozen from other lanes.
- **ADR-041/041a/041a-full review folds** — untouched.

## Explicit blockers (named — owed by users/seams; no invented pins)

- **`M-Carrier` (passport record shape — augmented session vs dedicated table)** — owed by user ruling at the build dispatch or the pre-flight. The build brief pins it after the user rules; nothing may sweep in silently.
- **`M-Refresh-Binding`** — which render step refreshes the TTL (every authentic wizard render is candidate; landing-only is not acceptable; build pins at pre-flight).
- **`M-Succession-Invite`** — the ops answer for accept-by-new-invite-for-same-invitee (resume vs decline-with-denial) — pinned by the 2026-11-16 ruling (resume); build encodes it; no interpretation widened.
- **`M-Invalidation-Carrier`** — at `/complete`, the exact rotation steps (destroy passport record; flip permanent session carrier; mint the `b2.org_admin` record per existing D3 lane) — owed at build pin-out pre-flight.
- **`M-Phase2-Resume-TTL` numbers** — inline binding already woven into the ADR-011a amendment (window = passport validity); no separate number needs inventing.

## Acceptance criteria

- [ ] **AC1 — passport record minted at accept.** `acceptAdminInvite` mints a tenant-scoped passport record; persisted; bound to the invite's own TTL; deduped by invitee binding; readable by the resume seam — verified on venue (15432); no mint beyond first-admin.
- [ ] **AC2 — refresh on authentic wizard step.** Rendering/authoring any walk step from a passport-backed session refreshes validity (sliding TTL by step) — regressed fixture: refresh-plus-reload keeps session alive; TTL past expiry kills the walk; pinned test.
- [ ] **AC3 — resume seam.** Reopening the consumed accept page yields the resume route (`welcome` or furthest saved step); no 404 / no denial for consumed-while-valid; unknown token ⇒ generic denial; no oracle for cross-org tokens.
- [ ] **AC4 — fresh accept lands at welcome.** `/accept/invite?token=…` (fresh first-admin) → `/tenant-onboard/welcome` + `slug`; never payment; doc-pinned by addition at the build fold.
- [ ] **AC5 — successor invite joins the same walk.** Issuing a new invite for the same invitee and accepting it lands in the same passport session; position preserved; no duplicate session.
- [ ] **AC6 — invalidated at completion.** Walking `/complete`'s CTA executes the D3 rotation: passport destroyed; resume path refuses forever for that org; permanent `b2.org_admin` session persists; one-shot for the facet.
- [ ] **AC7 — outside validity ⇒ fail-closed.** Expired passport ⇒ refuse everywhere; no partial resume; no information leak.
- [ ] **AC8 — no oracle.** Unknown/unrelated tokens render the generic denial byte-identical to pre-change behaviour; no authz class leaks.
- [ ] **AC9 — venue.** All proofs on 15432; migration by Go-first chain; `.env` untouched; no `ops` production bytes; venue restarted clean-state for the invalidation case.
- [ ] **AC10 — gate.** `go vet ./...` exit 0; `npx tsc --noEmit` exit 0 for TS; jest for the admin accept page green; `node scripts/gate-doc-integrity.mjs` exit 0; `gate-adr-review-integrity` exit 0; commit messages carry `Refs: TKT-316o`; venue pinned.
- [ ] **AC11 — onboarding path unchanged for non-first-admins.** b2 invited audiences land at `/settings/tenant`; behaviour byte-identical.

## Implementation details

Nothing material at cut. The seam carrier is ruled at dispatch; build proposes two; user pins at the pre-flight. Every brief follows the [_structure-envelope_ contract for this family](../adr/ADR-004b-ephemeral-first-admin-scope.md) (accepted + three amendments). AC list above is the whole shape; no hidden contract decisions allowed.

## Verification

Commands owed at close (run by implementer and re-run by closer):

```
go test ./apps/ops/... ./apps/core/... -run 'Passport|Resume'  # venue 15432 only
cd apps/admin && npx jest src/app/accept/invite src/app/tenant-onboard  # green
git log --oneline -- '*.sql'                                # ⇒ empty
git diff --stat -- apps/ops/   # names exposed at close
```

## Audit (QA result + close-out, binding per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | Pre-flight loop | owed at dispatch |
| (pending) | (pending) | Build lane | owed at close |
| (pending) | (pending) | QA ladder (security custody-half + backend-lead buildable-half + database-lead if schema) — in parallel, A floor | owed at close — never the implementer |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-16 | **Cut as TKT-373 on 2026-11-16 and re-cast as TKT-316o on 2026-11-16** (by addition — family placement ruling): the ADR-004b passport/resume consuming build joins TKT-316 as a lettered sibling; file renamed by `git mv`; every `TKT-373` token inside the decision log stands byte-intact as record of the cut-time state. to ADR-004b's three 2026-11-16 amendments — resumable while valid; killed at completion; reopen/re-invite resumes** | The user ruled in-session `"if accepted but not completed can resume within session validity period"`, `"opening same link or sending new invite for same invitee should resume the onboarding session as long as valid"`, `"the ephemeral session should be resumable as long as valid and invalidated on completion"`, `"also if admin already accepted, jump straight to welcome page or if landed whatever the last session step saved"`. The amendments are pinned; the build does not exist at HEAD; no passport record is minted anywhere; nothing routes. | Folding into TKT-369 (Done — payment-step lane; wrong locus); folding into TKT-371 (in-progress; wrong class — frontend walk affordance not session); building without a ticket (rejected); releasing an in-memory resumability (rejected — dies to restart). |
| 2026-11-16 | **Cut is dispatch-neutral; the carrier shape is owed at dispatch ruling (user); pre-flight loop runs first; nothing here is dispatched** | Standing user rule: tickets are cut at the user's word; dispatch is separate; pre-flight is mandatory for money-adjacent lanes; this one is money-adjacent (first-admin + invite-accept family). | Dispatching at cut; implementing the ops half before the pre-flight; trusting agent dispatch without the user's word. |

## Amendment (2026-11-16) — scope widened by user ruling (by addition)

**User ruling (2026-11-16, in-session, verbatim):** "with everything or at least the critical paths fully wired"

**By addition only — the pin above now reads:**

- The admin page-family bytes are NOT frozen from this ticket where the wiring crosses the family. In scope as of this amendment: exactly the hooks necessary to make the passport flow end-to-end — accept landing pins on `apps/admin/src/app/accept/invite/page.tsx` (routing: fresh → welcome; re-open → furthest saved step; no-oracle elsewhere), the walk's entry routing on fresh accept (`welcome`), the `complete` page's rotation hook (the CTA at `/tenant-onboard/complete` executes the D3 rotation: passport destroyed, permanent `b2.org_admin` carrier persisted), and any page-family render marking a valid passport step (refresh wiring as ruled at dispatch). Every page byte edited by this ticket stays inside exactly those hooks; nothing else moves in the page family.
- The `/complete` rotation carrier binding is owed at build pre-flight (the carrier for the permanent `b2.org_admin` record — ops store shape vs tenant-record marker — is the build brief's choice); never invented silently; never smuggled in this amendment.
- Nothing about this amendment loosens: venue discipline (pgtest only; never 5432); fault-daily `payment/page.tsx` bytes (leave other lanes' work alone at all times); ADR byte-frozen lanes (ADR-041/041a/041a-full); `apps/web`; `.env`.
- TKT-316n (mint lane) executed under its own dispatch word, pending M-Carrier/M-ProductRows/M-MintRecovery/M-UnwrapClass/M-TagCeiling/M-ProviderAccountType user rulings. The live-proof harness (TKT-316p) depends on this ticket; it does not build the mint lane.

| 2026-11-16 | **Scope widened by user ruling (2026-11-16, in-session): 'with everything or at least the critical paths fully wired'** | The user ruled the companion is not to ship a half-wired passport: accept landing pins, welcome landing, the /complete rotation carrier wiring, and page-family refresh wiring are all in scope; page family otherwise untouched; venue discipline, foreign lanes, byte-frozen ADRs, apps/web all undisturbed. | Freezing the page family from the passport lane (rejected — ruling override); widening to the mint lane inside this ticket (rejected — separate ticket, separate dispatch); silently editing other pages (rejected — hooks only). |
