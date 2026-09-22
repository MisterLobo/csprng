# Ticket: PK sweep execution

- **Type:** patch
- **Tags:** database, backend
- **Status:** draft
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Depends on:** TKT-148 (design: convergence rule + gate definition, which needs TKT-142)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

PK/FK types converge on the TKT-148 rule across booking, availability, `provider_schedules`, and template tables, with the `model≡SQL` gate wired to prevent re-drift.

## Background / context

TKT-148 (design-only, patch) specifies the type inventory, convergence rule, `provider_schedules`/template sync plan, 106h factory checklist, and gate definition. This ticket applies the changes. Related: ADR-007 §7, TKT-106h, TKT-142 (shape).

## Scope

- In scope:
  - PK/FK type changes per the convergence rule.
  - `provider_schedules`/template sync + 106h factory refresh.
  - `model≡SQL` gate wiring (automated check or manual gate with owner).
- Out of scope / non-goals:
  - Shape choice itself (TKT-142).
  - Heavy data-backfill execution (separate migration ticket if needed).

## Plan

1. Apply type changes + sync `provider_schedules`/template definitions.
2. Refresh-note the 106h factories per the checklist.
3. Wire the `model≡SQL` gate; verify zero violations.

## Decision log (reasoning required)

| Date       | Decision                                     | Reasoning                                                                           | Alternatives rejected (and why)                           |
| ---------- | -------------------------------------------- | ----------------------------------------------------------------------------------- | --------------------------------------------------------- |
| 2026-09-22 | Cut as patch build split from TKT-148 design | Type convergence must wait for the TKT-142 shape; patch scope keeps it review-light | Converging before the shape lands (rejected: rework risk) |

## Acceptance criteria

- [ ] Inventory shows zero violations post-sweep; 106h factory refresh filed.
- [ ] `model≡SQL` gate wired (or manual gate with owner) and passing.
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [ ] `go vet ./...` reports no issues; code merged.

## Verification

Not yet run.

## Risks / open questions

- TEXT→UUID (or reverse) alters existing columns — migration-safety callout if live data exists.
- If TKT-142 stalls, this stalls with it; consider a time-boxed interim rule.
