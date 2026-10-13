-- ext-init.sql — extension installs for the ephemeral RLS venue (TKT-251 AGE, TKT-266 vector).
--
-- Purpose: make the image's bundled Apache AGE and pgvector extensions actually
-- EXIST in the `csprngtest` database, from a committed artifact, on every fresh
-- pod bring-up — not left to a manual `CREATE EXTENSION` after each reset.
--
-- Mechanism (mirrors percona/ext-init.sql): mounted by subPath at
-- /docker-entrypoint-initdb.d/20-extensions.sql (see pgtest.yaml), so the
-- image entrypoint runs it via docker_process_init_files
-- (`psql -v ON_ERROR_STOP=1`, fail-loud) inside the empty-PGDATA branch,
-- atomically with initdb, after 10-venue-role.sql (alphabetical). Fires ONLY
-- on empty PGDATA. Restart = full reset (emptyDir) = reinstall, so the
-- install is durable across resets by construction. No L2 live re-assert
-- (unlike percona setup-local.sh step 6b): the venue is emptyDir by design,
-- so there is no surviving-PVC gap to cover — recycle IS the re-assert.
--
-- Database targeting: POSTGRES_DB is `postgres`, but the venue database is
-- `csprngtest` (created by 10-venue-role.sql above), so switch before
-- creating. `\c` is a psql meta-command, same class as the `\gexec` idiom
-- role-init.sql already relies on.
--
-- Idempotent: IF NOT EXISTS + re-grant, safe to run repeatedly.
--
-- Scope notes:
-- - AGE is UNTRUSTED: CREATE EXTENSION requires superuser. This file runs in
--   the bootstrap-superuser context — the sole superuser moment this venue
--   uses. The test role stays NOSUPERUSER NOBYPASSRLS (load-bearing for RLS
--   evidence); nothing here alters the role's flags.
-- - GRANT USAGE ON SCHEMA ag_catalog lets csprngtest_app resolve AGE objects.
--   Function EXECUTEs ship PUBLIC by default in the AGE scripts
--   (`verify`-tagged until the post-install privilege probe confirms);
--   explicit per-function grants are added only if the harness proves need.
-- - Vector needs no schema-USAGE-grant analog: unlike AGE (own ag_catalog
--   schema), pgvector installs its objects into `public`, where USAGE is
--   granted to PUBLIC by default — the test role resolves them with no extra
--   grant. pgvector is trusted, but the install still rides this file's
--   bootstrap-superuser moment (the test role is NOSUPERUSER and could not
--   CREATE it itself); CREATE runs before any grant by construction.
-- - Version pin: the image ships AGE 1.8.0 (Dockerfile ARG
--   AGE_VERSION=release/PG18/1.8.0); AC3 asserts extversion = 1.8.0
--   post-install. IF NOT EXISTS does not upgrade — a version change is a
--   deliberate follow-up, not automation. Vector is likewise unpinned here
--   (`verify`: 0.8.6 cited from the infra finding; exact default_version
--   confirmed post-recycle in the follow-up).

\c csprngtest

CREATE EXTENSION IF NOT EXISTS age;

CREATE EXTENSION IF NOT EXISTS vector;

GRANT USAGE ON SCHEMA ag_catalog TO csprngtest_app;
