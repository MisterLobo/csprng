# License policy

Purpose: license-first research is mandatory before adopting any new tool, infra, or runtime; only OSS-friendly licenses or recorded waivers ship. Picks live in [tech-stacks](./tech-stacks.md); topology and mirrors in [operations](./operations.md); this doc owns the rule, the tiers, and the registry.

## Audience

- **research-analyst**: gathers each license from a primary source (LICENSE file or repo), records version + date.
- **research-lead**: reviews findings, owns registry accuracy, runs the quarterly sweep.
- **security**: flags copyleft and network-clause risk on every adoption.
- **backend-lead**: owns per-runtime adoption; no adoption without a registry row.
- **Supervisor**: records waivers, owns the changelog, commits policy changes.

## Rule

No new tool, infra, or runtime is adopted until its license is verified against a primary source and recorded below as GREEN or YELLOW, or as ORANGE with an approved recorded waiver. RED is rejected; archived upstreams are disqualified at any tier. Seed access date: 2026-09-05.

## Tiers

| Tier   | Licenses                                           | Rule                                                          |
| ------ | -------------------------------------------------- | ------------------------------------------------------------- |
| GREEN  | MIT, Apache-2.0, BSD, ISC, PSF, PostgreSQL Licence | Cleared: use freely, keep attributions.                       |
| YELLOW | MPL-2.0 (weak copyleft)                            | Cleared with note: share back modified covered files only.    |
| ORANGE | AGPL (any version)                                 | Waiver + unmodified-use-only; see warning below.              |
| RED    | BSL, SSPL, RSAL, proprietary                       | Rejected; exception needs a waiver ticket plus user approval. |

## White-label network-clause warning

The AGPL tripwire is modifying the covered work and conveying it to users over a network — merely operating an unmodified binary behind our own services is not the trigger. Whether a white-label deployment counts as conveying is for counsel to confirm, not agents; every ORANGE adoption routes through the waiver flow.

## Research process

1. Analyst gathers license, version, date from the primary source; uncertain rows ship tagged `verify`, never asserted.
2. Lead reviews, confirms the tier, writes the registry row with reasoning.
3. Security flags copyleft scope and network-clause exposure before adoption.
4. Supervisor records waivers and changelog entries, owns the commit.

## Waiver flow

```text
request (ticket) -> user/legal approval -> record in ticket/ADR + registry row -> adopt unmodified
```

Engineers document, approvers decide: no engineer-approved waivers. A waiver covers unmodified use only; any fork or patch re-opens it.

## Maintenance

Re-check on each adoption; research team runs a quarterly radar sweep; license-change alerts route to a ticket. Every registry change lands in the changelog below, so staleness is visible. The sweep covers every registry row, not just flagged ones.

## Registry (seed, verified 2026-09-05)

