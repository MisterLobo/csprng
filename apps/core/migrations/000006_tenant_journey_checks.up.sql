-- 000006_tenant_journey_checks — Slice A (TKT-049) journey hardening.
--
-- Context: the Step 1 contract freeze (2026-09-12) tightens the slug
-- rule to 1–63 chars starting with a lowercase letter
-- (^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$ — DNS label limit, RFC 1035)
-- and freezes the tenants state machine
-- (wizard_in_progress → provisioning → active, provisioning_failed,
-- abandoned, suspended, deleted). This migration lands the three
-- pieces the freeze requires at the database:
--
--   (a) tighten tenants_slug_format_chk (added by 000002, kept by
--       000004) from the legacy 1–64/leading-digit shape to the
--       frozen shape. The constraint keeps its stable name so the
--       .down.sql and any tooling referencing it are unaffected.
--   (b) add tenants_status_journey_chk covering the seven frozen
--       statuses. 000001 set DEFAULT 'active' with no CHECK; every
--       status the machine can produce is now enumerated.
--   (c) add the wizard profile columns (industry, timezone, currency,
--       website) that the frozen Create/Patch/TenantDetail shapes
--       carry. Nullable TEXT — the wizard fills them progressively;
--       no backfill needed.
--
-- Legacy-data note: rows written under the old 1–64/leading-digit
-- rule (or a 64-char slug from the pre-tighten validator) FAIL this
-- migration loudly via the new CHECK rather than silently
-- corrupting. That is intentional: a slug that cannot be a DNS label
-- cannot name a Temporal namespace or tenant_{slug} schema, so it
-- must be renamed by hand, not grandfathered. Greenfield deploys are
-- unaffected.
--
-- Plan vocabulary: intentionally NO plan CHECK here. The stored plan
-- keys (000001 default 'starter' vs step-3 Free|Pro|Enterprise
-- labels) are still product-OPEN (see TKT-049 open questions); the
-- service persists the selection verbatim until the vocabulary
-- freezes in its own migration.
--
-- Idempotency: ADD COLUMN IF NOT EXISTS + pg_constraint-guarded
-- ADD CONSTRAINT (the 000002-established pattern), so re-runs are
-- no-ops.

-- (c) Wizard profile columns -------------------------------------------------
ALTER TABLE public.tenants
    ADD COLUMN IF NOT EXISTS industry TEXT;

ALTER TABLE public.tenants
    ADD COLUMN IF NOT EXISTS timezone TEXT;

ALTER TABLE public.tenants
    ADD COLUMN IF NOT EXISTS currency TEXT;

ALTER TABLE public.tenants
    ADD COLUMN IF NOT EXISTS website TEXT;

-- (a) Tighten the slug-format CHECK ------------------------------------------
-- Drop first (a CHECK cannot be altered in place), then re-add under
-- the same stable name with the frozen pattern.
ALTER TABLE public.tenants
    DROP CONSTRAINT IF EXISTS tenants_slug_format_chk;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'tenants_slug_format_chk'
          AND conrelid = 'public.tenants'::regclass
    ) THEN
        ALTER TABLE public.tenants
            ADD CONSTRAINT tenants_slug_format_chk CHECK (
                slug ~ '^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$'
            );
    END IF;
END
$$;

-- (b) Frozen status enum CHECK ------------------------------------------------
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'tenants_status_journey_chk'
          AND conrelid = 'public.tenants'::regclass
    ) THEN
        ALTER TABLE public.tenants
            ADD CONSTRAINT tenants_status_journey_chk CHECK (
                status IN (
                    'wizard_in_progress',
                    'provisioning',
                    'active',
                    'provisioning_failed',
                    'suspended',
                    'deleted',
                    'abandoned'
                )
            );
    END IF;
END
$$;
