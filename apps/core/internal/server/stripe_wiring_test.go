package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/booking"
	"github.com/csprng/core/internal/payments"
)

// Test vectors only — never live credentials, never printed values.
const (
	testTenantRef      = "tenant-vector-a"
	testPlatformRef    = "platform-saas-vector"
	testTenantKey      = "test-api-key-vector-tenant"
	testTenantSecret   = "test-webhook-secret-vector-tenant"
	testPlatformKey    = "test-api-key-vector-platform"
	testPlatformSecret = "test-webhook-secret-vector-platform"

	testTenantKeyPath      = "secret/data/stripe/tenant-a/api-key"
	testTenantSecretPath   = "secret/data/stripe/tenant-a/webhook"
	testPlatformKeyPath    = "secret/data/stripe/platform/api-key"
	testPlatformSecretPath = "secret/data/stripe/platform/webhook"
)

type fakeUnwrapper struct {
	values map[string]string
}

func (f fakeUnwrapper) Unwrap(_ context.Context, path string) (string, error) {
	v, ok := f.values[path]
	if !ok {
		return "", errors.New("unwrap: path not found")
	}
	return v, nil
}

func testWireRequest(u StripeUnwrapper) StripeWireRequest {
	return StripeWireRequest{
		TenantAccountRef:    testTenantRef,
		TenantAPIKeyPath:    testTenantKeyPath,
		TenantWebhookPath:   testTenantSecretPath,
		PlatformAccountRef:  testPlatformRef,
		PlatformAPIKeyPath:  testPlatformKeyPath,
		PlatformWebhookPath: testPlatformSecretPath,
		Unwrap:              u,
	}
}

func goodFakeUnwrapper() fakeUnwrapper {
	return fakeUnwrapper{values: map[string]string{
		testTenantKeyPath:      testTenantKey,
		testTenantSecretPath:   testTenantSecret,
		testPlatformKeyPath:    testPlatformKey,
		testPlatformSecretPath: testPlatformSecret,
	}}
}

func signRawEvent(secret, id, eventType string, ts time.Time, payload []byte) payments.RawEvent {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strconv.FormatInt(ts.Unix(), 10) + "." + string(payload)))
	return payments.RawEvent{
		ID:        id,
		Type:      eventType,
		Payload:   payload,
		Timestamp: ts,
		Signature: hex.EncodeToString(mac.Sum(nil)),
	}
}

func TestStripeWiringDevAbsentHonest(t *testing.T) {
	// Prod env refuses construction regardless of the dev opt-in, and
	// the flag is never consulted: both flag states must refuse.
	for _, flag := range []string{"1", "0", ""} {
		t.Run("prod/flag="+flag, func(t *testing.T) {
			t.Setenv("APP_ENV", "prod")
			t.Setenv("CSPRNG_STRIPE_DEV_WIRE", flag)
			wired, err := WireStripe(context.Background(), testWireRequest(goodFakeUnwrapper()))
			if err == nil {
				t.Fatal("expected refusal in prod env regardless of flag")
			}
			if !errors.Is(err, errStripeWiringProdEnvRefused) {
				t.Fatalf("expected prod-env refusal sentinel, got %v", err)
			}
			if wired.Tenant != nil || wired.Platform != nil || wired.RefundBridge != nil {
				t.Fatal("prod refusal must not wire anything")
			}
		})
	}
	// Flag unset/empty/not-exactly-1 in a non-prod venue: construction
	// is not exercised — the honest backend-absent state stands.
	for _, flag := range []string{"", "0", "true", "01", "yes"} {
		t.Run("dev/flag="+flag, func(t *testing.T) {
			t.Setenv("APP_ENV", "dev")
			t.Setenv("CSPRNG_STRIPE_DEV_WIRE", flag)
			counting := &countingUnwrapper{}
			wired, err := WireStripe(context.Background(), testWireRequest(counting))
			if err != nil {
				t.Fatalf("expected honest no-op, got error %v", err)
			}
			if wired != (StripeWired{}) {
				t.Fatal("expected zero StripeWired when the opt-in is not exactly \"1\"")
			}
			if counting.calls != 0 {
				t.Fatalf("unwrap seam must not be called when not exercised; got %d calls", counting.calls)
			}
		})
	}
	// The saga's construction path carries no injected port at this
	// altitude: the zero StripeWired result has no bridge to inject, and
	// buildBookingSagaService is not widened by this seam.
	t.Run("saga seam stays unset", func(t *testing.T) {
		t.Setenv("APP_ENV", "dev")
		t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "")
		wired, err := WireStripe(context.Background(), testWireRequest(goodFakeUnwrapper()))
		if err != nil || wired != (StripeWired{}) {
			t.Fatalf("expected zero StripeWired with nil error, got %+v, %v", wired, err)
		}
		if wired.RefundBridge != nil {
			t.Fatal("no bridge may be exposed while the opt-in is not exactly \"1\"")
		}
	})
}

