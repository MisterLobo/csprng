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
| 2026-10-27 | **Pre-flight pass 1 of max 10: HOLD** (two read-only lanes + Supervisor re-verification). Impl-details graded **C−**, below the B− floor. Technical blockers T1–T9 and lifecycle blockers L1–L6 recorded in the next two rows. | Promoting would dispatch a lane whose close bar is a lottery: four of seven ACs have no executable bar and two are unmeetable by construction. Every blocker was re-verified by the Supervisor with executed commands (`grep`, `git show`, `go test`), not taken on a lane's report. | Promote anyway (rejected: bars unsound); fix in-lane (rejected: delegation mandate — a fix lane owns it); silently narrow the scope (rejected: it changes the deliverable the user asked to begin). |
| 2026-10-27 | **Technical blockers (each Supervisor-re-verified):** T1 AC3 unmeetable — `GetBooking` has no success path (`SagaService` has no `Get`; `booking.Service.Get` is unwired), so "served (not refused)" cannot be produced in scope. T2 AC5 unobservable — the adapter holds no store/row-resolution seam. T3 AC4 and `## Verification` vacuous — `TestBookingReadAuditRefused` calls `NewBookingGRPCServer(nil)` and exits at the nil-service branch. T4 AC2 "relay topic" does not exist — `audit_log_outbox.event_type` is the fixed literal `"audit.record_created"` (`logger.go:419`), not the action. T5 AC1 DI path does not exist — `NewBookingGRPCServerWithSeams` has zero callers and `BookingJourneyService` is never registered on the core gRPC server. T6 sink location `internal/audit` is an import cycle — `internal/booking` already imports `internal/audit` (`booking/audit_adapter.go:11`). T7 actor contract unpinned — `AuditLogger.Log` requires `Actor`, `ReadAuditRecord` carries no actor/sub, and ADR-039 D30a names Kid+Sub. T8 one executable bar per AC is missing. T9 Background is false of the tree (next row). | Each bar was run against HEAD where cheap; the module-wide suite was not claimed green. The defect classes are promotion-protocol §2 taxonomy items 3, 5, 7 and 8, not "deliverable absent at HEAD" (§2a). | Checking boxes on partial evidence (rejected: vacuous green). |
| 2026-10-27 | **Observed-error premise falsified.** `BOOKING_READ_AUDIT_UNAVAILABLE` is a gateway-level mislabel of ANY gRPC failure, not a core code: `grep -rn BOOKING_READ_AUDIT_UNAVAILABLE apps/core` returns no hits; the string is emitted by `availability.controller.ts:89` and `booking.controller.ts:138/287`; the booking read leg (`readBooking`) never calls gRPC and refuses with `BOOKING_NOT_LIVE`; availability has no read-audit sink. | The Background's claim that TKT-051a landed "the refusal (`BOOKING_READ_AUDIT_UNAVAILABLE`, 503)" in core is false. Completing this ticket as written would not fix the observed 05:50 error, whose real shape is a gateway error-mapping collapse (transport failure and domain error both become one misleading code). | Keep the false Background (rejected: false of the tree); claim this ticket fixes the observed error (rejected: it does not); quietly re-scope to the gateway mapping without a ticket (rejected: separate deliverable, needs its own record). |
| 2026-10-27 | **Lifecycle blockers:** L1 missing `## Plan` (`TEMPLATE.md:215`, must end with the QA gate + lead close-out), `## Files touched` (`TEMPLATE.md:372`, "MUST include from the outset"), and `## Risks / open questions` (`TEMPLATE.md:408`). L2 `Agents (lifecycle)` is a single owner, not the binding LIST with `(pending)` roles (`TEMPLATE.md:16-20`). L3 no AC carries its own pass bar and four are compound (`TEMPLATE.md:262-269`). L4 tags `audit` and `booking` are outside the README vocabulary (`README.md:5`). L5 parent `TKT-051` is unlinked and absent from its child map. L6 the `TKT-298 → TKT-051f` renumber decision is unrecorded (`AGENTS.md:134`). | Structural gate exits were green only because `TKT-051*` is number-grandfathered (`gate-ticket-required-sections.mjs` skips num<200), so green is not evidence of template compliance. | Treat grandfathering as an exemption (rejected: the AGENTS-IN-LIFECYCLE and AC-standard rules are binding on new tickets regardless of number). |
| 2026-10-27 | **Next step (fix list, pass 2):** (1) user ruling on scope — narrow to the sink + audit decision, or expand to the full booking read path; (2) retarget AC3/AC5 to what is observable in the chosen scope; (3) replace "relay topic" with the action constant name + insertion point; (4) pin the sink package (`internal/booking`, beside `SignedAuditTransitionSink`) and forbid `internal/audit` importing `internal/booking`; (5) pin the actor/record contract and its owner (a TKT-051a file); (6) add `## Plan`, `## Files touched`, `## Risks / open questions`; (7) rewrite the lifecycle roster; (8) fix tags; (9) link parent `TKT-051` and add the child-map row; (10) record the renumber; (11) give every AC one executable pass bar. Promotion (`draft → open`) rides the same commit as the fixes after pass 2 returns ACCEPT. | The fix set has internal dependencies (the AC text depends on the scope ruling), so it is one fix lane's slice, not two. | Dispatch the fix before the user's scope ruling (rejected: the ruling changes the deliverable). |
