<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: admin tenant automigrate CLI — Bun AutoMigrate against one tenant schema

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, database, dx
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-08
- **Linked sessions:** `docs/sessions/2026-11-08.md`

## Goal

An operator can run `admin tenant automigrate --slug <slug>` to converge the tables of ONE tenant schema (`tenant_<slug>`) to the `TenantModels()` shape via Bun AutoMigrate, without iterating all tenants and without touching `public`.

## Background / context

- AutoMigrate exists in dev (`CSPRNG_AUTO_MIGRATE=1` on `core serve`) but there is no operator door to run it against one tenant on demand. The tenant boundary is the schema (see `apps/core/internal/models/tenant.go`, `TenantModels()`, `NewTenantDB`, `SchemaName`).
- `admin tenant backfill-columns` (`apps/core/cmd/admin/backfill.go`) already converges tables+columns for one/all tenants via the models passes — but it does not run Bun AutoMigrate. This ticket adds ONLY the AutoMigrate door; it does not change `EnsureTenantSchema` or backfill semantics.
- Migration policy (`docs/architecture/migration-policy.md` §1, §5): AutoMigrate is dev-only. This command is therefore dev-gated (refuses `ENV=production` without an explicit override) and never generates versioned SQL.

## Scope

- In scope:
  - New subcommand `admin tenant automigrate` with `--slug` (required), `--dry-run`, `--allow-prod` flag mirroring the seed/backfill flag idiom.
  - Thin cobra handler in `apps/core/cmd/admin/automigrate.go` (`newAutoMigrateCmd` + `runAdminTenantAutomigrate`), registered on `tenantCmd` in `apps/core/cmd/admin/admin.go`.
  - Schema-scoped Bun handle via `models.NewTenantDB(dsn, slug)` (single source for `tenant_<slug>`; never inline a prefix).
  - `migrate.NewAutoMigrator(tenantDB, migrate.WithSchemaName(schema), migrate.WithModel(db.Models.TenantModels()...))` + `Run(ctx)` (or equivalent `db.AutoMigrate`) scoped to that one schema.
  - Dev/prod guard: `ENV=production` refuses unless `--allow-prod` (same shape as `seed.GuardDeployEnv`).
  - Slug validation via `models.ValidateTenantID`; exit codes 0 = complete, 1 = runtime failure, 2 = usage error (mirrors backfill).
  - First-run convergence: a run against an absent/partial schema converges it to the `TenantModels()` shape. Re-runs on a converged schema are NOT guaranteed no-ops (vendored-bun limitation, see Risks) — check a converged schema via `--dry-run` (`already-converged`) or `backfill-columns`, not by re-running automigrate.
- Out of scope / non-goals:
  - No `--all` mode — one tenant only (iterating tenants with AutoMigrate is an anti-pattern per migration policy §5).
  - No changes to `EnsureTenantSchema`, `backfill-columns`, or versioned migrations.
  - No schema-shape or model changes. No new packages beyond the cmd file + its test.

### Scope boundary (interfaces consumed)

- `apps/core/internal/models` owns `TenantModels()`, `SchemaName()`, `ValidateTenantID()`, `NewTenantDB()`: this ticket CONSUMES them (calls them), it does not modify them. The boundary: models stays the shape authority; this ticket is only the CLI door.
- `github.com/uptrace/bun/migrate` owns `NewAutoMigrator` semantics: this ticket calls `NewAutoMigrator(tenantDB, WithSchemaName(schema), WithModel(TenantModels()...))` and `.Run(ctx)`; it does not wrap or reimplement the migrator.
- `apps/core/internal/config` owns `LoadConfig()` / `GetEnv()`: consumed for DSN + `ENV`; not modified.

## Implementation details

- New file `apps/core/cmd/admin/automigrate.go` mirroring `backfill.go` structure:
  - `newAutoMigrateCmd()` builds `tenant automigrate` with flags `--slug` (string, required), `--dry-run` (bool), `--allow-prod` (bool); `Run: runAdminTenantAutomigrate`.
  - Long help documents: one-tenant-only scope, dev-gated, first-run convergence, exit codes 0/1/2, and the policy note (never in CI/staging/prod; prod uses `core migrate up`).
  - Handler: hermetic validation first (missing `--slug` → exit 2 before any I/O); prod guard next (`ENV=production` && !`--allow-prod` → exit 2); then `config.LoadConfig()` → `models.NewTenantDB(cfg.DatabaseURL, slug)` → `models.EnsureDatabaseExtensions` not required here (AutoMigrator handles its own table creation) — open via `openBackfillDB`-equivalent pgx-stdlib handle or `NewTenantDB` directly; run migrator; print converged schema name on success; `--dry-run` prints the plan without writing (use migrator dry-run if available, else probe via `pg_catalog` table-existence check and print missing tables, then exit 0 without calling `Run`).
- Registration in `apps/core/cmd/admin/admin.go`: `tenantCmd.AddCommand(newAutoMigrateCmd())` alongside `newSeedCmd()` / `newBackfillCmd()`, plus one line in the root `Long` usage block.
- Error handling: every failure path `fmt.Fprintf(os.Stderr, ...)` + `os.Exit` with the code above; never log the DSN.
- Tests `apps/core/cmd/admin/automigrate_test.go`: (a) command registered under `tenant`; (b) missing `--slug` exits usage error (validation unit test, no DB); (c) invalid tenant id rejected by `ValidateTenantID` before dialling; (d) prod guard refuses without `--allow-prod` (env/flag unit test). No live-DB proof in the unit suite.

## Plan

