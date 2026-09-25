-- 000022_recording_consent — rollback for TKT-180 interim.
--
-- WHY: every migration carries a matching .down.sql so `migrate down`
-- rolls back cleanly during local iteration (migration-policy §1 Rules).
-- Drops the interim consent table; secondary indexes drop implicitly
-- with it. Runtime tenant schemas are unaffected (they are managed by
-- EnsureTenantSchema).

DROP TABLE IF EXISTS tenant_template.recording_artifacts;
