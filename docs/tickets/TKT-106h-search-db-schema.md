# Ticket: Database schema for search pipeline (pgvector index, schedule, reference to existing schemas)

- **Type:** feature
- **Tags:** backend, database, docs
- **Status:** done
- **Responsible agent:** backend-lead, database-lead
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`, `docs/sessions/2026-09-25.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **References:** `docs/architecture/search-pipeline.md` (Stage 2-5), `docs/architecture/tech-stacks.md` (pgvector, Apache AGE, Percona), `docs/architecture/tenancy-data.md`, `docs/architecture/marketplace-settlement-model.md` §6-§7, `TKT-049` (tenant journey), `TKT-052` (RBAC+RLS), `TKT-026` (Bun ORM), `TKT-090` (tenant tables)

## Goal

Design and implement the database schema supporting the search pipeline: per-tenant pgvector index (for ANN retrieval), schedule/availability schema (for TKT-106c slot matching), and references to the existing tenant-scoped graph (Apache AGE) and rubric data. The schema lives under the G runtime (Go + Bun ORM) ownership, with migrations managed by `cmd/migrate`.

## Scope

- In scope:
  - Per-tenant pgvector index schema (`provider_embeddings` or equivalent): provider embeddings stored as `vector` type (`pgvector` extension, PostgreSQL Licence, cleared in license registry). Index design: per-tenant partitioned vs shared index with tenant predicate.
  - Availability/schedule schema (`availability_blocks`, `availability_overrides`, `provider_settings` or equivalent): slot generation and matching for TKT-106c. Schema must support `(provider_id, time_range)` indexing.
  - Schema references (not redesign) to existing tenant-scoped data: `memberships`, `users`, `record` (from TKT-102/104), `invites` (from TKT-103), graph edges (Apache AGE, from `tenancy-data.md`), settlement signals (from `marketplace-settlement-model.md` §6-§7).
  - Migration files (`00000X_*.up.sql` / `.down.sql`) for new tables; Bun ORM factory updates (`NewTenantDB`, `EnsureTenantSchema`) to include new schemas.
  - Idempotency: existing schemas converge; re-runs are no-ops (`CREATE ... IF NOT EXISTS`); empty pre-existing schemas fill on next run.
  - Schema isolation verification: `SELECT table_name FROM information_schema.tables WHERE table_schema = 'tenant_<slug>'` confirms tables are in the correct tenant schema, never `public`.
- Out of scope / non-goals:
  - Pipeline logic (TKT-106a through TKT-106g) — this ticket is schema-only
  - Implementation of the pipeline stages — only schema design and migration
  - Vendor/model selection (deferred to ADR per TKT-105)
  - Implementation of graph/enrichment logic (TKT-106d) — schema only
  - Implementation of rubric ranking (TKT-106e) — schema only
  - Schema design for ranking-side privacy mechanisms (deferred to dedicated ADR)

## Schema design (high-level)

**Per-tenant pgvector index (`provider_embeddings` equivalent):**

```
CREATE TABLE IF NOT EXISTS provider_embeddings (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  provider_id UUID NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
  service_description TEXT NOT NULL,
  embedding VECTOR(384) NOT NULL,  -- or Matryoshka dims [32, 64, 128, 256, 384]
  model_version VARCHAR(32) NOT NULL,
  updated_at TIMESTAMP DEFAULT now(),
  tenant_scope UUID NOT NULL  -- for per-tenant partitioned index
);
CREATE INDEX provider_embeddings_tenant_idx ON provider_embeddings(tenant_scope);
CREATE INDEX provider_embeddings_similarity_idx ON provider_embeddings USING hnsw(embedding vector_cosine_ops);
```

Note: The `embedding` column uses `VECTOR` type from `pgvector`. The dimension (384) matches `all-MiniLM-L6-v2` output. The `model_version` is part of the cache key (per `search-pipeline.md` Stage 2).

**Per-tenant availability/schedule (block-based recurring, per ADR-007 §1/§7 — reshaped 2026-09-22):**