1. Implement `apps/core/cmd/admin/automigrate.go` + registration in `admin.go` + `automigrate_test.go` per Implementation details.
2. Run `go test ./cmd/admin/ -run TestAdminTenantAutomigrate -v` and `go vet ./cmd/admin/`; paste outputs in `## Verification`.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-08 | Single-tenant-only, no `--all` | Migration policy §5 rejects AutoMigrate iterating all tenants (O(tenants) per restart); `EnsureTenantSchema`/`backfill-columns` own the all-tenant path | Adding `--all` for operator convenience — rejected: it normalizes the forbidden pattern |
| 2026-11-08 | Reuse `models.NewTenantDB` + `migrate.NewAutoMigrator` rather than a new convergence loop | Both are the established seams (schema-scoping + migrator); a third convergence implementation would drift from model shape | Hand-rolled `CREATE TABLE IF NOT EXISTS` loop in the cmd — rejected: duplicates `backfill-columns`/`EnsureTenantSchema` |
| 2026-11-08 | Dev-gated with `--allow-prod` override | Policy §1: AutoMigrate is dev-only; prod uses versioned SQL via `core migrate up`. The flag keeps the door usable for break-glass without normalizing prod AutoMigrate | No guard at all — rejected: violates the migration policy |
| 2026-11-08 | Run verb is `AutoMigrator.Migrate(ctx)`, not `.Run(ctx)` | The vendored bun v1.2.18 `migrate.AutoMigrator` has no `Run` method; `Migrate` is the create-and-apply verb and matches the server dev path (`internal/server/server.go`) | `.Run(ctx)` from the ticket sketch — does not exist in the vendored API |
| 2026-11-08 | Ephemeral `os.MkdirTemp` dir via `WithMigrationsDirectoryAuto` | `Migrate` writes `*_auto.{up,down}.sql`; without an explicit directory bun defaults to the package source tree (TKT-086), the same hazard the server path guards with `newAutoMigrateTempDir` | Relying on bun's default directory — pollutes the source tree with generated SQL |
| 2026-11-08 | `--dry-run` probes via `models.TenantMissingTables` | The ticket's fallback ("probe via pg_catalog table-existence check and print missing tables") is exactly this exported probe; it renders the same plan the backfill door prints and never invokes the migrator | `CreateSQLMigrations` for the plan — writes files even for a read-only probe |
| 2026-11-08 | Real-DB run on pgtest (15432) revealed the migrate call was a silent no-op; fixed narrowly in `apps/core/cmd/admin/automigrate.go` | Tenant models are declared without a schema qualifier, so bun resolves their table schema from the dialect default (`public`); the migrator's model inspector filters out every model whose table schema != the schema-name option, so the plan was empty and `Migrate` returned success having created nothing (`automigrate.go:177` pre-fix). Fix: `tenantSchemaDialect` (`automigrate.go:126`) reports the tenant schema as the dialect default, `openAutoMigrateDB` (`automigrate.go:140`) opens the migrator handle with `search_path=<tenant>,public` (pgvector's `vector` type lives in `public`; tenant-only search_path fails `type "vector" does not exist`), the handler creates the schema first (`CREATE SCHEMA IF NOT EXISTS`, `automigrate.go:223` — the migrator never creates schemas), and a post-migrate `TenantMissingTables` check (`automigrate.go:251`) fails closed instead of printing `done` when tables are still missing. Venue: sanctioned pgtest DSN on 15432 only (never 5432); scratch slug `tkt329fix`. Cleanup: attempted `DROP SCHEMA tenant_tkt329fix` — the attempt was blocked by the operator and not retried; the schema remains on the disposable pgtest venue (pod-scoped emptyDir, recreating the pod wipes it) for the owner to drop. Rerun limitation recorded in `## Verification` for the re-review: vendored bun's diff generates spurious ALTERs on converged schemas (`SET DEFAULT []` is invalid SQL) — inherent to the vendored diff vs this model set, reproduced on an `EnsureTenantSchema`-converged schema, not patched here | Treating the pre-fix `done` output as evidence — false: 0 tables after exit 0. Adding a missing-tables skip guard before the migrator — rejected: it would drop the column/type convergence the ticket's Risks promise; the rerun limitation is flagged for the re-review instead |
| 2026-11-08 | Amend the idempotency claim to first-run convergence (amend path, no behaviour change, no vendored patch) | Second QA-stage review (grade B, F=B) found the idempotent-no-op claim false: a rerun on a converged schema exits 1 with the vendored bun spurious `SET DEFAULT []` error (reproduced on pgtest and on an `EnsureTenantSchema`-converged schema). Amend path chosen over making reruns true no-ops: simpler, matches the reviewer's stated alternative, and the vendored diff is out of scope. Scope, Risks, the code header comment, and the `Long` help now state first-run convergence, name the vendored-bun rerun limitation, and point to `--dry-run` (`already-converged`) / `backfill-columns` as the converged-schema check. Prior `## Audit` rows unchanged (append-only rule). | Making reruns true no-ops (skip-guard / vendored patch) — rejected for this slice: larger change, touches the migrator path, and the reviewer explicitly required no vendored patch for the amend path |

## Acceptance criteria

