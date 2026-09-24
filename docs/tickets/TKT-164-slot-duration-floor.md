# Ticket: `slot_duration_minutes` floor (5-min provider scale bound)

- **Type:** feature
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-24
- **Related:** TKT-103 (values engine — owns policy values), TKT-147 §3 scale note, TKT-153 NT-Q17 (load-test recording)
- **Linked sessions:** `docs/sessions/2026-09-24.md`

## Goal

A minimum `slot_duration_minutes` is set (or consciously declined with product sign-off), bounding worst-case rows per 30-day query window so TKT-153's pagination caps and rate limits hold against 5-minute-duration providers.

## Background / context

TKT-147 §3 scale note: 8 slots/day/provider at 60-min defaults ≈ 240 rows per full 30-day window, but a 5-min-duration provider yields ~10× that — still bounded by P2 pages × L2 rate, but the worst-case rows/sec was never measured. Duration values are TKT-103-adjacent values territory, so this ticket sets only the floor, not the value set. TKT-153 NT-Q17 must load-test L1 generation cost for 5-min providers and record worst-case rows/sec — that test needs this floor to exist first (or to prove it is unnecessary).

## Scope

- In scope:
  - Floor value decision with product input + reasoning recorded.
  - Enforcement point (config validation and/or generation guard) + negative test.
  - Worst-case rows/sec measurement feeding TKT-153 NT-Q17.
- Out of scope / non-goals:
  - Policy _values_ beyond the floor (TKT-103).
  - Slot-generation caching (ADR-007 Deferred).

## Plan

1. Measure generation cost for 5-min-duration providers; propose floor with product.
2. Enforce + test; record rows/sec table for TKT-153 NT-Q17.

## Decision log (reasoning required)

| Date       | Decision                                            | Reasoning                                                                                                                        | Alternatives rejected (and why)                                               |
| ---------- | --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| 2026-09-24 | Cut as TKT-103-adjacent floor ticket per TKT-147 §3 | The scale risk is a values decision owned near TKT-103, but TKT-153 acceptance (NT-Q17) needs it first — a small ticket unblocks | Fold into TKT-153 (rejected: values decisions need product, not query-handle) |

## Acceptance criteria

- [ ] Floor set (or declined with product sign-off recorded); enforcement + negative test green.
- [ ] Worst-case rows/sec table delivered to TKT-153 NT-Q17.
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages; `go vet ./...` clean; code merged.

## Verification

Not yet run.

## Risks / open questions

- Floor too high constrains legitimate short-appointment verticals; needs product input, not engineering fiat.
