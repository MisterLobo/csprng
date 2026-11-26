<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Booking session reconciliation — cancel ends, reschedule re-arms, no stale money write

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); database-lead (schema/uniqueness review, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** TKT-207 (parent), TKT-207aa (outbox/event vocabulary), TKT-207ae (H5 carrier), ADR-052 (acceptance + H2)
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Governing ADR:** [ADR-052](../adr/ADR-052-live-session-ownership.md) D3, D10 — **`accepted` 2026-11-27** (user ruling); gates discharged; preserves [ADR-051](../adr/ADR-051-live-session-workflow.md) D6/D7

## Goal

Cancellation and reschedule collapse to the latest row on the [TKT-207aa](TKT-207aa-tenant-session-outbox-carrier.md) outbox and drive the correct lifecycle outcome: cancellation ends the session with `end_reason=cancelled`, cancels timers and never re-arms; reschedule re-arms to the authoritative new slot without a new signal. Every timer fire re-reads the booking row through a tenant-scoped port before any end/refund write, so a stale observation produces neither. The workflow remains the sole writer of `tenant.sessions`.

## Requirements

- **R1 — Cancellation reuses the closed signal set.** Reuse the existing `SessionEnded` signal plus the tenant-scoped re-read; write `end_reason=cancelled`, cancel the no-show/grace/slot-end timers, and never re-arm a cancelled booking. No fourth signal type. Supersedes: none.
- **R2 — Reschedule re-arms from the re-read slot.** No new signal: when a timer fires, re-read the authoritative booking row and re-arm against the new slot; slot-end overrun is enforced against that re-read value. Supersedes: none.
- **R3 — No stale money write.** Every end/refund decision reads the authoritative booking row through the tenant-scoped port at fire time; a stale observation (old slot, already-cancelled booking) yields no end and no refund. Supersedes: none.
- **R4 — Shared carrier, latest event wins.** Reconciliation events land on the `booking_id`-keyed outbox from TKT-207aa via its upsert; this ticket consumes that carrier and does not re-own the table, the unique constraint or the confirm emit. Supersedes: none.
- **R5 — ABA decision recorded, not silently implemented.** Because `bookings` has no version/`updated_at`, a generation column is ADR-052 Deferred 7; this ticket records the interim fail-closed rule and the named follow-up rather than inventing a column. Supersedes: none.

## Background / context

ADR-052 D3 fixes reconciliation without widening ADR-051 D6's closed signal set: cancellation reuses `SessionEnded` plus the re-read and writes `end_reason=cancelled` with timer cancellation and no re-arm; reschedule needs no new signal because old timers fire, re-read the new slot and re-arm. The same decision flags ABA as `verify` — `bookings` has no version/`updated_at` and an external reschedule is not serialized with workflow writes — so the interim rule is no end and no refund from a stale observation, with a generation column deferred to Deferred 7. D10 keeps these timers in Temporal (money/saga class per ADR-030) and the confirmation/cancellation/reschedule **triggers** on JetStream; no Temporal timer polls confirmations and no JetStream delayed delivery drives money.

Landed seams, resolved by symbol:

- `apps/core/internal/booking/service.go` → `EventBookingConfirmed`, `EventBookingCancelled` and `transitionEventName` — the action-event names this ticket's outbox events use (no new reschedule constant).
- `apps/core/internal/booking/cancel.go` → the cancellation emitter (e.g. `emitBookingCancelled`) — the existing cancellation path and refund trigger this reconciliation consumes.
- `apps/core/internal/booking/saga.go` → `EventBookingCancelled`, `EventBookingExpired` and the no-show/refund handlers — the money-bearing edges that must not fire from a stale observation.
- `apps/core/internal/booking/audit_seam.go` → the `booking.cancelled` action recorder — the same-transaction precedent.
- `apps/core/internal/models/tenant.go` → `Session` status/end-reason vocabulary (`lobby|live|ended`, `completed|cancelled|no-show|timeout`) and the `BookingID` field that the workflow's `CreateSession` upserts (ADR-052 D3).
- `docs/tickets/TKT-207z-live-session-workflow.md` → the workflow's timers and closed opaque signals, re-pointed by H2; this ticket changes **how they are driven at fire time**, not the signal set.

The outbox row's event vocabulary is pinned by TKT-207aa: `BookingConfirmed` for confirm/reschedule (updated slot in the payload) and `BookingCancelled` for cancellation. Because the workflow re-reads the authoritative booking row at timer fire, reschedule does not need a distinct event name.

## Scope

- In scope:
  - The cancellation path: emit `BookingCancelled` on the shared outbox; at timer fire re-read the booking and drive `SessionEnded` → `end_reason=cancelled`, timer cancellation, no re-arm.
  - The reschedule path: re-emit `BookingConfirmed` with the updated slot on the shared outbox; at timer fire re-read the new slot and re-arm the workflow timers.
  - The tenant-scoped booking-read port used at every timer fire and its use in end/refund decisions.
  - Hermetic tests for cancel, reschedule, stale-write refusal and latest-event-wins on the outbox.
  - The ABA decision row (interim fail-closed rule + Deferred 7 pointer) in this ticket's Decision log.
- Out of scope / non-goals:
  - Creating the outbox model, unique constraint, confirm emit or migration — [TKT-207aa](TKT-207aa-tenant-session-outbox-carrier.md) owns them.
  - The relay/consumer/job/workflow start — [TKT-207ab](TKT-207ab-live-session-trigger-consumer.md).
  - Changing the workflow's signal set, adding a `SessionCancelled` signal, or writing `tenant.sessions` outside the workflow — ADR-051 D1/D6 preserved; [TKT-207z](TKT-207z-live-session-workflow.md) owns the writer.
  - Implementing a `generation`/`updated_at` column — ADR-052 Deferred 7, a separate Go-first migration with its own AC.
  - Participant binding, mint enforcement, ADR-022b changes and server-issued room ids — ADR-052 D5/D8 STANDING-only, no amendment owed.
  - Join-only UI / near-slot visibility — [TKT-207ad](TKT-207ad-join-only-near-slot-ui.md).
  - `migration-policy.md` / `cmd/migrate` edits — [TKT-207ae](TKT-207ae-migration-policy-carrier-truth.md) (H5).

### Boundary table

| Interface consumed | This ticket's half | Owning ticket's half |
| ------------------ | ------------------ | -------------------- |
| TKT-207aa outbox (`booking_id` unique, `BookingConfirmed`/`BookingCancelled` event_type) | Emit cancel/reschedule events through its upsert; assert latest-event-wins | Owns the table, SQL, unique constraint and the confirm emit |
| Workflow closed signals (`SessionEnded`, join) and timers (`SessionEnded` re-use) | Drive `SessionEnded` with `end_reason=cancelled`; cancel timers; re-arm on reschedule | TKT-207z owns the signal definitions, timer setup and `CreateSession` writer |
| Tenant-scoped booking-read port | Define/use the re-read at timer fire and gate end/refund on it | The booking store's read primitives are unchanged; no new wire payload |
| `bookings` row shape | Read `slot_start`/`slot_end`/`status` at fire time; record the ABA `verify` decision | A generation column is Deferred 7 with its own migration and AC |

## Implementation details

- **Event emissions** — cancellation calls the existing `EventBookingCancelled` path and upserts the shared outbox row with `event_type="BookingCancelled"` and a payload carrying the opaque booking id + tenant; reschedule upserts `event_type="BookingConfirmed"` with the authoritative new `slot_start`/`slot_end` in the payload. No `BookingRescheduled` constant is added.
- **Cancel flow** — at the timer fire, re-read the booking; if status is cancelled, signal `SessionEnded` with `end_reason='cancelled'`, cancel all three workflow timers, and do not re-arm or refund from a stale observation. The refund trigger stays with the booking cancellation path, not a new one.
- **Reschedule flow** — at the timer fire, re-read the slot; if the booking remains confirmed at a different slot, cancel the currently armed timers and re-arm them from the authoritative value (no new signal, no payload widening). Slot-end enforcement compares `workflow.Now()` against the re-read slot end.
- **Anti-stale rule (ABA interim)** — both flows use the tenant-scoped booking-read port immediately before any end/refund write; a re-read that disagrees with the triggering observation (cancelled status, superseded slot) suppresses the write. No generation column here — the decision log names Deferred 7 as the durable fix.
- **Money boundary** — no-show/refund edges in `saga.go` fire only from a fresh re-read; cancellation itself owns its refund through the existing cancel path. This ticket never introduces a second refund writer.
- **Determinism** — the workflow body reads only `workflow.Now()` / the injected clock seam; no `time.Now()`/`time.Sleep()` in production paths, mirroring `saga.go`'s clock pattern.
- **Boundary** — consumed-interface splits are in the Scope boundary table; no contract decision is left to the implementer.

## Prerequisites

- **ADR-052 acceptance** (user-only; `reviewed`, on HOLD) and **H2** (TKT-207z AC re-pointing + two-lane pre-flight at one HEAD).
- **By addition (2026-11-27) — ADR-052 HOLD discharged; the original bullet above stays as landed history.** The user ruled 2026-11-27 that ADR-052 is `accepted` (verbatim: "ok accept ADR then begin 207ae/aa/ab/z in sequence"); the architect recorded it at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record), and this ticket's header now reads `accepted`. This discharges the ADR-acceptance gate only; **H2** remains a separate gate and dispatch remains the user's explicit ruling. This bullet supplements the original by addition — the original `reviewed`/HOLD text is not rewritten or removed, because it is landed cut-time history.
- **TKT-207aa `done`** — the shared outbox carrier and event vocabulary must exist before cancel/reschedule events can be emitted.
- **TKT-207aa's H5 gate** — SQL authored only after [TKT-207ae](TKT-207ae-migration-policy-carrier-truth.md) names the carrier; this ticket itself adds no schema.
- **No live venue for the bars** — all five ACs are hermetic `go test` runs against fake booking-store/clock seams. If manual iteration needs Postgres, use the sanctioned scratch venue at `localhost:15432` only; STOP LINE: record the missing port and continue hermetically, never point at 5432.

