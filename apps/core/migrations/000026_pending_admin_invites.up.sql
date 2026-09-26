-- 000026_pending_admin_invites — TKT-141 Slice 2: the platform-global
-- pending location for a B1 first-admin pre-provisioning invite
-- (ADR-025:51, :69, :112).
--
-- WHY: ADR-025:112 requires AcceptInvitation to branch by audience at
-- accept time, and ADR-025:51 fixes the B1 first-admin invite's home: a
-- "platform-global pending location keyed on email … consumed and
-- destroyed at accept, never materializes a `users` row, and sits
-- outside the anchor schema test's scope". Today that row has nowhere
-- to live: it cannot go in a tenant schema (no tenant exists when B1
-- provisioning / sales issues it) and it cannot go in public.invitations
-- because that table's `tenant_id` is NOT NULL (000003:277) — which is
-- precisely why the ADR says the pending location is NOT
-- public.invitations. It is not the email anchor either: the anchor
-- carries only {id, email_lookup, encrypted_email} and its schema test
-- fails on any added column, while this table carries ISSUANCE state
-- (which tenant is addressed, who invited, when it expires). Without
-- this table the B1 first-admin branch of the accept path is
-- unrepresentable, so the second-admin story (tenant-admin invite)
-- would be the only way a tenant ever gets an admin.
--
-- GENERATION (migration-policy §1 Go-first chain): the column list is
-- transcribed token-for-token (types, NOT NULL, DEFAULTs, PK, UNIQUEs)
-- from `NewCreateTable` output rendered against the Bun struct in
-- apps/core/internal/models/pending_admin_invite.go on 2026-09-27 —
-- verified output quoted verbatim below. The `migrate` binary has no
-- `diff` subcommand (`go run ./cmd/migrate diff` => unknown command,
-- recorded in TKT-154), so there is no machine-diff artifact; the
-- render-and-transcribe step is recorded here instead (the same
-- disclosed chain as 000020/000021/000022/000025). Machine output:
--   CREATE TABLE IF NOT EXISTS "public"."pending_admin_invites" ("id" uuid NOT NULL DEFAULT gen_random_uuid(), "tenant_slug" text NOT NULL, "email" text NOT NULL, "email_lookup" text, "encrypted_email" bytea, "role" text NOT NULL, "token" text NOT NULL, "expires_at" TIMESTAMPTZ NOT NULL, "created_by" uuid, "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY ("id"), UNIQUE ("email_lookup"), UNIQUE ("token"));
-- Transcription is formatting-only: quoted identifiers unquoted, one
-- column per line. No scratch-DB round-trip was needed for a single
-- public CREATE TABLE (the shape is exactly Bun's render, verified by
-- eye against it above and by models.PublicModels registration);
-- up/down round-trip belongs to the migration-runner gate, not to a
-- scratch copy.
--
-- SHAPE NOTES (reasoning in TKT-141's 2026-09-27 decision rows):
--   - tenant_slug, NOT tenant_id: the row is addressed to a tenant that
--     may not exist yet, and a UUID would dangle. This is NOT a
--     tenant-scoped table, so the no-`tenant_id` rule (rbac-rls.md
--     §3.3, enforced for TenantModels()) does not apply — the table is
--     platform-global by construction.
--   - email + email_lookup + encrypted_email mirror the TKT-127 /
--     TKT-128 pair platform-wide (tag = lookup key, ciphertext = the
--     L3 `pii-email` payload decrypted at the send call). They are
--     EMAIL fields; the row carries no user id, no credential, no `sub`.
--   - NO accepted_at / accepted_by: the row is DESTROYED at accept
--     (ADR-025:51), so there is no consumed-state column to keep in
--     sync. Accept audit lives in the tenant's own rows + the audit log.
--   - token UNIQUE: the bearer capability, crypto-random, platform-wide.
--   - expires_at NOT NULL: a first-admin capability is time-bounded, so
--     a stale row cannot sit open forever.
--   - NO RLS policy: the table carries no tenant_id, so it is governed
--     like the other platform-wide tables (public.users,
--     public.b1_admins, public.tenants) and is deliberately absent from
--     db.ProtectedTables() per that function's documented rule.
--
-- Idempotency: CREATE TABLE IF NOT EXISTS (established
-- 000002/000003/000009/000025 pattern).

CREATE TABLE IF NOT EXISTS public.pending_admin_invites (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_slug     TEXT NOT NULL,
    email           TEXT NOT NULL,
    email_lookup    TEXT UNIQUE,
    encrypted_email BYTEA,
    role            TEXT NOT NULL,
    token           TEXT NOT NULL UNIQUE,
    expires_at      TIMESTAMPTZ NOT NULL,
    created_by      UUID,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
