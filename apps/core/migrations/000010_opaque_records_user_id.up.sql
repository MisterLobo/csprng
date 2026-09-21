-- 000010_opaque_records_user_id — PII-at-rest: add user_id to opaque_records.
--
-- Context: TKT-128 (Phase 4 read switch). The opaque_records table needs
-- a user_id (UUID) column so HMAC(email) lookups can resolve to tenancy
-- without ever touching the plaintext users.email column. The user_id
-- is populated by backfill from the existing email-shaped subs.
--
-- Phase 2 of PII migration: ADD COLUMN + backfill (via backfill script).
-- Phase 4 makes sub = HMAC(email:tenant_id) and uses user_id for resolution.
--
-- Idempotency: ADD COLUMN IF NOT EXISTS + DO $$ ... pg_constraint ... $$
-- pattern (established 000002/000003/000005).

-----------------------------------------------------------------------
-- 1. public.opaque_records — add user_id column
-----------------------------------------------------------------------

ALTER TABLE public.opaque_records
    ADD COLUMN IF NOT EXISTS user_id UUID;

-- Index for the phase 4 read path: HMAC(email) → user_id → tenancy.
CREATE INDEX IF NOT EXISTS opaque_records_user_id_idx
    ON public.opaque_records (user_id);

-- FK to public.users(id) — deferred enforcement so backfill can run
-- before all user rows exist (orphan subs stay orphan; NULL is allowed
-- for B1 records and legacy subs pending backfill).
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'opaque_records_user_id_fk'
          AND conrelid = 'public.opaque_records'::regclass
    ) THEN
        ALTER TABLE public.opaque_records
            ADD CONSTRAINT opaque_records_user_id_fk
            FOREIGN KEY (user_id) REFERENCES public.users(id)
            ON DELETE SET NULL;
    END IF;
END
$$;

-----------------------------------------------------------------------
-- 2. Backfill note (execution separate — see cmd/migrate/backfill_pii)
-----------------------------------------------------------------------
-- The user_id column is backfilled by the backfill script which:
--   - Parses email-shaped subs from existing opaque_records
--   - Resolves them to public.users.id via LOWER(email) lookup
--   - Updates user_id in place
-- NULL user_id after backfill = non-email sub (UUID/B1) or orphan record.
