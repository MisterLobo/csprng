-- ext-init.sql — extension installs for the ephemeral RLS venue (TKT-251 AGE, TKT-266 vector, TKT-267 template1, TKT-365b btree_gist).
--
-- Purpose: make the image's bundled Apache AGE, pgvector and btree_gist extensions actually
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
-- - btree_gist (TKT-365b): a contrib extension in the base image, trusted
--   since PG 13, installs into `public` — no schema-USAGE grant analog
--   needed, same posture as vector. Required by the `bookings_slot_no_overlap`
--   exclusion constraint (UUID key + gist): without it the models suite's
--   TestEnsureTenantMissingTablesConvergesScratchSchema fails with SQLSTATE
--   42704 ("data type uuid has no default operator class for access method
--   gist"). Mirrored into template1 below for the same reason as age/vector —
--   per-package suite databases are created WITH TEMPLATE template1.
--   Confirmed present in the base image (percona/ext-init.sql creates it on
--   the durable cluster from the same image family). Install rides this
--   file's bootstrap-superuser moment; the test role's NOSUPERUSER
--   NOBYPASSRLS posture is untouched.
-- - Version pin: the image ships AGE 1.8.0 (Dockerfile ARG
--   AGE_VERSION=release/PG18/1.8.0); AC3 asserts extversion = 1.8.0
--   post-install. IF NOT EXISTS does not upgrade — a version change is a
--   deliberate follow-up, not automation. Vector is likewise unpinned here
--   (`verify`: 0.8.6 cited from the infra finding; exact default_version
--   confirmed post-recycle in the follow-up).

\c csprngtest

CREATE EXTENSION IF NOT EXISTS age;

CREATE EXTENSION IF NOT EXISTS vector;

CREATE EXTENSION IF NOT EXISTS btree_gist;

GRANT USAGE ON SCHEMA ag_catalog TO csprngtest_app;

-- TKT-267: template1 seeding. Per-package suite databases are created with
-- CREATE DATABASE ... TEMPLATE template1 (see apps/core/internal/testvenue),
-- so template1 must carry the same extension set as csprngtest — and, unlike
-- csprngtest, the ag_catalog USAGE grant too: schema ACLs are per-database
-- (pg_namespace.nspacl) and are copied from the template, so a grant that
-- runs only on csprngtest never reaches a per-package database. TKT-251
-- established the grant is required (without it the NOSUPERUSER test role
-- cannot resolve AGE objects — PUBLIC holds no USAGE on ag_catalog after the
-- AGE install), so the minimal correct set mirrors the csprngtest block
-- above. The grant is idempotent (IF NOT EXISTS on the extensions, re-grant
-- on the schema), safe to run repeatedly.
\c template1

CREATE EXTENSION IF NOT EXISTS age;

CREATE EXTENSION IF NOT EXISTS vector;

CREATE EXTENSION IF NOT EXISTS btree_gist;

GRANT USAGE ON SCHEMA ag_catalog TO csprngtest_app;

-- TKT-267 provision pick: the narrow CREATEDB grant. This is a ROLE ATTRIBUTE
-- (pg_authid.rolcreatedb), cluster-wide and database-independent — it applies
-- to csprngtest_app on every database, so the \c context is irrelevant; it
-- rides this same initdb moment for atomicity with the extension installs.
-- CREATEDB is not SUPERUSER and does not touch rolsuper or rolbypassrls — the
-- NOSUPERUSER NOBYPASSRLS posture the RLS evidence depends on is untouched
-- (AC5 re-asserts f,f). Role attributes are ALTER ROLE, not GRANT (GRANT takes
-- a privilege + grantee; a grantee literally named "createdb" does not exist).
-- Rejected alternative: init-pre-created per-package databases owned by the
-- test role via ALTER DATABASE ... OWNER — database-granular drop-at-start
-- requires CREATE DATABASE, which requires CREATEDB or superuser, and
-- superuser is untouchable.
ALTER ROLE csprngtest_app CREATEDB;
