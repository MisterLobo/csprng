# Ticket: Availability DDL build

- **Type:** feature
- **Tags:** database, backend
- **Status:** open (handoff: TKT-142 done; gated on timeout ruling for seeds beyond the §7 literal)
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
  - Migration SQL (up/down) for absent tables/columns per TKT-142 R1–R8 (org_id already ruled dropped — join via providers.org_id, no column).
  - `name TEXT NOT NULL` display-only column on `availability_blocks` (required human label, e.g. "Monday AM"; length-capped 1–120; provider-visible only, never consumer-facing, never a matching key). Greenfield table so NOT NULL is free; retirement backfill (TKT-142 R5) synthesizes names from source schedule names/day-times.
  - Model sync + template entries for the normative shape.
  - Review against ADR-003 tenant-schema pattern.
- Out of scope / non-goals:
  - Engine behavior changes (conflict detection, timers — untouched).
  - Policy _values_ (TKT-103).

## Plan

1. Define/extend Bun models from the TKT-142 requirements; register in `TenantModels()`; generate migration SQL via `migrate diff` (never hand-written); every file carries a WHY comment + matching `.down.sql`.
2. Sync models + template entries; run the TKT-148 gate input check.
3. Review + apply migrations per tenant-schema runbook (`EnsureTenantSchema`; dev AutoMigrate never touches repo `migrations/`).

## Decision log (reasoning required)

| Date       | Decision                                              | Reasoning                                                                                                                                                                                                                                               | Alternatives rejected (and why)                                                                                                                 |
| ---------- | ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-142 design                | Design/build split keeps the normative decision reviewable ahead of DDL blast radius                                                                                                                                                                    | Single design+build ticket (rejected: schema rollout needs separate gate)                                                                       |
| 2026-09-23 | Wire migration-policy compliance into Plan + ACs      | User direction + canonical rule (AGENTS.md): implementation must honor Go-first chain via ticket ACs, not just reference the policy doc                                                                                                                 | Policy-by-reference only (rejected: ACs are what gates enforce)                                                                                 |
| 2026-09-23 | Add display-only `name` column on availability_blocks | User direction: provider console (155a) needs human-readable block labels; nullable + length-capped + provider-visible-only keeps it out of matching logic, indexes, and consumer surfaces (same provider-private precedent as override `reason`)       | Consumer-visible names (rejected: free-text PII leak + unlinkability surface); matching/indexing on name (rejected: names are labels, not keys) |
| 2026-09-23 | `name` is NOT NULL (required, not nullable)           | User direction: every block carries a human label — unnamed blocks are a console UX failure mode (undifferentiated rows); greenfield table makes NOT NULL free; backfill synthesizes from schedule names/day-times so retirement path also satisfies it | Nullable with application default (rejected: two sources of default text diverge; constraint enforces the invariant at the boundary)            |

## Acceptance criteria

- [ ] Migration SQL (up/down) applied and reviewed against ADR-003 tenant-schema pattern.
- [ ] Migration-policy chain honored per `docs/architecture/migration-policy.md` §1: Bun models → `TenantModels()` → `migrate diff` SQL (never hand-written) → model + SQL in the same commit.
- [ ] Model fields ≡ SQL columns exactly (zero drift); tenant tables via `EnsureTenantSchema`; WHY comment + `.down.sql` on every file.
- [ ] Models + template entries synced; no drift per TKT-148 gate input.
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [ ] `go vet ./...` reports no issues; code merged.

## Verification

Not yet run.

## Risks / open questions

- Tenant-schema migration blast radius (per-tenant DDL rollout needs a runbook).
- TKT-106h draft churn may require a follow-up sync.
