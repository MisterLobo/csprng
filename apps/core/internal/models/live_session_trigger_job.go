package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// LiveSessionTriggerJob is tenant.live_session_trigger_job — the durable
// async job carrier for the TKT-207ab relay/consumer (ADR-052 D2 steps 2–3).
//
// The consumer drains the TKT-207aa booking_confirmed_outbox row, opens a
// verified tenant context, and writes this job BEFORE it starts
// LiveSessionWorkflow. UNIQUE (tenant_id, booking_id) is the idempotency
// carrier: a redelivery finds the existing row and reuses its already-recorded
// session_id instead of minting a second one. The workflow ID is derived from
// that one id ({tenant_id}:session:lifecycle:{session_id} — ADR-051 D4), so a
// forked id would fork the workflow and a per-delivery mint would strand the
// first. tenant_id is the server-derived routing key, never caller-supplied.
//
// Tenancy is the schema, never a row-level policy (rbac-rls.md §3.3); the
// tenant_id column here is only the routing/job key, not an isolation
// discriminator. The job is NOT a session row: this consumer never inserts
// or updates tenant.sessions — the workflow remains the sole session writer
// (ADR-051 D1). session_id is a v4 UUID minted once; workflow_id is the
// deterministic Temporal id. No participant PII lives on this row.
type LiveSessionTriggerJob struct {
	bun.BaseModel `bun:"table:live_session_trigger_job"`

	ID            uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	RoutingTenant string     `bun:"tenant_id,notnull,type:text"`
	BookingID     uuid.UUID  `bun:"booking_id,notnull,type:uuid"`
	SessionID     uuid.UUID  `bun:"session_id,notnull,type:uuid"`
	WorkflowID    string     `bun:"workflow_id,notnull,type:text"`
	CreatedAt     time.Time  `bun:"created_at,notnull,default:now()"`
	ProcessedAt   *time.Time `bun:"processed_at,nullzero"`
}

// UniqueConstraints is the Go-first source of the UNIQUE (tenant_id,
// booking_id) carrier: Bun renders it into the CREATE TABLE for new tenant
// schemas. Value receiver, as in the outbox precedents (audit_bun.go and
// booking_confirmed_outbox.go).
func (LiveSessionTriggerJob) UniqueConstraints() [][]string {
	return [][]string{{"tenant_id", "booking_id"}}
}
