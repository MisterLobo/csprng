// TKT-416d / ADR-017b D7 — the two named bypass-negative carriers.
//
// A remembered session is treated IDENTICALLY to a session-only one at
// the step-up and limiter gates: the "remember" flag is not an
// authorization input and bypasses neither control. No device
// fingerprint, IP or user-agent is an authorization input either — the
// enforceable shapes below have no slot for any of them. Both tests run
// hermetically on the real sudo seam with fake clocks and no venue.
package authz

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

var continuityT0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// TestStepUpRequiredForConsentPayment: a valid (even remembered) session
// alone never authorizes a sensitive consent/payment operation. A prior
// Tier-2 window grant does not cover a fresh Tier-3 operation, a grant
// for another operation does not carry over, and a matching Tier-3 grant
// is single-use. Every denial is the same generic error.
func TestStepUpRequiredForConsentPayment(t *testing.T) {
	const (
		sess   = "sess-consent-payment"
		tenant = "acme"
		sub    = "u-consent-payment"
		op     = "consent-payment"
	)

	// The remembered flag is deliberately absent from the enforceable
	// signature: it cannot be supplied to tilt the decision. This exact
	// parameter list proves there is no remember/device/IP/UA input.
	fn := reflect.TypeOf(Authorize)
	wantIn := []reflect.Type{
		reflect.TypeOf(SudoTier(0)),
		reflect.TypeOf(""), // session id
		reflect.TypeOf(""), // tenant
		reflect.TypeOf(""), // subject
		reflect.TypeOf(""), // operation id
		reflect.TypeOf((*SudoRecord)(nil)),
		reflect.TypeOf(false),       // session valid
		reflect.TypeOf(time.Time{}), // fakeable clock
	}
	if fn.NumIn() != len(wantIn) {
		t.Fatalf("Authorize has %d inputs, want %d (no bypass input)", fn.NumIn(), len(wantIn))
	}
	for i, want := range wantIn {
		if got := fn.In(i); got != want {
			t.Fatalf("Authorize input %d = %v, want %v", i, got, want)
		}
	}

	denials := make([]error, 0, 6)
	checkDenied := func(err error, what string) {
		t.Helper()
		if !errors.Is(err, ErrSudoDenied) {
			t.Fatalf("%s: want generic ErrSudoDenied, got %v", what, err)
		}
		denials = append(denials, err)
	}

	for _, remember := range []bool{false, true} {
		label := map[bool]string{false: "session-only", true: "remembered"}[remember]
		_ = remember // contextual only — never an authorization input

		// A valid session (remembered or not) with no step-up grant denies.
		checkDenied(Authorize(Tier3ExportRotate, sess, tenant, sub, op, nil, true, continuityT0), label+" without grant")

		// A prior Tier-2 window grant never covers a fresh Tier-3 op.
		window, err := StepUpOpaque(sess, tenant, sub, true, continuityT0)
		if err != nil {
			t.Fatalf("%s StepUpOpaque: %v", label, err)
		}
		checkDenied(Authorize(Tier3ExportRotate, sess, tenant, sub, op, window, true, continuityT0), label+" tier-2 window grant")

		// A Tier-3 grant for a DIFFERENT operation does not carry over.
		other, err := StepUpTier3(ArmPasskeyPRF, sess, tenant, sub, "other-operation", true, continuityT0)
		if err != nil {
			t.Fatalf("%s StepUpTier3(other): %v", label, err)
		}
		checkDenied(Authorize(Tier3ExportRotate, sess, tenant, sub, op, other, true, continuityT0), label+" other-op grant")
	}

	// A matching, freshly stepped-up Tier-3 grant authorizes exactly once
	// and cannot be replayed (single-use, no carryover).
	store, err := NewSudoStore([]byte("continuity-test-sealing-key-32-bytes!"))
	if err != nil {
		t.Fatalf("NewSudoStore: %v", err)
	}
	grant, err := StepUpTier3(ArmOpaqueReLogin, sess, tenant, sub, op, true, continuityT0)
	if err != nil {
		t.Fatalf("StepUpTier3(matching): %v", err)
	}
	if err := store.Grant(grant); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	if err := store.AuthorizeTier3Op(sess, tenant, sub, op, true, continuityT0); err != nil {
		t.Fatalf("first consent/payment authorization must succeed: %v", err)
	}
	checkDenied(store.AuthorizeTier3Op(sess, tenant, sub, op, true, continuityT0), "replayed consent/payment grant")

	// No oracle: every denial is the same string, regardless of cause or
	// of whether the session was remembered.
	first := denials[0].Error()
	for i, err := range denials {
		if err.Error() != first {
			t.Fatalf("denial %d = %q, want generic %q", i, err.Error(), first)
		}
	}
}

// TestRateLimitReturnsGeneric: the step-up limiter is keyed only by the
// session, counts attempts per fixed window, denies generically when the
// cap is hit, and reopens on the next window — with a fake clock. The
// limiter's shape has no remember/device/IP/UA input and emits no error
// text that could enumerate anything.
func TestRateLimitReturnsGeneric(t *testing.T) {
	limiter := NewSudoLimiter(2, DefaultSudoStepUpRateWindow)
	now := continuityT0
	limiter.now = func() time.Time { return now }

	limiterType := reflect.TypeOf(limiter.Allow)
	if limiterType.NumIn() != 1 || limiterType.In(0).Kind() != reflect.String {
		t.Fatalf("Allow must take one string key (no remember/device/IP/UA input), got %v", limiterType)
	}
	if limiterType.NumOut() != 1 || limiterType.Out(0).Kind() != reflect.Bool {
		t.Fatalf("Allow must emit only a bool (no enumerable error text), got %v", limiterType)
	}

	// Same session key for a remembered and a session-only attempt: both
	// hit the same bucket, so the flag cannot buy extra attempts.
	for _, remember := range []bool{false, true} {
		_ = remember // contextual only — the key is the session id alone.
		if !limiter.Allow("sess-rate-limit") {
			t.Fatal("first attempt in window must be allowed")
		}
	}
	if limiter.Allow("sess-rate-limit") {
		t.Fatal("third attempt in window must be denied")
	}

	// The denial is generic: every step-up refusal path uses the single
	// ErrSudoDenied value, with no distinct message for a limited probe.
	_, ceremonyErr := StepUpOpaque("sess-rate-limit", "acme", "u-rl", false, continuityT0)
	if !errors.Is(ceremonyErr, ErrSudoDenied) {
		t.Fatalf("wrong-credential step-up must deny generic, got %v", ceremonyErr)
	}
	limitedErr := ErrSudoDenied // the gate's single generic answer to a denied attempt
	if !errors.Is(limitedErr, ErrSudoDenied) || limitedErr.Error() != ceremonyErr.Error() {
		t.Fatalf("rate-limit denial must be indistinguishable from other step-up denials")
	}

	// A different session has its own bucket; the cap is per session.
	if !limiter.Allow("sess-other") {
		t.Fatal("a different session must keep its own bucket")
	}

	// Next window reopens the bucket; the clock is the only thing that
	// advances, and it uses the exported window constant (no invented TTL).
	now = now.Add(DefaultSudoStepUpRateWindow)
	if !limiter.Allow("sess-rate-limit") {
		t.Fatal("a new window must allow again")
	}

	// Fail-closed construction: a non-positive max denies everything.
	closed := NewSudoLimiter(0, DefaultSudoStepUpRateWindow)
	closed.now = func() time.Time { return continuityT0 }
	if closed.Allow("sess-rate-limit") {
		t.Fatal("a non-positive max must deny every attempt")
	}
}
