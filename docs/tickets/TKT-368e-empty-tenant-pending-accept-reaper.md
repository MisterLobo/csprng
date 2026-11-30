<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-368e — Empty-tenant `pending_accept` reaper (child of TKT-368)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, database
- **Status:** draft
- **Responsible agent:** database-lead (co-owner) + backend-lead (dispatch pointer moves at dispatch)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); (pending) backend-dev (implementation); (pending) database-lead (schema/namespace legs co-review); (pending) backend-testing; (pending) QA; (pending) backend-lead (code review, A floor); (pending) security (dual-control review); (pending) closer
- **Created:** 2026-11-16
- **Parent:** [TKT-368 — Tenant grace-lifecycle Temporal family (ADR-011a)](TKT-368-tenant-grace-lifecycle-temporal-family.md)
- **Linked sessions:** `docs/sessions/2026-11-16.md`
- **Linked ADRs:** [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) (accepted; D11 (iii) binding) · [ADR-001](../adr/ADR-001-e2ee-key-hierarchy.md) (Posture O, `:108-109` — dual-control escrow-then-destroy) · [ADR-002](../adr/ADR-002-temporal-workflows.md) (`:41` `csprng-onboarding`; `:26-29` history privacy) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) (accepted) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) (D6 audit)
- **Linked tickets:** TKT-049 (done — the `abandoned` reap family this extends) · TKT-368a/368b/368c/368d/368f (siblings)
- **Depends on:** TKT-368a (Temporal residue visibility read) and TKT-368b (the machine + `pending_accept` token). **No dispatch until the user rules it.**

> **Priority justification (P3).** Enabling work on accepted rulings — the empty-tenant reap closes the two-phase machine's pre-accept leg honestly. Not P2 (no live exposure; empty tenants leak infra, not data); not P4+ (ruled, named consumers, dual-control security content).

## Goal

