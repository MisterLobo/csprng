<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051v — Immediate CreateBooking response carries server-issued `created_at` + hold expiry (countdown source of truth moves server-side)

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, booking, gateway
- **Status:** draft
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-11-03
- **Linked sessions:** `docs/sessions/2026-11-03.md`
- **Parent:** TKT-051 (booking journey family; this child rides the same lane as TKT-051s/TKT-051u — gateway create-leg contract shape)

## Goal

A consumer who just placed a booking receives, in the immediate `CreateBooking` response, an engine-stamped `created_at` and a derived hold expiry, so the web hold countdown runs against server-issued values instead of showing the no-timer state (`"Booking placed — no expiry timer available."`).

## Background / context

TKT-304 made the create leg fire-and-forget: the immediate `CreateBooking` transition response answers before the saga persists, and core's immediate response carries `createdAt: ""` (live evidence: booking `dcb2c125-b0d2-48f3-b6b1-fea16bc2cd33`, gateway DEBUG capture 2026-11-02/03). The response shape is pinned at `proto/csprng/booking/v1/booking.proto:173-185` — `TransitionResponse.booking` is a `BookingView` (defined at `:132-155`) whose `created_at = 7` is simply unset pre-workflow. The web consumed that empty string through its expiry fallback and crashed (RangeError `Invalid time value`); the landed TKT-155b slice (`581047bd`) made the fallback null-safe, which surfaced the honest no-timer UI state the user now sees.

This child supplies the SERVER side of the contract gap already recorded in TKT-155b (decision row 2026-09-23: hold countdown is **display over server-issued expiry, never a client-owned timer**) and its comment block naming the contract gap. The engine-owned expiry value already exists server-side: `TimerAPendingExpiry = 15 * time.Minute` (`apps/core/internal/booking/saga.go:54-57`; `TimerBHoldExpiry = 48 * time.Hour` at `:59-63`).

## Scope

- In scope:
  - Proto: `BookingView` gains an optional derived expiry field (pinned shape in Implementation details), plus regenerated buf/grpc TS+Go artifacts if the repo's generator flow produces them.
  - Core: the immediate `CreateBooking` transition response stamps `created_at` (transition time, RFC3339 UTC) and sets the expiry field of its `BookingView`.
  - Gateway: `POST /v1/bookings` response envelope passes the expiry through alongside the strip-listed fields.
- Out of scope / non-goals:
  - **Web (`apps/web`)** — boundary: the consuming half is TKT-155b's (its landed slice already handles `expires_at ?? created_at` precedence and the no-timer fallback; once this child ships the fields the countdown should appear without further web edits — any needed web change is 155b's lane, stopped at a handoff line here).
  - Saga timers themselves (expiry *durations* and their engine timers are TKT-188b territory; this child only exposes their value on the transition response).
  - Other read legs' enrichment (GetBooking etc.) beyond what stamps the shared `BookingView` derivation — a follow-up, not scope creep here.

## Implementation details

Pinned contract decisions (implementer does not re-derive these):

