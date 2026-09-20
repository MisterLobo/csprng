package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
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
		// TKT-138: RunWithDeps with the hermetic assertion key
		// replaces the bare Run call — production Run boots
		// fail-closed against live Transit (log.Fatal without
		// OpenBao), so hermetic tests inject Deps bytes.
		RunWithDeps(ctx, config.LoadConfig(), Deps{
			SignalAssertionKey: []byte("0123456789abcdef0123456789abcdef"),
		})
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
		// TKT-138: see TestRunStartsAndStops — hermetic key
		// injection; bare Run would fail closed without OpenBao.
		RunWithDeps(ctx, config.LoadConfig(), Deps{
			SignalAssertionKey: []byte("0123456789abcdef0123456789abcdef"),
		})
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

// ---------------------------------------------------------------------------
// TKT-054 shutdown slice tests (hermetic, ephemeral ports only)
// ---------------------------------------------------------------------------

func TestResolveShutdownTimeoutDefault(t *testing.T) {
	t.Setenv("CSPRNG_SHUTDOWN_TIMEOUT", "")
	t.Setenv("SHUTDOWN_TIMEOUT", "")
	require.Equal(t, 10*time.Second, resolveShutdownTimeout())
}

func TestResolveShutdownTimeoutEnvOverride(t *testing.T) {
	t.Setenv("SHUTDOWN_TIMEOUT", "")

	t.Setenv("CSPRNG_SHUTDOWN_TIMEOUT", "2s")
	require.Equal(t, 2*time.Second, resolveShutdownTimeout())

	// Bare seconds are accepted for operator convenience.
	t.Setenv("CSPRNG_SHUTDOWN_TIMEOUT", "3")
	require.Equal(t, 3*time.Second, resolveShutdownTimeout())

	// Invalid values fall back to the 10s default, never zero.
	t.Setenv("CSPRNG_SHUTDOWN_TIMEOUT", "bogus")
	require.Equal(t, 10*time.Second, resolveShutdownTimeout())

	t.Setenv("CSPRNG_SHUTDOWN_TIMEOUT", "0s")
	require.Equal(t, 10*time.Second, resolveShutdownTimeout())

	// Fallback key works when the primary is unset.
	t.Setenv("CSPRNG_SHUTDOWN_TIMEOUT", "")
	t.Setenv("SHUTDOWN_TIMEOUT", "1500ms")
	require.Equal(t, 1500*time.Millisecond, resolveShutdownTimeout())
}

func TestReadinessDrainFailsWhileStopping(t *testing.T) {
	var stopping atomic.Bool
	checkers := []HealthChecker{
		CheckerFunc{Service: "test", Fn: func(context.Context) error { return nil }},
	}
	app := fiber.New()
	app.Get("/readyz", readinessHandlerWithDrain(checkers, &stopping))

	resp, err := app.Test(httptest.NewRequest("GET", "/readyz", nil))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	_ = resp.Body.Close()

	// Once stopping begins, /readyz degrades without probing.
	stopping.Store(true)
	resp, err = app.Test(httptest.NewRequest("GET", "/readyz", nil))
	require.NoError(t, err)
	require.Equal(t, 503, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Contains(t, string(body), "degraded")
}

func TestStopGRPCGracefullyFastPath(t *testing.T) {
	s := grpc.NewServer()
	defer s.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		stopGRPCGracefully(s, ctx, nil)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("fast-path graceful stop did not return")
	}
}

// blockingGRPCStopper mimics a server with a stuck RPC:
// GracefulStop blocks until Stop releases it.
type blockingGRPCStopper struct {
	gracefulReturned chan struct{}
	stopCalled       chan struct{}
	release          chan struct{}
	stopOnce         sync.Once
}

func (f *blockingGRPCStopper) GracefulStop() {
	defer close(f.gracefulReturned)
	<-f.release
}

func (f *blockingGRPCStopper) Stop() {
	f.stopOnce.Do(func() {
		close(f.stopCalled)
		close(f.release)
	})
}

func TestStopGRPCGracefullyTimeoutForcesStop(t *testing.T) {
	f := &blockingGRPCStopper{
		gracefulReturned: make(chan struct{}),
		stopCalled:       make(chan struct{}),
		release:          make(chan struct{}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	stopGRPCGracefully(f, ctx, nil)
	elapsed := time.Since(start)
	select {
	case <-f.stopCalled:
	default:
		t.Fatal("Stop was not called after GracefulStop timed out")
	}
	select {
	case <-f.gracefulReturned:
	case <-time.After(2 * time.Second):
		t.Fatal("GracefulStop goroutine did not finish after Stop")
	}
	if elapsed > 5*time.Second {
		t.Fatalf("forced stop took too long: %s", elapsed)
	}
}

// TestHTTPShutdownDrainsInFlight pins the drain semantic RunWithDeps
// relies on: srv.Shutdown waits for the in-flight handler instead of
// killing it. Pattern-level (not via RunWithDeps) because RunWithDeps
// wires a fixed route set with no blocking endpoint to hold.
func TestHTTPShutdownDrainsInFlight(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	var once sync.Once
	srv := &http.Server{
		Addr: "127.0.0.1:0",
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			once.Do(func() { close(entered) })
			<-release
			w.WriteHeader(http.StatusOK)
		}),
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer lis.Close()
	go func() { _ = srv.Serve(lis) }()

	url := "http://" + lis.Addr().String()
	respCh := make(chan *http.Response, 1)
	errCh := make(chan error, 1)
	go func() {
		resp, err := http.Get(url)
		if err != nil {
			errCh <- err
			return
		}
		respCh <- resp
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight request never reached handler")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	shutCh := make(chan error, 1)
	go func() { shutCh <- srv.Shutdown(ctx) }()

	// Shutdown must wait for the in-flight handler, not return early.
	select {
	case err := <-shutCh:
		t.Fatalf("Shutdown returned before in-flight drained: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	close(release)

	select {
	case err := <-shutCh:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown did not return after handler released")
	}
	select {
	case resp := <-respCh:
		require.Equal(t, 200, resp.StatusCode)
		_ = resp.Body.Close()
	case err := <-errCh:
		t.Fatalf("in-flight request failed: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight request never completed")
	}
}

// TestRunWithDepsCancelDrivenShutdown exercises the full RunWithDeps
// wiring (recovery middleware + drain wrapper + ordered shutdown)
// hermetically: fake checker (no network probes), ephemeral ports,
// cancel-driven stop.
func TestRunWithDepsCancelDrivenShutdown(t *testing.T) {
	httpPort := freePort(t)
	grpcPort := freePort(t)
	cfg := config.LoadConfig()
	cfg.Port = httpPort
	cfg.GRPCPort = grpcPort
	deps := Deps{
		Checkers: []HealthChecker{
			CheckerFunc{Service: "test", Fn: func(context.Context) error { return nil }},
		},
		// TKT-138: inject the assertion key bytes so the
		// fail-closed live Transit path never runs in tests.
		SignalAssertionKey: []byte("0123456789abcdef0123456789abcdef"),
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunWithDeps(ctx, cfg, deps)
	}()

	httpAddr := "127.0.0.1:" + httpPort
	require.True(t, waitForTCP(httpAddr, 5*time.Second), "HTTP server did not start in time")

	// Readiness is healthy before shutdown begins.
	resp, err := http.Get("http://" + httpAddr + "/readyz")
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	_ = resp.Body.Close()

	cancel()
	waitDone(t, done, 15*time.Second, "RunWithDeps did not stop after ctx cancel")
}
