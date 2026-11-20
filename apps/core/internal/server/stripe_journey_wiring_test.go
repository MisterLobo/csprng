// Journey payment seam wiring tests (TKT-316g, dispatch-corrections
// rulings 2 and 3): the composition-root act that attaches the
// platform sibling ports to the journey service — or honestly leaves
// the fail-closed defaults standing. Hermetic: injected stub unwrap;
// no live Stripe, no network; the ordinary SaaS binding's verdict
// matrix is exercised in internal/journey.
package server

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/journey"
)

func journeyWireFixture(t *testing.T) *journey.Service {
	t.Helper()
	// Empty DatabaseURL forces the memstore stack — no database, no
	// network, no provision side effects.
	cfg := &config.Config{DatabaseURL: ""}
	svc := newJourneyService(authz.NewBootstrapRegistry(), cfg)
	if svc == nil {
		t.Fatal("newJourneyService returned nil")
	}
	return svc
}

func TestWireStripeJourneyNilRequestLeavesFailClosed(t *testing.T) {
	svc := journeyWireFixture(t)
	ok, err := wireStripeJourney(context.Background(), svc, nil)
	if err != nil {
		t.Fatalf("nil request must be the honest zero state, got error %v", err)
	}
	if ok {
		t.Fatal("nil request must not unlock the journey payment path")
	}
	if svc.Payment != nil || svc.Subscriptions != nil || svc.Invoices != nil || svc.PlanConfirm != nil {
		t.Fatal("nil request must leave Payment, Subscriptions and PlanConfirm at their fail-closed defaults")
	}
}

func TestWireStripeJourneyProdRefusalLeavesFailClosed(t *testing.T) {
	t.Setenv("APP_ENV", "prod")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")
	svc := journeyWireFixture(t)
	req := testWireRequest(goodFakeUnwrapper())
	ok, err := wireStripeJourney(context.Background(), svc, &req)
	if err == nil {
		t.Fatal("prod env must refuse construction regardless of the opt-in")
	}
	if ok {
		t.Fatal("prod refusal must not wire anything")
	}
	if svc.Payment != nil || svc.Subscriptions != nil || svc.Invoices != nil || svc.PlanConfirm != nil {
		t.Fatal("prod refusal must leave the fail-closed defaults standing")
	}
}

func TestWireStripeJourneyOptInAbsentLeavesFailClosed(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "")
	counting := &countingUnwrapper{}
	svc := journeyWireFixture(t)
	req := testWireRequest(counting)
	ok, err := wireStripeJourney(context.Background(), svc, &req)
	if err != nil {
		t.Fatalf("absent opt-in must be the honest no-op, got %v", err)
	}
	if ok || counting.calls != 0 {
		t.Fatalf("absent opt-in must not exercise construction (ok=%v, unwrap calls=%d)", ok, counting.calls)
	}
	if svc.Payment != nil || svc.Subscriptions != nil || svc.Invoices != nil || svc.PlanConfirm != nil {
		t.Fatal("absent opt-in must leave the fail-closed defaults standing")
	}
}

func TestWireStripeJourneyUnlockedSetsOrdinarySaaSBinding(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")
	svc := journeyWireFixture(t)
	req := testWireRequest(goodFakeUnwrapper())
	ok, err := wireStripeJourney(context.Background(), svc, &req)
	if err != nil {
		t.Fatalf("expected construction, got %v", err)
	}
	if !ok {
		t.Fatal("unlocked construction must wire the journey payment seams")
	}
	if svc.Payment == nil || svc.Subscriptions == nil || svc.Invoices == nil {
		t.Fatal("unlocked construction must set the platform sibling ports (credentialing, subscription, invoice)")
	}
	binding, isOrdinary := svc.PlanConfirm.(journey.OrdinarySaaSPlanConfirm)
	if !isOrdinary {
		t.Fatalf("PlanConfirm = %T, want journey.OrdinarySaaSPlanConfirm", svc.PlanConfirm)
	}
	if binding.Tenants == nil || binding.Subscriptions == nil || binding.Prices == nil {
		t.Fatal("the ordinary SaaS binding must carry all three legs (tenants read, corroborator, price resolver)")
	}
	// The tenant leg is untouched by the platform wiring: the journey
	// service sees the platform instance only.
}

func TestWireStripeJourneyPlatformRefusalLeavesFailClosed(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")
	// Tenant leg healthy; the platform leg refuses (webhook path absent):
	// nothing may be wired — an all-or-nothing construction, never a
	// partially attached pair, and never a fabricated accepted verdict.
	values := map[string]string{
		testTenantKeyPath:    testTenantKey,
		testTenantSecretPath: testTenantSecret,
		testPlatformKeyPath:  testPlatformKey,
	}
	svc := journeyWireFixture(t)
	req := testWireRequest(fakeUnwrapper{values: values})
	ok, err := wireStripeJourney(context.Background(), svc, &req)
	if err == nil {
		t.Fatal("platform refusal must surface a class-named error")
	}
	if ok {
		t.Fatal("platform refusal must not wire anything")
	}
	if svc.Payment != nil || svc.Subscriptions != nil || svc.Invoices != nil || svc.PlanConfirm != nil {
		t.Fatal("platform refusal must leave the fail-closed defaults standing")
	}
}
