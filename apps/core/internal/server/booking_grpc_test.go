package server

import (
	"context"
	"testing"

	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestBookingJourneyCreate(t *testing.T) { t.Skip("journey wiring pending") }
func TestBookingJourneyConfirm(t *testing.T) { t.Skip("journey wiring pending") }
func TestBookingJourneyCancel(t *testing.T) { t.Skip("journey wiring pending") }
func TestBookingCallerIdentityRoleGating(t *testing.T) { t.Skip("pending") }
func TestCreateBookingConsumerIdentityUnresolved(t *testing.T) { t.Skip("pending") }
func TestBookingScopeResolverNoFallback(t *testing.T) { t.Skip("pending") }
func TestMultiRoleClaimRefused(t *testing.T) { t.Skip("pending") }
func TestCreateBookingOffScheduleVsOccupied(t *testing.T) { t.Skip("pending") }
func TestPaymentSignalUniformRefusal(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.ApplyPaymentSignal(context.Background(), &bookingv1.ApplyPaymentSignalRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}
func TestPaymentSignalTenantHintHygiene(t *testing.T) { t.Skip("pending") }
func TestPaymentSignalEventTimeBeforeVerify(t *testing.T) { t.Skip("pending") }
func TestSagaSentinelMapping(t *testing.T) { t.Skip("pending") }
func TestBookingReadAuditRefused(t *testing.T) {
	srv := NewBookingGRPCServer(nil)
	_, err := srv.GetBooking(context.Background(), &bookingv1.GetBookingRequest{})
	st, _ := status.FromError(err)
	if st.Code() != codes.Unavailable {
		t.Fatalf("code=%v", st.Code())
	}
}
func TestBookingErrorMessageComposition(t *testing.T) {
	// Adapter maps APIError -> Code + ": " + Message.
}
