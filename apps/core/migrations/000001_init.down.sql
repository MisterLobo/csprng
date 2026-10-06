-- 000001_init down — reverse of 000001_init.up.sql.
--
-- Drops in inverse order so foreign keys / views that depend on later
-- objects are torn down first. The template schema is dropped last
-- because it references none of the other objects.

DROP INDEX IF EXISTS public.org_settings_org_idx;
DROP TABLE IF EXISTS tenant_template.org_settings;

DROP TABLE IF EXISTS tenant_template.consumers;

DROP INDEX IF EXISTS public.providers_org_idx;
DROP TABLE IF EXISTS tenant_template.providers;

DROP INDEX IF EXISTS public.sessions_consumer_idx;
DROP INDEX IF EXISTS public.sessions_provider_idx;
DROP INDEX IF EXISTS public.sessions_booking_idx;
DROP TABLE IF EXISTS tenant_template.sessions;

DROP INDEX IF EXISTS public.bookings_org_status_idx;
DROP INDEX IF EXISTS public.bookings_consumer_idx;
DROP INDEX IF EXISTS public.bookings_provider_slot_idx;
DROP TABLE IF EXISTS tenant_template.bookings;

DROP SCHEMA IF EXISTS tenant_template;

-- ---------------------------------------------------------------------------
-- The ledger table in `public` — schema_migrations — is DELIBERATELY NOT
-- DROPPED here (TKT-232).
-- ---------------------------------------------------------------------------
--
-- WHY. That table is the migrator's own bookkeeping, not an artifact of
-- 000001's domain. Its lifecycle belongs to the RUNNER: `Init` creates
-- it (cmd/migrate/migrate.go:184) and `fresh` resets it (migrate.go:451).
-- A migration must never destroy the table the runner is using to record
-- the migration's own outcome.
--
-- WHAT BROKE. Bun rolls back a whole migration GROUP in one call
-- (bun/migrate/migrator.go:301 Rollback -> LastGroup()). This chain
-- collapses to a single group_id, so `migrate down` reverses all 30
-- files at once and this file is reversed LAST. Because the runner sets
-- WithMarkAppliedOnSuccess(true) (migrate.go:182), Rollback DELETEs each
-- ledger row only AFTER that migration's Down succeeds
-- (migrator.go:332-336 -> MarkUnapplied, migrator.go:519). So the two
-- statements deleted here --
--
--     DROP INDEX IF EXISTS schema_migrations_name_idx;
--     DROP TABLE  IF EXISTS schema_migrations;
--
-- -- ran, and the runner's very next statement, a
-- `DELETE FROM schema_migrations WHERE id = ...`, hit a table that no
-- longer existed:
--
--     migrate down: ERROR: relation "schema_migrations" does not exist
--     (SQLSTATE 42P01)
--
-- `migrate down` exited 1. The index drop was dead weight for the same
-- reason: dropping a table drops its indexes.
--
-- WHY LEAVING IT IS SAFE AND CORRECT. By the time this file is reached
-- the runner has already deleted every other ledger row, so the table is
-- empty and reads as "nothing applied" — exactly what `migrate up` and
-- `migrate status` expect. It is also re-creatable by design: the paired
-- up-file creates it with `CREATE TABLE IF NOT EXISTS` (and `IF NOT
-- EXISTS` on its index), and `migrate fresh` drops and rebuilds it via
-- m.Reset anyway. An empty ledger at the floor is the intended end
-- state, not residue.
--
-- A migration that drops the ledger can never be made safe by ordering:
-- the rollback is a single call and this file is last in it.

DROP INDEX IF EXISTS public.tenants_schema_name_idx;
DROP INDEX IF EXISTS public.tenants_subdomain_idx;
DROP TABLE IF EXISTS public.tenants;
