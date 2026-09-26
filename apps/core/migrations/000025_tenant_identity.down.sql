-- 000025_tenant_identity — rollback for TKT-141 Slice 1.
--
-- WHY: every migration carries a matching .down.sql so `migrate down`
-- rolls back cleanly during local iteration (migration-policy §1 Rules).
-- Drops the four template tables (4 → 1); UNIQUE constraints drop
-- implicitly with their tables. Runtime tenant schemas are unaffected
-- (they are managed by EnsureTenantSchema, never by this template
-- migration). public.memberships / public.invitations /
-- public.opaque_records / public.users are untouched by the up
-- migration, so there is nothing to restore here.

DROP TABLE IF EXISTS tenant_template.invitations;
DROP TABLE IF EXISTS tenant_template.memberships;
DROP TABLE IF EXISTS tenant_template.ident;
DROP TABLE IF EXISTS tenant_template.users;
