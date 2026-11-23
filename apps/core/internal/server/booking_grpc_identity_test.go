package server

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/stretchr/testify/require"
)

// kidRecordingIdentityResolver is a CallerIdentityResolver fake that records
// every `kid` argument handed to ResolveIdentity. TKT-394: the booking read and
// terminal-transition handlers must pass the tenant UUID from the JWT-derived
// tenant context into the scope seam (which calls uuid.Parse on it), never the
// tenant slug returned by the directory. A slug such as "ggwp" fails with
// "invalid UUID length: 4", which surfaced as codes.Internal -> gateway 502.
//
// The pre-existing testIdentityResolver ignored the kid, so every read-path
// test stayed green while the live slug call 502'd. This fake makes the
// argument observable so the regression cannot hide behind a successful read.
type kidRecordingIdentityResolver struct {
	identity booking.CallerIdentity
	kids     []string
}

func (r *kidRecordingIdentityResolver) ResolveIdentity(_ context.Context, kid, _ string, _ booking.Role) (booking.CallerIdentity, error) {
	r.kids = append(r.kids, kid)
	return r.identity, nil
}

// TestBookingReadResolveIdentityTenantUUID is the TKT-394 regression bar. Each
// handler that resolves a caller identity on the read / terminal-transition
// path must hand the scope seam the tenant UUID, not the slug, while still
// returning its result. The directory double resolves to a deliberately
// non-UUID slug ("ggwp", the live tenant that 502'd) so the old behavior fails
// this assertion even though the fake resolver itself succeeds.
func TestBookingReadResolveIdentityTenantUUID(t *testing.T) {
	const liveSlug = "ggwp"

	newServer := func(ident *kidRecordingIdentityResolver) *BookingGRPCServer {
		return NewBookingGRPCServerWithSeams(
			booking.NewSagaService(booking.NewMemoryStore()),
			&recordingStore{},
			ident,
			&recordingReadAuditSink{},
			testTenantDirWithSlug(liveSlug), nil,
		)
	}

	t.Run("ListBookings passes tenant UUID not slug", func(t *testing.T) {
		ident := &kidRecordingIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}}
		srv := newServer(ident)

		resp, err := srv.ListBookings(testTenantContext(t, testTenantUUID), &bookingv1.ListBookingsRequest{PageSize: 10})
		require.NoError(t, err)
		require.Len(t, resp.Bookings, 1, "list must still return results")
		require.Equal(t, []string{testTenantUUID}, ident.kids,
			"ResolveIdentity kid must be the tenant UUID, not slug %q", liveSlug)
	})

	t.Run("GetBooking passes tenant UUID not slug", func(t *testing.T) {
		ident := &kidRecordingIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}}
		srv := newServer(ident)

		resp, err := srv.GetBooking(testTenantContext(t, testTenantUUID), &bookingv1.GetBookingRequest{BookingId: "bk-1"})
		require.NoError(t, err)
		require.NotNil(t, resp.Booking)
		require.Equal(t, "bk-1", resp.Booking.Id, "get must still return the row")
		require.Equal(t, []string{testTenantUUID}, ident.kids,
			"ResolveIdentity kid must be the tenant UUID, not slug %q", liveSlug)
	})

	t.Run("ConfirmBooking write path passes tenant UUID not slug", func(t *testing.T) {
		ident := &kidRecordingIdentityResolver{identity: booking.CallerIdentity{ProviderID: "prov-alpha"}}
		srv := newServer(ident)
		writer := &fakeBookingWriter{confirmView: confirmedView("bk-confirm")}
		srv.write = writer

		resp, err := srv.ConfirmBooking(writeCtx(authz.RoleProvider), &bookingv1.ConfirmBookingRequest{BookingId: "bk-confirm"})
		require.NoError(t, err)
		require.NotNil(t, resp.Transition)
		require.Equal(t, "bk-confirm", resp.Transition.Booking.Id, "transition must still return the view")
		require.Equal(t, 1, writer.confirmCalls, "the write path must reach the writer")
		require.Equal(t, []string{testTenantUUID}, ident.kids,
			"ResolveIdentity kid must be the tenant UUID, not slug %q", liveSlug)
	})
}
