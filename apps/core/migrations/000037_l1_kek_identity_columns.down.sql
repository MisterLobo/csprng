-- 000037_l1_kek_identity_columns (DOWN) — TKT-125r: rollback of the
-- additive `KEK_identity` wrap columns on tenant_template.users.
--
-- WHY: migration-policy §1 requires every up migration to have a matching
-- reversible down ("Every migration file has a matching `.down.sql`
-- rollback"). The two statements below are Bun's own reverse changeset
-- ordering for the paired up file: the exact reverse of the up direction's
-- ADD order (Bun's CreateSQLMigrations `.down.sql` rendering for this same
-- diff run) — the same convention as the 000033 down file, which carries
-- the identical WHY-COMMENT shape and reverse-statement ordering for the
-- additive L1 columns on the same table.
--
-- GENERATION: transcribed VERBATIM from the same Bun engine run as the
-- paired up.sql (migrate.NewAutoMigrator(...).CreateSQLMigrations on the
-- pgtest venue at 15432, 2026-10-12, chain state in the throwaway
-- `t125r_users` schema), with the same single schema-qualifier remap to
-- `tenant_template`. Nothing here is hand-written.
--
-- NOTE ON LOSSINESS: dropping these columns DESTROYS any `KEK_identity`
-- wrap written to them, so the down migration is not a safe operation once
-- the client ceremony has sealed a blob. That is inherent to a DROP COLUMN
-- rollback and is why the down file exists as an operator escape hatch for
-- a rollback issued BEFORE any writer exists — this migration ships with
-- no server-side population path (TKT-125r scope: storage substrate plus
-- the StoreWrappedKeys/FetchWrappedKeys transport, and the writer is the
-- client ceremony, never the server). The identical note appears on the
-- paired 000033 down file for the same reason.
--
-- No RLS policy is involved in either direction (ADR-004:26 — the schema
-- is the boundary for these schema-per-tenant tables).

---------------------------------------------------------------------
-- 1. users — reverse of the up file's §1 (registry row 5 wrap)
---------------------------------------------------------------------

ALTER TABLE tenant_template.users DROP COLUMN "wrapped_kek_identity";
ALTER TABLE tenant_template.users DROP COLUMN "wrapped_kek_identity_nonce";
