-- 000003_rbac_membership down — reverse of 000003_rbac_membership.up.sql.
--
-- Drops in inverse order so foreign keys that depend on later tables
-- are torn down first. The reverse order is:
--
--   invitations     (depends on tenants)
--   b1_admins       (independent)
--   memberships     (depends on tenants)
--   users           (independent — but referenced by memberships.granted_by
--                   which is nullable with no FK, so order is forgiving)
--   tenants         (NOT touched — owned by 000001_init.down.sql)
--
-- Idempotency: every object is dropped with IF EXISTS so re-running
-- the down migration against an already-clean schema is a no-op.
--
-- The order below is also the dependency order: tenants is NOT dropped
-- because 000001 owns it; this down only tears down what this up
-- migration created.

-- ---------------------------------------------------------------------
-- 5. public.invitations
-- ---------------------------------------------------------------------
DROP INDEX IF EXISTS public.invitations_tenant_idx;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'invitations_tenant_id_fk'
          AND conrelid = 'public.invitations'::regclass
    ) THEN
        ALTER TABLE public.invitations DROP CONSTRAINT invitations_tenant_id_fk;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'invitations_role_chk'
          AND conrelid = 'public.invitations'::regclass
    ) THEN
        ALTER TABLE public.invitations DROP CONSTRAINT invitations_role_chk;
    END IF;
END
$$;

DROP TABLE IF EXISTS public.invitations;

-- ---------------------------------------------------------------------
-- 4. public.b1_admins
-- ---------------------------------------------------------------------
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'b1_admins_revoked_after_granted_chk'
          AND conrelid = 'public.b1_admins'::regclass
    ) THEN
        ALTER TABLE public.b1_admins DROP CONSTRAINT b1_admins_revoked_after_granted_chk;
    END IF;
END
$$;

DROP TABLE IF EXISTS public.b1_admins;

-- ---------------------------------------------------------------------
-- 3. public.memberships
-- ---------------------------------------------------------------------
DROP INDEX IF EXISTS public.memberships_tenant_role_idx;
DROP INDEX IF EXISTS public.memberships_user_idx;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'memberships_tenant_id_fk'
          AND conrelid = 'public.memberships'::regclass
    ) THEN
        ALTER TABLE public.memberships DROP CONSTRAINT memberships_tenant_id_fk;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'memberships_active_chk'
          AND conrelid = 'public.memberships'::regclass
    ) THEN
        ALTER TABLE public.memberships DROP CONSTRAINT memberships_active_chk;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'memberships_role_chk'
          AND conrelid = 'public.memberships'::regclass
    ) THEN
        ALTER TABLE public.memberships DROP CONSTRAINT memberships_role_chk;
    END IF;
END
$$;

DROP TABLE IF EXISTS public.memberships;

-- ---------------------------------------------------------------------
-- 1. public.users
-- ---------------------------------------------------------------------
DROP INDEX IF EXISTS public.users_email_uidx;

DROP TABLE IF EXISTS public.users;

-- 2. public.tenants — owned by 000001_init; NOT dropped here.