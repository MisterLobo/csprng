package cache

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/availability"
)

// TestRateLimitKeyGrammar proves the ADR-028 D3 key grammar on the
// wire for all four bucket shapes, and that separator smuggling in
// either new segment is rejected before any wire is touched.
func TestRateLimitKeyGrammar(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	r, err := NewRateLimitCounter(c)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	digest := availability.IdentityHash("tenant-acme", "caller-1")
	target := "11111111-1111-4111-8111-111111111111"

	shapes := []struct {
		name   string
		key    availability.CounterKey
		window availability.Window
		want   string
	}{
		{
			name:   "caller sustained",
			key:    availability.CounterKey{Tenant: "tenant-acme", Subject: "caller-1"},
			window: availability.Window{TTL: time.Minute},
			want:   "{acme}:ratelimit:api:consumer:" + digest,
		},
		{
			name:   "caller burst",
			key:    availability.CounterKey{Tenant: "tenant-acme", Subject: "caller-1"},
			window: availability.Window{Name: "burst", TTL: 10 * time.Second},
			want:   "{acme}:ratelimit:api:consumer:" + digest + ":w:burst",
		},
		{
			name:   "caller x target",
			key:    availability.CounterKey{Tenant: "tenant-acme", Subject: "caller-1", Target: target},
			window: availability.Window{TTL: time.Minute},
			want:   "{acme}:ratelimit:api:consumer:" + digest + ":provider:" + target,
		},
		{
			name:   "caller x target burst",
			key:    availability.CounterKey{Tenant: "tenant-acme", Subject: "caller-1", Target: target},
			window: availability.Window{Name: "burst", TTL: 10 * time.Second},
			want:   "{acme}:ratelimit:api:consumer:" + digest + ":provider:" + target + ":w:burst",
		},
	}
	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			if _, err := r.Incr(ctx, shape.key, shape.window); err != nil {
				t.Fatal(err)
			}
		})
	}
	wires := map[string]bool{}
	for _, cmd := range f.ops("EVALSHA") {
		if len(cmd) != 5 {
			t.Fatalf("EVALSHA wire shape wrong: %q", cmd)
		}
		wires[cmd[3]] = true
	}
	for _, shape := range shapes {
		if !wires[shape.want] {
			t.Errorf("shape %q: key %q missing from wire %v", shape.name, shape.want, wires)
		}
	}

	// Separator smuggling in either new segment is rejected with no
	// wire call.
	before := len(f.ops("EVALSHA")) + len(f.ops("EVAL"))
	for _, tc := range []struct {
		name   string
		key    availability.CounterKey
		window availability.Window
	}{
		{"colon target", availability.CounterKey{Tenant: "k", Subject: "s", Target: "p:1"}, availability.Window{TTL: time.Minute}},
		{"space target", availability.CounterKey{Tenant: "k", Subject: "s", Target: "p 1"}, availability.Window{TTL: time.Minute}},
		{"star target", availability.CounterKey{Tenant: "k", Subject: "s", Target: "p*1"}, availability.Window{TTL: time.Minute}},
		{"long target", availability.CounterKey{Tenant: "k", Subject: "s", Target: strings.Repeat("a", 65)}, availability.Window{TTL: time.Minute}},
		{"colon window", availability.CounterKey{Tenant: "k", Subject: "s"}, availability.Window{Name: "bur:st", TTL: time.Minute}},
		{"space window", availability.CounterKey{Tenant: "k", Subject: "s"}, availability.Window{Name: "bur st", TTL: time.Minute}},
		{"star window", availability.CounterKey{Tenant: "k", Subject: "s"}, availability.Window{Name: "bur*st", TTL: time.Minute}},
		{"uppercase window", availability.CounterKey{Tenant: "k", Subject: "s"}, availability.Window{Name: "Burst", TTL: time.Minute}},
	} {
		if _, err := r.Incr(ctx, tc.key, tc.window); err == nil {
			t.Errorf("%s: want rejection, got nil", tc.name)
		}
	}
	if got := len(f.ops("EVALSHA")) + len(f.ops("EVAL")); got != before {
		t.Errorf("smuggled segments reached the wire: %d incr commands before, %d after", before, got)
	}
}

