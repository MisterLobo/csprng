// Package server provides the core HTTP+gRPC server for csprng/core.
//
// This file defines the HealthChecker port: the domain-owned
// readiness-probe interface behind which the four infrastructure
// probes (postgres, NATS, OpenBao, Valkey) hide.
//
// Hexagonal constraint (TKT-053 Seam 1): this file imports stdlib
// + context only. The interface is owned by the core (server
// package) and the concrete probe adapters live in health.go. The
// HTTP shaping (readyResponse/probeResult) stays in handlers.go so
// the port never leaks transport types.
package server

import "context"

// HealthChecker is the readiness-probe port. Each implementation
// probes one downstream dependency and reports health as an error
// (nil = healthy). The readiness handler maps the error into the
// probeResult shape; the port itself carries no HTTP/Fiber types
// so fakes stay trivial and hermetic.
//
// Per ADR-014 (data-path-only) probes are unwrapped: no breaker,
// no retry, no resilience.Do on this path. A probe failure must
// surface as degraded/503 immediately, never as a retried or
// circuit-broken call.
type HealthChecker interface {
	// Name is the service key under which the result appears in
	// the /readyz services map (e.g. "postgres").
	Name() string

	// Check probes the dependency. A nil return means healthy;
	// any error means fail with the error text as the reason.
	Check(ctx context.Context) error
}

// CheckerFunc is the function adapter for HealthChecker. Tests use
// it to inject deterministic healthy/failing probes without any
// network; production code paths that need a one-off lambda probe
// can use it too.
type CheckerFunc struct {
	// Service is the service key reported to Name().
	Service string

	// Fn performs the probe.
	Fn func(ctx context.Context) error
}

// Name implements HealthChecker.
func (f CheckerFunc) Name() string { return f.Service }

// Check implements HealthChecker.
func (f CheckerFunc) Check(ctx context.Context) error { return f.Fn(ctx) }
