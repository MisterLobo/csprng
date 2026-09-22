# Ticket: Availability schema reconciliation

- **Type:** feature
- **Tags:** database, backend, design
- **Status:** draft
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **Build:** TKT-149-availability-ddl-build (migration SQL, model sync, template entries)

## Goal

One normative availability/settings/policy schema exists for Phase 0, reconciling ADR-007 blocks +
overrides vs TKT-106h instants vs `provider_schedules` JSONB, with a migration path from each
shape and `org_id` resolved per ADR-007 appendix A5 (§7 DDL normative).

## Background / context

The ADR-007 audit (2026-09-22 session) data headline blocks Phase-0 as-built: availability,
settings, and policy DDL is absent from tenant schemas, and three shapes diverge — ADR-007 §1/§7
blocks + overrides, TKT-106h instant rows, `provider_schedules` JSONB. Precise F1–F5 fixes were
proposed with SQL in the audit slices. Co-owner: backend-lead (query/Temporal read paths).
Related: ADR-007 A5, TKT-103 (policy values engine), TKT-106h (factory refresh note in TKT-148).

## Scope

- In scope:
  - Three-way conformance matrix (ADR-007 §1 sketches vs §7 DDL vs 106h vs `provider_schedules`) with file:line evidence.
  - Chosen shape(s) + coexistence rule (what lives where, what is derived, what is forbidden to duplicate).
  - Migration requirements (tables/columns incl. `org_id` resolution) specified; SQL execution lives in TKT-149.
  - `model≡SQL` gate note (hand to TKT-148 for the sweep).
- Out of scope / non-goals:
  - Engine behavior changes (conflict detection, timers — untouched).
  - Policy _values_ (industry defaults live under TKT-103).

## Plan

1. Inventory the three shapes with file:line citations (ADR-007, 106h schema, `provider_schedules`).
2. Decide: single shape vs blocks+overrides canonical with the others derived/forbidden; record why.
3. Specify migration requirements (tables/columns incl. `org_id` resolution) per tenant-schema pattern (ADR-003) — SQL execution in TKT-149.
4. Record `model≡SQL` gate input for TKT-148; hand policy values to TKT-103.

## Decision log (reasoning required)

| Date       | Decision                                                                  | Reasoning                                                                                                                  | Alternatives rejected (and why)                           |
| ---------- | ------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| 2026-09-22 | Cut as draft follow-up of ADR-007 audit; §7 DDL normative per appendix A5 | Audit found DDL absent and shapes diverged; normativity ruling unblocks the choice without reopening the accepted decision | Reopening ADR-007 (rejected: verdict stands, deltas only) |

## Acceptance criteria

- [ ] Conformance matrix covers all three shapes with file:line refs.
- [ ] One normative shape + coexistence rule recorded; `org_id` resolved consistent with A5.
- [ ] Migration requirements specified; SQL execution tracked in TKT-149.
- [ ] No engine behavior change (design doc only; no schema/migration diff here).

## Verification

Not yet run.

## Risks / open questions

- Tenant-schema migration blast radius (per-tenant DDL rollout needs a runbook).
- TKT-106h is still draft — its shape may churn under this ticket; sequence the handshake.
- F1–F5 audit SQL needs re-verification against current tree before merge.
