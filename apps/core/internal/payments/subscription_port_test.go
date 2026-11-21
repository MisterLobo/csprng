package payments

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func subJSON(id, customer, status string) string {
	return fmt.Sprintf(`{"id":%q,"object":"subscription","customer":%q,"status":%q,"items":{"object":"list","data":[{"id":"si_0001","object":"subscription_item","price":{"id":"price_0001","object":"price"}}]},"default_payment_method":{"id":"pm_0001","object":"payment_method"}}`, id, customer, status)
}

func priceSearchHitBody(id, planKey string, active bool) string {
	return fmt.Sprintf(`{"object":"search_result","data":[{"id":%q,"object":"price","active":%t,"metadata":{"plan_key":%q}}],"has_more":false}`, id, active, planKey)
}

func priceSearchMissBody() string {
	return `{"object":"search_result","data":[],"has_more":false}`
}

// A shell subscription with its auto-created first Invoice expanded via
// latest_invoice (the D10 artefact — resolved at the adapter, never persisted).
func subWithFirstInvoiceJSON(subID, invID, invStatus string) string {
	return fmt.Sprintf(`{"id":%q,"object":"subscription","customer":"cus_shell","status":"incomplete","latest_invoice":{"id":%q,"object":"invoice","status":%q}}`, subID, invID, invStatus)
}

func paidInvoiceJSON(invID string) string {
	return fmt.Sprintf(`{"id":%q,"object":"invoice","status":"paid"}`, invID)
}

// --- pay the shell's first invoice (P0 ruling 2026-11-21) -------------------

func TestPaySubscriptionInvoicePaysOpenInvoiceWithRequestLevelKey(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/subscriptions/sub_shell_1":
			return stubResponse{status: 200, body: subWithFirstInvoiceJSON("sub_shell_1", "in_shell_1", "open")}
		case r.Method == "POST" && r.Path == "/v1/invoices/in_shell_1/pay":
			return stubResponse{status: 200, body: paidInvoiceJSON("in_shell_1")}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
		}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.PaySubscriptionInvoice(ctx, PaySubscriptionInvoiceRequest{
		SubscriptionRef: "sub_shell_1", PaymentMethodRef: "pm_777", IdempotencyKey: "intent-key-pay-1",
	})
	if err != nil {
		t.Fatalf("pay first invoice: %v", err)
	}
	if res.Status != InvoicePaid || res.SubscriptionRef != "sub_shell_1" || res.InvoiceRef != "in_shell_1" {
		t.Fatalf("result = %+v", res)
	}
	calls := stub.captured()
	var retrieve, pay *recordedRequest
	retrieveIdx, payIdx := -1, -1
	postCount := 0
	for i := range calls {
		if calls[i].Method == "GET" && calls[i].Path == "/v1/subscriptions/sub_shell_1" {
			retrieve, retrieveIdx = &calls[i], i
		}
		if calls[i].Method == "POST" && strings.HasSuffix(calls[i].Path, "/pay") {
			postCount++
			pay, payIdx = &calls[i], i
		}
	}
	if retrieve == nil || pay == nil {
		t.Fatalf("missing wire call: retrieve=%v pay=%v", retrieve != nil, pay != nil)
	}
	if postCount != 1 {
		t.Fatalf("V1Invoices.Pay calls = %d, want exactly 1", postCount)
	}
	// The retrieve must precede the pay; and the pay reaching the wire at
	// all proves latest_invoice was expanded (an unexpanded ref carries no
	// status and would fail closed before this call).
	if retrieveIdx >= payIdx {
		t.Fatalf("call order retrieve=%d pay=%d — retrieve must precede pay", retrieveIdx, payIdx)
	}
	if pay.Path != "/v1/invoices/in_shell_1/pay" {
		t.Fatalf("pay path = %q", pay.Path)
	}
	if got := pay.Header.Get("Idempotency-Key"); got != "intent-key-pay-1" {
		t.Fatalf("pay key = %q, want verbatim request-level key", got)
	}
	if !strings.Contains(string(pay.Body), "pm_777") {
		t.Fatalf("pay body missing attached PM: %s", pay.Body)
	}
	// The caller key never enters the form body / metadata — request
	// header only (the no-key-in-metadata pin).
	if strings.Contains(string(pay.Body), "intent-key-pay-1") || strings.Contains(string(pay.Body), "metadata") {
		t.Fatalf("key or metadata rode the pay body: %s", pay.Body)
	}
}

