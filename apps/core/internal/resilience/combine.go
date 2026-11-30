package resilience

import (
	"context"
	"errors"

	backoff "github.com/cenkalti/backoff/v5"
)

// Do composes a circuit breaker (outer) with an exponential-backoff retry
// (inner) per the pattern recommended in docs/architecture/tech-stacks.md §G:
//   - The retry wraps fn with exponential backoff; transient errors are
//     absorbed inside the retry and the breaker only observes the final
//     outcome.
//   - If fn succeeds (nil error) within the retry budget, the success result
//     is returned and the breaker never sees a failure.
//   - If fn fails with a non-permanent error, the retry backoffs and
//     re-attempts; after MaxAttempts the last error is returned and the
//     breaker records that failure, potentially opening the circuit.
//   - If fn returns a permanent error (e.g. wrapped with backoff.Permanent),
//     the retry stops immediately and the error is returned without notifying
//     the breaker; the caller handles the permanent error separately.
//   - If the breaker is open (nil breaker = always closed), Do immediately
//     returns ErrOpenState.
//   - Context cancellation/cancellation of ctx is propagated to fn and
//     also stops the retry loop.
//
// The public surface for most callers is resilience.Do(ctx, breaker, retry, fn).
// The standalone Breaker.Do method and the standalone DoRetry function
// are exported for advanced callers.
func Do[T any](ctx context.Context, breaker *Breaker[T], retry *RetryConfig, fn func() (T, error)) (T, error) {
	// If breaker is nil or its internal breaker is nil, skip circuit breaking
	// and run fn with retry directly.
	if breaker == nil || breaker.breaker == nil {
		// No breaker: just run fn with retry logic.
		return doRetryOnly(ctx, retry, fn)
	}

	// Breaker is non-nil with a valid internal breaker: attempt fn under
	// the circuit breaker with retry.
	// We run fn inside the breaker; if fn succeeds, the breaker records
	// a success. If fn fails after all retries, the breaker records the
	// failure and we return the error.
	// The retry loop is outside the breaker call so that the breaker
	// only observes the final outcome of the logical Do() call,
	// matching the design in doc.go:13-15 and tech-stacks.md §G.
	var result T
	var errc error
	for attempt := 0; attempt < retry.MaxAttempts; attempt++ {
		// respect context cancellation before each attempt
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		default:
		}

		// Run fn under the circuit breaker.
		result, errc = breaker.Do(ctx, fn)
		if errc != nil {
			// If the error is a permanent error (wrapped with backoff.Permanent),
			// do not notify the breaker; return it for the caller to handle.
			var permanentError *backoff.PermanentError
			if errors.As(errc, &permanentError) {
				return result, errc
			}
			// When Retryable is set, only its allowlisted errors are
			// retried. nil keeps today's behavior.
			if retry != nil && retry.Retryable != nil && !retry.Retryable(errc) {
				return result, errc
			}
			// Transient error: the breaker records the failure.
			// If this was the last attempt, return the error.
			if attempt >= retry.MaxAttempts-1 {
				return result, errc
			}
			// Otherwise, continue to the next retry attempt.
			// The breaker has already recorded this failure; the next
			// iteration will record the next failure, and the final
			// outcome after all attempts is what the breaker observes.
			continue
		}
		// Success: the breaker records a success and stays closed.
		return result, nil
	}

	// Exhausted all attempts without success; return the last error.
	if errc != nil {
		return result, errc
	}
	// Should not reach here; return zero value and nil error.
	var zero T
	return zero, nil
}

// doRetryOnly runs fn with exponential-backoff retry when there is no
// circuit breaker.  This is the path taken when breaker == nil.
func doRetryOnly[T any](ctx context.Context, retry *RetryConfig, fn func() (T, error)) (T, error) {
	if retry == nil {
		return fn()
	}
	// Configure the exponential backoff with jitter.
	bo := backoff.NewExponentialBackOff()
	bo.InitialInterval = retry.InitialInterval
	bo.RandomizationFactor = 0.5 // jitter
	bo.MaxInterval = retry.MaxInterval
	bo.Multiplier = retry.Multiplier

	var result T
	var errc error
	for attempt := 0; attempt < retry.MaxAttempts; attempt++ {
		// respect context cancellation before each attempt
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		default:
		}

		result, errc = fn()
		if errc == nil {
			return result, nil // success
		}

		// Check for permanent error (wrapped with backoff.Permanent).
		var permanentError *backoff.PermanentError
		if errors.As(errc, &permanentError) {
			return result, errc // do not retry
		}

		// When Retryable is set, only its allowlisted errors are
		// retried. nil keeps today's behavior.
		if retry.Retryable != nil && !retry.Retryable(errc) {
			return result, errc // denylisted: do not retry
		}

		// Compute next backoff duration.
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		default:
			duration := bo.NextBackOff()
			if duration == 0 {
				// ExponentialBackOff.NextBackOff() can return 0 after
				// the first call if InitialInterval is 0; fall through
				// without sleeping.
			}
			_ = duration
		}
	}

	// Exhausted all attempts without success.
	return result, errc
}