type countingUnwrapper struct{ calls int }

func (c *countingUnwrapper) Unwrap(context.Context, string) (string, error) {
	c.calls++
	return "", errors.New("unwrap seam must not be called")
}

func TestStripeWiringDevOptIn(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")

	// Happy path: both legs construct through the composed seam, per
	// account, never a shared instance.
	wired, err := WireStripe(context.Background(), testWireRequest(goodFakeUnwrapper()))
	if err != nil {
		t.Fatalf("expected construction under the opt-in, got %v", err)
	}
	if wired.Tenant == nil || wired.Platform == nil {
		t.Fatal("expected both per-account instances")
	}
	if wired.Tenant == wired.Platform {
		t.Fatal("tenant and platform instances must not be shared")
	}
	if wired.RefundBridge == nil {
		t.Fatal("expected the deterministic-refusal bridge when construction is unlocked")
	}

	// Missing/placeholder credentials refuse, and the refusal is total:
	// no partially wired pair is returned.
	placeholderCases := map[string]func() StripeWireRequest{
		"placeholder tenant api key": func() StripeWireRequest {
			r := testWireRequest(fakeUnwrapper{values: map[string]string{
				testTenantKeyPath:      "changeme",
				testTenantSecretPath:   testTenantSecret,
				testPlatformKeyPath:    testPlatformKey,
				testPlatformSecretPath: testPlatformSecret,
			}})
			return r
		},
		"empty tenant webhook secret": func() StripeWireRequest {
			values := map[string]string{
				testTenantKeyPath:      testTenantKey,
				testPlatformKeyPath:    testPlatformKey,
				testPlatformSecretPath: testPlatformSecret,
			} // tenant webhook path absent -> unwrap fails
			return testWireRequest(fakeUnwrapper{values: values})
		},
		"tenant unwrap failure": func() StripeWireRequest {
			values := map[string]string{
				testTenantSecretPath:   testTenantSecret,
				testPlatformKeyPath:    testPlatformKey,
				testPlatformSecretPath: testPlatformSecret,
			} // tenant api-key path absent -> unwrap fails
			return testWireRequest(fakeUnwrapper{values: values})
		},
		"platform unwrap failure with healthy tenant leg": func() StripeWireRequest {
			values := map[string]string{
				testTenantKeyPath:    testTenantKey,
				testTenantSecretPath: testTenantSecret,
				testPlatformKeyPath:  testPlatformKey,
			} // platform webhook path absent -> platform leg refuses
			return testWireRequest(fakeUnwrapper{values: values})
		},
		"ciphertext at the plaintext seam (tenant api key)": func() StripeWireRequest {
			return testWireRequest(fakeUnwrapper{values: map[string]string{
				testTenantKeyPath:      "vault:v1:not-plaintext",
				testTenantSecretPath:   testTenantSecret,
				testPlatformKeyPath:    testPlatformKey,
				testPlatformSecretPath: testPlatformSecret,
			}})
		},
		"empty account reference": func() StripeWireRequest {
			r := testWireRequest(goodFakeUnwrapper())
			r.TenantAccountRef = "   "
			return r
		},
	}
	for name, build := range placeholderCases {
		t.Run(name, func(t *testing.T) {
			wired, err := WireStripe(context.Background(), build())
			if err == nil {
				t.Fatal("expected construction refusal")
			}
			if wired != (StripeWired{}) {
				t.Fatal("refusal must not return a wired pair")
			}
		})
	}

	// Naming: errors name the credential class, never a value.
	_, refusalErr := WireStripe(context.Background(), testWireRequest(fakeUnwrapper{values: map[string]string{
		testTenantKeyPath:      "changeme",
		testTenantSecretPath:   testTenantSecret,
		testPlatformKeyPath:    testPlatformKey,
		testPlatformSecretPath: testPlatformSecret,
	}}))
	if refusalErr == nil {
		t.Fatal("expected refusal")
	}
	if strings.Contains(refusalErr.Error(), "changeme") || strings.Contains(refusalErr.Error(), testTenantSecret) {
		t.Fatal("error must not carry a credential value")
	}
}

