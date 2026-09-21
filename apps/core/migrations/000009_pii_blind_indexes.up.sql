-- 000009_pii_blind_indexes — PII-at-rest: add blind index + encrypted columns.
--
-- Context: TKT-128 (Phase 2 implementation of TKT-127 architecture).
-- Adds email_lookup (HMAC blind index) + encrypted_email (L3 ciphertext)
-- to public.users and public.invitations. Adds sub_lookup + encrypted_sub
-- to public.bootstrap_sessions. The opaque_records table already has
-- tenant_id (000005) — no change there.
--
-- Phase 1 of 4-phase migration: ADD COLUMNS ONLY (nullable, no backfill).
-- Backfill is phase 2 (separate ticket/backfill script). Dual-write is
-- phase 3. Read switch is phase 4. Column cleanup is a follow-up migration.
--
-- Blind index construction (TKT-127 Decision log):
--   opaque_records.sub = HMAC-SHA256(email:tenant_id) for tenants
--   opaque_records.sub = HMAC-SHA256(email) for B1 admins (tenant_id IS NULL)
--   public.users.email_lookup = HMAC-SHA256(email, platform_pepper)
--   public.invitations.email_lookup = HMAC-SHA256(email, platform_pepper)
--   public.bootstrap_sessions.sub_lookup = HMAC-SHA256(sub, platform_pepper)
--   HMAC is computed via OpenBao Transit (pepper never leaves Transit).
--
-- Encrypted column: AES-GCM(email, L3_platform_key). L1 not ready —
-- uses platform L3 key until TKT-125 lands, then re-encrypt to L1.
--
-- Idempotency: ADD COLUMN IF NOT EXISTS + DO $$ ... pg_constraint ... $$
-- pattern (established 000002/000003).

-----------------------------------------------------------------------
-- 1. public.users — add email_lookup + encrypted_email
-----------------------------------------------------------------------

ALTER TABLE public.users
    ADD COLUMN IF NOT EXISTS email_lookup TEXT;

ALTER TABLE public.users
    ADD COLUMN IF NOT EXISTS encrypted_email BYTEA;

-- Unique index on email_lookup (nullable: multiple NULLs allowed in
-- Postgres UNIQUE; matches the existing users_email_uidx pattern).
CREATE UNIQUE INDEX IF NOT EXISTS users_email_lookup_uidx
    ON public.users (email_lookup)
    WHERE email_lookup IS NOT NULL;

-----------------------------------------------------------------------
-- 2. public.invitations — add email_lookup + encrypted_email
-----------------------------------------------------------------------

ALTER TABLE public.invitations
    ADD COLUMN IF NOT EXISTS email_lookup TEXT;

ALTER TABLE public.invitations
    ADD COLUMN IF NOT EXISTS encrypted_email BYTEA;

-- Unique index on email_lookup for invitation lookups.
CREATE UNIQUE INDEX IF NOT EXISTS invitations_email_lookup_uidx
    ON public.invitations (email_lookup)
    WHERE email_lookup IS NOT NULL;

-----------------------------------------------------------------------
-- 3. public.bootstrap_sessions — add sub_lookup + encrypted_sub
-------------------------------------------------------------------

ALTER TABLE public.bootstrap_sessions
    ADD COLUMN IF NOT EXISTS sub_lookup TEXT;

ALTER TABLE public.bootstrap_sessions
    ADD COLUMN IF NOT EXISTS encrypted_sub BYTEA;

-- Lookup index on sub_lookup for bootstrap session resolution.
CREATE INDEX IF NOT EXISTS bootstrap_sessions_sub_lookup_idx
    ON public.bootstrap_sessions (sub_lookup);

-----------------------------------------------------------------------
-- 4. opaque_records — verify tenant_id exists (added in 000005, assert only)
-----------------------------------------------------------------------
-- No DDL change: tenant_id column was added in 000005_opaque_records.
-- sub column will become the HMAC blind index at write time (phase 3).
-- No new columns needed on opaque_records for this migration.
