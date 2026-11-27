-- 000068 (down) — TKT-404c: exact rollback of the capability pair.
--
-- WHY: the down pair drops the carrier table in one statement. The table
-- holds advisory unlock-capability metadata only — no credential authority,
-- no key material and no derived state — and nothing else in the schema
-- depends on it (no FK references it, in either direction). Dropping it
-- therefore strands no dependent object; a re-run of the up migration
-- recreates the same nullable column with no fabricated default, and any
-- probe result is re-derived by the owning enrollment lane.

DROP TABLE IF EXISTS tenant_template.passkey_credentials;
