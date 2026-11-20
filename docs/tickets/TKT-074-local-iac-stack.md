# Ticket: Suggest local IaC stack

- **Type:** research
- **Tags:** devops, architecture, docs
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md`

## Goal

Recommend a local Infrastructure-as-Code stack that mirrors self-hosted production topology, supports all 5 runtimes (gateway, core, signal, ai, ops) plus shared infra, and stays OSS-license compliant.

## Background / context

User opened `apps/signal/Cargo.toml` and asked to "suggest local IaC stack". Current local setup (per TKT-014, TKT-038, TKT-040, Tiltfile): k3d + k3d built-in registry + Kustomize (base + overlays/dev + overlays/infra) + vendored Helm via `helm template` + Tilt (fullstack / infra-only modes). Shared infra includes Postgres (Percona), NATS, OpenBao, Valkey, pgAdmin, Temporal, SeaweedFS, observability (Loki/Tempo/Mimir/Grafana). License-first policy applies (`docs/architecture/license-policy.md`). Related: TKT-014, TKT-033, TKT-038, TKT-040, TKT-041, TKT-055, TKT-073.

## Scope

- In scope:
  - Inventory current local IaC (k3d, Kustomize, Helm usage, Tilt, setup-local.sh, docker-bake.hcl)
  - Evaluate options for local K8s provisioning, manifest management, environment parity, secrets/TLS, state/data survival
  - License check per license-policy (GREEN/YELLOW only, or ORANGE with waiver path)
  - Recommendation with reasoning + migration impact (keep vs change)
- Out of scope / non-goals:
  - Implementing the migration (separate ticket)
  - Production Terraform/OpenTofu for cloud (separate ticket)
  - CI/CD pipeline changes

## Plan

1. DevOps slice: inventory current infra/ + Tiltfile + setup-local.sh (research-only, no code)
2. Research slice: compare IaC options (k3d/kind/k3s, Kustomize/Helm/OpenTofu/Pulumi, Tilt/Skaffold, sops/ExternalSecrets, Caddy/cert-manager) with license + source URLs
3. Architecture slice: map runtime constraints (5 runtimes, ports, health, proto contracts) to IaC requirements
4. Supervisor synthesizes recommendation, updates ticket + session, no commit of code changes

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

> Format note: one subsection per decision (D01–D17) instead of a wide
> 4-column table, so it stays readable on narrow screens. Same fields,
> same content, just wrapped.

### D01 — Ticket opened

- **Date:** 2026-09-13
- **Decision:** TKT-074 opened for local IaC suggestion.
- **Reasoning:** User asked directly; research-type, broad scope needs ticket per workflow.
- **Alternatives rejected:** N/A — new research ticket.

### D02 — Gateway needs (architect)

- **Date:** 2026-09-13 (architect)
- **Decision:** Gateway is stateless edge — HTTP 3000 (`/health` liveness+readiness, Tilt pf 3000) + gRPC 50052 insecure `Health`/`Signal` proxy; readiness stays stub-ok.
- **Reasoning:** `base/gateway.yaml` probes `/health:3000`; `main.ts` default 3001 overridden to 3000 by `gateway-config` ConfigMap; `grpc-server.ts` binds insecure `0.0.0.0:GRPC_PORT` with static SERVING + single-shot Watch. Stub readiness means IaC must NOT gate gateway on downstream probes.
- **Alternatives rejected:** Gating gateway readiness on postgres/NATS — would couple a stateless edge to infra it does not dial.

### D03 — Core is strictest consumer (architect)

- **Date:** 2026-09-13 (architect)
- **Decision:** IaC must provide all six backends with exact default envs before core reports Ready — HTTP `:8080` (`/healthz` liveness no-op + `/readyz` deep probes) + gRPC `:50051` (`grpc.health.v1` + `AuthService` + `OpaqueRecordService`).
- **Reasoning:** `server.go` wires `DefaultCheckers(cfg)` from `config.go` defaults (`DATABASE_URL sslmode=require`, `NATS_URL nats://:4222`, `OPENBAO_ADDR`, `VALKEY_ADDR :6379`, `TEMPORAL_ADDRESS :8443`, `SEAWEEDFS_MASTER :9333`, OTLP `:4317`). `health.go` dials each with real protocol (pgx connect, NATS TCP after scheme-strip, OpenBao HTTPS `/v1/sys/health`, Valkey RESP PING+AUTH, Temporal HTTPS, SeaweedFS `/cluster/status`). See `apps/core/internal/server/health.go`.
- **Alternatives rejected:** Stub `/readyz` for core like other runtimes — would hide the one runtime that verifies the whole mesh.

