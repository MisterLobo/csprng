package server

import (
	"context"
	"encoding/base64"
	"errors"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"

	audit "github.com/csprng/core/internal/audit"
	booking "github.com/csprng/core/internal/booking"
	bookingconfig "github.com/csprng/core/internal/bookingconfig"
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

// bookingReader is the narrow read-service seam the gRPC handler uses to
// fetch a booking by id. *booking.Service satisfies it. The adapter does
// NOT depend on *booking.SagaService for the read: the saga is the
// mutation workflow (ADR-039 D6d) and has no Get; adding one to the saga
// would blur the two service roles. The read is handled by the service
// whose Get does the A3 authorization and the view projection.
type bookingReader interface {
	Get(ctx context.Context, c booking.Caller, bookingID string) (booking.View, *booking.APIError)
	// List is the consumer-scoped list read (TKT-307a). *booking.Service
	// satisfies it; read stays off the saga (ADR-039 D6d).
	List(ctx context.Context, c booking.Caller, in booking.ListInput) ([]booking.View, string, *booking.APIError)
}

// bookingWriter is the narrow write-service seam the three terminal
// transitions use (TKT-051y). It is deliberately SEPARATE from bookingReader:
// the read leg (TKT-051g) and the write leg own different domain calls and
// different close bars, so one must not share the other's fate. *booking.Service
// satisfies it (Confirm service.go:710, Reject service.go:734, Cancel
// cancel.go:101); the saga does not own these transitions (ADR-039 D6d).
type bookingWriter interface {
	Confirm(ctx context.Context, c booking.Caller, bookingID string, in booking.ConfirmInput) (booking.View, *booking.APIError)
	Reject(ctx context.Context, c booking.Caller, bookingID string, in booking.RejectInput) (booking.View, *booking.APIError)
	Cancel(ctx context.Context, c booking.Caller, bookingID string, in booking.CancelInput) (booking.TransitionOutcome, *booking.APIError)
}

// BookingGRPCServer implements csprng.booking.v1.BookingJourneyServiceServer.
// It adapts the booking journey service RPCs through the SAGA pipeline
// (ADR-039 D6d) for mutations and through a read-service seam for the
// read. The read dependency is the bookingReader; the saga is the
// mutation workflow (ADR-039 D6d) and has no Get. The read-audit sink
// (booking.ReadAuditSink) is wired separately and is used to emit the
// D30e read-audit record.
type BookingGRPCServer struct {
	bookingv1.UnimplementedBookingJourneyServiceServer
	saga *booking.SagaService
	read bookingReader
	// write is the narrow terminal-transition seam (TKT-051y). Production
	// derives it from the read dependency (a *booking.Service satisfies both);
	// tests may inject a fake explicitly. A nil write fails the three write
	// RPCs closed (codes.Unavailable) without reaching the domain.
	write     bookingWriter
	identity  booking.CallerIdentityResolver
	readAudit booking.ReadAuditSink
	tenantDir authz.TenantIDDirectory
	// rolePicker selects the consumer role from the claim's roles.
	// Multi-role claims are refused (D31a). TKT-051h wires the
	// production implementation bookingconfig.SelectRole; it is the
	// default and a nil picker falls back to it too. The list path uses
	// pickCSideListRole instead: it is the unified C-side surface and
	// must admit provider and independent too.
	rolePicker     func([]authz.Role) (booking.Role, bool)
	workflowClient workflowStarter
	// timerADelay / timerBDelay are OPTIONAL dev-only saga timer overrides.
	// They are zero in every environment and are copied into CreationArgs at
	// CreateBooking; no client request field can set them. The setter lives
	// in booking_payment_advance.go; composition no longer calls it. The
	// per-action simulation override instead travels on the existing
	// WorkflowSignaller as booking.SignalTimerOverride.
	timerADelay time.Duration
	timerBDelay time.Duration

	// advance is the dev-only booking-payment orchestrator (TKT-156f). It is
	// nil in production: the composition-root selector fails closed, so
	// SimulateBookingPayment answers Unavailable even if the env gate is
	// bypassed. Kept in its own alignment group so gofmt leaves the field
	// declaration byte-exact.
	advance *noopBookingAdvance
}

// NewBookingGRPCServer constructs a new gRPC adapter for the booking journey
// service. Retains the three-argument shape for the mutation RPCs
// (CreateBooking, ConfirmBooking, RejectBooking, CancelBooking); it is not
// used for the read path, which goes through NewBookingGRPCServerWithSeams.
func NewBookingGRPCServer(service *booking.SagaService) *BookingGRPCServer {
	return &BookingGRPCServer{saga: service}
}

// NewBookingGRPCServerWithSeams constructs the adapter with all five seams
// wired. Used by production composition and tests; the read dependency and
// the tenant directory are never nil on the read path.
func NewBookingGRPCServerWithSeams(saga *booking.SagaService, read bookingReader, identity booking.CallerIdentityResolver, readAudit booking.ReadAuditSink, tenantDir authz.TenantIDDirectory, workflowClient workflowStarter) *BookingGRPCServer {
	srv := &BookingGRPCServer{saga: saga, read: read, identity: identity, readAudit: readAudit, tenantDir: tenantDir, workflowClient: workflowClient, rolePicker: bookingconfig.SelectRole}
	// Production supplies *booking.Service as the read dependency; it also
	// satisfies bookingWriter. Deriving the write seam here keeps the
	// constructor signature (and server.go's production composition)
	// unchanged while giving the three write RPCs a narrow, separately
	// mockable dependency. A read double that is not a writer leaves write
	// nil, which the handlers answer with codes.Unavailable (fail closed).
	if w, ok := read.(bookingWriter); ok {
		srv.write = w
	}
	return srv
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
	if s.saga == nil {
		logCoreExit("booking.CreateBooking", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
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

	// Validate envelope (closed set) if present.
	if _, err := booking.ValidateEnvelope(req.BookingEnvelope); err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "%s: %s", err.Code, err.Message)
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
	bRole, ok := bookingconfig.SelectRole(tc.Roles)
	if !ok {
		return nil, status.Error(codes.Unavailable, "create booking: multi-role claim is not permitted")
	}
	ident, err := s.identity.ResolveIdentity(ctx, tc.TenantID, tc.UserID, bRole)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "resolve identity: %s", err)
	}
	// TKT-396 R12: a resolved identity with no ConsumerID cannot create
	// a booking. Refuse before any saga/workflow start so a provider-role
	// or ambiguous claim cannot produce a 201 followed by a saga failure
	// and an orphan booking row (precedent consumer_payment_grpc.go:156).
	if ident.ConsumerID == "" {
		return nil, status.Error(codes.FailedPrecondition, "create booking: consumer identity not resolved")
	}
	creationArgs.TenantScope = tc.TenantID
	creationArgs.BookingID = booking.NewBookingID()
	creationArgs.ConsumerID = ident.ConsumerID
	creationArgs.CreatedBy = tc.UserID

	// Production path: execute the Temporal workflow end-to-end.
	if s.workflowClient != nil {
		// Dev-only timer overrides are injected server-side immediately
		// before the workflow starts. Both are zero in production, which
		// keeps the production timer constants in force.
		creationArgs.TimerADelay = s.timerADelay
		creationArgs.TimerBDelay = s.timerBDelay
		workflowID, err := booking.CreationWorkflowID(creationArgs.TenantScope, creationArgs.BookingID)
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid booking identity: %s", err)
		}
		_, err = s.workflowClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
			ID:        workflowID,
			TaskQueue: booking.WorkflowTypeCreate,
		}, booking.WorkflowTypeCreate, creationArgs)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "workflow start: %s", err)
		}
		result := booking.CreationResult{
			BookingID:   creationArgs.BookingID,
			FinalStatus: booking.StatusPending,
		}
		return buildCreateBookingResponse(result, slotStart, slotEnd, req.ProviderId), nil
	}

	// Hermetic / pre-wiring path: direct domain call.
	reservation, err := s.saga.ReserveSlot(ctx, creationArgs)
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
//
// Flow (D30e order):
//
//  1. Reject nil seams with codes.Unavailable (never panic).
//  2. Read the authz.TenantContext from the incoming context; parse
//     TenantID to uuid.UUID; resolve through authz.TenantIDDirectory.
//     ResolveTenantByID to TenantResolution.Slug. Failure fails closed.
//  3. Select the caller role via bookingconfig.SelectRole (TKT-051h) from
//     the claim's roles; a multi-role claim is refused per D31a.
//  4. Resolve the caller identity via booking.CallerIdentityResolver.ResolveIdentity
//     (TKT-051h) only for the ids the selected role is entitled to (D25b).
//  5. Audit-capability decision: if the read-audit sink is nil, or is a
//     SignedReadAuditSink with a nil logger, return codes.Unavailable with
//     the BOOKING_READ_AUDIT_UNAVAILABLE machine code before store.Get and
//     before authorization.
//  6. Call read.Get(ctx, caller, req.BookingId).
//  7. Map the returned *booking.APIError through the sentinel→machine-code
//     fold; on success, emit the read-audit record through the sink.
func (s *BookingGRPCServer) GetBooking(ctx context.Context, req *bookingv1.GetBookingRequest) (*bookingv1.GetBookingResponse, error) {
	if s.saga == nil {
		logCoreExit("booking.GetBooking", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	if s.read == nil {
		return nil, status.Error(codes.Unavailable, "get booking: read service not wired")
	}
	if s.identity == nil {
		return nil, status.Error(codes.Unavailable, "get booking: identity resolver not wired (D25)")
	}
	if s.readAudit == nil {
		return nil, status.Error(codes.Unavailable, "get booking: read audit sink not wired (D30)")
	}

	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc.TenantID == "" {
		return nil, status.Error(codes.InvalidArgument, "get booking: missing tenant scope in context")
	}
	tenantID, err := uuid.Parse(tc.TenantID)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "get booking: tenant_id claim is not a UUID")
	}
	_, err = s.tenantDir.ResolveTenantByID(ctx, tenantID)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "get booking: tenant scope resolution failed")
	}

	role, ok := s.rolePicker(tc.Roles)
	if !ok {
		role, ok = bookingconfig.SelectRole(tc.Roles)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "get booking: multi-role claim is not permitted")
		}
	}

	ident, err := s.identity.ResolveIdentity(ctx, tc.TenantID, tc.UserID, role)
	if err != nil {
		logBookingFailure("booking.GetBooking.resolve", classifyBookingCause(err), tc.UserID)
		return nil, status.Error(codes.Internal, "get booking: resolve identity: "+err.Error())
	}

	// Audit-capability decision must run before store.Get and before
	// authorization (D30e). The adapter has already asserted the sink is
	// non-nil; now it must assert it is able to accept a record.
	if !s.auditCanAccept() {
		return nil, status.Error(codes.Unavailable, "get booking: read audit sink unavailable")
	}

	caller := booking.Caller{
		Kid:           tc.TenantID,
		Role:          role,
		UserID:        tc.UserID,
		ProviderID:    ident.ProviderID,
		ConsumerID:    ident.ConsumerID,
		OrgID:         ident.OrgID,
		Authenticated: true,
	}

	view, apiErr := s.read.Get(ctx, caller, req.BookingId)
	if apiErr != nil {
		return nil, mapAPIErrorToGRPC(apiErr)
	}

	// On success, emit the read-audit record through the sink.
	rec := booking.ReadAuditRecord{
		ResourceID:  req.BookingId,
		TenantScope: caller.Kid,
		Sub:         tc.UserID,
		Action:      audit.ActionBookingRead,
	}
	if err := s.readAudit.Record(ctx, rec); err != nil {
		return nil, status.Error(codes.Unavailable, "get booking: emit read audit: "+err.Error())
	}

	return &bookingv1.GetBookingResponse{Booking: toProtoBookingView(view, consumerCarrierAllowed(caller, view))}, nil
}

