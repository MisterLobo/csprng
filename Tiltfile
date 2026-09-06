# Tiltfile for local development with k3d + Tilt
# Usage:
#   tilt up -- --mode=fullstack   # watch-build images into k8s (default)
#   tilt up -- --mode=infra-only  # Tilt-managed infra in k8s, apps natively on host
#
# Docs: https://docs.tilt.dev/
# Requires: k3d cluster (run: sudo ./infrastructure/scripts/setup-local.sh)

k3d_cluster = 'csprng'
registry = 'localhost:5000'

# =============================================================================
# Config flag: --mode=fullstack (default) or --mode=infra-only
#   fullstack  = watch-build runtime images into k8s (default)
#   infra-only = Tilt-managed infra in k8s + Tilt-supervised native apps
# =============================================================================

config.define_string('mode', default='fullstack')
cfg = parse()
mode = cfg.get('mode', 'fullstack')
if mode not in ('fullstack', 'infra-only'):
    fail('Invalid --mode=' + mode + ': must be fullstack or infra-only')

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
# Infra: Kustomize overlay (all components, no Helm in dev — TKT-038)
# Loaded in BOTH modes: fullstack runs apps in-cluster against it, infra-only
# runs apps natively on the host reaching it via the port-forwards below.
# =============================================================================

k8s_yaml(kustomize('infrastructure/kustomize/overlays/infra'))

# Ordering loki -> tempo -> mimir -> grafana (previously helm_resource
# resource_deps, now resource_deps on k8s resources). Data-plane workloads
# (nats/openbao/valkey/pg-operator) have no inter-deps and start in parallel.
# Port-forwards expose the host endpoints native apps dial by default.
k8s_resource(
    workload='nats',
    port_forwards='4222',
)

k8s_resource(
    workload='openbao',
    port_forwards='8200',
)

k8s_resource(
    workload='valkey',
    port_forwards='6379',
)

k8s_resource(
    workload='tempo',
    port_forwards='4317',
    resource_deps=['loki'],
)

k8s_resource(
    workload='mimir',
    resource_deps=['tempo'],
)

k8s_resource(
    workload='grafana',
    port_forwards='3030',
    readiness_probe=probe(http_get='/api/health', port=80, period_seconds=10),
    resource_deps=['mimir'],
)

# Postgres has no static workload (the primary StatefulSet is created async by
# pg-operator from the PerconaPGCluster CR), so its host forward is a
# serve_cmd port-forward to the `postgresql` alias Service (ExternalName to
# the operator's `postgresql-pg-db-primary`). Started == primary reachable,
# which is why native apps gate on it below.
local_resource(
    'postgres-forward',
    serve_cmd='kubectl port-forward -n csprng svc/postgresql 5432:5432',
    resource_deps=['pg-operator'],
)

# =============================================================================
# Mode: fullstack — watch-build runtime images into k8s
# =============================================================================

if mode == 'fullstack':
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
        workload='gateway',
        workload_name='gateway',
        port_forwards='3000',
        readiness_probe=probe(http_get='/health', port=3000, period_seconds=10),
    )

    k8s_resource(
        workload='core',
        workload_name='core',
        port_forwards='8080',
        readiness_probe=probe(http_get='/health', port=8080, period_seconds=10),
    )

    k8s_resource(
        workload='signal',
        workload_name='signal',
        port_forwards='8081',
        readiness_probe=probe(http_get='/health', port=8080, period_seconds=10),
    )

    k8s_resource(
        workload='ai',
        workload_name='ai',
        port_forwards='8082',
        readiness_probe=probe(http_get='/health', port=8080, period_seconds=10),
    )

    k8s_resource(
        workload='ops',
        workload_name='ops',
        port_forwards='8083',
        readiness_probe=probe(http_get='/health', port=8080, period_seconds=10),
    )

# =============================================================================
# Mode: infra-only — Tilt-managed infra in k8s + native apps on host
# (apps run natively via per-app scripts, Tilt-supervised; Tilt builds nothing)
# =============================================================================

if mode == 'infra-only':
    # --- Native apps on host (Tilt-supervised) ---
    # Each serve_cmd delegates to its per-app script (single source of truth
    # for the command, ports, and env defaults — see apps/*/scripts/dev.sh).
    # Tilt runs serve_cmd from the Tiltfile dir, and every per-app script
    # resolves its own APP_DIR/REPO_ROOT, so these relative paths are CWD-safe.
    # No `deps=` file watches: air (core) / Next (web/gateway) / cargo / dotnet
    # own in-tool reload, and a Tilt file-watch restart would fight them with
    # double restarts — so reload stays inside the tools.
    # resource_deps waits for data-plane infra (DB, NATS, Bao, Valkey) because
    # app retry-against-absent-infra at boot is NOT established; observability
    # (loki/tempo/mimir/grafana) is deliberately NOT a dep — telemetry is
    # best-effort and must not gate app startup. (Mirrors the existing
    # grafana <- mimir <- ... <- postgresql ordering pattern.)
    # Readiness probe ONLY on core: /healthz:8080 is the only real native
    # endpoint; signal/ai/ops bind nothing yet (placeholder PORTs) and
    # gateway/web native health paths are unverified, so probes there would
    # flap red forever. Placeholder links below are documentary until
    # listeners land.
    # ai has no entrypoint yet: its script exits 0-skip by default (NOT
    # --strict), so the ai resource completes without failing `tilt up`.

    print('infra-only mode: apps on host via per-app scripts (Tilt-supervised) — ' +
          'gateway :3001, web :3000, core :8080/50051 (/healthz), ' +
          'signal :8081*, ai :8082*, ops :8083* (*placeholder) | ' +
          'Grafana http://localhost:3030')

    _infra_deps = ['nats', 'openbao', 'valkey', 'postgres-forward']

    local_resource(
        'gateway',
        serve_cmd='./apps/gateway/scripts/dev.sh',
        labels=['apps'],
        links=[link('http://localhost:3001', 'gateway :3001')],
        resource_deps=_infra_deps,
    )

    local_resource(
        'web',
        serve_cmd='./apps/web/scripts/dev.sh',
        labels=['apps'],
        links=[link('http://localhost:3000', 'web :3000')],
        resource_deps=_infra_deps,
    )

    local_resource(
        'core',
        serve_cmd='./apps/core/scripts/dev.sh',
        labels=['apps'],
        links=[link('http://localhost:8080', 'core :8080')],
        readiness_probe=probe(http_get='/healthz', port=8080, period_seconds=10),
        resource_deps=_infra_deps,
    )

    local_resource(
        'signal',
        serve_cmd='./apps/signal/scripts/dev.sh',
        labels=['apps'],
        links=[link('http://localhost:8081', 'signal :8081*')],
        resource_deps=_infra_deps,
    )

    local_resource(
        'ai',
        serve_cmd='./apps/ai/scripts/dev.sh',
        labels=['apps'],
        links=[link('http://localhost:8082', 'ai :8082*')],
        resource_deps=_infra_deps,
    )

    local_resource(
        'ops',
        serve_cmd='./apps/ops/scripts/dev.sh',
        labels=['apps'],
        links=[link('http://localhost:8083', 'ops :8083*')],
        resource_deps=_infra_deps,
    )
