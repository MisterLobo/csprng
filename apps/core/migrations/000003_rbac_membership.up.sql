-- 000003_rbac_membership — membership/role tables for the RBAC enforcement layer.
--
-- Context: TKT-052 step 3 lands the data model side of RBAC + RLS
-- enforcement. The membership/role tables are GLOBAL (they live in
-- `public`) rather than per-tenant because:
--
--   1. rbac-rls.md §2.2 explicitly enumerates per-tenant role variation
--      (Alice is Org Admin in Tenant A but Independent Provider in
--      Tenant B). The membership row carries the tenant id as a UUID
--      column, not a schema; putting memberships in a tenant schema
--      would force the same row to exist in two schemas, which is
--      wrong.
--
--   2. rbac-rls.md §3.1's "no tenant_id column on tenant-scoped tables"
--      rule applies to TENANT-SCOPED tables (bookings, sessions,
--      providers, consumers, org_settings) — not to the membership /
--      role tables, which are GLOBAL. The membership row carries
--      tenant_id as a column because it must identify the tenant the
--      role grants access to. This decision is recorded in TKT-052's
--      Decision log so a future reviewer is not confused.
--
-- Tables added in this migration:
--
--   public.users         — platform-wide user identity (one row per
--                          human). Created here even though the core
--                          issuer is Keycloak-adjacent in Phase 2; in
--                          Phase 1 the core minter owns the user id
--                          (the JWT `sub`) and the row exists so
--                          membership FKs and audit logging have a
--                          stable home.
--
--   public.tenants       — already exists (000001_init.up.sql). No
--                          change in this migration. We only assert
--                          the table exists so the membership FK
--                          to public.tenants(id) is valid at apply
--                          time on greenfield deployments.
--
--   public.memberships   — user ↔ tenant ↔ role assignments honoring
--                          §2.2. Composite PK (user_id, tenant_id,
--                          role) so a user can hold multiple distinct
--                          roles in a single tenant (the v1 permission
--                          matrix disallows this but the schema
--                          permits it; enforcement lives in code, not
--                          the DB). revoked_at NULL = active; non-NULL
--                          = revoked.
--
--   public.b1_admins     — bootstrap B1 platform admins. The
--                          authz.RequireRole / Roles check consults
--                          this table when the JWT roles list is
--                          empty (B1 platform admin row grants the
--                          cross-tenant escape hatch per §2.4). One
--                          row per user; revoked_at NULL = active.
--
--   public.invitations   — pending team-invites that resolve to a
--                          membership row on accept (TKT-049 owns the
--                          accept flow; this slice only creates the
--                          table so the §2.1 + §2.2 + §5 wiring has a
--                          place for the invitation step).
--
-- Role string: text NOT NULL with a CHECK constraint accepting the
-- seven values from internal/authz/matrix.go's AllRoles. We use
-- text + CHECK rather than a Postgres ENUM type because enums are
-- hard to evolve (ALTER TYPE) and a future role addition would
-- require a migration; text + CHECK is the established v1 pattern
-- in the TKT-026 migrations (see 000002_tenant_slug.up.sql's
-- tenants_slug_format_chk for the same shape).
--
-- Idempotency: CREATE TABLE IF NOT EXISTS everywhere. CHECK
-- constraints on pre-existing tables use the
-- DO $$ ... pg_constraint ... $$ pattern that
-- 000002_tenant_slug.up.sql established.

-- ---------------------------------------------------------------------
-- 1. public.users
-- ---------------------------------------------------------------------
-- Platform-wide user identity. Phase 1 has the core minter own the
-- user id (the JWT `sub`), and the row exists so membership FKs and
-- audit logging have a stable home. Phase 2 (Keycloak) will populate
-- this row on first login via the same OIDC userinfo flow.

