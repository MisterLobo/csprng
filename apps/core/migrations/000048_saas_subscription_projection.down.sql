-- 000048_saas_subscription_projection — rollback: drop the two additive
-- SaaS projection columns. No other DDL rides this pair, so the drop is
-- complete and reversible by re-applying .up.sql. No data migration
-- exists in either direction (no default, no CHECK, no backfill).

ALTER TABLE public.tenants
    DROP COLUMN IF EXISTS subscription_status,
    DROP COLUMN IF EXISTS subscription_id;
