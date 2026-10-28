package server

import (
	"context"
	"errors"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/bookingconfig"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// workflowRun is the narrow seam the gRPC handler uses to wait for a
// started workflow's result. client.WorkflowRun satisfies it; tests
// supply a minimal implementation backed by TestWorkflowEnvironment.
type workflowRun interface {
	Get(ctx context.Context, valuePtr any) error
	GetID() string
}

// workflowStarter is the narrow Temporal seam CreateBooking uses to
// start the booking creation saga. client.Client satisfies it via the
// adapter below; any test double that delegates to a TestWorkflowEnvironment
// also satisfies it.
type workflowStarter interface {
	ExecuteWorkflow(ctx context.Context, options client.StartWorkflowOptions, workflow any, args ...any) (workflowRun, error)
}

// adaptWorkflowClient wraps a full client.Client so it satisfies
// workflowStarter. Production wiring passes the real client here;
// the adapter is nil-safe (a nil client is treated as unconfigured).
func adaptWorkflowClient(c client.Client) workflowStarter {
	if c == nil {
		return nil
	}
	return &workflowClientAdapter{client: c}
}

type workflowClientAdapter struct {
	client client.Client
}

func (a *workflowClientAdapter) ExecuteWorkflow(ctx context.Context, options client.StartWorkflowOptions, workflow any, args ...any) (workflowRun, error) {
	run, err := a.client.ExecuteWorkflow(ctx, options, workflow, args...)
	if err != nil {
		return nil, err
	}
	return &workflowRunAdapter{run: run}, nil
}

type workflowRunAdapter struct {
	run client.WorkflowRun
}

func (a *workflowRunAdapter) Get(ctx context.Context, valuePtr any) error {
	return a.run.Get(ctx, valuePtr)
}
func (a *workflowRunAdapter) GetID() string { return a.run.GetID() }

// BookingGRPCServer implements csprng.booking.v1.BookingJourneyServiceServer.
// It adapts the booking journey service RPCs through the SAGA pipeline
// (ADR-039 D6d): CheckIdempotency → ValidateSlot → ReserveSlot, with
// sentinel→machine-code folding for API errors (D26/D26b) and
// caller-identity role gating (D25/D25b/D25c).
type BookingGRPCServer struct {
	bookingv1.UnimplementedBookingJourneyServiceServer
	service        *booking.SagaService
	identity       booking.CallerIdentityResolver
	readAudit      booking.ReadAuditSink
	workflowClient workflowStarter
}

// NewBookingGRPCServer constructs a new gRPC adapter for the booking journey service.
func NewBookingGRPCServer(service *booking.SagaService) *BookingGRPCServer {
	return &BookingGRPCServer{service: service}
}

// NewBookingGRPCServerWithSeams constructs the adapter with the identity,
// read-audit, and Temporal workflow seams wired. Used by tests and by
// production wiring once the seams are supplied.
func NewBookingGRPCServerWithSeams(service *booking.SagaService, identity booking.CallerIdentityResolver, readAudit booking.ReadAuditSink, wfClient workflowStarter) *BookingGRPCServer {
	return &BookingGRPCServer{service: service, identity: identity, readAudit: readAudit, workflowClient: wfClient}
}

// CreateBooking adapts the CreateBooking RPC. Two paths:
//
//   - Production (workflowClient != nil): ExecuteWorkflow runs the
//     booking-creation saga under its registered type "BookingCreation"
//     (booking.WorkflowTypeCreate) with opaque IDs only; the activity
//     bodies hydrate PII inside the domain layer. The handler waits for
//     the workflow to complete and returns its BookingID + FinalStatus.
//   - Direct (workflowClient == nil): calls s.service.ReserveSlot directly,
//     preserving the pre-wiring behaviour for hermetic tests and any
//     deployment that has not yet wired Temporal.
//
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
		ProviderID:       req.ProviderId,
		SlotStart:        slotStart,
		SlotEnd:          slotEnd,
		IdempotencyToken: req.IdempotencyKey,
		MaxSlotDuration:  slotEnd.Sub(slotStart),
	}

	// Resolve the caller's server-derived identity (ADR-039 D25).
	// TenantScope = kid (tenant id), ConsumerID = caller's own entity,
	// CreatedBy = tenant-local subject. These are never client-supplied.
	if s.identity == nil {
		return nil, status.Error(codes.Unavailable, "create booking: identity resolver not wired (D25)")
	}
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc.TenantID == "" {
		return nil, status.Error(codes.InvalidArgument, "create booking: missing tenant scope in context")
	}
	bRole, ok := bookingconfig.RoleFromAuthz(pickConsumerRole(tc.Roles))
	if !ok {
		return nil, status.Errorf(codes.Internal, "resolve identity: unsupported authz role %v", pickConsumerRole(tc.Roles))
	}
	ident, err := s.identity.ResolveIdentity(ctx, tc.TenantID, tc.UserID, bRole)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "resolve identity: %s", err)
	}
	creationArgs.TenantScope = tc.TenantID
	creationArgs.BookingID = booking.NewBookingID()
	creationArgs.ConsumerID = ident.ConsumerID
	creationArgs.CreatedBy = tc.UserID

	// Production path: execute the Temporal workflow end-to-end.
	if s.workflowClient != nil {
		workflowID, err := booking.CreationWorkflowID(creationArgs.TenantScope, creationArgs.BookingID)
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid booking identity: %s", err)
		}
		run, err := s.workflowClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
			ID:        workflowID,
			TaskQueue: booking.WorkflowTypeCreate,
		}, booking.WorkflowTypeCreate, creationArgs)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "workflow start: %s", err)
		}
		var result booking.CreationResult
		if err := run.Get(ctx, &result); err != nil {
			return nil, mapWorkflowErrorToGRPC(err)
		}
		return buildCreateBookingResponse(result, slotStart, slotEnd, req.ProviderId), nil
	}

	// Hermetic / pre-wiring path: direct domain call.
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

	return buildCreateBookingResponseFromReservation(reservation, slotStart, slotEnd, req.ProviderId), nil
}

