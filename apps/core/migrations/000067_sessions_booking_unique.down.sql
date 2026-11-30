-- 000067_sessions_booking_unique (down) — TKT-207z: exact rollback of the
-- up constraint.
--
-- WHY: dropping the named UNIQUE returns sessions to its pre-000067 shape.
-- The workflow's CreateSession upsert still uses the explicit
-- `SELECT id FROM sessions WHERE booking_id = ?` fallback, so a rolled-back
-- carrier does not strand a replay that can no longer conflict; it only
-- removes the storage-level guarantee, which re-running the up restores.
-- No other object references the constraint by name (the runtime
-- SessionIndexes descriptor re-creates its own same-named unique index on
-- materialized tenant schemas), so this drop has no dependent cascade.

ALTER TABLE tenant_template.sessions
    DROP CONSTRAINT IF EXISTS sessions_booking_id_key;