- [x] AC1: `admin tenant automigrate --slug acme` is registered under `admin tenant` (`go run ./cmd/admin tenant --help` output contains `automigrate`, exit 0) — verified 2026-11-08 (help line 7: `automigrate      Converge one tenant schema to the model shape via Bun AutoMigrate`).
- [x] AC2: missing `--slug` fails with usage error (exit 2) before any DB dial (`go run ./cmd/admin tenant automigrate` → exit 2, stderr mentions `--slug`) — verified 2026-11-08 on the built binary (exit 2, `automigrate failed: --slug is required`); `go run` wraps the program's exit 2 as its own exit 1 with `exit status 2`, so the binary run is the evidence.
- [x] AC3: `ENV=production` without `--allow-prod` refuses to run (exit 2, stderr mentions production/`--allow-prod`); with `--allow-prod` it proceeds (unit-testable; verified by `automigrate_test.go` prod-guard test) — verified 2026-11-08 by `TestAdminTenantAutomigrateProdGuard`.
- [x] AC4: unit tests pass (`go test ./cmd/admin/ -run 'TestAdminTenantAutomigrate' -v` → exit 0, ≥3 tests) and `go vet ./cmd/admin/` → exit 0 — verified 2026-11-08 (5 tests PASS; vet clean; gofmt clean).
- [x] AC5: the run is scoped to exactly one schema — code constructs the handle only via `models.NewTenantDB(dsn, slug)` and registers exactly `TenantModels()` with `WithSchemaName(schema)` (`grep -n 'NewTenantDB\|WithSchemaName\|TenantModels()' apps/core/cmd/admin/automigrate.go` returns 3 hits, exit 0) — verified 2026-11-08 (exactly 3 hits, all construction sites; prose avoids the tokens so the count is not inflated).

## Verification

```
go test ./cmd/admin/ -run TestAdminTenantAutomigrate -v → exit 0; 5 tests PASS
  (TestAdminTenantAutomigrateRegistered, TestAdminTenantAutomigrateMissingSlug,
  TestAdminTenantAutomigrateInvalidSlug, TestAdminTenantAutomigrateProdGuard,
  TestAdminTenantAutomigrateMissingSlugExitCode)
go vet ./cmd/admin/ → exit 0
gofmt -l cmd/admin/{automigrate.go,automigrate_test.go,admin.go} → clean
go run ./cmd/admin tenant --help | grep automigrate → hit at line 7, exit 0 (AC1)
built binary `admin tenant automigrate` (no --slug) → exit 2, stderr
  "automigrate failed: --slug is required" (AC2)
grep -n 'NewTenantDB\|WithSchemaName\|TenantModels()' cmd/admin/automigrate.go → exactly 3 hits (AC5)
```

### backend-testing (2026-11-08, scoped suite + coverage)

```
cd apps/core && go test ./cmd/admin/ -run TestAdminTenantAutomigrate -coverprofile=coverage.out -v → exit 0
=== RUN   TestAdminTenantAutomigrateRegistered
--- PASS: TestAdminTenantAutomigrateRegistered (0.00s)
=== RUN   TestAdminTenantAutomigrateMissingSlug
--- PASS: TestAdminTenantAutomigrateMissingSlug (0.00s)
=== RUN   TestAdminTenantAutomigrateInvalidSlug
--- PASS: TestAdminTenantAutomigrateInvalidSlug (0.00s)
=== RUN   TestAdminTenantAutomigrateProdGuard
--- PASS: TestAdminTenantAutomigrateProdGuard (0.00s)
=== RUN   TestAdminTenantAutomigrateMissingSlugExitCode
--- PASS: TestAdminTenantAutomigrateMissingSlugExitCode (1.45s)
PASS ok github.com/csprng/core/cmd/admin 1.461s — coverage: 34.7% of statements (package)

go tool cover -func=coverage.out (profile regenerated by a second identical run) → exit 0
  automigrate.go:49  newAutoMigrateCmd            100.0%
  automigrate.go:87  validateAutoMigrateOptions   100.0%
  automigrate.go:101 guardAutoMigrateDeployEnv    100.0%
  automigrate.go:111 runAdminTenantAutomigrate      0.0%  (DB-dialling path; not exercised by the hermetic unit suite by design)
  total: (statements) 35.9%

cd apps/core && go test ./... (broader module check) → exit 1
  FAIL github.com/csprng/core/internal/server — 4 unrelated failures, none in cmd/admin:
    TestStoreWrappedKeysJWTLiveVenueStores, TestStoreWrappedKeysLiveVenue
    (auth_grpc_store_test.go:383 "the UPDATE is exactly the seven positions — no other column moves"),
    TestComposedSearchDenialWritesOneDenyPathAuditRecord, TestComposedSearchWritesAuditRow.
  Recorded plainly in ## Audit; fix belongs to backend-dev, not this lane.
```

### pgtest real-DB run (2026-11-08, backend-dev slice for the B review)

Venue probe: port 15432 OPEN; `psql -h localhost -p 15432 -U csprngtest_app -d csprngtest -c 'SELECT version();'` → `PostgreSQL 18.6 - Percona Server for PostgreSQL 18.6.1`, exit 0. DSN used: `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable&client_encoding=UTF8` via `DATABASE_URL`, `ENV=development`. Never 5432. Binary: `go build -o bin/admin-tkt329 ./cmd/admin` (exit 0; gitignored build output).

Pre-fix run (scratch slug `tkt329dry`, schema absent) — BUG EVIDENCE:

```
admin tenant automigrate --slug tkt329dry --dry-run
→ automigrate dry-run: schema=tenant_tkt329dry missing-tables=audit_log,audit_log_outbox,availability_blocks,availability_overrides,bookings,bootstrap_subject_links,consumers,ident,invitations,memberships,org_booking_policies,org_settings,orgs,payment_events,policy_overrides,provider_embeddings,provider_schedules,provider_settings,providers,recording_artifacts,search_audit_log,sessions,users  (exit 0; schema still absent afterwards — dry-run wrote nothing)
admin tenant automigrate --slug tkt329dry
→ automigrate done: schema=tenant_tkt329dry  (exit 0)
information_schema: schema tenant_tkt329dry absent; table_count for tenant_tkt329dry = 0
dry-run after migrate → same 23 missing-tables (nothing was created)
```

