package payments

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

// httpStubError is the test-side classification input. Slice 2 keeps the
// wrapper stripe-go-free; slice 3 wires the seam to the real transport
// and asserts the same policy end-to-end (AC14 with stub transports).
type httpStubError struct {
	status        int // 0 = transport/network failure (no HTTP answer)
	transport     bool
	retryAfter    time.Duration
	hasRetryAfter bool
	msg           string
}

func (e *httpStubError) Error() string {
	if e.transport {
		return "transport: " + e.msg
	}
	return fmt.Sprintf("http %d: %s", e.status, e.msg)
}

var errMismatchStub = errors.New("payments: amount or currency mismatch (stub)")

func stubClassify(err error) (failureClass, time.Duration, bool) {
	var se *httpStubError
	if errors.As(err, &se) {
		if se.transport || se.status == 429 || se.status >= 500 {
			return classFailureUnit, se.retryAfter, se.hasRetryAfter
		}
		return classDeny, 0, false
	}
	// ErrMismatch, ErrCircuitOpen, signature-failure stand-ins and any
	// unknown error: denylist (deny) — never retried, never counted.
	return classDeny, 0, false
}

func testPolicy(t *testing.T, accountRef string, timeout time.Duration, opts ...func(*policyOptions)) *stripeCallPolicy {
	t.Helper()
	p, err := newStripeCallPolicy(accountRef, timeout, stubClassify, opts...)
	if err != nil {
		t.Fatalf("newStripeCallPolicy(%q): %v", accountRef, err)
	}
	return p
}

func silenceSlog(t *testing.T) {
	t.Helper()
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
}

