-- 000013_invitation_email_lookup_per_tenant — Fix invitation index scope.
--
-- Context: TKT-128 (live backfill incident 23505): the global-unique
-- invitations_email_lookup_uidx (from 000009) fails when two tenants
-- invite the same email address (same HMAC tag → same lookup value).
-- Replace with per-tenant partial-unique index so each tenant can
-- invite independently.
--
-- Fix (database-modeling): (tenant_id, email_lookup), NULL excluded.

-- Drop the old global unique artifacts (collision site 23505):
-- (a) the versioned partial-unique index from 000009, and
-- (b) the out-of-band UNIQUE(email_lookup) constraint
-- invitations_email_lookup_key (present in live dev DB, defined in
-- no migration/code). Both enforce global uniqueness on email_lookup
-- and both must go, else 23505 persists on same-email-different-tenant.
DROP INDEX IF EXISTS public.invitations_email_lookup_uidx;
ALTER TABLE public.invitations DROP CONSTRAINT IF EXISTS invitations_email_lookup_key;

-- Create the per-tenant partial-unique index.
CREATE UNIQUE INDEX IF NOT EXISTS invitations_email_lookup_tenant_uidx
    ON public.invitations (tenant_id, email_lookup)
    WHERE email_lookup IS NOT NULL;
