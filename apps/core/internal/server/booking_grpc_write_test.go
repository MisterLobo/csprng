package server

import (
	"context"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Adapter tests for TKT-051y: the three write RPCs route through the narrow
// bookingWriter seam with the same server-derived caller, audit-capability
// ordering, and sentinel→gRPC fold as the GetBooking precedent (TKT-051g).
// The domain transitions themselves are TKT-188c's (done); these tests drive
// both fakes and a real *booking.Service over an in-memory store.

const testWriteKid = "kid-write"

// fakeBookingWriter is a bookingWriter double. It records the caller and the
// booking id it was handed so the adapter's server-derived Caller assembly
// and "booking_id only" rule can be asserted, and it returns a canned view /
// outcome / *APIError chosen by the test.
type fakeBookingWriter struct {
	confirmView booking.View
	rejectView  booking.View
	cancelOut   booking.TransitionOutcome
	apiErr      *booking.APIError

	caller       booking.Caller
	bookingID    string
	confirmCalls int
	rejectCalls  int
	cancelCalls  int
}

func (w *fakeBookingWriter) capture(c booking.Caller, bookingID string) {
	w.caller = c
	w.bookingID = bookingID
}

func (w *fakeBookingWriter) Confirm(_ context.Context, c booking.Caller, bookingID string, _ booking.ConfirmInput) (booking.View, *booking.APIError) {
	w.capture(c, bookingID)
	w.confirmCalls++
	return w.confirmView, w.apiErr
}

func (w *fakeBookingWriter) Reject(_ context.Context, c booking.Caller, bookingID string, _ booking.RejectInput) (booking.View, *booking.APIError) {
	w.capture(c, bookingID)
	w.rejectCalls++
	return w.rejectView, w.apiErr
}

func (w *fakeBookingWriter) Cancel(_ context.Context, c booking.Caller, bookingID string, _ booking.CancelInput) (booking.TransitionOutcome, *booking.APIError) {
	w.capture(c, bookingID)
	w.cancelCalls++
	return w.cancelOut, w.apiErr
}

func (w *fakeBookingWriter) totalCalls() int {
	return w.confirmCalls + w.rejectCalls + w.cancelCalls
}

// newWriteTestServer builds an adapter with a bookingReader-only double as its
// read seam (so the constructor's type assertion cannot supply a writer) and
// injects the fake writer explicitly. The identity/audit seams are the same
// doubles the read-transport tests use.
func newWriteTestServer(w bookingWriter, ident booking.CallerIdentityResolver, sink booking.ReadAuditSink) *BookingGRPCServer {
	srv := NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		&recordingStore{},
		ident, sink, testTenantDirWithSlug(testWriteKid), nil,
	)
	srv.write = w
	return srv
}

func writeCtx(roles ...authz.Role) context.Context {
	if len(roles) == 0 {
		roles = []authz.Role{authz.RoleConsumer}
	}
	return authz.WithTenantContext(context.Background(), &authz.TenantContext{
		TenantID: testTenantUUID,
		UserID:   "user-alpha",
		Roles:    roles,
	})
}

func confirmedView(id string) booking.View {
	return booking.View{
		ID: id, ProviderID: "prov-alpha", ConsumerID: "cons-alpha",
		Status: booking.StatusConfirmed, SlotOccupied: true,
		CreatedAt: time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC),
	}
}

func releasedView(id string) booking.View {
	return booking.View{
		ID: id, ProviderID: "prov-alpha", ConsumerID: "cons-alpha",
		Status: booking.StatusReleased, SlotOccupied: false,
		CreatedAt: time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC),
	}
}

// realWriteServer wires a real *booking.Service as the read dependency. The
// constructor derives the write seam from it, which is exactly the production
// composition path (server.go:1830) minus the 051h/051f concrete seams.
func realWriteServer(svc *booking.Service, ident booking.CallerIdentityResolver) *BookingGRPCServer {
	return NewBookingGRPCServerWithSeams(
		booking.NewSagaService(booking.NewMemoryStore()),
		svc, ident, &recordingReadAuditSink{}, testTenantDirWithSlug(testWriteKid), nil,
	)
}

// ---------------------------------------------------------------------------
// AC1 — ConfirmBooking
// ---------------------------------------------------------------------------

