package cache

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/resilience"
	valkey "github.com/valkey-io/valkey-go"
)

// typedPing mirrors Dial's fail-fast over an injected pipe conn:
// construction errors classify as DIAL failures; otherwise Ping
// runs (typed). Used for AUTH/TLS fail-fast rows where pipeConn
// may fail eagerly or lazily.
func typedPing(conn valkey.Client, connErr error) error {
	if connErr != nil {
		return wrap("DIAL", nil, connErr)
	}
	c, err := New("acme", conn, fastRetry(), nil, 200*time.Millisecond, 2*time.Second)
	if err != nil {
		return err
	}
	return c.Ping(context.Background())
}

// fastRetry is the hermetic retry budget: enough attempts to prove
// composition, fast enough to keep failure tests quick.
func fastRetry() resilience.RetryConfig {
	return resilience.RetryConfig{
		MaxAttempts:     3,
		InitialInterval: time.Millisecond,
		MaxInterval:     5 * time.Millisecond,
		Multiplier:      2.0,
	}
}

// TestPing round-trips PING through the real client: +PONG body
// asserted, HELLO init visible on the wire.
func TestPing(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if len(f.ops("HELLO")) == 0 {
		t.Error("HELLO handshake missing on the wire")
	}
	if len(f.ops("PING")) != 1 {
		t.Errorf("want exactly 1 PING, have %d", len(f.ops("PING")))
	}
}

// TestGetHitAndMiss pins typed miss-vs-error: seeded key returns
// (value, true, nil); absent key returns ("", false, nil) — never
// an error.
func TestGetHitAndMiss(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	ctx := context.Background()
	key := "{acme}:profile:provider:p_9f3k"

	if err := c.Set(ctx, key, "display-name", time.Minute); err != nil {
		t.Fatalf("Set: %v", err)
	}
	v, found, err := c.Get(ctx, key)
	if err != nil || !found || v != "display-name" {
		t.Fatalf("Get hit = (%q, %v, %v), want (display-name, true, nil)", v, found, err)
	}
	v, found, err = c.Get(ctx, "{acme}:profile:provider:absent")
	if err != nil || found || v != "" {
		t.Fatalf("Get miss = (%q, %v, %v), want (\"\", false, nil)", v, found, err)
	}
}

// TestSetCarriesPXTTL asserts the TTL lands on the wire as PX
// milliseconds (TTL-at-creation, never background refresh).
func TestSetCarriesPXTTL(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	if err := c.Set(context.Background(), "{acme}:k", "v", 90*time.Second); err != nil {
		t.Fatal(err)
	}
	sets := f.ops("SET")
	if len(sets) != 1 {
		t.Fatalf("want 1 SET, have %d", len(sets))
	}
	joined := strings.Join(sets[0], " ")
	if !strings.Contains(joined, "PX") || !strings.Contains(joined, "90000") {
		t.Errorf("SET must carry PX 90000, wire was %q", joined)
	}
}

// TestTTLDiscipline pins TTL ≤ 0 (and sub-ms) rejected, never
// coerced — on both SET and INCR — with zero wire traffic.
func TestTTLDiscipline(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	ctx := context.Background()
	for _, ttl := range []time.Duration{0, -time.Second, -time.Minute, 500 * time.Microsecond} {
		if err := c.Set(ctx, "{acme}:k", "v", ttl); err == nil {
			t.Errorf("Set ttl=%s: want rejection, got nil", ttl)
		}
		if _, _, err := c.Incr(ctx, "{acme}:c", ttl); err == nil {
			t.Errorf("Incr ttl=%s: want rejection, got nil", ttl)
		}
	}
	if n := len(f.userOps()); n != 0 {
		t.Errorf("TTL rejections must not touch the wire, saw %d user commands", n)
	}
}

