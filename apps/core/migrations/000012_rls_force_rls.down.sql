-- 000012_rls_force_rls down — reverse of 000012_rls_force_rls.up.sql.
--
-- Reverses FORCE ROW LEVEL SECURITY, leaving RLS policies in place
-- but allowing table owners to bypass them (pre-TKT-129 behavior).
--
-- Idempotency: every ALTER TABLE is guarded by a DO $$ block so
-- re-running against an already-reverted schema converges instead
-- of failing.

-- 3. public.opaque_records
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'opaque_records'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
          AND c.relforcerowsecurity = true
    ) THEN
        ALTER TABLE public.opaque_records NO FORCE ROW LEVEL SECURITY;
    END IF;
END
$$;

-- 2. public.invitations
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'invitations'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
          AND c.relforcerowsecurity = true
    ) THEN
        ALTER TABLE public.invitations NO FORCE ROW LEVEL SECURITY;
    END IF;
END
$$;

-- 1. public.memberships
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'memberships'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
          AND c.relforcerowsecurity = true
    ) THEN
        ALTER TABLE public.memberships NO FORCE ROW LEVEL SECURITY;
    END IF;
END
$$;
