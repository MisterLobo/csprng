<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: admin tenant automigrate CLI — Bun AutoMigrate against one tenant schema

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, database, dx
- **Status:** in-progress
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
  - Idempotent: re-runs on a converged schema are no-ops.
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
  - Long help documents: one-tenant-only scope, dev-gated, idempotent, exit codes 0/1/2, and the policy note (never in CI/staging/prod; prod uses `core migrate up`).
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

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-08 | backend-testing | `cd apps/core && go test ./cmd/admin/ -run TestAdminTenantAutomigrate -coverprofile=coverage.out -v` + `go tool cover -func=coverage.out` | Exit 0; 5/5 PASS; package coverage 34.7%, cover-func total 35.9% (automigrate.go: newAutoMigrateCmd/validateAutoMigrateOptions/guardAutoMigrateDeployEnv 100%, runAdminTenantAutomigrate 0% — DB path, hermetic suite by design). AC4 corroborated; ACs not re-marked beyond this lane's verification. `go vet` not run (QA lane owns static). Broader `go test ./...` in apps/core → exit 1 on 4 pre-existing `internal/server` failures (TestStoreWrappedKeysJWTLiveVenueStores, TestStoreWrappedKeysLiveVenue, TestComposedSearchDenialWritesOneDenyPathAuditRecord, TestComposedSearchWritesAuditRow) unrelated to this ticket's slice (cmd/admin only) — recorded, not fixed here; belongs to backend-dev. |
| 2026-11-08 | backend-qa | `cd apps/core && go vet ./cmd/admin/` + `gofmt -l apps/core/cmd/admin/` (static gate only; no `go test ./...` — testing lane owns it) | `go vet ./cmd/admin/` → exit 0, no output (clean). `gofmt -l apps/core/cmd/admin/` → exit 0, lists ONE file: `apps/core/cmd/admin/b1_test.go` (pre-existing, last touched by `195b292c9` / `10fcb6351`, not a TKT-329 file — trailing formatting of `mustContain`; NOT fixed here per static-only scope). Ticket-scoped files verified clean separately: `gofmt -l apps/core/cmd/admin/automigrate.go apps/core/cmd/admin/automigrate_test.go apps/core/cmd/admin/admin.go` → empty (clean). No code changed by this lane. |
| 2026-11-08 | backend-lead | QA-stage code review of `25eb328f` (`apps/core/cmd/admin/automigrate.go`, `automigrate_test.go`, `admin.go`); preconditions verified (see detail below) | **grade B — REQUESTED-CHANGES, ticket stays open, NOT closed.** Per-criterion: A=A, B=A, C=A, D=B, E=B, F=A, G=A. Two findings, one fix: the real-DB path `runAdminTenantAutomigrate` (`automigrate.go:111`, 0.0% coverage, never booted — no live/scratch-venue run in Verification) is the ticket's only real behaviour; D (prod mode unexercised) and E (the one new path untested) both fail the A bar on it. Everything else is genuinely A-grade (sibling-pattern fidelity, fail-closed guards before any dial, single-schema construction, hermetic validators at 100%, build/vet/gofmt/staticcheck clean re-run by this lane). Fix: exercise the DB path once against the sanctioned `pgtest` venue (15432, never 5432) — `--dry-run` at minimum, ideally a real `Migrate` against a scratch schema — paste the output in `## Verification`, and re-run this review. Full per-criterion evidence below. |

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
| apps/core/cmd/admin/automigrate.go | New command file (`newAutoMigrateCmd` + `runAdminTenantAutomigrate` + hermetic validators) | this commit |
| apps/core/cmd/admin/automigrate_test.go | New tests (`TestAdminTenantAutomigrate*`, 5 tests) | this commit |
| apps/core/cmd/admin/admin.go | Register `tenantCmd.AddCommand(newAutoMigrateCmd())` + root Long usage line | this commit |
| docs/tickets/TKT-329-admin-tenant-automigrate.md | Status draft→in-progress, Decision log +3 rows, ACs ticked, Verification filled | this commit |

## Risks / open questions

- AutoMigrate against an existing tenant schema can add missing tables + columns and retype some attributes; on a converged schema it is a no-op. Operators should dry-run first on first use.
- `WithModel` takes variadic models — confirm the exact `db.Models.TenantModels()...` spread against the vendored `bun/migrate` API at build time.
