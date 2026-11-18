-- 000056_public_market_transit_verdicts.down.sql
--
-- Reverse of 000056_public_market_transit_verdicts.up.sql: drops the
-- verdict ledger wholesale. The tenant_isolation_market_transit_verdicts
-- policy and the ENABLE/FORCE RLS state drop with the table. No tenant
-- data lives here, nothing else references the objects, and no seed
-- rides the pair — reversing loses only last-known-state backfill
-- verdicts, which the next sweep rewrites (one row per tenant;
-- UNIQUE (tenant_id)).

DROP TABLE IF EXISTS public.market_transit_verdicts;
