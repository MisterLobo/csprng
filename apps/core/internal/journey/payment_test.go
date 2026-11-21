// Payment RPC suite (TKT-316g): window binding, fail-closed posture,
// mask-only projection, save-leg ordering, replay exactly-once at the
// caller layer, attach/swap re-entry. Stub ports exercise the service
// against a deterministic in-memory double; the Stripe wire surface
// is covered by the port suites in internal/payments.
package journey

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/csprng/core/internal/payments"
)

// stubCredentialingPort records calls and returns canned results.
type stubCredentialingPort struct {
	getOrCreateCalls     []payments.GetOrCreateCustomerRequest
	createSetupIntents   []payments.CreateSetupIntentRequest
	saves                []payments.SavePaymentMethodRequest
	updateCustomerCalls  []payments.UpdateCustomerDetailsRequest
	shellCustomerCalls   []payments.CreateShellCustomerRequest
	getOrCreateErr       error
	createSetupIntentErr error
	saveErr              error
	updateCustomerErr    error
	shellCustomerErr     error
	customerRef          string
}

func newStubCredentialingPort() *stubCredentialingPort {
	return &stubCredentialingPort{customerRef: "cus_test_4242"}
}

func (p *stubCredentialingPort) GetOrCreateCustomer(_ context.Context, req payments.GetOrCreateCustomerRequest) (payments.GetOrCreateCustomerResult, error) {
	p.getOrCreateCalls = append(p.getOrCreateCalls, req)
	if p.getOrCreateErr != nil {
		return payments.GetOrCreateCustomerResult{}, p.getOrCreateErr
	}
	return payments.GetOrCreateCustomerResult{CustomerRef: p.customerRef}, nil
}

func (p *stubCredentialingPort) CreateSetupIntent(_ context.Context, req payments.CreateSetupIntentRequest) (payments.CreateSetupIntentResult, error) {
	p.createSetupIntents = append(p.createSetupIntents, req)
	if p.createSetupIntentErr != nil {
		return payments.CreateSetupIntentResult{}, p.createSetupIntentErr
	}
	return payments.CreateSetupIntentResult{SetupIntentRef: "seti_test_4242", ClientSecret: "seti_test_4242_secret_test", Status: "requires_payment_method"}, nil
}

func (p *stubCredentialingPort) SavePaymentMethod(_ context.Context, req payments.SavePaymentMethodRequest) (payments.SavePaymentMethodResult, error) {
	p.saves = append(p.saves, req)
	if p.saveErr != nil {
		return payments.SavePaymentMethodResult{}, p.saveErr
	}
	return payments.SavePaymentMethodResult{PaymentMethodRef: req.PaymentMethodRef, CustomerRef: req.CustomerRef}, nil
}

func (p *stubCredentialingPort) UpdateCustomerDetailsFromConfirmationToken(_ context.Context, req payments.UpdateCustomerDetailsRequest) (payments.UpdateCustomerDetailsResult, error) {
	p.updateCustomerCalls = append(p.updateCustomerCalls, req)
	if p.updateCustomerErr != nil {
		return payments.UpdateCustomerDetailsResult{}, p.updateCustomerErr
	}
	return payments.UpdateCustomerDetailsResult{CustomerRef: req.CustomerRef}, nil
}

func (p *stubCredentialingPort) CreateShellCustomer(_ context.Context, req payments.CreateShellCustomerRequest) (payments.CreateShellCustomerResult, error) {
	p.shellCustomerCalls = append(p.shellCustomerCalls, req)
	if p.shellCustomerErr != nil {
		return payments.CreateShellCustomerResult{}, p.shellCustomerErr
	}
	return payments.CreateShellCustomerResult{CustomerRef: p.customerRef}, nil
}

// stubSubscriptionPort records calls and returns canned results.
type stubSubscriptionPort struct {
	creates            []payments.CreateSubscriptionRequest
	swaps              []payments.UpdateSubscriptionPlanRequest
	unactivatedCreates []payments.CreateUnactivatedSubscriptionRequest
	pays               []payments.PaySubscriptionInvoiceRequest
	createErr          error
	swapErr            error
	unactivatedErr     error
	payErr             error
	payStatus          string // verified result status; "" ⇒ paid
	unactivatedRef     string
	firstInvoiceRef    string
	omitFirstInvoice   bool
}

func (p *stubSubscriptionPort) CreateSubscription(_ context.Context, req payments.CreateSubscriptionRequest) (payments.CreateSubscriptionResult, error) {
	p.creates = append(p.creates, req)
	if p.createErr != nil {
		return payments.CreateSubscriptionResult{}, p.createErr
	}
	return payments.CreateSubscriptionResult{SubscriptionRef: "sub_test_4242", Status: "active"}, nil
}

