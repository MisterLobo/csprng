# Ticket: Multiparty-ready schema seams (participants, capacity, per-peer attendance)

- **Type:** feature
- **Tags:** database, backend
- **Status:** draft
- **Responsible agent:** database-lead
- **Created:** 2026-09-23
- **Depends on:** TKT-142 (normative shape; seams must not contradict its decisions)
- **Linked sessions:** `docs/sessions/2026-09-23.md`

## Goal

The booking schema carries multi-party seams while behavior stays 1-1: participants as a 1-N association (N=1 enforced), capacity on availability blocks (default 1), and per-peer attendance/audit — so a future group-vertical ticket extends rather than migrates. Per ADR-007 appendix A7.

## Background / context

Product scope is live 1-1 (`read.txt`); multi-party is deferred, but 1-1-scalar schema (single `consumer_id`, no capacity, no per-peer rows) would force a rewrite the day groups arrive. These three additive, backward-compatible DDL items keep that rewrite from ever being necessary. No behavior change: enforcement stays N=1 everywhere.

## Scope

- In scope:
  - Participants association table (booking ↔ participants with roles), N=1 enforced by constraint; existing `consumer_id`/`provider_id` reads keep working.
  - Capacity column on availability blocks (`max_participants`, default 1, CHECK ≥ 1); matching logic ignores >1 for now.
  - Per-peer attendance columns/rows (present/absent per participant; group-ready, 1-1-inert).
  - Go-first chain per migration policy (models → TenantModels() → migrate diff → same commit); model≡SQL gate per TKT-148 rule.
- Out of scope / non-goals:
  - Any group behavior (splits, multi-party consent, waitlists, DHKE-combine) — deferred per A7.
  - Lifting N=1 enforcement (that ships with the group-vertical ticket, not here).

## Plan

1. database-lead: model the three items against TKT-142 decisions (no contradiction with blocks/overrides/settings shapes).
2. database-lead: migration SQL via `migrate diff` + template sync, same commit as models.
3. backend-qa: constraint tests (N=1 enforced; capacity default; per-peer rows written on 1-1 flow).

## Decision log (reasoning required)

| Date       | Decision                             | Reasoning                                                                                                                                                                                    | Alternatives rejected (and why)                                                                                                  |
| ---------- | ------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-23 | Seams now, groups later (ADR-007 A7) | Additive DDL is cheapest before flow code starts reading tables as 1-1 scalars; behavioral multi-party without a vertical customer is speculative complexity in concurrency-plus-money paths | Scalar-only schema (rejected: guarantees a later rewrite); full group modeling now (rejected: no documented vertical demands it) |

## Acceptance criteria

- [ ] Participants association exists with N=1 enforced; existing reads unaffected.
- [ ] Capacity column present, default 1, ignored beyond 1 by matching logic.
- [ ] Per-peer attendance recorded on 1-1 flows without behavior change.
- [ ] Migration-policy chain honored (models → register → diff → same commit; WHY + down.sql).
- [ ] `go test ./...` passes on touched packages; `go vet ./...` clean.

## Verification

Not yet run.

## Risks / open questions

- TKT-149 DDL sequencing: seams merge cleanly with 149's tables or ride the same migration window — coordinate, don't duplicate.
- Timeout ruling does not touch this ticket (no timer columns here).
