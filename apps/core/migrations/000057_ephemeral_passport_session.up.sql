-- 000057_ephemeral_passport_session — TKT-316o: the durable, walk-bound
-- first-admin passport substrate (three objects, one pair).
--
--   tenant_template.first_admin_passports         — the durable passport
--                                                   record (ADR-004b
--                                                   2026-11-16 amendments:
--                                                   resumable while valid;
--                                                   invalidated at /complete
--                                                   via the D3 carrier;
--                                                   2026-11-18 user ruling
--                                                   M-Record-Side: Postgres,
--                                                   Go-first chain)
--   tenant_template.first_admin_passport_invites  — the successor-invite
--                                                   binding (ADR-004b
--                                                   resume-semantics
--                                                   amendment: re-opening
--                                                   an already-consumed
--                                                   invite may answer
--                                                   "session in progress —
--                                                   resume" while validity
--                                                   holds; every bound
--                                                   invite's hash rides
--                                                   this table)
--   tenant_template.walk_positions                — the per-passport
--                                                   furthest-step carrier
--                                                   (M-Walk-Position ruling
--                                                   2026-11-18: a tenant-
--                                                   schema row; the closed
--                                                   walk vocabulary rides a
--                                                   DDL CHECK)
--
-- WHY (migration-policy §1 — migrations carry a production-only purpose):
-- production needs a durable record of the ephemeral first-admin session so
-- the onboarding walk survives restarts, resumes at the furthest saved
-- step while the passport is valid, and dies at `/complete` — none of
-- which the in-memory 30-minute AdminSessionStore record can express (it
-- dies to lunch and to restart). This migration creates the substrate
-- only: no code populates these tables outside the accept ceremony, the
-- wizard-render refresh seam, and the /complete invalidation seam; it
-- calls no external service, reads no vault, and mints no artefact of any
-- class. Tenancy is the schema (architecture.md:93; ADR-004:26): no
-- tenant_id column on any of the three tables (models_test.go:72), no SQL
-- FKs (every relation is logical, house pattern), NO RLS policies (the
-- schema is the boundary — the 000025 posture; FORCE RLS was rejected as
-- default-deny/placebo on tenant carriers at ADR-041f D10 row 1, still
-- rejected here), and NO REVOKE (the 000025 identity-tables posture —
-- PUBLIC never holds privileges on a new table and the schema is the
-- access boundary; the price_changes REVOKE stays specific to that
-- append-only, value-free law carrier and is deliberately NOT copied
-- here).
--
-- Go-first chain (migration-policy §1): the Bun models
-- (models.FirstAdminPassport / models.FirstAdminPassportInvite /
-- models.WalkPosition in apps/core/internal/models/first_admin_passport_bun.go,
-- registered in TenantModels() in the same commit — PublicModels() stays
-- 17) land in THIS commit as the same atomic change. `cmd/migrate` exposes
-- only up/down/fresh/status/one/up-to (measured at 000052) — no `diff`
-- subcommand exists; the DDL below is the hand-reviewed twin of the
-- models, transcribed from Bun's own schema renderer (bun v1.2.18,
-- db.NewCreateTable().Model(...).IfNotExists().String(), run once
-- 2026-11-18 against the registered models and deleted after the run —
-- never staged). The transcription edits, all mechanical, disclosed here:
--   (1) tenant tables qualified `tenant_template.` (000020/000047
--       precedent: bare `tenant_template`, three-part names rejected by
--       Postgres);
--   (2) quoted identifiers unquoted and one column per line
--       (000035/000042 precedent);
--   (3) base types uppercased to the file convention
--       (output bytes identical to the renderer, formatting only);
--   (4) Bun's anonymous UNIQUE ("invite_token_hash") is given its
--       conventional generated name as a named CONSTRAINT
--       (000016/000047 precedent — the ddlparity parser only accepts the
--       CONSTRAINT-prefixed table-constraint form); the composite invites
--       key rides the composite PRIMARY KEY (models.MintDedupLedger
--       precedent);
--   (5) hand-added, NOT Bun-renderable, mandated by the pinned shape:
--       the CHECK on walk_positions.step (the closed TKT-371 walk
--       vocabulary, market_template CHECK posture), the CHECK on
--       walk_positions.furthest_step_index >= 0, the COMMENT ON TABLE
--       notes, the CREATE SCHEMA IF NOT EXISTS tenant_template
--       declaration (idempotent; the full chain owns the schema since
--       000001_init, and this pair applies cleanly onto an empty venue),
--       and the two non-PK indexes below.
-- Column names, nullability, defaults, and PK/UNIQUE membership are
-- byte-identical to Bun's output except the disclosed additions.
--
-- Dedup posture (AC1c / succession AC5a-c): at most one LIVE passport per
-- (schema, invitee_email) exists. The guarantee is enforced at the seam —
-- the mint runs inside one transaction holding pg_advisory_xact_lock on
-- (schema, invitee_email) and re-checks liveness inside the lock before
-- INSERT. A partial UNIQUE index (WHERE invalidated_at IS NULL) was
-- considered and REJECTED: Bun/EnsureTenantSchema cannot express it from
-- struct tags (it would live only in the migration, forking the
-- template/runtime shapes), and two partial-index races lose to the
-- advisory lock's serialization with zero DDL beyond this pair.
--
-- TTL semantics (M-Refresh-Binding ruling 2026-11-18, verbatim: EVERY
-- authentic wizard page render refreshes the passport TTL — sliding):
-- lifetime_seconds snapshots the mint-time TTL (the invite's own
-- expires_at − created_at span) so the refresh seam can extend
-- expires_at = now() + lifetime_seconds on every authentic render.
-- expiry is AUTHORITATIVE AT READ everywhere: liveness is
-- (invalidated_at IS NULL AND expires_at > now()) at the moment of every
-- read; no cached or mirrored expiry is ever an admission input.
--
-- No row is ever created outside the accept ceremony (rule: first_admin
-- accepts only, stage ∈ {wizard_in_progress, provisioning}); no plaintext
-- invite token ever rides any of the three tables (base64url-no-pad
-- SHA-256 hashes only, AdminAcceptDenial.HashToken shape); invitee_email
-- is the invite's bound, normalized email — tenant business data, never
-- logged, never rendered.
--
-- Rollback: .down.sql drops the three objects IF EXISTS, child tables
-- first. Passport rows carry the walk's only durable state: dropping this
-- substrate discards in-flight first-admin walks (every live passport
-- refuses everywhere, fail-closed, which is safe but user-visible) — if
-- any tenant schema has materialized the tables with rows, STOP and
-- escalate before dropping; the per-tenant copies are EnsureTenantSchema's
-- runtime shape and are not dropped by this migration.