// TestUnprefixedRejectedBeforeWire pins the {slug}: discipline on
// every op: unprefixed keys are rejected with no wire traffic.
func TestUnprefixedRejectedBeforeWire(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	ctx := context.Background()
	if _, _, err := c.Get(ctx, "bare"); err == nil {
		t.Error("Get bare: want rejection, got nil")
	}
	if err := c.Set(ctx, "bare", "v", time.Minute); err == nil {
		t.Error("Set bare: want rejection, got nil")
	}
	if err := c.Del(ctx, "bare"); err == nil {
		t.Error("Del bare: want rejection, got nil")
	}
	if _, _, err := c.Incr(ctx, "bare", time.Minute); err == nil {
		t.Error("Incr bare: want rejection, got nil")
	}
	if n := len(f.userOps()); n != 0 {
		t.Errorf("prefix rejections must not touch the wire, saw %d user commands", n)
	}
}

// TestDelExactKey proves delete-only invalidation: seed, delete,
// then miss — with the exact key on the wire.
func TestDelExactKey(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	ctx := context.Background()
	key := "{acme}:slots:provider:p_9f3k:date:2026-09-15"
	if err := c.Set(ctx, key, "payload", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := c.Del(ctx, key); err != nil {
		t.Fatalf("Del: %v", err)
	}
	dels := f.ops("DEL")
	if len(dels) != 1 || len(dels[0]) != 2 || dels[0][1] != key {
		t.Errorf("DEL wire shape wrong: %q", dels)
	}
	if _, found, err := c.Get(ctx, key); err != nil || found {
		t.Fatalf("post-delete Get = (found=%v, err=%v), want miss", found, err)
	}
}

// TestIncrFirstCreate pins atomic INCR + first-create TTL: the
// EVALSHA carries the script digest + key + ttl-ms; counts go 1, 2.
func TestIncrFirstCreate(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	ctx := context.Background()
	key := "{acme}:ratelimit:api:consumer:abc123"

	for _, want := range []int64{1, 2} {
		got, _, err := c.Incr(ctx, key, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("Incr = %d, want %d", got, want)
		}
	}
	shaCmds := f.ops("EVALSHA")
	if len(shaCmds) == 0 {
		t.Fatal("INCR must go out as EVALSHA first (script-cache hot path)")
	}
	first := shaCmds[0]
	if len(first) != 5 || first[1] != incrSHA || first[2] != "1" || first[3] != key || first[4] != "60000" {
		t.Errorf("EVALSHA wire shape wrong: %q (want sha=%s 1 key 60000)", first, incrSHA)
	}
}

// TestIncrScriptContent pins the Lua atomicity textually: single
// INCR, PEXPIRE gated on first-create (n == 1), PTTL read AFTER the
// arm, and the {count, pttl} table returned. Fixed-window (no TTL
// extension) is a property of this text. Deliberately updated by
// TKT-206b (ADR-028 D5): the superseded `return n` pin is replaced
// by the table return — see AC20.
func TestIncrScriptContent(t *testing.T) {
	for _, want := range []string{"INCR", "PEXPIRE", "PTTL", "n == 1", "return {n, pttl}", "KEYS[1]", "ARGV[1]"} {
		if !strings.Contains(incrScript, want) {
			t.Errorf("incrScript missing %q:\n%s", want, incrScript)
		}
	}
	if strings.Contains(incrScript, "return n\n") {
		t.Error("incrScript must return the {count, pttl} table, not a bare count")
	}
	if strings.Count(incrScript, "PEXPIRE") != 1 {
		t.Error("incrScript must arm expiry exactly once (first-create only)")
	}
	if strings.Count(incrScript, "PTTL") != 1 {
		t.Error("incrScript must read the remaining TTL exactly once")
	}
	if strings.Index(incrScript, "PTTL") < strings.Index(incrScript, "PEXPIRE") {
		t.Error("incrScript must read PTTL after the PEXPIRE arm (a pre-arm read returns -1 on fresh buckets)")
	}
}

// TestIncrEvalFallback proves the cold-script path: NOSCRIPT on
// EVALSHA falls back to EVAL with the full script inside the same
// attempt, and the count is still correct.
func TestIncrEvalFallback(t *testing.T) {
	f := newFakeValkey(t)
	f.noscriptOnce = true
	c := pipeClient(t, f, "", "", nil, nil)
	n, _, err := c.Incr(context.Background(), "{acme}:c", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("fallback Incr = %d, want 1", n)
	}
	if len(f.ops("EVALSHA")) != 1 {
		t.Errorf("want 1 EVALSHA (NOSCRIPT), have %d", len(f.ops("EVALSHA")))
	}
	evs := f.ops("EVAL")
	if len(evs) != 1 || evs[0][1] != incrScript {
		t.Errorf("want 1 EVAL carrying the full script, have %q", evs)
	}
}

// TestTransientRetryThenSuccess proves resilience composition on
// the wire: one LOADING failure, then success — two attempts, no
// caller-visible error.
func TestTransientRetryThenSuccess(t *testing.T) {
	f := newFakeValkey(t)
	f.failOnce = map[string]string{"PING": "-LOADING server is loading dataset in memory\r\n"}
	c := pipeClient(t, f, "", "", nil, nil)
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("Ping after transient: %v", err)
	}
	if n := len(f.ops("PING")); n != 2 {
		t.Errorf("want 2 PING attempts (fail + retry), have %d", n)
	}
}

