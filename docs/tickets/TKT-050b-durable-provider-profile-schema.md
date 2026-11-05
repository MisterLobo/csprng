<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Durable provider profile schema (TKT-050b)

- **Type:** feature
- **Priority:** P3
- **Tags:** database, backend
- **Status:** draft
- **Responsible agent:** database-lead
- **Agents (lifecycle):** project-manager — author/cutter; (pending) database-lead — implementer; (pending) backend-testing — testing; (pending) backend-qa — QA; (pending) database-lead — closer
- **Parent:** [TKT-050](TKT-050-provider-journey-impl.md)
- **Created:** 2026-11-05
- **Blocked by:** none — this schema is NOT gated on ADR-038, TKT-103d, TKT-103f, or the vertical catalogue (see Risks)
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Give the provider profile the durable, tenant-scoped storage it has been deferred for: four new columns on the existing tenant-scoped `providers` table (bio, avatar URL, service types, timezone — alongside the landed `display_name`), a Bun-backed implementation of the existing `authz.ProfileStore` seam wired as the production store, and the `migrate diff`-generated migration pair shipped in the same commit, so that TKT-293's deferred contracts 4/5 (`GET`/`PUT /provider/profile`, `GetProviderProfile`/`PutProviderProfile`) have a real table to serve from and the profile fields survive a restart and a hard refresh.

## Background / context

Measured at the cut (2026-11-05), not asserted:

- **No `provider_profile` table exists.** `grep -rn "provider_profile" apps/core --include='*.go'` → zero hits.
- **`models.Provider` has DisplayName only.** `apps/core/internal/models/tenant.go:202` — the struct carries `DisplayName` (`display_name,notnull,type:text`) plus identity/key/schedule columns; there is no `bio`, `avatar_url`, `service_types`, or `timezone` column. The other four fields the web client calls are unstored.
- **The seam exists with an in-memory-only implementation.** `authz.ProfileStore` (`apps/core/internal/authz/profile.go`) declares `Upsert(ctx, tenantID, profile)` / `Get(ctx, tenantID, providerID)` over the `ProviderProfile{ProviderID, DisplayName, Bio, Avatar, ServiceTypes, Timezone}` shape, and the only constructor is `NewInMemoryProfileStore` — used solely by `profile_test.go`. A profile written today is gone on restart.
- **The deferral is recorded policy, not an oversight.** TKT-050's 2026-10-14 decision row chose the in-memory seam *"pending the Go-first migration decision"*; TKT-293 contracts 4 and 5 (`GET`/`PUT /provider/profile` → `GetProviderProfile`/`PutProviderProfile`) are wave-2 deferred for exactly this reason (`TKT-293:171-172`, durable-store Risk at `TKT-293:435`, and `TKT-293b`'s Risk at `TKT-293b:165`). Ownership of the schema decision is recorded as database-lead with backend-lead.
- **The client shape is fixed and already called.** `apps/web/src/lib/provider-journey/api.ts:116-122` — `ProviderProfile{display_name, bio, avatar_url, service_types, timezone}` — and the P2 page submits it (`provider/profile/page.tsx:73`). This ticket stores exactly that shape; it invents no field and drops none.
- **A profile field needs no vertical-subject ruling.** ADR-038 decides which subject a vertical policy governs; it does not decide where a bio string lives. Gating this schema on ADR-038 / TKT-103d / TKT-103f would couple a storage decision to a policy decision that cannot affect it (see the Decision log).

## Scope

| Interface / surface | This ticket (TKT-050b) owns | Owning ticket of the other half |
| ------------------- | --------------------------- | ------------------------------ |
| Bun model + migration | The 4 new columns on `models.Provider`, the registered (already-landed) `TenantModels()` entry, the `000041_*` `.up.sql`/`.down.sql` pair, the model≡SQL parity test, and the `schema-erd.md` refresh — all in one commit per the Go-first chain | — (this is the owner) |
| `authz.ProfileStore` seam | The durable Bun-backed implementation and its production wiring (in-memory demoted to test/fake use only) | — (this is the owner) |
| Profile HTTP/gRPC routes | **Does not own.** Neither `GET`/`PUT /provider/profile` nor `GetProviderProfile`/`PutProviderProfile` is built here | TKT-293 owns the routes and RPCs; TKT-293b owns the Core `csprng.provider.v1` service that consumes this schema |
| Profile completeness predicate | **Does not own.** This ticket stores the fields; it does not decide what "complete" means | TKT-103 owns the `profile_complete` predicate (approval state `invited → profile_complete → …`, `TKT-103:21`) as a consumer of this schema |
| Supply / discovery reads | **Does not own.** No query reads these columns for discovery or booking | TKT-051a owns the supply query that reads profile fields |

