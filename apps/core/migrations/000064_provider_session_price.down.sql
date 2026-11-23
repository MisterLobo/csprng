-- 000064_provider_session_price (down) — TKT-293k: drop the provider session
-- price column. Bun-rendered rollback (CreateSQLMigrations down pair):
--   ALTER TABLE "public"."providers" DROP COLUMN "session_price_minor";
-- transcribed verbatim with the same disclosed qualifier remap as the up
-- migration (bare tenant_template.providers, the executable template form).
-- No default-quoting edit is needed on a DROP. Existing prices are lost on
-- rollback by construction — this is a schema rollback, not a data migration.

ALTER TABLE tenant_template.providers DROP COLUMN "session_price_minor";
