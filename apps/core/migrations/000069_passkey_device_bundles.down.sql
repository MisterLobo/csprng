-- 000069 (down) — TKT-404c: exact rollback of the per-device bundle pair.
--
-- WHY: the down pair drops the registry table in one statement. Each row is
-- a device-specific re-wrap of the same rootKEK; the authoritative blob
-- that every row derives from is untouched, so dropping the registry
-- stranding no key material elsewhere. No other schema object references
-- this table (no FK in either direction), and the named UNIQUE constraint
-- and its backing index are dropped with the table. A re-run of the up
-- migration recreates the same shape; the owning enrollment lane rewrites
-- device rows from the authoritative rootKEK.

DROP TABLE IF EXISTS tenant_template.passkey_device_bundles;
