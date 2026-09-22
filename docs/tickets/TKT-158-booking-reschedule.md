# Ticket: Booking reschedule (one-time move, last engine phase)

- **Type:** feature
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-23
- **Depends on:** ADR-007 flow stable (Phase 0+); TKT-156b payment rails (price-difference settlement); TKT-143 event family (move-link emitter); timeout ruling (rebook grace values)
- **Sequencing:** LAST engine phase — after core flow, blinding, and payment rails exist. Split into design/build at kickoff if scope warrants.
- **Linked sessions:** `docs/sessions/2026-09-23.md`

## Goal

A confirmed booking moves to a new slot atomically, at most once: select from free slots → price difference settled → provider re-approval (or auto-accept) → old slot released. After the move is consumed, only attend or cancel remain.

## Background / context

Cancel and rebook are separate flows with individual grace clocks (user direction 2026-09-23). Cancel alone forces two transactions (lose old slot before securing new, double payment hold, severed audit) — the failure mode this ticket removes for exactly one move per booking.

## Scope

- In scope:
  - Rebook flow: free-slot query → selection → atomic swap (hold new first, release old on approval; reject restores original) → HELD-return for provider re-approval (auto-accept short-circuits).
  - One-time flag per booking (`rebooked` consumed marker); post-move terminal options attend/cancel only.
  - Price-difference settlement in the same transaction (capture extra / refund excess via existing rails; equal-price moves free); pre-confirm disclosure of new terms.
  - Tier-clock anchoring: refund tiers anchor to ORIGINAL booking time, never reset on move (anti-gaming).
  - Approval-window validation at selection (new `slot_start` must clear provider approval latency).
  - Audit move-link (old slot → new slot, actor, timestamp, price delta) in the TKT-143 event family.
  - Negative tests: second move refused; move into held slot refused; tier-reset gaming refused; reject-restores-original.
- Out of scope / non-goals:
  - Group/multi-party moves (deferred per A7).
  - Cancel flow itself (designed; separate).
  - Provisional/guest moves (enrolled CONFIRMED bookings only).

## Plan

1. backend-lead: specify transitions (CONFIRMED → HELD(new slot) → CONFIRMED / rollback), price-diff settlement wiring, move-link event.
2. backend-lead: implement swap with CAS both sides + one-time flag + tier anchoring + approval-window validation.
3. backend-testing/backend-qa: gates per repo rules; race tests (two moves into one slot — one wins).
4. Split into design/build at kickoff if scope grows beyond one ticket.

## Decision log (reasoning required)

| Date       | Decision                                                     | Reasoning                                                                                                                                                                                                       | Alternatives rejected (and why)                                                                                                                                   |
| ---------- | ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-23 | Adopt rebook as last-phase engine work (not grace extension) | Grace serves indecision, rebook serves plan changes — lengthening holds scales squatting/denial abuse without helping moved plans; tiered-by-commitment windows (not this ticket) price the externality instead | Longer grace instead of rebook (rejected: different job, worse abuse math); cancel+rebook composition (rejected: slot loss mid-flow, double holds, severed audit) |
| 2026-09-23 | Atomic swap + HELD-return + one-time flag + tier anchoring   | Swap avoids stranded/double-held states; HELD-return reuses provider governance without new states; one-time bounds audit/churn; anchoring closes the cancel-after-move refund exploit                          | New states (rejected: forks machine, webhooks, refunds, audit); resettable tiers (rejected: arbitragable within a quarter)                                        |

## Acceptance criteria

- [ ] Free-slot query → select → atomic swap → HELD-return → approve → CONFIRMED, with old slot released exactly once.
- [ ] Second move refused; move into held/reserved slot refused with clean message.
- [ ] Price differences settled in-transaction; pre-confirm disclosure shown.
- [ ] Tier clock anchored to original booking (gaming test: move-then-cancel yields original-tier refund).
- [ ] Provider reject restores original slot and CONFIRMED status.
- [ ] Move-link audit event emitted (old/new slot, actor, delta).
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages; `go vet ./...` clean.

## Verification

Not yet run.

## Risks / open questions

- Timeout ruling + timer-home ruling bound the grace/approval windows this flow needs.
- Auto-accept toggle (provider_settings) must exist before HELD-return can short-circuit.
- Provisional sessions must never reach this flow (enrolled CONFIRMED only — ceiling rule).