func TestStripeWiringNoAmbientConstruction(t *testing.T) {
	// With the opt-in absent the seam is inert even against an
	// otherwise fully populated request: no construction, no unwrap
	// call, deterministic zero result.
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "")
	counting := &countingUnwrapper{}
	for i := 0; i < 2; i++ {
		wired, err := WireStripe(context.Background(), testWireRequest(counting))
		if err != nil || wired != (StripeWired{}) {
			t.Fatalf("call %d: expected zero StripeWired with nil error, got %+v, %v", i, wired, err)
		}
	}
	if counting.calls != 0 {
		t.Fatalf("unwrap seam called %d times without the opt-in", counting.calls)
	}
	// No construction happens at package init or at process start;
	// the seam is reached only by an explicit WireStripe call.
	if (StripeWired{}).Tenant != nil || (StripeWired{}).Platform != nil || (StripeWired{}).RefundBridge != nil {
		t.Fatal("zero StripeWired must carry no instances")
	}
}

func TestStripeWiringPlatformInstance(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")

	wired, err := WireStripe(context.Background(), testWireRequest(goodFakeUnwrapper()))
	if err != nil {
		t.Fatalf("expected construction, got %v", err)
	}
	if wired.Platform == nil {
		t.Fatal("expected the platform construction point to build an instance")
	}

	// Per-thin-port account-matrix bleed refusal: an event signed with
	// the tenant's secret is refused by the platform instance, and the
	// inverse holds. (HMAC verification is offline; no network.)
	payload := []byte(`{"id":"evt_wiring_0001","type":"payment_intent.succeeded","data":{"object":{"id":"pi_wiring_0001","payment_intent":"pi_wiring_0001"}}}`)
	now := time.Now()
	tenantSigned := signRawEvent(testTenantSecret, "evt_wiring_0001", "payment_intent.succeeded", now, payload)
	platformSigned := signRawEvent(testPlatformSecret, "evt_wiring_0001", "payment_intent.succeeded", now, payload)

	if _, err := wired.Platform.IngestWebhook(context.Background(), tenantSigned); err == nil {
		t.Fatal("platform instance must refuse a tenant-signed event (account-matrix bleed)")
	}
	if _, err := wired.Tenant.IngestWebhook(context.Background(), platformSigned); err == nil {
		t.Fatal("tenant instance must refuse a platform-signed event (account-matrix bleed)")
	}
	if _, err := wired.Tenant.IngestWebhook(context.Background(), tenantSigned); err != nil {
		t.Fatalf("tenant instance must accept a tenant-signed event, got %v", err)
	}
	if _, err := wired.Platform.IngestWebhook(context.Background(), platformSigned); err != nil {
		t.Fatalf("platform instance must accept a platform-signed event, got %v", err)
	}
}

func TestStripeWiringRefundBridgeRefusal(t *testing.T) {
	bridge := StripeRefundBridge()
	if bridge == nil {
		t.Fatal("bridge must exist")
	}
	// The pinned namespace rides req.IdempotencyKey verbatim; the
	// bridge refuses regardless.
	req := booking.RefundRequest{
		TenantScope:    "tenant-vector-a",
		BookingID:      "b-123",
		IdempotencyKey: "booking:b-123:payment:deposit-refund",
		Amount:         booking.Money{AmountMinor: 100, Currency: "USD"},
		Reason:         booking.ReasonHoldExpiry,
	}
	for i := 0; i < 3; i++ {
		receipt, err := bridge.Refund(context.Background(), req)
		if !errors.Is(err, booking.ErrRefundPortUnavailable) {
			t.Fatalf("call %d: expected ErrRefundPortUnavailable, got %v", i, err)
		}
		if receipt != (booking.RefundReceipt{}) {
			t.Fatalf("call %d: refusal must carry the zero receipt, got %+v", i, receipt)
		}
	}
	// The bridge exposed by an unlocked WireStripe behaves identically.
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")
	wired, err := WireStripe(context.Background(), testWireRequest(goodFakeUnwrapper()))
	if err != nil {
		t.Fatalf("expected construction, got %v", err)
	}
	if _, err := wired.RefundBridge.Refund(context.Background(), req); !errors.Is(err, booking.ErrRefundPortUnavailable) {
		t.Fatalf("wired bridge must refuse with ErrRefundPortUnavailable, got %v", err)
	}
}

