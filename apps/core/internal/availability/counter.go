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
// The port was amended by ADR-028 (accepted 2026-10-02) and built by
// TKT-206b: CounterKey carries caller×target semantics, Window
// carries the fixed-window identity, and Sample carries the count
// plus the PTTL-derived reset. Any further widening of the port
// surface needs a ticket + ADR amendment (frozen-surface rule per
// ADR-015 D2), recorded in both tickets' decision logs.
package availability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sync"
	"time"
)

// Counter is the consumer-owned rate-limit counter port (TKT-163
// proposal, TKT-153 acceptance, ADR-028 amendment, TKT-206b build).
// Implementations back it with Valkey (production) or process
// memory (tests).
//
// Contract:
//   - Incr atomically increments the bucket identified by key +
//     window, creating it with window.TTL on first increment. The
//     TTL must be positive (the window is owned by the consumer per
//     TKT-147; the adapter never coerces it).
//   - Identity material is hashed before it becomes key material
//     (see IdentityHash): raw kid/sub values never appear in
//     key names or stored values. Target travels on its own field,
//     never smuggled into Subject (TKT-153:100 disposition, upheld
//     by ADR-028 D1).
//   - One Incr call costs one Valkey round trip (NUMKEYS 1 per the
//     TKT-206b conformance ruling); a fully-dimensioned request is
//     3–4 Incr calls in 2 phases, never one round trip.
//   - ANY error means "counter unavailable" and the consumer MUST
//     deny (fail-closed per ADR-023:106). A miss is N/A: counters
//     are written, not read-through.
//   - Close releases the backing pool. A nil Counter means
//     unconfigured: callers must treat it as permanently
//     unavailable (deny), never as allow.
//
// The surface is frozen at these two methods through TKT-206b; any
// addition needs a ticket + ADR amendment, not a silent widening.
type Counter interface {
	Incr(ctx context.Context, key CounterKey, window Window) (Sample, error)
	Close() error
}

// CounterKey identifies the bucket a request charges. It carries
// semantics only — never key material: hashing, segmentation, and
// the {slug}: prefix stay in the adapter (ADR-023:29, ADR-023:92).
//
//   - Tenant  : authenticated tenant (kid). NEVER a JWT signing-key
//     id (availability/ports.go:13-19). Empty is rejected.
//   - Subject : authenticated subject (sub). Empty is rejected.
//   - Target  : provider id. EMPTY ⇒ caller-tier bucket (L1/L3/L4);
//     NON-EMPTY ⇒ caller×target bucket (L2).
type CounterKey struct {
	Tenant  string
	Subject string
	Target  string
}

// Window is a named fixed window. Name is part of the key, so two
// windows over one CounterKey are two buckets — this is what makes
// the 10s burst tier expressible through a single method. TTL is
// consumer-owned and armed at creation only, never refreshed
// (ADR-023:30).
//
// Name "" is the sustained caller window (the :w: segment is
// omitted entirely); "burst" is the 10s tier. A non-empty Name is a
// segment-safe token — a :/* /whitespace-bearing value is
// separator smuggling, rejected, never escaped.
type Window struct {
	Name string
	TTL  time.Duration
}

// Sample is one increment observation. A struct, not a bare int64,
// so additive growth (reset metadata today, eviction flags later)
// does not break the port a second time.
type Sample struct {
	Count   int64         // post-increment count
	ResetIn time.Duration // remaining window; <= 0 ⇒ no TTL armed (see below)
}

// windowNameRegex admits the empty sustained default or a
// segment-safe token (ADR-028 D2/D3, B1 correction 2026-10-02: the
// superseded ^[a-z0-9-]{1,32}$ rejected "" and would have denied
// every sustained charge).
var windowNameRegex = regexp.MustCompile(`^([a-z0-9-]{1,32})?$`)

// counterTargetRegex admits literal provider ids (UUID shape after
// the TKT-154 sweep; the same charset covers the TKT-148/TKT-154
// TEXT window — TKT-153:119,130-131).
var counterTargetRegex = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidateWindowName rejects separator-smuggling window names
// before any wire is touched. Empty (the sustained default) is
// accepted.
func ValidateWindowName(name string) error {
	if !windowNameRegex.MatchString(name) {
		return fmt.Errorf("availability: counter window name %q must be empty or match [a-z0-9-], 1-32 chars", name)
	}
	return nil
}

// ValidateCounterTarget rejects separator-smuggling provider ids
// before any wire is touched. Empty (the caller-tier default) is
// accepted.
func ValidateCounterTarget(target string) error {
	if target == "" {
		return nil
	}
	if !counterTargetRegex.MatchString(target) {
		return fmt.Errorf("availability: counter target %q must match [A-Za-z0-9_-], 1-64 chars", target)
	}
	return nil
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
// rejected, window/target segments validated) so consumer tests
// catch misuse hermetically, and it keys entries by identity ⊕
// target ⊕ window name so even process memory never indexes raw
// identity material and two windows over one identity are two
// buckets (ADR-028 D2/D4).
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
func (f *InMemoryCounter) Incr(ctx context.Context, key CounterKey, window Window) (Sample, error) {
	if err := ctx.Err(); err != nil {
		return Sample{}, fmt.Errorf("availability: counter incr: %w", err)
	}
	if key.Tenant == "" || key.Subject == "" {
		return Sample{}, fmt.Errorf("availability: counter incr: tenant and subject are required")
	}
	if err := ValidateCounterTarget(key.Target); err != nil {
		return Sample{}, fmt.Errorf("availability: counter incr: %w", err)
	}
	if err := ValidateWindowName(window.Name); err != nil {
		return Sample{}, fmt.Errorf("availability: counter incr: %w", err)
	}
	if window.TTL <= 0 {
		return Sample{}, fmt.Errorf("availability: counter incr: ttl must be positive, got %s", window.TTL)
	}
	if f == nil {
		return Sample{}, fmt.Errorf("availability: counter incr: nil counter (unconfigured)")
	}
	now := f.now
	if now == nil {
		now = time.Now
	}
	// Identity ⊕ target ⊕ window: the caller-tier sustained bucket
	// (target "", name "") is exactly IdentityHash(kid, sub) with
	// two empty segments, so it can never collide with a target or
	// burst bucket, and raw identity never becomes map-key material.
	mapKey := IdentityHash(key.Tenant, key.Subject) + "\x00" + key.Target + "\x00" + window.Name
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.counts == nil {
		f.counts = make(map[string]*counterEntry)
	}
	e, ok := f.counts[mapKey]
	if !ok || !now().Before(e.expiresAt) {
		e = &counterEntry{expiresAt: now().Add(window.TTL)}
		f.counts[mapKey] = e
	}
	e.count++
	return Sample{Count: e.count, ResetIn: e.expiresAt.Sub(now())}, nil
}

// Close implements Counter (no-op: no pool behind process memory).
func (f *InMemoryCounter) Close() error { return nil }

// compile-time conformance: the fake satisfies the consumer port.
var _ Counter = (*InMemoryCounter)(nil)