func TestConfirmBookingWritePath(t *testing.T) {
	t.Run("happy path renders the domain view through the shared builder", func(t *testing.T) {
		w := &fakeBookingWriter{confirmView: confirmedView("bk-confirm")}
		srv := newWriteTestServer(w,
			&testIdentityResolver{identity: booking.CallerIdentity{ProviderID: "prov-alpha"}},
			&recordingReadAuditSink{})
		resp, err := srv.ConfirmBooking(writeCtx(authz.RoleProvider), &bookingv1.ConfirmBookingRequest{BookingId: "bk-confirm"})
		require.NoError(t, err)
		require.NotNil(t, resp.Transition)
		require.True(t, resp.Transition.Transitioned)
		require.Equal(t, "bk-confirm", resp.Transition.Booking.Id)
		require.Equal(t, bookingv1.BookingStatus_BOOKING_STATUS_CONFIRMED, resp.Transition.Booking.Status)
		require.False(t, resp.Transition.SlotReleased)
		require.False(t, resp.Transition.Refunded)
		// Server-derived caller: no request field supplied any of this.
		require.Equal(t, "bk-confirm", w.bookingID)
		require.Equal(t, testWriteKid, w.caller.Kid)
		require.Equal(t, booking.RoleProvider, w.caller.Role)
		require.Equal(t, "prov-alpha", w.caller.ProviderID)
		require.True(t, w.caller.Authenticated)
	})

	t.Run("illegal transition refusal folds through the existing sentinel map", func(t *testing.T) {
		// The domain's 409 ILLEGAL_TRANSITION is not one of the four statuses
		// the established fold names, so it takes the fold's Unavailable
		// default. Re-mapping 409 would be a new taxonomy (out of scope).
		w := &fakeBookingWriter{apiErr: &booking.APIError{
			Status: booking.StatusConflict, Code: booking.CodeIllegalTransition,
			Message: "booking is not in a state that allows this transition",
		}}
		srv := newWriteTestServer(w, &testIdentityResolver{}, &recordingReadAuditSink{})
		resp, err := srv.ConfirmBooking(writeCtx(authz.RoleProvider), &bookingv1.ConfirmBookingRequest{BookingId: "bk-confirm"})
		require.Equal(t, codes.Unavailable, status.Code(err))
		require.Nil(t, resp)
		require.Equal(t, 1, w.confirmCalls)
	})

	t.Run("domain sentinels map to their gRPC codes", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			err  *booking.APIError
			code codes.Code
		}{
			{"not found", &booking.APIError{Status: booking.StatusNotFound, Message: "x"}, codes.NotFound},
			{"forbidden", &booking.APIError{Status: booking.StatusForbidden, Message: "x"}, codes.PermissionDenied},
			{"unprocessable", &booking.APIError{Status: booking.StatusUnprocessable, Message: "x"}, codes.FailedPrecondition},
			{"internal", &booking.APIError{Status: booking.StatusInternal, Message: "x"}, codes.Internal},
		} {
			t.Run(tc.name, func(t *testing.T) {
				w := &fakeBookingWriter{apiErr: tc.err}
				srv := newWriteTestServer(w, &testIdentityResolver{}, &recordingReadAuditSink{})
				_, err := srv.ConfirmBooking(writeCtx(authz.RoleProvider), &bookingv1.ConfirmBookingRequest{BookingId: "bk-confirm"})
				require.Equal(t, tc.code, status.Code(err))
			})
		}
	})

	t.Run("drives a real Service.Confirm over an in-memory store", func(t *testing.T) {
		store := booking.NewMemoryStore()
		store.SeedRow(booking.Record{
			ID: "bk-real-confirm", Kid: testWriteKid, ProviderID: "prov-alpha",
			ConsumerID: "cons-alpha", Status: booking.StatusHeld,
		})
		srv := realWriteServer(booking.NewService(store),
			&testIdentityResolver{identity: booking.CallerIdentity{ProviderID: "prov-alpha"}})
		resp, err := srv.ConfirmBooking(writeCtx(authz.RoleProvider), &bookingv1.ConfirmBookingRequest{BookingId: "bk-real-confirm"})
		require.NoError(t, err)
		require.Equal(t, "bk-real-confirm", resp.Transition.Booking.Id)
		require.Equal(t, bookingv1.BookingStatus_BOOKING_STATUS_CONFIRMED, resp.Transition.Booking.Status)
		require.True(t, resp.Transition.Transitioned)
	})
}

