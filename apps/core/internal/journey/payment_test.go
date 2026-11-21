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
	callOrder            *[]string
}

func newStubCredentialingPort() *stubCredentialingPort {
	return &stubCredentialingPort{customerRef: "cus_test_4242"}
}

func (p *stubCredentialingPort) record(call string) {
	if p.callOrder != nil {
		*p.callOrder = append(*p.callOrder, call)
	}
}

func (p *stubCredentialingPort) GetOrCreateCustomer(_ context.Context, req payments.GetOrCreateCustomerRequest) (payments.GetOrCreateCustomerResult, error) {
	p.getOrCreateCalls = append(p.getOrCreateCalls, req)
	p.record("get_or_create")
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
	p.record("attach")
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
	statusCalls        []payments.SubscriptionStatusRequest
	statusErr          error
	statusCustomerRef  string // canonical customer on the subscription (default cus_sub_4242)
	omitCustomerRef    bool   // simulate a subscription with no customer ref
	callOrder          *[]string
}

func (p *stubSubscriptionPort) record(call string) {
	if p.callOrder != nil {
		*p.callOrder = append(*p.callOrder, call)
	}
}

func (p *stubSubscriptionPort) CreateSubscription(_ context.Context, req payments.CreateSubscriptionRequest) (payments.CreateSubscriptionResult, error) {
	p.creates = append(p.creates, req)
	p.record("create")
	if p.createErr != nil {
		return payments.CreateSubscriptionResult{}, p.createErr
	}
	return payments.CreateSubscriptionResult{SubscriptionRef: "sub_test_4242", Status: "active"}, nil
}

func (p *stubSubscriptionPort) UpdateSubscriptionPlan(_ context.Context, req payments.UpdateSubscriptionPlanRequest) (payments.UpdateSubscriptionPlanResult, error) {
	p.swaps = append(p.swaps, req)
	p.record("swap")
	if p.swapErr != nil {
		return payments.UpdateSubscriptionPlanResult{}, p.swapErr
	}
	return payments.UpdateSubscriptionPlanResult{SubscriptionRef: req.SubscriptionRef, Status: "active"}, nil
}

func (p *stubSubscriptionPort) CancelSubscription(_ context.Context, _ payments.CancelSubscriptionRequest) (payments.CancelSubscriptionResult, error) {
	return payments.CancelSubscriptionResult{SubscriptionRef: "sub_test_4242", Status: "canceled"}, nil
}

func (p *stubSubscriptionPort) SubscriptionStatus(_ context.Context, req payments.SubscriptionStatusRequest) (payments.SubscriptionStatusResult, error) {
	p.statusCalls = append(p.statusCalls, req)
	p.record("status")
	if p.statusErr != nil {
		return payments.SubscriptionStatusResult{}, p.statusErr
	}
	ref := p.statusCustomerRef
	if ref == "" && !p.omitCustomerRef {
		// Distinct from the credentialing stub's cus_test_4242 so a
		// re-searched customer can never satisfy the canonical assertions.
		ref = "cus_sub_4242"
	}
	if p.omitCustomerRef {
		ref = ""
	}
	return payments.SubscriptionStatusResult{SubscriptionRef: req.SubscriptionRef, Status: "active", CustomerRef: ref}, nil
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
	p.record("pay")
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
	pay       *stubCredentialingPort
	sub       *stubSubscriptionPort
	callOrder []string
}

