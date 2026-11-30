# Recommended tech stacks

Purpose: recommend one OSS self-hosted stack per runtime plus shared infra, each with reasoning, so ADR-001 can decide contested points on evidence. Crypto mechanisms live in [crypto-layers](./crypto-layers.md); topology and mirror live in [operations](./operations.md).

Constraint (source `read.txt:17`): OSS as much as possible, self-hosted, local prod mirrors real behavior. Every pick ships as a self-hosted container or binary; no hosted or managed-cloud service is recommended anywhere below.

## Audience

- **architect**: approves recommendations before ADR-001 rules on contested points.
- **backend-lead**: owns per-runtime adoption, contracts, and version policy.
- **frontend-dev** (`@csprng/web`): builds on the already-chosen Next.js + Playwright base.
- **research-qa**: checks OSS and self-hosted claims against cited sources.

## Runtimes

Runtimes (source `read.txt:3-7`):

```text
CS = C Sharp: Platform Ops
P = Python: Own AI authority, inference, intelligence, assistance
R = Rust: RT Control Plane
N = NestJS: API Gateway
G = Go: Owns data, authority, business logic, payments
```

Actors per ADR-025 §1: B1 platform owner/vendor, B2 tenant (customer business), C providers + consumers (per-tenant isolated) in white-labeled multi-tenant 1-1 sessions. Layers ([crypto-layers](./crypto-layers.md) §1): L1 client-side E2EE, L2 tenant/org keys, L3 platform keys, L4 TDE.

Disclosure boundary: session content discloses only by per-artifact explicit consent of the authorized client; no standing decryption right, no break-glass. The P AI path pulls consented artifacts only.

Repo reality: `@csprng/web` (Next.js) + `@csprng/web-e2e` (Playwright) exist; CS/P/R/N/G services are target shape, so stacks below are recommendations, some already chosen.

> Status note (2026-09-06, TKT-038): the worktree holds uncommitted Helm-free changes (infra/ static manifests, `Tiltfile` fullstack|infra-only, `setup-local.sh` flags). Dev-loop descriptions below match that worktree + ticket design as the final-decision state.

### CS — Platform Ops (.NET 10)

- Pick: C# on .NET 10 for ops CLIs and runbooks shipped as versioned CLI containers; key libs Serilog plus OTel exporter. Why: supported SDK window fits ops tooling; one self-hosted SDK covers CLI, scripting, and telemetry. Verified: `apps/ops/CsPrng.Ops.csproj` targets `net10.0`; `infrastructure/dockerfiles/ops.Dockerfile` builds on .NET 10 SDK/runtime.
- Versions: pinned when adopted (no `dotnet-tools.json` or NuGet lock in repo yet) with Renovate; hard pins only where verified. Rejected: PowerShell-only tooling (weak cross-platform story); hosted runbook clouds (no self-hosted story, violates constraint).

### P — AI authority (Python 3.12, FastAPI)

- Pick: Python 3.12 with FastAPI + Pydantic v2, serving self-hosted inference (vLLM, recommended — not yet wired) behind a worker pool; key libs OTel SDK, httpx. Why: ecosystem owns model serving; FastAPI gives typed contracts; vLLM keeps weights and prompts on-prem under the disclosure boundary. Verified: `infrastructure/dockerfiles/ai.Dockerfile` pins `python:3.12-slim`.
- Versions: `uv`-pinned when the ai lockfile lands (no `uv.lock` in repo yet and `apps/ai/pyproject.toml` carries no `[project]` deps; `ai.Dockerfile` already expects `uv.lock`) with Renovate; hard pins only where verified. Rejected: hosted inference APIs (data leaves the boundary, violates consented-artifacts-only); Celery-plus-Redis default (NATS already covers transport).
- Dev-only alternative backend (TKT-288): `EMBEDDING_BACKEND=fastembed` hosts the pinned model IN-PROCESS through fastembed (ONNX Runtime) instead of HTTP-proxying a separately-launched `vllm serve` process, so a developer needs no second process to warm. Development-only by construction — the dependency lives in the `apps/ai` dev extra, the production image carries neither fastembed nor ONNX Runtime, and the default backend stays the vLLM HTTP client.

