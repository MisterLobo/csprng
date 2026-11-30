-- 000049_payment_method_id — rollback: drop the additive
-- payment_method_id column. No other DDL rides this pair, so the
-- drop is complete and reversible by re-applying .up.sql. No data
-- migration exists in either direction (no default, no CHECK, no
-- backfill, no seed).

ALTER TABLE public.tenants
    DROP COLUMN IF EXISTS payment_method_id;