- In scope:
  - The Bun model change and its migration pair (Go-first chain, `docs/architecture/migration-policy.md` §1).
  - The durable `ProfileStore` implementation + wiring (tenant-scoped, schema-per-tenant).
  - Parity/round-trip/cross-tenant tests and the scoped Go gates.
  - `docs/architecture/schema-erd.md` refresh in the same commit (migration policy §1, last rule).
- Out of scope / non-goals:
  - Profile HTTP/gRPC routes and RPCs (TKT-293 / TKT-293b).
  - Web client changes — the client already calls this shape; no edit needed.
  - The `profile_complete` predicate definition (TKT-103).
  - The supply query (TKT-051a). Backfill: existing provider rows get empty/default values (no data migration beyond column defaults).

## Implementation details

- **Model versus new table — decided: extend `models.Provider`, no new table.** The profile is a 1:1 attribute bundle of the provider row (a provider has exactly one profile; `display_name` already lives on `providers`), with no independent identity, lifecycle, or second writer. Rejected alternatives, with reasoning:
  - *New `provider_profiles` table* (rejected): adds a per-tenant table, a `provider_id` pk, an orphan-preflight burden, and a permanent join for zero integrity gain; `ProviderSettings`'s 1:1 table is not the precedent — it is a distinct aggregate (booking preferences) that pre-existed, not derived profile data hanging off one row.
  - *Keep the in-memory seam* (rejected): profiles vanish on restart; this is the defect this ticket exists to close.
- **Fields (exact, matching the web client shape):** add to `models.Provider` in `apps/core/internal/models/tenant.go`, following the struct's own idioms:
  - `Bio` — `bun:"bio,nullzero,type:text"` (Go `string`; NULL = not yet set).
  - `AvatarURL` — `bun:"avatar_url,nullzero,type:text"` (Go `string`; URL reference only, per TKT-050's 2026-10-14 avatar decision — never inline bytes).
  - `ServiceTypes` — `[]byte` with `bun:"service_types,notnull,default:'[]',type:jsonb"`, the exact idiom of `Provider.Credentials` on the same struct (a JSON array of service-type strings, e.g. `["therapy","coaching"]`). `text[]` is rejected: no `text[]` precedent exists anywhere in `apps/core/internal/models/*.go`, and an array rendering the parity test cannot see is drift waiting to happen. The durable store decodes/encodes the JSON in Go.
  - `Timezone` — `bun:"timezone,nullzero,type:text"` (Go `string`; IANA name, e.g. `Asia/Singapore`, matching `AvailabilityBlock.Timezone`).
  - `DisplayName` is unchanged (already `display_name,notnull,type:text`).
- **Registration:** no new `TenantModels()` entry is needed — `(*Provider)(nil)` is already registered (`tenant.go:364`) — and the ticket states this rather than pretending a registration happens. The ACs verify the registration still covers the extended struct (parity test + grep bar). Column convergence for already-provisioned tenants flows through `EnsureTenantSchema` iterating `TenantModels()` (migration policy §1), proven by the tenant column-convergence test pattern (`tenant_column_convergence_test.go`).
- **Migration pair:** next free sequential number `000041` (latest at cut: `000040_party_row_linkage`) — re-derived at implement time, never transcribed on trust. Generated via `migrate diff` (never hand-written) against the `tenant_template` shape, following the `000020_availability_ddl` precedent (tenant tables are materialized in `tenant_template`, then per-tenant by `EnsureTenantSchema`). `.up.sql` carries the `WHY` comment (migration policy §1) and uses `ADD COLUMN IF NOT EXISTS`; `.down.sql` uses `DROP COLUMN IF EXISTS`. Model + both SQL files + ERD refresh land in the SAME commit.
- **Durable store seam:** implement `authz.ProfileStore` over `models.Provider` in a new `apps/core/internal/authz/profile_bun.go` — `NewBunProfileStore(db *bun.DB)` — where `db` is the tenant DB handle from `models.NewTenantDB(dsn, tenantID)` (`tenant.go:472`), so the tenant schema is the isolation boundary. `Upsert` writes the five fields via an explicit column list on `providers` (`UPDATE ... SET` / insert-on-missing — never `SELECT *`, explicit columns per house rules); `Get` reads them back. `Get` on a non-existent provider returns the seam's not-found error; a provider row with unset columns returns the profile with zero values (this ticket does not define completeness — that is TKT-103's predicate over the stored fields). The server wiring constructs the Bun store when a DB is configured; `NewInMemoryProfileStore` remains only for tests and the no-infra dev/test mode, which must refuse to boot in a production environment (production-grade criterion D).
- **Tenant scoping / RLS-in-Go posture:** isolation is the schema-per-tenant boundary (`tenant_template` + `EnsureTenantSchema` + `NewTenantDB`), enforced in Go. This ticket adds no SQL `CREATE POLICY` — RLS policies live in Go per the migration policy, and the parity gate (AC1) plus the cross-tenant test (AC4) are the enforcement evidence.
- **Boundary restated for the implementer:** every interface this ticket consumes, the boundary is named in the Scope table above. In particular: TKT-293b's `GetProviderProfile`/`PutProviderProfile` RPCs call the `ProfileStore` seam this ticket makes durable — TKT-293b owns those RPCs and does not touch the model or migration; TKT-103's `profile_complete` predicate reads the stored fields — TKT-103 owns the predicate and does not touch the schema; TKT-051a's supply query reads the stored fields — TKT-051a owns the query.

