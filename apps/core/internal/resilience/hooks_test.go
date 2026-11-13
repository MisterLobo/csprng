package resilience

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	backoff "github.com/cenkalti/backoff/v5"
	gobreaker "github.com/sony/gobreaker/v2"
)

var (
	errAllow = errors.New("allowlisted transient failure")
	errDeny  = errors.New("denylisted failure")
)

// TestRetry_Retryable_NilKeepsDefault verifies the nil hook leaves
// today's behavior untouched: any non-permanent error is retried.
func TestRetry_Retryable_NilKeepsDefault(t *testing.T) {
	var attempts int32
	cfg := RetryConfig{MaxAttempts: 3, InitialInterval: time.Millisecond, MaxInterval: time.Millisecond, Multiplier: 1}

	err := DoRetry(context.Background(), &cfg, func() error {
		atomic.AddInt32(&attempts, 1)
		return errDeny
	})
	if err == nil {
		t.Fatal("expected error after exhaustion")
	}
	if got := atomic.LoadInt32(&attempts); got != int32(cfg.MaxAttempts) {
		t.Fatalf("expected %d attempts with nil Retryable, got %d", cfg.MaxAttempts, got)
	}
}

// TestRetry_Retryable_DenylistedNeverRetried verifies a denylisted
// error is returned after a single attempt.
func TestRetry_Retryable_DenylistedNeverRetried(t *testing.T) {
	var attempts int32
	cfg := RetryConfig{
		MaxAttempts:     3,
		InitialInterval: time.Millisecond,
		MaxInterval:     time.Millisecond,
		Multiplier:      1,
		Retryable:       func(err error) bool { return errors.Is(err, errAllow) },
	}

	err := DoRetry(context.Background(), &cfg, func() error {
		atomic.AddInt32(&attempts, 1)
		return errDeny
	})
	if !errors.Is(err, errDeny) {
		t.Fatalf("expected errDeny, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("expected exactly 1 attempt for a denylisted error, got %d", got)
	}
}

// TestRetry_Retryable_AllowlistedRetried verifies an allowlisted error
// is retried up to MaxAttempts.
func TestRetry_Retryable_AllowlistedRetried(t *testing.T) {
	var attempts int32
	cfg := RetryConfig{
		MaxAttempts:     3,
		InitialInterval: time.Millisecond,
		MaxInterval:     time.Millisecond,
		Multiplier:      1,
		Retryable:       func(err error) bool { return errors.Is(err, errAllow) },
	}

	err := DoRetry(context.Background(), &cfg, func() error {
		atomic.AddInt32(&attempts, 1)
		return errAllow
	})
	if !errors.Is(err, errAllow) {
		t.Fatalf("expected errAllow, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != int32(cfg.MaxAttempts) {
		t.Fatalf("expected %d attempts for an allowlisted error, got %d", cfg.MaxAttempts, got)
	}
}

// TestRetry_Retryable_PermanentWins verifies a backoff.Permanent error
// is never retried even when the Retryable hook allows it.
func TestRetry_Retryable_PermanentWins(t *testing.T) {
	var attempts int32
	cfg := RetryConfig{
		MaxAttempts:     3,
		InitialInterval: time.Millisecond,
		MaxInterval:     time.Millisecond,
		Multiplier:      1,
		Retryable:       func(err error) bool { return true },
	}

	err := DoRetry(context.Background(), &cfg, func() error {
		atomic.AddInt32(&attempts, 1)
		return backoff.Permanent(errAllow)
	})
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("expected exactly 1 attempt for a permanent error, got %d", got)
	}
	var perm *backoff.PermanentError
	if !errors.As(err, &perm) {
		t.Fatalf("expected permanent error returned unchanged, got %v", err)
	}
}

// TestRetry_RetryAfter_FloorsSleep verifies the sleep is at least the
// RetryAfter hint even when the computed backoff is lower.
func TestRetry_RetryAfter_FloorsSleep(t *testing.T) {
	cfg := RetryConfig{
		MaxAttempts:     2,
		InitialInterval: 5 * time.Millisecond,
		MaxInterval:     5 * time.Millisecond,
		Multiplier:      1,
		RetryAfter:      func(error) (time.Duration, bool) { return 80 * time.Millisecond, true },
	}

	start := time.Now()
	_ = DoRetry(context.Background(), &cfg, func() error { return errAllow })
	elapsed := time.Since(start)
	if elapsed < 70*time.Millisecond {
		t.Fatalf("expected sleep floored at >= 80ms, elapsed %v", elapsed)
	}
}

// TestRetry_RetryAfter_BelowComputedKeepsComputed verifies a hint below
// the computed backoff does not shorten the sleep.
func TestRetry_RetryAfter_BelowComputedKeepsComputed(t *testing.T) {
	cfg := RetryConfig{
		MaxAttempts:     2,
		InitialInterval: 40 * time.Millisecond,
		MaxInterval:     40 * time.Millisecond,
		Multiplier:      1,
		RetryAfter:      func(error) (time.Duration, bool) { return time.Millisecond, true },
	}

	start := time.Now()
	_ = DoRetry(context.Background(), &cfg, func() error { return errAllow })
	elapsed := time.Since(start)
	if elapsed < 35*time.Millisecond {
		t.Fatalf("expected computed backoff kept (>= 40ms), elapsed %v", elapsed)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("expected hint below computed to not stretch sleep, elapsed %v", elapsed)
	}
}

// TestRetry_RetryAfter_NotOkKeepsComputed verifies ok=false leaves the
// computed backoff untouched.
func TestRetry_RetryAfter_NotOkKeepsComputed(t *testing.T) {
	cfg := RetryConfig{
		MaxAttempts:     2,
		InitialInterval: 10 * time.Millisecond,
		MaxInterval:     10 * time.Millisecond,
		Multiplier:      1,
		RetryAfter:      func(error) (time.Duration, bool) { return 300 * time.Millisecond, false },
	}

	start := time.Now()
	_ = DoRetry(context.Background(), &cfg, func() error { return errAllow })
	elapsed := time.Since(start)
	if elapsed >= 200*time.Millisecond {
		t.Fatalf("expected ok=false to leave computed backoff, elapsed %v", elapsed)
	}
}

// TestRetry_RetryAfter_NilKeepsComputed verifies the nil hook leaves
// the computed backoff untouched.
func TestRetry_RetryAfter_NilKeepsComputed(t *testing.T) {
	cfg := RetryConfig{
		MaxAttempts:     2,
		InitialInterval: 10 * time.Millisecond,
		MaxInterval:     10 * time.Millisecond,
		Multiplier:      1,
	}

	start := time.Now()
	_ = DoRetry(context.Background(), &cfg, func() error { return errAllow })
	elapsed := time.Since(start)
	if elapsed >= 150*time.Millisecond {
		t.Fatalf("expected nil RetryAfter to keep computed backoff, elapsed %v", elapsed)
	}
}

// TestBreaker_Exclusion_NilKeepsCounting verifies nil Exclusion keeps
// today's counting (failures trip the breaker).
func TestBreaker_Exclusion_NilKeepsCounting(t *testing.T) {
	cfg := BreakerConfig{
		MaxRequests: 1,
		Interval:    10 * time.Second,
		Timeout:     30 * time.Second,
		ReadyToTrip: func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= 2 },
	}
	b := NewBreaker[struct{}]("test-nil-exclusion", &cfg)

	for i := 0; i < 2; i++ {
		_, _ = BreakerDo(b, context.Background(), func() (struct{}, error) { return struct{}{}, errForceTransient })
	}

	_, err := BreakerDo(b, context.Background(), func() (struct{}, error) { return struct{}{}, nil })
	if !errors.Is(err, gobreaker.ErrOpenState) {
		t.Fatalf("expected breaker open after consecutive failures with nil Exclusion, got %v", err)
	}
}

