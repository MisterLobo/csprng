-- 000018_b1_audit_events — TKT-126 Phase 4: B1 cross-tenant audit store.
--
-- Platform admins query this table to audit across tenants without
-- breaking into tenant schemas. Rows are consumed from JetStream
-- (stream AUDIT, subject audit.>).
--
-- Idempotency: ON CONFLICT (id) DO NOTHING handles redelivery.

CREATE TABLE IF NOT EXISTS public.b1_audit_events (
    id              UUID PRIMARY KEY,
    tenant_id       TEXT NOT NULL,
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    action          TEXT NOT NULL DEFAULT '',
    actor_type      TEXT NOT NULL DEFAULT '',
    actor_id        TEXT,
    resource_type   TEXT NOT NULL DEFAULT '',
    resource_id     TEXT NOT NULL DEFAULT '',
    outcome         TEXT NOT NULL DEFAULT '',
    signature       TEXT NOT NULL DEFAULT '',
    signer_kid      TEXT NOT NULL DEFAULT '',
    raw_data        JSONB NOT NULL DEFAULT '{}',
    consumed_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    jetstream_seq   BIGINT
);

-- Common admin query patterns
CREATE INDEX IF NOT EXISTS idx_b1_audit_tenant_time
    ON public.b1_audit_events (tenant_id, occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_b1_audit_action
    ON public.b1_audit_events (action, occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_b1_audit_resource
    ON public.b1_audit_events (resource_type, resource_id);