// ---------------------------------------------------------------------------
// AC2 — RejectBooking
// ---------------------------------------------------------------------------

func TestRejectBookingWritePath(t *testing.T) {
	t.Run("happy path renders RELEASED with slot released and refunded", func(t *testing.T) {
		w := &fakeBookingWriter{rejectView: releasedView("bk-reject")}
		srv := newWriteTestServer(w,
			&testIdentityResolver{identity: booking.CallerIdentity{ProviderID: "prov-alpha"}},
			&recordingReadAuditSink{})
		resp, err := srv.RejectBooking(writeCtx(authz.RoleProvider), &bookingv1.RejectBookingRequest{BookingId: "bk-reject"})
		require.NoError(t, err)
		require.NotNil(t, resp.Transition)
		require.True(t, resp.Transition.Transitioned)
		require.Equal(t, bookingv1.BookingStatus_BOOKING_STATUS_RELEASED, resp.Transition.Booking.Status)
		require.True(t, resp.Transition.SlotReleased)
		require.True(t, resp.Transition.Refunded)
		require.Equal(t, "bk-reject", w.bookingID)
		require.Equal(t, testWriteKid, w.caller.Kid)
	})

	t.Run("refund-port-unavailable refusal folds to Unavailable", func(t *testing.T) {
		// A real *booking.Service with no payment port refuses a HELD reject
		// with 503 (ErrRefundPortUnavailable); the fold maps 503 to the
		// Unavailable default. The row must stay HELD.
		store := booking.NewMemoryStore()
		store.SeedRow(booking.Record{
			ID: "bk-no-port", Kid: testWriteKid, ProviderID: "prov-alpha",
			ConsumerID: "cons-alpha", Status: booking.StatusHeld,
		})
		// A real deposit expectation is required so resolveDeposit succeeds
		// and the refusal comes from the missing refund port (503), not from
		// an absent deposit (422).
		store.PutDeposit("bk-no-port", booking.Money{AmountMinor: 1000, Currency: "USD"})
		srv := realWriteServer(booking.NewService(store),
			&testIdentityResolver{identity: booking.CallerIdentity{ProviderID: "prov-alpha"}})
		resp, err := srv.RejectBooking(writeCtx(authz.RoleProvider), &bookingv1.RejectBookingRequest{BookingId: "bk-no-port"})
		require.Equal(t, codes.Unavailable, status.Code(err))
		require.Nil(t, resp)
		got, getErr := store.Get(context.Background(), testWriteKid, "bk-no-port")
		require.NoError(t, getErr)
		require.Equal(t, booking.StatusHeld, got.Status, "a refused refund must leave the row HELD")
	})

	t.Run("domain sentinels map to their gRPC codes", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			err  *booking.APIError
			code codes.Code
		}{
			{"not found", &booking.APIError{Status: booking.StatusNotFound, Message: "x"}, codes.NotFound},
			{"forbidden", &booking.APIError{Status: booking.StatusForbidden, Message: "x"}, codes.PermissionDenied},
			{"unprocessable", &booking.APIError{Status: booking.StatusUnprocessable, Message: "x"}, codes.FailedPrecondition},
			{"internal", &booking.APIError{Status: booking.StatusInternal, Message: "x"}, codes.Internal},
		} {
			t.Run(tc.name, func(t *testing.T) {
				w := &fakeBookingWriter{apiErr: tc.err}
				srv := newWriteTestServer(w, &testIdentityResolver{}, &recordingReadAuditSink{})
				_, err := srv.RejectBooking(writeCtx(authz.RoleProvider), &bookingv1.RejectBookingRequest{BookingId: "bk-reject"})
				require.Equal(t, tc.code, status.Code(err))
			})
		}
	})
}

// ---------------------------------------------------------------------------
// AC3 — CancelBooking
// ---------------------------------------------------------------------------

