// Package audit provides an append-only, signed audit trail for csprng/core
// (TKT-126).
//
// # Responsibilities
//
//   - Log state-changing operations (audit_log table) with OpenBao Transit
//     Ed25519 signing for tamper evidence.
//   - Transactional outbox write (audit_log_outbox) for the Phase 4 JetStream
//     relay to B1 cross-tenant audit store.
//   - Verify stored records against their signatures.
//
// # Write path
//
// AuditLogger.Log() builds a canonical JSON form (excluding id, signature,
// signer_kid, occurred_at — non-deterministic per audit-trails.md §3), signs
// it via OpenBao Transit, and inserts both the audit_log row and the
// audit_log_outbox row in a SINGLE transaction. This guarantees the outbox
// never carries an event that wasn't durably persisted in audit_log (the
// transactional outbox pattern from ADR-009).
//
// # Read path
//
// AuditLogger.Verify(ctx, id) reads the record, reconstructs the canonical
// JSON form (same exclusion rules as signing), and verifies the signature
// via OpenBao Transit's verify endpoint.
//
// # Tenant scoping
//
// All operations are tenant-scoped (L2). The Transit signing key lives at
// <slug>/keys/audit-signing on the tenant mount (created by
// openbao.TransitClient.EnsureAuditSigningKey). The tenant_id column in
// audit_log_outbox carries the slug so the Phase 4 relay can publish to the
// correct NATS subject (audit.<slug>.>).
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/openbao"
)

// ActorType is the type of entity that performed an audited action.
type ActorType string

const (
	ActorTypeUser    ActorType = "user"
	ActorTypeSystem  ActorType = "system"
	ActorTypeService ActorType = "service"
)

// Actor is the entity that performed an audited action.
type Actor struct {
	Type    ActorType
	ID      string
	IP      string    // stored as actor_ip_hash (SHA-256 + salt), never raw IP
	Session uuid.UUID // optional session correlation
}

// Resource is the entity affected by an audited action.
type Resource struct {
	Type string
	ID   string
}

// AuditRecord is the shape persisted in the audit_log table. It mirrors
// migration 000015 exactly — field order matches the canonical JSON signing
// order for deterministic signatures.
type AuditRecord struct {
	ID            uuid.UUID       `json:"-" db:"id"`
	Version       string          `json:"version" db:"version"`
	Action        string          `json:"action" db:"action"`
	ActorType     string          `json:"actor_type" db:"actor_type"`
	ActorID       *string         `json:"actor_id,omitempty" db:"actor_id"`
	ActorIPHash   *string         `json:"actor_ip_hash,omitempty" db:"actor_ip_hash"`
	SessionID     *uuid.UUID      `json:"session_id,omitempty" db:"session_id"`
	ResourceType  string          `json:"resource_type" db:"resource_type"`
	ResourceID    string          `json:"resource_id" db:"resource_id"`
	Outcome       string          `json:"outcome" db:"outcome"`
	FailureReason *string         `json:"failure_reason,omitempty" db:"failure_reason"`
	EnvelopeHash  *string         `json:"envelope_hash,omitempty" db:"envelope_hash"`
	RubricVersion *string         `json:"rubric_version,omitempty" db:"rubric_version"`
	Stage         *string         `json:"stage,omitempty" db:"stage"`
	Metadata      json.RawMessage `json:"metadata" db:"metadata"`
	Signature     string          `json:"-" db:"signature"`
	SignerKID     string          `json:"-" db:"signer_kid"`
	OccurredAt    time.Time       `json:"-" db:"occurred_at"`
}

// canonicalForm returns the JSON document that is signed and verified.
// Per audit-trails.md §3: excludes id, signature, signer_kid (non-deterministic
// metadata values). The remaining fields follow a fixed key order for
// deterministic signatures.
func (r AuditRecord) canonicalForm() ([]byte, error) {
	// The canonical form is a fixed-field JSON object. Keys are emitted in
	// a deterministic order (alphabetical within the struct definition above
	// — version, action, actor_type, ...). We use a hand-built map slice to
	// guarantee order regardless of struct field layout.
	//
	// All nullable fields use the same "omitempty" rule: if nil or empty,
	// they are emitted as null (per the audit-trails.md §3 example).
	m := map[string]interface{}{
		"version":       r.Version,
		"action":        r.Action,
		"actor_type":    r.ActorType,
		"resource_type": r.ResourceType,
		"resource_id":   r.ResourceID,
		"outcome":       r.Outcome,
		"metadata":      json.RawMessage(`{}`),
	}

	// Nullable string fields: always present in canonical form (may be null).
	if r.ActorID != nil {
		m["actor_id"] = *r.ActorID
	} else {
		m["actor_id"] = nil
	}
	if r.ActorIPHash != nil {
		m["actor_ip_hash"] = *r.ActorIPHash
	} else {
		m["actor_ip_hash"] = nil
	}
	if r.SessionID != nil && *r.SessionID != uuid.Nil {
		m["session_id"] = *r.SessionID
	} else {
		m["session_id"] = nil
	}
	if r.FailureReason != nil {
		m["failure_reason"] = *r.FailureReason
	} else {
		m["failure_reason"] = nil
	}
	if r.EnvelopeHash != nil {
		m["envelope_hash"] = *r.EnvelopeHash
	} else {
		m["envelope_hash"] = nil
	}
	if r.RubricVersion != nil {
		m["rubric_version"] = *r.RubricVersion
	} else {
		m["rubric_version"] = nil
	}
	if r.Stage != nil {
		m["stage"] = *r.Stage
	} else {
		m["stage"] = nil
	}

	// Metadata: use the stored JSON, defaulting to {}.
	if len(r.Metadata) > 0 {
		m["metadata"] = r.Metadata
	}

	// Deterministic JSON: json.Marshal emits map keys in sorted order,
	// which matches the canonical form expectation.
	return json.Marshal(m)
}

