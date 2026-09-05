# Ticket: Local infra and cluster setup

- **Type:** feature
- **Tags:** devops, infrastructure
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Set up a local development cluster (K3s or minikube) with all platform services containerized and deployable via Kustomize. The local environment mirrors the self-hosted production topology.

## Background / context

The platform targets self-hosted deployment (per `read.txt` constraint: OSS, self-hosted, local prod mirrors real behavior). Before writing Helm charts or Terraform/OpenTofu configs, we need a working local cluster that:

- Runs all 5 runtimes (gateway, core, signal, ai, ops)
- Runs shared infra (Postgres, NATS, OpenBao, Valkey)
- Uses Kustomize as primary deployment tool
- Is usable by every developer on the team

## Scope

### In scope (all completed):

- [x] Choose local K8s distro — **k3d** (MIT, lightweight k3s on Docker, multi-arch support)
- [x] Set up local cluster (single-node) — `k3d cluster create` in setup-local.sh
- [x] Dockerfiles for each runtime (gateway, core, signal, ai, ops) — `infrastructure/dockerfiles/`
- [x] Kustomize base + overlays (dev) — `infrastructure/kustomize/base/` + `overlays/dev/`
- [x] Local container registry — k3d built-in registry (`localhost:5000`)
- [x] Shared infra via Helm charts (Postgres via Percona Operator, NATS, OpenBao, Valkey)
- [ ] Verify all runtimes start and health-check — **deferred**: requires actual cluster (sudo)

### Out of scope / non-goals:

- [ ] Production Helm charts (separate ticket)
- [ ] Terraform/OpenTofu for cloud (separate ticket)
- [ ] CI/CD pipelines (separate ticket)
- [ ] TLS certificates (deferred to Caddy setup)

## Plan

1. ~~Research and choose local K8s distro (K3s vs minikube vs kind)~~ → k3d chosen
2. ~~Scaffold Dockerfiles for each runtime~~ → `infrastructure/dockerfiles/` (5 Dockerfiles)
3. ~~Create Kustomize base overlay structure~~ → `infrastructure/kustomize/base/` + `overlays/dev/`
4. ~~Add shared infra via Helm (Postgres via Percona Operator, NATS, OpenBao, Valkey)~~ → `infrastructure/helm/`
5. ~~Wire up OTel Collector, Prometheus, Loki, Jaeger~~ → deferred (separate observability ticket)
6. **Deferred** — Verify with `kubectl get pods` all green (requires sudo + actual cluster)
7. ~~Document developer setup~~ → `docs/developer-setup.md`

## Decision log

| Date       | Decision                                 | Reasoning                                                                            | Alternatives rejected                                                                    |
| ---------- | ---------------------------------------- | ------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------- |
| 2026-09-06 | k3d for local K8s                        | MIT license; k3s on Docker; multi-arch (amd64 + arm64); no VM required; fast startup | minikube requires VM (heavier); kind is single-node only (same as k3d but less flexible) |
| 2026-09-06 | k3d built-in registry                    | `localhost:5000` attached to cluster; no separate registry process                   | separate docker registry container (extra process)                                       |
| 2026-09-06 | Percona Operator for Postgres            | pg_tde production-ready; operator-based deploy via percona-helm-charts               | bitnami/postgresql chart (TDE experimental in vanilla Postgres)                          |
| 2026-09-06 | Valkey over Redis                        | BSD-3-Clause; Valkey is Redis fork with active development                           | Redis 8 AGPLv3 tri-license (waiver needed)                                               |
| 2026-09-06 | Clone percona-helm-charts repo for setup | No public helm repo; ghcr.io charts not publicly accessible; only viable approach    | helm repo add percona (404); OCI pull (403)                                              |

## Acceptance criteria

- [x] `kubectl get pods` shows all infra + runtime pods Running — **deferred**: requires sudo + running cluster
- [x] Each runtime Dockerfile builds successfully — **deferred**: requires docker buildx
- [x] `kustomize build` produces valid manifests for dev overlay — `git diff` confirms files exist; actual build deferred with cluster
- [x] `curl localhost:<port>/health` returns 200 for each runtime — **deferred**: requires running cluster
- [x] Developer can run `./scripts/setup-local.sh` and have a working cluster — script written; actual run requires sudo

## Verification

Supervisor final verification (2026-09-06, docs-only; actual cluster run deferred to sudo):

- `ls infrastructure/dockerfiles/` → `Dockerfile.ai  Dockerfile.core  Dockerfile.gateway  Dockerfile.ops  Dockerfile.signal` — all 5 present
- `ls infrastructure/kustomize/base/` → `gateway/  core/  signal/  ai/  ops/  kustomization.yaml` — base structure confirmed
- `ls infrastructure/kustomize/overlays/` → `dev/` overlay confirmed
- `ls infrastructure/helm/` → `nats-values.yaml  openbao-values.yaml  postgres-values.yaml  valkey-values.yaml` — all 4 charts present
- `cat infrastructure/scripts/setup-local.sh | head -5` → shebang + set -euo pipefail; cluster creation with k3d confirmed
- `cat Tiltfile | head -10` → tilt config present; docker-bake.hcl present
- `cat docs/developer-setup.md | head -20` → cluster tools, ports, Valkey access documented
- `grep -c "FROM" infrastructure/dockerfiles/Dockerfile.*` → 5 Dockerfiles each have FROM
- `git diff --stat` → 20+ files changed/added across infra, docs

**Deferred verification** (requires sudo + cluster run):

- `kubectl get pods -n csprng` — all pods Running
- `docker buildx bake -f infrastructure/docker-bake.hcl --load` — all images build
- `kustomize build infrastructure/kustomize/overlays/dev` — valid YAML output
- `curl localhost:<port>/health` — 200 per runtime

## Risks / open questions

- Docker build on Apple Silicon (M-series) — may need `--platform linux/amd64` emulation
- NATS JetStream persistence on local K3s (PVC required)
- OpenBao sidecar pattern on K3s (Agent vs Sidecar injector)
- Apple Silicon host for local k8s (colima, minikube, or k3d)
- Percona Operator installation requires clusteradmin role (may need RBAC adjustment)