### R — RT control plane (Rust stable)

**Current (TKT-057, 2026-09-09):** Loco on Tokio + Axum

- Rust stable with Loco 1.1.0 (Rails-like, convention-over-configuration: routing, middleware, config) on Tokio (async runtime) + Axum 0.8 (HTTP layer underneath), tonic 0.14 gRPC sidecar (health + Signal + reflection on `GRPC_PORT`), self-hosted binary. Why: control-plane latency and safety guarantees; Loco removes boilerplate while Axum stays the HTTP layer; sidecar preserves the `PORT`/`GRPC_PORT` (8080/50051) contract with zero client impact. rustls keeps TLS self-hosted without OpenSSL drift; matches self-hosted SFU (ADR-001 decides MediaSoup vs LiveKit) + NATS clients; explicit control for WebSocket/real-time connections.
- Previous: raw Tokio + Axum 0.7 with hand-rolled router (pre-TKT-057). Rejected going forward: staying on Axum 0.7 (no maintained Loco supports it; tonic 0.12 drags Axum 0.7/tower 0.4, splitting the tree into two Axum/Tower majors).
- Resilience: `governor` (token-bucket rate limiting, Apache-2.0) + `backoff` (exponential backoff, MIT/Apache-2.0) stay declared deps; the never-mounted pre-Loco limiter was removed (TKT-057) rather than carried as dead code — mounting a real rate-limit layer (e.g. via `tower_governor`, a new dep + license row) is a follow-up. Circuit breaker: custom wrapper on connection state or `tower` middleware — no de facto standard crate; implement via state machine on `Arc<Mutex<>>`. `tower`/`tower-http` are in the tree via Loco + tonic (0.5/0.6).
- License note: Loco is Apache-2.0 (registry row corrected TKT-057; was wrongly MIT), GREEN — no waiver.

- Versions: `Cargo.lock` pinned with Renovate (verified: workspace `Cargo.lock` at repo root); toolchain file pins stable (verified: `rust-toolchain.toml` channel `stable`), hard pins only where verified. R stack (TKT-057): `loco-rs 1.1.0` (`default-features = false`), `axum 0.8`, `tower-http 0.6`, `tonic`/`tonic-health`/`tonic-reflection`/`tonic-prost-build` `0.14` (+ `tonic-prost 0.14` runtime, required by 0.14 codegen), `prost 0.14`, `tokio 1 full`, `governor 0.6`, `backoff 0.4`. Rejected: nightly-only features (breaks reproducible mirrors); hosted signaling SDKs (no self-hosted story).

### N — API gateway (Node 22 LTS, NestJS 11)

- Pick: Node 22 LTS with NestJS 11, `zod` validation (recommended; not yet wired — no `zod` use in `apps/` yet), OTel SDK, self-hosted container. Why: `read.txt` names NestJS as the gateway; decorators fit contract-first OpenAPI output; runs in the k3d/Kustomize mirror. Verified: `infrastructure/dockerfiles/gateway.Dockerfile` pins `node:22-alpine`; `apps/gateway/package.json` pins NestJS 11.
- Versions: `package-lock.json` pinned with Renovate; hard pins only where verified. **Deferred to ADR-001:** gateway placement (edge vs NestJS) and token shape. Rejected: hosted API gateways (violates constraint); plain Express sprawl (no contract-first structure).

### G — Data and domain (Go 1.25)

