package server

// TKT-307c — C-side consumer card-collection RPCs (ADR-008 Stripe-only).
//
// This surface reuses the FA-lane credentialing port and adds NO money
// movement: the fee-inclusive deposit is already authorized at create→PENDING
// (TKT-188f D-F1/D-F2), and the balance is captured at provider approval by
// the saga. A SetupIntent only collects a mask-only pm_ reference.
//
// Authorization is server-bound end to end. The gRPC JWT interceptor has
// already validated the bearer and injected an authz.TenantContext; this
// handler reads only those validated claims. The consumer id is resolved via
// the existing bookingIdentityResolver seam (TKT-396 consumer path) and the
// tenant comes from the validated claim UUID — neither is accepted from the
// request. Every gating failure collapses to ONE generic refusal so a probe
// cannot distinguish another party's booking from a non-PENDING one.

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/csprng/core/internal/authz"
	booking "github.com/csprng/core/internal/booking"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	"github.com/csprng/core/internal/payments"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// One refusal for every own-party/PENDING gate outcome: missing claim,
// unresolved identity, cross-tenant, other consumer, non-PENDING booking.
const consumerPaymentRefusal = "payment is not available for this booking"

// Backend failure is deliberately a different, still generic envelope.
const consumerPaymentUnavailable = "payment backend unavailable"

var (
	errConsumerPaymentSeams = errors.New("consumer payment: server seams not wired")
	errConsumerPaymentClaim = errors.New("consumer payment: invalid consumer claim")
	errConsumerPaymentKey   = errors.New("consumer payment: invalid idempotency key")
	errConsumerPaymentRef   = errors.New("consumer payment: invalid payment method reference")
)

// maskOnlyRef matches the mask-only Stripe pm_ reference class. PAN-shaped
// digit runs are already refused by RejectPAN (Luhn-class guard); this adds
// the opaque-ref shape so only a pm_ id crosses the Stripe edge.
var maskOnlyRef = regexp.MustCompile(`^pm_[A-Za-z0-9]{1,250}$`)

func maskOnlyPaymentMethodRef(ref string) error {
	if err := payments.RejectPAN(ref); err != nil {
		return err
	}
	if !maskOnlyRef.MatchString(strings.TrimSpace(ref)) {
		return errConsumerPaymentRef
	}
	return nil
}

// validPaymentKey applies the closed caller-key shape: bounded printable
// ASCII, no whitespace. The caller mints one key per save intent; it is
// threaded to the request-level Stripe key and never written to metadata.
func validPaymentKey(key string) error {
	k := strings.TrimSpace(key)
	if k == "" || len(k) > 200 || k != key || strings.ContainsAny(k, "\r\n\t") {
		return errConsumerPaymentKey
	}
	for i := 0; i < len(k); i++ {
		if k[i] < 0x20 || k[i] > 0x7e {
			return errConsumerPaymentKey
		}
	}
	return payments.RejectPAN(k)
}

// Stripe scopes idempotency replay to the endpoint on which a key was first
// used. The browser mints one key per save intent; Core derives one key per
// Stripe purpose from that validated caller key (TKT-403).
const (
	consumerKeyPurposeCustomer    = "customer"
	consumerKeyPurposeSetupIntent = "setup_intent"
	consumerKeyPurposeSaveMethod  = "save_method"
)

// derivedStripeKey scopes a validated caller key to a single Stripe purpose.
// The derivation is deterministic and plain-text: replaying the same caller
// key replays against the same endpoint, and no new secret is introduced.
func derivedStripeKey(base, purpose string) string {
	return base + ":" + purpose
}

