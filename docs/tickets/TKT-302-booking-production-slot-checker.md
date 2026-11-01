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
- The off-schedule sentinel and its Temporal fold are landed: `ErrSlotOffSchedule` folded non-retryable as `slot-off-schedule` (`workflow.go` `activityError`), stable type rows landed for `slot-unavailable`/`slot-off-schedule`/`target-provider-unavailable`. **The gRPC transport leg is NOT landed:** `mapWorkflowErrorToGRPC` (`booking_grpc.go:324-333`) maps ONLY `ErrorTypeSlotUnavailable` (→ `InvalidArgument`); `slot-off-schedule` and `target-provider-unavailable` fall through to `codes.Internal` — which is exactly how the user's reported error surfaced. TKT-303 (cut with this ticket) owns closing that fold; until it lands, an off-schedule or unknown-provider create answers the Internal class. This ticket's bars (AC1/AC2/AC3) are scoped so they cannot mask that gap, and AC5's end-to-end probe records the transported class observed.
- The schedule authority: `internal/availability` `Store.LoadSchedule(ctx, providerID, start, end)` returns one REPEATABLE-READ snapshot carrying `Provider`, `Blocks`, `Overrides`, and `Bookings` markers (`ports.go:127-150`, `bun_store.go:236-357`) — so BOTH the schedule question and the occupancy question answer from ONE call. The active/inactive row classification already exists in `slots.go:237-244` (`bookingInactive`, unexported). **LoadSchedule's override filter formats the passed instants' UTC wall dates (`bun_store.go:325-330`), so the checker must WIDEN the load bounds (±1 day) to not lose provider-behind-UTC overrides — see `## Implementation details`.**
- **ADR-039 D20 pins the implementation's home:** "The implementation lives in the **wiring layer** (`apps/core/internal/server`), which is the only layer permitted to import both domains" — `internal/booking` must NOT import `internal/availability` (D2's one-way rule; `identity_port.go:7-8` states the same for the D25 port). So the adapter is an `internal/server` type, and this ticket's promotion round 1 was wrong to site it in `internal/booking` (superseded in the Decision log).
- Production wiring precedent for the store: `availability.NewBunStore(db, deps.AvailabilityScopeResolver)` (`availability_wiring.go:50-59`), built from the already-open `bunDBHandle` in the worker block, with `deps.AvailabilityStore` as the injected-fake precedence.

Related: TKT-188e (worker wiring, done), TKT-051a ( booking APIs, done — used test doubles on this seam), TKT-298/299/300/301 (the fix chain that got the saga running end to end; this is the next blocked step).

## Scope

