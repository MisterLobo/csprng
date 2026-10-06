-- 000031_l1_ciphertext_columns (DOWN) — TKT-125a: rollback of the additive
-- L1 ciphertext + nonce columns on tenant_template.users and
-- tenant_template.bookings.
--
-- WHY: migration-policy §1 requires every up migration to have a matching
-- reversible down ("Every migration file has a matching `.down.sql`
-- rollback"). The twelve statements below are transcribed VERBATIM from Bun's
-- own schema-diff engine (migrate.NewAutoMigrator(…).CreateSQLMigrations, bun
-- v1.2.18, migrate/auto.go:239), run with models.TenantModels() as the target
-- state against the reviewed chain 000001..000030 applied to a throwaway schema
-- on the pgtest venue, 2026-10-06. See the paired
-- 000031_l1_ciphertext_columns.up.sql header for the full generation record
-- and for the nine artifact statements excluded from both directions (count
-- corrected 2026-10-06, TKT-125a QA defect 3 — see the paired up.sql header).
--
-- The down direction drops each column in the reverse of the order the up
-- added them, which is Bun's own reverse changeset ordering.
--
-- NOTE ON LOSSINESS: dropping these columns DESTROYS any L1 ciphertext written
-- to them, so the down migration is not a safe operation once Phase 3 has
-- sealed a blob. That is inherent to a DROP COLUMN rollback and is why the
-- down file exists as an operator escape hatch for a rollback issued BEFORE
-- any writer exists — this migration ships with no population path
-- (TKT-125a scope: schema only, no writer).
--
-- No RLS policy is involved in either direction (ADR-004:26 — the schema is
-- the boundary for these schema-per-tenant tables).

---------------------------------------------------------------------
-- 1. bookings — reverse of ADR-026 S2 :264-283
---------------------------------------------------------------------

ALTER TABLE tenant_template.bookings DROP COLUMN "ciphertext_ephemeral_nonce";
ALTER TABLE tenant_template.bookings DROP COLUMN "ephemeral_consumer_wrapped_privkey_nonce";
ALTER TABLE tenant_template.bookings DROP COLUMN "dh_salt";
ALTER TABLE tenant_template.bookings DROP COLUMN "ciphertext_ephemeral";
ALTER TABLE tenant_template.bookings DROP COLUMN "ciphertext_lt";
ALTER TABLE tenant_template.bookings DROP COLUMN "ephemeral_consumer_wrapped_privkey";
ALTER TABLE tenant_template.bookings DROP COLUMN "ephemeral_consumer_pubkey";
ALTER TABLE tenant_template.bookings DROP COLUMN "ciphertext_lt_nonce";

---------------------------------------------------------------------
-- 2. users — reverse of ADR-026 S3 :298-304
---------------------------------------------------------------------

ALTER TABLE tenant_template.users DROP COLUMN "own_data_kek_salt";
ALTER TABLE tenant_template.users DROP COLUMN "wrapped_own_data_key_nonce";
ALTER TABLE tenant_template.users DROP COLUMN "wrapped_own_data_key";
ALTER TABLE tenant_template.users DROP COLUMN "wrapped_crk_nonce";