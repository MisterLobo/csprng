-- 000071_auth_session_dedup — TKT-416b / ADR-017b D4: the durable dedup-key
-- ledger behind the Core-only session revocation store. One row per ruled
-- key: revoked:<sid> or refreshed:<jti>. The tenant schema is the isolation
-- boundary, so this table carries no row-level tenant discriminator.
--
-- GENERATED (migration-policy §1 Go-first chain): transcribed from the
-- registered Go struct in apps/core/internal/models/auth_session_dedup.go
-- (TenantModels() registration in apps/core/internal/models/tenant.go).
-- A throwaway render probe ran
--   ddlparity.FromBun(db, (*models.AuthSessionDedup)(nil))
-- against the registered model on 2026-11-29, emitting normalized columns:
--   key         text         NOT NULL  PRIMARY KEY
--   recorded_at timestamptz  NOT NULL  DEFAULT now()
-- The probe was deleted after the run — never staged.
--
-- DISCLOSED TRANSCRIPTION EDITS (the only deviations from Bun's raw output):
--   (1) the table is qualified `tenant_template.` (000020/000070 precedent);
--   (2) IF NOT EXISTS added (migration-policy §3 idempotency);
--   (3) quoted identifiers unquoted and base types uppercased to the file
--       convention (`text`→TEXT, `timestamptz`→TIMESTAMPTZ — byte-identical
--       types, formatting only).
-- Column names, nullability, defaults and PK membership are byte-identical
-- to the rendered model.
--
-- WHY: the ruled revocation event carries an opaque sid but no `sub`, and
-- this child does not write the auth_sessions row itself; a zero-row UPDATE
-- on that table would silently drop a revoke. A keyed durable ledger gives
-- the error-deny store and the verified tenant write a real home with one
-- primary-key lookup, and keeps opaque keys only — never a token, subject,
-- IP, user agent or tenant identifier.

CREATE TABLE IF NOT EXISTS tenant_template.auth_session_dedup (
    key TEXT NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (key)
);
