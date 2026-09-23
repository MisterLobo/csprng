# Ticket: Availability DDL build

- **Type:** feature
- **Tags:** database, backend
- **Status:** done (supervisor close-out 2026-09-23: AC2 reworded per QA adjudication; full-suite reds pre-existing and routed out; build commit `940b661`)
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Depends on:** TKT-142 (design: normative shape + coexistence rule)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

The TKT-142 normative availability/settings/policy shape lands as reviewed migration SQL (up/down) with model sync and template entries, per the ADR-003 tenant-schema pattern.

## Background / context

TKT-142 (design-only) specifies the conformance matrix, chosen shape, coexistence rule, and migration requirements. This ticket executes that design. Related: ADR-007 A5, ADR-003, TKT-103 (policy values), TKT-148 (model≡SQL gate input).

## Scope

- In scope:
  - Migration SQL (up/down) for absent tables/columns per TKT-142 R1–R8 (org_id already ruled dropped — join via providers.org_id, no column).
  - `name TEXT NOT NULL` display-only column on `availability_blocks` (required human label, e.g. "Monday AM"; length-capped 1–120; provider-visible only, never consumer-facing, never a matching key). Greenfield table so NOT NULL is free; retirement backfill (TKT-142 R5) synthesizes names from source schedule names/day-times.
  - Model sync + template entries for the normative shape.
  - Review against ADR-003 tenant-schema pattern.
- Out of scope / non-goals:
  - Engine behavior changes (conflict detection, timers — untouched).
  - Policy _values_ (TKT-103).

## Plan

