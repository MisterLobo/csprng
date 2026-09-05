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

Actors: B1 platform owner/vendor, B2 service providers, C service consumers in white-labeled multi-tenant 1-1 sessions. Layers ([crypto-layers](./crypto-layers.md) §1): L1 client-side E2EE, L2 tenant/org keys, L3 platform keys, L4 TDE.

Disclosure boundary: session content discloses only by per-artifact explicit consent of the authorized client; no standing decryption right, no break-glass. The P AI path pulls consented artifacts only.

Repo reality: `@csprng/web` (Next.js) + `@csprng/web-e2e` (Playwright) exist; CS/P/R/N/G services are target shape, so stacks below are recommendations, some already chosen.

### CS — Platform Ops (.NET 8 LTS)

- Pick: C# 12 on .NET 8 LTS for ops CLIs and runbooks shipped as versioned CLI containers; key libs Serilog plus OTel exporter. Why: LTS support window fits ops tooling; one self-hosted SDK covers CLI, scripting, and telemetry.
- Versions: lockfile-pinned (`dotnet-tools.json` + NuGet lock) with Renovate; hard pins only where verified. Rejected: PowerShell-only tooling (weak cross-platform story); hosted runbook clouds (no self-hosted story, violates constraint).

### P — AI authority (Python 3.12, FastAPI)

- Pick: Python 3.12 with FastAPI + Pydantic v2, serving self-hosted inference (vLLM) behind a worker pool; key libs OTel SDK, httpx. Why: ecosystem owns model serving; FastAPI gives typed contracts; vLLM keeps weights and prompts on-prem under the disclosure boundary.
- Versions: `uv` lockfile-pinned with Renovate; hard pins only where verified. Rejected: hosted inference APIs (data leaves the boundary, violates consented-artifacts-only); Celery-plus-Redis default (NATS already covers transport).

### R — RT control plane (Rust stable)

**Option A (current):** Tokio + Axum

- Rust stable with Tokio (async runtime) + Axum (web framework), rustls, `nats`/`async-nats` clients, self-hosted binary. Why: control-plane latency and safety guarantees; rustls keeps TLS self-hosted without OpenSSL drift; matches self-hosted SFU (MediaSoup) + NATS clients; explicit control for WebSocket/real-time connections.
- Resilience: `governor` (token-bucket rate limiting, Apache-2.0) + `backoff` (exponential backoff, MIT/Apache-2.0). Circuit breaker: custom wrapper on connection state or use `tower` middleware — no de facto standard crate; implement via state machine on `Arc<Mutex<>>`.

**Option B (alternative):** Loco (built on Axum)

- Rails-like framework with auth, routing, middleware, config built-in. Why: convention-over-configuration reduces boilerplate; batteries-included for common patterns; MIT-licensed. **Built on Axum** — if you choose Loco, Axum is still your HTTP layer underneath. Best fit for teams with Rails background who want faster DX at the cost of some abstraction.

- Versions: `Cargo.lock` pinned with Renovate; toolchain file pins stable, hard pins only where verified. Rejected: nightly-only features (breaks reproducible mirrors); hosted signaling SDKs (no self-hosted story).

### N — API gateway (Node 22 LTS, NestJS 11)

- Pick: Node 22 LTS with NestJS 11, `zod` validation, OTel SDK, self-hosted container. Why: `read.txt` names NestJS as the gateway; decorators fit contract-first OpenAPI output; runs in the compose/k3s mirror.
- Versions: `package-lock.json` pinned with Renovate; hard pins only where verified. **Deferred to ADR-001:** gateway placement (edge vs NestJS) and token shape. Rejected: hosted API gateways (violates constraint); plain Express sprawl (no contract-first structure).

### G — Data and domain (Go 1.23+)

