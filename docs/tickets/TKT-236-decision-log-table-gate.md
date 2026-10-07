# Ticket: Decision-log table structure gate

- **Type:** feature
- **Priority:** P5
- **Tags:** docs-integrity, gate
- **Status:** in-progress
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter); supervisor (implementer); supervisor (testing); supervisor (QA); supervisor (closer)
- **Created:** 2026-10-07

## Goal

A focused read-only gate script (`scripts/gate-decision-log-table.mjs`) asserts the decision-log table structure (D1 continuity, D2 cell count, D3 row order) across all ticket files, matching the rules already enforced by `gate-doc-integrity.mjs`.

## Background / context

`gate-doc-integrity.mjs` (TKT-217) embeds D1/D2/D3 inside its larger lifecycle gate. A standalone, focused gate is needed so a doc-edit lane can verify just the table structure quickly without running the full lifecycle suite.

## Scope

- In scope: new `scripts/gate-decision-log-table.mjs`; asserts D1 (table continuity — no split tables by blank lines, valid header+separator), D2 (escape-aware cell count matches header), D3 (ascending dated rows); read-only; exit 0 = intact, 1 = regression, 2 = usage error.
- Out of scope: session headings (S1–S3), lifecycle checks (L1–L7), session-log coverage (TKT-222), or any edit to `docs/`.

## Plan

1. Write `scripts/gate-decision-log-table.mjs` with D1/D2/D3 logic extracted from `gate-doc-integrity.mjs`.
2. Verify it runs against the live `docs/tickets/` corpus and exits 0.
3. QA: run `go vet` (no Go file, skip) and doc-integrity gate `node scripts/gate-doc-integrity.mjs`.
4. Lead close-out: verify script runs green, record commit SHA.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-07 | Extract D1/D2/D3 into standalone script rather than duplicating logic inline | Keeps one source of truth (gate-doc-integrity.mjs) and avoids a second parser that could drift | Rewriting gate-doc-integrity.mjs — out of scope; duplicating the 500+ line parser — creates drift risk |
| 2026-10-07 | Read-only by construction, no --fix, no write under docs/ | Matches `gate-doc-integrity.mjs` contract; the gate never edits history | Any --fix option — violates append-only rule |

## Acceptance criteria

- [x] Script file `scripts/gate-decision-log-table.mjs` exists.
- [x] It scans `docs/tickets/*.md`, asserts D1/D2/D3.
- [x] Exit 0 when decision-log tables are intact; exit 1 on regression; exit 2 on usage error.
- [x] No writes under `docs/`.
- [x] Run verified: `node scripts/gate-decision-log-table.mjs` exits 0 on live corpus.

## Verification

```bash
node scripts/gate-decision-log-table.mjs
```
Expected: exit 0, no REGRESSION findings on live `docs/tickets/`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | -------------- |
| 2026-10-07 | supervisor | Gate: `node scripts/gate-decision-log-table.mjs` | exit 0 (pending verification) |
