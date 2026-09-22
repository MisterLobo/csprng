# Ticket: Availability query hardening

- **Type:** feature
- **Tags:** backend, security, design
- **Status:** open (handoff: TKT-142 done)
- **Responsible agent:** backend-api
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **Depends on:** TKT-142 (availability schema shape)
- **Build:** TKT-153-query-hardening-build (rate limits, caps, authZ, export refusal + tests)

## Goal

The availability query endpoint is hardened against enumeration and scraping: rate-limited,
paginated with server-enforced caps, authZ-checked per caller, and incapable of bulk export —
while legitimate consumer/provider flows are unaffected.

## Background / context

ADR-007 §1.2 generates up to 30 days of slots per query with no stated rate limit, pagination
cap, caller authZ, or export guard — an enumeration/scraping surface over provider schedules.
Related: ADR-007 §1.2/§4, TKT-147 owns this hardening; TKT-142 owns the underlying schema.

## Scope

- In scope:
  - Rate limit on availability queries (per caller + per provider target).
  - Pagination caps: server-enforced max window/page; the 30-day ceiling enforced server-side regardless of request params.
  - Caller authZ: consumers see only bookable slots; providers see their own schedules; platform role scoped.
  - No bulk export: no parameter combination yields the full schedule database; export-shaped access explicitly refused (specified here; enforced in TKT-153).
  - Test requirements: limit/pagination/authZ/export-refusal coverage (tests in TKT-153).
- Out of scope / non-goals:
  - Slot-generation caching (Valkey row, ADR-007 Deferred).
  - Result ranking/relevance (search pipeline, TKT-106c).

## Plan

1. Map the current query handler(s) and parameters; document the export-capable combinations.
2. Specify rate limiting + server-side pagination caps + caller authZ checks — implementation in TKT-153.
3. Specify explicit bulk-export refusal (request-shape guard, not just obscurity) — implementation in TKT-153.
4. Specify test coverage incl. adversarial parameter combinations — tests in TKT-153.

## Decision log (reasoning required)

| Date       | Decision                                                                | Reasoning                                                                                                  | Alternatives rejected (and why)                                                   |
| ---------- | ----------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft under backend-api; server-side guards, not client promises | Query hardening is API validation/shape design — the API agent's domain; client-side limits are bypassable | Client-only pagination (rejected: trivially bypassed, gives no export protection) |

## Acceptance criteria

- [ ] Rate-limit, pagination-cap, authZ-matrix, and export-refusal rules specified (thresholds + shapes recorded).
- [ ] Rate-limit enforcement, caps, authZ, and export-refusal tests tracked in TKT-153 (no handler code diff here).

## Verification

Not yet run.

## Risks / open questions

- Over-tight limits could degrade legitimate browsing (date-range pickers); needs product input on ceilings.
- Rate-limit state store (Valkey) adds an infra dependency to the read path — note fail-open/closed choice explicitly.
