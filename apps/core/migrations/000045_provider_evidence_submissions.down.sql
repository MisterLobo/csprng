-- 000045_provider_evidence_submissions (down) — TKT-331a: exact rollback
-- of the up pair.
--
-- WHY: the down pair drops the pending-record table in one statement.
-- Rows are pre-attach submissions (state and outcome only, never
-- evidence values), so nothing else in the schema depends on this
-- table; a pending_review row consumed by the D4 release transaction
-- is deleted by that transaction, not by this rollback.

DROP TABLE IF EXISTS tenant_template.provider_evidence_submissions;
