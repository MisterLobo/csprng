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

-- Restore versioned partial-unique index (000003) — never the stray.
CREATE UNIQUE INDEX IF NOT EXISTS users_email_uidx
  ON public.users (email) WHERE email IS NOT NULL;

-- Plaintext email column restored (nullable; empty by rollback).
ALTER TABLE public.users ADD COLUMN IF NOT EXISTS email TEXT;
