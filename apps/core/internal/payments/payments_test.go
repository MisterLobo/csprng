//go:build devfake

package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var validPAN = "4111111111111111"

func testFake() (*DevFake, *FakeClock) {
	clock := NewFakeClock(time.Now())
	return NewDevFake(clock, []byte("test-secret")), clock
}

func sign(secret []byte, ts time.Time, payload []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strconv.FormatInt(ts.Unix(), 10) + "." + string(payload)))
	return hex.EncodeToString(mac.Sum(nil))
}

var _ PaymentPort = (*DevFake)(nil)

func TestPaymentPort(t *testing.T) {
	f, _ := testFake()
	ctx := context.Background()
	// All five methods exist with the committed signatures (compile-time
	// assertion plus a lifecycle smoke).
	auth, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b1", 1), BookingRef: "fake:success:b1", AmountMinor: 1000, Currency: "USD", CustomerRef: "cust1"})
	if err != nil {
		t.Fatal(err)
	}
	if auth.PaymentRef == "" || auth.Status == "" {
		t.Fatal("empty authorize result")
	}
	capRes, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: auth.PaymentRef, AmountMinor: 1000, Currency: "USD", IdempotencyKey: "cap1"})
	if err != nil {
		t.Fatal(err)
	}
	if capRes.Status != "captured" {
		t.Fatalf("capture status = %q", capRes.Status)
	}
	st, err := f.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != "captured" {
		t.Fatalf("status = %q", st.Status)
	}
	ref, err := f.RefundPayment(ctx, RefundRequest{PaymentRef: auth.PaymentRef, AmountMinor: 1000, Currency: "USD", Reason: "guest cancelled", IdempotencyKey: RefundIdempotencyKey(auth.PaymentRef, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if ref.RefundRef == "" || ref.Status != "refunded" {
		t.Fatalf("refund = %+v", ref)
	}
	payload := []byte(fmt.Sprintf(`{"payment_ref":%q,"to_status":"captured"}`, auth.PaymentRef))
	ts := time.Now()
	evt := RawEvent{ID: "evt1", Type: "payment.captured", Payload: payload, Timestamp: ts, Signature: sign([]byte("test-secret"), ts, payload)}
	tr, err := f.IngestWebhook(ctx, evt)
	if err != nil {
		t.Fatal(err)
	}
	if tr.ToStatus != "captured" {
		t.Fatalf("transition = %+v", tr)
	}
	// Idempotency key formats.
	if got := AuthIdempotencyKey("b1", 2); got != "deposit:b1:2" {
		t.Fatalf("auth key = %q", got)
	}
	if got := RefundIdempotencyKey("fake_pi_000001", 1); got != "refund:fake_pi_000001:1" {
		t.Fatalf("refund key = %q", got)
	}
	if got := BookingRefundIdempotencyKey("b1"); got != "booking:b1:payment:deposit-refund" {
		t.Fatalf("booking refund key = %q", got)
	}
}

func TestWebhookVerifyFirst(t *testing.T) {
	f, _ := testFake()
	ctx := context.Background()
	auth, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b2", 1), BookingRef: "fake:success:b2", AmountMinor: 500, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(fmt.Sprintf(`{"payment_ref":%q,"to_status":"captured"}`, auth.PaymentRef))
	ts := time.Now()
	bad := RawEvent{ID: "evt_bad", Type: "payment.captured", Payload: payload, Timestamp: ts, Signature: "deadbeef"}
	if _, err := f.IngestWebhook(ctx, bad); err == nil {
		t.Fatal("bad signature accepted")
	}
	st, err := f.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != "requires_capture" {
		t.Fatalf("state mutated on bad signature: %q", st.Status)
	}
	// Stale timestamp also refuses without mutation.
	stale := RawEvent{ID: "evt_stale", Type: "payment.captured", Payload: payload, Timestamp: ts.Add(-time.Hour), Signature: sign([]byte("test-secret"), ts.Add(-time.Hour), payload)}
	if _, err := f.IngestWebhook(ctx, stale); err == nil {
		t.Fatal("stale event accepted")
	}
	st, _ = f.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if st.Status != "requires_capture" {
		t.Fatalf("state mutated on stale event: %q", st.Status)
	}
}

func TestDevFakeDeterministic(t *testing.T) {
	run := func(t *testing.T) (string, string) {
		f, _ := testFake()
		ctx := context.Background()
		auth, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b3", 1), BookingRef: "fake:success:b3", AmountMinor: 700, Currency: "USD"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(auth.PaymentRef, "fake_") {
			t.Fatalf("ref lacks fake_ prefix: %q", auth.PaymentRef)
		}
		capRes, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: auth.PaymentRef, AmountMinor: 700, Currency: "USD"})
		if err != nil {
			t.Fatal(err)
		}
		return auth.PaymentRef, capRes.Status
	}
	ref1, st1 := run(t)
	ref2, st2 := run(t)
	if ref1 != ref2 || st1 != st2 {
		t.Fatalf("non-deterministic: %s/%s vs %s/%s", ref1, st1, ref2, st2)
	}
}

