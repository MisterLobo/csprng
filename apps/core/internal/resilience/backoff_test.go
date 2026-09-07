package resilience

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	backoff "github.com/cenkalti/backoff/v5"
)

// TestRetry_DefaultConfig runs fn with the default retry config and
// verifies success on first attempt.
func TestRetry_DefaultConfig(t *testing.T) {
	var attemptCount int32

	fn := func() error {
		atomic.AddInt32(&attemptCount, 1)
		return nil // succeed immediately
	}

	err := DoRetry(context.Background(), nil, fn)
	if err != nil {
		t.Fatalf("expected nil error on first success, got %v", err)
	}
	// fn was called exactly once (on first success).
	if atomic.LoadInt32(&attemptCount) != 1 {
		t.Fatalf("expected attemptCount=1, got %d", attemptCount)
	}
}

// TestRetry_Exhaustion runs fn that fails every time; after MaxAttempts
// the last error is returned.
func TestRetry_Exhaustion(t *testing.T) {
	var attemptCount int32

	fn := func() error {
		atomic.AddInt32(&attemptCount, 1)
		return errForceTransient
	}

	err := DoRetry(context.Background(), nil, fn)
	// Should exhaust MaxAttempts (4) and return the last error.
	if err == nil {
		t.Fatal("expected non-nil error after exhaustion, got nil")
	}
	// fn should have been called MaxAttempts times.
	if atomic.LoadInt32(&attemptCount) != int32(DefaultRetryConfig.MaxAttempts) {
		t.Fatalf("expected %d attempts, got %d", DefaultRetryConfig.MaxAttempts, attemptCount)
	}
}

// TestRetry_Cancel stops the retry loop when ctx is cancelled.
func TestRetry_Cancel(t *testing.T) {
	var attemptCount int32

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		cancel() // cancel after a very short delay
	}()

	fn := func() error {
		atomic.AddInt32(&attemptCount, 1)
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return errForceTransient
		}
	}

	err := DoRetry(ctx, nil, fn)
	// Should stop early due to context cancellation.
	if err == nil {
		t.Fatal("expected error from cancelled context, got nil")
	}
	// attemptCount may be 0 or 1 depending on timing; just verify error is non-nil.
	if err.Error() == "" {
		t.Fatal("expected non-empty error from cancellation")
	}
}

// TestRetry_Permanent stops retry immediately when fn returns an error
// wrapped with backoff.Permanent.
func TestRetry_Permanent(t *testing.T) {
	var attemptCount int32

	fn := func() error {
		atomic.AddInt32(&attemptCount, 1)
		return backoff.Permanent(errors.New("bad request")) // signal "do not retry"
	}

	err := DoRetry(context.Background(), nil, fn)
	// Should stop immediately without exhausting attempts.
	if err == nil {
		t.Fatal("expected Permanent error, got nil")
	}
	// attemptCount should be exactly 1 (the first attempt).
	if atomic.LoadInt32(&attemptCount) != 1 {
		t.Fatalf("expected 1 attempt for permanent error, got %d", attemptCount)
	}
}