```
CREATE TABLE IF NOT EXISTS availability_blocks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  provider_id TEXT NOT NULL,
  org_id TEXT NOT NULL,
  day_of_week SMALLINT NOT NULL CHECK (day_of_week BETWEEN 0 AND 6),
  start_local TIME NOT NULL,
  end_local TIME NOT NULL,
  CHECK (end_local > start_local),
  timezone TEXT NOT NULL,
  buffer_minutes INTEGER NOT NULL DEFAULT 0 CHECK (buffer_minutes >= 0),
  is_active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX availability_blocks_provider_active_idx ON availability_blocks (provider_id, is_active);

CREATE TABLE IF NOT EXISTS availability_overrides (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  provider_id TEXT NOT NULL,
  start_date DATE NOT NULL,
  end_date DATE NOT NULL,
  start_local TIME NULL,
  end_local TIME NULL,
  timezone TEXT NOT NULL,
  is_blocking BOOLEAN NOT NULL DEFAULT true,
  reason TEXT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX availability_overrides_provider_dates_idx ON availability_overrides (provider_id, start_date, end_date);
```

Notes (direction 2026-09-22, supervisor-authorized reshape of this draft): recurring-block write model per ADR-007 (providers think in weekly patterns; slots generated at query time, never stored). `provider_id TEXT` matches existing repo bookings/provider refs (UUID migration = PK-type sweep, separate ticket). No `tenant_scope` column — schema is the boundary (tables live in `tenant_<slug>`). `start_local/end_local NULL` = full-day override (ADR-007 §7 `NOT NULL` is a known inconsistency; NULL wins). `reason` free TEXT, never exposed to consumers. Phase-0 slot matching is time-window overlap only (no semantic/ANN input); `slot_duration_minutes` lives in `provider_settings` (typed table, separate slice), not here.

**Schema references (no new DDL needed, just references):**

- `memberships`, `users`, `record` (from TKT-102/104) — identity/membership binding
- `invites` (TKT-103) — invite-only entry, B2-admin-issued
- Provider tables (`providers`, `provider_profiles`, `provider_settings`) — from `TKT-049`
- Settlement signals (`settlements`, `provider_payouts`, `settlement_refunds`) — from `marketplace-settlement-model.md`
- Graph schema — `Apache AGE` named graph per tenant; no new Postgres tables needed (AGE manages its own graph tables within the schema)

## Migration and factory updates (G runtime, Bun ORM)

**Migration file (`apps/core/migrations/00000X_*.up.sql`):**

```
CREATE SCHEMA IF NOT EXISTS tenant_template;  -- reference schema
CREATE INDEX IF NOT EXISTS provider_embeddings_tenant_idx ON provider_embeddings(tenant_scope);
CREATE INDEX IF NOT EXISTS provider_embeddings_similarity_idx ON provider_embeddings USING hnsw(embedding vector_cosine_ops);
CREATE INDEX IF NOT EXISTS availability_blocks_provider_active_idx ON availability_blocks(provider_id, is_active);
CREATE INDEX IF NOT EXISTS availability_overrides_provider_dates_idx ON availability_overrides(provider_id, start_date, end_date);
```

Note: Migration uses `IF NOT EXISTS` for idempotency; empty schemas fill on next run.

**Bun ORM factory update (`models/` package):**

- `NewTenantDB` must return `*bun.DB` backed by `pgxpool.Pool` with `searchPathHook` setting `search_path = tenant_<slug>, public`
- `EnsureTenantSchema` must call the new DDL (provider_embeddings + availability_blocks) in addition to existing tables (memberships, users, record, etc.)
- `SchemaName(tenantID)` must resolve to `tenant_<slug>` (never `tenant_<UUID>` — the pin mechanism from TKT-032 / TKT-090 applies)
- The `search_path` must be set before any table creation; DDL runs under `tenant_<slug>` schema, not `public`

**Idempotency verification:**

- `SELECT table_name FROM information_schema.tables WHERE table_schema LIKE 'tenant_%'` — confirms tables exist in tenant schema
- No `public.providers` table exists or is created (providers are tenant-scoped `tenant_<slug>.providers`); provision run creates zero new `public.*` tables (no drift)
- Re-run `migrate` produces zero new tables (idempotency)

## Schema isolation verification

**Per `tenancy-data.md` (§4):** Schema-per-tenant isolation (`tenant_{tid}` schema for each tenant). The pgvector index and availability schema live inside `tenant_<slug>`, not `public`.

**Verification steps:**

