-- 000011_rls_enforcement — Row-Level Security (RLS) on global tables.
--
-- Context: TKT-129 enforces tenant isolation at the database layer on
-- the three global tables that carry a tenant_id column:
--
--   public.memberships    UUID NOT NULL FK → tenants
--   public.invitations    UUID NOT NULL FK → tenants
--   public.opaque_records UUID NULL (NULL for B1 platform records)
--
-- Each table gets an RLS policy driven by two session variables:
--
--   app.current_tenant  UUID  — the tenant the request is scoped to
--   app.is_b1_admin     bool  — whether the request actor is a B1 admin
--
-- Both are SET LOCAL at the start of every transaction that touches
-- these tables by the Core middleware (see internal/db/rls.go).
--
-- B1 admins bypass tenant scoping via app.is_b1_admin = 'true' — the
-- tenant_isolation_opaque_records policy grants cross-tenant visibility when the flag is set.
-- memberships and invitations use strict tenant isolation (no B1 bypass)
-- because B1 admin access to membership data is handled at the
-- application layer (the admin's requests still carry a tenant_id when
-- they operate on a specific tenant).
--
-- Idempotency: every ALTER TABLE / CREATE POLICY is guarded by a DO $$
-- block so re-running this migration against an already-applied schema
-- converges instead of failing.
--
-- --------------------------------------------------------------------
-- 1. public.memberships — strict tenant isolation
-- --------------------------------------------------------------------

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'memberships'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
    ) THEN
        ALTER TABLE public.memberships ENABLE ROW LEVEL SECURITY;
    END IF;
END
$$;

-- Drop the policy if it exists so a re-run converges (CREATE POLICY has
-- no IF NOT EXISTS form in PostgreSQL 15+).
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_policy
        WHERE polname = 'tenant_isolation_memberships'
          AND polrelid = 'public.memberships'::regclass
    ) THEN
        DROP POLICY tenant_isolation_memberships ON public.memberships;
    END IF;
END
$$;

CREATE POLICY tenant_isolation_memberships ON public.memberships
    USING (tenant_id = current_setting('app.current_tenant')::UUID);

-- --------------------------------------------------------------------
-- 2. public.invitations — strict tenant isolation
-- --------------------------------------------------------------------

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'invitations'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
    ) THEN
        ALTER TABLE public.invitations ENABLE ROW LEVEL SECURITY;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_policy
        WHERE polname = 'tenant_isolation_invitations'
          AND polrelid = 'public.invitations'::regclass
    ) THEN
        DROP POLICY tenant_isolation_invitations ON public.invitations;
    END IF;
END
$$;

CREATE POLICY tenant_isolation_invitations ON public.invitations
    USING (tenant_id = current_setting('app.current_tenant')::UUID);

-- --------------------------------------------------------------------
-- 3. public.opaque_records — tenant isolation + B1 admin exemption
-- --------------------------------------------------------------------

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'opaque_records'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
    ) THEN
        ALTER TABLE public.opaque_records ENABLE ROW LEVEL SECURITY;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_policy
        WHERE polname = 'tenant_isolation_opaque_records'
          AND polrelid = 'public.opaque_records'::regclass
    ) THEN
        DROP POLICY tenant_isolation_opaque_records ON public.opaque_records;
    END IF;
END
$$;

-- B1 admins see all records (cross-tenant). NULL-tenant records (B1
-- platform enrollment) are visible to everyone. Tenant-scoped records
-- are filtered by app.current_tenant.
CREATE POLICY tenant_isolation_opaque_records ON public.opaque_records
    USING (
        current_setting('app.is_b1_admin', true) = 'true'
        OR tenant_id IS NULL
        OR tenant_id = current_setting('app.current_tenant')::UUID
    );