- Pick: Go toolchain with **Fiber** (web framework) + **Bun ORM** (code-first model, SQL migrations), OpenBao and NATS clients, OTel SDK; static binaries in self-hosted images. Why: owns data, authority, business logic, payments per letter; Fiber gives Express-like ergonomics over stdlib `net/http` with high performance; Bun ORM fits Percona + pg_tde volumes with explicit envelope discipline; static binaries simplify images.
- Resilience: `sony/gobreaker` (circuit breaker, MIT), `cenk/backoff` (retry with exponential backoff, MIT), `golang.org/x/time/rate` (token-bucket rate limiting, BSD-3-Clause stdlib). Why: explicit failure modes; composable with stdlib `net/http`; no magic middleware.
- Logging: **Option A (current):** `log/slog` (stdlib) — no extra deps, OTel-compatible. **Option B (alternative):** `zap` (MIT) — ultra-fast, zero allocations, battle-tested. Pick based on performance needs.
- Versions: `go.mod`/`go.sum` pinned with Renovate; hard pins only where verified. Rejected: managed-database-only drivers (no self-hosted story).

### Web client (already chosen, not a runtime letter)

- Pick: `@csprng/web` on Next.js `~16.1.6` + React 19, tested by `@csprng/web-e2e` on Playwright `^1.37.0`. Why: already scaffolded and verified in repo; keeps L1 endpoint duties and consent UX in one self-hosted app.
- Versions: lockfile-pinned with Renovate; Next.js hard pin kept because verified in repo. Rejected: hosted frontend platforms (violates self-hosted constraint, drifts from mirror).

## Shared infra

### Gateway

- Pick: Caddy (self-hosted container, automatic LAN TLS) in front of the N gateway. Why: one binary covers TLS plus reverse proxy in the compose/k3s mirror; no hosted load balancer needed.
- Versions: container digest-pinned with Renovate. **Deferred to ADR-001:** gateway placement (edge vs NestJS alone). Rejected: hosted edge/CDN gateways (violates constraint).

### Identity (OPAQUE-first, Keycloak second)

- Pick (phase 1): OPAQUE password-blind auth with core-minted JWTs (Go authority mints; short access TTL, rotating refresh with reuse detection, DPoP/mTLS-bound, opaque tenant/org claims, stable opaque `sub` from day one). Keycloak lands in phase 2 for B2 org SSO/brokering and admin console, once its self-hosted operation is established — migration triggers and strangler path live in the auth design (`docs/architecture/auth.md`, TKT-009). Why: OPAQUE keeps passwords off the server entirely (stronger than server-side hashing under zero-knowledge); core minting avoids operating an IdP before scale and complexity demand it; rpId plus issuer allowlist plus `kid` rotation are fixed now so phase 2 needs no re-keying.
- Versions: OPAQUE envelope construction deferred (no primitive pinning); JWT profile (claims, TTLs, rotation) defined in auth design; Keycloak container digest-pinned with Renovate when adopted. Rejected: server-side-only password hashing as the end state (password transits server memory); Keycloak-first day one (IdP operating cost before B2-SSO demand); hosted auth suites (user store leaves the boundary).

### RTC and media (MediaSoup + coturn)

- Pick: self-hosted MediaSoup SFU plus coturn for TURN, media never stored server-side. Why: already-chosen pair keeps realtime media on-prem under L1; coturn covers NAT traversal the mirror can reproduce.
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

- Pick: self-hosted Temporal (server plus workers in compose/k3s) for sagas with compensation (booking → payment → session → payout); NATS JetStream stays the lightweight path (reminders, slot-hold expiry, retry backoff) with no new infra. Why: most proven durable-execution system at saga scale; first-class SDKs for Go, Python, and TS plus .NET for CS ops tooling; versioning plus Web UI cut saga-debug cost. History-privacy constraint: workflow histories persist payloads, retries, and sleeps, so histories carry opaque envelopes only (never plaintext PII/session content), scoped by `kid`, with retention purge enforced — Temporal's full-payload defaults must be overridden, and the purge is proven by spike, not assumed.
- Versions: server/worker container digest-pinned with Renovate; SDK versions coordinated per-ecosystem lockfiles (Go/Python/TS/.NET); mirror profile adds Postgres (plus optional Elasticsearch for visibility). **Deferred to a dedicated durable-execution ADR (suggested ADR-002):** namespaces, history encryption/retention-purge proof, worker topology, versioning policy. Rejected: Temporal Cloud (hosted control plane violates self-hosted constraint); Restate-first (lighter but younger, thinner SDK/task-queue ecosystem); Hatchet-as-primary (simpler, less proven for payment-grade sagas); Windmill-as-saga-core (ops-script shaped; stays recommended for cron/AI pipelines); queues-only (no compensation/durability).

