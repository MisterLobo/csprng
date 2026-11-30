<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-368c — Lifecycle sweep timers (Temporal) (child of TKT-368)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead (A floor; dispatch pointer moves at dispatch)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); (pending) backend-dev (implementation); (pending) backend-testing; (pending) QA; (pending) backend-lead (code review, A floor); (pending) closer
- **Created:** 2026-11-16
- **Parent:** [TKT-368 — Tenant grace-lifecycle Temporal family (ADR-011a)](TKT-368-tenant-grace-lifecycle-temporal-family.md)
- **Linked sessions:** `docs/sessions/2026-11-16.md`
- **Linked ADRs:** [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) (accepted; D1/D6/D7/D9/D11 binding) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) (accepted; `:256` edge reused verbatim; §4 `deleted_at` semantics) · [ADR-002](../adr/ADR-002-temporal-workflows.md) (accepted; timers live in `csprng-onboarding`, `:41`; history privacy `:26-29`) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (confirm-seam discipline) · [ADR-030](../adr/ADR-030-notification-subsystem.md) (reviewed-only — anchors cited, never accepted)
- **Linked tickets:** TKT-368a/368b/368d/368e/368f (siblings) · TKT-316h (draft) · TKT-087 (in-progress — adjacent dependency)
- **Depends on:** TKT-368a (the worker these timers run on) and TKT-368b (the machine these timers fire legs of) — **both must land first**. **No dispatch until the user rules it.**

> **Priority justification (P3).** Enabling work on accepted decisions — the T+30/T+60/T+90 cycle is the heart of the grace lifecycle. Not P2: no tenant is degraded until dispatch + integration; not P4+: accepted rulings, named consumers.

## Goal

The two machine timers (never more — `waiting_for_payment` carries **no grace timer**) run as durable Temporal timers in the journey workflow: the **T+30 sweep** (`past_due → suspended` + de-provision: compute quiesced, marketplace unservable, data/schema/namespace/slug preserved, one audit row), the **T+60 sweep** (`suspended → deleted` — HEAD edge reused verbatim, `deleted_at` semantics per ADR-011 §4, one audit row), and the **T+90 purge-request** (emit a mask-only `purge_request` record and **block** on operator sign-off — never execute destruction; re-request on a bounded cadence; refusal threshold pages the operator — bound unruled `D-Audit-Growth`, never invented) — plus the six notice-anchor **schedulers** (T+0/T+7/T+15/T+27/T+57/T+87) wired as durable schedules whose **dispatch is 368d's** (anchor ≠ dispatcher) — all fail-closed: unreadable row/state ⇒ no edge, alert, next-tick re-eval; a dead notice chain never blocks a timer.

