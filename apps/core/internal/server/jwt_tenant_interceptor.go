package server

import (
	"context"
	"slices"
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/db"
	availv1 "github.com/csprng/core/internal/grpc/pb/csprng/availability/v1"
	bookingv1 "github.com/csprng/core/internal/grpc/pb/csprng/booking/v1"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// TKT-106s: gRPC tenant context resolved from the Core bearer JWT.
//
// Why this exists: SemanticRetrieval/Search reads
// authz.TenantContextFrom(ctx) as its ONLY tenant source
// (pipeline_wiring.go:91-93) and denies with
// codes.Unauthenticated when the key is absent. The pre-existing
// gRPC tenant interceptor (tenant_interceptor.go) writes the
// db/RLS key only — db.WithTenantContext — so the two context
// mechanisms never met and every live Search call was denied.
// The Fiber path already does the right thing (middleware.go:
// extract bearer → ValidateClaims → roles → authz.WithTenantContext
// THEN db.WithTenantContext), but it is HTTP-only and never runs on
// gRPC. This file is that same sequence, on the gRPC path.
//
// Deliberately NOT here (see the ticket's Scope section):
//   - NewTenantContextInterceptor keeps its slug-driven, RLS-only,
//     enrollment-scoped semantics — unchanged, byte for byte. Two
//     auth flows (opaque enrollment credentials vs a Core JWT) stay
//     in two interceptors; conflating them is the defect this
//     ticket exists to repair.
//   - The three other SemanticRetrieval methods (Retrieve,
//     FilterByAvailability, StoreEmbeddings) read their tenant from
//     req.GetTenantId(), and FilterByAvailability overwrites the
//     authz context inline (semantic_retrieval_grpc.go:270), so
//     enforcing them here would add a second, contradicting tenant
//     source rather than fix one.
//
// The config is INJECTED, never read from the environment:
// pnpm nx run core:test runs `go test ./...` under `env -i` with an
// allowlist (apps/core/scripts/test.sh:114-134) that carries none of
// CSPRNG_JWT_*, so an env-reading implementation is green in a dev
// shell and red in CI.

// grpcAuthorizationMDKey is the gRPC metadata key the bearer
// arrives on. gRPC metadata keys are lowercased by the transport
// (metadata.MD.Get lowercases its argument too), so the lowercase
// spelling is the canonical one.
const grpcAuthorizationMDKey = "authorization"

// JWTClaimsInterceptorConfig is everything the interceptor needs.
// It is the gRPC mirror of JWTConfig's three identity fields
// (middleware.go) plus the enforced-method set.
//
// There is deliberately NO Repo / MembershipRepository field: role
// resolution on this path is CLAIM-ONLY. authz.ValidateClaims has
// already rejected an unknown role and a missing tenant_id for a
// non-B1 role (authz/claims.go errMissingTenantID), so the claim
// reaching the role check is a validated input, and the enforced
// set bounds what a claim-derived B1 flag can reach to one RPC.
// The Fiber path's stronger two-source rule (middleware.go:261-306)
// is NOT reproduced here — see the ticket's Risk #3.
type JWTClaimsInterceptorConfig struct {
	// Validate is the JWT validator config. Wired from
	// authSvc.Validate — the exact value the Fiber path consumes at
	// server.go:770. ExpectedIssuer stays EMPTY there on purpose:
	// the allowlist below is the single issuer enforcement point, so
	// AllowedIssuers must be wired alongside Validate, never left
	// nil.
	Validate authz.ValidateConfig

	// AllowedIssuers is the issuer allowlist, consumed through
	// authz.IssuerAllowed exactly as middleware.go:239 does. Wired
	// from authSvc.CoreIssuers (server.go:772). An empty allowlist
	// skips the check (matching the Fiber path) — ValidateClaims
	// still enforces ExpectedIssuer when that is set.
	AllowedIssuers []string

	// ServiceIdentityIssuers is the service-identity issuer
	// allowlist for SubmitEvidence only (TKT-293g, ruling option
	// (a)): a service-identity JWT whose iss is listed here is
	// validated exactly like a user JWT and carries the tenancy
	// through the same JWT-claims attach. Supplied via Core config
	// (server.go reads CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS with
	// the mesh-gateway identity as its default, mirroring the record
	// service's peer-allowlist default) — never a hardcoded literal
	// in this interceptor. Empty means the exemption is not armed:
	// SubmitEvidence then takes the ordinary JWT path below.
	// An empty or unlisted identity never matches (fail-closed),
	// mirroring RecordService.peerAllowed (record_grpc.go:198);
	// the identity here is the validated JWT iss claim, because
	// ruling (a) carries tenancy in the service-identity JWT
	// rather than in an mTLS peer cert (peerIdentityFromTLS).
	ServiceIdentityIssuers []string

	// Denied is the denylist fast path — a revoked token is denied
	// before any crypto is paid, exactly as middleware.go:207-218
	// orders it. Wired from authSvc.IsDenied (server.go:773). Nil
	// means "no denylist configured" (same nil-tolerance as the
	// Fiber path).
	Denied func(string) bool

	// TenantSlugResolver resolves a Host-derived tenant slug to a
	// tenant id for the anonymous SubmitEvidence branch (TKT-332).
	// Wired at server.go from BunTenantStore.FindBySlug against
	// public.tenants. Nil, a not-found result, or any error means
	// no tenancy is attached (fail-closed).
	TenantSlugResolver func(ctx context.Context, slug string) (string, bool)

	// DefaultTenantSlug, when set (dev posture:
	// CSPRNG_DEFAULT_TENANT_SLUG), takes precedence over the
	// Host-derived x-tenant-slug for the anonymous SubmitEvidence
	// branch (TKT-332 amendment): the default slug is resolved
	// and its tenant attached, and the Host slug is ignored
	// entirely. Empty means Host-slug resolution applies. An
	// unresolvable default slug fails closed exactly like an
	// unknown Host slug — it never blocks boot.
	DefaultTenantSlug string

	// Enforced is the method set (keys are grpc full-method names)
	// this interceptor guards. Nil or EMPTY IS A WIRING ERROR: the
	// constructor then returns an interceptor that refuses EVERY
	// call with codes.Internal. A silently-empty enforced set would
	// pass every call through untouched — the fail-open this ticket
	// exists to remove. Exactly one key belongs here today; see
	// NewSearchEnforcedMethodSet.
	Enforced map[string]struct{}
}

// anonymousMethods is the closed list of full-method names that
// bypass JWT enforcement and enter the anonymous tenant branch below.
// Each member is deliberate and carries its own tenancy story: the
// three ProviderJourneyService RPCs are unauthenticated end-to-end
// (ADR-040 D1 / TKT-331b / TKT-331k / TKT-331i), and the public
// provider read is @Public on the gateway (TKT-155g). Membership here
// does NOT make a method safe on its own — the handler and its
// fail-closed tenant resolution remain the authority. Nothing else
// may be added without the same ruling; in particular the enforced
// set above is separate and a method must never be in both.
var anonymousMethods = []string{
	providerv1.ProviderJourneyService_SubmitEvidence_FullMethodName,
	providerv1.ProviderJourneyService_GetIntakeRequirements_FullMethodName,
	providerv1.ProviderJourneyService_AcceptRedemption_FullMethodName,
	providerv1.ProviderReadService_GetPublicProviderProfile_FullMethodName,
}

// NewSearchEnforcedMethodSet returns the enforced-method set: the
// ONE method this interceptor guards, keyed by the GENERATED
// constant searchv1.SemanticRetrieval_Search_FullMethodName
// (internal/grpc/pb/csprng/search/v1/search_grpc.pb.go:25).
//
// Nothing in the key is typed by hand. A hand-concatenated
// service/method string is the defect class the ticket's review loop
// caught and eliminated: a bare `search.v1.SemanticRetrieval`
// matches ZERO methods, so the interceptor would enforce nothing —
// a total fail-open that still reads as correct on inspection. The
// generated constant makes both the service segment and the method
// segment compiler-supplied.
//
// The set is a single method by decision (not by omission): the
// other three SemanticRetrieval methods read their tenant from the
// request body rather than the authz context. Widening it is a
// separate decision with its own regression surface.
func NewSearchEnforcedMethodSet() map[string]struct{} {
	return map[string]struct{}{
		searchv1.SemanticRetrieval_Search_FullMethodName: {},
	}
}

// NewAvailabilityBookingSearchEnforcedMethodSet returns the enlarged
// enforced-method set for the JWT-claims tenant interceptor (D9/D9a):
// SEVEN entries — availability + five booking + Search — with
// ApplyPaymentSignal deliberately excluded (D10/D10b/D9a(b)).
// The keys are the full gRPC method names as generated by the proto
// compiler; hand-concatenated strings are the defect class this
// function avoids.
//
// TKT-293b: the ten ProviderJourneyService RPCs join the set, so
// provider-journey tenancy resolves through this interceptor (R11).
func NewAvailabilityBookingSearchEnforcedMethodSet() map[string]struct{} {
	return map[string]struct{}{
		availv1.AvailabilityService_QuerySlots_FullMethodName:        {},
		bookingv1.BookingJourneyService_CreateBooking_FullMethodName: {},
		bookingv1.BookingJourneyService_GetBooking_FullMethodName:    {},
		// TKT-307a: ListBookings joins the enforced set so the tenant
		// context its handler resolves is actually populated in prod.
		bookingv1.BookingJourneyService_ListBookings_FullMethodName: {},
		// TKT-307c: the C-side card-collection RPCs read their tenant and
		// consumer identity from the validated claims this interceptor
		// injects — they must be enforced or every call fails closed.
		bookingv1.ConsumerPaymentService_CreatePaymentSetupIntent_FullMethodName:    {},
		bookingv1.ConsumerPaymentService_SavePaymentMethod_FullMethodName:           {},
		bookingv1.BookingJourneyService_ConfirmBooking_FullMethodName:               {},
		bookingv1.BookingJourneyService_RejectBooking_FullMethodName:                {},
		bookingv1.BookingJourneyService_CancelBooking_FullMethodName:                {},
		searchv1.SemanticRetrieval_Search_FullMethodName:                            {},
		providerv1.ProviderJourneyService_ListAvailability_FullMethodName:           {},
		providerv1.ProviderJourneyService_GetProviderSettings_FullMethodName:        {},
		providerv1.ProviderJourneyService_PutProviderSettings_FullMethodName:        {},
		providerv1.ProviderJourneyService_CreateAvailabilityBlock_FullMethodName:    {},
		providerv1.ProviderJourneyService_GetAvailabilityBlock_FullMethodName:       {},
		providerv1.ProviderJourneyService_UpdateAvailabilityBlock_FullMethodName:    {},
		providerv1.ProviderJourneyService_DeleteAvailabilityBlock_FullMethodName:    {},
		providerv1.ProviderJourneyService_CreateAvailabilityOverride_FullMethodName: {},
		providerv1.ProviderJourneyService_UpdateAvailabilityOverride_FullMethodName: {},
		// TKT-293b: the nine remaining ProviderJourneyService RPCs join
		// the set, so provider-journey tenancy resolves through
		// this interceptor (R11). SubmitEvidence is NOT here: ADR-040
		// D1/D2 makes it anonymous (TKT-331b) — it takes the
		// anonymous slug branch in NewJWTClaimsTenantInterceptor
		// below and is deliberately absent from the enforced set.
		providerv1.ProviderJourneyService_DeleteAvailabilityOverride_FullMethodName: {},
		// TKT-331j: the wave-2 profile carrier reads the JWT-claims
		// TenantContext (tenantID) and resolves the caller via the
		// subject binding, so both RPCs are authenticated like the
		// sibling reads — deliberately NOT the anonymous slug branch.
		providerv1.ProviderJourneyService_GetProviderProfile_FullMethodName:  {},
		providerv1.ProviderJourneyService_SaveProviderProfile_FullMethodName: {},
		// TKT-156f: the dev-only consumer payment-simulation RPC reads
		// tenant and consumer from the validated claims this interceptor
		// injects. ApplyPaymentSignal stays deliberately OUT (D9a(b)).
		bookingv1.BookingJourneyService_SimulateBookingPayment_FullMethodName: {},
	}
}

// jwtTenantUnauthenticated returns the SINGLE denial error this
// interceptor emits, after logging why.
//
// The message is deliberately generic and identical for every
// denial. A typed reason in the gRPC status message would let a
// caller probe the validator — "expired" versus "bad signature"
// versus "revoked" versus "unknown issuer" is a free oracle. The
// Fiber path returns a generic 401 body for exactly this reason
// (middleware.go:180-184). The detail goes to the server log only,
// and NEVER includes the token.
//
// TKT-106y (ADR-018b:47) widened the rule from "one reason for the
// interceptor's denials" to "one reason for EVERY denial on the
// composed search path": the literal is now `search not permitted`
// (searchNotPermitted), the SAME value the authz gate's denial and
// the handler's missing-tenant-context denial return. A caller that
// presented no bearer and a caller whose tenant scope did not match
// must be INDISTINGUISHABLE — otherwise the reason string is an
// oracle that says which half of the path rejected them.
//
// The status code is unchanged (codes.Unauthenticated) and the cause
// is still logged internally with full specificity, never the token.
//
// The blast radius is the enforced set, which is Search alone
// (NewSearchEnforcedMethodSet): the other three SemanticRetrieval
// methods pass straight through this interceptor.
func jwtTenantUnauthenticated(method, reason string, fields ...zap.Field) error {
	f := make([]zap.Field, 0, len(fields)+2)
	f = append(f, zap.String("method", method), zap.String("reason", reason))
	f = append(f, fields...)
	authLogWarn("jwt tenant interceptor: denied", f...)
	return status.Error(codes.Unauthenticated, searchNotPermitted)
}

// extractBearerFromMetadata pulls the raw JWT out of the incoming
// gRPC metadata, mirroring extractBearerToken (middleware.go:141-158)
// field for field: the canonical "Bearer <token>" form, the scheme
// compared case-insensitively (RFC 7235 §2.1), SplitN on the FIRST
// space so a token with internal whitespace survives, and an empty
// token treated as malformed. The sentinel errors are the SAME
// package-private values the Fiber path uses, so "client sent
// nothing" and "client sent nonsense" stay distinguishable in the
// logs while both become one generic 401 on the wire.
func extractBearerFromMetadata(md metadata.MD) (string, error) {
	// A repeated key carries multiple values; the first is the one
	// the HTTP/2 layer saw first, and it is the only one this
	// interceptor acts on.
	vals := md.Get(grpcAuthorizationMDKey)
	if len(vals) == 0 {
		return "", errMissingAuthHeader
	}
	authzHeader := vals[0]
	if strings.TrimSpace(authzHeader) == "" {
		return "", errMissingAuthHeader
	}
	parts := strings.SplitN(authzHeader, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", errMalformedAuthHeader
	}
	tok := strings.TrimSpace(parts[1])
	if tok == "" {
		return "", errMalformedAuthHeader
	}
	return tok, nil
}

// serviceIdentityAllowed reports whether a SubmitEvidence
// service-identity JWT's validated iss may use the exemption:
// listed identities pass; an empty identity never matches
// (fail-closed), exactly as RecordService.peerAllowed treats an
// empty mTLS peer identity (record_grpc.go:198-208).
//
// ADR-040 D1 (TKT-331b): the exemption this gated is deleted —
// SubmitEvidence no longer reaches the JWT path at all. The
// helper and the ServiceIdentityIssuers config field are retained
// only so the TKT-331d removal lane can delete the field, its
// server.go read, and this helper in one bookkeeping commit
// without a cross-lane interleave; nothing calls this helper now.
func serviceIdentityAllowed(identity string, allowlist []string) bool {
	if identity == "" {
		return false
	}
	for _, allowed := range allowlist {
		if identity == allowed {
			return true
		}
	}
	return false
}

// isValidTenantSlug reports whether slug has the gateway's
// isValidTenantSlug shape (lowercase alphanumerics + hyphens, ≤63).
func isValidTenantSlug(slug string) bool {
	if len(slug) < 1 || len(slug) > 63 {
		return false
	}
	for _, r := range slug {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// firstMetadataValue returns the first non-empty value for key,
// or "" when absent. Used for the correlation id and (TKT-332)
// the anonymous tenant slug — never for any other tenancy.
func firstMetadataValue(md metadata.MD, key string) string {
	for _, v := range md.Get(key) {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// NewJWTClaimsTenantInterceptor returns a gRPC unary server
// interceptor that authenticates the ENFORCED method set with the
// caller's Core bearer JWT and attaches the tenant context BOTH ways
// before the handler runs:
//
//	authz.WithTenantContext(ctx, tc)            // identity — what Search reads
//	db.WithTenantContext(ctx, uuid, isB1Admin)  // RLS scope  — what the DB layer reads
//
// Signature shape mirrors NewTenantContextInterceptor so the two
// read as siblings in the chain.
//
// Contract, in order, for a method that IS enforced:
//  1. bearer from the `authorization` metadata key
//  2. denylist fast path (before crypto, as on the Fiber path)
//  3. authz.ValidateClaims
//  4. authz.IssuerAllowed, when an allowlist is configured
//  5. claimsToRoles — string[] claims to typed []authz.Role
//  6. build the authz.TenantContext from the validated claims
//  7. isB1Admin = hasRole(roles, authz.RoleB1PlatformAdmin) — claim-only
//  8. parse claims.TenantID into the RLS UUID, fail-closed
//  9. attach both keys, authz first then db
//
// 10. call the handler
//
// Every denial returns codes.Unauthenticated with the handler NOT
// invoked — a bad token never reaches application code.
//
// A call OUTSIDE the enforced set is passed straight through with
// the context untouched. That is what leaves grpc.health.v1.Health
// (mesh liveness probes carry no bearer), csprng.signal.v1.Opaque
// RecordService (enrollment authenticates with opaque credentials)
// and csprng.auth.v1.AuthService (it is what MINTS and validates the
// tokens) working exactly as they did before this slice landed.
//
// An EMPTY enforced set is a wiring error and refuses every call
// with codes.Internal rather than passing everything through.
func NewJWTClaimsTenantInterceptor(cfg JWTClaimsInterceptorConfig) grpc.UnaryServerInterceptor {
	if len(cfg.Enforced) == 0 {
		return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			method := ""
			if info != nil {
				method = info.FullMethod
			}
			authLogWarn("jwt tenant interceptor: enforced method set is EMPTY — refusing every call (fail-closed; wiring error)",
				zap.String("method", method))
			return nil, status.Error(codes.Internal, "internal error")
		}
	}

	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		method := ""
		if info != nil {
			method = info.FullMethod
		}
		// ADR-040 D2(b) anonymous branch (TKT-331b, re-modelled by
		// TKT-332): SubmitEvidence is unauthenticated end-to-end (D1)
		// and deliberately not in the enforced set, so it would
		// otherwise pass through with no tenancy at all. Tenancy on
		// this leg is forced by the gateway's origin: the gateway
		// forwards the Host-derived slug as the x-tenant-slug gRPC
		// metadata key, and Core resolves it in-process (the slug is
		// the sole tenancy source for this RPC — the x-tenant-id
		// read is deleted). On a resolved slug, attach the
		// constructed anonymous TenantContext{UserID:"", Roles:[]}
		// (D2(c)): there is no caller identity to carry. On an absent,
		// malformed, unknown, or unresolvable slug, attach nothing
		// and let the handler deny generically (fail-closed, D2(b)).
		// TKT-332 amendment (user ruling 2026-11-09): when
		// DefaultTenantSlug is set (dev posture), it IS the provided
		// tenant context — resolve it and ignore the Host slug
		// entirely; only when unset does Host-slug resolution apply.
		// TKT-331k: GetIntakeRequirements joins the same branch —
		// it is unauthenticated end-to-end and shares the TKT-332
		// resolution byte-for-byte, including DefaultTenantSlug
		// precedence. It is NOT added to the enforced set below.
		// TKT-331i: AcceptRedemption joins the same branch — the
		// redemption token is its credential (the claim proof),
		// so no JWT is required or consulted; the token is
		// validated inside the handler against the attached
		// tenant's provider_redemption_tokens. It is likewise NOT
		// added to the enforced set: adding it would 401 every
		// token-bearing accept (exactly the defect this branch
		// exists to prevent), and no other method's JWT rule
		// changes.
		// TKT-155g: the browser-facing public provider read is @Public
		// on the gateway and reaches Core with no JWT. It joins this
		// branch with the SAME slug / DefaultTenantSlug fail-closed
		// precedence, and is deliberately NOT added to the enforced
		// set (that would 401 every anonymous public read). Unlike
		// the three sibling RPCs, its handler degrades to the dev
		// default tenant via db.TenantIDFromContext (provider_grpc.go:
		// 44-51), so the RLS key is attached too — only for this
		// method; the siblings keep their authz-only behavior.
		if slices.Contains(anonymousMethods, method) {
			md, _ := metadata.FromIncomingContext(ctx)
			slug := firstMetadataValue(md, "x-tenant-slug")
			if cfg.DefaultTenantSlug != "" {
				slug = cfg.DefaultTenantSlug
			}
			if slug != "" && isValidTenantSlug(slug) && cfg.TenantSlugResolver != nil {
				if tenantID, ok := cfg.TenantSlugResolver(ctx, slug); ok && tenantID != "" {
					tc := &authz.TenantContext{
						UserID:    "",
						TenantID:  tenantID,
						Roles:     []authz.Role{},
						RequestID: firstMetadataValue(md, "x-request-id"),
					}
					ctx = authz.WithTenantContext(ctx, tc)
					if method == providerv1.ProviderReadService_GetPublicProviderProfile_FullMethodName {
						// Only the public provider read additionally
						// attaches the DB/RLS tenant scope: its handler
						// degrades via db.TenantIDFromContext, while the
						// three intake RPCs keep authz-only context.
						// An unparseable resolved id attaches no RLS
						// scope; the handler then fails closed on the
						// missing tenant_id, exactly as for an absent
						// or unresolvable slug.
						if rlsTenantID, parseErr := uuid.Parse(tenantID); parseErr == nil {
							ctx = db.WithTenantContext(ctx, rlsTenantID, false)
						}
					}
				}
			}
			return handler(ctx, req)
		}
		if _, enforced := cfg.Enforced[method]; !enforced {
			return handler(ctx, req)
		}

		// (1) Extract the bearer. Absent / malformed / empty denies
		// before any crypto.
		md, _ := metadata.FromIncomingContext(ctx)
		rawToken, err := extractBearerFromMetadata(md)
		if err != nil {
			return nil, jwtTenantUnauthenticated(method, err.Error())
		}

		// (2) Denylist fast path — a revoked token costs a hash
		// lookup, not a signature verification.
		if cfg.Denied != nil && cfg.Denied(rawToken) {
			return nil, jwtTenantUnauthenticated(method, "token is denylisted (revoked)")
		}

		// (3) Validate the JWT: signature, iss/aud/exp, role shape,
		// and tenant_id presence for non-B1 roles.
		claims, err := authz.ValidateClaims(rawToken, cfg.Validate)
		if err != nil {
			// The error text is a typed authz sentinel (e.g.
			// "authz: invalid claims: token expired"); it never
			// echoes the token, and it never reaches the caller.
			return nil, jwtTenantUnauthenticated(method, "ValidateClaims rejected the token", zap.String("cause", err.Error()))
		}

		// (4) Issuer allowlist. Skipped when the allowlist is empty,
		// matching middleware.go:239; ValidateClaims has already
		// enforced ExpectedIssuer when that is configured.
		//
		// ADR-040 D1 (TKT-331b): the TKT-293g service-identity
		// exemption is deleted. SubmitEvidence is no longer in the
		// enforced set, so this interceptor never reaches this
		// branch for it; the anonymous slug branch below
		// owns its tenancy. Every method that reaches here keeps
		// the ordinary JWT rule unchanged.
		if len(cfg.AllowedIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, cfg.AllowedIssuers) {
			return nil, jwtTenantUnauthenticated(method, "issuer is not on the allowlist", zap.String("issuer", claims.Issuer))
		}

		// (5) Claims roles -> typed roles. Defence in depth: a token
		// ValidateClaims accepted should never fail here.
		roles, err := claimsToRoles(claims.Roles)
		if err != nil {
			return nil, jwtTenantUnauthenticated(method, "claims roles could not be typed", zap.Error(err))
		}

		// (6) The authz identity the handler reads.
		tc := &authz.TenantContext{
			UserID:   claims.Subject,
			TenantID: claims.TenantID,
			Roles:    roles,
		}

		// (7) B1 admin, claim-only and settled as such: no
		// membership-repository lookup runs on this path, so this is
		// NOT the two-source rule the Fiber path applies. The claim
		// is a validated input (step 3 rejected unknown roles) and
		// the enforced set bounds what this flag can reach.
		isB1Admin := hasRole(roles, authz.RoleB1PlatformAdmin)

		// (8) The RLS UUID. Fail-closed on both edges: a tenant_id
		// that is present but unparseable denies, and so does an
		// absent tenant_id for a non-B1 actor. Only a B1 admin may
		// proceed without one, carrying uuid.Nil — which formats as
		// the all-zero UUID and therefore matches no tenant, so the
		// RLS policies hide everything (db/rls.go:65-70). Note
		// step 3 already rejected the missing-tenant_id case for a
		// non-B1 role; this is the second, independent fail-closed
		// layer, mirroring middleware.go:332-348.
		var rlsTenantID uuid.UUID
		if claims.TenantID != "" {
			parsed, parseErr := uuid.Parse(claims.TenantID)
			if parseErr != nil {
				return nil, jwtTenantUnauthenticated(method, "tenant_id claim is not a UUID", zap.Error(parseErr))
			}
			rlsTenantID = parsed
		} else if !isB1Admin {
			return nil, jwtTenantUnauthenticated(method, "non-B1 role without tenant_id")
		}

		// (9) Attach BOTH keys. The order matches middleware.go:349-350
		// and is kept so the two paths stay diffable; the keys
		// themselves are distinct, so nothing about the order is
		// load-bearing beyond readability.
		newCtx := authz.WithTenantContext(ctx, tc)
		newCtx = db.WithTenantContext(newCtx, rlsTenantID, isB1Admin)

		// (10)
		return handler(newCtx, req)
	}
}