func (p *stubSubscriptionPort) UpdateSubscriptionPlan(_ context.Context, req payments.UpdateSubscriptionPlanRequest) (payments.UpdateSubscriptionPlanResult, error) {
	p.swaps = append(p.swaps, req)
	if p.swapErr != nil {
		return payments.UpdateSubscriptionPlanResult{}, p.swapErr
	}
	return payments.UpdateSubscriptionPlanResult{SubscriptionRef: req.SubscriptionRef, Status: "active"}, nil
}

func (p *stubSubscriptionPort) CancelSubscription(_ context.Context, _ payments.CancelSubscriptionRequest) (payments.CancelSubscriptionResult, error) {
	return payments.CancelSubscriptionResult{SubscriptionRef: "sub_test_4242", Status: "canceled"}, nil
}

func (p *stubSubscriptionPort) SubscriptionStatus(_ context.Context, _ payments.SubscriptionStatusRequest) (payments.SubscriptionStatusResult, error) {
	return payments.SubscriptionStatusResult{SubscriptionRef: "sub_test_4242", Status: "active"}, nil
}

func (p *stubSubscriptionPort) CreateUnactivatedSubscription(_ context.Context, req payments.CreateUnactivatedSubscriptionRequest) (payments.CreateUnactivatedSubscriptionResult, error) {
	p.unactivatedCreates = append(p.unactivatedCreates, req)
	if p.unactivatedErr != nil {
		return payments.CreateUnactivatedSubscriptionResult{}, p.unactivatedErr
	}
	ref := p.unactivatedRef
	if ref == "" {
		ref = "sub_shell_4242"
	}
	invoice := p.firstInvoiceRef
	if p.omitFirstInvoice {
		invoice = ""
	} else if invoice == "" {
		invoice = "in_shell_4242"
	}
	return payments.CreateUnactivatedSubscriptionResult{
		SubscriptionRef: ref,
		Status:          payments.SubscriptionIncomplete,
		FirstInvoiceRef: invoice,
	}, nil
}

// PaySubscriptionInvoice records the pay leg and returns the verified
// status. The default is paid (the happy-path shell fixture).
func (p *stubSubscriptionPort) PaySubscriptionInvoice(_ context.Context, req payments.PaySubscriptionInvoiceRequest) (payments.PaySubscriptionInvoiceResult, error) {
	p.pays = append(p.pays, req)
	if p.payErr != nil {
		return payments.PaySubscriptionInvoiceResult{}, p.payErr
	}
	status := p.payStatus
	if status == "" {
		status = payments.InvoicePaid
	}
	return payments.PaySubscriptionInvoiceResult{
		SubscriptionRef: req.SubscriptionRef,
		InvoiceRef:      "in_shell_4242",
		Status:          status,
	}, nil
}

type paymentFixture struct {
	*testFixture
	pay *stubCredentialingPort
	sub *stubSubscriptionPort
}

func newPaymentFixture() *paymentFixture {
	f := newFixture()
	pay := newStubCredentialingPort()
	sub := &stubSubscriptionPort{}
	f.svc.Payment = pay
	f.svc.Subscriptions = sub
	return &paymentFixture{testFixture: f, pay: pay, sub: sub}
}

func mustTenant(t *testing.T, f *paymentFixture, slug string) *Tenant {
	t.Helper()
	row, err := f.tn.FindBySlug(context.Background(), slug)
	if err != nil {
		t.Fatalf("FindBySlug(%q) = %v", slug, err)
	}
	return row
}

func setPlan(t *testing.T, f *paymentFixture, slug, plan string) {
	t.Helper()
	row := mustTenant(t, f, slug)
	row.Plan = plan
	if err := f.tn.Update(context.Background(), row); err != nil {
		t.Fatalf("Update: %v", err)
	}
}

func setStatus(t *testing.T, f *paymentFixture, slug string, status TenantStatus) {
	t.Helper()
	row := mustTenant(t, f, slug)
	row.Status = status
	if err := f.tn.Update(context.Background(), row); err != nil {
		t.Fatalf("Update: %v", err)
	}
}

func setSubscription(t *testing.T, f *paymentFixture, slug, subID string) {
	t.Helper()
	row := mustTenant(t, f, slug)
	row.SubscriptionID = &subID
	if err := f.tn.Update(context.Background(), row); err != nil {
		t.Fatalf("Update: %v", err)
	}
}

// --- window binding (the stage half of the accepted discriminant) --------

