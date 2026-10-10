-- 000035_bootstrap_subject_link — TKT-125n: the subject-to-userID
-- linkage table on tenant_template (ADR-025 §2/§8 unlinkability).
--
-- WHY (naming the ADR section per migration-policy §1): the
-- caller-identity read (Core ReadCallerIdentity + gateway
-- POST /api/v1/auth/identity) returns the caller's own tenant
-- users-row UUID under the tenant-bound TKT-080 bootstrap credential,
-- and no join exists between a producible bootstrap subject (a fresh
-- random UUID per enrollment finish) and any tenant identity row — so
-- the read cannot resolve through the mint path's seams. This table is
-- that join, written once by the founder-seed path where both values
-- coexist (the bootstrap subject from SeedRequest.UserID, the tenant
-- user id from the anchor-derived DeriveTenantUserID output) and read
-- by the handler namespaced by the credential's binding. Key = the
-- credential sub (per-enrollment random, never email- or
-- anchor-derived, never shared across tenants); the tenant half of the
-- namespace is the schema itself (no tenant_id column — the schema IS
-- the boundary per ADR-004:26); no anchor, no email, no blind-index
-- tag is persisted here (a stored email/tag would be a cross-tenant
-- correlator at rest, ADR-025 §2/§8). No RLS policy (schema-per-tenant
-- tables carry none). No SQL FOREIGN KEY (every tenant-table relation
-- is logical). No linkage logging on any path.
--
-- GENERATION (migration-policy §1 Go-first chain, stage 4): the CREATE
-- TABLE below is transcribed from Bun's own schema renderer —
-- db.NewCreateTable().Model((*models.BootstrapSubjectLink)(nil))
-- (bun v1.2.18) — run against the registered model on 2026-10-10. Bun
-- emitted exactly:
--   CREATE TABLE "bootstrap_subject_links" ("subject" text NOT NULL,
--   "user_id" uuid NOT NULL, "created_at" TIMESTAMPTZ NOT NULL DEFAULT
--   now(), "updated_at" TIMESTAMPTZ NOT NULL DEFAULT now(),
--   PRIMARY KEY ("subject"));
-- The ONLY transcription edits are mechanical, disclosed here:
-- (1) the table is qualified `tenant_template.` (000020 header
-- precedent: bare `tenant_template`, three-part names rejected by
-- Postgres); (2) `IF NOT EXISTS` added (established
-- 000002/000003/000009 pattern); (3) quoted identifiers unquoted and
-- one column per line (000025 transcription precedent); (4) base types
-- uppercased to the file convention (`text`→TEXT, `uuid`→UUID —
-- byte-identical types, formatting only). Column names, nullability,
-- defaults, and PK membership are byte-identical to Bun's output. The
-- throwaway render probe lived at
-- apps/core/internal/models/zz_link_render_test.go, ran once, and was
-- deleted after the run — never staged.
--
-- SHAPE NOTES (the pins this implements, per column):
--   - subject TEXT PRIMARY KEY — the credential sub. In-schema PK (the
--     tenant half of the composite is the schema itself, the ADR-025:67
--     pattern: no tenant column exists to key on).
--   - user_id UUID NOT NULL — the tenant users-row id, an
--     application-maintained logical reference to users.id (no SQL FK,
--     tenant-table precedent).
--   - created_at / updated_at TIMESTAMPTZ NOT NULL DEFAULT now() — the
--     tenant-table timestamp convention.
--
-- NULLABILITY IS LOAD-BEARING AND GATED: no statement below carries a
-- nullable key or id — both are NOT NULL — and the parity gate
-- (TestTenantModelsParityWithTenantTemplate) compares nullability, so
-- a slip fails loudly rather than reaching production.
--
-- NO RLS POLICY, correctly: the table is schema-per-tenant and the
-- SCHEMA is the isolation boundary — ADR-004 §"Schema-Per-Tenant
-- Isolation (Postgres)": "no tenant_id column, no RLS policies needed".
-- internal/db/rls.go is untouched.
--
-- IDEMPOTENCY: CREATE SCHEMA IF NOT EXISTS + CREATE TABLE IF NOT
-- EXISTS (established 000002/000003/000009 pattern).
--
-- Naming note: the template schema is addressed as bare `tenant_template`
-- (the executable form per the 000020 header; three-part names are
-- rejected by Postgres).

CREATE SCHEMA IF NOT EXISTS tenant_template;

CREATE TABLE IF NOT EXISTS tenant_template.bootstrap_subject_links (
    subject         TEXT PRIMARY KEY,
    user_id         UUID NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