### D04 — Signal needs Valkey-TLS-first (architect)

- **Date:** 2026-09-13 (architect)
- **Decision:** Signal needs Valkey TLS+AUTH on 6380 mandatory, NATS JetStream, and mesh gRPC — HTTP `/healthz`+`/readyz` stub-ok + `/metrics`; gRPC sidecar (`Signal` + `OpaqueAuthService` + health + reflection, default 50051) sharing Loco shutdown.
- **Reasoning:** `Cargo.toml` pins `loco-rs worker_redis/cache_redis/redis_tls`, `async-nats jetstream`, `tonic/tonic-health/reflection`, `opaque-ke 4.0.0+argon2`. `config/development.yaml` queue/cache default to `rediss://default:valkey-dev-password@localhost:6380`. `app.rs` runs `ServerOnly` + spawns gRPC sidecar; `health.rs` is stub 200s.
- **Alternatives rejected:** (a) Plaintext-only Valkey 6379 — breaks default `rediss://` URIs and TKT-041 TLS goal. (b) Folding OPAQUE onto external HTTP — violates ADR-005 trust boundary (gRPC mesh-internal only).

### D05 — AI + ops are thin Signal proxies (architect)

- **Date:** 2026-09-13 (architect)
- **Decision:** IaC must guarantee signal gRPC dialable from both — HTTP stub `/healthz`+`/readyz`+`/metrics` (ai default 8081, ops 8082; both 8080 in-cluster; Tilt pf 8082/8083) + gRPC proxy to `SIGNAL_GRPC_URL` (ai 50053, ops 50054, 5s proxy deadline).
- **Reasoning:** `ai/config.py` + `ai/app.py` (lifespan starts `SignalProxy` then gRPC) + `ai/grpc_server.py` (insecure port, static SERVING, single-shot Watch). `ops/Config.cs` (`PORT 8082`, `GRPC_PORT 50054`) + `ops/Program.cs` (Kestrel dual HTTP/gRPC, `/healthz` JSON `{status:ok}`). Neither owns persistence.
- **Alternatives rejected:** Giving ai/ops their own DB/queue — they are stateless proxies; persistence belongs to postgres/NATS/Valkey behind core+signal.

### D06 — Cross-cutting requirements (architect)

- **Date:** 2026-09-13 (architect)
- **Decision:** Postgres-first ordering + TLS everywhere + PVCs outside Tilt + OpenBao init-once with no `resource_deps` on `openbao` by design.
- **Reasoning:** Ordering from `Tiltfile` `resource_deps` (everything gates on `postgres`; `temporal-web` on `temporal`; `tempo→mimir→grafana`) + `core/health.go` deep probes. TLS from `percona/deployment.yaml` (`ssl=on` 5432), `nats/nats.yaml` (`tls{}`, 4222), `valkey/valkey.yaml` (dual 6379 + `tls-port 6380` + AUTH), `openbao/openbao.yaml` (HTTPS 8200, liveness `sealedcode=200` vs readiness `sealedcode=503`). Survival from `data/kustomization.yaml` (8 PVCs) + Tiltfile TKT-071 warning; OpenBao deadlock rationale quoted in Tiltfile comments.
- **Alternatives rejected:** (a) `resource_deps` on `openbao` — deadlocks (sealed→503→never Ready→token job never runs→never unseals). (b) PVCs inside Tilt overlays — wiped on `tilt down`. (c) Plaintext infra ports — contradicts ADR-001/ADR-003 + TKT-041.

### D07 — Minimal IaC contract (architect)

- **Date:** 2026-09-13 (architect)
- **Decision:** Deterministic boot requires: postgres, NATS+JetStream, Valkey dual-port+AUTH+TLS, OpenBao sealed-aware HTTPS+init-once, Temporal 7233 (+web 8088/8443, schema+namespace jobs), SeaweedFS S3 8333 + master 9333 (3 PVCs), OTLP 4317 hooks, dual-protocol Services per runtime, repo-root `proto/` (TKT-058) visible to all build contexts, per-tenant primitives (Temporal namespace, pg schema, OpenBao path, Valkey prefix, NATS subject per ADR-011).
- **Reasoning:** Each item is the intersection of the five runtimes' dials — remove any one and a `/readyz` or gRPC proxy fails deterministically. Prod==local parity (TKT-005, ADR-002/006/010) forces same names/ports so `infra-only` and `fullstack` share one contract.
- **Alternatives rejected:** "Core-only" minimal set (postgres+NATS+Valkey) — starves Temporal namespaces (ADR-011), SeaweedFS writes (ADR-010), OPAQUE mesh (TKT-070/ADR-005).

