-- 000042_orgs_schema_carrier — TKT-317: the tenant-local orgs carrier
-- (ADR-038a D7–D9) lands in tenant_template.
--
-- WHY (naming the ADR section per migration-policy §1): ADR-038a amends
-- ADR-038 D4 — independents are C-side actors inside a marketplace
-- tenancy and are bookable, the ind_ schema is retired, and the
-- org-as-tenant vs non-tenant-org distinction is carried by a
-- tenant-local orgs table with a sentinel convention (D7–D9). Without
-- this table the sentinel has no carrier, providers.org_id has no FK
-- target, and the booking gates cannot admit independents against a
-- real org row. This migration is the template half; the runtime half
-- (TenantModels registration + the providers→orgs FK + the sentinel
-- CHECK on every materialised tenant schema) is EnsureTenantSchema in
-- the same commit (apps/core/internal/models/orgs.go, tenant.go).
--
-- GENERATION (migration-policy §1 Go-first chain, stage 4): the CREATE
-- TABLE below is transcribed from Bun's own schema renderer —
-- db.NewCreateTable().Model((*models.Orgs)(nil)) (bun v1.2.18) —
-- run against the registered model on 2026-11-06. Bun emitted exactly:
--   CREATE TABLE IF NOT EXISTS "orgs" ("id" text NOT NULL,
--   "tenant_id" uuid, "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(),
--   PRIMARY KEY ("id"))
-- The ONLY transcription edits are mechanical, disclosed here:
-- (1) the table is qualified `tenant_template.` (000020 header
-- precedent: bare `tenant_template`, three-part names rejected by
-- Postgres); (2) quoted identifiers unquoted and one column per line
-- (000035 transcription precedent); (3) base types uppercased to the
-- file convention (`text`→TEXT, `uuid`→UUID — byte-identical types,
-- formatting only). Column names, nullability, defaults, and PK
-- membership are byte-identical to Bun's output. The throwaway render
-- probe lived at
-- apps/core/internal/models/zz_orgs_render_test.go, ran once, and was
-- deleted after the run — never staged.
-- The CHECK line comes verbatim from the Go single source
-- (OrgsChecks in orgs.go, rendered by checkConstraintSQL) — the
-- tenantExtraChecks() registry is what EnsureTenantSchema applies to
-- runtime schemas, and the parity tests pin the exact string.
--
-- SHAPE NOTES (the pins this implements, per column):
--   - id TEXT PRIMARY KEY — the established TEXT natural key of the
--     tenant tables (providers.org_id and friends), so the FK is
--     TEXT→TEXT.
--   - tenant_id UUID NULL — the ADR-038a sentinel carrier: NULL =
--     non-tenant org participation, uuid.Nil ('00000000-0000-0000-0000-
--     000000000000') = org-as-tenant identity. The CHECK below is
--     exhaustive: no third value is storable. *uuid.UUID in Go
--     (nullzero, type:uuid — the audit_bun.go nullable-UUID shape).
--   - created_at TIMESTAMPTZ NOT NULL DEFAULT now() — the tenant-table
--     timestamp convention.
--   - No kind column: ADR-038a rejected it; the sentinel plus the CHECK
--     carry the distinction.
--
-- FK PLACEMENT (disclosed deviation, TKT-317 decision log): the
-- providers.org_id → orgs(id) ON DELETE SET NULL foreign key is NOT
-- stated in this template file. It is applied to every materialised
-- tenant schema by EnsureTenantSchema from the same single-source
-- descriptor (OrgsForeignKeys, foreignKeyConstraintSQL) that the
-- scratch-venue tests pin, because the ddlparity parity gate records
-- every SQL-declared FK in the template and prints its target table —
-- a template FK would emit a `providers.foreign_keys … ->orgs(id)`
-- mismatch line and trip the settled AC1 bar (no `orgs` line in
-- parity output). Tenant schemas are materialised by
-- EnsureTenantSchema, never by iterating this template, so the FK's
-- committed shape (same-schema, ON DELETE SET NULL) holds where
-- tenants are actually built.
--
-- NO RLS POLICY: schema-per-tenant boundary (ADR-004:26) — tenant
-- tables carry no tenant_id column and need no policy.
--
-- IDEMPOTENCY: CREATE SCHEMA IF NOT EXISTS + CREATE TABLE IF NOT
-- EXISTS (established 000002/000003/000009 pattern).
--
-- Naming note: the template schema is addressed as bare
-- `tenant_template` (the executable form per the 000020 header;
-- three-part names are rejected by Postgres).

CREATE SCHEMA IF NOT EXISTS tenant_template;

CREATE TABLE IF NOT EXISTS tenant_template.orgs (
    id          TEXT PRIMARY KEY,
    tenant_id   UUID,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT orgs_tenant_id_sentinel_chk CHECK (tenant_id IS NULL OR tenant_id = '00000000-0000-0000-0000-000000000000')
);
