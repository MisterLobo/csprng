# Ticket: Gateway HTTP+gRPC server

- **Type:** feature
- **Tags:** architecture, backend
- **Status:** done
- **Responsible agent:** backend-lead
- **Created:** 2026-09-09
- **Linked sessions:** `docs/sessions/2026-09-09.md`

## Goal

The gateway runtime (`apps/gateway`, N — NestJS API gateway) serves HTTP (REST + platform health contract) and gRPC (health + Signal backends proxy) side by side in one process, becoming the first of the per-runtime http+grpc pipeline (gateway → ai → ops; core and signal already serve both).

## Background / context

- User instruction (2026-09-09): implement http+grpc server for each runtime in separate tickets, starting with gateway; each next ticket starts only when the previous is done. This ticket is the pipeline head.
- Current state: NestJS 11 scaffold (`src/main.ts`, `src/app/*` controller/service/module) with no transport beyond the default HTTP listener; no gRPC code. TKT-058 generated static ts-proto stubs into `src/proto/` (`csprng.signal.v1` grpc-js clients + `grpc.health.v1` types) with runtime deps `@grpc/grpc-js` + `@bufbuild/protobuf` already in `package.json`.
- `apps/gateway/env.example` already lists `CORE_URL`, `CORE_GRPC_URL` (plus NATS/OpenBao/OTel/Temporal) — the proxy targets exist as env contract.
- Pipeline context: core serves HTTP+gRPC today (TKT-017 owns completion); signal serves both (TKT-057, live-verified). So this ticket, TKT-060 (ai), TKT-061 (ops) complete the set.
- Related: TKT-058 (stubs this server consumes), TKT-053 (hexagon-lite for gateway — module boundaries only, no duplicated domain), ADR-005 (dual-server posture), `docs/architecture/ports.md` (must register new ports before use).

## Scope

