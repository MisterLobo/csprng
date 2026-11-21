// Payment RPC suite (TKT-316g): window binding, fail-closed posture,
// mask-only projection, save-leg ordering, replay exactly-once at the
// caller layer, attach/swap re-entry. Stub ports exercise the service
// against a deterministic in-memory double; the Stripe wire surface
// is covered by the port suites in internal/payments.
package journey

import (
	"context"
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
	shellCustomerCalls   []payments.CreateShellCustomerRequest
	getOrCreateErr       error
	createSetupIntentErr error
	saveErr              error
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
	createErr          error
	swapErr            error
	unactivatedErr     error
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
	if row.SubscriptionID == nil || *row.SubscriptionID != "sub_test_4242" {
		t.Fatalf("subscription_id = %v, want sub_test_4242 (ruling 4 — anchor persisted on create)", row.SubscriptionID)
	}
	d := row.Detail()
	if !d.PaymentMethodPresent {
		t.Fatal("Detail projection lost payment_method_present")
	}
	// Exactly one create fired, against the plan cell from the record.
	if len(f.sub.creates) != 1 {
		t.Fatalf("subscription creates = %d, want 1", len(f.sub.creates))
	}
	got := f.sub.creates[0]
	if got.PlanKey != "Pro" || got.CustomerRef != "cus_test_4242" || got.PaymentMethodRef != "pm_card_001" {
		t.Fatalf("create request = %+v", got)
	}
	if got.IdempotencyKey != "save-key-1" {
		t.Fatalf("create key = %q, want caller key verbatim", got.IdempotencyKey)
	}
	if len(f.sub.swaps) != 0 {
		t.Fatalf("unexpected swap calls: %+v", f.sub.swaps)
	}
	// get-or-create + attach both carried the caller key.
	for _, c := range f.pay.getOrCreateCalls {
		if c.IdempotencyKey != "save-key-1" {
			t.Fatalf("get-or-create key = %q", c.IdempotencyKey)
		}
	}
	for _, c := range f.pay.saves {
		if c.IdempotencyKey != "save-key-1" {
			t.Fatalf("attach key = %q", c.IdempotencyKey)
		}
		if c.PaymentMethodRef != "pm_card_001" {
			t.Fatalf("attach pm = %q", c.PaymentMethodRef)
		}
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
	if swap.SubscriptionRef != "sub_existing_4242" || swap.IdempotencyKey != "save-key-2" {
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
	if n := len(f.pay.getOrCreateCalls); n != 1 {
		t.Fatalf("get-or-create calls = %d, want exactly 1 (replay short-circuits)", n)
	}
	if n := len(f.pay.saves); n != 1 {
		t.Fatalf("attach calls = %d, want exactly 1", n)
	}
	if n := len(f.sub.creates); n != 1 {
		t.Fatalf("subscription creates = %d, want exactly 1 (replay never re-fires)", n)
	}
}

func TestSavePaymentMethodUnsellablePlanRefusal422(t *testing.T) {
	f := newPaymentFixture()
	createWizard(t, f.testFixture, "save-unsellable")
	setPlan(t, f, "save-unsellable", "starter")
	f.sub.createErr = payments.ErrPlanPriceUnresolved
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
	// A refused fire writes no subscription anchor — the row knows
	// nothing of a subscription that was never created.
	if row.SubscriptionID != nil {
		t.Fatalf("subscription_id = %v, want nil after a refused fire", row.SubscriptionID)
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
	sess := boundSess(mustTenant(t, f, "pm-noleak").ID)
	res, err := f.svc.SavePaymentMethod(context.Background(), sess, "pm-noleak", "pm_card_005_srcretish", "save-key-6")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if strings.Contains(fmt.Sprintf("%+v", res), "pm_card_005_srcretish") {
		t.Fatal("pm id leaked onto the response struct")
	}
}
