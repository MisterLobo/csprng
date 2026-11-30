package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// TKT-070 A-narrow: OpaqueRecordService on core :50051 (mesh-internal only)
// ---------------------------------------------------------------------------
//
// Contract (proto/csprng/signal/v1/opaque.proto — shape UNCHANGED by
// this slice): `GetRecord(GetRecordRequest{sub}) →
// GetRecordResponse{record, found}`. The request carries `sub` ONLY
// (Repair R3: tenancy is never caller-presented); Core resolves
// sub→tenant→record server-side via the membership lookup.
//
// Status mapping (gateway translation concern, TKT-059 pattern):
//   - OK + found=true → record served.
//   - OK + found=false → unknown sub, no tenancy, tenant mismatch,
//     or non-UUID sub — INDISTINGUISHABLE (never NOT_FOUND, so the
//     Signal caller keeps its constant-time dummy-record path).
//   - INVALID_ARGUMENT "invalid request" → a sub outside the
//     shared-regime allowlist (empty, overlong, or a shape the
//     shared writer cannot justify — TKT-141 F2; the shape is
//     public, no oracle). Same string the exchange path uses for
//     empty material.
//   - UNAUTHENTICATED / RESOURCE_EXHAUSTED / UNAVAILABLE, all with
//     the single generic body "Authentication failed" → peer
//     denial, rate limit, store outage. A probe learns nothing
//     beyond the code (and the code is inherent: rate-limit and
//     outage signals must stay machine-readable for retries).
//
// Authorization is mTLS Signal-identity-only: where the mesh
// exposes a peer identity (TLS client cert), it MUST be in
// PeerAllowlist; where no identity is exposed (plaintext dev)
// the call fails closed UNLESS AllowPlaintext is set (dev-only
// interim escape hatch, warn-logged, never in production).
//
// Audit: every request logs sub fingerprint (sha256 hex — never
// the raw sub), resolved tenant (or b1/unknown), outcome, and
// latency. Record bytes are NEVER logged, cached, or retained:
// the handler holds no cache (no-cache semantics — every request
// hits the store, pinned by the counting-store test), and the
// limiter keys on the sub fingerprint, not the raw sub.
//
// Signed audit (TKT-049b): every success, denial, and failure
// branch additionally emits via the injected AuditLogger (service
// actor with caller identity, fingerprint resource, tenant_id
// metadata) — except pure rate-limit rejections, which stay
// warn-log-only. Audit errors warn-log and never fail the RPC.

// Generic denials for the record surface. The message is the same
// "Authentication failed" Signal itself uses on this edge, so a
// downstream observer cannot tell which side denied.
var (
	recordAuthDenied     = status.Error(codes.Unauthenticated, "Authentication failed")
	recordRateDenied     = status.Error(codes.ResourceExhausted, "Authentication failed")
	recordUnavailable    = status.Error(codes.Unavailable, "Authentication failed")
	recordInvalidRequest = status.Error(codes.InvalidArgument, "invalid request")
)

// RecordService is the Core record authority backing the
// OpaqueRecordService gRPC server on :50051. It is a thin
// transport adapter: resolve/audit-shape decisions delegate to
// transport-agnostic authz.ResolveRecord — no tenancy,
// validation, or timing logic lives here.
type RecordService struct {
	// Store serves the verifier records (Bun-backed in prod,
	// in-memory in tests). Nil fails every call closed
	// (UNAVAILABLE) — a missing store must never read as
	// "unknown user".
	Store authz.OpaqueRecordStore

	// Repo powers the server-side tenancy derivation (Repair R3)
	// and the exchange-time enablement check. Nil fails closed
	// inside ResolveRecord (UNAVAILABLE, never defaulted).
	Repo authz.MembershipRepository

	// Tenants resolves the TKT-191 tenant channel a read presents
	// (opaque `tenant_id` → the directory row's slug + schema). Same
	// optional-capability shape as AuthGRPCServer.Tenants: never
	// consulted for a channel-less request (so every existing read is
	// unchanged and pays nothing), and fail-closed for a presented one
	// (generic `invalid request`, never a cross-regime fallback).
	Tenants authz.TenantDirectory

	// GlobalLimiter caps the whole surface (flood guard); nil
	// disables. SubLimiter caps per-sub fingerprint (targeted
	// hammering guard); nil disables. Non-nil with max<=0 denies
	// all (fail-closed construction).
	GlobalLimiter *RateLimiter
	SubLimiter    *RateLimiter

	// PeerAllowlist is the mTLS Signal-identity allowlist
	// (expected: ["signal"] or the mesh SPIFFE IDs). Empty
	// identities never match (fail-closed).
	PeerAllowlist []string

	// AllowPlaintext is the dev-only interim escape hatch for
	// plaintext (no-TLS) operation. Default false (fail closed);
	// true warn-logs every plaintext call. Production (mesh
	// mTLS) must leave it false — enforced mesh wiring is a
	// follow-up (see TKT-070 Decision log).
	AllowPlaintext bool

	// PeerIdentity extracts the caller identity from ctx for
	// tests. Nil selects the default TLS-cert extractor
	// (peerIdentityFromTLS).
	PeerIdentity func(ctx context.Context) string
}

