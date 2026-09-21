-- 000009_pii_blind_indexes down — reverse of 000009.
--
-- Drops in dependency order: indexes first, then columns. IF EXISTS
-- guards so re-running against an already-clean schema is a no-op.
-- Rolling back destroys blind index + encrypted data; re-applying the
-- up migration recreates the columns (empty — backfill would need to
-- re-run from plaintext source which no longer exists once columns are
-- dropped in phase 5, so this is only safe during phase 1-2 transition).

DROP INDEX IF EXISTS public.users_email_lookup_uidx;
ALTER TABLE public.users DROP COLUMN IF EXISTS email_lookup;
ALTER TABLE public.users DROP COLUMN IF EXISTS encrypted_email;

DROP INDEX IF EXISTS public.invitations_email_lookup_uidx;
ALTER TABLE public.invitations DROP COLUMN IF EXISTS email_lookup;
ALTER TABLE public.invitations DROP COLUMN IF EXISTS encrypted_email;

DROP INDEX IF EXISTS public.bootstrap_sessions_sub_lookup_idx;
ALTER TABLE public.bootstrap_sessions DROP COLUMN IF EXISTS sub_lookup;
ALTER TABLE public.bootstrap_sessions DROP COLUMN IF EXISTS encrypted_sub;