func TestFakeClockAdvance(t *testing.T) {
	f, clock := testFake()
	ctx := context.Background()
	auth, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b4", 1), BookingRef: "fake:delayed:b4", AmountMinor: 900, Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if auth.Status != "pending" {
		t.Fatalf("delayed status = %q", auth.Status)
	}
	if _, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: auth.PaymentRef, AmountMinor: 900, Currency: "USD"}); err == nil {
		t.Fatal("capture before delay accepted")
	}
	clock.Advance(24*time.Hour + time.Second)
	st, err := f.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != "requires_capture" {
		t.Fatalf("after advance status = %q", st.Status)
	}
	if _, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: auth.PaymentRef, AmountMinor: 900, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
}

func TestSelection(t *testing.T) {
	clock := NewFakeClock(time.Now())
	// devfake in prod refuses with the exact substring.
	_, err := NewPortWithOptions("devfake", "prod", clock, nil)
	if err == nil || !strings.Contains(err.Error(), "not allowed when APP_ENV=prod") {
		t.Fatalf("prod+devfake error = %v", err)
	}
	// Missing backend refuses.
	if _, err := NewPortWithOptions("", "dev", clock, nil); err == nil {
		t.Fatal("missing backend accepted")
	}
	// Unknown backend refuses.
	if _, err := NewPortWithOptions("bogus", "dev", clock, nil); err == nil {
		t.Fatal("unknown backend accepted")
	}
	// NewPort reads env and returns a usable devfake.
	t.Setenv("PAYMENTS_BACKEND", "devfake")
	t.Setenv("APP_ENV", "dev")
	if _, err := NewPort(); err != nil {
		t.Fatalf("NewPort env devfake: %v", err)
	}
	t.Setenv("PAYMENTS_BACKEND", "devfake")
	t.Setenv("APP_ENV", "prod")
	if _, err := NewPort(); !strings.Contains(fmt.Sprint(err), "not allowed when APP_ENV=prod") {
		t.Fatalf("NewPort prod error = %v", err)
	}
	if WallClock().Now().IsZero() {
		t.Fatal("wall clock zero")
	}
	WallClock().Advance(time.Second)
	// devfake in non-prod works.
	port, err := NewPortWithOptions("devfake", "dev", clock, nil)
	if err != nil {
		t.Fatal(err)
	}
	if port == nil {
		t.Fatal("nil port")
	}
}

func TestContract(t *testing.T) {
	f, _ := testFake()
	ctx := context.Background()
	auth, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b5", 1), BookingRef: "fake:success:b5", AmountMinor: 1200, Currency: "USD", CustomerRef: "cust5"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(auth.PaymentRef, "fake_") {
		t.Fatalf("fake artifact lacks fake_ prefix: %q", auth.PaymentRef)
	}
	capRes, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: auth.PaymentRef, AmountMinor: 1200, Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(capRes.PaymentRef, "fake_") {
		t.Fatalf("capture ref lacks fake_ prefix: %q", capRes.PaymentRef)
	}
	st, err := f.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != "captured" {
		t.Fatalf("contract status = %q", st.Status)
	}
	// Decline path.
	decl, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b6", 1), BookingRef: "fake:decline:b6", AmountMinor: 100, Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if decl.Status != "declined" || !strings.HasPrefix(decl.PaymentRef, "fake_") {
		t.Fatalf("decline = %+v", decl)
	}
	if _, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: decl.PaymentRef, AmountMinor: 100, Currency: "USD"}); err == nil {
		t.Fatal("capture of declined payment accepted")
	}
	// Dispute scenario authorizes to requires_capture.
	disp, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b7", 1), BookingRef: "fake:dispute:b7", AmountMinor: 100, Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if disp.Status != "requires_capture" {
		t.Fatalf("dispute authorize = %+v", disp)
	}
}

