# Ticket: Tenant-admin console — verification inbox and policy management
<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

- **Type:** feature
- **Priority:** P8
- **Tags:** frontend, backend, devops
- **Status:** in-progress
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer, pending); frontend-qa (QA, pending); supervisor (closer)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`
- **Parent:** `docs/tickets/TKT-103-vertical-policy-approval.md` (policy + approval workflow — this is the console-inbox slice; TKT-103a is the policy core it renders, TKT-103c the T2 join-policy review)
- **Depends:** TKT-103a (the state machine and precedence engine whose state this console displays and whose decisions it submits)

## Goal

A tenant admin can see the verification queue for their own tenancy, decide on
submitted evidence with a recorded reason, and review the effective policy for each
vertical — with every displayed default labelled as an assumption and every
override attributed to the actor who set it.

## Background / context

Cut from TKT-103's Scope on 2026-10-05: "Approval workflow: pending/rejected
states, tenant-admin inbox (console team table), reason on reject". TKT-103 has
been `open` and `unassigned` since 2026-09-15; this child exists so the console
work is dispatchable on its own rather than blocked behind the policy core.

Two things from the 2026-10-05 rulings shape this UI directly. First, **the
governance model changed**: the approver is the tenant admin and never B1
(user steer, 2026-09-15, reaffirmed in TKT-103's Decision log), so this console
has no platform-operator view of tenant verification queues. Second, **override is
scoped into permission classes** (TKT-103a), so the console must not present
"override" as one control — relaxing a regulated evidence requirement is a
different act from relaxing a non-regulated one, and the audit distinguishes them.

The admin-visibility question is still open and this ticket depends on the answer:
per TKT-103a's Risks, the default taken pending a ruling is that an unverified
provider is **invisible to consumers but visible to that tenant's own admins**,
because an admin has to see the queue they are being asked to decide. If product
rules otherwise, this console's data source changes with it.

## Scope

- In scope:
  - Tenant-scoped verification queue: submissions pending review, with the typed
    evidence TKT-103a requires (license number, certification body, expiry).
  - Approve / reject actions, reject requiring a recorded reason, rejection
    revoking nothing by deletion (the record and its reason persist for audit).
  - Expiry and re-verification visibility — a lapsed requirement surfaces in the
    queue rather than silently un-verifying.
  - Effective-policy review per vertical, with B1-set defaults shown as assumptions
    ("we assumed X because you're a Y practice") and per-glossary plain language —
    `docs/tickets/TKT-098` owns the copy vocabulary.
  - Override controls presented per permission class, with the actor recorded.
  - A tenant admin's own view ONLY — no cross-tenant provider visibility, and no
    B1 view of tenant queues.
  - The inbox queue IS the no-token path under the uniform default: solo
    self-join submissions with evidence and no invite land here for tenant-admin
    review per TKT-103:53/:55, with no-token routing per TKT-050:58.
- Out of / non-goals:
  - **Any policy or state-machine logic.** This ticket renders and submits; TKT-103a
    decides. If a screen appears to need a new rule, it is TKT-103a's, not this
    ticket's.
  - **Document upload and preview.** No storage path exists
    (`recording_consent.go:17` deliberately stores no ciphertext, no wrapped key
    blobs, no SeaweedFS object). Evidence is referenced and displayed as metadata
    here; the upload/infra slice is separate and named in TKT-103's Risks.
  - **The T2-facing join-policy review section** (TKT-103c) — a different audience
    surface, split out deliberately.
  - Real SMTP/vendor email (TKT-103 non-goal).
  - Plan-tier gating of safety features — open product question, default
    available-on-all-tiers per TKT-103.
  - Anything in `apps/web` owned by another lane; stage only owned paths.

## Prerequisites

- WHAT infra: the TKT-103a read/query surface and its override endpoints. No live
  database is required to scaffold the views; integration coverage needs a venue.
- HOW to reach it: the sanctioned scratch Postgres (see `AGENTS.md` → "Test
  database venues"), **never 5432**, and only for the tests that need it.
- WHO provisions it: TKT-103a owns the endpoints; this lane consumes them.
- STOP LINE: if TKT-103a's endpoints are absent or their contract differs from
  what TKT-103a recorded, STOP and record the mismatch in this ticket — do not
  invent an endpoint shape here and do not reach around the policy core. Two
  tickets inventing one contract is how they diverge.

## Plan

1. Read TKT-103's Decision log rows dated 2026-10-05 and TKT-103a end to end —
   especially its AC6 predicate contract and its `verify` items — before designing
   anything.
2. Confirm the admin-visibility ruling with product before building the queue's
   data source; record the answer as a dated decision-log row either way.
3. Build the queue view against TKT-103a's contract. Cross-tenant negative is the
   AC that matters, not the happy path.
4. Build approve/reject with required reason and expiry surfacing.
5. Build the per-vertical effective-policy review with assumption labelling and
   permission-class-scoped override controls, using TKT-098's glossary vocabulary.
6. QA gate (owner: frontend-qa): a11y pass, scoped suite green, coverage recorded;
   then devops-qa for the doc-integrity gate. Record all rows in `## Audit`.
