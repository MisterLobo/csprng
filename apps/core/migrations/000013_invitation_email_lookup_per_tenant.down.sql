-- 000013_invitation_email_lookup_per_tenant down — reverse scope fix.
--
-- Intentionally does NOT restore invitations_email_lookup_key: that
-- UNIQUE(email_lookup) constraint is out-of-band (defined in no
-- migration/code) and reintroduces the 23505 bug this migration fixes
-- (global uniqueness blocks same-email-different-tenant). Down restores
-- only the last versioned state (000009's partial global index).

DROP INDEX IF EXISTS public.invitations_email_lookup_tenant_uidx;

CREATE UNIQUE INDEX IF NOT EXISTS invitations_email_lookup_uidx
    ON public.invitations (email_lookup)
    WHERE email_lookup IS NOT NULL;