- Pick: Go toolchain with **Fiber** (web framework, verified in `apps/core/go.mod` v3.5.0) + **Bun ORM** with `pgdriver` (decided per TKT-026 for querying with core-CLI-owned migrations; verified in `apps/core/go.mod` v1.2.18), OpenBao and NATS clients (to add; env + health-check shape today: `NATS_URL`, `OPENBAO_ADDR`), OTel SDK; static binaries in self-hosted images. Why: owns data, authority, business logic, payments per letter; Fiber gives Express-like ergonomics over stdlib `net/http` with high performance; Bun ORM fits Percona + pg_tde volumes with explicit envelope discipline; static binaries simplify images.
- **Postgres driver dependency chain (TKT-026 follow-up):** `github.com/uptrace/bun/driver/pgdriver@v1.2.18` unconditionally imports `mellium.im/sasl v0.3.2` (ISC) for SCRAM-SHA-256 client auth (`proto.go:authSASL`, `proto.go:23`). The dev Postgres uses `scram-sha-256`, so the SASL branch is taken on every connect. Recorded in `docs/architecture/license-policy.md` (cleared, ISC). Removing the dep would require abandoning Bun/pgdriver or forking it (no drop-in alternative Postgres driver ships with Bun). Accepted as a real runtime dependency.
- **Runtime query path: stay as-is (2026-09-07T22:39, revisit when multi-tenant runtime is implemented):** the runtime query path is not yet implemented in `apps/core`. The current state — `internal/server/handlers.go` is DB-free (probe endpoints only); `cmd/migrate/migrate.go` uses `pgdriver` (Bun) directly; `cmd/admin/admin.go` and `cmd/provision-slug/main.go` use `pgx.Connect` directly; the `internal/models` package has `pgdriver` side-effect imports for the future `NewTenantDB` and `EnsureTenantSchema` factories — is the as-built state at TKT-026 close. The Bun-vs-pgx-for-runtime decision is **deferred until the multi-tenant runtime is implemented** (TKT-049 tenant journey + TKT-052 RBAC+RLS enforcement, the first place a runtime query path that touches a tenant schema will be written). The architectural options were: (a) pure Bun with `database/sql` default pool; (b) pure `pgx` runtime (no Bun query API); (c) hybrid: Bun query API on top of `pgxpool.Pool` (Bun = API, pgx = pool management). **Adopted 2026-09-08: option (c)**. The runtime path will use Bun's query API (`NewSelect/Insert/Update/Delete/CreateTable`) backed by `pgxpool.Pool` via `sql.OpenDB` with a `pgx` connector; `pgdriver` stays for `cmd/migrate` and schema-time code (`models` package import) but is removed from the runtime server binary's link table. The `*sql.DB` pool is managed by `pgxpool`; `NewTenantDB` and `EnsureTenantSchema` continue to return `*bun.DB` clones with the `searchPathHook`, now backed by the `pgxpool`-derived `*sql.DB`. `mellium.im/sasl` is no longer loaded at runtime. **Revisit trigger (fulfilled):** the first runtime query path against a tenant schema (TKT-049 / TKT-052) will use this hybrid.
- **Implication for `mellium.im/sasl`:** real dependency for any binary that imports `apps/core/internal/models` or `cmd/migrate` because `pgdriver` is loaded for the side-effect `pg` driver registration. The dep is migration-time-only today (no runtime query path exists), so the runtime server binary's link table does not include `mellium.im/sasl`. Recorded in `docs/architecture/license-policy.md` (ISC, cleared). Acceptable.
- **Postgres driver dependency chain (TKT-026 follow-up):** `github.com/uptrace/bun/driver/pgdriver@v1.2.18` unconditionally imports `mellium.im/sasl v0.3.2` (ISC) for SCRAM-SHA-256 client auth (`proto.go:authSASL`, `proto.go:23`). Recorded in `docs/architecture/license-policy.md` (cleared, ISC). The dev Postgres uses `scram-sha-256`, so the SASL branch is taken on every connect through `pgdriver`.
- **As-built pgx + Bun split (TKT-026, pre-correction):** at TKT-026 close, the code was structurally split: `pgdriver` imported only in `cmd/migrate/migrate.go`, `internal/models/public.go`, `internal/models/tenant.go` (all migration/schema code); `pgx.Connect` in `cmd/admin/admin.go` and `cmd/provision-slug/main.go` (low-level tooling). `internal/server/handlers.go` was DB-free (probe endpoints only). This paragraph is the current state — keep as-is, revisit when the first runtime query path is being written.
- **Migration policy:** the canonical migration workflow (Go-first models, dev AutoMigrate, production `migrate up`, anti-patterns) is documented in [migration-policy.md](./migration-policy.md). All schema changes follow that policy — model structs first, autogenerated SQL second, committed together.
- Resilience: `sony/gobreaker` (circuit breaker, MIT), `cenk/backoff` (retry with exponential backoff, MIT), `golang.org/x/time/rate` (token-bucket rate limiting, BSD-3-Clause stdlib). Why: explicit failure modes; composable with stdlib `net/http`; no magic middleware. Wired: `apps/core/internal/resilience` (breaker, backoff — adopted direct deps in `apps/core/go.mod` at `gobreaker/v2 v2.4.0` / `backoff/v5 v5.0.3`; `x/time` is indirect); used by core data-path clients since 2026-09. Payments: `stripe-go` (MIT) licensed + primary-source verified 2026-11-13; adopted at TKT-156b implementation at the pinned module version + adoption commit; rows in `docs/architecture/license-policy.md`.
- Logging: **Option A (current):** `zap` (MIT) — verified in `apps/core/go.mod` v1.28.0 and used throughout `apps/core/internal/server/server.go`. **Option B (alternative):** `log/slog` (stdlib) — no extra deps, OTel-compatible. Pick `slog` only if the extra dependency must go.
- Versions: `go.mod`/`go.sum` pinned with Renovate; hard pins only where verified. Rejected: managed-database-only drivers (no self-hosted story).