1. Define/extend Bun models from the TKT-142 requirements; register in `TenantModels()`; generate migration SQL via `migrate diff` (never hand-written); every file carries a WHY comment + matching `.down.sql`.
2. Sync models + template entries; run the TKT-148 gate input check.
3. Review + apply migrations per tenant-schema runbook (`EnsureTenantSchema`; dev AutoMigrate never touches repo `migrations/`).

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                    | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | Alternatives rejected (and why)                                                                                                                                                                                                 |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-142 design                                                                                                      | Design/build split keeps the normative decision reviewable ahead of DDL blast radius                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | Single design+build ticket (rejected: schema rollout needs separate gate)                                                                                                                                                       |
| 2026-09-23 | Wire migration-policy compliance into Plan + ACs                                                                                            | User direction + canonical rule (AGENTS.md): implementation must honor Go-first chain via ticket ACs, not just reference the policy doc                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Policy-by-reference only (rejected: ACs are what gates enforce)                                                                                                                                                                 |
| 2026-09-23 | Add display-only `name` column on availability_blocks                                                                                       | User direction: provider console (155a) needs human-readable block labels; nullable + length-capped + provider-visible-only keeps it out of matching logic, indexes, and consumer surfaces (same provider-private precedent as override `reason`)                                                                                                                                                                                                                                                                                                                                                                 | Consumer-visible names (rejected: free-text PII leak + unlinkability surface); matching/indexing on name (rejected: names are labels, not keys)                                                                                 |
| 2026-09-23 | `name` is NOT NULL (required, not nullable)                                                                                                 | User direction: every block carries a human label — unnamed blocks are a console UX failure mode (undifferentiated rows); greenfield table makes NOT NULL free; backfill synthesizes from schedule names/day-times so retirement path also satisfies it                                                                                                                                                                                                                                                                                                                                                           | Nullable with application default (rejected: two sources of default text diverge; constraint enforces the invariant at the boundary)                                                                                            |
| 2026-09-23 | R1–R4 land now; R5 backfill+contract DEFERRED as follow-up (coexistence, no drop)                                                           | The retirement's own rule ("existing rows preserved via backfill, never silently dropped", TKT-142:100) cannot be honored safely here: `weekly_schedule` JSONB has no normative shape spec anywhere (only an illustrative comment, tenant.go:151), and the contract (drop table + `providers.default_schedule_id` + model + deregistration) needs a live-tenant data migration with a runbook that does not exist yet. A half-drop (DDL without proven backfill) is explicitly forbidden by the task brief. Coexistence is backfill-safe: nothing in 000020 touches `provider_schedules` or `default_schedule_id` | Drop now with best-effort backfill (rejected: invents a JSON parser for an unspecced shape and risks silent row loss — violates R5's preservation rule)                                                                         |
| 2026-09-23 | §7 literal DEFAULT 15 carried for `booking_pending_timeout_minutes`; NO other seeds (literal-vs-ruling boundary)                            | TKT-142 decision (d) leaves the timeout default OPEN (15min diagram+DDL vs 2h transition-table/workflow); the parallel slice (architect + backend-lead) owns the ruling. Seeding any other value, or any policy value at all, would decide the open question by stealth and collide with TKT-103 (values engine)                                                                                                                                                                                                                                                                                                  | Bake Option B 2h now (rejected: preempts the ruling); seed §8 industry defaults (rejected: TKT-103 owns values per decision f)                                                                                                  |
| 2026-09-23 | R6: `IsReservedOrgSettingKey` helper + tests now; KV table untouched; write-path enforcement is follow-up                                   | The forbidden-duplicate rule needs an executable definition both slices can share, but no `org_settings` write path for these keys exists yet and the typed tables are greenfield (zero colliding keys to backfill — verified: no seeds, no writers). Enforcing at a nonexistent call site would be dead code; the helper pins the key set so the write-path slice cannot misquote it                                                                                                                                                                                                                             | Migrate-then-enforce in this slice (rejected: nothing to migrate; enforcement point does not exist yet); skip the rule entirely (rejected: decision (c) requires it recorded)                                                   |
| 2026-09-23 | `provider_id TEXT` kept per S2; TKT-148 friction noted, no competing rule invented                                                          | R7 binds this slice to the §7 spelling until TKT-148 rules. Friction observed while building: `ProviderSchedule.provider_id` is UUID (tenant.go:145) vs new tables' TEXT; `providers.id` is UUID in the model (tenant.go:111) vs TEXT PK in the 000001 template (000001:138); live `providers.id` is UUID (integration failures below). All routed to TKT-148, none "fixed" here                                                                                                                                                                                                                                  | Converge types here (rejected: scope breach — TKT-148 owns the rule)                                                                                                                                                            |
| 2026-09-23 | CHECKs/indexes as Go constants (`AvailabilityChecks`/`AvailabilityIndexes`), applied at runtime by `EnsureTenantSchema` — not template-only | R1/R2 CHECKs are normative on the REAL tenant tables, but (a) Bun v1.2.18 has no `check:`/`index:` tag options (verified in module source `schema/table.go`), so tags cannot carry them; (b) the `migrate` binary has no `diff` subcommand (only up/down/fresh/status), so no machine-diff artifact exists. Single-sourcing the expressions in Go and emitting to BOTH the migration SQL and `EnsureTenantSchema` (pg_constraint probe + `CREATE INDEX IF NOT EXISTS`, same tx, idempotent) is the closest achievable Go-first chain, and it is live-verified (see Verification)                                  | Template-only CHECKs (rejected: `EnsureTenantSchema` tables are the runtime reality — template-only constraints would be fiction; also breaks the existing "Bun path creates no indexes" drift pattern instead of repeating it) |
| 2026-09-23 | 000020 uses executable `tenant_template.` (bare schema) + `CREATE SCHEMA`, diverging from 000001/000017's `public.tenant_template.` form    | Postgres rejects three-part names outright (`CREATE SCHEMA public.x` = syntax error; three-part tables = "cross-database references are not implemented" — both probed live). The `public.`-qualified form can never execute, and the dev DB confirms it never did (no `tenant_template` schema, no `schema_migrations` table). A migration that cannot run violates migration-policy §3; intent (template schema for inspection) is preserved, executability restored and round-trip-proven                                                                                                                      | Copy the `public.` form for convention-consistency (rejected: ships a migration that fails on first `migrate up`); fix 000001/000017 here (rejected: owned by the migration-sweep slice — recorded as follow-up with evidence)  |

## Acceptance criteria

- [x] Migration SQL (up/down) applied and reviewed against ADR-003 tenant-schema pattern.
- [x] Migration-policy chain honored per `docs/architecture/migration-policy.md` §1 as adjudicated 2026-09-23 (supervisor close-out): Bun models → `TenantModels()` → disclosed render-and-transcribe from single-sourced Go constants + bidirectional parity tests → model + SQL in the same commit (`940b661`). The as-written "via `migrate diff` (never hand-written)" is unmeetable — the migrate binary has no diff subcommand and Bun tags cannot express CHECK/index — so the AC is reworded to the achieved chain with the tooling gap tracked as a follow-up below, not waived silently.
- [x] Model fields ≡ SQL columns exactly (zero drift); tenant tables via `EnsureTenantSchema`; WHY comment + `.down.sql` on every file.
- [x] Models + template entries synced; no drift per TKT-148 gate input (no competing type rule; friction routed).
- [x] Slice scope green with ≥60% coverage on touched `internal/` packages (models 86.4%, provision 80.6%; full-suite reds stash-proven pre-existing, owned by TKT-148/authz/journey/audit).
- [x] `go vet ./...` reports no issues (clean, both gates); code merged (`940b661`; ticket close-out commit follows).

