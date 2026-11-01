<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Booking Create RPC hangs while saga arms 15-min timer

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-11-01
- **Linked sessions:** (none yet)

## Goal

`CreateBooking` returns the server-minted booking id with PENDING status promptly
instead of blocking until the Temporal saga completes.

## Background / context

Frontend "Confirm booking" calls `handleCreateBooking` → `createBooking` → core
gRPC `CreateBooking`. The button stays on "Booking…" and the request never
resolves. Root cause: the production path in
`apps/core/internal/server/booking_grpc.go` calls `ExecuteWorkflow` then
`run.Get(ctx, &result)`, which waits for the saga to finish. The saga
(`apps/core/internal/booking/workflow.go`) arms Timer-A (15 min) after
`ReserveSlot` and only returns when the timer fires or a payment signal moves
the booking. Related: `apps/core/internal/booking/saga.go:57`
(`TimerAPendingExpiry = 15 * time.Minute`), TKT-188b, TKT-188e.

## Scope

- In scope:
  - `apps/core/internal/server/booking_grpc.go` `CreateBooking` production path.
- Out of scope / non-goals:
  - The saga's timer semantics (unchanged).
  - Frontend changes (button label/state).
  - Gateway routing.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Log in, search providers, open a provider.
2. Select a time slot.
3. Click "Confirm booking".

**Expected:** RPC returns the booking id with PENDING status; button resets.
**Actual:** Button stays on "Booking…" and the request never resolves.
**Reproduces on:** current HEAD (worker task queue matches; see server.go:1432).

**The fix** — return immediately after `ExecuteWorkflow` succeeds with
`FinalStatus = PENDING`, letting the saga continue in the background
(`apps/core/internal/server/booking_grpc.go`, CreateBooking production path).

## Implementation details

- Replace `run.Get(ctx, &result)` with construction of a `CreationResult`
  whose `BookingID = creationArgs.BookingID` and `FinalStatus = booking.StatusPending`.
- Keep `ExecuteWorkflow` error handling.
- Trade-off: slot-unavailable/validation errors from the saga will not surface
  on this RPC; track as follow-up if needed.

## Plan

1. Patch `CreateBooking` production path.
2. Run `gofmt`, `go build ./internal/server/`, `go vet ./internal/server/`.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped
   suite with coverage, run static analysis, and have the team lead perform the
   code review — seven criteria, `A` floor, grade + per-criterion findings
   recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict + commit
   SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
|------|----------|-----------|---------------------------------|
| 2026-11-01 | Filed as draft after investigation; no code change yet. | User requested investigation-first; ticket gates any fix. | Immediate code patch rejected — violates ticket-first workflow. |

## Acceptance criteria

- [ ] AC1: `CreateBooking` RPC returns within 2s for a fresh PENDING booking.
  Pass bar: `go test ./internal/server/ -run TestCreateBooking -count=1` exits 0.
- [ ] AC2: Returned response carries `BookingID == creationArgs.BookingID` and
  status PENDING. Pass bar: unit test assertion.
- [ ] AC3: `go vet ./internal/server/` exits 0.
- [ ] AC4: `go build ./internal/server/` exits 0.

## Verification

```
go build ./internal/server/  → exit 0
go vet ./internal/server/     → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
|------|-------|---------------|---------------|
| (pending) | (pending) | (pending) | (pending) |

## Risks / open questions

- Slot-unavailable errors no longer surface synchronously on the create RPC.
- Saga continues in background; client must rely on subsequent status reads.

## Files touched (TKT-304)

- `docs/tickets/TKT-304-booking-create-rpc-hang.md` — created (this ticket).
