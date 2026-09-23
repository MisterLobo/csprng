-- 000020_availability_ddl — TKT-149: normative availability/settings/policy
-- tables land in tenant_template (design TKT-142 R1–R8, ADR-007 §7).
--
-- WHY: the TKT-142 audit proved availability/settings/policy DDL is absent
-- from tenant schemas while three shapes diverge (ADR-007 sketches vs §7
-- DDL vs TKT-106h vs provider_schedules JSONB). Without these tables the
-- Phase-0 scheduling engine has no write model for provider availability.
-- This migration adds the template copies; runtime per-tenant tables are
-- materialized by EnsureTenantSchema (models.TenantModels) in the same
-- commit's Go change, which additionally enforces the CHECKs and builds
-- the indexes below (Bun cannot render either from struct tags).
--
-- GENERATION (migration-policy §1 Go-first chain): column lists are
-- transcribed from `NewCreateTable` output rendered against the Bun
-- structs in apps/core/internal/models/availability.go (AvailabilityBlock,
-- AvailabilityOverride, ProviderSettings, OrgBookingPolicies) — verified
-- token-for-token (types, NOT NULL, DEFAULTs, PKs) on 2026-09-23. The
-- `migrate` binary has no `diff` subcommand, so there is no machine-diff
-- artifact; the render-and-transcribe step is recorded here instead.
-- CHECK and CREATE INDEX lines come verbatim from the Go single source
-- (AvailabilityChecks / AvailabilityIndexes in the same file) — the
-- parity tests in availability_test.go assert the exact strings.
--
-- SHAPE NOTES (TKT-142 decisions):
--   - NO org_id on availability_blocks / availability_overrides
--     (decision b — join via providers.org_id; the schema is the boundary).
--   - provider_id TEXT per §7 (decision e/R7 — TKT-148 owns convergence).
--   - availability_blocks.name TEXT NOT NULL + length CHECK (TKT-149
--     scope): display-only provider-console label, never a matching key
--     (no index, no UNIQUE), never consumer-facing.
--   - provider_settings.booking_pending_timeout_minutes DEFAULT 15 is the
--     §7 LITERAL pending the timeout ruling (decision d) — no other seeds.
--   - provider_schedules is NOT dropped here (R5 contract deferred to a
--     follow-up; see TKT-149 decision log). Coexistence is backfill-safe:
--     nothing in this file touches provider_schedules or
--     providers.default_schedule_id.
--   - org_settings KV is untouched (R6); the forbidden-duplicate rule
--     lives as IsReservedOrgSettingKey in the models package.
--
-- Idempotency: CREATE TABLE IF NOT EXISTS + IF NOT EXISTS on indexes
-- (established 000002/000003/000009 pattern).
--
-- Naming note: the template schema is addressed as bare `tenant_template`
-- (not `public.tenant_template`). Three-part names are rejected by
-- Postgres (`CREATE SCHEMA public.x` is a syntax error; three-part table
-- names raise "cross-database references are not implemented"), so the
-- `public.`-qualified form used by 000001/000017 cannot execute — that
-- pre-existing gap is recorded as a TKT-149 follow-up. This file uses the
-- executable form, verified by an up/down round-trip on a scratch
-- database (see TKT-149 Verification).

CREATE SCHEMA IF NOT EXISTS tenant_template;

-----------------------------------------------------------------------
-- 1. availability_blocks table (R1: ADR-007:593-606 minus org_id,
--    plus TKT-106h hardening CHECKs and the display-only name column)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.availability_blocks (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id     TEXT NOT NULL,
    name            TEXT NOT NULL,
    day_of_week     SMALLINT NOT NULL,
    start_local     TIME NOT NULL,
    end_local       TIME NOT NULL,
    timezone        TEXT NOT NULL,
    buffer_minutes  INTEGER NOT NULL DEFAULT 0,
    is_active       BOOLEAN NOT NULL DEFAULT true,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT availability_blocks_day_of_week_chk CHECK (day_of_week BETWEEN 0 AND 6),
    CONSTRAINT availability_blocks_end_after_start_chk CHECK (end_local > start_local),
    CONSTRAINT availability_blocks_buffer_nonneg_chk CHECK (buffer_minutes >= 0),
    CONSTRAINT availability_blocks_name_len_chk CHECK (char_length(name) BETWEEN 1 AND 120)
);

CREATE INDEX IF NOT EXISTS availability_blocks_provider_active_idx
    ON tenant_template.availability_blocks (provider_id, is_active);

-----------------------------------------------------------------------
-- 2. availability_overrides table (R2: ADR-007:609-622 minus org_id;
--    start/end_local nullable, NULL = full-day)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.availability_overrides (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id     TEXT NOT NULL,
    start_date      DATE NOT NULL,
    end_date        DATE NOT NULL,
    start_local     TIME,
    end_local       TIME,
    timezone        TEXT NOT NULL,
    is_blocking     BOOLEAN NOT NULL DEFAULT true,
    reason          TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT availability_overrides_end_date_chk CHECK (end_date >= start_date)
);

CREATE INDEX IF NOT EXISTS availability_overrides_provider_dates_idx
    ON tenant_template.availability_overrides (provider_id, start_date, end_date);

-----------------------------------------------------------------------
-- 3. provider_settings table (R3: ADR-007:625-633 verbatim)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.provider_settings (
    provider_id             TEXT PRIMARY KEY,
    slot_duration_minutes   INTEGER NOT NULL DEFAULT 60,
    booking_pending_timeout_minutes INTEGER NOT NULL DEFAULT 15,
    confirmation_timeout_hours     INTEGER NOT NULL DEFAULT 48,
    timezone                TEXT NOT NULL,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

-----------------------------------------------------------------------
-- 4. org_booking_policies table (R4: ADR-007:636-644 verbatim;
--    value seeding stays in TKT-103)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.org_booking_policies (
    org_id                           TEXT PRIMARY KEY,
    consumer_cancel_refund_48h       BOOLEAN NOT NULL DEFAULT true,
    consumer_cancel_refund_24h       BOOLEAN NOT NULL DEFAULT true,
    consumer_cancel_no_refund_under_24h BOOLEAN NOT NULL DEFAULT true,
    no_show_grace_minutes            INTEGER NOT NULL DEFAULT 15,
    created_at                       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                       TIMESTAMPTZ NOT NULL DEFAULT now()
);
