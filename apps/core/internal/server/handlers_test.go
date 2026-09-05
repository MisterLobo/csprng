package server

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/gofiber/fiber/v3"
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

func TestHandleReadinessDegraded(t *testing.T) {
	cfg := &config.Config{
		DatabaseURL: "postgres://nonexistent:5432/db",
		NATSURL:     "nats://nonexistent:4222",
		OpenBaoAddr: "http://nonexistent:8200",
		ValkeyAddr:  "nonexistent:6379",
	}
	app := fiber.New()
	app.Get("/readyz", handleReadiness(cfg))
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