func TestCreatePaymentSetupIntentOutOfWindowRefuses(t *testing.T) {
	for status, slug := range map[TenantStatus]string{
		StatusActive:             "win-active",
		StatusProvisioningFailed: "win-failed",
		StatusDeleted:            "win-deleted",
		StatusAbandoned:          "win-abandoned",
		StatusSuspended:          "win-suspended",
	} {
		t.Run(string(status), func(t *testing.T) {
			f := newPaymentFixture()
			createWizard(t, f.testFixture, slug)
			setStatus(t, f, slug, status)
			sess := boundSess(mustTenant(t, f, slug).ID)
			_, err := f.svc.CreatePaymentSetupIntent(context.Background(), sess, slug, "key-1")
			code, status403 := codeOf(err)
			if code != CodeForbidden || status403 != 403 {
				t.Fatalf("code=%s status=%d, want forbidden/403", code, status403)
			}
			if len(f.pay.getOrCreateCalls) != 0 || len(f.pay.createSetupIntents) != 0 {
				t.Fatal("out-of-window call reached the payment seam")
			}
		})
	}
}

func TestCreatePaymentSetupIntentProvisioningWindowAdmitted(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "prov-window")
	setStatus(t, f, "prov-window", StatusProvisioning)
	sess := boundSess(mustTenant(t, f, "prov-window").ID)
	res, err := f.svc.CreatePaymentSetupIntent(context.Background(), sess, "prov-window", "key-2")
	if err != nil {
		t.Fatalf("provisioning window must admit: %v", err)
	}
	if res.ClientSecret == "" {
		t.Fatal("missing client secret")
	}
}

// The accepted two-phase lifecycle (ADR-011a D11 / ADR-049 / ADR-027b)
// moves the first-admin card step to waiting_for_payment. The window
// predicate must admit both payment-owing stages alongside the
// org-phase-incomplete stages, and keep every terminal/out-of-window
// stage fail-closed.
func TestPaymentStageIncompleteAdmitsPaymentOwingStages(t *testing.T) {
	for _, status := range []TenantStatus{
		StatusWizardInProgress, StatusProvisioning, StatusPendingAccept, StatusWaitForPayment,
	} {
		if !paymentStageIncomplete(status) {
			t.Errorf("paymentStageIncomplete(%q) = false, want true", status)
		}
	}
	for _, status := range []TenantStatus{
		StatusActive, StatusProvisioningFailed, StatusDeleted, StatusAbandoned,
		StatusSuspended, StatusPending, StatusPastDue, StatusPaymentFailed,
	} {
		if paymentStageIncomplete(status) {
			t.Errorf("paymentStageIncomplete(%q) = true, want false", status)
		}
	}
}

func TestCreatePaymentSetupIntentPaymentOwingStagesAdmitted(t *testing.T) {
	for status, slug := range map[TenantStatus]string{
		StatusPendingAccept:  "pay-accept-window",
		StatusWaitForPayment: "pay-owing-window",
	} {
		t.Run(string(status), func(t *testing.T) {
			f := newPaymentFixture()
			createWizard(t, f.testFixture, slug)
			setStatus(t, f, slug, status)
			sess := boundSess(mustTenant(t, f, slug).ID)
			res, err := f.svc.CreatePaymentSetupIntent(context.Background(), sess, slug, "key-pay-window")
			if err != nil {
				t.Fatalf("%s window must admit: %v", status, err)
			}
			if res.ClientSecret == "" {
				t.Fatal("missing client secret")
			}
		})
	}
}

func TestPaymentRPCsIsolateUnauthorizedCaller(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "unauthz-window")
	_, err := f.svc.CreatePaymentSetupIntent(context.Background(), nil, "unauthz-window", "key-3")
	if code, status := codeOf(err); code != CodeUnauthorized || status != 401 {
		t.Fatalf("code=%s status=%d, want unauthorized/401", code, status)
	}
	_, err = f.svc.SavePaymentMethod(context.Background(), nil, "unauthz-window", "pm_abc123", "key-4")
	if code, status := codeOf(err); code != CodeUnauthorized || status != 401 {
		t.Fatalf("code=%s status=%d, want unauthorized/401", code, status)
	}
}

func TestPaymentRPCsRejectForeignBind(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "bind-owner")
	createWizard(t, f.testFixture, "bind-other")
	ownerID := mustTenant(t, f, "bind-owner").ID
	// Bound to the owner row only; addressed call names the other row.
	sess := boundSess(ownerID)
	_, err := f.svc.CreatePaymentSetupIntent(context.Background(), sess, "bind-other", "key-5")
	if code, status := codeOf(err); code != CodeForbidden || status != 403 {
		t.Fatalf("code=%s status=%d, want forbidden/403", code, status)
	}
}