### Web client (already chosen, not a runtime letter)

- Pick: `@csprng/web` on Next.js `~16.1.6` + React 19, tested by `@csprng/web-e2e` on Playwright `^1.37.0`. Why: already scaffolded and verified in repo; keeps L1 endpoint duties and consent UX in one self-hosted app.
- Versions: lockfile-pinned with Renovate; Next.js hard pin kept because verified in repo. Rejected: hosted frontend platforms (violates self-hosted constraint, drifts from mirror).

## Shared infra

### Gateway

- Pick: Caddy (self-hosted container, recommended; automatic LAN TLS unproven here — no Caddy or ingress manifests in the dev overlay yet) in front of the N gateway. Why: one binary covers TLS plus reverse proxy in the k3d/Kustomize mirror; no hosted load balancer needed.
- Versions: container digest-pinned with Renovate. **Deferred to ADR-001:** gateway placement (edge vs NestJS alone). Rejected: hosted edge/CDN gateways (violates constraint).

### Identity (OPAQUE-first, Keycloak second)

- Pick (phase 1): OPAQUE password-blind auth with core-minted JWTs (Go authority mints; short access TTL, rotating refresh with reuse detection, DPoP/mTLS-bound, opaque tenant/org claims, stable opaque `sub` from day one). Keycloak lands in phase 2 for B2 org SSO/brokering and admin console, once its self-hosted operation is established — migration triggers and strangler path live in the auth design (`docs/architecture/auth.md`, TKT-009). Why: OPAQUE keeps passwords off the server entirely (stronger than server-side hashing under zero-knowledge); core minting avoids operating an IdP before scale and complexity demand it; rpId plus issuer allowlist plus `kid` rotation are fixed now so phase 2 needs no re-keying.
- Versions: OPAQUE envelope construction deferred (no primitive pinning); JWT profile (claims, TTLs, rotation) defined in auth design; Keycloak container digest-pinned with Renovate when adopted. Rejected: server-side-only password hashing as the end state (password transits server memory); Keycloak-first day one (IdP operating cost before B2-SSO demand); hosted auth suites (user store leaves the boundary).

### RTC and media (MediaSoup + coturn)

- Pick: self-hosted MediaSoup SFU plus coturn for TURN, media never stored server-side. Why: recommended pair keeps realtime media on-prem under L1; coturn covers NAT traversal the mirror can reproduce. ADR-022 chooses the SFU and resolves Insertable Streams as the E2EE layer (SFrame deferred).
- Server stack: `mediasoup` crate 0.27.0 (ISC C++ / MIT Rust), `axum` 0.8.9 (WS), `tonic` 0.14 (gRPC), `tokio` 1.53.1, `rustls` 0.23.38, `coturn/coturn:4.18.0` (TURN). Client: `mediasoup-client` 3.21.0 (ISC), browser-native `RTCPeerConnection` + `Insertable Streams` for E2EE. All GREEN per license-policy.md.
- Versions: container digest-pinned with Renovate. Rejected: hosted video APIs (media path leaves the boundary); no hosted TURN is used.

### Data (Percona Server for PostgreSQL + pg_tde + extensions)

