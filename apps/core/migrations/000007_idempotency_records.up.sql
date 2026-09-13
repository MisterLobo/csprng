-- Migration 000007 (idempotency records) UP SQL
-- Idempotency records table for durable POST replay (TKT-084)
CREATE TABLE IF NOT EXISTS public.idempotency_records (
  op VARCHAR(255) NOT NULL,
  key VARCHAR(255) NOT NULL,
  status INTEGER NOT NULL,
  body BYTEA NOT NULL,
  created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
  PRIMARY KEY (op, key)
);
CREATE INDEX IF NOT EXISTS idx_idempotency_op_key ON public.idempotency_records(op, key);
-- 000007 complete
