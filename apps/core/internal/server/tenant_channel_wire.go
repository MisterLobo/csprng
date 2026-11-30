package server

import (
	"context"
	"errors"
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// TKT-191 (TKT-141 S3a) — the tenant channel on the wire.
//
// The transport carries the tenant channel as the OPAQUE tenant id
// (`tenant_id` on auth.v1.ExchangeAssertionRequest and
// signal.v1.GetRecordRequest). This file is the ONE place that turns
// that request field into the already-resolved context
// `authz.WithTenantChannel` carries, so both identity surfaces apply one
// rule instead of each re-deciding it.
//
// # THE NO-BEHAVIOR-CHANGE CONTRACT, IN CODE
//
// An absent or empty field is not an error and not a hint: it is the
// channel-less regime, resolved server-side exactly as it was before the
// field existed (B1/operator's one shared login, the legacy
// single-scope rows). The empty branch below returns the context
// UNTOUCHED and performs no directory call at all, so a pre-TKT-191 peer
// pays nothing extra — no query, no new decision, no new response shape
// — and every existing flow is byte-identical. A pre-TKT-191 peer is
// simply a peer that never sets the field (proto3 default: absent).
//
// # WHAT IS TRUSTED, AND WHAT IS NOT
//
// The field is UNTRUSTED ROUTING INPUT. It names WHICH tenant, never
// WHAT schema: the channel's Slug and Schema come from the directory
// ROW (authz.ResolveTenantChannelByID reads the row's own slug and
// schema_name and runs the TKT-141 F3 cross-check against the naming
// rule, denying on disagreement), so nothing the caller sent decides the
// isolation boundary. Presenting a tenant id therefore cannot name a
// schema, cannot be pointed at an inactive tenant, and cannot enumerate
// one: unknown and inactive collapse onto the single generic denial
// inside the directory seam.
//
// # FAIL CLOSED, NEVER FALL BACK
//
// A present-but-unresolvable channel returns an error and the caller
// MUST deny. It must never proceed channel-less: a request that named a
// tenant falling back to the shared/global regime is the cross-regime
// fallback ADR-025:111 bans (two stores holding one identity) and the
// disclosure channel that a channel-miss consulting global rows opens.
//
// The error is deliberately UNWRAPPED and opaque (errChannelUnusable):
// each surface maps it to its own single generic denial, so the caller
// cannot tell "malformed", "unknown tenant", "inactive tenant",
// "directory without the id door", "directory outage" and "row disagrees
// with the naming rule" apart — a tenant-existence oracle if it could.
var errChannelUnusable = errors.New("server: tenant channel unusable")

// resolveRequestChannel applies the request's tenant channel to ctx.
//
// Returns the context to use for the rest of the request, and an error
// (errChannelUnusable) when a presented channel cannot become a
// channel — the caller denies with its own generic error. A nil
// `tenants` directory is only a problem for a PRESENTED channel: the
// channel-less branch never consults it, so an unwired directory costs
// nothing until a peer starts presenting channels (and then it fails
// closed rather than serving the wrong regime).
func resolveRequestChannel(ctx context.Context, tenants authz.TenantDirectory, raw string) (context.Context, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		// The channel-less regime. Deliberately before every guard:
		// zero directory calls, zero new behavior, byte-identical to
		// the pre-TKT-191 path (TKT-191's no-behavior-change contract).
		return ctx, nil
	}
	if tenants == nil {
		return nil, errChannelUnusable
	}
	id, err := uuid.Parse(trimmed)
	if err != nil {
		return nil, errChannelUnusable
	}
	ch, err := authz.ResolveTenantChannelByID(ctx, tenants, id)
	if err != nil {
		return nil, errChannelUnusable
	}
	// First non-test production caller of WithTenantChannel (TKT-141 S2
	// follow-up 1): the channel is decided ONCE per request, here, and
	// every downstream reader (DeriveTenancy, ResolveRecord) reads it
	// from the context instead of re-deriving a regime per call site.
	return authz.WithTenantChannel(ctx, ch), nil
}