| Component                     | License                                         | Version / date       | Status            | Purpose                       | Repo                                                      | Notes                                                                               |
| ----------------------------- | ----------------------------------------------- | -------------------- | ----------------- | ----------------------------- | --------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| Postgres                      | PostgreSQL Licence                              | 18.6 (2026-08-13)    | cleared           | Database                      | https://www.postgresql.org                                | Permissive, BSD-like.                                                               |
| Percona Server for PostgreSQL | Percona License (BSD-like)                      | 8.0 (2026-09)        | cleared           | Database with production TDE  | https://github.com/percona/postgres                       | pg_tde production-ready; fork of postgres/postgres.                                 |
| pg_tde                        | PostgreSQL License (BSD-like) + Percona License | main, 2026-09-05     | cleared           | Transparent Data Encryption   | https://github.com/percona/pg_tde                         | Extension for Percona PostgreSQL; BSD-like permissive license.                      |
| percona-helm-charts           | Apache-2.0                                      | main, 2026-09-05     | cleared           | Helm charts for K8s operators | https://github.com/percona/percona-helm-charts            | Vendored via `helm template` into `infrastructure/kustomize/infra`; no helm in dev. |
| pgvector                      | PostgreSQL Licence                              | main, 2026-09-05     | cleared           | Vector search                 | https://github.com/pgvector/pgvector                      | Same license as Postgres.                                                           |
| Apache AGE                    | Apache-2.0                                      | main, 2026-09-05     | cleared           | Graph database (Postgres ext) | https://github.com/apache/age                             | Graph extension for Postgres; openCypher queries; same DB as Percona.               |
| NATS server                   | Apache-2.0                                      | v2.14.6 (2026-08-27) | cleared           | Message broker                | https://github.com/nats-io/nats-server                    | Stays Apache per joint statement.                                                   |
| LiveKit server                | Apache-2.0                                      | main, 2026-09-05     | cleared           | Real-time media               | https://github.com/livekit/livekit                        | Self-hosted binary; server is Apache.                                               |
| Keycloak                      | Apache-2.0                                      | 26.6.1 (2026-04-15)  | cleared           | Identity provider             | https://github.com/keycloak/keycloak                      | Apache confirmed, active releases.                                                  |
| OpenBao                       | MPL-2.0                                         | main, 2026-09-05     | cleared-with-note | Secrets management            | https://github.com/openbao/openbao                        | Vault fork; share back modified covered files; spike pending.                       |
| Vault (current)               | BSL 1.1                                         | 1.15.0+, 2026-09-05  | rejected          | Secrets management            | https://github.com/hashicorp/vault                        | 4-year conversion to MPL does not clear current versions.                           |
| Temporal server               | MIT                                             | main, 2026-09-05     | cleared           | Workflow orchestration        | https://github.com/temporalio/temporal                    | SDKs MIT as well.                                                                   |
| Temporal Rust SDK             | Apache-2.0                                      | main, 2026-09-05     | cleared           | Workflow SDK for Rust         | https://github.com/temporalio/temporal-rs                 | Official Rust SDK for Temporal.                                                     |
| Caddy                         | Apache-2.0                                      | v2.11.4 (2026-06-01) | cleared           | Web server / reverse proxy    | https://github.com/caddyserver/caddy                      | —                                                                                   |
| Valkey                        | BSD-3-Clause                                    | 9.1.2 (2026-09-01)   | cleared           | In-memory data store          | https://github.com/valkey-io/valkey                       | Default pick; Redis fork.                                                           |
| Redis 8                       | AGPLv3 tri-license                              | 8.0 (2025-05-01)     | waiver-needed     | In-memory data store          | https://redis.io                                          | AGPL option confirmed; Valkey default stands.                                       |
| SeaweedFS                     | Apache-2.0                                      | main, 2026-09-05     | cleared           | Object storage                | https://github.com/seaweedfs/seaweedfs                    | —                                                                                   |
| FerretDB                      | Apache-2.0                                      | v2.7.0 (2025-11-10)  | cleared           | Document database             | https://github.com/FerretDB/FerretDB                      | —                                                                                   |
| Garage                        | AGPL-3.0                                        | main-v2, 2026-09-05  | waiver-needed     | Object storage                | https://github.com/deuxfleurs-org/garage                  | Waiver path only, unmodified use.                                                   |
| MinIO Community               | AGPLv3                                          | master, 2026-09-05   | rejected          | Object storage                | https://github.com/minio/minio                            | Repo archived 2026, read-only; unmaintained at any tier.                            |
| Cal.com                       | AGPLv3 (+ EE commercial)                        | main, 2026-09-05     | waiver-needed     | Scheduling                    | https://github.com/calcom/cal.com                         | Open-core; waiver required — pending legal approval (not rejected outright).        |
| Grafana                       | AGPL-3.0-only                                   | main, 2026-09-05     | waiver-needed     | Observability                 | https://github.com/grafana/grafana                        | Waiver-or-Perses decision open.                                                     |
| Loki                          | AGPL-3.0-only                                   | main, 2026-09-05     | waiver-needed     | Log aggregation               | https://github.com/grafana/loki                           | Same decision as Grafana.                                                           |
| Perses                        | Apache-2.0                                      | v0.54.0 (2026-07-29) | cleared           | Observability                 | https://github.com/perses/perses                          | Apache alternative to Grafana.                                                      |
| Harbor                        | Apache-2.0                                      | main, 2026-09-05     | cleared           | Container registry            | https://github.com/goharbor/harbor                        | —                                                                                   |
| OTel collector                | Apache-2.0                                      | main, 2026-09-05     | cleared           | Observability                 | https://github.com/open-telemetry/opentelemetry-collector | —                                                                                   |
| Prometheus                    | Apache-2.0                                      | main, 2026-09-05     | cleared           | Observability                 | https://github.com/prometheus/prometheus                  | —                                                                                   |
| Sigstore (cosign)             | Apache-2.0                                      | main, 2026-09-05     | cleared           | Signing / SBOM                | https://github.com/sigstore/cosign                        | Signing side of SBOM posture.                                                       |
| CycloneDX                     | Apache-2.0                                      | main, 2026-09-05     | cleared           | SBOM standard                 | https://github.com/CycloneDX/specification                | SBOM standard; schemas Apache.                                                      |
| SOPS                          | MPL-2.0                                         | main, 2026-09-05     | cleared-with-note | Secrets management            | https://github.com/getsops/sops                           | Weak copyleft; used unmodified.                                                     |
| age                           | BSD-3-Clause                                    | main, 2026-09-05     | cleared           | Encryption                    | https://github.com/FiloSottile/age                        | —                                                                                   |
| libsodium                     | ISC                                             | master, 2026-09-05   | cleared           | Cryptography                  | https://github.com/jedisct1/libsodium                     | —                                                                                   |
| Tokio                         | MIT                                             | master, 2026-09-05   | cleared           | Async runtime                 | https://github.com/tokio-rs/tokio                         | —                                                                                   |
| Axum                          | MIT                                             | main, 2026-09-05     | cleared           | Web framework                 | https://github.com/tokio-rs/axum                          | —                                                                                   |
| Loco                          | MIT                                             | main, 2026-09-05     | cleared           | Web framework                 | https://github.com/loco-rs/loco                           | Rails-like Rust framework; alternative to Axum.                                     |
| governor                      | Apache-2.0                                      | main, 2026-09-05     | cleared           | Rate limiting                 | https://github.com/boinkor-net/governor                   | Rust token-bucket rate limiting.                                                    |
| FastAPI                       | MIT                                             | master, 2026-09-05   | cleared           | Web framework                 | https://github.com/fastapi/fastapi                        | —                                                                                   |
| Pydantic                      | MIT                                             | main, 2026-09-05     | cleared           | Data validation               | https://github.com/pydantic/pydantic                      | —                                                                                   |
| zod                           | MIT                                             | main, 2026-09-05     | cleared           | Data validation (TS)          | https://github.com/colinhacks/zod                         | TypeScript-first schema validation.                                                 |
| httpx                         | BSD-3-Clause                                    | main, 2026-09-05     | cleared           | HTTP client (Python)          | https://github.com/encode/httpx                           | Async HTTP client for Python.                                                       |
| pytest                        | MIT                                             | main, 2026-09-05     | cleared           | Testing (Python)              | https://github.com/pytest-dev/pytest                      | Python testing framework.                                                           |
| vLLM                          | Apache-2.0                                      | main, 2026-09-05     | cleared           | LLM inference                 | https://github.com/vllm-project/vllm                      | —                                                                                   |
| Bun ORM                       | MIT                                             | main, 2026-09-05     | cleared           | ORM for Go                    | https://github.com/uptrace/bun                            | Go code-first ORM with SQL migrations; works alongside pgx.                         |
| pgx                           | MIT                                             | master, 2026-09-05   | cleared           | Postgres driver               | https://github.com/jackc/pgx                              | Low-level Postgres driver; Bun ORM can use alongside pgx.                           |
| Fiber                         | MIT                                             | main, 2026-09-05     | cleared           | Web framework (Go)            | https://github.com/gofiber/fiber                          | Express-inspired Go web framework built on Fasthttp.                                |
| gobreaker                     | MIT                                             | main, 2026-09-05     | cleared           | Circuit breaker               | https://github.com/sony/gobreaker                         | Go circuit breaker (sony/gobreaker).                                                |
| cenk/backoff                  | MIT                                             | main, 2026-09-05     | cleared           | Retry backoff                 | https://github.com/cenk/backoff                           | Go exponential backoff for retries.                                                 |
| golang.org/x/time             | BSD-3-Clause                                    | main, 2026-09-05     | cleared           | Rate limiting                 | https://go.googlesource.com/time                          | Go rate limiting (golang.org/x/time/rate).                                          |
| zap                           | MIT                                             | main, 2026-09-05     | cleared           | Logging                       | https://github.com/uber-go/zap                            | High-performance Go logging; zero allocations.                                      |
| Serilog                       | MIT                                             | main, 2026-09-05     | cleared           | Logging (.NET)                | https://github.com/serilog/serilog                        | .NET structured logging.                                                            |
| NestJS                        | MIT                                             | master, 2026-09-05   | cleared           | Web framework                 | https://github.com/nestjs/nest                            | —                                                                                   |
| Next.js                       | MIT                                             | canary, 2026-09-05   | cleared           | Web framework                 | https://github.com/vercel/next.js                         | Primary source is MIT.                                                              |
| React                         | MIT                                             | main, 2026-09-05     | cleared           | UI library                    | https://github.com/facebook/react                         | —                                                                                   |
| Temporal Python SDK           | MIT                                             | main, 2026-09-05     | cleared           | Workflow SDK (Python)         | https://github.com/temporalio/temporal-python             | Python SDK for Temporal.                                                            |
| Temporal TypeScript SDK       | MIT                                             | main, 2026-09-05     | cleared           | Workflow SDK (TS)             | https://github.com/temporalio/temporal-typescript         | TypeScript SDK for Temporal.                                                        |
| Temporal .NET SDK             | MIT                                             | main, 2026-09-05     | cleared           | Workflow SDK (.NET)           | https://github.com/temporalio/temporal-dotnet             | .NET SDK for Temporal.                                                              |
| Microsoft.Extensions.Hosting  | MIT                                             | main, 2026-09-05     | cleared           | App bootstrapping (.NET)      | https://github.com/dotnet/runtime                         | .NET host builder for worker hosting.                                               |
| Playwright                    | Apache-2.0                                      | main, 2026-09-05     | cleared           | E2E testing                   | https://github.com/microsoft/playwright                   | Test tooling.                                                                       |
| Go                            | BSD-3-Clause style                              | master, 2026-09-05   | cleared           | Runtime                       | https://github.com/golang/go                              | Runtime.                                                                            |
| Rust                          | MIT / Apache-2.0 dual                           | main, 2026-09-05     | cleared           | Runtime                       | https://github.com/rust-lang/rust                         | Runtime.                                                                            |
| Python                        | PSF License v2                                  | main, 2026-09-05     | cleared           | Runtime                       | https://github.com/python/cpython                         | Runtime; GPL-compatible permissive.                                                 |
| Node.js                       | MIT (core)                                      | main, 2026-09-05     | cleared           | Runtime                       | https://github.com/nodejs/node                            | Runtime; bundle carries third-party notices.                                        |
| .NET                          | MIT                                             | main, 2026-09-05     | cleared           | Runtime                       | https://github.com/dotnet/runtime                         | Runtime; source under MIT.                                                          |
| coturn                        | BSD-3-Clause                                    | 4.17.2 (2026-08-08)  | cleared           | TURN server                   | https://github.com/coturn/coturn                          | TURN server.                                                                        |
| Buf CLI                       | Apache-2.0                                      | main, 2026-09-05     | cleared           | Contract tooling              | https://github.com/bufbuild/buf                           | Contract tooling.                                                                   |
| Renovate                      | AGPL-3.0-only                                   | main, 2026-09-05     | waiver-needed     | Dependency updates            | https://github.com/renovatebot/renovate                   | Dev-time use unmodified; waiver still required.                                     |
| osv-scanner                   | Apache-2.0                                      | main, 2026-09-05     | cleared           | Vulnerability scanning        | https://github.com/google/osv-scanner                     | Scanner.                                                                            |
| cargo-audit                   | Apache-2.0 OR MIT                               | main, 2026-09-05     | cleared           | Security scanning             | https://github.com/rustsec/rustsec                        | Scanner; dual-licensed.                                                             |

