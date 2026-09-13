-- 000006_tenant_journey_checks down — reverse of 000006_tenant_journey_checks.up.sql.
--
-- Drops the status CHECK and the wizard profile columns, then
-- restores the legacy 1–64/leading-digit slug-format CHECK under
-- the same stable name (tenants_slug_format_chk).
--
-- Order matters: CHECK constraints referencing a column must go
-- before the column drop. The slug column itself (NOT NULL since
-- 000004) is left intact — this down migration only reverses what
-- the up migration added.
--
-- Idempotency: every object is dropped with IF EXISTS and the
-- legacy CHECK is re-added under the pg_constraint guard, so
-- re-running the down migration is a no-op.

ALTER TABLE public.tenants
    DROP CONSTRAINT IF EXISTS tenants_status_journey_chk;

ALTER TABLE public.tenants
    DROP COLUMN IF EXISTS industry;

ALTER TABLE public.tenants
    DROP COLUMN IF EXISTS timezone;

ALTER TABLE public.tenants
    DROP COLUMN IF EXISTS currency;

ALTER TABLE public.tenants
    DROP COLUMN IF EXISTS website;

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
                slug IS NULL OR slug ~ '^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$'
            );
    END IF;
END
$$;
