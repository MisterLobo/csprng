# Ticket: Local infra and cluster setup

- **Type:** feature
- **Tags:** devops, infrastructure
- **Status:** draft
- **Responsible agent:** supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Set up a local development cluster (K3s or minikube) with all platform services containerized and deployable via Kustomize. The local environment mirrors the self-hosted production topology defined in `docs/architecture/single-tenant-deployment.md`.

## Background / context

The platform targets self-hosted deployment (per `read.txt` constraint: OSS, self-hosted, local prod mirrors real behavior). Before writing Helm charts or Terraform/OpenTofu configs, we need a working local cluster that:

- Runs all 5 runtimes (gateway, core, signal, ai, ops)
- Runs shared infra (Postgres 16, NATS, OpenBao, OTel Collector, Prometheus, Loki, Jaeger)
- Uses Kustomize as primary deployment tool
- Is usable by every developer on the team

## Scope

### In scope:

- [ ] Choose local K8s distro (K3s or minikube)
- [ ] Set up local cluster (single-node)
- [ ] Dockerfiles for each runtime (gateway, core, signal, ai, ops)
- [ ] Kustomize base + overlays (dev, staging)
- [ ] Local container registry (docker.io or ghcr.io equivalent)
- [ ] Shared infra via Helm charts (Postgres, NATS, OpenBao)
- [ ] Verify all runtimes start and health-check

### Out of scope / non-goals:

- [ ] Production Helm charts (separate ticket)
- [ ] Terraform/OpenTofu for cloud (separate ticket)
- [ ] CI/CD pipelines (separate ticket)
- [ ] TLS certificates (deferred to ADR-001 or Caddy setup)

## Plan

1. Research and choose local K8s distro (K3s vs minikube vs kind)
2. Scaffold Dockerfiles for each runtime
3. Create Kustomize base overlay structure
4. Add shared infra via Helm (bitnami Postgres, NATS, OpenBao)
5. Wire up OTel Collector, Prometheus, Loki, Jaeger
6. Verify with `kubectl get pods` all green
7. Document developer setup in `README.md` or `docs/developer-setup.md`

## Decision log

| Date       | Decision | Reasoning | Alternatives rejected |
| ---------- | -------- | --------- | --------------------- |
| 2026-09-06 | ...      | ...       | ...                   |

## Acceptance criteria

- [ ] `kubectl get pods` shows all infra + runtime pods Running
- [ ] Each runtime Dockerfile builds successfully
- [ ] `kustomize build` produces valid manifests for dev overlay
- [ ] `curl localhost:<port>/health` returns 200 for each runtime
- [ ] Developer can run `./scripts/setup-local.sh` and have a working cluster

## Risks / open questions

- Docker build on Apple Silicon (M-series) — may need `--platform linux/amd64` emulation
- NATS JetStream persistence on local K3s (PVC required)
- OpenBao sidecar pattern on K3s (Agent vs Sidecar injector)
- Apple Silicon host for local k8s (colima, minikube, or k3d)