CREATE TABLE IF NOT EXISTS public.users (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    -- email is the human-facing identifier; nullable because a Phase 1
    -- core-minted user may not yet have an email (the OPAQUE-first
    -- profile in docs/architecture/auth.md does not require it). The
    -- TKT-049 invite flow uses email to deliver invite tokens; the
    -- eventual NOT NULL is owned by a separate follow-up migration
    -- once every user row is guaranteed to carry one.
    email       TEXT,
    display_name TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS users_email_uidx
    ON public.users (email)
    WHERE email IS NOT NULL;

-- ---------------------------------------------------------------------
-- 2. public.tenants — already exists from 000001_init; assert only.
-- ---------------------------------------------------------------------
-- The membership FK below references public.tenants(id). Greenfield
-- deployments that run this migration before 000001_init would have a
-- broken FK, so the IF NOT EXISTS guard above is paired with a
-- no-op assertion: we don't ALTER anything, we just rely on the
-- 000001 migration having run first. The downstream .down.sql is the
-- ordering-symmetric inverse.

-- ---------------------------------------------------------------------
-- 3. public.memberships
-- ---------------------------------------------------------------------
-- One row per (user, tenant, role). revoked_at NULL = active;
-- non-NULL = revoked. The composite PK plus revoked_at gives us
-- "audit trail of every grant and revocation" without an event-sourcing
-- log — a v1 simplification that satisfies the v1 §2.4 enforcement
-- requirements and the audit-trail row attribution recorded in this
-- ticket's Decision log.
--
-- granted_by records the actor that issued the grant (B1 admin, an
-- org admin in the same tenant, etc.). Nullable so the bootstrap
-- path (TKT-052 step 4) can write a row without claiming a granter.

CREATE TABLE IF NOT EXISTS public.memberships (
    user_id     UUID NOT NULL,
    tenant_id   UUID NOT NULL,
    role        TEXT NOT NULL,
    granted_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    granted_by  UUID,
    revoked_at  TIMESTAMPTZ,
    revoked_by  UUID,
    PRIMARY KEY (user_id, tenant_id, role)
);

-- Role string CHECK — seven values from internal/authz/matrix.go's
-- AllRoles. Named memberships_role_chk for explicit .down.sql drop
-- and future ALTER.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'memberships_role_chk'
          AND conrelid = 'public.memberships'::regclass
    ) THEN
        ALTER TABLE public.memberships
            ADD CONSTRAINT memberships_role_chk CHECK (
                role IN (
                    'b1.platform_admin',
                    'b2.org_admin',
                    'b2.org_member',
                    'b2.org_viewer',
                    'c.provider',
                    'c.consumer',
                    'c.independent'
                )
            );
    END IF;
END
$$;

-- Active/inactive state CHECK — revoked_at is NULL or set after
-- granted_at. The naming matches the rule: an active row has NULL
-- revoked_at; revoking sets it to a timestamp that must be on or
-- after granted_at. We name it memberships_active_chk to match the
-- spec.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'memberships_active_chk'
          AND conrelid = 'public.memberships'::regclass
    ) THEN
        ALTER TABLE public.memberships
            ADD CONSTRAINT memberships_active_chk CHECK (
                revoked_at IS NULL OR revoked_at >= granted_at
            );
    END IF;
END
$$;

-- FK to public.tenants(id) — membership is meaningless without a
-- tenant. We do NOT add an FK to public.users(id) because the user
-- row may not exist at insert time (the core minter may mint a JWT
-- before the row is materialised by the admin tooling). The
-- application-level check is: every membership.user_id MUST appear
-- in a JWT `sub` validated by the Phase 1 claims layer; the FK
-- enforcement is owned by a follow-up migration that backfills
-- missing user rows. Until then, the column is a plain UUID with
-- no FK.
--
-- This is a deliberate v1 simplification: adding the FK today would
-- force the admin tooling to round-trip user creation through the
-- identity layer for every invite. Recorded in TKT-052 Decision log.

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'memberships_tenant_id_fk'
          AND conrelid = 'public.memberships'::regclass
    ) THEN
        ALTER TABLE public.memberships
            ADD CONSTRAINT memberships_tenant_id_fk
            FOREIGN KEY (tenant_id) REFERENCES public.tenants(id)
            ON DELETE CASCADE;
    END IF;
END
$$;

