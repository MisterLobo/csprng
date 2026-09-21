-- 000019_platform_audit_log — TKT-049b: cross-tenant lifecycle audit tables.
--
-- The tenant journey (CreateTenant → Complete → Retry) emits audit events
-- BEFORE the tenant_{slug} schema exists (Complete triggers provisioning
-- mid-call). A tenant-scoped AuditLogger targeting tenant_{slug}.audit_log
-- would fail with "schema does not exist" — a chicken-and-egg problem.
--
-- This table lives in public and carries a nullable tenant_id so it serves
-- BOTH tenant-lifecycle events (tenant_id set) and platform-wide events
-- (tenant_id NULL). Domain events (record access, booking, enrollment)
-- remain in tenant.audit_log once the tenant is provisioned.
--
-- The outbox table uses the same transactional outbox pattern (ADR-009)
-- as the tenant audit_log_outbox. The JetStream relay polls BOTH the
-- platform outbox AND tenant outboxes, publishing platform events to
-- subject audit.platform.> (distinct from audit.<slug>.>).

-----------------------------------------------------------------------
-- 1. platform_audit_log table
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS public.platform_audit_log (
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
    metadata        JSONB NOT NULL DEFAULT '{}',
    signature       TEXT NOT NULL,
    signer_kid      TEXT NOT NULL,
    tenant_id       TEXT  -- NULL for platform-wide events
);

-----------------------------------------------------------------------
-- 2. platform_audit_log_outbox table (transactional outbox for relay)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS public.platform_audit_log_outbox (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    audit_log_id    UUID NOT NULL,
    tenant_id       TEXT,
    event_type      TEXT NOT NULL DEFAULT 'audit.record_created',
    payload         JSONB NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed       BOOLEAN NOT NULL DEFAULT false,
    processed_at    TIMESTAMPTZ,
    attempts        INT NOT NULL DEFAULT 0,
    last_error      TEXT
);

-----------------------------------------------------------------------
-- 3. Indexes for common admin query patterns
-----------------------------------------------------------------------

CREATE INDEX IF NOT EXISTS idx_platform_audit_tenant_time
    ON public.platform_audit_log (tenant_id, occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_platform_audit_action
    ON public.platform_audit_log (action, occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_platform_audit_occurred_at
    ON public.platform_audit_log (occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_platform_audit_resource
    ON public.platform_audit_log (resource_type, resource_id);

-----------------------------------------------------------------------
-- 4. Outbox indexes for relay polling
-----------------------------------------------------------------------

CREATE INDEX IF NOT EXISTS idx_platform_audit_outbox_pending
    ON public.platform_audit_log_outbox (created_at ASC)
    WHERE processed = false;

CREATE UNIQUE INDEX IF NOT EXISTS idx_platform_audit_outbox_audit_log_id
    ON public.platform_audit_log_outbox (audit_log_id);
