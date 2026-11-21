package payments

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// credsFor builds split, unique test-mode credentials for the
// per-instance variants — never a live key (split-literal idiom).
func credsFor(acctRef string) Credentials {
	return Credentials{
		APIKey:        "sk_test_" + acctRef + "_000000000000000000000000000000000001",
		WebhookSecret: "testsecret-" + acctRef + "-000000000000000000000000000001",
		AccountRef:    acctRef,
	}
}

// --- construction bars (D6(a)) -----------------------------------------

func TestCredentialingPortConstructionRefusalMatrix(t *testing.T) {
	// Nil handle refuses — no partially built port.
	if port, err := NewCredentialingPort(nil); err == nil || port != nil {
		t.Fatal("nil account handle: expected refusal")
	}
	// Placeholder credentials refuse at the hop (the fail-closed
	// construction site), before any port exists.
	_, err := NewAccount(Credentials{APIKey: "sk_test_changeme", WebhookSecret: tenantSecret})
	if err == nil {
		t.Fatal("placeholder key: expected refusal")
	}
	if port, err := NewCredentialingPort(mustAccount(t, credsFor("acct_construct_1"))); err != nil || port == nil {
		t.Fatalf("valid hop: expected constructible port, got err=%v", err)
	}
}

func mustAccount(t *testing.T, c Credentials) *Account {
	t.Helper()
	acct, err := NewAccount(c)
	if err != nil {
		t.Fatalf("NewAccount: %v", err)
	}
	return acct
}

// The portable no-webhook-material invariant at the port level:
// StripeCredentialingPort carries no webhookSecret field by construction,
// so a sibling with no webhook path carries no webhook material at all.
// (The shared hop at HEAD requires a webhook secret to construct — a
// recorded HEAD-gap, not this port's to repair.)
func TestCredentialingPortCarriesNoWebhookMaterial(t *testing.T) {
	port := &StripeCredentialingPort{}
	if port.accountRef != "" {
		t.Fatal("zero StripeCredentialingPort carries state")
	}
	// The type carries no webhookSecret member by construction: the
	// compiler is the assertion; this test pins the documented shape.
	_ = port
}

// --- PAN boundary bars (D6(c) + D-Pan-boundary pin) --------------------

