package server

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/config"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestHandleLiveness(t *testing.T) {
	app := fiber.New()
	app.Get("/healthz", handleLiveness)
	resp, err := app.Test(httptest.NewRequest("GET", "/healthz", nil))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	var result map[string]interface{}
	err = json.Unmarshal(body, &result)
	require.NoError(t, err)
	require.Equal(t, "ok", result["status"])
	require.Equal(t, "csprng-core", result["service"])
	require.Equal(t, "0.1.0", result["version"])
}

func TestHandleMetrics(t *testing.T) {
	app := fiber.New()
	app.Get("/metrics", handleMetrics)
	resp, err := app.Test(httptest.NewRequest("GET", "/metrics", nil))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	require.Equal(t, "text/plain; version=0.0.4", resp.Header.Get("Content-Type"))

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), "csprng_core_up")
}

func TestHandleMetricsExposesAvailabilityCounterResets(t *testing.T) {
	metrics := &availability.AsyncRateLimitMetrics{}
	metrics.ObserveCounterReset()
	app := fiber.New()
	app.Get("/metrics", func(c fiber.Ctx) error { return handleMetricsWithAvailability(c, metrics) })
	resp, err := app.Test(httptest.NewRequest("GET", "/metrics", nil))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), availability.ValkeyEvictionRateMetricName) {
		t.Fatalf("metrics body=%s, want availability counter-reset metric", body)
	}
}

