# Ticket: Tenant enumeration + staged type-migration rollout

- **Type:** feature
- **Tags:** database, devops
- **Status:** draft
- **Responsible agent:** database-lead
- **Created:** 2026-09-25
- **Blocks:** TKT-154 (its sweep cannot converge deployed tenants without this)
- **Related:** TKT-148 (convergence rule), TKT-149 (`EnsureTenantSchema` runtime reality), TKT-146 (retention/deletion precedent for per-tenant operations)
- **Linked sessions:** `docs/sessions/2026-09-25.md`

## Goal

A repeatable, observable rollout exists that enumerates every tenant schema, applies a schema migration to each one in a bounded, resumable, per-tenant transaction, and reports per-tenant outcome — so a type convergence can actually reach deployed data instead of only fresh tenants and the template.

## Background / context

TKT-154's QA review found the load-bearing gap: its `000021` migration modifies only `tenant_template`, and `EnsureTenantSchema` is invoked only by provisioning and seed (`provisioner.go:490-504`, `seed/store.go:135-145`). **No code path enumerates existing tenant schemas.** Additionally `CREATE TABLE IF NOT EXISTS` does not add missing columns to an existing table, so new provider columns never reach deployed tenants, and TEXT columns can survive the sweep. The result: the convergence ticket can report "done" while deployed tenants keep TEXT — which is exactly the condition the ticket exists to remove.

This is a missing capability, not a local defect, so it is cut as its own ticket rather than absorbed into TKT-154.

## Scope

- In scope:
  - Enumerate tenant schemas from the authoritative source (`public.tenants` registry and/or `EnsureTenantSchema`'s naming convention) with a bounded, resumable cursor.
  - Per-tenant execution in its own transaction with `lock_timeout`, `statement_timeout`, and explicit per-tenant outcome recording (applied / skipped-already-current / failed-with-reason).
  - A preflight mode that runs the read-only validity/duplicate/orphan checks across ALL tenants and reports a fleet-wide verdict **before** any write — so a fleet with one bad tenant is discovered before rollout, not halfway through.
  - Dry-run mode and a resumable ledger so a partial rollout can continue without re-converting completed tenants.
  - Operator runbook: ordering, abort criteria, per-tenant remediation path, and how to open the backfill ticket when preflight finds violations.
- Out of scope / non-goals:
  - The type rule itself (TKT-148) and its application (TKT-154).
  - The data backfill for any tenant that fails preflight (separate ticket, opened per finding).
  - Migration-runner internals (mark-on-success, rewrite budgeting — separate ticket).
  - Live production rollout of any specific migration.

## Plan

1. Define the tenant source of truth and the per-tenant execution contract (transaction shape, timeouts, outcome vocabulary).
2. Implement enumerate + preflight (read-only) and prove a fleet-wide verdict on the local 12-tenant cluster.
3. Implement apply mode with the resumable ledger; prove on a scratch multi-tenant database.
4. Write the runbook and hand the capability to TKT-154.

## Decision log (reasoning required)

| Date       | Decision                                                     | Reasoning                                                                                                                                                              | Alternatives rejected (and why)                                                                                                           |
| ---------- | ------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-25 | Cut as a standalone capability, blocking TKT-154             | Without enumeration, TKT-154's sweep provably cannot reach deployed tenants; folding a rollout engine into a patch ticket hides that and produces a misleading "done". | Absorb into TKT-154 (rejected: different scope and risk class; a patch that builds a fleet rollout engine misrepresents its blast radius) |
| 2026-09-25 | Fleet-wide read-only preflight is mandatory before any write | A rollout that discovers tenant 11 of 12 is bad after converting 10 has already mutated production for no benefit; the preflight is cheap and the write is not.        | Per-tenant convert-then-validate (rejected: partial-fleet conversion is the worst outcome)                                                |
| 2026-09-25 | Resumable ledger rather than re-run-all                      | Re-running a completed conversion is wasteful and, for non-idempotent steps, risky; a ledger makes fleet rollout observable and restartable.                           | Idempotent re-run (rejected: idempotence is not guaranteed across all step shapes)                                                        |

## Acceptance criteria

- [ ] Every tenant schema in a test cluster is enumerated; the count matches the authoritative registry (no silent skips).
- [ ] Fleet-wide dry-run preflight reports a per-tenant verdict and a fleet summary BEFORE any write; a planted bad tenant is detected with zero mutations elsewhere.
- [ ] Apply mode converts tenants in bounded per-tenant transactions; a failure on tenant N leaves tenants 1..N-1 converted and recorded, and resuming continues at N+1 without redoing completed work.
- [ ] Operator runbook exists with abort criteria and the backfill-ticket path; operator confirmation recorded.
- [ ] `go test` green on touched `internal/` packages with ≥60% coverage; `go vet` clean (run directly — `core:test` is `nx:noop` per TKT-172).

## Verification

Not yet run.

## Risks / open questions

- Per-tenant `ACCESS EXCLUSIVE` rewrites are cumulative across a fleet; needs lock budgeting and an off-peak window policy.
- A tenant mid-session or mid-transaction during rollout needs a defined behavior (defer vs proceed).
- The authoritative tenant list itself is unverified for drift (schemas present on disk but absent from the registry, and vice versa) — decide which source wins before implementation.
