# Ticket: Migration runner safety — mark-on-success, rewrite budgeting, executable chain

- **Type:** bugfix
- **Tags:** devops, database
- **Status:** draft
- **Responsible agent:** devops-deploy
- **Created:** 2026-09-25
- **Blocks:** TKT-154 (a data-converting migration must not be able to record itself applied after failing)
- **Related:** TKT-149 (recorded the `migrate diff` tooling gap + non-executable `public.tenant_template` names), TKT-173 (per-tenant rollout), TKT-172 (no CI — nothing would catch this)
- **Linked sessions:** `docs/sessions/2026-09-25.md`

## Goal

The migration runner records a migration applied only after its statements succeed, budgets lock/rewrite time explicitly, and can execute a fresh chain end to end — so a failed data migration can never leave a false "applied" ledger.

## Background / context

TKT-154's QA review found the runner is unsafe for data-converting migrations:

- The CLI does not enable mark-on-success (`cmd/migrate/migrate.go:134-137`), and Bun v1.2.18 marks a migration applied **before** `Up` runs (`migrate/migrator.go:211-233`). A conversion that fails partway can therefore leave a ledger claiming success.
- `000001`/`000017` still use non-executable `public.tenant_template.*` three-part names; TKT-149 confirmed PostgreSQL rejects them. The new `ddlparity` comparator normalizes those spellings, which **masks** the blocker instead of fixing it, so a fresh chain still cannot run.
- Direct `ALTER ... TYPE UUID USING` rewrites tables and rebuilds indexes under `ACCESS EXCLUSIVE`. `lock_timeout` bounds waiting for the lock, not how long the rewrite holds it, and nine rewrites can exceed a 5-minute cumulative budget.

None of this is caught today because there is no CI (TKT-172) and no `buf`/migration job runs anywhere.

## Scope

- In scope:
  - Enable mark-on-success (or an equivalent two-phase ledger) so a failed migration is not recorded as applied; prove with a deliberately failing migration.
  - Make a fresh chain executable: fix or explicitly quarantine the `000001`/`000017` three-part-name defect, and stop the comparator from normalizing a known-broken spelling into apparent validity.
  - Explicit rewrite/lock budgeting for `ALTER ... TYPE` migrations: per-statement lock timeout, a documented cumulative budget, and a documented abort-and-resume path.
  - `migrate diff` capability (still `unknown command "diff"`), or a recorded decision to keep the render-and-transcribe interim chain — with the tradeoff written down either way.
- Out of scope / non-goals:
  - Applying TKT-154's convergence to tenants (TKT-173 owns rollout).
  - Bun tag support for CHECK/index (a tooling workaround question, not a runner fix).
  - Any production migration run.

## Plan

1. Fix mark-on-success and prove the failure case leaves a clean ledger.
2. Decide and implement the three-part-name resolution; remove the comparator's masking normalization.
3. Add rewrite/lock budgeting with per-migration budget declarations.
4. Prove a fresh chain applies and rolls back on a scratch database end to end.

## Decision log (reasoning required)

| Date       | Decision                                                              | Reasoning                                                                                                                                                | Alternatives rejected (and why)                                                                                           |
| ---------- | --------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-25 | Cut as a runner fix, blocking TKT-154                                 | A false "applied" ledger on a data conversion is unrecoverable without manual ledger surgery; this is runner behavior, independent of any one migration. | Fold into TKT-154 (rejected: a different owner and risk class; would let a patch ticket rewrite migration infrastructure) |
| 2026-09-25 | The comparator's normalization of broken spellings is itself a defect | It converts a known-execution failure into an apparently-passing gate — the exact class of false-green this repo keeps hitting.                          | Leave the normalization for compatibility (rejected: it hides a blocker rather than recording it)                         |

## Acceptance criteria

- [ ] A migration whose statements fail is NOT recorded as applied; proven by a test using a deliberately failing migration.
- [ ] A fresh chain applies end to end on a scratch database (or every unfixable step is explicitly quarantined with a recorded reason and no false green).
- [ ] `ALTER ... TYPE`-style migrations declare and enforce a lock/rewrite budget with a documented abort-and-resume path.
- [ ] `migrate diff` exists, or the render-and-transcribe interim chain is recorded as a deliberate, reviewed decision with its cost stated.
- [ ] `go test` green on touched packages ≥60%; `go vet` clean (run directly — `core:test` is `nx:noop`).

## Verification

Not yet run.

## Risks / open questions

- Changing mark-on-success semantics may surface migrations that were previously recorded as applied without having succeeded — audit the ledger before flipping.
- Fixing `000001`/`000017` spelling changes migration history; tenants that already ran them under a different path may need reconciliation.
- Depends on TKT-172 for the CI gate that would have caught this.
