--- Migration 000007 DOWN SQL
-- Drop idempotency table (durable POST replay, TKT-084 follow-up)
DROP TABLE IF EXISTS public.idempotency_records;
-- Migration 000007 rollback complete
