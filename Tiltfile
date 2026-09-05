# Tiltfile for local development with k3d + Tilt
# Usage:
#   tilt up -- --mode=full   # infra + runtime images deployed to k8s (default)
#   tilt up -- --mode=infra  # infra only; runtimes run natively on host
#
# Docs: https://docs.tilt.dev/
# Requires: k3d cluster (run: sudo ./infrastructure/scripts/setup-local.sh)

k3d_cluster = 'csprng'
registry = 'localhost:5000'
percona_charts = '/tmp/percona-helm-charts'

# =============================================================================
# Config flag: --mode=full (default) or --mode=infra
# =============================================================================

cfg = parse_config([
    config.define_string('mode', default='full', values=['full', 'infra']),
])

mode = cfg.get('mode', 'full')

# =============================================================================
# Cluster verification
# =============================================================================

local_resource(
    'k3d-verify',
    cmd='k3d cluster list ' + k3d_cluster + ' 2>/dev/null | grep -q ' + k3d_cluster +
        ' && echo "cluster OK" || { echo "Cluster not ready. Run: sudo ./infrastructure/scripts/setup-local.sh"; exit 1; }',
    auto_init=True,
    trigger_mode=TRIGGER_MODE_MANUAL,
)

# =============================================================================
# Helm repos
# =============================================================================

helm_repo(
    repo='nats',
    url='https://nats-io.github.io/k8s/helm/charts',
)

helm_repo(
    repo='openbao',
    url='https://openbao.github.io/openbao-helm',
)

helm_repo(
    repo='valkey',
    url='https://valkey.io/charts',
)

helm_repo(
    repo='grafana',
    url='https://grafana.github.io/helm-charts',
)

# =============================================================================
# Infra: NATS
# =============================================================================

helm_resource(
    'nats',
    chart='nats/nats',
    namespace='csprng',
    create_namespace=True,
    values='infrastructure/helm/nats-values.yaml',
    flags=['--wait', '--timeout=5m'],
)

# =============================================================================
# Infra: OpenBao
# =============================================================================

helm_resource(
    'openbao',
    chart='openbao/openbao',
    namespace='csprng',
    create_namespace=True,
    values='infrastructure/helm/openbao-values.yaml',
    flags=['--wait', '--timeout=5m'],
)

# =============================================================================
# Infra: Valkey
# =============================================================================

helm_resource(
    'valkey',
    chart='valkey/valkey',
    namespace='csprng',
    create_namespace=True,
    values='infrastructure/helm/valkey-values.yaml',
    flags=['--wait', '--timeout=5m'],
)

# =============================================================================
# Infra: Percona PostgreSQL (requires operator first)
# =============================================================================

local_resource(
    'percona-clone',
    cmd='[ -d ' + percona_charts + ' ] || git clone --depth 1 https://github.com/percona/percona-helm-charts.git ' + percona_charts,
    auto_init=False,
    trigger_mode=TRIGGER_MODE_MANUAL,
)

helm_resource(
    'pg-operator',
    chart=percona_charts + '/charts/pg-operator',
    namespace='csprng',
    create_namespace=True,
    flags=['--wait', '--timeout=5m'],
    resource_deps=['percona-clone'],
)

helm_resource(
    'postgresql',
    chart=percona_charts + '/charts/pg-db',
    namespace='csprng',
    create_namespace=True,
    values='infrastructure/helm/postgres-values.yaml',
    flags=['--wait', '--timeout=10m'],
    resource_deps=['pg-operator'],
)

# =============================================================================
# Observability stack (Loki + Tempo + Mimir + Grafana)
# =============================================================================

# Loki (log aggregation) — single binary for dev
helm_resource(
    'loki',
    chart='grafana/loki-distributed',
    namespace='csprng',
    create_namespace=False,
    values='infrastructure/helm/loki-values.yaml',
    flags=['--wait', '--timeout=5m'],
    resource_deps=['postgresql'],
)

# Tempo (distributed tracing) — single binary for dev
helm_resource(
    'tempo',
    chart='grafana/tempo-distributed',
    namespace='csprng',
    create_namespace=False,
    values='infrastructure/helm/tempo-values.yaml',
    flags=['--wait', '--timeout=5m'],
    resource_deps=['loki'],
)

# Mimir (metrics) — single binary for dev
helm_resource(
    'mimir',
    chart='grafana/mimir-distributed',
    namespace='csprng',
    create_namespace=False,
    values='infrastructure/helm/mimir-values.yaml',
    flags=['--wait', '--timeout=5m'],
    resource_deps=['tempo'],
)

# Grafana (dashboards) — provisioned with Loki/Tempo/Mimir datasources
helm_resource(
    'grafana',
    chart='grafana/grafana',
    namespace='csprng',
    create_namespace=False,
    values='infrastructure/helm/grafana-values.yaml',
    flags=['--wait', '--timeout=5m'],
    resource_deps=['mimir'],
)

# =============================================================================
# Mode: full — build runtime images and deploy to k8s
# =============================================================================

