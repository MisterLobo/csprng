package server

import (
	"context"
	"io"
	"net"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/health/grpc_health_v1"
)

// freePort returns an ephemeral free TCP port as a string. The listener is
// closed before return, so there is a small inherent race, but it avoids
// binding fixed :8080/:50051 unconditionally.
func freePort(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer lis.Close()
	addr, ok := lis.Addr().(*net.TCPAddr)
	require.True(t, ok)
	return strconv.Itoa(addr.Port)
}

// waitForTCP polls until addr accepts connections or timeout elapses.
func waitForTCP(addr string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// waitDone waits for done to close or fails the test after timeout.
func waitDone(t *testing.T, done <-chan struct{}, timeout time.Duration, msg string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatalf("%s: timed out after %s", msg, timeout)
	}
}

func TestHealthCheckServing(t *testing.T) {
	h := &healthServer{}
	resp, err := h.Check(context.Background(), &grpc_health_v1.HealthCheckRequest{})
	require.NoError(t, err)
	require.Equal(t, grpc_health_v1.HealthCheckResponse_SERVING, resp.GetStatus())
}

func TestMustListenEphemeral(t *testing.T) {
	lis := mustListen("127.0.0.1:0")
	defer lis.Close()
	require.NotNil(t, lis.Addr())
	// Listener must accept connections.
	conn, err := net.DialTimeout("tcp", lis.Addr().String(), time.Second)
	require.NoError(t, err)
	_ = conn.Close()
}

func TestHTTPRoutesRegistered(t *testing.T) {
	cfg := config.LoadConfig()
	app := fiber.New()
	app.Get("/healthz", handleLiveness)
	app.Get("/readyz", handleReadiness(cfg))
	app.Get("/metrics", handleMetrics)

	resp, err := app.Test(httptest.NewRequest("GET", "/healthz", nil))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), "ok")
	_ = resp.Body.Close()
}

func TestRunStartsAndStops(t *testing.T) {
	httpPort := freePort(t)
	grpcPort := freePort(t)
	t.Setenv("PORT", httpPort)
	t.Setenv("GRPC_PORT", grpcPort)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	done := make(chan struct{})
	go func() {
		defer wg.Done()
		defer close(done)
		Run(ctx)
	}()

	httpAddr := "127.0.0.1:" + httpPort
	require.True(t, waitForTCP(httpAddr, 5*time.Second), "HTTP server did not start in time")

	conn, err := net.DialTimeout("tcp", httpAddr, time.Second)
	require.NoError(t, err, "server should be responding")
	_ = conn.Close()

	cancel()
	waitDone(t, done, 5*time.Second, "Run did not stop after ctx cancel")
}

func TestRunGracefulShutdown(t *testing.T) {
	httpPort := freePort(t)
	grpcPort := freePort(t)
	t.Setenv("PORT", httpPort)
	t.Setenv("GRPC_PORT", grpcPort)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	done := make(chan struct{})
	go func() {
		defer wg.Done()
		defer close(done)
		Run(ctx)
	}()

	httpAddr := "127.0.0.1:" + httpPort
	require.True(t, waitForTCP(httpAddr, 5*time.Second), "HTTP server did not start in time")

	cancel()
	waitDone(t, done, 5*time.Second, "Run did not shut down after ctx cancel")

	// After graceful shutdown the port must be closed. Poll briefly to
	// absorb listener teardown latency.
	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", httpAddr, 100*time.Millisecond)
		if err != nil {
			break
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("server should not be responding after shutdown")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
