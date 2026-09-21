-- 000012_rls_force_rls — FORCE ROW LEVEL SECURITY on global tables.
--
-- Context: TKT-129 RLS enforcement. Migration 000011 enabled RLS with
-- ENABLE ROW LEVEL SECURITY, but this form does NOT apply RLS policies
-- to the table owner (PostgreSQL default behavior). Since the csprng
-- application role owns these tables, RLS policies were silently
-- bypassed in production.
--
-- FORCE ROW LEVEL SECURITY ensures policies apply to ALL roles,
-- including the table owner. This is the correct setting for tenant
-- isolation — a misconfigured connection or a compromised application
-- role must never bypass tenant scoping.
--
-- Idempotency: guarded by DO $$ blocks so re-runs converge.

-- 1. public.memberships
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'memberships'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
          AND c.relforcerowsecurity = true
    ) THEN
        ALTER TABLE public.memberships FORCE ROW LEVEL SECURITY;
    END IF;
END
$$;

-- 2. public.invitations
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'invitations'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
          AND c.relforcerowsecurity = true
    ) THEN
        ALTER TABLE public.invitations FORCE ROW LEVEL SECURITY;
    END IF;
END
$$;

-- 3. public.opaque_records
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'opaque_records'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
          AND c.relforcerowsecurity = true
    ) THEN
        ALTER TABLE public.opaque_records FORCE ROW LEVEL SECURITY;
    END IF;
END
$$;
