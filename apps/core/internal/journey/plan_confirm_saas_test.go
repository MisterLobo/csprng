// Ordinary SaaS confirm binding suite (TKT-316g, ADR-012a D5/D6/D8 —
// dispatch-corrections ruling 3). The real binding is exercised end
// to end through PatchTenant against a memstore tenant record and
// stubbed subscription/price legs; the refusal matrix asserts that no
// undecidable state ever yields an accepted verdict. No live network
// is reachable from this suite.
package journey

import (
	"context"
	"errors"
	"testing"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/payments"
)

// stubConfirmSubscription reports a configurable closed-vocabulary
// subscription status (or read failure) for the anchored subscription.
type stubConfirmSubscription struct {
	status    string
	statusErr error
}

func (p *stubConfirmSubscription) CreateSubscription(_ context.Context, req payments.CreateSubscriptionRequest) (payments.CreateSubscriptionResult, error) {
	return payments.CreateSubscriptionResult{}, errors.New("confirm seam never creates")
}

func (p *stubConfirmSubscription) UpdateSubscriptionPlan(_ context.Context, req payments.UpdateSubscriptionPlanRequest) (payments.UpdateSubscriptionPlanResult, error) {
	return payments.UpdateSubscriptionPlanResult{}, errors.New("confirm seam never swaps")
}

func (p *stubConfirmSubscription) CancelSubscription(_ context.Context, _ payments.CancelSubscriptionRequest) (payments.CancelSubscriptionResult, error) {
	return payments.CancelSubscriptionResult{}, errors.New("confirm seam never cancels")
}

func (p *stubConfirmSubscription) SubscriptionStatus(_ context.Context, _ payments.SubscriptionStatusRequest) (payments.SubscriptionStatusResult, error) {
	if p.statusErr != nil {
		return payments.SubscriptionStatusResult{}, p.statusErr
	}
	return payments.SubscriptionStatusResult{SubscriptionRef: "sub_test_4242", Status: p.status}, nil
}

// stubPriceResolver replays a configurable price-resolution outcome.
type stubPriceResolver struct{ err error }

func (r stubPriceResolver) ResolveSellablePrice(_ context.Context, _ string) error {
	return r.err
}

func confirmFixture(t *testing.T, sub subscriptionCorroborator, price PlanPriceResolver) (*testFixture, string, string) {
	t.Helper()
	f := newFixture()
	slug := "saas-confirm"
	id := createWizard(t, f, slug)
	f.svc.PlanConfirm = OrdinarySaaSPlanConfirm{Tenants: f.tn, Subscriptions: sub, Prices: price}
	// Anchor a subscription on the row, as a save that fired the
	// subscription would have persisted (ruling 4).
	row, err := f.tn.FindByID(context.Background(), id)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	anchor := "sub_test_4242"
	row.SubscriptionID = &anchor
	if err := f.tn.Update(context.Background(), row); err != nil {
		t.Fatalf("Update: %v", err)
	}
	return f, id, slug
}