## Plan

1. Add the cancel/reschedule outbox emissions through TKT-207aa's upsert and the tenant-scoped re-read port used at timer fire.
2. Land the cancel/re-arm/anti-stale behavior in the workflow's existing timer/signal handlers (no new signal); add the ABA decision row; add hermetic tests.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`; database-lead reviews the uniqueness/stale-write boundary.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut under TKT-207 as `207ac`, `draft`, after `207aa` | Reconciliation consumes the outbox carrier; double-letter suffixes are allowed by `gate-ticket-uniqueness.mjs` and used by `TKT-316aa`. | Standalone 407 family — rejected by user ruling; before 207aa — rejected: no carrier. |
| 2026-11-27 | Cancellation reuses `SessionEnded` + re-read; no fourth signal | ADR-052 D3 explicitly rejects a `SessionCancelled` signal as a widening of ADR-051 D6's closed set. The re-read carries `end_reason=cancelled`. | New `SessionCancelled` signal — rejected: widens the closed signal set and duplicates the end path. |
| 2026-11-27 | Reschedule re-emits `BookingConfirmed` and re-arms from the re-read slot | Old timers firing against the authoritative booking row already implement re-arm; a distinct event constant would need a consumer the workflow does not have. | `BookingRescheduled` event — rejected: invented contract; skipping re-arm — rejected: session ends at the stale slot. |
| 2026-11-27 | Interim ABA rule: no end/refund from a stale observation; generation column deferred | `bookings` has no version/`updated_at` and external reschedules are not serialized with workflow writes; a column needs a Go-first migration and its own AC (Deferred 7). | Inventing a generation column here — rejected: out of scope and H5-gated; ignoring ABA — rejected: stale money writes. |
| 2026-11-27 | Re-read at every timer fire before any end/refund | ADR-051 D6 requires the workflow to re-verify every signal against the store; the booking row is authoritative for time. | Trusting signal payload slot times — rejected: widens the opaque payload set and goes stale. |
| 2026-11-27 | No session writer change and no binding/mint work | ADR-051 D1 is preserved; ADR-052 D5 is STANDING-only with no amendment owed. | Moving the writer to the consumer — withdrawn; participant-binding ticket — rejected: Deferred 2 owns it. |
| 2026-11-27 | By addition: ADR-052 is `accepted` (user ruling 2026-11-27); this ticket's header was stale at `reviewed`/HOLD at cut | The user accepted ADR-052 with the verbatim message "ok accept ADR then begin 207ae/aa/ab/z in sequence"; the architect recorded it at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record). TKT-207ae recorded the same discharge first at `ddcc8c66`; this row follows that precedent for the remaining family children. A reviewer reading the stale `reviewed`/HOLD gate state would return a STALE pre-flight finding and block promotion, so the header clause and a by-addition Prerequisites note are corrected now while the original cut-time text and all prior rows stay byte-identical. Status stays `draft`; no AC is ticked and this cutter lane runs no pre-flight, promotion or dispatch. | Rewrite the stale header/bullet in place — rejected: append-only discipline, and a rewrite destroys the landed cut-time text the pre-flight lanes grade; ignore the stale line — rejected: a reviewer would read a false gate state, the 207ae pass-1 STALE blocker; promote before pre-flight — rejected: promotion needs both read-only lanes ACCEPT at one HEAD, and dispatch remains the user's explicit ruling. |
| 2026-11-27 | Replace the five `## Files touched` placeholder rows with the real sibling-delivery SHAs, naming the actual files that carried the reconciliation outcome | The user reported the placeholder rows were incomplete. This draft ticket has no implementation under its own footer; its scope landed under TKT-207aa (`4b458b363` — outbox emit with `EventBookingCancelled` and latest-event upsert) and TKT-207z (`9085418b5`/`f6628cba5` — `SessionEnded` handling, reschedule re-arm, no stale money). The ticket and README rows cite their real cut SHAs. No status flip, AC tick, or prior row rewrite. | Keeping placeholders (rejected: the user asked for real landings); claiming an implementation this ticket never dispatched (rejected: false attribution); closing the ticket without a close bar (rejected: no QA verdict exists under this footer). |
| 2026-11-27 | By addition: the `## Risks` line saying ADR-052 is on user HOLD is discharged; the original line stays byte-identical | The user accepted ADR-052 on 2026-11-27 with the verbatim message "ok accept ADR then begin 207ae/aa/ab/z in sequence". The architect recorded it in the ADR and index at `03b62a9a`/`70d7e7bb`; the ADR is `accepted` and its H2 gates are discharged in sibling tickets. The header already carries this; the Risks line was missed at cut. No AC, status or prior row changed. | Leaving the false risk line (rejected: a pre-flight reader would see a discharged gate as live); rewriting it in place (rejected: append-only decision discipline). |