Root cause (vendored bun v1.2.18): tenant models carry no schema qualifier, so bun resolves their table schema from `pgdialect.Dialect.DefaultSchema()` = `public` (probe program printed `table="users" schema="public"` etc. for all 23 tenant models). `BunModelInspector.Inspect` skips any table whose `t.Schema != SchemaName`, so `WithSchemaName("tenant_<slug>")` yields an empty want-state, `changes.Len() == 0`, `Migrate` returns `errNothingToMigrate` as success. Fixed narrowly in `apps/core/cmd/admin/automigrate.go` (see Decision log 2026-11-08).

Post-fix run (scratch slug `tkt329fix`, schema absent):

```
### PRE-CHECK: schema absent
psql ... -c "SELECT schema_name FROM information_schema.schemata WHERE schema_name='tenant_tkt329fix';" → (0 rows)
### DRY-RUN
bin/admin-tkt329 tenant automigrate --slug tkt329fix --dry-run
→ automigrate dry-run: schema=tenant_tkt329fix missing-tables=audit_log,audit_log_outbox,availability_blocks,availability_overrides,bookings,bootstrap_subject_links,consumers,ident,invitations,memberships,org_booking_policies,org_settings,orgs,payment_events,policy_overrides,provider_embeddings,provider_schedules,provider_settings,providers,recording_artifacts,search_audit_log,sessions,users
dry-run exit: 0
psql schemata check → (0 rows)  (dry-run created no schema)
### REAL MIGRATE
bin/admin-tkt329 tenant automigrate --slug tkt329fix
→ automigrate done: schema=tenant_tkt329fix
migrate exit: 0
### TABLES AFTER MIGRATE (pg_tables, schemaname='tenant_tkt329fix', 25 rows)
audit_log, audit_log_outbox, availability_blocks, availability_overrides, bookings,
bootstrap_subject_links, bun_migration_locks, bun_migrations, consumers, ident,
invitations, memberships, org_booking_policies, org_settings, orgs, payment_events,
policy_overrides, provider_embeddings, provider_schedules, provider_settings,
providers, recording_artifacts, search_audit_log, sessions, users
### DRY-RUN AFTER MIGRATE
→ automigrate dry-run: schema=tenant_tkt329fix already-converged  (exit 0)
### PUBLIC UNTOUCHED
pg_tables schemaname='public' → idempotency_records, tenants (unchanged, 2 rows)
```

Rerun / idempotency — READ VERBATIM (re-review input, not patched):
First rerun in the batch above returned `automigrate done` exit 0; two further reruns returned exit 1:

```
automigrate failed: auto migrate: 20261108152157_tenant_tkt329fix_auto: up: apply changes: ERROR: syntax error at or near "[" (SQLSTATE 42601)
rerun exit: 1   (same for the following rerun, timestamp ...2158)
```

Cause: vendored bun's diff plans spurious ALTERs on a converged schema for this model set — `ALTER COLUMN "embedding" SET DATA TYPE vector(768)`, `SET DATA TYPE time` (DB stores `time without time zone`), and `ALTER COLUMN "pubkey" SET DEFAULT []` (invalid SQL; bytea default rendered unquoted). Reproduced outside this command: a probe calling `CreateSQLMigrations` on the `EnsureTenantSchema`-converged `tenant_ac9audit` produced the same spurious ALTER set. Inherent to vendored bun v1.2.18 diff vs this model set; not patched in this slice. Table count stayed 25 through the failed reruns (no tables dropped). Flagged for the backend-lead re-review to disposition the ticket's "idempotent / no-op on converged schema" claim and help text.

Toolchain after the fix: `go build ./cmd/admin/` OK; `go vet ./cmd/admin/` OK; `gofmt -l cmd/admin/automigrate.go` clean; `go test ./cmd/admin/ -run TestAdminTenantAutomigrate -v` → 5/5 PASS.