// --- fail-closed posture ---------------------------------------------------

func TestCreatePaymentSetupIntentBackendAbsent503(t *testing.T) {
	f := newFixture() // Payment nil — the honest backend-absent state
	createWizard(t, f, "backend-absent")
	sess := boundSess(mustTenant(t, &paymentFixture{testFixture: f}, "backend-absent").ID)
	_, err := f.svc.CreatePaymentSetupIntent(context.Background(), sess, "backend-absent", "key-6")
	if code, status := codeOf(err); code != CodePaymentBackendUnavailable || status != 503 {
		t.Fatalf("code=%s status=%d, want payment_unavailable/503", code, status)
	}
}

func TestSavePaymentMethodBackendAbsentStillStoresNothing(t *testing.T) {
	f := newFixture()
	createWizard(t, f, "backend-absent-save")
	sess := boundSess(mustTenant(t, &paymentFixture{testFixture: f}, "backend-absent-save").ID)
	_, err := f.svc.SavePaymentMethod(context.Background(), sess, "backend-absent-save", "pm_abc123", "key-7")
	if code, status := codeOf(err); code != CodePaymentBackendUnavailable || status != 503 {
		t.Fatalf("code=%s status=%d, want payment_unavailable/503", code, status)
	}
	if row := mustTenant(t, &paymentFixture{testFixture: f}, "backend-absent-save"); row.PaymentMethodID != nil {
		t.Fatal("pm id stored despite the absent backend")
	}
}

// --- happy path + projection ------------------------------------------------

func TestSavePaymentMethodHappyPathMaskOnlyProjection(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "save-happy")
	setPlan(t, f, "save-happy", "Pro")
	// ADR-027b shell mints anchor subscription_id before payment: the
	// live save takes the attach/swap path, never the create fallback.
	setSubscription(t, f, "save-happy", "sub_existing_4242")
	sess := boundSess(mustTenant(t, f, "save-happy").ID)
	res, err := f.svc.SavePaymentMethod(context.Background(), sess, "save-happy", "pm_card_001", "save-key-1")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !res.Saved {
		t.Fatal("Saved=false on the happy path")
	}
	// Plan + status untouched; pm stored; subscription_id persisted by
	// the fire (ruling 4 — the subscription anchor is the one additional
	// write this RPC is authorized to make).
	row := mustTenant(t, f, "save-happy")
	if row.Plan != "Pro" {
		t.Fatalf("plan mutated: %q", row.Plan)
	}
	if row.Status != StatusWizardInProgress {
		t.Fatalf("status mutated: %q", row.Status)
	}
	if row.PaymentMethodID == nil || *row.PaymentMethodID != "pm_card_001" {
		t.Fatalf("payment_method_id = %v", row.PaymentMethodID)
	}
	if row.SubscriptionID == nil || *row.SubscriptionID != "sub_existing_4242" {
		t.Fatalf("subscription_id = %v, want sub_existing_4242 (anchor preserved on swap)", row.SubscriptionID)
	}
	d := row.Detail()
	if !d.PaymentMethodPresent {
		t.Fatal("Detail projection lost payment_method_present")
	}
	// Exactly one attach/swap fired, against the plan cell from the record.
	if len(f.sub.swaps) != 1 {
		t.Fatalf("subscription swaps = %d, want 1", len(f.sub.swaps))
	}
	got := f.sub.swaps[0]
	if got.SubscriptionRef != "sub_existing_4242" || got.PlanKey != "Pro" || got.PaymentMethodRef != "pm_card_001" {
		t.Fatalf("swap request = %+v", got)
	}
	if len(f.sub.creates) != 0 {
		t.Fatalf("unexpected second create: %+v", f.sub.creates)
	}
	// SetupIntent confirmation already attached the PM to the Customer:
	// no re-resolution and no explicit attach on the save path.
	if len(f.pay.getOrCreateCalls) != 0 || len(f.pay.saves) != 0 {
		t.Fatalf("redundant customer calls: get-or-create=%d attach=%d",
			len(f.pay.getOrCreateCalls), len(f.pay.saves))
	}
}

