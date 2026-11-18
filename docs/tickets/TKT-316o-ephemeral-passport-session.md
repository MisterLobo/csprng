<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316o — Ephemeral passport session: the necessary impl for a resumable, completetable first-admin walk (child of TKT-316)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, frontend, security
- **Status:** in-progress
- **Responsible agent:** backend-dev (build lane) + frontend-dev (admin wiring) — dispatch authorized 2026-11-18 (user's word)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); backend-dev (implementation when dispatched); backend-lead (session-store half — buildable); frontend-dev (admin landing pins); security (custody half — passport/revoked/refusal classes — mandatory); frontend-lead/ devops-qa at close
- **Created:** 2026-11-16
- **Created at HEAD:** `f48aac8e7f30795d4140667d30c72ecbc1c73fad` (2026-11-16, measuring at cut)
- **Linked ADRs:** [ADR-004b](../adr/ADR-004b-ephemeral-first-admin-scope.md) — **accepted 2026-11-14** + three 2026-11-16 amendments (resume window = passport validity; reopen/re-invite resumes; persistent passport session; invalidated at completion via the D3 flip) · [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) — accepted 2026-11-14; D-Phase2-Resume-TTL discharged by addition in ADR-004b's 2026-11-16 amendments (`docs/adr/ADR-004b-ephemeral-first-admin-scope.md`, resume-leg rows; nothing landed in ADR-011a — ADR-011a is byte-untouched on 2026-11-16; its Deferred row is discharged by the ADR-004b amendment) · [ADR-025](../adr/ADR-025-tenant-isolated-identity.md) — single-use invite semantics (unchanged) · [ADR-027](../adr/ADR-027-b1-admin-surface-separation.md) — two-origins discipline (`/tenant-onboard/*` passport home) · [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — journey transport · [ADR-004b D3](../adr/ADR-004b-ephemeral-first-admin-scope.md) — the flip lands the permanent rotation at `/complete`
- **Depends on:** TKT-316g (`open`) — the payment-step confirm and credentialing exist at HEAD; TKT-316g is open at this HEAD, never done · TKT-371 (`done` — flipped 2026-11-17T00:43, commit `c351b77f`, close-ladder both halves ACCEPT at `70d19716`) — the walk exists at HEAD and lands the walk entry pins · TKT-369 (`done` — `384e6787`) — idempotent confirm exists at HEAD · TKT-316n (`draft`) · TKT-316p (`draft`)

> **Priority justification (P2).** Without this ticket the first-admin journey is not reproducible end-to-end: no composition at HEAD lets an ephemeral first-admin session persist across refreshes, resumes from the last step, or dies at completion. Not P1 (no exploit; the failure mode is loud dead-end); not P3+ (blocks the live-proof lane and every resumable walk step).

## Goal

Deliver the necessary, minimal trunk that makes the **ephemeral first-admin session resumable and invalidatable at completion** per ADR-004b's 2026-11-16 amendments:

1. The ops lane persists a **tenant-scoped, walk-bound passport record** minted at first-admin accept — survives restarts, refreshed on each walk step, bound to the passport TTL (7 calendar days from first-admin accept) and to the D1 admittance window (`wizard_in_progress`/`provisioning`).
2. While the passport is valid, **reopening the consumed accept page resumes the walk** — no second mint, no duplicate session, no denial/404. A successor invite for the same invitee joins the same passport session — no parallel session, no position reset.
3. Fresh first-admin accept lands at **`/tenant-onboard/welcome`** (not payment); a resumed accept while the passport is valid routes to welcome fresh **or** the furthest saved step — the furthest-step clause is expressible ONLY once the walk-position carrier is ruled (see `M-Walk-Position`); welcome-fresh resume remains binding and implementable today.
4. **At `/complete`, the passport record is destroyed** — the resume path refuses forever for that org; the D3 flip rotates to permanent `b2.org_admin` per the accepted ADR-004b D3.
5. Outside validity (expired/revoked/completed), every re-entry fail-closes — the generic denial, no oracle leak.

## Scope

In scope — exactly these paths:

1. `apps/ops` — the passport record shape + the resume seam (carrier chosen at pre-flight: augmented `AdminSessionStore`-equivalent or dedicated record; pinned then, never here): tenant-scoped; persisted; TTL-mapped to the invite TTL; refreshed per authentic wizard step; never read after rotation/completion.
   ***By addition 2026-11-17 errata:* the 2026-11-16 scope-widening fold supersedes any frozen-page reading; follow the file's Amendment section for binding bytes.**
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
- **`M-Phase2-Resume-TTL` numbers** — inline binding already woven into ADR-004b's 2026-11-16 amendment (resume window = ephemeral passport validity); no separate number needs inventing.
- **`M-Walk-Position`** — the walk-position carrier (the cell that makes "furthest saved step" expressible; ADR-004b amendment 3 records that nothing at HEAD carries walk position and "this ADR does not invent a cell"; it names the carrier as a consuming-build ruling). Owner: **user + backend-lead at build dispatch**; candidate carriers NOT chosen here (tenants-record cell vs tenant-schema row vs journey store persistence); blocks the furthest-step clause of resumed welcome; never an implementer's decision.
- **`M-Admittance-Read`** — the admittance-window read seam at accept/resume (ADR-004b D1 pins {wizard_in_progress, provisioning} as the admittance; the read seam at HEAD — `TenantJourneyEndpoints.cs` `AcceptInvitation` performs no stage read — must be added as a seam). Owner: **backend-lead at build dispatch**; never ruled by this fold, never an implementer's decision.

## Acceptance criteria

- [ ] **AC1a — passport record minted at accept.** `acceptAdminInvite` mints a tenant-scoped passport record; no mint beyond first-admin.
- [ ] **AC1b — passport record persisted.** Persisted; bound to the invite's own TTL.
- [ ] **AC1c — dedup by invitee binding.** Deduped by invitee binding.
- [ ] **AC1d — readable by the resume seam.** Readable by the resume seam — verified on venue (15432).
- [ ] **AC2a — refresh on authentic wizard step.** Rendering/authoring any walk step from a passport-backed session refreshes validity (sliding TTL by step).
- [ ] **AC2b — regressed fixture: refresh-plus-reload.** Refresh-plus-reload keeps session alive; pinned test.
- [ ] **AC2c — TTL past expiry kills the walk.** TTL past expiry kills the walk; pinned test.
- [ ] **AC3a — resume seam, welcome-fresh.** Reopening the consumed accept page yields the welcome-fresh resume route (binding today); no 404 / no denial for consumed-while-valid.
- [ ] **AC3b — furthest-step clause deferred.** The furthest-saved-step clause of the resumed welcome is deferred behind `M-Walk-Position`; this AC does not require it until that carrier is ruled.
- [ ] **AC3c — unknown token ⇒ generic denial.** Unknown token ⇒ generic denial.
- [ ] **AC3d — no oracle for cross-org tokens.** No oracle for cross-org tokens.
- [ ] **AC4a — fresh accept lands at welcome.** `/accept/invite?token=…` (fresh first-admin) → `/tenant-onboard/welcome` + `slug`.
- [ ] **AC4b — never payment.** Never payment.
- [ ] **AC4c — doc-pinned by addition at the build fold.** Doc-pinned by addition at the build fold.
- [ ] **AC5a — successor invite joins the same walk.** Issuing a new invite for the same invitee and accepting it lands in the same passport session.
- [ ] **AC5b — position preserved.** Position preserved — **only where the walk-position carrier is ruled at dispatch (`M-Walk-Position`; AC3b/Goal 3); absent that ruling, the welcome-fresh binding of AC3a applies; this AC does not require position preservation until that carrier exists.**
- [ ] **AC5c — no duplicate session.** No duplicate session.
- [ ] **AC6a — invalidated at completion.** Walking `/complete`'s CTA executes the D3 rotation.
- [ ] **AC6b — passport destroyed.** Passport destroyed.
- [ ] **AC6c — resume refuses forever for that org.** Resume path refuses forever for that org.
- [ ] **AC6d — permanent `b2.org_admin` session persists.** Permanent `b2.org_admin` session persists.
- [ ] **AC6e — one-shot for the facet.** One-shot for the facet.
- [ ] **AC7a — outside validity ⇒ fail-closed.** Expired passport ⇒ refuse everywhere.
- [ ] **AC7b — no partial resume.** No partial resume.
- [ ] **AC7c — no information leak.** No information leak.
- [ ] **AC8a — no oracle, generic denial.** Unknown/unrelated tokens render the generic denial byte-identical to pre-change behaviour.
- [ ] **AC8b — no authz class leaks.** No authz class leaks.
- [ ] **AC9a — venue.** All proofs on 15432.
- [ ] **AC9b — migration by Go-first chain.** Migration by Go-first chain (see Implementation details — the record venue/schema home is open at dispatch; this bar is corrected by addition there, never both).
- [ ] **AC9c — `.env` untouched.** `.env` untouched.
- [ ] **AC9d — no `ops` production bytes.** No `ops` production bytes — deployment-venue reading rides the deployment commit only (no local production binaries, no stage/prod artifacts in this lane); production-source changes are in scope per Scope item 1; the same open-by-addition rider AC9b carries. This AC carries no binary-freeze obligation beyond deploy/state targeting.
- [ ] **AC9e — venue restarted clean-state for the invalidation case.** Venue restarted clean-state for the invalidation case.
- [ ] **AC10a — `go vet`.** `cd apps/core && go vet ./...` exits 0 (apps/core per `go.work`; from repo root the bare pattern errors by construction); named output: `go vet ./...` exit 0.
- [ ] **AC10b — TS typecheck.** `npx tsc --noEmit` exits 0 for TS; named output: `npx tsc --noEmit` exit 0.
- [ ] **AC10c — jest for the admin accept page.** Jest for the admin accept page green; named output: jest suite exit 0.
- [ ] **AC10d — doc-integrity gate.** `node scripts/gate-doc-integrity.mjs` exits 0; named output: gate exit 0, REGRESSION=0.
- [ ] **AC10e — ADR-review-integrity gate.** `gate-adr-review-integrity` exits 0; named output: gate exit 0.
- [ ] **AC10f — commit messages carry `Refs: TKT-316o`.** Commit messages carry `Refs: TKT-316o`.
- [ ] **AC10g — venue pinned.** Venue pinned (15432 only; never 5432).
- [ ] **AC11a — onboarding path unchanged for non-first-admins.** b2 invited audiences land at `/settings/tenant`.
- [ ] **AC11b — behaviour byte-identical.** Behaviour byte-identical.

## Implementation details

The cut-time posture ("no hidden contract decisions allowed") does not survive contact with the tree at this HEAD. The following decisions are still owed, each owner-tagged, each explicitly open at dispatch; none may be chosen by the implementer; nothing here is ruled by this fold:

- **M-Carrier** — passport record shape (augmented session vs dedicated table). Owner: user ruling at the build dispatch (or pre-flight). Open.
- **M-Refresh-Binding** — which render step refreshes the TTL. Owner: build pins at pre-flight; every authentic wizard render is candidate; landing-only is not acceptable. Open.
- **M-Succession-Invite** — the ops answer for accept-by-new-invite-for-same-invitee. Ruled 2026-11-16: **resume**; build encodes it; no interpretation widened.
- **M-Invalidation-Carrier** — the exact rotation steps at `/complete` (destroy passport record; flip permanent session carrier; mint the `b2.org_admin` record per existing D3 lane). Owner: owed at build pin-out pre-flight. Nothing invented here.
- **M-Phase2-Resume-TTL** — discharged in ADR-004b's 2026-11-16 amendments (`docs/adr/ADR-004b-ephemeral-first-admin-scope.md`, resume-leg rows) — pointer only; no number invented here.
- **M-Walk-Position** — the walk-position carrier (the cell that makes "furthest saved step" expressible). Owner: user + backend-lead at build dispatch; candidate carriers NOT chosen here (tenants-record cell vs tenant-schema row vs journey store persistence); blocks the furthest-step clause of resumed welcome. Open.
- **M-Admittance-Read** — the admittance-window read seam at accept/resume (ADR-004b D1 pins {wizard_in_progress, provisioning} as the admittance; the read seam at HEAD — `TenantJourneyEndpoints.cs` `AcceptInvitation` performs no stage read — must be added). Owner: backend-lead at build dispatch. Open.
- **M-Dedup-Key** — the dedup key binding: invitee binding, named in AC1 only semantically; the exact binding key is not pinned here. Owner: **backend-lead at build dispatch**; candidate shapes (invitee binding + invite id + passport-epoch) never chosen here; blocks AC1a's dedup bar and AC5a/AC5b. Open.
- **M-Audit-Action** — the audit action string: must come from the closed D6 vocabulary; the exact string is not chosen here. Owner: **security at build dispatch**; must mine the closed D6 action vocabulary; no new class is ruled here. Open.
- **M-Refresh-Discipline** — the refresh-write discipline on the hot render path: how the sliding-TTL refresh write is disciplined against the wizard render path (per-step, coalescing, failure posture) is not ruled here. Owner: **backend-dev + backend-lead at build dispatch**; hot render path amplification discipline; never ruled here. Open.
- **M-Record-Side** — the record venue/schema home: Postgres Go-first chain vs ops store: no ruling exists. AC9b ("migration by Go-first chain") contradicts the all-`apps/ops`+`apps/admin` scope; it is corrected **by addition** here, never by edit and never both: if the record venue lands in the ops store, the Go-first-chain bar does not bind; if it lands Postgres via the Go-first chain, the bar stands as written. Owner: **user + database-lead + backend-lead at build dispatch**; never chosen here. The venue/schema home is explicitly open at dispatch.

By addition 2026-11-17: `M-InvoiceCollectionPath` and `M-RestrictedKeyPermissions` are deliberately absent from this ticket's owed set — named here as deliberate, not shipped here.

Every brief follows the [_structure-envelope_ contract for this family](../adr/ADR-004b-ephemeral-first-admin-scope.md) (accepted + three amendments). The AC list above is the whole shape; nothing in this section authorises an implementer to settle any of the owed decisions.

## Verification

Commands owed at close (run by implementer and re-run by closer):

```
go test ./apps/core/... -run 'Passport|Resume'   # Go paths only (go.work lists ./apps/core only); venue 15432 only
dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj  # ops is C# (apps/ops/CsPrng.Ops.csproj); the test project is apps/ops/Tests/CsPrng.Ops.Tests.csproj; venue 15432 only for RLS-flavored tests, never 5432
cd apps/admin && npx jest src/app/accept/invite src/app/tenant-onboard  # green
git diff --name-only <dispatch-base> -- '*.sql'   # ≡ empty (scope: this ticket's commits only; HEAD history cannot be emptied)
git diff --stat -- apps/ops/   # names exposed at close
```

Tooling verified at this fold's HEAD: `dotnet` 10.0.300 and `bun` 1.3.10 present; the ops test project exists at `apps/ops/Tests/CsPrng.Ops.Tests.csproj`; `go.work` lists only `./apps/core`; the pgtest venue (`:15432`) was closed/filtered at the fold-measuring instant (pod scheduling, not venue existence) — the bars name the venue, never a running pod; `npx tsc --noEmit` and jest are the TS/admin runners.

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
| 2026-11-16 | **Scope widened by user ruling (2026-11-16, in-session): 'with everything or at least the critical paths fully wired'** | The user ruled the companion is not to ship a half-wired passport: accept landing pins, welcome landing, the /complete rotation carrier wiring, and page-family refresh wiring are all in scope; page family otherwise untouched; venue discipline, foreign lanes, byte-frozen ADRs, apps/web all undisturbed. | Freezing the page family from the passport lane (rejected — ruling override); widening to the mint lane inside this ticket (rejected — separate ticket, separate dispatch); silently editing other pages (rejected — hooks only). |
| 2026-11-17 | **Pre-flight HOLD recorded (both halves, 2026-11-17); fold lands by this change; re-review owed unprimed at the new HEAD; 10-pass cap applies (TKT-258); no promotion authority is created; the dispatch ruling remains the user's.** | Technical half: HOLD, grade C+ — the false ADR-011a citation; the furthest-step clause's silent dependency (now `M-Walk-Position`); the Depends-on line false at HEAD; unmeetable verification bars; sufficiency C+; housekeeping orphan/fragment. Lifecycle half: HOLD — MECHANIC (verification bars unmeetable) · STALE (pointer / Depends-on / ADR-011a clause) · EXPRESS (AC-shape — compound boxes) · decision-log orphan (the scope-widening row sat outside the table, after the `## Amendment` prose; re-slotted VERBATIM into the table by this fold — a re-slot, not an edit; its bytes are unchanged). Fold lands by this change; re-review is owed unprimed at the new HEAD; the 10-pass cap applies (TKT-258); no promotion authority is created; the dispatch ruling remains the user's. | Re-grading or re-issuing verdicts in the fold (rejected — this fold remediates; verdicts belong to the re-read); dispatching on the fold (rejected — draft); editing the HOLD's findings away (rejected — recorded, not re-litigated). |
| 2026-11-17 | **Correction-by-addition: the 2026-11-16 cut row's sentence fragment ("…stands byte-intact as record of the cut-time state. **to** ADR-004b's three 2026-11-16 amendments…") — the intended predicate is named here; the broken row stands untouched.** | The cut row exists to satisfy the ticket's Linked-ADRs pointers and references ADR-004b's three 2026-11-16 amendments (resume-leg; persistent passport session; resume-semantics pin). No byte re-derives it. The fragment is not repaired in place (append-only discipline); this row is the correction by addition. | Editing the 2026-11-16 cut row to fix the fragment (rejected — append-only; the row stands byte-intact); deleting the fragment silently (rejected — history is not silently normalised). |
| 2026-11-17 | **Correction-by-addition: the 2026-11-17 dispatch pre-flight brief misstated two facts; the fold re-points both defects (F1/F2/F4); nothing widened, nothing ruled over.** | The brief (the Supervisor's) claimed ADR-011a carried the D-Phase2-Resume-TTL closure by addition 2026-11-16 — false; ADR-011a carries zero 2026-11-16 amendments, the discharge lives in ADR-004b (`docs/adr/ADR-004b-ephemeral-first-admin-scope.md`, resume-leg rows). It also claimed TKT-316g done — it is `open` at HEAD; TKT-371 was already flipped `done` at 2026-11-17T00:43 by the user's close word (commit `c351b77f`), not in-progress. The brief was the Supervisor's; the ticket fold re-points the two defects in F1/F2/F4; nothing widened, nothing ruled over. | Editing the brief or its record (rejected — not this lane's file, never edited here); treating the false citations as adjudicated (rejected — named false, re-pointed by addition); re-opening the HOLD's findings on the strength of the brief (rejected — the fold remediates the measured tree, not the brief's framing). |
| 2026-11-17 | **Split-shaped ACs recorded by addition: the acceptance criteria are now lettered sub-boxes AC1a… as of this fold; the parent numbering family is retained for the re-read.** | Every compound box joined by `;`/`and`/multiple commands was split into single-outcome lettered sub-boxes (AC1a, AC1b, … AC11b); AC10's commands each carry their own box with a named output; every box remains unchecked; ids are contiguous; letters do not break the numeric series. No bar whose substance was correct was changed; split shapes only; no scope widened by the split. | Re-lettering the numeric series (rejected — letters sit inside the existing numbering); ticking or un-ticking any box in the fold (rejected — ACs are the re-read's to grade); widening scope while splitting (rejected — split shapes only). |
| 2026-11-17 | **Second pre-flight HOLD fold (2026-11-17): technical HOLD, grade C+, at HEAD `96acbf3ef8c1` — blockers folded by addition: AC5b (M-Walk-Position dispatch-ruling rider), AC9d (deployment-venue rider), owed-decision enumeration tags (M-Dedup-Key, M-Audit-Action, M-Refresh-Discipline, M-Record-Side); advisory folded: Scope item 1 annotation by addition.** | An unprimed re-review at HEAD `96acbf3ef8c1` returned HOLD (C+). B1: AC5b's bare "Position preserved." silently re-introduced the unruled M-Walk-Position carrier — the exact dependency the fold narrowed elsewhere; by-addition rider now names the dispatch ruling (`M-Walk-Position`; AC3b/Goal 3), the AC3a welcome-fresh fallback absent that ruling, and states the AC does not require position preservation until the carrier exists. B2: AC9d's "no `ops` production bytes" contradicted Scope item 1, which mandates `apps/ops` production code; by-addition rider now scopes it to the deployment venue (no local production binaries, no stage/prod artifacts in this lane; production-source changes in scope per Scope item 1; the same open-by-addition rider AC9b carries; no binary-freeze obligation beyond deploy/state targeting). B3: four open items carried no M-id and no Owner line; they are now tagged by addition — M-Dedup-Key (backend-lead at build dispatch; candidate shapes (invitee binding + invite id + passport-epoch) never chosen here; blocks AC1a's dedup bar and AC5a/AC5b), M-Audit-Action (security at build dispatch; must mine the closed D6 action vocabulary; no new class ruled here), M-Refresh-Discipline (backend-dev + backend-lead at build dispatch; hot render path amplification discipline; never ruled here), M-Record-Side (user + database-lead + backend-lead at build dispatch; Postgres Go-first chain vs ops store never chosen here). Advisory: Scope item 1 carries a by-addition errata annotation (the 2026-11-16 scope-widening fold supersedes any frozen-page reading; the Amendment section governs binding bytes); `M-InvoiceCollectionPath` and `M-RestrictedKeyPermissions` are recorded absent from this ticket's owed set deliberately, not shipped. Re-review is owed unprimed at the new HEAD; the 10-pass cap applies (TKT-258); promotion is never on this verdict's word; the dispatch ruling remains the user's. | Re-grading or re-issuing the verdict in the fold (rejected — verdicts belong to the re-read); dispatching on the fold (rejected — draft); editing the HOLD's findings away (rejected — recorded, not re-litigated); wholesale rewrite of the four owed-decision lines (rejected — minimal truth fixes only, bytes kept where true); flipping Status or ticking any box (rejected — the re-read's to grade). |
| 2026-11-17 | **ERRATA — AC10a now names its working directory** | Pass-3 lifecycle half flagged AC10a as MECHANIC (no cwd pinned; the Verification block runs from the repo root, where root-covered `go vet ./...` deterministically errors — apps/core run was green, verified twice). The Supervisor re-seamed the bar to the apps/core module (matching `go.work`): one clause, no widen; zero other byte moves. User standing ruling 2026-11-17 authorizes autonomous fix loops with no hard blocker present. The pass-4 unprimed re-read will grade it. | Asking one word per line of fold (rejected — user ruling); `go vet ./apps/core/...` (equally valid spelling; the apps/core-cwd form mirrors how every other bar in this file sits inside the Go tree); meaningful-but-unverifiable cwd pins: rejected — `apps/core` is where `go.work` points; any other root is unmeetable by construction. |
| 2026-11-17 | **Draft → open auto-promotion at HEAD `536266504fee01b0a1ab1b2fe0d935691be46c72` — both pre-flight halves ACCEPT at this HEAD: technical (backend-lead, A−) and lifecycle (backend-testing — gates PASS, Decision-log re-threaded, no orphans/garbles)** | Standing directive 2026-11-14 (draft→open auto-promotion, TKT-258 lineage): both-half ACCEPT at the same HEAD ⇒ flip in the same commit as the flip record — no separate dispatch instruction required for the flip itself. The flip does NOT authorise the build; the dispatch ruling remains the user's; the ACs stay unticked; the ADR states (ADR-004b accepted; ADR-041f accepted; ADR-012g draft) untouched. | Dispatching on this flip (rejected — flip never authorises build; dispatch is user-ruled); folding or waiving anything in the same move (rejected — no content changes at promotion); waiting for a separate dispatch word to land the flip (rejected — standing directive makes promotion ride the ACCEPT commit). |
| 2026-11-18 | **Dispatch ruling: `begin` — Status flips open→in-progress; build authorized** | The user ruled in-session 2026-11-18: `begin 316o`. Dispatch authorized; Status flips open→in-progress at this commit; the README index row and the parent family-map row O are trued in the same change — row O's stale `draft` cell (untrued at the 2026-11-17 promotion) is trued to `in-progress` by the flip, by addition, named in this row. Implementer agents: backend-dev (ops durable plug behind the existing `AdminSessionStore` shape + Go-first migration + the resume/invalidate seams, Go + C#) + frontend-dev (accept landing pins + /complete rotation hook + page-family refresh wiring) + security (custody half — mandatory at close) + backend-lead (build seams: M-Admittance-Read, M-Dedup-Key, M-Refresh-Discipline, M-Invalidation-Carrier at build pre-flight; M-Audit-Action — security). **User rulings at dispatch (in-session 2026-11-18, verbatim): M-Carrier — augmented `AdminSessionStore` with a durable implementation plugged behind the existing shape (TKT-277a D8; per-origin stores; tenant-origin minted at accept; the durable backing behind the same `AdminSessionEntry` shape; never a second bespoke store). M-Record-Side — Postgres, Go-first migration chain (the 000057+ number; migration owed by AC9b's Go-first bar — the AC9d by-addition rider resolves to the Go-first path here). M-Walk-Position — a tenant-schema row carrying the walk-position (furthest-step) carrier; the furthest-step clause of AC3b/AC5b is unblocked and may now be met at the build (the `M-Walk-Position` dependency rides the ruling by addition, never invented, never widened). M-Refresh-Binding — EVERY authentic wizard page render refreshes the passport TTL (sliding); landing-only is not acceptable.** Build pins for the brief: venue pgtest only (never 5432); page-family bytes touched only for the named hooks (fresh → welcome at accept; resume route while the passport is valid; destroy at /complete via D3; TTL refresh at each authentic render); AC9b's Go-first chain binds; ACs stay unticked; ADR-004b (accepted; 2026-11-16 amendments) binding byte-frozen; the ADR-041 bytes untouched; M-Dedup-Key / M-Admittance-Read / M-Refresh-Discipline / M-Audit-Action / M-Invalidation-Carrier ride their named owners at build pre-flight, never wider than their homes. | Flip without dispatch ruling (rejected — bound to the user's word); dispatching into one lane only (rejected — the amendment binds both lanes' named hooks); folding the owed rulings into inferred defaults (rejected — these are the user's words, recorded verbatim); silently fixing row O's `draft` cell (rejected — named in this row, by addition); widening scope now (rejected — the amendment is binding) |


