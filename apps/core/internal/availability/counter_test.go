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
	for _, want := range []int64{1, 2, 3} {
		got, err := f.Incr(ctx, "acme", "caller-1", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("incr %d: got %d", want, got)
		}
	}
	got, err := f.Incr(ctx, "acme", "caller-2", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("distinct identity must start at 1, got %d", got)
	}
	got, err = f.Incr(ctx, "other-tenant", "caller-1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("distinct tenant must start at 1, got %d", got)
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
	if _, err := f.Incr(ctx, "acme", "caller-1", time.Minute); err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Second)
	if n, err := f.Incr(ctx, "acme", "caller-1", time.Minute); err != nil || n != 2 {
		t.Fatalf("within window: got (%d, %v), want (2, nil)", n, err)
	}
	now = now.Add(61 * time.Second)
	if n, err := f.Incr(ctx, "acme", "caller-1", time.Minute); err != nil || n != 1 {
		t.Fatalf("past window: got (%d, %v), want (1, nil)", n, err)
	}
}

// TestInMemoryCounterValidation proves the fake mirrors production
// validation parity: empty identity and non-positive TTL are
// rejected before state changes.
func TestInMemoryCounterValidation(t *testing.T) {
	f := NewInMemoryCounter()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		kid, sub string
		ttl      time.Duration
	}{
		"empty kid":     {kid: "", sub: "s", ttl: time.Minute},
		"empty sub":     {kid: "k", sub: "", ttl: time.Minute},
		"zero ttl":      {kid: "k", sub: "s", ttl: 0},
		"negative ttl":  {kid: "k", sub: "s", ttl: -time.Second},
		"cancelled ctx": {kid: "k", sub: "s", ttl: time.Minute},
	} {
		c := ctx
		if name == "cancelled ctx" {
			var cancel context.CancelFunc
			c, cancel = context.WithCancel(ctx)
			cancel()
		}
		if _, err := f.Incr(c, tc.kid, tc.sub, tc.ttl); err == nil {
			t.Errorf("%s: expected validation error, got nil", name)
		}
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