### D08 — Keep k3d (research)

- **Date:** 2026-09-13
- **Decision:** Keep k3d as local provisioner; colima only as optional Docker provider on Apple Silicon.
- **Reasoning:** k3d (MIT) already wired (setup-local.sh, built-in registry, Tilt) and k3s-based = prod parity. kind needs manual registry scripting and is kubeadm- not k3s-based; bare k3s/minikube add VM/driver toil on macOS.
- **Alternatives rejected:** kind (weaker k3s parity); bare k3s/minikube (toil); colima now (pilot only if Docker Desktop bites).

### D09 — Keep Kustomize + vendored Helm (research)

- **Date:** 2026-09-13
- **Decision:** Keep Kustomize + `helm template` vendoring; reject OpenTofu/Pulumi for local manifests; ytt/kapp pilot-only.
- **Reasoning:** Kustomize base+overlays already model dev/infra with no template engine; `helm template` reuses upstream charts without in-dev Helm. OpenTofu/Pulumi add state backends for a problem kubectl already solves locally (cloud use = separate ticket).
- **Alternatives rejected:** OpenTofu/Pulumi (wrong layer locally); ytt/kapp (third dialect, gain not proven).

### D10 — Keep Tilt (research)

- **Date:** 2026-09-13
- **Decision:** Keep Tilt two-mode dev loop; compose stays fallback only.
- **Reasoning:** Tilt already drives fullstack + infra-only with live reload across 5 polyglot runtimes. Skaffold/DevSpace re-platform the loop for no proven gain; compose lacks k8s parity.
- **Alternatives rejected:** Skaffold, DevSpace (re-platform cost); promoting compose (parity loss).

### D11 — Keep openssl script + sops (research)

- **Date:** 2026-09-13
- **Decision:** Keep `generate-certs.sh` + sops/age; pilot ESO→OpenBao; mkcert host-edge only.
- **Reasoning:** Script covers all 6 TLS services incl. mTLS + k8s secrets with zero controllers; sops (MPL-2.0) + age already cleared. ESO matches prod secret path but adds operator + recent CVEs to patch-check; mkcert solves browser trust, not in-cluster TLS.
- **Alternatives rejected:** cert-manager self-signed (controller overhead for dev-only certs).

### D12 — Keep k3d registry (research)

- **Date:** 2026-09-13
- **Decision:** Keep k3d built-in registry; Zot pilot-only.
- **Reasoning:** Built-in registry is zero-config and wired into Tilt/setup-local; Zot's OCI/signing features exceed local-loop needs.
- **Alternatives rejected:** Standalone docker registry (manual rewiring, no gain); Zot now (overkill).

### D13 — Current stack inventoried (devops-lead)

- **Date:** 2026-09-13 (devops-lead)
- **Decision:** Inventoried per layer from file reads only (no cluster inspection).
- **Reasoning:** Cluster k3d+registry via setup-local.sh steps 1–2; Kustomize Helm-free (`base` + `overlays/dev` + `overlays/infra` + `infra/` + `infra/observability` + `data/`); charts vendored via `helm template` (README provenance, `helm/*-values.yaml` as regen inputs); Tilt fullstack/infra-only with postgres-gated deps + port-forwards; images via Tilt `docker_build` + `docker-bake.hcl` (5 runtimes, amd64+arm64); secrets via dev-CA script → k8s Secrets + gitignored `infrastructure/certs/`; PVCs applied by setup-local.sh outside Tilt.
- **Alternatives rejected:** Live cluster inspection — sudo-gated per TKT-014 pattern; task mandates file reads only.

### D14 — Works vs pain (devops-lead)

