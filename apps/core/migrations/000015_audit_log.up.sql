-- 000015_audit_log — TKT-126 Phase 1: append-only, signed audit trail table.
--
-- Context: audit-trails.md §3 record schema. Each record is a signed JSON
-- document. Storage uses per-tenant tables (tenant_{tid}.audit_log); this
-- migration creates the canonical shape in public. Tenant-provision time
-- creates identical tables in tenant schemas.
--
-- Idempotency: CREATE TABLE IF NOT EXISTS + DO $$ ... pg_constraint ... $$
-- pattern (established 000002/000003/000009).
--
-- What never appears in this table (audit-trails.md §1):
--   - key bytes, wrapped DEKs, blind-index values
--   - plaintext PII, session content, token contents, raw query text
--
-- Append-only at DB level: no UPDATE/DELETE policies; the only write path
-- is INSERT via AuditLogger.Log() (Phase 2).

-----------------------------------------------------------------------
-- 1. audit_log table
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS public.audit_log (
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
    signer_kid      TEXT NOT NULL
);

-----------------------------------------------------------------------
-- 2. Indexes for common query patterns
-----------------------------------------------------------------------

CREATE INDEX IF NOT EXISTS audit_log_occurred_at_idx
    ON public.audit_log (occurred_at DESC);

CREATE INDEX IF NOT EXISTS audit_log_actor_occurred_at_idx
    ON public.audit_log (actor_id, occurred_at DESC);

CREATE INDEX IF NOT EXISTS audit_log_resource_idx
    ON public.audit_log (resource_type, resource_id);

CREATE INDEX IF NOT EXISTS audit_log_action_occurred_at_idx
    ON public.audit_log (action, occurred_at DESC);

-----------------------------------------------------------------------
-- 3. Constraint audit: reject any attempt to bypass append-only.
-----------------------------------------------------------------------
-- NOTE: PostgreSQL does not natively enforce append-only at the table
-- level without triggers. We rely on application-layer enforcement
-- (AuditLogger.Log() is the only writer) + RLS policies (TKT-129) for
-- tenant isolation. A future phase may add a BEFORE UPDATE/DELETE
-- trigger that RAISES EXCEPTION.