On expiry of the `pending_accept` window (the window number is **never pinned here** — `D-Pending-Accept-Window`, owner product + B1 lane, ruling due at this ticket's dispatch; usually ~30 days), ONE executor pass reaps the empty tenant completely:

1. `DROP SCHEMA … CASCADE` (the tenant schema),
2. OpenBao namespace mount/key **destruction** via the dual-control KEK discipline (Posture O — ADR-001 `:108-109`; ≥2 distinct non-empty approver identities; escrow-then-destroy; escrow failure aborts before `DestroyTRK`),
3. Temporal residue sweep (visibility read by tenant-tagged workflow id prefix in `csprng-onboarding`; closed-history envelopes carry opaque bytes only, ADR-002 `:26-29`),
4. Valkey prefix flush,
5. authz bindings removal,
6. **the tenant row purged** — plus a **`purge_executed` audit row required regardless** (D9).

**EMPTY TENANTS ONLY, forever.** Any data artefact at any point anywhere — any lifecycle state beyond the mint row, any enrollment/session/payment artefact ever existing — ⇒ the leg **refuses, permanently**; the T+90 operator sign-off gate (368f) applies unchanged to every non-empty tenant. The reaper's reach is the empty tenant, never the tenant with one user in it.

## Background / context (measured at cut, 2026-11-16, HEAD `2db94b6c`)

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) accepted at `:5`. **D11 (iii) (binding, verbatim essence):** the `pending_accept` state is entered from `provisioning` **only**; it carries its own timer (usually ~30 days — **the exact value is not ruled and never pinned**; owner product at the consuming build, `D-Pending-Accept-Window`). On expiry, the empty-tenant reaper reaps the infrastructure footprint in **one executor pass**: `DROP SCHEMA … CASCADE`; the OpenBao namespace mount/key destruction via the same executor discipline D7 pins (dual-control KEK destruction per Posture O — ADR-001 `:108-109`); Temporal residue; the Valkey prefix flush; authz bindings; **the tenant row purged** — as distinct from `abandoned` (which the B1-flavored tracking did not reach at HEAD; this amendment extends the empty-tenant reap family across the empty-tenant law, fail-closed).
- **Fail-closed bounds — standing forever regardless of window (binding, verbatim):** (i) any unreadable row/precondition ⇒ purge refuses; (ii) the executor writes a **`purge_executed`** audit row regardless (D9); (iii) a tenant that has **ever** carried data — any sign of lifecycle state, or any user-facing enrollment/session/payment artefact, at any point — is **outside this leg entirely**: the pre-existing T+90 operator sign-off gate (D7/368f) applies to it unchanged; the `pending_accept` reaper reaches **empty tenants only**; once any such artefact exists this leg **refuses, and refuses permanently**.
- **The window:** `D-Pending-Accept-Window` — owner product + B1 lane (ops-sales-ops-side); **the value is not ruled at cut and never pinned here**; trigger: this ticket's dispatch. Usually ~30 days; ruling recorded at dispatch; no number proposed, calculated, or assumed.
- **`pending_accept` entry:** from `provisioning` only; the expiry timer exists only while the row sits in `pending_accept`; the machine (368b) is the carrier; the enter-fact edge is 368b's, not this ticket's.
- **The audit class:** `purge_executed` — one row (or the recorded tuple) via `PlatformAuditLogger.Log` into `public.platform_audit_log` (000019 `:26`, `action TEXT NOT NULL`, no CHECK — classes minted snake_case per HEAD); mask-only `(tenant_id, class, effect, verdict)`; `metadata={}`; the row is written **regardless** of refusal — the refusal writes one too (a refused reap is still an event; the row records the refusal verdict).
- **Temporal residue (ADR-002 `:26-29`):** residual workflow histories in the shared `csprng-onboarding` namespace carry opaque envelopes only — never credentials, never PII; the residue sweep closes/cleans per the namespace retention posture (recorded in the reaper's audit verdict, never dumped, never read as evidence of anything but absence/presence of runs).
- **Re-measured at cut:** no reaper exists at HEAD; `abandoned` reap (24h, hourly cleanup, TKT-049 Decision log 2026-09-12) applies to `wizard_in_progress` only and is **untouched** — this leg extends the empty-tenant family to `pending_accept`, it does not modify `abandoned`; `pending_accept` appears nowhere as a token at HEAD (`git grep -in -E 'pending_accept'` ⇒ zero hits); no `purge_executed` writer exists at HEAD.
- **Dual control (Posture O, ADR-001 `:108-109`):** escrow first; escrow failure aborts before `DestroyTRK`; ≥2 distinct, non-empty approver (staff) identities verified and recorded before any destructive step; **never unilateral, never as part of any automated timer leg without the same control** — this ticket's destruction leg is fail-closed behind the same ceremony (the approval carrier named at dispatch; never improvised).

## Scope

- In scope:
  - **Expiry detection** on the `pending_accept` window (entered from `provisioning` only; the timer is the machine's second timer — 368c's family, consumed here or co-built per 368c's dispatch ruling; this ticket owns the reaper leg, not the sweep clock, unless dispatch rules them together).
  - **ONE executor pass**, in order, every step fail-closed — any unreadable/absent read ⇒ the whole pass **refuses** and nothing after the failure executes:
    1. Preconditions — tenant row exists with `status='pending_accept'` (via the widened machine, 368b); **emptiness law read** (see below); no artefact of any lifecycle kind beyond the mint row exists at any point (any enrollment/session/payment artefact ever existing ⇒ **permanent refusal**); Temporal residue visibility read (zero Running/Open executions by tenant-tagged prefix — 368a's read seam); OpenBao namespace/mount resolvable; Valkey prefix resolvable; authz bindings resolvable; unreadable ⇒ refuse.
    2. `DROP SCHEMA … CASCADE` for `tenant_{slug}` (or the schema-name carrier named at dispatch) — after key destruction ordering per the D7 discipline (keys destroyed before schema drop when the schema carries wrapped material).
    3. OpenBao namespace mount/key **destruction** — dual-control escrow-then-destroy (Posture O); escrow failure ⇒ abort, TRK not destroyed, refusal + audit.
    4. Temporal residue — terminal/visibility sweep per ADR-002 `:26-29`; closed histories retained per namespace retention policy, recorded in the verdict; never dumped.
    5. Valkey prefix flush.
    6. authz bindings removal.
    7. **The tenant row purged** (public-schema `tenants` row deleted via the Go-first model path — never raw SQL outside the migration chain where applicable; the purge is a data operation, not DDL).
    8. **`purge_executed` audit row — REQUIRED regardless** (executed or refused; verdict distinguishes).
  - **The emptiness law (binding, forever):** the leg proceeds ONLY if the tenant is provably empty — no lifecycle state beyond the mint row ever recorded, no enrollment/session/payment artefact ever existing (read across: the journey state history, enrollment/authz store, session store, payment artefact store, audit log for prior lifecycle classes) — **any artefact anywhere at any point ⇒ permanent refusal**; unreadable ANYWHERE in that read ⇒ refusal (never a default-allow).
  - **Slug reservation forever** — the slug is **never** returned to the pool by this leg (slug release is never this ticket's act).
- Out of scope / non-goals:
  - **Notice cadence** — none of this ticket's events dispatch a notice (368d's series are anchored elsewhere; a reaper reap emits audit only — if product wants a reaper notice it is a new ruling, never assumed).
  - **Non-empty tenants** — out forever; they go through 368f with the T+90 operator sign-off gate unchanged.
  - **`abandoned` reap** — TKT-049's family; untouched; never widened or re-timed here.
  - **Slug release** — never; slugs for reaped empty tenants remain reserved forever per ADR-011a D3's lock.
  - **The `pending_accept` window number** — product's at dispatch; never invented here; `D-Pending-Accept-Window`.
  - **The `deleted`/purge path** — 368f; never reachable from this leg.
  - `apps/web`/`apps/admin`/`apps/ops`; payment-gate bypass (`payment*.go`); Stripe artefacts; the expiry timer's sweep scheduling if co-ruled out (368c's).

<!-- SCOPE BOUNDARY RULE satisfied: consumed — the widened machine (368b; the `pending_accept` token), the Temporal substrate (368a; the visibility read), ADR-011a D11 (iii), Posture O (ADR-001). Produced — the reaper leg consumed by nobody (terminal side-effect); 368f is disjoint (non-empty tenants). -->

## Implementation details

- **Executor shape (pinned):** one executor entrypoint (seam-bound, injectable deps — `deps.PlatformAudit` etc. per the journey pattern); the pass is ordered and fail-closed; **no step may proceed after any step refuses**; partial passes are impossible by construction (ordering + refusal short-circuit) — if a crash lands mid-pass, re-entry re-verifies each step's postcondition before proceeding and finishes once-only (DROP IF EXISTS semantics; destroy idempotent under escrow discipline; audit row exactly one terminal record per tenant per execution epoch named at dispatch — never zero, never duplicated across retries without a new verdict row).
- **Emptiness read (pinned):** a conjunction of absence reads (journey history beyond mint; enrollment/session store; payment artefact store; audit prior classes; schema existence) each fail-closed; **"ever existed" is read from the stores, not from current state** — a tenant that was briefly enrolled then closed out is NOT empty and NOT reapable here, ever — the read is existence-of-ever, not current-state; if any store is unreadable ⇒ refuse.
- **Dual control (pinned):** the key-destruction step binds the ADR-001 `:108-109` ceremony verbatim; the approver identities ride the audit verdict (staff `actor_id`s, mask-only tuple); escrow failure ⇒ abort before `DestroyTRK`.
- **Temporal residue (pinned):** visibility read by `tenant-provision-` / tenant-tagged prefix; zero Running/Open else refuse; closed histories untouched beyond the sweep verdict; never dumped, never read as evidence.
- **Tenant-row purge (pinned):** through the model path (Bun) inside one transaction where feasible with the audit outbox write; if the transaction cannot cover all steps, ordering + idempotent re-entry + the unconditional `purge_executed` row preserve the invariant "a reap either leaves a tombstone row or none — never half a story without a row".
- **Audit (pinned):** `purge_executed` class; `(tenant_id, class, effect, verdict)`; `metadata={}`; locus `public.platform_audit_log`; one row regardless of outcome; action string minted at emit site.

## Plan

1. Dispatch intake: product's window ruling (verbatim); TKT-316h/087/368a/368b reads; the dual-control approval carrier naming; the schema-name carrier name; dated rows.
2. Emptiness-law read (the conjunction) + fixtures (ever-existed artefact ⇒ permanent refusal; unreadable store ⇒ refusal).
3. Executor pass, step-ordered, fail-closed; idempotent re-entry; crash fixtures.
4. Dual-control key destruction wiring (Posture O) + escrow-abort fixture.
5. Tenant-row purge + unconditional `purge_executed` row (executed and refused paths).
6. QA gate (owner: backend-testing + QA + backend-lead + database-lead co-review + security dual-control review): suite + coverage ≥60% new logic; `go vet ./...`; staticcheck SA1019; backend-lead A-floor review; doc-integrity FINAL.
7. Lead close-out (owner: backend-lead or database-lead per dispatch): ACs ticked; SHAs in `## Audit`; `Status` flip in the close commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-16 | **Cut as TKT-368e under the TKT-368 family; draft only; no dispatch; the window number is product's at dispatch — never pinned** | The user's 2026-11-16 instruction cut the family as drafts; `D-Pending-Accept-Window` binds the number to product + B1 lane at this ticket's dispatch; ruling 2 (2026-11-14) set "usually ~30 days" as the ceiling of the unknown, never as the value. | Pinning ~30 days (rejected: never pinned; product rules); treating "usually" as a number (rejected: invention); cutting the reaper without the emptiness law (rejected: D11 (iii) bounds stand forever — the law is the ticket). |
| 2026-11-16 | **EMPTY TENANTS ONLY, forever — any artefact ever existing ⇒ permanent refusal; non-empty tenants route exclusively through 368f and the T+90 sign-off gate, unchanged** | D11 (iii) (binding, verbatim essence): once any enrollment/session/payment artefact exists at any point, this leg refuses permanently; the reaper's reach is the empty tenant. The ever-existed read is stronger than current-state — a tenant who once had a user is not empty today. | Current-state emptiness (rejected: a formerly-used tenant would slip through — the exact class the bound forbids); folding 368f into this ticket (rejected: disjoint legs, disjoint gates, different owners); a "grace period then force-reap" override (rejected: no exceptions, ever — the sign-off gate is unchanged). |
| 2026-11-16 | **ONE executor pass, fail-closed order, unconditional `purge_executed` row; slug never released; `abandoned` reap untouched** | D11 (iii) pins the single-pass semantics and the required row; the slug lock is forever (D3); `abandoned` is TKT-049's family and stays byte-frozen in behaviour. | Two-phase reap with a holding state (rejected: no new state exists or may be minted — the machine carries its ruled vocabulary only); best-effort steps that proceed past a refusal (rejected: any failure refuses the whole pass); releasing the slug on reap (rejected: never released by this leg). |
| 2026-11-16 | **Dual-control KEK destruction binds ADR-001 `:108-109` verbatim at this leg's key-destruction step — never unilateral, never sans escrow** | D11 (iii) names this leg under D7's executor discipline and Posture O; the same two-approver ceremony that gates the T+90 purge binds the empty-tenant reap — the emptiness law shrinks blast radius, never control. | Single-approver destroy "because it's empty" (rejected: Posture O is unconditional); skipping escrow for empty tenants (rejected: ADR-001 `:108-109` admits no such carve-out); an operator override switch (rejected: refusal is the correct steady state). |

## Acceptance criteria

- [ ] **AC1 — Expiry reaches only `pending_accept` rows via the widened machine.** Pass bar: fixture — a row in any other state (incl. `wizard_in_progress`, `abandoned`) is refused at the first precondition; the `pending_accept` row alone proceeds; `git grep -in 'abandoned' <this ticket's files>` ⇒ zero behavioural hits (comment citations only).
- [ ] **AC2 — Emptiness law: any artefact ever existing ⇒ permanent refusal.** Pass bar: fixtures per artefact class (lifecycle beyond mint; enrollment; session; payment; prior audit classes) — each once-existed ⇒ the whole pass refuses, nothing executed, `purge_executed` row with refusal verdict; the ever-existing fixture uses "existed and was cleaned up" — current-state absence does NOT admit the reap.
- [ ] **AC3 — Unreadable anywhere ⇒ refuse.** Pass bar: fixtures unreadable row/store/namespace/prefix/bindings ⇒ no step executes past the failure; refusal row; alert seam invoked.
- [ ] **AC4 — ONE pass, ordered, fail-closed.** Pass bar: call-order fixture asserts schema-drop and/or key-destruction precede residue/Valkey/bindings/row-purge per the dispatch-recorded order; injected failure at each step ⇒ steps after it never execute.
- [ ] **AC5 — Dual-control key destruction (Posture O).** Pass bar: escrow-failure fixture ⇒ abort before `DestroyTRK` (TRK verified intact post-abort); single-approver fixture ⇒ refused; two distinct approvers recorded in the audit verdict.
- [ ] **AC6 — Temporal residue sweep.** Pass bar: fixture with a Running execution by the tenant prefix ⇒ refusal; zero-Running fixture ⇒ sweep completes; namespace privacy fixture asserts no argument/result bytes are logged or persisted by this lane.
- [ ] **AC7 — Tenant row purged; `purge_executed` row REQUIRED regardless.** Pass bar: post-pass, `SELECT count(*) FROM tenants WHERE id=?` = 0 (or the row carries the purged marker per the model path — recorded verbatim); exactly one `purge_executed` row per execution epoch; refused path writes one refusal-verdict row.
- [ ] **AC8 — Slug never released.** Pass bar: `grep -rinE 'slug.*release|release.*slug|available.*pool' <this ticket's files>` ⇒ zero executable hits; fixture asserts the slug remains unavailable post-reap per the reservation law.
- [ ] **AC9 — No notice, no state flip beyond the purge.** Pass bar: `grep -rinE 'EmailSender|Send\(|notice|NewState|applyTransition' <this ticket's files>` ⇒ zero hits; the machine map unchanged except the executor's own row-purge act.
- [ ] **AC10 — Gates exit 0** (doc-integrity; uniqueness; scope-clarity `--staged`; `go vet`; staticcheck SA1019; coverage ≥60% new logic; database-lead co-review + security dual-control review filed in `## Audit`). Pasted.
- [ ] **AC11 — `abandoned` family byte-untouched.** Pass bar: `git diff --name-only <base>..HEAD` contains zero files matching the `abandoned` reap implementation paths (named at dispatch); the 24h/hourly behaviour is unchanged.
- [ ] **AC12 — The window number is recorded, not invented.** Pass bar: the dispatch decision-log row quotes product's ruling verbatim (or records its absence and the held-reaper posture); no default date exists in code (`grep -inE '30.*day|720h|pending_accept.*time' <this ticket's files>` ⇒ zero hits absent the product ruling).

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged)

1. Product's `D-Pending-Accept-Window` ruling — verbatim; absent ⇒ held, reaper inert, recorded.
2. The exact schema-name carrier (`tenant_{slug}` shape at HEAD — measured), the Valkey prefix shape, the authz-bindings store — measured, never assumed.
3. The dual-control approval carrier at dispatch (who signs; how identities record; staff actor_id classes) — named at dispatch with security.
4. The ever-existed read's store inventory (journey history, enrollment, session, payment, audit) — measured at dispatch; any store not measurable ⇒ fail-closed permanent, recorded.
5. 368a/368b landed SHAs; the residue-read seam's exact API — measured at dispatch.
6. Whether this ticket co-builds the `pending_accept` expiry timer with 368c or consumes it — ruled at dispatch with 368c's owner.
7. The tenant-row purge mechanics under the Go-first chain (model path vs migration-class act) — measured at dispatch; never raw hand-SQL.
8. Whether any dev-venue rehearsal of the pass is required before production arm — recorded (rehearsal discipline; FD-Rehearsal belongs to 368f but the same posture applies to this leg if ruled).

## Verification

Owed at close; nothing has been run yet (draft). Commands owed in gate order: package suite with coverage ≥60%; `go vet ./...`; `go tool staticcheck -checks SA1019 <touched packages>`; doc-integrity; uniqueness; scope-clarity `--staged`; database-lead co-review; security dual-control review. Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: package suite + coverage | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; team lead only |
| (pending) | (pending) | **Security review: dual-control key destruction (Posture O) — verdict pending** | owed; no verdict issued from this draft |
| (pending) | (pending) | **Database co-review: schema drop + row purge mechanics — verdict pending** | owed; no verdict issued from this draft |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-368e)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/journey/<reaper files>.go` (NEW) | emptiness law + one-pass executor + dual-control wiring | pending |
| `apps/core/internal/journey/*_test.go` | ever-existed / unreadable / call-order / crash fixtures | pending |
| this file + `docs/tickets/README.md` + session log | lifecycle rows per gate | as landed |

## Risks / open questions

- **R1 — Emptiness read misses a store class.** Ever-existed is only as strong as the inventory; a missed store leaks a non-empty tenant into the reaper — the dispatch must enumerate stores with the security lane; any unmeasurable store ⇒ permanent refusal (fail-closed), never a best-effort reap.
- **R2 — Crash mid-pass.** Idempotent re-entry re-verifies postconditions; exactly one terminal row per epoch; escrow-then-destroy aborts cleanly.
- **R3 — Window ruled oppressively short by product.** The emptiness law is window-independent — even a 1-day window reaps only provably-empty tenants; the law, not the clock, is the control.
- **R4 — Slug leaks back to pool via console error-path.** No path exists in code; the reservation law is asserted in AC8; console recovery is an operator act outside this ticket (and refused by default).
- **R5 — `abandoned` 24h reap and this leg race on the same row.** Disjoint states at entry (`wizard_in_progress` vs `pending_accept`); disjoint stores of reach; any overlap observed at dispatch ⇒ stop-and-escalate.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-011a accepted ≠ build authorised; `draft` until pre-flight ACCEPT plus the user's dispatch ruling.
- No AC is ticked at cut; the window number is product's; the reaper does not exist at cut and cannot fire.
- Empty tenants only, forever; any artefact ever existing ⇒ permanent refusal; non-empty tenants go through 368f unchanged.
- `abandoned` reap untouched; slug never released; no notice fires; `complete` stays an alias, never a token.
- Every `verify`-tagged row is unproven until its owner/trigger discharges it.

## Refs

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) · [ADR-001](../adr/ADR-001-e2ee-key-hierarchy.md) · [ADR-002](../adr/ADR-002-temporal-workflows.md) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) · [TKT-049](TKT-049-tenant-journey-impl.md) · [TKT-368](TKT-368-tenant-grace-lifecycle-temporal-family.md) · [TKT-368a](TKT-368a-temporal-sdk-swap-and-worker.md) · [TKT-368b](TKT-368b-lifecycle-machine-widening-migration.md) · [TKT-368c](TKT-368c-lifecycle-sweep-timers.md) · [TKT-368f](TKT-368f-deleted-purge-executor.md) · `apps/core/migrations/000019_platform_audit_log.up.sql:26` · `apps/core/internal/audit/platform_logger.go` · `docs/sessions/2026-11-16.md` · `docs/tickets/README.md`
