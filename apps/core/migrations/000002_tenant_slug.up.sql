-- 000002_tenant_slug — add the canonical slug column to public.tenants.
--
-- Context: per docs/architecture/tenancy-data.md and rbac-rls.md §3.4,
-- the slug is the canonical, server-validated identifier that becomes
-- the Postgres schema name `tenant_{slug}` and (in a later slice) the
-- derived subdomain. It is conceptually distinct from `subdomain`,
-- which is the user-chosen host label written by provision-slug.
-- Recording both as separate columns lets us evolve them independently.
--
-- Backward compatibility:
--
--   1. The column is added as NULLABLE so existing tenants with a
--      subdomain but no slug continue to satisfy the model. This is
--      required because apps/core/cmd/provision-slug/main.go is out
--      of scope for this slice; that tool only writes (subdomain, name)
--      and would otherwise fail against a NOT NULL slug column.
--   2. A follow-up ticket (recorded in TKT-026) will backfill slug
--      from subdomain for every existing row, then a follow-up
--      migration will ALTER COLUMN slug SET NOT NULL.
--   3. ADD COLUMN IF NOT EXISTS makes the migration idempotent (safe
--      to re-run against a DB where the column already exists).
--
-- CHECK constraint:
--
--   The slug-format regex matches apps/core/cmd/provision-slug/main.go's
--   slugRegex exactly:
--     ^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$
--   i.e. alphanumeric + hyphens, 1-64 chars, must start and end with
--   alphanumeric. The constraint is enforced at the database so it is
--   impossible for any caller (Go, psql, ORM, admin tool) to insert an
--   out-of-shape slug even if they bypass the Go-side validator.
--
--   The constraint is given a stable name (tenants_slug_format_chk) so
--   it can be referenced by the matching .down.sql without depending
--   on Postgres's auto-generated name.
--
-- Unique index:
--
--   slug is the application-wide tenant identifier and must be unique.
--   The unique index is created AFTER the column and the constraint
--   so that the constraint's validation does not race with the index
--   build.

ALTER TABLE public.tenants
    ADD COLUMN IF NOT EXISTS slug TEXT;

-- CHECK constraint is added with a stable name so the .down.sql can drop
-- it explicitly. NOT VALID is intentionally NOT used: we want every row
-- (including backfilled future rows) to satisfy the format, and the
-- column is initially NULL so the CHECK passes vacuously for legacy rows
-- until the follow-up backfill migration populates them.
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

-- Unique index. Slug is the canonical tenant identifier and must be
-- unique application-wide. CREATE UNIQUE INDEX IF NOT EXISTS is
-- idempotent. Backfilling the slug for existing rows is a follow-up
-- ticket; until then, multiple NULLs coexist (NULLs are distinct under
-- Postgres unique indexes), so the index does not reject existing rows.
CREATE UNIQUE INDEX IF NOT EXISTS tenants_slug_uidx
    ON public.tenants (slug);