-- 000015_audit_log down — reverse of 000015.
--
-- Drops the audit_log table and its indexes. IF EXISTS guards so re-running
-- against an already-clean schema is a no-op.
--
-- Rolling back destroys all audit records. This is only safe before any
-- audit records have been written (Phase 1 deploys the schema; Phase 2
-- starts writing records).

DROP INDEX IF EXISTS public.audit_log_action_occurred_at_idx;
DROP INDEX IF EXISTS public.audit_log_resource_idx;
DROP INDEX IF EXISTS public.audit_log_actor_occurred_at_idx;
DROP INDEX IF EXISTS public.audit_log_occurred_at_idx;
DROP TABLE IF EXISTS public.audit_log;
