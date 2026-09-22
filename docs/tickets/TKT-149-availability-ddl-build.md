# Ticket: Availability DDL build

- **Type:** feature
- **Tags:** database, backend
- **Status:** draft
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Depends on:** TKT-142 (design: normative shape + coexistence rule)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

The TKT-142 normative availability/settings/policy shape lands as reviewed migration SQL (up/down) with model sync and template entries, per the ADR-003 tenant-schema pattern.

## Background / context

TKT-142 (design-only) specifies the conformance matrix, chosen shape, coexistence rule, and migration requirements. This ticket executes that design. Related: ADR-007 A5, ADR-003, TKT-103 (policy values), TKT-148 (model≡SQL gate input).

## Scope

- In scope:
  - Migration SQL (up/down) for absent tables/columns incl. `org_id` resolution.
  - Model sync + template entries for the normative shape.
  - Review against ADR-003 tenant-schema pattern.
- Out of scope / non-goals:
  - Engine behavior changes (conflict detection, timers — untouched).
  - Policy _values_ (TKT-103).

## Plan

1. Write migration SQL (up/down) from the TKT-142 requirements.
2. Sync models + template entries; run the TKT-148 gate input check.
3. Review + apply migrations per tenant-schema runbook.

## Decision log (reasoning required)

| Date       | Decision                               | Reasoning                                                                            | Alternatives rejected (and why)                                           |
| ---------- | -------------------------------------- | ------------------------------------------------------------------------------------ | ------------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-142 design | Design/build split keeps the normative decision reviewable ahead of DDL blast radius | Single design+build ticket (rejected: schema rollout needs separate gate) |

## Acceptance criteria

- [ ] Migration SQL (up/down) applied and reviewed against ADR-003 tenant-schema pattern.
- [ ] Models + template entries synced; no drift per TKT-148 gate input.
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [ ] `go vet ./...` reports no issues; code merged.

## Verification

Not yet run.

## Risks / open questions

- Tenant-schema migration blast radius (per-tenant DDL rollout needs a runbook).
- TKT-106h draft churn may require a follow-up sync.