// TestBreaker_Exclusion_ExcludedErrorsNeverTrip verifies excluded
// errors count as neither failure nor success and never progress the
// breaker, while interleaved real failures still trip it.
func TestBreaker_Exclusion_ExcludedErrorsNeverTrip(t *testing.T) {
	cfg := BreakerConfig{
		MaxRequests: 1,
		Interval:    10 * time.Second,
		Timeout:     30 * time.Second,
		ReadyToTrip: func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= 2 },
		Exclusion:   func(err error) bool { return errors.Is(err, errDeny) },
	}
	b := NewBreaker[struct{}]("test-exclusion", &cfg)

	// A denylisted run alone must never open the breaker.
	for i := 0; i < 8; i++ {
		_, err := BreakerDo(b, context.Background(), func() (struct{}, error) { return struct{}{}, errDeny })
		if errors.Is(err, gobreaker.ErrOpenState) {
			t.Fatalf("breaker opened on denylisted errors at iteration %d", i)
		}
	}

	counts := b.breaker.Counts()
	if counts.TotalExclusions != 8 {
		t.Fatalf("expected 8 exclusions after the denylisted run, got %d", counts.TotalExclusions)
	}
	if counts.ConsecutiveFailures != 0 {
		t.Fatalf("expected denylisted errors to leave ConsecutiveFailures at 0, got %d", counts.ConsecutiveFailures)
	}

	// Real failure units still accumulate and trip the breaker.
	for i := 0; i < 2; i++ {
		_, _ = BreakerDo(b, context.Background(), func() (struct{}, error) { return struct{}{}, errForceTransient })
	}
	_, err := BreakerDo(b, context.Background(), func() (struct{}, error) { return struct{}{}, nil })
	if !errors.Is(err, gobreaker.ErrOpenState) {
		t.Fatalf("expected breaker open after 2 real failure units, got %v", err)
	}
}

// TestDo_RetryableHook verifies the hooked RetryConfig is honored by the
// composed Do entry point as well.
func TestDo_RetryableHook(t *testing.T) {
	cfg := RetryConfig{
		MaxAttempts:     3,
		InitialInterval: time.Millisecond,
		MaxInterval:     time.Millisecond,
		Multiplier:      1,
		Retryable:       func(err error) bool { return errors.Is(err, errAllow) },
	}

	var attempts int32
	_, err := Do(context.Background(), nil, &cfg, func() (struct{}, error) {
		atomic.AddInt32(&attempts, 1)
		return struct{}{}, errDeny
	})
	if !errors.Is(err, errDeny) {
		t.Fatalf("expected errDeny, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("expected 1 attempt for a denylisted error in Do, got %d", got)
	}
}

// TestDoRetryOnly_RetryableHook verifies the hooked RetryConfig is honored
// by the no-breaker path as well.
func TestDoRetryOnly_RetryableHook(t *testing.T) {
	cfg := RetryConfig{
		MaxAttempts:     3,
		InitialInterval: time.Millisecond,
		MaxInterval:     time.Millisecond,
		Multiplier:      1,
		Retryable:       func(err error) bool { return errors.Is(err, errAllow) },
	}

	var attempts int32
	_, err := Do(context.Background(), nil, &cfg, func() (struct{}, error) {
		atomic.AddInt32(&attempts, 1)
		return struct{}{}, errAllow
	})
	if !errors.Is(err, errAllow) {
		t.Fatalf("expected errAllow, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != int32(cfg.MaxAttempts) {
		t.Fatalf("expected %d attempts for an allowlisted error, got %d", cfg.MaxAttempts, got)
	}
}
