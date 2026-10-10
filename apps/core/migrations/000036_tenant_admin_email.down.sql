-- 000036_tenant_admin_email (DOWN) — TKT-125n: rollback of the wizard
-- admin-email column on public.tenants.
--
-- WHY: migration-policy §1 requires every up migration to have a matching
-- reversible down ("Every migration file has a matching `.down.sql`
-- rollback"). The single statement below drops the column the up file
-- adds. No backfill ran in the up direction, so there is no data to
-- restore — only the column definition reverses.
--
-- NOTE ON LOSSINESS: dropping this column DESTROYS every stored admin
-- email, so a re-seed after a down can no longer derive. The down file
-- exists as an operator escape hatch for a rollback issued BEFORE any
-- seed depends on it.

ALTER TABLE public.tenants
    DROP COLUMN IF EXISTS admin_email;
