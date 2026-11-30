package server

import (
	"context"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/booking"
	bookingconfig "github.com/csprng/core/internal/bookingconfig"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// simulateBookingPaymentRPC is the wire full-method name passed to the one
// established caller-building seam. It is a literal memo of the generated
// constant's value, not a second source of routing truth: the interceptor
// and the service descriptor both use the generated constant.
const simulateBookingPaymentRPC = "/csprng.booking.v1.BookingJourneyService/SimulateBookingPayment"

// SimulateBookingPayment is the dev-only consumer endpoint that advances one
// of the caller's own PENDING bookings through the TKT-156e noop seam. This
// file is a thin adapter only: it gates, derives the caller from validated
// claims, enforces consumer ownership through the caller-scoped read, and
// delegates. Every money and identity decision lives in the reused seams and
// the orchestrator; none is reimplemented here.
func (s *BookingGRPCServer) SimulateBookingPayment(ctx context.Context, req *bookingv1.SimulateBookingPaymentRequest) (*bookingv1.SimulateBookingPaymentResponse, error) {
	// 1. The environment gate runs FIRST. In production it refuses before
	// any row is read or written and before any adapter is constructed; the
	// wire reason is deliberately mask-only.
	if err := checkBookingPaymentNoopGate(); err != nil {
		logCoreExit("booking.SimulateBookingPayment", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "payment simulation not available")
	}

	bookingID := req.GetBookingId()

	// 2. Role comes from the validated claims, never from the request. Both
	// a non-bookable/multi-role claim and any role other than consumer are
	// refused with the same opaque reason.
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok {
		logCoreExit("booking.SimulateBookingPayment", coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusPermissionDenied)
		return nil, status.Error(codes.PermissionDenied, "payment simulation not permitted")
	}
	role, ok := bookingconfig.SelectRole(tc.Roles)
	if !ok || role != booking.RoleConsumer {
		logCoreExit("booking.SimulateBookingPayment", coreReasonAuthClaimDenied, coreCauseRoleDenied, coreStatusPermissionDenied)
		return nil, status.Error(codes.PermissionDenied, "payment simulation not permitted")
	}

	// 3. The established seam resolves tenant scope, validates the tenant
	// directory, selects the role and builds the server-derived Caller. No
	// second identity resolution happens here, and no request field carries
	// an identity.
	if s.tenantDir == nil || s.identity == nil {
		logCoreExit("booking.SimulateBookingPayment", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "payment simulation: identity seams not wired")
	}
	caller, err := s.writeCaller(ctx, simulateBookingPaymentRPC)
	if err != nil {
		logCoreExit("booking.SimulateBookingPayment", coreReasonIdentityResolveFailed, coreCauseIdentityNotFound, coreStatusUnauthenticated)
		return nil, err
	}
	if s.read == nil {
		logCoreExit("booking.SimulateBookingPayment", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "payment simulation: read service not wired")
	}

	// 4. The read is scoped by the Caller, never a raw kid. Ownership is a
	// server-side equality check against the row's own consumer id; an empty
	// derived id is refused as well.
	row, apiErr := s.read.Get(ctx, caller, bookingID)
	if apiErr != nil {
		logCoreExit("booking.SimulateBookingPayment", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, mapAPIErrorToGRPC(apiErr)
	}
	if caller.ConsumerID == "" || caller.ConsumerID != row.ConsumerID {
		logCoreExit("booking.SimulateBookingPayment", coreReasonAuthClaimDenied, coreCauseMembershipDenied, coreStatusPermissionDenied)
		return nil, status.Error(codes.PermissionDenied, "payment simulation not permitted")
	}

	// 5. The carrier is nil in production, so this stays fail-closed even if
	// the environment gate is bypassed. The returned view is authoritative:
	// no second store read follows the delegation.
	if s.advance == nil {
		logCoreExit("booking.SimulateBookingPayment", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "payment simulation: advance adapter not wired")
	}
	kid := caller.Kid
	view, _, err := s.advance.Advance(ctx, kid, bookingID)
	if err != nil {
		logCoreExit("booking.SimulateBookingPayment", coreReasonBackendOutage, coreCauseOther, coreStatusUnavailable)
		return nil, status.Error(codes.Unavailable, "payment simulation: advance failed")
	}
	return &bookingv1.SimulateBookingPaymentResponse{Booking: toProtoBookingView(view, false)}, nil
}
