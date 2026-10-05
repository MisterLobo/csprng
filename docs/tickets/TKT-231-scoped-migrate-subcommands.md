# Ticket: Scoped migration subcommands — `one` / `up-to`, flag fix, 000014 disposition

- **Type:** bugfix / feature
- **Priority:** P2
- **Tags:** backend, database, dev-tooling
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-06
- **Linked sessions:** `docs/sessions/2026-10-06.md`
- **Parent:** `docs/tickets/TKT-026-bun-migration-runner.md` (migration CLI lifecycle owner)
- **Depends:** none (blocks TKT-218c promotion evidence path)

## Goal

The migration CLI can apply a single named migration (or a prefix) with ledger-recorded evidence, the `--migrations-dir` flag actually scopes subcommands, and the untracked `000014_pii_column_cleanup` has a recorded disposition — so an operator can produce "000027 applied" evidence honestly instead of working around silently-broken scoping.

## Background / context

TKT-192's decision log (2026-09-30 row) records the defect: `cmd/migrate/migrate.go:110` reads `--migrations-dir` off the root's persistent flags, which the subcommand's own `PersistentFlags()` does not hold — the flag is silently ignored and the runner falls back to `./migrations` relative to the working directory. A sentinel-directory probe proved a scoped invocation applied all 27, not the prefix. The only working route is the `CSPRNG_MIGRATIONS_DIR` env var. Additionally, `apps/core/migrations/000014_pii_column_cleanup.{up,down}.sql` exists on disk but is untracked, so the committed chain (26 files at HEAD) and the on-disk chain (27 files) disagree; dev's `bun_migrations` ledger tops out at id 20 (2026-09-26), i.e. behind both. TKT-218c's stop line requires "000027 applied on target" evidence; the only way to produce it today is the env-var route plus trusting the cwd — both footguns.

## Scope

- In scope:
  - Fix subcommand flag resolution so `--migrations-dir` (and `CSPRNG_MIGRATIONS_DIR`) are honored by `up`, `down`, `fresh`, `status`, and the new subcommands.
  - Add `migrate one <name>`: apply exactly the named migration through the same `Migrator` path as `up`, refuse unless it is the next pending migration (ordered guard), and record the same `bun_migrations` row `up` would.
  - Add `migrate up-to <name>`: apply pending migrations in file order, stopping after the named one, ledger-recorded, same ordering guarantee.
  - Record a disposition for `000014_pii_column_cleanup`: land it (commit + ledger) or drop it, with the reason in this ticket's Decision log; chain(HEAD) must equal the on-disk chain afterward.
  - Scratch-venue test (pattern: TKT-192's ephemeral PostgreSQL cluster, NOSUPERUSER role, `CSPRNG_MIGRATIONS_DIR`-scoped sentinel directory) proving a scoped run cannot leak into the full chain.
- Out of scope / non-goals:
  - A `migrate sql <file>` raw-SQL path — rejected: off-ledger, forks the evidence chain, re-runs on next `up`.
  - Applying 000027 itself to dev or prod (that is TKT-218c/operator work; this ticket only makes the tooling honest).
  - Changing `migrate diff` availability (TKT-154, closed).

## Prerequisites

- WHAT infra: local Go toolchain plus a scratch PostgreSQL cluster (the TKT-192 pattern, port/datadir under `/tmp/opencode`).
- WHO provisions it: implementer lane, disposable per run.
- STOP LINE: no ticket work requires the durable cluster (5432) or the `csprngtest` venue; scratch only. Never hand-apply SQL to dev.

## Plan

1. backend-dev: fix flag resolution in `cmd/migrate` (subcommand flags + persistent flags merged); add the sentinel test first, watch it fail, then make it pass.
2. backend-dev: add `one` and `up-to` subcommands via the shared `Migrator` path with the next-pending-only guard; ledger rows identical to `up`.
3. backend-dev: disposition `000014` (land or drop) with reasoning recorded below; verify chain == HEAD == ledger coverage in the scratch run.
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | Add ledger-recorded `one`/`up-to` instead of a raw SQL subcommand | The operator need is "apply only this migration with evidence" — a raw path executes SQL with no `bun_migrations` row, so the next `up` re-runs it and TKT-218c's ledger-position AC is unverifiable | `migrate sql <file>` (rejected: off-ledger evidence fork); documenting the env-var workaround (rejected: the workaround applied 27-not-prefix once already, TKT-192:177) |
| 2026-10-06 | `one` refuses unless the file is the next pending migration | Scoped application without ordering enforcement is just `up` with extra steps — skipping the intervening files would make "000027 applied" mean a chain nobody ran | Allow any-pending target (rejected: breaks the ordering invariant the ledger and the post-erasure assertions assume) |
| 2026-10-06 | Fix flag parsing rather than deprecating `--migrations-dir` | The defect is silent scope-widening; deprecating keeps the footgun alive for any caller that still passes it | Deprecate-only (rejected: a deprecation warning still applies the full chain — the harm happens before the warning is read) |

## Acceptance criteria

- [ ] `--migrations-dir` scopes `up`/`down`/`fresh`/`status` correctly — pass bar: scratch run with a 27-file directory and a `--migrations-dir` pointing at a 1-file sentinel prefix applies exactly the sentinel migration and creates no others; exit 0, output pasted.
- [ ] `migrate one <name>` applies exactly one named migration through the shared migrator — pass bar: scratch run applies the second migration by name, ledger shows one new row, named file reported applied, no third file touched.
- [ ] `migrate one <name>` refuses a non-next migration — pass bar: scratch run naming the third migration while the second is pending exits non-zero with an ordering-refuse message, zero ledger rows added.
- [ ] `migrate up-to <name>` stops after the named file — pass bar: scratch run applies files 1..N for N<27 and reports N applied, ledger rows == N.
- [ ] `000014_pii_column_cleanup` disposition recorded and chain consistent — pass bar: `git ls-files apps/core/migrations` count, on-disk count, and scratch `bun_migrations` max id agree; disposition row appended above.
- [ ] QA gate green with coverage recorded — pass bar: `go test ./... -coverprofile=coverage.out` exit 0 with `internal/` coverage at or above 60%, `go vet ./...` exit 0, both pasted in `## Audit`.
- [ ] Doc-integrity gate green as the final gate — pass bar: `node scripts/gate-doc-integrity.mjs` exit 0 with zero REGRESSION findings on this ticket, pasted in `## Audit`.

## Verification

Not yet run.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-06 | Supervisor | Cut (author/cutter) | Ticket cut from TEMPLATE.md; backend-dev implement, testing plus QA gate, backend-lead closes — pending |
| — | backend-testing | QA gate: `go test ./... -coverprofile=coverage.out` | pending |
| — | backend-qa | Static gate: `go vet ./...` | pending |
| — | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| — | backend-lead | Close verdict + commits | pending |

## Risks / open questions

- The scratch-venue suite pattern lives in TKT-192's slice-2 notes; reuse it rather than inventing a new one (avoids venue skew between lanes).
- `bun_migrations.name` is synthesized (`<timestamp>_public_auto`) — the `one`/`up-to` guard must match by *file order in the directory*, not by ledger name, or it will refuse everything. Flagging this as the most likely implementation bug.
- Dev's ledger is at id 20 with 27 on-disk files; no dev-chain reconciliation is attempted here — that is operator work under TKT-218c.
