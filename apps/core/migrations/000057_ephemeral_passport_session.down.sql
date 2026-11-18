-- 000057_ephemeral_passport_session — rollback: drop the passport and
-- walk-position substrate (three objects). IF EXISTS is pinned (000048/
-- 000049/000050/000052 precedent): the drop is complete and reversible by
-- re-applying .up.sql.
--
-- Down-guard ruling (TKT-316o, recorded here — never by silence): no
-- sentinel/locking guard. The tables hold in-flight first-admin walk state
-- only; dropping them makes every live passport unreachable, which fails
-- closed everywhere (resume refuses; refresh 503s; the accept ceremony
-- fails to mint and audits PassportMintFailed). Rows are NOT recoverable
-- from this file — if any tenant schema has materialized the tables with
-- rows for an in-flight walk, STOP and escalate before dropping; the
-- per-tenant copies are EnsureTenantSchema's runtime shape and are not
-- dropped by this migration.

DROP TABLE IF EXISTS tenant_template.walk_positions;
DROP TABLE IF EXISTS tenant_template.first_admin_passport_invites;
DROP TABLE IF EXISTS tenant_template.first_admin_passports;