func newPaymentFixture() *paymentFixture {
	f := newFixture()
	pay := newStubCredentialingPort()
	sub := &stubSubscriptionPort{}
	f.svc.Payment = pay
	f.svc.Subscriptions = sub
	pf := &paymentFixture{testFixture: f, pay: pay, sub: sub}
	pay.callOrder = &pf.callOrder
	sub.callOrder = &pf.callOrder
	return pf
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
	setSubscription(t, f, "prov-window", "sub_window_4242")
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
			setSubscription(t, f, slug, "sub_pay_window_4242")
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
	// Live-Stripe correction: the canonical customer (from the anchored
	// subscription) is resolved and the PM attached before the fire —
	// invoice.pay refuses an unattached PM. ZERO get-or-create calls.
	if len(f.pay.getOrCreateCalls) != 0 || len(f.pay.saves) != 1 || len(f.sub.statusCalls) != 1 {
		t.Fatalf("get-or-create=%d attach=%d status=%d, want 0/1/1",
			len(f.pay.getOrCreateCalls), len(f.pay.saves), len(f.sub.statusCalls))
	}
	if a := f.pay.saves[0]; a.CustomerRef != "cus_sub_4242" || a.PaymentMethodRef != "pm_card_001" {
		t.Fatalf("attach request = %+v, want the subscription's customer", a)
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
	// The first save resolves the canonical customer and attaches the PM;
	// the replay short-circuits at the replay ledger and issues neither again.
	if n := len(f.pay.getOrCreateCalls); n != 0 {
		t.Fatalf("get-or-create calls = %d, want 0 (canonical from anchor)", n)
	}
	if n := len(f.sub.statusCalls); n != 1 {
		t.Fatalf("subscription status calls = %d, want exactly 1 (replay short-circuits)", n)
	}
	if n := len(f.pay.saves); n != 1 {
		t.Fatalf("attach calls = %d, want exactly 1", n)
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
	setSubscription(t, f, "seti-happy", "sub_seti_4242")
	sess := boundSess(mustTenant(t, f, "seti-happy").ID)
	res, err := f.svc.CreatePaymentSetupIntent(context.Background(), sess, "seti-happy", "intent-key-6")
	if err != nil {
		t.Fatalf("setup intent: %v", err)
	}
	if res.ClientSecret != "seti_test_4242_secret_test" {
		t.Fatalf("client secret = %q", res.ClientSecret)
	}
	// Canonical resolution: ZERO get-or-create calls; the SetupIntent is
	// minted against the subscription's Customer, not a re-searched one.
	if n := len(f.pay.getOrCreateCalls); n != 0 {
		t.Fatalf("get-or-create calls = %d, want 0 (canonical from anchor)", n)
	}
	if n := len(f.sub.statusCalls); n != 1 {
		t.Fatalf("subscription status calls = %d, want 1", n)
	}
	if got := f.sub.statusCalls[0].SubscriptionRef; got != "sub_seti_4242" {
		t.Fatalf("status read ref = %q, want the anchored subscription", got)
	}
	if got := f.pay.createSetupIntents[0].CustomerRef; got != "cus_sub_4242" {
		t.Fatalf("SetupIntent CustomerRef = %q, want the subscription's customer", got)
	}
}

// --- the pm id never reaches any response ------------------------------------

func TestSavePaymentMethodResponseCarriesNoPMId(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "pm-noleak")
	setPlan(t, f, "pm-noleak", "Pro")
	// ADR-027b shell mint anchors subscription_id before payment; this
	// success-expecting fixture needs the same anchor as the happy-path
	// sibling so the attach/swap and invoice-pay legs fire.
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
	setSubscription(t, f, "customer-details-happy", "sub_details_4242")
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
	if call.CustomerRef != "cus_sub_4242" {
		t.Fatalf("customer ref = %q, want the subscription-anchored canonical ref", call.CustomerRef)
	}
	if n := len(f.pay.getOrCreateCalls); n != 0 {
		t.Fatalf("get-or-create calls = %d, want 0 (canonical from anchor)", n)
	}
	if n := len(f.sub.statusCalls); n != 1 {
		t.Fatalf("subscription status calls = %d, want 1", n)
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
	setSubscription(t, f, "customer-details-fail", "sub_details_fail_4242")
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

// TKT-316g (2026-11-21, live-Stripe correction of the no-attach
// optimization): a normal anchored-subscription save resolves the customer
// and explicitly attaches the PM before firing the swap and invoice pay.
// Confirming the SetupIntent does NOT attach the PM (no setup_future_usage),
// and V1Invoices.Pay requires an attached PM.
func TestSavePaymentMethodResolvesCustomerAndAttaches(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "resolve-attach-happy")
	setPlan(t, f, "resolve-attach-happy", "Pro")
	setSubscription(t, f, "resolve-attach-happy", "sub_existing_4242")
	sess := boundSess(mustTenant(t, f, "resolve-attach-happy").ID)
	res, err := f.svc.SavePaymentMethod(context.Background(), sess, "resolve-attach-happy", "pm_resolve_attach", "resolve-attach-key")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !res.Saved {
		t.Fatal("expected Saved ack")
	}
	if n := len(f.pay.getOrCreateCalls); n != 0 {
		t.Fatalf("get-or-create calls = %d, want 0 (canonical from anchor)", n)
	}
	if n := len(f.sub.statusCalls); n != 1 {
		t.Fatalf("subscription status calls = %d, want 1", n)
	}
	if got := f.sub.statusCalls[0].SubscriptionRef; got != "sub_existing_4242" {
		t.Fatalf("status read ref = %q, want the anchored subscription", got)
	}
	if n := len(f.pay.saves); n != 1 {
		t.Fatalf("attach calls = %d, want 1", n)
	}
	a := f.pay.saves[0]
	if a.CustomerRef != "cus_sub_4242" || a.PaymentMethodRef != "pm_resolve_attach" {
		t.Fatalf("attach request = %+v, want the subscription's customer", a)
	}
	if a.IdempotencyKey != "resolve-attach-key:payment_methods" {
		t.Fatalf("attach key = %q, want the caller key + :payment_methods", a.IdempotencyKey)
	}
	if len(f.sub.swaps) != 1 || len(f.sub.pays) != 1 || len(f.sub.creates) != 0 {
		t.Fatalf("fire legs: swaps=%d pays=%d creates=%d, want 1/1/0",
			len(f.sub.swaps), len(f.sub.pays), len(f.sub.creates))
	}
	if p := f.sub.pays[0]; p.PaymentMethodRef != "pm_resolve_attach" {
		t.Fatalf("pay attached the wrong PM: %+v", p)
	}
	// Ordering: read the anchored subscription's customer → attach PM →
	// fire subscription → pay the invoice. The live 400 proves attach must
	// precede invoice.pay, and the customer must be the subscription's.
	if got := strings.Join(f.callOrder, ","); got != "status,attach,swap,pay" {
		t.Fatalf("call order = %q, want status,attach,swap,pay", got)
	}
}

// No subscription anchor ⇒ canonicalCustomerRef fails closed. There is no
// Customer ref persisted in the DB and re-searching Stripe by tenant
// metadata is exactly the defect being fixed, so a save with no anchor
// must refuse rather than fabricate a customer or a second subscription.
func TestSavePaymentMethodNoAnchorFailsClosed(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "no-anchor")
	setPlan(t, f, "no-anchor", "Pro")
	sess := boundSess(mustTenant(t, f, "no-anchor").ID)
	res, err := f.svc.SavePaymentMethod(context.Background(), sess, "no-anchor", "pm_no_anchor", "no-anchor-key")
	if code, status := codeOf(err); code != CodePaymentBackendUnavailable || status != 503 {
		t.Fatalf("code=%s status=%d, want payment_unavailable/503", code, status)
	}
	if res.Saved {
		t.Fatal("Saved=true with no subscription anchor — fabricated success")
	}
	if n := len(f.sub.statusCalls); n != 0 {
		t.Fatalf("subscription status calls = %d, want 0 (no anchor to read)", n)
	}
	if n := len(f.pay.getOrCreateCalls); n != 0 {
		t.Fatalf("get-or-create calls = %d, want 0", n)
	}
	if n := len(f.pay.saves) + len(f.sub.creates) + len(f.sub.swaps) + len(f.sub.pays); n != 0 {
		t.Fatalf("a payment leg fired with no anchor (attach=%d create=%d swap=%d pay=%d)",
			len(f.pay.saves), len(f.sub.creates), len(f.sub.swaps), len(f.sub.pays))
	}
	if row := mustTenant(t, f, "no-anchor"); row.PaymentMethodID != nil {
		t.Fatal("pm id stored despite a failed canonical resolution")
	}
}

// Fail-closed variants for the two other canonical-resolution failures:
// a port error, and a subscription carrying no customer ref.
func TestPaymentPathsFailClosedOnCanonicalResolutionError(t *testing.T) {
	t.Run("port_error", func(t *testing.T) {
		f := newPaymentFixture()
		createWizard(t, f.testFixture, "canon-port-err")
		setSubscription(t, f, "canon-port-err", "sub_port_err")
		f.sub.statusErr = errors.New("subscription port down")
		sess := boundSess(mustTenant(t, f, "canon-port-err").ID)
		_, err := f.svc.CreatePaymentSetupIntent(context.Background(), sess, "canon-port-err", "key-port-err")
		if code, status := codeOf(err); code != CodePaymentBackendUnavailable || status != 503 {
			t.Fatalf("code=%s status=%d, want payment_unavailable/503", code, status)
		}
		if n := len(f.pay.createSetupIntents); n != 0 {
			t.Fatalf("SetupIntent created on a port error: %d", n)
		}
	})
	t.Run("missing_customer_ref", func(t *testing.T) {
		f := newPaymentFixture()
		createWizard(t, f.testFixture, "canon-no-cus")
		setSubscription(t, f, "canon-no-cus", "sub_no_cus")
		f.sub.omitCustomerRef = true
		sess := boundSess(mustTenant(t, f, "canon-no-cus").ID)
		_, err := f.svc.UpdateCustomerDetails(context.Background(), sess, "canon-no-cus", "ctoken_canon_1", "key-no-cus")
		if code, status := codeOf(err); code != CodePaymentBackendUnavailable || status != 503 {
			t.Fatalf("code=%s status=%d, want payment_unavailable/503", code, status)
		}
		if n := len(f.pay.updateCustomerCalls); n != 0 {
			t.Fatalf("customer update issued with no canonical ref: %d", n)
		}
	})
}
