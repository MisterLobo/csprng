-- 000032_provider_embeddings — down migration
--
-- Drops the tables and indexes created by 000032_provider_embeddings.up.sql.
-- This is a destructive operation; use with care.

DROP INDEX IF EXISTS tenant_template.search_audit_log_created_at_idx;
DROP INDEX IF EXISTS tenant_template.search_audit_log_envelope_hash_idx;
DROP INDEX IF EXISTS tenant_template.search_audit_log_tenant_id_idx;
DROP TABLE IF EXISTS tenant_template.search_audit_log;

DROP INDEX IF EXISTS tenant_template.provider_embeddings_provider_id_idx;
DROP INDEX IF EXISTS tenant_template.provider_embeddings_model_version_idx;
DROP INDEX IF EXISTS tenant_template.provider_embeddings_embedding_hnsw_idx;
DROP TABLE IF EXISTS tenant_template.provider_embeddings;