Per-runtime SDK mapping (all first-class and self-hosted; versions coordinated per-ecosystem lockfiles, majors aligned by the ADR-002 matrix when it lands):

- Go (`G` owns sagas): `go.temporal.io/sdk` — workflow/activity workers plus `testsuite` (testify) time-skipping unit tests plus `temporal` CLI for ops. Why: compensation executes where the data and authority live.
- Python (`P` AI steps): `temporalio` SDK (asyncio) — workers plus sandbox plus pytest time-skipping plugin for deterministic AI-step tests. Constrained to consented artifacts by the disclosure boundary.
- TypeScript (`N` gateway orchestration): `@temporalio/workflow` + `@temporalio/client` + `@temporalio/worker` + `@temporalio/testing` (time-skipping test server). Why: gateway-spawned sagas stay typed end to end.
- .NET (`CS` ops tooling): Temporal `.NET` SDK with `Microsoft.Extensions.Hosting` worker hosting plus xUnit workflow tests. Why: the only SDK covering the ops runtime; keeps runbook automation inside durable execution.
- Rust (`R` RT plane): Temporal SDK available — `temporal-rs` (official, Apache-2.0). R can participate in sagas directly; stays on NATS JetStream for signaling; Temporal via G/N-facing edges only, never on the media path.
- Shared: self-hosted Web UI plus `temporal` CLI for visibility and ops; ephemeral-server integration tests (Testcontainers-style) in the mirror profile.

### Crypto and KMS (OpenBao Transit, SOPS/age, opaque kid)

- Pick: OpenBao Transit for L2 wrap/unwrap by opaque `kid`, SOPS/age for L3 secrets, libsodium-style boxes at endpoints. Why: already-chosen mapping keeps keys non-exportable and logs to `kid` plus scope labels only; constructions stay linked, not restated.
- Versions: container digest-pinned with Renovate. **Deferred to ADR-001:** AEAD and group-ratchet constructions. Rejected: cloud KMS/HSM offerings (keys leave the boundary, violates constraint); no managed key service is used.

### Observability (OTel)

- Pick: OTel collector plus Prometheus/Grafana/Loki, all self-hosted; spans carry `kid` plus scope labels only. Why: already-chosen telemetry keeps traces on-prem; collector shape matches the mirror profile.
- Versions: container digest-pinned with Renovate. Rejected: hosted APM vendors (trace data leaves the boundary); no hosted tracing is used.

### Contracts and CI (Buf/protobuf + OpenAPI, local runners)

- Pick: Buf/protobuf for service schemas plus OpenAPI for the gateway surface, breaking-change gate in CI; self-hosted runners only. Why: already-chosen single-source contracts; local runners prove the self-hosted shape, not a vendor-hosted one.
- Versions: `buf.lock` plus lockfiles pinned with Renovate. Rejected: hosted builders, remote cache, off-prem artifact stores (violate local-only posture); no hosted CI is used.

### Supply-chain scanning (CycloneDX + Sigstore + Renovate)

- Pick: CycloneDX SBOMs signed with Sigstore, Renovate renewals, per-ecosystem scans (`osv-scanner`, `npm audit`, `cargo audit`, Go/Python feeds). Why: already-chosen posture from [operations](./operations.md) §5; mirrors restore without upstream.
- Versions: scanner versions lockfile-pinned with Renovate. **Deferred to ADR-001:** SBOM attach point and signature-verification gate for consented artifact pulls. Rejected: proprietary scanners requiring cloud upload (artifacts leave the boundary).

### Deployment & Infra

