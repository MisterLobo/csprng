package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PlatformAuditLog is public.platform_audit_log — cross-tenant lifecycle audit
// trail record.
//
// This table lives in the public schema so it can capture tenant lifecycle
// events (creation, provisioning, suspension, deletion) that occur BEFORE
// the tenant_{slug} schema exists. It also serves platform-wide events
// (tenant_id NULL).
//
// Domain events (record access, booking, enrollment) remain in the
// tenant-scoped audit_log once the tenant is provisioned.
//
// The schema mirrors audit_bun.go's AuditLog plus a nullable tenant_id column.
type PlatformAuditLog struct {
	bun.BaseModel `bun:"table:platform_audit_log"`

	ID            uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	OccurredAt    time.Time  `bun:"occurred_at,notnull,default:now()"`
	Version       string     `bun:"version,notnull,default:'1'"`
	Action        string     `bun:"action,notnull"`
	ActorType     string     `bun:"actor_type,notnull"`
	ActorID       *string    `bun:"actor_id,nullzero"`
	ActorIPHash   *string    `bun:"actor_ip_hash,nullzero"`
	SessionID     *uuid.UUID `bun:"session_id,nullzero,type:uuid"`
	ResourceType  string     `bun:"resource_type,notnull"`
	ResourceID    string     `bun:"resource_id,notnull"`
	Outcome       string     `bun:"outcome,notnull"`
	FailureReason *string    `bun:"failure_reason,nullzero"`
	EnvelopeHash  *string    `bun:"envelope_hash,nullzero"`
	RubricVersion *string    `bun:"rubric_version,nullzero"`
	Stage         *string    `bun:"stage,nullzero"`
	Metadata      []byte     `bun:"metadata,notnull,default:'{}',type:jsonb"`
	Signature     string     `bun:"signature,notnull"`
	SignerKid     string     `bun:"signer_kid,notnull"`
	TenantID      *string    `bun:"tenant_id,nullzero"`
}

// PlatformAuditLogOutbox mirrors public.platform_audit_log_outbox.
type PlatformAuditLogOutbox struct {
	bun.BaseModel `bun:"table:platform_audit_log_outbox"`

	ID           uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	AuditLogID   uuid.UUID  `bun:"audit_log_id,notnull"`
	TenantID     *string    `bun:"tenant_id,nullzero"`
	EventType    string     `bun:"event_type,notnull,default:'audit.record_created'"`
	Payload      []byte     `bun:"payload,notnull,default:'{}',type:jsonb"`
	CreatedAt    time.Time  `bun:"created_at,notnull,default:now()"`
	Processed    bool       `bun:"processed,notnull,default:false"`
	ProcessedAt  *time.Time `bun:"processed_at,nullzero"`
	Attempts     int        `bun:"attempts,notnull,default:0"`
	LastError    *string    `bun:"last_error,nullzero"`
}
