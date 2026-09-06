# ADR-006: Grafana Labs OSS observability stack

- **Status:** accepted — amended 2026-09-06 (TKT-038: Helm-free dev; chart sources vendored to Kustomize, no helm in the dev loop)
- **Tags:** backend, security, devops
- **Date:** 2026-09-06

## Context

Local development runs all infrastructure in a k3d cluster managed by Tilt. A full observability stack is required so engineers can debug traces, correlate logs with metrics, and validate OTEL pipelines without cloud dependencies.

The chosen stack is the Grafana Labs OSS bundle:

| Component | Role                            | Vendored source (TKT-038; applied via Kustomize, no helm in dev)                      |
| --------- | ------------------------------- | ------------------------------------------------------------------------------------- |
| Loki      | Log aggregation                 | `grafana/loki` 6.7.0 → `infrastructure/kustomize/infra/observability/loki.yaml`       |
| Tempo     | Distributed tracing (OTLP)      | `grafana/tempo` 1.12.0 → `infrastructure/kustomize/infra/observability/tempo.yaml`    |
| Mimir     | Metrics (Prometheus-compatible) | hand-written → `infrastructure/kustomize/infra/observability/mimir.yaml`              |
| Grafana   | Visualization                   | `grafana/grafana` 8.5.1 → `infrastructure/kustomize/infra/observability/grafana.yaml` |

Full provenance (chart versions, releases, images + digests, regen commands): `infrastructure/kustomize/infra/README.md`.

PostgreSQL uses Percona (`percona-helm-charts` pg-db + pg-operator), vendored to `infrastructure/kustomize/infra/percona/` (CRDs verbatim, operator + cluster via `helm template`); the chart repo is cloned because no public Helm repo URL serves it.

### License status

| Component | License    | Status                                                                                                                   |
| --------- | ---------- | ------------------------------------------------------------------------------------------------------------------------ |
| Loki      | Apache-2.0 | cleared                                                                                                                  |
| Tempo     | Apache-2.0 | cleared                                                                                                                  |
| Mimir     | Apache-2.0 | cleared                                                                                                                  |
| Grafana   | AGPL-3.0   | waiver TKT-015 filed; approved for unmodified upstream binaries in internal k3d dev cluster with no user-facing exposure |

## Decision

### Loki — vendored `grafana/loki` 6.7.0 (single binary, dev mode)

Image: `grafana/loki:3.0.0`

Configured in single-binary mode to minimize resource overhead. Schema uses `boltdb-shipper` with `filesystem` object store. Ingester persistence: 1 GiB. Chunk caching is enabled via the default `LTS` chunk cache backend in the `loki` chart.

```yaml
# infrastructure/kustomize/infra/observability/loki.yaml
# (vendored from grafana/loki 6.7.0, release `loki`; consumed values formerly
# at infrastructure/helm/loki-values.yaml — see infra/README.md provenance)
loki:
  config:
    schema_config:
      configs:
        - from: 2024-01-01
          store: boltdb-shipper
          object_store: filesystem
          schema: v13
    limits_config:
      reject_old_samples: true
      reject_old_samples_max_age: 168h
singleBinary:
  replicas: 1
```

Datasource URL in Grafana: `http://loki:3100`

### Tempo — vendored `grafana/tempo` 1.12.0 (single binary, dev mode)

Image: `grafana/tempo:2.5.0`

Configured in `single_binary` mode. OTLP gRPC receiver is on port 4317 (standard OTEL receiver port), which matches the core service's `OTEL_EXPORTER_OTLP_ENDPOINT` env var default (`localhost:4317`).

```yaml
# infrastructure/kustomize/infra/observability/tempo.yaml
# (vendored from grafana/tempo 1.12.0, release `tempo`; consumed values
# formerly at infrastructure/helm/tempo-values.yaml — see infra/README.md)
tempo:
  config:
    dist:
      mode: single_binary
    server:
      http_listen_port: 3100
      grpc_listen_port: 9095
    storage:
      trace:
        backend: local
        local:
          path: /var/tempo/traces
# metricsGenerator disabled (not needed in dev)
metricsGenerator:
  enabled: false
```

Datasource URL in Grafana: `http://tempo:3100`

### Mimir — hand-written single binary (no single-binary upstream chart)

Image: `grafana/mimir:2.13.0`

Configured in single-binary mode with local filesystem storage. Prometheus-compatible `/prometheus` endpoint is exposed on port 8080. Alertmanager and nginx sub-deployments are disabled for dev simplicity.

```yaml
# infrastructure/kustomize/infra/observability/mimir.yaml
# (hand-written; settings derived from the consumed
# infrastructure/helm/mimir-values.yaml — see the file header + infra/README.md)
mimir:
  structuredConfig:
    target: json
    server:
      http_listen_port: 8080
      grpc_listen_port: 9095
    common:
      storage:
        backend: local
        local:
          path: /var/mimir/data
alertmanager:
  enabled: false
nginx:
  enabled: false
gemnasium:
  enabled: false
```

Datasource URL in Grafana: `http://mimir:8080/prometheus` (POST method)

### Grafana — vendored `grafana/grafana` 8.5.1 (provisioned)

Image: `grafana/grafana:11.2.0`

