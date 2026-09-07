// Package server provides HTTP handlers for the csprng/core server.
package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/valyala/fasthttp"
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

func handleReadiness(cfg *config.Config) fiber.Handler {
	return func(c fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.Context(), 3*time.Second)
		defer cancel()
		res := &readyResponse{
			Status:   "ok",
			Services: map[string]*probeResult{},
		}

		res.Services["postgres"] = checkPostgres(ctx, cfg.DatabaseURL)
		res.Services["nats"] = checkNATS(ctx, cfg.NATSURL)
		res.Services["openbao"] = checkOpenBao(ctx, cfg.OpenBaoAddr)
		res.Services["valkey"] = checkValkey(ctx, cfg.ValkeyAddr)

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
// Probe checks
// ---------------------------------------------------------------------------

func checkPostgres(ctx context.Context, url string) *probeResult {
	start := time.Now()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return makeResult(start, err)
	}
	defer conn.Close(ctx)
	return makeResult(start, nil)
}

func checkNATS(ctx context.Context, url string) *probeResult {
	start := time.Now()
	dialer := net.Dialer{Timeout: 3 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", url)
	if err != nil {
		return makeResult(start, err)
	}
	conn.Close()
	return makeResult(start, nil)
}

func checkOpenBao(ctx context.Context, addr string) *probeResult {
	start := time.Now()
	url := addr + "/sys/health"
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return &probeResult{Status: "fail", Latency: time.Since(start).String(), Error: err.Error()}
	}
	client := &http.Client{
		Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return &probeResult{Status: "fail", Latency: time.Since(start).String(), Error: err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return &probeResult{
			Status:  "fail",
			Latency: time.Since(start).String(),
			Error:   fmt.Sprintf("HTTP %d", resp.StatusCode),
		}
	}
	return makeResult(start, nil)
}

func checkValkey(ctx context.Context, addr string) *probeResult {
	start := time.Now()
	mc := &fasthttp.HostClient{
		Addr: addr,
		ReadTimeout: 3 * time.Second,
	}
	req := fasthttp.AcquireRequest()
	resp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseRequest(req)
	defer fasthttp.ReleaseResponse(resp)

	req.Header.SetMethod("GET")
	req.SetRequestURI("/")
	err := mc.Do(req, resp)
	return makeResult(start, err)
}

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