func TestCancelBookingWritePath(t *testing.T) {
	t.Run("happy path builds the response from the domain outcome", func(t *testing.T) {
		out := booking.TransitionOutcome{
			Booking:      booking.View{ID: "bk-cancel", Status: booking.StatusCancelled, ConsumerID: "cons-alpha"},
			Transitioned: true, SlotReleased: true,
			Refund: booking.RefundSettlement{Refunded: true},
		}
		w := &fakeBookingWriter{cancelOut: out}
		srv := newWriteTestServer(w,
			&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
			&recordingReadAuditSink{})
		resp, err := srv.CancelBooking(writeCtx(), &bookingv1.CancelBookingRequest{BookingId: "bk-cancel"})
		require.NoError(t, err)
		require.Equal(t, "bk-cancel", resp.Transition.Booking.Id)
		require.Equal(t, bookingv1.BookingStatus_BOOKING_STATUS_CANCELLED, resp.Transition.Booking.Status)
		require.True(t, resp.Transition.Transitioned)
		require.True(t, resp.Transition.SlotReleased)
		require.True(t, resp.Transition.Refunded)
	})

	t.Run("canceller is server-derived from the identity-resolved caller", func(t *testing.T) {
		w := &fakeBookingWriter{cancelOut: booking.TransitionOutcome{
			Booking: booking.View{ID: "bk-cancel", Status: booking.StatusCancelled}, Transitioned: true,
		}}
		srv := newWriteTestServer(w,
			&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}},
			&recordingReadAuditSink{})
		_, err := srv.CancelBooking(writeCtx(), &bookingv1.CancelBookingRequest{BookingId: "bk-cancel"})
		require.NoError(t, err)
		// The domain derives the canceller from the Caller's tenant-local
		// sub, which the adapter populated from the JWT claims. No request
		// field can supply it (CancelBookingRequest carries booking_id only).
		canceller, derr := booking.ServerDerivedCanceller(w.caller)
		require.NoError(t, derr)
		require.Equal(t, "user-alpha", canceller)
		require.Equal(t, "cons-alpha", w.caller.ConsumerID, "consumer id comes from the identity seam")
		require.Equal(t, testWriteKid, w.caller.Kid)
	})

	t.Run("handler reads only req.BookingId", func(t *testing.T) {
		w := &fakeBookingWriter{cancelOut: booking.TransitionOutcome{
			Booking: booking.View{ID: "only-id", Status: booking.StatusCancelled}, Transitioned: true,
		}}
		srv := newWriteTestServer(w, &testIdentityResolver{}, &recordingReadAuditSink{})
		_, err := srv.CancelBooking(writeCtx(), &bookingv1.CancelBookingRequest{BookingId: "only-id"})
		require.NoError(t, err)
		require.Equal(t, "only-id", w.bookingID)
		// The caller's UserID is the JWT sub, never anything from the request.
		require.Equal(t, "user-alpha", w.caller.UserID)
	})

	t.Run("drives a real Service.Cancel from PENDING", func(t *testing.T) {
		store := booking.NewMemoryStore()
		store.SeedRow(booking.Record{
			ID: "bk-real-cancel", Kid: testWriteKid, ConsumerID: "cons-alpha",
			Status: booking.StatusPending,
		})
		srv := realWriteServer(booking.NewService(store),
			&testIdentityResolver{identity: booking.CallerIdentity{ConsumerID: "cons-alpha"}})
		resp, err := srv.CancelBooking(writeCtx(), &bookingv1.CancelBookingRequest{BookingId: "bk-real-cancel"})
		require.NoError(t, err)
		require.Equal(t, bookingv1.BookingStatus_BOOKING_STATUS_CANCELLED, resp.Transition.Booking.Status)
		require.True(t, resp.Transition.Transitioned)
		require.True(t, resp.Transition.SlotReleased)
		// A PENDING cancellation has no deposit to return.
		require.False(t, resp.Transition.Refunded)
	})
}

// ---------------------------------------------------------------------------
// AC4 — A3 authz on the wire (cross-tenant → PermissionDenied through the fold)
// ---------------------------------------------------------------------------