Pre-provisioned with three datasources (Loki, Tempo, Mimir) and three community dashboards (gnetId 15195 logs, 15545 traces, 15101 metrics). Admin password comes from the `grafana-admin` secretGenerator (`observability/grafana-admin.env`, hash disabled) for local dev only.

Note (gnetId follow-up): dashboards are fetched at pod start by the `curlimages/curl` initContainer using the pinned gnetIds + revisions below; re-verify the pins when refreshing the vendored render (see infra/README.md).

```yaml
# infrastructure/kustomize/infra/observability/grafana.yaml
# (vendored from grafana/grafana 8.5.1, release `grafana`; consumed values
# formerly at infrastructure/helm/grafana-values.yaml — see infra/README.md)
datasources:
  datasources.yaml:
    datasources:
      - name: Loki
        type: loki
        url: http://loki:3100
        uid: loki
      - name: Tempo
        type: tempo
        url: http://tempo:3100
        uid: tempo
      - name: Mimir
        type: prometheus
        url: http://mimir:8080/prometheus
        uid: mimir
        isDefault: true
dashboards:
  csprng:
    logs: { gnetId: 15195, datasource: Loki }
    traces: { gnetId: 15545, datasource: Tempo }
    metrics: { gnetId: 15101, datasource: Mimir }
adminPassword: 'csprng-dev'
```

### Deployment — Kustomize + Tilt + k3d (no Helm in dev since TKT-038)

All four components ship as static manifests under `infrastructure/kustomize/infra/observability/` and load in both Tilt modes via a single `k8s_yaml(kustomize('infrastructure/kustomize/overlays/infra'))`. Ordering loki → tempo → mimir → grafana is `resource_deps` on the k8s resources; Grafana is exposed via a Tilt port-forward (`localhost:3030`). `setup-local.sh` applies the same overlay with `kubectl apply -k` (Percona CRDs + operator staged first behind wait gates).

## Consequences

### Positive

- **100% OSS:** no proprietary or SaaS observability dependency for local dev.
- **Vendor-neutral:** all components are Apache-2.0 or AGPL-3.0 (waived); no lock-in to Datadog, New Relic, or cloud-native toolkits.
- **OTEL-native:** Tempo accepts OTLP on 4317, matching the core service's configured exporter endpoint with zero translation.
- **Prometheus-compatible:** Mimir implements the Prometheus remote write and query APIs; core `/metrics` endpoint works without additional config.
- **Pre-provisioned datasources:** Grafana is ready to use on `tilt up -- --mode=infra` without manual datasource setup.
- **Single-binary dev mode:** all components run in single-binary mode (not microservices), keeping resource footprint low for laptop development.

### Negative

- **AGPL Grafana:** Grafana itself is AGPL-3.0. Waiver TKT-015 covers unmodified upstream binaries in internal k3d dev use. Production exposure would require a separate waiver.
- **Four-operator complexity:** Loki, Tempo, Mimir, and Grafana each have independent release cycles, upgrade paths, and operational quirks. A production upgrade requires coordinated rollouts.
- **Resource footprint:** even in single-binary dev mode, the four containers consume meaningful CPU/memory on a laptop. Mimir is the heaviest at up to 1 GiB RAM limit.
- **No HA in dev:** all components run with `replicaCount: 1`. Failures require manual pod restart via Tilt.
- **Local-only by design:** the stack is not configured for production-grade durability (no object store, no replication). It is explicitly dev-only.

## Alternatives considered

| Alternative                                     | Reason Rejected                                                                                                            |
| ----------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| Prometheus + Loki + Jaeger (all Apache-2.0)     | Jaeger lacks the Grafana Tempo UI integration quality; no single-pane-of-glass across logs/traces/metrics without Grafana. |
| Perses (Apache-2.0) replacing Grafana           | Perses does not support Tempo datasources or distributed tracing dashboards; tracing visualization is a core requirement.  |
| Cloud-native observability (Datadog, Honeycomb) | Proprietary; not OSS; requires external accounts; excluded by license-policy.md.                                           |
| Drop tracing from dev                           | Tempo is the primary OTEL integration validation tool; removing it would leave tracing entirely untested until staging.    |
| Run only Grafana + one backend                  | Logs and metrics are insufficient for correlated debugging of distributed request flows; tracing is needed end-to-end.     |

## References

- `infrastructure/kustomize/infra/observability/loki.yaml`
- `infrastructure/kustomize/infra/observability/tempo.yaml`
- `infrastructure/kustomize/infra/observability/mimir.yaml`
- `infrastructure/kustomize/infra/observability/grafana.yaml`
- `infrastructure/kustomize/infra/README.md` — provenance (chart versions, releases, images + digests, regen commands)
- `Tiltfile` — `k8s_yaml(kustomize('infrastructure/kustomize/overlays/infra'))` + loki → tempo → mimir → grafana `resource_deps`
- `apps/core/internal/config/config.go` — `OTEL_EXPORTER_OTLP_ENDPOINT` default `localhost:4317`
- `docs/tickets/TKT-015-waiver-agpl-observability.md` — AGPL waiver for Grafana/Loki/Tempo/Mimir
- `docs/architecture/license-policy.md` — license registry and waiver policy