## Background / context (measured at cut, 2026-11-16, HEAD `2db94b6c`)

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) accepted at `:5`. **Exactly two timers exist in the machine** (D11 (vi)): (1) the `pending_accept` window — 368e's, not this ticket's; (2) the `past_due` T+30/T+60/T+90 cycle from exhaustion — **this ticket**. `waiting_for_payment` carries **no grace timer**; it dwells exactly as long as Stripe's dunning cycle runs and nothing longer; no clock is invented for it.
- **D7 (binding):** all lifecycle timers are owned by the journey workflow at `apps/core/internal/journey` (Temporal, `csprng-onboarding` namespace — ADR-002 `:41`; history privacy `:26-29`: opaque envelopes only), never cron, never the webhook lane, never the gateway, never a per-tenant goroutine. Temporal timers are durable across restarts/redeploys.
- **T+0 anchor (binding):** T+0 = the transition into `past_due` — and when entry is from `waiting_for_payment`, T+0 is the **dunning-exhaustion instant**, never the first failed attempt, never a calendar boundary, never "days since creation". The 30-day dwell; T+30 de-provision; T+60 `suspended → deleted` (HEAD edge reused verbatim — ADR-011 `:256`; `deleted_at` class semantics per ADR-011 §4); T+90 purge-**request** gate.
- **Notices (D6):** six anchors off T+0 — T+0, T+7, T+15, T+27 (dwell leg), T+57, T+87 (straddling the T+60 edge) — transactional email + billing-surface banner (ADR-030 `reviewed` — **cited, never accepted**; acceptance is the user's alone, D-7). This ticket schedules the anchors; **dispatch is 368d's**; notices never block lifecycle timers; a missed notice is a paged event + audit row, never a silent skip.
- **D7's purge gate (binding):** at T+90 the workflow **requests** operator sign-off and **blocks** — it emits a purge-request record (mask-only, D9) and waits on a human act; destruction occurs only after sign-off is recorded (staff `actor_id`, one row per purge execution, carrier `public.platform_audit_log` 000019 `:26`); if none is recorded, the tenant stays `deleted` indefinitely; the workflow re-requests on a bounded cadence and **never escalates by timeout**. `D-Escrow-Window` blocks the key-destroy step regardless (368f).
- **D9:** one mask-only row per transition and per refusal — `(tenant_id, class, effect, verdict)`; the purge-request row rides the same discipline.
- **Re-measured at cut:** no timer code exists anywhere for this lifecycle; `AllowedTransitions` (`contracts_draft.go:70-76`) carries no `past_due` edge; `past_due` exists only as Stripe telemetry vocabulary (`subscription_port.go:38`); migration tip `000051`; SDK present (`go.mod:27`) but journey unregistered until 368a.
- **TKT-316h (draft)** is the SaaS/confirm lane this family fires on; the `active → past_due` trigger (D2) and the exhaustion read all ride it — this ticket consumes the seam class, never implements it.
- **TKT-087 (in-progress)** — namespace-stall adjacency for the timer runtime; fail closed if the stall persists at dispatch; never widen scope.

## Scope

- In scope:
  - **T+30 sweep** — `past_due → suspended`: compute quiesced; marketplace unservable (refusing to serve early is the correct direction of failure); **data/schema/namespace/slug preserved** (dormant); fired only from `past_due`; one D9 audit row; fail-closed on any unreadable precondition.
  - **De-provision quiesce mechanics** — the de-provision step set as ruled (compute quiesced; marketplace unservable) — **no data destruction, no schema drop, no namespace drop, no slug release** at T+30; those are T+90/restore-lane acts.
  - **T+60 sweep** — `suspended → deleted`: HEAD edge reused **verbatim** (ADR-011 `:256`), without redefinition; `deleted_at` class semantics per ADR-011 §4 carry over; one D9 audit row; fail-closed.
  - **T+90 purge-request** — emit a mask-only `purge_request` record (tenant id + class + verdict; carrier `public.platform_audit_log` — action class named at emit site); **block** on recorded operator sign-off; re-request on a **bounded cadence** (bound = `D-Audit-Growth`, owner backend-lead at dispatch — never invented here); refusal threshold pages the operator; **never** escalates to destruction by timeout; **never** executes the purge itself (368f).
  - **Notice-anchor scheduling** — durable schedules for the six anchors off T+0 (computed from the T+0 instant recorded at `past_due` entry); the schedulers emit the anchor fact to the notice lane (368d's carrier); **no dispatch, no body, no channel logic, no send** here; a dead notice chain never blocks or advances a timer.
  - **All timers refuse rather than guess** — unreadable tenant row, undecidable timer state, missing audit carrier, absent sign-off ⇒ no edge taken; an alert fires; the timer re-evaluates on the next tick; a timer that cannot read never destroys, never de-provisions, never marks `deleted`.
  - **Notices anchor dispatch-independence** — 368d's dispatcher may fail 100% of sends; the timers proceed on their own clocks; the reverse (a blocked timer behind notices) is forbidden.
  - One D9 row per refusal class; refusal classes named at emit sites (never free-form).
- Out of scope / non-goals:
  - **The purge execution itself** — 368f's D7 contract; this ticket emits the request and blocks.
  - **Notice bodies/copy/dispatch** — 368d; legally uncertified; no strings here.
  - **Any auto-destroy** — never, at any timer, at any cadence.
  - **The `pending_accept` window** — 368e's reaper timer.
  - **`waiting_for_payment` anything** — no grace timer, no schedule, no anchor (368d anchors its platform-side cadence off the payment-request event; still never a lifecycle clock).
  - **Reactivation invocations** (D5 regimes) — the edges exist in the machine (368b); the invocations ride their lanes.
  - **Any guarantee beyond the ADR's** — e.g. no SLA, no delivery guarantee, no restore promise is minted here.
  - `apps/web`/`apps/admin`/`apps/ops`; the payment-gate bypass (`payment*.go`); Stripe artefacts.

<!-- SCOPE BOUNDARY RULE satisfied: consumed — the widened machine (368b), the Temporal substrate (368a), ADR-011a D1/D6/D7. Produced — the timer family consumed by 368d (anchors) and 368f (the purge-request they block on). -->

## Implementation details

- **Timer plumbing (pinned):** durable `workflow.Sleep`/timer constructs inside the lifecycle leg of the journey workflow (shape measured at dispatch against 368a's wiring); timers compute from the **recorded T+0 instant** (persisted at `past_due` entry — carrier named at dispatch: tenant row cell vs workflow state; never derived from calendar or Stripe timestamps of another class).
- **Idempotency (pinned):** each sweep is idempotent — a re-entered T+30 on an already-`suspended` tenant is a no-op with one refusal/re-eval audit row, never a double-transition; the `deleted_at` write at T+60 happens exactly once.
- **Quiesce (pinned):** "compute quiesced / marketplace unservable" binds at the seams named at dispatch (serving path refusals, ADR-041 D9-class reads) — refusing to serve early is correct; no artifacts deleted; slug/id preserved.
- **Purge-request record (pinned):** mask-only — `(tenant_id, purge_request, effect=request, verdict)`; one row per request including re-requests; re-request cadence bounded per `D-Audit-Growth` ruling at dispatch; **zero `purge_executed`/`purge_signoff` rows are written by this ticket** (368f's).
- **Sign-off wait (pinned):** the T+90 leg blocks on a signal/query observed at dispatch design — the sign-off carrier is `purge_signoff` row presence in `public.platform_audit_log` (or the seam named at dispatch); absent ⇒ remain `deleted`; re-request bounded; **never destroyed by timeout**.
- **Notice anchors (pinned):** six one-shot durable schedules off T+0; each fires the anchor fact onto the notice seam 368d owns; failure to reach the notice seam is itself audited (a refusal row) and never retried into blocking.
- **Failure modes (pinned, each fail-closed):** unreadable tenant row ⇒ no edge + alert + re-eval; CHECK/machine refuses the edge ⇒ no edge + alert + audit; audit carrier commit failure ⇒ no edge (the transition does not happen — ADR-012 D6 invariant); sign-off unreadable ⇒ remain `deleted`.

## Plan

1. Dispatch intake: re-measure HEAD anchors (368a/b landed state; SDK; machine map; T+0 carrier design); record TKT-316h and TKT-087 reads; fix `D-Audit-Growth`'s bound (backend-lead, at dispatch) — dated rows.
2. T+30 sweep + quiesce fixtures (idempotent re-entry; refusal paths).
3. T+60 sweep (HEAD edge verbatim) + `deleted_at` once-only fixtures.
4. T+90 purge-request emit + block + bounded re-request fixtures (refusal threshold pages; no destruction).
5. Six notice-anchor schedulers emitting to the notice seam (mocked 368d); independence tests (notice chain 100% failure ⇒ timers proceed).
6. QA gate (owner: backend-testing + QA + backend-lead): suite + coverage ≥60% new logic; `go vet ./...`; staticcheck SA1019; backend-lead A-floor review; doc-integrity FINAL.
7. Lead close-out (owner: backend-lead): ACs ticked; SHAs in `## Audit`; `Status` flip in the close commit; parent map row flips with it.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-16 | **Cut as TKT-368c under the TKT-368 family; draft only; no dispatch; timers run only on the 368a substrate and the 368b machine** | The user's 2026-11-16 instruction cut the family as drafts; the T+30/T+60/T+90 cycle is ADR-011a's binding heart; dependency on both predecessors is explicit — no timer may fire against an unwidened machine or an unwired worker. | Building against the in-process executor (rejected: 368a owns the swap; this ticket consumes it); a cron fallback if Temporal stalls (rejected: D7 forbids cron; fail closed instead); folding this into 368b (rejected: one lane/one close bar). |
| 2026-11-16 | **Exactly two machine timers; this ticket builds the `past_due` cycle only; `waiting_for_payment` mints no clock; the six notice anchors are schedulers only, never dispatch** | The in-flight correction (binding) and D6's anchor≠dispatcher discipline; the machine may never grow a third timer; 368d owns dispatch and copy. | A grace timer on `waiting_for_payment` (rejected verbatim); dispatching notices from this lane (rejected: scope merge of two close bars; copy is legally blocked anyway); merging anchor+dispatch "for simplicity" (rejected: fail-independence is the design — a dead ESP must not freeze de-provision). |
| 2026-11-16 | **T+90 emits a purge-request and blocks; destruction never happens on a timer alone, at any cadence, in this ticket or its siblings except via 368f's sign-off-gated contract** | D7's binding pin — the sign-off gate is the one human act between `deleted` and purge; this ticket's job ends at the blocked wait + bounded re-request; `D-Escrow-Window` independently blocks 368f's key-destroy. | Auto-destroy at T+90 (rejected by the packet and D7 verbatim); escalating re-request → destruction by timeout (rejected: never escalates by timeout, ever); skipping the purge (rejected: the floor exists; it is gated, not absent). |
| 2026-11-16 | **`D-Audit-Growth` (the refusal-count page threshold for purge re-requests) is owned by backend-lead at dispatch and is never numbered at cut** | The ADR leaves the bound unruled; inventing it here would mint an unbounded-re-request policy by accident — exactly what the row exists to prevent. | Copying Temporal defaults (rejected: silent assumption); a placeholder bound (rejected: never invented; the AC records the ruling at dispatch). |

## Acceptance criteria

- [ ] **AC1 — T+30 sweep: `past_due → suspended` + quiesce, data preserved.** Pass bar: fixture suite — a `past_due` tenant at T+30 reads ⇒ `suspended`; schema/namespace/slug/data objects all present post-sweep (fixture asserts existence, not absence); one D9 row; refusing fixture (unreadable row) ⇒ no edge + refusal row + alert seam invoked.
- [ ] **AC2 — T+60 sweep: `suspended → deleted`, HEAD edge reused verbatim.** Pass bar: fixture asserts `deleted_at` written once (idempotent re-entry fixture); `grep -n 'suspended → deleted' ` cite of ADR-011 `:256` in the close evidence; one D9 row.
- [ ] **AC3 — T+90 purge-request emits mask-only and blocks.** Pass bar: fixture — zero sign-off rows ⇒ tenant remains `deleted` indefinitely (simulated passage beyond T+90); a `purge_request` row exists per request; no `purge_executed` row exists; re-request cadence observed bounded (fixture with fake clock).
- [ ] **AC4 — No timer executes destruction.** Pass bar: `grep -rinE 'DropSchema|destroy|purge_executed|DestroyTRK|delete.*schema' apps/core/internal/journey/ <this ticket's files>` at dispatch HEAD ⇒ zero executable hits (comment citations of 368f acceptable; any execution path is a defect).
- [ ] **AC5 — Six notice anchors schedule; zero dispatch.** Pass bar: fixtures assert six one-shot schedules computed from recorded T+0; the notice seam receives anchor facts (mock) and this file contains no channel/body/send code (`grep -inE 'EmailSender|subject|body|Send\(' <this ticket's files>` ⇒ zero hits).
- [ ] **AC6 — Notice-independence.** Pass bar: fixture with the notice seam 100%-failing ⇒ T+30/T+60/T+90-request all still fire; audit rows present; no timer blocked.
- [ ] **AC7 — Fail-closed everywhere.** Pass bar: unreadable row/CHECK refusal/audit-carrier failure fixtures at each of the three sweeps + each anchor ⇒ no edge, refusal row, alert invoked, next-tick re-eval; a timer that cannot read never destroys.
- [ ] **AC8 — `waiting_for_payment` mints no clock.** Pass bar: `grep -inE 'waiting_for_payment' <this ticket's files>` ⇒ zero timer/schedule constructions (comment citations only, explicitly saying NO timer); the machine map unchanged by this ticket.
- [ ] **AC9 — `D-Audit-Growth` ruled at dispatch, recorded, enforced.** Pass bar: the dispatch decision-log row names the bound and its reasoning; fixture asserts paging at the threshold; unbounded re-request fixture fails.
- [ ] **AC10 — Gates exit 0** (doc-integrity; uniqueness; scope-clarity `--staged`; `go vet`; staticcheck SA1019; coverage ≥60% new logic; backend-lead A-floor review). Pasted.
- [ ] **AC11 — Honesty bars held.** Status stays `draft` until pre-flight + dispatch; no AC ticked at cut; nothing deployed; the payment-gate bypass untouched; `apps/web`/`apps/admin`/`apps/ops` zero diff.
- [ ] **AC12 — One D9 row per transition/refusal; no PII; no freeform metadata.** Pass bar: row-shape fixtures per sweep + refusal classes; `grep -inE 'slug|email|@|pan|amount|invoice|subscription' <new audit sites>` ⇒ zero hits.

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged)

1. 368a and 368b landed state (SHAs); worker/namespace read; machine map byte-read at dispatch HEAD.
2. The T+0 carrier design (where the recorded T+0 instant persists — tenant cell vs workflow state) — design pass at dispatch.
3. `D-Audit-Growth` bound — ruled by backend-lead at dispatch; never invented.
4. TKT-316h status read — the exhaustion fact and the `active → past_due` trigger are inert until it lands; recorded verbatim.
5. TKT-087 namespace-stall read — blocked ⇒ this ticket fails closed.
6. The sign-off carrier read seam (`purge_signoff` presence; `public.platform_audit_log` vs named seam) — measured at dispatch.
7. Notice-anchor fact format consumed by 368d — named at dispatch jointly with 368d's cut/dispatch, never improvised here.
8. Idempotency keys for re-entered sweeps after crash mid-quiesce — named at dispatch.

## Verification

Owed at close; nothing has been run yet (draft). Commands owed in gate order: package suite with coverage ≥60%; `go vet ./...`; `go tool staticcheck -checks SA1019 ./internal/journey/...`; doc-integrity; uniqueness; scope-clarity `--staged`; backend-lead A-floor review. Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: package suite + coverage | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; backend-lead only |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-368c)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/journey/<lifecycle timer files>.go` (NEW) | T+30/T+60/T+90-request + six anchor schedulers | pending |
| `apps/core/internal/journey/*_test.go` | fixtures incl. idempotent re-entry, fail-closed, notice-independence | pending |
| this file + `docs/tickets/README.md` + session log | lifecycle rows per gate | as landed |

## Risks / open questions

- **R1 — The T+0 instant is lost/corrupt.** Unreadable ⇒ no edge, alert, re-eval — never recomputed from calendar or Stripe of another class; a missing T+0 is a refusal, forever.
- **R2 — Timer fires on a tenant reactivated mid-dwell.** The edge guard re-reads state at fire time; `past_due` absent ⇒ no-op + refusal row; reactivation regimes (D5) win.
- **R3 — Notice lane blocks the timers.** Forbidden by construction (AC6); anchors are one-way facts; dispatch lives in 368d.
- **R4 — Re-request storms.** Bounded by the `D-Audit-Growth` ruling; refusal threshold pages the operator; audit growth stays linear in requests.
- **R5 — Crash between quiesce and `suspended` write.** Idempotent re-entry completes the transition exactly once; `deleted_at` once-only (AC2).

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-011a accepted ≠ build authorised; `draft` until pre-flight ACCEPT plus the user's dispatch ruling.
- No AC is ticked at cut; no timer exists at cut; nothing is quiesced, deleted, or scheduled at cut.
- No notice body exists; no send happens here; copy is legally blocked.
- `waiting_for_payment` mints no clock; the machine carries exactly two timers; nothing here adds a third.
- No destruction ever rides a timer; the purge executes only via 368f's sign-off-gated contract.
- Every `verify`-tagged row is unproven until its owner/trigger discharges it.

## Refs

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) · [ADR-002](../adr/ADR-002-temporal-workflows.md) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [ADR-030](../adr/ADR-030-notification-subsystem.md) (reviewed-only) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) · [TKT-368](TKT-368-tenant-grace-lifecycle-temporal-family.md) · [TKT-368a](TKT-368a-temporal-sdk-swap-and-worker.md) · [TKT-368b](TKT-368b-lifecycle-machine-widening-migration.md) · [TKT-368d](TKT-368d-notice-dispatch-family.md) · [TKT-368e](TKT-368e-empty-tenant-pending-accept-reaper.md) · [TKT-368f](TKT-368f-deleted-purge-executor.md) · [TKT-316h](TKT-316h-saas-connect-subscriptions.md) · `apps/core/internal/journey/contracts_draft.go:70-76` · `apps/core/migrations/000019_platform_audit_log.up.sql:26` · `docs/sessions/2026-11-16.md` · `docs/tickets/README.md`
