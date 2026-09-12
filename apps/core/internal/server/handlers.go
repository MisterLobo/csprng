// Package server provides HTTP handlers for the csprng/core server.
package server

import (
	"context"
	"runtime"
	"strings"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/gofiber/fiber/v3"
	"go.uber.org/zap"
)

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func handleLiveness(c fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"status":     "ok",
		"service":    "csprng-core",
		"version":    "0.1.0",
		"goroutines": runtime.NumGoroutine(),
	})
}

// handleReadiness builds the production readiness handler from cfg.
// It is a thin wrapper over handleReadinessWithCheckers using the
// DefaultCheckers probe set; tests that need hermetic probes call
// handleReadinessWithCheckers directly with fakes.
func handleReadiness(cfg *config.Config) fiber.Handler {
	return handleReadinessWithCheckers(DefaultCheckers(cfg))
}

// handleReadinessWithCheckers builds the readiness handler from an
// injected probe set. Each checker runs unwrapped (no breaker, no
// retry) per ADR-014: a failing probe surfaces as degraded/503
// immediately.
func handleReadinessWithCheckers(checkers []HealthChecker) fiber.Handler {
	return func(c fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.Context(), 3*time.Second)
		defer cancel()
		res := &readyResponse{
			Status:   "ok",
			Services: map[string]*probeResult{},
		}

		for _, hc := range checkers {
			start := time.Now()
			res.Services[hc.Name()] = makeResult(start, hc.Check(ctx))
		}

		for _, r := range res.Services {
			if r.Status != "ok" {
				res.Status = "degraded"
				break
			}
		}

		statusCode := fiber.StatusOK
		if res.Status != "ok" {
			statusCode = fiber.StatusServiceUnavailable
		}

		return c.Status(statusCode).JSON(res)
	}
}

func handleMetrics(c fiber.Ctx) error {
	c.Set("Content-Type", "text/plain; version=0.0.4")
	return c.SendString(`# HELP csprng_core_up Core service is up
# TYPE csprng_core_up gauge
csprng_core_up 1
`)
}

// handleAdminProbe is the B1 platform admin probe endpoint
// wired at /readyz/admin. It is the §2.4 enforcement-point
// witness for the B1 platform admin role: every platform
// settings route and admin operation routes through this
// check, and the probe is the canary for "the B1 path works
// end-to-end".
//
// Contract:
//   - 200 with {user_id, tenant_id, roles} for the
//     authenticated context when the caller is a B1 platform
//     admin (via JWT claim OR MembershipRepository.IsB1Admin,
//     per the TKT-052 step 4 Decision log two-source rule).
//   - 403 with {status: "forbidden"} when the caller is not
//     B1 (the JWT claim is wrong AND the repo says no). The
//     403 path is the §2.4 "deny by default" rule applied.
//   - 401 when the JWT is missing/invalid/tampered/expired.
//     This branch is owned by the JWT middleware; the handler
//     only sees authenticated requests.
//
// The endpoint is intentionally cheap: no DB lookup, no
// migration check, no upstream health probe — the role check
// is the entire contract. The /readyz endpoint is the
// platform-wide health probe; /readyz/admin is the per-role
// authorisation witness for the B1 platform admin path. The
// split keeps the liveness probe cheap while still letting
// ops confirm the admin gating is wired correctly.
//
// Reuses the readyResponse shape? No — the body is the
// authenticated context, not a service map. The 403 body is
// distinct from the 401 body so a probe can distinguish "you
// are not allowed" from "you did not authenticate".
func handleAdminProbe(c fiber.Ctx) error {
	if err := authz.RequireRole(c.Context(), authz.RoleB1PlatformAdmin); err != nil {
		// authz.RequireRole returns a typed error; we
		// surface a generic 403 body so a probe cannot
		// distinguish "no tenant context" from "role
		// denied" — the audit log carries the typed
		// reason.
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"status": "forbidden",
			"error":  "insufficient role",
		})
	}
	tc, _ := authz.TenantContextFrom(c.Context())
	// tc is guaranteed non-nil here: authz.RequireRole
	// returns ErrNoTenantContext before the role check, so a
	// non-nil tc is implied. The lookup is a belt-and-braces
	// for future refactors that change RequireRole's order.
	if tc == nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"status": "error",
			"error":  "authz.RequireRole passed but TenantContextFrom returned nil",
		})
	}
	roleStrs := make([]string, len(tc.Roles))
	for i, r := range tc.Roles {
		roleStrs[i] = string(r)
	}
	return c.JSON(fiber.Map{
		"user_id":   tc.UserID,
		"tenant_id": tc.TenantID,
		"roles":     roleStrs,
	})
}

// ---------------------------------------------------------------------------
// TKT-070 Phase 1 auth exchange endpoints (Gateway-reached, internal only)
// ---------------------------------------------------------------------------

