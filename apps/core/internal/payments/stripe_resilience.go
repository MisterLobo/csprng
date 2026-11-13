package payments

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	gobreaker "github.com/sony/gobreaker/v2"

	"github.com/csprng/core/internal/resilience"
)

// defaultPerCallTimeout is the closed constant applied when
// Credentials.PerCallTimeout is nil (10s). The zero value is refused at
// construction; a non-positive caller value never reaches this constant.
const defaultPerCallTimeout = 10 * time.Second

// ErrCircuitOpen is returned when the per-instance circuit breaker is
// open: the call was refused before any request reached Stripe. It is
// never mapped to a success vocabulary (declined/captured/refunded) and
// is never retried.
var ErrCircuitOpen = errors.New("payments: stripe circuit open: request refused before wire")

// failureClass is the closed classification the resilience policy applies
// to one failed HTTP attempt.
type failureClass uint8

const (
	// classDeny marks denylist-class errors: 4xx semantics, signature
	// failure, PAN-class entry, ErrMismatch, ErrCircuitOpen. Never
	// retried, never counted by the breaker.
	classDeny failureClass = iota
	// classFailureUnit marks transport/network failures, HTTP 429 and
	// HTTP 5xx. Retryable, and counted as one breaker failure unit per
	// attempt.
	classFailureUnit
)

// classifyFunc classifies the error produced by one HTTP attempt. It is
// also the carrier for a Retry-After hint extracted from a response
// (e.g. Stripe's Retry-After header), when one was present.
type classifyFunc func(err error) (class failureClass, retryAfter time.Duration, hasRetryAfter bool)

// stripeCallPolicy is the per-StripePort resilience policy: per-call
// timeout, bounded jittered retry, and a per-instance circuit breaker.
// It is built once at construction and shared by every call the port
// makes; instances never share policy state.
type stripeCallPolicy struct {
	accountRef string
	timeout    time.Duration
	classify   classifyFunc
	breaker    *resilience.Breaker[struct{}]
	retry      resilience.RetryConfig
}

type policyOptions struct {
	breakerInterval time.Duration
	breakerTimeout  time.Duration
}

// withBreakerTiming shrinks the breaker Interval/Timeout; used by tests
// to exercise the 30s cooldown without waiting. Production always uses
// the pinned 10s/30s defaults (see newStripeCallPolicy).
func withBreakerTiming(interval, timeout time.Duration) func(*policyOptions) {
	return func(o *policyOptions) {
		o.breakerInterval, o.breakerTimeout = interval, timeout
	}
}

// newStripeCallPolicy builds the policy for one StripePort instance.
// accountRef is the caller-supplied opaque identifier used for breaker
// naming and log attribution; empty normalizes to account_ref="unknown"
// and breaker name "payments/unknown". timeout must be positive (the
// construction boundary -- NewStripePort -- applies the nil-default
// constant and refuses non-positive overrides before reaching here).
func newStripeCallPolicy(accountRef string, timeout time.Duration, classify classifyFunc, opts ...func(*policyOptions)) (*stripeCallPolicy, error) {
	if timeout <= 0 {
		return nil, errors.New("payments: per-call timeout must be positive")
	}
	if classify == nil {
		return nil, errors.New("payments: error classifier is required")
	}
	accountRef = strings.TrimSpace(accountRef)
	if accountRef == "" {
		accountRef = "unknown"
	}

	o := policyOptions{
		breakerInterval: 10 * time.Second,
		breakerTimeout:  30 * time.Second,
	}
	for _, opt := range opts {
		opt(&o)
	}

	breaker := resilience.NewBreaker[struct{}]("payments/"+accountRef, &resilience.BreakerConfig{
		MaxRequests: 1,           // half-open admits exactly one real call (the probe)
		Interval:    o.breakerInterval,
		Timeout:     o.breakerTimeout,
		ReadyToTrip: func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= 5 },
		// Accounting counts only transport + 429/5xx failure units;
		// everything else is excluded (neither failure nor success).
		Exclusion: func(err error) bool {
			if err == nil {
				return false
			}
			class, _, _ := classify(err)
			return class != classFailureUnit
		},
	})

	p := &stripeCallPolicy{
		accountRef: accountRef,
		timeout:    timeout,
		classify:   classify,
		breaker:    breaker,
	}
	p.retry = resilience.RetryConfig{
		MaxAttempts:     3, // first call + at most 2 retries
		InitialInterval: 200 * time.Millisecond,
		MaxInterval:     1 * time.Second,
		Multiplier:      2.0,
		Retryable: func(err error) bool {
			class, _, _ := classify(err)
			return class == classFailureUnit
		},
		RetryAfter: func(err error) (time.Duration, bool) {
			_, d, ok := classify(err)
			return d, ok
		},
	}
	return p, nil
}

// do performs one logical call under the policy: at most MaxAttempts
// HTTP attempts, each attempt registered once with the breaker (never
// more, never fewer), breaker-outer refusal before any wire send while
// open (retry-inner per attempt), and the caller's context deadline
// applying as a ceiling it may shrink, never stretch.
func (p *stripeCallPolicy) do(ctx context.Context, op string, fn func(ctx context.Context) error) error {
	var attempt atomic.Int32
	err := resilience.DoRetry(ctx, &p.retry, func() error {
		attempt.Add(1)
		// Per-call timeout: derived context shrinks to the caller
		// deadline automatically (never stretches it).
		callCtx, cancel := context.WithTimeout(ctx, p.timeout)
		defer cancel()

		_, berr := resilience.BreakerDo(p.breaker, callCtx, func() (struct{}, error) {
			return struct{}{}, fn(callCtx)
		})
		switch {
		case berr == nil:
			return nil
		case errors.Is(berr, resilience.ErrOpenState):
			// Open breaker: refuse before any wire send. Never
			// mapped to a business outcome; never retried.
			slog.Info("payments.stripe.breaker_open",
				"account_ref", p.accountRef, "op", op)
			return ErrCircuitOpen
		default:
			class, _, _ := p.classify(berr)
			if class == classFailureUnit {
				slog.Info("payments.stripe.attempt_failed",
					"account_ref", p.accountRef, "op", op,
					"attempt", attempt.Load(), "class", "failure_unit")
			}
			return berr
		}
	})
	return err
}