func TestSavePaymentMethodReEntrySwapsNeverSecondCreate(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "save-reentry")
	setPlan(t, f, "save-reentry", "Pro")
	setSubscription(t, f, "save-reentry", "sub_existing_4242")
	sess := boundSess(mustTenant(t, f, "save-reentry").ID)
	res, err := f.svc.SavePaymentMethod(context.Background(), sess, "save-reentry", "pm_card_002", "save-key-2")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !res.Saved {
		t.Fatal("Saved=false on the re-entry path")
	}
	if len(f.sub.swaps) != 1 {
		t.Fatalf("swap calls = %d, want 1", len(f.sub.swaps))
	}
	if len(f.sub.creates) != 0 {
		t.Fatalf("second subscription create on re-entry — the re-entry pin was violated: %+v", f.sub.creates)
	}
	swap := f.sub.swaps[0]
	if swap.SubscriptionRef != "sub_existing_4242" || swap.PlanKey != "Pro" {
		t.Fatalf("swap = %+v", swap)
	}
	// Ruling 4: the swap re-persists the (unchanged) anchor — the row
	// still carries the existing subscription, never a second one.
	if anchor := mustTenant(t, f, "save-reentry").SubscriptionID; anchor == nil || *anchor != "sub_existing_4242" {
		t.Fatalf("subscription_id = %v, want sub_existing_4242 (anchor preserved on swap)", anchor)
	}
}

func TestSavePaymentMethodReplayRecordedAckNoSecondFire(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "save-replay")
	setPlan(t, f, "save-replay", "Pro")
	setSubscription(t, f, "save-replay", "sub_existing_4242")
	sess := boundSess(mustTenant(t, f, "save-replay").ID)
	ctx := context.Background()
	first, err := f.svc.SavePaymentMethod(ctx, sess, "save-replay", "pm_card_003", "save-key-3")
	if err != nil {
		t.Fatalf("first save: %v", err)
	}
	second, err := f.svc.SavePaymentMethod(ctx, sess, "save-replay", "pm_card_003", "save-key-3")
	if err != nil {
		t.Fatalf("replayed save: %v", err)
	}
	if !first.Saved || !second.Saved {
		t.Fatal("replay lost the recorded ack")
	}
	// No customer resolution / explicit attach on the save path at all,
	// and replay never re-fires the subscription swap.
	if n := len(f.pay.getOrCreateCalls); n != 0 {
		t.Fatalf("get-or-create calls = %d, want 0", n)
	}
	if n := len(f.pay.saves); n != 0 {
		t.Fatalf("attach calls = %d, want 0", n)
	}
	if n := len(f.sub.swaps); n != 1 {
		t.Fatalf("subscription swaps = %d, want exactly 1 (replay never re-fires)", n)
	}
}

func TestSavePaymentMethodUnsellablePlanRefusal422(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "save-unsellable")
	setPlan(t, f, "save-unsellable", "starter")
	setSubscription(t, f, "save-unsellable", "sub_existing_4242")
	f.sub.swapErr = payments.ErrPlanPriceUnresolved
	sess := boundSess(mustTenant(t, f, "save-unsellable").ID)
	_, err := f.svc.SavePaymentMethod(context.Background(), sess, "save-unsellable", "pm_card_004", "save-key-4")
	code, status := codeOf(err)
	if code != CodePlanConfirmRefused || status != 422 {
		t.Fatalf("code=%s status=%d, want plan_confirm_refused/422", code, status)
	}
	// The pm is stored before the fire — deterministic refusal, no
	// silent success, no inferred plan, no default.
	row := mustTenant(t, f, "save-unsellable")
	if row.PaymentMethodID == nil {
		t.Fatal("pm must be stored before the fire")
	}
	// A refused swap leaves the pre-existing shell anchor unchanged —
	// the fire did not create or re-home a subscription.
	if row.SubscriptionID == nil || *row.SubscriptionID != "sub_existing_4242" {
		t.Fatalf("subscription_id = %v, want the unchanged shell anchor", row.SubscriptionID)
	}
}

// --- shape validation (boundary discipline) ---------------------------------

func TestPaymentMethodIDShapeFailures(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "pm-shape")
	sess := boundSess(mustTenant(t, f, "pm-shape").ID)
	for _, id := range []string{"", "card_001", "pm_ has space", "pm_" + strings.Repeat("a", 300), "pm_nul\x00byte"} {
		if _, err := f.svc.SavePaymentMethod(context.Background(), sess, "pm-shape", id, "save-key-5"); err == nil {
			t.Fatalf("id %q must refuse at the boundary", id)
		} else if code, status := codeOf(err); code != CodeValidationFailed || status != 422 {
			t.Fatalf("id %q: code=%s status=%d, want validation_failed/422", id, code, status)
		}
	}
}