// consumerCarrierAllowed pins ADR-039a D1: the response-side consumer id goes
// only to a verified caller with the owning Consumer role whose own
// server-derived consumer id matches this booking row. Entitled providers,
// org/platform admins and non-owning consumers get no carrier. The decision is
// made at the entitled GetBooking call site, never inside the mapper, so a
// static "always emit" producer cannot disclose the row's consumer id.
func consumerCarrierAllowed(caller booking.Caller, view booking.View) bool {
	return caller.Role == booking.RoleConsumer && caller.ConsumerID == view.ConsumerID
}

// toProtoBookingView projects a domain View onto the proto BookingView
// (shared by GetBooking and ListBookings so the two reads cannot drift).
// includeConsumerID is the ADR-039a D3 gate: only the verified, entitled
// detail read passes it true; list and transition projections pass false and
// therefore omit the field entirely (absent, never an empty string).
func toProtoBookingView(view booking.View, includeConsumerID bool) *bookingv1.BookingView {
	pb := &bookingv1.BookingView{
		Id:              view.ID,
		ProviderId:      view.ProviderID,
		OrgId:           nonEmptyPtr(view.OrgID),
		SlotStartUtc:    view.SlotStart.UTC().Format(time.RFC3339),
		SlotEndUtc:      view.SlotEnd.UTC().Format(time.RFC3339),
		Status:          toProtoStatus(view.Status),
		CreatedAt:       view.CreatedAt.UTC().Format(time.RFC3339),
		ConfirmedAt:     timePtr(view.ConfirmedAt),
		CancelledAt:     timePtr(view.CancelledAt),
		CancelReason:    nonEmptyPtr(view.CancelReason),
		SlotOccupied:    view.SlotOccupied,
		BookingEnvelope: toProtoEnvelope(view.Envelope),
	}
	if includeConsumerID {
		pb.ConsumerId = nonEmptyPtr(view.ConsumerID)
	}
	return pb
}

