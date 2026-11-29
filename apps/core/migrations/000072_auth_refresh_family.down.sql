-- 000072_auth_refresh_family (down) — TKT-416e: exact rollback of the up
-- pair.
--
-- WHY: dropping the rotation-state ledger removes only the durable
-- jti → family/sid bindings; it revokes no entitlement by itself. A family
-- revoke falls back to the in-memory tracker until the up pair is reapplied,
-- and no other table references this one (no SQL FK), so nothing is
-- stranded. Both indexes and the primary key go with the table; re-running
-- the up migration recreates all three objects with the same names.

DROP TABLE IF EXISTS tenant_template.auth_refresh_family;
