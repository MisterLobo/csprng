-- 000004_tenant_slug_notnull down — reverse of 000004_tenant_slug_notnull.up.sql.
--
-- Relaxes `public.tenants.slug` back to nullable. The backfilled slug
-- values are intentionally NOT nulled out: the backfill is a one-way
-- data migration, and wiping it on rollback would destroy the canonical
-- identifiers that rows created after the up migration depend on.
-- Rolling back only re-opens the nullable window the up migration
-- closed (the pre-000004 provision flow could write rows without a
-- slug); re-applying the up migration re-backfills any such rows and
-- re-enforces NOT NULL.
--
-- Idempotency: `ALTER COLUMN ... DROP NOT NULL` is safe to re-run
-- against an already-nullable column.

ALTER TABLE public.tenants
    ALTER COLUMN slug DROP NOT NULL;
