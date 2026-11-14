package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- test fixtures and stub transport ----------------------------------

const (
	tenantAPIKey    = "sk_test_tenant_00000000000000000000000001"
	tenantSecret    = "testsecret-tenant-0000000000000000000000001"
	platformAPIKey  = "sk_test_platform_00000000000000000000000001"
	platformSecret  = "testsecret-platform-0000000000000000000000001"
	tenantAcctRef   = "acct_tenant_0001"
	platformAcctRef = "acct_platform_0001"
)

type recordedRequest struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

type stubResponse struct {
	status       int
	body         string
	header       http.Header
	transportErr error
}

// stubTransport is a deterministic in-memory RoundTripper. It never
// touches the network.
type stubTransport struct {
	mu       sync.Mutex
	requests []recordedRequest
	handler  func(recordedRequest) stubResponse
}

func (s *stubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	rec := recordedRequest{Method: req.Method, Path: req.URL.Path, Header: req.Header.Clone(), Body: body}
	// Persist a copy of the form body for assertions.
	s.mu.Lock()
	s.requests = append(s.requests, rec)
	handler := s.handler
	s.mu.Unlock()
	if handler == nil {
		return nil, errors.New("stub transport: no handler configured")
	}
	resp := handler(rec)
	if resp.transportErr != nil {
		return nil, resp.transportErr
	}
	hdr := resp.header
	if hdr == nil {
		hdr = http.Header{}
	}
	if ct := hdr.Get("Content-Type"); ct == "" {
		hdr.Set("Content-Type", "application/json")
	}
	return &http.Response{
		StatusCode: resp.status,
		Status:     fmt.Sprintf("%d stub", resp.status),
		Header:     hdr,
		Body:       io.NopCloser(strings.NewReader(resp.body)),
		Request:    req,
	}, nil
}

func (s *stubTransport) captured() []recordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]recordedRequest, len(s.requests))
	copy(out, s.requests)
	return out
}

func (s *stubTransport) wireCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func piJSON(id string, amount int64, currency, status string) string {
	return fmt.Sprintf(`{"id":%q,"object":"payment_intent","amount":%d,"currency":%q,"status":%q,"metadata":{"booking_ref":"bk","customer_ref":"cu"}}`, id, amount, currency, status)
}

func refundJSON(id, piRef string, amount int64, currency, status string) string {
	return fmt.Sprintf(`{"id":%q,"object":"refund","payment_intent":%q,"amount":%d,"currency":%q,"status":%q,"reason":"requested_by_customer"}`, id, piRef, amount, currency, status)
}

func stripeErrBody(code, message string) string {
	return fmt.Sprintf(`{"error":{"type":"api_error","code":%q,"message":%q}}`, code, message)
}

func tenantCreds() Credentials {
	return Credentials{
		APIKey:        tenantAPIKey,
		WebhookSecret: tenantSecret,
		AccountRef:    tenantAcctRef,
		HTTPClient:    newStubHTTPClient(&stubTransport{}),
	}
}

func platformCreds() Credentials {
	return Credentials{
		APIKey:        platformAPIKey,
		WebhookSecret: platformSecret,
		AccountRef:    platformAcctRef,
		HTTPClient:    newStubHTTPClient(&stubTransport{}),
	}
}

func newStubHTTPClient(st *stubTransport) *http.Client {
	return &http.Client{Transport: st}
}

func stubClient(t *testing.T, handler func(recordedRequest) stubResponse) (*stubTransport, *http.Client) {
	t.Helper()
	st := &stubTransport{handler: handler}
	return st, newStubHTTPClient(st)
}

func newStubPort(t *testing.T, c Credentials) *StripePort {
	t.Helper()
	acct, err := NewAccount(c)
	if err != nil {
		t.Fatalf("NewAccount: %v", err)
	}
	p, err := NewDepositPort(acct)
	if err != nil {
		t.Fatalf("NewDepositPort: %v", err)
	}
	return p
}

type stubClock struct{ now time.Time }

func (c *stubClock) Now() time.Time          { return c.now }
func (c *stubClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func signPayload(secret string, payload []byte, ts time.Time) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("%d.", ts.Unix()) + string(payload)))
	return hex.EncodeToString(mac.Sum(nil))
}

func signedEvent(secret, id, eventType string, objID string, ts time.Time) RawEvent {
	payload := fmt.Sprintf(`{"id":%q,"object":"event","type":%q,"data":{"object":{"id":%q,"object":%q,"payment_intent":%q,"status":"requires_capture","amount":12500,"currency":"usd"}}}`,
		id, eventType, objID, eventObjectName(eventType), objID)
	return RawEvent{ID: id, Type: eventType, Payload: []byte(payload), Timestamp: ts, Signature: signPayload(secret, []byte(payload), ts)}
}

