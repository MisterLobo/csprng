# Ticket: Query hardening build

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-api
- **Created:** 2026-09-22
- **Depends on:** TKT-147 (design: rate-limit + cap + authZ + export-refusal rules, which needs TKT-142)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

The availability query endpoint enforces the TKT-147 rules — rate limits, server-side pagination caps, caller authZ, and bulk-export refusal — proven by adversarial tests.

## Background / context

TKT-147 (design-only) specifies rate-limit dimensions, pagination caps incl. the 30-day ceiling, caller authZ views, and export-refusal shapes. This ticket implements them in the query handler(s). Related: ADR-007 §1.2/§4, TKT-142 (schema).

## Scope

- In scope:
  - Rate limiting (per caller + per provider target).
  - Server-side pagination caps; 30-day ceiling regardless of request params.
  - Caller authZ (consumer/provider/platform views) + explicit bulk-export refusal.
  - Adversarial tests (limits, caps, authZ, export refusal).
- Out of scope / non-goals:
  - Slot-generation caching (Valkey row, ADR-007 Deferred).
  - Result ranking/relevance (TKT-106c).

## Plan

1. Implement rate limiting + pagination caps + caller authZ checks.
2. Implement bulk-export refusal guard.
3. Cover with tests incl. adversarial parameter combinations.

## Handoff from TKT-147 (design 2026-09-23 — normative input, code lives here)

Rule spec: `docs/tickets/TKT-147-availability-query-hardening.md` §§2–5
(L1–L5 rate limits incl. fail-closed 429 `RATE_LIMIT_UNAVAILABLE`;
P1–P6 pagination caps incl. 30-day ceiling; A1–A7 authZ matrix;
E1–E6 export-refusal shapes + ADV-1–ADV-6 adversarial analysis).
Enforcement points are NEW (no handler exists yet — §1 absence proof):
create `internal/availability/query.go` (or equivalent), reuse
`bookingconfig.ShapeFeedForConsumer` for reason-stripping, Valkey counters per
ADR-023 key family. Required test list (executable, from TKT-147 §6):
NT-Q1–Q5 (limits incl. L2 isolation + anon precedence), NT-Q6–Q9
(caps incl. `WINDOW_TOO_WIDE`/`PAGE_TOO_LARGE`/`UNKNOWN_PARAM` +
past-start clamp flag), NT-Q10 (matrix incl. provider-other bookable-only
200 + zero-hit `reason|name|status` scan), NT-Q11–Q15 (fail-closed,
ADV-1 precedence, ADV-3 sweep bound, ADV-5 empty-past, shape fixture).
Threshold values stay PROPOSED-pending-product — do not retune silently;
record any change in this ticket's decision log.

## Decision log (reasoning required)

| Date       | Decision                               | Reasoning                                                               | Alternatives rejected (and why)                       |
| ---------- | -------------------------------------- | ----------------------------------------------------------------------- | ----------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-147 design | Server-side guards need code + adversarial tests gated on the rule spec | Client-only pagination (rejected: trivially bypassed) |

## Acceptance criteria

- [ ] Rate limit enforced (caller + target); pagination caps + 30-day ceiling hold against adversarial params.
- [ ] AuthZ views differ correctly; bulk-export-shaped request refused with regression test.
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [ ] `go vet ./...` reports no issues; code merged.

## Verification

Not yet run.

## Risks / open questions

- Over-tight limits could degrade legitimate browsing; needs product input on ceilings.
- Rate-limit store (Valkey) fail-open/closed choice must be stated explicitly.