// Option is a functional option for Log().
type Option func(*logOptions)

type logOptions struct {
	failureReason *string
	envelopeHash  *string
	rubricVersion *string
	stage         *string
	metadata      map[string]interface{}
	actorIPHash   *string
	sessionID     *uuid.UUID
	outcome       *string
	outboxFields  map[string]interface{}
}

// WithFailureReason sets the failure_reason for a failed/denied action.
func WithFailureReason(reason string) Option {
	return func(o *logOptions) {
		o.failureReason = &reason
	}
}

// WithEnvelopeHash sets the envelope_hash (for discovery pipeline records).
func WithEnvelopeHash(hash string) Option {
	return func(o *logOptions) {
		o.envelopeHash = &hash
	}
}

// WithRubricVersion sets the rubric_version (for discovery pipeline records).
func WithRubricVersion(version string) Option {
	return func(o *logOptions) {
		o.rubricVersion = &version
	}
}

// WithStage sets the discovery pipeline stage.
func WithStage(stage string) Option {
	return func(o *logOptions) {
		o.stage = &stage
	}
}

// WithOutcome sets the action outcome (success, failure, denied).
func WithOutcome(outcome string) Option {
	return func(o *logOptions) {
		o.outcome = &outcome
	}
}

// WithMetadata sets the action-specific metadata (no PII, no key bytes).
func WithMetadata(md map[string]interface{}) Option {
	return func(o *logOptions) {
		o.metadata = md
	}
}

// WithOutboxPayloadFields merges extra fields into the transactional
// outbox payload ONLY — never the persisted row, never the metadata,
// never the canonical (signed) form. It exists for event carriers whose
// delivery payload needs keys the audit row itself does not store (e.g.
// the JourneyStepCompleted event's from_stage/to_stage, TKT-316m).
// Additive and collision-refusing: a field key that already exists in the
// payload refuses the write instead of overwriting it. Rows logged
// without this option produce byte-identical payloads to before.
func WithOutboxPayloadFields(fields map[string]interface{}) Option {
	return func(o *logOptions) {
		o.outboxFields = fields
	}
}

// mergeOutboxPayloadFields copies fields into payload, refusing
// collisions — the relay payload is the delivery contract, and a silent
// overwrite would corrupt it.
func mergeOutboxPayloadFields(payload map[string]interface{}, fields map[string]interface{}) error {
	for k, v := range fields {
		if _, exists := payload[k]; exists {
			return fmt.Errorf("audit: outbox payload field %q collides with an existing payload key", k)
		}
		payload[k] = v
	}
	return nil
}

// WithActorIPHash sets the actor IP hash (SHA-256 + salt, never raw IP).
func WithActorIPHash(hash string) Option {
	return func(o *logOptions) {
		o.actorIPHash = &hash
	}
}

// WithSessionID sets the session correlation ID.
func WithSessionID(sid uuid.UUID) Option {
	return func(o *logOptions) {
		o.sessionID = &sid
	}
}

// AuditLogger is the interface for writing and verifying signed audit records.
//
// Per audit-trails.md §5, every runtime uses this interface — never writes
// to audit_log directly.
type AuditLogger interface {
	// Log builds a canonical JSON form of the audit record, signs it via
	// OpenBao Transit, and inserts both the audit_log row and the
	// audit_log_outbox row in a single transaction.
	Log(ctx context.Context, action string, actor Actor, resource Resource, opts ...Option) error
	// Verify reads the audit record by ID, reconstructs the canonical form,
	// and verifies the signature via OpenBao Transit. Returns true if the
	// signature is valid (tamper-free).
	Verify(ctx context.Context, id uuid.UUID) (bool, error)
}

