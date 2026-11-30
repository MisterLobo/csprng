-- 000052_market_catalogue — rollback: drop the market catalogue
-- substrate (four objects). IF EXISTS is pinned (000048/000049/000050
-- precedent): the drop is complete and reversible by re-applying
-- .up.sql (the seed is idempotent — ON CONFLICT (key) DO NOTHING — so
-- re-apply reseeds exactly the twelve ruled keys with
-- price_present=false).
--
-- Down-guard ruling (TKT-316n, recorded here — never by silence): no
-- sentinel/locking guard. Value-free rows are re-seedable, and no
-- price_present=true row can exist at any prior close this pair is
-- written against (the presence-only flip is provisioner-only and no
-- provisioner path onto this carrier exists yet). If a flipped row is
-- ever found at drop time, STOP and escalate — never drop a flipped
-- row by silence. tenant_template.price_changes rows are audit-like
-- history: dropping this table discards authoring history — if any
-- tenant schema has materialised the table with rows, STOP and
-- escalate before dropping; the per-tenant copies are EnsureTenantSchema's
-- runtime shape and are not dropped by this migration.

DROP TABLE IF EXISTS tenant_template.mint_dedup_ledger;
DROP TABLE IF EXISTS tenant_template.price_changes;
DROP TABLE IF EXISTS public.mint_outbox;
DROP TABLE IF EXISTS public.market_template;