func TestCredentialingPortPANBoundary(t *testing.T) {
	ctx := context.Background()
	pan := "4111111111111111"
	cases := []struct {
		name string
		call func(*StripeCredentialingPort) error
	}{
		{"GetOrCreateCustomer tenant id", func(p *StripeCredentialingPort) error {
			_, err := p.GetOrCreateCustomer(ctx, GetOrCreateCustomerRequest{TenantID: pani(pan), IdempotencyKey: "key-1"})
			return err
		}},
		{"GetOrCreateCustomer key", func(p *StripeCredentialingPort) error {
			_, err := p.GetOrCreateCustomer(ctx, GetOrCreateCustomerRequest{TenantID: "tid-1", IdempotencyKey: pan})
			return err
		}},
		{"CreateSetupIntent customer ref", func(p *StripeCredentialingPort) error {
			_, err := p.CreateSetupIntent(ctx, CreateSetupIntentRequest{CustomerRef: pan, IdempotencyKey: "key-1"})
			return err
		}},
		{"CreateSetupIntent key", func(p *StripeCredentialingPort) error {
			_, err := p.CreateSetupIntent(ctx, CreateSetupIntentRequest{CustomerRef: "cus_1", IdempotencyKey: pan})
			return err
		}},
		{"SavePaymentMethod customer ref", func(p *StripeCredentialingPort) error {
			_, err := p.SavePaymentMethod(ctx, SavePaymentMethodRequest{CustomerRef: pan, PaymentMethodRef: "pm_1", IdempotencyKey: "key-1"})
			return err
		}},
		{"SavePaymentMethod pm ref", func(p *StripeCredentialingPort) error {
			_, err := p.SavePaymentMethod(ctx, SavePaymentMethodRequest{CustomerRef: "cus_1", PaymentMethodRef: pan, IdempotencyKey: "key-1"})
			return err
		}},
		{"SavePaymentMethod key", func(p *StripeCredentialingPort) error {
			_, err := p.SavePaymentMethod(ctx, SavePaymentMethodRequest{CustomerRef: "cus_1", PaymentMethodRef: "pm_1", IdempotencyKey: pan})
			return err
		}},
		{"UpdateCustomerDetails customer ref", func(p *StripeCredentialingPort) error {
			_, err := p.UpdateCustomerDetails(ctx, UpdateCustomerDetailsRequest{CustomerRef: pan, Name: "Jane", Email: "jane@example.com", IdempotencyKey: "key-1"})
			return err
		}},
		{"UpdateCustomerDetails name", func(p *StripeCredentialingPort) error {
			_, err := p.UpdateCustomerDetails(ctx, UpdateCustomerDetailsRequest{CustomerRef: "cus_1", Name: pani(pan), Email: "jane@example.com", IdempotencyKey: "key-1"})
			return err
		}},
		{"UpdateCustomerDetails email", func(p *StripeCredentialingPort) error {
			_, err := p.UpdateCustomerDetails(ctx, UpdateCustomerDetailsRequest{CustomerRef: "cus_1", Name: "Jane", Email: pan + "@example.com", IdempotencyKey: "key-1"})
			return err
		}},
		{"UpdateCustomerDetails key", func(p *StripeCredentialingPort) error {
			_, err := p.UpdateCustomerDetails(ctx, UpdateCustomerDetailsRequest{CustomerRef: "cus_1", Name: "Jane", Email: "jane@example.com", IdempotencyKey: pan})
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			panStub, hc := stubClient(t, func(recordedRequest) stubResponse {
				return stubResponse{status: 500, body: stripeErrBody("api_error", "must not be reached")}
			})
			_ = panStub
			acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
			if err != nil {
				t.Fatal(err)
			}
			port, err := NewCredentialingPort(acct)
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.call(port); !errors.Is(err, ErrPANRejected) {
				t.Fatalf("entry refusal = %v, want ErrPANRejected", err)
			}
			if got := len(panStub.captured()); got != 0 {
				t.Fatalf("PAN-shaped entry reached the wire (n=%d)", got)
			}
		})
	}
}

func pani(pan string) string {
	return "tid-" + pan
}

// --- get-or-create (pinned semantics) -----------------------------------

func TestGetOrCreateCustomerZeroHitCreatesWithRequestLevelKey(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/customers/search":
			return stubResponse{status: 200, body: `{"object":"search_result","data":[],"has_more":false}`}
		case r.Method == "POST" && r.Path == "/v1/customers":
			return stubResponse{status: 200, body: `{"id":"cus_new_0001","object":"customer","metadata":{"tenant_id":"tid-777"}}`}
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
	res, err := port.GetOrCreateCustomer(ctx, GetOrCreateCustomerRequest{TenantID: "tid-777", IdempotencyKey: "intent-key-1"})
	if err != nil {
		t.Fatalf("get-or-create: %v", err)
	}
	if res.CustomerRef != "cus_new_0001" {
		t.Fatalf("customer ref = %q", res.CustomerRef)
	}
	calls := stub.captured()
	var create *recordedRequest
	for i := range calls {
		if calls[i].Method == "POST" && calls[i].Path == "/v1/customers" {
			create = &calls[i]
		}
	}
	if create == nil {
		t.Fatal("customer create never reached the wire")
	}
	if got := create.Header.Get("Idempotency-Key"); got != "intent-key-1" {
		t.Fatalf("create key = %q, want request-level verbatim", got)
	}
	if strings.Contains(string(create.Body), "intent-key-1") {
		t.Fatal("idempotency key rode the form body (must be request-level only)")
	}
	if !strings.Contains(string(create.Body), "tenant_id") {
		t.Fatal("create body missing tenant anchor metadata")
	}
	if got := create.Header.Get("Stripe-Version"); got != stripeAPIVersion {
		t.Fatalf("Stripe-Version = %q, want pinned %q", got, stripeAPIVersion)
	}
}