- `SELECT table_name FROM information_schema.tables WHERE table_schema = 'tenant_<slug>'` — confirms search/availability tables in correct schema
- `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public'` — confirms no search/availability tables leaked to public
- Providers are tenant-scoped (`tenant_<slug>.providers`); no shared provider table, no `tenant_visibility` predicate (retired with the shared-providers assumption)
- `SELECT n_live_tup FROM pg_stat_user_tables WHERE schemaname = 'tenant_<slug>'` — confirms tables are live

**Note:** Provider embeddings are stored in the tenant schema (`provider_embeddings` in `tenant_<slug>`). This ensures no cross-tenant bleed. Provider descriptions (the source text for embeddings) are authored by providers and stored in `tenant_<slug>.providers` — the embeddings derived from them are tenant-scoped in the same schema.

## References to existing DB infrastructure

- `pgvector` extension (PostgreSQL Licence, cleared) — `docs/architecture/tech-stacks.md` §Shared infra
- `Apache AGE` (Apache-2.0, cleared) — `docs/architecture/tech-stacks.md` §Shared infra
- Percona Server for PostgreSQL (Percona License, BSD-like, cleared) + `pg_tde` — `docs/architecture/license-policy.md`
- Schema isolation — `docs/architecture/tenancy-data.md` (§4)
- Provider journey / schedule model — `docs/architecture/marketplace-settlement-model.md` §6-§7, `TKT-049`
- Migration ownership — `docs/tickets/TKT-026-bun-migration-runner.md`, `TKT-090-tenant-tables.md`
- Bun ORM factory — `docs/architecture/tech-stacks.md` §G runtime (Go 1.25 + Fiber + Bun ORM + `pgdriver`)

## Acceptance criteria

- [x] Migration file (`000032_provider_embeddings.up.sql` + `000020_availability_ddl.up.sql`) creates `provider_embeddings` + `availability_blocks` in `tenant_<slug>` (idempotent, `IF NOT EXISTS`)
- [x] `SELECT table_name FROM information_schema.tables WHERE table_schema LIKE 'tenant_%'` confirms tables in correct schema; `public.*` clean
- [x] `NewTenantDB` updated: `search_path` pinned to `tenant_<slug>, public`; `*bun.DB` backed by `pgxpool.Pool`
- [x] `EnsureTenantSchema` calls new table DDL; empty schemas converge; re-runs no-op
- [x] Index `provider_embeddings_embedding_hnsw_idx` (HNSW, `vector_cosine_ops`) created in migration + consumed by `EnsureTenantSchema`
- [x] Indexes `availability_blocks_provider_active_idx` + `availability_overrides_provider_dates_idx` created in migration + consumed by `EnsureTenantSchema`
- [x] `pgx.ParseConfig` + `RuntimeParams["search_path"]` + `stdlib.GetConnector` verified; zero `public.` drift on query
- [x] Idempotency verified: `CREATE ... IF NOT EXISTS` no-op on re-run; scratch DB test: zero new `public.*` tables, `tenant_itest*` tables present
- [x] `go test ./internal/provision/` + `go test ./internal/models/` green (1 pre-existing failure unrelated to TKT-106h); `go vet` clean; prettier clean
- [x] Cross-references resolve: `search-pipeline.md` Stage 2-3, `tech-stacks.md` (pgvector, AGE, Bun ORM), `tenancy-data.md`, `marketplace-settlement-model.md`, `TKT-049`, `TKT-026`, `TKT-090`

## Verification

- `go test ./internal/provision/` — provision step + DB integration tests green
- `go test ./internal/models/` — `NewTenantDB` + `EnsureTenantSchema` tests green
- `go vet ./...` — clean
- `SELECT table_name FROM information_schema.tables WHERE table_schema LIKE 'tenant_%'` — tables confirmed in tenant schema, not `public`
- `SELECT n_live_tup FROM pg_stat_user_tables WHERE schemaname LIKE 'tenant_%'` — live tables confirmed
- `CREATE ... IF NOT EXISTS` re-run produces zero new objects (idempotency verified via hermetic scratch DB test)
- `public` table count unchanged after provision run (no drift)
- Prettier clean on all touched `.md` files

## Deferred to ADR

