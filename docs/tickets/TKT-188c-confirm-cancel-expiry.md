# Ticket: Booking confirm / cancel / expiry transitions

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** open
- **Responsible agent:** backend-dev
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`

## Goal

The post-hold transition surface is proven: `HELD → CONFIRMED` / `HELD → RELEASED`, cancel from `PENDING` and `HELD`, and expiry terminals that stay terminal, so every held booking reaches exactly one stable outcome with its slot and funds settled.

## Background / context

Child of `docs/tickets/TKT-188-booking-crud-saga.md` (parent Goal/Scope/Prerequisites/Plan/ACs/Risks; 19 AC boxes). This slice owns the confirmation-path lane of the parent Plan step 2 (timer cancel on confirm plus terminal handling); endpoints, creation-timers, and adversarial lanes live in the sibling children. Normative authorities are inherited from the parent: ADR-007 §2.3 transitions, A3 caller authZ, and the pinned timeouts (Timer-A 15min, Timer-B 48h).

## Scope

- In scope:
  - Confirm path: `HELD → CONFIRMED` for the owning provider in the same tenant scope, with expiry-timer cancel.
  - Reject path: `HELD → RELEASED`, slot freed.
  - Cancel path: cancel from `PENDING` (records `CANCELLED`, slot freed, no refund) and cancel from `HELD` (records `CANCELLED`, refund via the payment port seam).
  - Expiry terminals stable: `EXPIRED` / `CANCELLED` / `RELEASED` accept no further transition.
  - A3 authZ on each path: owning-party + role permits + tenant scope; denied transitions emit audits via the sink call sites.
  - Named handoffs (owner + trigger; AC boxes stay purely behavioral): endpoints slice (owner backend-api; trigger endpoints land, then prove these paths through them); creation-saga-timers slice (owner backend-dev; trigger timers land, then prove timer-cancel-on-confirm against them); adversarial slice (owner backend-qa; trigger paths land, then run illegal-transition and race proofs against them).

## Plan

1. Confirm + reject paths with timer-cancel and slot/funds settlement.
2. Cancel paths from `PENDING` and `HELD` with refund-seam behavior per origin state.
3. Terminal-stability asserts for `EXPIRED` / `CANCELLED` / `RELEASED`.
4. Gate run: scoped tests + `go vet` before close.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Confirm/cancel/expiry-transition slice separate from endpoints and creation timers | Confirmation paths need timer-cancel plus per-origin cancel semantics (no-refund vs refund), which is engine-transition evidence distinct from endpoint-shape evidence and timer-firing evidence | Fold into endpoints slice (rejected: mixes shape proofs with settlement proofs behind one close bar) |
| 2026-10-03 | Provisional priority P3 (`verify`; product DRI ratifies via append-only re-level row) | Accepted ADR-007 §2 is decided and other work waits (blocks TKT-141 S4 close + TKT-150 AC1/V5 + TKT-125 Phase 0), but nothing is currently broken — the P3 enabling-work band | P2 data-integrity risk (rejected: this slice proves already-guarded transitions rather than owning the idempotency or compensation guards) |
| 2026-10-03 | Promote draft→open on Wave-4 GREEN premise (QA-GREEN + ARCH-GREEN + SEC-GREEN on parent TKT-188 cure, recorded 2026-10-03 in docs/sessions/2026-10-03.md) | Parent cure completed and Wave-4 re-review returned all-GREEN, so the premise blocking this child lane is cleared; cited as premise, not re-audited | Stay draft (rejected: Wave-4 GREEN already clears the promotion basis, holding draft would stall the unblocked lane) |

## Acceptance criteria

- [ ] Cancel from `PENDING` records `CANCELLED`, frees the slot, and issues no refund. Pass: `go test ./internal/booking/... -run TestCancel_PendingCancelled -count=1` exit 0.
- [ ] Cancel from `HELD` records `CANCELLED` and issues a refund through the payment port seam. Pass: `go test ./internal/booking/... -run TestCancel_HeldRefunds -count=1` exit 0.
- [ ] Terminal states are stable: `EXPIRED`, `CANCELLED`, and `RELEASED` bookings accept no further transition. Pass: `go test ./internal/booking/... -run TestTerminals_Stable -count=1` exit 0.
- [ ] Static analysis is clean. Pass: `go vet ./...` exit 0.

## Prerequisites

- WHAT: Postgres (booking rows + idempotency keys) + Temporal namespace/worker reference for timer-cancel asserts. Exact hosts/ports/roles: N/A — no live venue is provisioned to this lane at cut time; disposition is fakes/emulator only in the lane's own venue (hermetic Postgres fake + Temporal emulator/test-server; no shared cluster, no shared namespace). Inherits the parent venue disposition (`docs/tickets/TKT-188-booking-crud-saga.md` Prerequisites).
- HOW: lane-local commands only; venue asserted before each run, never assumed.
- WHO: venue provisioning owner is the infra lane; this lane provisions nothing inline.
- STOP LINE: if the emulator/fake path is missing, record the missing path in Verification and stop; never improvise access, never touch shared venues as fallback.

## Verification

Commands run and their evidence — run per the repo QA gate before close: scoped `go test` runs above (exit 0) plus `go vet ./...` clean. Full-suite red must be proven pre-existing via stash/revert proof.

## Risks / open questions

- Cancel-vs-expiry race: a cancel landing against a firing expiry timer must resolve to exactly one terminal — owned by the adversarial slice's race proofs.
- Refund seam stays with the payment-port owner lane; this slice consumes the verified seam only.
- No crypto code ships in this slice (PII column home TBD, owner TKT-125 Phase-0 builder — no column names invented here).
