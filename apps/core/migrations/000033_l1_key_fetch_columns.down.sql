-- 000033_l1_key_fetch_columns (DOWN) — TKT-125f: rollback of the
-- additive L1 wrapped-key fetch columns on tenant_template.users and
-- tenant_template.providers.
--
-- WHY: migration-policy §1 requires every up migration to have a matching
-- reversible down ("Every migration file has a matching `.down.sql`
-- rollback"). The five statements below are Bun's own reverse changeset
-- ordering for the paired up file: within each table, the exact reverse
-- of the up direction's ADD order (Bun's CreateSQLMigrations `.down.sql`
-- rendering for this same diff run), and providers-before-users, the
-- reverse of the up file's table order — the same convention as the
-- 000031 down file. The three providers-run artifacts excluded from the
-- up direction (the two `SET DEFAULT []` re-assertions and the
-- `providers_slug_key` UNIQUE — see the paired up.sql header) have no
-- down counterpart here because they were never applied by the up: there
-- is nothing to reverse. Bun's own down-rendering of those artifacts
-- (`DROP CONSTRAINT ""`, `SET DEFAULT \x5b5d`) is recorded in the up
-- header as the proof they are not well-formed reversals of live shape.
--
-- NOTE ON LOSSINESS: dropping these columns DESTROYS any wrapped blobs
-- written to them, so the down migration is not a safe operation once a
-- writer has sealed a blob. That is inherent to a DROP COLUMN rollback
-- and is why the down file exists as an operator escape hatch for a
-- rollback issued BEFORE any writer exists — this migration ships with
-- no population path (TKT-125f scope: schema only, no writer; the
-- FetchWrappedKeys endpoint reads these columns but never writes them).
--
-- No RLS policy is involved in either direction (ADR-004:26 — the schema
-- is the boundary for these schema-per-tenant tables).

---------------------------------------------------------------------
-- 1. providers — reverse of the up file's §2 (registry row 7 wrap)
---------------------------------------------------------------------

ALTER TABLE tenant_template.providers DROP COLUMN "kek_salt";
ALTER TABLE tenant_template.providers DROP COLUMN "wrapped_privkey_nonce";

---------------------------------------------------------------------
-- 2. users — reverse of the up file's §1 (R5a wrap)
---------------------------------------------------------------------

ALTER TABLE tenant_template.users DROP COLUMN "wrapped_rootKEK_nonce";
ALTER TABLE tenant_template.users DROP COLUMN "rootKEK_wrap_salt";
ALTER TABLE tenant_template.users DROP COLUMN "wrapped_rootKEK";