// ListBookings adapts the ListBookings RPC (TKT-307a, widened 2026-11-23),
// following GetBooking's exact order: nil seams → codes.Unavailable;
// TenantContextFrom → UUID parse → ResolveTenantByID (failure fails
// closed); C-side role pick via pickCSideListRole (one C-side role only;
// provider and independent resolve to the provider booking role);
// ResolveIdentity; audit-capability check before the store call;
// read.List; mapAPIErrorToGRPC on error. One read-audit record per
// list call (ResourceID "bookings-list"), emitted after a successful
// list; emit failure → codes.Unavailable.
func (s *BookingGRPCServer) ListBookings(ctx context.Context, req *bookingv1.ListBookingsRequest) (*bookingv1.ListBookingsResponse, error) {
	if s.saga == nil {
		logCoreExit("booking.ListBookings", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	if s.read == nil {
		return nil, status.Error(codes.Unavailable, "list bookings: read service not wired")
	}
	if s.identity == nil {
		return nil, status.Error(codes.Unavailable, "list bookings: identity resolver not wired (D25)")
	}
	if s.readAudit == nil {
		return nil, status.Error(codes.Unavailable, "list bookings: read audit sink not wired (D30)")
	}
	if s.tenantDir == nil {
		return nil, status.Error(codes.Unavailable, "list bookings: tenant directory not wired")
	}

	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc.TenantID == "" {
		return nil, status.Error(codes.InvalidArgument, "list bookings: missing tenant scope in context")
	}
	tenantID, err := uuid.Parse(tc.TenantID)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "list bookings: tenant_id claim is not a UUID")
	}
	_, err = s.tenantDir.ResolveTenantByID(ctx, tenantID)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "list bookings: tenant scope resolution failed")
	}

	// One unified list surface serves every C-side actor (2026-11-23
	// ruling): consumer, provider and independent. The strict picker
	// resolves a single C-side role — independent maps to the provider
	// booking role via RoleFromAuthz — and fails closed on an ambiguous
	// (two distinct C-side roles) or unknown/no-C-side-role claim instead
	// of resolving by precedence or defaulting to consumer. B-side roles
	// never decide C-side scope; the service denies them independently.
	role, ok := pickCSideListRole(tc.Roles)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "list bookings: a single C-side role is required")
	}

	ident, err := s.identity.ResolveIdentity(ctx, tc.TenantID, tc.UserID, role)
	if err != nil {
		logBookingFailure("booking.ListBookings.resolve", classifyBookingCause(err), tc.UserID)
		return nil, status.Error(codes.Internal, "list bookings: resolve identity: "+err.Error())
	}

	if !s.auditCanAccept() {
		return nil, status.Error(codes.Unavailable, "list bookings: read audit sink unavailable")
	}

	caller := booking.Caller{
		Kid:           tc.TenantID,
		Role:          role,
		UserID:        tc.UserID,
		ProviderID:    ident.ProviderID,
		ConsumerID:    ident.ConsumerID,
		OrgID:         ident.OrgID,
		Authenticated: true,
	}

	views, next, apiErr := s.read.List(ctx, caller, booking.ListInput{
		Cursor:   req.Cursor,
		PageSize: int(req.PageSize),
	})
	if apiErr != nil {
		return nil, mapAPIErrorToGRPC(apiErr)
	}

	rec := booking.ReadAuditRecord{
		ResourceID:  "bookings-list",
		TenantScope: caller.Kid,
		Sub:         tc.UserID,
		Action:      audit.ActionBookingRead,
	}
	if err := s.readAudit.Record(ctx, rec); err != nil {
		return nil, status.Error(codes.Unavailable, "list bookings: emit read audit: "+err.Error())
	}

	out := make([]*bookingv1.BookingView, 0, len(views))
	for _, view := range views {
		out = append(out, toProtoBookingView(view, false))
	}
	return &bookingv1.ListBookingsResponse{Bookings: out, NextCursor: next}, nil
}