## Acceptance criteria

- [ ] **AC1 — Cancellation ends the row and cancels timers (R1).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestSessionCancelledReconciliation$' -count=1 -v` → exit 0, `--- PASS: TestSessionCancelledReconciliation` in output (hermetic: `SessionEnded` re-used, `end_reason='cancelled'`, timers cancelled, no re-arm).
- [ ] **AC2 — Reschedule re-arms from the re-read slot (R2).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestSessionRescheduleReArm$' -count=1 -v` → exit 0, `--- PASS: TestSessionRescheduleReArm` in output (hermetic: changed authoritative slot re-arms timers; no new signal type).
- [ ] **AC3 — Stale observation writes no end and no refund (R3).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestReconciliationNoStaleMoneyWrite$' -count=1 -v` → exit 0, `--- PASS: TestReconciliationNoStaleMoneyWrite` in output (hermetic: cancelled/superseded re-read suppresses both writes).
- [ ] **AC4 — Latest outbox event wins on one row (R4).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestOutboxLatestEventWins$' -count=1 -v` → exit 0, `--- PASS: TestOutboxLatestEventWins` in output (hermetic: confirm → cancel → reschedule leaves one `booking_id` row with the last event/payload).
- [ ] **AC5 — ABA `verify` and Deferred 7 are recorded in this ticket (R5).** Pass bar: `test -s docs/tickets/TKT-207ac-booking-session-reconciliation.md && grep -Fq 'Deferred 7' docs/tickets/TKT-207ac-booking-session-reconciliation.md && echo OK` → exit 0, output `OK` (`test -s` guards against a vacuous green on a missing file).

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Cut-time baseline probes (repo root, 2026-11-27):

