// Adapter-level tests for the ADR-027b structural shell verbs. The
// repo's stub-transport harness (stubClient) is used — no network, no
// live Stripe key. These assert the wire shape of the new verbs behind
// their adapters: an email-less Customer, and an unactivated Subscription
// created with `default_incomplete` (NO payment attempt, NO PM, first
// Invoice auto-created by Stripe with auto_advance=false).
package payments

import (
	"context"
	"strings"
	"testing"
)

func TestCreateShellCustomerIsEmailLessTenantAnchored(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/customers/search":
			return stubResponse{status: 200, body: `{"object":"search_result","data":[],"has_more":false}`}
		case r.Method == "POST" && r.Path == "/v1/customers":
			return stubResponse{status: 200, body: `{"id":"cus_shell_1","object":"customer","metadata":{"tenant_id":"tid-shell-1"}}`}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
		}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewCredentialingPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.CreateShellCustomer(ctx, CreateShellCustomerRequest{TenantID: "tid-shell-1", IdempotencyKey: "shell-customer:tid-shell-1"})
	if err != nil {
		t.Fatalf("create shell customer: %v", err)
	}
	if res.CustomerRef != "cus_shell_1" {
		t.Fatalf("customer ref = %q", res.CustomerRef)
	}
	var create *recordedRequest
	calls := stub.captured()
	for i := range calls {
		if calls[i].Method == "POST" && calls[i].Path == "/v1/customers" {
			create = &calls[i]
		}
	}
	if create == nil {
		t.Fatal("shell Customer create never reached the wire")
	}
	body := string(create.Body)
	if !strings.Contains(body, "tenant_id") {
		t.Fatalf("shell customer body missing tenant anchor: %s", body)
	}
	if strings.Contains(body, "email") || strings.Contains(body, "payment_method") || strings.Contains(body, "shipping") {
		t.Fatalf("shell customer carried PII/PM/shipping: %s", body)
	}
	if got := create.Header.Get("Idempotency-Key"); got != "shell-customer:tid-shell-1" {
		t.Fatalf("create key = %q, want caller-minted verbatim", got)
	}
}

// shellSubJSON is a minimal subscription-create response with NO
// default_payment_method and Stripe's auto-created first Invoice ref.
func shellSubJSON(id, customer, status, invoice string) string {
	return `{"id":"` + id + `","object":"subscription","customer":"` + customer +
		`","status":"` + status + `","latest_invoice":"` + invoice +
		`","items":{"object":"list","data":[]}}`
}

func TestCreateUnactivatedSubscriptionHasNoPMAndStaysIncomplete(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_shell_1", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions":
			return stubResponse{status: 200, body: shellSubJSON("sub_shell_1", "cus_shell_1", string(SubscriptionIncomplete), "in_shell_1")}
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
	res, err := port.CreateUnactivatedSubscription(ctx, CreateUnactivatedSubscriptionRequest{
		CustomerRef: "cus_shell_1", PlanKey: "Pro", IdempotencyKey: "shell-subscription:tid-shell-1",
	})
	if err != nil {
		t.Fatalf("create unactivated subscription: %v", err)
	}
	if res.SubscriptionRef != "sub_shell_1" || res.Status != SubscriptionIncomplete {
		t.Fatalf("result = %+v, want sub_shell_1/incomplete", res)
	}
	if res.FirstInvoiceRef != "in_shell_1" {
		t.Fatalf("first invoice ref = %q, want Stripe's auto-created in_shell_1", res.FirstInvoiceRef)
	}
	var create *recordedRequest
	calls := stub.captured()
	for i := range calls {
		if calls[i].Method == "POST" && calls[i].Path == "/v1/subscriptions" {
			create = &calls[i]
		}
	}
	if create == nil {
		t.Fatal("shell Subscription create never reached the wire")
	}
	body := string(create.Body)
	// User ruling 2026-11-20 (verbatim Stripe docs): default_incomplete
	// creates status=incomplete WITHOUT attempting payment; the resulting
	// first Invoice has auto_advance=false. allow_incomplete attempts
	// payment and is forbidden at this stage.
	if !strings.Contains(body, "payment_behavior=default_incomplete") {
		t.Fatalf("shell subscription must use default_incomplete (no payment attempt): %s", body)
	}
	if strings.Contains(body, "payment_behavior=allow_incomplete") {
		t.Fatalf("allow_incomplete attempts payment — forbidden at the shell stage: %s", body)
	}
	// payment_behavior applies only to charge_automatically; send_invoice
	// would auto-activate and break the D10 `incomplete` pin.
	if !strings.Contains(body, "collection_method=charge_automatically") {
		t.Fatalf("shell subscription must stay charge_automatically: %s", body)
	}
	if strings.Contains(body, "default_payment_method") {
		t.Fatalf("shell subscription must carry no PM: %s", body)
	}
	// No second invoice create: Stripe creates the first Invoice itself.
	for i := range calls {
		if calls[i].Path == "/v1/invoices" {
			t.Fatal("a separate invoice create must not be issued at the shell mint")
		}
	}
	if got := create.Header.Get("Idempotency-Key"); got != "shell-subscription:tid-shell-1" {
		t.Fatalf("create key = %q, want caller-minted verbatim", got)
	}
}