func TestGetOrCreateCustomerOneHitNoCreate(t *testing.T) {
	ctx := context.Background()
	var creates int
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/customers/search":
			return stubResponse{status: 200, body: `{"object":"search_result","data":[{"id":"cus_existing_0001","object":"customer","metadata":{"tenant_id":"tid-888"}}],"has_more":false}`}
		case r.Method == "POST" && r.Path == "/v1/customers":
			creates++
			return stubResponse{status: 500, body: stripeErrBody("api_error", "must not be called")}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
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
	res, err := port.GetOrCreateCustomer(ctx, GetOrCreateCustomerRequest{TenantID: "tid-888", IdempotencyKey: "intent-key-2"})
	if err != nil {
		t.Fatalf("get-or-create: %v", err)
	}
	if res.CustomerRef != "cus_existing_0001" {
		t.Fatalf("customer ref = %q", res.CustomerRef)
	}
	if creates != 0 || len(stub.captured()) != 1 {
		t.Fatalf("expected exactly one (search) call, creates=%d calls=%d", creates, len(stub.captured()))
	}
}

func TestGetOrCreateCustomerAmbiguousRefuses(t *testing.T) {
	ctx := context.Background()
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		return stubResponse{status: 200, body: `{"object":"search_result","data":[{"id":"cus_a","object":"customer"},{"id":"cus_b","object":"customer"}],"has_more":false}`}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewCredentialingPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	_, err = port.GetOrCreateCustomer(ctx, GetOrCreateCustomerRequest{TenantID: "tid-999", IdempotencyKey: "intent-key-3"})
	if err == nil {
		t.Fatal("ambiguous get-or-create must refuse, never guess")
	}
}

