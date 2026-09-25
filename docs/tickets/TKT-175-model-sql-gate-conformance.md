# Ticket: `model≡SQL` gate conformance — live catalog + type-rule allowlist

- **Type:** feature
- **Tags:** database, backend
- **Status:** draft
- **Responsible agent:** database-lead
- **Created:** 2026-09-25
- **Blocks:** TKT-154 AC3 (the gate is specified to prevent re-drift, but today verifies parity only)
- **Related:** TKT-148 (the convergence rule the gate must enforce), TKT-154 (`internal/testutil/ddpality`), TKT-172 (no CI — a Go gate that never runs protects nothing)
- **Linked sessions:** `docs/sessions/2026-09-25.md`

## Goal

The model≡SQL gate fails not only on model/SQL divergence but on **violation of the TKT-148 type rule itself**, and verifies against a live catalog rather than parsed text — so a table cannot be converted back to TEXT on both sides and still pass.

## Background / context

TKT-154's QA review found the gate verifies **parity, not conformance**:

- Both sides can be changed to TEXT/VARCHAR together and the comparator still passes — it checks that model and SQL agree, never that they obey the convergence rule (entity PK/FK → UUID; detached natural keys → TEXT).
- It compares parsed text from migration files, not a live catalog, and hard-codes the migration list. It ignores indexes and CHECK shape.
- FK parity is effectively vacuous: Bun supplies no model FK metadata and current migrations declare no enforced `FOREIGN KEY`, so the FK comparison has nothing to compare.
- Default casts are normalized away, so a default that would fail at runtime can pass the gate.

TKT-148's design explicitly framed the gate as the mechanism that prevents re-drift. As implemented it cannot fulfill that role.

## Scope

- In scope:
  - Derive an allowlist from the TKT-148 rule and assert it in the gate: every registered tenant-model column is either (a) a UUID entity PK/FK or (b) an explicitly-tagged `type:text` natural key. A model field that is neither fails.
  - Assert declared FKs where they exist, and fail explicitly (not vacuously) when a model declares no FK metadata for a table whose SQL does.
  - Compare against a live catalog when a database is available (`EnsureTenantSchema`-materialized schema), falling back to the migration-text comparison only when `DATABASE_URL` is unset — and labeling which mode ran.
  - Cover index and CHECK presence/shape, not just table/column presence.
  - Stop normalizing away default casts; a default that cannot execute against its column type fails.
  - Remove hard-coded migration filenames; derive the comparison set from the migrations directory.
- Out of scope / non-goals:
  - The convergence rule itself (TKT-148).
  - Executing any migration (TKT-154 / TKT-173).
  - Replacing the runner or CI wiring (TKT-174 / TKT-172) — but note this gate is only protective once TKT-172 makes it run.

## Plan

1. Encode the TKT-148 rule as an explicit allowlist assertion and prove it fails when a UUID entity FK is changed to TEXT on both sides.
2. Add live-catalog comparison mode; prove both modes agree on a converged scratch schema.
3. Add index/CHECK coverage and stop default-cast normalization.
4. De-hardcode the migration set.

## Decision log (reasoning required)

| Date       | Decision                                                                | Reasoning                                                                                                                                                                                   | Alternatives rejected (and why)                                                                            |
| ---------- | ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| 2026-09-25 | Split from TKT-154 rather than fixed inside it                          | TKT-154 is a patch applying a migration; this is a durable gate capability that must outlive it and outlive the ticket. TKT-154's AC3 stays open until the gate actually enforces the rule. | Absorb into TKT-154 (rejected: the gate would be scoped to one migration and the rule would go unenforced) |
| 2026-09-25 | Live-catalog mode is primary, migration-text mode is a labeled fallback | Parsed migration text can be internally consistent and still not match what a database actually contains; a gate that trusts text alone is a documentation check, not a drift gate.         | Text-only (rejected: cannot catch runtime drift or normalization differences)                              |

## Acceptance criteria

- [ ] A UUID entity PK/FK converted to TEXT on BOTH model and SQL fails the gate (the exact bypass QA demonstrated).
- [ ] Every registered tenant-model column is classified as UUID-entity or explicitly-tagged TEXT; unclassified fails.
- [ ] Live-catalog mode compared against migration-text mode on a converged scratch schema; the gate reports which mode ran.
- [ ] Index and CHECK presence/shape are compared; a default requiring an invalid cast fails instead of being normalized away.
- [ ] Migration set derived from the migrations directory, not hard-coded.
- [ ] `go test` green on the gate package ≥60%; `go vet` clean (run directly — `core:test` is `nx:noop`).

## Verification

Not yet run.

## Risks / open questions

- The gate is inert until TKT-172 gives `core:test` a real executor and CI exists; sequence accordingly or the work ships a check nobody runs (the same trap as the current no-op).
- Live-catalog mode needs a database in the test environment; decide the skip/fail posture when `DATABASE_URL` is unset (fail, or labeled-skip — do not silently pass).
- FK expectations depend on migration history declaring no enforced FKs; decide whether to start enforcing them or record them as intentionally unenforced.
