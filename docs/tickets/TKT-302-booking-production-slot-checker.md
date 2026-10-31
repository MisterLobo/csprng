<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Production schedule-aware slot checker — build the booker tri-state adapter and wire it into the saga service

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, booking, availability
- **Status:** draft
- **Responsible agent:** supervisor (dispatch pointer; implementer named below)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-01); implementer (pending); testing (pending); QA (pending); closer (pending)
- **Created:** 2026-11-01
- **Linked sessions:** `docs/sessions/2026-11-01.md`

## Goal

Every booking-create run stops failing with `Error: 13 INTERNAL: workflow execution: ... activity error (type: BookingValidateSlot, ...): booking: schedule-aware slot checker is not configured`: a production `booking.SlotChecker` implementation exists in the tree, is wired into the saga service at the Temporal worker assembly, and answers the ADR-039 D20a tri-state (available / off-schedule / occupied) from the provider's published schedule.

## Background / context

ADR-039 **D20b** requires: "The wiring layer **must** inject the schedule-aware implementation, and the default must be **removed or made to fail closed**" (the default was removed — `saga.go:822-831`). TKT-188e (done) landed the tri-state port and the Temporal worker wiring, but the only `SlotChecker` implementations injected anywhere are e2e test doubles (`SlotCheckerFunc`s); **no production implementation exists in the tree**, and the production wiring at `apps/core/internal/server/server.go:1408` constructs `booking.NewSagaService(bookingStore)` bare. `ValidateSlot` (`saga.go:910-948`) therefore returns `ErrSlotCheckerUnconfigured` for **every** create, and the workflow fails at the `BookingValidateSlot` activity — which is the runtime error the user reported on 2026-11-01.

What already exists and is reusable as-is:

- `booking.SlotChecker` port + `SlotCheckerFunc` + `WithSlotChecker` (`saga.go:646-667, 734-736`), tri-state `SlotOutcome` (`saga.go:633-644`).
- The off-schedule sentinel and wire folding are already landed: `ErrSlotOffSchedule` → 422 `VALIDATION_FAILED`; occupancy/TOCTOU → 409 (ADR-039 D26c/D29, `workflow.go` `activityError` has stable non-retryable types `slot-off-schedule`, `slot-unavailable`, `target-provider-unavailable`).
- The schedule authority: `internal/availability` `Store.LoadSchedule(ctx, providerID, start, end)` returns one REPEATABLE-READ snapshot carrying `Provider`, `Blocks`, `Overrides`, and `Bookings` markers (`ports.go:127-150`, `bun_store.go:236-357`) — so BOTH the schedule question and the occupancy question answer from ONE call. The active/inactive row classification already exists in `slots.go:237-244` (`bookingInactive`).
- The booking package already imports `internal/availability` (the D25 identity port, `identity_port.go:8`) — so the adapter can live in booking without an import cycle; the reverse would cycle.
- Production wiring precedent for the store: `availability.NewBunStore(db, deps.AvailabilityScopeResolver)` (`availability_wiring.go:50-59`), built from the already-open `bunDBHandle` in the worker block, with `deps.AvailabilityStore` as the injected-fake precedence.

Related: TKT-188e (worker wiring, done), TKT-051a ( booking APIs, done — used test doubles on this seam), TKT-298/299/300/301 (the fix chain that got the saga running end to end; this is the next blocked step).

## Scope

- In scope:
  - New production checker adapter in `internal/booking` (consumes `availability.Store`) implementing the existing `booking.SlotChecker` port, with unit tests.
  - Wiring at the saga service construction in `internal/server/server.go` (worker block) via `booking.WithSlotChecker`, mirroring the availability store precedence (`deps.AvailabilityStore` → `availability.NewBunStore(...)`), with a server-lane wiring test.
  - End-to-end go-live proof that a create run passes `BookingValidateSlot`.