// RecordGRPCServer implements csprng.signal.v1.OpaqueRecordService.
type RecordGRPCServer struct {
	signalv1.UnimplementedOpaqueRecordServiceServer

	// Svc is the record authority. Required — a nil service
	// fails every call.
	Svc *RecordService

	// Audit is the structured audit logger (TKT-049b). Nil-safe:
	// if nil, audit calls are no-ops and the legacy ad-hoc log
	// lines remain as a fallback.
	Audit audit.AuditLogger
}

// peerIdentityFromTLS extracts the mTLS peer identity from the
// gRPC context: first DNS SAN, else first URI SAN, else CommonName
// of the leaf client cert. Empty when no TLS identity is exposed
// (plaintext or missing certs) — the handler fails those closed
// unless AllowPlaintext is set.
func peerIdentityFromTLS(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return ""
	}
	ti, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok {
		return ""
	}
	if len(ti.State.PeerCertificates) == 0 {
		return ""
	}
	cert := ti.State.PeerCertificates[0]
	if len(cert.DNSNames) > 0 {
		return cert.DNSNames[0]
	}
	if len(cert.URIs) > 0 {
		return cert.URIs[0].String()
	}
	return cert.Subject.CommonName
}

// recordAuditActor maps the mTLS caller identity onto the audit
// actor: empty (plaintext hatch) becomes "unknown", never "".
func recordAuditActor(caller string) audit.Actor {
	if caller == "" {
		caller = "unknown"
	}
	return audit.Actor{Type: audit.ActorTypeService, ID: caller}
}

// auditLog emits one signed audit event. A nil logger is a no-op
// and an audit error warn-logs without failing the RPC
// (availability posture: audit must never deny a record call).
func (r *RecordGRPCServer) auditLog(ctx context.Context, site, action string, actor audit.Actor, res audit.Resource, opts ...audit.Option) {
	if r == nil || r.Audit == nil {
		return
	}
	if auditErr := r.Audit.Log(ctx, action, actor, res, opts...); auditErr != nil {
		authLogWarn(site+": audit log failed", zap.Error(auditErr), zap.String("action", action))
	}
}

// unknownTenantMeta is the minimal audit metadata for branches
// where tenancy was never resolved (fp is already the resource
// ID, so it is not duplicated here).
func unknownTenantMeta() map[string]interface{} {
	return map[string]interface{}{"tenant_id": "unknown"}
}

// peerAllowed reports whether identity may call GetRecord: listed
// identities pass; empty identity passes only under the plaintext
// escape hatch (warn-logged by the caller).
func (s *RecordService) peerAllowed(identity string) bool {
	if identity == "" {
		return s.AllowPlaintext
	}
	for _, allowed := range s.PeerAllowlist {
		if identity == allowed {
			return true
		}
	}
	return false
}

