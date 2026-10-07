-- 000032_provider_embeddings — TKT-106b: pgvector embedding index for
-- semantic retrieval (Stage 4 of the AI search pipeline).
--
-- WHY: the AI search pipeline (ADR-018, search-pipeline.md Stage 4)
-- requires a per-tenant pgvector index for ANN retrieval over provider
-- service descriptions. The P runtime (Python AI authority) generates
-- int8-quantized embedding vectors at provider registration/update time
-- using vLLM; the ANN retrieval at query time uses this stored vector.
--
-- GENERATION (migration-policy §1 Go-first chain, stage 4): the
-- statements below are transcribed VERBATIM from Bun's own schema-diff
-- engine — migrate.NewAutoMigrator(...).CreateSQLMigrations (bun
-- v1.2.18, migrate/auto.go:239) — run with models.TenantModels() as
-- the target state. Nothing is hand-written: Bun emitted these exact
-- strings, and the model fields are the Go-first source of truth this
-- repo binds (apps/core/internal/models/provider_embeddings.go
-- ProviderEmbeddings, SearchAuditLog).
--
-- PRIVACY CONTRACT (ADR-018 D2, search-pipeline.md Stage 4):
--   - Vectors are derived from generic service descriptions authored
--     by the provider, never from consumer query text.
--   - The server never sees raw or PII-filtered query text — only the
--     int8 vector and the typed envelope.
--   - Per-tenant pgvector index; no cross-tenant bleed.
--
-- NO RLS POLICY, correctly: both tables are schema-per-tenant and the
-- SCHEMA is the isolation boundary — ADR-004 §"Schema-Per-Tenant
-- Isolation (Postgres)": "no tenant_id column, no RLS policies
-- needed". internal/db/rls.go is untouched. A policy here would be
-- unenforced theatre and a second, false isolation story.
--
-- IDEMPOTENCY: CREATE TABLE IF NOT EXISTS is natively idempotent.
--
-- Naming note: the template schema is addressed as bare `tenant_template`
-- (the executable form per the 000020 header; three-part names are
-- rejected by Postgres).

---------------------------------------------------------------------
-- 1. provider_embeddings — pgvector embedding index
---------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.provider_embeddings (
    "id" uuid NOT NULL DEFAULT gen_random_uuid(),
    "provider_id" uuid NOT NULL,
    "embedding" vector NOT NULL,
    "model_version" text NOT NULL,
    "model_dimension" integer NOT NULL,
    "is_stale" BOOLEAN NOT NULL DEFAULT false,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(),
    "updated_at" TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY ("id")
);

-- HNSW index for ANN search on the embedding column.
-- Parameters: m=16, ef_construction=64 (sensible defaults per ADR-018
-- deferred #2). The index is created with cosine distance operator
-- for similarity search.
CREATE INDEX IF NOT EXISTS provider_embeddings_embedding_hnsw_idx
    ON tenant_template.provider_embeddings
    USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

-- Index on model_version for staleness queries.
CREATE INDEX IF NOT EXISTS provider_embeddings_model_version_idx
    ON tenant_template.provider_embeddings (model_version);

-- Index on provider_id for join with providers table.
CREATE INDEX IF NOT EXISTS provider_embeddings_provider_id_idx
    ON tenant_template.provider_embeddings (provider_id);

---------------------------------------------------------------------
-- 2. search_audit_log — audit trail for semantic retrieval queries
---------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.search_audit_log (
    "id" uuid NOT NULL DEFAULT gen_random_uuid(),
    "envelope_hash" text NOT NULL,
    "model_version" text NOT NULL,
    "candidate_count_in" integer NOT NULL,
    "candidate_count_out" integer NOT NULL,
    "fallback_used" BOOLEAN NOT NULL DEFAULT false,
    "index_stale" BOOLEAN NOT NULL DEFAULT false,
    "stage_duration_ms" bigint NOT NULL,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY ("id")
);

-- Index on envelope_hash for dedup and correlation.
CREATE INDEX IF NOT EXISTS search_audit_log_envelope_hash_idx
    ON tenant_template.search_audit_log (envelope_hash);

-- Index on created_at for time-range queries.
CREATE INDEX IF NOT EXISTS search_audit_log_created_at_idx
    ON tenant_template.search_audit_log (created_at);
