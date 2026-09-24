package cache

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	backoff "github.com/cenkalti/backoff/v5"
	valkey "github.com/valkey-io/valkey-go"
)

// TestClassifyMatrix pins the cause → kind mapping (precedence
// documented on classify). Every row is a fail-closed kind: the
// consumer denies regardless of which one fires.
func TestClassifyMatrix(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want Kind
	}{
		{"wrongpass", fmt.Errorf("WRONGPASS invalid username-password pair"), KindAuth},
		{"noauth", fmt.Errorf("NOAUTH Authentication required"), KindAuth},
		{"auth write", fmt.Errorf("valkey: AUTH write: broken pipe"), KindAuth},
		{"x509", fmt.Errorf("tls: failed to verify certificate: x509: certificate signed by unknown authority"), KindTLS},
		{"handshake", fmt.Errorf("remote error: tls: handshake failure"), KindTLS},
		{"bad cert", fmt.Errorf("tls: bad certificate"), KindTLS},
		{"pool exhausted", fmt.Errorf("connection pool exhausted: acquire timeout"), KindPoolExhausted},
		{"breaker open", errBreakerOpen, KindPoolExhausted},
		{"refused", fmt.Errorf("dial tcp: connection refused"), KindDial},
		{"reset", fmt.Errorf("read: connection reset by peer"), KindDial},
		{"broken pipe", fmt.Errorf("write: broken pipe"), KindDial},
		{"no such host", fmt.Errorf("dial: no such host"), KindDial},
		{"deadline", context.DeadlineExceeded, KindTimeout},
		{"io timeout", fmt.Errorf("read tcp: i/o timeout"), KindTimeout},
		{"server loading", fmt.Errorf("LOADING server is loading dataset in memory"), KindUnknown},
		{"oom", fmt.Errorf("OOM command not allowed when used memory > maxmemory"), KindUnknown},
		{"generic", fmt.Errorf("boom"), KindUnknown},
	}
	for _, tc := range cases {
		if got := classify(nil, tc.err); got != tc.want {
			t.Errorf("%s: classify = %s, want %s", tc.name, got, tc.want)
		}
	}
	// Caller budgets win over cause analysis: a deadlined context
	// classifies timeout even when a server reply is also present.
	if got := classify(context.DeadlineExceeded, fmt.Errorf("WRONGPASS")); got != KindTimeout {
		t.Errorf("ctx deadline precedence: got %s, want timeout", got)
	}
	if got := classify(context.Canceled, fmt.Errorf("boom")); got != KindTimeout {
		t.Errorf("ctx cancel precedence: got %s, want timeout", got)
	}
}

// TestKindOf distinguishes typed client errors from foreign ones.
func TestKindOf(t *testing.T) {
	typed := &Error{Op: "GET", Kind: KindDial, err: fmt.Errorf("refused")}
	if KindOf(typed) != KindDial {
		t.Fatalf("KindOf(typed) = %s, want dial-fail", KindOf(typed))
	}
	if KindOf(fmt.Errorf("plain")) != KindUnknown {
		t.Fatalf("KindOf(plain) = %s, want unknown", KindOf(fmt.Errorf("plain")))
	}
	if KindOf(nil) != KindUnknown {
		t.Fatalf("KindOf(nil) = %s, want unknown", KindOf(nil))
	}
}

// TestIsMiss pins miss-vs-error: only the Valkey nil reply counts
// as a miss; every other error is an error.
func TestIsMiss(t *testing.T) {
	if !IsMiss(valkey.Nil) {
		t.Fatal("IsMiss(valkey.Nil) must be true")
	}
	if IsMiss(fmt.Errorf("connection refused")) {
		t.Fatal("IsMiss(transport error) must be false")
	}
	if IsMiss(nil) {
		t.Fatal("IsMiss(nil) must be false")
	}
}

// TestPermanentControlSignal proves the retry-control wrapper
// round-trips: permanent marks, unpermanent strips, and the inner
// error survives errors.As for KindOf after stripping.
func TestPermanentControlSignal(t *testing.T) {
	inner := &Error{Op: "PING", Kind: KindAuth, err: fmt.Errorf("WRONGPASS")}
	marked := permanent(inner)
	var pe *backoff.PermanentError
	if !errors.As(marked, &pe) {
		t.Fatalf("permanent() must produce *backoff.PermanentError, got %T", marked)
	}
	if got := KindOf(unpermanent(marked)); got != KindAuth {
		t.Fatalf("unpermanent kind = %s, want auth-fail", got)
	}
	if unpermanent(fmt.Errorf("plain")) == nil {
		t.Fatal("unpermanent must pass foreign errors through")
	}
}

// TestMaybePermanent pins the retry/stop line: deterministic
// failures (AUTH/TLS/parse) stop immediately; transport and server
// failures ride the retry budget.
func TestMaybePermanent(t *testing.T) {
	var pe *backoff.PermanentError
	stop := []error{
		fmt.Errorf("WRONGPASS invalid username-password pair"),
		fmt.Errorf("tls: bad certificate"),
		&Error{Op: "GET", Kind: KindAuth, err: fmt.Errorf("WRONGPASS")},
		&Error{Op: "GET", Kind: KindTLS, err: fmt.Errorf("x509")},
	}
	for _, err := range stop {
		if !errors.As(maybePermanent(err), &pe) {
			t.Errorf("maybePermanent(%v) must stop retry", err)
		}
	}
	retry := []error{
		fmt.Errorf("dial tcp: connection refused"),
		context.DeadlineExceeded,
		fmt.Errorf("LOADING server is loading dataset in memory"),
		&Error{Op: "GET", Kind: KindDial, err: fmt.Errorf("refused")},
	}
	for _, err := range retry {
		if errors.As(maybePermanent(err), &pe) {
			t.Errorf("maybePermanent(%v) must ride the retry budget", err)
		}
	}
}

// TestErrorShape pins the fixed log format (op + kind + cause) so
// consumers and scanners match on structure, not free text.
func TestErrorShape(t *testing.T) {
	err := &Error{Op: "INCR", Kind: KindTimeout, err: context.DeadlineExceeded}
	s := err.Error()
	for _, want := range []string{"INCR", "timeout", "deadline"} {
		if !strings.Contains(s, want) {
			t.Errorf("error shape %q missing %q", s, want)
		}
	}
	var nilErr *Error
	if nilErr.Error() == "" {
		t.Fatal("nil *Error must still render")
	}
}
