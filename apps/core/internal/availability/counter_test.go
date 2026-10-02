package availability

import (
	"context"
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"time"
)

// TestIdentityHash is the fingerprint contract: deterministic,
// fixed-shape (64 hex), separator-safe (no kid/sub-boundary
// collision), and PII-free output (raw values absent).
func TestIdentityHash(t *testing.T) {
	h1 := IdentityHash("tenant-acme", "user-123")
	h2 := IdentityHash("tenant-acme", "user-123")
	if h1 != h2 {
		t.Fatal("IdentityHash must be deterministic")
	}
	if len(h1) != 64 {
		t.Fatalf("IdentityHash must be 64 hex chars, got %q", h1)
	}
	for _, r := range h1 {
		if !strings.ContainsRune("0123456789abcdef", r) {
			t.Fatalf("IdentityHash must be lowercase hex, got %q", h1)
		}
	}
	if IdentityHash("tenant-acme", "user-123") == IdentityHash("tenant-acme", "user-124") {
		t.Fatal("distinct identities must hash distinctly")
	}
	// Separator safety: boundary-shifted pairs must not collide.
	if IdentityHash("a\x00b", "c") == IdentityHash("a", "\x00bc") {
		t.Fatal("kid/sub boundary collision in IdentityHash")
	}
	for _, raw := range []string{"tenant-acme", "user-123"} {
		if strings.Contains(h1, raw) {
			t.Fatalf("raw identity %q present in hash output", raw)
		}
	}
}

// TestInMemoryCounterIncrements proves the fake counts per identity:
// first call creates at 1, later calls increment, identities are
// isolated.
func TestInMemoryCounterIncrements(t *testing.T) {
	f := NewInMemoryCounter()
	ctx := context.Background()
	sustained := Window{TTL: time.Minute}
	for _, want := range []int64{1, 2, 3} {
		got, err := f.Incr(ctx, CounterKey{Tenant: "acme", Subject: "caller-1"}, sustained)
		if err != nil {
			t.Fatal(err)
		}
		if got.Count != want {
			t.Fatalf("incr %d: got %d", want, got.Count)
		}
		if got.ResetIn <= 0 {
			t.Fatalf("incr %d: ResetIn = %s, want armed window", want, got.ResetIn)
		}
	}
	got, err := f.Incr(ctx, CounterKey{Tenant: "acme", Subject: "caller-2"}, sustained)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 1 {
		t.Fatalf("distinct identity must start at 1, got %d", got.Count)
	}
	got, err = f.Incr(ctx, CounterKey{Tenant: "other-tenant", Subject: "caller-1"}, sustained)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 1 {
		t.Fatalf("distinct tenant must start at 1, got %d", got.Count)
	}
}

// TestInMemoryCounterExpiry proves fixed-window semantics with an
// injectable clock: after the TTL the counter restarts at 1 (no
// sliding extension).
func TestInMemoryCounterExpiry(t *testing.T) {
	f := NewInMemoryCounter()
	now := time.Now()
	f.now = func() time.Time { return now }
	ctx := context.Background()
	key := CounterKey{Tenant: "acme", Subject: "caller-1"}
	sustained := Window{TTL: time.Minute}
	if _, err := f.Incr(ctx, key, sustained); err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Second)
	if s, err := f.Incr(ctx, key, sustained); err != nil || s.Count != 2 {
		t.Fatalf("within window: got (%d, %v), want (2, nil)", s.Count, err)
	}
	now = now.Add(61 * time.Second)
	if s, err := f.Incr(ctx, key, sustained); err != nil || s.Count != 1 {
		t.Fatalf("past window: got (%d, %v), want (1, nil)", s.Count, err)
	}
}

// TestInMemoryCounterValidation proves the fake mirrors production
// validation parity: empty identity, bad target/window segments,
// and non-positive TTL are rejected before state changes.
func TestInMemoryCounterValidation(t *testing.T) {
	f := NewInMemoryCounter()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		key    CounterKey
		window Window
	}{
		"empty tenant":     {key: CounterKey{Tenant: "", Subject: "s"}, window: Window{TTL: time.Minute}},
		"empty subject":    {key: CounterKey{Tenant: "k", Subject: ""}, window: Window{TTL: time.Minute}},
		"zero ttl":         {key: CounterKey{Tenant: "k", Subject: "s"}, window: Window{TTL: 0}},
		"negative ttl":     {key: CounterKey{Tenant: "k", Subject: "s"}, window: Window{TTL: -time.Second}},
		"smuggled target":  {key: CounterKey{Tenant: "k", Subject: "s", Target: "p:1"}, window: Window{TTL: time.Minute}},
		"smuggled window":  {key: CounterKey{Tenant: "k", Subject: "s"}, window: Window{Name: "bur st", TTL: time.Minute}},
		"uppercase window": {key: CounterKey{Tenant: "k", Subject: "s"}, window: Window{Name: "Burst", TTL: time.Minute}},
	} {
		if _, err := f.Incr(ctx, tc.key, tc.window); err == nil {
			t.Errorf("%s: expected validation error, got nil", name)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.Incr(cancelled, CounterKey{Tenant: "k", Subject: "s"}, Window{TTL: time.Minute}); err == nil {
		t.Error("cancelled ctx: expected validation error, got nil")
	}
	if n := len(f.counts); n != 0 {
		t.Fatalf("rejected increments must not create state, have %d entries", n)
	}
}

// TestCounterPortImportDiscipline is the ADR-015 D6 mechanical guard
// for the consumer port: counter.go (port + fake) imports stdlib
// only, so the rate-limit seam never drags a client, framework, or
// transport dependency into consumer packages or their unit tests.
func TestCounterPortImportDiscipline(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "counter.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range f.Imports {
		path := strings.Trim(imp.Path.Value, `"`)
		if strings.Contains(path, ".") {
			t.Errorf("counter.go imports non-stdlib %q: the consumer port must stay dependency-free (ADR-015 D1)", path)
		}
	}
}