- Pick: Percona Server for PostgreSQL with pg_tde on LUKS/ZFS volumes. Why: pg_tde is production-ready (vanilla Postgres TDE is experimental); G services own domain data; TDE covers stolen-disk compliance while envelopes stay in [crypto-layers](./crypto-layers.md) L2.
- Extensions: **pgvector** for vector similarity search; **Apache AGE** for the relation graph. Both run inside Percona — one DB instance to operate, backup, and scale.
- **Apache AGE** chosen over Neo4j: zero new infra (runs as Postgres extension), Apache-2.0 license, per-tenant named graphs, openCypher queries, shares the same Percona instance and TDE/RLS policy.
- Versions: container digest-pinned with Renovate; extensions pinned in lockfile. **Deferred to ADR-001:** blind-index construction for searchable fields. Rejected: managed databases (no self-hosted story, violates constraint).

### Messaging (NATS + mTLS)

- Pick: self-hosted NATS with mTLS and JetStream for service traffic only, no session keys. Why: already-chosen transport; one binary covers signaling-adjacent events and domain events in the mirror.
- Versions: container digest-pinned with Renovate. Rejected: hosted queues/streams (traffic leaves the boundary); no hosted broker is used.

### Durable workflows (Temporal — chosen)

- Pick: self-hosted Temporal (server plus workers in the k3d/Kustomize mirror) for sagas with compensation (booking → payment → session → payout); NATS JetStream stays the lightweight path (reminders, slot-hold expiry, retry backoff) with no new infra. Why: most proven durable-execution system at saga scale; first-class SDKs for Go, Python, and TS plus .NET for CS ops tooling; versioning plus Web UI cut saga-debug cost. History-privacy constraint: workflow histories persist payloads, retries, and sleeps, so histories carry opaque envelopes only (never plaintext PII/session content), scoped by `kid`, with retention purge enforced — Temporal's full-payload defaults must be overridden, and the purge is proven by spike, not assumed.
- Versions: server/worker container digest-pinned with Renovate; SDK versions coordinated per-ecosystem lockfiles (Go/Python/TS/.NET); mirror profile adds Postgres (plus optional Elasticsearch for visibility). **Construction detail in ADR-002** (accepted 2026-09-06): namespaces, worker topology, versioning policy decided there; history-encryption/retention-purge proof plus the remaining ADR-002 §Deferred items still to come. Rejected: Temporal Cloud (hosted control plane violates self-hosted constraint); Restate-first (lighter but younger, thinner SDK/task-queue ecosystem); Hatchet-as-primary (simpler, less proven for payment-grade sagas); Windmill-as-saga-core (ops-script shaped; stays recommended for cron/AI pipelines); queues-only (no compensation/durability).

Per-runtime SDK mapping (all first-class and self-hosted; versions coordinated per-ecosystem lockfiles, majors aligned by the ADR-002 matrix):

- Go (`G` owns sagas): `go.temporal.io/sdk` — workflow/activity workers plus `testsuite` (testify) time-skipping unit tests plus `temporal` CLI for ops. Why: compensation executes where the data and authority live.
- Python (`P` AI steps): `temporalio` SDK (asyncio) — workers plus sandbox plus pytest time-skipping plugin for deterministic AI-step tests. Constrained to consented artifacts by the disclosure boundary.
- TypeScript (`N` gateway orchestration): `@temporalio/workflow` + `@temporalio/client` + `@temporalio/worker` + `@temporalio/testing` (time-skipping test server). Why: gateway-spawned sagas stay typed end to end.
- .NET (`CS` ops tooling): Temporal `.NET` SDK with `Microsoft.Extensions.Hosting` worker hosting plus xUnit workflow tests. Why: the only SDK covering the ops runtime; keeps runbook automation inside durable execution.
- Rust (`R` RT plane): no Temporal worker on the R path — per TKT-008 R stays on NATS JetStream for signaling (no official Rust SDK at decision time; ADR-002 covers Go/Python/TS/.NET only). `temporal-rs` exists upstream but is unadopted here; R joins sagas via G/N-facing edges only, never on the media path. Room lifecycle is a port/adapter: in-process impl for dev/test, JetStream impl for production (deferred — seam first, per TKT-207c decision log 2026-10-14).
- Shared: self-hosted Web UI plus `temporal` CLI for visibility and ops; ephemeral-server integration tests (Testcontainers-style) in the mirror profile.