// toProtoEnvelope maps the domain Envelope onto the proto BookingEnvelope
// (TKT-051q). Byte fields are base64url (no padding) encoded, matching
// ValidateEnvelope's decoder; alg/version are stamped from the domain
// constants, the single source. Nil in, nil out.
func toProtoEnvelope(env *booking.Envelope) *bookingv1.BookingEnvelope {
	if env == nil {
		return nil
	}
	alg := booking.EnvAlg
	version := int32(booking.EnvVersion)
	encode := func(b []byte) *string {
		if len(b) == 0 {
			return nil
		}
		s := base64.RawURLEncoding.EncodeToString(b)
		return &s
	}
	return &bookingv1.BookingEnvelope{
		Alg:                                     &alg,
		Version:                                 &version,
		BookingId:                               nonEmptyPtr(env.BookingID),
		CiphertextEphemeralB64:                  encode(env.CiphertextEphemeral),
		CiphertextEphemeralNonceB64:             encode(env.CiphertextEphemeralNonce),
		CiphertextLtB64:                         encode(env.CiphertextLT),
		CiphertextLtNonceB64:                    encode(env.CiphertextLTNonce),
		DhSaltB64:                               encode(env.DHSalt),
		EphemeralConsumerPubkeyB64:              encode(env.EphemeralConsumerPubkey),
		EphemeralConsumerWrappedPrivkeyB64:      encode(env.EphemeralConsumerWrappedPrivkey),
		EphemeralConsumerWrappedPrivkeyNonceB64: encode(env.EphemeralConsumerWrappedPrivkeyNonce),
	}
}

