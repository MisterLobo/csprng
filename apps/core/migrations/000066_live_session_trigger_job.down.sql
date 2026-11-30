-- 000066_live_session_trigger_job (down) — TKT-207ab: exact rollback of
-- the up pair.
--
-- WHY: the down pair drops the trigger-job table in one statement. The
-- table is a delivery/job ledger, not a system of record: its rows are
-- derivable from the authoritative booking_confirmed_outbox row plus the
-- workflow state, and no other table references it (no FK). Dropping it
-- strands no dependent object — the named UNIQUE constraint and its
-- backing index go with the table, and re-running the up migration
-- recreates both. A dropped in-flight job simply re-emits from the outbox
-- on the next delivery instead of firing from a stale row.

DROP TABLE IF EXISTS tenant_template.live_session_trigger_job;
