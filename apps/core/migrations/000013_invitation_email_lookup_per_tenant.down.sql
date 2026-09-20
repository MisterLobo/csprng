-- 000013_invitation_email_lookup_per_tenant down — reverse scope fix.

DROP INDEX IF EXISTS public.invitations_email_lookup_tenant_uidx;

CREATE UNIQUE INDEX IF NOT EXISTS invitations_email_lookup_uidx
    ON public.invitations (email_lookup)
    WHERE email_lookup IS NOT NULL;
