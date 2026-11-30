package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/journey"
	"github.com/csprng/core/internal/payments"
)

// stripe_wiring.go — composition-root construction seam for the
// per-account Stripe payment ports (TKT-316j).
//
// Construction discipline (binding):
//   - Construction happens only through WireStripe, at process startup,
//     at the composition root. Never from a handler, never lazily on
//     first money movement, never at package init (this file has none).
//   - Guard order (pinned): (1) a prod env process refuses construction
//     with a loud, non-nil error naming the guard class only — regardless
//     of the dev opt-in; (2) the dev opt-in must be exactly "1", otherwise
//     construction is not exercised and the honest backend-absent state
//     stands (StripeWired{}, nil) with every consumer on its fail-closed
//     default. The opt-in is never consulted in a prod env process.
//   - Instances are built through the composed seam: payments.NewAccount
//     followed by the thin ports it carries — once per account, at
//     construction, never per call. The tenant leg carries its deposit
//     port. The platform leg carries its deposit port plus the sibling
//     credentialing and subscription ports (TKT-316g, ADR-047 D-Ext-Cred /
//     D-Ext-Sub; D9 — one hop, N thin ports over it): one custody pass per
//     account, never a second platform instance, never a second unwrap,
//     never a Stripe-Account header. Credentials arrive via the
//     caller-supplied StripeUnwrapper and are handed straight to the
//     hop; they are never logged, persisted, returned, or stored on any
//     struct that outlives the call. The unwrap error is never wrapped:
//     refusals name the credential class only, never a value.
//   - A request carrying no tenant-leg field at all constructs the
//     platform leg alone (TKT-316g platform-leg custody); a tenant leg
//     is never derived from platform material, and no tenant port is
//     minted in that mode.
//   - This file is the only file in this package that reads the two
//     environment variables involved in the gate, and reads nothing
//     else from the environment. The platform custody venue itself
//     (env names / Transit paths) is bound in platform_stripe_wiring.go.
//   - The refund bridge (StripeRefundBridge) is inert at this altitude:
//     it refuses every call and is retired only by replacement at a
//     capture lane's own dispatch. The saga's money seam stays unset
//     in all modes; nothing here writes to it.
//
// Dependency direction: this file consumes internal/payments and
// internal/booking; neither imports this package. No sibling package is
// modified by this seam.

// errStripeWiringProdEnvRefused names the guard class only. It never
// carries a value, never wraps a cause, and is returned before the dev
// opt-in is read.
var errStripeWiringProdEnvRefused = errors.New("stripe wiring: construction refused (guard class: prod env); the dev opt-in is inert in prod and is never consulted")

// errStripeWiringNoUnwrapSeam is the fail-closed refusal returned when
// the opt-in is unlocked but the caller supplied no unwrap seam.
var errStripeWiringNoUnwrapSeam = errors.New("stripe wiring: construction refused (class: unwrap seam); no unwrap seam supplied")

// StripeUnwrapper is the caller-supplied ciphertext-unwrap seam. The
// path names where a secret lives; the seam returns plaintext for
// immediate, construction-time use and the caller drops it. Tests inject
// in-memory fakes; no live secret store is reachable from this file.
type StripeUnwrapper interface {
	Unwrap(ctx context.Context, ciphertextPath string) (string, error)
}

// StripeWireRequest is the explicit, caller-supplied input to the
// construction seam. Account references are opaque, caller-supplied
// identifiers for breaker naming and log attribution — never a tenant
// id, never an API key, never PII. Empty or whitespace references are
// refused outright (fail-closed).
type StripeWireRequest struct {
	TenantAccountRef    string
	TenantAPIKeyPath    string
	TenantWebhookPath   string
	PlatformAccountRef  string
	PlatformAPIKeyPath  string
	PlatformWebhookPath string
	Unwrap              StripeUnwrapper
}

// StripeWired is the result of the construction seam. The zero value is
// the honest backend-absent state: no ports, no bridge, no error, and
// every consumer keeps its fail-closed default. RefundBridge carries the
// deterministic-refusal bridge when (and only when) construction was
// unlocked and succeeded; applying it to a booking service is the
// composition root's act, and only where construction is otherwise
// unlocked — never in a handler, never lazily, never in a prod env
// process.
type StripeWired struct {
	Tenant   *payments.StripePort
	Platform *payments.StripePort
	// PlatformCredentialing and PlatformSubscriptions are the platform
	// leg's sibling thin ports (TKT-316g, ADR-047 D-Ext-Cred / D-Ext-Sub,
	// ADR-047 D9): built over the SAME per-account hop as the platform
	// deposit port — one custody pass per account, N thin ports — never
	// a second platform instance, never a second unwrap, never a
	// Stripe-Account header. The zero value carries no sibling port, and
	// every consumer fails closed without one (the honest
	// backend-absent state).
	PlatformCredentialing *payments.StripeCredentialingPort
	PlatformSubscriptions *payments.StripeSubscriptionPort
	// PlatformConsumerCustomers is the marketplace checkout customer seam
	// (TKT-402), built over the same platform hop as the sibling ports. It
	// is separate from the tenant-anchored credentialing port; the zero
	// value leaves the consumer path fail-closed.
	PlatformConsumerCustomers *payments.StripeConsumerCustomerPort
	RefundBridge              booking.PaymentPort
}

