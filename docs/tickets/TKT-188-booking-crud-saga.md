# Ticket: Booking CRUD endpoints + Temporal saga (plaintext Phase-0 flow)

- **Type:** feature
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-26
- **Depends on:** TKT-153 (query hardening build, in-progress unmerged — slot availability source), TKT-154 (done — PK convergence + `model≡SQL` gate), `docs/adr/ADR-007-booking-scheduling-engine.md` (accepted — §2 state machine, §3 Temporal workflows; this ticket implements, never redesigns)
- **Downstream consumer:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` Phase 3 (booking DHKE testability waits on the plaintext flow built here)
- **Linked sessions:** `docs/sessions/2026-09-26.md`

## Goal

A working plaintext-PII booking flow exists end to end: CRUD endpoints create/hold/confirm/cancel bookings through `PENDING → HELD → CONFIRMED` per ADR-007 §2, orchestrated by the ADR-007 §3 Temporal saga — so TKT-125 Phase 3 can layer PII encryption onto a proven flow.

## Background / context

TKT-125 Phase 0 ("booking flow works with plaintext PII") is gated on code that has no ticket: the 02:17 readiness review (`docs/sessions/2026-09-26.md`, TKT-125 Phase 0 staleness note at `TKT-125:134`) found booking CRUD endpoints + ADR-007 §2/§3 saga implementation untracked. Schema (TKT-142 → TKT-149 → TKT-154, done) and slot matching (TKT-147 done → TKT-153 in-progress) are the engine's other legs; this ticket is the missing rows-and-flows leg (TKT-125 owns the key columns, the engine owns rows and flows).

## Scope

- In scope:
  - Booking CRUD endpoints (create / read / cancel; provider confirm/reject) with plaintext PII — PII encryption explicitly deferred to TKT-125 Phase 3.
  - `PENDING → HELD → CONFIRMED` transitions per ADR-007 §2.3 (plus `EXPIRED`/`CANCELLED`/`RELEASED` terminal handling the saga needs), with the §2.4 timeout constants as configured values.
  - Temporal saga implementation per ADR-007 §3 (namespace, workflow ID `{tenant_id}:booking:create:{booking_id}`, idempotency-key guard, slot soft-lock + compensation) — implementation only; the design authority stays ADR-007.
  - Caller authZ on the new endpoints consistent with the TKT-145 writer matrix (no new authZ model invented here).
- Out of scope / non-goals:
  - PII encryption, DHKE, key columns (TKT-125 Phases 1–4).
  - Live Stripe money movement (TKT-156b/c); dev-fake payment signal that fires `PENDING → HELD` is a test seam only (TKT-156a owns the port).
  - Notifications (TKT-144/151), audit emitter wiring (TKT-143/150), reschedule (TKT-158), semantic search (TKT-106b).

## Plan

1. CRUD endpoints on the booking record (create with idempotency key, read, provider confirm/reject, cancel) — plaintext PII, authZ per TKT-145 matrix.
2. Temporal saga per ADR-007 §3: creation workflow (idempotency check → slot validation → PENDING record → soft-lock → expiry timer → payment-signal/HELD transition), confirmation path (HELD → CONFIRMED/RELEASED/EXPIRED with timer cancel).
3. Adversarial tests: double-create same idempotency key, concurrent slot hold race, timer-expiry compensation, illegal transition attempts.
4. Handoff note to TKT-125 Phase 3: endpoint + workflow seams where ciphertext replaces plaintext.

## Decision log (reasoning required)

| Date       | Decision                                                                               | Reasoning                                                                                                                                                                                                              | Alternatives rejected (and why)                                                                                                                     |
| ---------- | -------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-26 | Cut as the missing Phase-0 rows-and-flows ticket, gated on TKT-153 + TKT-154 + ADR-007 | 02:17 review proved no CRUD/saga ticket exists and TKT-125 Phase 3 testability waits on it; schema leg is done (154) and query leg is the only unmerged build (153), so both are named deps rather than re-solved here | Fold into TKT-125 (rejected: 125 owns key columns, engine owns rows/flows — mixing them re-creates the layer violation the interface framing ended) |
| 2026-09-26 | Plaintext-PII flow first, encryption layered later                                     | TKT-125 Phase 0 testability criterion ("booking flow works with plaintext PII"); sequencing already decided at TKT-125:140 and reaffirmed by the 02:17 review                                                          | Encrypt inside this ticket (rejected: drags ADR-026-gated crypto onto the engine critical path)                                                     |
| 2026-09-26 | No saga design in this ticket; ADR-007 §2/§3 normative                                 | State machine and workflow design are accepted ADR content; re-deciding them here forks the authority                                                                                                                  | Redefine states/timeouts here (rejected: ADR-007 §2.3/§2.4 already accepted)                                                                        |

## Acceptance criteria

- [ ] Booking create endpoint persists a `PENDING` booking with idempotency-key dedupe (repeat create returns the original, no duplicate row).
- [ ] Payment-signal seam transitions `PENDING → HELD`; provider confirm `HELD → CONFIRMED`; reject `HELD → RELEASED`; expiry timer `PENDING/HELD → EXPIRED` with slot release.
- [ ] Illegal transitions rejected (e.g. confirm a `PENDING`/`EXPIRED` booking) with regression tests.
- [ ] Concurrent holds on the same slot resolve to exactly one booking (loser compensates cleanly, no orphan hold).
- [ ] Endpoints enforce the TKT-145 writer matrix (consumer/provider/platform views differ; cross-tenant → 403 + denial audit).
- [ ] `go test` green on touched `internal/` packages with ≥60% coverage on each; `go vet ./...` clean; code merged.
- [ ] No PII-crypto code in this slice (ciphertext columns untouched; handoff note to TKT-125 Phase 3 recorded in the ticket on close).

## Verification

<Commands run and their evidence — run per the repo QA gate before close: `go test ./... -coverprofile=coverage.out` (+ `go tool cover`, ≥60% touched `internal/`), `go vet ./...` clean. Full-suite red must be proven pre-existing via stash/revert proof.>

## Risks / open questions

- TKT-153 unmerged: slot-availability source may shift under this build — coordinate, do not fork its query logic.
- Payment-signal seam vs TKT-156a dev-fake port boundary needs a one-line contract pin at build time (who emits `payment_received`).
- Timeout configurability (§2.4 org/platform knobs) vs hardcoded defaults — pin at build, record in the decision log.
