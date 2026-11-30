-- 000055_market_wrapped_api_key_drop_nonce.down.sql
--
-- Reverse of 000055: re-adds the nonce bytea column (nullable) in the
-- 000054 shape so the rollback chain stays reversible in the dev/
-- bootstrap chain. Down-guard: never drop committed cells; the reverse
-- re-adds the column with no CHECK and no NOT NULL — restoring data is
-- impossible and is not attempted; the 000054-shape up migration would
-- be required for byte-identity of new Nonce-Populated writes, which
-- no code path performs at this HEAD or any future one.

ALTER TABLE tenant_template.market_wrapped_api_key
    ADD COLUMN IF NOT EXISTS nonce BYTEA;

REVOKE INSERT ON tenant_template.market_wrapped_api_key FROM PUBLIC;
REVOKE UPDATE, DELETE ON tenant_template.market_wrapped_api_key FROM PUBLIC;