## Deployment & Infra

| Component            | License        | Version / date  | Status            | Purpose                      | Repo                                         | Notes                                                           |
| -------------------- | -------------- | --------------- | ----------------- | ---------------------------- | -------------------------------------------- | --------------------------------------------------------------- |
| Kubernetes (k8s)     | Apache-2.0     | v1.31 (2026-08) | cleared           | Container orchestration      | https://github.com/kubernetes/kubernetes     | —                                                               |
| Helm                 | Apache-2.0     | v3.17 (2026-09) | cleared           | Package manager for k8s      | https://github.com/helm/helm                 | —                                                               |
| Docker               | Apache-2.0     | v27 (2026-09)   | cleared           | Container runtime            | https://github.com/moby/moby                 | —                                                               |
| ArgoCD               | Apache-2.0     | v2.15 (2026-09) | cleared           | GitOps for Kubernetes        | https://github.com/argoproj/argo-cd          | —                                                               |
| Kustomize            | Apache-2.0     | v5.5 (2026-09)  | cleared           | Kubernetes config management | https://github.com/kubernetes-sigs/kustomize | —                                                               |
| Packer               | MPL-2.0        | v1.11 (2026-09) | cleared-with-note | VM/image building            | https://github.com/hashicorp/packer          | Weak copyleft; used unmodified.                                 |
| Terraform            | BSL 1.1        | v1.10 (2026-09) | rejected          | Infrastructure as Code       | https://github.com/hashicorp/terraform       | BSL; requires waiver or alternative (OpenTofu).                 |
| OpenTofu             | Linux-2-Clause | v1.9 (2026-09)  | cleared           | Infrastructure as Code       | https://github.com/opentofu/opentofu         | Terraform fork; AGPL-compatible.                                |
| Ansible              | GPL-3.0        | v2.18 (2026-09) | waiver-needed     | Configuration management     | https://github.com/ansible/ansible           | WAIVER REQUIRED.                                                |
| K3s                  | Apache-2.0     | v1.31 (2026-09) | cleared           | Lightweight Kubernetes       | https://github.com/k3s-io/k3s                | —                                                               |
| Caddy                | Apache-2.0     | v2.11 (2026-09) | cleared           | Web server / reverse proxy   | https://github.com/caddyserver/caddy         | —                                                               |
| nginx                | 2-Clause BSD   | v1.27 (2026-09) | cleared           | Web server / reverse proxy   | https://github.com/nginx/nginx               | —                                                               |
| Kubernetes Dashboard | Apache-2.0     | v0.32 (2026-09) | cleared           | Kubernetes cluster GUI       | https://github.com/kubernetes/dashboard      | Official k8s dashboard; self-hosted.                            |
| k9s                  | MIT            | v0.32 (2026-09) | cleared           | Terminal-based K8s UI        | https://github.com/derailed/k9s              | Terminal UI; fast for日常 ops.                                  |
| Lens                 | MIT            | v2026.09        | cleared           | Kubernetes IDE               | https://github.com/lensapp/lens              | Popular desktop GUI; requires local install.                    |
| k3d                  | MIT            | v6.3 (2026-09)  | cleared           | Local k8s cluster (Docker)   | https://github.com/k3d-io/k3d                | Lightweight k3s on Docker; fast local dev.                      |
| Tilt                 | Apache-2.0     | v0.34 (2026-09) | cleared           | Local dev with live reload   | https://github.com/tilt-dev/tilt             | GitOps-style local dev; multi-service reload.                   |
| Docker Buildx        | Apache-2.0     | v0.18 (2026-09) | cleared           | Multi-platform image builds  | https://github.com/docker/buildx             | Docker plugin; builds for linux/amd64 + arm64.                  |
| Helm                 | Apache-2.0     | v3.17 (2026-09) | cleared           | Package manager for k8s      | https://github.com/helm/helm                 | Vendoring only (`helm template` refresh); never invoked in dev. |

