package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Recording consent interim (TKT-180, ADR-001 exception (c) conditions,
// ADR-026 §4 bounds).
//
// RecordingArtifact is tenant.recording_artifacts — the smallest
// enforceable consent contract for the 24h default-deny interim: one
// consent record per (session, participant) carrying the consent_status
// the future playback/distribution path must gate on. It deliberately
// stores NO ciphertext, NO wrapped key blobs, and NO SeaweedFS object
// refs: the interim owns consent state only (writer + CHECK +
// transitions); the artifact/metadata/key tables land with the full
// lifecycle (deleter/tombstone/reconciler) that TKT-180 tracks after
// the interim.
//
// Tenant scope notes (binding):
//   - NO tenant_id column (rbac-rls.md §3.3 — the schema is the
//     boundary; TestTenantTableHasNoTenantIDColumn enforces it). The
//     session-recording.md §5.4 sketch carries tenant_id/org_id; both
//     are dropped here per the schema test and the TKT-142 (b)
//     no-org_id precedent.
//   - SessionID is UUID (TKT-148 closed entity-key ruling — sessions.id
//     is UUID). The reference is logical, no FK (repo precedent: the
//     reviewed template carries no REFERENCES clauses).
//   - ParticipantSub is the tenant-local `sub` (opaque per-enrollment
//     identifier, ADR-026 §6) — never a global user id or email, which
//     would correlate tenancies at rest.
//
// Lifecycle: pending → granted|declined|withdrawn, granted → withdrawn.
// ConsentExpiresAt = prompt time + 24h; a pending row at/past expiry is
// declined (default-deny), and withdrawn/declined/unknown never allow
// playback. Enforcement lives in internal/recordingconsent (DB-clock
// CAS writer + deny-by-default gate); this file owns the stored shape
// plus the CHECK/index single source below.
//
// Insert order (TKT-180 interim, security finding F1): duplicate
// (session_id, participant_sub) pairs are legal by design and
// CreatePrompt carries no idempotency key, so the playback gate needs a
// TOTAL order over the pair. created_at cannot provide one — it defaults
// to now(), the TRANSACTION timestamp, so two prompts written in one
// transaction tie exactly and a tied {granted, declined} pair resolved
// by created_at alone could return the granted row and allow playback.
// ConsentSeq is the DB-owned per-insert sequence (BIGSERIAL → an
// implicit table-owned sequence, one per schema) that orders them
// instead: it is strictly increasing per INSERT, never ties, never
// regresses on a clock step, and never carries caller time. It is
// declared UNIQUE so a duplicate value is rejected by the database
// rather than being resolvable only by luck; the gate additionally
// fails closed if a duplicate ever appears (see
// recordingconsent.AuthorizePlayback). Additive migration 000023 lands
// the same column on tenant_template.
type RecordingArtifact struct {
	bun.BaseModel `bun:"table:recording_artifacts"`

	ID               uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	SessionID        uuid.UUID  `bun:"session_id,notnull,type:uuid"`
	ParticipantSub   string     `bun:"participant_sub,notnull,type:text"`
	ConsentStatus    string     `bun:"consent_status,notnull,default:'pending',type:text"`
	ConsentedAt      *time.Time `bun:"consented_at,nullzero"`
	ConsentExpiresAt time.Time  `bun:"consent_expires_at,notnull"`
	CreatedAt        time.Time  `bun:"created_at,notnull,default:now()"`
	UpdatedAt        time.Time  `bun:"updated_at,notnull,default:now()"`
	// ConsentSeq is the insert-order key, NOT a caller-supplied value:
	// `autoincrement` renders BIGSERIAL (Postgres creates and owns the
	// sequence) and `unique` renders a UNIQUE constraint, so the writer
	// omits the column on insert and the database assigns the next
	// value. No `type:` tag on purpose — a user SQL type would override
	// the discovered BIGINT and suppress Bun's serial rendering, leaving
	// the column with no sequence default. Declared last so the model
	// column order matches the physical order the 000023 ADD COLUMN
	// produces.
	ConsentSeq int64 `bun:"consent_seq,notnull,autoincrement,unique"`
}

// Recording consent statuses. The CHECK constraint below is the stored
// enforcement; these constants are the Go-side vocabulary so writers
// and gates cannot misquote it.
const (
	RecordingConsentPending   = "pending"
	RecordingConsentGranted   = "granted"
	RecordingConsentDeclined  = "declined"
	RecordingConsentWithdrawn = "withdrawn"
)

// RecordingConsentStatuses lists every legal consent_status value. The
// CHECK expression is derived from this list in words (SQL cannot read
// Go), and recording_consent_test.go pins the migration SQL carries
// exactly these four spellings.
var RecordingConsentStatuses = []string{
	RecordingConsentPending,
	RecordingConsentGranted,
	RecordingConsentDeclined,
	RecordingConsentWithdrawn,
}

// RecordingConsentChecks is the single source for the consent_status
// CHECK (TKT-149 TableCheck mechanism: consumed by the 000022
// migration SQL and by EnsureTenantSchema; pinned by parity tests on
// both sides).
var RecordingConsentChecks = []TableCheck{
	{
		Table: "recording_artifacts",
		Name:  "recording_artifacts_consent_status_chk",
		Expr:  "consent_status IN ('pending', 'granted', 'declined', 'withdrawn')",
	},
}

// RecordingConsentIndexes is the single source for the interim's
// secondary indexes:
//   - (session_id, participant_sub): the playback gate lookup
//     (AuthorizePlayback selects the latest row for one pair).
//   - (consent_status, consent_expires_at): the timeout sweeper
//     (pending rows at/past expiry flip to declined).
var RecordingConsentIndexes = []TableIndex{
	{Table: "recording_artifacts", Name: "recording_artifacts_session_participant_idx", Columns: "(session_id, participant_sub)"},
	{Table: "recording_artifacts", Name: "recording_artifacts_consent_expires_idx", Columns: "(consent_status, consent_expires_at)"},
}
