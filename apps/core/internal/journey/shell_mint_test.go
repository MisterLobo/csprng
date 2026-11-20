// SaaS-lane structural Stripe shell mint suite (ADR-027b, TKT-316z).
// The full mint runs through PatchTenant against in-memory stub ports:
// no live Stripe call is reachable. It proves the three artefacts are
// minted through the port family (the first Invoice is Stripe's own
// auto-created artefact under default_incomplete — NOT a second explicit
// create), BOTH projection cells are written in one row mutation,
// failures refuse audit-first with no tenant write, replay is key-stable,
// and no email is carried at mint.
package journey

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/payments"
)

func shellMintFixture(t *testing.T, slug string) (*testFixture, string, *stubCredentialingPort, *stubSubscriptionPort) {
	t.Helper()
	f := newFixture()
	id := createWizard(t, f, slug)
	pay := newStubCredentialingPort()
	sub := &stubSubscriptionPort{unactivatedRef: "sub_shell_9", firstInvoiceRef: "in_shell_9"}
	f.svc.Payment = pay
	f.svc.Subscriptions = sub
	return f, id, pay, sub
}

func patchPlan(f *testFixture, id, slug, plan string) error {
	_, err := f.svc.PatchTenant(context.Background(), boundSess(id), slug,
		PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	return err
}

// (a) One Customer + one unactivated Subscription (whose Stripe response
// carries the unpaid first Invoice ref) and BOTH tenant cells written
// together. The charged CreateSubscription verb never fires, and no
// separate invoice create is issued — that call was the no-PM 400 source.
func TestShellMintMintsThreeArtefactsAndWritesBothCells(t *testing.T) {
	f, id, pay, sub := shellMintFixture(t, "shell-happy")

	if err := patchPlan(f, id, "shell-happy", "pro"); err != nil {
		t.Fatalf("plan patch = %v", err)
	}
	if len(pay.shellCustomerCalls) != 1 {
		t.Fatalf("shell customers = %d, want 1", len(pay.shellCustomerCalls))
	}
	if len(sub.unactivatedCreates) != 1 {
		t.Fatalf("unactivated subscriptions = %d, want 1", len(sub.unactivatedCreates))
	}
	if len(sub.creates) != 0 || len(sub.swaps) != 0 {
		t.Fatal("the charged CreateSubscription/swap verbs must never fire at the shell mint")
	}

	row, err := f.tn.FindByID(context.Background(), id)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if row.SubscriptionID == nil || *row.SubscriptionID != "sub_shell_9" {
		t.Fatalf("subscription_id = %v, want the minted opaque ref", row.SubscriptionID)
	}
	if row.SubscriptionStatus == nil || *row.SubscriptionStatus != payments.SubscriptionIncomplete {
		t.Fatalf("subscription_status = %v, want %q", row.SubscriptionStatus, payments.SubscriptionIncomplete)
	}

	// Exact per-request keys handed to the adapter seam (tenant id-1,
	// customer cus_test_4242, plan pro). Derived from the FULL payload —
	// no stable per-tenant key is ever reused with different params.
	// There is no shell-invoice key: Stripe creates the first Invoice
	// inside the subscription call (default_incomplete).
	if got, want := pay.shellCustomerCalls[0].IdempotencyKey, "shell-customer-4618c6ecf819a5d47f91e612"; got != want {
		t.Fatalf("customer key = %q, want exact %q", got, want)
	}
	if got, want := sub.unactivatedCreates[0].IdempotencyKey, "shell-subscription-702e41243f4147dfe6d2a72b"; got != want {
		t.Fatalf("subscription key = %q, want exact %q", got, want)
	}
}

// Derivation contract: identical requests collide (D11 replay reuse),
// changed requests do not (user ruling "DO NOT REUSE IDEMPOTENCY KEYS").
func TestShellIdempotencyKeyDerivation(t *testing.T) {
	tenant := "id-1"
	customer := "cus_test_4242"
	same := shellIdempotencyKey(tenant, "subscription", customer, "pro", shellSubscriptionShape)
	if again := shellIdempotencyKey(tenant, "subscription", customer, "pro", shellSubscriptionShape); again != same {
		t.Fatal("identical request derived different keys — replay would orphan a second object")
	}
	if want := "shell-subscription-702e41243f4147dfe6d2a72b"; same != want {
		t.Fatalf("exact key = %q, want %q", same, want)
	}
	cases := []struct {
		name string
		key  string
	}{
		{"changed plan", shellIdempotencyKey(tenant, "subscription", customer, "scale", shellSubscriptionShape)},
		{"changed customer", shellIdempotencyKey(tenant, "subscription", "cus_other", "pro", shellSubscriptionShape)},
		{"changed payment behavior", shellIdempotencyKey(tenant, "subscription", customer, "pro",
			"payment_behavior=allow_incomplete|collection_method=charge_automatically|no_default_payment_method")},
		{"changed tenant", shellIdempotencyKey("id-2", "subscription", customer, "pro", shellSubscriptionShape)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.key == same {
				t.Fatalf("%s reused the same key %q — Stripe would 400 idempotency_error", tc.name, tc.key)
			}
		})
	}
	if want := "shell-subscription-84cc6be7bcf2311026d4530e"; cases[0].key != want {
		t.Fatalf("changed-plan key = %q, want exact %q", cases[0].key, want)
	}
	if want := "shell-subscription-6666e7f01361cef17f2403ed"; cases[2].key != want {
		t.Fatalf("old-shape key = %q, want exact %q", cases[2].key, want)
	}
	if !strings.HasPrefix(same, "shell-subscription-") {
		t.Fatalf("key %q lost its tenant-row-scoped act namespace", same)
	}
}