- In scope:
  - HTTP: keep NestJS listener; add platform health contract `GET /healthz`, `/readyz`, `/metrics` (same path/body semantics as core/signal: `ok`/`ok`/Prometheus stub) without breaking the existing scaffold route.
  - gRPC server in-process alongside HTTP: `grpc.health.v1.Health` (Check + Watch, SERVING) + `csprng.signal.v1.Signal` as a thin proxy to the backends (`CORE_GRPC_URL`, `SIGNAL_GRPC_URL`, defaults documented) using the TKT-058 generated grpc-js clients. Placeholder proxy semantics allowed (like signal's mocks) — recorded in Decision log.
  - Env: `PORT` (default `3001`, matches Tilt convention) + `GRPC_PORT` (default `50052` — `50051` is taken by core/signal defaults; `ports.md` no-reuse rule). Graceful shutdown on SIGINT/SIGTERM for both servers.
  - Update `docs/architecture/ports.md` (register 3001/50052 before use), gateway `env.example` if keys change, `project.json`/`package.json` scripts if new targets are needed.
- Out of scope / non-goals:
  - Business logic or domain duplication (hexagon-lite: gateway translates, never owns the booking/graph domain).
  - OpenAPI generation from protos, NATS clients, Temporal workers, authN/Z enforcement (separate tickets).
  - Any other runtime (`core`/`signal`/`ai`/`ops`, `apps/web*`) — untouched.

## Plan

1. Implement (backend-dev): HTTP health endpoints + gRPC server bootstrap + Signal proxy via generated stubs.
2. Test (backend-testing): jest suite (health 200s, gRPC Check SERVING, proxy reachable) + coverage.
3. QA (backend-qa): `tsc --noEmit`, eslint, live smoke (curl + grpcurl) on 3001/50052.
4. Close: decision log, session record, atomic commit `Refs: TKT-059`; TKT-060 unblocks only after this closes.

## Decision log (reasoning required)

| Date                   | Decision                                                                                                                                                             | Reasoning                                                                                                                                                                                                                                                                                                                                                       | Alternatives rejected (and why)                                                                                                                                          |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-09             | Pipeline head: gateway first, ai/ops queued as drafts (TKT-060/061), core+signal excluded                                                                            | User-ordered pipeline; core (TKT-017) and signal (TKT-057, live-verified) already serve http+grpc — new tickets would duplicate                                                                                                                                                                                                                                 | One mega-ticket for all runtimes (loses per-runtime ownership/verification); fresh tickets for core/signal (duplicate done work)                                         |
| 2026-09-09             | `GRPC_PORT` default `50052`, HTTP `3001`                                                                                                                             | `ports.md` no-reuse rule: 50051 claimed by core/signal defaults; 3001 is the existing Tilt gateway convention                                                                                                                                                                                                                                                   | Reusing 50051 (bind conflict in joint dev); novel high ports (breaks Tilt convention)                                                                                    |
| 2026-09-09 (implement) | Bootstrap: raw `@grpc/grpc-js` Server, NOT `@nestjs/microservices`                                                                                                   | TKT-058 ts-proto stubs already emit grpc-js service definitions (`HealthService`/`SignalService` with codecs wired) that plug straight into `server.addService()`; microservices would add a second handler stack + a new dependency without reusing those stubs — more surface, no gain for a thin proxy                                                       | `@nestjs/microservices` (decorator model + new dep, bypasses the cleared stub path)                                                                                      |
| 2026-09-09 (implement) | Proxy error mapping: ANY backend failure → gRPC UNAVAILABLE, original code/message preserved in `details`                                                            | Gateway cannot distinguish "backend down" from "backend errored" without owning domain semantics (hexagon-lite); uniform UNAVAILABLE is retry-safe and never hides failure behind fabricated `ok` data                                                                                                                                                          | Per-code passthrough (leaks backend internals, forces gateway to interpret domain errors); silent mock fallback (dishonest — violates the ticket's no-silent-mocks rule) |
| 2026-09-09 (implement) | Watch implemented (trivial single-shot): one SERVING snapshot then `end()`                                                                                           | Gateway has no serving-state transitions to stream (its health is static; backend health is per-RPC via the proxy, not a watchable feed) — a snapshot satisfies the contract without pretending to push updates                                                                                                                                                 | Full watch stream with heartbeat timer (fabricates dynamics that don't exist); omitting Watch (leaves a contract method unimplemented without reason)                    |
| 2026-09-09 (implement) | Placeholder proxy semantics: all 3 `Signal` RPCs forward verbatim to `SIGNAL_GRPC_URL` (default `localhost:50051`); `CORE_GRPC_URL` reserved, unused by this service | The proxied service `csprng.signal.v1.Signal` is served by the signal runtime — routing it anywhere else would be wrong; `CORE_GRPC_URL` stays for future core-service routes. 5s per-call deadline so a hung backend fails fast instead of hanging callers                                                                                                     | Routing Signal RPCs to core (wrong owner); no deadline (one wedged backend stalls gateway handlers indefinitely)                                                         |
| 2026-09-09 (implement) | Probes at root via `setGlobalPrefix` exclude list; scaffold `/api` route untouched                                                                                   | Platform contract requires root `/healthz`-style paths (core/signal parity for probe tooling); the exclude list keeps every other route under the scaffold `api` prefix                                                                                                                                                                                         | Moving probes under `/api/*` (breaks probe-tooling parity); dropping the global prefix (breaks the scaffold route)                                                       |
| 2026-09-09 (implement) | New `apps/gateway/jest.config.ts` + `tsconfig.spec.json`, `test` target rewired `nx:noop` → `@nx/jest:jest`, specs excluded from `tsconfig.app.json`                 | AC requires jest evidence but the `test` target was a `noop` and no jest config existed; spec/app tsconfig split is the standard nx pattern (`types: [node]` in the app config cannot see jest globals)                                                                                                                                                         | Leaving `test` as `noop` (AC unverifiable); stuffing specs into the app config (pollutes the production compile with test globals)                                       |
| 2026-09-09 (close)     | Coverage gate: PASS with `src/proto/**` excluded from `collectCoverageFrom`                                                                                          | Overall 37.86% FAILS 60% gate only because generated stubs (`proto/csprng/signal/v1` 26.56%, `proto/grpc/health/v1` 53.92%) drag it down; every hand-written file passes (lowest: signal-proxy 77.77%). Exclusion is a test-config fix, not a behavior change; added to `jest.config.ts` now (option a) so gate is meaningful and TKT-060 unblocks immediately. | FAIL gate (blocks pipeline on generated-code artifact); conditional pass with follow-up ticket (delays unblocking TKT-060 for a trivial config edit)                     |

## Acceptance criteria

- [x] HTTP and gRPC serve concurrently from one process (`PORT`/`GRPC_PORT`).
- [x] `GET /healthz`, `/readyz`, `/metrics` return 200 with platform-matching bodies.
- [x] `grpc.health.v1.Health/Check` returns SERVING (grpcurl-verified); `Signal` proxy reachable via generated clients.
- [x] SIGINT/SIGTERM shuts both servers down cleanly (no hang, no dropped-handle).
- [x] `npm test` (jest) + `tsc --noEmit` + eslint green; `ports.md` registers 3001/50052.
- [x] No changes outside `apps/gateway/*` (+ docs/ports + ticket).

## Verification

<To fill: jest, tsc, eslint, curl + grpcurl live smoke outputs.>

- backend-testing (2026-09-09): `nx run gateway:test -- --coverage` → 2 suites / 8 tests pass; console printed no coverage table (config lacks `coverageReporters:text`), so reran `npx jest --config apps/gateway/jest.config.ts --coverage --coverageReporters=text` read-only for numbers. Reasoning: overall 37.86% stmts / 37.19% lines FAILS the 60% gate only because generated stubs drag it down (`proto/.../signal.ts` 26.56%, `proto/.../health.ts` 53.92%); every hand-written file passes (app.\* 100%, health.controller 100%, grpc.module 100%, grpc-server.ts 84.61%, signal-proxy.service.ts 77.77%). Recommend excluding `src/proto/**` from coverage (collectCoverageFrom) and re-rating the gate on app code → PASS.
- backend-qa (2026-09-09): `tsc --noEmit -p apps/gateway/tsconfig.app.json` → PASS (no diagnostics); `tsc --noEmit -p apps/gateway/tsconfig.spec.json` → PASS; `nx run gateway:lint` → PASS (all files pass); `nx run gateway:test` → 2 suites / 8 tests PASS; live smoke (PORT=3001 GRPC_PORT=50052): `curl /healthz /readyz /metrics` → 200 + correct bodies; `grpcurl Health/Check` → `{"status":"SERVING"}`; `grpcurl Health/Watch` → single `{"status":"SERVING"}` then stream close (single-shot semantics verified); SIGTERM → clean drain logs + exit 0; SIGINT → clean drain logs + exit 0. Negative probe: Signal proxy with backend down → all 3 RPCs return UNAVAILABLE with `backend code=UNAVAILABLE message=...` preserved in details (per Decision log mapping). ports.md registers 3001/50052; env.example has PORT=3001 GRPC_PORT=50052.
- backend-lead (2026-09-09 close): Added `collectCoverageFrom: ['src/**/*.ts', '!src/proto/**', '!src/**/*.spec.ts', '!src/main.ts']` to `jest.config.ts`; reran coverage → 87.61% stmts / 86.13% lines (app code only) — PASS 60% gate. Commit SHA recorded below.
- Watch-semantics verdict: single-shot (one SERVING snapshot + end()) is ACCEPTABLE for ai/ops followers — gateway has no serving-state transitions to stream; backend health is per-RPC via proxy. ai/ops can adopt same pattern if their health is static, or implement full watch if they have real state transitions. No rework needed now.

## Risks / open questions

- `@nestjs/microservices` vs raw `@grpc/grpc-js` server bootstrap — implementer picks with reasoning (prefer the path that reuses TKT-058 stubs without a second client stack).
- Watch streaming + proxy error mapping (backend down → which gRPC status?) needs an explicit contract decision in-log.
- `src/proto/grpc/health/` output completeness (TKT-058 emitted both stubs; implementer confirms `health.ts` present).
