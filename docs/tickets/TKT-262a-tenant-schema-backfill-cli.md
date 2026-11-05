<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-262a — admin CLI tenant schema backfill (one slug or all) + core dev auto-backfill for the default tenant slug from env

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-lead (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Parent:** [TKT-262](TKT-262-tenant-schema-column-convergence.md)
- **Blocked by:** none — TKT-262 (the convergence pass this ticket calls) is done
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`

## Goal

An operator can converge any existing tenant schema (or every tenant schema) to the model column shape with one CLI command, and a dev `core serve` boot converges the default tenant's schema automatically — both through the single `models` convergence pass TKT-262 built, invoked by two callers, never through a second additive-column implementation.

## Background / context

Measured at the cut (2026-11-06), not asserted:

- **The convergence pass exists and is owner-labelled.** [TKT-262](TKT-262-tenant-schema-column-convergence.md) is `done` and owns the model-sourced additive-column pass: `TenantSchemaNeedsColumnConvergence(ctx, db, schema)` (the probe) and `EnsureTenantColumns(ctx, db, slug)` (the columns-only pass) in `apps/core/internal/models/tenant_column_convergence.go`, plus the same column pass running inside `EnsureTenantSchema`'s transaction (`apps/core/internal/models/tenant.go`) for the provision/seed doors. TKT-262's own close record states the precedent this ticket follows: **one implementation, two callers** — provision/seed call `EnsureTenantSchema`, the request-path legs call `EnsureTenantColumns`, and no caller hand-rolls DDL.
- **The columns-only call was chosen by TKT-262 for load-bearing reasons this ticket inherits:** it needs only `ALTER` on the tenant's own tables (the full `EnsureTenantSchema` additionally installs database extensions, which fails closed on a `NOSUPERUSER` venue — measured `permission denied to create extension "vector"` on the sanctioned 15432 venue), and it carries no TKT-154 UUID preflight. The CLI and the dev boot path must call `EnsureTenantColumns`, not the full pass.
- **No operator backfill command exists.** The admin CLI (`apps/core/cmd/admin`, cobra) has `tenant create`, `tenant rm`, and `tenant seed` (`admin.go`, `seed.go`) but no schema-convergence command; `grep -rn "backfill" apps/core/cmd/admin` is empty of a tenant-column command at the cut. The seed command is the shape precedent: thin cobra handler in `cmd/admin`, logic in a testable package (`internal/seed`), `--dry-run` plan mode, `Run` + `os.Exit(1)` on failure.
- **No default-tenant env var exists.** `grep -rn "DEFAULT_TENANT\|DefaultTenant" apps/core --include='*.go'` is empty at the cut; `config.LoadConfig` (`apps/core/internal/config/config.go`) carries no tenant-slug field. The core server dev schema gate is `CSPRNG_AUTO_MIGRATE=1` in `server.Run` (`apps/core/internal/server/server.go`), which today runs `runDevAutoMigrate` for the public schema only and logs a `Warn` + continues on failure; `cmd/core/main.go` maps a `--auto-migrate` flag onto that env var. `isProductionEnvironment` (`availability_wiring.go`) classifies `prod` / `production` / `staging` as production.
- **Tenant listing has a canonical source.** `public.tenants` carries the `slug` (`internal/models/public.go` / `tenants_bun.go`), and `seed.ResolveTenantID` maps a slug to its canonical row before any I/O — the `--all` loop lists slugs from `public.tenants` and resolves each the same way.

## Scope

| Interface / surface | This ticket (TKT-262a) owns | Owning ticket of the other half |
| ------------------- | --------------------------- | ------------------------------ |
| `models` convergence pass | **Does not own. Consumed, not modified.** Both callers invoke `models.EnsureTenantColumns` (and the probe `models.TenantSchemaNeedsColumnConvergence` for dry-run); the inventory, probe, and ALTER rendering stay exactly as TKT-262 landed them. No edit to `apps/core/internal/models/` is in this ticket's scope | TKT-262 (done) owns the pass; any change to the inventory or rendering is a new ticket under TKT-262, not a silent act inside this one |
| Admin CLI command surface | The `admin tenant backfill-columns` cobra command: flags `--slug` / `--all` / `--dry-run`, validation, per-tenant loop, output lines, exit codes, and the thin-handler + logic-package split mirroring `tenant seed` | — (this is the owner) |
| Core server dev boot behaviour | The `CSPRNG_DEFAULT_TENANT_SLUG` config field, the dev-only gate in `server.Run`, the boot helper that calls `models.EnsureTenantColumns` for the one default slug, and the loud production skip | — (this is the owner) |
| Retyping of existing columns | **Does not own.** Neither caller retypes anything; the pass only adds missing columns | TKT-154 owns retyping |
| Chain migrations / new columns | **Does not own.** No model field, no migration file, no ERD change | The Go-first chain (migration policy §1) owns those; this ticket adds none |
| RLS policy | **Does not own.** No `CREATE POLICY`, no tenant isolation change | RLS-in-Go policy owners |

- In scope:
  - The `admin tenant backfill-columns` command (`--slug` for one tenant or `--all` for every tenant in `public.tenants`, `--dry-run` plan mode, pinned exit codes and output shape).
  - The per-tenant backfill operation, which is a call to `models.EnsureTenantColumns` per slug — the convergence logic is consumed, never duplicated (see the shared-implementation boundary below).
  - The core server dev auto-backfill: `CSPRNG_DEFAULT_TENANT_SLUG` read through `config.LoadConfig`, running `models.EnsureTenantColumns` for that one slug at boot, dev-gated so production refuses/skips loudly and boot never blocks on it.
  - Unit and venue tests for both halves, under the scoped Go gates (coverage at or above the 60 percent internal floor).
- Out of scope / non-goals:
  - Chain migrations, new columns, retyping (TKT-154 owns retyping), any RLS policy change.
  - Modifying `apps/core/internal/models/` in any way (the pass is consumed, not changed).
  - Provision-time or seed-time convergence (already covered by `EnsureTenantSchema`'s internal column pass — that is the first caller pair).
  - A second additive-column implementation anywhere (hand-rolled ALTER loop, catalog diff, or `information_schema` reader in `cmd/admin` or the server boot path) — both halves call the models pass (see AC10).

**Shared-implementation boundary (user correction, binding).** Both paths — the admin CLI backfill and the core dev boot auto-backfill — MUST share one logic implementation: the `models` convergence pass (`EnsureTenantColumns`, with the probe `TenantSchemaNeedsColumnConvergence` for dry-run). Neither half may contain its own additive-column logic: no `ADD COLUMN` rendering, no catalog diff, no `information_schema.columns` reader in `cmd/admin` or in the server boot path. The CLI and the boot helper are two callers of the same models function, exactly the one-implementation-two-callers shape TKT-262 established. AC10 machine-checks this boundary with a grep bar, so it cannot pass by prose alone.

## Prerequisites

Live infra for the venue-backed tests: the sanctioned scratch venue at `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest` (role `csprngtest_app`, database `csprngtest`, port 15432 — never 5432). Probe 15432 before use; if unreachable, record the missing path and stop (never improvise a venue, never fall back to the durable cluster). Test venue mechanism (pinned, TKT-050b precedent): a package const for the sanctioned scratch DSN (no env indirection, no 5432 fallback), a ping helper that `t.Skipf`s loudly when 15432 is unreachable, and tenant schemas created via `EnsureTenantSchema` on a scratch admin handle — the AC grep bars count `--- PASS` lines, so a silent skip fails the bar rather than passing it. Never keep anything on the venue that would be missed (pod-scoped `emptyDir`, recreated on pod restart).

## Implementation details

- **Command surface (exact).** `admin tenant backfill-columns` (file `apps/core/cmd/admin/backfill.go`, registered on the existing `tenantCmd` group in `admin.go`, plus one line in the root `Long` help listing it). Flags, following the `tenant seed` idiom (`seed.go`):
  - `--slug string` — one tenant slug; conflicts with `--all`.
  - `--all` — every slug in `public.tenants` (`SELECT slug FROM public.tenants ORDER BY slug`, explicit columns, via the Bun `models.Tenant` select).
  - `--dry-run` — plan mode: resolve slugs, probe with `models.TenantSchemaNeedsColumnConvergence`, print, write nothing.
  - No `--allow-non-dev` flag and no env dry-run twin (see the Decision log).
- **Exit codes (exact).** `0` = complete (every addressed tenant converged, or dry-run printed); `1` = runtime failure (dial error, single-slug converge error, or any `--all` tenant failed); `2` = usage error (neither `--slug` nor `--all`, both given, or an invalid/unresolvable slug). Validation happens before any I/O; the handler mirrors `tenant seed` (`Run` + `os.Exit(1)` on error, with `os.Exit(2)` on the usage path).
- **Output shape (exact, one line per slug plus a summary line).** Apply: `slug=<slug> result=converged` or `slug=<slug> result=failed err=<err>`. Dry-run: `slug=<slug> result=needs-convergence`, `slug=<slug> result=converged`, or `slug=<slug> result=missing-schema` (schema absent from `information_schema.schemata`; an apply against a missing schema reports `result=failed`). Summary: `backfill done: tenants=<n> already-converged=<a> converged=<c> needs-convergence=<x> failed=<k>` (apply runs report `needs-convergence=0`; dry-runs report `converged=0`).
- **The operation (exact calls, per slug).** Resolve the slug against `public.tenants` first (unknown slug → usage exit `2`, `seed.ResolveTenantID` precedent for the error message shape). Apply: `models.EnsureTenantColumns(ctx, adminDB, slug)`. Dry-run: `models.TenantSchemaNeedsColumnConvergence(ctx, adminDB, schema)` with `schema` from `models.SchemaName(slug)`. The admin handle is a `*bun.DB` opened from `cfg.DatabaseURL` with the same pgx-stdlib construction as `seed.OpenStore` / `cmd/migrate` (`sql.Open("pgx", dsn)` + `bun.NewDB` over `pgdialect`). The models package is **not modified**; its `slug`-takes-slug signature (`tenantID` is the slug, `SchemaName` re-derives `tenant_<slug>`) is why resolution precedes the call.
- **Partial failure (`--all`).** Continue past a failing tenant: print its `result=failed` line, converge the rest, print the summary, exit `1` if `failed ≥ 1` and `0` otherwise. Single-slug failure exits `1` immediately after its `result=failed` line. Idempotency: `EnsureTenantColumns` probes before altering, so re-runs are no-ops (a second run reports `already-converged=<n>`, `converged=0`).
- **Logic placement (exact).** `apps/core/cmd/admin/backfill.go` holds the cobra wiring and a thin handler only; the loop, validation, and listing live in a new testable package `apps/core/internal/backfill` (`backfill.go`), mirroring `internal/seed`'s split. The package exports `Run(ctx, db, opts)`-shaped logic the handler calls, so unit tests drive the loop without cobra and the AC bars count named test passes.
- **Dev auto-backfill (exact).** New config field `DefaultTenantSlug` in `config.LoadConfig`, read via `config.GetEnv("CSPRNG_DEFAULT_TENANT_SLUG", "")` (house `GetEnv` helper, never a literal at the call site). In `server.Run`, immediately after the existing `CSPRNG_AUTO_MIGRATE` block, a pure gate `shouldRunDevTenantBackfill(autoMigrate, env, slug string) bool` returns true only when `autoMigrate == "1"`, `slug != ""`, and `!isProductionEnvironment(env)`. A helper `runDevTenantBackfill(ctx, databaseURL, slug string) error` opens the admin handle and calls `models.EnsureTenantColumns(ctx, db, slug)` — the same models function the CLI calls (one implementation, two callers). Posture: when `slug != ""` and the gate is false because `isProductionEnvironment(env)`, log a loud `Warn` (slug named, skip stated) and never run; a dev failure logs `Warn` and boot continues (the `runDevAutoMigrate` posture at `server.go` — a dev convenience never blocks boot); a dev success logs `Info`. An empty slug with `CSPRNG_AUTO_MIGRATE=1` does nothing and logs nothing per-tenant.
- **Tests (exact names, exact venues).** `apps/core/cmd/admin/backfill_test.go` / `internal/backfill/backfill_test.go` (venue const DSN, loud skip): `TestBackfillColumnsDryRunReportsDrift`, `TestBackfillColumnsConvergesSingleSlugLive`, `TestBackfillColumnsAllContinuesPastFailure`, `TestBackfillColumnsUnknownSlugIsUsageError`, `TestBackfillColumnsHelpListsFlags`. `apps/core/internal/server/` (one new test file): `TestDevTenantBackfillGateDevOnly` (pure gate: dev+slug+automigrate true; production false; empty slug false; automigrate off false). `apps/core/internal/config/config_test.go`: `TestDefaultTenantSlugFromEnv` (set/unset).

## Plan

1. **backend-lead:** build `internal/backfill` around the `models.EnsureTenantColumns` / probe calls (slug resolution, `--all` listing from `public.tenants`, loop with continue-on-error, output lines, exit-code mapping) and the thin `cmd/admin/backfill.go` cobra command + registration; drive the venue tests named above until they pass.
2. **backend-lead:** add `DefaultTenantSlug` to `config.LoadConfig`, the gate + helper in `server.Run`, and `TestDevTenantBackfillGateDevOnly` + `TestDefaultTenantSlugFromEnv`.
3. **backend-testing / backend-qa:** run the AC bars below from `apps/core` (scoped `go vet`, scoped `go test` with coverage, CLI help and slug/all dry-run bars, grep bar proving one implementation); fix until green.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./cmd/admin/ ./internal/backfill/ ./internal/server/ ./internal/config/ -count=1 -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./cmd/admin/ ./internal/backfill/ ./internal/server/ ./internal/config/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Cut as lettered child **TKT-262a** of TKT-262, `draft`, **P3**, responsible **backend-lead**; lifecycle roster names **project-manager** as author/cutter and no supervisor as a lifecycle agent | TKT-262 is the convergence owner: it owns the pass (`EnsureTenantColumns`, probe, `EnsureTenantSchema` column pass) and states the one-implementation-two-callers shape this ticket extends. `ls docs/tickets/TKT-262*` shows only the parent, so letter `a` is free; `node scripts/gate-ticket-uniqueness.mjs` → PASS (485 files, 308 unique IDs). P3 per the README bands: enabling work on the accepted TKT-262 decision while nothing is currently broken — the error-gated retry already heals live stores, so there is no live-path defect. backend-lead because the slice is Go backend only (admin CLI + server boot, no schema, no frontend) | Sequential top-level number (rejected: the work is a direct caller extension of the done convergence pass, so the lettered-child shape keeps the owner map honest); P1 (rejected: nothing returns a wrong answer to a real caller today — the request-path retry covers it); P5 (rejected: this is a deliverable operator/dev tool, not a pipeline or venue change) |
| 2026-11-06 | One shared implementation: both halves call `models.EnsureTenantColumns` (probe for dry-run); the models package is consumed, not modified (user correction, recorded as binding) | The column inventory is model-sourced via `ddlparity.FromBun` over `TenantModels()` inside the models package; any second renderer in the CLI or boot path would re-derive that inventory by hand and drift from the parity gate TKT-262 relies on. TKT-262 set the precedent — one implementation (the column pass), two callers (provision/seed via `EnsureTenantSchema`, request-path legs via `EnsureTenantColumns`) — and this ticket is the same shape with two more callers. AC10 machine-checks the boundary | Duplicate ALTER logic in the CLI and the boot path (rejected: two inventories of the same model columns, two idempotence rules, two failure postures — the exact drift the TKT-262 gate exists to prevent); calling full `EnsureTenantSchema` from the CLI/boot (rejected: it installs database extensions, which fails closed on a `NOSUPERUSER` venue — measured `vector` permission denied on 15432 — and couples emergency convergence to the TKT-154 preflight; `EnsureTenantColumns` needs only `ALTER` on the tenant's own tables) |
| 2026-11-06 | Command `admin tenant backfill-columns`, flags `--slug` / `--all` / `--dry-run`, exit codes `0` / `1` / `2`, `--all` continues past failures and exits `1` if any tenant failed | `tenant seed` is the tree precedent for an operator tenant command (cobra group under `tenant`, `--slug` validation before I/O, `--dry-run` plan mode, `os.Exit(1)` on failure) and this command deliberately mirrors it so operators learn one shape. `backfill-columns` names the columns-only pass it runs, not a migration (no chain migration is touched). Continue-on-error for `--all` because a fleet sweep that aborts on tenant 3 of 40 leaves the remaining 37 unreported and unconverged; the summary line + non-zero exit make the partial state loud instead of silent | `admin tenant migrate` or `backfill-schema` (rejected: the pass adds columns only and runs no migration chain — the name must not imply either); abort-on-first-failure for `--all` (rejected: hides the rest of the fleet behind one bad tenant); seed-style `--allow-non-dev` / `CSPRNG_BACKFILL_DRYRUN` env twin (rejected: this is a DB-direct operator tool with the same trust as `core migrate up`, which runs in production by design — gating it to loopback would refuse its primary use; and an operator-invoked command needs no ambient env alias, unlike seed which `dev.sh` invokes) |
| 2026-11-06 | New env var `CSPRNG_DEFAULT_TENANT_SLUG` surfaced as `config.DefaultTenantSlug`, and the dev boot backfill rides the existing `CSPRNG_AUTO_MIGRATE=1` gate | No default-slug env var exists in the tree (grep-verified empty at the cut), so one must be introduced; `CSPRNG_` prefix + `GetEnv` inside `LoadConfig` follows the house shape (`CSPRNG_AUTO_MIGRATE`, `CSPRNG_ALLOW_SEED`, `CSPRNG_BOOTSTRAP_SESSION_TTL`). Riding `CSPRNG_AUTO_MIGRATE` keeps a single dev opt-in for dev-only schema mutation — the flag's whole meaning is "mutate dev schema directly without versioned SQL", which is exactly this backfill's class | An independent `CSPRNG_TENANT_BACKFILL=1` gate (rejected: two knobs for one dev-only mutation surface; a second env var invites half-armed states); a hardcoded default slug (rejected: tenant identity is environment data, never a literal — and the env var is what makes the behaviour testable); running the backfill in production boot (rejected: unversioned DDL at boot is the migration-policy anti-pattern — production schema change goes through `core migrate up`; the boot path therefore skips loudly in production and the CLI is the production door) |

## Acceptance criteria

<!-- AC standard: one checkable outcome per AC, each with its own mechanical pass bar (exact command + expected exit/output). -->

- [ ] **AC1 — command help lists the three flags.** Pass bar: `cd apps/core && go build -o ./tmp/admin ./cmd/admin && ./tmp/admin tenant backfill-columns --help` → exit `0`, and the output contains each of `--slug`, `--all`, `--dry-run` (three `grep -c` counts each `≥ 1`).
- [ ] **AC2 — neither `--slug` nor `--all` is a usage error.** Pass bar: `cd apps/core && ./tmp/admin tenant backfill-columns` (binary from AC1) → exit `2`.
- [ ] **AC3 — `--slug` and `--all` together are a usage error.** Pass bar: `cd apps/core && ./tmp/admin tenant backfill-columns --slug acme --all` → exit `2`.
- [ ] **AC4 — an unresolvable slug is a usage error before any DDL.** Pass bar: `cd apps/core && DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' ./tmp/admin tenant backfill-columns --slug no-such-tenant` → exit `2` with the `tenant with slug "no-such-tenant" not found` line; and `cd apps/core && go test ./internal/backfill/ -run 'TestBackfillColumnsUnknownSlugIsUsageError' -count=1 -v 2>&1 | grep -cE '^--- PASS: TestBackfillColumnsUnknownSlugIsUsageError \('` → exit `0` with count `1`.
- [ ] **AC5 — dry-run probes and writes nothing.** Pass bar: `cd apps/core && go test ./internal/backfill/ -run 'TestBackfillColumnsDryRunReportsDrift' -count=1 -v 2>&1 | grep -cE '^--- PASS: TestBackfillColumnsDryRunReportsDrift \('` → exit `0` with count `1` (the test proves a drifted schema reports `result=needs-convergence` and its catalog is unchanged after the run).
- [ ] **AC6 — single-slug apply converges and rows survive.** Pass bar: `cd apps/core && go test ./internal/backfill/ -run 'TestBackfillColumnsConvergesSingleSlugLive' -count=1 -v 2>&1 | grep -cE '^--- PASS: TestBackfillColumnsConvergesSingleSlugLive \('` → exit `0` with count `1` (pre-existing rows intact, probe false after the run).
- [ ] **AC7 — `--all` continues past a failing tenant and exits non-zero.** Pass bar: `cd apps/core && go test ./internal/backfill/ -run 'TestBackfillColumnsAllContinuesPastFailure' -count=1 -v 2>&1 | grep -cE '^--- PASS: TestBackfillColumnsAllContinuesPastFailure \('` → exit `0` with count `1` (one tenant's failure is reported, the other tenant converges, the run returns an error so the CLI exits `1`).
- [ ] **AC8 — prod guard / env plumbing, CLI help and slug/all dry-run smoke.** Pass bar: `cd apps/core && DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' ./tmp/admin tenant backfill-columns --all --dry-run` → exit `0`, and `grep -c '^slug='` on its output `≥ 1` with a `backfill done:` summary line present; and `cd apps/core && go test ./internal/config/ -run 'TestDefaultTenantSlugFromEnv' -count=1 -v 2>&1 | grep -cE '^--- PASS: TestDefaultTenantSlugFromEnv \('` → exit `0` with count `1`.
- [ ] **AC9 — dev auto-backfill gate is dev-only and testable.** Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestDevTenantBackfillGateDevOnly' -count=1 -v 2>&1 | grep -cE '^--- PASS: TestDevTenantBackfillGateDevOnly \('` → exit `0` with count `1` (cases: dev + slug + `CSPRNG_AUTO_MIGRATE=1` true; production env false; empty slug false; auto-migrate off false).
- [ ] **AC10 — one implementation, machine-checked.** Pass bar: `grep -rn 'ADD COLUMN' apps/core/cmd/admin apps/core/internal/server --include='*.go' | grep -v '_test.go'` → exit `1` with zero matches; `grep -rn 'information_schema.columns' apps/core/cmd/admin --include='*.go' | grep -v '_test.go'` → exit `1` with zero matches; and `grep -rn 'EnsureTenantColumns' apps/core/cmd/admin apps/core/internal/server/server.go --include='*.go' | grep -v '_test.go'` → exit `0` with count `≥ 2` (one call site per door: the CLI and the boot helper).
- [ ] **AC11 — scoped static gate.** Pass bar: `cd apps/core && go vet ./cmd/admin/ ./internal/backfill/ ./internal/server/ ./internal/config/` → exit `0`, no diagnostics.
- [ ] **AC12 — scoped coverage floor.** Pass bar: `cd apps/core && go test ./cmd/admin/ ./internal/backfill/ ./internal/server/ ./internal/config/ -count=1 -cover` → the per-package `coverage: N% of statements` line for EACH of the four packages reads `≥60%` (the repo `internal/` floor); and no `--- FAIL` line outside a named pre-existing set recorded in `## Verification` if one exists.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **`--all` fleet size:** the sweep is O(tenants) DDL probes + one `ALTER` per missing column; on a large fleet this is an operator-run duration, not a boot cost. The dev boot path addresses exactly one slug, so the migration-policy objection to O(tenants) AutoMigrate iteration does not apply to boot.
- **Production `--all` blast radius:** the CLI is the production door (no loopback guard, Decision log row 3). Mitigations pinned: per-slug probe output, continue-on-error with a loud summary, idempotent re-runs, and `--dry-run` for a pre-flight inventory.
- **A tenant whose schema is missing tables:** the probe reports `false` for missing tables (TKT-262's loud-broken-provisioning rule), so dry-run reports `result=converged` unless the schema itself is absent (`result=missing-schema`) — a provision defect surfaces as an apply `result=failed`, never silently papered over.
- **Migration number drift does not apply:** this ticket adds no migration, so there is no number to re-derive.
- **House rule 5 (no running services):** the venue tests need the sanctioned scratch venue (`pgtest`, port 15432) and no other infra; if 15432 is closed, probe it and record the venue as unreachable — never fall back to 5432, where RLS assertions are vacuous.

## Files touched (TKT-262a)

| File | Change the implementation will make | Commit |
| ---- | ----------------------------------- | ------ |
| `apps/core/cmd/admin/backfill.go` | New `admin tenant backfill-columns` cobra command (thin handler: flags, validation, exit codes) | <SHA> |
| `apps/core/cmd/admin/admin.go` | Register the command on `tenantCmd` + one root-help line | <SHA> |
| `apps/core/cmd/admin/backfill_test.go` | `TestBackfillColumnsHelpListsFlags` + handler-level flag/exit tests | <SHA> |
| `apps/core/internal/backfill/backfill.go` | New logic package: slug resolution, `--all` listing from `public.tenants`, loop, output lines, exit-code mapping — calls `models.EnsureTenantColumns` / probe, contains no DDL rendering of its own | <SHA> |
| `apps/core/internal/backfill/backfill_test.go` | `TestBackfillColumnsDryRunReportsDrift`, `TestBackfillColumnsConvergesSingleSlugLive`, `TestBackfillColumnsAllContinuesPastFailure`, `TestBackfillColumnsUnknownSlugIsUsageError` (venue const DSN, loud skip) | <SHA> |
| `apps/core/internal/config/config.go` | `DefaultTenantSlug` field via `GetEnv("CSPRNG_DEFAULT_TENANT_SLUG", "")` | <SHA> |
| `apps/core/internal/config/config_test.go` | `TestDefaultTenantSlugFromEnv` | <SHA> |
| `apps/core/internal/server/server.go` | `shouldRunDevTenantBackfill` gate + `runDevTenantBackfill` helper in `Run`, after the `CSPRNG_AUTO_MIGRATE` block; loud production skip; warn-and-continue failure posture | <SHA> |
| `apps/core/internal/server/server_dev_backfill_test.go` | `TestDevTenantBackfillGateDevOnly` | <SHA> |
| `docs/tickets/TKT-262a-tenant-schema-backfill-cli.md` | This ticket | cut commit `docs(tickets): cut TKT-262a backfill cli and dev auto-backfill` |
| `docs/tickets/README.md` | New TKT-262a index row (PM-owned) | cut commit |
| `docs/tickets/TKT-262-tenant-schema-column-convergence.md` | Append-only decision-log row recording this cut | cut commit |
| `docs/sessions/2026-11-06.md` | New timestamped section recording this cut | cut commit |
