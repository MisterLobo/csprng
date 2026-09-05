# ADR-005: HTTP and gRPC dual-server runtime

- **Status:** accepted
- **Tags:** backend, security
- **Date:** 2026-09-06

## Context

The core runtime (`csprng/core`) serves both gRPC (internal, high-throughput) and HTTP (external-facing probe and metrics endpoints) from the same process. This design separates trust boundaries while sharing infrastructure.

| Surface                           | Protocol | Port     | Trust Zone                             |
| --------------------------------- | -------- | -------- | -------------------------------------- |
| `/healthz`, `/readyz`, `/metrics` | HTTP/1.1 | `:8080`  | External (k8s ingress, load balancers) |
| `grpc.health.v1`                  | gRPC     | `:50051` | Internal (service mesh, mTLS)          |

## Decision

### HTTP server — Fiber v3 on `:8080`

External-facing probe endpoints run on HTTP via [Fiber v3](https://docs.gofiber.dev/):

```go
app := fiber.New(fiber.Config{
    AppName:      "csprng/core",
    ReadTimeout:  10 * time.Second,
    WriteTimeout: 10 * time.Second,
    IdleTimeout: 120 * time.Second,
})

app.Get("/healthz", handleLiveness)   // no-op 200 OK
app.Get("/readyz", handleReadiness)   // checks postgres, nats, openbao, valkey
app.Get("/metrics", handleMetrics)    // Prometheus text format
```

OTEL instrumentation is applied via `otelhttp.NewMiddleware`:

```go
otelHandler := otelhttp.NewMiddleware("csprng-core")(adaptor.FiberApp(app))
srv := &http.Server{
    Handler: otelHandler,
    // ...
}
```

Kubernetes liveness and readiness probes target HTTP only — gRPC health is internal and not exposed to the kubelet.

### gRPC server — `:50051` with `grpc.health.v1`

Internal service-to-service calls use gRPC. The server is registered with the OpenTelemetry `grpc.StatsHandler` so all gRPC spans are emitted to the same trace pipeline:

```go
grpcServer := grpc.NewServer(
    grpc.StatsHandler(otelgrpc.NewServerHandler(
        otelgrpc.WithTracerProvider(otel.GetTracerProvider()),
    )),
)
grpc_health_v1.RegisterHealthServer(grpcServer, &healthServer{})
```

The `healthServer` is a no-op that always returns `SERVING`:

```go
func (h *healthServer) Check(_ context.Context, _ *grpc_health_v1.HealthCheckRequest) (*grpc_health_v1.HealthCheckResponse, error) {
    return &grpc_health_v1.HealthCheckResponse{
        Status: grpc_health_v1.HealthCheckResponse_SERVING,
    }, nil
}
```

**No TLS on gRPC.** Transport security is delegated to the service mesh (k8s mTLS via cert-manager or equivalent). The gRPC port is not exposed outside the cluster.

### Shared OTEL tracer provider

Both servers use the same global tracer:

```go
tp, err := initTracer(ctx, cfg)
otel.SetTracerProvider(tp)
```

This ensures a single trace context for requests that span HTTP → gRPC internal calls.

### Graceful shutdown ordering

Shutdown is initiated on `SIGINT` or `SIGTERM`. The order is intentional:

1. `grpcServer.GracefulStop()` — stop accepting new gRPC streams, wait for active calls to drain (configurable via `grpc.KeepaliveParams` if needed).
2. `srv.Shutdown(shutdownCtx)` — close the HTTP server with a 10-second timeout.

```go
grpcServer.GracefulStop()

if err := srv.Shutdown(shutdownCtx); err != nil {
    log.Error("HTTP server forced shutdown", zap.Error(err))
}
```

Reversing this order would leave gRPC calls in-flight while HTTP is already closed, potentially stranding requests that migrated from HTTP frontends to gRPC backends.

## Consequences

### Positive

- **Clear trust boundary:** HTTP is the externally-reachable surface; gRPC is internal-only.
- **Single trace context:** OTEL spans from HTTP and gRPC share a trace ID, enabling end-to-end observability across the request lifecycle.
- **Independent scaling:** each protocol can be scaled or restarted without touching the other.
- **Kubernetes-native:** standard `/healthz`/`/readyz` probes work without custom health-check binaries.
- **Service mesh compatibility:** leaving TLS to the mesh avoids certificate management complexity in the application layer.

### Negative

- **Two ports to manage:** firewall rules, network policies, and service definitions must cover both `:8080` and `:50051`.
- **Separate graceful shutdown:** if one server hangs, the other is already stopped — no cross-contamination, but also no coordinated rollback.
- **No gRPC health probes for k8s:** the kubelet cannot directly poll `grpc.health.v1`. External prober sidecars (e.g., `grpc_health_prober`) are required if gRPC health is needed in k8s checks.
- **Fiber + gRPC share process:** a panic in either takes down both.

## Alternatives considered

| Alternative                     | Reason Rejected                                                                                   |
| ------------------------------- | ------------------------------------------------------------------------------------------------- |
| Single port (gRPC-Web + HTTP)   | gRPC-Web requires translation layer; adds latency and limits streaming.                           |
| gRPC health for k8s probes      | Requires custom prober; adds complexity; HTTP probes are simpler and sufficient.                  |
| gRPC with application-level TLS | Certificate rotation and trust management at app layer is redundant when service mesh handles it. |
| Separate processes              | Adds operational overhead; shared tracer init is simpler in-process.                              |

## References

- `apps/core/internal/server/server.go` — server implementation
- `apps/core/internal/server/handlers.go` — HTTP probe handlers
- `apps/core/internal/config/config.go` — port configuration via `PORT` / `GRPC_PORT` env vars
- `docs/architecture/observability.md` — OTEL pipeline documentation