### Crypto and KMS (OpenBao Transit, SOPS/age, opaque kid)

- Pick: OpenBao Transit for L2 wrap/unwrap by opaque `kid`, SOPS/age for L3 secrets, libsodium-style boxes at endpoints. Why: already-chosen mapping keeps keys non-exportable and logs to `kid` plus scope labels only; constructions stay linked, not restated.
- Versions: container digest-pinned with Renovate. **Deferred to ADR-001:** AEAD and group-ratchet constructions. Rejected: cloud KMS/HSM offerings (keys leave the boundary, violates constraint); no managed key service is used.

### Observability (OTel)

- Pick: OTel collector plus Loki/Tempo/Mimir/Grafana, all self-hosted; spans carry `kid` plus scope labels only. Why: already-chosen telemetry keeps traces on-prem; collector shape matches the mirror profile. Per ADR-006: Mimir serves the Prometheus-compatible metrics endpoint — no standalone Prometheus runs in the dev overlay.
- Versions: container digest-pinned with Renovate. Rejected: hosted APM vendors (trace data leaves the boundary); no hosted tracing is used.

### Contracts and CI (Buf/protobuf + OpenAPI, local runners)

- Pick: Buf/protobuf for service schemas plus OpenAPI for the gateway surface, breaking-change gate in CI; self-hosted runners only. Why: chosen single-source contract posture; local runners prove the self-hosted shape, not a vendor-hosted one. Wired (TKT-058, 2026-09-09): shared sources at `proto/` (`buf.yaml` v2 + `buf.lock`, packages `csprng.signal.v1` + vendored `grpc.health.v1`, ownership/versioning in `proto/README.md`); per-runtime local codegen only (signal `tonic-prost-build` via `build.rs` → `OUT_DIR`, core `buf.gen.yaml` → `internal/grpc/pb/`, gateway `buf.gen.yaml` + `ts-proto` → `src/proto/`, ai `scripts/gen-proto.sh` via `grpcio-tools` → `src/gen/`, ops `Grpc.Tools` via csproj → `obj/`); stubs gitignored, never shared back; frontend (`apps/web*`) consumes REST/OpenAPI only, never protos.
- Versions: `buf.lock` when adopted plus per-ecosystem lockfiles pinned with Renovate. Rejected: hosted builders, remote cache, off-prem artifact stores (violate local-only posture); no hosted CI is used.

### Supply-chain scanning (CycloneDX + Sigstore + Renovate)

- Pick: CycloneDX SBOMs signed with Sigstore, Renovate renewals, per-ecosystem scans (`osv-scanner`, `npm audit`, `cargo audit`, Go/Python feeds). Why: already-chosen posture from [operations](./operations.md) §5; mirrors restore without upstream.
- Versions: scanner versions lockfile-pinned with Renovate. **Deferred to ADR-001:** SBOM attach point and signature-verification gate for consented artifact pulls. Rejected: proprietary scanners requiring cloud upload (artifacts leave the boundary).

### Deployment & Infra