// TestRateLimitWindowNameValidation proves the B1 empty-Name gate:
// Window{Name: ""} is accepted and reaches the wire with no :w:
// segment, byte-equal to RateLimitKey; "burst" is accepted;
// separator-smuggling names are rejected with no wire call.
func TestRateLimitWindowNameValidation(t *testing.T) {
	// The B1 rule pinned at its definition site: empty (the
	// sustained default) and "burst" validate; the superseded
	// ^[a-z0-9-]{1,32}$ fails the empty case (demonstrate-by-revert).
	if err := availability.ValidateWindowName(""); err != nil {
		t.Fatalf("empty window name must validate: %v", err)
	}
	if err := availability.ValidateWindowName("burst"); err != nil {
		t.Fatalf("burst window name must validate: %v", err)
	}
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	r, err := NewRateLimitCounter(c)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	kid, sub := "tenant-acme", "caller-1"

	if _, err := r.Incr(ctx, availability.CounterKey{Tenant: kid, Subject: sub}, availability.Window{TTL: time.Minute}); err != nil {
		t.Fatalf("empty window name must be accepted: %v", err)
	}
	want, err := RateLimitKey(c.slug, availability.IdentityHash(kid, sub))
	if err != nil {
		t.Fatal(err)
	}
	shaCmds := f.ops("EVALSHA")
	if len(shaCmds) != 1 || shaCmds[0][3] != want {
		t.Fatalf("empty-name wire key = %q, want byte-equal RateLimitKey %q", shaCmds, want)
	}
	if strings.Contains(shaCmds[0][3], ":w:") {
		t.Fatalf("empty window name must omit the :w: segment, got %q", shaCmds[0][3])
	}

	if _, err := r.Incr(ctx, availability.CounterKey{Tenant: kid, Subject: sub}, availability.Window{Name: "burst", TTL: 10 * time.Second}); err != nil {
		t.Fatalf("burst window name must be accepted: %v", err)
	}
	shaCmds = f.ops("EVALSHA")
	if len(shaCmds) != 2 || !strings.HasSuffix(shaCmds[1][3], ":w:burst") {
		t.Fatalf("burst wire key = %q, want :w:burst suffix", shaCmds)
	}

	before := len(shaCmds) + len(f.ops("EVAL"))
	for _, name := range []string{":", "bur:st", "bur st", "bur*st", "Burst", strings.Repeat("a", 33)} {
		if _, err := r.Incr(ctx, availability.CounterKey{Tenant: kid, Subject: sub}, availability.Window{Name: name, TTL: time.Minute}); err == nil {
			t.Errorf("window name %q: want rejection, got nil", name)
		}
	}
	if got := len(f.ops("EVALSHA")) + len(f.ops("EVAL")); got != before {
		t.Errorf("rejected window names reached the wire: %d before, %d after", before, got)
	}
}

// TestIncrWrongTypeDoesNotDoubleCount is the C6/NUMKEYS 1 tripwire:
// a server -WRONGTYPE proves INCR refused before mutating (INCR is
// the script's first and only mutating command), so the retryable
// classification rides the budget — and the server-side increment
// total stays 0 across every retried attempt. With an N-key script
// the first key would be left incremented and this test would fail
// loudly instead of passing silently.
func TestIncrWrongTypeDoesNotDoubleCount(t *testing.T) {
	f := newFakeValkey(t)
	f.failAlways = map[string]string{"EVALSHA": "-WRONGTYPE Operation against a key holding the wrong kind of value\r\n"}
	c := pipeClient(t, f, "", "", nil, nil)
	if _, _, err := c.Incr(context.Background(), "{acme}:c", time.Minute); err == nil {
		t.Fatal("WRONGTYPE Incr: want error, got nil")
	}
	// The error is still classified retryable: the client rides the
	// attempt budget (3 EVALSHAs on the test pipe) instead of
	// stopping after one.
	if got := len(f.ops("EVALSHA")); got != 3 {
		t.Errorf("WRONGTYPE must ride the retry budget: %d EVALSHAs, want 3", got)
	}
	f.mu.Lock()
	var total int64
	for _, e := range f.counters {
		total += e.n
	}
	keys := len(f.counters)
	f.mu.Unlock()
	if keys != 0 || total != 0 {
		t.Errorf("server-side increments = %d across %d keys, want 0 (proven unexecuted)", total, keys)
	}
}

// TestIncrFirstIncrementReturnsArmedTTL proves D5's read-after-arm
// ordering hermetically: the first increment reports ResetIn ≈
// ttl (never 0), so the consumer never maps a fresh bucket to
// RATE_LIMIT_UNAVAILABLE.
func TestIncrFirstIncrementReturnsArmedTTL(t *testing.T) {
	f := newFakeValkey(t)
	c := pipeClient(t, f, "", "", nil, nil)
	ctx := context.Background()
	key := "{acme}:ratelimit:api:consumer:abc123"

	n, resetIn, err := c.Incr(ctx, key, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("first Incr = %d, want 1", n)
	}
	if resetIn <= 0 {
		t.Fatalf("first Incr ResetIn = %s, want armed TTL (a 0 here denies every fresh bucket)", resetIn)
	}
	if resetIn > time.Minute {
		t.Fatalf("first Incr ResetIn = %s, want <= ttl", resetIn)
	}
	n, resetIn, err = c.Incr(ctx, key, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("second Incr = %d, want 2", n)
	}
	if resetIn <= 0 || resetIn > time.Minute {
		t.Fatalf("second Incr ResetIn = %s, want (0, ttl]", resetIn)
	}
}
