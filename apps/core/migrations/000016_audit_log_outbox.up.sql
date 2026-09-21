-- 000016_audit_log_outbox — TKT-126 Phase 1: transactional outbox for audit
-- trail → NATS JetStream relay.
--
-- Context: audit-trails.md §4.1 (Option C storage). The audit write path
-- uses a transactional outbox to avoid the dual-write problem:
--   1. INSERT INTO audit_log and INSERT INTO outbox in the same transaction
--   2. A relay process reads the outbox and publishes to NATS JetStream
--   3. On successful publish, the outbox row is marked as processed
--
-- This follows ADR-009 (transactional outbox pattern). The relay publishes
-- to subject `audit.{tenant_id}.>` with Nats-Msg-Id = outbox.id for
-- JetStream deduplication.
--
-- Idempotency: CREATE TABLE IF NOT EXISTS + IF NOT EXISTS on indexes
-- (established 000002/000003/000009 pattern).

-----------------------------------------------------------------------
-- 1. audit_log_outbox table
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS public.audit_log_outbox (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    audit_log_id    UUID NOT NULL,
    tenant_id       TEXT NOT NULL,
    event_type      TEXT NOT NULL DEFAULT 'audit.record_created',
    payload         JSONB NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed       BOOLEAN NOT NULL DEFAULT false,
    processed_at    TIMESTAMPTZ,
    attempts        INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT,

    -- Ensure one outbox record per audit log entry.
    CONSTRAINT audit_log_outbox_audit_log_id_key UNIQUE (audit_log_id)
);

-----------------------------------------------------------------------
-- 2. Indexes for relay query patterns
-----------------------------------------------------------------------

-- Relay query: SELECT * FROM audit_log_outbox WHERE processed = false
-- ORDER BY created_at LIMIT 100
CREATE INDEX IF NOT EXISTS audit_log_outbox_pending_idx
    ON public.audit_log_outbox (created_at)
    WHERE processed = false;

-- Lookup by tenant for cross-tenant admin queries.
CREATE INDEX IF NOT EXISTS audit_log_outbox_tenant_idx
    ON public.audit_log_outbox (tenant_id, created_at DESC);