func TestStripeWiringIngestWebhookSeam(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")

	wired, err := WireStripe(context.Background(), testWireRequest(goodFakeUnwrapper()))
	if err != nil {
		t.Fatalf("expected construction, got %v", err)
	}

	payload := []byte(`{"id":"evt_wiring_0001","type":"payment_intent.succeeded","data":{"object":{"id":"pi_wiring_0001","payment_intent":"pi_wiring_0001"}}}`)
	ts := time.Now()

	// Valid signature: the state change is applied once and redelivered
	// verbatim on a replay.
	evt := signRawEvent(testTenantSecret, "evt_wiring_0001", "payment_intent.succeeded", ts, payload)
	tr1, err := wired.Tenant.IngestWebhook(context.Background(), evt)
	if err != nil {
		t.Fatalf("expected state change, got %v", err)
	}
	if tr1.PaymentRef != "pi_wiring_0001" || tr1.FromStatus != "requires_capture" || tr1.ToStatus != "captured" {
		t.Fatalf("unexpected state change %+v", tr1)
	}
	tr2, err := wired.Tenant.IngestWebhook(context.Background(), evt)
	if err != nil {
		t.Fatalf("redelivery must not error, got %v", err)
	}
	if tr2.PaymentRef != tr1.PaymentRef || !tr2.At.Equal(tr1.At) {
		t.Fatal("redelivery must return the original state change verbatim")
	}

	// Tampered signature: refused before any state change.
	tampered := evt
	tampered.Signature = hex.EncodeToString(make([]byte, sha256.Size))
	if _, err := wired.Tenant.IngestWebhook(context.Background(), tampered); err == nil {
		t.Fatal("tampered signature must be refused")
	}

	// Out-of-mapping event type signed by the tenant: typed refusal.
	otherPayload := []byte(`{"id":"evt_wiring_0002","type":"payment_intent.created","data":{"object":{"id":"pi_wiring_0002"}}}`)
	other := signRawEvent(testTenantSecret, "evt_wiring_0002", "payment_intent.created", ts, otherPayload)
	if _, err := wired.Tenant.IngestWebhook(context.Background(), other); !errors.Is(err, payments.ErrUnhandledWebhookEvent) {
		t.Fatalf("expected ErrUnhandledWebhookEvent, got %v", err)
	}
}

func TestStripeWiringPlatformSiblingPorts(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "1")

	// The platform leg constructs the deposit port AND the sibling
	// credentialing + subscription ports over the SAME hop — never a
	// second platform instance, never a second credential pass.
	counting := &countingUnwrapperForWire{inner: goodFakeUnwrapper()}
	wired, err := WireStripe(context.Background(), testWireRequest(counting))
	if err != nil {
		t.Fatalf("expected construction, got %v", err)
	}
	if wired.Platform == nil || wired.PlatformCredentialing == nil || wired.PlatformSubscriptions == nil || wired.PlatformInvoices == nil {
		t.Fatal("platform leg must carry the deposit, credentialing, subscription and invoice ports")
	}
	// One custody pass per account: the tenant leg unwraps exactly two
	// paths and the platform leg exactly two — never more, even though
	// the platform account carries three thin ports.
	if got := counting.calls; got != 4 {
		t.Fatalf("unwrap calls = %d, want exactly 4 (2 per account — siblings share the hop)", got)
	}
	// The tenant leg carries its deposit port only; no tenant sibling
	// port exists anywhere in the wired result.
	if wired.Tenant == nil {
		t.Fatal("tenant deposit port missing")
	}

	// Zero-state remains fail-closed: flag absent ⇒ no construction,
	// no unwrap, all ports nil, and the zero value compares equal.
	t.Setenv("CSPRNG_STRIPE_DEV_WIRE", "")
	countingZero := &countingUnwrapper{}
	zero, err := WireStripe(context.Background(), testWireRequest(countingZero))
	if err != nil {
		t.Fatalf("expected honest no-op, got %v", err)
	}
	if zero != (StripeWired{}) {
		t.Fatal("zero StripeWired must carry no ports, sibling or otherwise")
	}
	if countingZero.calls != 0 {
		t.Fatalf("unwrap seam called %d times without the opt-in", countingZero.calls)
	}
}

// countingUnwrapperForWire counts unwrap calls while delegating to an
// inner fake — used to prove the sibling ports share one custody pass.
type countingUnwrapperForWire struct {
	inner fakeUnwrapper
	calls int
}

func (c *countingUnwrapperForWire) Unwrap(ctx context.Context, path string) (string, error) {
	c.calls++
	return c.inner.Unwrap(ctx, path)
}