// GetRecord resolves sub→tenant→record server-side and serves the
// record bytes (found=true) or the indistinguishable dummy shape
// (found=false). Raw record bytes never touch the logs; the audit
// fields are fingerprint + tenant + outcome + latency only.
func (r *RecordGRPCServer) GetRecord(ctx context.Context, req *signalv1.GetRecordRequest) (*signalv1.GetRecordResponse, error) {
	start := time.Now()
	if r == nil || r.Svc == nil {
		return nil, recordUnavailable
	}
	svc := r.Svc

	sub := ""
	if req != nil {
		sub = req.GetSub()
	}
	fp := authz.TokenFingerprint(sub)

	identity := svc.PeerIdentity
	if identity == nil {
		identity = peerIdentityFromTLS
	}
	caller := identity(ctx)
	actor := recordAuditActor(caller)
	if !svc.peerAllowed(caller) {
		authLogWarn("record grpc getrecord: peer denied")
		r.auditLog(ctx, "record grpc getrecord", "record.accessed", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("denied"), audit.WithFailureReason("peer-denied"), audit.WithMetadata(unknownTenantMeta()))
		return nil, recordAuthDenied
	}
	if caller == "" {
		// Plaintext escape hatch taken — loud by design.
		authLogWarn("record grpc getrecord: plaintext call allowed (INTERIM dev-only)")
	}

	if sub == "" || len(sub) > authz.MaxSubLen {
		authLogWarn("record grpc getrecord: invalid sub",
			zap.String("outcome", "invalid"))
		r.auditLog(ctx, "record grpc getrecord", "record.accessed", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("denied"), audit.WithFailureReason("invalid-sub"), audit.WithMetadata(unknownTenantMeta()))
		return nil, recordInvalidRequest
	}

	if svc.GlobalLimiter != nil && !svc.GlobalLimiter.Allow("global") {
		authLogWarn("record grpc getrecord: rate limited",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "rate-limited"))
		return nil, recordRateDenied
	}
	if svc.SubLimiter != nil && !svc.SubLimiter.Allow("sub:"+fp) {
		authLogWarn("record grpc getrecord: rate limited",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "rate-limited"))
		return nil, recordRateDenied
	}

	// TKT-191: the tenant channel, resolved from the request's presented
	// `tenant_id` and handed to authz.WithTenantChannel before any store
	// touch. Empty field → context untouched, zero directory calls, the
	// pre-TKT-191 read byte for byte. Unresolvable → the generic
	// `invalid request` an unjustifiable `sub` already gets (so a probe
	// cannot separate "bad tenant id" from "bad sub", and cannot learn
	// whether a tenant exists), and never a fall-back to the shared
	// store for a request that named a tenant. S3b (TKT-192) owns the
	// channel-scoped read; the record this branch can serve is
	// unchanged, so a channeled read finds nothing until it does.
	chCtx, chErr := resolveRequestChannel(ctx, svc.Tenants, req.GetTenantId())
	if chErr != nil {
		logChannelDenied("record grpc getrecord", req.GetTenantId())
		presented := req.GetTenantId()
		if presented == "" {
			presented = "unknown"
		}
		r.auditLog(ctx, "record grpc getrecord", "record.accessed", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("denied"), audit.WithFailureReason("channel-denied"), audit.WithMetadata(map[string]interface{}{"tenant_id": presented}))
		return nil, recordInvalidRequest
	}

	res, err := authz.ResolveRecord(chCtx, sub, svc.Store, svc.Repo)
	if err != nil {
		authLogInfo("err", zap.String("error", err.Error()))
		authLogWarn("record grpc getrecord: store unavailable",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "unavailable"))
		r.auditLog(ctx, "record grpc getrecord", "record.accessed", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("failure"), audit.WithFailureReason("store-unavailable"), audit.WithMetadata(unknownTenantMeta()))
		return nil, recordUnavailable
	}

	tenant := res.Tenant
	if tenant == "" {
		tenant = "unknown"
		if res.IsB1 {
			tenant = "b1"
		}
	}
	r.auditLog(ctx, "record grpc getrecord", "record.accessed", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome(string(res.Outcome)), audit.WithMetadata(map[string]interface{}{"tenant": tenant, "tenant_id": tenant, "found": res.Found, "latency_ms": time.Since(start).Milliseconds()}))
	return &signalv1.GetRecordResponse{
		Record: res.Record,
		Found:  res.Found,
	}, nil
}