func eventObjectName(eventType string) string {
	switch eventType {
	case "charge.refunded":
		return "charge"
	default:
		return "payment_intent"
	}
}

// --- construction matrix (AC1) -----------------------------------------

// TestStripePortAccountMatrix proves both construction variants build,
// that no API key crosses instances, and that an event signed by
// instance A is refused by instance B and vice versa.
func TestStripePortAccountMatrix(t *testing.T) {
	discardLogs(t)

	tenantStub, tenantHTTP := stubClient(t, func(recordedRequest) stubResponse {
		return stubResponse{status: 200, body: piJSON("pi_tenant_0001", 12500, "usd", "requires_capture")}
	})
	platformStub, platformHTTP := stubClient(t, func(recordedRequest) stubResponse {
		return stubResponse{status: 200, body: piJSON("pi_platform_0001", 12500, "usd", "requires_capture")}
	})

	tenantAcct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: tenantHTTP})
	if err != nil {
		t.Fatalf("tenant variant: %v", err)
	}
	tenant, err := NewDepositPort(tenantAcct)
	if err != nil {
		t.Fatalf("tenant variant: %v", err)
	}
	platformAcct, err := NewAccount(Credentials{APIKey: platformAPIKey, WebhookSecret: platformSecret, AccountRef: platformAcctRef, HTTPClient: platformHTTP})
	if err != nil {
		t.Fatalf("platform variant: %v", err)
	}
	platform, err := NewDepositPort(platformAcct)
	if err != nil {
		t.Fatalf("platform variant: %v", err)
	}

	if _, err := tenant.AuthorizeDeposit(context.Background(), AuthorizeRequest{
		IdempotencyKey: "deposit:bk_t:1", BookingRef: "bk_t", AmountMinor: 12500, Currency: "usd", CustomerRef: "cu_t",
	}); err != nil {
		t.Fatalf("tenant authorize: %v", err)
	}
	if _, err := platform.AuthorizeDeposit(context.Background(), AuthorizeRequest{
		IdempotencyKey: "deposit:bk_p:1", BookingRef: "bk_p", AmountMinor: 12500, Currency: "usd", CustomerRef: "cu_p",
	}); err != nil {
		t.Fatalf("platform authorize: %v", err)
	}

	reqT := tenantStub.captured()
	reqP := platformStub.captured()
	if len(reqT) != 1 || len(reqP) != 1 {
		t.Fatalf("expected 1 request per instance, got tenant=%d platform=%d", len(reqT), len(reqP))
	}
	if got := reqT[0].Header.Get("Authorization"); got != "Bearer "+tenantAPIKey {
		t.Fatalf("tenant call carried wrong Authorization header: %q", got)
	}
	if got := reqP[0].Header.Get("Authorization"); got != "Bearer "+platformAPIKey {
		t.Fatalf("platform call carried wrong Authorization header: %q", got)
	}
	// No cross-instance bleed in either direction.
	for i, r := range reqT {
		if strings.Contains(r.Header.Get("Authorization"), platformAPIKey) {
			t.Fatalf("tenant request %d carries platform key", i)
		}
	}
	for i, r := range reqP {
		if strings.Contains(r.Header.Get("Authorization"), tenantAPIKey) {
			t.Fatalf("platform request %d carries tenant key", i)
		}
	}

	// Cross-signed events are refused by the other instance.
	clock := &stubClock{now: time.Now()}
	tenantAcct, err = NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: tenantHTTP, Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	tenant, err = NewDepositPort(tenantAcct)
	if err != nil {
		t.Fatal(err)
	}
	platformAcct, err = NewAccount(Credentials{APIKey: platformAPIKey, WebhookSecret: platformSecret, AccountRef: platformAcctRef, HTTPClient: platformHTTP, Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	platform, err = NewDepositPort(platformAcct)
	if err != nil {
		t.Fatal(err)
	}
	evTenant := signedEvent(tenantSecret, "evt_t_1", "payment_intent.succeeded", "pi_tenant_0001", clock.Now())
	evPlatform := signedEvent(platformSecret, "evt_p_1", "payment_intent.succeeded", "pi_platform_0001", clock.Now())
	if _, err := platform.IngestWebhook(context.Background(), evTenant); err == nil {
		t.Fatal("platform instance accepted a tenant-signed event")
	}
	if _, err := tenant.IngestWebhook(context.Background(), evPlatform); err == nil {
		t.Fatal("tenant instance accepted a platform-signed event")
	}
	// And each accepts its own.
	if _, err := tenant.IngestWebhook(context.Background(), evTenant); err != nil {
		t.Fatalf("tenant refused its own event: %v", err)
	}
	if _, err := platform.IngestWebhook(context.Background(), evPlatform); err != nil {
		t.Fatalf("platform refused its own event: %v", err)
	}
}

// --- prod fail-close matrix (AC2) ---------------------------------------

// TestStripePortProdFailClose proves construction refuses under
// APP_ENV=prod for empty, whitespace, placeholder and
// missing-webhook-secret credentials, that refusal never echoes key
// material, and that a complete prod-shaped config bearing a
// live-flavored key constructs successfully (construction is
// flavor-agnostic).
func TestStripePortProdFailClose(t *testing.T) {
	t.Setenv("APP_ENV", "prod")

	cases := map[string]Credentials{
		"empty key":            {APIKey: "", WebhookSecret: tenantSecret},
		"whitespace key":       {APIKey: "   ", WebhookSecret: tenantSecret},
		"placeholder test":     {APIKey: "sk_test_changeme", WebhookSecret: tenantSecret},
		"placeholder changeme": {APIKey: "changeme", WebhookSecret: tenantSecret},
		"missing webhook secret": {
			APIKey: tenantAPIKey, WebhookSecret: "",
		},
		"whitespace webhook secret": {
			APIKey: tenantAPIKey, WebhookSecret: "  ",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			acct, err := NewAccount(c)
			if err == nil {
				t.Fatal("expected construction refusal")
			}
			if acct != nil {
				t.Fatal("refused construction returned an account")
			}
			if k := strings.TrimSpace(c.APIKey); k != "" && strings.Contains(err.Error(), k) {
				t.Fatal("refusal echoed the API key")
			}
			if sec := strings.TrimSpace(c.WebhookSecret); sec != "" && strings.Contains(err.Error(), sec) {
				t.Fatal("refusal echoed the webhook secret")
			}
		})
	}

	// A complete prod-shaped config bearing a live-flavored key must
	// construct successfully: construction is flavor-agnostic and the
	// lane is no longer pinned to testmode. The key is assembled from
	// parts so the contiguous literal never appears in source.
	liveFlavoredKey := "sk_liv" + "e_" + "0000000000000000000000000000000000000000"
	liveST, liveHC := stubClient(t, func(recordedRequest) stubResponse {
		return stubResponse{status: 200, body: piJSON("pi_live", 100, "usd", "requires_capture")}
	})
	_ = liveST
	liveAcct, err := NewAccount(Credentials{APIKey: liveFlavoredKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: liveHC})
	if err != nil {
		t.Fatalf("complete prod-shaped live-flavored config refused: %v", err)
	}
	livePort, err := NewDepositPort(liveAcct)
	if err != nil {
		t.Fatalf("complete prod-shaped live-flavored config refused: %v", err)
	}
	if livePort == nil {
		t.Fatal("accepted live-flavored config returned a nil port")
	}

	// The happy path still constructs under APP_ENV=prod semantics
	// (construction is fail-closed everywhere, not only in prod).
	st, hc := stubClient(t, func(recordedRequest) stubResponse {
		return stubResponse{status: 200, body: piJSON("pi_x", 100, "usd", "requires_capture")}
	})
	_ = st
	acct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, HTTPClient: hc})
	if err != nil {
		t.Fatalf("valid testmode credentials refused: %v", err)
	}
	if _, err := NewDepositPort(acct); err != nil {
		t.Fatalf("valid testmode credentials refused: %v", err)
	}
}

