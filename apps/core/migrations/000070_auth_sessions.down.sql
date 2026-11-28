-- 000070_auth_sessions (down) — TKT-416b: exact rollback of the up pair.
--
-- WHY: the down pair drops the session rows and their indexes in one
-- statement. Revocation state is a durable cache with a source of truth
-- outside this table: the bearer credential's own expiry and Core's
-- rotation state. Dropping the table therefore revokes no entitlement by
-- itself — a lost row removes a denylist hint, not an identity — and the
-- named UNIQUE constraint and both secondary indexes go with the table.
-- Re-running the up migration recreates all four objects. No other table
-- references this one (no FK), so nothing is stranded.

DROP TABLE IF EXISTS tenant_template.auth_sessions;
