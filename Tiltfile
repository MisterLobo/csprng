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

config.define_string('mode', usage='fullstack or infra-only')
cfg = config.parse()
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

k8s_resource(workload='pg-operator')

# PerconaPGCluster — the actual postgres database instance managed by pg-operator.
# Watched as 'objects' (not 'workload') so Tilt shows it in the UI without
# requiring a matching spec.selector Workload.
k8s_resource(
    workload='pg-operator',
    objects=['postgresql-pg-db'],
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
    )

    k8s_resource(
        workload='core',
        workload_name='core',
        port_forwards='8080',
    )

    k8s_resource(
        workload='signal',
        workload_name='signal',
        port_forwards='8081',
    )

    k8s_resource(
        workload='ai',
        workload_name='ai',
        port_forwards='8082',
    )

    k8s_resource(
        workload='ops',
        workload_name='ops',
        port_forwards='8083',
    )

# =============================================================================
# Mode: infra-only — Tilt-managed infra in k8s + native apps on host
# (apps run natively via per-app scripts, Tilt-supervised; Tilt builds nothing)
# =============================================================================

if mode == 'infra-only':
    # infra-only: Tilt manages infra in k8s only.
    # Apps run natively on the host via their own per-app scripts
    # (see apps/*/scripts/dev.sh), completely outside Tilt.
    # Tilt watches the infra YAML and shows live status in the UI.
    print('infra-only mode: Tilt managing infra in k8s only — ' +
          'apps run on host via apps/*/scripts/dev.sh')
