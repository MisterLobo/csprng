-- 000014_pii_column_cleanup.down.sql — TKT-128 Step 5 rollback.
-- Restores SCHEMA SHAPE ONLY. Data unrecoverable (see up header):
--  - plaintext email comes back all NULL (no source to repopulate);
--  - encrypted_email ciphertext unrecoverable (needs L3 key ceremony);
--  - deleted orphan opaque rows not restored by migration.
-- Does NOT resurrect stray users_email_key / users_email_lookup_key
-- (would reintroduce the global-unique bug class fixed in 000013).

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='users'
      AND column_name='email_lookup' AND is_nullable='NO') THEN
    ALTER TABLE public.users ALTER COLUMN email_lookup DROP NOT NULL;
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='users'
      AND column_name='encrypted_email' AND is_nullable='NO') THEN
    ALTER TABLE public.users ALTER COLUMN encrypted_email DROP NOT NULL;
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='invitations'
      AND column_name='email_lookup' AND is_nullable='NO') THEN
    ALTER TABLE public.invitations ALTER COLUMN email_lookup DROP NOT NULL;
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='invitations'
      AND column_name='encrypted_email' AND is_nullable='NO') THEN
    ALTER TABLE public.invitations ALTER COLUMN encrypted_email DROP NOT NULL;
  END IF;
END $$;

-- Restore versioned partial-unique index (000009).
CREATE UNIQUE INDEX IF NOT EXISTS users_email_lookup_uidx
  ON public.users (email_lookup) WHERE email_lookup IS NOT NULL;

-- ---------------------------------------------------------------------------
-- Restore the plaintext email column FIRST — TKT-232.
-- ---------------------------------------------------------------------------
--
-- It must precede the partial-unique index restored below, because that
-- index names public.users(email) and this migration's own up DROPS the
-- column (up:42 `ALTER TABLE public.users DROP COLUMN IF EXISTS email`).
-- Nothing later in the chain re-adds it — 000003 creates it, only 000014
-- removes it — so at rollback time the column does NOT exist and an index
-- naming it fails:
--
--     ERROR: column "email" does not exist (SQLSTATE 42703)
--
-- Bun's Rollback aborts on the first failing statement
-- (bun/migrate/migrator.go:301-337), so one mis-ordered statement makes
-- `migrate down` unusable — measured, not theoretical: with this file at
-- its old order, `migrate down` stops dead at 000014 with exactly that
-- error on a fully-applied chain.
--
-- IF NOT EXISTS is kept so this is a no-op on a database that somehow
-- still carries the column, matching how every other statement in this
-- file guards.
--
-- REJECTED: making the index conditional on the column existing (a
-- silently skipped restore hides the very divergence it papers over);
-- dropping IF NOT EXISTS (this file's statements are all conditional, so
-- an unconditional add would fail on such a database).
ALTER TABLE public.users ADD COLUMN IF NOT EXISTS email TEXT;

-- Restore versioned partial-unique index (000003) — never the stray.
-- MUST stay BELOW the ADD COLUMN above: it indexes public.users(email),
-- which this migration's up dropped. Reordering these two statements
-- reinstates SQLSTATE 42703 on every `migrate down`.
CREATE UNIQUE INDEX IF NOT EXISTS users_email_uidx
  ON public.users (email) WHERE email IS NOT NULL;