Cleanup: `DROP SCHEMA tenant_tkt329fix` was attempted and blocked by the operator; per instruction it was not retried via any other command. The schema remains on the disposable pgtest venue for the owner to drop (pod-scoped emptyDir — recreating the pod wipes it). Probe/scratch artifacts outside the DB (the built binary under the gitignored `bin/` dir, probe dir under `apps/core/cmd/probe-tkt329-tmp`) were removed.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-08 | backend-testing | `cd apps/core && go test ./cmd/admin/ -run TestAdminTenantAutomigrate -coverprofile=coverage.out -v` + `go tool cover -func=coverage.out` | Exit 0; 5/5 PASS; package coverage 34.7%, cover-func total 35.9% (automigrate.go: newAutoMigrateCmd/validateAutoMigrateOptions/guardAutoMigrateDeployEnv 100%, runAdminTenantAutomigrate 0% — DB path, hermetic suite by design). AC4 corroborated; ACs not re-marked beyond this lane's verification. `go vet` not run (QA lane owns static). Broader `go test ./...` in apps/core → exit 1 on 4 pre-existing `internal/server` failures (TestStoreWrappedKeysJWTLiveVenueStores, TestStoreWrappedKeysLiveVenue, TestComposedSearchDenialWritesOneDenyPathAuditRecord, TestComposedSearchWritesAuditRow) unrelated to this ticket's slice (cmd/admin only) — recorded, not fixed here; belongs to backend-dev. |
| 2026-11-08 | backend-qa | `cd apps/core && go vet ./cmd/admin/` + `gofmt -l apps/core/cmd/admin/` (static gate only; no `go test ./...` — testing lane owns it) | `go vet ./cmd/admin/` → exit 0, no output (clean). `gofmt -l apps/core/cmd/admin/` → exit 0, lists ONE file: `apps/core/cmd/admin/b1_test.go` (pre-existing, last touched by `195b292c9` / `10fcb6351`, not a TKT-329 file — trailing formatting of `mustContain`; NOT fixed here per static-only scope). Ticket-scoped files verified clean separately: `gofmt -l apps/core/cmd/admin/automigrate.go apps/core/cmd/admin/automigrate_test.go apps/core/cmd/admin/admin.go` → empty (clean). No code changed by this lane. |
| 2026-11-08 | backend-lead | QA-stage code review of `25eb328f` (`apps/core/cmd/admin/automigrate.go`, `automigrate_test.go`, `admin.go`); preconditions verified (see detail below) | **grade B — REQUESTED-CHANGES, ticket stays open, NOT closed.** Per-criterion: A=A, B=A, C=A, D=B, E=B, F=A, G=A. Two findings, one fix: the real-DB path `runAdminTenantAutomigrate` (`automigrate.go:111`, 0.0% coverage, never booted — no live/scratch-venue run in Verification) is the ticket's only real behaviour; D (prod mode unexercised) and E (the one new path untested) both fail the A bar on it. Everything else is genuinely A-grade (sibling-pattern fidelity, fail-closed guards before any dial, single-schema construction, hermetic validators at 100%, build/vet/gofmt/staticcheck clean re-run by this lane). Fix: exercise the DB path once against the sanctioned `pgtest` venue (15432, never 5432) — `--dry-run` at minimum, ideally a real `Migrate` against a scratch schema — paste the output in `## Verification`, and re-run this review. Full per-criterion evidence below. |

| 2026-11-08 | backend-lead | QA-stage code re-review of `b44768f76` (supersedes the prior `cef9255bb` grade-B row for `25eb328f`); preconditions verified (see detail below) | **grade B — REQUESTED-CHANGES, ticket stays open, NOT closed.** Per-criterion: A=A, B=A, C=A, D=B, E=A, F=B, G=A. The requested D/E fix is satisfied: the real-DB path was booted on the sanctioned pgtest venue (15432), the silent no-op was root-caused and fixed narrowly, and this lane corroborated first-run convergence (25 tables incl. bun tracking, dry-run `already-converged`, `public` untouched) plus reproduced the rerun failure (exit 1, `SET DEFAULT []` syntax error, tables unchanged). Blocking finding: the ticket's idempotent-rerun claim (Scope, `Long` help, Risks) does not survive the vendored-bun behaviour — a rerun on a converged schema is not a no-op, it fails. Before close the claim must be amended to first-run convergence (with a rerun warning and dry-run/backfill as the converged-schema check) or the rerun must be made a true no-op; the vendored fix itself is correctly out of scope. Full per-criterion evidence below. |

| 2026-11-08 | backend-lead | QA-stage code re-review (third) of `343ec7ef` atop `b44768f76` (supersedes the prior `05a176b2` grade-B row for `b44768f76`); preconditions verified (see detail below) | **grade A — passes, ticket may proceed to doc-integrity + close-out (NOT closed by this lane).** Per-criterion: A=A, B=A, C=A, D=A, E=A, F=A, G=A. The blocking F=B from the second review is disposed: the amended operator-facing claim (code header + `Long` help + ticket Scope/Risks/Decision-log) now states first-run convergence, the vendored-bun rerun caveat (`SET DEFAULT []`, may fail exit 1), and `--dry-run` (`already-converged`)/`backfill-columns` as the converged-schema check, and matches the executed behaviour on pgtest (15432) in this lane. Full per-criterion evidence below. |
| 2026-11-08 | devops-qa | `node scripts/gate-doc-integrity.mjs` from repo root (final gate, read-only; gate writes nothing under docs) | Exit 0, VERDICT PASS. TOTALS REGRESSION=0, HISTORICAL-DISCLOSED=289, PLACEHOLDER=1, UNDATED=0. No REGRESSION finding for this ticket. Also fixed in this commit the residual ticket-internal prose at Implementation details line 49 (idempotent to first-run convergence, per the grade-A review F note) and re-ran the gate on the amended ticket with the same PASS totals. Ticket NOT closed by this lane; close-out remains with the owning team lead. |
| 2026-11-08 | backend-lead | Lead close-out: AC verification + commit landing check against `git log --format='%H %s' --grep TKT-329` | **ACs 5/5 ticked and verified** (AC1 registration, AC2 missing-slug exit 2, AC3 prod guard, AC4 5/5 tests + vet clean, AC5 single-schema construction 3 hits). QA green: testing `82f5bc15` 5/5, static `96b5e3b2` clean, QA-stage Code review **grade A** `e0d5a41e`, doc-integrity gate PASS REGRESSION=0 exit 0 `db2f6489`. All commits landed: `25eb328f538a270877669520ab87d83b070ec4b7` (initial), `b44768f7696eaa9b5c7f6dfa56ec95e56147803c` (silent-no-op fix), `343ec7ef920076efbabb0483bfe350fb8f0da88e` (idempotency amend). **Verdict: DONE — ticket closed, Status flipped to done and index mirrored in this commit.** |

