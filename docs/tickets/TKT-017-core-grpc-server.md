# Feature: gRPC server alongside HTTP in core

- **Type:** feature
- **Tags:** runtime, core, grpc
- **Status:** in-progress
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Add a gRPC server to `core` alongside the existing HTTP server. Both servers run on the same process, share the same OTEL tracer and config. gRPC handles high-throughput internal service-to-service calls; HTTP handles external-facing probe endpoints (`/healthz`, `/ready`, `/metrics`).

## Background / context

Core currently has only an HTTP/Fiber server on `:8080`. Internal service-to-service calls should use gRPC for performance. The architecture calls for proto-first contracts. Buf CLI is already in the toolchain for contract management. The gRPC server should share the same OTEL tracer as the HTTP server.

## Scope

- In scope:
  - gRPC server on `:50051` (standard gRPC port)
  - Both HTTP and gRPC share the same OTEL tracer provider
  - Both servers share graceful shutdown
  - gRPC health check service (grpc.health.v1)
  - Config from same env vars (GRPC_PORT)
  - Buf CLI for proto code generation
- Out of scope / non-goals:
  - Real business logic behind gRPC (not implemented yet)
  - gRPC reflection (enable in dev only)
  - TLS on gRPC (handled by mesh)

## Plan

1. Research: check latest google.golang.org/grpc version
2. Add proto file for health service
3. Add `grpcServer()` to `serve.go` alongside `httpServer()`
4. Wire gRPC health service (placeholder implementation)
5. Run `go generate ./...` for proto generation
6. Verify: both servers start and shut down gracefully

## Decision log (reasoning required)

| Date       | Decision           | Reasoning                                                                    | Alternatives rejected (and why)        |
| ---------- | ------------------ | ---------------------------------------------------------------------------- | -------------------------------------- |
| 2026-09-06 | gRPC on :50051     | Standard port; avoids conflict with HTTP :8080                               | Random port (harder for clients)       |
| 2026-09-06 | OTEL shared tracer | Single trace context across HTTP+gRPC; avoids context propagation complexity | Separate tracers (inconsistent traces) |
| 2026-09-06 | Buf CLI for proto  | Already in toolchain (license-policy cleared); standard Go gRPC approach     | Any other generator                    |

## Acceptance criteria

- [x] `core` starts both HTTP on `:8080` and gRPC on `:50051` — verified: server logs show both
- [x] Graceful shutdown closes both servers — verified: "servers stopped" logged on SIGINT
- [ ] OTEL traces from gRPC calls visible in Tempo — **verify**: requires Tempo + full infra stack
- [ ] gRPC health check responds on `:50051` — **verify**: port open, but grpc_health_v1.Check not tested (needs grpcurl/proto client)
- [x] `go build` passes → `go build -o /tmp/core ./cmd/core` ✅

## Verification

```bash
# Verified 2026-09-06:
cd apps/core
go build -o /tmp/core ./cmd/core   # ✅
/tmp/core &
sleep 1
# HTTP :8080 → curl localhost:8080/healthz ✅
# gRPC :50051 → port open (socket check) ✅
# Shutdown → "servers stopped" in logs ✅
# OTEL traces: cannot verify without Tempo running
# gRPC health check: port open, server registered, but full Check() call needs grpc client tool
```

## Risks / open questions

- Proto schema repo not yet created — use local proto file for now
- mTLS on gRPC not configured — assumed handled by service mesh
- Connection pooling between HTTP and gRPC not shared — acceptable for now