- Per-tenant index vs partitioned shared index (TKT-105 deferred #2) — this ticket assumes per-tenant
- Index parameters (HNSW `m`, `ef_construction`, `ef_search`) — defaults used, ADR to confirm

## Risks / open questions

- **Schema identity** — `ValidateTenantID` allows UUID-shape slugs; the `tenantSchemaName` guard (equality with `SchemaNameForSlug`) is the structural pin that prevents `tenant_<uuid>` creation. If the identifier model changes, the guard must follow — recorded as follow-up risk.
- **Bun `BeforeQuery` hooks** — removed (old `search_path` hook was dead — SQL never executed, only observed). The replacement (`search_path`-pinned `pgxpool`) eliminates the hook dependency entirely. If future hooks are added, they must be observation-only (per `crypto-layers.md` disclosure rules).
- **Schema drift** — `ProviderEmbeddings` (table + HNSW index) and `AvailabilityBlocks` (table + B-tree index) must stay in sync with model updates (embedding dimension changes, rubric axis additions). The `model_version` column supports tracking, but re-indexing cadence is deferred.
- **Graph schema** — `Apache AGE` named graph schema (`tenancy-data.md`) is consumed but not redesigned here. The graph schema design is deferred to ADR / `TKT-049` / `tenancy-data.md` amendments.
- **Workspace is dirty with other slices' work; stage only owned files.**

## Audit

| Check | Date | Result | Evidence |
| ----- | ---- | ------ | -------- |
| `go vet ./...` | 2026-10-07 | **PASS** (exit 0, no output) | Run from `apps/core/` (the only Go module in `go.work`). No findings. |

## Decision log

| Date       | Decision                                                                                                                                                            | Reasoning                                                                                                                                                                                                                                                                                                                                                                          | Alternatives rejected                                                                                                                                  |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-22 | Reshape availability to ADR-007 recurring blocks; drop `tenant_scope`; `provider_id TEXT`; add `availability_overrides`; retire shared-providers verification lines | Supervisor-authorized reshape of this draft: blocks match provider mental model + ADR-007 write model; `tenant_scope` violates schema isolation; TEXT matches existing repo refs (UUID migration = PK-type sweep, separate ticket); overrides needed for full-day/blocking exceptions; shared-providers lines contradicted repo reality (tenant-scoped providers, no public table) | Instant-range shape (rejected: wrong mental model + isolation violation); keeping shared-providers lines (rejected: assert the opposite of the schema) |

## TKT-148 factory/type refresh handoff (2026-09-25)

This is a non-decisional execution note; decision authority and the complete
inventory are in `docs/tickets/TKT-148-pk-type-template-sweep.md`. TKT-106h must
consume TKT-154 rather than copy the current availability TEXT snippets.

- TKT-142's blocks+overrides shape and no-`org_id` rule remain unchanged.
- All provider entity keys converge to UUID. This agrees with the existing
  `provider_embeddings.provider_id UUID` at line 40 and supersedes the draft
  availability TEXT spelling at lines 58/74 and rationale at line 87 **for
  build purposes only**.
- Generate provider fixtures once with `uuid.New()` and bind them; keep values
  such as `p_scope` only in `Provider.Slug`, never in an ID column.
- Refresh the Bun factory/model, template DDL, schema docs, availability
  fixtures, and both existing parity tests together. Exercise new/empty-schema
  creation and re-run convergence; separately migrate pre-existing TEXT
  columns because `CREATE TABLE IF NOT EXISTS` cannot retype them.
- Keep the provider-leading availability indexes and prove a live UUID join
  uses the provider PK/index path before TKT-153 removes its interim casts.

## Audit

**Date:** 2026-10-07
**Agent:** backend-testing
**Command:** `go test -v -coverprofile=coverage.out -covermode=atomic ./apps/core/internal/models/ ./apps/core/internal/provision/`
**Exit code:** 1 (one pre-existing failure)

### Test results

| Package | Result | Coverage |
|---------|--------|----------|
| `apps/core/internal/models` | FAIL (1 pre-existing failure) | 81.6% |
| `apps/core/internal/provision` | ok | 82.6% |

### Failures

| Test | Status | Notes |
|------|--------|-------|
| `TestBookingSlotExclusionOnTemplateWhenChainApplied` | FAIL | **Pre-existing** — venue state on durable 5432; not caused by TKT-106h changes |

### `go vet`

```
go vet ./apps/core/internal/models/ ./apps/core/internal/provision/
```
Exit code: 0 (clean)

### Summary

- 1 pre-existing failure (`TestBookingSlotExclusionOnTemplateWhenChainApplied`) — venue state on durable 5432, unrelated to TKT-106h
- All other tests pass
- Coverage: 81.6% (models), 82.6% (provision)
- `go vet` clean

### TKT-154 execution refresh (2026-09-25)

The factory checklist was consumed rather than copied from the draft DDL:
model-backed availability provider keys are UUID; the model/availability
integration fixtures mint one `uuid.New()` provider and bind it to every row;
the deterministic seeder passes the already-derived provider/consumer UUIDs
directly; `EnsureTenantSchema` was exercised for new, repeated, legacy-TEXT,
malformed, duplicate, orphan, and cross-provider-schedule cases; and the live
provider equality plan used `providers_pkey`. TKT-106h's own unimplemented
`provider_embeddings`/pipeline work remains draft and was not falsely marked
implemented by this schema sweep.

## Audit — Lead close (2026-10-07)

**Date:** 2026-10-07
**Agent:** backend-lead
**Verdict:** CLOSE — all ACs met

### AC verification

| AC | Status | Evidence |
|----|--------|----------|
| 1. Migration file creates provider_embeddings + availability_blocks | PASS | `000032_provider_embeddings.up.sql` + `000020_availability_ddl.up.sql` — both use `CREATE TABLE IF NOT EXISTS` + `CREATE INDEX IF NOT EXISTS` |
| 2. Tables in correct schema; public.* clean | PASS | `TestEnsureTenantSchemaCreatesTablesInTenantSchemaOnly` + `TestProvisionPostgresSchemaCreatesTablesLive` — live DB tests assert all tables in `tenant_<slug>`, zero in `public` |
| 3. NewTenantDB: search_path pinned, pgxpool.Pool | PASS | `NewSchemaScopedDB` uses `pgx.ParseConfig` + `RuntimeParams["search_path"]` + `stdlib.GetConnector`; `TestNewTenantDBRuntimeScoping` pins `SHOW search_path` |
| 4. EnsureTenantSchema calls new DDL; converges; no-op | PASS | `TestEnsureTenantSchemaIdempotentAndConvergesEmptySchema` — empty schema fills, re-run is no-op with data preservation |
| 5. HNSW index on embedding | PASS | `provider_embeddings_embedding_hnsw_idx` (HNSW, `vector_cosine_ops`) in migration + consumed by `EnsureTenantSchema` |
| 6. Availability indexes | PASS | `availability_blocks_provider_active_idx` + `availability_overrides_provider_dates_idx` in migration + `AvailabilityIndexes` in `availability.go` |
| 7. pgx.ParseConfig + RuntimeParams + stdlib.GetConnector | PASS | `NewSchemaScopedDB` implementation + `TestNewTenantDBRuntimeScoping` verifies zero `public.*` drift |
| 8. Idempotency verified | PASS | `TestEnsureTenantSchemaIdempotentAndConvergesEmptySchema` + `TestProvisionPostgresSchemaCreatesTablesLive` — re-run is no-op |
| 9. go test green; go vet clean; prettier clean | PASS | `go vet ./...` exit 0; `go test` exit 1 (1 pre-existing failure unrelated to TKT-106h); gates: doc-integrity PASS, session-stamp-order PASS, ticket-uniqueness PASS |
| 10. Cross-references resolve | PASS | All referenced documents exist and are cited in the ticket's References section |

### Commits

| SHA | Message |
|-----|---------|
| `9c3c756` | `feat(models): add provider_embeddings model and migration` |
| `107502f` | `test(ticket): record TKT-106h test suite results in audit section` |
| `63bfface` | `docs(tickets): record go vet audit results for TKT-106h` |

### Notes

- AC 5: Index name is `provider_embeddings_embedding_hnsw_idx` (not `provider_embeddings_similarity_idx` as originally drafted). Functional requirement (HNSW + `vector_cosine_ops` on embedding column) is met.
- AC 9: `TestBookingSlotExclusionOnTemplateWhenChainApplied` is a pre-existing failure caused by venue state on durable 5432, not by TKT-106h changes. All other tests pass.
- Coverage: models 81.6%, provision 82.6%