func TestPaymentIdempotencyKeyShapeFailures(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "key-shape")
	sess := boundSess(mustTenant(t, f, "key-shape").ID)
	for _, key := range []string{"", "has space", "has\ttab", "new\nline"} {
		if _, err := f.svc.CreatePaymentSetupIntent(context.Background(), sess, "key-shape", key); err == nil {
			t.Fatalf("key %q must refuse at the boundary", key)
		} else if code, status := codeOf(err); code != CodeValidationFailed || status != 422 {
			t.Fatalf("key %q: code=%s status=%d, want validation_failed/422", key, code, status)
		}
	}
}

// --- setup intent happy path -------------------------------------------------

func TestCreatePaymentSetupIntentHappyPath(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "seti-happy")
	sess := boundSess(mustTenant(t, f, "seti-happy").ID)
	res, err := f.svc.CreatePaymentSetupIntent(context.Background(), sess, "seti-happy", "intent-key-6")
	if err != nil {
		t.Fatalf("setup intent: %v", err)
	}
	if res.ClientSecret != "seti_test_4242_secret_test" {
		t.Fatalf("client secret = %q", res.ClientSecret)
	}
	if n := len(f.pay.getOrCreateCalls); n != 1 {
		t.Fatalf("get-or-create calls = %d, want 1", n)
	}
	g := f.pay.getOrCreateCalls[0]
	if g.TenantID != mustTenant(t, f, "seti-happy").ID {
		t.Fatalf("customer keyed to %q, want tenant id", g.TenantID)
	}
}

// --- the pm id never reaches any response ------------------------------------

func TestSavePaymentMethodResponseCarriesNoPMId(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "pm-noleak")
	setPlan(t, f, "pm-noleak", "Pro")
	// ADR-027b shell mint anchors subscription_id before payment; this
	// success-expecting fixture needs the same anchor as the happy-path
	// sibling (the no-sub save now fails closed by ruling).
	setSubscription(t, f, "pm-noleak", "sub_existing_4242")
	sess := boundSess(mustTenant(t, f, "pm-noleak").ID)
	res, err := f.svc.SavePaymentMethod(context.Background(), sess, "pm-noleak", "pm_card_005_srcretish", "save-key-6")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if strings.Contains(fmt.Sprintf("%+v", res), "pm_card_005_srcretish") {
		t.Fatal("pm id leaked onto the response struct")
	}
}

// --- pay the shell's first invoice at save (P0 ruling 2026-11-21) -----------

// Happy path: a shell-anchored tenant on the payment-owing stage pays
// exactly one first invoice against the attached PM, using the same
// caller key under a distinct, stable pay-leg namespace (so a replay
// cannot collide with the attach/swap leg's charge).
func TestSavePaymentMethodPaysShellFirstInvoice(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "shell-pay-happy")
	setPlan(t, f, "shell-pay-happy", "Pro")
	setStatus(t, f, "shell-pay-happy", StatusWaitForPayment)
	setSubscription(t, f, "shell-pay-happy", "sub_shell_4242")
	sess := boundSess(mustTenant(t, f, "shell-pay-happy").ID)
	res, err := f.svc.SavePaymentMethod(context.Background(), sess, "shell-pay-happy", "pm_shell_001", "shell-save-key")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !res.Saved {
		t.Fatal("Saved=false after a verified paid invoice")
	}
	if n := len(f.sub.pays); n != 1 {
		t.Fatalf("invoice pay calls = %d, want exactly 1", n)
	}
	p := f.sub.pays[0]
	if p.SubscriptionRef != "sub_shell_4242" || p.PaymentMethodRef != "pm_shell_001" {
		t.Fatalf("pay request = %+v, want shell anchor + attached PM", p)
	}
	if p.IdempotencyKey != "shell-save-key:invoice_pay" {
		t.Fatalf("pay key = %q, want the pay-leg namespace", p.IdempotencyKey)
	}
	if p.IdempotencyKey == "shell-save-key:subscriptions" {
		t.Fatal("pay leg reused the attach/swap key namespace — replay could double-charge")
	}
	// Re-entry attach/swap fired, never a second subscription create.
	if len(f.sub.creates) != 0 || len(f.sub.swaps) != 1 {
		t.Fatalf("creates=%d swaps=%d, want 0/1", len(f.sub.creates), len(f.sub.swaps))
	}
	// No lifecycle drift: status is unchanged by this save.
	if got := mustTenant(t, f, "shell-pay-happy").Status; got != StatusWaitForPayment {
		t.Fatalf("status drifted to %q", got)
	}
}