7. Lead close-out (owner: supervisor): verify 100% ACs ticked, SHAs cited, flip
   `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | Cut as its own ticket, P8, `Depends: TKT-103a`. | The console is genuinely independent of the policy core's hard part — it renders state and submits decisions, and the 2026-10-05 rulings (B2 approves, never B1; override split by permission class) are already decided, so nothing about the UI is blocked on TKT-103a's internal debates. It IS blocked on TKT-103a's endpoints, which is what `Depends` records. P8 rather than lower-tier urgency because a tenant admin can approve nothing until the core lands, so nothing in the product degrades while this waits. | Folding the console into TKT-103a's scope (couples the policy engine to React work and makes the critical-path slice unlandable independently); dispatching before TKT-103a (would require inventing the endpoint contract here — two tickets then own one contract and they diverge) |
| 2026-10-05 | The queue is tenant-scoped with NO cross-tenant provider visibility and no B1 view of tenant queues. | TKT-103's frozen steer is that approval is done by the B2 tenant admin and never B1, and TKT-103's own Risks make the actor chain explicit. A platform view of tenant verification queues would both contradict that steer and create a cross-tenant presence channel over unverified providers — the same leak class AC2 on TKT-103a guards. | A B1 oversight view (convenient for platform support, contradicts the steer, and leaks provider existence across tenancies); aggregating all tenants into one queue (worse — it is the leak, by construction) |
| 2026-10-05 | Rejection persists a reason and never deletes the submission record. | The audit must be able to say what was submitted, who decided, and why — TKT-103a's AC4 asserts the audit distinguishes permission classes, which is impossible if rejection removes the evidence. Retention of rejected evidence is a TKT-103 question; this ticket only refuses to destroy it. | Hard-delete on reject (destroys the audit trail the compliance work depends on — `docs/research/compliance-readiness.md` G2/G6 both rest on records being demonstrable); rejecting without a required reason (an unverifiable decision, and the provider has no path to remedy) |
| 2026-11-04 | **Product ruling (answers TKT-103a Risks `verify`; confirms its default): an unverified provider is VISIBLE to that tenancy's own verification-reviewing admins via a dedicated, tenant-scoped admin read path — the inbox — and INVISIBLE to everyone else.** No consumer visibility, no non-admin org-member visibility, no cross-tenant visibility, no B1 view. The admin read path is a THIRD read path with its own gate (not an exception carved into the discovery query), bound to that tenancy and to the reviewing actor. Pre-verification display is METADATA ONLY: the provider's in-tenancy anchor identity, the typed requirement submissions as declared (license number/reference, certification body, expiry), submitted_at, the resolved requirement-set version, and the review trail; NO document bytes/preview (no storage path exists), NO pass/fail or scan claims implied by the UI, every pre-decision record labelled unverified/pending review. | Uniform onboarding + the tenant-admin-approver steer (never B1) makes the inbox the path every solo self-join with evidence travels; invisible-to-everyone would empty the queue and void the human check the gate exists for. The discovery/booking/payout clauses of the verification predicate are unchanged — this visibility never rides them. Cross-boundary existence leaking is the defect the record guards; in-tenancy admin review is the steer working, and must stay a separate gated path so no consumer surface can inherit it. Metadata-only is forced: no storage path exists, so anything richer fabricates verification fidelity the system cannot audit. | Invisible to everyone incl. admins (rejected: dead inbox, voids the approver steer); exception carved into the consumer/discovery predicate (rejected: presence leak to consumers); B1 or cross-tenant oversight of queues (rejected: contradicts the steer and the tenant scoping); rich/document or implied-check display pre-verification (rejected: no storage path, fabricated fidelity, false audit anchor) |
| 2026-11-04 | **STOP LINE invoked for the data source: TKT-103a landed a PURE Go package (`apps/core/internal/policy/`) with NO transport surface and NO persistence wiring — no read/query endpoints, no override endpoints, no HTTP/gRPC/gateway exposure exists anywhere in the tree (measured: `rg -ln 'verification' apps/gateway/src apps/web/src` returns no inbox/queue controller; `internal/policy` has zero non-test callers outside the package and the opt-in `PolicyVerificationHook`); the membership-column SQL transcription is a tracked TKT-103a follow-up (no diff tooling in tree at the time).** This lane therefore does NOT invent an endpoint shape, a DTO contract, or a fetch layer: the console ships as (a) pure view-model logic + presentational components driven by props, with tests asserting the AC bars, and (b) a route shell whose data source is explicitly unavailable until TKT-103a's query/override endpoints land. | The ticket's own Prerequisites are binding: "if TKT-103a's endpoints are absent or their contract differs from what TKT-103a recorded, STOP and record the mismatch in this ticket — do not invent an endpoint shape here and do not reach around the policy core. Two tickets inventing one contract is how they diverge." Two tickets owning one contract is the named failure mode; the honest slice is everything that is not the contract. Scaffolding views is explicitly permitted ("No live database is required to scaffold the views"). | Inventing a `/api/v1/.../verification` fetch contract here (rejected: two tickets then own one contract and diverge — the exact failure mode the STOP LINE names); wiring the page to hardcoded submissions presented as live (rejected: a stub masquerading as a working queue — F-criterion defect and a false claim to an admin); not building anything until TKT-103a lands (rejected: the ticket permits view scaffolding and the ACs are largely testable against view models) |
| 2026-11-04 | Implementation decisions (frontend-dev, slice landed): (1) new files ONLY under `apps/web/src/lib/verification/{types,select,select.spec}.ts`, `apps/web/src/components/verification/*` and `apps/web/src/app/dashboard/verification/page.tsx` — no existing file modified; (2) `queueForTenant(items, tenantId, now)` fails CLOSED three ways: missing/empty `tenantId` → empty queue, exact-match only, other-organization items excluded (asserted by test); `now` is injected for determinism; (3) tenantId reaches the components as a PROP; the route wires it from the same auth path as the dashboard (cached token → `authValidate` → `tenant_id`; rehydrate via `/api/auth/session`, which exposes no tenant id, so the inbox fails closed on a hard refresh); (4) assumption copy is `assumptionLabel(vertical, label)` → "We assumed {label} because you're a {vertical} practice." for `b1`-prefixed setBy (per-row) plus a header note; `b2:…` setBy renders "Set by your organization admin, {date}" and NOT the assumption label; (5) override is TWO distinct permission-class-scoped controls (`override-general_evidence`, `override-regulated_evidence`), each fail-closed with role="alert" when its class is absent from `grantedClasses`; (6) reject requires a recorded reason — `validateRejectReason` (pure, `{ok:true}|{ok:false,error}`) plus the DecisionPanel path showing role="alert" and not calling onReject on empty; rejection posts the reason to the callback and never clears the record; (7) `needsReverification(item, now)` = rejected OR verified-and-lapsed; the queue partitions into pendingReview (evidence_submitted\|pending_review) and reverification (rejected or verified-expired); (8) the page is `'use client'`, auth-guarded like the dashboard, role-gated to organization admins only (role codes `b2.org_admin` / `org_admin`, mirroring docs/design/glossary.md — internal membership-role vocabulary is abbreviated and this mirrors the glossary row), and renders an explicit data-source-unavailable banner ("The verification service is not connected yet — TKT-103a's read/query and override endpoints have not landed. This screen will list submitted evidence once they do.") above an empty inbox shell; production code contains NO submission-shaped hardcoded data — fixtures live only in spec files; (9) no document upload/preview anywhere; evidence renders as DECLARED metadata with an explicit "declared metadata, not a document check" legend; every pre-decision record renders labelled "Unverified — pending review"; (10) components are presentational (props in, callbacks out), no new dependencies, no jest-axe (absent from the workspace) — a11y verification is a recorded follow-up, not a claimed pass. | Same STOP LINE reasoning, applied at implementation time: everything testable without the contract was built and tested; everything requiring the contract was honestly left unbuilt and disclosed. Fail-closed tenant scoping is the ticket's own "the cross-tenant negative is the AC that matters" bar. Two distinct override controls implement the 2026-10-05 permission-class ruling verbatim. The role-gate mirrors the glossary so the display label ("Organization admin") never collides with the B1 platform operator. Fixtures-in-specs-only keeps production code free of fake live data. | Editing existing files to wire a data source (rejected: STOP LINE — no endpoint shape exists to wire); a single "may_override" boolean control (rejected: the 2026-10-05 permission-class ruling); rendering the page only when data exists, i.e. no route shell (rejected: the ticket permits an honest shell and the gate copy must be visible); user-event/jest-axe additions for convenience (rejected: no new dependencies; repo ships neither) |
| 2026-11-04 | **HOLD entirely (user ruling 2026-11-04): placement verdicts recorded but NOT acted on — product PLACE IN WEB vs architect SPLIT to apps/admin; no file is committed or relocated by this hold.** (a) Placement evidence: ADR-027 `Status: accepted` (`docs/adr/ADR-027-b1-admin-surface-separation.md:3`) names `apps/admin` the SOLE surface for operator/admin acts (`docs/adr/ADR-027-b1-admin-surface-separation.md:31` Decision; `docs/adr/ADR-027-b1-admin-surface-separation.md:94` review note — apps/admin remains the sole UI surface) and rejects provisioning UI inside `apps/ops` as a category error, `apps/ops` being the gRPC backplane not a UI surface (`docs/adr/ADR-027-b1-admin-surface-separation.md:48`); verified in tree: `apps/admin` does not exist (TKT-277e:29, TKT-277e:106-121 — all AC bars correctly unsatisfied at cut), `apps/ops` has zero UI tree (find for tsx/jsx/razor/html under apps/ops returns 0 files; apps/ops top level is C# gRPC backplane Config.cs, GrpcServer.cs, Program.cs), while the current dashboard renders Tenant Workspace in apps/web (`apps/web/src/app/dashboard/page.tsx:194`), i.e. the B2 tenant-admin wiring the web slice built on. (b) HOLD regardless of host: blocked on TKT-277e `Status: open` (`docs/tickets/TKT-277e-admin-nextjs-ui.md:8` — apps/admin scaffold, the SPLIT target does not exist) AND TKT-103a transport — the STOP LINE row above stands (pure Go policy package, no read/query or override endpoints, no transport surface). (c) The uncommitted web slice — 12 untracked files under apps/web/src/lib/verification, apps/web/src/components/verification and apps/web/src/app/dashboard/verification (verified via git ls-files --others) — stays on disk uncommitted; this hold neither commits nor relocates it. (d) Placement decision is deferred until scaffold plus transport land; then architect and product re-rule on the real tree before any relocation or landing. | Placement cannot be decided from a verdict alone while the SPLIT target is absent and the data transport is absent: splitting now would move the slice into a non-existent app with no endpoint to call, and landing in web now would pre-empt the re-rule. The hold preserves the slice exactly as built, in place, for the re-rule. | Landing the web slice now (pre-empts the SPLIT verdict and reintroduces regime mixing ADR-027 forbids at the surface layer); relocating to apps/admin now (target does not exist — TKT-277e open — and transport still absent); discarding the slice (destroys tested view-model work the re-rule will need) |

## Acceptance criteria

- [ ] **AC1.** The queue is tenant-scoped. Pass bar: a provider submitted in tenancy
      A does not appear in tenancy B's console — `rg -n 'tenant' apps/web/src/app/**/verification/**`
      plus a scoped test or a Playwright route test that asserts absence; name the
      exact command and paste its output. A happy-path screenshot is NOT evidence.
- [ ] **AC2.** Approve and reject both work, and reject requires a recorded reason
      before it succeeds. Pass bar: the reason-less reject path returns an error in
      a test — name the command, paste the output.
- [ ] **AC3.** Expiry surfaces in the queue. Pass bar: a lapsed evidence requirement
      appears as pending re-verification in a test — name the command, paste it.
- [ ] **AC4.** Defaults render as labelled assumptions with an override affordance,
      using TKT-098's vocabulary. Pass bar: a component test asserts the assumption
      label is present and the override control is rendered — paste the output.
- [ ] **AC5.** Override controls are per permission class, not one "override"
      switch. Pass bar: a test asserts a regulated relaxation is a distinct control
      from a non-regulated one — name the command, paste the output.
- [ ] **AC6.** Frontend checks green. Pass bar:
      `npx nx run web:typecheck` and `npx nx run web:lint` and the web test target
      all exit 0 — paste each. Do not guess target names: run
      `npx nx show projects` first and paste what you find.
- [ ] **AC7.** Accessibility passes on the queue and policy screens. Pass bar: the
      team's a11y check (jest-axe or the equivalent already in the web target) exits
      0 — name and paste it. If no a11y check exists in the target, say so and treat
      it as a follow-up rather than claiming a pass.
- [ ] **AC8.** Doc-integrity gate green as the final gate. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`.

## Verification

Slice landed 2026-11-04 (frontend-dev). ACs are NOT ticked here — ticking is the closer's call after QA.

- `npx nx show project web` → targets: build, dev, start, serve-static, build-deps, watch-deps, **lint, test** — **there is NO typecheck target** (confirmed, not invented); AC6's `web:typecheck` bar is unsatisfiable as written and needs lead adjudication.
- `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0.
- `NX_CLOUD=false npx nx run @csprng/web:test --testPathPatterns=verification --skipNxCache` → exit 0; Test Suites: 5 passed, 5 total; Tests: 51 passed, 51 total (after one spec fix: a `getByText(/re-verification required/i)` selector collided with the section heading — scoped to the item via `within(...)`).
- AC1 bar `rg -n 'tenant' apps/web/src/app/**/verification/**` → hits only `page.tsx` (prop wiring/comments: `tenantId` prop, `authValidate` `tenant_id`); tenant scoping itself is proven by `select.spec.ts` (`queueForTenant` exact-match + fail-closed cases) and `VerificationInbox.spec.tsx` (cross-organization absence render assertions). The rg half of the bar surfaces the prop plumbing only — recorded verbatim, name the exact command and paste its output into QA.
- `npx eslint <new files>` → 0 findings on all new files EXCEPT `src/lib/verification/select.spec.ts`, which reports the same `Parsing error: ... was not found by the project service` that every pre-existing `*.spec.ts` in the repo reports (verified against foreign `apps/web/src/lib/crk/ceremony.spec.ts`, identical error) — a pre-existing repo-wide project-service condition for `.spec.ts` (tsconfig.json excludes `src/**/*.spec.ts`; tsconfig.spec.json includes it but the project service does not pick it up), not introduced by this slice. `.spec.tsx` files lint clean.
- `npx nx run web:lint` (i.e. `eslint .`) → exit 1, 84 problems (69 errors, 15 warnings); 61 of the errors are the same `.spec.ts` project-service parsing error across the tree (foreign files); the remainder are foreign `FormEvent`-deprecated errors and `no-explicit-any`/non-null-assertion warnings in foreign files (ChatPanel, provisional/page, register/page, booking/page.spec.tsx, etc.). The ONLY finding on a TKT-103b path is the one `select.spec.ts` parsing error above. No foreign file was edited. Lint is NOT green — do not claim it.
- `gofmt`/`go vet`: N/A — no Go changes in this slice.
- a11y: NO a11y check (jest-axe or equivalent) exists in the web target — not claimed as a pass; recorded as a follow-up for frontend-qa.
- AC8 doc-integrity gate: not run by this lane (devops-qa owns the final gate); to be run after QA.

- Hold verified 2026-11-04 (frontend-doc): ADR-027 accepted (`docs/adr/ADR-027-b1-admin-surface-separation.md:3`), apps/admin sole UI surface (`:31`), apps/ops zero UI tree (0 tsx/jsx/razor/html files), dashboard Tenant Workspace B2 wiring (`apps/web/src/app/dashboard/page.tsx:194`), TKT-277e open (`docs/tickets/TKT-277e-admin-nextjs-ui.md:8`), 12 untracked files in the web verification slice confirmed on disk uncommitted; decision-log and audit tables cell counts verified contiguous (4 cells each).
## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | devops-qa (pending) | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet` | pending |
| 2026-10-05 | supervisor (pending) | Close verdict + commits: _(SHAs)_ | pending |
| 2026-11-04 | frontend-qa (pending) | QA-stage code review (team lead or owning lane lead, A floor) + a11y pass (none exists in the web target — follow-up) | pending |
| 2026-11-04 | devops-qa (pending) | Doc-integrity gate after this slice's commits | pending |
| 2026-11-04 | frontend-doc | Hold recorded — Verified summary: decision-log row (4-cell) and this audit row (4-cell) appended, table contiguous, Risks appended; placement evidence verified (ADR-027 accepted at docs/adr/ADR-027-b1-admin-surface-separation.md:3, sole UI surface at :31, ops zero UI tree, dashboard Tenant Workspace at apps/web/src/app/dashboard/page.tsx:194), TKT-277e open at docs/tickets/TKT-277e-admin-nextjs-ui.md:8, 12 untracked web-slice files confirmed on disk uncommitted; no code touched, no ACs ticked, Status unchanged in-progress | hold recorded; code review / doc-integrity gate pending after scaffold plus transport land |