## Plan

1. **database-lead:** extend `models.Provider` with the four pinned columns; add the parity test (`apps/core/internal/models/provider_profile_test.go`, mirroring `availability_test.go`'s `ddlparity` model≡effective-template comparison over `000020` + `000041`); run `migrate diff` to generate `000041_provider_profile_columns.up.sql` / `.down.sql`; refresh `docs/architecture/schema-erd.md`.
2. **backend-lead (contributing):** implement `NewBunProfileStore` in `apps/core/internal/authz/profile_bun.go` + `profile_bun_test.go` (round-trip, cross-tenant denial); wire the server to construct it when a DB is configured.
3. **database-lead:** commit model + migration pair + ERD + store + tests atomically (one commit, `Refs: TKT-050b` — the Go-first chain's same-commit rule).
4. **backend-testing / backend-qa:** run the AC bars from `apps/core` (scoped `go vet`, scoped `go test` with coverage, parity + grep bars); fix until green.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./internal/models/ ./internal/authz/ -count=1 -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./internal/models/ ./internal/authz/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | Cut as a lettered child **TKT-050b** of TKT-050 (next letter after TKT-050a), `draft`, **P3**, responsible **database-lead**; lifecycle roster names **project-manager** as author/cutter and no supervisor as a lifecycle agent | Sequencing rule (TEMPLATE): only TKT-050 and TKT-050a exist, so 050b is the next free lettered child; `node scripts/gate-ticket-uniqueness.mjs` → PASS (484 files, 308 unique IDs) and `ls docs/tickets/TKT-050*` shows only 050 + 050a before the cut. P3 because this is enabling work on a decided deferral (TKT-050 2026-10-14 row, TKT-293 contracts 4/5) — nothing is currently broken (README band P3). database-lead because the Go-first schema decision is recorded as database-lead-owned in TKT-293:435 and TKT-293b:165 | Sequential top-level number (rejected: a lettered child shares the parent numeric ID per AGENTS.md and the 050a precedent — following the exact shape of the TKT-050a cut); P1 (rejected: P1 is a live-path wrong answer with a real caller today — the routes are deferred and no caller gets a wrong answer yet); backend-lead as responsible (rejected: the schema decision is recorded database-lead-owned; backend-lead contributes the store wiring in Plan step 2) |
| 2026-11-05 | Extend `models.Provider` with 4 columns; **no new `provider_profile` table** | The profile is 1:1 with the provider row and `display_name` already lives there; a separate table adds a join, orphan-preflight, and template DDL for zero integrity gain. The 2026-11-05 session record frames "1:1 with tenant.providers; 4 of 6 fields lack columns" — column-add is the shape that matches it | New `provider_profiles` table (rejected: see Implementation details — `ProviderSettings` precedent rejected as a distinct aggregate); keep in-memory (rejected: data loss on restart, the defect being closed) |
| 2026-11-05 | `service_types` as `[]byte` JSONB default `'[]'` (the `Provider.Credentials` idiom), not `text[]` | It is the only slice-typed column idiom on this very struct, and JSONB-vs-array rendering is exactly what the ddlparity gate can compare token-for-token | `text[]` (rejected: zero precedent in `apps/core/internal/models/*.go`; an array type the parity gate cannot see is drift) |
| 2026-11-05 | **Not gated on ADR-038 / TKT-103d / TKT-103f / vertical catalogue** | A profile field (bio, avatar URL, service types, timezone) needs no vertical-subject ruling — ADR-038 decides which subject a policy governs, not where a string is stored. Gating a storage slice on an unaccepted policy ADR would make the schema wait on a decision that cannot affect its shape; TKT-293 contract 16's evidence route genuinely needs the intake policy (storage home + requirement policy), which is precisely the contrast: this schema has both the storage home (the provider row) and no policy question at all | Gating on ADR-038 (rejected: couples storage to an unaccepted subject ruling for no shape benefit); folding the evidence-column question into this ticket (rejected: `evidence_ref` storage + intake policy are TKT-103d/103f's and TKT-293d-f's — explicitly out of the Scope table above) |
| 2026-11-05 | Durable Bun store behind the existing seam; in-memory demoted to test/no-infra use, fail-closed in production | The seam's interface is already consumed by the landed profile code and tests; a new seam would fork the contract. Production-grade criterion D requires both modes exercised with dev mode refusing production boot | New seam (rejected: forks `authz.ProfileStore`); deleting the in-memory store (rejected: the test suite runs on it — criterion D requires the no-infra mode behind a seam) |

## Acceptance criteria

<!-- AC standard: one checkable outcome per AC, each with its own mechanical pass bar (exact command + expected exit/output). -->

- [ ] **AC1 — model ≡ SQL parity for the 4 new columns.** Pass bar: `cd apps/core && go test ./internal/models/ -run 'TestProviderProfile' -count=1` → exit 0, with `TestProviderProfileColumnsParity` (new, `provider_profile_test.go`) comparing the Bun-rendered catalog of the extended `Provider` against the effective `tenant_template` catalog including `000041_*` (the `availability_test.go` `ddlparity` pattern) and `TestProviderProfileTenantModelsRegistered` asserting `Provider` is in `TenantModels()` (the landed registration).
- [ ] **AC2 — migration pair exists, is generated, and is idempotent with a rollback.** Pass bar: `test -f apps/core/migrations/000041_provider_profile_columns.up.sql && test -f apps/core/migrations/000041_provider_profile_columns.down.sql && grep -c "ADD COLUMN IF NOT EXISTS" apps/core/migrations/000041_provider_profile_columns.up.sql` → exit 0 with count ≥ 4; `grep -c "DROP COLUMN IF EXISTS" apps/core/migrations/000041_provider_profile_columns.down.sql` → exit 0 with count ≥ 4; `grep -n "WHY" apps/core/migrations/000041_provider_profile_columns.up.sql` → exit 0 (a migration-policy `WHY` comment present).
- [ ] **AC3 — durable round-trip through the seam.** Pass bar: `cd apps/core && go test ./internal/authz/ -run 'TestBunProfileStore' -count=1` → exit 0 for `TestBunProfileStoreUpsertGetRoundTrip` (new, `profile_bun_test.go`): Upsert then Get returns display name, bio, avatar URL, service types (JSON-decoded), and timezone exactly as written, against the scratch venue at port 15432 (never 5432).
- [ ] **AC4 — cross-tenant write/read denial.** Pass bar: same command for `TestBunProfileStoreCrossTenantDenied` → exit 0: a profile written under tenant A's scope is invisible to a Get under tenant B's scope (not-found), and a write under tenant B with tenant A's provider ID mutates no tenant-A row.
- [ ] **AC5 — the in-memory-only seam is replaced as the production store.** Pass bar: `grep -rn "NewInMemoryProfileStore" apps/core --include='*.go' | grep -v "_test.go" | grep -v "profile.go"` → exit 1, zero matches (the constructor's only non-test occurrence is its own definition); and `grep -rn "NewBunProfileStore" apps/core/internal/server/ apps/core/cmd/ --include='*.go'` → exit 0 with ≥ 1 match (production wiring constructs the durable store).
- [ ] **AC6 — decision anchor: no new table.** Pass bar: `grep -rniE "provider_profile" apps/core/internal/models/ apps/core/migrations/ --include='*.go' --include='*.sql'` → exit 1, zero matches (the column-add decision is machine-checked, not just prose).
- [ ] **AC7 — no SQL RLS policy smuggled into the migration.** Pass bar: `grep -nE "CREATE POLICY|ENABLE ROW LEVEL SECURITY" apps/core/migrations/000041_provider_profile_columns.up.sql` → exit 1, zero matches (RLS-in-Go posture; isolation is the schema-per-tenant boundary).
- [ ] **AC8 — ERD refreshed in the same commit.** Pass bar: `grep -n "avatar_url" docs/architecture/schema-erd.md` → exit 0 with ≥ 1 match (the `tenant_providers` entity carries the new columns).
- [ ] **AC9 — scoped static gate.** Pass bar: `cd apps/core && go vet ./internal/models/ ./internal/authz/` → exit 0, no diagnostics.
- [ ] **AC10 — scoped coverage floor.** Pass bar: `cd apps/core && go test ./internal/models/ ./internal/authz/ -count=1 -coverprofile=coverage.out; go tool cover -func=coverage.out` → ≥60% statement coverage on each of `internal/models` and `internal/authz` (repo `internal/` floor), and no `--- FAIL` line maps to any file outside the named foreign live-DB integration set inherited from TKT-050 AC8 (those suites reach a live Postgres on `localhost:5432` and are non-gating environmental reds; any other `--- FAIL` fails this AC).

## Verification

```bash
# All Go bars run from apps/core — go.work declares no root module, so repo-root `go test ./...` / `go vet ./...` are INVALID bars.
cd apps/core && go vet ./internal/models/ ./internal/authz/
cd apps/core && go test ./internal/models/ -run 'TestProviderProfile' -count=1
cd apps/core && go test ./internal/authz/ -run 'TestBunProfileStore' -count=1
cd apps/core && go test ./internal/models/ ./internal/authz/ -count=1 -coverprofile=coverage.out; go tool cover -func=coverage.out
node scripts/gate-doc-integrity.mjs
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **Unblocked-by-ADR-038 posture (explicit):** this schema is not gated on ADR-038, TKT-103d, TKT-103f, or the vertical catalogue. If a later vertical ruling were to require profile fields to vary per vertical, that would be a new ticket superseding this one's fields — it cannot retroactively invalidate a bio/timezone column. The one genuine coupling is consumer-side: TKT-103's `profile_complete` predicate and TKT-051a's supply query will read these columns; they own their halves per the Scope table.
- **Tenant convergence for already-provisioned tenants:** the `tenant_template` migration covers new tenants; existing per-tenant schemas converge via `EnsureTenantSchema`'s `TenantModels()` pass. If a tenant schema predates the convergence pass, the column is missing until then — the implementer proves convergence by the `tenant_column_convergence_test.go` pattern, never by hand-running DDL as a side quest.
- **Migration number drift:** `000041` is the next free number at the cut (latest: `000040_party_row_linkage`); a concurrent lane may land `000041` first. Re-derive the number at implement time and rename consistently across AC2/AC7 and the parity test.
- **House rule 5 (no running services):** the round-trip test needs the sanctioned scratch venue (`pgtest`, port 15432) and no other infra; if 15432 is closed, probe it and record the venue as unreachable — never fall back to 5432, where RLS assertions are vacuous.

## Files touched (TKT-050b)

| File | Change the implementation will make | Commit |
| ---- | ----------------------------------- | ------ |
| `apps/core/internal/models/tenant.go` | Extend `Provider` with `Bio`, `AvatarURL`, `ServiceTypes` (JSONB `[]byte`), `Timezone` (registration already landed — verified, not re-added) | (filled at close, with the 40-char SHA) |
| `apps/core/internal/models/provider_profile_test.go` | `TestProviderProfileColumnsParity` (ddlparity model≡effective-template) + `TestProviderProfileTenantModelsRegistered` | (filled at close) |
| `apps/core/migrations/000041_provider_profile_columns.up.sql` | `migrate diff`-generated `ADD COLUMN IF NOT EXISTS` ×4 + `WHY` comment | (filled at close) |
| `apps/core/migrations/000041_provider_profile_columns.down.sql` | `DROP COLUMN IF EXISTS` ×4 rollback | (filled at close) |
| `apps/core/internal/authz/profile_bun.go` | `NewBunProfileStore` — durable `ProfileStore` over `models.Provider` via the tenant DB handle | (filled at close) |
| `apps/core/internal/authz/profile_bun_test.go` | Round-trip + cross-tenant denial tests | (filled at close) |
| `apps/core/internal/server/` (wiring) | Construct `NewBunProfileStore` when a DB is configured (exact file pinned at implement time; AC5 greps it) | (filled at close) |
| `docs/architecture/schema-erd.md` | `tenant_providers` entity gains the 4 new columns (same commit) | (filled at close) |
| `docs/tickets/TKT-050b-durable-provider-profile-schema.md` | This ticket | cut commit `docs(tickets): cut TKT-050b durable provider profile schema` (`Refs: TKT-050`) |