// Regression for the runtime 400: the stub mimics Stripe refusing to
// create an incomplete shell when a payment is attempted on the PM-less
// Customer (the old allow_incomplete shape). default_incomplete must
// avoid that attempt entirely, and the adapter must surface Stripe's
// auto-created first Invoice ref without a second invoice create.
func TestCreateUnactivatedSubscriptionNeverAttemptsPayment(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_shell_2", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions":
			if strings.Contains(string(r.Body), "payment_behavior=allow_incomplete") {
				return stubResponse{status: 400, body: stripeErrBody("resource_missing",
					"This customer has no attached payment source or default payment method. Please consider adding a default payment method.")}
			}
			return stubResponse{status: 200, body: shellSubJSON("sub_shell_2", "cus_shell_2", string(SubscriptionIncomplete), "in_shell_2")}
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
	res, err := port.CreateUnactivatedSubscription(ctx, CreateUnactivatedSubscriptionRequest{
		CustomerRef: "cus_shell_2", PlanKey: "Pro", IdempotencyKey: "shell-subscription:tid-shell-2",
	})
	if err != nil {
		t.Fatalf("no-PM shell must not 400: %v", err)
	}
	if res.Status != SubscriptionIncomplete || res.FirstInvoiceRef != "in_shell_2" {
		t.Fatalf("result = %+v, want incomplete + auto-created in_shell_2", res)
	}
	if len(stub.captured()) != 2 { // price search + subscription create only
		t.Fatalf("wire calls = %d, want exactly 2 (no invoice create / collection leg)", len(stub.captured()))
	}
}

func TestCreateUnactivatedSubscriptionRefusesActivatedState(t *testing.T) {
	ctx := context.Background()
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_shell_3", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions":
			return stubResponse{status: 200, body: shellSubJSON("sub_charged_3", "cus_shell_3", string(SubscriptionActive), "in_charged_3")}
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
	if _, err := port.CreateUnactivatedSubscription(ctx, CreateUnactivatedSubscriptionRequest{
		CustomerRef: "cus_shell_3", PlanKey: "Pro", IdempotencyKey: "shell-subscription:tid-shell-3",
	}); err == nil {
		t.Fatal("an activated (non-incomplete) subscription must be refused, never passed off as a shell")
	}
}

// A shell with no auto-created first Invoice is not the ruled three-object
// shape — refuse closed instead of claiming an unpaid invoice exists.
func TestCreateUnactivatedSubscriptionRefusesMissingFirstInvoice(t *testing.T) {
	ctx := context.Background()
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_shell_4", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions":
			return stubResponse{status: 200, body: shellSubJSON("sub_shell_4", "cus_shell_4", string(SubscriptionIncomplete), "")}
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
	if _, err := port.CreateUnactivatedSubscription(ctx, CreateUnactivatedSubscriptionRequest{
		CustomerRef: "cus_shell_4", PlanKey: "Pro", IdempotencyKey: "shell-subscription:tid-shell-4",
	}); err == nil {
		t.Fatal("a shell subscription with no first Invoice must refuse closed")
	}
}
