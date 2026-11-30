-- 000070_auth_sessions — TKT-416b / ADR-017b D4: the durable, replicated
-- revocation and refresh-family home on tenant_template. One row per
-- (sub, session_id); the schema is the tenancy boundary, so this table
-- carries no row-level discriminator.
--
-- GENERATED (migration-policy §1 Go-first chain): transcribed from the
-- registered Go struct in apps/core/internal/models/auth_session.go
-- (TenantModels() registration in apps/core/internal/models/tenant.go).
-- A throwaway render probe ran
--   db.NewCreateTable().Model((*models.AuthSession)(nil))
--     .AppendQuery(db.QueryGen(), nil)
-- against the registered model on 2026-11-29 (bun v1.2.18), emitting:
--   CREATE TABLE "auth_sessions" ("session_id" text NOT NULL, "sub" text
--   NOT NULL, "refresh_family_id" text NOT NULL, "created_at"
--   TIMESTAMPTZ NOT NULL DEFAULT now(), "last_seen_at" TIMESTAMPTZ NOT
--   NULL DEFAULT now(), "expires_at" TIMESTAMPTZ NOT NULL, "revoked_at"
--   TIMESTAMPTZ, "revoke_reason" text, "user_agent" text, "last_ip" text,
--   PRIMARY KEY ("session_id", "sub"))
-- The probe lived at apps/core/internal/models/zz_render_probe_test.go,
-- ran once and was deleted after the run — never staged.
--
-- DISCLOSED TRANSCRIPTION EDITS (the only deviations from Bun's raw output):
--   (1) the table is qualified `tenant_template.` (000020/000066 precedent);
--   (2) IF NOT EXISTS added (migration-policy §3 idempotency);
--   (3) quoted identifiers unquoted, one column per line, base types
--       uppercased to the file convention (`text`→TEXT — byte-identical
--       types, formatting only);
--   (4) the composite UNIQUE (sub, refresh_family_id) below is added from
--       the model's Go-first source of truth, its
--       `UniqueConstraints() [][]string{{"sub", "refresh_family_id"}}`
--       method. Bun v1.2.18's CreateTable renderer emits only tag-derived
--       UNIQUE constraints, so the method's literal is transcribed here
--       as a named CONSTRAINT. Column names, nullability, defaults and PK
--       membership are byte-identical to Bun's output.
--   (5) the three secondary indexes are transcribed verbatim from
--       models.AuthSessionIndexes, whose descriptors are also applied at
--       runtime by tenantExtraIndexes() for schemas that already exist.
--
-- WHY: the per-process denylist is lost on Core restart and gives no
-- durable handle for a remembered session to revoke. A replicated,
-- tenant-scoped row keyed by the session id lets a revoke survive a
-- restart and lets a refresh family be revoked as one operation, while
-- the schema keeps the tenancy boundary (no row-level discriminator).
-- user_agent and last_ip are informational hints only — never an
-- authorization input or a device fingerprint. expires_at comes from the
-- validated credential; no lifetime value is pinned here.

CREATE TABLE IF NOT EXISTS tenant_template.auth_sessions (
    session_id TEXT NOT NULL,
    sub TEXT NOT NULL,
    refresh_family_id TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    revoke_reason TEXT,
    user_agent TEXT,
    last_ip TEXT,
    PRIMARY KEY (session_id, sub),
    CONSTRAINT auth_sessions_sub_refresh_family_id_key UNIQUE (sub, refresh_family_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS auth_sessions_sub_refresh_family_id_key
    ON tenant_template.auth_sessions (sub, refresh_family_id);
CREATE INDEX IF NOT EXISTS auth_sessions_sub_revoked_at_idx
    ON tenant_template.auth_sessions (sub, revoked_at);
CREATE INDEX IF NOT EXISTS auth_sessions_expires_at_idx
    ON tenant_template.auth_sessions (expires_at);
