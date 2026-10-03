-- 000028_bookings_session_nullable — rollback (TKT-188 blocker fix).
--
-- WHY: every migration has a matching down (migration-policy §1 "Every
-- migration file has a matching .down.sql rollback").
--
-- LOSSY IN ONE DIRECTION, BY DESIGN: re-adding NOT NULL succeeds ONLY if
-- every bookings row already carries a session_id. Any PENDING / HELD /
-- EXPIRED / RELEASED / CANCELLED row — i.e. exactly the rows the ADR-007
-- §2.1 state machine requires to exist — has a NULL session_id, so
-- Postgres refuses the statement and the transaction aborts. That is the
-- intended behaviour: this rollback refuses to invent a session id for a
-- booking that has no live session, and it destroys nothing. An operator
-- rolling this back must first resolve or delete the NULL rows, which is a
-- data decision, not a migration decision.
--
-- The unique index is dropped first so the constraint is not enforced while
-- the NOT NULL restoration is being attempted.

DROP INDEX IF EXISTS tenant_template.bookings_session_id_uidx;

ALTER TABLE tenant_template.bookings
    ALTER COLUMN session_id SET NOT NULL;