# Ticket: DB schema ERD (Mermaid) + maintenance rule

- **Type:** docs
- **Tags:** database, docs
- **Status:** in-progress
- **Responsible agent:** database-lead
- **Created:** 2026-09-23
- **Linked sessions:** `docs/sessions/2026-09-23.md`

## Goal

A Mermaid erDiagram of the CURRENT database schema lives inline in an md file under `docs/architecture/`, and a maintenance rule guarantees it is updated whenever tables are added or the schema changes.

## Background / context

`docs/architecture/table-schemas.md` (358 lines) is partly aspirational (mentions keycloak*mappings, regions, slots/holds/payments/payouts, provider_embeddings, otel_traces, ind* schemas, ag_catalog — much of which has no Bun model or migration). No ERD exists anywhere (repo grep for erDiagram hits nothing). Ground truth is `apps/core/internal/models/*.go` (PublicModels/TenantModels registrations) + `apps/core/migrations/000001–000019` up.sql. Mermaid-in-markdown has precedent (session-recording.md, overview.md, webrtc-\*.md); TKT-007 established diagram QA is syntax-review only (mmdc unavailable locally).

## Scope

- In scope:
  - ERD of ACTUAL tables only (models + migrations)
  - Mermaid erDiagram inline
  - PK/FK/unique markers
  - Maintenance hook (one line in `docs/architecture/migration-policy.md` Go-first chain + statement in the ERD file itself)
- Out of scope / non-goals:
  - Aspirational tables (exclude, note as planned)
  - Any schema/model/migration code changes
  - Render-CI tooling

## Plan

1. Inventory actual schema (database-modeling, running in parallel).
2. Author ERD file + policy hook (database-doc).
3. Supervisor verifies model≡SQL≡ERD + commits + closes.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                      | Reasoning                                                                                                                                  | Alternatives rejected (and why)               |
| ---------- | ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------- |
| 2026-09-23 | ERD grounded in models+migrations, not table-schemas.md prose | table-schemas.md contains aspirational tables with no model/migration; an ERD drawn from prose would document a schema that does not exist | Rejected: transcribing table-schemas.md as-is |

## Acceptance criteria

- [ ] ERD md file exists with ```mermaid erDiagram covering every table registered in PublicModels()/TenantModels() and migrations 000001–000019.
- [ ] model≡SQL≡ERD cross-check recorded in ticket Verification.
- [ ] Maintenance rule present in BOTH the ERD file and migration-policy.md.
- [ ] Mermaid syntax reviewed (block opens/closes, relationship syntax valid).

## Verification

TBD by owner (fill in at close).

## Risks / open questions

- table-schemas.md drift (prose vs actual).
- mmdc render gate unavailable — syntax review only.