// ConsumerPaymentConfig carries the four seams the handlers need. All are
// required; a missing seam is a boot error rather than a runtime nil panic.
type ConsumerPaymentConfig struct {
	Identity  booking.CallerIdentityResolver
	TenantDir authz.TenantIDDirectory
	Read      bookingReader
	// Backend selects the credentialing adapter ("fake" or "stripe").
	Backend string
	// Port is the live adapter; required for "stripe", unused for "fake".
	Port consumerPaymentPort
	// Customers is the consumer-only customer port. It is the separate
	// TKT-402 seam keyed by both server-derived ids; Port stays the
	// credentialing-backed adapter for the two non-customer methods.
	Customers payments.ConsumerCustomerPort
}

// ConsumerPaymentServer implements csprng.booking.v1.ConsumerPaymentService.
type ConsumerPaymentServer struct {
	bookingv1.UnimplementedConsumerPaymentServiceServer
	identity  booking.CallerIdentityResolver
	tenantDir authz.TenantIDDirectory
	read      bookingReader
	port      consumerPaymentPort
	customers payments.ConsumerCustomerPort
}

var _ bookingv1.ConsumerPaymentServiceServer = (*ConsumerPaymentServer)(nil)

// NewConsumerPaymentGRPCServer resolves the adapter behind the seam and
// builds the adapter. A fake backend is refused under a production marker;
// the live backend requires a wired credentialing port. Both checks are at
// construction, never a branch in a request handler.
func NewConsumerPaymentGRPCServer(cfg ConsumerPaymentConfig) (*ConsumerPaymentServer, error) {
	if cfg.Identity == nil || cfg.TenantDir == nil || cfg.Read == nil {
		return nil, errConsumerPaymentSeams
	}
	port, err := selectConsumerPaymentPort(cfg.Backend, cfg.Port)
	if err != nil {
		return nil, err
	}
	customers := cfg.Customers
	if customers == nil && strings.EqualFold(strings.TrimSpace(cfg.Backend), ConsumerPaymentBackendFake) {
		// The in-memory adapter stands behind both seams in fake mode;
		// composition supplies the real consumer port in stripe mode.
		if fake, ok := port.(payments.ConsumerCustomerPort); ok {
			customers = fake
		}
	}
	if customers == nil {
		customers = failClosedConsumerCustomerPort{}
	}
	return &ConsumerPaymentServer{
		identity:  cfg.Identity,
		tenantDir: cfg.TenantDir,
		read:      cfg.Read,
		port:      port,
		customers: customers,
	}, nil
}