// Journey-level: a changed plan on the same tenant gets a DIFFERENT
// subscription key; the customer leg (unchanged params) keeps its key.
func TestShellMintChangedPlanDerivesNewKey(t *testing.T) {
	f, id, pay, sub := shellMintFixture(t, "shell-change-plan")
	if err := patchPlan(f, id, "shell-change-plan", "pro"); err != nil {
		t.Fatalf("first plan patch = %v", err)
	}
	if err := patchPlan(f, id, "shell-change-plan", "scale"); err != nil {
		t.Fatalf("second plan patch = %v", err)
	}
	if len(sub.unactivatedCreates) != 2 || len(pay.shellCustomerCalls) != 2 {
		t.Fatalf("call counts = %d/%d, want 2/2", len(sub.unactivatedCreates), len(pay.shellCustomerCalls))
	}
	if sub.unactivatedCreates[0].IdempotencyKey == sub.unactivatedCreates[1].IdempotencyKey {
		t.Fatal("a changed plan reused the subscription idempotency key")
	}
	if pay.shellCustomerCalls[0].IdempotencyKey != pay.shellCustomerCalls[1].IdempotencyKey {
		t.Fatal("unchanged customer params must keep the same key for replay reuse")
	}
}

// (b) A mint failure at any stage refuses with plan_confirm_refused,
// commits the audit row first, and writes neither projection cell nor
// the plan cell (fail-closed, no half-written row). A missing auto-created
// first Invoice ref is also a failure — the ruled shell is incomplete.
func TestShellMintFailureRefusesAuditFirstAndWritesNothing(t *testing.T) {
	cases := []struct {
		name string
		fail func(*stubCredentialingPort, *stubSubscriptionPort)
	}{
		{"customer mint", func(p *stubCredentialingPort, _ *stubSubscriptionPort) {
			p.shellCustomerErr = errors.New("stripe unavailable")
		}},
		{"subscription mint", func(_ *stubCredentialingPort, s *stubSubscriptionPort) {
			s.unactivatedErr = errors.New("price unresolved")
		}},
		{"missing first invoice", func(_ *stubCredentialingPort, s *stubSubscriptionPort) {
			s.omitFirstInvoice = true
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, id, pay, sub := shellMintFixture(t, "shell-fail")
			tc.fail(pay, sub)

			err := patchPlan(f, id, "shell-fail", "pro")
			if code, status := codeOf(err); code != CodePlanConfirmRefused || status != 422 {
				t.Fatalf("code=%s status=%d, want plan_confirm_refused/422", code, status)
			}
			if rows := confirmRows(f.svc.PlanAudit.(*captureConfirmAudit), audit.ActionTenantPlanConfirmedFailed); len(rows) != 1 {
				t.Fatalf("TenantPlanConfirmedFailed rows = %d, want 1 (audit-first)", len(rows))
			}
			row, err := f.tn.FindByID(context.Background(), id)
			if err != nil {
				t.Fatalf("FindByID: %v", err)
			}
			if row.SubscriptionID != nil || row.SubscriptionStatus != nil {
				t.Fatalf("refused mint wrote a projection cell: id=%v status=%v", row.SubscriptionID, row.SubscriptionStatus)
			}
			if row.Plan == "pro" {
				t.Fatal("refused mint wrote the plan cell")
			}
		})
	}
}

// (c) A repeat plan confirm uses the same act-scoped idempotency keys
// and reuses the same opaque refs — no second/orphaned shell.
func TestShellMintReplayReusesKeysAndRefs(t *testing.T) {
	f, id, pay, sub := shellMintFixture(t, "shell-replay")

	for i := 0; i < 2; i++ {
		if err := patchPlan(f, id, "shell-replay", "pro"); err != nil {
			t.Fatalf("plan patch %d = %v", i, err)
		}
	}
	if len(pay.shellCustomerCalls) != 2 || len(sub.unactivatedCreates) != 2 {
		t.Fatalf("mint call counts = %d/%d, want 2/2", len(pay.shellCustomerCalls), len(sub.unactivatedCreates))
	}
	if pay.shellCustomerCalls[0].IdempotencyKey != pay.shellCustomerCalls[1].IdempotencyKey ||
		sub.unactivatedCreates[0].IdempotencyKey != sub.unactivatedCreates[1].IdempotencyKey {
		t.Fatal("replay minted with a different idempotency key — would orphan a second object")
	}
	row, err := f.tn.FindByID(context.Background(), id)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if row.SubscriptionID == nil || *row.SubscriptionID != "sub_shell_9" {
		t.Fatalf("replay changed the anchored ref: %v", row.SubscriptionID)
	}
}

// (d) No email crosses any mint call. The request shapes carry no email
// field at all, and the observed calls carry only the tenant anchor.
func TestShellMintRequestsCarryNoEmail(t *testing.T) {
	for _, typ := range []reflect.Type{
		reflect.TypeOf(payments.CreateShellCustomerRequest{}),
		reflect.TypeOf(payments.CreateUnactivatedSubscriptionRequest{}),
	} {
		for i := 0; i < typ.NumField(); i++ {
			if strings.EqualFold(typ.Field(i).Name, "email") {
				t.Fatalf("%s carries an email field — the Customer must be email-less at mint (ADR-027b D16)", typ.Name())
			}
		}
	}

	f, id, pay, _ := shellMintFixture(t, "shell-no-email")
	if err := patchPlan(f, id, "shell-no-email", "pro"); err != nil {
		t.Fatalf("plan patch = %v", err)
	}
	got := pay.shellCustomerCalls[0]
	if strings.TrimSpace(got.TenantID) == "" || strings.Contains(strings.ToLower(got.TenantID), "@") {
		t.Fatalf("shell customer call carried a non-anchor identifier: %q", got.TenantID)
	}
}
