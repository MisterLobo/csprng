package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PaymentEvent is tenant.payment_events — the A1 dedup ledger for
// payment-provider webhooks (ADR-007 accepted appendix A1, made binding by
// TKT-188's CONFLICT-1).
//
// Why this table exists: A1 requires "dedup on event.id" before any
// PENDING → HELD mutation. Without a column home the dedup state can only
// live in process memory, which is correct for tests and wrong for
// production: two API replicas behind a load balancer each keep their own
// ledger, so the same provider event replayed to the other replica is
// applied twice. CONFLICT-1 is therefore not satisfiable from an in-memory
// set, and a durable store needs this table.
//
// Why the tenant schema and not public.idempotency_records: the existing
// public.idempotency_records (000007, TKT-084) is a platform-global POST
// replay ledger keyed (op, key) with no tenant scoping. Payment-event dedup
// is tenant-scoped — the kid is supplied by the edge from the tenant-scoped
// endpoint-secret mapping and NEVER from the payload
// (internal/booking/payment.go), precisely so an attacker cannot steer the
// scope. A shared public table would turn the dedup lookup into a
// cross-tenant read and let one tenant consume another's event id. The
// schema IS the boundary here (rbac-rls.md §3.3): no tenant_id column, and
// the table carries no SQL FK like every other tenant table.
//
// EventID is the PRIMARY KEY, which is the whole point: the dedup guarantee
// is the key itself, enforced by the database, so two concurrent deliveries
// of one event cannot both insert. That closes the read-then-write race an
// application-level "have I seen this id?" check leaves open.
//
// Deliberately absent columns. This is a ledger answering exactly one
// question — "has this event id been applied in this tenant?" — so it
// carries no amount, no currency, no signature, no raw webhook body, and no
// party identifier. Each would be a second source of truth (amount/currency
// belong to the payments surface) or a durable copy of attacker-controlled
// bytes, which ADR-007 A2 forbids landing unblinded. In particular there is
// NO PII column here: the Phase-0 booking PII column home is TBD and owned
// by the TKT-125 Phase-0 builder, and nothing in this table anticipates its
// shape.
//
// Retention: received_at is the sweep key for this ephemeral state. The
// window is deliberately NOT set here — it depends on the payment provider's
// own retry horizon, which the payment-port owner lane pins. tenancy-data
// §7's booking-retention windows do NOT apply to this table (those govern
// booking records, not dedup state).
type PaymentEvent struct {
	bun.BaseModel `bun:"table:payment_events"`

	// EventID is the payment provider's opaque event id. It is opaque by
	// contract (ADR-007 A6: no PII in keys or IDs) and is the dedup key.
	EventID string `bun:"event_id,pk,type:text"`
	// EventType is the provider event name, e.g.
	// payment_intent.succeeded. Stored so an operator can tell which
	// signal was consumed without re-reading the provider; it is a
	// provider constant, never payload data.
	EventType string `bun:"event_type,notnull,type:text"`
	// BookingID is the booking this event moved. NOT NULL because A1
	// refuses any signal that names no booking. Logical reference to
	// bookings.id — no SQL FK, matching every other tenant-table
	// relation.
	BookingID uuid.UUID `bun:"booking_id,notnull,type:uuid"`
	// ReceivedAt is when this ledger row was written. It is the sweep key
	// for ephemeral dedup state, not a business timestamp.
	ReceivedAt time.Time `bun:"received_at,notnull,default:now()"`
}

// PaymentEventIndexes is the single source for this table's secondary
// indexes (the TKT-149 TableIndex mechanism: consumed by the
// 000029_payment_event_dedup_ledger migration SQL for the template shape
// and by EnsureTenantSchema for the per-tenant runtime shape, because Bun's
// NewCreateTable does not emit secondary indexes).
//
//   - (booking_id): the reverse lookup — every event consumed for one
//     booking, for support and dispute triage.
//   - (received_at): the retention sweep over ephemeral dedup state.
var PaymentEventIndexes = []TableIndex{
	{Table: "payment_events", Name: "payment_events_booking_idx", Columns: "(booking_id)"},
	{Table: "payment_events", Name: "payment_events_received_at_idx", Columns: "(received_at)"},
}