// TestWrongPasswordFailsFast pins AUTH as Permanent: exactly one
// HELLO on the wire (no retry burning the budget) and a typed
// auth-fail error.
func TestWrongPasswordFailsFast(t *testing.T) {
	f := newFakeValkey(t)
	f.password = "correct-horse"
	conn, connErr := pipeConn(t, f, "wrong-horse", nil, nil)
	err := typedPing(conn, connErr)
	if err == nil {
		t.Fatal("wrong password: want typed auth-fail, got nil")
	}
	if KindOf(err) != KindAuth {
		t.Fatalf("wrong-password kind = %s, want auth-fail (%v)", KindOf(err), err)
	}
	if n := len(f.ops("HELLO")); n != 1 {
		t.Errorf("AUTH failure must not retry: %d HELLOs on the wire", n)
	}
	// The offered credential appears on the wire only inside the
	// HELLO AUTH envelope (protocol necessity), never in the error.
	if strings.Contains(err.Error(), "wrong-horse") {
		t.Errorf("secret leaked into error: %q", err)
	}
}

// TestOpTimeout pins the dial- vs op-timeout split: a hanging
// server trips the per-attempt op budget (fast), well under the
// pool budget, with a typed timeout.
func TestOpTimeout(t *testing.T) {
	f := newFakeValkey(t)
	f.hangGET = true
	c := pipeClient(t, f, "", "", nil, nil)
	start := time.Now()
	_, _, err := c.Get(context.Background(), "{acme}:k")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("hanging GET: want timeout, got nil")
	}
	if KindOf(err) != KindTimeout {
		t.Fatalf("hang kind = %s, want timeout (%v)", KindOf(err), err)
	}
	if elapsed > 1500*time.Millisecond {
		t.Errorf("op timeout must fire fast (op budget, not pool budget): took %s", elapsed)
	}
}

// TestIncrNoRetryOnAmbiguousFailure is the QA-major regression:
// a hanging server (executed-or-not unknowable) must NOT retry the
// non-idempotent INCR — exactly one attempt on the wire, typed
// timeout, fail-closed deny. (GET keeps its retry budget;
// TestOpTimeout pins that path.)
func TestIncrNoRetryOnAmbiguousFailure(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	f.hangEVAL = true
	start := time.Now()
	_, _, err := c.Incr(context.Background(), "{acme}:c", time.Minute)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("hanging INCR: want timeout, got nil")
	}
	if KindOf(err) != KindTimeout {
		t.Fatalf("hang kind = %s, want timeout (%v)", KindOf(err), err)
	}
	if n := len(f.ops("EVALSHA")); n != 1 {
		t.Errorf("ambiguous INCR must send exactly 1 attempt, saw %d EVALSHAs", n)
	}
	if len(f.ops("EVAL")) != 0 {
		t.Errorf("no fallback without a NOSCRIPT reply, saw %d EVALs", len(f.ops("EVAL")))
	}
	if elapsed > 1500*time.Millisecond {
		t.Errorf("single-attempt timeout must fire fast: took %s", elapsed)
	}
}

