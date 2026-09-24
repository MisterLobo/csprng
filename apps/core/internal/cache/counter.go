package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/csprng/core/internal/availability"
)

// RateLimitCounter is the Valkey-backed availability.Counter: the
// `{slug}:ratelimit:api:consumer:{hash}` family (ADR-023) with
// atomic INCR + first-create TTL. The slug is bound at construction;
// the caller passes raw kid/sub per call and the adapter hashes
// them (availability.IdentityHash) so raw identity never becomes
// key material.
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

// Incr implements availability.Counter: hashing + key build +
// atomic increment. Validation (empty identity, non-positive TTL)
// runs before any wire is touched.
func (r *RateLimitCounter) Incr(ctx context.Context, kid, sub string, ttl time.Duration) (int64, error) {
	if r == nil || r.client == nil {
		return 0, &Error{Op: "INCR", Kind: KindPoolExhausted, err: fmt.Errorf("rate-limit counter unavailable (nil backend — deny)")}
	}
	if err := ctx.Err(); err != nil {
		return 0, wrap("INCR", err, err)
	}
	if kid == "" || sub == "" {
		return 0, &Error{Op: "INCR", Kind: KindUnknown, err: fmt.Errorf("kid and sub are required")}
	}
	key, err := RateLimitKey(r.client.slug, availability.IdentityHash(kid, sub))
	if err != nil {
		return 0, err
	}
	return r.client.Incr(ctx, key, ttl)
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
func (d *DisabledCounter) Incr(context.Context, string, string, time.Duration) (int64, error) {
	if d != nil && d.Err != nil {
		return 0, d.Err
	}
	return 0, &Error{Op: "INCR", Kind: KindPoolExhausted, err: fmt.Errorf("rate-limit counter disabled (deny)")}
}

// Close implements availability.Counter (no-op).
func (d *DisabledCounter) Close() error { return nil }

// compile-time conformance: the fail-closed stub satisfies the port.
var _ availability.Counter = (*DisabledCounter)(nil)