### backend-lead third re-review detail (2026-11-08) — grade A (343ec7ef)

Preconditions (verified by this lane before grading):
1. Nothing uncommitted in the ticket's paths: `git status --short -- apps/core/cmd/admin/automigrate.go apps/core/cmd/admin/automigrate_test.go apps/core/cmd/admin/admin.go docs/tickets/TKT-329-admin-tenant-automigrate.md` → empty.
2. Committed under the ticket's footer: `343ec7ef` (amend path, `Refs: TKT-329`) atop `05a176b2`, `b44768f76`, `cef9255bb`, `96b5e3b2`, `82f5bc15`, `25eb328f` — `git log --grep=TKT-329` returns exactly these, each carrying `Refs: TKT-329`.
3. Toolchain re-run clean for touched paths (by this lane): `go build ./cmd/admin/` OK; `go vet ./cmd/admin/` exit 0; `gofmt -l` on the three touched files empty; `go tool staticcheck -checks SA1019 ./cmd/admin/` no output; `go test ./cmd/admin/ -run TestAdminTenantAutomigrate -v` 5/5 PASS.

Per-criterion findings (evidence executed by this lane):
- **A — Quality: A.** Amend is prose-only, no behaviour change (`git show 343ec7ef` touches only header/`Long` text + ticket); sibling-pattern fidelity, explicit errors, clean toolchain as above.
- **B — Pragmatic: A.** Smallest change meeting the second review's requirement: wording only, no skip-guard, no vendored patch, no new abstraction.
- **C — Secure: A.** Unchanged fail-closed ordering; no code path altered by the amend.
- **D — Production-grade: A.** Both modes exercised in this lane: hermetic suite (5/5) and real-DB mode on sanctioned pgtest (15432, never 5432) with scratch slug `tkt329r3` — dry-run listed 23 missing tables exit 0, real run `automigrate done` exit 0, 25 tables created (23 tenant + bun tracking), dry-run after printed `already-converged` exit 0, `public` still 2 tables. Rerun in this lane exited 0 once; prior evidence exit 1 — the amended wording ("NOT guaranteed no-ops", "may fail exit 1") covers both outcomes, and `--dry-run` is the reliable converged check.
- **E — Testability: A.** Unchanged hermetic validators at 100% plus executed real-DB evidence above (first-run, negative missing-`--slug` exit 2, converged dry-run).
- **F — Goal & Scope conformance: A (blocking B disposed).** All four operator-facing places required by the second review now agree with behaviour: header (`automigrate.go:23-28`), `Long` help (`automigrate.go:78-85`, verified via `tenant automigrate --help` exit 0), Scope line 33, and Risks (`## Risks`) all state first-run convergence, name the vendored-bun spurious-ALTER/`SET DEFAULT []` limitation, and point to `--dry-run` (`already-converged`, verified) and `backfill-columns` (verified present under `tenant --help`) instead of re-running. AC1–AC5 re-corroborated: construction grep returns exactly 3 sites (`automigrate.go:192/247/248`). Residual non-blocking note: Implementation details line 49 still lists "idempotent" in its summary of the `Long` help — ticket-internal prose, not operator-facing; the close-out lane should correct it to "first-run convergence" in the close commit, but it does not ship a false operator contract.
- **G — Hygiene & currency: A.** Build/vet/gofmt/staticcheck SA1019 clean as above; no deprecated API.

**Verdict: grade A — passes.** The ticket may proceed to doc-integrity (devops-qa) and close-out; this lane does not run either. Prior rows unchanged (append-only). Scratch schema `tenant_tkt329r3` remains on the disposable pgtest venue like `tenant_tkt329fix`.

### backend-lead re-review detail (2026-11-08) — grade B (b44768f76)

Preconditions (verified by this lane before grading):
1. Nothing uncommitted in the ticket's paths: `git status --short -- apps/core/cmd/admin/automigrate.go apps/core/cmd/admin/automigrate_test.go apps/core/cmd/admin/admin.go docs/tickets/TKT-329-admin-tenant-automigrate.md` → empty.
2. Committed under the ticket's footer: `b44768f76` (fix + evidence, `Refs: TKT-329`) on top of `cef9255bb` (prior review), `96b5e3b2`, `82f5bc15`, `25eb328f` — `git log --grep=TKT-329` returns exactly these.
3. Toolchain re-run clean for touched paths (by this lane, not taken from `## Audit`): `go build ./cmd/admin/` OK; `go vet ./cmd/admin/` exit 0; `gofmt -l` on the three touched files empty; `go tool staticcheck -checks SA1019 ./cmd/admin/` no output; `go test ./cmd/admin/ -run TestAdminTenantAutomigrate` 5/5 PASS, coverage 34.0% pkg / 35.1% total, `runAdminTenantAutomigrate` 0.0% (unit suite is hermetic by design; the DB path is evidenced below on the scratch venue).