// toProtoStatus maps the domain booking.Status to the proto
// bookingv1.BookingStatus.
func toProtoStatus(s booking.Status) bookingv1.BookingStatus {
	switch s {
	case booking.StatusPending:
		return bookingv1.BookingStatus_BOOKING_STATUS_PENDING
	case booking.StatusHeld:
		return bookingv1.BookingStatus_BOOKING_STATUS_HELD
	case booking.StatusConfirmed:
		return bookingv1.BookingStatus_BOOKING_STATUS_CONFIRMED
	case booking.StatusExpired:
		return bookingv1.BookingStatus_BOOKING_STATUS_EXPIRED
	case booking.StatusCancelled:
		return bookingv1.BookingStatus_BOOKING_STATUS_CANCELLED
	case booking.StatusReleased:
		return bookingv1.BookingStatus_BOOKING_STATUS_RELEASED
	case booking.StatusCompleted:
		return bookingv1.BookingStatus_BOOKING_STATUS_COMPLETED
	case booking.StatusNoShow:
		return bookingv1.BookingStatus_BOOKING_STATUS_NO_SHOW
	default:
		return bookingv1.BookingStatus_BOOKING_STATUS_UNSPECIFIED
	}
}

// nonEmptyPtr returns a *string pointing at s, or nil when s is empty.
func nonEmptyPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// timePtr converts a *time.Time to *string, formatting as RFC3339 when
// non-nil.
func timePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

// mapAPIErrorToGRPC maps a domain *booking.APIError to a gRPC status. The
// mapping preserves the existing sentinel→machine-code fold so clients
// branch on the machine code rather than the message.
func mapAPIErrorToGRPC(apiErr *booking.APIError) error {
	if apiErr == nil {
		return nil
	}
	switch apiErr.Status {
	case booking.StatusUnauthorized:
		return status.Error(codes.Unauthenticated, apiErr.Message)
	case booking.StatusNotFound:
		return status.Error(codes.NotFound, apiErr.Message)
	case booking.StatusForbidden:
		return status.Error(codes.PermissionDenied, apiErr.Message)
	case booking.StatusConflict:
		return status.Error(codes.Aborted, apiErr.Message)
	case booking.StatusUnprocessable:
		return status.Error(codes.FailedPrecondition, apiErr.Message)
	case booking.StatusInternal:
		return status.Error(codes.Internal, apiErr.Message)
	case booking.StatusUnavailable:
		return status.Error(codes.Unavailable, apiErr.Message)
	default:
		// Unknown API status is the closed "other" class — never the raw
		// Message prose, which must not reach the log (R10).
		logBookingFailure("booking.mapAPIErrorToGRPC", bookingCauseOther, "")
		return status.Error(codes.Unavailable, apiErr.Message)
	}
}

// auditCanAccept reports whether the read-audit sink (which the adapter has
// already asserted is non-nil) is able to accept a record. A non-nil
// SignedReadAuditSink with a non-nil logger is able; a nil logger is not.
func (s *BookingGRPCServer) auditCanAccept() bool {
	if s.readAudit == nil {
		return false
	}
	if signed, ok := s.readAudit.(*booking.SignedReadAuditSink); ok {
		return signed.Logger != nil
	}
	// Any other implementation is assumed able to accept; the adapter's
	// construction is the only gate that matters for the read path.
	return true
}

