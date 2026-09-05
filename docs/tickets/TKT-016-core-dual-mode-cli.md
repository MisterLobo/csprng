# Feature: Core dual-mode (server + CLI)

- **Type:** feature
- **Tags:** runtime, core, dev-tooling
- **Status:** superseded
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

The `core` runtime (`apps/core`) runs in two modes:

1. **Server mode** (default, no args): starts the HTTP server on `:8080`
2. **CLI mode** (with args): migrations, admin commands, key management

## Background / context

Core was scaffolded as a placeholder. Local dev requires `tilt up -- --mode=infra` to run infra in k8s while apps run natively on the host. Native apps need a way to run migrations and admin operations without going through the k8s deployment. Dual-mode (server vs CLI) is the standard pattern for Go services.

## Scope

- In scope:
  - `core` (no args) → HTTP server with `/healthz`, `/ready`, `/metrics`
  - `core serve` → explicit server mode
  - `core migrate {up|down|fresh|status}` → DB migrations
  - `core admin {key|tenant|db}` → admin operations
  - Cobra for CLI argument parsing
  - Graceful shutdown on SIGINT/SIGTERM
  - Config from env vars with k8s service defaults
- Out of scope / non-goals:
  - Real migration runner integration (placeholder stubs OK for now)
  - Real OpenBao key operations (placeholder stubs OK for now)

## Plan

1. Subagent: restructure `apps/core/cmd/core/` into dual-mode entry point
2. Subagent: wire up `/healthz`, `/ready` (Postgres, NATS, OpenBao, Valkey probes)
3. Subagent: add `core migrate` and `core admin` command trees
4. Verify: `go build -o /dev/null ./cmd/core` passes
5. Document CLI usage in developer-setup.md

## Decision log (reasoning required)

| Date       | Decision                     | Reasoning                                                          | Alternatives rejected (and why)                 |
| ---------- | ---------------------------- | ------------------------------------------------------------------ | ----------------------------------------------- |
| 2026-09-06 | Cobra for CLI parsing        | Standard Go CLI lib, Apache-2.0 cleared in license-policy          | urfave/cli (less ergonomic for nested commands) |
| 2026-09-06 | No-args = server, args = CLI | Most natural UX: dev just runs `core`, ops scripts use subcommands | Flag-based mode (`--server`) adds friction      |

## Acceptance criteria

> **Superseded by TKT-018.** The single-binary design (`core serve`/`core migrate` as subcommands) was changed to three separate binaries (`core`, `migrate`, `admin`). The ACs below describe the old design and are retained for historical record.

- [ ] `core` (no args) starts HTTP server on `:8080` → **now `cmd/core` binary**
- [ ] `core serve` starts HTTP server (same as no-args) → **removed; design changed**
- [ ] `core migrate up` / `down` / `fresh` / `status` work → **now `cmd/migrate` binary**
- [ ] `core admin key list` / `tenant create` / `tenant rm <tid>` / `db stats` / `db checkpoint` work → **now `cmd/admin` binary**
- [ ] `go build -o /dev/null ./cmd/core` passes → ✅ **see TKT-018**
- [ ] Graceful shutdown on SIGINT/SIGTERM → ✅ **see TKT-018**

## Verification

```
cd apps/core && go build -o /dev/null ./cmd/core
```

## Risks / open questions

- Migration runner (golang-migrate vs goose vs sqlx-migrate) not yet chosen — stubs for now
- OpenBao client not yet integrated — key admin stubs are placeholders
