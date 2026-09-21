-- 000017_audit_template down — reverse of 000017.
--
-- Drops the audit_log and audit_log_outbox tables and their indexes from
-- public.tenant_template. IF EXISTS guards so re-running against an
-- already-clean schema is a no-op.

DROP INDEX IF EXISTS public.tenant_template.audit_log_outbox_tenant_idx;
DROP INDEX IF EXISTS public.tenant_template.audit_log_outbox_pending_idx;
DROP INDEX IF EXISTS public.tenant_template.audit_log_action_occurred_at_idx;
DROP INDEX IF EXISTS public.tenant_template.audit_log_resource_idx;
DROP INDEX IF EXISTS public.tenant_template.audit_log_actor_occurred_at_idx;
DROP INDEX IF EXISTS public.tenant_template.audit_log_occurred_at_idx;
DROP TABLE IF EXISTS public.tenant_template.audit_log_outbox;
DROP TABLE IF EXISTS public.tenant_template.audit_log;
