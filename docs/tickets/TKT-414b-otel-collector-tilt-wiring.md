<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Deploy OTEL Collector and retarget Tilt's 4317 endpoint

- **Type:** feature
- **Priority:** P1
- **Tags:** devops, dx, backend
- **Status:** draft
- **Responsible agent:** devops-deploy (implementer accountable for the next action; blocked until ADR-006a is accepted)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; devops-deploy (implementer, pending); devops-qa (testing + QA gates, pending); devops-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

An OTEL Collector runs under Tilt and becomes the single OTLP endpoint on `4317`: OTLP traces are forwarded to Tempo and OTLP logs to Loki, so Core's records (TKT-414a) are visible in Grafana. The host port number and Grafana endpoint stay byte-identical; native-dev file logging is unchanged; deployed-cluster manifests are untouched. Blocked on [ADR-006a](../../docs/adr/ADR-006a-otel-collector-at-4317.md) reaching `accepted`.

## Requirements

- **R1 — Collector Deployment.** Add `infrastructure/kustomize/base/otel-collector.yaml` with a Deployment + Service named `otel-collector` in the namespace used by `base/kustomization.yaml`, consuming the existing `otel-collector-config` ConfigMap. Supersedes: none.
- **R2 — Pipelines.** Edit `base/otel-collector-config.yaml`: OTLP gRPC `0.0.0.0:4317` receiver; traces exporter `otlp/tempo` at `tempo:4317` (insecure dev), logs exporter `loki` at `http://loki:3100/loki/api/v1/push`; drop or explicitly justify the orphan `jaeger` and `prometheus` exporters. No new port. Supersedes: none.
- **R3 — Tilt retarget.** Move the `4317` host port-forward from `tempo` to `otel-collector`; keep Grafana `port_forwards='3030:3000'` and Tempo's resource entry intact. Supersedes: none.
- **R4 — No new substrate.** No PVC, credential, license row (OTel collector is already `cleared` in `license-policy.md`), host port other than 4317, or deployed-cluster change. Supersedes: none.
- **R5 — Hermetic proof.** Agents run text bars and `kubectl kustomize` renders only; no `tilt up`, `kubectl apply`, `setup-local.sh` or service start. Supersedes: none.
- **R6 — A-floor review.** A non-author devops-lead grades the delivered config (seven criteria, `A` floor) with per-criterion findings in `## Audit`. Supersedes: none.

## Background / context

`base/otel-collector-config.yaml` already declares OTLP receivers on 4317/4318 and a `logs → loki` pipeline, but is only a ConfigMap (`base/kustomization.yaml:38-40`) — no Deployment mounts it. Its traces pipeline still targets `jaeger:14250`, which is not deployed. ADR-006:66/:168 pins Tempo as the zero-translation OTLP receiver at 4317; ADR-006a supersedes that by reference. TKT-413 exposed `localhost:4317` as Tempo's port-forward; this ticket retargets it to the Collector while preserving the host number Core already uses.

## Scope

- In scope:
  - New `infrastructure/kustomize/base/otel-collector.yaml` and its entry in `base/kustomization.yaml`.
  - `base/otel-collector-config.yaml` pipeline/exporter edits.
  - `Tiltfile` — move the `4317` forward to `otel-collector`; add normal resource dependencies if needed.
  - `docs/architecture/ports.md` — `4317` note now names the Collector forwarding traces to Tempo and logs to Loki; no new row.
  - This ticket and its index row.
- Out of scope: Core code (TKT-414a), observability manifests under `infra/observability` (TKT-413), Grafana `3030`, deployed cluster, new credentials/PVCs, live verification by agents.
- Interface boundaries:
  - TKT-414a owns Core's log exporter; this ticket owns the receiver it targets.
  - TKT-413 owns Loki/Grafana/Tempo components and the shared-infra Kustomize directory; this ticket adds a workload under `base/` and retargets only the 4317 forward.
  - ADR-006a owns the topology; implementation starts only after acceptance.

## Implementation details

- Collector image is a released `otel/opentelemetry-collector-contrib` tag with a recorded sha256 digest (no `:latest`); Apache-2.0 is already `cleared` in `docs/architecture/license-policy.md`, so no license row is added.
- `otel-collector.yaml` mounts the `otel-collector-config` ConfigMap at `/etc/otelcol-contrib/config.yaml`, exposes container ports 4317 (gRPC) and 4318 (HTTP) with a Service `otel-collector`, and sets no sensitive env vars.
- `base/otel-collector-config.yaml` keeps `otlp` receivers; traces exporter becomes `otlp/tempo: endpoint: tempo:4317, tls: insecure: true`; logs exporter stays `loki: endpoint: http://loki:3100/loki/api/v1/push`; metrics exporter may be removed with a decision-log row stating Mimir has no installed MeterProvider today.
- `Tiltfile`: delete `port_forwards='4317'` from the `tempo` `k8s_resource` and add a shared `k8s_resource(workload='otel-collector', port_forwards='4317', resource_deps=['tempo','loki'])`. The Grafana stanza (`3030:3000`) is untouched.
- `ports.md`: the 4317 row's Purpose becomes "OTLP gRPC ingest — Collector → Tempo (traces) and Loki (logs)"; Notes keeps `OTEL_EXPORTER_OTLP_ENDPOINT`.

