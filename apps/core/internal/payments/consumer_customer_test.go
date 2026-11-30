package payments

// TKT-402 — hermetic fixtures for the consumer-only customer seam. Every
// outbound leg is served by an in-memory HTTP transport: no network, no DSN,
// no environment variable, no live credential. The credentialing fixture is
// a non-regression bar on the frozen tenant path.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	stripe "github.com/stripe/stripe-go/v87"
)

// searchQueryCapture records the decoded Stripe search query. The shared
// stub records method/path/body only, so this wrapper sits in front of it
// for the metadata assertions.
type searchQueryCapture struct {
	inner   *stubTransport
	queries []string
}

func (c *searchQueryCapture) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == "GET" && req.URL.Path == "/v1/customers/search" {
		c.queries = append(c.queries, req.URL.Query().Get("query"))
	}
	return c.inner.RoundTrip(req)
}

func consumerCustomerTestAccount(t *testing.T, capture *searchQueryCapture) *Account {
	t.Helper()
	acct, err := NewAccount(Credentials{
		APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef,
		HTTPClient: &http.Client{Transport: capture},
	})
	if err != nil {
		t.Fatalf("NewAccount: %v", err)
	}
	return acct
}

func TestEnsureConsumerCustomerWritesBothAnchors(t *testing.T) {
	ctx := context.Background()
	stub, _ := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/customers/search":
			return stubResponse{status: 200, body: `{"object":"search_result","data":[],"has_more":false}`}
		case r.Method == "POST" && r.Path == "/v1/customers":
			return stubResponse{status: 200, body: `{"id":"cus_consumer_0001","object":"customer","metadata":{"consumer_id":"cons-alpha","tenant_id":"tid-alpha"}}`}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
		}
	})
	capture := &searchQueryCapture{inner: stub}
	acct := consumerCustomerTestAccount(t, capture)
	port, err := NewConsumerCustomerPort(acct)
	if err != nil {
		t.Fatalf("NewConsumerCustomerPort: %v", err)
	}
	res, err := port.EnsureConsumerCustomer(ctx, "cons-alpha", "tid-alpha", "intent-key-1")
	if err != nil {
		t.Fatalf("EnsureConsumerCustomer: %v", err)
	}
	if res.CustomerRef != "cus_consumer_0001" {
		t.Fatalf("customer ref = %q", res.CustomerRef)
	}

	calls := stub.captured()
	if len(calls) != 2 {
		t.Fatalf("wire calls = %d, want search then create", len(calls))
	}
	if len(capture.queries) != 1 {
		t.Fatalf("search captures = %d, want 1", len(capture.queries))
	}
	const wantQuery = "metadata['consumer_id']:'cons-alpha' AND metadata['tenant_id']:'tid-alpha'"
	if got := capture.queries[0]; got != wantQuery {
		t.Fatalf("search query = %q, want %q", got, wantQuery)
	}
	create := calls[1]
	if create.Method != "POST" || create.Path != "/v1/customers" {
		t.Fatalf("second call = %s %s, want customer create", create.Method, create.Path)
	}
	if got := create.Header.Get("Idempotency-Key"); got != "intent-key-1" {
		t.Fatalf("create key = %q, want request-level verbatim", got)
	}
	if got := create.Header.Get("Stripe-Version"); got != stripeAPIVersion {
		t.Fatalf("Stripe-Version = %q, want %q", got, stripeAPIVersion)
	}
	if strings.Contains(string(create.Body), "intent-key-1") {
		t.Fatal("idempotency key rode the create form body")
	}
	form, err := url.ParseQuery(string(create.Body))
	if err != nil {
		t.Fatalf("parse create body: %v", err)
	}
	if got := form.Get("metadata[consumer_id]"); got != "cons-alpha" {
		t.Fatalf("consumer metadata = %q, want the server-derived consumer id", got)
	}
	if got := form.Get("metadata[tenant_id]"); got != "tid-alpha" {
		t.Fatalf("tenant metadata = %q, want the server-derived tenant id", got)
	}
	if form.Get("metadata[tenant_id]") == "cons-alpha" {
		t.Fatal("consumer id was written into the tenant anchor value")
	}
}

