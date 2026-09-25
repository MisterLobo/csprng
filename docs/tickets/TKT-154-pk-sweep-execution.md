# Ticket: PK sweep execution

- **Type:** patch
- **Tags:** database, backend
- **Status:** done (4/4 ACs; merged `05d20b0`; full suite green via TKT-176 close)
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Depends on:** TKT-148 (design: convergence rule + gate definition, which needs TKT-142)
- **Linked sessions:** `docs/sessions/2026-09-22.md`, `docs/sessions/2026-09-25.md`

## Goal

PK/FK types converge on the TKT-148 rule across booking, availability, `provider_schedules`, and template tables, with the `model≡SQL` gate wired to prevent re-drift.

## Background / context

TKT-148 (design-only, patch) specifies the type inventory, convergence rule, `provider_schedules`/template sync plan, 106h factory checklist, and gate definition. This ticket applies the changes. Related: ADR-007 §7, TKT-106h, TKT-142 (shape).

## Scope

- In scope:
  - PK/FK type changes per the convergence rule.
  - `provider_schedules`/template sync + 106h factory refresh.
  - `model≡SQL` gate wiring (automated check or manual gate with owner).
- Out of scope / non-goals:
  - Shape choice itself (TKT-142).
  - Heavy data-backfill execution (separate migration ticket if needed).

## Plan

