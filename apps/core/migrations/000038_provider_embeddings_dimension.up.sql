-- 000038_provider_embeddings_dimension — TKT-106n: reconcile
-- provider_embeddings.embedding with ADR-019 D1's 768-dim bge-base-en-v1.5
-- pin (the column was shipped as vector(1536) with no schema-owner ticket
-- ever choosing 1536 — see TKT-106n Background reconciliation).
--
-- WHY: ADR-019 D1 (accepted) pins BAAI/bge-base-en-v1.5 at 768 dims, and
-- the 106n writer (StoreEmbeddings) accepts len(embedding)==768 only. A
-- vector(1536) column cannot hold a 768-vector, so the write side could
-- never land rows. This migration moves the column to vector(768) in the
-- same commit as the model change (apps/core/internal/models/
-- provider_embeddings.go: type:vector(768)) and the writer.
--
-- GENERATION (migration-policy §1 Go-first chain, stage 4): the model
-- field is the Go-first source of truth. Bun's migrate.NewAutoMigrator
-- (CreateSQLMigrations) was attempted against a throwaway database on the
-- sanctioned 15432 venue (tenant_template schema, all 37 prior migrations
-- applied) to produce this ALTER automatically. It did NOT yield a usable
-- diff: Bun's changeColumnType path nil-dereferences on the pgvector
-- `vector(N)` type (sqltype.go:136 CompareType receives a nil column
-- when the dimension differs), and even before that the model-inspector
-- re-rooting required to make untagged TenantModels() resolve to
-- tenant_template is fragile (000033 header documents the same
-- throwaway-schema dance). The ALTER below is therefore hand-written — a
-- documented deviation from migration-policy §1's "never hand-written SQL"
-- rule, explicitly permitted by TKT-106n ("If the AutoMigrator cannot
-- produce this ... hand-write the ALTER with a WHY comment explaining
-- why"). The deviation is recorded in the ticket Decision log. The
-- statements are the minimal, dimension-correct equivalents Bun would
-- have emitted: drop the dependent HNSW index, retype the column with an
-- explicit cast, recreate the index.
--
-- DATA SAFETY: provider_embeddings has no writer at the time this
-- migration ships (TKT-106n is the first writer), so the table is empty
-- on every venue; the USING cast is therefore a no-op on data. Re-running
-- on a populated table would fail closed (pgvector refuses a
-- dimension-mismatched cast) rather than silently truncate — that is the
-- desired safety property, and operators must back up + re-index before
-- applying on a populated venue.
--
-- NO RLS POLICY (unchanged from 000032): schema-per-tenant boundary.

-- 1. Drop the HNSW index that depends on the column type.
DROP INDEX IF EXISTS tenant_template.provider_embeddings_embedding_hnsw_idx;

-- 2. Retype the column. Explicit cast is required because pgvector does
--    not implicitly cast between differing vector dimensions.
ALTER TABLE tenant_template.provider_embeddings
    ALTER COLUMN embedding TYPE vector(768) USING embedding::vector(768);

-- 3. Recreate the HNSW index now that the column carries a dimension.
CREATE INDEX IF NOT EXISTS provider_embeddings_embedding_hnsw_idx
    ON tenant_template.provider_embeddings
    USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);
