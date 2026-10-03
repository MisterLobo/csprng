# Ticket: Booking CRUD endpoints (plaintext, A3 authZ)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend
- **Status:** open
- **Responsible agent:** backend-api
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`

## Goal

The booking CRUD endpoint surface exists and behaves: create (with idempotency key), read, provider confirm/reject, and cancel run plaintext-PII flows with caller authZ per ADR-007 A3, so the saga and transition slices have endpoints to orchestrate.

## Background / context

Child of `docs/tickets/TKT-188-booking-crud-saga.md` (parent Goal/Scope/Prerequisites/Plan/ACs/Risks; 19 AC boxes). This slice owns the endpoints lane of the parent Plan step 1; saga/timer, confirm-cancel-expiry, and adversarial lanes live in the sibling children. Normative authorities are inherited from the parent: ADR-007 §2 state machine, §3 saga, appendix A1–A7 (CONFLICT-1 verify-before-mutate, CONFLICT-2 opaque L2 envelopes), and A3 caller authZ.

## Scope

- In scope:
  - Create endpoint: persists a `PENDING` booking under a namespaced idempotency key; repeat create with the same key returns the original, no duplicate row.
  - Read endpoint: returns the caller's own booking data (plaintext Phase-0; PII column home is TBD, owner TKT-125 Phase-0 builder — no column names invented here).
  - Provider confirm endpoint: `HELD → CONFIRMED` for the owning provider in the same tenant scope.
  - Provider reject endpoint: `HELD → RELEASED`, slot freed.
  - A3 authZ cells at the boundary: caller == owning party + role permits + tenant scope matches; `cancelledBy` server-derived, never client-supplied.
  - CONFLICT-1 honored: no dev-fake `payment_received` bypass — signature + timestamp tolerance + `event.id` dedup + amount/currency assertion before any `PENDING → HELD` mutation.
- Out of scope / non-goals:
  - Timer implementation and expiry compensation (sibling creation-saga-timers slice).
  - Cancel-path and terminal-state depth (sibling confirm-cancel-expiry slice).
  - Adversarial races, illegal-transition regression, denial-sink hook-up, read-view isolation proofs (sibling adversarial-authz slice).
  - PII encryption, key columns (TKT-125 Phases 1–4); live money movement (payment-port owner lane).
  - Named handoffs (owner + trigger; AC boxes stay purely behavioral): creation-saga-timers slice (owner backend-dev; trigger endpoints land, then wire the creation workflow onto them); confirm-cancel-expiry slice (owner backend-dev; trigger endpoints land, then prove confirm/cancel/expiry paths); TKT-150 sink hook-up consumed by the adversarial slice; Phase-3 handoff (consumer TKT-125 Phase 3; content bar recorded at parent close).

## Plan

1. Create + read endpoints with idempotency-key guard and A3 caller checks, plaintext PII.
2. Provider confirm/reject endpoints with owning-provider + same-tenant preconditions.
3. Verified-payment-signal seam per CONFLICT-1 (verify-before-mutate ordering).
4. Gate run: scoped tests + `go vet` before close.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Endpoints-only slice: create/read/confirm/reject plus verified-signal seam; timers, cancel depth, and adversarial proofs left to siblings | One lane, one close bar — the parent review rejected the 4-lanes-in-one-ticket shape, so the endpoint surface closes on its own happy-path evidence while engine and negative proofs close elsewhere | Keep endpoints bundled with saga/timers (rejected: re-creates the unstartable single-build-ticket shape) |
| 2026-10-03 | Provisional priority P2 (`verify`; product DRI ratifies via append-only re-level row) | Unsound idempotency/retry is a P2 band trigger and this slice owns the idempotency-key guard; engine critical-path evidence: blocks TKT-141 S4 close + TKT-150 AC1/V5 + TKT-125 Phase 0 | P3 enabling-work (rejected: understates the double-apply data-integrity risk this slice exists to close) |
| 2026-10-03 | Promote draft→open on Wave-4 GREEN premise (parent TKT-188 cure completed; QA-GREEN + ARCH-GREEN + SEC-GREEN recorded in docs/sessions/2026-10-03.md) | Parent gate cleared so this slice is startable; premise cited, not re-audited | Stay draft (rejected: leaves a startable slice gated on a cleared parent with no open issue to resolve) |

## Acceptance criteria

- [ ] Create persists a `PENDING` booking and a repeat create with the same idempotency key returns the original with no duplicate row. Pass: `go test ./internal/booking/... -run TestCreateBooking_Idempotent -count=1` exit 0.
- [ ] Verified payment signal transitions `PENDING → HELD` (signature plus timestamp plus event-id dedup plus amount/currency assertion before mutation; mismatch transitions nothing). Pass: `go test ./internal/booking/... -run TestPaymentSignal_PendingToHeld -count=1` exit 0.
- [ ] Provider confirm transitions `HELD → CONFIRMED` for the owning provider in the same tenant scope. Pass: `go test ./internal/booking/... -run TestConfirm_HeldToConfirmed -count=1` exit 0.
- [ ] Provider reject transitions `HELD → RELEASED` and frees the slot. Pass: `go test ./internal/booking/... -run TestReject_HeldToReleased -count=1` exit 0.
- [ ] No crypto code ships in this slice (ciphertext columns untouched; absence proven by scan). Pass: `rg -l 'decrypt|wrapDEK|blind_index' internal/booking/` exits 1 with no hits.

## Prerequisites

- WHAT: Postgres (booking rows + idempotency keys) + Temporal namespace/worker reference for endpoint-adjacent seams. Exact hosts/ports/roles: N/A — no live venue is provisioned to this lane at cut time; disposition is fakes/emulator only in the lane's own venue (hermetic Postgres fake + Temporal emulator/test-server; no shared cluster, no shared namespace). Inherits the parent venue disposition (`docs/tickets/TKT-188-booking-crud-saga.md` Prerequisites).
- HOW: lane-local commands only; venue asserted before each run, never assumed.
- WHO: venue provisioning owner is the infra lane; this lane provisions nothing inline.
- STOP LINE: if the emulator/fake path is missing, record the missing path in Verification and stop; never improvise access, never touch shared venues as fallback.

## Verification

Commands run and their evidence — run per the repo QA gate before close: scoped `go test` runs above (exit 0), plus `go vet ./...` clean. Full-suite red must be proven pre-existing via stash/revert proof.

## Risks / open questions

- Slot-availability source may shift under this build while TKT-153 is unmerged — coordinate, do not fork its query logic.
- Payment-signal contract pinned per parent CONFLICT-1; emitter stays with the payment-port owner lane.
- Timeout values pinned at parent (Timer-A 15min, Timer-B 48h); the §2.3 prose fix itself is owned by the ADR lane.