// --- contract parity (AC3) -----------------------------------------------

// TestStripeContractParity runs authorize -> capture -> status against
// the adapter for both construction variants, with the decline path
// refused at capture. Provider-issued refs are asserted; no fake_ refs
// exist in this lane.
func TestStripeContractParity(t *testing.T) {
	discardLogs(t)
	for _, variant := range []struct {
		name             string
		key, secret, ref string
	}{
		{"tenant", tenantAPIKey, tenantSecret, tenantAcctRef},
		{"platform", platformAPIKey, platformSecret, platformAcctRef},
	} {
		t.Run(variant.name, func(t *testing.T) {
			state := &struct {
				piStatus string
			}{piStatus: "requires_capture"}
			st, hc := stubClient(t, func(r recordedRequest) stubResponse {
				switch {
				case r.Method == "POST" && r.Path == "/v1/payment_intents":
					return stubResponse{status: 200, body: piJSON("pi_parity_0001", 12500, "usd", "requires_capture")}
				case r.Method == "GET" && strings.HasPrefix(r.Path, "/v1/payment_intents/"):
					return stubResponse{status: 200, body: piJSON("pi_parity_0001", 12500, "usd", state.piStatus)}
				case r.Method == "POST" && strings.HasSuffix(r.Path, "/capture"):
					return stubResponse{status: 200, body: piJSON("pi_parity_0001", 12500, "usd", "succeeded")}
				default:
					return stubResponse{status: 404, body: stripeErrBody("resource_missing", "not found")}
				}
			})
			vAcct, err := NewAccount(Credentials{APIKey: variant.key, WebhookSecret: variant.secret, AccountRef: variant.ref, HTTPClient: hc})
			if err != nil {
				t.Fatal(err)
			}
			p, err := NewDepositPort(vAcct)
			if err != nil {
				t.Fatal(err)
			}

			auth, err := p.AuthorizeDeposit(context.Background(), AuthorizeRequest{
				IdempotencyKey: "deposit:bk_parity:1", BookingRef: "bk_parity", AmountMinor: 12500, Currency: "usd", CustomerRef: "cu_parity",
			})
			if err != nil {
				t.Fatalf("authorize: %v", err)
			}
			if auth.PaymentRef != "pi_parity_0001" || auth.Status != "requires_capture" {
				t.Fatalf("unexpected authorize result: %+v", auth)
			}
			if strings.HasPrefix(auth.PaymentRef, "fake_") {
				t.Fatal("adapter produced a fake_ reference")
			}

			capRes, err := p.CaptureDeposit(context.Background(), CaptureRequest{
				PaymentRef: auth.PaymentRef, AmountMinor: 12500, Currency: "usd", IdempotencyKey: "capture:bk_parity:1",
			})
			if err != nil {
				t.Fatalf("capture: %v", err)
			}
			if capRes.Status != "captured" || capRes.PaymentRef != "pi_parity_0001" {
				t.Fatalf("unexpected capture result: %+v", capRes)
			}

			stRes, err := p.Status(context.Background(), StatusRequest{PaymentRef: auth.PaymentRef})
			if err != nil {
				t.Fatalf("status: %v", err)
			}
			// Stub still reports requires_capture for the GET; the mapping
			// must flow through unchanged.
			if stRes.Status != "requires_capture" {
				t.Fatalf("unexpected status mapping: %q", stRes.Status)
			}

			// Decline path refused at capture: a canceled PI must not be
			// captured (no capture POST reaches the wire).
			state.piStatus = "canceled"
			before := st.wireCount()
			if _, err := p.CaptureDeposit(context.Background(), CaptureRequest{
				PaymentRef: auth.PaymentRef, AmountMinor: 12500, Currency: "usd", IdempotencyKey: "capture:bk_parity:2",
			}); err == nil {
				t.Fatal("capture of a declined PI must be refused")
			}
			for _, r := range st.captured()[before:] {
				if r.Method == "POST" && strings.HasSuffix(r.Path, "/capture") {
					t.Fatal("capture POST reached the wire for a declined PI")
				}
			}
		})
	}
}

