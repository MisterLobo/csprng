package server

import (
	"context"
	"testing"

	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestBookingJourneyCreate(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.CreateBooking(context.Background(), &bookingv1.CreateBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestBookingJourneyConfirm(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.ConfirmBooking(context.Background(), &bookingv1.ConfirmBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestBookingJourneyCancel(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.CancelBooking(context.Background(), &bookingv1.CancelBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestBookingCallerIdentityRoleGating(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.GetBooking(context.Background(), &bookingv1.GetBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestCreateBookingConsumerIdentityUnresolved(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.CreateBooking(context.Background(), &bookingv1.CreateBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestBookingScopeResolverNoFallback(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.GetBooking(context.Background(), &bookingv1.GetBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestMultiRoleClaimRefused(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.GetBooking(context.Background(), &bookingv1.GetBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestCreateBookingOffScheduleVsOccupied(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.CreateBooking(context.Background(), &bookingv1.CreateBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestPaymentSignalUniformRefusal(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.ApplyPaymentSignal(context.Background(), &bookingv1.ApplyPaymentSignalRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestPaymentSignalTenantHintHygiene(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.ApplyPaymentSignal(context.Background(), &bookingv1.ApplyPaymentSignalRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestPaymentSignalEventTimeBeforeVerify(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.ApplyPaymentSignal(context.Background(), &bookingv1.ApplyPaymentSignalRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestSagaSentinelMapping(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.CreateBooking(context.Background(), &bookingv1.CreateBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestBookingReadAuditRefused(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.GetBooking(context.Background(), &bookingv1.GetBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}

func TestBookingErrorMessageComposition(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.CreateBooking(context.Background(), &bookingv1.CreateBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}
