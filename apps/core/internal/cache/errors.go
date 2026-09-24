package cache

import (
	"errors"
	"fmt"
	"strings"

	backoff "github.com/cenkalti/backoff/v5"
	valkey "github.com/valkey-io/valkey-go"
)

// Error kinds in the client taxonomy (TKT-163 Scope). Every failure
// leaving this package carries one of these kinds; consumers map ANY
// error to deny (rate limits, fail-closed per ADR-023:106) or
// degrade-with-log (slots/profiles per ADR-023:100-104). The client
// itself never degrades-open.
//
// KindUnknown is the honest remainder: server-side ERR replies,
// caller cancellation, and anything unclassifiable. It is still
// typed and still denies downstream — it is not a bypass.
type Kind string

const (
	// KindTimeout: the operation exceeded its deadline (caller or
	// op/pool budget). Retryable.
	KindTimeout Kind = "timeout"
	// KindPoolExhausted: no pooled connection available, or the
	// resilience breaker is open. Retryable.
	KindPoolExhausted Kind = "pool-exhausted"
	// KindDial: TCP connect failed (refused/reset/unresolvable).
	// Retryable.
	KindDial Kind = "dial-fail"
	// KindAuth: AUTH rejected (WRONGPASS/NOAUTH). Permanent: retrying
	// a wrong credential only delays the deny.
	KindAuth Kind = "auth-fail"
	// KindTLS: TLS handshake/verification failed. Permanent: a
	// deterministic config failure, not a transient.
	KindTLS Kind = "tls-fail"
	// KindUnknown: server ERR replies, caller cancellation, parse
	// failures that escape classification. Still denies downstream.
	KindUnknown Kind = "unknown"
)

// Error is the typed client failure. It never carries secrets: no
// constructor takes a password, address credentials are stripped at
// parse time, and server replies are classified by kind, never
// echoed (see TestSecretNeverInErrors).
type Error struct {
	// Op is the closed-op-set operation ("GET", "SET", "DEL",
	// "INCR", "PING", "DIAL").
	Op string
	// Kind is the taxonomy entry.
	Kind Kind
	// err is the underlying cause (network error, server reply,
	// context error). Never a secret.
	err error
}

// Error implements error. The shape is fixed ("cache <OP> <kind>:
// <cause>") so consumers and log scanners can match on Op/Kind
// without parsing free text.
func (e *Error) Error() string {
	if e == nil {
		return "cache <nil>"
	}
	if e.err != nil {
		return fmt.Sprintf("cache %s %s: %v", e.Op, e.Kind, e.err)
	}
	return fmt.Sprintf("cache %s %s", e.Op, e.Kind)
}

// Unwrap exposes the cause for errors.Is/As.
func (e *Error) Unwrap() error { return e.err }

// KindOf returns the taxonomy kind of err, or KindUnknown when err
// is not a *cache.Error.
func KindOf(err error) Kind {
	var ce *Error
	if errors.As(err, &ce) {
		return ce.Kind
	}
	return KindUnknown
}

// IsMiss reports whether err is a Valkey nil reply (absent key).
// A miss is NOT an error: GET maps it to (found=false, err=nil) and
// it never enters the retry loop.
func IsMiss(err error) bool { return valkey.IsValkeyNil(err) }

// permanent wraps err so resilience.Do stops immediately (no retry)
// for deterministic failures: bad credentials, broken TLS config,
// validation rejections, and response parse errors.
//
// Callers must unwrap with unpermanent before final classification
// (the Permanent wrapper is a control signal, not part of the
// taxonomy).
func permanent(err error) error { return backoff.Permanent(err) }

// unpermanent strips the retry-control wrapper, if present.
func unpermanent(err error) error {
	var pe *backoff.PermanentError
	if errors.As(err, &pe) {
		return pe.Unwrap()
	}
	return err
}

// classify maps a raw failure to a taxonomy kind. Precedence is
// deliberate (documented so reviewers can audit it):
//
//  1. caller deadline/cancel on OUR ctx → timeout (caller-owned
//     budgets win over cause analysis);
//  2. AUTH replies (WRONGPASS/NOAUTH) → auth-fail;
//  3. TLS/x509/handshake markers → tls-fail;
//  4. pool-exhaustion markers and open-breaker → pool-exhausted;
//  5. connection-level markers (refused/reset/broken pipe) → dial;
//  6. residual "timeout" text → timeout;
//  7. anything else (server ERR, cancel, parse) → unknown.
//
// AUTH/TLS are checked before dial on purpose: a refused AUTH and a
// refused TCP connection both surface through the dial path, and the
// credential failure is the actionable one.
func classify(ctxErr error, err error) Kind {
	if ctxErr != nil {
		return KindTimeout
	}
	msg := strings.ToLower(err.Error())
	switch {
	case containsAny(msg, []string{"wrongpass", "noauth", "invalid username-password", "auth failed", "auth write"}):
		return KindAuth
	case containsAny(msg, []string{"tls:", "x509", "certificate", "handshake", "unknown authority", "bad certificate", "sni", "servername", "tls record", "protocol version"}):
		return KindTLS
	case errors.Is(err, errBreakerOpen) || containsAny(msg, []string{"pool exhausted", "pool timeout", "connection pool", "blocking pool", "acquire"}):
		return KindPoolExhausted
	case containsAny(msg, []string{"connection refused", "connection reset", "broken pipe", "no such host", "network is unreachable", "dial ", "connect:", "connect to valkey", "tls dial"}):
		return KindDial
	case containsAny(msg, []string{"deadline exceeded", "i/o timeout", "timeout"}):
		return KindTimeout
	default:
		return KindUnknown
	}
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// wrap builds the typed error for op. ctxErr is the caller's context
// error (nil when the context is healthy); cause is the underlying
// failure. Neither may carry secrets — enforced by TestSecretNeverInErrors.
func wrap(op string, ctxErr, cause error) *Error {
	return &Error{Op: op, Kind: classify(ctxErr, cause), err: cause}
}
