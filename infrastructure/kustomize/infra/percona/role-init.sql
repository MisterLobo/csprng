-- role-init.sql -- TKT-196 durability layer L1: declare the dev app role.
--
-- Purpose: make the non-superuser app role reproducible from a committed
-- artifact, so a from-scratch IaC re-apply (which re-runs initdb and silently
-- re-creates `csprng` as a superuser) re-creates the declared role instead of
-- silently reverting to a superuser-only cluster (Background section 11).
--
-- Mechanism: mounted by subPath at /docker-entrypoint-initdb.d/10-app-role.sql
-- (see percona/deployment.yaml), so the image entrypoint runs it via
-- `docker_process_init_files` (`psql -v ON_ERROR_STOP=1`, fail-loud) inside
-- the empty-PGDATA branch, atomically with initdb before anything connects.
--
-- Scope is DELIBERATELY cluster-scoped role declaration ONLY:
-- - No per-database REASSIGN OWNED: at init time `temporal` /
--   `temporal_visibility` do not exist yet, so an ownership move here cannot
--   cover them. Ownership moves belong to the Plan 6 swap window, not here.
-- - No GRANTs / ALTER DEFAULT PRIVILEGES: per-database, post-swap (Plan 6.3).
-- - The bootstrap role `csprng` (OID 10) is NEVER demoted or dropped here: it
--   is retained superuser for ops by Decision log 2026-09-27, so the
--   zero-superuser recovery landmine (Background section 4) never opens.
--
-- Idempotent: safe to run on every init AND re-asserted live by
-- infrastructure/scripts/setup-local.sh step 6b (L2, same file over stdin).
--
-- Role name `csprng_app` mirrors the existing `csprngtest_app` convention and
-- is distinct from `csprng_rls_test` (the RLS suite's test role).
-- Password `csprng-dev` is DEV-ONLY parity with POSTGRES_PASSWORD
-- (percona/deployment.yaml) and the committed dev manifests that already carry
-- it (pgAdmin .pgpass, temporal job-schema-setup). Never for production.

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = 'csprng_app') THEN
    CREATE ROLE csprng_app WITH LOGIN CREATEDB NOSUPERUSER NOBYPASSRLS PASSWORD 'csprng-dev';
  ELSE
    ALTER ROLE csprng_app WITH LOGIN CREATEDB NOSUPERUSER NOBYPASSRLS PASSWORD 'csprng-dev';
  END IF;
END
$$;

COMMENT ON ROLE csprng_app IS 'TKT-196 dev app role: NOSUPERUSER NOBYPASSRLS CREATEDB. Declared in infrastructure/kustomize/infra/percona/role-init.sql; re-asserted live by setup-local.sh step 6b.';