func (r *RecordGRPCServer) PutRecord(ctx context.Context, req *signalv1.PutRecordRequest) (*signalv1.PutRecordResponse, error) {
	start := time.Now()
	if r == nil || r.Svc == nil {
		return nil, recordUnavailable
	}
	svc := r.Svc

	sub := ""
	if req != nil {
		sub = req.GetSub()
	}
	fp := authz.TokenFingerprint(sub)

	identity := svc.PeerIdentity
	if identity == nil {
		identity = peerIdentityFromTLS
	}
	caller := identity(ctx)
	actor := recordAuditActor(caller)
	if !svc.peerAllowed(caller) {
		authLogWarn("record grpc putrecord: peer denied")
		r.auditLog(ctx, "record grpc putrecord", "record.created", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("denied"), audit.WithFailureReason("peer-denied"), audit.WithMetadata(unknownTenantMeta()))
		return nil, recordAuthDenied
	}
	// TKT-141 F2: POSITIVE ALLOWLIST, not a bounds check. This is the
	// load-bearing layer — Signal dials THIS method, so gating only the
	// same-process enrollment wrapper would be bypassable.
	//
	// LAYER ORDER (fixed by the supervisor's adjudication of the
	// CONFLICTED F2 row): the TENANCY-REASON rule at the derivation
	// below is the primary fix — ruling 4 of 4 — and this allowlist is
	// retained as DEFENCE IN DEPTH, not as the acceptance bar. Both ship.
	// What that means for the reasoning below: the allowlist is no longer
	// what saves a tenant-local sub (the reason rule refuses every
	// membership-less sub whatever its shape, and a tenant-local sub is
	// by definition membership-less in the shared regime). It is kept
	// because it fails CLOSER — before the store, the limiters and the
	// derivation — and because it is independent of the reason: a future
	// derivation that returned a positive tenancy for a sub shape the
	// shared regime should never serve would still be stopped here. The
	// original defect it was written for remains real: without the
	// derivation arm's discipline, a tenant-local 43-char base64url sub
	// resolves no shared membership and would land a tenant-less row — a
	// SECOND AUTHORITY for a credential tenant.ident already owns
	// (ADR-025:111). Rejecting every other shape fails that closed,
	// identically to any other rejected sub, with the same public shape
	// error: no new oracle, no tenancy-state disclosure. See
	// authz.SharedRegimeSubAllowlisted for why tenant-local subs cannot be
	// detected here instead (they are unprobeable without the channel,
	// which is S3's).
	if !authz.SharedRegimeSubAllowlisted(sub) {
		authLogWarn("record grpc putrecord: sub not in the shared-regime allowlist",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "invalid"))
		r.auditLog(ctx, "record grpc putrecord", "record.created", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("denied"), audit.WithFailureReason("sub-not-allowlisted"), audit.WithMetadata(unknownTenantMeta()))
		return nil, recordInvalidRequest
	}

	if svc.Store == nil {
		authLogWarn("record grpc putrecord: store unavailable",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "unavailable"))
		r.auditLog(ctx, "record grpc putrecord", "record.created", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("failure"), audit.WithFailureReason("store-unavailable"), audit.WithMetadata(unknownTenantMeta()))
		return nil, recordUnavailable
	}

	if svc.GlobalLimiter != nil && !svc.GlobalLimiter.Allow("global") {
		authLogWarn("record grpc putrecord: rate limited",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "rate-limited"))
		return nil, recordRateDenied
	}
	if svc.SubLimiter != nil && !svc.SubLimiter.Allow("sub:"+fp) {
		authLogWarn("record grpc putrecord: rate limited",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "rate-limited"))
		return nil, recordRateDenied
	}

	rec := authz.OpaqueRecord{
		Sub:    sub,
		Record: req.GetRecord(),
		// TKT-141 F2, ruling (1 of 4) clause (e): UserID is left nil and
		// this surface has no way to set it — the derivation below returns
		// a tenancy, never a user id. The clause is load-bearing rather
		// than cosmetic: a row that is tenant-less AND carries a
		// `user_id` is the shape the operator read arm
		// (authz/pii.go, the `tenant_id IS NULL` loop) serves, so writing
		// one would make a tenant_id IS NULL row reachable by anchor-id
		// authority and turn the demotion into a lie. Stated as an
		// invariant at the only construction site that can write this
		// table from a request:
		//
		//	tenant_id IS NULL  ⟹  operator positively established at
		//	                      write time, and user_id IS NULL.
		//
		// RESIDUAL, named rather than claimed fixed: the Bun upsert
		// COALESCEs a re-enrollment onto the STORED user_id
		// (bun_records.go), so this write cannot set the column but a
		// re-enrollment over a LEGACY row also cannot clear it. Erasing
		// the legacy population is the demotion migration's census +
		// UPDATE (ruling 3 of 4, gate (c)) — S3, not this site.
	}
	// Derive tenant via membership lookup (same path as GetRecord).
	//
	// TKT-141 F2, RULING (4 of 4) — THE REASON RULE, and the F2
	// acceptance bar. The arm this replaces read the ABSENCE of an error
	// as "therefore B1, write tenant-less", but authz.ErrNoTenancy is
	// returned for two different facts (authz/subject.go:101,105,110,115
	// and mint.go:590,606): a subject with NO memberships at all, and an
	// ambiguous multi-scope shared identity. Both are "no tenancy", and
	// NEITHER is "B1" — so the collapse let any membership-less sub be
	// stored tenant-less, and a tenant-less row is a global authority for
	// whatever sub presents it: F2's exact class, reached through this
	// arm rather than through a tenant-local sub.
	//
	// The discriminator is the REASON, and it is already computed on the
	// line below: deriveTenancyForUID returns ("", {b1.platform_admin},
	// nil) if and only if repo.IsB1Admin says this subject holds an
	// active `b1_admins` row, and an error otherwise (mint.go:565-580).
	// So the correct fix costs no new query and cannot be bypassed by
	// inventing a sub shape — a shape is a heuristic the discriminator
	// makes unnecessary. A bare ErrNoTenancy is a REFUSAL: the same
	// generic invalid-request error an unjustifiable sub already gets, so
	// the denial adds no oracle and discloses no tenancy state.
	tenantID, roles, tenErr := authz.DeriveTenancy(ctx, sub, svc.Repo)
	switch {
	case tenErr == nil && tenantID == "":
		// Tenant-less is a CONCLUSION now, never a fallback. Assert the
		// reason instead of inferring it from the empty string: the only
		// derivation that can produce an empty tenant with a nil error is
		// the positive B1 branch, so anything else here is a contract
		// violation and fails closed (defence in depth — if a future
		// branch returns ("", roles, nil) for a non-B1 reason, this
		// refuses rather than writing a second authority).
		if !authz.IsB1TenancyReason(roles) {
			authLogWarn("record grpc putrecord: tenant-less write without a positive B1 reason",
				zap.String("sub_fingerprint", fp),
				zap.String("outcome", "invalid"))
			r.auditLog(ctx, "record grpc putrecord", "record.created", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("denied"), audit.WithFailureReason("tenant-less-without-b1-reason"), audit.WithMetadata(unknownTenantMeta()))
			return nil, recordInvalidRequest
		}
		// Positive B1: rec.TenantID stays nil (the operator shape) and
		// rec.UserID stays nil (clause (e), above).
	case tenErr == nil:
		uid, parseErr := uuid.Parse(tenantID)
		if parseErr != nil {
			authLogWarn("record grpc putrecord: invalid tenant UUID",
				zap.String("sub_fingerprint", fp),
				zap.String("outcome", "invalid"))
			r.auditLog(ctx, "record grpc putrecord", "record.created", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("denied"), audit.WithFailureReason("invalid-tenant-uuid"), audit.WithMetadata(unknownTenantMeta()))
			return nil, recordInvalidRequest
		}
		rec.TenantID = &uid
	case errors.Is(tenErr, authz.ErrNoTenancy):
		// No tenancy — and NOT the operator shape. The pre-F2 arm let
		// this fall through to a tenant-less write; the ruling makes it a
		// refusal. Distinct from the `default` arm on purpose: the
		// derivation SUCCEEDED in answering, and the answer is "this
		// subject has no tenancy", so the truthful public shape is the
		// pre-existing invalid-request denial (the same one the sub-shape
		// gate returns) rather than an unavailable, which would mislabel
		// a settled answer as a transient outage. No store touch happens
		// on either path: the refusal precedes PutRecord below.
		authLogWarn("record grpc putrecord: refusing a tenant-less write for a subject with no tenancy",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "invalid"))
		r.auditLog(ctx, "record grpc putrecord", "record.created", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("denied"), audit.WithFailureReason("no-tenancy"), audit.WithMetadata(unknownTenantMeta()))
		return nil, recordInvalidRequest
	default:
		authLogWarn("record grpc putrecord: tenancy derivation unavailable",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "unavailable"))
		r.auditLog(ctx, "record grpc putrecord", "record.created", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("failure"), audit.WithFailureReason("tenancy-derivation-unavailable"), audit.WithMetadata(unknownTenantMeta()))
		return nil, recordUnavailable
	}

	if err := svc.Store.PutRecord(ctx, rec); err != nil {
		authLogWarn("record grpc putrecord: store write failed",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "unavailable"))
		writeTenant := "b1"
		if rec.TenantID != nil {
			writeTenant = rec.TenantID.String()
		}
		r.auditLog(ctx, "record grpc putrecord", "record.created", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("failure"), audit.WithFailureReason("store-write-failed"), audit.WithMetadata(map[string]interface{}{"tenant_id": writeTenant}))
		return nil, recordUnavailable
	}

	tenantStr := "b1"
	if rec.TenantID != nil {
		tenantStr = rec.TenantID.String()
	}
	r.auditLog(ctx, "record grpc putrecord", "record.created", actor, audit.Resource{Type: "record", ID: fp}, audit.WithOutcome("success"), audit.WithMetadata(map[string]interface{}{"tenant": tenantStr, "tenant_id": tenantStr, "latency_ms": time.Since(start).Milliseconds()}))
	return &signalv1.PutRecordResponse{}, nil
}