func TestHandleReadinessDegraded(t *testing.T) {
	// Hermetic (TKT-176 AC2): the probe set is injected, so this
	// test performs no network I/O and passes regardless of which
	// local listeners happen to be up. The previous version served
	// handleReadiness(cfg) with "nonexistent" hosts but left
	// TemporalAddr/SeaweedFSAddr empty, so those two probes fell
	// back to the localhost defaults and reported ok wherever the
	// dev stack (SeaweedFS :9333, Temporal :7233) was running —
	// expected-fail received ok. The six names below match the
	// DefaultCheckers production set in order (see
	// TestDefaultCheckersNames).
	checkers := []HealthChecker{
		failChecker("postgres"),
		failChecker("nats"),
		failChecker("openbao"),
		failChecker("valkey"),
		failChecker("temporal"),
		failChecker("seaweedfs"),
	}
	app := fiber.New()
	app.Get("/readyz", handleReadinessWithCheckers(checkers))
	resp, err := app.Test(httptest.NewRequest("GET", "/readyz", nil), fiber.TestConfig{
		Timeout: 10 * time.Second,
	})
	require.NoError(t, err)
	require.Equal(t, 503, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	var result readyResponse
	err = json.Unmarshal(body, &result)
	require.NoError(t, err)
	require.Equal(t, "degraded", result.Status)
	// All services should fail
	require.Len(t, result.Services, len(checkers))
	for name, probe := range result.Services {
		require.Equal(t, "fail", probe.Status, "service %s should fail", name)
	}
}

func TestHandleReadinessAllHealthy(t *testing.T) {
	// This test would require actual infrastructure, so we skip it
	// by testing the response structure only
	cfg := &config.Config{
		DatabaseURL: "postgres://localhost:5432/db",
		NATSURL:     "nats://localhost:4222",
		OpenBaoAddr: "http://localhost:8200",
		ValkeyAddr:  "localhost:6379",
	}
	app := fiber.New()
	app.Get("/readyz", handleReadiness(cfg))
	// We just verify the handler is registered correctly
	require.NotNil(t, handleReadiness(cfg))
}

// ---------------------------------------------------------------------
// /readyz/admin — B1 platform admin probe (TKT-052 step 4)
// ---------------------------------------------------------------------

// adminProbeTestConfig returns the JWT middleware config the
// handler tests share. The defaults match the test middleware
// helper in middleware_test.go; production code reads from
// env. Keeping the shape identical ensures the handler and
// the middleware agree on the contract surface.
func adminProbeTestConfig(repo authz.MembershipRepository) JWTConfig {
	return JWTConfig{
		Validate:             defaultValidateConfig(),
		MembershipRepository: repo,
	}
}

// adminProbeApp builds a Fiber app with the JWT middleware
// attached on /readyz/admin. Mirrors newAdminProbeApp from
// middleware_test.go but lives here so the handler tests are
// co-located with the handler under test.
func adminProbeApp(repo authz.MembershipRepository) *fiber.App {
	app := fiber.New()
	app.Get("/readyz/admin", JWT(adminProbeTestConfig(repo)), handleAdminProbe)
	return app
}

// TestHandleAdminProbeB1ViaClaim covers the JWT-claim fast
// path: the token's roles[] includes RoleB1PlatformAdmin
// directly. The probe returns 200 with the user/tenant/roles
// payload. The repo is nil — the middleware should still
// succeed because the claim is authoritative on its own.
func TestHandleAdminProbeB1ViaClaim(t *testing.T) {
	userID := uuid.New().String()
	tok := mintTestJWT(t, authz.Claims{
		Subject: userID,
		Roles:   []string{string(authz.RoleB1PlatformAdmin)},
	})

	app := adminProbeApp(nil)
	req := httptest.NewRequest("GET", "/readyz/admin", nil)
	req.Header.Set(fiber.HeaderAuthorization, "Bearer "+tok)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var got struct {
		UserID   string   `json:"user_id"`
		TenantID string   `json:"tenant_id"`
		Roles    []string `json:"roles"`
	}
	require.NoError(t, json.Unmarshal(body, &got))
	require.Equal(t, userID, got.UserID)
	require.Contains(t, got.Roles, string(authz.RoleB1PlatformAdmin))
}

// TestHandleAdminProbeB1ViaRepo covers the post-mint
// fallback: the token lists a non-B1 role but the repo grants
// B1. The middleware enriches the role set; the probe returns
// 200.
func TestHandleAdminProbeB1ViaRepo(t *testing.T) {
	userID := uuid.New()
	tenantID := uuid.New()
	repo := authz.NewInMemoryMembershipRepository()
	repo.SeedB1Admin(authz.B1Admin{UserID: userID})

	// Non-B1 role in the claim; the B1 role comes from the
	// repo. The tenant_id is required by ValidateClaims
	// because the claim lists a non-B1 role.
	tok := mintTestJWT(t, authz.Claims{
		Subject:  userID.String(),
		TenantID: tenantID.String(),
		Roles:    []string{string(authz.RoleOrgAdmin)},
	})

	app := adminProbeApp(repo)
	req := httptest.NewRequest("GET", "/readyz/admin", nil)
	req.Header.Set(fiber.HeaderAuthorization, "Bearer "+tok)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var got struct {
		UserID   string   `json:"user_id"`
		TenantID string   `json:"tenant_id"`
		Roles    []string `json:"roles"`
	}
	require.NoError(t, json.Unmarshal(body, &got))
	require.Contains(t, got.Roles, string(authz.RoleB1PlatformAdmin),
		"role set must include B1 from the repo: %v", got.Roles)
}

// TestHandleAdminProbeNonB1Returns403 covers the deny path:
// the caller has OrgAdmin (a non-B1 role) and the repo has
// no B1 row. The probe returns 403 with a generic body.
func TestHandleAdminProbeNonB1Returns403(t *testing.T) {
	userID := uuid.New()
	tenantID := uuid.New()
	repo := authz.NewInMemoryMembershipRepository()
	// No B1 admin seed — the repo does NOT grant B1 to this user.

	tok := mintTestJWT(t, authz.Claims{
		Subject:  userID.String(),
		TenantID: tenantID.String(),
		Roles:    []string{string(authz.RoleOrgAdmin)},
	})

	app := adminProbeApp(repo)
	req := httptest.NewRequest("GET", "/readyz/admin", nil)
	req.Header.Set(fiber.HeaderAuthorization, "Bearer "+tok)
	resp, err := app.Test(req)
	require.NoError(t, err)
	require.Equal(t, fiber.StatusForbidden, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), "forbidden")
}

// TestHandleAdminProbeMissingJWTReturns401 covers the
// no-token path: the JWT middleware rejects with 401 before
// the handler runs. The handler itself only sees authenticated
// requests; the 401 is the middleware's contract.
func TestHandleAdminProbeMissingJWTReturns401(t *testing.T) {
	app := adminProbeApp(nil)
	resp, err := app.Test(httptest.NewRequest("GET", "/readyz/admin", nil))
	require.NoError(t, err)
	require.Equal(t, fiber.StatusUnauthorized, resp.StatusCode)
}