func TestBookingGRPCCrossTenantDenial(t *testing.T) {
	forbidden := &booking.APIError{
		Status: booking.StatusForbidden, Code: booking.CodeForbiddenCrossTenant,
		Message: "booking is not in the caller's tenant",
	}
	ctx := writeCtx(authz.RoleProvider)

	t.Run("confirm", func(t *testing.T) {
		w := &fakeBookingWriter{apiErr: forbidden}
		srv := newWriteTestServer(w, &testIdentityResolver{}, &recordingReadAuditSink{})
		resp, err := srv.ConfirmBooking(ctx, &bookingv1.ConfirmBookingRequest{BookingId: "secret-id"})
		require.Equal(t, codes.PermissionDenied, status.Code(err))
		require.Nil(t, resp)
		require.NotContains(t, status.Convert(err).Message(), "secret-id", "no cross-tenant existence oracle")
	})

	t.Run("reject", func(t *testing.T) {
		w := &fakeBookingWriter{apiErr: forbidden}
		srv := newWriteTestServer(w, &testIdentityResolver{}, &recordingReadAuditSink{})
		resp, err := srv.RejectBooking(ctx, &bookingv1.RejectBookingRequest{BookingId: "secret-id"})
		require.Equal(t, codes.PermissionDenied, status.Code(err))
		require.Nil(t, resp)
		require.NotContains(t, status.Convert(err).Message(), "secret-id")
	})

	t.Run("cancel", func(t *testing.T) {
		w := &fakeBookingWriter{apiErr: forbidden}
		srv := newWriteTestServer(w, &testIdentityResolver{}, &recordingReadAuditSink{})
		resp, err := srv.CancelBooking(ctx, &bookingv1.CancelBookingRequest{BookingId: "secret-id"})
		require.Equal(t, codes.PermissionDenied, status.Code(err))
		require.Nil(t, resp)
		require.NotContains(t, status.Convert(err).Message(), "secret-id")
	})
}

// ---------------------------------------------------------------------------
// AC5 — nil seams fail closed (no panic, no domain call)
// ---------------------------------------------------------------------------

func TestBookingGRPCNilSeamFailClosed(t *testing.T) {
	type rpcCase struct {
		name string
		call func(*BookingGRPCServer) error
	}
	rpcs := []rpcCase{
		{"confirm", func(s *BookingGRPCServer) error {
			_, err := s.ConfirmBooking(writeCtx(authz.RoleProvider), &bookingv1.ConfirmBookingRequest{BookingId: "bk-1"})
			return err
		}},
		{"reject", func(s *BookingGRPCServer) error {
			_, err := s.RejectBooking(writeCtx(authz.RoleProvider), &bookingv1.RejectBookingRequest{BookingId: "bk-1"})
			return err
		}},
		{"cancel", func(s *BookingGRPCServer) error {
			_, err := s.CancelBooking(writeCtx(), &bookingv1.CancelBookingRequest{BookingId: "bk-1"})
			return err
		}},
	}
	seams := []struct {
		name      string
		breakSeam func(*BookingGRPCServer)
	}{
		{"nil saga", func(s *BookingGRPCServer) { s.saga = nil }},
		{"nil identity", func(s *BookingGRPCServer) { s.identity = nil }},
		{"nil read audit", func(s *BookingGRPCServer) { s.readAudit = nil }},
		{"nil write seam", func(s *BookingGRPCServer) { s.write = nil }},
	}

	for _, rpc := range rpcs {
		for _, seam := range seams {
			t.Run(rpc.name+" "+seam.name, func(t *testing.T) {
				w := &fakeBookingWriter{
					confirmView: confirmedView("bk-1"), rejectView: releasedView("bk-1"),
					cancelOut: booking.TransitionOutcome{
						Booking: booking.View{ID: "bk-1", Status: booking.StatusCancelled}, Transitioned: true,
					},
				}
				srv := newWriteTestServer(w, &testIdentityResolver{}, &recordingReadAuditSink{})
				seam.breakSeam(srv)
				require.Equal(t, codes.Unavailable, status.Code(rpc.call(srv)))
				require.Zero(t, w.totalCalls(), "the domain must not be called on a refused path")
			})
		}
	}

	t.Run("a non-writer read double leaves the write seam nil", func(t *testing.T) {
		// The production constructor derives write from the read seam via a
		// type assertion. A reader that is not a *booking.Service cannot be a
		// writer, so the derived seam stays nil and the RPC fails closed.
		srv := NewBookingGRPCServerWithSeams(
			booking.NewSagaService(booking.NewMemoryStore()),
			&recordingStore{}, &testIdentityResolver{}, &recordingReadAuditSink{},
			testTenantDirWithSlug(testWriteKid), nil,
		)
		require.Nil(t, srv.write)
		_, err := srv.ConfirmBooking(writeCtx(authz.RoleProvider), &bookingv1.ConfirmBookingRequest{BookingId: "bk-1"})
		require.Equal(t, codes.Unavailable, status.Code(err))
	})
}
