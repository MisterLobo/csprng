<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-306 — Gateway booking availability pre-flight sends a same-day `[start,end)` window that core reads as always-empty

- **Type:** bugfix
- **Priority:** P1
- **Tags:** gateway, booking, availability
- **Status:** qa
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); supervisor (implementer, user-directed reconciliation run); supervisor (testing)
- **Created:** 2026-11-02
- **Linked sessions:** `docs/sessions/2026-11-02.md`

## Goal

A consumer booking any slot no longer fails with a false `SLOT_UNAVAILABLE`: the gateway's availability pre-flight queries core with a calendar window core actually answers with slots, and the affected suites assert the corrected window contract.

## Background / context

The availability service documents its query window as a **half-open interval over provider-local calendar dates**: "Dates form a half-open [start_date,end_date) interval" (`apps/core/internal/availability/validation.go:162`). A same-day query (`start_date == end_date`) is an empty range by construction.

The gateway's `POST /v1/bookings` pre-flight derived its query window by UTC-truncating the chosen slot instant and sending the SAME date as both bounds (`apps/gateway/src/booking/booking.controller.ts`, pre-fix `startDate: slotStartUtc.slice(0, 10), endDate: slotEndUtc.slice(0, 10)`). Every create therefore received an empty slot list and refused `SLOT_UNAVAILABLE` before core's saga could decide. The false-negative surfaced after TKT-304 made `CreateBooking` fire-and-forget (immediate `StatusPending`, no synchronous tz-correct validation leg left to mask the pre-flight bug).

Direct evidence collected live (user-issued bearer, `grpcurl` against `localhost:50051`): same-day window `2026-11-06..2026-11-06` → response carries NO `slots`; widened `2026-11-02..2026-11-16` → full slot list including the chosen `2026-11-06T12:00:00Z/13:00:00Z` slot. Instrumented gateway logs confirmed `slotsCount=0` on the same-day window and `slotsCount=16` (chosen instant present) after the fix.

Related: TKT-302/TKT-303 (production slot checker fold), TKT-304 (create RPC hang → fire-and-forget), TKT-051s (the availabilityReq date-derivation assertions that encoded the same-day contract).

## Scope

- In scope:
  - The gateway pre-flight window derivation in `apps/gateway/src/booking/booking.controller.ts` (±1-day calendar window, NaN-safe fallback).
  - The two unit assertions in `apps/gateway/src/booking/booking.controller.spec.ts` that asserted the old same-day derivation.
- Out of scope / non-goals:
  - Core's window semantics — **unchanged**, and intentionally so: the half-open contract is documented, discovery follows it correctly, and changing it risks every other caller. The defect is the gateway's misuse of the contract.
  - The web-side `Network failure — please retry.` crash on core's immediate `createdAt: ""` response (expiry fallback `new Date(view.created_at).toISOString()` throws RangeError) — owned by **TKT-155b** (countdown-over-server-issued-expiry decision log row; AC8 deferred). Recorded here as a handoff only, not fixed.
  - Temporal cluster health (`temporal-worker-0` `Init:0/1` observed in the bench cluster; create leg succeeded during the live validation regardless). Infra-lane matter; user directed all pods off-limits to this lane.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. On the bench (branch `develop`, pre-fix working tree): open the consumer booking page, pick a real bookable slot of provider `2d0793bf-7e7e-4958-8928-fb38c379664d` (e.g. `2026-11-06T12:00:00Z–13:00:00Z`), confirm the booking.
2. Gateway logs show `querySlots` answering **`slots= []`** (instrumented pre-fix run) → controller throws `SLOT_UNAVAILABLE` before the create RPC.
3. UI renders the slot-unavailable state ("Slot taken"), although direct `grpcurl` against core proves the slot bookable.

**Expected:** the pre-flight passes (slot list non-empty for the corrected window) and core returns `transition: true` with a booking row.
**Actual:** pre-flight always saw an empty list for any single-day window and refused 409/`SLOT_UNAVAILABLE`.
**Reproduces on:** branch `develop` working tree at HEAD of this ticket's cut (post-TKT-305 close), local bench stack (gateway :3001, core :50051), 2026-11-02 +08:00.

**The fix** — `apps/gateway/src/booking/booking.controller.ts` (`slotDayMs`/`slotShift` block, lines ~140-156): the pre-flight now sends `startDate = slotDate − 1 day`, `endDate = slotDate + 1 day` (bare calendar dates — core answers `INVALID_DATE` for timestamps, verified live), computed NaN-safely (malformed slot input falls back to the raw truncated string instead of crashing on `toISOString`). Spec date assertions updated to the −1/+1 derivation at `booking.controller.spec.ts:173-174` and `:235-236`. Production diff exceeds 5 lines → full QA-stage code review required (audit row below).

## Implementation details

- The consumed interface is core's `QuerySlots` (proto `csprng/availability/v1/availability.proto`, service `AvailabilityService`). Boundary: the **window semantics** (`[start_date, end_date)`, provider-local calendar dates, `INVALID_DATE` on anything but bare dates, `WINDOW_TOO_WIDE` ceiling) belong to core and are documented in `validation.go:162` — this ticket changes only the gateway's **request derivation** to conform to them.
- Window arithmetic: `slotDayMs = Date.parse(slotStartUtc.slice(0, 10))` read as UTC midnight; ±1 day pad (24h) — covers the provider-local day for any IANA offset within read bounds; `slotShift` returns the fallback string when `slotDayMs` is not finite/zero, so malformed input still reaches core and is refused `INVALID_DATE` (fail-closed downstream) instead of crashing the controller.
- The tri-state check itself (empty list → `SLOT_UNAVAILABLE`) is kept verbatim from HEAD; only the window derivation changes. Core's saga remains the authoritative slot decision (TKT-304 semantics).
- Spec updates are strictly the two derived-date assertions (same test cases, new expected values) — no behavioral test was removed or weakened.