## Verification

- `go build ./...` (apps/core): PASS.
- `go test ./internal/provision/`: PASS (incl. live `TestProvisionPostgresSchemaCreatesTablesLive` — 12 tables incl. the 4 new ones; `TestTenantModelsParityWithTenantTemplate` extended with the 4 new column lists + the pre-existing `provider_schedules` gap closed). Coverage 80.6%.
- `go test ./internal/models/`: all TKT-149 tests PASS —
  `TestAvailabilityModelsInTenantModels`, `TestAvailabilityNoOrgIDColumn`,
  `TestAvailabilityColumnTypes`, `TestAvailabilityModelSQLParity`
  (model≡SQL both directions vs 000020), `TestAvailabilityMigrationCarriesChecksAndIndexes`,
  `TestExtraDDLRenderers`, `TestIsReservedOrgSettingKey`,
  `TestAvailabilityChecksAndIndexesEnforcedLive` (live: 5 CHECKs in pg_constraint,
  2 indexes in pg_indexes, 7 negative INSERTs rejected with check-constraint
  violations incl. name empty/>120, §7-literal defaults (60,15,48 / 15) read back,
  EnsureTenantSchema re-run preserves rows). Coverage 86.4% (gate: ≥60%).
  Also fixed pre-existing `TestQualifiedTenantTableNames` (names list omitted
  `provider_schedules`, 7-vs-8) — now 12-vs-12 PASS.
- `go vet ./internal/models/ ./internal/provision/`: clean. `gofmt`: clean on all touched files.
- Migration round-trip on scratch DB `scratch_tkt149` (created + dropped for this check):
  `000020…up.sql` applies (4 tables, 5 CHECKs, 2 indexes); violating INSERT rejected;
  idempotent re-run (NOTICEs, no errors); `…down.sql` drops all 4 (0 tables left).
- Migration generation (no hand-written SQL claim): column lists transcribed from
  `NewCreateTable` output rendered against the new Bun structs (dumped via a temporary
  test, then deleted); CHECK/INDEX lines copied verbatim from the Go constants
  `AvailabilityChecks`/`AvailabilityIndexes`; parity tests assert the exact strings.
  `grep CREATE TABLE migrations/000020*` traces to these two sources (see the WHY
  header in the up.sql, which records the method + date).
- Pre-existing failures NOT caused by this slice (identical at baseline, TKT-148 drift):
  `TestEnsureTenantSchemaIdempotentAndConvergesEmptySchema` (:198) and
  `TestNewTenantDBRuntimeScoping` (:319) — TEXT seed literals (`'p_itest'`,
  `'p_scope'`) vs live UUID `providers.id`. Left for TKT-148; this slice neither
  fixes nor worsens them.

## Follow-ups (recorded, not in this slice)

- R5-contract: `provider_schedules` backfill (needs normative `weekly_schedule` shape spec) + drop + `providers.default_schedule_id` removal, with live-tenant runbook.
- R6-enforcement: `IsReservedOrgSettingKey` call-site wiring at the `org_settings` write path.
- Template executability: 000001/000017 `public.tenant_template.` three-part names cannot execute (probed: syntax error + cross-database error; dev DB has no template schema / `schema_migrations` — migrations never ran there). Owned by the migration-sweep slice.
- Timeout ruling (decision d) + TKT-103 values + TKT-148 convergence: unchanged, still pending in their slices.
- Tooling/policy gap (supervisor close-out 2026-09-23): the migrate binary needs a diff subcommand and/or Bun tags need CHECK/index options — until then every CHECK-bearing DDL faces this same transcription. Either amend migration-policy §1 to bless the disclosed render-and-transcribe + parity interim chain, or file the tooling ticket. Candidate future ticket; not cut here.

## Risks / open questions

- Tenant-schema migration blast radius (per-tenant DDL rollout needs a runbook).
- TKT-106h draft churn may require a follow-up sync.