## Risks / open questions

- **Blocked on TKT-103a's endpoints, honestly.** Until the core lands, an admin can
  approve nothing. That is a real product gap, not a scheduling inconvenience — if
  it needs closing sooner, the core's ACs are the lever, not this ticket.
- **Admin-visibility ruling is still `verify`** — RESOLVED 2026-11-04 by product (Decision log): unverified providers ARE visible to that tenant's own verification-reviewing admins via a dedicated gated admin read path, invisible to everyone else; pre-verification display is metadata-only. This ticket's data source still depends on TKT-103a's endpoints, which do not exist yet (STOP LINE row, 2026-11-04).
- **No document preview is possible yet** — no storage path. The screen will show
  metadata only, which may not be sufficient for an admin to actually verify
  anything. Flagging as a product gap the infra slice must close, not something this
  lane can solve.
- **`apps/web` is heavily dirty** in the shared tree from other live lanes. Stage by
  explicit pathspec only; `git add -A` reaches into other lanes and is forbidden.
- **HELD entirely 2026-11-04 (user ruling): placement verdicts (product PLACE IN WEB vs architect SPLIT to apps/admin) are recorded in the Decision log but NOT acted on — blocked on TKT-277e (apps/admin scaffold, open) AND TKT-103a transport (STOP LINE stands). The 12-file uncommitted web slice stays on disk uncommitted and unrelocated until scaffold plus transport land and architect+product re-rule on the real tree.**