func TestCredentialingTenantContractUnchanged(t *testing.T) {
	ctx := context.Background()
	stub, _ := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && r.Path == "/v1/customers/search":
			return stubResponse{status: 200, body: `{"object":"search_result","data":[],"has_more":false}`}
		case r.Method == "POST" && r.Path == "/v1/customers":
			return stubResponse{status: 200, body: `{"id":"cus_tenant_canonical","object":"customer","metadata":{"tenant_id":"tid-canonical"}}`}
		default:
			return stubResponse{status: 500, body: stripeErrBody("api_error", "unexpected call")}
		}
	})
	capture := &searchQueryCapture{inner: stub}
	acct := consumerCustomerTestAccount(t, capture)
	port, err := NewCredentialingPort(acct)
	if err != nil {
		t.Fatalf("NewCredentialingPort: %v", err)
	}
	res, err := port.GetOrCreateCustomer(ctx, GetOrCreateCustomerRequest{TenantID: "tid-canonical", IdempotencyKey: "intent-tenant"})
	if err != nil {
		t.Fatalf("tenant get-or-create: %v", err)
	}
	if res.CustomerRef != "cus_tenant_canonical" {
		t.Fatalf("customer ref = %q", res.CustomerRef)
	}
	if len(capture.queries) != 1 {
		t.Fatalf("search captures = %d, want 1", len(capture.queries))
	}
	if got, want := capture.queries[0], "metadata['tenant_id']:'tid-canonical'"; got != want {
		t.Fatalf("tenant search query = %q, want %q", got, want)
	}
	calls := stub.captured()
	if len(calls) != 2 {
		t.Fatalf("wire calls = %d, want search then create", len(calls))
	}
	form, err := url.ParseQuery(string(calls[1].Body))
	if err != nil {
		t.Fatalf("parse create body: %v", err)
	}
	if got := form.Get("metadata[tenant_id]"); got != "tid-canonical" {
		t.Fatalf("tenant metadata = %q, want the canonical tenant id", got)
	}
	if _, present := form["metadata[consumer_id]"]; present {
		t.Fatal("credentialing create acquired consumer metadata")
	}
}

func TestStripeAttemptClassifyKeepsTransportAnd429AsFailureUnits(t *testing.T) {
	rateLimited := &stripe.Error{
		APIResource:    stripe.APIResource{LastResponse: &stripe.APIResponse{Header: http.Header{"Retry-After": []string{"2"}}}},
		HTTPStatusCode: http.StatusTooManyRequests,
	}
	cases := []struct {
		name      string
		err       error
		wantClass failureClass
		wantAfter time.Duration
		wantHas   bool
	}{
		{"transport", errors.New("dial tcp: connection refused"), classFailureUnit, 0, false},
		{"deadline", context.DeadlineExceeded, classFailureUnit, 0, false},
		{"429", rateLimited, classFailureUnit, 2 * time.Second, true},
		{"5xx", &stripe.Error{HTTPStatusCode: http.StatusServiceUnavailable}, classFailureUnit, 0, false},
		{"4xx stays deny", &stripe.Error{HTTPStatusCode: http.StatusBadRequest}, classDeny, 0, false},
	}
	for _, tc := range cases {
		class, after, has := stripeAttemptClassify(tc.err)
		if class != tc.wantClass {
			t.Fatalf("%s: class = %d, want %d", tc.name, class, tc.wantClass)
		}
		if has != tc.wantHas || after != tc.wantAfter {
			t.Fatalf("%s: retry-after = (%v, %v), want (%v, %v)", tc.name, after, has, tc.wantAfter, tc.wantHas)
		}
	}
}