- Out of scope / non-goals:
  - No change to `internal/availability` (its `Store` interface, `GenerateSlots`, or rate-limiter paths) — consumed as-is; the availability lane owns that package.
  - No change to the `booking.SlotChecker` port shape, `SlotOutcome`, or the sentinel/error mapping — landed by TKT-188e and graded; this ticket only builds the missing implementation against the frozen port.
  - No change to `SagaStore` or `ReserveSlot` — the atomic reservation stays the authority; the checker is advisory (D20c).
  - No proto / gateway / schema / migration changes.
- Boundary rule (consumed interfaces):
  - **`availability.Store`** — owned by the availability lane; this ticket only *consumes* `LoadSchedule` + its error sentinels (`ErrProviderNotFound`, `ErrScheduleTooLarge`, `ErrStoreUnavailable`) and never modifies them.
  - **`booking.SlotChecker`** — the port per se is frozen (TKT-188e); the *production implementation* of a value satisfying it is this ticket's work, entirely.

## Reproduction

**Steps to reproduce**

1. Boot the server (worker block builds the saga service at `server.go:1385-1408`).
2. Create a booking through the live page (`POST /api/v1/booking` → gateway → core gRPC → `BookingCreationWorkflow`).
3. The `BookingValidateSlot` activity calls `SagaService.ValidateSlot` (`saga.go:910`).

