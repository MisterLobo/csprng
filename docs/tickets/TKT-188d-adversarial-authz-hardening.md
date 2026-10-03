# Ticket: Booking adversarial + authZ hardening

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** in-progress
- **Responsible agent:** backend-qa
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`

## Goal

The booking engine is proven under attack and under the wrong caller: concurrent creates and slot races settle cleanly, per-timer compensations hold, illegal transitions are rejected, read views isolate by caller, and every denial and transition calls the audit sink — so the sibling slices cannot close green on happy paths alone.

## Background / context

Child of `docs/tickets/TKT-188-booking-crud-saga.md` (parent Goal/Scope/Prerequisites/Plan/ACs/Risks; 19 AC boxes). This slice owns the adversarial lane of the parent Plan step 3 plus the denial-sink hook-up and read views; happy-path endpoints, creation timers, and confirm/cancel/expiry depth live in the sibling children. Normative authorities are inherited from the parent: A3 caller authZ with the booking-instance matrix skeleton (rows consumer/provider/platform × actions × scope own/other/cross-tenant), read views own-only with other-party keys omitted and platform same-scope access audit-logged, and the emitter-matrix call sites for denials and transitions.

## Scope

- In scope:
  - Concurrent double-create: exactly one row wins the idempotency key under race.
  - Slot race: single-winner election, loser compensates (hold released, slot freed, terminal recorded), no orphan holds.
  - Per-timer expiry compensation: release-only vs refund effects hold per timer.
  - Illegal transitions rejected with regression tests (e.g. confirming a `PENDING` / `EXPIRED` booking).
  - Read views: caller sees only its own booking data, other-party keys omitted; cross-tenant access denied with 403.
  - Denial-sink hook-up: every 403/422 denial and every state transition calls the audit sink call sites named in the parent Risks.
  - No crypto code ships in this slice (PII column home TBD, owner TKT-125 Phase-0 builder — no column names invented here; absence scan owned by the endpoints slice).
  - Named handoffs (owner + trigger; AC boxes stay purely behavioral): endpoints slice (owner backend-api; trigger endpoints land, then attack them here); creation-saga-timers slice (owner backend-dev; trigger timers land, then prove per-timer compensation here); confirm-cancel-expiry slice (owner backend-dev; trigger paths land, then prove illegal-transition rejection here).

## Plan

1. Concurrent-create and slot-race proofs (winner election, loser compensation, no orphans).
2. Per-timer compensation asserts (release-only vs refund).
3. Illegal-transition regression plus read-view isolation (own-only, cross-tenant 403).
4. Denial-sink hook-up asserts plus no-crypto scan; gate run before close.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Adversarial + authZ + sink hook-up in one QA-owned slice with prefix/regex suite commands | Race, compensation, illegal-transition, view-isolation, and sink proofs share one venue and one attacker mindset; suite-scoped `-run` prefixes keep each box to a single command and a single green-suite outcome | Scatter negative proofs across the happy-path slices (rejected: lets each slice close green without ever running its attacker) |
| 2026-10-03 | Provisional priority P3 (`verify`; product DRI ratifies via append-only re-level row) | Accepted ADR-007 A3 plus the emitter matrix are decided and other work waits on the sink hook-up (blocks TKT-141 S4 close + TKT-150 AC1/V5), but nothing is currently broken — the P3 enabling-work band | P4 hardening-with-no-exposure (rejected: understates that downstream closes wait on the sink hook-up this slice owns, not merely on hardening depth) |
| 2026-10-03 | Promote draft→open on Wave-4 GREEN premise | Parent TKT-188 cure completed and Wave-4 re-review returned QA-GREEN (lane 19/19 + 5/4/4/5 pass) + ARCH-GREEN + SEC-GREEN on 2026-10-03 per `docs/sessions/2026-10-03.md`, cited as premise without re-audit; slice actionable as scoped | Stay draft (rejected: Wave-4 GREEN premise already satisfies the promotion basis) |
| 2026-10-04 | **(Supervisor) DISPATCH `open` -> `in-progress` at work start, owner-executor backend-qa.** Dispatched under user directive "resume 188" as the last TKT-188 child and the one carrying TKT-141's S4-D1 (denial-sink seam hook-up) and S4-D2 (`*-at`/`*-count` key naming), plus the concurrent dedupe-race proof the sibling QA ruled was owed here. Siblings 188a/b/c are built, QA-gated and closed; this lane builds on `internal/booking/` and must not weaken anything they pin. **Recorded because the same flip was OMITTED for 188a/188b/188c** — all three sat at `open` through their entire build and went straight to `done`, so their history carries no `in-progress` state. The convention followed here is `TKT-141:140` and `TKT-150:47`, both of which record `DISPATCH open->in-progress`. | Flipping at dispatch rather than at close is what makes work started legible in a ticket history, and it is the only signal distinguishing a stalled `open` from an active one. Recording the omission here rather than silently reconstructing it in the three closed siblings keeps the append-only record honest. | Dispatch leaving `open` and flip only at close (rejected: reproduces the omission); retroactively insert dispatch rows into 188a/b/c (rejected: they are closed, and a back-dated dispatch row would assert a decision never taken at that time). |

## Acceptance criteria

- [ ] Concurrent creation settles cleanly: one row wins the idempotency key and the slot race elects exactly one winner with loser compensation and no orphan holds. Pass: `go test ./internal/booking/... -run TestConcurrent -count=1` exit 0.
- [ ] Per-timer expiry compensation holds: release-only effects on the pending timer and refund effects on the hold timer. Pass: `go test ./internal/booking/... -run TestTimer -count=1` exit 0.
- [ ] Illegal transitions are rejected with regression tests. Pass: `go test ./internal/booking/... -run TestIllegalTransitions -count=1` exit 0.
- [ ] Read views isolate by caller and cross-tenant access is denied with 403. Pass: `go test ./internal/booking/... -run 'Test(ReadViews_OwnOnly|CrossTenant_Forbidden)' -count=1` exit 0.
- [ ] Every 403/422 denial and every state transition calls the audit sink call sites. Pass: `go test ./internal/booking/... -run TestAuditSink_CalledOnDenialAndTransition -count=1` exit 0.

## Prerequisites

- WHAT: Postgres (booking rows + idempotency keys) + Temporal namespace/worker reference for race and compensation asserts. Exact hosts/ports/roles: N/A — no live venue is provisioned to this lane at cut time; disposition is fakes/emulator only in the lane's own venue (hermetic Postgres fake + Temporal emulator/test-server; no shared cluster, no shared namespace). Inherits the parent venue disposition (`docs/tickets/TKT-188-booking-crud-saga.md` Prerequisites).
- HOW: lane-local commands only; venue asserted before each run, never assumed.
- WHO: venue provisioning owner is the infra lane; this lane provisions nothing inline.
- STOP LINE: if the emulator/fake path is missing, record the missing path in Verification and stop; never improvise access, never touch shared venues as fallback.

## Verification

Commands run and their evidence — run per the repo QA gate before close: scoped `go test` runs above (exit 0), `rg` scan exits 1, plus `go vet ./...` clean. Full-suite red must be proven pre-existing via stash/revert proof.

## Risks / open questions

- Emitter design and sink mechanism stay with their owner lanes; this slice owns CALLING the sink at the named seams only.
- Cancel-vs-expiry race resolution to exactly one terminal is proven here, not in the transition slice.
- Platform same-scope access stays audit-logged; unknown keys rejected, never silently dropped.