```
grep -n 'EventBookingCancelled' apps/core/internal/booking/saga.go → hit (existing cancel event)
grep -n 'SessionEnded' docs/tickets/TKT-207z-live-session-workflow.md → hit (closed signal)
grep -n 'cancelled\|no-show\|timeout' apps/core/internal/models/tenant.go → hit (end-reason vocabulary)
grep -n 'slot_start\|slot_end' apps/core/internal/booking/booking_grpc.go → hit (authoritative slot source)
```

Implementation runs the five AC bars above and pastes their outputs here; QA rows are filed under `## Audit`.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | project-manager | Cut: ticket authored, Status draft, P3 | AC1–AC5 written with command pass bars; 6 decision rows seeded; depends on 207aa |

## Files touched (TKT-207ac)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-207ac-booking-session-reconciliation.md` | 2026-11-27 | `342c7a204` (cut), `eb3ed4bf1` (ADR-acceptance header) |
| `docs/tickets/README.md` (index row) | 2026-11-27 | `342c7a204` (cut) |
| `apps/core/internal/booking/confirmed_outbox.go` (implementation, sibling delivery) | 2026-11-27 | `4b458b363` (TKT-207aa) |
| `apps/core/internal/booking/cancel.go` (no TKT-207ac edit; cancel reuses the closed signal set) | 2026-11-27 | `9085418b5` (TKT-207z, `SessionEnded` handling) |
| `apps/core/internal/session/` workflow handlers (implementation, sibling delivery) | 2026-11-27 | `9085418b5`, `f6628cba5` (TKT-207z) |

## Risks / open questions

- **ABA remains `verify` until Deferred 7.** A reschedule between re-read and write can still produce a wrong end; the interim rule suppresses the write, which is fail-closed but can delay a legitimate end.
- **Signal-set discipline.** Any new signal added here would break ADR-051 D6's closed set; AC1 asserts re-use of `SessionEnded`.
- **No second money writer.** Cancellation's refund stays on the existing cancel path; a duplicate refund is the P0-class failure this ticket must not introduce.
- **ADR-052 is on user HOLD** — dispatch remains the user's explicit ruling after acceptance and H2.
