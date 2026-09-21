-- 000017_audit_template — TKT-126 Phase 1: add audit_log and
-- audit_log_outbox tables to public.tenant_template for dev psql
-- inspection.
--
-- Context: tenant_template (in public) is a reference schema that mirrors
-- the per-tenant shape. New tenant schemas (tenant_{tid}) are created via
-- EnsureTenantSchema (models.TenantModels), which issues CREATE TABLE IF
-- NOT EXISTS against the tenant schema directly. This migration updates
-- the template so developers can inspect the shape via psql and so
-- AutoMigrate against the default schema has a complete picture.
--
-- This mirrors the DDL produced by Bun for the AuditLog and AuditLogOutbox
-- models (apps/core/internal/models/audit_bun.go). Column sets follow
-- docs/architecture/audit-trails.md and the TKT-126 schema.
--
-- Idempotency: CREATE TABLE IF NOT EXISTS + IF NOT EXISTS on indexes
-- (established 000002/000003/000009 pattern).

-----------------------------------------------------------------------
-- 1. audit_log table
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS public.tenant_template.audit_log (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    version         TEXT NOT NULL DEFAULT '1',
    action          TEXT NOT NULL,
    actor_type      TEXT NOT NULL,
    actor_id        TEXT,
    actor_ip_hash   TEXT,
    session_id      UUID,
    resource_type   TEXT NOT NULL,
    resource_id     TEXT NOT NULL,
    outcome         TEXT NOT NULL,
    failure_reason  TEXT,
    envelope_hash   TEXT,
    rubric_version  TEXT,
    stage           TEXT,
    metadata        JSONB NOT NULL DEFAULT '{}'::jsonb,
    signature       TEXT NOT NULL,
    signer_kid      TEXT NOT NULL
);

-----------------------------------------------------------------------
-- 2. audit_log_outbox table (transactional outbox)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS public.tenant_template.audit_log_outbox (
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
-- 3. Indexes for common query patterns
-----------------------------------------------------------------------

-- Audit log indexes
CREATE INDEX IF NOT EXISTS audit_log_occurred_at_idx
    ON public.tenant_template.audit_log (occurred_at DESC);
CREATE INDEX IF NOT EXISTS audit_log_actor_occurred_at_idx
    ON public.tenant_template.audit_log (actor_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS audit_log_resource_idx
    ON public.tenant_template.audit_log (resource_type, resource_id);
CREATE INDEX IF NOT EXISTS audit_log_action_occurred_at_idx
    ON public.tenant_template.audit_log (action, occurred_at DESC);

-- Outbox indexes
CREATE INDEX IF NOT EXISTS audit_log_outbox_pending_idx
    ON public.tenant_template.audit_log_outbox (created_at)
    WHERE processed = false;
CREATE INDEX IF NOT EXISTS audit_log_outbox_tenant_idx
    ON public.tenant_template.audit_log_outbox (tenant_id, created_at DESC);
