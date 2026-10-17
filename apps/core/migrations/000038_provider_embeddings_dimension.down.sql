-- 000038_provider_embeddings_dimension — down migration
--
-- Reverts embedding back to vector(1536). The reverse cast only
-- succeeds on an empty (or already-1536-dim) table; populated
-- 768-dim rows fail closed. Symmetric with the up migration.

DROP INDEX IF EXISTS tenant_template.provider_embeddings_embedding_hnsw_idx;

ALTER TABLE tenant_template.provider_embeddings
    ALTER COLUMN embedding TYPE vector(1536) USING embedding::vector(1536);

CREATE INDEX IF NOT EXISTS provider_embeddings_embedding_hnsw_idx
    ON tenant_template.provider_embeddings
    USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);
