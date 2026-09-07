-- 000001_init — initial platform schema for csprng/core.
--
-- This migration is the canonical source of truth for:
--   1. public.tenants — the platform-wide tenant registry.
--      Shape MUST match apps/core/cmd/provision-slug/main.go:
--      that command issues a fallback CREATE TABLE on first invocation
--      with the same column set. Any divergence will break provisioning
--      on greenfield deployments that have not yet run this migration.
--   2. public.schema_migrations — applied-migration tracking.
--      Bun's migrate package owns this table via WithTableName; the
--      columns mirror its Migration struct (id, name, group_id,
--      migrated_at). We pre-create it here so status/down commands
--      work even before Bun has had a chance to lazy-create it.
--   3. public.tenant_template schema — a template schema that mirrors
--      the per-tenant shape. New tenant schemas (tenant_{tid}) are
--      created via EnsureTenantSchema (see internal/models/tenant.go),
--      which issues the same DDL against the chosen schema. The
--      template lives in public so AutoMigrate against the default
--      schema sees it as a regular set of tables.
--
-- This migration is forward-only at runtime; the matching .down.sql is
-- provided so `migrate down` rolls back cleanly during local iteration.

-- ---------------------------------------------------------------------
-- 1. tenants
-- ---------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS public.tenants (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subdomain   TEXT UNIQUE NOT NULL,
    name        TEXT NOT NULL,
    schema_name TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'active',
    plan        TEXT NOT NULL DEFAULT 'starter',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at  TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS tenants_subdomain_idx ON public.tenants (subdomain);
CREATE INDEX IF NOT EXISTS tenants_schema_name_idx ON public.tenants (schema_name);

-- ---------------------------------------------------------------------
-- 2. schema_migrations
-- ---------------------------------------------------------------------
-- Bun's migrate.Migrator tracks applied migrations in this table when
-- configured with WithTableName("schema_migrations"). The shape below
-- mirrors Bun's Migration struct so the migrator can read/write it
-- without surprises:
--   id          bigserial primary key (Bun's auto-increment ID)
--   name        text — migration filename minus .up.sql/.down.sql
--   group_id    bigint — batch id (incremented on each Migrate call)
--   migrated_at timestamptz — when the migration was applied
--   comment     text — optional human comment
--
-- Pre-creating the table here means migrate up/down/status work even
-- on a fresh DB that has never run Bun before. If Bun has already
-- created the table, the IF NOT EXISTS clauses are no-ops.

CREATE TABLE IF NOT EXISTS public.schema_migrations (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    group_id    BIGINT NOT NULL,
    migrated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    comment     TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS schema_migrations_name_idx
    ON public.schema_migrations (name);

-- ---------------------------------------------------------------------
-- 3. tenant_template — per-tenant template shape
-- ---------------------------------------------------------------------
-- Every per-tenant schema (tenant_{tid} or ind_{provider_id}) is created
-- with the same set of tables. We materialise one such schema in public
-- so developers can inspect the shape via psql, and so AutoMigrate
-- against the public default schema has a complete picture of what the
-- per-tenant reality looks like.
--
-- The application code does NOT read or write to public.tenant_template
-- at runtime; only EnsureTenantSchema touches it (and only as a source
-- of shape — it actually executes CREATE TABLE IF NOT EXISTS against
-- the chosen tenant schema directly).
--
-- Column sets follow docs/architecture/table-schemas.md.

CREATE SCHEMA IF NOT EXISTS public.tenant_template;

-- Bookings -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tenant_template.bookings (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id          TEXT NOT NULL,
    provider_id     TEXT NOT NULL,
    consumer_id     TEXT NOT NULL,
    session_id      UUID NOT NULL,
    status          TEXT NOT NULL,
    idempotency_key TEXT UNIQUE,
    slot_start      TIMESTAMPTZ NOT NULL,
    slot_end        TIMESTAMPTZ NOT NULL,
    confirmed_at    TIMESTAMPTZ,
    cancelled_at    TIMESTAMPTZ,
    cancel_reason   TEXT,
    created_by      TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS bookings_provider_slot_idx
    ON public.tenant_template.bookings (provider_id, slot_start);
CREATE INDEX IF NOT EXISTS bookings_consumer_idx
    ON public.tenant_template.bookings (consumer_id);
CREATE INDEX IF NOT EXISTS bookings_org_status_idx
    ON public.tenant_template.bookings (org_id, status);

-- Sessions -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tenant_template.sessions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id      UUID NOT NULL,
    provider_id     TEXT NOT NULL,
    consumer_id     TEXT NOT NULL,
    status          TEXT NOT NULL,
    lobby_entered_at TIMESTAMPTZ,
    live_started_at TIMESTAMPTZ,
    ended_at        TIMESTAMPTZ,
    end_reason      TEXT,
    consent_receipt TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS sessions_booking_idx
    ON public.tenant_template.sessions (booking_id);
CREATE INDEX IF NOT EXISTS sessions_provider_idx
    ON public.tenant_template.sessions (provider_id);
CREATE INDEX IF NOT EXISTS sessions_consumer_idx
    ON public.tenant_template.sessions (consumer_id);

-- Providers ------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tenant_template.providers (
    id            TEXT PRIMARY KEY,
    org_id        TEXT,
    display_name  TEXT NOT NULL,
    status        TEXT NOT NULL,
    kyc_status    TEXT NOT NULL DEFAULT 'pending',
    credentials   JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS providers_org_idx
    ON public.tenant_template.providers (org_id);

-- Consumers ------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tenant_template.consumers (
    id            TEXT PRIMARY KEY,
    display_name  TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'active',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Org settings ---------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.tenant_template.org_settings (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id      TEXT NOT NULL,
    key         TEXT NOT NULL,
    value       JSONB NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS org_settings_org_idx
    ON public.tenant_template.org_settings (org_id);
