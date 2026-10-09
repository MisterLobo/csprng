-- 000034_search_audit_log_graph_fallback — down migration
--
-- WHY: reverses 000034_search_audit_log_graph_fallback.up.sql (Bun's own
-- down-rendering, qualifiers remapped to tenant_template per the up
-- file's transcription note). Drops the two additive audit columns.
-- Pre-flag rows carry no data in these columns, so the rollback is
-- lossless by construction.

ALTER TABLE tenant_template.search_audit_log DROP COLUMN "graph_fallback";
ALTER TABLE tenant_template.search_audit_log DROP COLUMN "rubric_version";
