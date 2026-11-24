package server

// TKT-307c — the credentialing seam behind the C-side consumer payment RPCs.
//
// Two running modes, both behind one interface (house D criterion): a fake
// in-memory adapter (no DSN, no Stripe account, no network) used by the
// hermetic suite, and the real per-tenant Stripe credentialing adapter wired
// at composition. The fake is explicit opt-in and refuses to boot under a
// production environment marker — an in-memory payment surface must never
// serve a live consumer.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/csprng/core/internal/payments"
)

// consumerPaymentPort is the narrow credentialing surface the C-side card
// collection path needs. payments.CredentialingPort satisfies it; the fake
// below is the no-infra adapter used by tests. Neither side carries money
// movement — no authorize, capture or refund verb exists on this seam.
type consumerPaymentPort interface {
	GetOrCreateCustomer(ctx context.Context, req payments.GetOrCreateCustomerRequest) (payments.GetOrCreateCustomerResult, error)
	CreateSetupIntent(ctx context.Context, req payments.CreateSetupIntentRequest) (payments.CreateSetupIntentResult, error)
	SavePaymentMethod(ctx context.Context, req payments.SavePaymentMethodRequest) (payments.SavePaymentMethodResult, error)
}

// Compile-time pin: the live Stripe adapter is the production adapter behind
// this seam. The gateway/Core composition wires the platform credentialing
// port; no second custody pass is introduced here.
var _ consumerPaymentPort = (*payments.StripeCredentialingPort)(nil)

// Backend selectors. The environment default is fail-closed "stripe": a fake
// is never chosen by accident, and an unwired stripe port is a boot error.
const (
	ConsumerPaymentBackendFake   = "fake"
	ConsumerPaymentBackendStripe = "stripe"
)

var (
	errConsumerPaymentFakeInProd   = errors.New("consumer payment: fake backend refused in production")
	errConsumerPaymentBackendEmpty = errors.New("consumer payment: no credentialing adapter wired")
	errConsumerPaymentBackendKind  = errors.New("consumer payment: unknown backend")
)

// consumerPaymentProductionEnv mirrors the corpus production markers
// (CSPRNG_ENV wins; APP_ENV=prod is the established core spelling).
func consumerPaymentProductionEnv() bool {
	for _, key := range []string{"CSPRNG_ENV", "ENV"} {
		if strings.EqualFold(strings.TrimSpace(os.Getenv(key)), "production") {
			return true
		}
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "prod")
}

// consumerPaymentBackendFromEnv reads the explicit opt-in. Empty selects the
// live adapter — the fail-closed default for a payment surface.
func consumerPaymentBackendFromEnv() string {
	return os.Getenv("CONSUMER_PAYMENT_BACKEND")
}

// selectConsumerPaymentPort resolves one backend. A fake is constructed only
// by explicit opt-in AND only outside production; the live mode requires a
// real adapter to have been wired by the composition root.
func selectConsumerPaymentPort(backend string, live consumerPaymentPort) (consumerPaymentPort, error) {
	switch strings.ToLower(strings.TrimSpace(backend)) {
	case ConsumerPaymentBackendFake:
		if consumerPaymentProductionEnv() {
			return nil, errConsumerPaymentFakeInProd
		}
		return newFakeConsumerPaymentPort(), nil
	case ConsumerPaymentBackendStripe, "":
		if live == nil {
			return nil, errConsumerPaymentBackendEmpty
		}
		return live, nil
	default:
		return nil, errConsumerPaymentBackendKind
	}
}

// fakeConsumerPaymentPort is the deterministic in-memory credentialing
// adapter. It returns a synthetic client secret and never contacts Stripe.
// Every ref crossing it is PAN-asserted (the same RejectPAN class the live
// port uses) and the pm ref is mask-only — a PAN-shaped value is refused
// before any state is touched.
type fakeConsumerPaymentPort struct {
	mu            sync.Mutex
	customers     map[string]string
	intents       map[string]payments.CreateSetupIntentResult
	setupRequests []payments.CreateSetupIntentRequest
	saved         []payments.SavePaymentMethodRequest
}

func newFakeConsumerPaymentPort() *fakeConsumerPaymentPort {
	return &fakeConsumerPaymentPort{
		customers: make(map[string]string),
		intents:   make(map[string]payments.CreateSetupIntentResult),
	}
}

func (f *fakeConsumerPaymentPort) GetOrCreateCustomer(_ context.Context, req payments.GetOrCreateCustomerRequest) (payments.GetOrCreateCustomerResult, error) {
	if err := payments.RejectPAN(req.TenantID, req.IdempotencyKey); err != nil {
		return payments.GetOrCreateCustomerResult{}, err
	}
	anchor := strings.TrimSpace(req.TenantID)
	if anchor == "" {
		return payments.GetOrCreateCustomerResult{}, errors.New("consumer payment: empty customer anchor")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if ref, ok := f.customers[anchor]; ok {
		return payments.GetOrCreateCustomerResult{CustomerRef: ref}, nil
	}
	ref := fmt.Sprintf("cus_fake_%08x", stableAnchor(anchor))
	f.customers[anchor] = ref
	return payments.GetOrCreateCustomerResult{CustomerRef: ref}, nil
}

func (f *fakeConsumerPaymentPort) CreateSetupIntent(_ context.Context, req payments.CreateSetupIntentRequest) (payments.CreateSetupIntentResult, error) {
	if err := payments.RejectPAN(req.CustomerRef, req.IdempotencyKey); err != nil {
		return payments.CreateSetupIntentResult{}, err
	}
	if strings.TrimSpace(req.CustomerRef) == "" || strings.TrimSpace(req.IdempotencyKey) == "" {
		return payments.CreateSetupIntentResult{}, errors.New("consumer payment: setup intent needs a customer and a key")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if prior, ok := f.intents[req.IdempotencyKey]; ok {
		return prior, nil
	}
	f.setupRequests = append(f.setupRequests, req)
	// Synthetic, non-secret-looking value. The suite asserts non-emptiness
	// only; no provider credential literal appears in any test source.
	out := payments.CreateSetupIntentResult{
		SetupIntentRef: fmt.Sprintf("seti_fake_%08x", stableAnchor(req.IdempotencyKey)),
		ClientSecret:   fmt.Sprintf("seti_fake_secret_%08x", stableAnchor(req.IdempotencyKey)),
		Status:         "requires_payment_method",
	}
	f.intents[req.IdempotencyKey] = out
	return out, nil
}

func (f *fakeConsumerPaymentPort) SavePaymentMethod(_ context.Context, req payments.SavePaymentMethodRequest) (payments.SavePaymentMethodResult, error) {
	if err := payments.RejectPAN(req.CustomerRef, req.PaymentMethodRef, req.IdempotencyKey); err != nil {
		return payments.SavePaymentMethodResult{}, err
	}
	if err := maskOnlyPaymentMethodRef(req.PaymentMethodRef); err != nil {
		return payments.SavePaymentMethodResult{}, err
	}
	if strings.TrimSpace(req.CustomerRef) == "" {
		return payments.SavePaymentMethodResult{}, errors.New("consumer payment: empty customer ref")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved = append(f.saved, req)
	return payments.SavePaymentMethodResult{
		PaymentMethodRef: strings.TrimSpace(req.PaymentMethodRef),
		CustomerRef:      req.CustomerRef,
	}, nil
}

// stableAnchor is a small deterministic hash used only to mint fake refs.
// It is not a security primitive; no real credential is derived from it.
func stableAnchor(s string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}
