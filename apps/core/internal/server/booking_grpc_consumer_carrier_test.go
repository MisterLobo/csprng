package server

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/stretchr/testify/require"
)

// carrierReadFake is a bookingReader double that hands the same entitled view
// to every caller. It keeps the carrier decision at the adapter call site:
// only the caller's server-derived role and own consumer id can decide
// whether the row's consumer id is emitted. A static "always emit" producer
// would fail the no_carrier case below even though this fake never refuses.
type carrierReadFake struct {
	view booking.View
}

func (f *carrierReadFake) Get(_ context.Context, _ booking.Caller, _ string) (booking.View, *booking.APIError) {
	return f.view, nil
}

func (f *carrierReadFake) List(_ context.Context, _ booking.Caller, _ booking.ListInput) ([]booking.View, string, *booking.APIError) {
	return []booking.View{f.view}, "", nil
}

// TestToProtoBookingViewConsumerCarrier proves the Core producer side of
// ADR-039a D1/D3 in-process: the owning Consumer's entitled detail read
// carries the server-derived id, while an entitled non-consumer read of the
// same row gets no field at all. No venue, DSN, pod, credential or service.
func TestToProtoBookingViewConsumerCarrier(t *testing.T) {
	const consumerID = "cons-carrier-001"
	const bookingID = "bk-carrier-001"
	view := booking.View{ID: bookingID, ConsumerID: consumerID, Status: booking.StatusPending}
	reader := &carrierReadFake{view: view}
	ident := &testIdentityResolver{identity: booking.CallerIdentity{
		ConsumerID: consumerID,
		ProviderID: "prov-carrier-001",
	}}

	newServer := func() *BookingGRPCServer {
		return NewBookingGRPCServerWithSeams(
			booking.NewSagaService(booking.NewMemoryStore()),
			reader,
			ident,
			&recordingReadAuditSink{},
			testTenantDirWithSlug("kid-consumer-carrier"), nil,
		)
	}

	t.Run("entitled_read", func(t *testing.T) {
		// Owning Consumer: verified consumer role and its own id matches the
		// booking row's server-derived consumer id (ADR-039a D1).
		ctx := testTenantContext(t, testTenantUUID)
		resp, err := newServer().GetBooking(ctx, &bookingv1.GetBookingRequest{BookingId: bookingID})
		require.NoError(t, err)
		require.NotNil(t, resp.GetBooking())
		require.NotNil(t, resp.GetBooking().ConsumerId, "entitled owning Consumer must get the carrier")
		require.Equal(t, consumerID, resp.GetBooking().GetConsumerId())
	})

	t.Run("no_carrier", func(t *testing.T) {
		// Entitled NON-consumer read of the very same row: the provider role
		// resolves to the same consumer id identity, so only the role-and-row
		// gate can keep this field absent. Static true would emit it here.
		ctx := authz.WithTenantContext(context.Background(), &authz.TenantContext{
			TenantID: testTenantUUID,
			UserID:   "user-provider-carrier",
			Roles:    []authz.Role{authz.RoleProvider},
		})
		resp, err := newServer().GetBooking(ctx, &bookingv1.GetBookingRequest{BookingId: bookingID})
		require.NoError(t, err)
		require.NotNil(t, resp.GetBooking())
		require.Nil(t, resp.GetBooking().ConsumerId, "entitled non-consumer must get no carrier")
		field := resp.GetBooking().ProtoReflect().Descriptor().Fields().ByName("consumer_id")
		require.NotNil(t, field)
		require.False(t, resp.GetBooking().ProtoReflect().Has(field), "consumer_id must be absent, not an empty string")
	})
}