- **Date:** 2026-09-13 (devops-lead)
- **Decision:** Classified works vs pain from ticket history.
- **Reasoning:** Works: helm-free loop (TKT-038, zero helm invocations), Helm-adopt fix (TKT-040 `labels/includeSelectors:false` + `--force`), PVC survival outside Tilt (TKT-071, 8 PVCs), OpenBao prod-mode init-once (TKT-073 supersedes TKT-072). Pain: TLS incomplete/opt-in (TKT-041 in-progress), SeaweedFS emptyDir→PVC churn (TKT-055 vs TKT-071), observability ephemeral by design, sudo-gated proofs deferred.
- **Alternatives rejected:** Treating TKT-072 dev-mode as current (superseded by TKT-073); asserting live-proven survival (user-verified follow-ups pending).

### D15 — Replacement constraints (devops-lead)

- **Date:** 2026-09-13 (devops-lead)
- **Decision:** Any replacement must keep k3d/Kustomize/Tilt parity, 5-runtime + shared-infra coverage, tilt-down survival invariant, manual OpenBao token delivery, and OSS GREEN/YELLOW-only rule.
- **Reasoning:** Pinned by `tech-stacks.md` Deployment & Infra, `read.txt` self-hosted mirror constraint, and `license-policy.md` (ORANGE needs waiver; RED rejected — Grafana/Loki AGPL rows already waiver-tracked).
- **Alternatives rejected:** License-unchecked or parity-breaking swaps.

### D16 — Supervisor recommendation

- **Date:** 2026-09-13 (supervisor synthesis)
- **Decision:** RECOMMENDATION — keep k3d + Kustomize/Helm-vendored + Tilt + openssl/sops + k3d registry; pilot colima (macOS Docker provider) + ESO→OpenBao; compose fallback only.
- **Reasoning:** Current stack already satisfies the minimal contract (postgres-first ordering, dual HTTP+gRPC services, TLS secrets, PVCs outside Tilt, OTLP hooks) with zero migration cost. Research found no GREEN/YELLOW alternative beating incumbents on parity (kind/minikube/k3s add toil, OpenTofu/Pulumi wrong layer, Skaffold/DevSpace re-platform cost, cert-manager overkill, Zot overkill). Pilots isolated to host-edge (colima) and prod-secret-path (ESO, pending CVE patch-check).
- **Alternatives rejected:** Full re-platform to kind/Skaffold/Pulumi/cert-manager now — parity loss + toil, no license or capability win.

### D17 — License gate (supervisor)

- **Date:** 2026-09-13 (supervisor)
- **Decision:** License-first gate passed, no waiver needed.
- **Reasoning:** All kept tools GREEN/Apache-2.0/MIT/BSD/MPL-2.0 per analyst primary sources (k3d MIT, Kustomize/Helm/Tilt/Skaffold/DevSpace/compose Apache-2.0, sops MPL-2.0, age BSD-3, OpenBao MPL-2.0, colima MIT, Zot Apache-2.0). No RED/BSL/SSPL. ORANGE observability (Grafana/Loki AGPL) out of scope, covered by TKT-015 waiver track. OpenTofu row discrepancy flagged for research-lead sweep.
- **Alternatives rejected:** Proceeding without waiver ticket (no ORANGE/RED adoption in this recommendation).

## Acceptance criteria

- [x] Current stack inventoried with file references
- [x] ≥2 IaC options compared with licenses + source URLs
- [x] Recommendation states keep vs change per layer with reasoning
- [x] License-first check recorded (no RED/BSL/SSPL without waiver ticket)

## Verification

- Research-only: no `go vet` / test gate; verify by file reads + `date --iso-8601=seconds` for session stamp
- Evidence: subagent returns cited below
- Supervisor (2026-09-13): `date --iso-8601=seconds` → 2026-09-13T20:36:24+08:00; `ls infrastructure/` → certs/docker-bake.hcl/dockerfiles/helm/kustomize/scripts; `ls docs/sessions/` → 2026-09-13.md exists (append mode); ticket Decision log has 3 devops-lead + 7 architect + research-analyst rows; ACs all checked; no code changes so no commit SHAs (research ticket).
- Net recommendation: keep k3d + Kustomize (+ `helm template` vendoring) + Tilt (fullstack/infra-only) + generate-certs.sh/sops + k3d registry; pilot colima as macOS Docker provider + ESO→OpenBao (pending CVE check); compose as fallback only.

## Risks / open questions

- Sudo-gated cluster verification deferred (per TKT-014 pattern)
- Apple Silicon emulation for Docker builds
- PVC data survival across `tilt down` (TKT-071)
- OpenBao init-once / seal behavior (TKT-072)
