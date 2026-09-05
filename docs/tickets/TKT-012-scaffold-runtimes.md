# Ticket: Scaffold App Runtimes (N, G, R)

- **Type:** feature
- **Tags:** devops, backend, dx
- **Status:** draft
- **Responsible agent:** supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Establish the initial project scaffolding for all three runtime applications: N (NestJS gateway), G (Go domain services), and R (Rust relation graph). Each runtime gets a basic project structure with Nx awareness where possible, enabling `nx show projects`, `nx run-many`, and basic CI to work.

## Background / context

The platform architecture (`docs/architecture/overview.md`) defines three runtimes:

- **N (NestJS)** — Web gateway, handles HTTP/WebSocket, authentication, routing to G
- **G (Go)** — Domain services, business logic, data access, Temporal workers
- **R (Rust)** — Relation graph, search enrichment, graph DB interface

Current workspace only has `@csprng/web` (Next.js). No Go or Rust tooling configured in Nx.

## Scope

### In scope:

- [ ] Create `apps/n` — NestJS application via `@nx/nest`
- [ ] Create `apps/g` — Go module with basic `go.mod` and project awareness
- [ ] Create `apps/r` — Rust crate with `Cargo.toml` and project awareness
- [ ] Configure Nx to be aware of all three projects (show in `nx show projects`)
- [ ] Add placeholder entry points (main.go, main.rs, main.ts for NestJS)
- [ ] Add basic lint/build/test scripts where applicable
- [ ] Verify `nx run-many -t build,lint,test` passes for all

### Out of scope / non-goals:

- Full implementation of business logic (future tickets)
- Inter-service communication wiring (future ticket)
- Database migrations (future ticket)
- Helm/K8s deployment configs (future ticket)

## Plan

1. **Install `@nx/nest`** — Nx plugin for NestJS
2. **Scaffold `apps/n`** — `nx g @nx/nest:app` with appropriate options
3. **Create `apps/g` structure** — `go mod init`, basic `cmd/g/main.go`
4. **Create `apps/r` structure** — `cargo init`, basic `src/main.rs`
5. **Register G and R as Nx projects** — `project.json` files with `npmPackage` type
6. **Add workspace-level scripts** for building/testing each runtime
7. **Verify** — `nx show projects`, `nx run-many -t build,lint,test`
8. **Format** — prettier + commit

## Decision log

| Date       | Decision                              | Reasoning                                              | Alternatives rejected                             |
| ---------- | ------------------------------------- | ------------------------------------------------------ | ------------------------------------------------- |
| 2026-09-06 | Use `@nx/nest` for N (NestJS)         | Nx plugin available, integrates with workspace tooling | `@nx/node` with custom setup — more manual work   |
| 2026-09-06 | Register Go/Rust as `npmPackage` type | Simplest way to make Nx aware without plugin           | Custom Nx plugin — overkill for placeholder stubs |
| 2026-09-06 | No Helm/K8s in this ticket            | Separate deployment ticket tracks infra concerns       | —                                                 |

## Acceptance criteria

- [ ] `nx show projects` shows `@csprng/n`, `@csprng/g`, `@csprng/r`
- [ ] Each project has a `project.json` with `build`, `lint`, `test` targets (where applicable)
- [ ] `apps/g` has valid `go.mod` and `cmd/g/main.go`
- [ ] `apps/r` has valid `Cargo.toml` and `src/main.rs`
- [ ] `apps/n` is a working NestJS app scaffolded by `@nx/nest`
- [ ] `nx run-many -t build,lint,test` completes (may have real failures, but no config errors)
- [ ] All commits pushed

## Verification

<Commands run and their evidence>

## Risks / open questions

- **Go/Rust without first-class Nx plugins** — CI may not have Go/Rust toolchain pre-installed; need to verify CI image or add setup steps
- **NestJS in TypeScript vs Go** — NestJS is TS-based but G (Go) is the actual domain services; clarify N's role early