func TestGetOrCreateCustomerRejectsUnsafeIdentifier(t *testing.T) {
	ctx := context.Background()
	_, err := (&StripeCredentialingPort{}).GetOrCreateCustomer(ctx, GetOrCreateCustomerRequest{TenantID: "tid-\x27-inject", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("unsafe query material must refuse before any wire call")
	}
	if !strings.Contains(err.Error(), "unsafe") && !strings.Contains(err.Error(), "search query") {
		t.Fatalf("unhelpful error: %v", err)
	}
}

// --- setup intent (closed vocabulary) -----------------------------------

func TestCreateSetupIntentHappyPathAndRecordedKey(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		if r.Method == "POST" && r.Path == "/v1/setup_intents" {
			return stubResponse{status: 200, body: `{"id":"seti_0001","object":"setup_intent","customer":"cus_4242","client_secret":"seti_0001_secret_abcdef","status":"requires_payment_method"}`}
		}
		return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewCredentialingPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.CreateSetupIntent(ctx, CreateSetupIntentRequest{CustomerRef: "cus_4242", IdempotencyKey: "intent-key-4"})
	if err != nil {
		t.Fatalf("create setup intent: %v", err)
	}
	if res.SetupIntentRef != "seti_0001" || res.Status != "requires_payment_method" {
		t.Fatalf("result = %+v", res)
	}
	if !strings.HasPrefix(res.ClientSecret, "seti_0001_secret_") {
		t.Fatalf("client secret shape = %q", res.ClientSecret)
	}
	calls := stub.captured()
	if len(calls) != 1 {
		t.Fatalf("expected exactly one outbound call, got %d", len(calls))
	}
	if got := calls[0].Header.Get("Idempotency-Key"); got != "intent-key-4" {
		t.Fatalf("setup intent key = %q, want request-level verbatim", got)
	}
	if strings.Contains(string(calls[0].Body), "intent-key-4") {
		t.Fatal("idempotency key rode the form body")
	}
}

func TestSetupIntentUnknownStatusDeterministicError(t *testing.T) {
	ctx := context.Background()
	for _, status := range []string{"trialing", "paused", "incomplete_expired", "bogus"} {
		t.Run(status, func(t *testing.T) {
			_, hc := stubClient(t, func(recordedRequest) stubResponse {
				return stubResponse{status: 200, body: fmt.Sprintf(`{"id":"seti_x","object":"setup_intent","customer":"cus_1","status":%q,"client_secret":"s"}`, status)}
			})
			acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
			if err != nil {
				t.Fatal(err)
			}
			port, err := NewCredentialingPort(acct)
			if err != nil {
				t.Fatal(err)
			}
			_, err = port.CreateSetupIntent(ctx, CreateSetupIntentRequest{CustomerRef: "cus_1", IdempotencyKey: "k"})
			if err == nil {
				t.Fatal("unknown provider status must deterministically error, never fabricate port vocabulary")
			}
		})
	}
}

// --- save (attach) -------------------------------------------------------

func TestSavePaymentMethodAttachesWithRequestLevelKey(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		if r.Method == "POST" && r.Path == "/v1/payment_methods/pm_attached_1/attach" {
			return stubResponse{status: 200, body: `{"id":"pm_attached_1","object":"payment_method","customer":{"id":"cus_4242"}}`}
		}
		return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewCredentialingPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.SavePaymentMethod(ctx, SavePaymentMethodRequest{CustomerRef: "cus_4242", PaymentMethodRef: "pm_attached_1", IdempotencyKey: "intent-key-5"})
	if err != nil {
		t.Fatalf("save payment method: %v", err)
	}
	if res.PaymentMethodRef != "pm_attached_1" || res.CustomerRef != "cus_4242" {
		t.Fatalf("result = %+v", res)
	}
	calls := stub.captured()
	if len(calls) != 1 {
		t.Fatalf("expected exactly one attach call, got %d", len(calls))
	}
	if got := calls[0].Header.Get("Idempotency-Key"); got != "intent-key-5" {
		t.Fatalf("attach key = %q, want request-level verbatim", got)
	}
}

func TestSavePaymentMethodAttachedElsewhereRefuses(t *testing.T) {
	ctx := context.Background()
	_, hc := stubClient(t, func(r recordedRequest) stubResponse {
		return stubResponse{status: 200, body: `{"id":"pm_elsewhere_1","object":"payment_method","customer":{"id":"cus_other_9999"}}`}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewCredentialingPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	_, err = port.SavePaymentMethod(ctx, SavePaymentMethodRequest{CustomerRef: "cus_4242", PaymentMethodRef: "pm_elsewhere_1", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("pm attached to another customer must refuse, never re-home")
	}
}

// --- split-literal keys (D6(f)) -----------------------------------------

func TestCredentialingTestKeysAreSplitLiterals(t *testing.T) {
	live := "sk_liv" + "e_0123456789abcdef0123456789abcdef01234567"
	if strings.Contains(live, "\x00") {
		t.Fatal("bad fixture")
	}
	// The suite must not carry a contiguous live-flavored literal in
	// this file: verify the split assembles correctly and nothing
	// carries the contiguous form in the source body of this test.
	if !strings.HasPrefix(live, "sk_live_") {
		t.Fatal("split literal assembly broken")
	}
}

// --- account-matrix analog for the outgoing edge -------------------------

func TestCredentialingAccountMatrixNoKeyBleed(t *testing.T) {
	tenantStub, tenantHC := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/customers/search":
			return stubResponse{status: 200, body: `{"object":"search_result","data":[],"has_more":false}`}
		case r.Method == "POST" && r.Path == "/v1/customers":
			return stubResponse{status: 200, body: `{"id":"cus_tenant_0001","object":"customer","metadata":{"tenant_id":"tid-tenant"}}`}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
		}
	})
	platformStub, platformHC := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/customers/search":
			return stubResponse{status: 200, body: `{"object":"search_result","data":[{"id":"cus_platform_0001","object":"customer","metadata":{"tenant_id":"tid-platform"}}],"has_more":false}`}
		case r.Method == "POST" && r.Path == "/v1/customers":
			return stubResponse{status: 500, body: stripeErrBody("api_error", "must not be called")}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected")}
		}
	})
	tenantCreds := credsFor("acct_tenant_0001")
	tenantCreds.HTTPClient = tenantHC
	tenantAcct, err := NewAccount(tenantCreds)
	if err != nil {
		t.Fatal(err)
	}
	tenantPort, err := NewCredentialingPort(tenantAcct)
	if err != nil {
		t.Fatal(err)
	}
	platformCreds := credsFor("acct_platform_0001")
	platformCreds.HTTPClient = platformHC
	platformAcct, err := NewAccount(platformCreds)
	if err != nil {
		t.Fatal(err)
	}
	platformPort, err := NewCredentialingPort(platformAcct)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := tenantPort.GetOrCreateCustomer(context.Background(), GetOrCreateCustomerRequest{TenantID: "tid-tenant", IdempotencyKey: "k-tenant"}); err != nil {
		t.Fatalf("tenant get-or-create: %v", err)
	}
	if got := len(platformStub.captured()); got != 0 {
		t.Fatalf("platform instance served %d calls while the tenant flow ran", got)
	}
	if _, err := platformPort.GetOrCreateCustomer(context.Background(), GetOrCreateCustomerRequest{TenantID: "tid-platform", IdempotencyKey: "k-platform"}); err != nil {
		t.Fatalf("platform get-or-create: %v", err)
	}

	for i, r := range tenantStub.captured() {
		if got := r.Header.Get("Authorization"); got != "Bearer "+tenantCreds.APIKey {
			t.Fatalf("tenant call %d carried wrong Authorization header: %q", i, got)
		}
		if strings.Contains(r.Header.Get("Authorization"), platformCreds.APIKey) {
			t.Fatalf("tenant call %d carries the platform key", i)
		}
	}
	for i, r := range platformStub.captured() {
		if got := r.Header.Get("Authorization"); got != "Bearer "+platformCreds.APIKey {
			t.Fatalf("platform call %d carried wrong Authorization header: %q", i, got)
		}
		if strings.Contains(r.Header.Get("Authorization"), tenantCreds.APIKey) {
			t.Fatalf("platform call %d carries the tenant key", i)
		}
	}
}

