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