CREATE SCHEMA IF NOT EXISTS tenant_template;

CREATE TABLE IF NOT EXISTS tenant_template.first_admin_passports (
    id                UUID NOT NULL DEFAULT gen_random_uuid(),
    invite_token_hash TEXT NOT NULL,               -- the minting invite's hash (base64url-no-pad SHA-256); reachability key for the resume seam; UNIQUE: one bound minting invite per passport, ever
    invitee_email     TEXT NOT NULL,               -- the invite's bound, normalized email (trimmed, lowercased); tenant business data; the dedup key (one LIVE passport per schema+invitee)
    role              TEXT NOT NULL,               -- the bound role at accept (B2 first-admin seat: b2.org_admin); closed set enforced at the seam
    tenant_slug       TEXT NOT NULL,               -- the owning tenant's slug (and its tenant_{slug} schema name); logical, never a schema-derivation input that trusts unvalidated text
    created_via       TEXT NOT NULL,               -- closed set {'first_admin_accept'}; seam-enforced (no DDL CHECK — the 000050 posture)
    lifetime_seconds  INTEGER NOT NULL,            -- the mint-time TTL snapshot (invite expires_at − created_at); the sliding refresh sets expires_at = now() + lifetime_seconds
    expires_at        TIMESTAMPTZ NOT NULL,        -- authoritative at every read: liveness is (invalidated_at IS NULL AND expires_at > now())
    refreshed_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_accessed_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    invalidated_at    TIMESTAMPTZ,                 -- NULL while live; set by the D3 invalidation seam at /complete ('completed') or operator revocation ('revoked')
    invalidated_reason TEXT,                       -- closed set {'completed','revoked'}; seam-enforced; NULL exactly when invalidated_at IS NULL
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT first_admin_passports_invite_token_hash_key UNIQUE (invite_token_hash)
);

COMMENT ON TABLE tenant_template.first_admin_passports IS
    'durable walk-bound first-admin passport record (TKT-316o, ADR-004b 2026-11-16 amendments): exists only inside the D1 admittance window; invalidated at /complete via the D3 carrier; no plaintext invite token ever rides this table (hashes only)';

CREATE TABLE IF NOT EXISTS tenant_template.first_admin_passport_invites (
    passport_id       UUID NOT NULL,                -- logical ref to first_admin_passports.id (no SQL FK — house pattern)
    invite_token_hash TEXT NOT NULL,                -- one row per bound invite hash (the minting hash, mirrored at mint, plus every successor hash bound at a dedup join); base64url-no-pad SHA-256
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (passport_id, invite_token_hash)
);

COMMENT ON TABLE tenant_template.first_admin_passport_invites IS
    'successor-invite binding for a live first-admin passport (TKT-316o, ADR-004b resume-semantics amendment): every bound invite hash maps to exactly one passport; resume-by-token-hash reads this table; hashes only, never a token; rows die with the passport at /complete';

CREATE TABLE IF NOT EXISTS tenant_template.walk_positions (
    passport_id         UUID NOT NULL,              -- logical ref to first_admin_passports.id (1:1); NOT NULL, PRIMARY KEY — a passport has exactly one walk position
    furthest_step_index INTEGER NOT NULL,           -- monotone max over authentic renders; never regresses; 1-based index into FirstAdminPassportWalkSteps
    step                TEXT NOT NULL CHECK (step IN (
                            'welcome','payment','organization','team','billing','fees',
                            'market-catalog','add-ons','cart-preview','identity','branding',
                            'certifications','public-directory','integrations','consent',
                            'settings','complete')),   -- the closed TKT-371 walk vocabulary (welcome before payment; dashboard is outside the family — never a position)
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (passport_id),
    CONSTRAINT walk_positions_furthest_step_index_check CHECK (furthest_step_index >= 0)
);

COMMENT ON TABLE tenant_template.walk_positions IS
    'per-passport furthest-step walk-position carrier (TKT-316o; M-Walk-Position ruling 2026-11-18): written only by the wizard-render refresh seam, forward-only (monotone max); read by the resume seam to route to the furthest saved step; destroyed with the passport at /complete';

-- Hot-path lookups: the resume seam resolves a presented token hash by the
-- invites table (passport_id join); the dedup mint re-checks liveness by
-- (invitee_email); both are per-accept and per-resume-page-load, not
-- per-request-render.
CREATE INDEX IF NOT EXISTS first_admin_passports_invitee_email_idx
    ON tenant_template.first_admin_passports (invitee_email);
CREATE INDEX IF NOT EXISTS first_admin_passport_invites_passport_id_idx
    ON tenant_template.first_admin_passport_invites (passport_id);
