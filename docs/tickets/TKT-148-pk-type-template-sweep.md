# Ticket: PK-type + template-sync sweep

- **Type:** patch
- **Tags:** database, backend, design
- **Status:** open (handoff: TKT-142 done)
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **Build:** TKT-154-pk-sweep-execution (type changes, template sync, model≡SQL gate)

## Goal

PK/FK types converge on one rule across booking, availability, `provider_schedules`, and template
tables; provider-schedule/template definitions are synced; and a `model≡SQL` gate prevents
re-drift — with the TKT-106h factory refresh noted, not silently absorbed.

## Background / context

The ADR-007 audit follow-up flagged UUID-vs-TEXT divergence (`availability_*` UUID PKs vs
`provider_id` TEXT refs, template tables unaligned) and `provider_schedules`/template drift, with
TKT-106h factories at risk of re-diverging after any convergence. Related: ADR-007 §7,
TKT-106h, TKT-142 (normative shape input — this sweep applies the type rule once TKT-142 lands the
shape).

## Scope

- In scope:
  - Type inventory (PK/FK columns across booking/availability/schedule/template tables) + convergence rule (UUID vs TEXT per column class, with reasoning).
  - `provider_schedules`/template sync to the rule (specified here; applied in TKT-154).
  - TKT-106h factory refresh note (explicit checklist so factories match the converged types).
  - `model≡SQL` gate: the check that fails CI (or review) on model/SQL type drift (defined here; wired in TKT-154).
- Out of scope / non-goals:
  - Shape choice itself (TKT-142 decides; this ticket converges types within the chosen shape).
  - Data backfill execution if type changes require it (separate migration ticket if heavy).

## Plan

1. Inventory PK/FK types with file:line; propose the convergence rule.
2. Specify `provider_schedules`/template sync; refresh-note the 106h factories — sync execution in TKT-154.
3. Define the `model≡SQL` gate (automated check or explicit manual gate with owner) — wiring in TKT-154.
4. Sequence after/in parallel with TKT-142; record the dependency explicitly.

## Decision log (reasoning required)

| Date       | Decision                                                  | Reasoning                                                                                                       | Alternatives rejected (and why)                                                       |
| ---------- | --------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft patch, sequenced on TKT-142's shape decision | Type convergence inside an undecided shape risks rework; patch scope (no behavior change) keeps it review-light | Converging types before the shape lands (rejected: shape change could void the sweep) |

## Acceptance criteria

- [ ] Convergence rule recorded with per-class reasoning; inventory shows zero violations post-sweep.
- [ ] `provider_schedules`/template sync specified; 106h factory refresh note filed against TKT-106h; sync execution tracked in TKT-154.
- [ ] `model≡SQL` gate defined (automated check or explicit manual gate with owner); wiring tracked in TKT-154.
- [ ] TKT-142 dependency recorded; no shape decision duplicated here.

## Verification

Not yet run.

## Risks / open questions

- TEXT→UUID (or reverse) alters existing columns — needs a migration-safety callout if any live data exists.
- If TKT-142 stalls, this ticket stalls with it; consider a time-boxed interim rule.
