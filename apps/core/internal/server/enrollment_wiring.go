package server

// TKT-104: enrollment wiring — the live C1 register path through Enroll.
//
// Call-site trace (evidence, 2026-09-15):
//   web register/page.tsx --POST /enroll--> gateway auth.controller (parseEnrollBody
//   forwards sub verbatim) --FinishRegistration--> Signal service.rs finish_registration
//   --put_record--> Core OpaqueRecordService.PutRecord (RecordGRPCServer.PutRecord,
//   record_grpc.go:235). The journey service is NOT on this path (tenant wizard only).
//   The wire shape PutRecordRequest{sub, record} carries no slug/audience/token, so
//   entry-channel resolution arrives via mesh-internal gRPC metadata (precedent:
//   journey_grpc.go authorization/x-request-id) plus a server-default slug, with NO
//   proto change: x-app-slug, x-enroll-audience, x-invite-token, x-idempotency-key.
//
// Why a wrapper, not an edit: RecordGRPCServer.PutRecord lives in record_grpc.go,
// which carries another slice's uncommitted hunks (peer-auth removal, tenancy
// derivation change — see git diff). Per the dirty-workspace rule and the TKT-101
// precedent (no touch of that file), this file ADDS methods/types in the same
// package instead: Go allows methods on RecordService-adjacent types from any file,
// and EnrollmentRecordServer wraps *RecordGRPCServer so the legacy path is a pure
// delegation with zero foreign hunks.
//
// Routing rule: only email-shaped subs ("@"-containing — the same discriminator
// TKT-100/TKT-102 use to bound the NormalizeEmail fold to the email-identity space)
// route through Enroll. UUID/B1 subs delegate to the legacy PutRecord byte-for-byte
// (DeriveTenancy binding untouched), so membership-first flows never see this path.

