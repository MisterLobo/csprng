-- 000021_entity_id_uuid_convergence — TKT-154 execution of TKT-148's
-- closed TEXT/UUID -> UUID entity-key ruling.
--
-- WHY: the canonical provider/consumer identity is a server-generated UUID,
-- but the reviewed template still declared providers/consumers as TEXT and
-- booking/session/availability/settings references as TEXT or VARCHAR. Those
-- mismatches force lossy boundary casts and can force full scans on provider
-- PK lookups. This migration makes the effective tenant_template shape match
-- TenantModels(), adds the coexistence-only provider_schedules table, and
-- records the missing provider columns. It does not retire schedules or
-- providers.default_schedule_id (TKT-142 R5 remains deferred).
--
-- GENERATION (migration-policy §1 Go-first chain): the changed Bun structs in
-- apps/core/internal/models/{tenant,availability}.go are registered in
-- TenantModels(). The migrate binary still has no `diff` subcommand
-- (`go run ./cmd/migrate diff` => unknown command on 2026-09-25), and Bun
-- v1.2.18 still has no CHECK/index struct-tag renderer. As disclosed by
-- TKT-149, the type changes below were transcribed from Bun's rendered
-- NewCreateTable shape and the single Go inventory
-- TenantEntityIDTypeConversions; the extended model≡SQL tests apply the
-- ordered CREATE/ALTER catalog and compare types, defaults, nullability,
-- PKs, and declared FKs bidirectionally. This is an interim disclosed chain,
-- not a hand-written-SQL waiver.
--
-- DATA SAFETY / ROLLOUT: every TEXT -> UUID statement uses an explicit ::uuid
-- cast, so malformed data aborts the transaction; no value is generated,
-- truncated, coerced, or discarded. The per-tenant EnsureTenantSchema path
-- first runs pg_input_is_valid, duplicate, orphan, and schedule-ownership
-- preflights and refuses to ALTER when any finding exists. Operators must
-- take/restore-test a backup and run that preflight for each non-empty tenant
-- before this template migration or per-tenant convergence. UUID -> TEXT in
-- 000021_entity_id_uuid_convergence.down.sql is lossless for canonical UUID
-- values, but still requires the normal reviewed rollback window.
--
-- Idempotency: missing columns/table/index use IF NOT EXISTS. Type ALTERs are
-- migration-once operations; re-running the migration runner does not apply
-- them twice.

CREATE SCHEMA IF NOT EXISTS tenant_template;

-- 1. Booking/session entity references -------------------------------------

ALTER TABLE tenant_template.bookings
    ALTER COLUMN provider_id TYPE UUID USING provider_id::uuid;
ALTER TABLE tenant_template.bookings
    ALTER COLUMN consumer_id TYPE UUID USING consumer_id::uuid;
ALTER TABLE tenant_template.sessions
    ALTER COLUMN provider_id TYPE UUID USING provider_id::uuid;
ALTER TABLE tenant_template.sessions
    ALTER COLUMN consumer_id TYPE UUID USING consumer_id::uuid;

-- 2. Provider/consumer primary keys and missing provider columns ------------

ALTER TABLE tenant_template.providers
    ALTER COLUMN id TYPE UUID USING id::uuid;
ALTER TABLE tenant_template.providers
    ALTER COLUMN id SET DEFAULT gen_random_uuid();
ALTER TABLE tenant_template.consumers
    ALTER COLUMN id TYPE UUID USING id::uuid;
ALTER TABLE tenant_template.consumers
    ALTER COLUMN id SET DEFAULT gen_random_uuid();

-- Add without fabricated values, then apply the model's constraints/defaults.
-- A pre-existing template row therefore fails closed instead of receiving a
-- guessed slug or placeholder key material.
ALTER TABLE tenant_template.providers ADD COLUMN IF NOT EXISTS slug TEXT;
ALTER TABLE tenant_template.providers ALTER COLUMN slug SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS providers_slug_uidx
    ON tenant_template.providers (slug);

ALTER TABLE tenant_template.providers ADD COLUMN IF NOT EXISTS pubkey BYTEA;
ALTER TABLE tenant_template.providers ALTER COLUMN pubkey SET DEFAULT '[]';
ALTER TABLE tenant_template.providers ALTER COLUMN pubkey SET NOT NULL;

ALTER TABLE tenant_template.providers ADD COLUMN IF NOT EXISTS wrapped_privkey BYTEA;
ALTER TABLE tenant_template.providers ALTER COLUMN wrapped_privkey SET DEFAULT '[]';
ALTER TABLE tenant_template.providers ALTER COLUMN wrapped_privkey SET NOT NULL;

ALTER TABLE tenant_template.providers ADD COLUMN IF NOT EXISTS default_schedule_id UUID;

-- 3. Availability/settings provider keys ----------------------------------

ALTER TABLE tenant_template.availability_blocks
    ALTER COLUMN provider_id TYPE UUID USING provider_id::uuid;
ALTER TABLE tenant_template.availability_overrides
    ALTER COLUMN provider_id TYPE UUID USING provider_id::uuid;
ALTER TABLE tenant_template.provider_settings
    ALTER COLUMN provider_id TYPE UUID USING provider_id::uuid;

-- 4. Provider schedules (coexistence only) ---------------------------------
-- Transcribed from ProviderSchedule in tenant.go. This table remains until
-- the separately reviewed R5 backfill/retirement contract lands.

CREATE TABLE IF NOT EXISTS tenant_template.provider_schedules (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id     UUID NOT NULL,
    name            TEXT NOT NULL DEFAULT 'Default',
    description     TEXT NOT NULL DEFAULT '',
    is_default      BOOLEAN NOT NULL DEFAULT false,
    weekly_schedule JSONB NOT NULL DEFAULT '[]',
    valid_from      TIMESTAMPTZ NOT NULL DEFAULT now(),
    valid_until     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