// writeCaller resolves the server-derived Caller for a write RPC, mirroring
// GetBooking's exact order: tenant scope from the context (never the request),
// UUID parse, ResolveTenantByID, role selection (D31a), identity resolution
// (D25b). Every Caller field is server-derived; no field of any write request
// is read beyond booking_id. The rpc label is only used in caller-safe error
// messages.
func (s *BookingGRPCServer) writeCaller(ctx context.Context, rpc string) (booking.Caller, error) {
	if s.tenantDir == nil {
		return booking.Caller{}, status.Error(codes.Unavailable, rpc+": tenant directory not wired")
	}
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc.TenantID == "" {
		return booking.Caller{}, status.Error(codes.InvalidArgument, rpc+": missing tenant scope in context")
	}
	tenantID, err := uuid.Parse(tc.TenantID)
	if err != nil {
		return booking.Caller{}, status.Error(codes.Unauthenticated, rpc+": tenant_id claim is not a UUID")
	}
	_, err = s.tenantDir.ResolveTenantByID(ctx, tenantID)
	if err != nil {
		return booking.Caller{}, status.Error(codes.Unauthenticated, rpc+": tenant scope resolution failed")
	}
	role, ok := s.rolePicker(tc.Roles)
	if !ok {
		role, ok = bookingconfig.SelectRole(tc.Roles)
		if !ok {
			return booking.Caller{}, status.Error(codes.Unauthenticated, rpc+": multi-role claim is not permitted")
		}
	}
	ident, err := s.identity.ResolveIdentity(ctx, tc.TenantID, tc.UserID, role)
	if err != nil {
		logBookingFailure("booking.writeCaller.resolve", classifyBookingCause(err), tc.UserID)
		return booking.Caller{}, status.Error(codes.Internal, rpc+": resolve identity: "+err.Error())
	}
	return booking.Caller{
		Kid:           tc.TenantID,
		Role:          role,
		UserID:        tc.UserID,
		ProviderID:    ident.ProviderID,
		ConsumerID:    ident.ConsumerID,
		OrgID:         ident.OrgID,
		Authenticated: true,
	}, nil
}

// transitionFromView assembles a TransitionResponse from a domain View.
// Confirm/Reject project the TransitionOutcome down to a View, so the two
// derived flags come from the reached state, not from an adapter-side rule:
// slot_released is the inverse of SlotOccupied, and refunded is true exactly
// for the RELEASED terminal state (a reject that succeeded necessarily
// settled its deposit through the domain's refund-first path — a refusal
// leaves the row HELD and never returns a View).
func transitionFromView(view booking.View) *bookingv1.TransitionResponse {
	return &bookingv1.TransitionResponse{
		Booking:      toProtoBookingView(view, false),
		Transitioned: true,
		SlotReleased: !view.SlotOccupied,
		Refunded:     view.Status == booking.StatusReleased,
	}
}

// transitionFromOutcome assembles a TransitionResponse from a full domain
// TransitionOutcome (the Cancel path). Every flag is copied from the domain
// result; none is recomputed in the adapter.
func transitionFromOutcome(out booking.TransitionOutcome) *bookingv1.TransitionResponse {
	return &bookingv1.TransitionResponse{
		Booking:      toProtoBookingView(out.Booking, false),
		Transitioned: out.Transitioned,
		SlotReleased: out.SlotReleased,
		Refunded:     out.Refund.Refunded,
	}
}