// GetBooking adapts the GetBooking RPC.
func (s *BookingGRPCServer) GetBooking(ctx context.Context, req *bookingv1.GetBookingRequest) (*bookingv1.GetBookingResponse, error) {
	if s.service == nil {
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	if s.identity == nil {
		return nil, status.Error(codes.Unavailable, "get booking: identity resolver not wired (D25)")
	}
	if s.readAudit == nil {
		return nil, status.Error(codes.Unavailable, "get booking: read audit sink not wired (D30)")
	}
	// TODO: full tenant-scope + identity wiring (D25/D18b/D27b)
	return nil, status.Error(codes.Unavailable, "get booking: tenant scope resolver not wired")
}

// ConfirmBooking adapts the ConfirmBooking RPC.
func (s *BookingGRPCServer) ConfirmBooking(ctx context.Context, req *bookingv1.ConfirmBookingRequest) (*bookingv1.ConfirmBookingResponse, error) {
	if s.service == nil {
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	if s.identity == nil {
		return nil, status.Error(codes.Unavailable, "confirm booking: identity resolver not wired (D25)")
	}
	if s.readAudit == nil {
		return nil, status.Error(codes.Unavailable, "confirm booking: read audit sink not wired (D30)")
	}
	return nil, status.Error(codes.Unavailable, "confirm booking: not yet wired")
}

// RejectBooking adapts the RejectBooking RPC.
func (s *BookingGRPCServer) RejectBooking(ctx context.Context, req *bookingv1.RejectBookingRequest) (*bookingv1.RejectBookingResponse, error) {
	if s.service == nil {
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	if s.identity == nil {
		return nil, status.Error(codes.Unavailable, "reject booking: identity resolver not wired (D25)")
	}
	if s.readAudit == nil {
		return nil, status.Error(codes.Unavailable, "reject booking: read audit sink not wired (D30)")
	}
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

// buildCreateBookingResponseFromReservation builds a CreateBookingResponse
// from the direct-domain Reservation result. Shared with the workflow
// path so both execution routes return the same gRPC shape.
func buildCreateBookingResponseFromReservation(reservation booking.Reservation, slotStart, slotEnd time.Time, providerID string) *bookingv1.CreateBookingResponse {
	transition := &bookingv1.TransitionResponse{
		Booking:      &bookingv1.BookingView{},
		Transitioned: true,
	}
	transition.Booking.Id = reservation.BookingID
	statusMap := map[string]bookingv1.BookingStatus{
		"PENDING":   bookingv1.BookingStatus_BOOKING_STATUS_PENDING,
		"HELD":      bookingv1.BookingStatus_BOOKING_STATUS_HELD,
		"CONFIRMED": bookingv1.BookingStatus_BOOKING_STATUS_CONFIRMED,
		"EXPIRED":   bookingv1.BookingStatus_BOOKING_STATUS_EXPIRED,
		"CANCELLED": bookingv1.BookingStatus_BOOKING_STATUS_CANCELLED,
		"RELEASED":  bookingv1.BookingStatus_BOOKING_STATUS_RELEASED,
		"COMPLETED": bookingv1.BookingStatus_BOOKING_STATUS_COMPLETED,
		"NO_SHOW":   bookingv1.BookingStatus_BOOKING_STATUS_NO_SHOW,
	}
	if s, ok := statusMap[reservation.Status.String()]; ok {
		transition.Booking.Status = s
	} else {
		transition.Booking.Status = bookingv1.BookingStatus_BOOKING_STATUS_UNSPECIFIED
	}
	transition.Booking.SlotStartUtc = slotStart.UTC().Format(time.RFC3339)
	transition.Booking.SlotEndUtc = slotEnd.UTC().Format(time.RFC3339)
	transition.Booking.ProviderId = providerID
	return &bookingv1.CreateBookingResponse{Transition: transition}
}

// buildCreateBookingResponse builds a CreateBookingResponse from a
// CreationResult (the workflow path's return value).
func buildCreateBookingResponse(result booking.CreationResult, slotStart, slotEnd time.Time, providerID string) *bookingv1.CreateBookingResponse {
	transition := &bookingv1.TransitionResponse{
		Booking:      &bookingv1.BookingView{},
		Transitioned: true,
	}
	transition.Booking.Id = result.BookingID
	statusMap := map[string]bookingv1.BookingStatus{
		"PENDING":   bookingv1.BookingStatus_BOOKING_STATUS_PENDING,
		"HELD":      bookingv1.BookingStatus_BOOKING_STATUS_HELD,
		"CONFIRMED": bookingv1.BookingStatus_BOOKING_STATUS_CONFIRMED,
		"EXPIRED":   bookingv1.BookingStatus_BOOKING_STATUS_EXPIRED,
		"CANCELLED": bookingv1.BookingStatus_BOOKING_STATUS_CANCELLED,
		"RELEASED":  bookingv1.BookingStatus_BOOKING_STATUS_RELEASED,
		"COMPLETED": bookingv1.BookingStatus_BOOKING_STATUS_COMPLETED,
		"NO_SHOW":   bookingv1.BookingStatus_BOOKING_STATUS_NO_SHOW,
	}
	if s, ok := statusMap[result.FinalStatus.String()]; ok {
		transition.Booking.Status = s
	} else {
		transition.Booking.Status = bookingv1.BookingStatus_BOOKING_STATUS_UNSPECIFIED
	}
	transition.Booking.SlotStartUtc = slotStart.UTC().Format(time.RFC3339)
	transition.Booking.SlotEndUtc = slotEnd.UTC().Format(time.RFC3339)
	transition.Booking.ProviderId = providerID
	return &bookingv1.CreateBookingResponse{Transition: transition}
}

// mapWorkflowErrorToGRPC converts a Temporal workflow error to an
// appropriate gRPC status. Slot-unavailability from the activity layer
// is surfaced as InvalidArgument; everything else is Internal.
func mapWorkflowErrorToGRPC(err error) error {
	if err == nil {
		return nil
	}
	var appErr *temporal.ApplicationError
	if errors.As(err, &appErr) && appErr.Type() == booking.ErrorTypeSlotUnavailable {
		return status.Errorf(codes.InvalidArgument, "slot unavailable: %s", appErr.Message())
	}
	return status.Errorf(codes.Internal, "workflow execution: %s", err.Error())
}

// pickConsumerRole returns the first role in roles that is eligible to
// create a booking. The caller must already hold at least one such role;
// the gRPC auth interceptor enforces that before the handler runs.
func pickConsumerRole(roles []authz.Role) authz.Role {
	for _, r := range roles {
		switch r {
		case authz.RoleConsumer, authz.RoleProvider, authz.RoleOrgMember, authz.RoleOrgAdmin:
			return r
		}
	}
	return authz.RoleConsumer
}
