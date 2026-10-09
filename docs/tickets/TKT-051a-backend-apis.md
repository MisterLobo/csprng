# Ticket: TKT-051a — Client-journey backend APIs (discovery + slots + booking create/confirm)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-09
- **Linked sessions:** `docs/sessions/2026-10-09.md`
- **Parent:** [TKT-051 Client journey implementation](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050 — this is `TKT-051a`, a lettered slice of that parent).
- **Depends on:** [TKT-050 Provider journey implementation](TKT-050-provider-journey-impl.md) (`draft` — supply/block shapes source); [ADR-007 booking/scheduling engine](../adr/ADR-007-booking-scheduling-engine.md) (accepted — availability, state machine, idempotency contract).
- **References:** [ADR-007](../adr/ADR-007-booking-scheduling-engine.md) (slot generation §1.2, PENDING → HELD → CONFIRMED §2, conflicts §4, idempotency §6); [TKT-050](TKT-050-provider-journey-impl.md) (real provider supply with saved availability blocks); [TKT-051](TKT-051-client-journey-impl.md) (parent goal + journey map).

## Goal

Ship the server-side API surface the client journey consumes: provider discovery over real TKT-050 supply, slot generation per ADR-007 §1.2, and booking creation (PENDING + hold lock) through deposit-captured HELD to provider-approved CONFIRMED with idempotency keys and exactly-one-winner race semantics, so the C-pages slice (TKT-051b) wires to live endpoints, never mocks.

## Background / context

Parent [TKT-051](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050) spans ≥4 lanes and cannot open as one ticket — this slice owns the backend lane only. Substantial engine substrate already exists at cut time (verified by glob, 2026-10-09): `apps/core/internal/booking/` (~40 files: `service.go`, `store.go`, `bun_store.go`, `saga.go`, `payment.go`, plus `concurrent_test.go` with `TestConcurrent_SlotRaceElectsExactlyOneWinner` / `TestConcurrent_DupeKeyElectsOneRow` and `create_test.go` with `TestCreateBooking_Idempotent`); `apps/core/internal/availability/` (`slots.go`, `query.go`, plus `TestConsumerViewFiltersHeldAndBookedSlots`); `apps/core/internal/server/availability_handler.go` (+ `_test.go`). What does NOT exist: no discovery handler in `apps/core/internal/server/` (no file mentions "discovery"), no booking create/confirm handler there (no `booking`/`slot` handler file). So the implementer wires the existing engine to new HTTP surfaces, citing existing files as pre-existing and new handlers as implementer-created, never inventing APIs.

## Scope

- In scope:
  - Discovery API (provider search/browse with availability indicators) reading real TKT-050 supply (implementer creates `apps/core/internal/server/discovery_handler.go` — no such file at cut time).
  - Slot-generation query served from real provider blocks via the existing `apps/core/internal/availability/slots.go` + `query.go` (blocks → slots, booked/held filtered, UTC times, ≤30-day window per ADR-007 §1.2).
  - Booking creation surface (PENDING + hold lock + idempotency key + unique-constraint conflict path with clean slot-taken error) over the existing `apps/core/internal/booking/service.go` + `store.go`.
  - Deposit-captured → HELD transition and provider-approve → CONFIRMED hook (at least enough for first-booking confirmation, per the existing `saga.go` / `payment.go` substrate).
  - Recording the payment live-vs-stubbed boundary in this ticket's Decision log (what is live Kill Bill vs intent-only).
- Out of scope / non-goals:
  - C1–C4 pages (owned by [TKT-051b](TKT-051b-c-pages.md)).
  - Provisional entry OTP + ephemeral store (owned by [TKT-051c](TKT-051c-provisional-entry.md)).
  - Per-tenant PII wiring (owned by [TKT-051d](TKT-051d-pii-wiring.md), gated on TKT-125).
  - Cancellation/refund full UX, reminders, waitlist, group booking (ADR-007 remainders — file follow-ups if deferred).
  - Passkey enrollment, i18n.

## Plan