// ConfirmBooking adapts the ConfirmBooking RPC. Flow (same seam order as
// GetBooking): nil seams → codes.Unavailable; server-derived Caller; the
// D30e audit-capability decision BEFORE the domain call; Service.Confirm;
// *APIError through the sentinel fold; TransitionResponse from the View.
func (s *BookingGRPCServer) ConfirmBooking(ctx context.Context, req *bookingv1.ConfirmBookingRequest) (*bookingv1.ConfirmBookingResponse, error) {
	if s.saga == nil {
		logCoreExit("booking.ConfirmBooking", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	if s.identity == nil {
		return nil, status.Error(codes.Unavailable, "confirm booking: identity resolver not wired (D25)")
	}
	if s.readAudit == nil {
		return nil, status.Error(codes.Unavailable, "confirm booking: read audit sink not wired (D30)")
	}
	if s.write == nil {
		return nil, status.Error(codes.Unavailable, "confirm booking: write service not wired")
	}

	caller, err := s.writeCaller(ctx, "confirm booking")
	if err != nil {
		return nil, err
	}
	if !s.auditCanAccept() {
		return nil, status.Error(codes.Unavailable, "confirm booking: read audit sink unavailable")
	}

	view, apiErr := s.write.Confirm(ctx, caller, req.BookingId, booking.ConfirmInput{})
	if apiErr != nil {
		return nil, mapAPIErrorToGRPC(apiErr)
	}
	return &bookingv1.ConfirmBookingResponse{Transition: transitionFromView(view)}, nil
}

// RejectBooking adapts the RejectBooking RPC. Same flow as ConfirmBooking,
// through Service.Reject. The refund-first ordering and the 503 refusal when
// no payment port is wired belong to the domain; the adapter only folds the
// *APIError and renders the returned View.
func (s *BookingGRPCServer) RejectBooking(ctx context.Context, req *bookingv1.RejectBookingRequest) (*bookingv1.RejectBookingResponse, error) {
	if s.saga == nil {
		logCoreExit("booking.RejectBooking", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	if s.identity == nil {
		return nil, status.Error(codes.Unavailable, "reject booking: identity resolver not wired (D25)")
	}
	if s.readAudit == nil {
		return nil, status.Error(codes.Unavailable, "reject booking: read audit sink not wired (D30)")
	}
	if s.write == nil {
		return nil, status.Error(codes.Unavailable, "reject booking: write service not wired")
	}

	caller, err := s.writeCaller(ctx, "reject booking")
	if err != nil {
		return nil, err
	}
	if !s.auditCanAccept() {
		return nil, status.Error(codes.Unavailable, "reject booking: read audit sink unavailable")
	}

	view, apiErr := s.write.Reject(ctx, caller, req.BookingId, booking.RejectInput{})
	if apiErr != nil {
		return nil, mapAPIErrorToGRPC(apiErr)
	}
	return &bookingv1.RejectBookingResponse{Transition: transitionFromView(view)}, nil
}

// CancelBooking adapts the CancelBooking RPC. Service.Cancel derives the
// canceller from the authenticated Caller (A3) and returns a full
// TransitionOutcome; the adapter copies its flags and never reads an actor
// field from the request (CancelBookingRequest carries only booking_id).
func (s *BookingGRPCServer) CancelBooking(ctx context.Context, req *bookingv1.CancelBookingRequest) (*bookingv1.CancelBookingResponse, error) {
	if s.saga == nil {
		logCoreExit("booking.CancelBooking", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "booking saga service not available")
	}
	if s.identity == nil {
		return nil, status.Error(codes.Unavailable, "cancel booking: identity resolver not wired (D25)")
	}
	if s.readAudit == nil {
		return nil, status.Error(codes.Unavailable, "cancel booking: read audit sink not wired (D30)")
	}
	if s.write == nil {
		return nil, status.Error(codes.Unavailable, "cancel booking: write service not wired")
	}

	caller, err := s.writeCaller(ctx, "cancel booking")
	if err != nil {
		return nil, err
	}
	if !s.auditCanAccept() {
		return nil, status.Error(codes.Unavailable, "cancel booking: read audit sink unavailable")
	}

	out, apiErr := s.write.Cancel(ctx, caller, req.BookingId, booking.CancelInput{})
	if apiErr != nil {
		return nil, mapAPIErrorToGRPC(apiErr)
	}
	return &bookingv1.CancelBookingResponse{Transition: transitionFromOutcome(out)}, nil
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
	logCoreExit("booking.ApplyPaymentSignal", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
	return nil, status.Error(
		codes.Unavailable,
		"payment signal not available: per-tenant secret not configured",
	)
}

// buildCreateBookingResponseFromReservation builds a CreateBookingResponse
// from the direct-domain Reservation result. Shared with the workflow
// path so both execution routes return the same gRPC shape.
//
// created_at is stamped at the transition instant (TKT-051v): the
// fire-and-forget leg answers before persistence, so the build instant
// is the anchor. hold_expires_at derives from that anchor —
// +TimerAPendingExpiry (PENDING) / +TimerBHoldExpiry (HELD), absent
// otherwise. A replay answered from a persisted record carries the
// record's stamp as its anchor, never re-stamped.
func buildCreateBookingResponseFromReservation(reservation booking.Reservation, slotStart, slotEnd time.Time, providerID string) *bookingv1.CreateBookingResponse {
	return buildCreateBookingResponseWith(booking.CreationResult{
		BookingID:   reservation.BookingID,
		FinalStatus: reservation.Status,
	}, slotStart, slotEnd, providerID)
}

// buildCreateBookingResponse builds a CreateBookingResponse from a
// CreationResult (the workflow path's return value). The fresh stamp
// is taken at build time (TKT-051v); see
// buildCreateBookingResponseFromReservation for the derivation rule.
func buildCreateBookingResponse(result booking.CreationResult, slotStart, slotEnd time.Time, providerID string) *bookingv1.CreateBookingResponse {
	return buildCreateBookingResponseWith(result, slotStart, slotEnd, providerID)
}

// buildCreateBookingResponseWith is the shared assembler for the two
// create-response builders. It stamps created_at at the build instant
// and derives hold_expires_at from that anchor per the answered status.
func buildCreateBookingResponseWith(result booking.CreationResult, slotStart, slotEnd time.Time, providerID string) *bookingv1.CreateBookingResponse {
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
	anchor := time.Now().UTC()
	transition.Booking.CreatedAt = anchor.Format(time.RFC3339)
	transition.Booking.HoldExpiresAt = holdExpiryPtr(anchor, transition.Booking.Status)
	return &bookingv1.CreateBookingResponse{Transition: transition}
}

// holdExpiryPtr derives hold_expires_at from the anchor (the answer's
// created_at) per the answered status: Timer-A for PENDING, Timer-B
// for HELD, nil when no expiry timer applies (TKT-051v).
func holdExpiryPtr(anchor time.Time, status bookingv1.BookingStatus) *string {
	var expiry time.Time
	switch status {
	case bookingv1.BookingStatus_BOOKING_STATUS_PENDING:
		expiry = anchor.Add(booking.TimerAPendingExpiry)
	case bookingv1.BookingStatus_BOOKING_STATUS_HELD:
		expiry = anchor.Add(booking.TimerBHoldExpiry)
	default:
		return nil
	}
	s := expiry.UTC().Format(time.RFC3339)
	return &s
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

// pickCSideListRole resolves the single C-side role of a claim for the
// bookings-list read (TKT-307a widening, 2026-11-23 unified-page ruling).
//
// C-side roles are c.consumer, c.provider and c.independent. RoleFromAuthz
// maps c.independent to the provider booking role, so both provider-shaped
// actors collapse to RoleProvider and resolve their own ProviderID; a
// consumer resolves to RoleConsumer and its own ConsumerID. Non-bookable
// and B-side authz roles (b1 platform admin, b2 org member/admin, unknown
// roles) do not decide C-side scope and are ignored here — the service
// still denies a B-side role if one is ever passed to it.
//
// The picker is strict in both directions: two DISTINCT C-side roles are
// ambiguous (no precedence pick — the caller would have two own-data
// scopes), and no C-side role at all is refuse-by-default (never a zero
// value or a default consumer). provider+independent is a single distinct
// role (RoleProvider) with a single scope, so it is not ambiguous.
func pickCSideListRole(roles []authz.Role) (booking.Role, bool) {
	var consumer, provider bool
	for _, r := range roles {
		bc, ok := bookingconfig.RoleFromAuthz(r)
		if !ok || !bc.IsValid() {
			continue
		}
		switch bc {
		case booking.RoleConsumer:
			consumer = true
		case booking.RoleProvider:
			provider = true
		default:
			continue // B-side booking roles are out of C-side scope.
		}
		if consumer && provider {
			return "", false
		}
	}
	switch {
	case consumer && !provider:
		return booking.RoleConsumer, true
	case provider && !consumer:
		return booking.RoleProvider, true
	default:
		return "", false
	}
}

func adaptWorkflowClient(c client.Client) workflowStarter {
	if c == nil {
		return nil
	}
	return &temporalWorkflowStarter{client: c}
}

type temporalWorkflowStarter struct {
	client client.Client
}

func (t *temporalWorkflowStarter) ExecuteWorkflow(ctx context.Context, options client.StartWorkflowOptions, workflow any, args ...any) (workflowRun, error) {
	return t.client.ExecuteWorkflow(ctx, options, workflow, args...)
}

// SignalWorkflow exposes the same client's narrow signalling half to the
// live-session cancel carrier (TKT-207ac). No new signal type is defined.
func (t *temporalWorkflowStarter) SignalWorkflow(ctx context.Context, workflowID, runID, signalName string, arg any) error {
	return t.client.SignalWorkflow(ctx, workflowID, runID, signalName, arg)
}
