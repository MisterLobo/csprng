-- 000035_bootstrap_subject_link (DOWN) — TKT-125n: rollback of the
-- subject-to-userID linkage template table.
--
-- WHY: migration-policy §1 requires every up migration to have a matching
-- reversible down ("Every migration file has a matching `.down.sql`
-- rollback"). The single statement below drops the template table the up
-- file creates. Runtime tenant schemas are unaffected (they are managed
-- by EnsureTenantSchema, never by this template migration).
--
-- NOTE ON LOSSINESS: dropping this table DESTROYS every subject linkage
-- written to it, so the down migration is not a safe operation once the
-- founder-seed writer has linked a subject. That is inherent to a DROP
-- TABLE rollback and is why the down file exists as an operator escape
-- hatch for a rollback issued BEFORE any writer exists.
--
-- No RLS policy is involved in either direction (ADR-004:26 — the schema
-- is the boundary for schema-per-tenant tables).

DROP TABLE IF EXISTS tenant_template.bootstrap_subject_links;
