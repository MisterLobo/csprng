-- role-init.sql — ephemeral RLS venue: declare the qualified test role + db.
--
-- Purpose: make an RLS "venue" — a database where Row-Level Security is
-- actually EVALUATED — reproducible from a committed artifact, so a throwaway
-- postgres pod qualifies on its own instead of relying on an operator having
-- hand-run the remediation block the RLS suite prints when it refuses
-- (apps/core/internal/db/rls_integration_test.go:378).
--
-- Why the role must be declared HERE rather than assumed: PostgreSQL never
-- evaluates an RLS policy for `rolsuper` or `rolbypassrls` roles. The image's
-- POSTGRES_USER bootstrap role IS a superuser, so a cluster left at bootstrap
-- defaults cannot produce isolation evidence — a green run there is
-- vacuous, not proof. Same reasoning the durable cluster records at
-- percona/role-init.sql.
--
-- Mechanism: mounted by subPath at /docker-entrypoint-initdb.d/10-venue-role.sql
-- so the image entrypoint runs it via docker_process_init_files
-- (`psql -v ON_ERROR_STOP=1`, fail-loud) inside the empty-PGDATA branch —
-- atomically with initdb, before anything can connect. That is also what makes
-- "restart via the Tilt UI" a full reset: emptyDir PGDATA + initdb re-runs this
-- file, so the role and database are re-declared from scratch every time.
--
-- Scope is deliberately venue-scoped ONLY:
-- - NOSUPERUSER NOBYPASSRLS are load-bearing, not hygiene: without them the
--   suite's tenant-A-sees-zero-rows-of-tenant-B assertion cannot fail.
-- - The bootstrap superuser is retained for ops, exactly as the durable
--   cluster retains `csprng` (percona/role-init.sql Decision 2026-09-27).
-- - No GRANTs / ALTER DEFAULT PRIVILEGES here: the suite connects as the owner,
--   and the committed chain's own migrations (000011 ENABLE + 000012 FORCE ROW
--   LEVEL SECURITY) establish the table-level posture.

-- The test role. Mirrors the existing `csprngtest_app` convention so the RLS
-- suite's documented URL works unchanged. Password is DEV-ONLY parity with the
-- committed dev manifests. Never for production.
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = 'csprngtest_app') THEN
    CREATE ROLE csprngtest_app WITH LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD 'csprng-dev';
  ELSE
    -- Re-assert rather than trust: a role that was ever promoted to superuser
    -- would silently make the whole suite vacuous, so pin it back every init.
    ALTER ROLE csprngtest_app WITH LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD 'csprng-dev';
  END IF;
END
$$;

COMMENT ON ROLE csprngtest_app IS
  'Ephemeral RLS venue role (infrastructure/kustomize/infra/pgtest/role-init.sql): LOGIN NOSUPERUSER NOBYPASSRLS. NOSUPERUSER/NOBYPASSRLS are load-bearing — PostgreSQL never evaluates an RLS policy for rolsuper/rolbypassrls roles.';

-- The database, owned by the test role so the migration chain applied by the
-- suite is owned by a qualified role (the guard measures the table owner).
-- CREATE DATABASE cannot run inside a DO block, so idempotency uses the
-- \gexec idiom instead — which is also why this stays safe to re-assert live.
SELECT 'CREATE DATABASE csprngtest OWNER csprngtest_app'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'csprngtest')\gexec