// independentChannelForEmail resolves an email subject to the
// deterministic Independent channel for its anchor row (TKT-335), or
// reports ok=false when no such channel can be derived.
//
// The resolution is the anchor half of TenantIdentityForEmailInChannel
// (tenant_identity_email.go:100-119): blind-index tag → anchor id.
// It is called ONLY on the derived-channel login legs (GetRecord email
// arm, ExchangeAssertion) after the default-slug channel missed — a
// presented channel never reaches it (ADR-025:111: a peer-named tenant
// is authoritative, and a miss there is final). Every failure — no
// indexer, no tag resolver, unknown email, malformed subject — is
// ok=false, so the caller keeps today's behavior (B1 fall-through /
// generic denial) and an unenrolled email stays indistinguishable
// from a wrong password.
func independentChannelForEmail(ctx context.Context, repo authz.MembershipRepository, indexer authz.BlindIndexer, email string) (authz.TenantChannel, bool) {
	if repo == nil || indexer == nil || !authz.EmailShapedSub(email) {
		return authz.TenantChannel{}, false
	}
	tagRepo, ok := repo.(authz.BlindIndexUserResolver)
	if !ok || tagRepo == nil {
		return authz.TenantChannel{}, false
	}
	tag, err := indexer.BlindIndexEmailLookup(ctx, authz.NormalizeEmail(email))
	if err != nil || tag == "" {
		return authz.TenantChannel{}, false
	}
	anchorID, err := tagRepo.LookupUserIDByBlindIndex(ctx, tag)
	if err != nil || anchorID == uuid.Nil {
		return authz.TenantChannel{}, false
	}
	return authz.IndependentChannel(anchorID), true
}

// blindIndexerOfRepo pulls the repository's HMAC capability (the
// BlindIndexProvider seam), returning nil when the repo has none —
// the caller then skips the independent fallback rather than failing.
func blindIndexerOfRepo(repo authz.MembershipRepository) authz.BlindIndexer {
	if repo == nil {
		return nil
	}
	p, ok := repo.(authz.BlindIndexProvider)
	if !ok {
		return nil
	}
	return p.BlindIndexer()
}

// claimsHaveProviderSideRole reports whether minted claims carry
// any provider-side role (c.provider / c.independent) — the roles
// GetProviderProfile's authorize() admits (matrix.go IsProviderSide).
// A nil Claims reads as lacking, so the provider-identity fallback
// fires for any mint that could not authorize the profile GET.
func claimsHaveProviderSideRole(claims *authz.Claims) bool {
	if claims == nil {
		return false
	}
	for _, r := range claims.Roles {
		if authz.Role(r).IsProviderSide() {
			return true
		}
	}
	return false
}

// logChannelDenied warns about a presented-but-unusable channel.

// channelResolution is the outcome of deciding a request's regime: the
// context to use, whether a channel is in it, and — the reason this is a
// struct rather than a bare context — WHETHER the channel was PRESENTED
// by the peer or DERIVED by the server.
//
// The distinction is load-bearing. A presented channel is authoritative:
// the peer named that tenant, so a miss inside it is final and must never
// reach the shared store (ADR-025:111). A derived channel is a fallback
// for a request that named nothing, and a miss there may legitimately mean
// "this subject is not a C-side identity at all" — a B1 operator, whose
// verifier lives in the shared table by design. Only a DERIVED miss may
// fall through to the operator arm; collapsing the two cases is what would
// turn a channeled read into a cross-regime one.
type channelResolution struct {
	ctx       context.Context
	channeled bool
	derived   bool
}

