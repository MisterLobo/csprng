-- 000002_tenant_slug down — reverse of 000002_tenant_slug.up.sql.
--
-- Drops the unique index, then the CHECK constraint, then the column.
-- Order matters: the index and the constraint both reference the
-- column, so the column must be the last thing dropped. Postgres will
-- refuse to drop a column that is referenced by an index or a
-- constraint, so we tear them down in the same order they were
-- created.
--
-- Idempotency: every object is dropped with IF EXISTS, so re-running
-- the down migration against an already-clean schema is a no-op.

DROP INDEX IF EXISTS public.tenants_slug_uidx;

ALTER TABLE public.tenants
    DROP CONSTRAINT IF EXISTS tenants_slug_format_chk;

ALTER TABLE public.tenants
    DROP COLUMN IF EXISTS slug;