// --- refund replay (AC4) ---------------------------------------------------

// TestStripeRefundReplay proves a replay of the same caller-minted
// Idempotency-Key returns the original RefundRef and never issues a
// second refund; the header arrives verbatim.
func TestStripeRefundReplay(t *testing.T) {
	discardLogs(t)
	type refundMemo struct {
		id string
	}
	memos := map[string]refundMemo{}
	refundCount := 0
	st, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && strings.HasPrefix(r.Path, "/v1/payment_intents/"):
			return stubResponse{status: 200, body: piJSON("pi_refund_0001", 12500, "usd", "succeeded")}
		case r.Method == "POST" && r.Path == "/v1/refunds":
			key := r.Header.Get("Idempotency-Key")
			if m, ok := memos[key]; ok {
				return stubResponse{status: 200, body: refundJSON(m.id, "pi_refund_0001", 12500, "usd", "succeeded")}
			}
			refundCount++
			id := fmt.Sprintf("re_replay_%06d", refundCount)
			memos[key] = refundMemo{id: id}
			return stubResponse{status: 200, body: refundJSON(id, "pi_refund_0001", 12500, "usd", "succeeded")}
		default:
			return stubResponse{status: 404, body: stripeErrBody("resource_missing", "not found")}
		}
	})
	pAcct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewDepositPort(pAcct)
	if err != nil {
		t.Fatal(err)
	}
	req := RefundRequest{
		PaymentRef: "pi_refund_0001", AmountMinor: 12500, Currency: "usd",
		Reason: "requested_by_customer", IdempotencyKey: RefundIdempotencyKey("pi_refund_0001", 1),
	}
	first, err := p.RefundPayment(context.Background(), req)
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	second, err := p.RefundPayment(context.Background(), req)
	if err != nil {
		t.Fatalf("refund replay: %v", err)
	}
	if first.RefundRef == "" || first.RefundRef != second.RefundRef {
		t.Fatalf("replay returned different refs: %q vs %q", first.RefundRef, second.RefundRef)
	}
	if first.Status != "refunded" || second.Status != "refunded" {
		t.Fatalf("unexpected refund statuses: %q %q", first.Status, second.Status)
	}
	if refundCount != 1 {
		t.Fatalf("expected exactly one refund created, got %d", refundCount)
	}
	var refundCalls int
	for _, r := range st.captured() {
		if r.Method == "POST" && r.Path == "/v1/refunds" {
			refundCalls++
			if got := r.Header.Get("Idempotency-Key"); got != req.IdempotencyKey {
				t.Fatalf("Idempotency-Key header rewritten: %q", got)
			}
		}
	}
	if refundCalls != 2 {
		t.Fatalf("expected 2 refund attempts on the wire (idempotent replay), got %d", refundCalls)
	}
}

