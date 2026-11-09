-- 000047_provider_activation_outbox (down) — TKT-331g: exact rollback
-- of the up pair.
--
-- WHY: the down pair drops the activation-outbox table in one statement.
-- The table is a delivery queue, not a system of record: processed rows
-- are converged derived-store state (embeddings + graph), and
-- unprocessed rows are re-derivable from providers.status = 'active'.
-- Nothing else in the schema depends on this table (no FK references
-- it), so dropping it strands no dependent object; an in-flight
-- activation whose outbox row dies with the table simply syncs on the
-- next batch run instead of through the worker.

DROP TABLE IF EXISTS tenant_template.provider_activation_outbox;
