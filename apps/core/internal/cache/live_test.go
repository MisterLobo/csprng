//go:build livevalkey

package cache

// Live Valkey gate (TKT-163 test contract): behind build tag
// `livevalkey` AND env `CSPRNG_LIVE_VALKEY=1` (TLS 6380 + AUTH from
// env via LoadConfigFromEnv — the production construction path).
// Isolated namespace `{slug}:tkt163:*` (+ the ratelimit family
// under the same slug); exact cleanup (defer-DEL of created keys,
// namespace probe after). Service unavailable with the tag set
// FAILS, never skips — silent passes are forbidden.
//
// Default CI (`go test ./...` without tag/env) never compiles this
// file and never touches the network.

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/csprng/core/internal/availability"
)

// liveSlug is the isolated test tenant: every key this gate
// creates lives under {tkt163live}: and is deleted after.
const liveSlug = "tkt163live"

// requireLive fails (never skips) when the live gate is not
// armed: with the tag set, an unarmed gate is a misconfigured run,
// not a pass.
func requireLive(t *testing.T) {
	t.Helper()
	if os.Getenv("CSPRNG_LIVE_VALKEY") != "1" {
		t.Fatal("live Valkey gate requires CSPRNG_LIVE_VALKEY=1 (tag set without env FAILS, never skips)")
	}
}

// liveClient dials the production construction path
// (LoadConfigFromEnv → Dial with fail-fast Ping).
func liveClient(t *testing.T) *Client {
	t.Helper()
	requireLive(t)
	cfg, err := LoadConfigFromEnv(liveSlug)
	if err != nil {
		t.Fatalf("live config: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := Dial(ctx, cfg)
	if err != nil {
		t.Fatalf("live dial (kind=%s): %v", KindOf(err), err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// liveKeys tracks created keys: cleanup DELs each, then probes
// each with GET to prove the namespace is empty (exact cleanup).
func liveKeys(t *testing.T, c *Client, keys ...string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		for _, k := range keys {
			if err := c.Del(ctx, k); err != nil {
				t.Errorf("cleanup DEL %q: %v", k, err)
			}
		}
		for _, k := range keys {
			_, found, err := c.Get(ctx, k)
			if err != nil {
				t.Errorf("cleanup probe GET %q: %v", k, err)
			} else if found {
				t.Errorf("cleanup probe: key %q still present (namespace leak)", k)
			}
		}
	})
}

func TestLivePing(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("live PING (kind=%s): %v", KindOf(err), err)
	}
}

func TestLiveCounterRoundTrip(t *testing.T) {
	c := liveClient(t)
	r, err := NewRateLimitCounter(c)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	key, err := RateLimitKey(liveSlug, availability.IdentityHash("live", "counter-1"))
	if err != nil {
		t.Fatal(err)
	}
	liveKeys(t, c, key)

	for _, want := range []int64{1, 2} {
		got, err := r.Incr(ctx, availability.CounterKey{Tenant: "live", Subject: "counter-1"}, availability.Window{TTL: time.Minute})
		if err != nil {
			t.Fatalf("live Incr (kind=%s): %v", KindOf(err), err)
		}
		if got.Count != want {
			t.Fatalf("live Incr = %d, want %d", got.Count, want)
		}
		if got.ResetIn <= 0 {
			t.Fatalf("live Incr ResetIn = %s, want armed window", got.ResetIn)
		}
	}
}

func TestLiveCounterTTLExpiry(t *testing.T) {
	c := liveClient(t)
	r, err := NewRateLimitCounter(c)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	key, err := RateLimitKey(liveSlug, availability.IdentityHash("live", "ttl-window"))
	if err != nil {
		t.Fatal(err)
	}
	liveKeys(t, c, key)

	if s, err := r.Incr(ctx, availability.CounterKey{Tenant: "live", Subject: "ttl-window"}, availability.Window{TTL: time.Second}); err != nil || s.Count != 1 {
		t.Fatalf("live Incr = (%d, %v), want (1, nil)", s.Count, err)
	}
	time.Sleep(1300 * time.Millisecond)
	if s, err := r.Incr(ctx, availability.CounterKey{Tenant: "live", Subject: "ttl-window"}, availability.Window{TTL: time.Second}); err != nil || s.Count != 1 {
		t.Fatalf("post-TTL Incr = (%d, %v), want window reset to (1, nil)", s.Count, err)
	}
}

func TestLiveGetSetDel(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	key := "{" + liveSlug + "}:tkt163:getsetdel"
	liveKeys(t, c, key)

	if err := c.Set(ctx, key, "live-value", time.Minute); err != nil {
		t.Fatalf("live SET (kind=%s): %v", KindOf(err), err)
	}
	v, found, err := c.Get(ctx, key)
	if err != nil || !found || v != "live-value" {
		t.Fatalf("live GET = (%q, %v, %v), want (live-value, true, nil)", v, found, err)
	}
	if err := c.Del(ctx, key); err != nil {
		t.Fatalf("live DEL (kind=%s): %v", KindOf(err), err)
	}
	if _, found, err := c.Get(ctx, key); err != nil || found {
		t.Fatalf("post-DEL GET = (found=%v, err=%v), want miss", found, err)
	}
}

func TestLiveWrongPasswordIsAuthFail(t *testing.T) {
	requireLive(t)
	cfg, err := LoadConfigFromEnv(liveSlug)
	if err != nil {
		t.Fatalf("live config: %v", err)
	}
	cfg.Password = "definitely-wrong-password"
	cfg.UsingDevDefault = false
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := Dial(ctx, cfg)
	if err == nil {
		_ = c.Close()
		t.Fatal("wrong-password dial: want typed auth-fail, got nil")
	}
	if KindOf(err) != KindAuth {
		t.Fatalf("wrong-password kind = %s, want auth-fail (%v)", KindOf(err), err)
	}
}