// ---------------------------------------------------------------------------
// RateLimiter — fixed-window, in-memory (spike-interim; thresholds OPEN)
// ---------------------------------------------------------------------------
//
// A tiny mutex-guarded fixed-window limiter for the record
// surface. Fixed-window (not token-bucket) is deliberate: the
// surface needs a coarse flood/targeted-hammer guard, not smooth
// shaping, and the window map stays small (one entry per active
// key, pruned lazily on Allow). Threshold VALUES are spike-interim
// (env-configured, defaults below) — final rate-limit thresholds
// are OPEN per ADR-017's measurement rule (day-one AC marks them
// NEEDS-ADR); only the generic-denial behavior is pinned here.

// DefaultRecordRateWindow is the limiter window. One minute keeps
// the map small while absorbing login-burst shapes.
const DefaultRecordRateWindow = time.Minute

// RateLimiter caps Allow(key) to max passes per window. Zero value
// is unusable — construct via NewRateLimiter. A nil *RateLimiter
// allows everything (limit disabled); a non-nil limiter with
// max<=0 denies everything (fail-closed construction).
type RateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	counts map[string]*rateBucket
}

type rateBucket struct {
	start time.Time
	count int
}

// NewRateLimiter returns a limiter allowing max passes per window
// per key. Non-positive window falls back to
// DefaultRecordRateWindow; non-positive max denies all.
func NewRateLimiter(max int, window time.Duration) *RateLimiter {
	if window <= 0 {
		window = DefaultRecordRateWindow
	}
	return &RateLimiter{max: max, window: window, counts: make(map[string]*rateBucket)}
}