- **Container orchestration:** Kubernetes (k8s) or K3s for lightweight single-node edge; both Apache-2.0, self-hosted only. Why: industry standard for container orchestration; k3s for resource-constrained or single-node deployments.
- **Local cluster:** k3d for development (k3s in Docker). Why: fast startup, multi-node simulation, built-in registry. Lens or Kubernetes Dashboard for GUI.
- **Package management:** Helm (secondary use only for complex third-party charts). Why: templated deployments with values override; used when Kustomize isn't sufficient.
- **Container runtime:** Docker with Buildx for multi-platform builds. Why: builds and runs containers in the mirror profile and CI; Buildx produces linux/amd64 + arm64 images.
- **GitOps:** ArgoCD. Why: declarative GitOps for Kubernetes; syncs cluster state from Git; self-hosted.
- **Config management:** Kustomize (primary) for Kubernetes-native overlays; no templating, pure patch composition. Helm (secondary) for complex third-party charts only. Why: Kustomize is kubectl-built-in, GitOps-friendly, simpler for platform-generated configs.
- **Local development:** Tilt for live reload across multiple services. Why: unified logs, port forwards, live update without rebuilding images; GitOps-style.
- **VM/image building:** Packer. Why: builds golden images for VMs and cloud instances; reproducible, versioned. MPL-2.0 weak copyleft — used unmodified only.
- **Object storage:** SeaweedFS (recommended). Why: S3-compatible, Apache-2.0, self-hosted, scalable. Alternative: Garage (AGPL-3.0, waiver-needed).
- **Infrastructure as Code:** OpenTofu (Terraform fork). Why: Linux-2-Clause license; AGPL-compatible; drop-in Terraform replacement. **Rejected:** Terraform (BSL 1.1 — same issue as Vault).
- **Web server/reverse proxy:** Caddy (recommended) or nginx. Why: Caddy handles TLS automatically; nginx for high-traffic static file serving.

### Shared vs gated

Rule: shared describes topology (one substrate, many runtimes); gated describes access (per-tenant, per-scope, per-consent enforcement). Every shared substrate below is also gated — shared never implies cross-tenant visibility.

| Infra                             | Shared across                                                                        | Gated by                                                                                                                                    |
| --------------------------------- | ------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------- |
| Caddy edge                        | all inbound clients and white-label domains                                          | per-tenant domain + mTLS edge policy; terminates TLS only, never inspects payload                                                           |
| Keycloak                          | all runtimes (OIDC/RBAC)                                                             | realm per tenant; roles; short-lived tokens                                                                                                 |
| MediaSoup + coturn                | R signaling plus client media                                                        | per-session tokens; E2EE media stays opaque to the SFU, never stored                                                                        |
| Percona + pg_tde + AGE + pgvector | G domain data, Temporal persistence, Keycloak backend, vector search, relation graph | row-level scoping per tenant/org; per-purpose schemas; TDE is stolen-disk cover only; AGE uses per-tenant named graphs                      |
| NATS + mTLS (+ JetStream)         | G/N/R service traffic, scheduled delivery                                            | mTLS service identities; subject-level authorization; no session keys ever on the bus                                                       |
| OpenBao Transit + SOPS/age        | G envelopes, platform secrets                                                        | per-`kid` exact-prefix authorization; non-exportable KEKs; dual-control ceremonies                                                          |
| OTel + Prom/Grafana/Loki          | all runtimes emit telemetry                                                          | `kid` plus scope labels only — no key bytes, wrapped DEKs, blind-index values, or plaintext PII; UI access behind Keycloak RBAC             |
| Temporal cluster + workers        | G/N/P/.NET saga workers                                                              | tenant namespaces (ADR-002 to confirm); worker identity exact-`kid`-prefix; history purge enforced; Web UI/CLI via Keycloak RBAC plus audit |
| Buf/OpenAPI + CI runners          | all runtimes (contracts)                                                             | breaking-change gate on schema diff; self-hosted runners only                                                                               |
| SBOM + scanners                   | all ecosystems                                                                       | signature-verification gate for consented artifact pulls (deferred detail)                                                                  |