- **Proto field:** `BookingView` gains `optional string hold_expires_at = 12;` after `slot_occupied` (comment: "Derived: engine-issued instant at which the PENDING/HELD hold expires (Timer-A/B value); absent when no expiry timer applies. Never stored."). Derived-fact semantics match `slot_occupied`'s precedent; RFC3339-UTC format matches `created_at`.
- **Derivation rule (core, transition-response builders in `apps/core/internal/server/booking_grpc.go` — `buildCreateBookingResponseFromReservation` (:429) and `buildCreateBookingResponse` (:458), today setting only id/status/slot stamps/provider_id):** `created_at` = transition instant (`time.Now().UTC().Format(RFC3339)`) for a FRESH transition; for an idempotent REPLAY the builders answer from the persisted record, whose `created_at` is the anchor (never re-stamped — the anchor is the record's stamp, not the build instant). `hold_expires_at` = anchor `created_at + TimerAPendingExpiry` when the answered status is `BOOKING_STATUS_PENDING`; `+ TimerBHoldExpiry` when `BOOKING_STATUS_HELD`; absent otherwise. Constants imported from `apps/core/internal/booking/saga.go:54-63` — consumed, not re-declared (package `internal/server` already imports `internal/booking`).
- **Reach scoping of the replay anchor (pinned — no in-flight invention):** the anchor rule applies wherever an answer is built from a record-bearing result. The PRODUCTION create route (`booking_grpc.go:148-164`) is fire-and-forget (TKT-304) and answers from a synthesized `CreationResult{BookingID, FinalStatus: PENDING}` (:160-163, status hardcoded; `NewBookingID()` per call at :143) — `Reservation` (saga.go:953-964) carries no `CreatedAt` and `CreationResult` (workflow.go:189) carries no stamp, so the record's stamp is discarded before any builder sees it. **Exposure accepted this child:** on the production route a replayed create answers a fresh full window from a fresh build stamp — consistent with the leg's existing fire-and-forget durability stance; closing it (threading a stamp through `Reservation`/`ReserveSlot`'s dedupe return and/or builder signatures) is follow-up hardening, NOT this child's scope. The immediate-response stamping (AC1's fresh cases) is unaffected.
- **Gateway envelope:** the simplified create envelope grows one field: `expires_at = booking.hold_expires_at` verbatim when present, absent when absent (comment citing ADR-039 D7/D17 minimal-exposure rationale and TKT-155b's contract-gap record as authorization). Emitted snake_case key `expires_at` matches the web's consumed booking view type.
- **Wire-shape risk gate:** the gateway's generated proto TS must expose field 12 — regenerate via the repo's buf flow if missing; regeneration is in scope only so far as the gateway needs to see the field.
- Boundary recap: core+gateway produce the values; web consumes them (TKT-155b); no ticket may fabricate the expiry client-side (TKT-155b decision row 2026-09-23).

## Plan

1. Implement the pinned contract production-side (core derivation + proto field + gateway forwarding), no web changes.
2. Testing agent runs the scoped suites (AC pass bars below) with coverage on touched core package(s) (60% internal/ floor).
3. Static gates per lane (Go: `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./...` over touched paths; TS: `npx tsc --noEmit` + eslint on touched paths).
4. QA gate (owner: testing + QA agents + team lead): team lead performs the QA-stage code review — seven criteria, `A` floor, grade + findings in `## Audit`.
5. Lead close-out (owner: team lead): ACs ticked from executed bars, commits logged with SHAs in `## Audit`, `Status` flip in the same commit as the close verdict.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-03 | Ticket cut as TKT-051v (child of the TKT-051 booking-journey family) rather than a free number. | It rides the same lane and contract surface as TKT-051s/TKT-051u (gateway create-leg shape); the user directed the 051-family placement. | Standalone TKT-307 (superseded: same decision, different number; rejected for family cohesion). |
| 2026-11-03 | Expiry is a DERIVED BookingView fact (`hold_expires_at`), not a persisted column. | `TimerAPendingExpiry` is already engine-owned (saga.go:54-57) and applied as a timer; storing a second copy invites drift with gRPC-only write amplification. Proto-only change; no DB migration. | Persisted column (rejected: schema churn for a computable fact + Bun model/migration chain cost borne for nothing). |
| 2026-11-03 | Gateway emits `expires_at` mapped from `hold_expires_at`, absent when absent. | The web's consumed type names the field `expires_at`; renaming the wire key would force a 155b follow-up. Absent-not-null keeps the no-timer fallback intact on any non-PENDING/HELD edge. | Emitting always with a sentinel (rejected: fabricates a countdown on states without timers — splits brain with the engine). |
| 2026-11-03 | `created_at` stamped at transition-build time in the immediate response. | Fire-and-forget means no persisted row yet; the saga stamps the row at persistence — same source of truth materially. | Leaving `created_at` empty until persistence (rejected: that is the defect being fixed). |
| 2026-11-03 | Replay semantics: the anchor for `hold_expires_at` is the answer's `created_at` (build instant on a fresh transition, the persisted record's stamp on an idempotent replay) — never the replay's build instant. | The saga returns the EXISTING record on a same-key replay (saga.go:878), so a replay can answer HELD/CONFIRMED/EXPIRED long after the original create; deriving from the replay's now would yield `now + 48h` while the engine's real Timer-B is anchored at the original creation — the split-brain this ticket exists to prevent. The timers themselves stay 188b's lane; this row only pins which instant the derived value anchors to. | Re-stamping on replay (rejected: fabricates a fresh 48h window on every replayed response). |

## Acceptance criteria

- [ ] AC1 — Core derivation unit tests exist and pass: a new file `apps/core/internal/server/immediate_create_response_test.go` (same package as the two `buildCreateBookingResponse*` builders it tests — no fixture needed, they are pure assembly) asserts (a) a fresh create's response `booking.created_at` parses to a finite RFC3339 instant, (b) a PENDING response yields `hold_expires_at == created_at + TimerAPendingExpiry` (the imported saga constant), (c) absence on non-PENDING/HELD responses. Bar: `go test ./internal/server/ -run ImmediateCreateResponse -v -count=1` from `apps/core` exits 0 AND `go test ./internal/server/ -run ImmediateCreateResponse -v -count=1 | grep -c '^--- PASS'` prints ≥ 3 (positive assertion — a filter selecting nothing reads 0 PASS lines and fails the bar).
- [ ] AC2 — Gateway forwards the server-issued values: in `apps/gateway`, `src/booking/booking.controller.spec.ts` gains a describe block carrying the literal string `expires_at (hold expiry forwarding)` with cases: immediate response with `hold_expires_at` set → envelope includes `expires_at` verbatim; absent → envelope omits it (no NaN/undefined leak). Bar: `grep -c "expires_at (hold expiry forwarding)" src/booking/booking.controller.spec.ts` prints ≥ 1 AND `bunx jest src/booking -t "hold expiry forwarding" 2>&1 | grep -E '^Tests:\s+[2-9][0-9]* passed'` prints ≥ 1 line (jest's `Tests: N passed, M skipped` summary goes to STDERR, hence the `2>&1`; the exit code alone is vacuous green on zero matches, so the passed count is the assertion).
- [ ] AC3 — Wire + staging hygiene: the gateway's generated ts-proto mirrors the new field in camelCase (`holdExpiresAt` — ts-proto emits camelCase properties; the WIRE name stays `hold_expires_at` via proto-loader), so: `grep -rln "holdExpiresAt" apps/gateway/src/proto/` exits 0 with output (if the patch-local codegen does not produce it, regenerate via the repo's buf flow — in scope per Implementation details); `npx tsc --noEmit -p tsconfig.app.json` in `apps/gateway` exits 0.
- [ ] AC4 — Core static + suite gates: `go build ./...` and `go vet ./...` exit 0 from `apps/core`; scoped `go test ./internal/booking/... -count=1` exits 0.
- [ ] AC5 — Live-contract probe (completion evidence, not a gate): after landing, a consumer booking through the running bench shows the hold countdown instead of the no-timer line; recorded in `## Verification` with the response's `expires_at` value if the bench is up. WAIVED if the bench is unavailable at close (waiver row in `## AC waivers` naming approver).

## Acceptance criteria pass bars are self-contained

Commands above are complete as written from the repo root or the named app directory; no fixture outside the repo is required.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<each AC bar, pasted with exit code and summary>
```

## Files touched (TKT-051v)

To be filed at close with per-file SHAs (proto + codegen artifacts, apps/core derivation, apps/gateway controller).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- Proto field addition touches a shared message — buf lint/diff on `proto/` should confirm no wire-number conflicts (field 12 unoccupied, verified at cut).
- **Prod-leg replay exposure (accepted this child, see Reach scoping in Implementation details):** a replayed create on the fire-and-forget production route answers a fresh full window from a fresh build stamp, because the synthesized `CreationResult` carries no stamp (booking_grpc.go:143,160-163) and `Reservation` carries no `CreatedAt` (saga.go:953-964). Consistent with TKT-304's stance; closing it needs carrier work (thread a stamp through the dedupe return/builder args) — named follow-up for a later 051-family child, not this child's scope.
- Timer-B (48h HELD) derivation is included for completeness; if HELD is unreachable from the immediate create response in practice, the case is still asserted as vacuously safe.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |
