-- 000044_tenant_industry_controlled (down) — TKT-103g: exact rollback of
-- the up pair except the backfill, which is non-reversible (up WHY).
--
-- WHY: the down pair drops the CHECK and the two companion columns and
-- the policy_overrides table. The free-text industry values cannot be
-- restored (they survive only in industry_source, which this rollback
-- drops last — snapshot it first if you need them).

DROP TABLE IF EXISTS tenant_template.policy_overrides;
ALTER TABLE public.tenants DROP CONSTRAINT IF EXISTS tenants_industry_check;
ALTER TABLE public.tenants ALTER COLUMN industry DROP NOT NULL;
ALTER TABLE public.tenants DROP COLUMN IF EXISTS requirement_list;
ALTER TABLE public.tenants DROP COLUMN IF EXISTS industry_source;
