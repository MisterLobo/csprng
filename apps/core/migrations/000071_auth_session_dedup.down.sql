-- 000071_auth_session_dedup — rollback (TKT-416b).
--
-- WHY this loss needs disclosure: dropping this table removes the durable
-- denylist/seen bits. It is a cache-style artifact, not an identity source
-- of truth (ADR-017b D4), so the recovery is a re-emission of the ruled
-- session.* events. The down migration is therefore destructive by design
-- and must not be run on a live venue without that re-emission planned.

DROP TABLE IF EXISTS tenant_template.auth_session_dedup;
