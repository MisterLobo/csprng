-- 000014_pii_column_cleanup — TKT-128 Step 5 (dev-only).
-- Context: PII-at-rest Phase 2 cleanup, after live backfill convergence.
-- Pre-requisites (verified before apply): fixed-000013 live; dry-run
-- zero backlog (users 0/0 invitations 0/0 records 0/2 errors 0); live
-- re-run exit 0 with zero 23505; CSPRNG_PII_READ_SWITCH=1 canary;
-- TKT-129 RLS green; snapshot (/tmp/opencode/) taken.
-- Scope: users + opaque only (invitations.email + bootstrap.sub
-- deferred per session decision). Dev-only; rollback unrecoverable.

-- §1. Remove stray out-of-band unique artifacts on users (same class
-- as invitations_email_lookup_key fixed in 000013; defined in no
-- migration/code, Postgres-default naming). Keep versioned
-- users_email_lookup_uidx (000009) — it indexes the live lookup.
DROP INDEX IF EXISTS public.users_email_uidx;  -- versioned partial; kept
ALTER TABLE public.users DROP CONSTRAINT IF EXISTS users_email_key;
DROP INDEX IF EXISTS public.users_email_key;
ALTER TABLE public.users DROP CONSTRAINT IF EXISTS users_email_lookup_key;
DROP INDEX IF EXISTS public.users_email_lookup_key;

-- RLS session posture for this migration's own transaction (TKT-196,
-- TKT-128): the protected-table statement below runs on a non-
-- superuser, FORCE-RLS venue, and the 000011 policies read
-- current_setting('app.current_tenant') / 'app.is_b1_admin' WITHOUT
-- missing_ok — without both GUCs set on this connection, the DELETE
-- below aborts with SQLSTATE 42704 ("unrecognized configuration
-- parameter"). Bun executes non-.tx migrations statement-by-statement
-- on one pooled connection with no transaction wrapper, so these
-- set_config(..., true) calls — identical in shape to 000027:56-57 —
-- persist across every statement below and revert on commit
-- (is_local=true), never leaking into 000015+.
SELECT set_config('app.is_b1_admin', 'true', true);
SELECT set_config('app.current_tenant', gen_random_uuid()::text, true);

-- §2. Orphan policy (2 opaque_records with user_id IS NULL AND
-- email-shaped sub by design). DELETE on dev (expendable); on prod
-- this step requires a triage/re-enroll policy decision first.
DELETE FROM public.opaque_records
  WHERE user_id IS NULL AND sub LIKE '%@%';

-- §3. Drop plaintext PII column. Only users.email (nullable,
-- 45/45 had values pre-drop; 0 NULL at drop-time per audit).
ALTER TABLE public.users DROP COLUMN IF EXISTS email;

-- §4. Enforce NOT NULL — fail-closed: RAISE EXCEPTION with message
-- naming the column instead of silent skip, so backfill-gaps
-- abort loudly rather than passing with missing PII. Only columns
-- verified 0 NULL at apply-time.
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='users'
      AND column_name='email_lookup') THEN
    IF EXISTS (SELECT 1 FROM public.users WHERE email_lookup IS NULL) THEN
      RAISE EXCEPTION '000014 FAIL: public.users.email_lookup has NULL rows; re-run backfill-pii live';
    END IF;
    ALTER TABLE public.users ALTER COLUMN email_lookup SET NOT NULL;
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='users'
      AND column_name='encrypted_email') THEN
    IF EXISTS (SELECT 1 FROM public.users WHERE encrypted_email IS NULL) THEN
      RAISE EXCEPTION '000014 FAIL: public.users.encrypted_email has NULL rows; re-run backfill-pii live';
    END IF;
    ALTER TABLE public.users ALTER COLUMN encrypted_email SET NOT NULL;
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='invitations'
      AND column_name='email_lookup') THEN
    IF EXISTS (SELECT 1 FROM public.invitations WHERE email_lookup IS NULL) THEN
      RAISE EXCEPTION '000014 FAIL: public.invitations.email_lookup has NULL rows; re-run backfill-pii live';
    END IF;
    ALTER TABLE public.invitations ALTER COLUMN email_lookup SET NOT NULL;
  END IF;
END $$;

DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM information_schema.columns
    WHERE table_schema='public' AND table_name='invitations'
      AND column_name='encrypted_email') THEN
    IF EXISTS (SELECT 1 FROM public.invitations WHERE encrypted_email IS NULL) THEN
      RAISE EXCEPTION '000014 FAIL: public.invitations.encrypted_email has NULL rows; re-run backfill-pii live';
    END IF;
    ALTER TABLE public.invitations ALTER COLUMN encrypted_email SET NOT NULL;
  END IF;
END $$;

-- Scope exclusions (documented, not executed):
--  - invitations.email (plaintext, not in this cleanup; invitation
--    SMTP contract lives independently; deferred follow-up).
--  - bootstrap_sessions.sub (plaintext PK, unwired GAP-6; 000009
--    sub_lookup/encrypted_sub remain nullable; deferred).
--  - opaque_records.sub (PK rotation ceremony ≠ DROP; 2 orphan
--    rows handled above by DELETE, not by rotation — deferred).
--  - JWT email claim removal (step 5 item 4): no claim exists; no-op.
-- Rollback unrecoverable: email column recreated nullable,
-- empty; encrypted_email ciphertext unrecoverable without L3 key.
