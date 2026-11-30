// PlatformAuditLogger writes signed audit records to public.platform_audit_log
// using the platform-level Transit signing key (transit/keys/platform-audit-signing).
//
// This logger resolves the chicken-and-egg problem in the tenant journey:
// CreateTenant/Complete/Retry emit audit events BEFORE the tenant_{slug}
// schema exists, so a tenant-scoped AuditLogger (which needs
// tenant_{slug}.audit_log) would fail with "schema does not exist". The
// platform audit table lives in public and accepts a nullable tenant_id,
// so lifecycle events can be recorded immediately.
//
// The platform audit table uses the transactional outbox pattern (ADR-009):
// both platform_audit_log AND platform_audit_log_outbox are written in
// the same transaction. The JetStream relay polls the platform outbox AND
// tenant outboxes, publishing platform events to subject audit.platform.>
// (distinct from audit.<slug>.>). The B1 store consumes both subjects,
// making platform lifecycle events visible in the cross-tenant store.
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

// PlatformAuditLogger is the production AuditLogger backed by a *sql.DB
// and an openbao.TransitClient for platform-level signing. It writes to
// public.platform_audit_log (NOT tenant-scoped) and the corresponding
// platform_audit_log_outbox in a single transaction.
//
// The db handle MUST be the server-level (public schema) connection so
// that unqualified references to platform_audit_log and
// platform_audit_log_outbox resolve correctly.
//
// Signing uses the platform Transit mount (transit/keys/platform-audit-signing),
// not the per-tenant audit-signing key. This keeps platform lifecycle events
// cryptographically separate from tenant domain events.
type PlatformAuditLogger struct {
	db      *sql.DB
	transit *openbao.TransitClient
}

// NewPlatformAuditLogger builds a PlatformAuditLogger. db must be a non-nil
// *sql.DB. transit must be a non-nil *openbao.TransitClient.
func NewPlatformAuditLogger(db *sql.DB, transit *openbao.TransitClient) (*PlatformAuditLogger, error) {
	if db == nil {
		return nil, fmt.Errorf("audit: PlatformAuditLogger requires a non-nil *sql.DB")
	}
	if transit == nil {
		return nil, fmt.Errorf("audit: PlatformAuditLogger requires a non-nil *openbao.TransitClient")
	}
	return &PlatformAuditLogger{db: db, transit: transit}, nil
}

// Log implements AuditLogger. It builds the canonical form, signs via the
// platform Transit key, and inserts into public.platform_audit_log AND
// public.platform_audit_log_outbox in a single transaction.
func (l *PlatformAuditLogger) Log(ctx context.Context, action string, actor Actor, resource Resource, opts ...Option) error {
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

	canonical, err := rec.canonicalForm()
	if err != nil {
		return fmt.Errorf("audit: build canonical form: %w", err)
	}

	// Sign via platform-level Transit key.
	sig, kid, err := l.transit.SignPlatformAuditRecord(canonical)
	if err != nil {
		return fmt.Errorf("audit: sign platform audit record: %w", err)
	}
	rec.Signature = sig
	rec.SignerKID = kid

	return l.insertRecord(ctx, rec, canonical, o.metadata, o.outboxFields)
}

// insertRecord writes to public.platform_audit_log AND
// public.platform_audit_log_outbox atomically (single transaction).
//
// Per ADR-009 (transactional outbox pattern), the outbox row exists IFF
// the audit_log row exists — this guarantees the relay never publishes
// an event that wasn't durably persisted.
func (l *PlatformAuditLogger) insertRecord(ctx context.Context, rec AuditRecord, canonical []byte, rawMeta map[string]interface{}, outboxFields map[string]interface{}) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("audit: begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	const insertSQL = `
INSERT INTO public.platform_audit_log (
    version, action, actor_type, actor_id, actor_ip_hash, session_id,
    resource_type, resource_id, outcome, failure_reason, envelope_hash,
    rubric_version, stage, metadata, signature, signer_kid, tenant_id
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
RETURNING id, occurred_at`

	// Extract tenant_id from metadata if present.
	var tenantID *string
	if rawMeta != nil {
		if tid, ok := rawMeta["tenant_id"].(string); ok && tid != "" {
			tenantID = &tid
		}
	}

	var id uuid.UUID
	var occurredAt time.Time
	err = tx.QueryRowContext(ctx, insertSQL,
		rec.Version, rec.Action, rec.ActorType, rec.ActorID, rec.ActorIPHash, rec.SessionID,
		rec.ResourceType, rec.ResourceID, rec.Outcome, rec.FailureReason, rec.EnvelopeHash,
		rec.RubricVersion, rec.Stage, rec.Metadata, rec.Signature, rec.SignerKID,
		tenantID,
	).Scan(&id, &occurredAt)
	if err != nil {
		return fmt.Errorf("audit: insert platform_audit_log: %w", err)
	}

	// Build outbox payload: full record including id, signature, occurred_at
	// for the JetStream relay to B1 cross-tenant audit store.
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
INSERT INTO public.platform_audit_log_outbox (audit_log_id, tenant_id, event_type, payload)
VALUES ($1, $2, $3, $4)`

	_, err = tx.ExecContext(ctx, insertOutboxSQL, id, tenantID, "audit.record_created", payloadJSON)
	if err != nil {
		return fmt.Errorf("audit: insert platform_audit_log_outbox: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("audit: commit tx: %w", err)
	}
	return nil
}

// Verify implements AuditLogger. It reads the record from
// public.platform_audit_log, reconstructs the canonical form, and verifies
// the signature via the platform Transit key.
func (l *PlatformAuditLogger) Verify(ctx context.Context, id uuid.UUID) (bool, error) {
	if id == uuid.Nil {
		return false, fmt.Errorf("audit: id is required")
	}

	const selectSQL = `
SELECT version, action, actor_type, actor_id, actor_ip_hash, session_id,
       resource_type, resource_id, outcome, failure_reason, envelope_hash,
       rubric_version, stage, metadata, signature, signer_kid
FROM public.platform_audit_log WHERE id = $1`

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
			return false, fmt.Errorf("audit: record %s not found in platform_audit_log", id)
		}
		return false, fmt.Errorf("audit: read platform audit record: %w", err)
	}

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

	canonical, err := rec.canonicalForm()
	if err != nil {
		return false, fmt.Errorf("audit: build canonical form: %w", err)
	}

	valid, err := l.transit.VerifyPlatformAuditSignature(canonical, rec.Signature)
	if err != nil {
		return false, fmt.Errorf("audit: verify platform audit signature: %w", err)
	}
	return valid, nil
}

// compile-time assertion: *PlatformAuditLogger implements AuditLogger.
var _ AuditLogger = (*PlatformAuditLogger)(nil)