// consumerCaller validates the claim, resolves the consumer id server-side
// and returns the own-PENDING booking's caller. Every failure on this path
// maps to the SAME generic refusal at the call site — no reason detail, no
// existence oracle, no identity in the wire body.
func (s *ConsumerPaymentServer) consumerCaller(ctx context.Context, bookingID, rpc string) (booking.Caller, error) {
	if s == nil || s.identity == nil || s.tenantDir == nil || s.read == nil || s.port == nil {
		logCoreExit(rpc, coreReasonBackendOutage, coreCauseOther, coreStatusError)
		return booking.Caller{}, errConsumerPaymentSeams
	}
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" || tc.UserID == "" {
		logCoreExit(rpc, coreReasonAuthClaimDenied, coreCauseMissingClaim, coreStatusPermissionDenied)
		return booking.Caller{}, errConsumerPaymentClaim
	}
	subject := coreIdentityField(tc.UserID)
	// The consumer path is exclusive: a second or B-side role never decides
	// C-side payment scope (TKT-396 / ADR-039 D25b).
	var consumerRole bool
	for _, r := range tc.Roles {
		if r != authz.RoleConsumer {
			logCoreExit(rpc, coreReasonAuthClaimDenied, coreCauseRoleDenied, coreStatusPermissionDenied,
				zap.String("role", "consumer"), subject)
			return booking.Caller{}, errConsumerPaymentClaim
		}
		consumerRole = true
	}
	if !consumerRole {
		logCoreExit(rpc, coreReasonAuthClaimDenied, coreCauseRoleDenied, coreStatusPermissionDenied,
			zap.String("role", "consumer"), subject)
		return booking.Caller{}, errConsumerPaymentClaim
	}
	tenantID, err := uuid.Parse(tc.TenantID)
	if err != nil {
		logCoreExit(rpc, coreReasonAuthClaimDenied, coreCauseTokenInvalid, coreStatusPermissionDenied, subject)
		return booking.Caller{}, errConsumerPaymentClaim
	}
	if _, err := s.tenantDir.ResolveTenantByID(ctx, tenantID); err != nil {
		logCoreExit(rpc, coreReasonIdentityResolveFailed, coreCauseTenantResolveFailed, coreStatusPermissionDenied, subject)
		return booking.Caller{}, errConsumerPaymentClaim
	}
	ident, err := s.identity.ResolveIdentity(ctx, tc.TenantID, tc.UserID, booking.RoleConsumer)
	if err != nil {
		logCoreExit(rpc, coreReasonIdentityResolveFailed, coreCauseIdentityNotFound, coreStatusPermissionDenied, subject)
		return booking.Caller{}, errConsumerPaymentClaim
	}
	if ident.ConsumerID == "" {
		logCoreExit(rpc, coreReasonIdentityResolveFailed, coreCauseIdentityNotFound, coreStatusPermissionDenied, subject)
		return booking.Caller{}, errConsumerPaymentClaim
	}
	caller := booking.Caller{
		Kid:           tc.TenantID,
		Role:          booking.RoleConsumer,
		UserID:        tc.UserID,
		ConsumerID:    ident.ConsumerID,
		Authenticated: true,
	}
	view, apiErr := s.read.Get(ctx, caller, bookingID)
	if apiErr != nil {
		logCoreExit(rpc, coreReasonNotFoundConflict, coreCauseNotFound, coreStatusNotFound, subject)
		return booking.Caller{}, errConsumerPaymentClaim
	}
	if view.Status != booking.StatusPending {
		logCoreExit(rpc, coreReasonValidationFailed, coreCauseOutOfWindow, coreStatusFailedPrecondition, subject)
		return booking.Caller{}, errConsumerPaymentClaim
	}
	return caller, nil
}

