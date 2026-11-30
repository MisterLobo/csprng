-- 000068 — TKT-404c: the non-blocking unlock-capability carrier on the
-- tenant template.
--
-- GENERATED (migration-policy §1 Go-first chain): rendered-and-transcribed
-- from the single-sourced Go struct in
-- apps/core/internal/models/passkey_credential.go, registered in
-- TenantModels() (apps/core/internal/models/tenant.go). The CREATE TABLE
-- below is transcribed from Bun's own schema renderer —
-- db.NewCreateTable().Model((*models.PasskeyCredential)(nil))
-- .IfNotExists().AppendQuery(db.QueryGen(), nil) (bun v1.2.18), run against
-- the registered model on 2026-11-27, which emitted exactly:
--   CREATE TABLE IF NOT EXISTS "passkey_credentials" ("id" uuid NOT NULL
--   DEFAULT gen_random_uuid(), "sub" text NOT NULL, "credential_id" bytea
--   NOT NULL, "public_key" bytea NOT NULL, "prf_salt_capability" boolean,
--   "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY ("id"))
-- The ONLY transcription edits are mechanical, disclosed here:
-- (1) the table is qualified `tenant_template.` (000020/000065 header
--     precedent: bare tenant_template, three-part names rejected by
--     Postgres);
-- (2) quoted identifiers are unquoted and one column is written per line
--     (000035/000042/000065 transcription precedent);
-- (3) `text`→TEXT, `uuid`→UUID and `boolean`→BOOLEAN are uppercased to the
--     file convention (byte-identical types, formatting only); `bytea`
--     stays lowercase, byte-identical to Bun's rendered spelling;
-- (4) the capability column's nullable contract is spelled explicitly as
--     `NULL` (Bun emitted a bare `boolean`; NULL is the same contract, and
--     no DEFAULT is added — a default would fabricate a probe result).
-- Column names, nullability, defaults and PK membership are byte-identical
-- to Bun's output. The throwaway render probe lived at
-- apps/core/internal/models/zz_render_probe_404c_test.go, ran once and was
-- deleted after the run — never staged.
--
-- WHY: an unlock-capability probe result is advisory metadata recorded
-- alongside the credential. Its three states are NULL (not probed or
-- unknown), true (capable) and false (not capable); all three enroll
-- identically. The column has no default so a probe result is never
-- fabricated for rows created before a probe ran. Nothing in this table
-- gates enrollment, changes the tenant-scoped sub, re-wraps stored data or
-- carries probe bytes or salt material — the only byte columns are the
-- WebAuthn credential id and the WebAuthn COSE public key. Tenancy is the
-- schema, never a row-level policy; no row-level tenant discriminator
-- column and no FK to any other schema (ADR-050 D4-D6).

CREATE TABLE IF NOT EXISTS tenant_template.passkey_credentials (
    id UUID NOT NULL DEFAULT gen_random_uuid(),
    sub TEXT NOT NULL,
    credential_id bytea NOT NULL,
    public_key bytea NOT NULL,
    prf_salt_capability BOOLEAN NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id)
);
