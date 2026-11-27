package booking

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/uptrace/bun"
)

// confirmedOutboxUpsertQuery is the TKT-207aa carrier write: ONE row per
// booking, latest event wins. DO NOTHING is rejected (a conflict would yield
// zero rows and the newer event would be lost — ADR-052 round-1 defect); the
// upsert restores attempts/processed so a reschedule or cancellation is
// re-relayed with the authoritative slot from the booking row.
const confirmedOutboxUpsertQuery = `
INSERT INTO booking_confirmed_outbox (
    booking_id, tenant_id, event_type, payload, attempts, processed, dead_letter, created_at
) VALUES (?, ?, ?, ?, 0, FALSE, FALSE, ?)
ON CONFLICT (booking_id) DO UPDATE SET
    event_type = EXCLUDED.event_type,
    payload = EXCLUDED.payload,
    attempts = 0,
    processed = FALSE`

// confirmedOutboxPayload is the whole carrier payload: opaque booking id,
// server-derived tenant routing key, and the slot fields from the
// authoritative booking row. No participant PII, no full identifiers, no
// secrets — ADR-052 D4's log/payload hygiene rule.
type confirmedOutboxPayload struct {
	BookingID string    `json:"booking_id"`
	TenantID  string    `json:"tenant_id"`
	SlotStart time.Time `json:"slot_start"`
	SlotEnd   time.Time `json:"slot_end"`
}

// confirmedOutboxEventType pins the carrier's closed event vocabulary to the
// two existing constants: the confirm/reschedule edge emits BookingConfirmed
// (a reschedule re-emits it with the re-read slot), the cancel edge emits
// BookingCancelled. No BookingRescheduled constant is invented. Every other
// target state writes no carrier row.
func confirmedOutboxEventType(t Transition) string {
	switch t.To {
	case StatusConfirmed, StatusCancelled:
		return transitionEventName(t.To)
	default:
		return ""
	}
}

// upsertConfirmedOutbox writes the carrier INSIDE the caller's already-open
// tenant transaction. It never opens one and never takes a routing value from
// a request: routingTenant is the kid withTenant already validated and
// resolved server-side, and rec is the authoritative booking row re-read
// through that same tx.
//
// callerTenant is the provenance gate, not a source. Production passes the
// empty string — no request field or public parameter carries a tenant here.
// ANY caller-supplied value is refused, so a future caller cannot smuggle a
// tenant into the routing key: tenant confusion on a cross-tenant trigger is
// an authz bypass, not a data-quality bug.
func upsertConfirmedOutbox(ctx context.Context, tx bun.Tx, routingTenant, callerTenant string, rec Record, eventType string, at time.Time) error {
	if tx.Tx == nil {
		return ErrSagaUnavailable
	}
	if callerTenant != "" {
		return fmt.Errorf("%w: caller-supplied tenant refused", ErrInvalidTenantScope)
	}
	if err := ValidateTenantScope(routingTenant); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidTenantScope, err)
	}
	if eventType != EventBookingConfirmed && eventType != EventBookingCancelled {
		return fmt.Errorf("booking: outbox event %q is not in the carrier vocabulary", eventType)
	}
	bookingID, err := parseEntityKey(rec.ID)
	if err != nil {
		return ErrNotFound
	}
	payload, err := json.Marshal(confirmedOutboxPayload{
		BookingID: rec.ID,
		TenantID:  routingTenant,
		SlotStart: rec.SlotStart.UTC(),
		SlotEnd:   rec.SlotEnd.UTC(),
	})
	if err != nil {
		return fmt.Errorf("booking: marshal confirmed outbox payload: %w", err)
	}
	// string(payload) renders as a quoted JSON literal for the jsonb column,
	// not as a bytea escape (the carrier is read by the relay as JSON).
	_, err = tx.NewRaw(confirmedOutboxUpsertQuery,
		bookingID, routingTenant, eventType, string(payload), at.UTC(),
	).Exec(ctx)
	return err
}

// EmitReconciliationCarrier is the narrow exported half of the landed upsert:
// it calls upsertConfirmedOutbox with the SERVER-derived tenant and supplies
// no caller tenant by construction. Its PRODUCTION caller is
// BunStore.Transition's withTenant closure (bun_store.go): after a successful
// expected-state write it re-reads the authoritative booking row and emits
// BookingConfirmed (confirm / reschedule re-emit) or BookingCancelled from
// that row in the SAME tenant transaction. The hermetic carrier tests drive
// that same production path. The SQL and the event vocabulary stay in exactly
// one place above. No new event constant or second upsert.
func EmitReconciliationCarrier(ctx context.Context, tx bun.Tx, routingTenant string, rec Record, eventType string, at time.Time) error {
	return upsertConfirmedOutbox(ctx, tx, routingTenant, "", rec, eventType, at)
}