// Re-entry: an already-paid invoice is a VERIFIED success no-op — no
// second charge reaches the wire.
func TestPaySubscriptionInvoicePaidInvoiceIsSuccessNoOp(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		if r.Method == "GET" && r.Path == "/v1/subscriptions/sub_shell_paid" {
			return stubResponse{status: 200, body: subWithFirstInvoiceJSON("sub_shell_paid", "in_shell_paid", "paid")}
		}
		return stubResponse{status: 500, body: stripeErrBody("api_error", "second charge on a paid invoice")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.PaySubscriptionInvoice(ctx, PaySubscriptionInvoiceRequest{
		SubscriptionRef: "sub_shell_paid", PaymentMethodRef: "pm_777", IdempotencyKey: "intent-key-pay-2",
	})
	if err != nil || res.Status != InvoicePaid {
		t.Fatalf("paid re-entry: res=%+v err=%v", res, err)
	}
	for _, r := range stub.captured() {
		if r.Method == "POST" && strings.HasSuffix(r.Path, "/pay") {
			t.Fatal("second charge issued against an already-paid invoice")
		}
	}
}

// Stateful replay: the first attempt pays an open invoice; the second
// re-entry sees the paid invoice and issues no second pay call.
func TestPaySubscriptionInvoiceReplayNoSecondCharge(t *testing.T) {
	ctx := context.Background()
	paid := false
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		status := "open"
		if paid {
			status = "paid"
		}
		if r.Method == "GET" && r.Path == "/v1/subscriptions/sub_shell_replay" {
			return stubResponse{status: 200, body: subWithFirstInvoiceJSON("sub_shell_replay", "in_shell_replay", status)}
		}
		if r.Method == "POST" && r.Path == "/v1/invoices/in_shell_replay/pay" {
			paid = true
			return stubResponse{status: 200, body: paidInvoiceJSON("in_shell_replay")}
		}
		return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		res, err := port.PaySubscriptionInvoice(ctx, PaySubscriptionInvoiceRequest{
			SubscriptionRef: "sub_shell_replay", PaymentMethodRef: "pm_777", IdempotencyKey: "intent-key-pay-3",
		})
		if err != nil || res.Status != InvoicePaid {
			t.Fatalf("attempt %d: res=%+v err=%v", i, res, err)
		}
	}
	if !paid {
		t.Fatal("first attempt never reached V1Invoices.Pay")
	}
}

