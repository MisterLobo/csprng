-- 000021_entity_id_uuid_convergence — rollback for TKT-154.
--
-- WHY: every migration has a matching down (migration-policy §1). UUID values
-- cast back to canonical TEXT without loss. The provider columns/table removed
-- below are tenant_template reference shape, not runtime tenant rows; the
-- normal reviewed rollback and restored-backup procedure still applies.

DROP TABLE IF EXISTS tenant_template.provider_schedules;

ALTER TABLE tenant_template.providers DROP COLUMN IF EXISTS default_schedule_id;
ALTER TABLE tenant_template.providers DROP COLUMN IF EXISTS wrapped_privkey;
ALTER TABLE tenant_template.providers DROP COLUMN IF EXISTS pubkey;
ALTER TABLE tenant_template.providers DROP COLUMN IF EXISTS slug;

ALTER TABLE tenant_template.provider_settings
    ALTER COLUMN provider_id TYPE TEXT USING provider_id::text;
ALTER TABLE tenant_template.availability_overrides
    ALTER COLUMN provider_id TYPE TEXT USING provider_id::text;
ALTER TABLE tenant_template.availability_blocks
    ALTER COLUMN provider_id TYPE TEXT USING provider_id::text;

ALTER TABLE tenant_template.consumers
    ALTER COLUMN id DROP DEFAULT;
ALTER TABLE tenant_template.providers
    ALTER COLUMN id DROP DEFAULT;
ALTER TABLE tenant_template.consumers
    ALTER COLUMN id TYPE TEXT USING id::text;
ALTER TABLE tenant_template.providers
    ALTER COLUMN id TYPE TEXT USING id::text;

ALTER TABLE tenant_template.sessions
    ALTER COLUMN consumer_id TYPE TEXT USING consumer_id::text;
ALTER TABLE tenant_template.sessions
    ALTER COLUMN provider_id TYPE TEXT USING provider_id::text;
ALTER TABLE tenant_template.bookings
    ALTER COLUMN consumer_id TYPE TEXT USING consumer_id::text;
ALTER TABLE tenant_template.bookings
    ALTER COLUMN provider_id TYPE TEXT USING provider_id::text;
