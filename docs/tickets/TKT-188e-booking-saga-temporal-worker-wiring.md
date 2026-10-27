<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Booking saga Temporal worker + gRPC production wiring

- **Type:** feature
- **Tags:** backend
- **Status:** draft
- **Priority:** P2
- **Parent:** [TKT-188](TKT-188-booking-crud-saga.md) (Booking CRUD + Temporal saga)
- **Depends on:** TKT-188b (Booking creation saga + expiry timers, `done`; the workflow and domain layer are the substrate this ticket wires), [docs/adr/ADR-007-booking-scheduling-engine.md](../docs/adr/ADR-007-booking-scheduling-engine.md) (accepted — §3 Temporal workflows; the schema it names is the handoff this ticket closes).
- **Depends from:** TKT-141 (S4 close), TKT-150 (audit emitter wiring), TKT-143 (booking audit emitters) — these all block on "booking mutation/saga flows land" per their own tickets; this slice is the land.
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** author = Supervisor (cut from TKT-188/TKT-188b handoff); implementer = `backend-dev`; testing = `backend-testing`; QA = `backend-qa`; closer = `backend-lead` (team lead owns close per AGENTS.md).
- **Created:** 2026-10-27
- **Blockers:** TKT-188b close residual (1): "Owner: whoever wires `internal/server` + the saga worker." — TKT-188b:186; TKT-188 parent residual (TKT-188:186): "nothing in the slice is HTTP-reachable — fiber route registration and saga-worker registration are recorded deferrals in the children."

## Context

ADR-007 §3.1 defines `BookingCreationWorkflow` as the §3.1 creation saga. TKT-188b built the workflow in `internal/booking/workflow.go:333` and the domain layer it drives in `internal/booking/saga.go`. The workflow is runnable (in-process Temporal test server executes it in `timer_test.go`), but the production plumbing is a documented, unowned handoff:

1. **Worker registration** (`workflow.go:76–77`) — `w.RegisterWorkflowWithOptions(booking.BookingCreationWorkflow, workflow.RegisterWorkflowOptions{Name: booking.WorkflowTypeCreate})` and the matching activity registrations are commented out. `worker.Options.DisableRegistrationAliasing` must be set (string-name activity registration, per the header comment).
2. **Namespace / client** — no production `workflow.NewClient` exists for the booking saga namespace. `provision_workflow.go:30` defines a different `internal/journey` workflow and is itself commented.
3. **gRPC → workflow handoff** — `internal/server/booking_grpc.go:43` (`CreateBooking`) converts the proto request to `booking.CreationArgs` and calls `s.service.ReserveSlot(ctx, creationArgs)` — the domain `SagaService` activity bodies — not the workflow. The domain layer is proven without a running Temporal worker; the production handoff from `ReserveSlot` to `ExecuteWorkflow(BookingCreationWorkflow, args)` does not exist.

TKT-188 (parent, `done`) discloses this residual explicitly: "fiber route registration and saga-worker registration are recorded deferrals in the children." No child ticket currently claims it.

## Goal

Make the booking creation saga runnable in production: register `BookingCreationWorkflow` and its activity set on the `csprng-saga` Temporal worker, add the production `workflowClient`, and wire the gRPC `CreateBooking` handler to start the workflow end-to-end with opaque IDs only (no PII in the workflow layer). Close the TKT-188/TKT-188b handoff so the creation saga is no longer a domain object on an unregistered worker.

## Reproductions

**Actual behavior:** `BookingCreationWorkflow` has zero production call sites. Repo-wide non-test grep for `RegisterWorkflow`, `NewWorker`, `ExecuteWorkflow` against `internal/booking/` returns zero matches outside `*_test.go`. `workflow.go:76–77` is commented. The gRPC handler `CreateBooking` calls the domain service directly (`s.service.ReserveSlot`) — no Temporal client call.

**Expected behavior:** a registered `csprng-saga` Temporal worker (namespace from ADR-007), a `workflowClient` configured with `DisableRegistrationAliasing=true`, `BookingCreationWorkflow` registered on that worker, matching activities registered, `CreateBooking` starts or signals the workflow with opaque IDs only, and the gRPC handler returns the saga's `bookingID` (no PII hydration in the gRPC layer).

## Plan