// CreatePaymentSetupIntent implements the C-side setup-intent route. The
// client secret is returned on the wire only — it is never logged or stored.
func (s *ConsumerPaymentServer) CreatePaymentSetupIntent(ctx context.Context, req *bookingv1.ConsumerSetupIntentRequest) (*bookingv1.ConsumerSetupIntentResponse, error) {
	const rpc = "consumerpayment.CreatePaymentSetupIntent"
	if req == nil || strings.TrimSpace(req.GetBookingId()) == "" {
		logCoreExit("consumerpayment.CreatePaymentSetupIntent", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if err := validPaymentKey(req.GetIdempotencyKey()); err != nil {
		logCoreExit("consumerpayment.CreatePaymentSetupIntent", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	baseKey := req.GetIdempotencyKey()
	customerKey := derivedStripeKey(baseKey, consumerKeyPurposeCustomer)
	setupIntentKey := derivedStripeKey(baseKey, consumerKeyPurposeSetupIntent)
	if err := validPaymentKey(customerKey); err != nil {
		logCoreExit("consumerpayment.CreatePaymentSetupIntent", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if err := validPaymentKey(setupIntentKey); err != nil {
		logCoreExit("consumerpayment.CreatePaymentSetupIntent", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	caller, err := s.consumerCaller(ctx, req.GetBookingId(), rpc)
	if err != nil {
		// consumerCaller already logged the failing predicate; do not emit a
		// second record for this terminal exit.
		return nil, status.Error(codes.PermissionDenied, consumerPaymentRefusal)
	}
	customer, err := s.customers.EnsureConsumerCustomer(ctx, caller.ConsumerID, caller.Kid, customerKey)
	if err != nil {
		logCoreExit("consumerpayment.CreatePaymentSetupIntent", coreReasonBackendOutage,
			coreCauseFromError(err), coreStatusFromError(err), coreIdentityField(caller.UserID))
		return nil, status.Error(codes.Unavailable, consumerPaymentUnavailable)
	}
	intent, err := s.port.CreateSetupIntent(ctx, payments.CreateSetupIntentRequest{
		CustomerRef:    customer.CustomerRef,
		IdempotencyKey: setupIntentKey,
	})
	if err != nil || intent.ClientSecret == "" {
		logCoreExit("consumerpayment.CreatePaymentSetupIntent", coreReasonBackendOutage,
			coreCauseStripeUnavailable, coreStatusUnavailable, coreIdentityField(caller.UserID))
		return nil, status.Error(codes.Unavailable, consumerPaymentUnavailable)
	}
	logCoreExit("consumerpayment.CreatePaymentSetupIntent", coreReasonSuccess, coreCauseOK, coreStatusOK)
	return &bookingv1.ConsumerSetupIntentResponse{ClientSecret: intent.ClientSecret}, nil
}

// SavePaymentMethod implements the C-side save-method route. It accepts ONLY
// a mask-only pm_ reference; a PAN-shaped or malformed value is refused
// before the port is reached. No provider or customer ref is returned.
func (s *ConsumerPaymentServer) SavePaymentMethod(ctx context.Context, req *bookingv1.ConsumerSaveMethodRequest) (*bookingv1.ConsumerSaveMethodResponse, error) {
	const rpc = "consumerpayment.SavePaymentMethod"
	if req == nil || strings.TrimSpace(req.GetBookingId()) == "" {
		logCoreExit("consumerpayment.SavePaymentMethod", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if err := maskOnlyPaymentMethodRef(req.GetPaymentMethodRef()); err != nil {
		logCoreExit("consumerpayment.SavePaymentMethod", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if err := validPaymentKey(req.GetIdempotencyKey()); err != nil {
		logCoreExit("consumerpayment.SavePaymentMethod", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	baseKey := req.GetIdempotencyKey()
	customerKey := derivedStripeKey(baseKey, consumerKeyPurposeCustomer)
	saveMethodKey := derivedStripeKey(baseKey, consumerKeyPurposeSaveMethod)
	if err := validPaymentKey(customerKey); err != nil {
		logCoreExit("consumerpayment.SavePaymentMethod", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if err := validPaymentKey(saveMethodKey); err != nil {
		logCoreExit("consumerpayment.SavePaymentMethod", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusInvalidArgument)
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	caller, err := s.consumerCaller(ctx, req.GetBookingId(), rpc)
	if err != nil {
		// consumerCaller already logged the failing predicate.
		return nil, status.Error(codes.PermissionDenied, consumerPaymentRefusal)
	}
	customer, err := s.customers.EnsureConsumerCustomer(ctx, caller.ConsumerID, caller.Kid, customerKey)
	if err != nil {
		logCoreExit("consumerpayment.SavePaymentMethod", coreReasonBackendOutage,
			coreCauseFromError(err), coreStatusFromError(err), coreIdentityField(caller.UserID))
		return nil, status.Error(codes.Unavailable, consumerPaymentUnavailable)
	}
	if _, err := s.port.SavePaymentMethod(ctx, payments.SavePaymentMethodRequest{
		CustomerRef:      customer.CustomerRef,
		PaymentMethodRef: strings.TrimSpace(req.GetPaymentMethodRef()),
		IdempotencyKey:   saveMethodKey,
	}); err != nil {
		logCoreExit("consumerpayment.SavePaymentMethod", coreReasonBackendOutage,
			coreCauseStripeUnavailable, coreStatusUnavailable, coreIdentityField(caller.UserID))
		return nil, status.Error(codes.Unavailable, consumerPaymentUnavailable)
	}
	logCoreExit("consumerpayment.SavePaymentMethod", coreReasonSuccess, coreCauseOK, coreStatusOK)
	return &bookingv1.ConsumerSaveMethodResponse{Saved: true}, nil
}