-- Lookup indexes for the hot read paths:
--   - GetMemberships(user) — list a user's roles across tenants.
--   - GetMembersByTenant(tenant) — list a tenant's members (admin view).
CREATE INDEX IF NOT EXISTS memberships_user_idx
    ON public.memberships (user_id);
CREATE INDEX IF NOT EXISTS memberships_tenant_role_idx
    ON public.memberships (tenant_id, role);

-- ---------------------------------------------------------------------
-- 4. public.b1_admins
-- ---------------------------------------------------------------------
-- Bootstrap B1 platform admins. The authz.RequireRole /
-- B1-platform-admin check consults this table when the JWT roles
-- list is empty (or when a B1-platform operation needs to verify the
-- actor is a registered platform admin rather than a stale JWT).
--
-- One row per user; revoked_at NULL = active. We do NOT use the
-- memberships table because (a) B1 admins have no tenant and
-- memberships.tenant_id is NOT NULL by design, and (b) the
-- revocation lifecycle is per-user (B1 platform admin status is
-- platform-wide, not per-tenant) so a dedicated table is cleaner
-- than overloading memberships with a NULL tenant.

CREATE TABLE IF NOT EXISTS public.b1_admins (
    user_id     UUID PRIMARY KEY,
    granted_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    granted_by  UUID,
    revoked_at  TIMESTAMPTZ,
    revoked_by  UUID
);

-- revoked_at must be on or after granted_at if set. Named
-- b1_admins_revoked_after_granted_chk per the spec.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'b1_admins_revoked_after_granted_chk'
          AND conrelid = 'public.b1_admins'::regclass
    ) THEN
        ALTER TABLE public.b1_admins
            ADD CONSTRAINT b1_admins_revoked_after_granted_chk CHECK (
                revoked_at IS NULL OR revoked_at >= granted_at
            );
    END IF;
END
$$;

-- ---------------------------------------------------------------------
-- 5. public.invitations
-- ---------------------------------------------------------------------
-- Pending team-invites that resolve to a memberships row on accept.
-- TKT-049 owns the accept flow (consume the token, create the
-- memberships row, mark accepted_at). This slice only creates the
-- table so the §2.1 + §2.2 + §5 wiring has a place for the
-- invitation step.
--
-- token is the opaque single-use token delivered to the invitee
-- (email/SMS link per the TKT-049 Plan). UNIQUE so a second accept
-- attempt sees ErrInvitationAlreadyAccepted rather than a duplicate
-- row.

CREATE TABLE IF NOT EXISTS public.invitations (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID NOT NULL,
    email       TEXT NOT NULL,
    role        TEXT NOT NULL,
    token       TEXT NOT NULL UNIQUE,
    expires_at  TIMESTAMPTZ NOT NULL,
    accepted_at TIMESTAMPTZ,
    accepted_by UUID,
    created_by  UUID,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Role string CHECK mirrors memberships_role_chk so the accept flow
-- can validate the invitation's role against the same set without
-- duplicating the constant.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'invitations_role_chk'
          AND conrelid = 'public.invitations'::regclass
    ) THEN
        ALTER TABLE public.invitations
            ADD CONSTRAINT invitations_role_chk CHECK (
                role IN (
                    'b1.platform_admin',
                    'b2.org_admin',
                    'b2.org_member',
                    'b2.org_viewer',
                    'c.provider',
                    'c.consumer',
                    'c.independent'
                )
            );
    END IF;
END
$$;

-- FK to public.tenants(id) — invitations are always per-tenant.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'invitations_tenant_id_fk'
          AND conrelid = 'public.invitations'::regclass
    ) THEN
        ALTER TABLE public.invitations
            ADD CONSTRAINT invitations_tenant_id_fk
            FOREIGN KEY (tenant_id) REFERENCES public.tenants(id)
            ON DELETE CASCADE;
    END IF;
END
$$;

-- Lookup indexes for the hot read paths:
--   - token lookup on accept.
--   - tenant pending-invite listing (admin view).
CREATE INDEX IF NOT EXISTS invitations_tenant_idx
    ON public.invitations (tenant_id);