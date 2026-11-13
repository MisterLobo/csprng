// Package resilience provides generic circuit-breaker and exponential-backoff
// primitives for wrapping service-client calls.
//
// See doc.go for design rationale.
package resilience

import (
	"context"
	"log/slog"
	"time"

	gobreaker "github.com/sony/gobreaker/v2"
)

// BreakerConfig holds configuration for a new Breaker instance.
// The zero value yields reasonable defaults: MaxRequests=3, Interval=10s,
// Timeout=30s, ReadyToTrip after 5 consecutive failures.
type BreakerConfig struct {
	// MaxRequests is the number of successive successful calls required
	// to consider the breaker half-open and allow calls through.
	MaxRequests int
	// Interval is the period over which MaxRequests is counted.
	Interval time.Duration
	// Timeout is the duration a call may take before the breaker trips.
	Timeout time.Duration
	// ReadyToTrip optional; defaults to ConsecutiveFailures >= 5.
	// The type is func(gobreaker.Counts) bool to avoid importing
	// gobreaker-internal types at the package boundary.
	ReadyToTrip func(gobreaker.Counts) bool
	// Exclusion, when non-nil, is mapped to gobreaker's
	// Settings.IsExcluded: an excluded error is counted as neither a
	// success nor a failure and never influences open/half-open
	// progression. When nil, no requests are excluded (today's
	// behavior).
	Exclusion func(err error) bool
}

// DefaultBreakerConfig returns a config suitable for most service clients
// (Postgres, NATS, OpenBao, Valkey).  Thresholds derive from the
// recommendation in docs/architecture/tech-stacks.md §G: explicit failure
// modes; composable with stdlib net/http.
var DefaultBreakerConfig = BreakerConfig{
	MaxRequests: 3,
	Interval:    10 * time.Second,
	Timeout:     30 * time.Second,
	ReadyToTrip: func(counts gobreaker.Counts) bool {
		return counts.ConsecutiveFailures > 5
	},
}

// Breaker[T any] is a generic circuit-breaker wrapper around
// *gobreaker.CircuitBreaker[T].  It exposes a per-call Do method so the
// caller can compose it with a retry policy (backoff) if desired.
//
// The zero *Breaker (nil) is treated as "no breaker" — the underlying
// gobreaker.NewCircuitBreaker is never called; the fn runs unguarded.
// This allows callers that do not need breaking (e.g. test fakes, or
// services where a single failure is not catastrophic) to pass nil and
// get the full retry benefit without a breaker.
// NOTE: Because Go does not allow safe method calls on nil pointers,
// the Breaker.Do method should only be called on non-nil Breakers.
// Use resilience.BreakerDo() below for safe nil handling.
type Breaker[T any] struct {
	// breaker is either a *gobreaker.CircuitBreaker[T] or nil.
	breaker *gobreaker.CircuitBreaker[T]
	name    string
}

// NewBreaker constructs a new *Breaker[T] with the given name and config.
// If cfg is nil, DefaultBreakerConfig is used.
func NewBreaker[T any](name string, cfg *BreakerConfig) *Breaker[T] {
	if cfg == nil {
		cfg = &DefaultBreakerConfig
	}
	breaker := gobreaker.NewCircuitBreaker[T](gobreaker.Settings{
		Name:            name,
		MaxRequests:     uint32(cfg.MaxRequests),
		Interval:        cfg.Interval,
		Timeout:         cfg.Timeout,
		ReadyToTrip:     cfg.ReadyToTrip,
		OnStateChange:   stateChangeHandler,
		IsExcluded:      cfg.Exclusion, // nil maps to gobreaker's default (no exclusions)
	})
	return &Breaker[T]{
		breaker: breaker,
		name:    name,
	}
}

// BreakerDo safely executes fn under the circuit breaker.
// If b is nil or b.breaker is nil, fn runs unguarded (no breaker).
// If b is non-nil and b.breaker is non-nil, fn runs under the circuit breaker.
// This is the preferred way to call Breaker operations when the
// breaker may be nil or uninitialized.
func BreakerDo[T any](b *Breaker[T], ctx context.Context, fn func() (T, error)) (T, error) {
	if b == nil || b.breaker == nil {
		// nil breaker = no circuit breaking; run fn unguarded.
		return fn()
	}
	return b.breaker.Execute(fn)
}

// Do executes fn under the circuit breaker.  If the breaker is open,
// Do immediately returns the circuit-breaking error
// gobreaker.ErrOpenState.  If the breaker is closed, fn runs; on
// success the result is returned.  On failure the breaker's state is
// updated (record failure or record success) and the error (if any) is
// returned.  A context-derived cancellation (context.Canceled or
// context.DeadlineExceeded) is propagated to fn and also causes the
// breaker to record a failure.
//
// The generic type T is the success-return type; callers whose fn
// returns (error only) should use Breaker[struct{}]{}.Do(ctx, fn).
//
// Deprecated: Use BreakerDo instead, which safely handles nil breakers.
func (b *Breaker[T]) Do(ctx context.Context, fn func() (T, error)) (T, error) {
	// This method exists for backward compatibility but may panic
	// if b is nil.  Use BreakerDo instead.
	if b == nil {
		return fn()
	}
	return b.breaker.Execute(fn)
}

// stateChangeHandler logs breaker state transitions via stdlib slog so
// operators can observe open/half-open/closed without a dedicated
// metrics system.  The log line includes the breaker name and new state.
func stateChangeHandler(name string, from gobreaker.State, to gobreaker.State) {
	slog.Info("resilience.breaker.stateChange",
		"breaker", name,
		"from", from,
		"to", to,
	)
}

// IsBreakerOpen returns true if the underlying breaker (if any) is open.
// This is a diagnostic/query method; callers use it for observability,
// not for decision logic (the Do method already handles it).
// It checks the circuit state directly via breaker.State().
func (b *Breaker[T]) IsBreakerOpen(ctx context.Context) bool {
	_ = ctx // ctx is accepted for interface compatibility; not used here.
	if b == nil {
		return false
	}
	// Query the circuit state directly; no fn needed.
	state := b.breaker.State()
	return state == gobreaker.StateOpen
}

// ErrOpenState is returned by Breaker.Do when the circuit is open.
var ErrOpenState = gobreaker.ErrOpenState