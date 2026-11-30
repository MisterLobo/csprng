package server

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TKT-398: every caller.Kid assignment must carry the authenticated tenant
// UUID (tc.TenantID), never the tenant slug. The directory double below
// deliberately returns a non-UUID slug, so a slug-as-kid regression is caught
// by the three positive assertions: both read handlers stamp caller.Kid into
// the read-audit TenantScope (or the capturing reader), and the write handler
// hands the caller to the fake writer.
func TestBookingCallerKidIsTenantUUID(t *testing.T) {
	ctx := testTenantContext(t, testTenantUUID)
	tc, ok := authz.TenantContextFrom(ctx)
	require.True(t, ok)
	dir := testTenantDirWithSlug("ggwp") // non-UUID slug: the old defect's value

	// GetBooking: the handler emits caller.Kid as the read-audit TenantScope.
	getSink := &listAuditSink{}
	getReader := &csideCapturingReader{views: []booking.View{{ID: "bk-get"}}}
	getSrv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		getReader,
		&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		getSink, dir, nil,
	)
	_, err := getSrv.GetBooking(ctx, &bookingv1.GetBookingRequest{BookingId: "bk-get"})
	require.NoError(t, err)
	require.Len(t, getSink.records, 1)
	capturedKid := getSink.records[0].TenantScope
	require.Equal(t, tc.TenantID, capturedKid)

	// ListBookings: the C-side capturing reader records the caller directly.
	listReader := &csideCapturingReader{views: []booking.View{{ID: "bk-list"}}}
	listSrv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		listReader,
		&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		&listAuditSink{}, dir, nil,
	)
	_, err = listSrv.ListBookings(ctx, &bookingv1.ListBookingsRequest{PageSize: 10})
	require.NoError(t, err)
	capturedKid = listReader.caller.Kid
	require.Equal(t, tc.TenantID, capturedKid)

	// One write RPC goes through writeCaller with the existing fake writer.
	writer := &fakeBookingWriter{confirmView: booking.View{ID: "bk-write", Status: booking.StatusConfirmed}}
	writeSrv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		&csideCapturingReader{},
		&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		&listAuditSink{}, dir, nil,
	)
	writeSrv.write = writer
	_, err = writeSrv.ConfirmBooking(ctx, &bookingv1.ConfirmBookingRequest{BookingId: "bk-write"})
	require.NoError(t, err)
	capturedKid = writer.caller.Kid
	require.Equal(t, tc.TenantID, capturedKid)

	// R5: the three pre-caller negative paths still fail closed before any
	// caller is assembled.
	_, err = NewBookingGRPCServer(nil).GetBooking(context.Background(), &bookingv1.GetBookingRequest{BookingId: "bk-get"})
	require.Equal(t, codes.Unavailable, status.Code(err))

	_, err = getSrv.GetBooking(context.Background(), &bookingv1.GetBookingRequest{BookingId: "bk-get"})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	_, err = getSrv.GetBooking(testTenantContext(t, "not-a-uuid"), &bookingv1.GetBookingRequest{BookingId: "bk-get"})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}
