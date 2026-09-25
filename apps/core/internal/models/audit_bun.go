package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// AuditLog is tenant.audit_log — append-only, signed audit trail record.
//
// Per audit-trails.md §3, each record is a signed JSON document. The table
// is tenant-scoped (no tenant_id column — the schema is the boundary, per
// rbac-rls.md §3.3).
//
// The columns mirror TKT-126 schema and docs/architecture/audit-trails.md.
type AuditLog struct {
	bun.BaseModel `bun:"table:audit_log"`

	ID            uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	OccurredAt    time.Time  `bun:"occurred_at,notnull,default:now()"`
	Version       string     `bun:"version,notnull,default:'1',type:text"`
	Action        string     `bun:"action,notnull,type:text"`
	ActorType     string     `bun:"actor_type,notnull,type:text"`
	ActorID       *string    `bun:"actor_id,nullzero,type:text"`
	ActorIPHash   *string    `bun:"actor_ip_hash,nullzero,type:text"`
	SessionID     *uuid.UUID `bun:"session_id,nullzero,type:uuid"`
	ResourceType  string     `bun:"resource_type,notnull,type:text"`
	ResourceID    string     `bun:"resource_id,notnull,type:text"`
	Outcome       string     `bun:"outcome,notnull,type:text"`
	FailureReason *string    `bun:"failure_reason,nullzero,type:text"`
	EnvelopeHash  *string    `bun:"envelope_hash,nullzero,type:text"`
	RubricVersion *string    `bun:"rubric_version,nullzero,type:text"`
	Stage         *string    `bun:"stage,nullzero,type:text"`
	Metadata      []byte     `bun:"metadata,notnull,default:'{}',type:jsonb"`
	Signature     string     `bun:"signature,notnull,type:text"`
	SignerKid     string     `bun:"signer_kid,notnull,type:text"`
}

// AuditLogOutbox is tenant.audit_log_outbox — transactional outbox for
// audit trail → NATS JetStream relay.
//
// The audit write path uses the outbox pattern (ADR-009) to avoid the
// dual-write problem: INSERT INTO audit_log and INSERT INTO outbox in the
// same transaction, then a relay process publishes to JetStream.
type AuditLogOutbox struct {
	bun.BaseModel `bun:"table:audit_log_outbox"`

	ID            uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	AuditLogID    uuid.UUID  `bun:"audit_log_id,notnull,type:uuid"`
	RoutingTenant string     `bun:"tenant_id,notnull,type:text"`
	EventType     string     `bun:"event_type,notnull,default:'audit.record_created',type:text"`
	Payload       []byte     `bun:"payload,notnull,type:jsonb"`
	CreatedAt     time.Time  `bun:"created_at,notnull,default:now()"`
	Processed     bool       `bun:"processed,notnull,default:false"`
	ProcessedAt   *time.Time `bun:"processed_at,nullzero"`
	Attempts      int32      `bun:"attempts,notnull,default:0"`
	LastError     *string    `bun:"last_error,nullzero,type:text"`
}

// Ensure AuditLogOutbox has the unique constraint on AuditLogID via a
// bun:unique tag. Bun renders this inline for pgdialect.
func (AuditLogOutbox) UniqueConstraints() [][]string {
	return [][]string{{"audit_log_id"}}
}