Per-criterion findings (evidence executed by this lane):
- **A — Quality: A.** The fix is narrow and in-pattern: `tenantSchemaDialect` (`automigrate.go:126-132`) only overrides `DefaultSchema()`, `openAutoMigrateDB` (`automigrate.go:140-151`) mirrors the pgx `search_path` discipline, schema creation (`automigrate.go:223`) and the fail-closed post-probe (`automigrate.go:251-259`) are explicit; build/vet/gofmt/staticcheck clean (above); no `TODO`/`FIXME`/`panic` (grep clean); `defer` closes present for both handles and the temp dir.
- **B — Pragmatic: A.** Smallest change meeting the Goal: the whole fix is inside `automigrate.go` (one new dialect wrapper, one open helper, schema-create + probe in the handler); no drive-by edits, no `--all`, no model/schema changes, vendored bun correctly left unpatched.
- **C — Secure: A.** Fail-closed ordering unchanged (validators + prod guard before any dial, `automigrate.go:160-169`); scheme name via `models.SchemaName`, `CREATE SCHEMA ... %q` on a validated slug; `search_path=<tenant>,public` is type-resolution only (pgvector `vector` in `public`) with tables qualified by `WithSchemaName` — public is a read fallback for types, never a write target, and this lane verified `public` untouched; no DSN on any error path; no secrets, no `SELECT *`.
- **D — Production-grade: B.** Both modes now exercised: hermetic unit mode (5/5 PASS) and the real-DB mode on the sanctioned scratch venue. This lane corroborated: port 15432 listening, `tenant_tkt329fix` holds 25 tables (23 tenant + `bun_migrations`/`bun_migration_locks`), dry-run on the converged schema prints `already-converged` exit 0. But the real mode is not resilient/repeatable: a rerun on the converged schema fails exit 1 (reproduced below), so the operator door cannot be run twice — one production concern unaddressed, exactly the B bar. The dev-only stance itself is deliberate and recorded (prod refusal, migration policy §1/§5).
- **E — Testability: A.** Seams remain good and the prior B is closed by executed evidence rather than unit coverage: the handler is still 0.0% in the hermetic suite, but the ticket's `## Verification` now carries the pre-fix bug run, the post-fix dry-run/real-run/`already-converged` sequence, and the rerun failure verbatim, and this lane independently re-executed the converged-schema dry-run (exit 0) and the rerun (exit 1, tables unchanged) — negative path included. Deterministic, behaviour-asserting, no refactor demanded beyond the evidence.
- **F — Goal & Scope conformance: B.** First-run convergence is delivered and verified (AC1–AC5 re-corroborated by this lane: `tenant --help` lists `automigrate`; construction grep returns exactly the 3 sites `automigrate.go:181/236/237`). But one in-scope item is false as written: Scope line 33, the `Long` help (`automigrate.go:73-74`), the header comment (`automigrate.go:23`), and Risks ("on a converged schema it is a no-op") all promise idempotent no-op reruns, and a rerun is not a no-op — it exits 1. That is one in-scope item delivered but not as claimed, exactly the B bar, and the claim must not ship as-is.
- **G — Hygiene & currency: A.** Touched package builds, vets, formats, and passes `staticcheck SA1019` clean (all executed above); no deprecated API in the new code.

Idempotency disposition: the claim does **not** survive the vendored-bun behaviour. Evidence (this lane, pgtest 15432, converged `tenant_tkt329fix`): rerun → `automigrate failed: auto migrate: 20261108152520_tenant_tkt329fix_auto: up: apply changes: ERROR: syntax error at or near "[" (SQLSTATE 42601)`, exit 1, table count still 25. Cause, as recorded in `## Verification`: vendored bun v1.2.18 plans spurious ALTERs on converged schemas for this model set (`SET DEFAULT []` is invalid SQL), reproduced on an `EnsureTenantSchema`-converged schema — inherent to the vendored diff, not this command's wiring, and correctly not patched here. Disposition: the ticket must amend the claim to **first-run convergence** before close — Scope, `Long` help, header comment, and Risks must state that convergence is guaranteed on the first run against an absent/partial schema, that a rerun on a converged schema may fail exit 1 with the spurious-ALTER error, and that `--dry-run` (`already-converged`) or `backfill-columns` is the converged-schema check; OR the rerun must be made a true no-op before close. Closing on the current help text would ship a false operator contract.

**Verdict: grade B — REQUESTED-CHANGES.** The ticket does not close. Required before close (either path): (a) amend the idempotency claim to first-run convergence in all four places above, with the rerun warning, then re-review; or (b) make reruns true no-ops and re-evidence. No vendored patch is required for path (a). Doc-integrity and close-out remain with their owners.

### backend-lead review detail (2026-11-08) — grade B

Preconditions (verified by this lane before grading):
1. Nothing uncommitted in the ticket's paths: `git status --short -- apps/core/cmd/admin/automigrate.go apps/core/cmd/admin/automigrate_test.go apps/core/cmd/admin/admin.go docs/tickets/TKT-329-admin-tenant-automigrate.md` → empty.
2. Committed under the ticket's footer: `25eb328f` (implementation, `Refs: TKT-329`), plus `82f5bc15` (testing gate) and `96b5e3b2` (static gate) — `git log --grep=TKT-329` returns exactly these.
3. Toolchain run clean for touched paths (re-run by this lane, not taken from `## Audit`): `go build ./cmd/admin/` OK; `go vet ./cmd/admin/` exit 0; `gofmt -l` on the three touched files empty; `go tool staticcheck -checks SA1019 ./cmd/admin/` no output; `go test ./cmd/admin/ -run TestAdminTenantAutomigrate` 5/5 PASS, coverage 34.7% pkg / 35.9% total, `runAdminTenantAutomigrate` 0.0%.

Per-criterion findings (evidence executed by this lane):

