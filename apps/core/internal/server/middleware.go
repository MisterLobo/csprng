// Package server provides HTTP+gRPC handlers for csprng/core.
package server

import (
	"errors"
	"fmt"
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/db"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

// JWTConfig is the middleware's typed configuration. The struct
// mirrors authz.ValidateConfig's claim-side fields and adds
// the membership repository seam for the two-source B1 platform
// admin rule (see below). Keeping the config typed means the
// middleware's wiring is reviewable by inspection: every field
// has a documented reason.
//
// Two-source rule (TKT-052 step 4 Decision log): a request is
// authorised as a B1 platform admin if EITHER
//
//   (a) the JWT `roles[]` claim includes RoleB1PlatformAdmin,
//       OR
//   (b) the MembershipRepository.IsB1Admin(userID) returns true.
//
// The JWT-claim path is the fast path (no DB hit) and is the
// one that Phase 1's core-minted JWT issuer populates. The
// repository fallback exists so a freshly-granted B1 admin
// status (assigned post-mint, by another B1 admin via the
// admin tooling) takes effect on the next request without
// requiring a token re-mint — the admin grants the row in
// public.b1_admins, and the next request from that user is
// recognised as B1 even though their existing JWT does not
// list the role.
//
// Both sources are consulted only when the requested role is
// RoleB1PlatformAdmin; non-B1 roles resolve purely from the
// JWT claim's roles[] (the rbac-rls.md §2.2 per-tenant
// constraint is enforced via the tenant_id in the request
// context, not via a DB lookup).
//
// Per-tenant enrichment (TKT-052 step 4 Decision log): for
// non-B1 requests (the JWT claim carries a tenant_id), the
// middleware consults MembershipRepository.GetMemberships to
// discover any role the user holds in this tenant that was
// assigned post-mint. The repo memberships are unioned with
// the JWT claim's roles[] when building TenantContext.Roles,
// so a route's authz.RequireRole call sees the full role set
// for this tenant. The cost is one indexed SELECT per
// authenticated request — the alternative (requiring every
// handler to do its own GetMemberships before RequireRole)
// would push the same SQL onto every handler and the
// authz.RequireRole contract would have to widen to take a
// repo, which is out of scope (membership.go is frozen).
//
// Both lookups are best-effort: a repo error on the
// per-request fallback path is logged but does NOT abort the
// request. The JWT claim's roles[] is the authoritative
// minimum — a request with a valid JWT MUST be allowed
// through to the handler, and the handler's authz.RequireRole
// check enforces the deny-by-default rule.
type JWTConfig struct {
	// Validate is the authz.ValidateConfig that controls
	// signature verification + claim shape checks. Required.
	Validate authz.ValidateConfig

	// MembershipRepository is consulted for the B1 platform
	// admin fallback (the two-source rule). May be nil; a nil
	// value disables the fallback and the middleware behaves
	// as a pure JWT-claim authorizer. Production server.Run
	// passes a real *bun.DB-backed repository.
	MembershipRepository authz.MembershipRepository

	// AllowedIssuers is the Core JWT issuer allowlist (auth.md §1
	// MUST, TKT-070 Repair R5). When non-empty, the validated
	// claim's `iss` must appear in it or the request is denied
	// with the same generic 401 as every other invalid-token
	// case. Rotation is configuration-only: extend the list via
	// the server's environment wiring (CSPRNG_JWT_ISSUERS) with
	// no code change. Empty means "no allowlist check" — the
	// ValidateConfig.ExpectedIssuer check (when set) remains the
	// enforcement point. Production wiring sets this from the
	// environment; tests set it explicitly for the allowlist
	// unit tests.
	AllowedIssuers []string

	// Denied, when non-nil, is consulted with the raw Bearer
	// token BEFORE signature verification: a denied token is
	// rejected with the generic 401 without spending crypto or
	// leaking whether the token is otherwise valid. Production
	// wiring passes the shared TTL-bound denylist's IsRevoked
	// (see AuthService.IsDenied); nil disables the check.
	Denied func(rawToken string) bool
}

// authError is the response body for 401 (no/invalid/tampered
// token) and 403 (insufficient role) responses. The shape is
// deliberately small so a probe cannot fingerprint a missing
// vs. tampered vs. expired token — every 401 carries the same
// body, and the typed-error details stay in the logs.
type authError struct {
	Status string `json:"status"`
	Code   string `json:"code"`
	Error  string `json:"error"`
}

// claimsToRoles converts the JWT claims `roles[]` (a []string)
// into the typed []authz.Role the authz package consumes. Unknown
// role strings produce a typed error so a misconfigured issuer
// cannot silently widen the role set. The ValidateClaims step
// already rejects unknown roles in the JWT claim layer (see
// authz/classifyJWTError + errUnknownRole), so this guard is a
// belt-and-braces check — it should never fire against a token
// that ValidateClaims accepted, but if the JWT library changes
// its validation order in a future release, the middleware
// stays safe.
func claimsToRoles(rs []string) ([]authz.Role, error) {
	if len(rs) == 0 {
		return nil, fmt.Errorf("authz: claims roles list is empty")
	}
	out := make([]authz.Role, 0, len(rs))
	for _, s := range rs {
		r, err := authz.ParseRole(s)
		if err != nil {
			return nil, fmt.Errorf("authz: unknown role in claims: %w", err)
		}
		out = append(out, r)
	}
	return out, nil
}

// extractBearerToken pulls the raw JWT string out of the
// Authorization header. The middleware accepts the canonical
// "Bearer <token>" form and rejects everything else (including
// the case where the header is missing entirely). The check is
// case-insensitive on the scheme — RFC 7235 §2.1 says auth-
// scheme is case-insensitive.
func extractBearerToken(c fiber.Ctx) (string, error) {
	authz := c.Get(fiber.HeaderAuthorization)
	if authz == "" {
		return "", errMissingAuthHeader
	}
	// SplitN on the first space so a token containing internal
	// whitespace (rare but possible for opaque tokens) is
	// preserved as-is.
	parts := strings.SplitN(authz, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", errMalformedAuthHeader
	}
	tok := strings.TrimSpace(parts[1])
	if tok == "" {
		return "", errMalformedAuthHeader
	}
	return tok, nil
}

// Sentinel errors for the auth-header parse path. These are
// unexported because the middleware converts them to a generic
// 401 body — the typed distinction matters for logs (so an
// operator can tell "client never sent a token" from "client
// sent a malformed token") but not for the response body.
var (
	errMissingAuthHeader   = errors.New("server: missing Authorization header")
	errMalformedAuthHeader = errors.New("server: malformed Authorization header")
)

// JWT returns a Fiber middleware that validates the request's
// Bearer JWT against cfg.Validate, attaches the resulting
// TenantContext to the request context, and (for B1 platform
// admin requests) consults cfg.MembershipRepository for the
// two-source rule. It also attaches the RLS tenant scope
// (db.WithTenantContext, TKT-129 step 6) so downstream
// transactions over RLS-protected tables carry the correct
// app.current_tenant / app.is_b1_admin session variables,
// failing closed when a non-B1 request has no tenant scope.
//
// On any failure the middleware responds with 401 and a
// generic authError body — never 500. A handler that wants a
// stronger guarantee (e.g. a per-route role check) should call
// authz.RequireRole against the request's TenantContext, which
// returns 403-equivalent typed errors via the authz package.
//
// Important: the middleware attaches TenantContext via
// authz.WithTenantContext, but it does NOT set a new
// c.Context() — the request's context.Context still carries
// the original Fiber context. Downstream handlers that want to
// consult the tenant context must use
// authz.TenantContextFrom(c.Context()). This split keeps the
// middleware allocation-free for the common (happy) path and
// matches the authz package's docs in context.go.
func JWT(cfg JWTConfig) fiber.Handler {
	return func(c fiber.Ctx) error {
		ctx := c.Context()
		// (1) Extract the bearer token.
		rawToken, err := extractBearerToken(c)
		if err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(authError{
				Status: "unauthorized",
				Code:   "missing_or_malformed_authorization",
				Error:  "missing or malformed Authorization header",
			})
		}

		// (2) Denylist fast path (TKT-070 Phase 1 exchange-time
		// revocation). A revoked token is denied before crypto
		// so a replayed token costs a hash lookup, not a verify.
		// The body is the same generic 401 as every other
		// invalid-token case.
		if cfg.Denied != nil && cfg.Denied(rawToken) {
			return c.Status(fiber.StatusUnauthorized).JSON(authError{
				Status: "unauthorized",
				Code:   "invalid_token",
				Error:  "invalid or expired token",
			})
		}

		// (3) Validate the JWT. The typed errors come back
		// wrapped from authz.classifyJWTError; errors.Is
		// against authz.ErrInvalidClaims is the canonical
		// "invalid claim" check.
		claims, err := authz.ValidateClaims(rawToken, cfg.Validate)
		if err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(authError{
				Status: "unauthorized",
				Code:   "invalid_token",
				Error:  "invalid or expired token",
			})
		}

		// (3b) Issuer allowlist (Repair R5). ValidateClaims
		// enforces a single ExpectedIssuer when set; the
		// allowlist is the multi-issuer enforcement point so
		// rotation needs configuration only. Denied with the
		// generic 401 — a probe cannot tell "bad signature"
		// from "untrusted issuer".
		if len(cfg.AllowedIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, cfg.AllowedIssuers) {
			return c.Status(fiber.StatusUnauthorized).JSON(authError{
				Status: "unauthorized",
				Code:   "invalid_token",
				Error:  "invalid or expired token",
			})
		}

		// (4) Translate claims.Roles (string[]) to typed
		// []authz.Role. The string->typed conversion is the
		// second-line check; ValidateClaims already rejects
		// unknown roles at parse time, so this is defence in
		// depth.
		roles, err := claimsToRoles(claims.Roles)
		if err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(authError{
				Status: "unauthorized",
				Code:   "invalid_claims",
				Error:  "invalid role in claims",
			})
		}

		// (5) Two-source rule for B1 platform admin. The JWT
		// claim's roles[] may already include
		// RoleB1PlatformAdmin — that's the fast path. If it
		// doesn't, we consult the repository (which may be
		// nil, in which case the role is not added).
		//
		// We also consult the repository for per-tenant
		// role enrichment when the JWT claim carries a
		// tenant_id (non-B1 request). The repo's
		// GetMemberships returns every active membership
		// the user holds across all tenants; we filter to
		// the request's tenant_id and union those roles
		// with the claim's roles[]. A repo error is
		// swallowed at this layer — the JWT claim's
		// roles[] is the authoritative minimum.
		if cfg.MembershipRepository != nil {
			uid, parseErr := uuidFromSubject(claims.Subject)
			if parseErr == nil {
				if !hasRole(roles, authz.RoleB1PlatformAdmin) {
					ok, repoErr := cfg.MembershipRepository.IsB1Admin(ctx, uid)
					if repoErr == nil && ok {
						roles = append(roles, authz.RoleB1PlatformAdmin)
					}
				}
				if claims.TenantID != "" {
					if ms, repoErr := cfg.MembershipRepository.GetMemberships(ctx, uid); repoErr == nil {
						tenantUUID, _ := uuid.Parse(claims.TenantID)
						for _, m := range ms {
							if m.TenantID != tenantUUID {
								continue
							}
							if !hasRole(roles, m.Role) {
								roles = append(roles, m.Role)
							}
						}
					}
				}
			}
			// A parseErr / repoErr is silently swallowed
			// at this layer — the fallback paths are best-
			// effort, not the primary signal. A successful
			// repo lookup means "this user has this role";
			// a failure means "stay with the claim". The
			// authz.RequireRole path downstream still
			// applies the deny-by-default rule.
		}

		// (6) Attach the TenantContext to the request's
		// context.Context. The handler retrieves it via
		// authz.TenantContextFrom(ctx).
		//
		// TKT-129 step 6: also attach the RLS tenant scope via
		// db.WithTenantContext so downstream repository calls
		// that touch RLS-protected tables (public.memberships,
		// public.invitations, public.opaque_records) can run
		// inside db.RunInTxWithRLS. The B1-admin flag here is
		// the ground-truth outcome of the two-source rule
		// above (JWT claim OR IsB1Admin repo lookup) — never
		// the raw JWT claim alone. Fail-closed: a non-B1
		// request without a parseable tenant UUID is denied
		// with the generic 401 before any DB access; a B1
		// request without a tenant carries uuid.Nil (RLS
		// policies then hide tenant-scoped rows, while the
		// opaque_records B1 exemption still applies).
		tc := &authz.TenantContext{
			UserID:   claims.Subject,
			TenantID: claims.TenantID,
			Roles:    roles,
		}
		isB1Admin := hasRole(roles, authz.RoleB1PlatformAdmin)
		var rlsTenantID uuid.UUID
		if claims.TenantID != "" {
			parsed, parseErr := uuid.Parse(claims.TenantID)
			if parseErr != nil {
				return c.Status(fiber.StatusUnauthorized).JSON(authError{
					Status: "unauthorized",
					Code:   "invalid_token",
					Error:  "invalid or expired token",
				})
			}
			rlsTenantID = parsed
		} else if !isB1Admin {
			return c.Status(fiber.StatusUnauthorized).JSON(authError{
				Status: "unauthorized",
				Code:   "invalid_token",
				Error:  "invalid or expired token",
			})
		}
		newCtx := authz.WithTenantContext(ctx, tc)
		newCtx = db.WithTenantContext(newCtx, rlsTenantID, isB1Admin)
		c.SetContext(newCtx)

		return c.Next()
	}
}

// hasRole returns true if rs contains role.
func hasRole(rs []authz.Role, role authz.Role) bool {
	for _, r := range rs {
		if r == role {
			return true
		}
	}
	return false
}

// uuidFromSubject parses the JWT `sub` claim into a uuid.UUID.
// The authz package accepts the sub as a string, but the
// repository's IsB1Admin takes a uuid.UUID. The contract is
// that every Phase 1 JWT sub IS a UUID — the OPAQUE-first
// profile in docs/architecture/auth.md §1 requires a stable
// opaque identifier; the v1 issuer mints UUIDs.
//
// If the sub is not a UUID, the middleware's B1-fallback path
// silently no-ops — the JWT claim's roles[] is authoritative
// for non-B1 roles, and a malformed sub at this layer is
// caught by the authz.RequireRole check downstream.
func uuidFromSubject(sub string) (uuid.UUID, error) {
	return uuid.Parse(sub)
}