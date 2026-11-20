// Adapter-level tests for the ADR-027b structural shell verbs. The
// repo's stub-transport harness (stubClient) is used — no network, no
// live Stripe key. These assert the wire shape of the new verbs behind
// their adapters: email-less Customer, unactivated Subscription (no
// PM, allow_incomplete), and unpaid first Invoice (no PM, not
// finalized), all with caller-minted request-level keys.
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

func TestCreateUnactivatedSubscriptionHasNoPMAndStaysIncomplete(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_shell_1", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions":
			return stubResponse{status: 200, body: subJSON("sub_shell_1", "cus_shell_1", string(SubscriptionIncomplete))}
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
	if !strings.Contains(body, "allow_incomplete") {
		t.Fatalf("shell subscription missing allow_incomplete: %s", body)
	}
	// D10: the subscription itself MUST stay charge_automatically —
	// send_invoice would auto-activate it and break the `incomplete` pin.
	if !strings.Contains(body, "collection_method=charge_automatically") {
		t.Fatalf("shell subscription must stay charge_automatically for incomplete status: %s", body)
	}
	if strings.Contains(body, "default_payment_method") {
		t.Fatalf("shell subscription must carry no PM: %s", body)
	}
	if got := create.Header.Get("Idempotency-Key"); got != "shell-subscription:tid-shell-1" {
		t.Fatalf("create key = %q, want caller-minted verbatim", got)
	}
}

func TestCreateUnactivatedSubscriptionRefusesActivatedState(t *testing.T) {
	ctx := context.Background()
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/prices/search":
			return stubResponse{status: 200, body: priceSearchHitBody("price_shell_2", "Pro", true)}
		case r.Method == "POST" && r.Path == "/v1/subscriptions":
			return stubResponse{status: 200, body: subJSON("sub_charged_2", "cus_shell_2", string(SubscriptionActive))}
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
		CustomerRef: "cus_shell_2", PlanKey: "Pro", IdempotencyKey: "shell-subscription:tid-shell-2",
	}); err == nil {
		t.Fatal("an activated (non-incomplete) subscription must be refused, never passed off as a shell")
	}
}

func TestInvoicePortConstructionRefusesNilAccount(t *testing.T) {
	if port, err := NewInvoicePort(nil); err == nil || port != nil {
		t.Fatal("nil account handle must refuse invoice port construction")
	}
	if port, err := NewInvoicePort(mustAccount(t, credsFor("acct_invoice_construct"))); err != nil || port == nil {
		t.Fatalf("valid hop must build an invoice port, err=%v", err)
	}
}

func TestCreateUnpaidInvoiceIsDraftUnpaidNoPM(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		if r.Method == "POST" && r.Path == "/v1/invoices" {
			return stubResponse{status: 200, body: `{"id":"in_shell_1","object":"invoice","status":"draft"}`}
		}
		return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewInvoicePort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.CreateUnpaidInvoice(ctx, CreateUnpaidInvoiceRequest{
		CustomerRef: "cus_shell_1", SubscriptionRef: "sub_shell_1", IdempotencyKey: "shell-invoice:tid-shell-1",
	})
	if err != nil {
		t.Fatalf("create unpaid invoice: %v", err)
	}
	if res.InvoiceRef != "in_shell_1" || res.Status != InvoiceUnpaid {
		t.Fatalf("result = %+v, want in_shell_1/unpaid", res)
	}
	var create *recordedRequest
	calls := stub.captured()
	for i := range calls {
		if calls[i].Method == "POST" && calls[i].Path == "/v1/invoices" {
			create = &calls[i]
		}
	}
	if create == nil {
		t.Fatal("first Invoice create never reached the wire")
	}
	body := string(create.Body)
	if !strings.Contains(body, "cus_shell_1") || !strings.Contains(body, "sub_shell_1") {
		t.Fatalf("invoice must anchor customer + subscription: %s", body)
	}
	if !strings.Contains(body, "auto_advance=false") {
		t.Fatalf("invoice must stay draft (auto_advance=false): %s", body)
	}
	// The 2026-11-20 no-PM fix: an explicit send_invoice collection method
	// is what stops Stripe from attempting collection on the shell invoice.
	if !strings.Contains(body, "collection_method=send_invoice") {
		t.Fatalf("invoice must be out-of-band collected (collection_method=send_invoice), else Stripe 400s with no PM: %s", body)
	}
	if strings.Contains(body, "default_payment_method") {
		t.Fatalf("invoice must carry no payment method: %s", body)
	}
	if got := create.Header.Get("Idempotency-Key"); got != "shell-invoice:tid-shell-1" {
		t.Fatalf("create key = %q, want caller-minted verbatim", got)
	}
}

// Regression for the 2026-11-20 runtime failure: the stub mimics Stripe's
// 400 `resource_missing` when an invoice is created for the no-PM shell
// with the default charge_automatically collection method. The adapter's
// explicit send_invoice must make this call succeed, remain draft/unpaid,
// and never attach a payment method.
func TestCreateUnpaidInvoiceAvoidsNoPaymentSourceCollection400(t *testing.T) {
	ctx := context.Background()
	var sawCollectionMethod string
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		if r.Method != "POST" || r.Path != "/v1/invoices" {
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
		}
		for _, field := range strings.Split(string(r.Body), "&") {
			if strings.HasPrefix(field, "collection_method=") {
				sawCollectionMethod = strings.TrimPrefix(field, "collection_method=")
			}
		}
		if sawCollectionMethod != string(InvoiceCollectionMethodForShell) {
			return stubResponse{status: 400, body: stripeErrBody("resource_missing",
				"This customer has no attached payment source or default payment method. Please consider adding a default payment method.")}
		}
		return stubResponse{status: 200, body: `{"id":"in_shell_nopm","object":"invoice","status":"draft","collection_method":"send_invoice"}`}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewInvoicePort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.CreateUnpaidInvoice(ctx, CreateUnpaidInvoiceRequest{
		CustomerRef: "cus_shell_nopm", SubscriptionRef: "sub_shell_nopm", IdempotencyKey: "shell-invoice:tid-shell-nopm",
	})
	if err != nil {
		t.Fatalf("no-PM shell invoice must not 400 (saw collection_method=%q): %v", sawCollectionMethod, err)
	}
	if sawCollectionMethod != string(InvoiceCollectionMethodForShell) {
		t.Fatalf("collection_method = %q, want %q", sawCollectionMethod, InvoiceCollectionMethodForShell)
	}
	if res.InvoiceRef != "in_shell_nopm" || res.Status != InvoiceUnpaid {
		t.Fatalf("result = %+v, want in_shell_nopm/unpaid", res)
	}
	if len(stub.captured()) != 1 {
		t.Fatalf("wire calls = %d, want exactly 1 (no collection/retry leg)", len(stub.captured()))
	}
}

func TestCreateUnpaidInvoiceRefusesPaidState(t *testing.T) {
	ctx := context.Background()
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		if r.Method == "POST" && r.Path == "/v1/invoices" {
			return stubResponse{status: 200, body: `{"id":"in_paid_2","object":"invoice","status":"paid"}`}
		}
		return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewInvoicePort(acct)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := port.CreateUnpaidInvoice(ctx, CreateUnpaidInvoiceRequest{
		CustomerRef: "cus_shell_2", IdempotencyKey: "shell-invoice:tid-shell-2",
	}); err == nil {
		t.Fatal("a paid invoice must be refused, never passed off as an unpaid shell")
	}
}