1. backend-dev: pin the discovery + slots + booking API contracts (filters, slot shape with UTC times, booking request with idempotency key, confirmation/cancel hooks) from [ADR-007](../adr/ADR-007-booking-scheduling-engine.md) §§1–4/§6 and the TKT-050 supply shapes as read at implement time (re-pin — 050 is still `draft` and its shapes may move).
2. backend-dev: implement the discovery handler over real TKT-050 supply (active blocks minus booked/held, ≤30-day window) plus the slot-generation query wiring.
3. backend-dev: implement booking creation (PENDING + hold lock + idempotency + unique-constraint conflict path), deposit-captured → HELD, and provider-approve → CONFIRMED on the existing booking substrate.
4. backend-dev: record the payment live-vs-stubbed boundary + any ADR-007 deltas (timeouts, refund tiers) as a dated Decision-log row; append the handoff line to the parent map (next: TKT-051b, entry state: live discovery/slots/booking endpoints + contract shapes).
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-09 | Split backend APIs into 051a as its own one-lane ticket | The parent spans backend APIs, C-pages, provisional OTP, and PII wiring — ≥4 lanes with independent substrates and gates. One ticket = one lane, one close bar; a single ticket would need four closers and its close would be hostage to the slowest lane. | Keep one TKT-051 (rejected: multi-lane close bar, unreviewable QA gate, violates the decomposition rule) |
| 2026-10-09 | Status `draft`: work cannot be dispatched yet | The supply contract this slice consumes is unsettled: TKT-050 is `draft` (blocked by TKT-049, which is `open`-not-`done`), so block shapes and availability fields may still move. `open` would assert dispatchable scope over a moving dependency. | Status `open` (rejected: implies agreed scope, but the 050 supply shapes are not pinned) |
| 2026-10-09 | Build on the existing booking/availability substrate, not greenfield | `apps/core/internal/booking/` (~40 files) and `apps/core/internal/availability/slots.go` + `query.go` already implement the engine core with race/idempotency tests green; this slice wires HTTP surfaces onto that substrate. Rewriting it forks tested logic for no gain. | Greenfield reimplementation (rejected: duplicates tested engine code, doubles the QA surface) |

## Acceptance criteria

- [ ] AC1: discovery handler exists at `apps/core/internal/server/discovery_handler.go` (implementer creates this file — verified absent at cut time: no file under `apps/core/internal/server/` mentions "discovery"). Pass bar: `test -f apps/core/internal/server/discovery_handler.go && echo EXISTS` → exit 0, output `EXISTS`.
- [ ] AC2: slot generation served from the existing substrate `apps/core/internal/availability/slots.go` (exists at cut time). Pass bar: `test -f apps/core/internal/availability/slots.go && echo EXISTS` → exit 0, output `EXISTS`.
- [ ] AC3: idempotency holds — same-key resubmit returns the existing booking, no duplicate. Pass bar: `go test ./internal/booking/ -run 'TestCreateBooking_Idempotent|TestConcurrent_DupeKeyElectsOneRow' -count=1` run from `apps/core` → exit 0, `ok`.
- [ ] AC4: slot race elects exactly one winner. Pass bar: `go test ./internal/booking/ -run 'TestConcurrent_SlotRaceElectsExactlyOneWinner' -count=1` run from `apps/core` → exit 0, `ok`.
- [ ] AC5: held/booked slots are excluded from the consumer view. Pass bar: `go test ./internal/availability/ -run 'TestConsumerViewFiltersHeldAndBookedSlots' -count=1` run from `apps/core` → exit 0, `ok`.
- [ ] AC6: static gate green on all touched packages. Pass bar: `go vet ./...` run from `apps/core` → exit 0, no findings.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
test -f apps/core/internal/server/discovery_handler.go && echo EXISTS
test -f apps/core/internal/availability/slots.go && echo EXISTS
go test ./internal/booking/ -run 'TestCreateBooking_Idempotent|TestConcurrent_DupeKeyElectsOneRow' -count=1
go test ./internal/booking/ -run 'TestConcurrent_SlotRaceElectsExactlyOneWinner' -count=1
go test ./internal/availability/ -run 'TestConsumerViewFiltersHeldAndBookedSlots' -count=1
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
go vet ./...
node scripts/gate-doc-integrity.mjs
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | backend-testing | QA gate: `go test ./... -coverprofile=coverage.out` (from `apps/core`) | <exit 0 + pass count, coverage %> |
| <YYYY-MM-DD> | backend-qa | Static gate: `go vet ./...` (from `apps/core`) | <exit 0, no findings> |
| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | backend-lead | Close verdict + commits: `<full SHA> <subject>` | <ACs x/6 ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **050 shape drift:** TKT-050 is `draft` — block shapes and availability fields may move under this slice. The implementer re-pins the supply contract at implement time from [TKT-050](TKT-050-provider-journey-impl.md) as read then, and records the pinned shapes in this ticket's Decision log — never transcribed on trust from this ticket's prose.
- **Payment live-vs-stubbed boundary:** if real deposit capture is not ready, the implementer records intent-vs-capture explicitly (Plan step 4) so confirmation is never validated against fake payments silently.
- **Workspace is dirty with other slices' work; stage only owned files.**