## Amendment (2026-11-16) — scope widened by user ruling (by addition)

**User ruling (2026-11-16, in-session, verbatim):** "with everything or at least the critical paths fully wired"

**By addition only — the pin above now reads:**

- The admin page-family bytes are NOT frozen from this ticket where the wiring crosses the family. In scope as of this amendment: exactly the hooks necessary to make the passport flow end-to-end — accept landing pins on `apps/admin/src/app/accept/invite/page.tsx` (routing: fresh → welcome; re-open → furthest saved step; no-oracle elsewhere), the walk's entry routing on fresh accept (`welcome`), the `complete` page's rotation hook (the CTA at `/tenant-onboard/complete` executes the D3 rotation: passport destroyed, permanent `b2.org_admin` carrier persisted), and any page-family render marking a valid passport step (refresh wiring as ruled at dispatch). Every page byte edited by this ticket stays inside exactly those hooks; nothing else moves in the page family.
- The `/complete` rotation carrier binding is owed at build pre-flight (the carrier for the permanent `b2.org_admin` record — ops store shape vs tenant-record marker — is the build brief's choice); never invented silently; never smuggled in this amendment.
- Nothing about this amendment loosens: venue discipline (pgtest only; never 5432); — recorded 2026-11-16 `payment/page.tsx` bytes (leave other lanes' work alone at all times); ADR byte-frozen lanes (ADR-041/041a/041a-full); `apps/web`; `.env`.
- TKT-316n (mint lane) executed under its own dispatch word, pending M-Carrier/M-ProductRows/M-MintRecovery/M-UnwrapClass/M-TagCeiling/M-ProviderAccountType user rulings. The live-proof harness (TKT-316p) depends on this ticket; it does not build the mint lane.
