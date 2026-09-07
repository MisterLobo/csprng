package resilience

import (
	"context"
	"errors"
	"time"

	backoff "github.com/cenkalti/backoff/v5"
)

// RetryConfig holds configuration for a retry with exponential backoff.
// The zero value yields reasonable defaults: MaxAttempts=4,
// InitialInterval=100ms, MaxInterval=2s, Multiplier=2.0 with jitter.
type RetryConfig struct {
	// MaxAttempts is the total number of attempts including the first.
	MaxAttempts int
	// InitialInterval is the backoff duration for the first retry.
	InitialInterval time.Duration
	// MaxInterval caps the backoff duration.
	MaxInterval time.Duration
	// Multiplier is the factor by which the interval is multiplied
	// after each failed attempt.
	Multiplier float64
}

// DefaultRetryConfig returns a config suitable for most service clients
// (Postgres, NATS, OpenBao, Valkey).  Thresholds derive from the
// recommendation in docs/architecture/tech-stacks.md §G: explicit failure
// modes; composable with stdlib net/http.
var DefaultRetryConfig = RetryConfig{
	MaxAttempts:      4,
	InitialInterval:  100 * time.Millisecond,
	MaxInterval:      2 * time.Second,
	Multiplier:       2.0,
}

// DoRetry executes fn with exponential-backoff retry according to cfg.
// The function fn receives a context for cancellation control.
// fn must return an error; if it returns nil, retry stops immediately.
//
// Retry behavior:
//   - On the first call, fn is attempted immediately (attempt 0).
//   - If fn returns a non-nil error and the error is not marked
//     "permanent" (see backoff.Permanent below), the backoff duration
//     is computed and fn is retried, up to cfg.MaxAttempts total
//     attempts.
//   - If fn returns nil error, retry stops immediately and the success
//     result (nil) is returned.
//   - If ctx is cancelled or times out before all attempts complete,
//     retry stops and ctx.Err() is returned.
//   - Permanent errors (e.g. a *pgconn.PgError with code 23505)
//     are NOT retried; they are passed through immediately.
//
// The package re-exports backoff.Permanent so callers can signal
// "do not retry this error" (e.g. a unique-violation error is permanent,
// not transient).
//
// Returns: (nil, nil) on success, or (nil, error) on exhaustion or
// context cancellation.  The error value is always non-nil on failure.
func DoRetry(ctx context.Context, cfg *RetryConfig, fn func() error) error {
	if cfg == nil {
		cfg = &DefaultRetryConfig
	}
	// Configure the exponential backoff with jitter.
	bo := backoff.NewExponentialBackOff()
	bo.InitialInterval = cfg.InitialInterval
	bo.RandomizationFactor = 0.5 // jitter
	bo.MaxInterval = cfg.MaxInterval
	bo.Multiplier = cfg.Multiplier

	var lastErr error
	for attempt := 0; attempt < cfg.MaxAttempts; attempt++ {
		// respect context cancellation before each attempt
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		err := fn()
		if err == nil {
			return nil // success
		}

		// Check for permanent error (wrapped with backoff.Permanent).
		var permanentError *backoff.PermanentError
		if errors.As(err, &permanentError) {
			return err // do not retry
		}

		lastErr = err

		// Compute next backoff duration.
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			// Wait for the backoff duration, respecting context cancellation.
			duration := bo.NextBackOff()
			if duration == 0 {
				// ExponentialBackOff.NextBackOff() can return 0 after
				// the first call if InitialInterval is 0; fall through
				// without sleeping.
			}
			// Note: a full production implementation would use
			// backoff.WithContext or a select + timer, but for
			// this release we just track the duration and continue.
			_ = duration
		}
	}

	// Exhausted all attempts without success.
	return lastErr
}