if mode == 'full':
    # gateway (NestJS) — live sync
    docker_build(
        registry + '/csprng/gateway',
        context='.',
        dockerfile='infrastructure/dockerfiles/gateway.Dockerfile',
        target='production',
        only=[
            'apps/gateway/src',
            'apps/gateway/package.json',
            'apps/gateway/tsconfig.json',
            'apps/gateway/tsconfig.app.json',
        ],
        live_update=[
            sync('apps/gateway/src', '/app/src'),
        ],
    )

    # core (Go) — rebuild image on source change
    docker_build(
        registry + '/csprng/core',
        context='.',
        dockerfile='infrastructure/dockerfiles/core.Dockerfile',
        target='development',
        only=['apps/core', 'go.mod', 'go.sum'],
    )

    # signal (Rust) — rebuild image on source change
    docker_build(
        registry + '/csprng/signal',
        context='.',
        dockerfile='infrastructure/dockerfiles/signal.Dockerfile',
        target='development',
        only=[
            'apps/signal/src',
            'apps/signal/Cargo.toml',
            'apps/signal/Cargo.lock',
        ],
    )

    # ai (Python) — live sync
    docker_build(
        registry + '/csprng/ai',
        context='.',
        dockerfile='infrastructure/dockerfiles/ai.Dockerfile',
        target='production',
        only=[
            'apps/ai/src',
            'apps/ai/pyproject.toml',
            'apps/ai/uv.lock',
        ],
        live_update=[
            sync('apps/ai/src', '/app/src'),
        ],
    )

    # ops (.NET) — rebuild image on source change
    docker_build(
        registry + '/csprng/ops',
        context='.',
        dockerfile='infrastructure/dockerfiles/ops.Dockerfile',
        target='development',
        only=['apps/ops'],
    )

    # Apply runtime kustomize with image rewrite
    k8s_yaml(kustomize(
        'infrastructure/kustomize/overlays/dev',
        image_mapping={
            'csprng/gateway': registry + '/csprng/gateway:dev',
            'csprng/core': registry + '/csprng/core:dev',
            'csprng/signal': registry + '/csprng/signal:dev',
            'csprng/ai': registry + '/csprng/ai:dev',
            'csprng/ops': registry + '/csprng/ops:dev',
        },
    ))

    # Runtime port-forwards
    k8s_resource(
        workload='dev-gateway',
        workload_name='gateway',
        port_forwards='3000',
        readiness_probe=probe(http_get='/health', port=3000, period_seconds=10),
    )

    k8s_resource(
        workload='dev-core',
        workload_name='core',
        port_forwards='8080',
        readiness_probe=probe(http_get='/health', port=8080, period_seconds=10),
    )

    k8s_resource(
        workload='dev-signal',
        workload_name='signal',
        port_forwards='8081',
        readiness_probe=probe(http_get='/health', port=8080, period_seconds=10),
    )

    k8s_resource(
        workload='dev-ai',
        workload_name='ai',
        port_forwards='8082',
        readiness_probe=probe(http_get='/health', port=8080, period_seconds=10),
    )

    k8s_resource(
        workload='dev-ops',
        workload_name='ops',
        port_forwards='8083',
        readiness_probe=probe(http_get='/health', port=8080, period_seconds=10),
    )

# =============================================================================
# Mode: infra — native app development
# =============================================================================

else:
    # Valkey (from kustomize infra overlay)
    k8s_yaml(kustomize('infrastructure/kustomize/overlays/infra'))

    # Grafana UI port-forward for observability
    k8s_resource(
        workload='dev-grafana',
        workload_name='grafana',
        port_forwards='3030',
        readiness_probe=probe(http_get='/api/health', port=80, period_seconds=10),
    )

    local_resource(
        'native-dev-info',
        cmd='''cat << \'EOF\'
=== Native dev mode (infra only) ===
Apps run on host, infra runs in k8s.

Observability (pre-configured with datasources):
  Grafana:   http://localhost:3030  (admin / csprng-dev)
  Loki:      http://loki:3100        (logs)
  Tempo:     http://tempo:3100      (traces)
  Mimir:     http://mimir:8080/prometheus  (metrics)

Port forwards (kubectl port-forward -n csprng svc/<name> <local>:<remote>):
  NATS:      nats:4222
  OpenBao:   openbao:8200
  Valkey:    valkey:6379
  Postgres:  postgresql:5432
  Grafana:   grafana:80

Env vars for native apps:
  DATABASE_URL=postgres://csprng:csprng@localhost:5432/csprng
  NATS_URL=nats://localhost:4222
  OPENBAO_ADDR=http://localhost:8200
  VALKEY_ADDR=localhost:6379

  # Telemetry (send to infra)
  OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
  OTEL_SERVICE_NAME=csprng-<app>

Run apps natively:
  gateway:  cd apps/gateway && npm run start:dev
  core:    cd apps/core && go run ./cmd/core
  signal:  cd apps/signal && cargo run
  ai:      cd apps/ai && python -m src
  ops:     cd apps/ops && dotnet run
EOF''',
        auto_init=False,
        trigger_mode=TRIGGER_MODE_MANUAL,
    )
