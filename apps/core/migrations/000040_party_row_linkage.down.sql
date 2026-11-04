-- 000040_party_row_linkage (DOWN) — rollback of the TKT-208b party
-- linkage columns and the Q3 display_name DROP on
-- tenant_template.users.
--
-- WHY: migration-policy §1 requires every up migration to have a
-- matching reversible down ("Every migration file has a matching
-- `.down.sql` rollback"). The statements below are the exact reverse
-- changeset of the paired up file: display_name is restored on users
-- (TEXT NOT NULL with a 'pending' default — the placeholder value its
-- only writer stored, so pre-208b rows read identically after a
-- rollback), then the linkage columns are dropped in reverse-add
-- order. Transcribed from the same single-sourced Go as the paired
-- up.sql (TKT-149's adjudicated chain; see the up file's GENERATION
-- header). Nothing here is hand-written in a different shape.
--
-- NOTE ON LOSSINESS (two halves, both inherent to DROP COLUMN):
-- dropping user_id destroys the linkage written by TKT-208c's
-- enrollment writer, so the down migration is not safe once party
-- rows are linked; and the restored users.display_name cannot recover
-- the real profile names (they were "pending" before the up migration
-- too — the column carried a placeholder, which is exactly why Q3
-- dropped it). The down file is an operator escape hatch for a
-- rollback issued before the shared commit's writer is relied on,
-- not a data-preserving inverse.
--
-- No RLS policy is involved in either direction (ADR-004:26 — the
-- schema is the boundary for these schema-per-tenant tables).

---------------------------------------------------------------------
-- 1. users — restore the Q3-dropped placeholder column (reverse of
--    the up file's §2)
---------------------------------------------------------------------

ALTER TABLE tenant_template.users ADD COLUMN "display_name" text NOT NULL DEFAULT 'pending';

---------------------------------------------------------------------
-- 2. consumers / providers — drop the linkage columns (reverse of
--    the up file's §1, reverse-add order)
---------------------------------------------------------------------

ALTER TABLE tenant_template.providers DROP COLUMN "user_id";
ALTER TABLE tenant_template.consumers DROP COLUMN "user_id";
