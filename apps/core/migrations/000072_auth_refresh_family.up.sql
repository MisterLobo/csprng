-- 000072_auth_refresh_family — TKT-416e / ADR-017b D2/D4: the durable
-- rotation-state ledger on tenant_template. One row per consumed refresh
-- jti, binding it to its family and session id with the credential's own
-- expiry. The tenant schema is the isolation boundary, so this table
-- carries no row-level discriminator, no sub, no account correlator and no
-- device hint (user agent / IP).
--
-- GENERATED (migration-policy §1 Go-first chain): transcribed from the
-- registered Go struct in apps/core/internal/models/auth_refresh_family.go
-- (TenantModels() registration in apps/core/internal/models/tenant.go).
-- A throwaway render probe ran
--   db.NewCreateTable().Model((*models.AuthRefreshFamily)(nil))
--     .AppendQuery(db.QueryGen(), nil)
-- against the registered model on 2026-11-29 (bun v1.2.18), emitting:
--   CREATE TABLE "auth_refresh_family" ("jti" text NOT NULL, "family_id"
--   text NOT NULL, "session_id" text NOT NULL, "expires_at" TIMESTAMPTZ NOT
--   NULL, "recorded_at" TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY
--   ("jti"))
-- The probe lived at apps/core/internal/models/zz_render_probe_test.go,
-- ran once and was deleted after the run — never staged.
--
-- DISCLOSED TRANSCRIPTION EDITS (the only deviations from Bun's raw output):
--   (1) the table is qualified `tenant_template.` (000070/000071 precedent);
--   (2) IF NOT EXISTS added (migration-policy §3 idempotency);
--   (3) quoted identifiers unquoted, one column per line, base types
--       uppercased to the file convention (`text`→TEXT — byte-identical
--       types, formatting only);
--   (4) the two indexes below are transcribed verbatim from
--       models.AuthRefreshFamilyIndexes, whose descriptors are also applied
--       at runtime by tenantExtraIndexes() for schemas that already exist.
--       Bun v1.2.18 cannot render secondary indexes from struct tags.
-- Column names, nullability, defaults and PK membership are byte-identical
-- to Bun's rendered output.
--
-- WHY: the in-memory refresh-family tracker is per-process, so a Core
-- restart drops every family and N × per-sid family revocation cannot be
-- derived. Committed tenant rows give a fresh process the same jti →
-- family/sid bindings, while auth_sessions stays the single durable home
-- for (sub, session_id). expires_at is the validated credential's own
-- expiry; no lifetime value is pinned here and no subject, tenant id, IP
-- or user agent is duplicated into this table.

CREATE TABLE IF NOT EXISTS tenant_template.auth_refresh_family (
    jti TEXT NOT NULL,
    family_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (jti)
);

CREATE INDEX IF NOT EXISTS auth_refresh_family_family_id_idx
    ON tenant_template.auth_refresh_family (family_id);
CREATE INDEX IF NOT EXISTS auth_refresh_family_expires_at_idx
    ON tenant_template.auth_refresh_family (expires_at);
