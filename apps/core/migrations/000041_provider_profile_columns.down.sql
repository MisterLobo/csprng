-- 000041_provider_profile_columns (down) — TKT-050b: drop the four
-- provider-profile columns. Bun-rendered rollback (CreateSQLMigrations
-- down pair), transcribed verbatim with the same two disclosed edits as
-- the up migration (qualifier remap to bare tenant_template; no default
-- quoting needed on DROP). Column order mirrors Bun's down emission.

ALTER TABLE tenant_template.providers DROP COLUMN "timezone";
ALTER TABLE tenant_template.providers DROP COLUMN "bio";
ALTER TABLE tenant_template.providers DROP COLUMN "avatar_url";
ALTER TABLE tenant_template.providers DROP COLUMN "service_types";