// WireStripe is the composition-root construction entry point.
//
// Guard order is pinned (and tested): (1) the prod env refusal, then
// (2) the dev opt-in check. With the opt-in absent, empty, or anything
// other than exactly "1", construction is not exercised: the zero
// StripeWired value is returned with a nil error and no unwrap call is
// made. In a prod env process the dev opt-in is never consulted.
//
// On any credential failure the returned StripeWired is the zero value
// and the error names the failing credential class only. A partially
// constructed pair is never returned: the tenant leg is built first and
// the platform leg second; if either leg refuses — including a platform
// sibling-port refusal after the platform deposit port built — nothing
// is wired.
//
// Platform-standalone mode (TKT-316g, platform-leg custody rulings):
// when the request carries NO tenant-leg field at all (ref, key path,
// webhook path all blank) the tenant leg is not constructed and only
// the platform leg is wired — the platform ordinary account may stand
// alone, and a tenant leg is never derived from platform material. The
// platform leg remains all-or-nothing (hop → deposit + credentialing +
// subscription ports over one custody pass; ADR-027b D9). The shell's
// first Invoice is created by Stripe as part of `default_incomplete`
// subscription creation — no separate invoice port is wired.
// A request with ANY
// tenant-leg field set is the pre-existing dual-leg all-or-nothing
// construction, unchanged.
func WireStripe(ctx context.Context, req StripeWireRequest) (StripeWired, error) {
	// First statements — pinned order: prod env refusal precedes the
	// dev opt-in read. Do not reorder.
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "prod") {
		return StripeWired{}, errStripeWiringProdEnvRefused
	}
	if strings.TrimSpace(os.Getenv("CSPRNG_STRIPE_DEV_WIRE")) != "1" {
		return StripeWired{}, nil
	}
	if req.Unwrap == nil {
		logCoreExit("stripe.WireStripe", coreReasonValidationFailed, coreCauseInvalidRequest, coreStatusError)
		return StripeWired{}, errStripeWiringNoUnwrapSeam
	}
	tenantTouched := strings.TrimSpace(req.TenantAccountRef) != "" ||
		strings.TrimSpace(req.TenantAPIKeyPath) != "" ||
		strings.TrimSpace(req.TenantWebhookPath) != ""
	tenant := (*payments.StripePort)(nil)
	if tenantTouched {
		tenantHop, err := newStripeAccount(ctx, req.Unwrap, "tenant", req.TenantAccountRef, req.TenantAPIKeyPath, req.TenantWebhookPath)
		if err != nil {
			return StripeWired{}, err
		}
		built, err := payments.NewDepositPort(tenantHop)
		if err != nil {
			return StripeWired{}, errors.New("stripe wiring: construction refused (class: tenant port)")
		}
		tenant = built
	}
	platformHop, err := newStripeAccount(ctx, req.Unwrap, "platform", req.PlatformAccountRef, req.PlatformAPIKeyPath, req.PlatformWebhookPath)
	if err != nil {
		return StripeWired{}, err
	}
	platform, err := payments.NewDepositPort(platformHop)
	if err != nil {
		return StripeWired{}, errors.New("stripe wiring: construction refused (class: platform port)")
	}
	platformCredentialing, err := payments.NewCredentialingPort(platformHop)
	if err != nil {
		return StripeWired{}, errors.New("stripe wiring: construction refused (class: platform credentialing port)")
	}
	platformSubscriptions, err := payments.NewSubscriptionPort(platformHop)
	if err != nil {
		return StripeWired{}, errors.New("stripe wiring: construction refused (class: platform subscription port)")
	}
	platformConsumerCustomers, err := payments.NewConsumerCustomerPort(platformHop)
	if err != nil {
		return StripeWired{}, errors.New("stripe wiring: construction refused (class: platform consumer customer port)")
	}
	return StripeWired{
		Tenant:                    tenant,
		Platform:                  platform,
		PlatformCredentialing:     platformCredentialing,
		PlatformSubscriptions:     platformSubscriptions,
		PlatformConsumerCustomers: platformConsumerCustomers,
		RefundBridge:              StripeRefundBridge(),
	}, nil
}

