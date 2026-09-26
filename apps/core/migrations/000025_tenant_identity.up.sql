-- 000025_tenant_identity — TKT-141 Slice 1: tenant-scoped identity
-- tables land in tenant_template (ADR-025 §§5–6).
--
-- WHY: C-side participants (providers, consumers, independents) and B2
-- tenant admins enroll PER TENANT — one identity row, one credential,
-- one grant set per tenancy, with no shared users rows, credentials,
-- or subs across tenants even for the same human. None of the four
-- tables below exists anywhere in the schema today (TenantModels() has
-- 13 models, zero identity; wrapped_crk has zero hits repo-wide), so
-- the second-tenant enroll is unrepresentable until they land. This
-- migration adds the template copies; runtime per-tenant tables are
-- materialized by EnsureTenantSchema (models.TenantModels) in the same
-- commit's Go change. Slice scope is DDL ONLY: no code populates these
-- tables yet (S2 enrollment ceremonies own the writers), no behavior
-- changes, no RLS policies (the schema IS the boundary per
-- architecture.md:93 and ADR-004:26), no tenant_id column on any table
-- (models_test.go:72 enforces it), no SQL FOREIGN KEYs (the reviewed
-- template carries no REFERENCES clauses; every tenant-table relation
-- is logical — the ERD labels them "logical, no FK").
--
-- GENERATION (migration-policy §1 Go-first chain): column lists are
-- transcribed token-for-token (types, NOT NULL, DEFAULTs, PKs,
-- UNIQUEs) from `NewCreateTable` output rendered against the Bun
-- structs in apps/core/internal/models/tenant_identity.go
-- (TenantUser, TenantIdent, TenantMembership, TenantInvitation) on
-- 2026-09-26 — verified output quoted verbatim below. The `migrate`
-- binary has no `diff` subcommand (`go run ./cmd/migrate diff` =>
-- unknown command, recorded in TKT-154), so there is no machine-diff
-- artifact; the render-and-transcribe step is recorded here instead
-- (same disclosed chain as 000020/000021/000022). Machine output:
--   CREATE TABLE IF NOT EXISTS "tenant_template"."users" ("id" uuid NOT NULL DEFAULT gen_random_uuid(), "display_name" text NOT NULL, "wrapped_crk" bytea, "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(), "updated_at" TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY ("id"));
--   CREATE TABLE IF NOT EXISTS "tenant_template"."ident" ("sub" text NOT NULL, "user_id" uuid NOT NULL, "record" bytea NOT NULL, "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(), "updated_at" TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY ("sub"), UNIQUE ("user_id"));
--   CREATE TABLE IF NOT EXISTS "tenant_template"."memberships" ("user_id" uuid NOT NULL, "role" text NOT NULL, "granted_at" TIMESTAMPTZ NOT NULL DEFAULT now(), "granted_by" uuid, "revoked_at" TIMESTAMPTZ, "revoked_by" uuid, PRIMARY KEY ("user_id", "role"));
--   CREATE TABLE IF NOT EXISTS "tenant_template"."invitations" ("id" uuid NOT NULL DEFAULT gen_random_uuid(), "email" text NOT NULL, "email_lookup" text, "encrypted_email" bytea, "role" text NOT NULL, "token" text NOT NULL, "expires_at" TIMESTAMPTZ NOT NULL DEFAULT now(), "accepted_at" TIMESTAMPTZ, "accepted_by" uuid, "created_by" uuid, "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY ("id"), UNIQUE ("email_lookup"), UNIQUE ("token"));
-- Live-verified on a scratch UTF8 database (up + down + up round-trip;
-- template shape vs Bun render compared column-for-column; see TKT-141
-- Slice 1 rows). Transcription is formatting-only: quoted identifiers
-- unquoted, one column per line, bare tenant_template schema.
--
-- SHAPE NOTES (Q1 pins, reasoning in TKT-141 decision log):
--   - users.id UUID PK (TKT-148 convergence); NO email_lookup column
--     (the anchor owns blind-index routing — duplicating the tag per
--     tenant would persist a cross-tenant correlator; no stored
--     anchor↔tenant join exists by design); display_name TEXT NOT NULL
--     (tenant-side profile home — Slice 0 dropped it from the anchor
--     for exactly this table); wrapped_crk BYTEA NULL (NULL =
--     enrolled-but-not-yet-wrapped; the OPAQUE-first ceremony needs
--     the row before the wrap round-trip completes); NO
--     wrapped_crk_nonce (ADR-026 unaccepted — TKT-181 owns the pin).
--   - ident PK is (sub) in-schema; the ADR-025:67 composite (tenant,
--     login-identifier) holds with the tenant half supplied by the
--     schema itself. UNIQUE(user_id) = one credential per enrollment.
--   - memberships mirrors public.memberships minus tenant_id
--     (composite PK (user_id, role)); public.memberships keeps
--     B1/operator grants, untouched.
--   - invitations mirrors public.invitations minus tenant_id;
--     UNIQUE(email_lookup) with NULLs distinct is the in-schema
--     equivalent of the 000013 per-tenant partial-unique precedent.
--   - No role/sub CHECKs in S1 (SQL-only CHECKs would drift from the
--     EnsureTenantSchema-built tables; the tables are write-inert
--     until S2 — S2 writers validate, TKT-149-mechanism CHECKs follow).
--
-- Idempotency: CREATE SCHEMA IF NOT EXISTS + CREATE TABLE IF NOT EXISTS
-- (established 000002/000003/000009 pattern).
--
-- Naming note: the template schema is addressed as bare `tenant_template`
-- (not `public.tenant_template`) — the executable form per the 000020
-- header (three-part names are rejected by Postgres).

CREATE SCHEMA IF NOT EXISTS tenant_template;

-----------------------------------------------------------------------
-- 1. users table (ADR-025:66 — one row per enrollment in this tenant;
--    TKT-125 Phase-1 wrapped_crk home)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.users (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    display_name    TEXT NOT NULL,
    wrapped_crk     BYTEA,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-----------------------------------------------------------------------
-- 2. ident table (ADR-025:67 — OPAQUE verifiers, composite PK
--    (tenant, login-identifier); fresh ceremonies only)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.ident (
    sub             TEXT PRIMARY KEY,
    user_id         UUID NOT NULL UNIQUE,
    record          BYTEA NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-----------------------------------------------------------------------
-- 3. memberships table (ADR-025:68 — this tenant's role grants,
--    readable from the tenant alone)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.memberships (
    user_id         UUID NOT NULL,
    role            TEXT NOT NULL,
    granted_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    granted_by      UUID,
    revoked_at      TIMESTAMPTZ,
    revoked_by      UUID,
    PRIMARY KEY (user_id, role)
);

-----------------------------------------------------------------------
-- 4. invitations table (ADR-025:69 — tenant-bound invites)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.invitations (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email           TEXT NOT NULL,
    email_lookup    TEXT UNIQUE,
    encrypted_email BYTEA,
    role            TEXT NOT NULL,
    token           TEXT NOT NULL UNIQUE,
    expires_at      TIMESTAMPTZ NOT NULL,
    accepted_at     TIMESTAMPTZ,
    accepted_by     UUID,
    created_by      UUID,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
