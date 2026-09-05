# Refactor: Core project layout — cmd/ for binaries, internal/ for server lib, /readyz

- **Type:** refactor
- **Tags:** runtime, core, project-layout
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Restructure `apps/core/` so:

1. **CLI binaries** live under `cmd/<name>/` — one package per binary
2. **Server library** lives under `internal/` — reusable, no main
3. **Probe endpoint** renamed `/ready` → `/readyz`

## Target layout

```
apps/core/
  cmd/
    core/       # server binary: HTTP+gRPC
      main.go
      serve.go
      handlers.go
    migrate/    # migrate binary
      main.go
      migrate.go
    admin/      # admin binary
      main.go
      admin.go
  internal/
    config/     # shared config
      config.go
    server/     # shared server lib (HTTP+gRPC, used by cmd/core)
      server.go  (runServer, initTracer, healthServer)
      handlers.go (probe handlers)
  go.mod
```

Note: `cmd/migrate` and `cmd/admin` are standalone binaries — NOT cobra subcommands of a single `csprng-cli`. Each has its own `main.go`.

## Scope

- In scope:
  - `cmd/core/` — server binary (main.go + serve.go + handlers.go), imports `internal/config` and `internal/server`
  - `cmd/migrate/` — migrate binary, imports `internal/config`
  - `cmd/admin/` — admin binary, imports `internal/config`
  - `internal/config/` — shared config struct
  - `internal/server/` — HTTP+gRPC server lib (runServer, initTracer, healthServer, handlers)
  - Rename `/ready` → `/readyz` in handlers
- Out of scope:
  - Changes to business logic
  - New dependencies

## Plan

1. Create `internal/server/server.go` — move `runServer`, `initTracer`, `healthServer` from current `serve.go`
2. Move `handlers.go` to `internal/server/handlers.go` — update import path
3. Update `cmd/core/serve.go` — becomes thin wrapper that calls `server.Run()`
4. Create `internal/config/config.go` — shared config struct (already done by previous agent)
5. Create `cmd/migrate/main.go` and move `migrate.go` from previous `cmd/cli/migrate.go`
6. Create `cmd/admin/main.go` and move `admin.go` from previous `cmd/cli/admin.go`
7. Delete old `cmd/core/{root.go,migrate.go,admin.go}` (cobra stuff)
8. Delete old `cmd/cli/` directory entirely
9. Rename `/ready` → `/readyz` in `internal/server/handlers.go` and `cmd/core/serve.go`
10. `go mod tidy && go build ./cmd/core && go build ./cmd/migrate && go build ./cmd/admin`

## Decision log

| Date       | Decision                          | Reasoning                                                                    |
| ---------- | --------------------------------- | ---------------------------------------------------------------------------- |
| 2026-09-06 | Separate binaries per concern     | `core` (server), `migrate` (ops), `admin` (ops) — no shared binary           |
| 2026-09-06 | `internal/server/` for server lib | Allows `cmd/core` to be a thin wrapper; makes testing easier                 |
| 2026-09-06 | `/readyz`                         | Aligns with Kubernetes convention for " ReadinessProbe with zero-cost check" |

## Acceptance criteria

- [x] `go build -o /tmp/core ./cmd/core` succeeds
- [x] `go build -o /tmp/migrate ./cmd/migrate` succeeds
- [x] `go build -o /tmp/admin ./cmd/admin` succeeds
- [x] `core` (no args) starts HTTP+gRPC server
- [x] `migrate --help` works
- [x] `admin --help` works
- [x] Readiness probe at `/readyz` (not `/ready`)
- [x] No import cycles

## Verification

```bash
cd apps/core
go build -o /tmp/core ./cmd/core
go build -o /tmp/migrate ./cmd/migrate
go build -o /tmp/admin ./cmd/admin
/tmp/core &
sleep 1
curl -s localhost:8080/readyz | jq .   # → {"status":"degraded","services":{...}} ✅
/tmp/migrate --help   # → up|down|fresh|status ✅
/tmp/admin --help    # → key|tenant|db ✅
```

Verified 2026-09-06: all ACs pass. `/readyz` returns `{"status":"degraded","services":{...}}` (degraded because infra not running locally). Both HTTP and gRPC servers start (logs: `HTTP server starting :8080`, `gRPC server starting :50051`). Graceful shutdown works (`servers stopped`).

## Risks / open questions

- Previous agent already created `internal/config/` and `cmd/cli/` — this refactor supersedes that
