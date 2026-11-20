// SaaS-lane structural Stripe shell mint suite (ADR-027b, TKT-316z).
// The full mint runs through PatchTenant against in-memory stub ports:
// no live Stripe call is reachable. It proves the three artefacts are
// minted through the port family, BOTH projection cells are written in
// one row mutation, failures refuse audit-first with no tenant write,
// replay is key-stable, and no email is carried at mint.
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

func shellMintFixture(t *testing.T, slug string) (*testFixture, string, *stubCredentialingPort, *stubSubscriptionPort, *stubInvoicePort) {
	t.Helper()
	f := newFixture()
	id := createWizard(t, f, slug)
	pay := newStubCredentialingPort()
	sub := &stubSubscriptionPort{unactivatedRef: "sub_shell_9"}
	inv := &stubInvoicePort{ref: "in_shell_9"}
	f.svc.Payment = pay
	f.svc.Subscriptions = sub
	f.svc.Invoices = inv
	return f, id, pay, sub, inv
}

func patchPlan(f *testFixture, id, slug, plan string) error {
	_, err := f.svc.PatchTenant(context.Background(), boundSess(id), slug,
		PatchTenantInput{PatchTenantRequest: PatchTenantRequest{Plan: &plan}})
	return err
}

// (a) One Customer + one unactivated Subscription + one unpaid Invoice,
// and BOTH tenant cells written together. The charged CreateSubscription
// verb is never called — the shell is a distinct port verb.
func TestShellMintMintsThreeArtefactsAndWritesBothCells(t *testing.T) {
	f, id, pay, sub, inv := shellMintFixture(t, "shell-happy")

	if err := patchPlan(f, id, "shell-happy", "pro"); err != nil {
		t.Fatalf("plan patch = %v", err)
	}
	if len(pay.shellCustomerCalls) != 1 {
		t.Fatalf("shell customers = %d, want 1", len(pay.shellCustomerCalls))
	}
	if len(sub.unactivatedCreates) != 1 {
		t.Fatalf("unactivated subscriptions = %d, want 1", len(sub.unactivatedCreates))
	}
	if len(inv.calls) != 1 {
		t.Fatalf("unpaid invoices = %d, want 1", len(inv.calls))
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

	// Caller-minted keys are scoped by act on the tenant row's own key.
	if got := pay.shellCustomerCalls[0].IdempotencyKey; got != shellKeyScope(id, "customer") {
		t.Fatalf("customer key = %q, want %q", got, shellKeyScope(id, "customer"))
	}
	if got := sub.unactivatedCreates[0].IdempotencyKey; got != shellKeyScope(id, "subscription") {
		t.Fatalf("subscription key = %q, want %q", got, shellKeyScope(id, "subscription"))
	}
	if got := inv.calls[0].IdempotencyKey; got != shellKeyScope(id, "invoice") {
		t.Fatalf("invoice key = %q, want %q", got, shellKeyScope(id, "invoice"))
	}
}

// (b) A mint failure at any stage refuses with plan_confirm_refused,
// commits the audit row first, and writes neither projection cell nor
// the plan cell (fail-closed, no half-written row).
func TestShellMintFailureRefusesAuditFirstAndWritesNothing(t *testing.T) {
	cases := []struct {
		name string
		fail func(*stubCredentialingPort, *stubSubscriptionPort, *stubInvoicePort)
	}{
		{"customer mint", func(p *stubCredentialingPort, _ *stubSubscriptionPort, _ *stubInvoicePort) {
			p.shellCustomerErr = errors.New("stripe unavailable")
		}},
		{"subscription mint", func(_ *stubCredentialingPort, s *stubSubscriptionPort, _ *stubInvoicePort) {
			s.unactivatedErr = errors.New("price unresolved")
		}},
		{"invoice mint", func(_ *stubCredentialingPort, _ *stubSubscriptionPort, i *stubInvoicePort) {
			i.err = errors.New("invoice refused")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, id, pay, sub, inv := shellMintFixture(t, "shell-fail")
			tc.fail(pay, sub, inv)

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
	f, id, pay, sub, inv := shellMintFixture(t, "shell-replay")

	for i := 0; i < 2; i++ {
		if err := patchPlan(f, id, "shell-replay", "pro"); err != nil {
			t.Fatalf("plan patch %d = %v", i, err)
		}
	}
	if len(pay.shellCustomerCalls) != 2 || len(sub.unactivatedCreates) != 2 || len(inv.calls) != 2 {
		t.Fatalf("mint call counts = %d/%d/%d, want 2/2/2", len(pay.shellCustomerCalls), len(sub.unactivatedCreates), len(inv.calls))
	}
	if pay.shellCustomerCalls[0].IdempotencyKey != pay.shellCustomerCalls[1].IdempotencyKey ||
		sub.unactivatedCreates[0].IdempotencyKey != sub.unactivatedCreates[1].IdempotencyKey ||
		inv.calls[0].IdempotencyKey != inv.calls[1].IdempotencyKey {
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
		reflect.TypeOf(payments.CreateUnpaidInvoiceRequest{}),
	} {
		for i := 0; i < typ.NumField(); i++ {
			if strings.EqualFold(typ.Field(i).Name, "email") {
				t.Fatalf("%s carries an email field — the Customer must be email-less at mint (ADR-027b D16)", typ.Name())
			}
		}
	}

	f, id, pay, _, _ := shellMintFixture(t, "shell-no-email")
	if err := patchPlan(f, id, "shell-no-email", "pro"); err != nil {
		t.Fatalf("plan patch = %v", err)
	}
	got := pay.shellCustomerCalls[0]
	if strings.TrimSpace(got.TenantID) == "" || strings.Contains(strings.ToLower(got.TenantID), "@") {
		t.Fatalf("shell customer call carried a non-anchor identifier: %q", got.TenantID)
	}
}