// resolveRequestChannelOrDefault decides the regime for a request that may
// arrive with or without a channel.
//
// A PRESENTED `tenant_id` is resolved exactly as before, through
// resolveRequestChannel — same rules, same generic denial, same
// fail-closed behaviour. Nothing about the existing channeled contract
// changes.
//
// A channel-LESS request gets a DERIVED channel only when its sub is a
// C-side shape, and only for a single-app deployment that configured a
// default slug. Per sub shape:
//
//   - CANONICAL UUID — never derived. This is the shared regime's operator
//     subject (B1/ops): anchor-keyed by design, legitimately channel-less.
//     Giving one a tenant channel would be the cross-regime confusion
//     ADR-025:111 bans.
//   - TENANT-LOCAL identifier (neither email-shaped nor a UUID) — always
//     derived, and a failure to derive is a hard error. Such a sub can
//     only be C-side, so there is no other regime it could belong to and
//     quietly serving it channel-less would be the shared-store read the
//     demotion retired.
//   - EMAIL — derived when a default slug is configured, and otherwise
//     LEFT CHANNEL-LESS. An email is ambiguous before the read: it may be
//     a C-side identity or a B1 operator, and telling them apart is the
//     blind-index arm's job. With no slug to derive from, staying
//     channel-less is what keeps a B1 operator loginable; a C-side email
//     simply misses, exactly as it does today.
//
// The slug source is CSPRNG_DEFAULT_APP_SLUG, which for a single-app
// deployment is the only tenant the server can know pre-auth — a client
// has no session and (in dev, on localhost) no subdomain to offer. See
// `enrollmentDefaultSlug`.
func resolveRequestChannelOrDefault(ctx context.Context, tenants authz.TenantDirectory, rawTenantID, sub, defaultSlug string) (channelResolution, error) {
	// A presented channel is authoritative and short-circuits every
	// derivation rule below.
	if strings.TrimSpace(rawTenantID) != "" {
		chCtx, err := resolveRequestChannel(ctx, tenants, rawTenantID)
		if err != nil {
			return channelResolution{}, err
		}
		return channelResolution{ctx: chCtx, channeled: true, derived: false}, nil
	}

	// Operator subject: shared regime, no channel. Never derived.
	if authz.CanonicalUUIDSub(sub) {
		return channelResolution{ctx: ctx, channeled: false, derived: false}, nil
	}
	emailShaped := authz.EmailShapedSub(sub)

	slug, slugErr := resolveAppSlug("", strings.TrimSpace(defaultSlug))
	if slugErr != nil {
		// The production refusal. Loud, and deliberately NOT the
		// "leave it channel-less" branch below: there, no slug is an
		// honest absence, whereas here it is an operator who set a
		// development convenience in production. Silently ignoring it
		// would leave a real deployment believing a fleet-wide tenant
		// constant is in force when it is not, which is the failure this
		// guard exists to prevent.
		return channelResolution{}, errChannelUnusable
	}
	if slug == "" {
		if emailShaped {
			// Ambiguous, and nothing to derive from: leave it to the
			// shared regime's operator arm rather than failing a B1
			// login closed.
			return channelResolution{ctx: ctx, channeled: false, derived: false}, nil
		}
		// A tenant-local sub with no derivable channel cannot be served
		// by any regime. Fail closed, loudly — a silent channel-less read
		// would look like a wrong password to the person trying to log in.
		return channelResolution{}, errChannelUnusable
	}

	ch, err := authz.ResolveTenantChannel(ctx, tenants, slug)
	if err != nil {
		if emailShaped {
			// Same reasoning as the empty-slug case: the ambiguity is
			// irreducible pre-read, so an unresolvable slug must not deny
			// a possibly-valid operator login.
			return channelResolution{ctx: ctx, channeled: false, derived: false}, nil
		}
		return channelResolution{}, errChannelUnusable
	}
	return channelResolution{ctx: authz.WithTenantChannel(ctx, ch), channeled: true, derived: true}, nil
}

// The presented id is logged (it is a routing hint the caller already
// holds, not credential material — the same thing the tenant interceptor
// logs for the slug) and the CAUSE is deliberately not: distinguishing
// "unknown tenant" from "unknown credential" in the logs is fine, but
// the log must not become the place where a schema guess is confirmed.
func logChannelDenied(rpc, presented string) {
	authLogWarn(rpc+": presented tenant channel is unusable — denying",
		zap.String("tenant_id", presented),
		zap.String("outcome", "invalid"))
}
