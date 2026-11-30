-- 000058_webhook_endpoints.down.sql
--
-- Reverse of 000058_webhook_endpoints.up.sql: drops the two carriers
-- wholesale. The tenant_isolation_webhook_endpoints /
-- tenant_isolation_webhook_events policies and the ENABLE/FORCE RLS
-- state drop with their tables. Nothing outside this pair references
-- the objects at this cut, and no seed rides the pair — reversing
-- loses only endpoint custody rows (never created at this lane) and
-- the dedup ledger (empty at this lane). If either table carries rows
-- at rollback time, STOP and escalate — the owning lanes (TKT-316ad,
-- TKT-316ae, TKT-316ac) re-mint their own substrates.

DROP TABLE IF EXISTS public.webhook_events;
DROP TABLE IF EXISTS public.webhook_endpoints;