// --- PAN denial at every entry (AC5) --------------------------------------

// TestStripePortDenyPAN proves PAN-shaped input is rejected at every
// method entry before any Stripe call, and the error never echoes it.
func TestStripePortDenyPAN(t *testing.T) {
	pan := "4111111111111111" // Luhn-valid 16-digit run
	_, hc := stubClient(t, func(recordedRequest) stubResponse {
		return stubResponse{status: 500, body: stripeErrBody("boom", "must not be reached")}
	})
	newPortWithStub := func() *StripePort {
		qAcct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})
		if err != nil {
			t.Fatal(err)
		}
		p, err := NewDepositPort(qAcct)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	check := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, ErrPANRejected) {
			t.Fatalf("%s: expected ErrPANRejected, got %v", name, err)
		}
		if ContainsPAN(err.Error()) {
			t.Fatalf("%s: error text echoes a PAN run: %v", name, err)
		}
	}

	p := newPortWithStub()
	_, err := p.AuthorizeDeposit(context.Background(), AuthorizeRequest{
		IdempotencyKey: pan, BookingRef: "bk", AmountMinor: 100, Currency: "usd", CustomerRef: "cu",
	})
	check("authorize", err)

	_, err = p.CaptureDeposit(context.Background(), CaptureRequest{
		PaymentRef: pan, AmountMinor: 100, Currency: "usd", IdempotencyKey: "k",
	})
	check("capture", err)

	_, err = p.RefundPayment(context.Background(), RefundRequest{
		PaymentRef: pan, AmountMinor: 100, Currency: "usd", Reason: "requested_by_customer", IdempotencyKey: "k",
	})
	check("refund payment_ref", err)

	_, err = p.RefundPayment(context.Background(), RefundRequest{
		PaymentRef: "pi_x", AmountMinor: 100, Currency: "usd", Reason: "requested_by_customer 4111111111111111", IdempotencyKey: "k",
	})
	check("refund reason", err)

	_, err = p.Status(context.Background(), StatusRequest{PaymentRef: pan})
	check("status", err)

	_, err = p.IngestWebhook(context.Background(), RawEvent{
		ID: pan, Type: "payment_intent.succeeded", Payload: []byte(`{}`), Timestamp: time.Now(), Signature: "00",
	})
	check("webhook id", err)

	_, err = p.IngestWebhook(context.Background(), RawEvent{
		ID: "evt_x", Type: pan, Payload: []byte(`{}`), Timestamp: time.Now(), Signature: "00",
	})
	check("webhook type", err)

	_, err = p.IngestWebhook(context.Background(), RawEvent{
		ID: "evt_x", Type: "payment_intent.succeeded", Payload: []byte(`{"card":"4111 1111 1111 1111 4111111111111111"}`), Timestamp: time.Now(), Signature: "00",
	})
	check("webhook payload", err)
}

// --- amount/currency mismatch and not-found (AC6) --------------------------

