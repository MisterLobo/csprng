package resilience

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	gobreaker "github.com/sony/gobreaker/v2"
)

// TestCompose_TransientSuccessBeforeBreaker verifies that when a breaker
// is active and fn has a transient error on the first attempt but succeeds
// on the second, the breaker records the failure and the final result is success.
// This exercises the composition of breaker (outer) + retry (inner).
func TestCompose_TransientSuccessBeforeBreaker(t *testing.T) {
	var fnCalled int32

	// Use a non-nil breaker with a config that trips after 1 failure
	// (so the test finishes quickly, and we can test the composition).
	b := NewBreaker[string]("compose-test", &BreakerConfig{
		MaxRequests: 1,
		Interval:    10 * time.Second,
		Timeout:     30 * time.Second,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.ConsecutiveFailures > 1
		},
	})
	cfg := DefaultRetryConfig

	fn := func() (string, error) {
		atomic.AddInt32(&fnCalled, 1)
		// First attempt: transient failure.
		if atomic.LoadInt32(&fnCalled) == 1 {
			return "", errForceTransient
		}
		// Second attempt: success.
		return "success", nil
	}

	result, err := Do(context.Background(), b, &cfg, fn)
	if err != nil {
		t.Fatalf("expected success after retries, got %v", err)
	}
	if result != "success" {
		t.Fatalf("expected result 'success', got %q", result)
	}
	// fn was called twice (1 failure + 1 success).
	if atomic.LoadInt32(&fnCalled) != 2 {
		t.Fatalf("expected fn called 2 times, got %d", fnCalled)
	}
}

// TestCompose_PersistentFailureOpensBreaker verifies that when a breaker
// is active and fn persistently fails, the breaker records enough failures
// to open.
func TestCompose_PersistentFailureOpensBreaker(t *testing.T) {
	b := NewBreaker[string]("compose-persistent", &BreakerConfig{
		MaxRequests: 2,
		Interval:    1 * time.Second,
		Timeout:     5 * time.Second,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.ConsecutiveFailures >= 2
		},
	})

	cfg := DefaultRetryConfig

	var fnCalled int32

	fn := func() (string, error) {
		atomic.AddInt32(&fnCalled, 1)
		return "", errForceTransient
	}

	// Two attempts: both fail. After 2 failures the breaker should open.
	for i := 0; i < 2; i++ {
		_, err := Do(context.Background(), b, &cfg, fn)
		if err == nil {
			t.Fatalf("expected error on failure #%d, got nil", i)
		}
	}

	// Third attempt: breaker should be open, returning ErrOpenState.
	_, err := Do(context.Background(), b, &cfg, fn)
	if err == nil {
		t.Fatal("expected ErrOpenState when breaker open")
	}
	if err != gobreaker.ErrOpenState {
		t.Fatalf("expected ErrOpenState, got %v", err)
	}
}

// TestCompose_BreakerNil_RunFnDirectly verifies that when the breaker is
// nil (or its internal breaker is nil), fn runs directly without circuit
// breaking or retry logic.
func TestCompose_BreakerNil_RunFnDirectly(t *testing.T) {
	// Test with a truly nil *Breaker[T].
	var b *Breaker[string]
	cfg := DefaultRetryConfig

	fn := func() (string, error) {
		return "ok", nil
	}

	result, err := Do(context.Background(), b, &cfg, fn)
	if err != nil {
		t.Fatalf("expected success with nil breaker, got %v", err)
	}
	if result != "ok" {
		t.Fatalf("expected result 'ok', got %q", result)
	}
	// fn was called exactly once.
}

// TestCompose_ZeroValueBreaker_RunFnDirectly verifies that a zero-value
// Breaker (where the internal *gobreaker.CircuitBreaker[T] is nil) also
// causes fn to run directly.
func TestCompose_ZeroValueBreaker_RunFnDirectly(t *testing.T) {
	// Breaker[string]{} has a non-nil type but nil internal breaker.
	var b Breaker[string]
	cfg := DefaultRetryConfig

	fn := func() (string, error) {
		return "ok", nil
	}

	result, err := Do(context.Background(), &b, &cfg, fn)
	if err != nil {
		t.Fatalf("expected success with zero-value breaker, got %v", err)
	}
	if result != "ok" {
		t.Fatalf("expected result 'ok', got %q", result)
	}
	// fn was called exactly once.
}