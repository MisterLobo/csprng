package cache

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/resilience"
)

// TestRateLimitCounterKeyShape proves the adapter emits the ADR-023
// family key: {slug}:ratelimit:api:consumer:{IdentityHash(kid,sub)}.
func TestRateLimitCounterKeyShape(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	r, err := NewRateLimitCounter(c)
	if err != nil {
		t.Fatal(err)
	}
	n, err := r.Incr(context.Background(), "tenant-acme", "caller-1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("first Incr = %d, want 1", n)
	}
	want := "{acme}:ratelimit:api:consumer:" + availability.IdentityHash("tenant-acme", "caller-1")
	shaCmds := f.ops("EVALSHA")
	if len(shaCmds) != 1 || shaCmds[0][3] != want {
		t.Errorf("counter key on wire = %q, want %q", shaCmds, want)
	}
	n, err = r.Incr(context.Background(), "tenant-acme", "caller-1", time.Minute)
	if err != nil || n != 2 {
		t.Fatalf("second Incr = (%d, %v), want (2, nil)", n, err)
	}
}

// TestCounterNoPIIOnWire sweeps every recorded command for raw
// identity material: kid/sub values must never reach the wire in
// key names or args — only the digest does.
func TestCounterNoPIIOnWire(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	r, err := NewRateLimitCounter(c)
	if err != nil {
		t.Fatal(err)
	}
	kid, sub := "tenant-acme-corp", "user(divine-comet)@example.com"
	if _, err := r.Incr(context.Background(), kid, sub, time.Minute); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range f.recorded() {
		for _, arg := range cmd {
			if strings.Contains(arg, kid) || strings.Contains(arg, sub) {
				t.Errorf("raw identity on wire in %q", cmd)
			}
		}
	}
	// The digest IS present (linkable-by-hash, not by PII).
	found := false
	digest := availability.IdentityHash(kid, sub)
	for _, cmd := range f.recorded() {
		for _, arg := range cmd {
			if strings.Contains(arg, digest) {
				found = true
			}
		}
	}
	if !found {
		t.Error("identity digest missing from wire commands")
	}
}

// TestCounterValidationParity proves adapter-side validation runs
// before any wire is touched (empty identity, bad TTL, cancelled
// ctx) — mirroring the InMemoryCounter fake.
func TestCounterValidationParity(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	r, err := NewRateLimitCounter(c)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := r.Incr(ctx, "", "s", time.Minute); err == nil {
		t.Error("empty kid: want rejection")
	}
	if _, err := r.Incr(ctx, "k", "", time.Minute); err == nil {
		t.Error("empty sub: want rejection")
	}
	if _, err := r.Incr(ctx, "k", "s", 0); err == nil {
		t.Error("zero ttl: want rejection")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.Incr(cancelled, "k", "s", time.Minute); err == nil {
		t.Error("cancelled ctx: want rejection")
	}
	for _, cmd := range f.recorded() {
		if len(cmd) > 0 && (cmd[0] == "EVALSHA" || cmd[0] == "EVAL") {
			t.Errorf("validation failure reached the wire: %q", cmd)
		}
	}
}

// TestNilCounterFailsClosed pins the Deps.Cache nil-behavior: a nil
// backend denies (pool-exhausted), never panics, never allows.
func TestNilCounterFailsClosed(t *testing.T) {
	var r *RateLimitCounter
	if _, err := r.Incr(context.Background(), "k", "s", time.Minute); err == nil {
		t.Error("nil counter Incr: want deny, got nil")
	} else if KindOf(err) != KindPoolExhausted {
		t.Errorf("nil counter kind = %s, want pool-exhausted", KindOf(err))
	}
	if err := r.Close(); err != nil {
		t.Errorf("nil counter Close = %v, want nil", err)
	}
	if _, err := NewRateLimitCounter(nil); err == nil {
		t.Error("NewRateLimitCounter(nil): want rejection, got nil")
	}
}

// TestDisabledCounter pins the explicit fail-closed stub: default
// and custom errors, nil-safe Close.
func TestDisabledCounter(t *testing.T) {
	var d *DisabledCounter
	if _, err := d.Incr(context.Background(), "k", "s", time.Minute); err == nil {
		t.Error("nil DisabledCounter: want deny, got nil")
	}
	custom := &DisabledCounter{Err: context.DeadlineExceeded}
	if _, err := custom.Incr(context.Background(), "k", "s", time.Minute); err != context.DeadlineExceeded {
		t.Errorf("custom error not preserved: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Errorf("DisabledCounter Close = %v, want nil", err)
	}
}

// TestScopedTenantIsolation proves the tenant helper: one pool,
// per-tenant {slug}: bindings on the wire.
func TestScopedTenantIsolation(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	other, err := c.Scoped("tenant-b")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := other.Set(ctx, "{tenant-b}:k", "v", time.Minute); err != nil {
		t.Fatal(err)
	}
	sets := f.ops("SET")
	if len(sets) != 1 || sets[0][1] != "{tenant-b}:k" {
		t.Errorf("scoped SET wire = %q, want {tenant-b}:k", sets)
	}
	if _, _, err := other.Get(ctx, "{acme}:k"); err == nil {
		t.Error("scoped client must reject the parent slug prefix")
	}
	if _, err := c.Scoped("-bad-"); err == nil {
		t.Error("Scoped(bad slug): want rejection, got nil")
	}
}

// TestNewValidation pins construction-time validation: bad slug
// and nil conn fail before any client exists.
func TestNewValidation(t *testing.T) {
	f := newFakeValkey(t)
	conn, err := pipeConn(t, f, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New("-bad-", conn, resilience.DefaultRetryConfig, nil, time.Second, time.Second); err == nil {
		t.Error("New(bad slug): want rejection")
	}
	if _, err := New("acme", nil, resilience.DefaultRetryConfig, nil, time.Second, time.Second); err == nil {
		t.Error("New(nil conn): want rejection")
	}
}

// TestClientCloseAndStructLiteralDefaults covers the lifecycle and
// the non-env construction path: Close is best-effort nil-safe,
// and zero timeouts/pool sizes on a struct literal fall back to
// the concretized defaults (same rule as the env loader).
func TestClientCloseAndStructLiteralDefaults(t *testing.T) {
	f := newFakeValkey(t)
	conn, err := pipeConn(t, f, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := New("acme", conn, resilience.DefaultRetryConfig, nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if c.opTimeout != DefaultOpTimeout || c.poolTimeout != DefaultPoolTimeout {
		t.Errorf("zero timeouts must default, got %s/%s", c.opTimeout, c.poolTimeout)
	}
	if err := c.Close(); err != nil {
		t.Errorf("Close = %v, want nil", err)
	}
	var nilClient *Client
	if err := nilClient.Close(); err != nil {
		t.Errorf("nil Close = %v, want nil", err)
	}

	cfg := Config{Addr: "localhost:6380", Slug: "acme", Password: "pw"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.PoolSize != DefaultPoolSize || cfg.PoolTimeout != DefaultPoolTimeout ||
		cfg.DialTimeout != DefaultDialTimeout || cfg.OpTimeout != DefaultOpTimeout {
		t.Errorf("struct-literal zeros must default, got %+v", cfg)
	}
}
