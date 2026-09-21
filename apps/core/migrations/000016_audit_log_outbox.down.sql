-- 000016_audit_log_outbox down — reverse of 000016.
--
-- Drops the audit_log_outbox table and its indexes. IF EXISTS guards so
-- re-running against an already-clean schema is a no-op.
--
-- Rolling back destroys all pending outbox records. Events already published
-- to NATS JetStream are not affected (JetStream retains them per its
-- retention policy).

DROP INDEX IF EXISTS public.audit_log_outbox_tenant_idx;
DROP INDEX IF EXISTS public.audit_log_outbox_pending_idx;
DROP TABLE IF EXISTS public.audit_log_outbox;
