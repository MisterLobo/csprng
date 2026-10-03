# Ticket: Booking creation saga + expiry timers

- **Type:** feature
- **Priority:** P2
- **Tags:** backend
- **Status:** open
- **Responsible agent:** backend-dev
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`

## Goal

The ADR-007 §3 creation workflow runs on Temporal with its two expiry timers implemented and tested separately: Timer-A (`PENDING → EXPIRED`, slot release only, no refund) and Timer-B (`HELD → EXPIRED`, full refund via the payment port seam), so no booking holds a slot or funds forever.

## Background / context

Child of `docs/tickets/TKT-188-booking-crud-saga.md` (parent Goal/Scope/Prerequisites/Plan/ACs/Risks; 19 AC boxes). This slice owns the creation-workflow + timers lane of the parent Plan step 2; endpoints, confirm-cancel-expiry, and adversarial lanes live in the sibling children. Normative authorities are inherited from the parent: ADR-007 §3 (workflow ID `{tenant_id}:booking:create:{booking_id}`, idempotency-key guard, slot soft-lock + compensation), CONFLICT-2 (opaque L2 envelopes through Temporal args, PII hydrated inside the activity), and the pinned timeouts (Timer-A 15min, Timer-B 48h). Timers build on Temporal per §3 until the Temporal-vs-NATS ruling lands — no timer code on another transport without an architect ruling.

## Scope

- In scope:
  - Creation workflow: idempotency check → slot validation → `PENDING` record → soft-lock → expiry timers → verified-payment-signal `HELD` transition.
  - Timer-A: fires at 15min, `PENDING → EXPIRED`, slot released, no refund issued, expiry event emitted.
  - Timer-B: fires at 48h, `HELD → EXPIRED`, refund issued through the payment port seam, expiry event emitted.
  - Opaque L2 envelopes through Temporal args only; N=1 enforced + capacity default 1 per the TKT-157 seam, no scalar assumptions.
  - Status-enum mapping at the boundary: ADR-007 UPPER_SNAKE canonical mapped to stored lowercase values.
  - Named handoffs (owner + trigger; AC boxes stay purely behavioral): endpoints slice (owner backend-api; trigger endpoints land, then wire this workflow onto them); confirm-cancel-expiry slice (owner backend-dev; trigger creation path lands, then prove confirm/cancel/expiry); payment-port owner lane (refund-seam consumer; trigger Timer-B lands, then conform the port contract).

## Plan

1. Creation workflow per §3 with idempotency guard, slot validation, soft-lock.
2. Timer-A implementation + isolated test (release-only, no refund).
3. Timer-B implementation + isolated test (refund via payment port seam).
4. Gate run: scoped tests + coverage + `go vet` before close.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Two separately-tested timers (Timer-A release-only vs Timer-B full-refund) inside one creation-saga slice | The parent cure split the collapsed expiry timer because one shared path coupled no-refund and full-refund money effects; separate timers make release-vs-refund independently provable while sharing the creation workflow | One shared expiry path (rejected: couples two different money effects behind one test) |
| 2026-10-03 | Provisional priority P2 (`verify`; product DRI ratifies via append-only re-level row) | Orphan holds and missing/double refunds are P2-band data-integrity risks (lost/frozen slots and funds) and this slice owns both compensations; engine critical-path evidence: blocks TKT-141 S4 close + TKT-150 AC1/V5 + TKT-125 Phase 0 | P3 enabling-work (rejected: understates the stuck-slot and stuck-funds integrity risk while timers are unproven) |
| 2026-10-03 | Promote draft→open on Wave-4 GREEN premise (QA-GREEN + ARCH-GREEN + SEC-GREEN on parent TKT-188 cure, recorded 2026-10-03 in docs/sessions/2026-10-03.md) | Parent cure completed and Wave-4 re-review returned all-GREEN, so the premise blocking this child lane is cleared; cited as premise, not re-audited | Stay draft (rejected: Wave-4 GREEN already clears the promotion basis, holding draft would stall the unblocked lane) |

## Acceptance criteria

- [ ] Timer-A fires at 15min: `PENDING → EXPIRED`, slot released, no refund issued, expiry event emitted. Pass: `go test ./internal/booking/... -run TestTimerA_PendingExpiry -count=1` exit 0.
- [ ] Timer-B fires at 48h: `HELD → EXPIRED`, refund issued through the payment port seam, expiry event emitted. Pass: `go test ./internal/booking/... -run TestTimerB_HoldExpiry -count=1` exit 0.
- [ ] Test suite is green on touched `internal/` packages. Pass: `go test ./internal/booking/... -count=1` exit 0.
- [ ] Coverage on touched `internal/` packages meets 60%. Pass: `go test ./internal/booking/... -coverprofile=coverage.out && go tool cover -func=coverage.out` reports total >= 60% (exit 0).

## Prerequisites

- WHAT: Postgres (booking rows + idempotency keys) + Temporal namespace/worker for the §3 saga. Exact hosts/ports/roles: N/A — no live venue is provisioned to this lane at cut time; disposition is fakes/emulator only in the lane's own venue (hermetic Postgres fake + Temporal emulator/test-server; no shared cluster, no shared namespace). Inherits the parent venue disposition (`docs/tickets/TKT-188-booking-crud-saga.md` Prerequisites).
- HOW: lane-local commands only; venue asserted before each run, never assumed.
- WHO: venue provisioning owner is the infra lane; this lane provisions nothing inline.
- STOP LINE: if the emulator/fake path is missing, record the missing path in Verification and stop; never improvise access, never touch shared venues as fallback.

## Verification

Commands run and their evidence — run per the repo QA gate before close: scoped `go test` runs above (exit 0), coverage total >= 60%, plus `go vet ./...` clean. Full-suite red must be proven pre-existing via stash/revert proof.

## Risks / open questions

- Timer home: Temporal-vs-NATS ruling outstanding — timers build on Temporal per §3 until ruled; architect ruling required before any timer code on another transport.
- Refund seam: Timer-B refunds through the payment-port owner lane's contract; dev-fake signal stays a test seam under CONFLICT-1 verify-before-mutate.
- No crypto code ships in this slice (PII column home TBD, owner TKT-125 Phase-0 builder — no column names invented here).
