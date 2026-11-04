# Ticket: Tenant-admin console — verification inbox and policy management
<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

- **Type:** feature
- **Priority:** P8
- **Tags:** frontend, backend, devops
- **Status:** open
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

_(fill at close)_

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | devops-qa (pending) | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet` | pending |
| 2026-10-05 | supervisor (pending) | Close verdict + commits: _(SHAs)_ | pending |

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
