# Ticket: Database schema for search pipeline (pgvector index, schedule, reference to existing schemas)

- **Type:** feature
- **Tags:** backend, database, docs
- **Status:** draft
- **Responsible agent:** backend-lead, database-lead
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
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

**Per-tenant availability/schedule (`availability_blocks` equivalent):**

```
CREATE TABLE IF NOT EXISTS availability_blocks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  provider_id UUID NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
  start_time TIMESTAMP WITH TIME ZONE NOT NULL,
  end_time TIMESTAMP WITH TIME ZONE NOT NULL,
  slot_duration_minutes INTEGER DEFAULT 60,
  is_available BOOLEAN DEFAULT TRUE,
  tenant_scope UUID NOT NULL,
  created_at TIMESTAMP DEFAULT now()
);
CREATE INDEX availability_provider_time_idx ON availability_blocks(provider_id, start_time, end_time);
CREATE INDEX availability_tenant_idx ON availability_blocks(tenant_scope);
```

Note: This schema supports the slot-matching logic (Stage 5 of the pipeline, owned by G runtime). The `provider_id` references the provider table (from `TKT-049` / `tenancy-data.md`). The time-window overlap logic operates on `(start_time, end_time)` ranges.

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
CREATE INDEX IF NOT EXISTS availability_provider_time_idx ON availability_blocks(provider_id, start_time, end_time);
CREATE INDEX IF NOT EXISTS availability_tenant_idx ON availability_blocks(tenant_scope);
```

Note: Migration uses `IF NOT EXISTS` for idempotency; empty schemas fill on next run.

**Bun ORM factory update (`models/` package):**

- `NewTenantDB` must return `*bun.DB` backed by `pgxpool.Pool` with `searchPathHook` setting `search_path = tenant_<slug>, public`
- `EnsureTenantSchema` must call the new DDL (provider_embeddings + availability_blocks) in addition to existing tables (memberships, users, record, etc.)
- `SchemaName(tenantID)` must resolve to `tenant_<slug>` (never `tenant_<UUID>` — the pin mechanism from TKT-032 / TKT-090 applies)
- The `search_path` must be set before any table creation; DDL runs under `tenant_<slug>` schema, not `public`

**Idempotency verification:**

- `SELECT table_name FROM information_schema.tables WHERE table_schema LIKE 'tenant_%'` — confirms tables exist in tenant schema
- `SELECT count(*) FROM public.providers` — confirms no drift (provider tables stay in public, search/availability tables live in tenant schema per design decision)
- Re-run `migrate` produces zero new tables (idempotency)

## Schema isolation verification

**Per `tenancy-data.md` (§4):** Schema-per-tenant isolation (`tenant_{tid}` schema for each tenant). The pgvector index and availability schema live inside `tenant_<slug>`, not `public`.

**Verification steps:**

- `SELECT table_name FROM information_schema.tables WHERE table_schema = 'tenant_<slug>'` — confirms search/availability tables in correct schema
- `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public'` — confirms no search/availability tables leaked to public
- `SELECT count(*) FROM public.providers` — provider reference table stays in public (as per design — providers are shared across tenants, only visibility is tenant-scoped via `provider.tenant_visibility`)
- `SELECT n_live_tup FROM pg_stat_user_tables WHERE schemaname = 'tenant_<slug>'` — confirms tables are live

**Note:** Provider embeddings are stored in the tenant schema (`provider_embeddings` in `tenant_<slug>`). This ensures no cross-tenant bleed: a query with `tenant_id = T1` only searches `T1`'s embeddings. Provider descriptions (the source text for embeddings) are authored by providers and stored in `public.providers` — the embeddings derived from them are tenant-scoped in the index.

## References to existing DB infrastructure

- `pgvector` extension (PostgreSQL Licence, cleared) — `docs/architecture/tech-stacks.md` §Shared infra
- `Apache AGE` (Apache-2.0, cleared) — `docs/architecture/tech-stacks.md` §Shared infra
- Percona Server for PostgreSQL (Percona License, BSD-like, cleared) + `pg_tde` — `docs/architecture/license-policy.md`
- Schema isolation — `docs/architecture/tenancy-data.md` (§4)
- Provider journey / schedule model — `docs/architecture/marketplace-settlement-model.md` §6-§7, `TKT-049`
- Migration ownership — `docs/tickets/TKT-026-bun-migration-runner.md`, `TKT-090-tenant-tables.md`
- Bun ORM factory — `docs/architecture/tech-stacks.md` §G runtime (Go 1.25 + Fiber + Bun ORM + `pgdriver`)

## Acceptance criteria

- [ ] Migration file (`00000X_*.up.sql`) creates `provider_embeddings` + `availability_blocks` in `tenant_<slug>` (idempotent, `IF NOT EXISTS`)
- [ ] `SELECT table_name FROM information_schema.tables WHERE table_schema LIKE 'tenant_%'` confirms tables in correct schema; `public.*` clean
- [ ] `NewTenantDB` updated: `search_path` pinned to `tenant_<slug>, public`; `*bun.DB` backed by `pgxpool.Pool`
- [ ] `EnsureTenantSchema` calls new table DDL; empty schemas converge; re-runs no-op
- [ ] Index `provider_embeddings_similarity_idx` (HNSW, `vector_cosine_ops`) verified via `\d+` or `pg_indexes`
- [ ] Index `availability_provider_time_idx` verified
- [ ] `pgx.ParseConfig` + `RuntimeParams["search_path"]` + `stdlib.GetConnector` verified; zero `public.` drift on query
- [ ] Idempotency verified: `CREATE ... IF NOT EXISTS` no-op on re-run; scratch DB test: `public.providers` stays empty (or unchanged), `tenant_itest*` tables present
- [ ] `go test ./internal/provision/` + `go test ./internal/models/` green; `go vet` clean; prettier clean
- [ ] Cross-references resolve: `search-pipeline.md` Stage 2-3, `tech-stacks.md` (pgvector, AGE, Bun ORM), `tenancy-data.md`, `marketplace-settlement-model.md`, `TKT-049`, `TKT-026`, `TKT-090`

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
