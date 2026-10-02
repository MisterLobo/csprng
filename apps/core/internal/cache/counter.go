package cache

import (
	"context"
	"fmt"

	"github.com/csprng/core/internal/availability"
)

// RateLimitCounter is the Valkey-backed availability.Counter: the
// `{slug}:ratelimit:api:consumer:{hash}` family (ADR-023) extended
// additively per ADR-028 D3 with `:provider:{provider_id}` and
// `:w:{window}` segments. The slug is bound at construction; the
// caller passes raw kid/sub per call and the adapter hashes them
// (availability.IdentityHash) so raw identity never becomes key
// material.
//
// Rollout posture (ADR-028 D7): the caller-tier sustained key is
// byte-identical to the pre-amendment key, so additions are
// rollout-free — an amended replica and a pre-amendment replica
// charge the same bucket for the same identity, and no ceiling is
// ever the sum of two key formats. Eviction posture: Valkey runs
// allkeys-lru, so under memory pressure any counter (or slot-cache
// entry) may be evicted early; the failure direction is
// under-enforcement only, never over-denial.
//
// Fail-closed: any error from Incr means "counter unavailable" and
// the consumer MUST deny (ADR-023:106). A nil *RateLimitCounter
// fails closed too (see DisabledCounter for the explicit stub).
type RateLimitCounter struct {
	client *Client
}

// NewRateLimitCounter binds client to the rate-limit family. client
// must already be slug-bound (Dial/Scoped); a nil client is
// rejected — use DisabledCounter when the backend is unavailable so
// the failure is explicit, not a nil dereference.
func NewRateLimitCounter(client *Client) (*RateLimitCounter, error) {
	if client == nil {
		return nil, &Error{Op: "INCR", Kind: KindUnknown, err: fmt.Errorf("rate-limit counter requires a client (nil denied — use DisabledCounter for explicit fail-closed)")}
	}
	return &RateLimitCounter{client: client}, nil
}

// Incr implements availability.Counter: hashing + dimensioned key
// build + atomic increment with the PTTL-derived reset in the same
// script. Validation (empty identity, window/target segments,
// non-positive TTL) runs before any wire is touched.
func (r *RateLimitCounter) Incr(ctx context.Context, key availability.CounterKey, window availability.Window) (availability.Sample, error) {
	if r == nil || r.client == nil {
		return availability.Sample{}, &Error{Op: "INCR", Kind: KindPoolExhausted, err: fmt.Errorf("rate-limit counter unavailable (nil backend — deny)")}
	}
	if err := ctx.Err(); err != nil {
		return availability.Sample{}, wrap("INCR", err, err)
	}
	if key.Tenant == "" || key.Subject == "" {
		return availability.Sample{}, &Error{Op: "INCR", Kind: KindUnknown, err: fmt.Errorf("tenant and subject are required")}
	}
	wire, err := RateLimitKeyForTarget(r.client.slug, availability.IdentityHash(key.Tenant, key.Subject), key.Target, window.Name)
	if err != nil {
		return availability.Sample{}, err
	}
	count, resetIn, err := r.client.Incr(ctx, wire, window.TTL)
	if err != nil {
		return availability.Sample{}, err
	}
	return availability.Sample{Count: count, ResetIn: resetIn}, nil
}

// Close implements availability.Counter (releases the pool).
func (r *RateLimitCounter) Close() error {
	if r == nil || r.client == nil {
		return nil
	}
	return r.client.Close()
}

// compile-time conformance: the adapter satisfies the consumer port.
var _ availability.Counter = (*RateLimitCounter)(nil)

// DisabledCounter is the explicit fail-closed Counter: every Incr
// returns the configured (or default) error. It pins the Deps.Cache
// nil-behavior contract — "nil → error, hence deny downstream" —
// as a testable value: inject it wherever the backend is
// unavailable and every consumer denies without special-casing.
type DisabledCounter struct {
	Err error
}

// Incr implements availability.Counter (always fails).
func (d *DisabledCounter) Incr(context.Context, availability.CounterKey, availability.Window) (availability.Sample, error) {
	if d != nil && d.Err != nil {
		return availability.Sample{}, d.Err
	}
	return availability.Sample{}, &Error{Op: "INCR", Kind: KindPoolExhausted, err: fmt.Errorf("rate-limit counter disabled (deny)")}
}

// Close implements availability.Counter (no-op).
func (d *DisabledCounter) Close() error { return nil }

// compile-time conformance: the fail-closed stub satisfies the port.
var _ availability.Counter = (*DisabledCounter)(nil)
