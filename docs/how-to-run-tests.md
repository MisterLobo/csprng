# How to run tests

Single guide for running every test slice in this repo: per-runtime unit commands,
e2e, static gates, and the Nx-orchestrated equivalents. Work under
`docs/tickets/TKT-109-how-to-run-tests.md`.

## Conventions

- Run Nx commands from the **repo root** with Nx Cloud off (local-only caching;
  `nx.json` configures no remote cache):
  `NX_CLOUD=false npx nx <...>`
- Prefer Nx orchestration over invoking tools directly (`AGENTS.md`).
- Per-runtime raw commands run from the **app directory** shown in each section.
- Toolchains: Go ≥ 1.25, Node (workspace `node_modules` installed), Rust stable
  (edition 2024 needs ≥ 1.85), Python ≥ 3.12 via `uv`, .NET SDK 10.

## Quickstart

| Runtime                     | Unit                                                                       | E2E / integration                                     | Cwd            |
| --------------------------- | -------------------------------------------------------------------------- | ----------------------------------------------------- | -------------- |
| `apps/core` (Go)            | `make test` (or `go test ./... -coverprofile=coverage.out`)                | Same sweep includes 3 live-Postgres integration files | `apps/core`    |
| `apps/gateway` (NestJS)     | `NX_CLOUD=false npx nx run gateway:test`                                   | No e2e target (contract specs run in-process)         | repo root      |
| `apps/signal` (Rust)        | `cargo test`                                                               | None configured                                       | `apps/signal`  |
| `apps/ai` (Python)          | `uv run pytest -v` (`nx run ai:test`)                                      | None (single `tests/` suite)                          | `apps/ai`      |
| `apps/ops` (C#)             | `dotnet test Tests/CsPrng.Ops.Tests.csproj -c Release` (`nx run ops:test`) | Same assembly (xunit)                                 | `apps/ops`     |
| `apps/web` (Next.js)        | `npx jest --config jest.config.cts`                                        | Playwright, see below                                 | `apps/web`     |
| `apps/web-e2e` (Playwright) | —                                                                          | `npx playwright test -c playwright.config.mts`        | `apps/web-e2e` |
| Workspace                   | `NX_CLOUD=false npx nx run-many -t test`                                   | —                                                     | repo root      |
| Changed-only                | `NX_CLOUD=false npx nx affected -t test\|lint\|build`                      | —                                                     | repo root      |

## apps/core (Go)

- Unit (canonical): `go test ./... -coverprofile=coverage.out`
  (`apps/core/Makefile:3-4`; `make test` wraps it). Module
  `github.com/csprng/core`, `go 1.25.4` (`apps/core/go.mod:1,3`).
- Static gate: `go vet ./...` (`make vet`, `apps/core/Makefile:6-7`).
  QA gate: done only with tests green **and** `go vet` clean; ≥ 60% coverage
  for `internal/` packages (`TKT-021` convention).
- Single package: `go test ./internal/server/ -run TestAuth -count=1`.
- Integration caveat: `go test ./...` also runs 3 live-DB files
  (`internal/journey/store_bun_adapter_integration_test.go`,
  `internal/models/tenant_integration_test.go`,
  `internal/provision/postgres_step_integration_test.go`) that dial
  `postgres://csprng:csprng@localhost:5432/csprng?sslmode=require` and fail
  loudly (no `t.Skip`) without a DB. No build-tag split exists.
- Nx target `core:test` is `nx:noop` (placeholder,
  `apps/core/project.json:16-19`) — use `make`/`go`, not Nx.

## apps/gateway (NestJS)

- `apps/gateway/package.json` has **no** `test` scripts — run via Nx from the
  repo root: `NX_CLOUD=false npx nx run gateway:test`
  (executor `@nx/jest:jest`, `apps/gateway/project.json:28-34`,
  config `apps/gateway/jest.config.ts`).
- Single spec:
  `NX_CLOUD=false npx nx run gateway:test --testFile=src/health/health.controller.spec.ts`.
- Coverage: `NX_CLOUD=false npx nx run gateway:test --coverage`
  (output `coverage/apps/gateway`).
- Direct-jest fallback: `npx jest --config apps/gateway/jest.config.ts [spec]
[--coverage]` (preset `jest.preset.js`).
- Suite = unit + HTTP contract tests (in-process `@nestjs/testing`, real
  `app.listen(0)` + `fetch`; 6 specs, e.g.
  `src/health/health.controller.spec.ts:10-55`). No e2e target exists.
- Lint: `NX_CLOUD=false npx nx run gateway:lint`.

## apps/signal (Rust)

- `cargo test` from `apps/signal`. Tests are inline `#[test]`/`#[tokio::test]`
  in `src/` (dev-deps `tokio-test 0.4`, `apps/signal/Cargo.toml:73-74`).
- No `tests/` dir, no coverage tool configured — there is no coverage gate;
  do not invent one.
- Nx target `signal:test` is `nx:noop` (`apps/signal/project.json:16-19`) —
  raw `cargo test` is canonical. Toolchain: stable
  (`rust-toolchain.toml`).

## apps/ai (Python)

- `uv run pytest -v` from `apps/ai` (`nx run ai:test` equivalent,
  `apps/ai/project.json:23-30`). Single `tests/` suite (`conftest.py`,
  `test_ai_server.py`); no markers/split.
- Deps: Python ≥ 3.12, `uv` (`uv.lock`), pytest 8.3.x + pytest-asyncio 0.23.x
  - httpx (`pyproject.toml:16-24`); lint target is `uv run ruff check .`
    (`apps/ai/project.json:15-22`).
- Coverage: configured (`apps/ai/.coveragerc`, source `src`) but no wired
  command — `verify`: `uv run coverage run -m pytest && uv run coverage
report` needs the `coverage` package, which is not in pinned deps.

## apps/ops (C#)

- `dotnet test Tests/CsPrng.Ops.Tests.csproj -c Release` from `apps/ops`
  (`nx run ops:test` equivalent, `apps/ops/project.json:22-29`). No `.sln`
  exists, so target the test csproj directly. Tests: `ConfigTests`,
  `HealthServicerTests`, `HttpHealthTests`, `GrpcHealthTests`,
  `GrpcServerLifecycleTests`, `SignalProxyTests` (one xunit assembly,
  `Tests/CsPrng.Ops.Tests.csproj`).
- SDK: .NET 10 (`net10.0`, no `global.json` pin); xunit 2.9.2,
  `Microsoft.NET.Test.Sdk` 17.11.1. Lint: `dotnet/format` verify mode
  (`apps/ops/project.json:14-21`).
- Coverage: `verify` — `coverlet.collector 6.0.0` is referenced, so
  `dotnet test --collect:"XPlat Code Coverage"` should work, but no
  repo doc confirms it.

## apps/web (Next.js 16, React 19)

- Unit/component from `apps/web/`: `npx jest --config jest.config.cts`
  (next/jest, jsdom; specs per `apps/web/tsconfig.spec.json:8-20`). Single
  spec: append the spec path. Must run from `apps/web/` (next/jest
  `dir: './'` resolves against cwd). Nx: `NX_CLOUD=false npx nx run
@csprng/web:test` (plugin-inferred, `nx.json:56-61`).
- Typecheck: `npx tsc --noEmit -p apps/web/tsconfig.json`.
- Lint: `NX_CLOUD=false npx nx run @csprng/web:lint`
  (`apps/web/eslint.config.mjs`). `next lint` does **not** exist on Next 16.
- Known red: `TS6133 'Link'` in
  `apps/web/src/app/onboarding/provider/page.tsx:4` — pre-existing, fix
  separately, do not work around.

## apps/web-e2e (Playwright 1.63.0)

- Full, from `apps/web-e2e/`: `npx playwright test -c playwright.config.mts`
  (or `NX_CLOUD=false npx nx run @csprng/web-e2e:e2e`).
  `playwright.config.mts:33-38` auto-starts the web server
  (`npx nx run @csprng/web:dev`, `reuseExistingServer: true`); override the
  target with `BASE_URL` (default `http://localhost:3000`).
- Light variant: `-c minimal.config.mts` (chromium-only, **no** `webServer` —
  start `npx nx run @csprng/web:dev` yourself first).
- Single spec: `npx playwright test src/auth/login.spec.ts
--project=chromium`; headed: `--headed` (default headless); grep: `-g`.
  Specs: `src/example.spec.ts`, `src/auth/{login,register,spike-e2e}.spec.ts`,
  `src/search-pipeline/client-pipeline.spec.ts`.
- Prerequisites: `npx playwright install` (browsers); web server on :3000
  (unless `minimal` + manual start); `NEXT_PUBLIC_GATEWAY_URL` only for
  backend-backed flows (`apps/web/src/lib/auth/api.ts:54`,
  `apps/web/src/lib/tenant-journey/api.ts:160` — empty-string fallback, pure
  UI specs need no gateway).

## Nx orchestration

- Discover: `NX_CLOUD=false npx nx show projects`; per-project targets:
  `NX_CLOUD=false npx nx show project <name> --json | jq '.targets | keys'`.
- One project: `NX_CLOUD=false npx nx run <project>:test`
  (e.g. `gateway:test`).
- Everything: `NX_CLOUD=false npx nx run-many -t test`.
- Changed-only: `NX_CLOUD=false npx nx affected -t test|lint|build
[--base=main --head=HEAD]`; preview with
  `npx nx show projects --affected --exclude="*-e2e"`.
- Caching is local-only (no `nxCloud` in `nx.json`); `test.dependsOn:
["^build"]` (`nx.json:74-78`) builds deps first; `cache:true` + declared
  outputs per `apps/*/project.json`.
- Root `package.json` has no `test` script — go through Nx.
- No CI workflow exists in-repo (no `.github/`/`.gitlab-ci.*`); the standing
  rule (`TKT-001`) keeps heavy gates (`affected -t lint/test/typecheck`) in
  CI, never in pre-commit.

## Known issues (do not work around — fix at the source)

- Nx project graph is currently broken: nested `apps/ops/**/bin|obj`
  build output registers duplicate `ops` projects, so `nx show`,
  `nx run-many --dry-run`, and `nx run <proj>:test` fail before executing.
  Fall back to the direct per-runtime commands above until build output is
  gitignored/cleaned (follow-up ticket needed).
- `apps/core` integration trio needs live Postgres (see above).
- Web typecheck has the pre-existing TS6133 (see above).

## References

- Ticket: `docs/tickets/TKT-109-how-to-run-tests.md`
- Workspace rules: `AGENTS.md` (prefer `nx run`/`run-many`/`affected`),
  `docs/house-rules.md` (never commit without running tests)
- Configs: `nx.json`, `apps/*/project.json`, `apps/core/Makefile`,
  `apps/core/go.mod`, `apps/gateway/jest.config.ts`,
  `apps/signal/Cargo.toml`, `apps/ai/pyproject.toml`,
  `apps/web/jest.config.cts`, `apps/web-e2e/playwright.config.mts`,
  `apps/web-e2e/minimal.config.mts`
