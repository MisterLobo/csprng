-- 000046_provider_redemption_tokens (down) — TKT-331e: exact rollback
-- of the up pair.
--
-- WHY: the down pair drops the redemption-token table in one statement.
-- Rows are single-use hash-only credentials (never plaintext), and the
-- mint/redeem logic (TKT-331f) is the only consumer, so nothing else in
-- the schema depends on this table; unconsumed tokens die with it, and
-- an in-flight redemption fails closed on the missing row rather than
-- succeeding against a half-dropped table.

DROP TABLE IF EXISTS tenant_template.provider_redemption_tokens;