**Expected:** the schedule-aware check returns a tri-state outcome and the workflow proceeds to `ReserveSlot`.
**Actual:** the activity returns `booking: schedule-aware slot checker is not configured` (`ErrSlotCheckerUnconfigured`, `saga.go:127`, returned at `saga.go:919`), the workflow fails, no booking row is written.
**Reproduces on:** current tree (all landed commits through TKT-301's close); user runtime 2026-11-01.

**The fix** — planned: `slot_checker.go` (new) + one `WithSlotChecker` line at the saga construction; recorded with `file:line` at implementation time.

## Implementation details

- **Type + constructor.** New file `apps/core/internal/booking/slot_checker.go`:
  - `type BunSlotChecker struct { store availability.Store }`
  - `func NewBunSlotChecker(store availability.Store) *BunSlotChecker` — nil store is a construction failure (panic or error per house style result: constructor returns the value; a nil store makes `CheckSlot` fail closed with an error, never "available").
  - `var _ SlotChecker = (*BunSlotChecker)(nil)` compile-time pin.
- **CheckSlot semantics (the contract this ticket commits to):**
  1. `sched, err := c.store.LoadSchedule(ctx, ref.ProviderID, ref.Start, ref.End)` — one snapshot answers everything.
  2. Error mapping: `errors.Is(err, availability.ErrProviderNotFound)` → return `ErrTargetProviderUnavailable` (the booking sentinel already folded non-retryable as `target-provider-unavailable` in `workflow.go` `activityError`); any other store error is returned **as-is** (a store failure is never an outcome — D29c).
  3. **Off-schedule = positive determination** that the requested window is not fully covered by the provider's published bookable intervals:
     - Published intervals = for every calendar date the window touches (iterated in the provider's timezone, `startDay`→`endDay`, the same scheme as `GenerateSlots`): each **active** `Block` whose `DayOfWeek` matches that date's weekday (model: Monday=0) contributes its local window `[StartLocal, EndLocal)` in the block's timezone (falling back to the provider timezone); each **non-blocking** `Override` covering that date contributes a full-day window `[00:00, next-day 00:00)` in the override timezone when `StartLocal`/`EndLocal` are nil, else its explicit window.
     - Blocking: every instant of the window covered by a **blocking** `Override` is removed from the coverage.
     - Covered = every instant of `[ref.Start, ref.End)` lies in the union; half-open containment — a window ending exactly at a published end is on-schedule.
     - No published intervals at all → `SlotOutcomeOffSchedule` (positive determination: nothing was published).
  4. **Occupied** is judged only when on-schedule (schedule authority first): any `sched.Bookings` marker whose status is active — i.e. NOT one of the `bookingInactive` classes (`cancelled`, `canceled`, `expired`, `released`, `rejected`, `no-show`, `no_show`, case/trims-insensitive) — and which strictly overlaps the window (`marker.Start < ref.End && ref.Start < marker.End`) → `SlotOutcomeOccupied`. This is the exact classification `GenerateSlots` applies (`slots.go:237-244`), so row-status semantics have ONE truth.
  5. Otherwise `SlotOutcomeAvailable`.
- **Wiring** (`internal/server/server.go`, worker block): checker store precedence mirrors `buildAvailabilityServiceForEnv` — `store := deps.AvailabilityStore; if store == nil && bunDBHandle != nil { store = availability.NewBunStore(bunDBHandle, deps.AvailabilityScopeResolver) }`; then `bookingSvc := booking.NewSagaService(bookingStore, booking.WithSlotChecker(booking.NewBunSlotChecker(store)))`. No new `Deps` field.
- **Interface boundaries:** consumes `availability.Store` unchanged (availability lane's half); consumes the frozen `booking.SlotChecker`/`SlotOutcome` port (TKT-188e's half); this ticket's half is the adapter + the wiring only.

## Prerequisites

- Unit/wiring tests run with no external infra. The optional live-venue AC (AC4) uses the sanctioned scratch Postgres from `docs/house-rules.md` → "Test database venues": `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (port **15432**; Tilt resource `pgtest`; disposable `emptyDir`). Venue is probed before use, never assumed; if unreachable, record the missing path in the ticket and stop that AC — never improvise access.

## Plan

1. Promotion review loop FIRST (draft pre-flight, `rule:draft-ticket-preflight`): two read-only review lanes execute every AC pass bar; fix → re-review until ACCEPT (max 10 passes).
2. Implementer: `slot_checker.go` + booking-package unit tests.
3. Implementer: wiring at `server.go` + server-lane wiring test.
4. Live-venue probe (AC4) against the scratch venue if reachable.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-01 | One feature ticket, no children: adapter + wiring + tests is one backend lane, one close bar | A second lane would only split the commit, not the work; template subticket rule serves multi-lane features | Splitting adapter/wiring into two children rejected — both land in one commit, so separate close bars would double the QA orbit for zero isolation |
| 2026-11-01 | Adapter lives in `internal/booking`, consuming `availability.Store` | `booking` already imports `availability` (D25 identity port precedent, `identity_port.go`); the checker port is a booking-owned contract so its production impl belongs beside it | Implementation in `internal/availability` rejected — it would need to import `booking` for the port → import cycle; inline adapter in `internal/server` rejected — ~150 lines of schedule judgment deserves domain tests in the domain package |
| 2026-11-01 | Off-schedule judged against published **block/override windows** (window-coverage), not by reusing `GenerateSlots`' slot grid | `CreationArgs.Validate` (`saga.go:189-218`) imposes NO slot-grid alignment — any window ≤ `MaxSlotDuration` is legal; the grid additionally encodes buffer presentation semantics that would shift boundaries and misclassify legal windows as off-schedule. D20c's phrase "the provider's published bookable schedule" is the blocks/overrides publication | `GenerateSlots`-grid coverage rejected (misalignment + buffer drift); boolean result rejected (D20a makes the port tri-state) |
| 2026-11-01 | Unknown provider → `booking.ErrTargetProviderUnavailable`, not a raw store error or an OffSchedule answer | The sentinel exists and `workflow.go` already folds it as a NON-retryable `target-provider-unavailable`; a raw `availability.ErrProviderNotFound` would arrive unmapped → retryable → burn the attempt budget on a create that can never succeed; answering OffSchedule would recast an unknown target as schedule semantics and mask wiring bugs | Raw passthrough rejected (infinite retry); `SlotOutcomeOffSchedule` rejected (masks the true cause; 422 would still look "correct" while hiding a bad wiring) |
| 2026-11-01 | Occupancy classification reuses `slots.go:237-244` `bookingInactive` classes verbatim; PENDING occupies | One truth for stored row-status semantics — the saga and the slots read must never disagree about which rows hold a slot; a PENDING reservation row IS a hold, and ValidateSlot's occupied branch re-finding the conflict row proves the saga agrees it occupies | A booking-package-local duplicate of the status list rejected — two truths drift; treating PENDING as non-occupying rejected — it would let two creates both pass the advisory check onto the same held window (the atomic reservation still protects correctness, but the advisory oracle would mislead) |
| 2026-11-01 | Off-schedule takes precedence over occupied (an off-grid window answers OffSchedule even if a stale marker overlaps) | D20c pins: 422 ONLY on a positive off-schedule determination, everything else 409. Occupancy-first would answer a stale overlapping row on a now-unpublished window as 409 — keeping an occupancy oracle open for windows the provider no longer publishes, which is precisely the leak D5 bounds | Occupied-first rejected (re-opens the oracle); erroring on ambiguity rejected (there is no ambiguity: the schedule read is authoritative) |
| 2026-11-01 | Wiring store precedence mirrors `buildAvailabilityServiceForEnv`: `deps.AvailabilityStore` (injected fake) over `availability.NewBunStore(handle, deps.AvailabilityScopeResolver)` | Same precedence as the live availability read path, so the saga and the slots endpoint read the same view; the injection seam keeps the server-lane wiring test venueless | A new `Deps.SlotCheckerStore` field rejected — a second resolver seam for the same database invites drift; hardcoding the Bun store rejected — server tests would all need a venue |

## Acceptance criteria

<!-- AC STANDARD: one checkable outcome per AC; each carries its own pass bar. -->

- [ ] AC1 — Checker unit suite green: `cd apps/core && go test ./internal/booking/ -run 'TestBunSlotChecker' -count=1` → exit 0, covering: on-schedule window (active weekday block), off-schedule (no block / wrong weekday / blocking override), boundary window ending exactly at a published end (on-schedule), occupied (active `PENDING` marker overlapping), inactive-status markers (`cancelled`, `expired`) → available, unknown provider → `ErrTargetProviderUnavailable`, store error passthrough (non-nil, non-outcome), multi-day window.
- [ ] AC2 — Wiring test green: the wired production saga service answers the tri-state instead of `ErrSlotCheckerUnconfigured`: `cd apps/core && go test ./internal/server/ -run 'TestSagaServiceWiredSlotChecker' -count=1 -v` → exit 0 with the test using an injected `deps.AvailabilityStore` fake and `booking.NewMemoryStore` (no venue needed).
- [ ] AC3 — Full gates: `cd apps/core && go test ./... -coverprofile=coverage.out` exit 0 and `go vet ./...` exit 0; `internal/` coverage reviewed for the touched packages, 60% floor respected for `internal/`.
- [ ] AC4 — Live-venue proof (gated, skip cleanly when the venue is absent): with `CSPRNG_RLS_TEST_DATABASE_URL` pointing at the scratch venue (house-rules table), an integration probe of `BunSlotChecker` over the real Bun store answers tri-state from real rows (provider + one block row + one PENDING booking row), exit 0; if the venue is unreachable the ticket records the missing path and this AC is waived with a row in `## AC waivers`.
- [ ] AC5 — The original runtime error is gone: a booking create executes past `BookingValidateSlot` (probe via a workflow-level run or the e2e lane as feasible); the ticket records the executed probe and its output. If no end-to-end harness is reachable in this lane, record what blocks it and waive with an inline `DEFERRED` token + waiver row naming the follow-up.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Files touched (TKT-302)

| File | Change | Commit |
| ---- | ------ | ------ |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- `LoadSchedule` bounds (`maxScheduleRows`/`maxScheduleScan`) — a deliberately huge schedule window could exceed the scan bound; that surfaces as a store error (503-class), never a false "available" — fail-closed, acceptable.
- The consumer slots endpoint and this checker must never disagree in future schedule-semantics changes; the shared `bookingInactive` classification is the pinned seam, but weekday/window rules live in two places (`GenerateSlots` grid iteration vs this coverage judgment) — flagged for the availability lane's awareness, not a blocker (window-coverage and grid differ by design; see Decision log).
- If `deps.AvailabilityScopeResolver` is nil in some environment, `NewBunStore` constructions fail closed (store errors) — same behaviour as the availability read path today.