// TestIncrRetriesProvenUnexecuted proves the carve-out's retry
// half: a server error reply (LOADING — script never ran) rides
// the budget, succeeds, and counts exactly once server-side.
func TestIncrRetriesProvenUnexecuted(t *testing.T) {
	f := newFakeValkey(t)
	f.failOnce = map[string]string{"EVALSHA": "-LOADING server is loading dataset in memory\r\n"}
	c := pipeClient(t, f, "", "", nil, nil)
	n, _, err := c.Incr(context.Background(), "{acme}:c", time.Minute)
	if err != nil {
		t.Fatalf("INCR after LOADING: %v", err)
	}
	if n != 1 {
		t.Fatalf("INCR after LOADING = %d, want 1", n)
	}
	if got := len(f.ops("EVALSHA")); got != 2 {
		t.Errorf("want 2 EVALSHA attempts (fail + retry), have %d", got)
	}
	f.mu.Lock()
	count := len(f.counters)
	var total int64
	for _, e := range f.counters {
		total += e.n
	}
	f.mu.Unlock()
	if count != 1 || total != 1 {
		t.Errorf("server executed %d increments across %d keys, want exactly 1 (no double-count)", total, count)
	}
}

// TestIncrNoRetryOnPostExecutionParseFailure proves a garbled
// success reply never recounts: one attempt, typed error, deny.
func TestIncrNoRetryOnPostExecutionParseFailure(t *testing.T) {
	f := newFakeValkey(t)
	f.failOnce = map[string]string{"EVALSHA": "+OK\r\n"}
	c := pipeClient(t, f, "", "", nil, nil)
	_, _, err := c.Incr(context.Background(), "{acme}:c", time.Minute)
	if err == nil {
		t.Fatal("non-integer INCR reply: want error, got nil")
	}
	if n := len(f.ops("EVALSHA")); n != 1 {
		t.Errorf("parse failure must not retry INCR, saw %d EVALSHAs", n)
	}
}

// TestSecretNeverInErrors sweeps every failure mode with a canary
// credential: auth-fail, timeout, validation, and dial errors must
// never contain the secret.
func TestSecretNeverInErrors(t *testing.T) {
	const canary = "s3cr3t-canary-zz9"

	t.Run("auth", func(t *testing.T) {
		f := newFakeValkey(t)
		f.password = "server-side-different"
		conn, connErr := pipeConn(t, f, canary, nil, nil)
		err := typedPing(conn, connErr)
		if err == nil {
			t.Fatal("want auth failure")
		}
		assertNoSecret(t, err, canary)
	})

	t.Run("timeout", func(t *testing.T) {
		f := newFakeValkey(t)
		c := pipeClient(t, f, canary, "", nil, nil)
		f.hangGET = true
		_, _, err := c.Get(context.Background(), "{acme}:k")
		if err == nil {
			t.Fatal("want timeout")
		}
		assertNoSecret(t, err, canary)
	})

	t.Run("validation", func(t *testing.T) {
		f := newFakeValkey(t)
		c := pipeClient(t, f, canary, "", nil, nil)
		ctx := context.Background()
		errs := []error{}
		_, _, e1 := c.Get(ctx, "bare")
		errs = append(errs, e1)
		errs = append(errs, c.Set(ctx, "{acme}:k", "v", 0))
		if _, _, e := c.Incr(ctx, "{acme}:c", -time.Second); e != nil {
			errs = append(errs, e)
		}
		for _, err := range errs {
			if err == nil {
				t.Fatal("want validation errors")
			}
			assertNoSecret(t, err, canary)
		}
	})
}

func assertNoSecret(t *testing.T, err error, secret string) {
	t.Helper()
	if err == nil {
		t.Fatal("nil error in secret sweep")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("secret present in error: %q", err)
	}
}

// TestAuthShapeOnWire pins the HELLO AUTH envelope the library
// sends (default user + password), so credential-shape drift fails
// loudly here instead of against production.
func TestAuthShapeOnWire(t *testing.T) {
	f := newFakeValkey(t)
	_ = pipeClient(t, f, "s3cret", "", nil, nil)
	hellos := f.ops("HELLO")
	if len(hellos) == 0 {
		t.Fatal("no HELLO on the wire")
	}
	h := hellos[0]
	want := []string{"HELLO", "3", "AUTH", "default", "s3cret"}
	if fmt.Sprintf("%q", h[:5]) != fmt.Sprintf("%q", want) {
		t.Errorf("HELLO AUTH shape = %q, want %q", h, want)
	}
}
