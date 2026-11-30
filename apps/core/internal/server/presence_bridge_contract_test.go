package server

// TKT-410 — hermetic presence-bridge contract bars (AC10/AC11). The
// production verifier is driven against a named, authoritative booking
// fixture: the opaque participant id from the booking is accepted byte-exact,
// while a random signaling handle is refused. No DB, port, NATS, Temporal or
// credential is used, and no Core production code is changed here.

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/session"
	"github.com/google/uuid"
)

const (
	presenceBridgeProviderID = "provider::opaque/participant-410"
	presenceBridgeConsumerID = "consumer::opaque/participant-410"
)

// presenceBridgeBookingPort is a named fake BookingReadPort returning one
// authoritative row. It never invents a participant id from the signal.
type presenceBridgeBookingPort struct {
	row session.BookingSnapshot
}

func (p presenceBridgeBookingPort) LoadBooking(context.Context, string, string) (session.BookingSnapshot, error) {
	return p.row, nil
}

// presenceBridgeVerifier builds the unchanged production verifier over the
// fake authoritative read, mirroring how server.go wires it in production.
func presenceBridgeVerifier(t *testing.T) (func(context.Context, string, string, string, string) (bool, error), string, string, string) {
	t.Helper()
	tenantID := uuid.MustParse("74000000-0000-4000-8000-000000000001")
	bookingID := uuid.MustParse("74000000-0000-4000-8000-000000000002")
	sessionID := uuid.MustParse("74000000-0000-4000-8000-000000000003")
	row := session.BookingSnapshot{
		TenantScope: tenantID.String(),
		BookingID:   bookingID.String(),
		ProviderID:  presenceBridgeProviderID,
		ConsumerID:  presenceBridgeConsumerID,
		SlotStart:   time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC),
		SlotEnd:     time.Date(2026, 11, 27, 11, 0, 0, 0, time.UTC),
	}
	verify := presenceVerifierFromService(session.NewLiveSessionService(
		nil, presenceBridgeBookingPort{row: row}, nil, nil,
	))
	return verify, tenantID.String(), bookingID.String(), sessionID.String()
}

// AC10 — the booking-authoritative participant id is the only signaling
// handle the unchanged verifier accepts, for either party on the booking.
func TestPresenceVerifierAcceptsAuthoritativeParticipantID(t *testing.T) {
	verify, tenant, booking, sessionID := presenceBridgeVerifier(t)
	ctx := context.Background()
	for _, id := range []string{presenceBridgeProviderID, presenceBridgeConsumerID} {
		ok, err := verify(ctx, tenant, sessionID, booking, id)
		if err != nil || !ok {
			t.Fatalf("authoritative participant id %q refused: ok=%v err=%v", id, ok, err)
		}
	}
	t.Log("PRESENCE_BRIDGE_AUTHORITATIVE_ID_ACCEPTED")
}

// AC11 — a freshly minted random UUID signaling handle is not a participant
// on the booking and must be refused byte-exact, even though it is a valid
// UUID. This is the handle the web used to mint before TKT-410.
func TestPresenceVerifierRefusesRandomHandle(t *testing.T) {
	verify, tenant, booking, sessionID := presenceBridgeVerifier(t)
	randomHandle := uuid.NewString()
	ok, err := verify(context.Background(), tenant, sessionID, booking, randomHandle)
	if ok {
		t.Fatalf("random signaling handle accepted: ok=%v err=%v", ok, err)
	}
	t.Log("PRESENCE_BRIDGE_RANDOM_HANDLE_REFUSED")
}