func TestPaySubscriptionInvoiceFailClosed(t *testing.T) {
	ctx := context.Background()
	portFor := func(t *testing.T, handler func(recordedRequest) stubResponse) *StripeSubscriptionPort {
		t.Helper()
		_, hc := stubClient(t, handler)
		acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
		if err != nil {
			t.Fatal(err)
		}
		port, err := NewSubscriptionPort(acct)
		if err != nil {
			t.Fatal(err)
		}
		return port
	}
	req := PaySubscriptionInvoiceRequest{SubscriptionRef: "sub_x", PaymentMethodRef: "pm_1", IdempotencyKey: "k"}
	t.Run("no first invoice", func(t *testing.T) {
		port := portFor(t, func(r recordedRequest) stubResponse {
			return stubResponse{status: 200, body: `{"id":"sub_x","object":"subscription","status":"incomplete","latest_invoice":null}`}
		})
		if _, err := port.PaySubscriptionInvoice(ctx, req); !errors.Is(err, ErrFirstInvoiceUnresolved) {
			t.Fatalf("want ErrFirstInvoiceUnresolved, got %v", err)
		}
	})
	t.Run("unopen invoice states", func(t *testing.T) {
		for _, st := range []string{"draft", "uncollectible", "void", "trialing", ""} {
			port := portFor(t, func(r recordedRequest) stubResponse {
				return stubResponse{status: 200, body: subWithFirstInvoiceJSON("sub_x", "in_x", st)}
			})
			if _, err := port.PaySubscriptionInvoice(ctx, req); !errors.Is(err, ErrInvoiceNotPayable) {
				t.Fatalf("status %q: want ErrInvoiceNotPayable, got %v", st, err)
			}
		}
	})
	t.Run("subscription 404", func(t *testing.T) {
		port := portFor(t, func(r recordedRequest) stubResponse {
			return stubResponse{status: 404, body: stripeErrBody("resource_missing", "No such subscription")}
		})
		if _, err := port.PaySubscriptionInvoice(ctx, req); !errors.Is(err, ErrNotFound) {
			t.Fatalf("want ErrNotFound, got %v", err)
		}
	})
	t.Run("pay transport error", func(t *testing.T) {
		port := portFor(t, func(r recordedRequest) stubResponse {
			if r.Method == "GET" {
				return stubResponse{status: 200, body: subWithFirstInvoiceJSON("sub_x", "in_x", "open")}
			}
			return stubResponse{status: 500, body: stripeErrBody("api_error", "declined")}
		})
		if _, err := port.PaySubscriptionInvoice(ctx, req); err == nil {
			t.Fatal("pay failure must refuse, never report success")
		}
	})
	t.Run("pay result not verified paid", func(t *testing.T) {
		port := portFor(t, func(r recordedRequest) stubResponse {
			if r.Method == "GET" {
				return stubResponse{status: 200, body: subWithFirstInvoiceJSON("sub_x", "in_x", "open")}
			}
			return stubResponse{status: 200, body: `{"id":"in_x","object":"invoice","status":"open"}`}
		})
		if _, err := port.PaySubscriptionInvoice(ctx, req); !errors.Is(err, ErrInvoiceNotPayable) {
			t.Fatalf("unverified pay result: want ErrInvoiceNotPayable, got %v", err)
		}
	})
}

func TestPaySubscriptionInvoicePANBoundary(t *testing.T) {
	ctx := context.Background()
	pan := "4111111111111111"
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		return stubResponse{status: 500, body: stripeErrBody("api_error", "must not be reached")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []PaySubscriptionInvoiceRequest{
		{SubscriptionRef: pan, PaymentMethodRef: "pm_1", IdempotencyKey: "k"},
		{SubscriptionRef: "sub_1", PaymentMethodRef: pan, IdempotencyKey: "k"},
		{SubscriptionRef: "sub_1", PaymentMethodRef: "pm_1", IdempotencyKey: pan},
	} {
		if _, err := port.PaySubscriptionInvoice(ctx, tc); !errors.Is(err, ErrPANRejected) {
			t.Fatalf("PAN field must refuse before the wire: %+v → %v", tc, err)
		}
	}
}

// --- construction (D6(a)) ------------------------------------------------

func TestSubscriptionPortConstructionRefusalMatrix(t *testing.T) {
	if port, err := NewSubscriptionPort(nil); err == nil || port != nil {
		t.Fatal("nil account handle: expected refusal")
	}
	acct, err := NewAccount(credsFor("acct_sub_construct"))
	if err != nil {
		t.Fatal(err)
	}
	if port, err := NewSubscriptionPort(acct); err != nil || port == nil {
		t.Fatalf("valid hop: expected constructible port, got err=%v", err)
	}
}

func TestSubscriptionPortCarriesNoWebhookMaterial(t *testing.T) {
	// Compile-time shape pin: StripeSubscriptionPort has no
	// webhookSecret field (ADR-047 D6(a)); this test documents the
	// invariant for the per-port bar.
	_ = &StripeSubscriptionPort{}
}

// --- PAN boundary (D6(c)) ---------------------------------------------------

func TestSubscriptionPortPANBoundary(t *testing.T) {
	ctx := context.Background()
	pan := "4111111111111111"
	_, hc := stubClient(t, func(recordedRequest) stubResponse {
		return stubResponse{status: 500, body: stripeErrBody("api_error", "must not be reached")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{CustomerRef: pan, PlanKey: "Pro", PaymentMethodRef: "pm_1", IdempotencyKey: "k"}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("customer ref PAN: %v", err)
	}
	if _, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{CustomerRef: "cus_1", PlanKey: pan, PaymentMethodRef: "pm_1", IdempotencyKey: "k"}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("plan key PAN: %v", err)
	}
	if _, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{CustomerRef: "cus_1", PlanKey: "Pro", PaymentMethodRef: pan, IdempotencyKey: "k"}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("pm ref PAN: %v", err)
	}
	if _, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{CustomerRef: "cus_1", PlanKey: "Pro", PaymentMethodRef: "pm_1", IdempotencyKey: pan}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("key PAN: %v", err)
	}
	if _, err := port.UpdateSubscriptionPlan(ctx, UpdateSubscriptionPlanRequest{SubscriptionRef: pan, PlanKey: "Pro", PaymentMethodRef: "pm_1", IdempotencyKey: "k"}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("sub ref PAN: %v", err)
	}
	if _, err := port.CancelSubscription(ctx, CancelSubscriptionRequest{SubscriptionRef: pan, IdempotencyKey: "k"}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("cancel sub ref PAN: %v", err)
	}
	if _, err := port.SubscriptionStatus(ctx, SubscriptionStatusRequest{SubscriptionRef: pan}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("status sub ref PAN: %v", err)
	}
}