1. Apply type changes + sync `provider_schedules`/template definitions.
2. Refresh-note the 106h factories per the checklist.
3. Wire the `model≡SQL` gate; verify zero violations.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                     | Reasoning                                                                                                                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                                                                                                                                                    |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as patch build split from TKT-148 design                                                                                                                 | Type convergence must wait for the TKT-142 shape; patch scope keeps it review-light                                                                                                                                                                                                                                                                                                | Converging before the shape lands (rejected: rework risk)                                                                                                                                                                                          |
| 2026-09-25 | Run fail-closed entity-key preflight + conversion inside the one-schema `EnsureTenantSchema` transaction                                                     | `CREATE TABLE IF NOT EXISTS` cannot retype existing TEXT columns. A per-tenant path honors the no-cross-tenant-AutoMigrate rule, validates every affected value before the first ALTER, rejects semantic duplicates/orphans/cross-provider schedules, and rolls back without guessing identity. Local `lock_timeout=5s` / `statement_timeout=5min` bounds preflight + rewrite risk | Loop one versioned migration over every tenant (rejected: unbounded lock/rewrite blast radius); leave conversion to `IfNotExists` (rejected: it cannot alter existing columns); auto-generate/replace IDs (rejected: destroys referential meaning) |
| 2026-09-25 | Use disclosed render-and-transcribe for `000021`, sourced by `TenantEntityIDTypeConversions` and extended parity tests                                       | `go run ./cmd/migrate diff` still returns `unknown command "diff"`; Bun v1.2.18 still has no CHECK/index tag renderer. The same interim chain accepted for TKT-149 is the closest faithful Go-first method and the SQL header discloses it                                                                                                                                         | Silent/manual SQL (rejected: prohibited); fake a generated-diff claim (rejected: no artifact exists); broaden this ticket into migration-tool implementation (rejected: separate tooling scope tracked by TKT-026)                                 |
| 2026-09-25 | Do not edit invalid historical `000001`/`000017`; gate their declared template intent plus later effective ALTERs, and disclose the executable-chain blocker | TKT-148 forbids rewriting applied history merely to satisfy a matcher. The two extended named tests now apply the ordered catalog and compare the full effective shape, but a fresh runner still cannot execute the pre-existing three-part names; that remains a migration-runner follow-up rather than a false TKT-154 pass                                                      | Rewrite history in TKT-154 (rejected: breaks migration immutability/audit); omit template tables from the gate (rejected: restores one-way drift); claim the real runner is green (rejected: known syntax/cross-database failure)                  |
| 2026-09-25 | Change audit outbox `Attempts` from Go `int` (Bun BIGINT) to `int32` (INTEGER)                                                                               | The newly bidirectional full-table gate exposed a pre-existing non-entity type mismatch: reviewed SQL is `INTEGER`, and retry counters are bounded operationally. Matching existing SQL avoids an unrelated migration while making model≡SQL exact                                                                                                                                 | Change SQL to BIGINT (rejected: out-of-scope write amplification and no inventory ruling); normalize INTEGER/BIGINT in the gate (rejected: base-type equality is the contract)                                                                     |
| 2026-09-25 | Keep TKT-153's interim `::text` query casts in that ticket's code; hand off removal after tenant rollout + compatibility + indexed-plan proof                | TKT-153 owns the hot query slice and TKT-148 explicitly makes cast removal a post-convergence rollout step. TKT-154 proves a native UUID PK plan on 1,001 providers, but editing another in-progress ticket's implementation here would blur ownership and could break mixed-version callers                                                                                       | Remove casts in TKT-154 immediately (rejected: old tenants/callers may still be TEXT and scope belongs to TKT-153); keep casts forever (rejected: they permit the PK-defeating full-scan path)                                                     |
| 2026-09-25 | No identity-reconciliation/backfill ticket from the inspected environment                                                                                    | A restore-tested local backup and all 12 local tenant schemas contained 0 affected key cells, 0 malformed UUIDs, 0 semantic `provider_settings` duplicate groups, 0 orphans, and 0 schedule-reference findings. This clears only the inspected dev database; any production/non-empty tenant must still pass the same preflight                                                    | Infer production safety from local data (rejected: no production DSN/evidence); silently repair if another environment has data (rejected: hard safety rule)                                                                                       |
| 2026-09-25 | Close: merge slice `05d20b0` on lifted hold + green baseline, 4/4 ACs                                                                                        | Commit hold lifted by user; TKT-176 closed the baseline 7 → 5 → 0 with full suite ALL GREEN twice including this slice; pre-merge re-verification (parity, coverage 82.7/82.6/79.0/74.7, vet, fmt, build) all green — merge + close in one supervised pass                                                                                                                         | Leave unmerged awaiting TKT-17x runner tickets (rejected: 173/174/175 gate rollout/conformance, not this slice's convergence; holding green code hostage to downstream work)                                                                       |

## Acceptance criteria

- [x] Inventory shows zero violations post-sweep; 106h factory refresh filed. (Carried from TKT-148's design rule; also fixes the two `models` UUID-fixture reds — `p_itest`/`p_scope` — which convergence alone does not resolve.)
- [x] `model≡SQL` gate wired (extends TKT-149's existing parity tests; owner database-lead) and passing. NOTE: real evidence came from direct Go runs because TKT-172 leaves `core:test` as `nx:noop`; no Nx no-op is reported as a pass.
- [x] `go test ./...` passes with ≥60% coverage on touched `internal/` packages. (Touched pkgs 2026-09-25: models 82.7%, provision 82.6%, seed 79.0%, ddlparity 74.7%; full suite ALL GREEN exit 0 twice today — TKT-176 closed the baseline 7 → 5 → 0.)
- [x] `go vet ./...` reports no issues; code merged. (`go vet ./...` exit 0; merged `05d20b0` after the user lifted the commit hold.)

## Verification

Evidence date: 2026-09-25. Close evidence (code `05d20b0`, 16 files):

Commits (no push): `05d20b0 feat(database)` (code slice) → `fdbdd87 docs(tickets)` (ticket close) → `e170af4 docs(tickets)` (index `done`) → `75d449c docs(sessions)` (session record).

- Pre-merge re-verification (independent testing agent, workdir `apps/core`): 4 touched pkgs ok; both parity tests PASS; idempotence + runtime-scoping PASS; `go vet ./...` exit 0; `gofmt -l` + `git diff --check` on slice clean; `go build ./...` exit 0.
- Coverage (supervisor re-run): models 82.7%, provision 82.6%, seed 79.0%, ddlparity 74.7% — all ≥60%.
- Full suite ALL GREEN exit 0 twice today with this slice applied (TKT-176 baseline 7 → 5 → 0 closed); `go vet ./...` exit 0.
- Merge: `05d20b0 feat(database)` — 9 modified + 5 new + ERD refresh, hooks passed. No push (never push per policy).

- Tooling-gap check: `go run ./cmd/migrate diff` still exits 1 with
  `unknown command "diff"`; Bun v1.2.18 still has no CHECK/index struct-tag
  renderer. `000021` therefore uses TKT-149's disclosed render-and-transcribe
  method, records the gap in its WHY header, and is pinned by bidirectional
  parity tests. This is not represented as a real generated diff.
- Data safety: a 265,345-byte custom-format local backup was created, passed
  `pg_restore --list`, restored into a scratch database, and verified to
  contain all 12 tenant schemas before the scratch database was removed.
  SHA-256: `32b5edcae57d9196bfd049fd14b30c9122505d106ab49a0bd08b6be13c319705`.
- Read-only preflight across all 12 local tenant schemas inspected 108
  affected key columns and found: **0 key cells, 0 malformed UUIDs, 0 semantic
  `provider_settings` duplicate groups, 0 orphans, 0 schedule-reference
  issues**. This is local-dev evidence only; no production DSN was available.
  Therefore no reconciliation/backfill ticket was opened, and the inspected
  database was not altered.
- `000021` scratch round-trip (with only the known non-executable historical
  `public.tenant_template` spelling normalized in-memory for the fixture):
  up produced 12 template tables, all 9 converted columns UUID, and one
  `provider_schedules` table; down restored all 9 columns to TEXT and removed
  that table. A separate malformed `p_bad` fixture made up fail and preserved
  the TEXT column + row, proving fail/no-discard behavior.
- Live per-tenant tests pass for: new/empty schema, idempotent re-run,
  pre-existing TEXT/VARCHAR conversion, UUID round-trip, malformed identity,
  semantic duplicate settings key, orphan, cross-provider default schedule,
  and a native provider UUID lookup. With 1,001 providers, `EXPLAIN` selected
  `Index Only Scan using providers_pkey`; no sequential provider scan or text
  PK cast was used in this proof.
- `TestAvailabilityModelSQLParity` and
  `TestTenantModelsParityWithTenantTemplate` PASS. They share one catalog
  parser and compare all 12 `TenantModels()` tables bidirectionally by
  table/column presence, normalized base type, nullability, default, PK, and
  declared FK target/type. No third checker/test was added.
- Fixture reds: `TestEnsureTenantSchemaIdempotentAndConvergesEmptySchema`
  (`p_itest`) and `TestNewTenantDBRuntimeScoping` (`p_scope`) both PASS after
  generating/binding UUID IDs and keeping slug-shaped values in `Slug` only.
  The full-suite model package is green.
- Touched-package gates (direct Go, not Nx):
  - `go test ./internal/models -coverprofile=/tmp/opencode/tkt154-models-final.cover -count=1` → PASS, **82.7%**.
  - `go test ./internal/provision -coverprofile=/tmp/opencode/tkt154-provision-final.cover -count=1` → PASS, **82.6%**.
  - `go test ./internal/seed -coverprofile=/tmp/opencode/tkt154-seed-final.cover -count=1` → PASS, **79.0%**.
  - `go test ./internal/testutil/ddlparity -coverprofile=/tmp/opencode/tkt154-ddlparity-final.cover -count=1` → PASS, **74.7%**.
- `go build ./...` → PASS.
- `go vet ./internal/models ./internal/provision ./internal/seed ./internal/testutil/ddlparity` → PASS; `go vet ./...` also → PASS.
- `gofmt -l` over every touched Go file → empty.
- Full-suite baseline proof: immediate pre-change `go test ./... -count=1`
  failed **7 tests across 4 packages** (14 package passes / 4 package fails:
  authz 3, journey 1, models 2, server 1). The final full run failed **5
  tests across 3 packages** (16 package passes / 3 package fails) with the
  same authz 3 + journey 1 + server 1 names; both model failures disappeared
  and no new failure appeared. An intermediate
  run also exposed pre-existing `internal/audit/TestTamperDetection_ModifiedSignature`
  once; `go test ./internal/audit -run '^TestTamperDetection_ModifiedSignature$' -count=20`
  independently reproduced that untouched test's nondeterministic failure.
- Scoped `git diff --check` over every TKT-154-owned tracked path → clean.
  Repository-wide `git diff --check` remains red only on untouched-by-this-ticket
  pre-existing Markdown hard-break whitespace at
  `docs/architecture/temporal-workflows.md:82`; it was not modified because it
  belongs to another dirty slice.
- TKT-153 now records the required post-rollout cast-removal revisit. TKT-154
  intentionally leaves its interim query casts in place until mixed-version
  compatibility and TKT-153's representative hot-query plan are proven.
- No commit or push was made.

## Risks / open questions

- Production/non-empty tenants were not available in this environment. Each
  must pass the same preflight and restore-tested backup before rollout; any
  malformed, duplicate, orphan, or cross-provider schedule finding opens a
  separately reviewed reconciliation/backfill ticket and blocks conversion.
- `000001`/`000017` still contain the pre-existing non-executable three-part
  `public.tenant_template` names. TKT-154 did not rewrite applied history;
  the ordered catalog gate proves declared effective intent, while a fresh
  executable migration chain still needs the separate runner/migration-sweep fix.
- TKT-153 retains `::text` comparisons until every deployed tenant and caller
  is UUID-compatible; only then may its owner remove the casts and attach the
  hot-query indexed-plan proof.
- TKT-172 still leaves core Nx targets as no-ops and there is no CI. The gate
  is executable through direct Go/Make commands but is not automatically
  enforced yet.