// Replay: the same save intent (same caller key) is deduped at the
// service layer, so only one pay leg is ever issued — one charge.
func TestSavePaymentMethodPaysShellFirstInvoiceOnceOnReplay(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "shell-pay-replay")
	setPlan(t, f, "shell-pay-replay", "Pro")
	setSubscription(t, f, "shell-pay-replay", "sub_shell_4242")
	sess := boundSess(mustTenant(t, f, "shell-pay-replay").ID)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		res, err := f.svc.SavePaymentMethod(ctx, sess, "shell-pay-replay", "pm_shell_002", "shell-replay-key")
		if err != nil || !res.Saved {
			t.Fatalf("save %d: res=%+v err=%v", i, res, err)
		}
	}
	if n := len(f.sub.pays); n != 1 {
		t.Fatalf("invoice pay calls = %d, want exactly 1 on replay", n)
	}
}

// Fail closed: an unpayable/absent first invoice refuses the save with
// the payment-backend class — no fabricated success, no status drift.
func TestSavePaymentMethodPayFailureNoAck(t *testing.T) {
	for name, payErr := range map[string]error{
		"no_invoice":  payments.ErrFirstInvoiceUnresolved,
		"not_payable": payments.ErrInvoiceNotPayable,
		"circuit":     payments.ErrCircuitOpen,
	} {
		t.Run(name, func(t *testing.T) {
			f := newPaymentFixture()
			createWizard(t, f.testFixture, "shell-pay-fail")
			setPlan(t, f, "shell-pay-fail", "Pro")
			setStatus(t, f, "shell-pay-fail", StatusWaitForPayment)
			setSubscription(t, f, "shell-pay-fail", "sub_shell_4242")
			f.sub.payErr = payErr
			sess := boundSess(mustTenant(t, f, "shell-pay-fail").ID)
			res, err := f.svc.SavePaymentMethod(context.Background(), sess, "shell-pay-fail", "pm_shell_003", "shell-fail-key")
			if code, status := codeOf(err); code != CodePaymentBackendUnavailable || status != 503 {
				t.Fatalf("code=%s status=%d, want payment_unavailable/503", code, status)
			}
			if res.Saved {
				t.Fatal("Saved=true on a failed invoice pay — fabricated success")
			}
			if got := mustTenant(t, f, "shell-pay-fail").Status; got != StatusWaitForPayment {
				t.Fatalf("status drifted to %q on a failed pay", got)
			}
		})
	}
}

// The pay leg's key is derived from the caller key only — no pm id, no
// landlord e-mail, no invoice reference — and stays a bounded opaque
// string (the no-PII discipline at the service seam).
func TestPayLegKeyCarriesNoPMIdOrInvoiceRef(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "shell-pay-no-pii")
	setPlan(t, f, "shell-pay-no-pii", "Pro")
	setSubscription(t, f, "shell-pay-no-pii", "sub_shell_4242")
	sess := boundSess(mustTenant(t, f, "shell-pay-no-pii").ID)
	if _, err := f.svc.SavePaymentMethod(context.Background(), sess, "shell-pay-no-pii", "pm_secret_4444", "caller-key-5555"); err != nil {
		t.Fatalf("save: %v", err)
	}
	key := f.sub.pays[0].IdempotencyKey
	for _, secret := range []string{"pm_secret_4444", "in_shell_4242", "admin@acme.test"} {
		if strings.Contains(key, secret) {
			t.Fatalf("pay key leaked %q", secret)
		}
	}
}

// ADR-027b D15/D16 + Deferred row 7 (successor ruling 2026-11-21): the
// dedicated PRE-confirm seam retrieves the LIVE token by its opaque ref
// and updates the SAME founder-minted Customer (D8). Only the opaque
// ctoken_ ref crosses our boundary; no PII in the call, response or row.
func TestUpdateCustomerDetailsFromLiveToken(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "customer-details-happy")
	setPlan(t, f, "customer-details-happy", "Pro")
	sess := boundSess(mustTenant(t, f, "customer-details-happy").ID)
	res, err := f.svc.UpdateCustomerDetails(
		context.Background(), sess, "customer-details-happy", "ctoken_live_001", "details-key")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !res.Updated {
		t.Fatal("expected Updated ack")
	}
	if len(f.pay.updateCustomerCalls) != 1 {
		t.Fatalf("update-customer calls = %d, want 1", len(f.pay.updateCustomerCalls))
	}
	call := f.pay.updateCustomerCalls[0]
	if call.CustomerRef != "cus_test_4242" {
		t.Fatalf("customer ref = %q, want the GetOrCreateCustomer ref", call.CustomerRef)
	}
	if call.ConfirmationTokenRef != "ctoken_live_001" {
		t.Fatalf("token ref = %q, want the opaque ref verbatim", call.ConfirmationTokenRef)
	}
	if call.IdempotencyKey != "details-key:customer_details" {
		t.Fatalf("key = %q, want distinct :customer_details namespace", call.IdempotencyKey)
	}
	// No PII or token ref persisted on the tenant row or echoed in the ack.
	row := mustTenant(t, f, "customer-details-happy")
	if strings.Contains(fmt.Sprintf("%+v", row), "ctoken_live_001") {
		t.Fatal("token ref leaked onto the tenant row")
	}
	if strings.Contains(fmt.Sprintf("%+v", res), "ctoken_live_001") {
		t.Fatal("token ref echoed in the ack")
	}
}

