-- 000020_availability_ddl — rollback for TKT-149.
--
-- WHY: every migration carries a matching .down.sql so `migrate down`
-- rolls back cleanly during local iteration (migration-policy §1 Rules).
-- Drops the four template tables in reverse dependency order (4 → 1);
-- secondary indexes drop implicitly with their tables. Runtime tenant
-- schemas are unaffected (they are managed by EnsureTenantSchema, and
-- provider_schedules was never touched by the up migration).

DROP TABLE IF EXISTS tenant_template.org_booking_policies;
DROP TABLE IF EXISTS tenant_template.provider_settings;
DROP TABLE IF EXISTS tenant_template.availability_overrides;
DROP TABLE IF EXISTS tenant_template.availability_blocks;
