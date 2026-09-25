-- 000022_recording_consent — TKT-180 interim: 24h default-deny
-- consent contract lands in tenant_template (ADR-001 exception (c)
-- conditions, ADR-026 §4 bounds).
--
-- WHY: no recording consent state exists anywhere in the schema (no
-- recording_artifacts table, no consent_status column, no
-- playback/distribution path in Core). Without a stored consent_status
-- with a CHECK plus a writer/transitions owner, the 24h default-deny
-- interim (consent timeout → declined, withdrawn blocks playback) has
-- nothing to enforce against, and TKT-180's first acceptance criterion
-- cannot be met. This migration adds the template copy of the minimal
-- interim contract only — consent state, deadline, and audit
-- timestamps. Ciphertext, wrapped key blobs, object refs, deleter/
-- tombstone/reconciler tables land with the full lifecycle after the
-- interim (out of scope here by design).
--
-- GENERATION (migration-policy §1 Go-first chain): the column list is
-- transcribed from `NewCreateTable` output rendered against the Bun
-- struct in apps/core/internal/models/recording_consent.go
-- (RecordingArtifact) — verified token-for-token (types, NOT NULL,
-- DEFAULTs, PK) on 2026-09-26. The `migrate` binary has no `diff`
-- subcommand (`go run ./cmd/migrate diff` => unknown command, recorded
-- in TKT-154), so there is no machine-diff artifact; the
-- render-and-transcribe step is recorded here instead (same disclosed
-- chain as 000020/000021). The CHECK and CREATE INDEX lines come
-- verbatim from the Go single source (RecordingConsentChecks /
-- RecordingConsentIndexes in the same file) — the parity tests in
-- recording_consent_test.go assert the exact strings.
--
-- SHAPE NOTES (ADR-026 §5 corrections applied at birth):
--   - NO tenant_id column (rbac-rls.md §3.3 — the schema is the
--     boundary; the session-recording.md §5.4 sketch carries tenant_id
--     and fails TestTenantTableHasNoTenantIDColumn on day one).
--   - NO org_id column (TKT-142 decision (b) precedent — org scope joins
--     via providers.org_id; the schema is the boundary).
--   - session_id UUID (TKT-148 closed entity-key ruling — sessions.id is
--     UUID); the reference is logical, no FK (reviewed template carries
--     no REFERENCES clauses).
--   - participant_sub TEXT is the tenant-local `sub` (opaque
--     per-enrollment identifier, ADR-026 §6) — never a global user id
--     or email.
--   - consent_status TEXT NOT NULL DEFAULT 'pending' with the four-state
--     CHECK (pending | granted | declined | withdrawn).
--   - consent_expires_at TIMESTAMPTZ NOT NULL = prompt time + 24h; a
--     pending row at/past expiry is declined (default-deny); the writer
--     enforces expiry on the DB clock (internal/recordingconsent).
--
-- Idempotency: CREATE TABLE IF NOT EXISTS + IF NOT EXISTS on indexes
-- (established 000002/000003/000009 pattern).
--
-- Naming note: the template schema is addressed as bare `tenant_template`
-- (not `public.tenant_template`) — the executable form per the 000020
-- header (three-part names are rejected by Postgres).

CREATE SCHEMA IF NOT EXISTS tenant_template;

-----------------------------------------------------------------------
-- recording_artifacts table (TKT-180 interim consent contract)
-----------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_template.recording_artifacts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id      UUID NOT NULL,
    participant_sub TEXT NOT NULL,
    consent_status  TEXT NOT NULL DEFAULT 'pending',
    consented_at    TIMESTAMPTZ,
    consent_expires_at TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT recording_artifacts_consent_status_chk CHECK (consent_status IN ('pending', 'granted', 'declined', 'withdrawn'))
);

CREATE INDEX IF NOT EXISTS recording_artifacts_session_participant_idx
    ON tenant_template.recording_artifacts (session_id, participant_sub);

CREATE INDEX IF NOT EXISTS recording_artifacts_consent_expires_idx
    ON tenant_template.recording_artifacts (consent_status, consent_expires_at);