func TestUpdateCustomerDetailsFailureNoAck(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "customer-details-fail")
	setPlan(t, f, "customer-details-fail", "Pro")
	sess := boundSess(mustTenant(t, f, "customer-details-fail").ID)
	f.pay.updateCustomerErr = errors.New("adapter refused")
	res, err := f.svc.UpdateCustomerDetails(
		context.Background(), sess, "customer-details-fail", "ctoken_live_002", "details-fail-key")
	if code, status := codeOf(err); code != CodePaymentBackendUnavailable || status != 503 {
		t.Fatalf("code=%s status=%d, want payment_unavailable/503", code, status)
	}
	if res.Updated {
		t.Fatal("Updated=true on a failed customer update — fabricated success")
	}
	if strings.Contains(err.Error(), "ctoken_live_002") {
		t.Fatalf("error echoed the token ref: %v", err)
	}
}

func TestUpdateCustomerDetailsRejectsWrongTokenShape(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "customer-details-shape")
	setPlan(t, f, "customer-details-shape", "Pro")
	sess := boundSess(mustTenant(t, f, "customer-details-shape").ID)
	for _, bad := range []string{"", "pm_not_a_token", "ctoken_bad\nref"} {
		_, err := f.svc.UpdateCustomerDetails(context.Background(), sess, "customer-details-shape", bad, "shape-key")
		if err == nil {
			t.Fatalf("token shape %q: expected validation refusal", bad)
		}
	}
	if len(f.pay.updateCustomerCalls) != 0 {
		t.Fatal("invalid token shape reached the port")
	}
}

// TKT-316g (2026-11-21, "then SavePaymentMethod no longer calls
// GetOrCreateCustomer. saves network trips"): a normal anchored-subscription
// save performs NO customer resolution and NO explicit PM attach (the
// SetupIntent's Customer already attached the PM at Stripe) while still
// firing the attach/swap and invoice-pay legs.
func TestSavePaymentMethodDoesNotResolveCustomerOrAttach(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "no-attach-happy")
	setPlan(t, f, "no-attach-happy", "Pro")
	setSubscription(t, f, "no-attach-happy", "sub_existing_4242")
	sess := boundSess(mustTenant(t, f, "no-attach-happy").ID)
	res, err := f.svc.SavePaymentMethod(context.Background(), sess, "no-attach-happy", "pm_no_attach", "no-attach-key")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !res.Saved {
		t.Fatal("expected Saved ack")
	}
	if len(f.pay.getOrCreateCalls) != 0 || len(f.pay.saves) != 0 {
		t.Fatalf("redundant Stripe trips: get-or-create=%d attach=%d",
			len(f.pay.getOrCreateCalls), len(f.pay.saves))
	}
	if len(f.sub.swaps) != 1 || len(f.sub.pays) != 1 || len(f.sub.creates) != 0 {
		t.Fatalf("fire legs: swaps=%d pays=%d creates=%d, want 1/1/0",
			len(f.sub.swaps), len(f.sub.pays), len(f.sub.creates))
	}
}

// A save with no anchored subscription cannot be served without
// re-resolving a Customer — fail closed rather than reintroducing the
// dropped get-or-create call for this inert (shell-guaranteed) branch.
func TestSavePaymentMethodNoSubscriptionFailsClosed(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "no-sub-fail")
	setPlan(t, f, "no-sub-fail", "Pro")
	sess := boundSess(mustTenant(t, f, "no-sub-fail").ID)
	res, err := f.svc.SavePaymentMethod(context.Background(), sess, "no-sub-fail", "pm_no_sub", "no-sub-key")
	if code, status := codeOf(err); code != CodePaymentBackendUnavailable || status != 503 {
		t.Fatalf("code=%s status=%d, want payment_unavailable/503", code, status)
	}
	if res.Saved {
		t.Fatal("fabricated success on the no-sub branch")
	}
	if len(f.sub.creates) != 0 || len(f.sub.pays) != 0 {
		t.Fatalf("no-sub branch must not create/pay: creates=%d pays=%d", len(f.sub.creates), len(f.sub.pays))
	}
}