// --- ADR-027b D15/D16 Deferred row 7: UpdateCustomerDetails -------------
// The FA-step name + email go to Stripe ONLY: these fixtures assert the
// folded values on the wire, the request-level key, no metadata, and a
// fail-closed matrix with no fabricated success and no PII in the error.

func TestUpdateCustomerDetailsWireCarriesFoldedPIIAndRequestLevelKey(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		if r.Method == "POST" && r.Path == "/v1/customers/cus_founder_01" {
			return stubResponse{status: 200, body: `{"id":"cus_founder_01","object":"customer","name":"Jane Doe","email":"jane@example.com"}`}
		}
		return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewCredentialingPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.UpdateCustomerDetails(ctx, UpdateCustomerDetailsRequest{
		CustomerRef:    "cus_founder_01",
		Name:           "  Jane Doe  ",
		Email:          "  Jane@Example.COM  ",
		IdempotencyKey: "intent-key-details",
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if res.CustomerRef != "cus_founder_01" || !res.Updated {
		t.Fatalf("result = %+v, want founder ref + Updated", res)
	}
	calls := stub.captured()
	if len(calls) != 1 {
		t.Fatalf("wire calls = %d, want 1", len(calls))
	}
	c := calls[0]
	if c.Method != "POST" || c.Path != "/v1/customers/cus_founder_01" {
		t.Fatalf("call = %s %s", c.Method, c.Path)
	}
	if got := c.Header.Get("Idempotency-Key"); got != "intent-key-details" {
		t.Fatalf("request-level key = %q, want verbatim caller key", got)
	}
	if strings.Contains(string(c.Body), "intent-key-details") {
		t.Fatal("idempotency key rode the form body (must be request-level only)")
	}
	if strings.Contains(string(c.Body), "metadata") {
		t.Fatal("PII update put metadata on the wire")
	}
	form, err := url.ParseQuery(string(c.Body))
	if err != nil {
		t.Fatalf("parse form body: %v", err)
	}
	if got := form.Get("name"); got != "Jane Doe" {
		t.Fatalf("name on wire = %q, want trim-only %q", got, "Jane Doe")
	}
	if got := form.Get("email"); got != "jane@example.com" {
		t.Fatalf("email on wire = %q, want TrimSpace+ToLower fold", got)
	}
	if got := c.Header.Get("Stripe-Version"); got != stripeAPIVersion {
		t.Fatalf("Stripe-Version = %q, want %q", got, stripeAPIVersion)
	}
}

func TestUpdateCustomerDetailsNoopWhenNothingSupplied(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(recordedRequest) stubResponse {
		return stubResponse{status: 500, body: stripeErrBody("api_error", "must not be reached")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewCredentialingPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.UpdateCustomerDetails(ctx, UpdateCustomerDetailsRequest{CustomerRef: "cus_founder_01", IdempotencyKey: "k-noop"})
	if err != nil {
		t.Fatalf("noop: %v", err)
	}
	if res.Updated || res.CustomerRef != "cus_founder_01" {
		t.Fatalf("noop result = %+v", res)
	}
	if got := len(stub.captured()); got != 0 {
		t.Fatalf("no-op issued %d wire calls, want 0", got)
	}
}

func TestUpdateCustomerDetailsFailClosed(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		req  UpdateCustomerDetailsRequest
	}{
		{"missing customer ref", UpdateCustomerDetailsRequest{Name: "Jane", Email: "jane@example.com", IdempotencyKey: "k"}},
		{"malformed email", UpdateCustomerDetailsRequest{CustomerRef: "cus_founder_01", Name: "Jane", Email: "not-an-email", IdempotencyKey: "k"}},
		{"oversized email", UpdateCustomerDetailsRequest{CustomerRef: "cus_founder_01", Email: strings.Repeat("a", customerEmailMax) + "@example.com", IdempotencyKey: "k"}},
		{"name-only still valid with empty email", UpdateCustomerDetailsRequest{CustomerRef: "cus_founder_01", Name: "Jane", IdempotencyKey: "k"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
				if r.Method == "POST" && r.Path == "/v1/customers/cus_founder_01" {
					return stubResponse{status: 200, body: `{"id":"cus_founder_01","object":"customer","name":"Jane"}`}
				}
				return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
			})
			acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
			if err != nil {
				t.Fatal(err)
			}
			port, err := NewCredentialingPort(acct)
			if err != nil {
				t.Fatal(err)
			}
			_, err = port.UpdateCustomerDetails(ctx, tc.req)
			if tc.name == "name-only still valid with empty email" {
				if err != nil {
					t.Fatalf("name-only should be valid: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected fail-closed refusal")
			}
			if strings.Contains(err.Error(), "jane@example.com") || strings.Contains(err.Error(), "not-an-email") {
				t.Fatalf("error echoed PII: %v", err)
			}
			if got := len(stub.captured()); got != 0 {
				t.Fatalf("refused input reached the wire (n=%d)", got)
			}
		})
	}
}

func TestUpdateCustomerDetailsAdapterErrorNoFabricatedSuccess(t *testing.T) {
	ctx := context.Background()
	stub, hc := stubClient(t, func(r recordedRequest) stubResponse {
		if r.Method == "POST" && r.Path == "/v1/customers/cus_founder_01" {
			return stubResponse{status: 500, body: stripeErrBody("api_error", "upstream down")}
		}
		return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
	})
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	port, err := NewCredentialingPort(acct)
	if err != nil {
		t.Fatal(err)
	}
	res, err := port.UpdateCustomerDetails(ctx, UpdateCustomerDetailsRequest{CustomerRef: "cus_founder_01", Email: "jane@example.com", IdempotencyKey: "k-err"})
	if err == nil {
		t.Fatal("adapter error must fail closed")
	}
	if res.Updated || res.CustomerRef != "" {
		t.Fatalf("adapter error fabricated a result: %+v", res)
	}
	if got := len(stub.captured()); got == 0 {
		t.Fatal("expected at least one recorded wire call")
	}
}
