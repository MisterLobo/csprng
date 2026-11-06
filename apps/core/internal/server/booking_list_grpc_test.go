package server

import (
	"context"
	"errors"
	"testing"
	"time"

	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TKT-307a adapter tests: tenant resolution, role pick,
// audit-capability-before-store ordering, one audit record per list
// call on success.

type listAuditSink struct {
	records []booking.ReadAuditRecord
	err     error
}

func (s *listAuditSink) Record(_ context.Context, rec booking.ReadAuditRecord) error {
	if s.err != nil {
		return s.err
	}
	s.records = append(s.records, rec)
	return nil
}

func newListServer(store *recordingStore, sink *listAuditSink) *BookingGRPCServer {
	if sink == nil {
		sink = &listAuditSink{}
	}
	return NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		store,
		&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		sink,
		testTenantDirWithSlug("kid-TKT-188e-0001"), nil,
	)
}

func TestListBookings_HappyPath(t *testing.T) {
	store := &recordingStore{}
	sink := &listAuditSink{}
	srv := newListServer(store, sink)

	resp, err := srv.ListBookings(testTenantContext(t, testTenantUUID), &bookingv1.ListBookingsRequest{PageSize: 10})
	require.NoError(t, err)
	require.Len(t, resp.Bookings, 1)
	require.Equal(t, "bk-1", resp.Bookings[0].Id)
	require.Equal(t, "", resp.NextCursor)
	require.Equal(t, 1, store.listCalls, "store List must be called exactly once")
	require.Len(t, sink.records, 1, "one audit record per list call, not per row")
	require.Equal(t, "bookings-list", sink.records[0].ResourceID)
	require.Equal(t, "kid-TKT-188e-0001", sink.records[0].TenantScope)
	require.Equal(t, "user-alpha", sink.records[0].Sub)
}

func TestListBookings_NilSeamsFailClosed(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.ListBookings(context.Background(), &bookingv1.ListBookingsRequest{})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())

	srv = newListServer(&recordingStore{}, &listAuditSink{})
	srv.readAudit = nil
	_, err = srv.ListBookings(testTenantContext(t, testTenantUUID), &bookingv1.ListBookingsRequest{})
	st, ok = status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
}

func TestListBookings_AuditCapabilityBeforeStore(t *testing.T) {
	// A SignedReadAuditSink with a nil logger cannot accept: the
	// adapter must refuse Unavailable BEFORE touching the store.
	store := &recordingStore{}
	srv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		store,
		&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		&booking.SignedReadAuditSink{},
		testTenantDirWithSlug("kid-TKT-188e-0001"), nil,
	)
	_, err := srv.ListBookings(testTenantContext(t, testTenantUUID), &bookingv1.ListBookingsRequest{})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
	require.Equal(t, 0, store.listCalls, "store must not be touched when audit cannot accept")
}

func TestListBookings_TenantResolutionFailsClosed(t *testing.T) {
	store := &recordingStore{}
	srv := newListServer(store, &listAuditSink{})
	// No tenant context at all.
	_, err := srv.ListBookings(context.Background(), &bookingv1.ListBookingsRequest{})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.InvalidArgument, st.Code())
	require.Equal(t, 0, store.listCalls)
}

func TestListBookings_AuditEmitFailureFailsClosed(t *testing.T) {
	store := &recordingStore{}
	sink := &listAuditSink{err: errors.New("sink down")}
	srv := newListServer(store, sink)
	_, err := srv.ListBookings(testTenantContext(t, testTenantUUID), &bookingv1.ListBookingsRequest{})
	st, ok := status.FromError(err)
	require.True(t, ok)
	require.Equal(t, codes.Unavailable, st.Code())
	require.Equal(t, 1, store.listCalls, "the list ran; the audit emission failed closed")
}

func TestListBookings_RealServiceRoundTrip(t *testing.T) {
	mem := booking.NewMemoryStore()
	mem.SeedRow(booking.Record{
		ID: "bk-real-1", Kid: "kid-TKT-188e-0001", OrgID: "org-alpha",
		ProviderID: "prov-alpha", ConsumerID: "cons-alpha",
		SlotStart: time.Now().Add(24 * time.Hour), SlotEnd: time.Now().Add(25 * time.Hour),
		Status:    booking.StatusPending,
		CreatedAt: time.Now(),
	})
	sink := &listAuditSink{}
	srv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		booking.NewService(mem),
		&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
		sink,
		testTenantDirWithSlug("kid-TKT-188e-0001"), nil,
	)
	resp, err := srv.ListBookings(testTenantContext(t, testTenantUUID), &bookingv1.ListBookingsRequest{})
	require.NoError(t, err)
	require.Len(t, resp.Bookings, 1)
	require.Equal(t, "bk-real-1", resp.Bookings[0].Id)
	require.Len(t, sink.records, 1)
}
