# ADR-006: Grafana Labs OSS observability stack

- **Status:** accepted
- **Tags:** backend, security, devops
- **Date:** 2026-09-06

## Context

Local development runs all infrastructure in a k3d cluster managed by Tilt. A full observability stack is required so engineers can debug traces, correlate logs with metrics, and validate OTEL pipelines without cloud dependencies.

The chosen stack is the Grafana Labs OSS bundle:

| Component | Role                            | Helm chart                  |
| --------- | ------------------------------- | --------------------------- |
| Loki      | Log aggregation                 | `grafana/loki-distributed`  |
| Tempo     | Distributed tracing (OTLP)      | `grafana/tempo-distributed` |
| Mimir     | Metrics (Prometheus-compatible) | `grafana/mimir-distributed` |
| Grafana   | Visualization                   | `grafana/grafana`           |

PostgreSQL uses Percona (`percona/percona-helm-charts/pg-db`). The chart is cloned from `https://github.com/percona/percona-helm-charts` because the upstream repo URL returns 404.

### License status

| Component | License    | Status                                                                                                                   |
| --------- | ---------- | ------------------------------------------------------------------------------------------------------------------------ |
| Loki      | Apache-2.0 | cleared                                                                                                                  |
| Tempo     | Apache-2.0 | cleared                                                                                                                  |
| Mimir     | Apache-2.0 | cleared                                                                                                                  |
| Grafana   | AGPL-3.0   | waiver TKT-015 filed; approved for unmodified upstream binaries in internal k3d dev cluster with no user-facing exposure |

## Decision

### Loki — `loki-distributed` (single binary, dev mode)

Image: `grafana/loki:3.0.0`

Configured in single-binary mode to minimize resource overhead. Schema uses `boltdb-shipper` with `filesystem` object store. Ingester persistence: 1 GiB. Chunk caching is enabled via the default `LTS` chunk cache backend in the `loki-distributed` chart.

```yaml
# infrastructure/helm/loki-values.yaml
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

### Tempo — `tempo-distributed` (single binary, dev mode)

Image: `grafana/tempo:2.5.0`

Configured in `single_binary` mode. OTLP gRPC receiver is on port 4317 (standard OTEL receiver port), which matches the core service's `OTEL_EXPORTER_OTLP_ENDPOINT` env var default (`localhost:4317`).

```yaml
# infrastructure/helm/tempo-values.yaml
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

### Mimir — `mimir-distributed` (single binary, dev mode)

Image: `grafana/mimir:2.13.0`

Configured in single-binary mode with local filesystem storage. Prometheus-compatible `/prometheus` endpoint is exposed on port 8080. Alertmanager and nginx sub-deployments are disabled for dev simplicity.

```yaml
# infrastructure/helm/mimir-values.yaml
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

### Grafana — `grafana` (provisioned)

Image: `grafana/grafana:11.2.0`

Pre-provisioned via Helm values with three datasources (Loki, Tempo, Mimir) and three community dashboards (gnetId 15195 logs, 15545 traces, 15101 metrics). Admin password set to `csprng-dev` for local dev only.

```yaml
# infrastructure/helm/grafana-values.yaml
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

### Deployment — Tilt + k3d

All four components are deployed as `helm_resource` entries in the Tiltfile, in dependency order: loki → tempo → mimir → grafana. The Grafana Tilt workload is named `dev-grafana` and exposed via Tilt's port-forward UI.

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

- `infrastructure/helm/loki-values.yaml`
- `infrastructure/helm/tempo-values.yaml`
- `infrastructure/helm/mimir-values.yaml`
- `infrastructure/helm/grafana-values.yaml`
- `Tiltfile` lines 132–174 — `helm_resource` definitions for loki, tempo, mimir, grafana
- `apps/core/internal/config/config.go` — `OTEL_EXPORTER_OTLP_ENDPOINT` default `localhost:4317`
- `docs/tickets/TKT-015-waiver-agpl-observability.md` — AGPL waiver for Grafana/Loki/Tempo/Mimir
- `docs/architecture/license-policy.md` — license registry and waiver policy