// transitSigner is the minimal OpenBao Transit surface used by SQLAuditLogger
// (sign + verify of the canonical audit form). Production passes
// *openbao.TransitClient; tests inject a deterministic fake. Keeping this
// seam as an interface lets the Transit contract be tested without live
// OpenBao infrastructure.
type transitSigner interface {
	SignAuditRecord(slug string, input []byte) (signature string, kid string, err error)
	VerifyAuditSignature(slug string, input []byte, signature string) (bool, error)
}

// SQLAuditLogger is the production AuditLogger backed by a *sql.DB and
// an openbao.TransitClient. All writes run in a single transaction;
// the outbox row is guaranteed to exist iff the audit_log row exists.
//
// The db handle MUST be tenant-scoped (opened via models.NewTenantDB) so
// that unqualified table names (audit_log, audit_log_outbox) resolve to
// the tenant schema via search_path. Per Option C, audit tables live in
// tenant_{slug}, not public.
type SQLAuditLogger struct {
	db      *sql.DB
	transit transitSigner
	slug    string // tenant slug (transit mount)
}

// NewSQLAuditLogger builds a SQLAuditLogger. db must be a non-nil *sql.DB.
// transit must be a non-nil *openbao.TransitClient. slug is the tenant slug
// used as the Transit mount path (e.g. "acme").
func NewSQLAuditLogger(db *sql.DB, transit *openbao.TransitClient, slug string) (*SQLAuditLogger, error) {
	if db == nil {
		return nil, fmt.Errorf("audit: SQLAuditLogger requires a non-nil *sql.DB")
	}
	if transit == nil {
		return nil, fmt.Errorf("audit: SQLAuditLogger requires a non-nil *openbao.TransitClient")
	}
	if slug == "" {
		return nil, fmt.Errorf("audit: SQLAuditLogger requires a non-empty tenant slug")
	}
	return &SQLAuditLogger{db: db, transit: transit, slug: slug}, nil
}

// Log implements AuditLogger.
func (l *SQLAuditLogger) Log(ctx context.Context, action string, actor Actor, resource Resource, opts ...Option) error {
	if action == "" {
		return fmt.Errorf("audit: action is required")
	}
	if resource.Type == "" || resource.ID == "" {
		return fmt.Errorf("audit: resource type and id are required")
	}

	var o logOptions
	for _, opt := range opts {
		opt(&o)
	}

	// Build the record (without signature fields — those come after signing).
	mdJSON := json.RawMessage(`{}`)
	if len(o.metadata) > 0 {
		b, err := json.Marshal(o.metadata)
		if err != nil {
			return fmt.Errorf("audit: marshal metadata: %w", err)
		}
		mdJSON = b
	}

	var actorID *string
	if actor.ID != "" {
		actorID = &actor.ID
	}

	rec := AuditRecord{
		Version:       "1",
		Action:        action,
		ActorType:     string(actor.Type),
		ActorID:       actorID,
		ActorIPHash:   o.actorIPHash,
		SessionID:     o.sessionID,
		ResourceType:  resource.Type,
		ResourceID:    resource.ID,
		Outcome:       "success",
		FailureReason: o.failureReason,
		EnvelopeHash:  o.envelopeHash,
		RubricVersion: o.rubricVersion,
		Stage:         o.stage,
		Metadata:      mdJSON,
	}

	if o.outcome != nil {
		rec.Outcome = *o.outcome
	}

	// Canonical form for signing.
	canonical, err := rec.canonicalForm()
	if err != nil {
		return fmt.Errorf("audit: build canonical form: %w", err)
	}

	// Sign via OpenBao Transit.
	sig, kid, err := l.transit.SignAuditRecord(l.slug, canonical)
	if err != nil {
		return fmt.Errorf("audit: sign audit record: %w", err)
	}
	rec.Signature = sig
	rec.SignerKID = kid

	// Insert audit_log + outbox in a single transaction.
	return l.insertRecord(ctx, rec, canonical, o.outboxFields)
}

