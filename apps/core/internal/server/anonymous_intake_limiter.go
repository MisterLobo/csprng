package server

// Anonymous-intake edge rate gate (TKT-050a §4).
//
// The solo self-join intake is reachable without any bearer
// capability, so its abuse control cannot key on an authenticated
// identity. This limiter keys on the SOURCE-IP HASH instead, with
// sustained/burst tiers mirroring the consumer precedent
// (availability.ConsumerSustainedLimit/BurstLimit over
// SustainedWindow/BurstWindow) — the same shape CallerLimiter.Check
// charges, but a deliberately SEPARATE type: CallerLimiter keys on
// authenticated Kid/UserID (availability/query.go:82-96, L5
// withdrawn), which is a type error for an anonymous caller with no
// Kid at all. Reusing it would either bucket every anonymous caller
// into one empty-identity bucket (fail-open collision) or deny them
// all as unavailable (fail-closed, but for the wrong reason and with
// no per-source discrimination).
//
// Key namespacing: CounterKey.Tenant carries the fixed
// anonymousIntakeKeyNamespace (never a real tenant id) and Subject
// carries the IP hash, so anonymous buckets can never collide with
// authenticated caller buckets even though they share the Counter
// port. Raw IPs never become key material or log values — only the
// IdentityHash fingerprint travels.
//
// Posture: every configured counter must be present or the check
// denies (fail-closed); counter errors, zero counts, and unarmed
// resets deny as unavailable, never as over-limit (the B6 rule
// carried across from the query surface). Denials are recorded on
// the availability audit sink with the IPHash dimension when one is
// configured; a nil sink skips the record but still denies (audit
// loss must never promote to allow). The call site maps every denial
// onto the generic recordRateDenied — enumeration-free, same shape
// as the legacy Global/SubLimiter paths in PutRecord.

import (
	"context"
	"errors"
	"strings"

	"github.com/csprng/core/internal/availability"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
)

// anonymousIntakeKeyNamespace is the fixed CounterKey.Tenant for
// anonymous-intake buckets. It is a key-namespace constant, not a
// tenant: no authenticated caller ever charges under it, so the two
// populations cannot share a bucket.
const anonymousIntakeKeyNamespace = "anonymous-intake"

// AnonymousIntakeLimiter is the edge rate gate for the anonymous
// enrollment intake path. Sustained is mandatory; Burst is optional
// (when nil, only the sustained tier binds). Audit is optional; a
// nil sink skips the denial record without changing the decision.
type AnonymousIntakeLimiter struct {
	Sustained availability.Counter
	Burst     availability.Counter
	Audit     availability.AuditSink
}

var (
	errIntakeRateLimited        = errors.New("server: anonymous intake rate limit exceeded")
	errIntakeLimiterUnavailable = errors.New("server: anonymous intake limiter unavailable")
)

// Check consumes the sustained and (when configured) burst buckets
// for one source-IP hash. A nil limiter, a nil sustained counter, an
// empty hash, a counter error, a zero count, or an unarmed reset all
// deny fail-closed; only a charge under every configured ceiling
// allows.
func (l *AnonymousIntakeLimiter) Check(ctx context.Context, ipHash string) error {
	if l == nil || l.Sustained == nil || ipHash == "" {
		l.recordDeny(ipHash, errIntakeLimiterUnavailable)
		return errIntakeLimiterUnavailable
	}
	key := availability.CounterKey{Tenant: anonymousIntakeKeyNamespace, Subject: ipHash}
	sustained, err := l.Sustained.Incr(ctx, key, availability.Window{TTL: availability.SustainedWindow})
	if err != nil || sustained.Count <= 0 {
		l.recordDeny(ipHash, errIntakeLimiterUnavailable)
		return errIntakeLimiterUnavailable
	}
	if sustained.ResetIn <= 0 {
		l.recordDeny(ipHash, errIntakeLimiterUnavailable)
		return errIntakeLimiterUnavailable
	}
	if sustained.Count > availability.ConsumerSustainedLimit {
		l.recordDeny(ipHash, errIntakeRateLimited)
		return errIntakeRateLimited
	}
	if l.Burst != nil {
		burst, burstErr := l.Burst.Incr(ctx, key, availability.Window{Name: "burst", TTL: availability.BurstWindow})
		if burstErr != nil || burst.Count <= 0 {
			l.recordDeny(ipHash, errIntakeLimiterUnavailable)
			return errIntakeLimiterUnavailable
		}
		if burst.ResetIn <= 0 {
			l.recordDeny(ipHash, errIntakeLimiterUnavailable)
			return errIntakeLimiterUnavailable
		}
		if burst.Count > availability.ConsumerBurstLimit {
			l.recordDeny(ipHash, errIntakeRateLimited)
			return errIntakeRateLimited
		}
	}
	return nil
}

func (l *AnonymousIntakeLimiter) recordDeny(ipHash string, cause error) {
	if l == nil || l.Audit == nil {
		return
	}
	action, outcome, reason := "enrollment.intake.rate_limited", "rate-limited", "RATE_LIMITED"
	if errors.Is(cause, errIntakeLimiterUnavailable) {
		action, outcome, reason = "enrollment.intake.rate_limiter_unavailable", "unavailable", "RATE_LIMIT_UNAVAILABLE"
	}
	l.Audit.Record(availability.SanitizeAuditEvent(availability.AuditEvent{
		Action:       action,
		ResourceType: "enrollment",
		ResourceID:   anonymousIntakeKeyNamespace,
		Reason:       reason,
		Status:       429,
		Outcome:      outcome,
		IPHash:       ipHash,
	}))
}

// anonymousIntakeIPHash resolves the source-IP hash for the intake
// edge: the first X-Forwarded-For hop when a mesh peer forwards it,
// else the gRPC peer address. The raw IP is hashed at the boundary
// (availability.IdentityHash under the intake namespace) so it never
// reaches counter keys, audit values, or logs in the clear. Empty
// when no source is visible at all — Check denies empty hashes
// fail-closed rather than bucketing the unknown.
//
// Follow-up: mesh peers (gateway/Signal) must forward the end-user
// client IP on this path; until they do, a shared egress collapses
// onto one bucket (safe direction: over-limiting, never
// under-limiting).
func anonymousIntakeIPHash(ctx context.Context) string {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if vs := md.Get("x-forwarded-for"); len(vs) > 0 {
			if first := strings.TrimSpace(strings.Split(vs[0], ",")[0]); first != "" {
				return availability.IdentityHash(anonymousIntakeKeyNamespace, first)
			}
		}
	}
	if p, ok := peer.FromContext(ctx); ok && p.Addr != nil {
		if addr := strings.TrimSpace(p.Addr.String()); addr != "" {
			return availability.IdentityHash(anonymousIntakeKeyNamespace, addr)
		}
	}
	return ""
}
