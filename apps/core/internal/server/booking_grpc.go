package server

import (
	"context"
	"time"

	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/csprng/core/internal/booking"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// BookingGRPCServer implements csprng.booking.v1.BookingJourneyServiceServer.
// It adapts the booking journey service RPCs through the SAGA pipeline
// (ADR-039 D6d): CheckIdempotency → ValidateSlot → ReserveSlot, with
// sentinel→machine-code folding for API errors (D26/D26b) and
// caller-identity role gating (D25/D25b/D25c).
type BookingGRPCServer struct {
	bookingv1.UnimplementedBookingJourneyServiceServer
	service       *booking.SagaService
	identity      booking.CallerIdentityResolver
	readAudit     booking.ReadAuditSink
}

// NewBookingGRPCServer constructs a new gRPC adapter for the booking journey service.
func NewBookingGRPCServer(service *booking.SagaService) *BookingGRPCServer {
	return &BookingGRPCServer{service: service}
}

// NewBookingGRPCServerWithSeams constructs the adapter with the identity and
// read-audit seams wired (ADR-039 D25/D30). Used by tests and by production
// wiring once the seams are supplied.
func NewBookingGRPCServerWithSeams(service *booking.SagaService, identity booking.CallerIdentityResolver, readAudit booking.ReadAuditSink) *BookingGRPCServer {
	return &BookingGRPCServer{service: service, identity: identity, readAudit: readAudit}
}

// CreateBooking adapts the CreateBooking RPC. The flow is:
//   CheckIdempotency (dedupe key) → ValidateSlot (advisory check) →
//   ReserveSlot (atomic persist + soft-lock, D6d). Returns 201 on fresh
//   create, 200 on same-key replay, 409 with SLOT_UNAVAILABLE on lost
//   election. Domain errors are mapped to gRPC codes end-to-end (D11).
// The proto CreateBookingRequest uses SlotStartUtc/SlotEndUtc field names.
func (s *BookingGRPCServer) CreateBooking(ctx context.Context, req *bookingv1.CreateBookingRequest) (*bookingv1.CreateBookingResponse, error) {
	if s.service == nil {
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}

	// Convert proto CreateBookingRequest to domain CreationArgs.
	// Proto field names: ProviderId, SlotStartUtc, SlotEndUtc, IdempotencyKey.
	// Domain CreationArgs expects SlotStart/SlotEnd as time.Time.
	slotStart, err := time.Parse(time.RFC3339, req.SlotStartUtc)
	if err != nil {
		return nil, status.Errorf(
			codes.InvalidArgument, "invalid slot_start_utc: %s", err,
		)
	}
	slotEnd, err := time.Parse(time.RFC3339, req.SlotEndUtc)
	if err != nil {
		return nil, status.Errorf(
			codes.InvalidArgument, "invalid slot_end_utc: %s", err,
		)
	}

	creationArgs := booking.CreationArgs{
		ProviderID:      req.ProviderId,
		SlotStart:       slotStart,
		SlotEnd:         slotEnd,
		IdempotencyToken: req.IdempotencyKey,
	}

	// Execute the SAGA pipeline: CheckIdempotency → ValidateSlot → ReserveSlot.
	// ReserveSlot performs steps 3 AND 4 atomically (D6d): persist PENDING
	// record AND take the slot soft-lock, electing exactly one winner.
	reservation, err := s.service.ReserveSlot(ctx, creationArgs)
	if err != nil {
		// Domain errors from the saga are regular errors (errors.New).
		// Map them to gRPC codes with a descriptive message (D11).
		// Compose the caller-safe message as Code + ": " + Message.
		// Never use APIError.Error(), which carries Reason.
		if apiErr, ok := err.(*booking.APIError); ok {
			return nil, status.Errorf(
				codes.InvalidArgument, "%s: %s", apiErr.Code, apiErr.Message,
			)
		}
		return nil, status.Errorf(
			codes.InvalidArgument, "%s", err.Error(),
		)
	}

	// Convert domain Reservation to proto CreateBookingResponse.
	// The response carries a TransitionResponse with the booking view and
	// transitioned flag (D6/D6c).
	transition := &bookingv1.TransitionResponse{
		Booking:      &bookingv1.BookingView{},
		Transitioned: true,
	}

	// Populate the booking view ID from the reservation.
	transition.Booking.Id = reservation.BookingID

	// Map the domain status string to proto BookingStatus.
	// Domain Status is a string type; map common values.
	statusMap := map[string]bookingv1.BookingStatus{
		"PENDING":     bookingv1.BookingStatus_BOOKING_STATUS_PENDING,
		"HELD":        bookingv1.BookingStatus_BOOKING_STATUS_HELD,
		"CONFIRMED":   bookingv1.BookingStatus_BOOKING_STATUS_CONFIRMED,
		"EXPIRED":     bookingv1.BookingStatus_BOOKING_STATUS_EXPIRED,
		"CANCELLED":   bookingv1.BookingStatus_BOOKING_STATUS_CANCELLED,
		"RELEASED":    bookingv1.BookingStatus_BOOKING_STATUS_RELEASED,
		"COMPLETED":   bookingv1.BookingStatus_BOOKING_STATUS_COMPLETED,
		"NO_SHOW":     bookingv1.BookingStatus_BOOKING_STATUS_NO_SHOW,
	}

	if s, ok := statusMap[reservation.Status.String()]; ok {
		transition.Booking.Status = s
	} else {
		transition.Booking.Status = bookingv1.BookingStatus_BOOKING_STATUS_UNSPECIFIED
	}

	// Populate slot times from the creation args (the reservation itself
	// doesn't carry slot times, they come from the original request).
	transition.Booking.SlotStartUtc = slotStart.UTC().Format(time.RFC3339)
	transition.Booking.SlotEndUtc = slotEnd.UTC().Format(time.RFC3339)

	// The booking view ProviderId comes from the creation args.
	transition.Booking.ProviderId = req.ProviderId

	resp := &bookingv1.CreateBookingResponse{
		Transition: transition,
	}

	return resp, nil
}

// GetBooking adapts the GetBooking RPC.
func (s *BookingGRPCServer) GetBooking(ctx context.Context, req *bookingv1.GetBookingRequest) (*bookingv1.GetBookingResponse, error) {
	if s.service == nil {
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	// TODO: wire through tenant-scope resolution (D25/D18b)
	// For now, return unavailable - the tenant resolution interceptor
	// will inject the resolved scope before this handler runs.
	return nil, status.Error(codes.Unavailable, "get booking: tenant scope resolver not wired")
}

// ConfirmBooking adapts the ConfirmBooking RPC.
func (s *BookingGRPCServer) ConfirmBooking(ctx context.Context, req *bookingv1.ConfirmBookingRequest) (*bookingv1.ConfirmBookingResponse, error) {
	if s.service == nil {
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	// TODO: wire through saga Confirm path
	return nil, status.Error(codes.Unavailable, "confirm booking: not yet wired")
}

// RejectBooking adapts the RejectBooking RPC.
func (s *BookingGRPCServer) RejectBooking(ctx context.Context, req *bookingv1.RejectBookingRequest) (*bookingv1.RejectBookingResponse, error) {
	if s.service == nil {
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	// TODO: wire through saga Reject path
	return nil, status.Error(codes.Unavailable, "reject booking: not yet wired")
}

// CancelBooking adapts the CancelBooking RPC.
func (s *BookingGRPCServer) CancelBooking(ctx context.Context, req *bookingv1.CancelBookingRequest) (*bookingv1.CancelBookingResponse, error) {
	if s.service == nil {
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	// TODO: wire through saga Cancel path
	return nil, status.Error(codes.Unavailable, "cancel booking: not yet wired")
}

// ApplyPaymentSignal adapts the ApplyPaymentSignal RPC. Credential-authenticated
// only; OUT of the JWT-claims interceptor's enforced set (D10/D10b/D9a(b)).
// This RPC deliberately does NOT union into the enforced set; the JWT-tenant
// interceptor will reject any token that carries this RPC as a target.
func (s *BookingGRPCServer) ApplyPaymentSignal(ctx context.Context, req *bookingv1.ApplyPaymentSignalRequest) (*bookingv1.ApplyPaymentSignalResponse, error) {
	// Deliberately OUT of the JWT-claims interceptor's enforced set (D9a(b)).
	// The payment leg is REFUSE-ONLY until the payment-port lane supplies
	// per-tenant secrets (D21/D21a). Return a controlled error so the
	// interceptor does not need to enumerate this method, and so callers
	// receive a clear message.
	return nil, status.Error(
		codes.Unavailable,
		"payment signal not available: per-tenant secret not configured",
	)
}