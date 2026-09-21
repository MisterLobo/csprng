-- 000018_b1_audit_events down — reverse of 000018.

DROP INDEX IF EXISTS public.idx_b1_audit_resource;
DROP INDEX IF EXISTS public.idx_b1_audit_action;
DROP INDEX IF EXISTS public.idx_b1_audit_tenant_time;
DROP TABLE IF EXISTS public.b1_audit_events;