- **Container orchestration:** Kubernetes (k8s) or K3s for lightweight single-node edge; both Apache-2.0, self-hosted only. Why: industry standard for container orchestration; dev runs k3s via k3d, wider prod substrate undecided.
- **Local cluster:** k3d for development (k3s in Docker). Why: fast startup, multi-node simulation, built-in registry. Lens or Kubernetes Dashboard for GUI.
- **Package management:** Helm (vendoring only: `helm template` to refresh committed static manifests; never invoked in the dev loop). Why: renders complex third-party charts to reviewable YAML; dev applies Kustomize only. Refresh procedure with chart pins, images, and regen commands lives in `infrastructure/kustomize/infra/README.md`.
- **Container runtime:** Docker with Buildx for multi-platform builds. Why: builds and runs containers in the mirror profile and CI; Buildx produces linux/amd64 + arm64 images.
- **GitOps:** ArgoCD (recommended; not in the dev loop — dev deploys via Kustomize through `setup-local.sh` and Tilt). Why: declarative GitOps for Kubernetes; syncs cluster state from Git; self-hosted.
- **Config management:** Kustomize (sole deployer for dev, incl. infra) for Kubernetes-native overlays; no templating, pure patch composition. Helm (secondary) for production charts only. Why: Kustomize is kubectl-built-in, GitOps-friendly, simpler for platform-generated configs.
- **Local development:** Tilt in `fullstack` (default: watch-builds runtime images into k8s) or `infra-only` (infra in k8s, apps natively on the host via `apps/*/scripts/dev.sh`, Tilt-supervised) modes. Why: unified logs, port forwards, live update without rebuilding images; GitOps-style. `setup-local.sh` provisions the cluster plus infra overlay and hands off to Tilt — `--infra-only` selects the Tilt mode (provisioning identical either way); dev always runs through Tilt.
- **VM/image building:** Packer (recommended; no image builds in repo yet). Why: builds golden images for VMs and cloud instances; reproducible, versioned. MPL-2.0 weak copyleft — used unmodified only.
- **Object storage:** SeaweedFS (recommended, decided by ADR-010). Why: S3-compatible, Apache-2.0, self-hosted, scalable. Alternative: Garage (AGPL-3.0, waiver-needed).
- **Infrastructure as Code:** OpenTofu (recommended for prod-grade IaC; dev provisions via `setup-local.sh` plus Kustomize). Why: Linux-2-Clause license; AGPL-compatible; drop-in Terraform replacement. **Rejected:** Terraform (BSL 1.1 — same issue as Vault).
- **Web server/reverse proxy:** Caddy (recommended) or nginx (recommended; neither in the dev overlay yet — edge choice deferred with gateway placement to ADR-001). Why: Caddy handles TLS automatically; nginx for high-traffic static file serving.

### Shared vs gated

Rule: shared describes topology (one substrate, many runtimes); gated describes access (per-tenant, per-scope, per-consent enforcement). Every shared substrate below is also gated — shared never implies cross-tenant visibility.

| Infra                                                                            | Shared across                                                                        | Gated by                                                                                                                                                                       |
| -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Caddy edge (recommended)                                                         | all inbound clients and white-label domains                                          | per-tenant domain + mTLS edge policy; terminates TLS only, never inspects payload                                                                                              |
| Keycloak                                                                         | all runtimes (OIDC/RBAC)                                                             | realm per B1 platform with tenant roles via groups/attributes (per `rbac-rls.md` §2.3); short-lived tokens                                                                     |
| RTC SFU + coturn (MediaSoup chosen; ADR-022 resolves E2EE as Insertable Streams) | R signaling plus client media                                                        | per-session tokens; E2EE media stays opaque to the SFU, never stored                                                                                                           |
| Percona + pg_tde + AGE + pgvector                                                | G domain data, Temporal persistence, Keycloak backend, vector search, relation graph | schema-per-tenant (each tenant has own Postgres schema); TDE is stolen-disk cover only; AGE uses per-tenant named graphs                                                       |
| NATS + mTLS (+ JetStream)                                                        | G/N/R service traffic, scheduled delivery                                            | mTLS service identities; subject-level authorization; no session keys ever on the bus                                                                                          |
| OpenBao Transit + SOPS/age                                                       | G envelopes, platform secrets                                                        | per-`kid` exact-prefix authorization; non-exportable KEKs; dual-control ceremonies                                                                                             |
| OTel + Loki/Tempo/Mimir/Grafana                                                  | all runtimes emit telemetry                                                          | `kid` plus scope labels only — no key bytes, wrapped DEKs, blind-index values, or plaintext PII; UI access behind Keycloak RBAC                                                |
| Temporal cluster + workers                                                       | G/N/P/.NET saga workers                                                              | purpose namespaces per ADR-002 (`csprng-saga`/`-onboarding`/`-ops`/`-ai`); worker identity exact-`kid`-prefix; history purge enforced; Web UI/CLI via Keycloak RBAC plus audit |
| Buf/OpenAPI + CI runners                                                         | all runtimes (contracts)                                                             | breaking-change gate on schema diff; self-hosted runners only                                                                                                                  |
| SBOM + scanners                                                                  | all ecosystems                                                                       | signature-verification gate for consented artifact pulls (deferred detail)                                                                                                     |
