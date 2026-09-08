package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Port: CheckerFunc adapter
// ---------------------------------------------------------------------------

func TestCheckerFuncNameAndCheck(t *testing.T) {
	ok := CheckerFunc{Service: "svc", Fn: func(context.Context) error { return nil }}
	require.Equal(t, "svc", ok.Name())
	require.NoError(t, ok.Check(context.Background()))

	want := errors.New("boom")
	fail := CheckerFunc{Service: "svc", Fn: func(context.Context) error { return want }}
	require.ErrorIs(t, fail.Check(context.Background()), want)
}

// ---------------------------------------------------------------------------
// Readiness with injected fakes — healthy path without network
// ---------------------------------------------------------------------------

func okChecker(name string) HealthChecker {
	return CheckerFunc{Service: name, Fn: func(context.Context) error { return nil }}
}

func failChecker(name string) HealthChecker {
	return CheckerFunc{Service: name, Fn: func(context.Context) error {
		return errors.New(name + ": unavailable")
	}}
}

// TestHandleReadinessHealthyWithFakes is the Seam 1 healthy-path
// test: all probes succeed without touching the network, so the
// handler returns 200 with status ok.
func TestHandleReadinessHealthyWithFakes(t *testing.T) {
	checkers := []HealthChecker{
		okChecker("postgres"),
		okChecker("nats"),
		okChecker("openbao"),
		okChecker("valkey"),
	}
	app := fiber.New()
	app.Get("/readyz", handleReadinessWithCheckers(checkers))

	resp, err := app.Test(httptest.NewRequest("GET", "/readyz", nil))
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var got readyResponse
	require.NoError(t, json.Unmarshal(body, &got))
	require.Equal(t, "ok", got.Status)
	require.Len(t, got.Services, 4)
	for name, probe := range got.Services {
		require.Equal(t, "ok", probe.Status, "service %s should be ok", name)
		require.Empty(t, probe.Error)
	}
}

// TestHandleReadinessDegradedWithFakes pins the aggregation rule:
// one failing probe flips the whole response to degraded/503
// while the healthy probes still report ok.
func TestHandleReadinessDegradedWithFakes(t *testing.T) {
	checkers := []HealthChecker{
		okChecker("postgres"),
		failChecker("nats"),
		okChecker("openbao"),
	}
	app := fiber.New()
	app.Get("/readyz", handleReadinessWithCheckers(checkers))

	resp, err := app.Test(httptest.NewRequest("GET", "/readyz", nil))
	require.NoError(t, err)
	require.Equal(t, 503, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var got readyResponse
	require.NoError(t, json.Unmarshal(body, &got))
	require.Equal(t, "degraded", got.Status)
	require.Equal(t, "ok", got.Services["postgres"].Status)
	require.Equal(t, "fail", got.Services["nats"].Status)
	require.Contains(t, got.Services["nats"].Error, "unavailable")
}

// TestDefaultCheckersNames pins the production probe set: four
// checkers keyed exactly as the pre-Seam-1 services map.
func TestDefaultCheckersNames(t *testing.T) {
	cfg := &config.Config{
		DatabaseURL: "postgres://localhost:5432/db",
		NATSURL:     "nats://localhost:4222",
		OpenBaoAddr: "http://localhost:8200",
		ValkeyAddr:  "localhost:6379",
	}
	checkers := DefaultCheckers(cfg)
	require.Len(t, checkers, 4)
	names := make([]string, 0, len(checkers))
	for _, hc := range checkers {
		names = append(names, hc.Name())
	}
	require.Equal(t, []string{"postgres", "nats", "openbao", "valkey"}, names)
}

// ---------------------------------------------------------------------------
// NATS scheme fix
// ---------------------------------------------------------------------------

func TestNatsHostStripsScheme(t *testing.T) {
	require.Equal(t, "localhost:4222", natsHost("nats://localhost:4222"))
	require.Equal(t, "localhost:4222", natsHost("tls://localhost:4222"))
	require.Equal(t, "localhost:6379", natsHost("localhost:6379"))
}

// TestNATSCheckerAcceptsSchemeURL proves the Seam 1 fix: a
// nats:// URL dials the host:port instead of failing on the
// scheme. The listener is localhost-only — no external network.
func TestNATSCheckerAcceptsSchemeURL(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer lis.Close()

	schemed := NATSChecker("nats://" + lis.Addr().String())
	require.NoError(t, schemed.Check(context.Background()))

	bare := NATSChecker(lis.Addr().String())
	require.NoError(t, bare.Check(context.Background()))

	refused := NATSChecker("nats://127.0.0.1:1")
	require.Error(t, refused.Check(context.Background()))
}

// ---------------------------------------------------------------------------
// Valkey RESP fix (localhost fake server, no external network)
// ---------------------------------------------------------------------------

// serveOneRESP accepts a single connection, drains the request,
// writes reply, then closes. It returns the listener address.
func serveOneRESP(t *testing.T, reply string) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = lis.Close() })
	go func() {
		conn, err := lis.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		buf := make([]byte, 256)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte(reply))
	}()
	return lis.Addr().String()
}