## Plan

1. Root-cause diagnostic on a clean tree (no files touched): instrumented live run + direct `grpcurl` probes against core — DONE, evidence in Decision log.
2. Apply the gateway-side window fix + spec assertion updates (user-directed live-reconciliation run), unit-gate it (tsc + jest), strip all temporary debug instrumentation.
3. QA gate (owner: testing + QA agents + team lead): run the gateway booking suite (`bunx jest src/booking`) with tsc + eslint on the touched paths, and have the team lead perform the QA-stage code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. Production diff is >5 lines, so the full review path applies.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-02 | Root cause: gateway sends a same-day `[start,end)` window, which core reads as an empty range by its documented half-open contract (`validation.go:162`); not a core bug. | Direct gRPC: same-day window returns zero slots; wide window returns the chosen slot; core source comment states the contract verbatim. Supersedes the two earlier fix attempts cut live this session (exact-instant match — still empty list; ±1-day earlier variant — inconclusive live, likely stale gateway process), recorded for the falsification trail. | Core semantics change (rejected: documented contract, other callers conform, blast radius); send full timestamps instead of dates (rejected: live probe shows core answers `INVALID_DATE: dates must be calendar dates`). |
| 2026-11-02 | Fix lands gateway-side: ±1-day calendar window + NaN-safe fallback. | Does not alter the consumed interface; covers the provider-local day for any real IANA offset; fallback keeps the controller from crashing on malformed body input (unit-observed `RangeError: Invalid time value` without the guard). | Exact-instant matching in the pre-flight (rejected here: core's saga remains the authoritative validator per TKT-304; keeping this ticket minimal); provider-tz-aware single-day window (rejected: gateway does not know the provider timezone). |
| 2026-11-02 | Temporary debug instrumentation (entry/slots/create-result `console.log`) added for the live runs and stripped before landing. | Live validation of a false-negative requires server-side ground truth; the user approved each instrumented run. Evidence archived in the Decision log and Verification sections. | Keeping the logs (rejected: repo hygiene bar — the touched package must be lint-error/warning-free). |
| 2026-11-02 | Web-side `createdAt: ""` crash (UI `Network failure — please retry.` after a successful create) is handoff-only out to TKT-155b. | The throw is the web expiry fallback against core's immediate response shape under TKT-304 fire-and-forget; TKT-155b owns hold expiry over server-issued values and its AC8 (countdown/expiry test coverage) is present-but-deferred. One ticket = one lane, one close bar. | Fixing it here (rejected: cross-lane scope creep into a P1 shift). |

## Acceptance criteria

- [ ] AC1 — Gateway app typecheck is clean: `npx tsc --noEmit -p tsconfig.app.json` in `apps/gateway` exits 0.
- [ ] AC2 — Gateway booking suite is green: `bunx jest src/booking` in `apps/gateway` exits 0 with all suites passing (33 tests across 8 suites at cut).
- [ ] AC3 — The unit contract for the corrected window is asserted: `grep -n "request.startDate).toBe('2026-10-31')" src/booking/booking.controller.spec.ts` in `apps/gateway` returns exactly 2 matches, and `request.endDate` is asserted `'2026-11-02'` for both.
- [ ] AC4 — No debug instrumentation ships: `grep -c "console.log" src/booking/booking.controller.ts` in `apps/gateway` prints `0`.

## Verification

```
npx tsc --noEmit -p tsconfig.app.json (apps/gateway) → exit 0 (post-fix and post-debug-strip)
bunx jest src/booking (apps/gateway)                 → exit 0; 8 suites, 33 tests passed
Live pre-fix DEBUG run                               → slotsCount=0, slots=[] (same-day window)
Live post-fix DEBUG run                              → window 2026-11-05..2026-11-07; slotsCount=16; chosen slot present; core: {"transition":true,"booking":{"id":"dcb2c125-…","status":1}}
grpcurl same-day d..d                                → zero slots (contract-observed)
grpcurl d-1..d+1                                     → all-day slot list incl. chosen instant
```

## Files touched (TKT-306)

| File | Change | Refs |
| ---- | ------ | ---- |
| apps/gateway/src/booking/booking.controller.ts | ±1-day pre-flight window + NaN-safe slotShift fallback + comment block | `7ebd8ec5` |
| apps/gateway/src/booking/booking.controller.spec.ts | Two derived-date assertions updated to −1/+1 contract | `7ebd8ec5` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- Core's documented contract now has two kinds of callers: single-date readers must always widen their window — the gateway pre-flight is one; any future same-day caller will hit the same shape. A regression test for the window derivation (AC3) guards the gateway side.
- Core's immediate create response carries `createdAt: ""` under TKT-304 — server-issued `expires_at` remains an open contract gap tracked in TKT-155b (web crash handoff recorded in the Decision log).
- Bench cluster Temporal component health (`temporal-worker-0` `Init:0/1`, `temporal-frontend-0` observed crash-looping pre-live-run) is infra-lane scope and was explicitly declared off-limits for this lane; the user's live logs reported Temporal healthy during validation.
