-- 000065_booking_confirmed_outbox (down) — TKT-207aa: exact rollback of
-- the up pair.
--
-- WHY: the down pair drops the confirmation-outbox table in one statement.
-- The table is a delivery queue, not a system of record: processed rows
-- are converged trigger deliveries, and unprocessed rows are re-derivable
-- from the authoritative bookings row. Nothing else in the schema depends
-- on it (no FK references it), so dropping it strands no dependent object;
-- the named UNIQUE constraint and its backing index are dropped with the
-- table, and a re-run of the up migration recreates both. An in-flight
-- confirmation whose outbox row dies with the table simply re-emits on
-- the next confirm/upsert instead of firing from a stale row.

DROP TABLE IF EXISTS tenant_template.booking_confirmed_outbox;