// AuthService is the Core JWT authority's exchange service: it
// validates Signal's short-lived assertions and mints Core JWT
// profile v1 tokens (POST /api/v1/auth/validate), and revokes Core
// JWTs into a TTL-bound denylist (POST /api/v1/auth/revoke).
//
// The endpoints are internal: only the Gateway reaches them (never
// browser-direct). Reachability is enforced at the network layer,
// not in the handlers — the handlers authenticate every call via
// the presented assertion/token itself.
//
// Request/response envelope shapes are INTERIM pending ADR-017 §3
// (JWT profile ratification): {"assertion"} in, {"token",
// "token_type", "expires_in"} out for validate; {"token"} in,
// {"revoked"} out for revoke. Error bodies are generic by design —
// every 401 carries the same shape so a probe cannot distinguish
// unknown-issuer from expired from no-membership (no enumeration).
type AuthService struct {
	// Exchange validates Signal assertions (issuer allowlist +
	// kid dispatch, Repair R5). Required.
	Exchange authz.ExchangeConfig

	// Mint configures Core JWT minting (profile v1, interim TTL).
	// Required.
	Mint authz.MintConfig

	// Validate verifies Core JWTs presented to /revoke.
	// Required. Note the issuer allowlist is NOT part of this
	// config (ExpectedIssuer stays empty) — HandleRevoke
	// enforces CoreIssuers explicitly so mint-time rotation
	// (primary change) and the allowlist stay in one place.
	Validate authz.ValidateConfig

	// CoreIssuers is the Core JWT issuer allowlist (Repair R5).
	// When non-empty, HandleRevoke denies tokens whose `iss`
	// is not listed, and server wiring mirrors the list into
	// the JWT middleware's AllowedIssuers.
	CoreIssuers []string

	// Repo powers the exchange-time membership check and the R3
	// server-side tenancy derivation. Required — a nil repo
	// denies every exchange (fail-closed, never defaulted).
	Repo authz.MembershipRepository

	// Denied is the shared TTL-bound Core JWT denylist. Required
	// for revoke; the middleware consults it via IsDenied.
	Denied *authz.Denylist

	// Seen tracks assertion `jti` single-use (replay reject).
	// Required for validate; nil disables the replay check.
	Seen *authz.SeenJTIs
}

// IsDenied reports whether the raw Core JWT is revoked. It is the
// middleware adapter: wire it as JWTConfig.Denied so every
// authenticated request pays the exchange-time revocation check. A
// nil service or nil denylist denies nothing (the middleware still
// enforces signature/issuer/expiry).
func (s *AuthService) IsDenied(raw string) bool {
	if s == nil || s.Denied == nil {
		return false
	}
	return s.Denied.IsRevoked(raw)
}

// validateRequest is the interim POST /api/v1/auth/validate body
// (envelope owned by ADR-017 §3).
type validateRequest struct {
	// Assertion is Signal's short-lived assertion token (the PAKE
	// output). The ONLY identity input: tenant/roles are derived
	// server-side, never read from this value (Repair R3).
	Assertion string `json:"assertion"`
}

// validateResponse is the interim validate success body.
type validateResponse struct {
	Token     string `json:"token"`
	TokenType string `json:"token_type"`
	ExpiresIn int64  `json:"expires_in"`
}

// revokeRequest is the interim POST /api/v1/auth/revoke body.
type revokeRequest struct {
	// Token is the Core JWT to invalidate.
	Token string `json:"token"`
}

// revokeResponse is the interim revoke success body.
type revokeResponse struct {
	Revoked bool `json:"revoked"`
}

// authLogInfo logs through the server logger when initialised
// (nil in tests). Raw tokens/assertions are NEVER logged — only
// fingerprints, subjects (audit attribution), and outcomes.
func authLogInfo(msg string, fields ...zap.Field) {
	if log != nil {
		log.Info(msg, fields...)
	}
}

// authLogWarn mirrors authLogInfo at warn level.
func authLogWarn(msg string, fields ...zap.Field) {
	if log != nil {
		log.Warn(msg, fields...)
	}
}