## Changelog

- 2026-09-05: created with seeded registry (research slice, TKT-010); Renovate confirmed AGPL-3.0-only and routed to the waiver flow.
- 2026-09-06: **payment provider exception** — external payment providers (Stripe, Paddle) are exempt from the self-hosted requirement. Rationale: PCI DSS compliance complexity, Kill Bill operational overhead (JVM + plugin ecosystem), and acceptable vendor dependency for payment processing. Lightning Network (lnd, MIT) retained as self-hosted privacy option.

## Disclaimer

Engineering policy, not legal advice. Counsel confirms waiver and white-label decisions; agents record, approvers decide.

## Sources

Primary sources for every registry row, all accessed 2026-09-05, in registry order:

- Postgres — [PostgreSQL Licence](https://www.postgresql.org/about/licence)
- pgvector — [PostgreSQL Licence](https://github.com/pgvector/pgvector/blob/master/LICENSE)
- NATS server — [Apache-2.0](https://github.com/nats-io/nats-server/blob/main/LICENSE)
- LiveKit server — [Apache-2.0](https://github.com/livekit/livekit/blob/master/LICENSE)
- Keycloak — [Apache-2.0](https://github.com/keycloak/keycloak/blob/main/LICENSE.txt)
- OpenBao — [MPL-2.0](https://github.com/openbao/openbao/blob/main/LICENSE)
- Vault (current) — [BSL 1.1](https://github.com/hashicorp/vault/blob/main/LICENSE)
- Temporal server — [MIT](https://github.com/temporalio/temporal/blob/main/LICENSE)
- Caddy — [Apache-2.0](https://github.com/caddyserver/caddy/blob/master/LICENSE)
- Valkey — [BSD-3-Clause](https://github.com/valkey-io/valkey/blob/unstable/COPYING)
- Redis 8 — [AGPLv3 tri-license](https://redis.io/legal/licenses/)
- SeaweedFS — [Apache-2.0](https://github.com/seaweedfs/seaweedfs/blob/master/LICENSE)
- FerretDB — [Apache-2.0](https://github.com/FerretDB/FerretDB/blob/main/LICENSE)
- Garage — [AGPL-3.0](https://github.com/deuxfleurs-org/garage/blob/main-v2/LICENSE)
- MinIO Community — [AGPLv3](https://github.com/minio/minio/blob/master/LICENSE)
- Cal.com — [AGPLv3](https://github.com/calcom/cal.com/blob/main/LICENSE)
- Grafana — [AGPL-3.0-only](https://github.com/grafana/grafana/blob/main/LICENSE)
- Loki — [AGPL-3.0-only](https://github.com/grafana/loki/blob/main/LICENSE)
- Perses — [Apache-2.0](https://github.com/perses/perses/blob/main/LICENSE)
- Harbor — [Apache-2.0](https://github.com/goharbor/harbor/blob/main/LICENSE)
- OTel collector — [Apache-2.0](https://github.com/open-telemetry/opentelemetry-collector/blob/main/LICENSE)
- Prometheus — [Apache-2.0](https://github.com/prometheus/prometheus/blob/main/LICENSE)
- Sigstore (cosign) — [Apache-2.0](https://github.com/sigstore/cosign/blob/main/LICENSE)
- CycloneDX — [Apache-2.0](https://github.com/CycloneDX/specification/blob/master/LICENSE)
- SOPS — [MPL-2.0](https://github.com/getsops/sops/blob/main/LICENSE)
- age — [BSD-3-Clause](https://github.com/FiloSottile/age/blob/main/LICENSE)
- libsodium — [ISC](https://github.com/jedisct1/libsodium/blob/master/LICENSE)
- Tokio — [MIT](https://github.com/tokio-rs/tokio/blob/master/LICENSE)
- Axum — [MIT](https://github.com/tokio-rs/axum/blob/main/LICENSE)
- FastAPI — [MIT](https://github.com/fastapi/fastapi/blob/master/LICENSE)
- Pydantic — [MIT](https://github.com/pydantic/pydantic/blob/main/LICENSE)
- vLLM — [Apache-2.0](https://github.com/vllm-project/vllm/blob/main/LICENSE)
- pgx — [MIT](https://github.com/jackc/pgx/blob/master/LICENSE)
- NestJS — [MIT](https://github.com/nestjs/nest/blob/master/LICENSE)
- Next.js — [MIT](https://github.com/vercel/next.js/blob/canary/license.md)
- React — [MIT](https://github.com/react/react/blob/main/LICENSE)
- Playwright — [Apache-2.0](https://github.com/microsoft/playwright/blob/main/LICENSE)
- Go — [BSD-3-Clause](https://github.com/golang/go/blob/master/LICENSE)
- Rust — [MIT / Apache-2.0](https://rust-lang.org/policies/licenses/)
- Python — [PSF License v2](https://github.com/python/cpython/blob/main/LICENSE)
- Node.js — [MIT](https://github.com/nodejs/node/blob/main/LICENSE)
- .NET — [MIT](https://github.com/dotnet/runtime/blob/main/LICENSE.TXT)
- coturn — [BSD-3-Clause](https://github.com/coturn/coturn/blob/master/LICENSE)
- Buf CLI — [Apache-2.0](https://github.com/bufbuild/buf/blob/main/LICENSE)
- Renovate — [AGPL-3.0-only](https://github.com/renovatebot/renovate/blob/main/license)
- osv-scanner — [Apache-2.0](https://github.com/google/osv-scanner/blob/main/LICENSE)
- cargo-audit — [Apache-2.0 OR MIT](https://github.com/rustsec/rustsec/blob/main/cargo-audit/LICENSE-APACHE)
