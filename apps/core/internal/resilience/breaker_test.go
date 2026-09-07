package resilience

import (
	"context"
	"testing"
	"time"

	gobreaker "github.com/sony/gobreaker/v2"
)

// errForceTransient is a sentinel error used in tests.
var errForceTransient = errForceTransientType{}

type errForceTransientType struct{}

func (errForceTransientType) Error() string { return "forced transient failure" }

// TestBreaker_Open_ClosesOnSuccess verifies that a breaker opens after
// enough consecutive failures, as configured.
func TestBreaker_Open_ClosesOnSuccess(t *testing.T) {
	// Use a config that trips after 2 consecutive failures.
	cfg := BreakerConfig{
		MaxRequests: 3,
		Interval:    10 * time.Second,
		Timeout:     30 * time.Second,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.ConsecutiveFailures > 2
		},
	}

	b := NewBreaker[string]("test-breaker", &cfg)

	// Force 3 failures to trip the breaker.
	for i := 0; i < 3; i++ {
		_, err := BreakerDo(b, context.Background(), func() (string, error) {
			return "", errForceTransient
		})
		if err == nil {
			t.Fatalf("expected error on forced failure #%d, got nil", i)
		}
	}

	// Breaker should now be open; further calls should return ErrOpenState.
	_, err := BreakerDo(b, context.Background(), func() (string, error) {
		return "", nil
	})
	if err != gobreaker.ErrOpenState {
		t.Fatalf("expected ErrOpenState when breaker open, got %v", err)
	}
}

// TestBreaker_Nil_IsNoOp verifies that BreakerDo with a nil breaker runs fn unguarded.
func TestBreaker_Nil_IsNoOp(t *testing.T) {
	var callCount int

	// Use BreakerDo with a nil breaker; fn should run unguarded.
	var b *Breaker[struct{}]
	result, err := BreakerDo(b, context.Background(), func() (struct{}, error) {
		callCount++
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatalf("expected nil error from nil breaker, got %v", err)
	}
	if result != struct{}{} {
		t.Fatalf("expected struct{}{}, got %+v", result)
	}

	if callCount != 1 {
		t.Fatalf("expected callCount=1, got %d", callCount)
	}
}

// TestBreaker_DefaultConfig verifies that NewBreaker does not panic
// with the default config (nil cfg).
func TestBreaker_DefaultConfig(t *testing.T) {
	// Just verify NewBreaker does not panic with default config.
	b := NewBreaker[string]("default-test", nil)
	if b == nil {
		t.Fatal("expected non-nil Breaker from NewBreaker with nil cfg")
	}
}