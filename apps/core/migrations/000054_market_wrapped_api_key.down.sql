-- 000054_market_wrapped_api_key — rollback: drop exactly the object
-- this pair creates (IF EXISTS, idempotent).
--
-- Down-guard ruling (never by silence): dropping this table destroys
-- committed ciphertext wrap cells. If ANY tenant schema's
-- market_wrapped_api_key carries rows at drop time, STOP and escalate —
-- never drop by silence and never narrow the guard by contorting the
-- check. This pair drops the tenant_template reference shape only;
-- per-tenant copies are dropped by per-tenant drop only, never here.

DROP TABLE IF EXISTS tenant_template.market_wrapped_api_key;
