// Package server provides HTTP handlers for the csprng/core server.
package server

import (
	"context"
	"io"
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

// prometheusWriter is the seam the /metrics route renders through.
//
// It is satisfied by the availability writer
// (availability.AsyncRateLimitMetrics) and by the pipeline writer
// (observability.Metrics, which renders the deny-path counter).
//
// The route takes a LIST of writers so the two metric families render on
// the SAME scrape, one after the other, in the order they are passed.
type prometheusWriter interface {
	WritePrometheus(io.Writer) error
}

func handleMetrics(c fiber.Ctx) error {
	return handleMetricsWithAvailability(c, nil)
}

// handleMetricsWithAvailability renders the /metrics body: the house
// core-up gauge, then every Prometheus writer it is given.
//
// A nil writer is SKIPPED, so a caller with no writer to add needs no
// change and an unwired metric family simply contributes nothing to the
// scrape.
func handleMetricsWithAvailability(c fiber.Ctx, writers ...prometheusWriter) error {
	var body strings.Builder
	body.WriteString(`# HELP csprng_core_up Core service is up
# TYPE csprng_core_up gauge
csprng_core_up 1
`)
	for _, writer := range writers {
		if writer == nil {
			continue
		}
		if err := writer.WritePrometheus(&body); err != nil {
			return err
		}
	}
	c.Set("Content-Type", "text/plain; version=0.0.4")
	return c.SendString(body.String())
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
// TKT-070 Core JWT authority (Gateway-reached, mesh-internal only)
// ---------------------------------------------------------------------------

// AuthService is the Core JWT authority's exchange service: it backs
// the csprng.auth.v1.AuthService gRPC server on :50051 (see
// auth_grpc.go) — validating Signal's short-lived assertions and
// minting Core JWT profile v1 tokens (ExchangeAssertion), and revoking
// Core JWTs into a TTL-bound denylist (RevokeToken).
//
// The endpoints are internal: only the Gateway dials them (never
// browser-direct; Phase 3 owns the proxy). Reachability is enforced at
// the network layer, not in the service — the service authenticates
// every call via the presented assertion/token itself.
//
// The Fiber POST /api/v1/auth/validate + /revoke routes formerly lived
// here; they were retired (gRPC-only surface per ADR-005) — the JSON
// request/response envelopes went with them. Error semantics stay
// generic by design — every denial carries the same shape so a probe
// cannot distinguish unknown-issuer from expired from no-membership
// (no enumeration).
type AuthService struct {
	// Exchange validates Signal assertions (issuer allowlist +
	// kid dispatch, Repair R5). Required.
	Exchange authz.ExchangeConfig

	// Mint configures Core JWT minting (profile v1, interim TTL).
	// Required.
	Mint authz.MintConfig

	// Validate verifies Core JWTs presented to RevokeToken.
	// Required. Note the issuer allowlist is NOT part of this
	// config (ExpectedIssuer stays empty) — RevokeToken
	// enforces CoreIssuers explicitly so mint-time rotation
	// (primary change) and the allowlist stay in one place.
	Validate authz.ValidateConfig

	// CoreIssuers is the Core JWT issuer allowlist (Repair R5).
	// When non-empty, RevokeToken denies tokens whose `iss`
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

	// Bootstrap configures the registration-session credential
	// mint (purpose tenant-bootstrap, dedicated aud, short TTL).
	// Required for MintBootstrapCredential; zero value falls back
	// to the authz defaults (dedicated aud + BootstrapSessionTTL).
	Bootstrap authz.BootstrapConfig

	// BootstrapSessions is the shared bootstrap registry: jti→sub
	// tracking at mint, exactly-one tenant binding at first
	// create, revocation at SeedOrgAdmin seed. Required for the
	// mint RPC's Track; validation consults it nil-safely.
	BootstrapSessions *authz.BootstrapRegistry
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

// ---------------------------------------------------------------------------
// Probe types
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