// newStripeAccount performs the per-account custody pass for one leg:
// it validates the opaque account reference and credential paths,
// unwraps both credentials through the caller-supplied seam, applies
// the ciphertext-at-the-plaintext-seam refusal, and builds the shared
// per-account hop (payments.NewAccount). Every thin port for the leg
// (deposit, and — platform only — credentialing and subscription) is
// built over this ONE handle: one unwrap per account, never a second
// custody pass, never a shared instance across accounts.
//
// Failure posture: any refusal returns no handle and an error naming
// the credential class only — never a value, never a wrapped cause,
// and never a fabricated success. The plaintext material is dropped
// when the hop is entered.
func newStripeAccount(ctx context.Context, unwrap StripeUnwrapper, leg, accountRef, apiKeyPath, webhookPath string) (*payments.Account, error) {
	if strings.TrimSpace(accountRef) == "" {
		return nil, fmt.Errorf("stripe wiring: construction refused (class: %s account ref); empty or whitespace", leg)
	}
	if strings.TrimSpace(apiKeyPath) == "" || strings.TrimSpace(webhookPath) == "" {
		return nil, fmt.Errorf("stripe wiring: construction refused (class: %s credential path); empty or whitespace", leg)
	}
	apiKey, err := unwrap.Unwrap(ctx, strings.TrimSpace(apiKeyPath))
	if err != nil {
		return nil, fmt.Errorf("stripe wiring: construction refused (class: %s credential unwrap)", leg)
	}
	webhookSecret, err := unwrap.Unwrap(ctx, strings.TrimSpace(webhookPath))
	if err != nil {
		return nil, fmt.Errorf("stripe wiring: construction refused (class: %s credential unwrap)", leg)
	}
	// Ciphertext-seam refusal, post-unwrap and pre-constructor: a blob
	// presented where plaintext is required is refused here, before the
	// hop is entered. The adapter stays flavor-agnostic and untouched.
	if isCiphertextAtPlaintextSeam(apiKey) || isCiphertextAtPlaintextSeam(webhookSecret) {
		return nil, fmt.Errorf("stripe wiring: construction refused (class: %s ciphertext at the plaintext seam)", leg)
	}
	acct, err := payments.NewAccount(payments.Credentials{
		APIKey:        apiKey,
		WebhookSecret: webhookSecret,
		AccountRef:    strings.TrimSpace(accountRef),
	})
	if err != nil {
		return nil, fmt.Errorf("stripe wiring: construction refused (class: %s credentials)", leg)
	}
	return acct, nil
}

// isCiphertextAtPlaintextSeam reports whether a seam value is empty or
// carries a ciphertext-class prefix where plaintext is required.
func isCiphertextAtPlaintextSeam(v string) bool {
	s := strings.TrimSpace(v)
	return s == "" || strings.HasPrefix(s, "vault:")
}

// wireStripeJourney attaches the platform sibling ports to the journey
// service when the composed construction seam unlocked and succeeded
// (TKT-316g dispatch-corrections rulings 2 and 3). It is the
// composition root's act — never a handler's, never lazy, never in a
// prod env process (WireStripe refuses there).
//
// A nil request means construction is not exercised at this HEAD (no
// config route supplies the platform credential paths, so production
// passes one): the service keeps the fail-closed defaults — nil
// Payment/Subscriptions (every payment RPC refuses) and a nil
// PlanConfirm (the fail-closed FailClosedPlanConfirmSeam default).
// It reports (false, nil) honestly. A refusal returns the class-only
// error for the caller to log — the service is left on its fail-closed
// defaults, never a fabricated success. Only a succeeded construction
// sets svc.Payment, svc.Subscriptions, svc.ConsumerCustomers and the
// ordinary SaaS OrdinarySaaSPlanConfirm binding.
func wireStripeJourney(ctx context.Context, svc *journey.Service, req *StripeWireRequest) (bool, error) {
	if svc == nil {
		return false, errors.New("stripe wiring: journey service absent at the composition seam")
	}
	if req == nil {
		return false, nil
	}
	wired, err := WireStripe(ctx, *req)
	if err != nil {
		return false, err
	}
	if wired == (StripeWired{}) {
		// The dev opt-in is absent: the honest backend-absent state.
		return false, nil
	}
	svc.Payment = wired.PlatformCredentialing
	svc.Subscriptions = wired.PlatformSubscriptions
	svc.ConsumerCustomers = wired.PlatformConsumerCustomers
	svc.PlanConfirm = journey.OrdinarySaaSPlanConfirm{
		Tenants:       svc.Tenants,
		Subscriptions: wired.PlatformSubscriptions,
		Prices:        wired.PlatformSubscriptions,
	}
	return true, nil
}

// StripeRefundBridge returns the deterministic-refusal refund bridge.
//
// The bridge exists, refuses every call pre-capture, and never carries
// money: the closure makes no network call, holds no credentials, and
// no provider object is reachable through it. It is inert until a
// capture lane lands (TKT-307c dispatch, or a PI-release adapter
// amendment under its own ticket and ruling); that lane is the only
// trigger that retires the bridge, by replacement, under its own
// dispatch.
//
// The refund namespace rides verbatim in req.IdempotencyKey —
// booking:{booking_id}:payment:deposit-refund — caller-minted; the
// bridge never re-mints, rewrites, or logs it. It is carried into the
// request by the caller (RefundRequestFor), unchanged.
func StripeRefundBridge() booking.PaymentPort {
	return booking.RefundPortFunc(func(_ context.Context, req booking.RefundRequest) (booking.RefundReceipt, error) {
		// req is deliberately ignored: the refusal is unconditional,
		// and the key is never logged.
		_ = req
		logCoreExit("stripe.StripeRefundBridge", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return booking.RefundReceipt{}, booking.ErrRefundPortUnavailable
	})
}
