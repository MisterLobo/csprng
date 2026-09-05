# Tiltfile for local development with k3d + Tilt
# Docs: https://docs.tilt.dev/

# Set up k3d cluster if not exists
k3d_cluster = 'csprng'

# Docker registry for local images
registry_config = '''
{
  "registries": [
    {
      "name": "docker.io",
      "allow": true
    },
    {
      "name": "localhost:5000",
      "allow": true,
      "insecure": true
    }
  ]
}
'''

# Ensure registry exists
local_resource(
    'k3d-create-cluster',
    cmd='k3d cluster list ' + k3d_cluster + ' || k3d cluster create ' + k3d_cluster + ' --registry-create localhost:5000',
    auto_init=True,
    trigger_mode=TRIGGER_MODE_MANUAL
)

# Build and deploy Docker images
docker_build(
    'localhost:5000/csprng/gateway',
    context='.',
    dockerfile='infrastructure/dockerfiles/gateway.Dockerfile',
    target='production',
    only=['apps/gateway/src', 'apps/gateway/package.json', 'apps/gateway/tsconfig.json', 'apps/gateway/tsconfig.app.json'],
    live_update=[
        sync('apps/gateway/src', '/app/src'),
    ]
)

docker_build(
    'localhost:5000/csprng/core',
    context='.',
    dockerfile='infrastructure/dockerfiles/core.Dockerfile',
    target='production',
    only=['apps/core'],
    live_update=[
        sync('apps/core', '/app'),
    ]
)

docker_build(
    'localhost:5000/csprng/signal',
    context='.',
    dockerfile='infrastructure/dockerfiles/signal.Dockerfile',
    target='production',
    only=['apps/signal/src', 'apps/signal/Cargo.toml', 'apps/signal/Cargo.lock'],
    live_update=[
        sync('apps/signal', '/app/src'),
    ]
)

docker_build(
    'localhost:5000/csprng/ai',
    context='.',
    dockerfile='infrastructure/dockerfiles/ai.Dockerfile',
    target='production',
    only=['apps/ai/src', 'apps/ai/pyproject.toml', 'apps/ai/uv.lock'],
    live_update=[
        sync('apps/ai', '/app/src'),
    ]
)

docker_build(
    'localhost:5000/csprng/ops',
    context='.',
    dockerfile='infrastructure/dockerfiles/ops.Dockerfile',
    target='production',
    only=['apps/ops'],
    live_update=[
        sync('apps/ops', '/app'),
    ]
)

# Deploy kustomize manifests
k8s_yaml(kustomize('infrastructure/kustomize/overlays/dev'))

# Wait for namespace
k8s_resource(
    workload='dev-gateway',
    workload_name='gateway',
    port_forwards=3000,
    readiness_probe=probe(http_get='/health', period_seconds=10),
)

k8s_resource(
    workload='dev-core',
    workload_name='core',
    port_forwards=8080,
    readiness_probe=probe(http_get='/health', period_seconds=10),
)

k8s_resource(
    workload='dev-signal',
    workload_name='signal',
    port_forwards=8081,
    readiness_probe=probe(http_get='/health', period_seconds=10),
)

k8s_resource(
    workload='dev-ai',
    workload_name='ai',
    port_forwards=8082,
    readiness_probe=probe(http_get='/health', period_seconds=10),
)

k8s_resource(
    workload='dev-ops',
    workload_name='ops',
    port_forwards=8083,
    readiness_probe=probe(http_get='/health', period_seconds=10),
)