import (
	"context"
	"errors"
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// Mesh-internal metadata keys carrying the entry channel the wire shape lacks.
// Web never dials Core directly (ADR-005); only gateway/Signal set these, and every
// value is treated as an untrusted hint — slug resolution and role binding stay
// server-side inside Enroll (slug outside / tid inside, roles never from client).
const (
	enrollMetaSlug     = "x-app-slug"
	enrollMetaAudience = "x-enroll-audience"
	enrollMetaInvite   = "x-invite-token"
	enrollMetaIdemKey  = "x-idempotency-key"
)

// enrollmentDefaultSlug is the server-default consumer app slug for C1 register
// calls that carry no x-app-slug metadata (single-app deployments). Empty means
// "metadata only": consumer enrollments without a slug fail closed UNAVAILABLE
// (server misconfiguration — loud, operator-actionable) rather than denying as a
// client-shape error or, worse, minting a record-only orphan.
func enrollmentDefaultSlug() string {
	return strings.TrimSpace(config.GetEnv("CSPRNG_DEFAULT_APP_SLUG", ""))
}

// EnrollmentWiring is the production Enroll dependency set: Bun-backed identity
// seams over the server DB handle plus the default entry channel. The invite seam
// is the in-memory directory AS-IS on purpose — TKT-103 owns the Bun invite wiring
// alongside the kind column, and a half-capability here would fork the table (see
// enrollment_bun.go header). Consequence, fail-closed and honest: the org_provider
// audience denies until TKT-103 lands (no entitlement source), while consumer and
// independent (both self-serve, no token) work today.
type EnrollmentWiring struct {
	// Deps is the TKT-102 unit's contract. Adapted TO, never changed.
	Deps authz.EnrollmentDeps
	// DefaultAppSlug resolves consumer enrollments lacking x-app-slug metadata.
	DefaultAppSlug string
}

// newEnrollmentWiring builds the production wiring. Any nil store handle yields nil
// (caller serves the legacy path, which fails those calls closed per-call — the
// same posture as the record store's nil handling in RunWithDeps).
func newEnrollmentWiring(db *bun.DB, store authz.OpaqueRecordStore, repo authz.MembershipRepository, defaultSlug string) *EnrollmentWiring {
	if db == nil || store == nil || repo == nil {
		return nil
	}
	return &EnrollmentWiring{
		Deps: authz.EnrollmentDeps{
			Users:   authz.NewBunUserDirectory(db),
			Members: repo,
			Records: store,
			Tenants: authz.NewBunTenantDirectory(db),
			// Invite seam as-is (TKT-103 owns production wiring).
			Invites: authz.NewInMemoryInviteDirectory(),
			// StatusHook nil selects ActiveMembershipHook; Idempotency nil
			// keeps natural replay (PutRecord carries no idempotency key on
			// the wire — metadata may supply one per-call when forwarded).
		},
		DefaultAppSlug: defaultSlug,
	}
}

// resolveEnrollmentRequest maps a PutRecord call onto the unit's contract.
// ok=false means "not an enrollable identity" (non-email sub): the caller must
// delegate to the legacy path, never deny — UUID/B1 flows predate enrollment and
// their tenancy binding is owned by DeriveTenancy, not by this slice.
func (w *EnrollmentWiring) resolveEnrollmentRequest(ctx context.Context, sub string, record []byte) (authz.EnrollmentRequest, bool) {
	if w == nil {
		return authz.EnrollmentRequest{}, false
	}
	if !strings.Contains(sub, "@") {
		return authz.EnrollmentRequest{}, false
	}
	var md metadata.MD
	if incoming, ok := metadata.FromIncomingContext(ctx); ok {
		md = incoming
	}
	first := func(key string) string {
		if len(md) == 0 {
			return ""
		}
		if vs := md.Get(key); len(vs) > 0 {
			return strings.TrimSpace(vs[0])
		}
		return ""
	}
	aud := authz.EnrollmentAudience(first(enrollMetaAudience))
	if !aud.IsValid() {
		// Default consumer: today's only self-serve class on this path.
		// Unknown values fall back rather than erroring so a stray header
		// can never reroute an enrollment into another audience's branch.
		aud = authz.AudienceConsumer
	}
	slug := first(enrollMetaSlug)
	if slug == "" {
		slug = w.DefaultAppSlug
	}
	return authz.EnrollmentRequest{
		Email:          sub, // Enroll applies NormalizeEmail; raw form is correct here.
		Audience:       aud,
		AppSlug:        slug,
		InviteToken:    first(enrollMetaInvite),
		Record:         record,
		IdempotencyKey: first(enrollMetaIdemKey),
	}, true
}

// enrollmentGRPCError maps the unit's vocabulary onto the record surface without
// leaking cause: denials (unknown slug, conflicts, clobber) share Signal's generic
// UNAUTHENTICATED "Authentication failed" (no oracle); shape violations share the
// existing INVALID_ARGUMENT string; outages share UNAVAILABLE. Pending-approval is
// the interim TKT-103 mapping (FAILED_PRECONDITION, generic body) — TKT-103 owns
// the final wire mapping for that state.
func enrollmentGRPCError(err error) error {
	switch {
	case errors.Is(err, authz.ErrEnrollmentInvalid):
		return recordInvalidRequest
	case errors.Is(err, authz.ErrEnrollmentDenied):
		return status.Error(codes.Unauthenticated, "Authentication failed")
	case errors.Is(err, authz.ErrEnrollmentPendingApproval):
		return status.Error(codes.FailedPrecondition, "Authentication failed")
	default:
		return recordUnavailable
	}
}

// enrollOutcomeName is the server-side audit outcome (logs only, never the wire).
func enrollOutcomeName(err error) string {
	switch {
	case err == nil:
		return "enrolled"
	case errors.Is(err, authz.ErrEnrollmentInvalid):
		return "invalid"
	case errors.Is(err, authz.ErrEnrollmentDenied):
		return "denied"
	case errors.Is(err, authz.ErrEnrollmentPendingApproval):
		return "pending_approval"
	default:
		return "unavailable"
	}
}

// EnrollmentRecordServer is the live OpaqueRecordService: GetRecord delegates
// untouched (login resolves through the bound rows Enroll wrote — no read-side
// change needed); PutRecord routes email-shaped subs through Enroll and delegates
// everything else to the legacy write. Register THIS (via withEnrollment), not
// *RecordGRPCServer directly, at the wiring point in server.go.
type EnrollmentRecordServer struct {
	signalv1.UnimplementedOpaqueRecordServiceServer

	inner  *RecordGRPCServer
	enroll *EnrollmentWiring
}

// withEnrollment returns the Enroll-routed server, or the legacy server unchanged
// when no wiring is configured (nil enroll = DB was unreachable at startup: the
// legacy handler's own nil-store guards fail those calls closed per-call).
func withEnrollment(inner *RecordGRPCServer, enroll *EnrollmentWiring) signalv1.OpaqueRecordServiceServer {
	if enroll == nil {
		return inner
	}
	return &EnrollmentRecordServer{inner: inner, enroll: enroll}
}

// GetRecord is the login read: pure delegation — servability of Enroll-written
// rows is already pinned by ResolveRecord (recHit && tenOK).
func (s *EnrollmentRecordServer) GetRecord(ctx context.Context, req *signalv1.GetRecordRequest) (*signalv1.GetRecordResponse, error) {
	if s == nil || s.inner == nil {
		return nil, recordUnavailable
	}
	return s.inner.GetRecord(ctx, req)
}

// PutRecord is the C1 register write: email subs enroll (users + membership +
// record triple), non-email subs take the legacy path.
func (s *EnrollmentRecordServer) PutRecord(ctx context.Context, req *signalv1.PutRecordRequest) (*signalv1.PutRecordResponse, error) {
	if s == nil || s.inner == nil {
		return nil, recordUnavailable
	}
	sub := ""
	var record []byte
	if req != nil {
		sub, record = req.GetSub(), req.GetRecord()
	}
	// Public-shape gate, mirrored from RecordGRPCServer.PutRecord (same rule,
	// same string — the shape is public knowledge, no oracle either way).
	if sub == "" || len(sub) > authz.MaxSubLen {
		authLogWarn("enrollment putrecord: invalid sub",
			zap.String("outcome", "invalid"))
		return nil, recordInvalidRequest
	}
	if s.enroll == nil {
		return s.inner.PutRecord(ctx, req)
	}
	ereq, ok := s.enroll.resolveEnrollmentRequest(ctx, sub, record)
	if !ok {
		// Non-email identity (UUID/B1): legacy tenancy path, untouched.
		return s.inner.PutRecord(ctx, req)
	}
	if ereq.Audience == authz.AudienceConsumer && strings.TrimSpace(ereq.AppSlug) == "" {
		// Server misconfiguration (no default slug, no metadata slug): fail
		// closed LOUD as unavailable, never as a client-shape denial and never
		// as a record-only orphan write.
		authLogWarn("enrollment putrecord: no app slug (CSPRNG_DEFAULT_APP_SLUG unset, no x-app-slug metadata)",
			zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
			zap.String("outcome", "unavailable"))
		return nil, recordUnavailable
	}
	// Rate limits ride the SAME limiter instances as the legacy path (same
	// thresholds, same generic denial) — mirrored checks, not shared code, because
	// the legacy checks live inline in a file this slice does not own. If that
	// file's gate changes, this mirror must follow (recorded follow-up).
	if svc := s.inner.Svc; svc != nil {
		fp := authz.TokenFingerprint(sub)
		if svc.GlobalLimiter != nil && !svc.GlobalLimiter.Allow("global") {
			authLogWarn("enrollment putrecord: rate limited",
				zap.String("sub_fingerprint", fp),
				zap.String("outcome", "rate-limited"))
			return nil, recordRateDenied
		}
		if svc.SubLimiter != nil && !svc.SubLimiter.Allow("sub:"+fp) {
			authLogWarn("enrollment putrecord: rate limited",
				zap.String("sub_fingerprint", fp),
				zap.String("outcome", "rate-limited"))
			return nil, recordRateDenied
		}
	}

	out, err := authz.Enroll(ctx, s.enroll.Deps, ereq)
	fp := authz.TokenFingerprint(sub)
	if err != nil {
		authLogWarn("enrollment putrecord: not enrolled",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", enrollOutcomeName(err)))
		return nil, enrollmentGRPCError(err)
	}
	authLogInfo("enrollment putrecord: enrolled",
		zap.String("sub_fingerprint", fp),
		zap.String("tenant", out.TenantID.String()),
		zap.String("role", string(out.Role)),
		zap.String("outcome", "enrolled"))
	return &signalv1.PutRecordResponse{}, nil
}