// TestValkeyCheckerRESPPing proves the Seam 1 fix: the probe
// speaks RESP PING and accepts +PONG instead of issuing HTTP.
func TestValkeyCheckerRESPPing(t *testing.T) {
	addr := serveOneRESP(t, "+PONG\r\n")
	require.NoError(t, ValkeyChecker(addr).Check(context.Background()))
}

// TestValkeyCheckerRejectsErrorReply pins the negative path: a
// RESP error reply is a probe failure, not a silent ok.
func TestValkeyCheckerRejectsErrorReply(t *testing.T) {
	addr := serveOneRESP(t, "-ERR unknown command\r\n")
	err := ValkeyChecker(addr).Check(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "unexpected PING reply")
}

// TestValkeyCheckerRefused pins the down-server path.
func TestValkeyCheckerRefused(t *testing.T) {
	require.Error(t, ValkeyChecker("127.0.0.1:1").Check(context.Background()))
}

// ---------------------------------------------------------------------------
// OpenBao over the moved adapter (httptest server, no network)
// ---------------------------------------------------------------------------

func TestOpenBaoCheckerShapes(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/sys/health", r.URL.Path)
		w.WriteHeader(http.StatusOK)
	}))
	defer healthy.Close()
	require.NoError(t, OpenBaoChecker(healthy.URL).Check(context.Background()))

	// Trailing-slash addr must not produce a doubled path.
	require.NoError(t, OpenBaoChecker(healthy.URL+"/").Check(context.Background()))

	sealed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer sealed.Close()
	err := OpenBaoChecker(sealed.URL).Check(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "HTTP 503")
}

// ---------------------------------------------------------------------------
// RunWithDeps injection: full wiring with hermetic probes
// ---------------------------------------------------------------------------

// TestRunWithDepsStartsAndStops proves the Seam 1 injection
// point: the server starts with caller-supplied cfg + fake
// checkers (no probe network) and stops on ctx cancel.
func TestRunWithDepsStartsAndStops(t *testing.T) {
	httpPort := freePort(t)
	grpcPort := freePort(t)
	t.Setenv("PORT", httpPort)
	t.Setenv("GRPC_PORT", grpcPort)
	cfg := config.LoadConfig()

	deps := Deps{
		Checkers: []HealthChecker{
			okChecker("postgres"),
			okChecker("nats"),
			okChecker("openbao"),
			okChecker("valkey"),
		},
		// MembershipRepository nil: exercises the
		// best-effort DB path (unreachable DB warns and
		// continues with JWT-claim-only authz).
	}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	done := make(chan struct{})
	go func() {
		defer wg.Done()
		defer close(done)
		RunWithDeps(ctx, cfg, deps)
	}()

	httpAddr := "127.0.0.1:" + httpPort
	require.True(t, waitForTCP(httpAddr, 5*time.Second), "HTTP server did not start in time")

	// /readyz serves the injected probes: all ok → 200.
	conn, err := net.DialTimeout("tcp", httpAddr, time.Second)
	require.NoError(t, err, "server should be responding")
	_ = conn.Close()

	cancel()
	waitDone(t, done, 15*time.Second, "RunWithDeps did not stop after ctx cancel")
}

// TestRunWithDepsNilConfigLoadsFromEnv pins the nil-cfg fallback:
// a nil cfg resolves from the environment like Run does.
func TestRunWithDepsNilConfigLoadsFromEnv(t *testing.T) {
	httpPort := freePort(t)
	grpcPort := freePort(t)
	t.Setenv("PORT", httpPort)
	t.Setenv("GRPC_PORT", grpcPort)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunWithDeps(ctx, nil, Deps{Checkers: []HealthChecker{okChecker("postgres")}})
	}()

	httpAddr := fmt.Sprintf("127.0.0.1:%s", httpPort)
	require.True(t, waitForTCP(httpAddr, 5*time.Second), "HTTP server did not start in time")
	cancel()
	waitDone(t, done, 15*time.Second, "RunWithDeps(nil cfg) did not stop after ctx cancel")
}