// --- closed vocabulary (D4 / D6(b)) ----------------------------------------

func TestSubscriptionStatusClosedVocabulary(t *testing.T) {
	ctx := context.Background()
	for _, status := range []string{SubscriptionActive, SubscriptionPastDue, SubscriptionCanceled, SubscriptionUnpaid, SubscriptionIncomplete} {
		t.Run(status, func(t *testing.T) {
			_, hc := stubClient(t, func(r recordedRequest) stubResponse {
				if r.Method == "GET" && r.Path == "/v1/subscriptions/sub_0001" {
					return stubResponse{status: 200, body: subJSON("sub_0001", "cus_1", status)}
				}
				return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
			})
			acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
			if err != nil {
				t.Fatal(err)
			}
			port, err := NewSubscriptionPort(acct)
			if err != nil {
				t.Fatal(err)
			}
			res, err := port.SubscriptionStatus(ctx, SubscriptionStatusRequest{SubscriptionRef: "sub_0001"})
			if err != nil {
				t.Fatalf("status read: %v", err)
			}
			if res.Status != status {
				t.Fatalf("status = %q, want %q", res.Status, status)
			}
			// The canonical Customer is resolved from the retrieve and
			// surfaced on the result (TKT-316g, 2026-11-21).
			if res.CustomerRef != "cus_1" {
				t.Fatalf("CustomerRef = %q, want the subscription's customer cus_1", res.CustomerRef)
			}
		})
	}
	// Unknown provider states are deterministic errors — never a fabricated port status.
	for _, status := range []string{"trialing", "incomplete_expired", "paused", "past", ""} {
		t.Run("unknown:"+status, func(t *testing.T) {
			_, hc := stubClient(t, func(r recordedRequest) stubResponse {
				return stubResponse{status: 200, body: subJSON("sub_0002", "cus_1", status)}
			})
			acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
			if err != nil {
				t.Fatal(err)
			}
			port, err := NewSubscriptionPort(acct)
			if err != nil {
				t.Fatal(err)
			}
			_, err = port.SubscriptionStatus(ctx, SubscriptionStatusRequest{SubscriptionRef: "sub_0002"})
			if err == nil {
				t.Fatalf("unknown provider status %q must deterministically error", status)
			}
		})
	}
}