func TestDedup(t *testing.T) {
	f, _ := testFake()
	ctx := context.Background()
	auth, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b8", 1), BookingRef: "fake:success:b8", AmountMinor: 300, Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(fmt.Sprintf(`{"payment_ref":%q,"to_status":"captured"}`, auth.PaymentRef))
	ts := time.Now()
	evt := RawEvent{ID: "evt_dup", Type: "payment.captured", Payload: payload, Timestamp: ts, Signature: sign([]byte("test-secret"), ts, payload)}
	tr1, err := f.IngestWebhook(ctx, evt)
	if err != nil {
		t.Fatal(err)
	}
	tr2, err := f.IngestWebhook(ctx, evt)
	if err != nil {
		t.Fatal(err)
	}
	if tr1 != tr2 {
		t.Fatalf("dedup transitions differ: %+v vs %+v", tr1, tr2)
	}
	st, _ := f.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if st.Status != "captured" {
		t.Fatalf("dedup status = %q", st.Status)
	}
}

func TestMismatch(t *testing.T) {
	f, _ := testFake()
	ctx := context.Background()
	auth, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b9", 1), BookingRef: "fake:success:b9", AmountMinor: 800, Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: auth.PaymentRef, AmountMinor: 801, Currency: "USD"}); err == nil {
		t.Fatal("amount mismatch capture accepted")
	}
	if _, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: auth.PaymentRef, AmountMinor: 800, Currency: "EUR"}); err == nil {
		t.Fatal("currency mismatch capture accepted")
	}
	st, _ := f.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if st.Status != "requires_capture" {
		t.Fatalf("mismatch mutated state: %q", st.Status)
	}
	if _, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: auth.PaymentRef, AmountMinor: 800, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.RefundPayment(ctx, RefundRequest{PaymentRef: auth.PaymentRef, AmountMinor: 1, Currency: "USD"}); err == nil {
		t.Fatal("amount mismatch refund accepted")
	}
	if _, err := f.RefundPayment(ctx, RefundRequest{PaymentRef: auth.PaymentRef, AmountMinor: 800, Currency: "JPY"}); err == nil {
		t.Fatal("currency mismatch refund accepted")
	}
	st, _ = f.Status(ctx, StatusRequest{PaymentRef: auth.PaymentRef})
	if st.Status != "captured" {
		t.Fatalf("refund mismatch mutated state: %q", st.Status)
	}
}

func panRun(s string) bool {
	return regexp.MustCompile(`\d{13,19}`).MatchString(s)
}

func TestDenyPAN(t *testing.T) {
	f, _ := testFake()
	ctx := context.Background()
	pan := validPAN
	if _, err := f.AuthorizeDeposit(ctx, AuthorizeRequest{IdempotencyKey: AuthIdempotencyKey("b10", 1), BookingRef: "fake:success:b10", AmountMinor: 100, Currency: "USD", CustomerRef: pan}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("authorize PAN error = %v", err)
	}
	if _, err := f.CaptureDeposit(ctx, CaptureRequest{PaymentRef: pan}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("capture PAN error = %v", err)
	}
	if _, err := f.RefundPayment(ctx, RefundRequest{PaymentRef: pan}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("refund PAN error = %v", err)
	}
	if _, err := f.Status(ctx, StatusRequest{PaymentRef: pan}); !errors.Is(err, ErrPANRejected) {
		t.Fatalf("status PAN error = %v", err)
	}
	payload := []byte(pan)
	ts := time.Now()
	evt := RawEvent{ID: "evt_pan", Type: "x", Payload: payload, Timestamp: ts, Signature: sign([]byte("test-secret"), ts, payload)}
	_, err := f.IngestWebhook(ctx, evt)
	if !errors.Is(err, ErrPANRejected) {
		t.Fatalf("webhook PAN error = %v", err)
	}
	if panRun(err.Error()) {
		t.Fatalf("error echoes PAN: %q", err.Error())
	}
	// Also assert the helper's error carries no digit run.
	if err := RejectPAN(pan); err == nil || panRun(err.Error()) {
		t.Fatalf("helper leak: %v", err)
	}
}
