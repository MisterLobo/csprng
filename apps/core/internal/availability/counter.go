// Package availability owns the availability-query consumer surface
// (TKT-147 design, TKT-153 build): rate limiting, pagination caps,
// caller authZ views, and bulk-export refusal.
//
// This file carries the Counter port proposal authored by TKT-163
// (pooled Valkey client) for TKT-153's acceptance: authorship here,
// ownership there. The interface lives with the consumer per ADR-015
// D2 (ports are domain/consumer-owned); the Valkey-backed adapter
// lives in internal/cache and conforms to this shape, as does the
// InMemoryCounter fake below (DenialSink + RecordingSink precedent
// in internal/bookingconfig).
//
// Whichever slice starts second conforms to the shape landed here;
// any widening of the port surface needs a ticket + ADR amendment
// (frozen-surface rule per ADR-015 D2), recorded in both tickets'
// decision logs.
package availability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// Counter is the consumer-owned rate-limit counter port (TKT-163
// proposal, TKT-153 acceptance). Implementations back it with Valkey
// (production) or process memory (tests).
//
// Contract:
//   - Incr atomically increments the caller counter for the given
//     tenant (kid) + caller (sub) identity, creating it with ttl on
//     first increment. ttl must be positive (the window is owned by
//     the consumer per TKT-147; the adapter never coerces it).
//   - Identity material is hashed before it becomes key material
//     (see IdentityHash): raw kid/sub values never appear in
//     key names or stored values.
//   - ANY error means "counter unavailable" and the consumer MUST
//     deny (fail-closed per ADR-023:106). A miss is N/A: counters
//     are written, not read-through.
//   - Close releases the backing pool. A nil Counter means
//     unconfigured: callers must treat it as permanently
//     unavailable (deny), never as allow.
//
// The surface is frozen at these two methods through TKT-153; any
// addition needs a ticket + ADR amendment, not a silent widening.
type Counter interface {
	Incr(ctx context.Context, kid, sub string, ttl time.Duration) (int64, error)
	Close() error
}

// IdentityHash returns the hex SHA-256 of kid + sub joined by a NUL
// separator. It is the log-safe, key-safe identity fingerprint:
// fingerprints appear in keys, logs, and metrics while raw kid/sub
// values never do.
//
// Precedent: authz.TokenFingerprint (mint.go) — hex(SHA-256(raw))
// as the log-safe token identifier. The kid + sub join follows the
// ADR-023 PII rule (b): bare enumerable identifiers in key names
// are denied by default, so the pair is hashed, not concatenated
// into the key.
//
// The NUL separator keeps (kid="a\x00b", sub="c") distinct from
// (kid="a", sub="\x00bc") — plain concatenation would collide them.
func IdentityHash(kid, sub string) string {
	sum := sha256.Sum256([]byte(kid + "\x00" + sub))
	return hex.EncodeToString(sum[:])
}

// InMemoryCounter is the in-memory Counter test fake. It mirrors the
// production validation discipline (empty identity rejected, TTL ≤ 0
// rejected) so consumer tests catch misuse hermetically, and it keys
// entries by IdentityHash so even process memory never indexes raw
// identity material.
//
// It is a testable seam per the ticket's fakeable-store requirement.
// Not safe for production rate limiting (per-process memory cannot
// be shared across instances — ADR-023's own rationale for
// rejecting a shared in-memory cache).
type InMemoryCounter struct {
	mu     sync.Mutex
	counts map[string]*counterEntry
	now    func() time.Time
}

type counterEntry struct {
	count     int64
	expiresAt time.Time
}

// NewInMemoryCounter returns an empty fake using time.Now.
func NewInMemoryCounter() *InMemoryCounter {
	return &InMemoryCounter{counts: make(map[string]*counterEntry), now: time.Now}
}

// Incr implements Counter.
func (f *InMemoryCounter) Incr(ctx context.Context, kid, sub string, ttl time.Duration) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("availability: counter incr: %w", err)
	}
	if kid == "" || sub == "" {
		return 0, fmt.Errorf("availability: counter incr: kid and sub are required")
	}
	if ttl <= 0 {
		return 0, fmt.Errorf("availability: counter incr: ttl must be positive, got %s", ttl)
	}
	if f == nil {
		return 0, fmt.Errorf("availability: counter incr: nil counter (unconfigured)")
	}
	now := f.now
	if now == nil {
		now = time.Now
	}
	key := IdentityHash(kid, sub)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.counts == nil {
		f.counts = make(map[string]*counterEntry)
	}
	e, ok := f.counts[key]
	if !ok || !now().Before(e.expiresAt) {
		e = &counterEntry{expiresAt: now().Add(ttl)}
		f.counts[key] = e
	}
	e.count++
	return e.count, nil
}

// Close implements Counter (no-op: no pool behind process memory).
func (f *InMemoryCounter) Close() error { return nil }

// compile-time conformance: the fake satisfies the consumer port.
var _ Counter = (*InMemoryCounter)(nil)