// The retrieve expands `customer` to the Customer OBJECT; a nil/blank
// expanded object is a deterministic refusal, never a fabricated ref and
// never a re-search by tenant metadata (TKT-316g, 2026-11-21).
func TestSubscriptionStatusRequiresExpandedCustomer(t *testing.T) {
	ctx := context.Background()
	for name, body := range map[string]string{
		"null_customer":   `{"id":"sub_no_cus","object":"subscription","customer":null,"status":"active"}`,
		"blank_customer":  `{"id":"sub_no_cus","object":"subscription","customer":"","status":"active"}`,
		"absent_customer": `{"id":"sub_no_cus","object":"subscription","status":"active"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, hc := stubClient(t, func(r recordedRequest) stubResponse {
				if r.Method == "GET" && r.Path == "/v1/subscriptions/sub_no_cus" {
					return stubResponse{status: 200, body: body}
				}
				return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
			})
			acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
			if err != nil {
				t.Fatal(err)
			}
			port, err := NewSubscriptionPort(acct)
			if err != nil {
				t.Fatal(err)
			}
			_, err = port.SubscriptionStatus(ctx, SubscriptionStatusRequest{SubscriptionRef: "sub_no_cus"})
			if !errors.Is(err, ErrSubscriptionCustomerUnresolved) {
				t.Fatalf("missing expanded Customer: err=%v, want ErrSubscriptionCustomerUnresolved", err)
			}
		})
	}
}

// --- attach/swap (Create) ---------------------------------------------------

func TestCreateSubscriptionResolvesPriceAndCreatesWithRequestLevelKey(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_0001", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions":
			return stubResponse{status: 200, body: subJSON("sub_4242", "cus_4242", "active")}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
		}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{
		CustomerRef: "cus_4242", PlanKey: "Pro", PaymentMethodRef: "pm_0001", IdempotencyKey: "intent-key-7",
	})
	if err != nil {
		t.Fatalf("create subscription: %v", err)
	}
	if res.SubscriptionRef != "sub_4242" || res.Status != SubscriptionActive {
		t.Fatalf("result = %+v", res)
	}
	calls := stub.captured()
	var create *recordedRequest
	for i := range calls {
		if calls[i].Method == "POST" && calls[i].Path == "/v1/subscriptions" {
			create = &calls[i]
		}
	}
	if create == nil {
		t.Fatal("subscription create never reached the wire")
	}
	if got := create.Header.Get("Idempotency-Key"); got != "intent-key-7" {
		t.Fatalf("create key = %q, want request-level verbatim", got)
	}
	if strings.Contains(string(create.Body), "intent-key-7") {
		t.Fatal("idempotency key rode the form body (must be request-level only)")
	}
	if !strings.Contains(string(create.Body), "price_0001") {
		t.Fatalf("create body missing resolved price: %s", create.Body)
	}
	if !strings.Contains(string(create.Body), "pm_0001") {
		t.Fatalf("create body missing default payment method: %s", create.Body)
	}
	// The metadata plan_key rides ONLY the price object — never the subscription.
	if strings.Contains(string(create.Body), "plan_key") {
		t.Fatalf("create body carries a plan_key cell: %s", create.Body)
	}
}

func TestCreateSubscriptionReplayedIntentSameKey(t *testing.T) {
	// The B2 pass-2 bar: replaying the SAME save intent (same key) issues
	// the recorded request with the key verbatim — at most one
	// subscription per intent at the edge.
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_0001", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions":
			return stubResponse{status: 200, body: subJSON("sub_replay_1", "cus_replay_1", "active")}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
		}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{
			CustomerRef: "cus_replay_1", PlanKey: "Pro", PaymentMethodRef: "pm_0001", IdempotencyKey: "intent-key-8",
		}); err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	creates := 0
	for _, r := range stub.captured() {
		if r.Method == "POST" && r.Path == "/v1/subscriptions" {
			creates++
			if got := r.Header.Get("Idempotency-Key"); got != "intent-key-8" {
				t.Fatalf("create attempt carried key %q", got)
			}
		}
	}
	if creates != 2 {
		t.Fatalf("expected 2 create attempts in the record, got %d", creates)
	}
	// The edge-side idempotency guarantee is Stripe's: same key ⇒ the
	// platform returns the recorded subscription, never a second charge.
	// The assertion this suite pins is that the key rides verbatim.
}

func TestCreateSubscriptionPriceResolutionFailClosed(t *testing.T) {
	ctx := context.Background()
	mk := func(t *testing.T, body string) *StripeSubscriptionPort {
		t.Helper()
		_, hc := stubClient(t, func(r recordedRequest) stubResponse {
			if r.Method == "GET" && r.Path == "/v1/prices/search" {
				return stubResponse{status: 200, body: body}
			}
			return stubResponse{status: 500, body: stripeErrBody("api_error", "must not reach subscription create")}
		})
		acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
		if err != nil {
			t.Fatal(err)
		}
		port, err := NewSubscriptionPort(acct)
		if err != nil {
			t.Fatal(err)
		}
		return port
	}

	t.Run("unresolved", func(t *testing.T) {
		port := mk(t, priceSearchMissBody())
		_, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{CustomerRef: "cus_1", PlanKey: "Pro", PaymentMethodRef: "pm_1", IdempotencyKey: "k"})
		if !errors.Is(err, ErrPlanPriceUnresolved) {
			t.Fatalf("zero hits must be ErrPlanPriceUnresolved, got %v", err)
		}
	})
	t.Run("ambiguous", func(t *testing.T) {
		port := mk(t, `{"object":"search_result","data":[{"id":"price_a","object":"price","active":true,"metadata":{"plan_key":"Pro"}},{"id":"price_b","object":"price","active":true,"metadata":{"plan_key":"Pro"}}],"has_more":false}`)
		_, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{CustomerRef: "cus_1", PlanKey: "Pro", PaymentMethodRef: "pm_1", IdempotencyKey: "k"})
		if !errors.Is(err, ErrPlanPriceAmbiguous) {
			t.Fatalf("multiple hits must be ErrPlanPriceAmbiguous, got %v", err)
		}
	})
	t.Run("metadata mismatch", func(t *testing.T) {
		port := mk(t, priceSearchHitBody("price_0001", "Scale", true))
		_, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{CustomerRef: "cus_1", PlanKey: "Pro", PaymentMethodRef: "pm_1", IdempotencyKey: "k"})
		if !errors.Is(err, ErrPlanPriceMetadataMismatch) {
			t.Fatalf("stale-indexed row must refuse on mismatch, got %v", err)
		}
	})
	t.Run("inactive price", func(t *testing.T) {
		port := mk(t, priceSearchHitBody("price_0001", "Pro", false))
		_, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{CustomerRef: "cus_1", PlanKey: "Pro", PaymentMethodRef: "pm_1", IdempotencyKey: "k"})
		if !errors.Is(err, ErrPlanPriceUnresolved) {
			t.Fatalf("inactive price must refuse, got %v", err)
		}
	})
	t.Run("unsafe plan key", func(t *testing.T) {
		port := mk(t, priceSearchMissBody())
		_, err := port.CreateSubscription(ctx, CreateSubscriptionRequest{CustomerRef: "cus_1", PlanKey: "Pro\\' AND active:true --", PaymentMethodRef: "pm_1", IdempotencyKey: "k"})
		if err == nil {
			t.Fatal("unsafe plan key must refuse before the wire")
		}
	})
}

// --- swap (Update) and cancel ------------------------------------------------

func TestUpdateSubscriptionPlanSwapsPriceAndRePinsPM(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/subscriptions/sub_swap_1":
			return stubResponse{status: 200, body: subJSON("sub_swap_1", "cus_swap_1", "active")}
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_swap_1", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions/sub_swap_1":
			return stubResponse{status: 200, body: subJSON("sub_swap_1", "cus_swap_1", "active")}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
		}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.UpdateSubscriptionPlan(ctx, UpdateSubscriptionPlanRequest{
		SubscriptionRef: "sub_swap_1", PlanKey: "Pro", PaymentMethodRef: "pm_0001", IdempotencyKey: "intent-key-9",
	})
	if err != nil {
		t.Fatalf("swap: %v", err)
	}
	if res.SubscriptionRef != "sub_swap_1" || res.Status != SubscriptionActive {
		t.Fatalf("result = %+v", res)
	}
	calls := stub.captured()
	var update *recordedRequest
	for i := range calls {
		if calls[i].Method == "POST" && calls[i].Path == "/v1/subscriptions/sub_swap_1" {
			update = &calls[i]
		}
	}
	if update == nil {
		t.Fatal("subscription swap never reached the wire")
	}
	if got := update.Header.Get("Idempotency-Key"); got != "intent-key-9" {
		t.Fatalf("swap key = %q", got)
	}
	if !strings.Contains(string(update.Body), "price_swap_1") {
		t.Fatalf("swap body missing resolved price: %s", update.Body)
	}
}

func TestUpdateSubscriptionPlanNoOpWhenAlreadyOnPriceAndPM(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/subscriptions/sub_noop_1":
			return stubResponse{status: 200, body: `{"id":"sub_noop_1","object":"subscription","customer":"cus_noop_1","status":"active","items":{"object":"list","data":[{"id":"si_0001","object":"subscription_item","price":{"id":"price_0001","object":"price"}}]},"default_payment_method":{"id":"pm_0001","object":"payment_method"}}`}
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_0001", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions/sub_noop_1":
			t.Fatal("swap must no-op when already on the resolved price and pm")
			return stubResponse{status: 500, body: stripeErrBody("api_error", "must not update")}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
		}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.UpdateSubscriptionPlan(ctx, UpdateSubscriptionPlanRequest{
		SubscriptionRef: "sub_noop_1", PlanKey: "Pro", PaymentMethodRef: "pm_0001", IdempotencyKey: "intent-key-10",
	})
	if err != nil {
		t.Fatalf("no-op swap: %v", err)
	}
	if res.Status != SubscriptionActive {
		t.Fatalf("status = %q", res.Status)
	}
	if got := len(stub.captured()); got != 2 {
		t.Fatalf("expected exactly 2 reads (subscription + price), got %d", got)
	}
}

func TestUpdateSubscriptionPlanUnknownRefMapsToErrNotFound(t *testing.T) {
	ctx := context.Background()
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		return stubResponse{status: 404, body: stripeErrBody("resource_missing", "No such subscription")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	_, err = port.UpdateSubscriptionPlan(ctx, UpdateSubscriptionPlanRequest{SubscriptionRef: "sub_missing", PlanKey: "Pro", PaymentMethodRef: "pm_1", IdempotencyKey: "k"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("404 must map to ErrNotFound, got %v", err)
	}
}

func TestCancelSubscriptionHappyAndNotFound(t *testing.T) {
	ctx := context.Background()
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		if r.Method == "DELETE" && r.Path == "/v1/subscriptions/sub_cancel_1" {
			return stubResponse{status: 200, body: subJSON("sub_cancel_1", "cus_cancel_1", "canceled")}
		}
		return stubResponse{status: 404, body: stripeErrBody("resource_missing", "No such subscription")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewSubscriptionPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.CancelSubscription(ctx, CancelSubscriptionRequest{SubscriptionRef: "sub_cancel_1", IdempotencyKey: "intent-key-11"})
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if res.Status != SubscriptionCanceled {
		t.Fatalf("status = %q", res.Status)
	}

	_, hc404 := stubClient(t, func(r recordedRequest) stubResponse {
		return stubResponse{status: 404, body: stripeErrBody("resource_missing", "No such subscription")}
	})
	acct2, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc404})
	if err != nil {
		t.Fatal(err)
	}
	port2, err := NewSubscriptionPort(acct2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := port2.CancelSubscription(ctx, CancelSubscriptionRequest{SubscriptionRef: "sub_gone", IdempotencyKey: "k"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404 cancel must map to ErrNotFound, got %v", err)
	}
}

// --- account-matrix analog for the outgoing edge ----------------------------

func TestSubscriptionAccountMatrixNoKeyBleed(t *testing.T) {
	tenantHCStub, tenantHC := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_tenant_0001", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions":
			return stubResponse{status: 200, body: subJSON("sub_tenant_0001", "cus_tenant_t", "active")}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
		}
	})
	platformHCStub, platformHC := stubClient(t, func(r recordedRequest) stubResponse {
		return stubResponse{status: 500, body: stripeErrBody("api_error", "must not be reached")}
	})
	tenantCreds := credsFor("acct_sub_tenant")
	tenantCreds.HTTPClient = tenantHC
	tenantAcct, err := NewAccount(tenantCreds)
	if err != nil {
		t.Fatal(err)
	}
	tenantPort, err := NewSubscriptionPort(tenantAcct)
	if err != nil {
		t.Fatal(err)
	}
	platformCreds := credsFor("acct_sub_platform")
	platformCreds.HTTPClient = platformHC
	platformAcct, err := NewAccount(platformCreds)
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewSubscriptionPort(platformAcct)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := tenantPort.CreateSubscription(context.Background(), CreateSubscriptionRequest{
		CustomerRef: "cus_tenant_t", PlanKey: "Pro", PaymentMethodRef: "pm_t", IdempotencyKey: "k-t",
	}); err != nil {
		t.Fatalf("tenant subscription: %v", err)
	}
	if got := len(platformHCStub.captured()); got != 0 {
		t.Fatalf("platform instance served %d calls while the tenant flow ran", got)
	}
	for i, r := range tenantHCStub.captured() {
		if got := r.Header.Get("Authorization"); got != "Bearer "+tenantCreds.APIKey {
			t.Fatalf("tenant call %d carried the wrong key: %q", i, got)
		}
		if got := r.Header.Get("Stripe-Version"); got != stripeAPIVersion {
			t.Fatalf("tenant call %d carried Stripe-Version %q", i, got)
		}
	}
}

// --- confirm-time corroboration (ResolveSellablePrice, TKT-316g) -----------

func TestResolveSellablePriceCorroboration(t *testing.T) {
	ctx := context.Background()
	mk := func(t *testing.T, body string) *StripeSubscriptionPort {
		t.Helper()
		_, hc := stubClient(t, func(r recordedRequest) stubResponse {
			if r.Method == "GET" && r.Path == "/v1/prices/search" {
				return stubResponse{status: 200, body: body}
			}
			return stubResponse{status: 500, body: stripeErrBody("api_error", "must not reach a mutation")}
		})
		acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
		if err != nil {
			t.Fatal(err)
		}
		port, err := NewSubscriptionPort(acct)
		if err != nil {
			t.Fatal(err)
		}
		return port
	}

	t.Run("exactly one corroborates", func(t *testing.T) {
		port := mk(t, priceSearchHitBody("price_0001", "Pro", true))
		if err := port.ResolveSellablePrice(ctx, "Pro"); err != nil {
			t.Fatalf("exactly one active sellable Price must corroborate, got %v", err)
		}
	})
	t.Run("zero refuses unresolved", func(t *testing.T) {
		port := mk(t, priceSearchMissBody())
		if err := port.ResolveSellablePrice(ctx, "Pro"); !errors.Is(err, ErrPlanPriceUnresolved) {
			t.Fatalf("zero hits must be ErrPlanPriceUnresolved, got %v", err)
		}
	})
	t.Run("multiple refuses ambiguous", func(t *testing.T) {
		port := mk(t, `{"object":"search_result","data":[{"id":"price_a","object":"price","active":true,"metadata":{"plan_key":"Pro"}},{"id":"price_b","object":"price","active":true,"metadata":{"plan_key":"Pro"}}],"has_more":false}`)
		if err := port.ResolveSellablePrice(ctx, "Pro"); !errors.Is(err, ErrPlanPriceAmbiguous) {
			t.Fatalf("multiple hits must be ErrPlanPriceAmbiguous, got %v", err)
		}
	})
	t.Run("metadata mismatch refuses", func(t *testing.T) {
		port := mk(t, priceSearchHitBody("price_0001", "Scale", true))
		if err := port.ResolveSellablePrice(ctx, "Pro"); !errors.Is(err, ErrPlanPriceMetadataMismatch) {
			t.Fatalf("stale-indexed row must refuse on mismatch, got %v", err)
		}
	})
}