func TestOrdinarySaaSPlanConfirmAcceptedWritesRecordAndAudits(t *testing.T) {
	for _, status := range []string{payments.SubscriptionActive, payments.SubscriptionIncomplete} {
		t.Run(status, func(t *testing.T) {
			f, id, slug := confirmFixture(t, &stubConfirmSubscription{status: status}, stubPriceResolver{})
			plan := "Pro"
			_, err := f.svc.PatchTenant(context.Background(), boundSess(id), slug,
				PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
			if err != nil {
				t.Fatalf("confirm must admit on a corroborating %s subscription: %v", status, err)
			}
			row, err := f.tn.FindByID(context.Background(), id)
			if err != nil {
				t.Fatalf("FindByID: %v", err)
			}
			if row.Plan != "Pro" {
				t.Fatalf("plan = %q, want Pro (record written at the activation confirm)", row.Plan)
			}
			if rows := confirmRows(f.svc.PlanAudit.(*captureConfirmAudit), audit.ActionTenantPlanConfirmed); len(rows) != 1 {
				t.Fatalf("TenantPlanConfirmed rows = %d, want 1", len(rows))
			}
		})
	}
}

func TestOrdinarySaaSPlanConfirmRefusalMatrix(t *testing.T) {
	cases := []struct {
		name    string
		sub     subscriptionCorroborator
		price   PlanPriceResolver
		wantErr bool
	}{
		{"uncorroborating canceled subscription", &stubConfirmSubscription{status: payments.SubscriptionCanceled}, stubPriceResolver{}, true},
		{"uncorroborating past_due subscription", &stubConfirmSubscription{status: payments.SubscriptionPastDue}, stubPriceResolver{}, true},
		{"uncorroborating unpaid subscription", &stubConfirmSubscription{status: payments.SubscriptionUnpaid}, stubPriceResolver{}, true},
		{"subscription read failure", &stubConfirmSubscription{statusErr: errors.New("unmapped provider status")}, stubPriceResolver{}, true},
		{"price cell unresolved (metadata absent)", &stubConfirmSubscription{status: payments.SubscriptionActive}, stubPriceResolver{err: payments.ErrPlanPriceUnresolved}, true},
		{"price ambiguous (zero/multiple refusing to guess)", &stubConfirmSubscription{status: payments.SubscriptionActive}, stubPriceResolver{err: payments.ErrPlanPriceAmbiguous}, true},
		{"price metadata mismatch", &stubConfirmSubscription{status: payments.SubscriptionActive}, stubPriceResolver{err: payments.ErrPlanPriceMetadataMismatch}, true},
		{"price read failure (undecidable)", &stubConfirmSubscription{status: payments.SubscriptionActive}, stubPriceResolver{err: errors.New("stripe unreachable")}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, id, slug := confirmFixture(t, tc.sub, tc.price)
			plan := "Pro"
			_, err := f.svc.PatchTenant(context.Background(), boundSess(id), slug,
				PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
			if !tc.wantErr {
				t.Fatal("expected admission")
			}
			if code, status := codeOf(err); code != CodePlanConfirmRefused || status != 422 {
				t.Fatalf("code=%s status=%d, want plan_confirm_refused/422", code, status)
			}
			row, err := f.tn.FindByID(context.Background(), id)
			if err != nil {
				t.Fatalf("FindByID: %v", err)
			}
			if row.Plan == "Pro" {
				t.Fatal("refused confirm wrote the plan cell")
			}
			if rows := confirmRows(f.svc.PlanAudit.(*captureConfirmAudit), audit.ActionTenantPlanConfirmedFailed); len(rows) != 1 {
				t.Fatalf("TenantPlanConfirmedFailed rows = %d, want exactly 1", len(rows))
			}
		})
	}
}

func TestOrdinarySaaSPlanConfirmNoAnchorRefuses(t *testing.T) {
	// TKT-316z: the shell mint now guarantees an anchor before
	// ConfirmPlan runs, so the no-anchor case is exercised directly at
	// the binding seam (not through PatchTenant, which always mints).
	f := newFixture()
	id := createWizard(t, f, "saas-no-anchor")
	// Deliberately leave row.SubscriptionID nil — no shell was minted.
	verdict := OrdinarySaaSPlanConfirm{
		Tenants:       f.tn,
		Subscriptions: &stubConfirmSubscription{status: payments.SubscriptionActive},
		Prices:        stubPriceResolver{},
	}.ConfirmPlan(context.Background(), id, "Pro")
	if verdict != PlanConfirmRefusedSanityUndecidable {
		t.Fatalf("verdict = %s, want refused_sanity_undecidable (no anchor ⇒ no corroboration)", verdict)
	}
}

func TestOrdinarySaaSPlanConfirmUnknownTenantRefuses(t *testing.T) {
	f := newFixture()
	verdict := OrdinarySaaSPlanConfirm{
		Tenants:       f.tn,
		Subscriptions: &stubConfirmSubscription{status: payments.SubscriptionActive},
		Prices:        stubPriceResolver{},
	}.ConfirmPlan(context.Background(), "tenant-does-not-exist", "Pro")
	if verdict != PlanConfirmRefusedSanityUndecidable {
		t.Fatalf("verdict = %s, want refused_sanity_undecidable on an indeterminate read", verdict)
	}
}

func TestOrdinarySaaSPlanConfirmZeroValueRefuses(t *testing.T) {
	// A binding constructed with no legs can never corroborate — every
	// zero-shaped invocation refuses, never an accepted verdict.
	for _, seam := range []OrdinarySaaSPlanConfirm{
		{},
		{Tenants: NewMemTenantStore()},
		{Tenants: NewMemTenantStore(), Subscriptions: &stubConfirmSubscription{status: payments.SubscriptionActive}},
	} {
		if got := seam.ConfirmPlan(context.Background(), "id", "Pro"); got != PlanConfirmRefusedSanityUndecidable {
			t.Fatalf("verdict = %s, want refused_sanity_undecidable", got)
		}
	}
}

func TestOrdinarySaaSPlanConfirmBlankPlanRefuses(t *testing.T) {
	f, id, _ := confirmFixture(t, &stubConfirmSubscription{status: payments.SubscriptionActive}, stubPriceResolver{})
	if got := f.svc.PlanConfirm.ConfirmPlan(context.Background(), id, "   "); got != PlanConfirmRefusedSanityUndecidable {
		t.Fatalf("verdict = %s, want refused_sanity_undecidable on a blank plan cell", got)
	}
}
