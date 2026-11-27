-- 000069 — TKT-404c: the per-device wrapped-rootKEK registry on the
-- tenant template.
--
-- GENERATED (migration-policy §1 Go-first chain): rendered-and-transcribed
-- from the single-sourced Go struct in
-- apps/core/internal/models/passkey_device_bundle.go, registered in
-- TenantModels() (apps/core/internal/models/tenant.go). The CREATE TABLE
-- below is transcribed from Bun's own schema renderer —
-- db.NewCreateTable().Model((*models.PasskeyDeviceBundle)(nil))
-- .IfNotExists().AppendQuery(db.QueryGen(), nil) (bun v1.2.18), run against
-- the registered model on 2026-11-27, which emitted exactly:
--   CREATE TABLE IF NOT EXISTS "passkey_device_bundles" ("id" uuid NOT NULL
--   DEFAULT gen_random_uuid(), "sub" text NOT NULL, "credential_id" bytea
--   NOT NULL, "wrap_kid" text NOT NULL, "wrapped_rootkek" bytea,
--   "wrapped_rootkek_nonce" bytea, "rootkek_wrap_salt" bytea, "created_at"
--   TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY ("id"), UNIQUE
--   ("credential_id"))
-- The ONLY transcription edits are mechanical, disclosed here:
-- (1) the table is qualified `tenant_template.` (000020/000065 header
--     precedent: bare tenant_template, three-part names rejected by
--     Postgres);
-- (2) quoted identifiers are unquoted and one column is written per line
--     (000035/000042/000065 transcription precedent);
-- (3) `text`→TEXT and `uuid`→UUID are uppercased to the file convention
--     (byte-identical types, formatting only); `bytea` stays lowercase,
--     byte-identical to Bun's rendered spelling;
-- (4) Bun's anonymous `UNIQUE ("credential_id")` table constraint is given
--     its conventional generated name as a named CONSTRAINT (000016/000065
--     precedent: `CONSTRAINT ..._credential_id_key UNIQUE (credential_id)`);
--     the ddlparity parser only accepts the CONSTRAINT-prefixed constraint
--     form. Column names, nullability, defaults and PK/UNIQUE membership
--     are byte-identical to Bun's output. The throwaway render probe lived
--     at apps/core/internal/models/zz_render_probe_404c_test.go, ran once
--     and was deleted after the run — never staged.
--
-- WHY: one wrapped-rootKEK bundle is stored per enrolled credential, so a
-- second device re-wraps the SAME rootKEK under its device KEK without
-- overwriting another device's row (ADR-001 R2(v), ADR-026:245). The
-- UNIQUE (credential_id) carrier makes one wrap per credential structural.
-- The identity-row wrap is never replaced or second-wrapped; no stored data
-- is re-encrypted and the tenant-scoped sub is never forked. The nonce is a
-- first-class non-secret column with a fresh value per wrap (ADR-026 §6),
-- never an envelope copy; the wrap salt is non-secret ceremony salt. Every
-- byte column is a wrapped blob or a non-secret wrap artifact — no
-- cleartext key and no unlock-test bytes are stored. `wrap_kid` is an
-- opaque label recording which key arm sealed the blob, never a slug, name
-- or identity value. Tenancy is the schema, never a row-level policy; no
-- row-level tenant discriminator column and no FK to any other schema
-- (ADR-050 D4-D6).

CREATE TABLE IF NOT EXISTS tenant_template.passkey_device_bundles (
    id UUID NOT NULL DEFAULT gen_random_uuid(),
    sub TEXT NOT NULL,
    credential_id bytea NOT NULL,
    wrap_kid TEXT NOT NULL,
    wrapped_rootkek bytea,
    wrapped_rootkek_nonce bytea,
    rootkek_wrap_salt bytea,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT passkey_device_bundles_credential_id_key UNIQUE (credential_id)
);
