-- 000011_rls_enforcement down — reverse of 000011_rls_enforcement.up.sql.
--
-- Drops the RLS policies and disables RLS on the three protected tables.
-- This reverts the schema to its pre-TKT-129 state where application-
-- level WHERE clauses provide tenant scoping.
--
-- Idempotency: every DROP POLICY / ALTER TABLE is guarded by a DO $$
-- block so re-running the down migration against an already-reverted
-- schema converges instead of failing.

-- --------------------------------------------------------------------
-- 3. public.opaque_records
-- --------------------------------------------------------------------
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

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'opaque_records'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
    ) THEN
        ALTER TABLE public.opaque_records DISABLE ROW LEVEL SECURITY;
    END IF;
END
$$;

-- --------------------------------------------------------------------
-- 2. public.invitations
-- --------------------------------------------------------------------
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

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'invitations'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
    ) THEN
        ALTER TABLE public.invitations DISABLE ROW LEVEL SECURITY;
    END IF;
END
$$;

-- --------------------------------------------------------------------
-- 1. public.memberships
-- --------------------------------------------------------------------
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

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'memberships'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
    ) THEN
        ALTER TABLE public.memberships DISABLE ROW LEVEL SECURITY;
    END IF;
END
$$;