## Prerequisites

- WHAT infra: none for the lane; read-only `kubectl kustomize` renders and text greps.
- WHO provisions it: not applicable.
- STOP LINE: if `kubectl` is missing, record exact missing path and use text bars only; never install or improvise a cluster. No agent runs `tilt up`, `kubectl apply` or `setup-local.sh`.

## Plan

1. devops-deploy: land the manifest, config, Tilt and ports edits in one scoped commit after ADR-006a is accepted.
2. devops-qa: run all AC bars, paste outputs; run doc-integrity gate.
3. QA gate: `A`-floor review by devops-lead with per-criterion findings in `## Audit`.
4. Lead close-out: tick ACs from evidence, file SHAs, flip `Status` in same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Collector replaces Tempo as the 4317 receiver; traces forwarded to Tempo. | User ruling; one endpoint for traces and logs, matching Core's existing env default. | Tempo direct (rejected: no log consumer); new host port for logs (rejected: user wants 4317). |
| 2026-11-28 | Drop the jaeger exporter and justify dropping metrics. | No jaeger deployment exists; no MeterProvider is installed in Core today (metrics.go records it), so an exporter to Mimir would carry no data. | Keeping jaeger (rejected: unreachable sink); deploying Prometheus/Jaeger (rejected: new components out of scope). |

## Acceptance criteria

- [ ] **AC1 — ADR gate. (R1)** Pass bar: `grep -Fq 'Status: accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Render includes Collector. (R1)** Pass bar: `kubectl kustomize infrastructure/kustomize/base > tmp/tkt414b-base.yaml && grep -qxF '  name: otel-collector' tmp/tkt414b-base.yaml && grep -c '^kind: Deployment$' tmp/tkt414b-base.yaml | grep -qv '^0$' && echo OK` → exit `0`, output `OK`.
- [ ] **AC3 — Pipelines correct. (R2)** Pass bar: `grep -Fq 'endpoint: 0.0.0.0:4317' infrastructure/kustomize/base/otel-collector-config.yaml && grep -Fq 'endpoint: tempo:4317' infrastructure/kustomize/base/otel-collector-config.yaml && grep -Fq 'http://loki:3100/loki/api/v1/push' infrastructure/kustomize/base/otel-collector-config.yaml && ! grep -Fq 'jaeger:14250' infrastructure/kustomize/base/otel-collector-config.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Tilt retarget only. (R3/R4)** Pass bar: `grep -Fq "workload='otel-collector'" Tiltfile && grep -Fq "port_forwards='4317'" Tiltfile && grep -Fq "port_forwards='3030:3000'" Tiltfile && grep -Fq "resource_deps=['loki']" Tiltfile && echo OK` → exit `0`, output `OK`, plus `grep -Fq 'OTLP gRPC ingest' docs/architecture/ports.md`.
- [ ] **AC5 — No new substrate. (R4)** Pass bar: `git diff --name-only 2ddf13fd..HEAD | grep -E '^(infrastructure/kustomize/data/|infrastructure/kustomize/infra/observability/)' | grep -q . && exit 1 || echo OK` → exit `0`, output `OK` (scoped to this ticket's `Refs:` commits at close).
- [ ] **AC6 — No live action. (R5)** Pass bar: `grep -Fq 'NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.' docs/tickets/TKT-414b-otel-collector-tilt-wiring.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC7 — Doc integrity + review. (R6)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`, and `## Audit` carries a devops-lead `grade A` row with ≥7 per-criterion findings.

## Files touched (TKT-414b)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `infrastructure/kustomize/base/otel-collector.yaml` | new Deployment + Service | pending |
| `infrastructure/kustomize/base/kustomization.yaml` | add resource | pending |
| `infrastructure/kustomize/base/otel-collector-config.yaml` | pipeline/exporter edits | pending |
| `Tiltfile` | retarget 4317 forward | pending |
| `docs/architecture/ports.md` | 4317 note | pending |
| `docs/tickets/TKT-414b-otel-collector-tilt-wiring.md` | close evidence | pending |

## Risks / open questions

- **ADR-006a is a hard gate.** No implementation before user acceptance.
- **One endpoint, two sinks.** If the Collector misroutes, both traces and logs are affected; the A-floor review must check dependency order and fail-closed config.
- **Shared tree.** Stage only listed paths; foreign hunks belong to other lanes.

## Verification

_To be filled by devops-qa._

NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.

## Audit

_To be filled by devops-lead at close with `grade A` and per-criterion findings._