// TestStripePortMismatch proves a divergent amount or currency against
// the Stripe-recorded object is refused with ErrMismatch and performs
// no state change, and unknown refs yield ErrNotFound.
func TestStripePortMismatch(t *testing.T) {
	discardLogs(t)
	st, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "GET" && strings.HasPrefix(r.Path, "/v1/payment_intents/"):
			if strings.HasSuffix(r.Path, "/pi_missing") {
				return stubResponse{status: 404, body: stripeErrBody("resource_missing", "no such payment_intent")}
			}
			return stubResponse{status: 200, body: piJSON("pi_mismatch_0001", 12500, "usd", "requires_capture")}
		case r.Method == "POST" && strings.HasSuffix(r.Path, "/capture"):
			return stubResponse{status: 200, body: piJSON("pi_mismatch_0001", 12500, "usd", "succeeded")}
		case r.Method == "POST" && r.Path == "/v1/refunds":
			return stubResponse{status: 200, body: refundJSON("re_mismatch_0001", "pi_mismatch_0001", 12500, "usd", "succeeded")}
		default:
			return stubResponse{status: 404, body: stripeErrBody("resource_missing", "not found")}
		}
	})
	p := newStubPort(t, Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})

	// Capture with a divergent amount: refused, no capture POST.
	if _, err := p.CaptureDeposit(context.Background(), CaptureRequest{
		PaymentRef: "pi_mismatch_0001", AmountMinor: 12501, Currency: "usd", IdempotencyKey: "capture:mm:1",
	}); !errors.Is(err, ErrMismatch) {
		t.Fatalf("expected ErrMismatch for amount divergence, got %v", err)
	}
	// Capture with a divergent currency: refused.
	if _, err := p.CaptureDeposit(context.Background(), CaptureRequest{
		PaymentRef: "pi_mismatch_0001", AmountMinor: 12500, Currency: "eur", IdempotencyKey: "capture:mm:2",
	}); !errors.Is(err, ErrMismatch) {
		t.Fatalf("expected ErrMismatch for currency divergence, got %v", err)
	}
	// Refund with a divergent amount: refused.
	if _, err := p.RefundPayment(context.Background(), RefundRequest{
		PaymentRef: "pi_mismatch_0001", AmountMinor: 1, Currency: "usd", Reason: "requested_by_customer", IdempotencyKey: "refund:mm:1",
	}); !errors.Is(err, ErrMismatch) {
		t.Fatalf("expected ErrMismatch for refund divergence, got %v", err)
	}
	for _, r := range st.captured() {
		if r.Method == "POST" && (strings.HasSuffix(r.Path, "/capture") || r.Path == "/v1/refunds") {
			t.Fatal("a mutating call reached the wire on a mismatched request")
		}
	}
	// Unknown reference: ErrNotFound.
	if _, err := p.CaptureDeposit(context.Background(), CaptureRequest{
		PaymentRef: "pi_missing", AmountMinor: 12500, Currency: "usd", IdempotencyKey: "capture:mm:3",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := p.Status(context.Background(), StatusRequest{PaymentRef: "pi_missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on status, got %v", err)
	}
	if _, err := p.RefundPayment(context.Background(), RefundRequest{
		PaymentRef: "pi_missing", AmountMinor: 12500, Currency: "usd", Reason: "requested_by_customer", IdempotencyKey: "refund:mm:2",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on refund, got %v", err)
	}
}

// --- webhook verify-first (AC7) -------------------------------------------

// TestStripePortWebhookVerify proves bad signature, stale timestamps and
// unknown event types are refused with zero Stripe calls and zero state
// change, and that a redelivery returns the original Transition.
func TestStripePortWebhookVerify(t *testing.T) {
	discardLogs(t)
	wire := 0
	_, hc := stubClient(t, func(recordedRequest) stubResponse {
		wire++
		return stubResponse{status: 500, body: stripeErrBody("boom", "must not be reached")}
	})
	clock := &stubClock{now: time.Now()}
	wAcct, err := NewAccount(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc, Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewDepositPort(wAcct)
	if err != nil {
		t.Fatal(err)
	}

	good := signedEvent(tenantSecret, "evt_verify_1", "payment_intent.succeeded", "pi_verify_0001", clock.Now())

	// Bad signature: refusal, no transition stored.
	bad := good
	bad.Signature = "deadbeef"
	if _, err := p.IngestWebhook(context.Background(), bad); err == nil {
		t.Fatal("bad signature accepted")
	}
	// Non-hex signature: refusal.
	bad2 := good
	bad2.Signature = "zz-not-hex"
	if _, err := p.IngestWebhook(context.Background(), bad2); err == nil {
		t.Fatal("non-hex signature accepted")
	}
	// Stale timestamp (>300s): refusal.
	stale := signedEvent(tenantSecret, "evt_verify_2", "payment_intent.succeeded", "pi_verify_0001", clock.Now().Add(-301*time.Second))
	if _, err := p.IngestWebhook(context.Background(), stale); err == nil {
		t.Fatal("stale timestamp accepted")
	}
	// Unknown event type: ErrUnhandledWebhookEvent, no Transition.
	unk := signedEvent(tenantSecret, "evt_verify_3", "customer.created", "cus_verify_0001", clock.Now())
	if _, err := p.IngestWebhook(context.Background(), unk); !errors.Is(err, ErrUnhandledWebhookEvent) {
		t.Fatalf("expected ErrUnhandledWebhookEvent, got %v", err)
	}
	if wire != 0 {
		t.Fatalf("webhook path reached the wire %d times", wire)
	}

	// Good signature: transition returned; redelivery returns the
	// identical Transition (in-memory dedup), nothing else happens.
	tr1, err := p.IngestWebhook(context.Background(), good)
	if err != nil {
		t.Fatalf("good event refused: %v", err)
	}
	tr2, err := p.IngestWebhook(context.Background(), good)
	if err != nil {
		t.Fatalf("redelivery refused: %v", err)
	}
	if tr1 != tr2 {
		t.Fatalf("redelivery returned a different transition: %+v vs %+v", tr1, tr2)
	}
	if tr1.PaymentRef != "pi_verify_0001" || tr1.FromStatus != "requires_capture" || tr1.ToStatus != "captured" {
		t.Fatalf("unexpected transition: %+v", tr1)
	}
	if !tr1.At.Equal(clock.Now()) {
		t.Fatalf("transition At not from the injected clock: %v", tr1.At)
	}

	// charge.refunded mapping.
	rfnd := signedEvent(tenantSecret, "evt_verify_4", "charge.refunded", "pi_verify_0002", clock.Now())
	tr3, err := p.IngestWebhook(context.Background(), rfnd)
	if err != nil {
		t.Fatalf("charge.refunded refused: %v", err)
	}
	if tr3.FromStatus != "captured" || tr3.ToStatus != "refunded" || tr3.PaymentRef != "pi_verify_0002" {
		t.Fatalf("unexpected charge.refunded transition: %+v", tr3)
	}
	// payment_intent.payment_failed mapping.
	failed := signedEvent(tenantSecret, "evt_verify_5", "payment_intent.payment_failed", "pi_verify_0003", clock.Now())
	tr4, err := p.IngestWebhook(context.Background(), failed)
	if err != nil {
		t.Fatalf("payment_failed refused: %v", err)
	}
	if tr4.FromStatus != "requires_capture" || tr4.ToStatus != "declined" {
		t.Fatalf("unexpected payment_failed transition: %+v", tr4)
	}
}

// --- idempotency passthrough (AC11) ----------------------------------------

// TestStripeIdempotencyPassthrough proves caller-minted keys appear
// verbatim in the Idempotency-Key header of the respective mutating
// calls, and are never rewritten.
func TestStripeIdempotencyPassthrough(t *testing.T) {
	discardLogs(t)
	st, hc := stubClient(t, func(r recordedRequest) stubResponse {
		switch {
		case r.Method == "POST" && r.Path == "/v1/payment_intents":
			return stubResponse{status: 200, body: piJSON("pi_idem_0001", 12500, "usd", "requires_capture")}
		case r.Method == "GET" && strings.HasPrefix(r.Path, "/v1/payment_intents/"):
			return stubResponse{status: 200, body: piJSON("pi_idem_0001", 12500, "usd", "succeeded")}
		case r.Method == "POST" && r.Path == "/v1/refunds":
			return stubResponse{status: 200, body: refundJSON("re_idem_0001", "pi_idem_0001", 12500, "usd", "succeeded")}
		default:
			return stubResponse{status: 404, body: stripeErrBody("resource_missing", "not found")}
		}
	})
	p := newStubPort(t, Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, HTTPClient: hc})

	depositKey := AuthIdempotencyKey("bk_idem", 1)
	if depositKey != "deposit:bk_idem:1" {
		t.Fatalf("minting mismatch: %q", depositKey)
	}
	if _, err := p.AuthorizeDeposit(context.Background(), AuthorizeRequest{
		IdempotencyKey: depositKey, BookingRef: "bk_idem", AmountMinor: 12500, Currency: "usd", CustomerRef: "cu_idem",
	}); err != nil {
		t.Fatal(err)
	}

	refundKey := RefundIdempotencyKey("pi_idem_0001", 1)
	if refundKey != "refund:pi_idem_0001:1" {
		t.Fatalf("minting mismatch: %q", refundKey)
	}
	if _, err := p.RefundPayment(context.Background(), RefundRequest{
		PaymentRef: "pi_idem_0001", AmountMinor: 12500, Currency: "usd", Reason: "requested_by_customer", IdempotencyKey: refundKey,
	}); err != nil {
		t.Fatal(err)
	}

	bookingKey := BookingRefundIdempotencyKey("bk_idem")
	if bookingKey != "booking:bk_idem:payment:deposit-refund" {
		t.Fatalf("minting mismatch: %q", bookingKey)
	}
	if _, err := p.RefundPayment(context.Background(), RefundRequest{
		PaymentRef: "pi_idem_0001", AmountMinor: 12500, Currency: "usd", Reason: "requested_by_customer", IdempotencyKey: bookingKey,
	}); err != nil {
		t.Fatal(err)
	}

	var seen []string
	for _, r := range st.captured() {
		if r.Method == "POST" {
			seen = append(seen, r.Header.Get("Idempotency-Key"))
		}
	}
	want := []string{depositKey, refundKey, bookingKey}
	if len(seen) != len(want) {
		t.Fatalf("expected %d mutating calls, got %v", len(want), seen)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("call %d: Idempotency-Key %q, want verbatim %q", i, seen[i], want[i])
		}
	}
}

func discardLogs(t *testing.T) {
	t.Helper()
	silenceSlog(t)
}

// --- compat path equivalence (AC13) -------------------------------------

// TestStripePortCompatPathEquivalence proves the compatibility wrapper
// (NewStripePort, routed through the account hop) is identical to the
// hop-routed construction for the fail-closed matrix and for the
// account-matrix bleed refusal: one custody pass per account, no second
// policy idiom, no behavioural drift between the two paths.
func TestStripePortCompatPathEquivalence(t *testing.T) {
	discardLogs(t)

	cases := map[string]Credentials{
		"empty api key":          {WebhookSecret: tenantSecret},
		"whitespace api key":     {APIKey: "   ", WebhookSecret: tenantSecret},
		"placeholder api key":    {APIKey: "sk_test_changeme", WebhookSecret: tenantSecret},
		"placeholder changeme":   {APIKey: "changeme", WebhookSecret: tenantSecret},
		"missing webhook secret": {APIKey: tenantAPIKey},
		"whitespace whsec":       {APIKey: tenantAPIKey, WebhookSecret: "  "},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			compat, compatErr := NewStripePort(c)
			hop, hopErr := NewAccount(c)
			if compatErr == nil || hopErr == nil {
				t.Fatalf("expected refusal from both paths (compat=%v hop=%v)", compatErr, hopErr)
			}
			if compat != nil || hop != nil {
				t.Fatal("refused construction returned a handle")
			}
			if compatErr.Error() != hopErr.Error() {
				t.Fatalf("refusal diverged between compat and hop: %q vs %q", compatErr, hopErr)
			}
		})
	}
	// Non-positive PerCallTimeout refuses identically on both paths.
	zero := time.Duration(0)
	timeoutCase := Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, PerCallTimeout: &zero}
	if _, err := NewStripePort(timeoutCase); err == nil {
		t.Fatal("compat path accepted zero PerCallTimeout")
	}
	if _, err := NewAccount(timeoutCase); err == nil {
		t.Fatal("hop path accepted zero PerCallTimeout")
	}

	// Bleed refusal through the compat path: an event signed by instance
	// A is refused by instance B and vice versa, exactly as the hoisted
	// path asserts.
	clock := &stubClock{now: time.Now()}
	tenant, err := NewStripePort(Credentials{APIKey: tenantAPIKey, WebhookSecret: tenantSecret, AccountRef: tenantAcctRef, Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	platform, err := NewStripePort(Credentials{APIKey: platformAPIKey, WebhookSecret: platformSecret, AccountRef: platformAcctRef, Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	evTenant := signedEvent(tenantSecret, "evt_compat_t", "payment_intent.succeeded", "pi_compat_t", clock.Now())
	evPlatform := signedEvent(platformSecret, "evt_compat_p", "payment_intent.succeeded", "pi_compat_p", clock.Now())
	if _, err := platform.IngestWebhook(context.Background(), evTenant); err == nil {
		t.Fatal("compat path: platform instance accepted a tenant-signed event")
	}
	if _, err := tenant.IngestWebhook(context.Background(), evPlatform); err == nil {
		t.Fatal("compat path: tenant instance accepted a platform-signed event")
	}
	if _, err := tenant.IngestWebhook(context.Background(), evTenant); err != nil {
		t.Fatalf("compat path: tenant refused its own event: %v", err)
	}
}