1. Locate the existing worker-bootstrap path (if any) and either reactivate it or add the `csprng-saga` worker next to it. Resolve `worker.Options.DisableRegistrationAliasing`.
2. Register `BookingCreationWorkflow` and the `SagaService` activity set (`ValidateSlot`, `ReserveSlot`, etc.) on the booking-saga worker.
3. Add a production `workflow.NewClient` (namespace `csprng-saga` from ADR-007) in `internal/server/` or `internal/booking/` where the domain service can obtain it (DI-style or constructor-injected — keep the domain layer testable, as TKT-188b's `SagaService` fakes do today).
4. In `CreateBooking` (`internal/server/booking_grpc.go:74`), replace or wrap the `s.service.ReserveSlot(...)` direct-call path with `workflowClient.ExecuteWorkflow(BookingCreationWorkflow, CreationArgs)` — opaque IDs only, PII hydrates inside the activity. Preserve the existing `CreationArgs` shape so the in-process tests in `timer_test.go` stay green.
5. Add end-to-end Temporal integration coverage: a test-server run that proves `CreateBooking`'s proto conversion drives the real workflow end-to-end (replaces the in-process `ExecuteWorkflow(...)` call in `timer_test.go` that currently sits unconnected from gRPC).
6. Add CI env-pair assertion (`CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL`) so the venue-backed tests run in CI (TKT-188b:108 disclosure 2; the armed run caught both the Bun multi-column scan error and the swapped overlap-predicate arguments — this lane must assert the pair before close).
7. Run `go test ./internal/booking/...` (match counts, non-vacuous) plus `go test ./internal/server/...` (gRPC → workflow path), `go vet ./...`, `gofmt -l internal/booking/ internal/server/` empty, coverage ≥ 60%.

## Scope

- In scope: the production worker registration, `workflowClient`, `CreateBooking` gRPC → Temporal handoff, end-to-end integration coverage, CI env-pair assertion.
- Out of scope / non-goals: ADR-007 `HELD → CANCELLED` CONFLICT (routed to ADR lane + TKT-143/TKT-150, kept open at TKT-188 parent); `payments` migration / durable deposit home (TKT-188:186 "deposit expectation still has no durable home"); non-booking journeys. This ticket closes exactly one deferred handoff: the worker + client + gRPC wiring for the booking creation saga.

## Implementation details

- Keep the existing `SagaService` fakes untouched; the production wiring is a new transport layer (worker + client), not a rewrite of `saga.go`.
- Follow TKT-188b's `workflow.go:76–77` header comment: `worker.Options.DisableRegistrationAliasing` must be set for string-name activity registration.
- Temporal args stay opaque (IDs only) per ADR-007 CONFLICT-2 and TKT-188:134; PII hydrates inside the activity, not the gRPC handler.
- Wire `CreateBooking` so the proto → `CreationArgs` conversion at `booking_grpc.go:62–70` feeds the workflow unchanged; the activity bodies in `saga.go` remain the authority on slot validation / reservation state.

## Acceptance criteria

- [ ] `BookingCreationWorkflow` has at least one production call site outside `*_test.go` (grep for the symbol + `RegisterWorkflowWithOptions` returns at least one non-test match each).
- [ ] The gRPC handler `CreateBooking` invokes the workflow (directly or via `workflowClient.ExecuteWorkflow`) for a non-test `csprng-saga` namespace; the handler's return carries a booking id, not PII.
- [ ] Temporal args carry only opaque IDs; no PII is passed across the gRPC → workflow boundary (code review — verify `CreationArgs` fields).
- [ ] The existing in-process Temporal test suite in `timer_test.go` still runs green (at least one `ExecuteWorkflow` test still compiles and passes — if refactored, the replacement must be equivalent).
- [ ] End-to-end gRPC → workflow test exists and is non-vacuous: `CreateBooking` proto converts → `ExecuteWorkflow(BookingCreationWorkflow, ...)` → activity → persisted `PENDING` booking row.
- [ ] CI asserts the env pair (`CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL`) so the armed-venue test run is no longer SKIP.
- [ ] `go test ./internal/booking/... ./internal/server/...` exit 0 with matched-test counts (no `-run` vacuities), `go vet ./...` exit 0, `gofmt -l` empty, coverage ≥ 60%.

## Alternatives considered

- Do not wire the worker (rejected: TKT-188's parent close explicitly records worker registration as a deferred child; this ticket is that child).
- Wire the worker as part of a future consolidated "Platform" ticket (rejected: the handoff is fully specified in code and ADR-007; a generic ticket would rediscover the same decisions).
- Change the domain `SagaService` to return a `workflow.Run` and start the workflow from the domain layer itself (rejected: the domain layer's fake-based tests in TKT-188b are the regression contract — moving the `workflowClient` import into `saga.go` would break fakes and lose the hermetic test surface).

## Scope

- In: production Temporal worker + client + gRPC wiring for the booking creation saga only.
- Out: `payments` migration / durable deposit home (TKT-188 parent residual); ADR-007 CONFLICT (routed ADR lane + TKT-143/TKT-150); other journeys (e.g. `internal/journey`).

## Decision log

| Date | Decision | Reasoning | Alternatives |
| --- | --- | --- | --- |
| 2026-10-27 | Cut as TKT-188e, Parent: TKT-188, Status: `draft`. | TKT-188 (parent, `done`) discloses worker registration as the open residual; TKT-188b:186 names the handoff explicitly; the user directed this ticket to sit under 188. | Standalone TKT-298 (rejected: loses the parent/child provenance the close-out records; reviewer would orphan the handoff entry). |
| 2026-10-27 | Child row added to TKT-188 subtickets table and README index row 317. | Subticket execution rule: parent keeps the subticket map; doc-integrity L2 checks parent-table membership for `Parent:` children. | Omit parent-table row (rejected: leaves an unregistered child; L2 orphan risk). |

## Verification

- Not yet recorded. No edits have landed in a released build. Current state is a work-in-progress ticket whose Status is `draft`; nothing here should be treated as a shipped contract.

## Audit