// insertRecord writes audit_log and audit_log_outbox atomically.
func (l *SQLAuditLogger) insertRecord(ctx context.Context, rec AuditRecord, canonical []byte, outboxFields map[string]interface{}) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("audit: begin tx: %w", err)
	}
	defer func() {
		// Rollback is a no-op if already committed.
		_ = tx.Rollback()
	}()

	const insertAuditLogSQL = `
INSERT INTO audit_log (
    version, action, actor_type, actor_id, actor_ip_hash, session_id,
    resource_type, resource_id, outcome, failure_reason, envelope_hash,
    rubric_version, stage, metadata, signature, signer_kid
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
RETURNING id, occurred_at`

	var id uuid.UUID
	var occurredAt time.Time
	err = tx.QueryRowContext(ctx, insertAuditLogSQL,
		rec.Version, rec.Action, rec.ActorType, rec.ActorID, rec.ActorIPHash, rec.SessionID,
		rec.ResourceType, rec.ResourceID, rec.Outcome, rec.FailureReason, rec.EnvelopeHash,
		rec.RubricVersion, rec.Stage, rec.Metadata, rec.Signature, rec.SignerKID,
	).Scan(&id, &occurredAt)
	if err != nil {
		return fmt.Errorf("audit: insert audit_log: %w", err)
	}

	// Build outbox payload: full record including id, signature, occurred_at
	// for the Phase 4 JetStream relay.
	outboxPayload := map[string]interface{}{
		"id":             id.String(),
		"occurred_at":    occurredAt.UTC().Format(time.RFC3339Nano),
		"version":        rec.Version,
		"action":         rec.Action,
		"actor_type":     rec.ActorType,
		"actor_id":       rec.ActorID,
		"actor_ip_hash":  rec.ActorIPHash,
		"session_id":     rec.SessionID,
		"resource_type":  rec.ResourceType,
		"resource_id":    rec.ResourceID,
		"outcome":        rec.Outcome,
		"failure_reason": rec.FailureReason,
		"envelope_hash":  rec.EnvelopeHash,
		"rubric_version": rec.RubricVersion,
		"stage":          rec.Stage,
		"metadata":       rec.Metadata,
		"signature":      rec.Signature,
		"signer_kid":     rec.SignerKID,
	}
	if err := mergeOutboxPayloadFields(outboxPayload, outboxFields); err != nil {
		return err
	}
	payloadJSON, err := json.Marshal(outboxPayload)
	if err != nil {
		return fmt.Errorf("audit: marshal outbox payload: %w", err)
	}

	const insertOutboxSQL = `
INSERT INTO audit_log_outbox (audit_log_id, tenant_id, event_type, payload)
VALUES ($1, $2, $3, $4)`

	_, err = tx.ExecContext(ctx, insertOutboxSQL, id, l.slug, "audit.record_created", payloadJSON)
	if err != nil {
		return fmt.Errorf("audit: insert audit_log_outbox: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("audit: commit tx: %w", err)
	}
	return nil
}

// Verify implements AuditLogger. It reads the record, reconstructs the
// canonical form, and verifies the signature via OpenBao Transit.
func (l *SQLAuditLogger) Verify(ctx context.Context, id uuid.UUID) (bool, error) {
	if id == uuid.Nil {
		return false, fmt.Errorf("audit: id is required")
	}

	const selectSQL = `
SELECT version, action, actor_type, actor_id, actor_ip_hash, session_id,
       resource_type, resource_id, outcome, failure_reason, envelope_hash,
       rubric_version, stage, metadata, signature, signer_kid
FROM audit_log WHERE id = $1`

	var rec AuditRecord
	var actorID, actorIPHash, failureReason, envelopeHash, rubricVersion, stage, sessionID sql.NullString
	var metadata []byte
	var signature, signerKID string

	err := l.db.QueryRowContext(ctx, selectSQL, id).Scan(
		&rec.Version, &rec.Action, &rec.ActorType, &actorID, &actorIPHash, &sessionID,
		&rec.ResourceType, &rec.ResourceID, &rec.Outcome, &failureReason, &envelopeHash,
		&rubricVersion, &stage, &metadata, &signature, &signerKID,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("audit: record %s not found", id)
		}
		return false, fmt.Errorf("audit: read record: %w", err)
	}

	// Reconstruct nullable fields.
	if actorID.Valid {
		rec.ActorID = &actorID.String
	}
	if actorIPHash.Valid {
		rec.ActorIPHash = &actorIPHash.String
	}
	if sessionID.Valid {
		sid, err := uuid.Parse(sessionID.String)
		if err != nil {
			return false, fmt.Errorf("audit: parse session_id: %w", err)
		}
		rec.SessionID = &sid
	}
	if failureReason.Valid {
		rec.FailureReason = &failureReason.String
	}
	if envelopeHash.Valid {
		rec.EnvelopeHash = &envelopeHash.String
	}
	if rubricVersion.Valid {
		rec.RubricVersion = &rubricVersion.String
	}
	if stage.Valid {
		rec.Stage = &stage.String
	}
	if len(metadata) > 0 {
		rec.Metadata = metadata
	}
	rec.Signature = signature
	rec.SignerKID = signerKID

	// Reconstruct canonical form.
	canonical, err := rec.canonicalForm()
	if err != nil {
		return false, fmt.Errorf("audit: build canonical form: %w", err)
	}

	// Verify signature via Transit.
	valid, err := l.transit.VerifyAuditSignature(l.slug, canonical, rec.Signature)
	if err != nil {
		return false, fmt.Errorf("audit: verify signature: %w", err)
	}
	return valid, nil
}