// HandleValidate implements POST /api/v1/auth/validate: validates
// the Signal assertion (signature, issuer allowlist, kid dispatch,
// audience, expiry), rejects assertion `jti` reuse, derives
// tenant_id/roles server-side from the validated sub via the
// membership repository (exchange-time check, Repair R3), and mints
// + returns the Core JWT profile v1.
func (s *AuthService) HandleValidate(c fiber.Ctx) error {
	var req validateRequest
	if err := c.Bind().JSON(&req); err != nil || strings.TrimSpace(req.Assertion) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(authError{
			Status: "error",
			Code:   "invalid_request",
			Error:  "invalid request",
		})
	}
	raw := strings.TrimSpace(req.Assertion)

	assertion, err := authz.ValidateAssertion(raw, s.Exchange)
	if err != nil {
		authLogWarn("auth validate: assertion denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return c.Status(fiber.StatusUnauthorized).JSON(authError{
			Status: "unauthorized",
			Code:   "invalid_token",
			Error:  "invalid or expired token",
		})
	}

	// Assertion `jti` single-use (replay reject). The denial is
	// the generic 401 — reuse is indistinguishable from any
	// other invalid assertion upstream.
	if s.Seen != nil {
		if err := s.Seen.CheckAndTrack(assertion.JTI, assertion.Expiry); err != nil {
			authLogWarn("auth validate: assertion reuse",
				zap.String("issuer", assertion.Issuer))
			return c.Status(fiber.StatusUnauthorized).JSON(authError{
				Status: "unauthorized",
				Code:   "invalid_token",
				Error:  "invalid or expired token",
			})
		}
	}

	// R3 + exchange-time check: tenancy comes ONLY from the
	// validated sub + membership lookup. Any failure — unknown
	// user, no membership, lookup error — is the generic 401 so
	// a probe cannot enumerate users or memberships.
	tenantID, roles, err := authz.DeriveTenancy(c.Context(), assertion.Subject, s.Repo)
	if err != nil {
		authLogWarn("auth validate: tenancy derivation denied",
			zap.String("issuer", assertion.Issuer))
		return c.Status(fiber.StatusUnauthorized).JSON(authError{
			Status: "unauthorized",
			Code:   "invalid_token",
			Error:  "invalid or expired token",
		})
	}

	token, err := authz.MintCoreJWT(assertion.Subject, tenantID, roles, s.Mint)
	if err != nil {
		authLogWarn("auth validate: mint failed", zap.Error(err))
		return c.Status(fiber.StatusInternalServerError).JSON(authError{
			Status: "error",
			Code:   "mint_failed",
			Error:  "internal error",
		})
	}

	// expires_in is derived from the TTL the minter applied, not
	// re-parsed from the token: the minter is the authority for
	// the lifetime it just issued.
	ttl := s.Mint.TTL
	if ttl <= 0 {
		ttl = authz.InterimAccessTTL
	}
	authLogInfo("auth validate: minted",
		zap.String("sub", assertion.Subject),
		zap.String("fingerprint", authz.TokenFingerprint(token)))
	return c.JSON(validateResponse{
		Token:     token,
		TokenType: "Bearer",
		ExpiresIn: int64(ttl.Seconds()),
	})
}

// HandleRevoke implements POST /api/v1/auth/revoke: validates the
// presented Core JWT and records it in the TTL-bound denylist until
// its own expiry (auth.md §1: entries live at most as long as the
// access lifetime they cancel). Revocation is idempotent —
// re-presenting a revoked token still returns revoked:true — and an
// already-expired token returns revoked:true without storing (it is
// already dead; storing it would only grow the set).
func (s *AuthService) HandleRevoke(c fiber.Ctx) error {
	var req revokeRequest
	if err := c.Bind().JSON(&req); err != nil || strings.TrimSpace(req.Token) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(authError{
			Status: "error",
			Code:   "invalid_request",
			Error:  "invalid request",
		})
	}
	raw := strings.TrimSpace(req.Token)

	claims, err := authz.ValidateClaims(raw, s.Validate)
	if err != nil {
		authLogWarn("auth revoke: token denied",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return c.Status(fiber.StatusUnauthorized).JSON(authError{
			Status: "unauthorized",
			Code:   "invalid_token",
			Error:  "invalid or expired token",
		})
	}
	// Issuer allowlist on the revoke path (Repair R5): a token
	// from an untrusted issuer is denied with the generic 401
	// rather than recorded — the denylist only ever holds tokens
	// from trusted issuers.
	if len(s.CoreIssuers) > 0 && !authz.IssuerAllowed(claims.Issuer, s.CoreIssuers) {
		authLogWarn("auth revoke: untrusted issuer",
			zap.String("fingerprint", authz.TokenFingerprint(raw)))
		return c.Status(fiber.StatusUnauthorized).JSON(authError{
			Status: "unauthorized",
			Code:   "invalid_token",
			Error:  "invalid or expired token",
		})
	}
	if s.Denied == nil {
		authLogWarn("auth revoke: no denylist configured")
		return c.Status(fiber.StatusInternalServerError).JSON(authError{
			Status: "error",
			Code:   "revoke_unavailable",
			Error:  "internal error",
		})
	}
	// Exchange-time effect: from this call on, the middleware's
	// Denied check rejects the token on every request.
	s.Denied.Revoke(raw, claims.Expiry)
	authLogInfo("auth revoke: revoked",
		zap.String("sub", claims.Subject),
		zap.String("fingerprint", authz.TokenFingerprint(raw)))
	return c.JSON(revokeResponse{Revoked: true})
}

// ---------------------------------------------------------------------------
// Probe types
// ---------------------------------------------------------------------------

type probeResult struct {
	Status  string `json:"status"`
	Latency string `json:"latency"`
	Error   string `json:"error,omitempty"`
}

type readyResponse struct {
	Status   string                  `json:"status"`
	Services map[string]*probeResult `json:"services"`
}

// ---------------------------------------------------------------------------
// Probe result shaping
// ---------------------------------------------------------------------------

func makeResult(start time.Time, err error) *probeResult {
	r := &probeResult{
		Status:  "ok",
		Latency: time.Since(start).String(),
	}
	if err != nil {
		r.Status = "fail"
		r.Error = err.Error()
	}
	return r
}
