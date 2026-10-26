<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051f — Booking read-audit emitter (the sink for `booking.ReadAuditSink`)

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, audit, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051a](TKT-051a-backend-apis.md) (port owner), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (D30/D30a–D30e)

## Goal

Implement and wire the booking read-audit **emitter** — the actual sink for the `booking.ReadAuditSink` port landed by TKT-051a — so that booking reads that owe an audit line can be served instead of failing closed with `BOOKING_READ_AUDIT_UNAVAILABLE`.

## Background / context

TKT-051a landed the **port** (`booking.ReadAuditSink`, error-returning, in the booking package) and the **refusal** (`BOOKING_READ_AUDIT_UNAVAILABLE`, 503). The emitter — the concrete audit-sink implementation and its wiring into the adapter — is the booking/audit lane's deliverable (ADR-039 D30d). It has never been ticketed, so the sink is unpopulated in production and every booking read that owes an audit line refuses with `BOOKING_READ_AUDIT_UNAVAILABLE`. This ticket tracks that work.

Constraints from ADR-039:
- D30a: the port is error-returning so the adapter compiles before the emitter lands.
- D30b: refusal code is `BOOKING_READ_AUDIT_UNAVAILABLE`, 503 `Unavailable`.
- D30d: the PORT lands in TKT-051a; the EMITTER lands here.
- D30e: the refusal is decided **before** the row is served and is the **same answer whether or not the row exists**, so an unwired emitter can never become an existence oracle inside the tenant. The emitter must preserve this property.
- A new `booking.read` action constant and its relay topic are added here (not in the tree's vocabulary today; `EmitBookingTransition` refuses out-of-matrix actions).

## Scope

- In scope: implement `booking.ReadAuditSink` (concrete sink), add the `booking.read` action constant + relay topic, wire the sink into the booking adapter, preserve D30e ordering (audit decision before row resolution).
- Out of scope: changing the refusal code, changing D30e ordering, fabricating a production substitute for any other seam, any gateway/frontend change.

## Implementation details

- **Port location:** `apps/core/internal/booking/` (where `ReadAuditSink` is declared). Implement the concrete sink in the audit package (`apps/core/internal/audit/`), following the pattern of `EmitBookingTransition` / `EmitBookingDenied`.
- **Action constant:** add `booking.read` to the action vocabulary (`apps/core/internal/audit/emitter.go` action list) plus its relay topic; the emitter emits on this action for successful reads.
- **Wiring:** inject the sink into `AvailabilityGRPCServer` / the booking adapter (wherever `ReadAuditSink` is consumed) via the existing dependency-injection path; follow the `deps.AvailabilityIdentityResolver` pattern (declared, read, assigned at wiring).
- **Ordering (D30e):** the adapter decides whether the audit can be emitted **before** it resolves the row, before it decides whether the row may be read, and before it touches the store. If emission cannot be made, answer `BOOKING_READ_AUDIT_UNAVAILABLE` (503) regardless of row existence.
- **Tests:** add a test proving emission succeeds when the sink is wired (and the read is served) and that the refusal still fires when it is not; mirror `TestBookingReadAuditRefused`.

## Acceptance criteria

- [ ] A concrete `booking.ReadAuditSink` implementation exists and is wired into the booking adapter via dependency injection.
- [ ] The `booking.read` action constant and its relay topic are added to the audit vocabulary.
- [ ] When the sink is wired, a booking read that owes an audit line is served (not refused).
- [ ] When the sink is not wired, the refusal `BOOKING_READ_AUDIT_UNAVAILABLE` (503) still fires and is the same answer whether or not the row exists (D30e preserved).
- [ ] The audit decision is made before the row is resolved (ordering test).
- [ ] `go test ./...` and `go vet ./...` pass; `TestBookingReadAuditRefused` still passes.
- [ ] No frontend, gateway, or schema change is present.

## Verification

```bash
cd apps/core && go test ./internal/server/ -run 'TestBookingReadAuditRefused' -count=1 -v
cd apps/core && go test ./internal/audit/ -count=1
cd apps/core && go vet ./...
```

## Audit (QA result + close-out)

_Not yet run — ticket just cut._

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-27 | Cut a dedicated ticket rather than leave the emitter as an unnamed lane deliverable | ADR-039 D30d assigns the emitter to "the booking/audit lane" but no ticket existed, so the work was untracked and the sink stayed unpopulated. A ticket makes it dispatchable and auditable. | Leave unnamed (rejected: the deliverable is invisible to the index and cannot be dispatched or gated) |
