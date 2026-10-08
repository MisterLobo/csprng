-- ext-init.sql — extension durability layer for the durable dev postgres.
--
-- Purpose: make the image's bundled extensions (Apache AGE, pgvector, pg_tde,
-- btree_gist) actually EXIST in the `csprng` database, from a committed
-- artifact, on every from-scratch cluster bring-up — not left to a manual
-- `CREATE EXTENSION` after each wipe.
--
-- Mechanism (L1, mirrors percona/role-init.sql): mounted by subPath at
-- /docker-entrypoint-initdb.d/20-extensions.sql (see percona/deployment.yaml).
-- The image entrypoint runs it via docker_process_init_files
-- (`psql -v ON_ERROR_STOP=1`, fail-loud) inside the empty-PGDATA branch,
-- atomically with initdb, after 10-app-role.sql. Fires ONLY on empty PGDATA.
--
-- L2 (live re-assert): the SAME file is piped over stdin by
-- infrastructure/scripts/setup-local.sh step 6b, because L1 never re-fires on
-- an existing PVC — the exact gap that left a 28-day-old cluster without
-- these extensions (diagnosed 2026-10-09: pg_available_extensions listed
-- age 1.8.0 and pg_tde 2.2 with installed_version NULL; only plpgsql and an
-- older vector 0.8.2 were created).
--
-- Idempotent: IF NOT EXISTS everywhere, safe to run repeatedly.
--
-- Scope notes:
-- - pg_tde is a PRELOAD extension: it needs shared_preload_libraries=pg_tde
--   + pg_tde.on=1 (already in percona/deployment.yaml args) BEFORE this file
--   runs; CREATE EXTENSION then registers it per-database.
-- - btree_gist: a contrib extension in the base image, created here so a
--   fresh cluster gets it deterministically (IF NOT EXISTS makes this a
--   no-op on the live cluster, which already has it from earlier migration
--   work).
-- - vector: the live cluster carries 0.8.2 while the image ships 0.8.6.
--   IF NOT EXISTS does NOT upgrade — ALTER EXTENSION vector UPDATE is a
--   separate, deliberately not-automated decision.
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS btree_gist;
CREATE EXTENSION IF NOT EXISTS age;
CREATE EXTENSION IF NOT EXISTS pg_tde;
