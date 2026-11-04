-- 000039_envelope_booking_id (DOWN) — rollback of the TKT-051q envelope
-- booking id column on the tenant bookings row.
--
-- WHY: migration-policy §1 requires every up migration to have a
-- matching reversible down ("Every migration file has a matching
-- `.down.sql` rollback"). The statement below is the exact reverse
-- changeset of the paired up file. It is qualified
-- `tenant_template.bookings` consistently with the up file: bookings
-- is a tenant-template table, and an unqualified name resolves via
-- search_path instead of the template.
--
-- Dropping the column discards the envelope booking identity written
-- since the up migration; the down migration is an operator escape
-- hatch for a rollback issued before that identity is relied on.

ALTER TABLE tenant_template.bookings DROP COLUMN envelope_booking_id;