// Allow reports whether key may proceed, recording the attempt.
// Safe for concurrent use.
func (l *RateLimiter) Allow(key string) bool {
	if l == nil {
		return true
	}
	if l.max <= 0 {
		return false
	}
	now := l.now
	if now == nil {
		now = time.Now
	}
	cur := now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.counts[key]
	if !ok || cur.Sub(b.start) >= l.window {
		l.counts[key] = &rateBucket{start: cur, count: 1}
		return true
	}
	if b.count >= l.max {
		return false
	}
	b.count++
	return true
}

// ---------------------------------------------------------------------------
// Record wiring (env-configured; rotation/reconfig without rebuild)
// ---------------------------------------------------------------------------

// CSPRNG_RECORD_PEER_IDS: comma-separated mTLS peer allowlist for
// GetRecord (default "signal"). The mesh must present one of these
// identities (DNS/URI SAN or CN); anything else — including no
// identity — is denied (fail-closed) unless the plaintext hatch
// below is set.
func newRecordService(repo authz.MembershipRepository, store authz.OpaqueRecordStore) *RecordService {
	peers := splitEnvList(config.GetEnv("CSPRNG_RECORD_PEER_IDS", "signal"))
	allowPlaintext := config.GetEnv("CSPRNG_RECORD_ALLOW_PLAINTEXT", "0") == "1"
	subMax := atoiOr(config.GetEnv("CSPRNG_RECORD_RATE_SUB_PER_MIN", "60"), 60)
	globalMax := atoiOr(config.GetEnv("CSPRNG_RECORD_RATE_GLOBAL_PER_MIN", "6000"), 6000)
	return &RecordService{
		Store:          store,
		Repo:           repo,
		GlobalLimiter:  NewRateLimiter(globalMax, DefaultRecordRateWindow),
		SubLimiter:     NewRateLimiter(subMax, DefaultRecordRateWindow),
		PeerAllowlist:  peers,
		AllowPlaintext: allowPlaintext,
	}
}

// atoiOr parses s as an int, falling back to def on any failure.
// Env-knob parsing must never crash wiring on a typo — the
// limiter treats garbage as "operator intent unclear, take the
// default" and the value is observable in startup logs.
func atoiOr(s string, def int) int {
	n := 0
	neg := false
	t := s
	if len(t) > 0 && (t[0] == '+' || t[0] == '-') {
		neg = t[0] == '-'
		t = t[1:]
	}
	if len(t) == 0 {
		return def
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c < '0' || c > '9' {
			return def
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		n = -n
	}
	return n
}
