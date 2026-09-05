// Package server provides HTTP handlers for the csprng/core server.
package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"time"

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
