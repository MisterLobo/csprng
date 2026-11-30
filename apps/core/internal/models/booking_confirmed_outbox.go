package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// BookingConfirmedOutbox is tenant.booking_confirmed_outbox — the
// transactional outbox carrier for the HELD → CONFIRMED booking transition
// (ADR-052 D2/D3, TKT-207aa).
//
// The confirm write and this row live in ONE tenant transaction: a rolled
// back transition rolls the row back, so no event can fire for an
// uncommitted confirmation. UNIQUE (booking_id) plus an upsert that resets
// attempts/processed makes confirm → cancel/reschedule collapse to one row
// carrying the latest opaque event — no new event constant and no fourth
// signal type.
//
// The columns mirror AuditLogOutbox (audit_bun.go) and
// ProviderActivationOutbox (provider_activation_outbox.go): same id PK,
// routing key, event/payload, retry and dead-letter cells. Tenancy is the
// schema, never a row-level policy; tenant_id is only the event payload's
// routing key and always comes from the transaction's server-side identity,
// never from a caller-supplied field. Payload and logs carry opaque ids
// only — no participant PII.
type BookingConfirmedOutbox struct {
	bun.BaseModel `bun:"table:booking_confirmed_outbox"`

	ID            uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	BookingID     uuid.UUID  `bun:"booking_id,notnull,unique,type:uuid"`
	RoutingTenant string     `bun:"tenant_id,notnull,type:text"`
	EventType     string     `bun:"event_type,notnull,type:text"`
	Payload       []byte     `bun:"payload,notnull,type:jsonb"`
	Attempts      int32      `bun:"attempts,notnull,default:0"`
	Processed     bool       `bun:"processed,notnull,default:false"`
	ProcessedAt   *time.Time `bun:"processed_at,nullzero"`
	LastError     *string    `bun:"last_error,nullzero,type:text"`
	DeadLetter    bool       `bun:"dead_letter,notnull,default:false"`
	CreatedAt     time.Time  `bun:"created_at,notnull,default:now()"`
}

// UniqueConstraints is the Go-first source of the UNIQUE (booking_id)
// carrier: Bun renders it into the CREATE TABLE for new tenant schemas.
// Value receiver, as in both precedent outboxes.
func (BookingConfirmedOutbox) UniqueConstraints() [][]string {
	return [][]string{{"booking_id"}}
}

// BookingConfirmedOutboxIndexes is the tag-inexpressible half of the same
// carrier for schemas that ALREADY exist. CREATE TABLE IF NOT EXISTS cannot
// add a constraint to such a schema, so this single TableIndex descriptor
// is consumed by tenantExtraIndexes() → createIndexSQL →
// ensureTenantIndexes: a CREATE UNIQUE INDEX IF NOT EXISTS with the same
// name the rendered table constraint uses, so new schemas see no duplicate
// object and old schemas gain the invariant. ensureTenantIndexes probes
// pg_index.indisunique afterward and refuses to finish provisioning when
// the UNIQUE carrier is absent — never a plain index standing in for it.
var BookingConfirmedOutboxIndexes = []TableIndex{
	{
		Table:   "booking_confirmed_outbox",
		Name:    "booking_confirmed_outbox_booking_id_key",
		Columns: "(booking_id)",
		Unique:  true,
	},
}