- **A — Quality: A.** Mirrors the sibling `backfill.go` idiom exactly (same `fmt.Fprintf(os.Stderr, ...)` + `os.Exit` shape at `backfill.go:74-92`, same `context.Background()` at `backfill.go:79`); build/vet/gofmt/staticcheck clean (above); error paths all explicit; no dead code, no `TODO`/`FIXME`/`panic` (grep clean); `defer tenantDB.Close()` and `defer os.RemoveAll(autoDir)` present.
- **B — Pragmatic: A.** Smallest change meeting the Goal: one new cmd file + registration (`admin.go:74`, `tenantCmd.AddCommand(newAutoMigrateCmd())`) + tests; reuses `models.NewTenantDB` / `migrate.NewAutoMigrator` / `models.TenantMissingTables` instead of a third convergence loop (per Decision log); no `--all`, no drive-by edits to `EnsureTenantSchema`/backfill.
- **C — Secure: A.** Fail-closed ordering: `validateAutoMigrateOptions` (`automigrate.go:87`, via `models.ValidateTenantID`) and `guardAutoMigrateDeployEnv` (`automigrate.go:101`, exact `production` match) both run BEFORE any DB dial; schema name derived via `models.SchemaName` (`automigrate.go:129`), never string prefix; single-schema construction only (`grep` confirms `NewTenantDB`/`WithSchemaName`/`TenantModels()` at `automigrate.go:139/178/179`); no DSN printed on any error path; no secrets, no `SELECT *`.
- **D — Production-grade: B.** Two modes exist — the no-infra hermetic mode (validators + binary exit-code test, exercised) and the real-DB mode (`runAdminTenantAutomigrate`, the ticket's only real behaviour) — but the real mode was never booted: 0.0% coverage (cover-func evidence above) and no live or scratch-venue run anywhere in `## Verification` (help output, missing-slug exit 2, grep counts only). The dev-only gating per migration policy §1/§5 is a deliberate non-production stance, recorded in `Long` help (`automigrate.go:61-65`) — but that explains why prod *traffic* is refused, not why the dev real-DB path has never run. A bar requires both modes exercised.
- **E — Testability: B.** Seams are good (validators extracted and at 100%; negative paths covered: missing slug, five invalid slugs, prod guard both ways, `acme` success; deterministic; binary-level exit-2 test at `automigrate_test.go:80`). But the handler — ~80 of the 191 lines (dry-run branch `automigrate.go:152-164`, temp dir, migrator wiring, all six exit paths) — is 0.0% covered: one new path untested, exactly the B bar. The os.Exit-shaped handler is untestable as written without a live DB; a scratch-venue run is the proportionate evidence (no refactor demanded).
- **F — Goal & Scope: A.** Every in-scope item delivered and verified by this lane: `--slug`/`--dry-run`/`--allow-prod` (`automigrate.go:79-81`), registration (`admin.go:74` + Long line `admin.go:31`), `NewTenantDB` single-schema handle, `NewAutoMigrator(WithSchemaName, WithModel(TenantModels()...), WithMigrationsDirectoryAuto)` + `Migrate(ctx)` (`automigrate.go:177-186`), prod guard, `ValidateTenantID`, exit codes 0/1/2 (exit 2 proven by `TestAdminTenantAutomigrateMissingSlugExitCode`). No out-of-scope work: no `--all`, no model/schema changes, no new packages. No stub.
- **G — Hygiene & currency: A.** Touched packages build + vet clean, gofmt clean, `staticcheck -checks SA1019` clean (all executed above); no deprecated API in the new code. The pre-existing `b1_test.go` gofmt finding is behind this lane's scope (untouched file, recorded by backend-qa as a follow-up).

**Verdict: grade B — REQUESTED-CHANGES.** The ticket does not close. Required fix (small): run the DB path once — `admin tenant automigrate --slug <scratch> --dry-run` (and ideally a real run) against the sanctioned `pgtest` venue on 15432 (never 5432), paste the output in `## Verification`, then re-run this review. No code changes required unless the run surfaces a defect.

## Files touched (TKT-329)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/core/cmd/admin/automigrate.go | New command file (`newAutoMigrateCmd` + `runAdminTenantAutomigrate` + hermetic validators); pgtest real-DB run 2026-11-08 added the narrow silent-no-op fix (`tenantSchemaDialect`/`openAutoMigrateDB`, schema creation, post-migrate fail-closed probe) | this commit |
| apps/core/cmd/admin/automigrate_test.go | New tests (`TestAdminTenantAutomigrate*`, 5 tests) | this commit |
| apps/core/cmd/admin/admin.go | Register `tenantCmd.AddCommand(newAutoMigrateCmd())` + root Long usage line | this commit |
| docs/tickets/TKT-329-admin-tenant-automigrate.md | Status draft→in-progress, Decision log +3 rows, ACs ticked, Verification filled | this commit |

## Risks / open questions

- AutoMigrate against an existing tenant schema can add missing tables + columns and retype some attributes. First-run convergence only: convergence is guaranteed on the first run against an absent/partial schema, not on a rerun against a converged schema. Known vendored-bun rerun limitation (bun v1.2.18, reproduced 2026-11-08 on pgtest, incl. on an `EnsureTenantSchema`-converged schema): the diff plans spurious ALTERs on converged schemas for this model set — e.g. `ALTER COLUMN "pubkey" SET DEFAULT []`, invalid SQL — so a rerun on a converged schema may fail exit 1 (no tables dropped; table count unchanged through the failed reruns in Verification). Operators should dry-run first on first use, and use `--dry-run` (`already-converged`) or `admin tenant backfill-columns` as the converged-schema check instead of re-running automigrate. The vendored diff is not patched in this ticket (out of scope per the second QA-stage review, 05a176b2-gradued B row in `## Audit`).
- `WithModel` takes variadic models — confirm the exact `db.Models.TenantModels()...` spread against the vendored `bun/migrate` API at build time.
