// Package server provides the core HTTP+gRPC server for csprng/core.
//
// This file holds the default HealthChecker adapters: one concrete
// probe per downstream dependency (postgres, NATS, OpenBao,
// Valkey). They implement the port defined in checker.go and are
// assembled by DefaultCheckers for the production Run path.
//
// Moved here from handlers.go in TKT-053 Seam 1 with two fixes
// applied at the move site:
//
//   - Valkey spoke HTTP (fasthttp GET /) at a RESP server. It now
//     dials TCP and issues a RESP PING, expecting +PONG.
//   - NATS dialled the full URL (scheme included) as a TCP
//     address. It now strips the nats:// scheme to host:port.
//
// Probes stay unwrapped by resilience per ADR-014: no breaker, no
// retry, no resilience.Do on this path.
package server

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/csprng/core/internal/config"
	"github.com/jackc/pgx/v5"
)

// DefaultCheckers returns the production probe set wired from cfg.
// The order is stable (postgres, nats, openbao, valkey) so the
// /readyz services map is deterministic for tests that range over
// it. Callers that need hermetic probes (tests, injected Run)
// pass their own []HealthChecker instead.
func DefaultCheckers(cfg *config.Config) []HealthChecker {
	return []HealthChecker{
		PostgresChecker(cfg.DatabaseURL),
		NATSChecker(cfg.NATSURL),
		OpenBaoChecker(cfg.OpenBaoAddr),
		ValkeyChecker(cfg.ValkeyAddr),
	}
}

// ---------------------------------------------------------------------------
// Postgres
// ---------------------------------------------------------------------------

type postgresChecker struct {
	url string
}

// PostgresChecker returns a HealthChecker that opens a pgx
// connection against url. A successful connect is healthy.
func PostgresChecker(url string) HealthChecker {
	return postgresChecker{url: url}
}

// Name implements HealthChecker.
func (c postgresChecker) Name() string { return "postgres" }

// Check implements HealthChecker.
func (c postgresChecker) Check(ctx context.Context) error {
	conn, err := pgx.Connect(ctx, c.url)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	return nil
}

// ---------------------------------------------------------------------------
// NATS
// ---------------------------------------------------------------------------

type natsChecker struct {
	url string
}

// NATSChecker returns a HealthChecker that TCP-dials the NATS
// server. A successful connect is healthy; no protocol handshake
// is performed (same depth as the pre-Seam-1 probe).
func NATSChecker(url string) HealthChecker {
	return natsChecker{url: url}
}

// Name implements HealthChecker.
func (c natsChecker) Name() string { return "nats" }

// Check implements HealthChecker.
func (c natsChecker) Check(ctx context.Context) error {
	dialer := net.Dialer{Timeout: 3 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", natsHost(c.url))
	if err != nil {
		return err
	}
	return conn.Close()
}

// natsHost strips the nats:// (or tls://) scheme from a NATS URL
// down to the host:port a TCP dialer accepts. A bare host:port is
// returned unchanged. This is the Seam 1 fix: the pre-move probe
// passed the full URL (scheme included) to DialContext, so every
// dial failed regardless of server state.
func natsHost(raw string) string {
	if strings.Contains(raw, "://") {
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			return u.Host
		}
	}
	return raw
}

// ---------------------------------------------------------------------------
// OpenBao
// ---------------------------------------------------------------------------

type openBaoChecker struct {
	addr string
}

// OpenBaoChecker returns a HealthChecker that GETs the OpenBao
// /sys/health endpoint. Any 4xx/5xx is a failure.
func OpenBaoChecker(addr string) HealthChecker {
	return openBaoChecker{addr: addr}
}

// Name implements HealthChecker.
func (c openBaoChecker) Name() string { return "openbao" }

// Check implements HealthChecker.
func (c openBaoChecker) Check(ctx context.Context) error {
	endpoint := strings.TrimRight(c.addr, "/") + "/sys/health"
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("openbao: HTTP %d", resp.StatusCode)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Valkey (RESP, not HTTP)
// ---------------------------------------------------------------------------

type valkeyChecker struct {
	addr string
}

// ValkeyChecker returns a HealthChecker that dials the Valkey
// host:port over TCP and issues a RESP PING, expecting +PONG.
// This is the Seam 1 fix: the pre-move probe issued an HTTP GET
// via fasthttp at a RESP server, so it could never succeed.
func ValkeyChecker(addr string) HealthChecker {
	return valkeyChecker{addr: addr}
}

// Name implements HealthChecker.
func (c valkeyChecker) Name() string { return "valkey" }

// Check implements HealthChecker.
func (c valkeyChecker) Check(ctx context.Context) error {
	dialer := net.Dialer{Timeout: 3 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return err
	}
	defer conn.Close()

	deadline := time.Now().Add(3 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	if _, err := conn.Write([]byte("*1\r\n$4\r\nPING\r\n")); err != nil {
		return err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.HasPrefix(line, "+PONG") {
		return fmt.Errorf("valkey: unexpected PING reply %q", strings.TrimSpace(line))
	}
	return nil
}
