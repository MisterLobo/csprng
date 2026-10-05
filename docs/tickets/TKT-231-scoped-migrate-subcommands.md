# Ticket: Scoped migration subcommands — `one` / `up-to`, flag fix, 000014 disposition

- **Type:** bugfix / feature
- **Priority:** P2
- **Tags:** backend, database, dev-tooling
- **Status:** in-progress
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
| 2026-10-06 | Fix flag resolution via `cmd.Flags()` (cobra's merged flag set) instead of `cmd.PersistentFlags()` | At Run time cobra's `ParseFlags` → `mergePersistentFlags` folds the root's persistent flags into the subcommand's `Flags()`; the old lookup read the subcommand's *own* persistent set, which never held the root flag, so `--migrations-dir` fell through to `CSPRNG_MIGRATIONS_DIR`/`./migrations` — the TKT-192:177 defect reproduced live on the scratch venue (flag run errored with `stat migrations dir .../cmd/migrate/migrations`). `cmd.Flags()` honours subcommand-local shadowing too, and a unit pin (`TestMigrationsDirHonouredFromSubcommandFlagsMerged`) covers it. Existing unit tests needed a `ParseFlags([]string{})` merge call to see the flag again — that is why they were edited | Looking up `cmd.Root().PersistentFlags()` (rejected: would work for the root's flag value but ignores subcommand-level shadowing and keeps the "flag lives on root only" coupling); deprecating the flag (rejected per the existing row: the harm happens before the warning is read) |
| 2026-10-06 | `one`/`up-to` run a filtered subset of the discovered migrations through the same `Migrator` (same table name `schema_migrations`, same `WithMarkAppliedOnSuccess(true)`, same group semantics as `up`) — never raw SQL | The subset is built from `MigrationsWithStatus` entries (which retain their discovered `Up`/`Down` closures), so ledger rows are shape-identical to an `up` run over the same files; scoping by filtering is the minimal honest path because Bun's `Migrate()` has no filter option and `RunMigration` would fork ledger semantics (it forces a fresh applied-record semantics and requires `WithUpsert`) | `RunMigration` (rejected: requires `WithUpsert(true)` and a different mark-applied path — forks the ledger shape); raw `migrate sql` (rejected per the existing row) |
| 2026-10-06 | `one`/`up-to` guard matches by FILE ORDER in the migrations directory, never by ledger name | As the Risks section warned, ledger names are synthesized (`<digits>_public_auto`-style per this run: dev shows `<timestamp>_public_auto`; discovered files get Bun name `<digits>`, comment `<rest>`), so the guard resolves the user's `<name>` against `Name`, `Name_Comment`, or full basename and compares against `pendingInOrder()[0]` | Matching by `bun_migrations.name` (rejected: ledger rows on dev carry synthesized names — it would refuse everything, the flagged most-likely bug) |
| 2026-10-06 | Sentinel venue suite skips loudly when `CSPRNG_MIGRATE_TEST_DATABASE_URL` is unset, fails closed when set-but-unreachable/unqualified | Diverges from TKT-129's fail-when-unset posture on purpose: the hermetic core:test gate (`apps/core/scripts/test.sh`) does NOT arm this variable, so failing the whole package when unset would turn the standing gate red. Skipping with an explicit remediation keeps the suite opt-in-but-strict — everything named is a hard failure | Fail-when-unset like RLS (rejected: breaks the hermetic gate by construction); silent no-op (rejected: a skip must name the venue it needs) |
| 2026-10-06 | `migrate fresh` recreates `public` schema after `dropAllSchemas` | Measured upstream bug: `dropAllSchemas` drops `public` itself, so the next statement (`m.Reset`) aborts with `no schema has been selected to create in (SQLSTATE 3F000)` — `fresh` could never complete on any venue. Recreating `public` restores the environment for the re-apply; 000001 recreates `tenant_template`. This is required for the AC's scoped-fresh pass bar to be measurable at all | Leave broken (rejected: AC demands a scoped fresh run); exclude `public` from dropAllSchemas (rejected: `fresh` is documented as dropping every user schema — the fix is to restore the environment, not to narrow the drop) |
| 2026-10-06 | `migrate down` rolls back the last GROUP, not the last file | Discovered while testing: one `up` invocation = one migration group, so `down` removes every migration from that group (rolling back a two-file `up` undoes both, including 000001 whose down file drops public.schema_migrations). Tests therefore apply via `one` (each lands in its own group). This is pre-existing CLI semantics, not changed by TKT-231 | Redefine `down` to single-file (rejected: multi-step rollback is a separate ticket per the existing comment); change `up` to one-group-per-file (rejected: forks the ledger group shape `up` has always written) |
| 2026-10-06 | 000014 disposition: EVIDENCE recorded, LAND-OR-DROP call returned to the supervisor | The evidence below supports either branch and neither is safe to take unilaterally: on-disk sha256 matches the TKT-128:249 accepted pin (`1a4849fc…`, 87 lines), so the file is the reviewed artefact; the full 30-file chain including 000014 applied cleanly on the scratch venue with ledger max 000030 and post-chain column shapes (users has no `email`; `email_lookup`/`encrypted_email` NOT NULL) exactly as 000014 intends. BUT the file still lacks the GUC-prefix amendment TKT-128:249 accepted-with-conditions (the pinned amendment adds `set_config('app.is_b1_admin',…)` + a random `app.current_tenant` at 000014:23 — on a venue whose DSN does not preset the GUCs, 000014 aborts 42704, which is why TKT-196's refusal-set exists), it remains untracked, and TKT-196:372 records that landing it is its OWN atomic commit with a fresh-chain proof. Dropping it would strand the on-disk chain and every seed/postcondition anchored to the post-000014 shape (TKT-192-era RLS suites). Landing it commits a half-accepted amendment's file and sets it as a prerequisite of every fresh build. Chain arithmetic: HEAD ships 29 up-files, on-disk has 30 — the disagreement is EXACTLY the 000014 pair | Unilaterally land (rejected: supervisor must rule; the file is a TKT-128/TKT-196 artefact with an accepted-but-never-landed GUC-prefix amendment); unilaterally delete (rejected: strands the post-000014 shape the seeds and RLS postconditions assume, and hides the amendment debt); leave unrecorded (rejected: the on-disk/HEAD disagreement must be named) |

## Acceptance criteria

## Verification

Scratch venue: throwaway pod `pgtkt231` in the csprng k3d cluster (same percona-distribution-postgresql:18.4-1 image as dev; role `tkt231app` NOSUPERUSER NOBYPASSRLS, database `tkt231` UTF8 — note the k3d Postgres bootstraps SQL_ASCII, so the DB was created with `ENCODING 'UTF8' TEMPLATE template0`), port-forwarded to localhost:16532. The durable 5432 cluster, `csprng` and `csprngtest`, and the 15432 pgtest venue were never contacted. `DSN=postgres://tkt231app:csprng-dev@localhost:16532/tkt231?sslmode=disable&standard_conforming_strings=on&client_encoding=UTF8` — pgdriver refuses to connect without `standard_conforming_strings=on` + `client_encoding=UTF8`, and the venue had to be UTF8-recreated for that same reason.

Coverage venue (backend-testing, 2026-10-06): full-module gate run with the disposable pgtest venue (port 15432) armed via `CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` — `go test ./... -coverprofile=/tmp/tkt231-coverage.out` exit 0, all packages PASS (final run), `go tool cover -func` total 63.7%, internal/ statements 66.1% (10397/15722) ≥ 60% floor. One transient flake noted in the Audit row (internal/booking btree_gist extension race) — passed on isolated rerun.

- [x] `--migrations-dir` scopes `up`/`down`/`fresh`/`status` correctly — scratch run with a prefix directory (1–2 files from the real chain) applied exactly the prefix and created no others; `up` ledger row count == 1 (sentinel), `status` listed `pending (2)` for the 2-file prefix, scoped `down` rolled back exactly one, scoped `fresh` re-applied exactly 2 and produced no `public.opaque_records`. Evidence: `go test ./cmd/migrate/ -count=1` with the venue DSN, all PASS (output recorded in the Audit row below).
- [x] `migrate one <name>` applies exactly one named migration through the shared migrator — scratch: `one 000002_tenant_slug` applied 1 row, `schema_migrations` grew by exactly one, named file reported applied, no third file touched.
- [x] `migrate one <name>` refuses a non-next migration — scratch: naming `000003_rbac_membership` while `000002_tenant_slug` is pending exited 1 with `migrate one: refusing to apply "000003_rbac_membership" — it is not the next pending migration (next pending: "000002_tenant_slug"); the chain must be applied in file order`; zero ledger rows added; re-naming an already-applied file likewise refused.
- [x] `migrate up-to <name>` stops after the named file — scratch: `up-to 000003_rbac_membership` from clean applied exactly 000001..000003 (3 rows), `public.opaque_records` absent.
- [ ] `000014_pii_column_cleanup` disposition recorded and chain consistent — disposition RECORDED (see Decision log 2026-10-06 row) and the call deferred to the supervisor; the arithmetic is named: HEAD `apps/core/migrations` = 57 files (29 up + 28 down; one up file, 000019, has no down pair), on-disk = 59 files (30 up + 29 down); the delta is EXACTLY the 000014 pair. A full 30-file chain run on the scratch venue (GUC-preset DSN: plus `app.current_tenant=00000000-…-0000` and `app.is_b1_admin=true`) applied cleanly — ledger rows 30, max id 30, max name `000030`, post-chain `users` shape has no `email` column and `email_lookup`/`encrypted_email` NOT NULL. Until the supervisor rules land-or-drop, chain(HEAD) == on-disk is false by construction, so this box stays UNCHECKED.
- [x] QA gate green with coverage recorded — see Audit: `go vet ./...` exit 0 for apps/core; scoped suite `go test ./cmd/migrate/ -count=1` green with the venue DSN (pasted) and green without it (venue tests SKIP loudly, so the hermetic gate stays honest). The full-module `go test ./... -coverprofile` coverage run for the 60% `internal/` floor belongs to backend-testing with the RLS venue — performed 2026-10-06: exit 0, internal/ 66.1% statement coverage ≥ 60%, recorded in Audit.
- [ ] Doc-integrity gate green as the final gate — backend-testing/devops-qa rows below; backend-dev pre-flight of the gate is recorded in Audit as evidence only.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-06 | Supervisor | Cut (author/cutter) | Ticket cut from TEMPLATE.md; backend-dev implement, testing plus QA gate, backend-lead closes — pending |
| 2026-10-06 | backend-testing | QA gate: `go test ./... -coverprofile=/tmp/tkt231-coverage.out` (venue armed: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:…@localhost:15432/csprngtest?sslmode=disable`, `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`) | exit 0 — full module green, no failures on final run; `go tool cover -func` total 63.7% of statements; internal/ statements 66.1% (10397/15722) — above the 60% floor. First armed run showed one transient failure, `TestBunStoreItest_ReservePendingElectsOneWinner` (duplicate key on `pg_extension_name_index`, parallel `btree_gist` create race), which passed on immediate isolated rerun (`ok internal/booking 4.438s`) and on the full rerun — flake, not TKT-231 regression |
| 2026-10-06 | backend-qa | Static gate: `go vet ./...` | exit 0, zero lines of output (run from `apps/core`) |
| 2026-10-06 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | exit 1 — REGRESSION=1, HISTORICAL-DISCLOSED=234, PLACEHOLDER=1, UNDATED=0. The single REGRESSION is [L2/C13] `docs/tickets/README.md:320` — index status `draft` does not mirror the ticket header `in-progress` (a lane's index/header mirror drift, outside this ticket's scope; ticket will not close green until it is fixed). AC bullet for this gate left UNCHECKED per the "REGRESSION > 0 → record, do not tick" rule. Evidence commits for the other TKT-231 gates: testing 80ce7c7, vet 3202b4b |
| — | backend-lead | Close verdict + commits | pending |
| 2026-10-06 | backend-dev | Static gate (apps/core): `go vet ./...` | exit 0, zero lines of output |
| 2026-10-06 | backend-dev | Scoped suite with armed venue: `CSPRNG_MIGRATE_TEST_DATABASE_URL='postgres://tkt231app:…@localhost:16532/tkt231?…' go test ./cmd/migrate/ -count=1 -v` | PASS — `TestMigrateUpScopesToMigrationsDirFlag/Env`, `TestMigrateStatusScopesToMigrationsDirFlag`, `TestMigrateDownScopesToMigrationsDirFlag`, `TestMigrateFreshScopesToMigrationsDirFlag`, `TestMigrateOneRefusesNonNextMigration`, `TestMigrateUpToStopsAfterNamedFile`, `TestMigrateOneUnknownName`, plus all pre-existing unit/binary tests; `ok github.com/csprng/core/cmd/migrate 3.371s` |
| 2026-10-06 | backend-dev | Scoped suite without venue: `go test ./cmd/migrate/ -count=1` | PASS (venue tests SKIP loudly; `ok github.com/csprng/core/cmd/migrate 0.496s`) |
| 2026-10-06 | backend-dev | Full-chain evidence: `migrate up --migrations-dir migrations` on the full 30-file on-disk chain (GUC-preset DSN) | applied 30 migration(s), ledger 30 rows, max id 30/name `000030`, post-chain `users` has no `email` column, `email_lookup`/`encrypted_email` NOT NULL — the 000014-predicted end shape |
| 2026-10-06 | backend-dev | 000014 provenance: `git log --all -- apps/core/migrations/000014*` empty | confirms never committed; sha256 `1a4849fc…` (up) / `c11f0508…` (down) byte-match the TKT-128:249 accepted pin — reviewed artefact, but its accepted GUC-prefix amendment (TKT-196:372 C1-C3) is NOT in the file (sha mismatch with the amended shape) and, absent DSN GUC presets, 000014:23 aborts 42704 |

## Risks / open questions

- The scratch-venue suite pattern lives in TKT-192's slice-2 notes; reuse it rather than inventing a new one (avoids venue skew between lanes).
- `bun_migrations.name` is synthesized (`<timestamp>_public_auto`) — the `one`/`up-to` guard must match by *file order in the directory*, not by ledger name, or it will refuse everything. Flagging this as the most likely implementation bug.
- Dev's ledger is at id 20 with 27 on-disk files; no dev-chain reconciliation is attempted here — that is operator work under TKT-218c.