- In scope:
  - New production checker in `internal/server` (ADR-039 D20's pinned wiring-layer home; it imports both domains) implementing the existing `booking.SlotChecker` port, with unit tests.
  - ONE minimal cross-package addition to `internal/availability`: an exported one-line classifier `func BookingMarkerInactive(status string) bool` that delegates to the unexported `bookingInactive` (`slots.go:237`), so the wiring layer reads the SAME status list instead of a drifting copy — plus a paired availability test asserting the delegation. No behavior change, no interface change.
  - Extracting the saga-service construction from the worker block into a small builder function in `internal/server` (precedent: `buildAvailabilityServiceForEnv`) so the wiring test (AC2) exercises the real construction path.
  - Wiring at the saga service construction in `internal/server/server.go` (worker block) via `booking.WithSlotChecker`, mirroring the availability store precedence (`deps.AvailabilityStore` → `availability.NewBunStore(...)`).
  - End-to-end go-live proof that a create run passes `BookingValidateSlot`.
- Out of scope / non-goals:
  - No change to `internal/availability`'s `Store` interface, `GenerateSlots`, `bookingInactive` semantics, or rate-limiter paths — the one exported classifier above is the ONLY permitted touch, and it must not change behavior.
  - No change to the `booking.SlotChecker` port shape, `SlotOutcome`, or the sentinel/error mapping — landed by TKT-188e and graded; this ticket only builds the missing implementation against the frozen port. The gRPC transport fold for `slot-off-schedule`/`target-provider-unavailable` is NOT this ticket's work — it is owned by **TKT-303** (out of honesty, not because it exists: `mapWorkflowErrorToGRPC` currently maps only `slot-unavailable`); this ticket's Scope/ACs make that gap explicit so it cannot pass silently.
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

**The fix** — planned: `booking_slot_checker.go` in `apps/core/internal/server` (new) + the saga-construction wiring; recorded with `file:line` at implementation time. ADR-039 D20 pins the checker to the wiring layer, so there is deliberately NO change under `internal/booking`.

## Implementation details

- **Type + home.** New file `apps/core/internal/server/booking_slot_checker.go` (wiring layer, ADR-039 D20 — the only layer permitted to import both `booking` and `availability`):
  - `type BunSlotChecker struct { store availability.Store }`
  - `func NewBunSlotChecker(store availability.Store) *BunSlotChecker` — the constructor ACCEPTS a nil store and the zero-value check is legal (value receiver); a nilFIELD store makes `CheckSlot` fail closed with an error, never "available"; no panic, no second error path.
  - `var _ booking.SlotChecker = (*BunSlotChecker)(nil)` compile-time pin.
- **Status classifier — ONE truth.** `internal/availability` gains exactly one exported function (same file or a sibling in that package): `func BookingMarkerInactive(status string) bool { return bookingInactive(status) }` — the wiring layer classifies occupancy as `!availability.BookingMarkerInactive(status)`, never a copied list. Paired test in `internal/availability` asserts the delegation.
- **CheckSlot semantics (the contract this ticket commits to):**
  1. **WIDENED load bounds.** `sched, err := c.store.LoadSchedule(ctx, ref.ProviderID, ref.Start.UTC().AddDate(0,0,-1), ref.End.UTC().AddDate(0,0,1))` — one snapshot answers everything. The `.UTC()` normalization makes the widening hold even if an out-of-contract client offset survived RFC3339 parsing (`booking_grpc.go:110-121` keeps a non-UTC offset from the client; in-contract UTC inputs are unaffected). The widening exists because `LoadSchedule`'s override filter formats the passed instants' **UTC** wall calendar dates (`bun_store.go:325-330`), so a provider whose timezone is behind UTC needs override rows whose date range starts on the provider-local day before the window's UTC day; ±1 day is provably sufficient for every offset `time.LoadLocation` can produce (IANA database bounds are ±14h < 24h). The widening is harmless elsewhere (the checker filters markers/coverage against the REAL window itself, never the load bounds).
  2. Error mapping: `errors.Is(err, availability.ErrProviderNotFound)` → return `ErrTargetProviderUnavailable` (the booking sentinel already folded non-retryable as `target-provider-unavailable` in `workflow.go` `activityError`); a timezone parse failure inside the checker (`loadLocation` on `sched.Provider.Timezone`) is returned **as an error** (never an outcome); any other store error is returned **as-is** (a store failure is never an outcome — D29c).
  3. **Off-schedule = POSITIVE determination** that the requested window is not fully covered by the provider's published bookable intervals:
     - Provider location: `loadLocation(sched.Provider.Timezone)` (empty timezone → UTC, matching `GenerateSlots` `slots.go:19-21`).
     - **Day enumeration (F1 fix): the provider-LOCAL calendar dates the window touches, computed from the window's own instants converted into the provider location (`ref.Start.In(providerLoc)` and `ref.End.In(providerLoc)`), inclusive at BOTH ends, over ALL touched dates — the set size is NOT bounded by any tree constant. This is deliberately NOT `calendarDateUTC` on the raw instants (that would enumerate UTC dates) and NOT `GenerateSlots`' end-exclusive loop (that returns zero dates for a same-day window — `slots.go:34-38, 53` — which would classify every intra-day create off-schedule). Do NOT shortcut the enumeration to endpoint dates: `MaxSlotDuration` has NO cap in the tree (`CreationArgs.Validate`, `saga.go:211-216`, requires only > 0) and the transport sets it to the requested span itself (`booking_grpc.go:128`), so a week-long window is a legal `Validate` pass and must enumerate every provider-local date it touches. Zero published intervals after enumeration ⇒ `SlotOutcomeOffSchedule` (positive determination: nothing was published).**
     - Published intervals, per enumerated provider-local date `d`: each **active** `Block` whose `DayOfWeek` matches `d`'s weekday (model: Monday=0) contributes its local window `[StartLocal, EndLocal)` in the block's timezone (falling back to the provider timezone); each **non-blocking** `Override` whose `[StartDate, EndDate]` range covers `d` contributes ITS window in the Override's own timezone — either `StartLocal` or `EndLocal` nil ⇒ FULL-DAY `[00:00, next-day 00:00)` (matching `localWindowWithOptional`, `slots.go:192-197`), both present ⇒ explicit `[StartLocal, EndLocal)`.
     - Blocking: every instant of the window covered by a **blocking** `Override` is removed from the coverage.
     - Covered = every instant of `[ref.Start, ref.End)` lies in the union; half-open containment — a window ending exactly at a published end is on-schedule (`slots.go:162` honors the same `Equal(end)` boundary).
  4. **Occupied** is judged only when on-schedule (schedule authority first): any `sched.Bookings` marker whose status is active — i.e. NOT one of the `bookingInactive` classes (`cancelled`, `canceled`, `expired`, `released`, `rejected`, `no-show`, `no_show`, case/trims-insensitive) read through the exported classifier `availability.BookingMarkerInactive` — and which strictly overlaps the REAL window (`marker.Start < ref.End && ref.Start < marker.End`) → `SlotOutcomeOccupied`. This is the exact classification `GenerateSlots` applies (`slots.go:237-244`), so row-status semantics have ONE truth.
  5. Otherwise `SlotOutcomeAvailable`.
- **Builder extraction (AC2's named seam).** The saga-service construction currently inline in the worker block (`server.go:1408`) is extracted into `func buildBookingSagaService(bookingStore booking.SagaStore, checker availability.Store) *booking.SagaService` in `internal/server` (naming/precedent: `buildAvailabilityServiceForEnv`); the worker block calls the builder with the wired checker and the wiring test calls the builder with an injected availability-store fake — the test exercises the REAL construction path, not a parallel one.
- **Wiring** (`internal/server/server.go`, worker block): `buildBookingSagaService` resolves the checker store per the `buildAvailabilityServiceForEnv` precedence — `store := deps.AvailabilityStore; if store == nil && bunDBHandle != nil { store = availability.NewBunStore(bunDBHandle, deps.AvailabilityScopeResolver) }`; the builder returns a saga service wired with `booking.WithSlotChecker(booking.NewBunSlotChecker(store))`. No new `Deps` field.
- **Interface boundaries:** consumes `availability.Store` unchanged (availability lane's half); consumes the frozen `booking.SlotChecker`/`SlotOutcome` port (TKT-188e's half); this ticket's half is the checker + the one-line classifier export + the wiring only.

## Prerequisites

- Unit/wiring tests run with no external infra. The optional live-venue AC (AC4) uses the sanctioned scratch Postgres from `docs/house-rules.md` → "Test database venues": `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (port **15432**; Tilt resource `pgtest`; disposable `emptyDir`). Venue is probed before use, never assumed; if unreachable, record the missing path in the ticket and stop that AC — never improvise access.

## Plan

1. Promotion review loop FIRST (draft pre-flight, `rule:draft-ticket-preflight`): two read-only review lanes execute every AC pass bar; fix → re-review until ACCEPT (max 10 passes). ROUND 1 2026-11-01: lane A (backend-lead) REQUESTED-CHANGES grade C− (defects: inverted D2/D20 citation, classification mechanism forbidden, unnamed AC2 seam — all fixed above; lane B aborted, re-run in round 2).
2. Implementer: `BookingMarkerInactive` export in `internal/availability` + paired test.
3. Implementer: `booking_slot_checker.go` + unit tests in `internal/server`.
4. Implementer: `buildBookingSagaService` extraction + wiring + AC2 test.
5. Live-venue probe (AC4) against the scratch venue if reachable.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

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
| 2026-11-01 | SUPERSEDES the 2026-11-01 row siting the adapter in `internal/booking` (row 2) — the checker is a `internal/server` type per ADR-039 **D20** | Promotion round 1 (lane A) proved row 2's factual premise inverted: `identity_port.go:7-8` and ADR-039 D2/D20 (`ADR-039-...transport.md:64`, `:342`) pin that `internal/booking` NEVER imports `internal/availability`, and that the schedule-aware implementation "lives in the wiring layer (`apps/core/internal/server`), which is the only layer permitted to import both domains". The "reverse would cycle" reasoning is withdrawn — no cycle exists; the direction booking→availability is simply FORBIDDEN by D2 | Row 2's original siting rejected; an ADR supersession route rejected — D20 literally names this implementation's home, so no conflict needs resolving, only compliance |
| 2026-11-01 | SUPERSEDES the 2026-11-01 row rejecting a booking-side duplicate of the status list (row 5, mechanism part) — occupancy classification reads an EXPORTED one-line classifier `availability.BookingMarkerInactive` delegating to unexported `bookingInactive` | Lane A also proved row 5 forbade every available mechanism: `bookingInactive` is unexported (`slots.go:237`) and, with the checker in `internal/server`, no package can reach it — yet the ticket's own Scope forbade touching `internal/availability`. Amending the scope by ONE line (a delegating wrapper + paired test) keeps the single-truth property the row wanted, with the smallest possible cross-lane surface and zero behavior change | A verbatim copy with a drift test rejected — two truths remain, only pinned; exporting all of `slots.go` rejected — scope explosion for no need |
| 2026-11-01 | AC2's test seam is NAMED: extract a `buildBookingSagaService` builder in `internal/server`; the wiring test calls the builder with injected fakes | Lane A flagged that the construction is inline in the worker block, leaving the implementer to invent a refactor-vs-mock posture; the extraction (precedent `buildAvailabilityServiceForEnv`) is the smallest seam that tests the REAL wiring path | A test that re-constructs the saga separately rejected — it would prove nothing about the production wiring; testing through full `RunWithDeps` rejected — needs a full server boot for a production-assembly fact |
| 2026-11-01 | ROUND-2 FIX (lane B F1): day enumeration = the provider-LOCAL dates of the window's own instants (`ref.Start/End.In(providerLoc)`), inclusive at both ends — NOT `calendarDateUTC` on raw instants, NOT `GenerateSlots`' end-exclusive loop | Lane B proved the round-1 wording self-contradictory: `calendarDateUTC` (`validation.go:371-373`) takes the wall fields of PASSED instants, `SlotStart/SlotEnd` are UTC (`saga.go:169-171`), and `GenerateSlots`' loop (`slots.go:34-38, 53`) is end-exclusive with a same-day zero guard — copied verbatim, EVERY intra-day create would enumerate zero dates and answer off-schedule (the exact failure class the ticket exists to stop) | Copying "the same scheme as GenerateSlots" rejected (zero-date intra-day collapse); UTC-date enumeration rejected (wrong weekday resolution for non-UTC providers) |
| 2026-11-01 | ROUND-2 FIX (lane B F2): the checker calls `LoadSchedule` with bounds widened ±1 day (`ref.Start.AddDate(0,0,-1)`, `ref.End.AddDate(0,0,1)`) and applies its own overlap/coverage logic against the REAL window only | Lane B proved `LoadSchedule`'s override filter formats the passed instants' UTC wall dates (`bun_store.go:325-330`), so a provider behind UTC loses the previous-local-day override rows on boundary-straddling windows → false 422 for legitimately published windows; ±1 day is provably sufficient for every timezone offset, and a widened marker superset is harmless because the checker re-filters overlap against the real window | Passing provider-tz midnights as the load window rejected (more coupling to the store's date-math for no extra precision); narrowing the store filter rejected — out of scope for this ticket's availability boundary |
| 2026-11-01 | ROUND-2 FIX (lane B F3): the transport claim is CORRECTED, not extended — background now states `mapWorkflowErrorToGRPC` (`booking_grpc.go:324-333`) maps ONLY `slot-unavailable`, so off-schedule/unknown-provider creates answer the Internal class until the fold lands; the fold is owned by NEW follow-up **TKT-303** | Option (i) (adding gRPC mapping rows here) rejected: it drags the gateway's 409-vs-422 HTTP mapping question (D26c's full answer-class table) into a D20b wiring ticket and re-opens the sentinel-error-mapping scope this ticket froze for review stability. Option (ii) keeps the narrow lane while making the gap impossible to miss: background states it, Scope names the owner, AC5 records the transported class observed | Silent out-of-scope rejected — lane B's objection was precisely that the deferral HID the work behind a false "already landed" claim; the fix is truth + named ownership, not scope expansion |
| 2026-11-01 | ROUND-3 FIX (lane A BF1 / lane B N1): the "at most two provider-local dates" premise is withdrawn — day enumeration covers ALL provider-local dates the window touches, unbounded, because `MaxSlotDuration` has NO cap in the tree (`saga.go:211-216` requires only > 0) and the transport sets the bound to the requested span itself (`booking_grpc.go:128`) | Lane A graded it blocking: an implementer honoring the false sentence would bound the loop to endpoint dates and misclassify long-but-legal windows — contradicting the ticket's own AC1 multi-day case. A window-length policy cap is a product/ADR question and is noted in Risks, not decided in this ticket | A 2-date loop shortcut rejected (misclassifies legal multi-day creates); an invented policy cap rejected (deciding product policy in a wiring ticket is scope manufacturing) |
| 2026-11-01 | ROUND-3 HARDENING (lane B N2): load-bounds widening computed from `ref.Start.UTC()`/`ref.End.UTC()` | Production parses `SlotStartUtc` with `time.Parse(time.RFC3339, ...)` (`booking_grpc.go:110-121`), which KEEPS a client-supplied non-UTC offset; widening from the instants in their carried offsets could miss by >1 day for out-of-contract inputs. Normalizing to UTC first pins the provable ±1-day sufficiency (IANA offsets ≤ ±14h) for any input shape, in or out of contract; the failure direction without it is a false 422 (fail-closed but wrong) | Risks-line-only rejected — the one-line `.UTC()` normalization is cheaper than a documented residual and removes the failure mode entirely |

## Acceptance criteria

<!-- AC STANDARD: one checkable outcome per AC; each carries its own pass bar. -->

- [ ] AC0 — Classifier export green: `cd apps/core && go test ./internal/availability/ -run 'TestBookingMarkerInactive' -count=1` → exit 0; `internal/availability` gains `BookingMarkerInactive` delegating to `bookingInactive`, and no other availability change.
- [ ] AC1 — Checker unit suite green: `cd apps/core && go test ./internal/server/ -run 'TestScheduleAwareSlotChecker' -count=1` → exit 0, covering: on-schedule window (active weekday block), off-schedule (no block / wrong weekday / blocking override), boundary window ending exactly at a published end (on-schedule), occupied (active `PENDING` marker overlapping), inactive-status markers (`cancelled`, `expired`) → available, unknown provider → `ErrTargetProviderUnavailable`, store error passthrough (non-nil, non-outcome), nil-store fail-closed, multi-day window, **week-long window enumerates ALL its provider-local dates (BF1 guard — endpoints-only shortcut fails this)**, **same-day intra-day window (MAX AND MIN dates — F1 regression guard: must NOT answer off-schedule)**, **provider timezone behind UTC with the window straddling the UTC/provider date boundary and covered by a previous-local-date override (F2 regression guard)**, **provider tz ≠ block tz on a window spanning local midnight**.
- [ ] AC2 — Wiring test green: the builder-constructed production saga service answers the tri-state instead of `ErrSlotCheckerUnconfigured`: `cd apps/core && go test ./internal/server/ -run 'TestBuildBookingSagaService' -count=1 -v` → exit 0 with the test calling `buildBookingSagaService` using an injected `availability.Store` fake and `booking.NewMemoryStore` (no venue needed).
- [ ] AC3 — Full gates: `cd apps/core && go test ./... -coverprofile=coverage.out` exit 0 **with `CSPRNG_RLS_TEST_DATABASE_URL` set to the scratch venue** (two pre-existing server-lane tests hard-FAIL without it — see Prerequisites), plus `go vet ./...` exit 0; `internal/` coverage reviewed for the touched packages, 60% floor respected for `internal/`. If the venue is UNREACHABLE, this AC takes the AC4-style waiver: the bar becomes the scoped suites of AC0–AC2 plus `go test ./internal/booking/ -count=1` and a waiver row naming the venue absence (pre-existing venue-gated tests are not this ticket's work and are never attributed to it).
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

- `LoadSchedule` bounds (`maxScheduleRows`/`maxScheduleScan`) — a deliberately huge schedule window could exceed the scan bound; that surfaces as a store error (503-class), never a false "available" — fail-closed, acceptable. Related: `MaxSlotDuration` is uncapped in the tree (see Decision log round-3 row), so an extreme far-window create is bounded only by these scan bounds; a policy-level window cap is a product/ADR question OUTSIDE this ticket's scope, flagged for the booking lane.
- The consumer slots endpoint and this checker must never disagree in future schedule-semantics changes; the shared `bookingInactive` classification is the pinned seam, but weekday/window rules live in two places (`GenerateSlots` grid iteration vs this coverage judgment) — flagged for the availability lane's awareness, not a blocker (window-coverage and grid differ by design; see Decision log).
- If `deps.AvailabilityScopeResolver` is nil in some environment, `NewBunStore` constructions fail closed (store errors) — same behaviour as the availability read path today.