// TestStripePortResilience proves the timeout/retry/breaker policy with
// stubbed attempt errors (wiring to the real transport lands with the
// adapter in this same ticket).
func TestStripePortResilience(t *testing.T) {
	silenceSlog(t)

	t.Run("MaxAttempts3_ThenOneLogicalOutcome", func(t *testing.T) {
		p := testPolicy(t, "acct_test_a", 5*time.Second)
		var wire int32
		err := p.do(context.Background(), "authorize", func(ctx context.Context) error {
			atomic.AddInt32(&wire, 1)
			return &httpStubError{status: 429, msg: "rate limited"}
		})
		type expectErr interface{ Error() string }
		var se *httpStubError
		if !errors.As(err, &se) {
			t.Fatalf("expected the 429 error to surface, got %v", err)
		}
		if got := atomic.LoadInt32(&wire); got != 3 {
			t.Fatalf("expected exactly 3 wire attempts (MaxAttempts=3), got %d", got)
		}
	})

	t.Run("RetryAfterIsVerbatimFloor", func(t *testing.T) {
		p := testPolicy(t, "acct_test_ra", 5*time.Second)
		start := time.Now()
		err := p.do(context.Background(), "authorize", func(ctx context.Context) error {
			return &httpStubError{status: 429, msg: "slow down", retryAfter: 500 * time.Millisecond, hasRetryAfter: true}
		})
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("expected error after exhausting retries")
		}
		if elapsed < 480*time.Millisecond {
			t.Fatalf("Retry-After 500ms not honored as floor; elapsed %v", elapsed)
		}
	})

	t.Run("RetryAfterBelowComputedKeepsComputed", func(t *testing.T) {
		// Classifier reports a 1ms Retry-After hint on every error.
		// The pinned computed schedule (200ms, multiplier 2.0, jitter
		// 0.5) must survive a hint that is below it: no sleep may
		// collapse to the hint.
		p2, err := newStripeCallPolicy("acct_test_ra2", 5*time.Second,
			func(err error) (failureClass, time.Duration, bool) {
				class, _, _ := stubClassify(err)
				return class, time.Millisecond, true
			})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_ = p2.do(context.Background(), "authorize", func(ctx context.Context) error {
			return &httpStubError{status: 500, msg: "server error"}
		})
		elapsed := time.Since(start)
		// Two computed sleeps of at least ~50ms each (jitter lower
		// bound is 0.5 * InitialInterval): a total under 75ms would
		// mean the 1ms hint overrode the computed floor.
		if elapsed < 75*time.Millisecond {
			t.Fatalf("hint below computed collapsed the computed schedule; elapsed %v", elapsed)
		}
	})

	t.Run("DenylistClassesNeverRetried", func(t *testing.T) {
		cases := map[string]error{
			"http400":        &httpStubError{status: 400, msg: "invalid request"},
			"http402":        &httpStubError{status: 402, msg: "payment required"},
			"http404":        &httpStubError{status: 404, msg: "not found"},
			"http4xx_limits": &httpStubError{status: 422, msg: "unprocessable"},
			"err_mismatch":   errMismatchStub,
		}
		for name, attemptErr := range cases {
			t.Run(name, func(t *testing.T) {
				p := testPolicy(t, "acct_test_deny_"+name, 5*time.Second)
				var wire int32
				err := p.do(context.Background(), "refund", func(ctx context.Context) error {
					atomic.AddInt32(&wire, 1)
					return attemptErr
				})
				if err == nil {
					t.Fatal("expected error to surface")
				}
				if got := atomic.LoadInt32(&wire); got != 1 {
					t.Fatalf("denylist class retried: wire attempts = %d", got)
				}
			})
		}
	})

	t.Run("BreakerOpensAfterFiveConsecutiveFailureUnits", func(t *testing.T) {
		p := testPolicy(t, "acct_test_trip", 5*time.Second)
		var wire int32
		fn := func(ctx context.Context) error {
			atomic.AddInt32(&wire, 1)
			return &httpStubError{status: 503, msg: "unavailable"}
		}
		// Call 1: 3 failure units (attempts 1-3).
		_ = p.do(context.Background(), "capture", fn)
		// Call 2: attempt 4 (unit 4), attempt 5 (unit 5 -> trips),
		// attempt 6 refused pre-wire by the open breaker.
		err := p.do(context.Background(), "capture", fn)
		if !errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("expected ErrCircuitOpen on call 2, got %v", err)
		}
		if got := atomic.LoadInt32(&wire); got != 5 {
			t.Fatalf("expected exactly 5 wire attempts before refusal, got %d", got)
		}
		// Call 3: refused pre-wire; zero additional requests.
		err = p.do(context.Background(), "capture", fn)
		if !errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("expected ErrCircuitOpen on call 3, got %v", err)
		}
		if got := atomic.LoadInt32(&wire); got != 5 {
			t.Fatalf("open breaker let a request through: wire attempts = %d", got)
		}
	})

	t.Run("CooldownProbeClosesOnSuccess", func(t *testing.T) {
		p := testPolicy(t, "acct_test_probe", 5*time.Second, withBreakerTiming(10*time.Second, 400*time.Millisecond))
		fail := func(ctx context.Context) error { return &httpStubError{status: 503, msg: "unavailable"} }
		_ = p.do(context.Background(), "authorize", fail)
		_ = p.do(context.Background(), "authorize", fail)
		// 5 units tripped; status open. Sleep past the (shrunk) cooldown.
		time.Sleep(500 * time.Millisecond)
		// The next real call is the probe: success closes the breaker.
		probeRan := false
		err := p.do(context.Background(), "authorize", func(ctx context.Context) error {
			probeRan = true
			return nil
		})
		if err != nil {
			t.Fatalf("probe call failed: %v", err)
		}
		if !probeRan {
			t.Fatal("probe never reached the wire after cooldown")
		}
		// Breaker closed again: failing calls run on the wire.
		var wire int32
		_ = p.do(context.Background(), "authorize", func(ctx context.Context) error {
			atomic.AddInt32(&wire, 1)
			return &httpStubError{status: 503, msg: "unavailable"}
		})
		if atomic.LoadInt32(&wire) == 0 {
			t.Fatal("breaker did not close after successful probe")
		}
	})

	t.Run("FailedProbeReopens", func(t *testing.T) {
		p := testPolicy(t, "acct_test_probe2", 5*time.Second, withBreakerTiming(10*time.Second, 400*time.Millisecond))
		fail := func(ctx context.Context) error { return &httpStubError{status: 503, msg: "unavailable"} }
		_ = p.do(context.Background(), "authorize", fail)
		_ = p.do(context.Background(), "authorize", fail)
		time.Sleep(500 * time.Millisecond)
		// Probe fails: breaker reopens immediately.
		err := p.do(context.Background(), "authorize", fail)
		if err == nil {
			t.Fatal("expected probe failure")
		}
		probeWire := atomic.Int32{}
		_ = p.do(context.Background(), "authorize", func(ctx context.Context) error {
			probeWire.Add(1)
			return nil
		})
		if probeWire.Load() != 0 {
			t.Fatal("breaker did not reopen after failed probe")
		}
	})

	t.Run("PerInstanceIsolation", func(t *testing.T) {
		tenant := testPolicy(t, "acct_tenant", 5*time.Second)
		platform := testPolicy(t, "acct_platform", 5*time.Second)
		fail := func(ctx context.Context) error { return &httpStubError{status: 503, msg: "unavailable"} }
		_ = tenant.do(context.Background(), "authorize", fail)
		_ = tenant.do(context.Background(), "authorize", fail)
		var platformWire int32
		err := platform.do(context.Background(), "authorize", func(ctx context.Context) error {
			atomic.AddInt32(&platformWire, 1)
			return nil
		})
		if err != nil {
			t.Fatalf("platform instance refused while tenant instance tripped: %v", err)
		}
		if atomic.LoadInt32(&platformWire) != 1 {
			t.Fatalf("platform instance did not run after tenant trip, wire=%d", platformWire)
		}
	})

	t.Run("FourHundredRunNeverOpensBreaker", func(t *testing.T) {
		p := testPolicy(t, "acct_test_4xx", 5*time.Second)
		var wire int32
		for i := 0; i < 8; i++ {
			_ = p.do(context.Background(), "authorize", func(ctx context.Context) error {
				atomic.AddInt32(&wire, 1)
				return &httpStubError{status: 400, msg: "invalid request"}
			})
		}
		if got := atomic.LoadInt32(&wire); got != 8 {
			t.Fatalf("4xx run reached the breaker refusal: wire=%d", got)
		}
	})

	t.Run("ConstructionDefaultsAndRefusals", func(t *testing.T) {
		if defaultPerCallTimeout != 10*time.Second {
			t.Fatalf("defaultPerCallTimeout = %v, want 10s", defaultPerCallTimeout)
		}
		if _, err := newStripeCallPolicy("acct_test_z", 0, stubClassify); err == nil {
			t.Fatal("zero timeout must be refused at construction")
		}
		if _, err := newStripeCallPolicy("acct_test_z", -time.Second, stubClassify); err == nil {
			t.Fatal("negative timeout must be refused at construction")
		}
		p, err := newStripeCallPolicy("", 10*time.Second, stubClassify)
		if err != nil {
			t.Fatalf("empty account_ref must normalize, not fail: %v", err)
		}
		if p.accountRef != "unknown" {
			t.Fatalf("accountRef = %q, want %q", p.accountRef, "unknown")
		}
	})

	t.Run("AttemptUnitsCountMixedFailureClasses", func(t *testing.T) {
		p := testPolicy(t, "acct_test_mixed", 5*time.Second)
		seq := []error{
			&httpStubError{status: 429, msg: "rate limited"},
			&httpStubError{status: 500, msg: "server error"},
			&httpStubError{transport: true, msg: "connection reset"},
			&httpStubError{status: 503, msg: "unavailable"},
			&httpStubError{status: 429, msg: "rate limited"},
		}
		var i int32
		_ = p.do(context.Background(), "capture", func(ctx context.Context) error {
			n := atomic.AddInt32(&i, 1)
			return seq[n-1]
		})
		// 3 attempts consumed in call 1; units 1-3 registered.
		// Two more calls must complete the 5-unit trip on the wire.
		_ = p.do(context.Background(), "capture", func(ctx context.Context) error {
			return &httpStubError{status: 500, msg: "server error"}
		})
		err := p.do(context.Background(), "capture", func(ctx context.Context) error {
			return &httpStubError{status: 500, msg: "server error"}
		})
		if !errors.Is(err, ErrCircuitOpen) {
			t.Fatalf("expected breaker open after 5 mixed failure units, got %v", err)
		}
	})
}
