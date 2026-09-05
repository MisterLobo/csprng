# Local Development Setup

Guide for setting up a local development environment using k3d + Tilt.

## Prerequisites

- Docker (with Buildx)
- kubectl
- helm
- k3d
- Tilt
- Go 1.23+
- Rust 1.81+
- Python 3.12+
- .NET 10 SDK

## Quick Start

### 1. Create Cluster and Install Infra

```bash
sudo ./infrastructure/scripts/setup-local.sh
```

This creates a k3d cluster with:

- PostgreSQL (bitnami chart)
- NATS with JetStream (nats chart)
- OpenBao (openbao chart)
- ingress-nginx

### 2. Build Container Images

```bash
# Build all images for linux/amd64
docker buildx bake -f infrastructure/docker-bake.hcl --load

# Or build for all platforms
docker buildx bake -f infrastructure/docker-bake.hcl
```

### 3. Deploy Runtimes

```bash
# Deploy dev overlay
kubectl apply -k infrastructure/kustomize/overlays/dev

# Check status
kubectl get pods -n csprng
```

### 4. Alternative: Use Tilt for Live Reload

```bash
tilt up
```

This provides:

- Live code reloading
- Unified logs
- Port forwards
- Resource status

## Verify Deployment

```bash
# Check all pods
kubectl get pods -n csprng

# Check services
kubectl get svc -n csprng

# Port forward to gateway
kubectl port-forward -n csprng svc/gateway 3000:80

# Test health endpoint
curl http://localhost:3000/health
```

## Project Structure

```
infrastructure/
├── dockerfiles/          # Dockerfiles for each runtime
│   ├── gateway.Dockerfile
│   ├── core.Dockerfile
│   ├── signal.Dockerfile
│   ├── ai.Dockerfile
│   └── ops.Dockerfile
├── kustomize/           # Kustomize overlays
│   ├── base/           # Base resources
│   └── overlays/dev/    # Dev overlay
├── helm/               # Helm values for infra
│   ├── postgres-values.yaml
│   ├── nats-values.yaml
│   └── openbao-values.yaml
├── scripts/
│   └── setup-local.sh  # Cluster setup script
├── docker-bake.hcl     # Multi-platform build config
└── Tiltfile            # Tilt dev config
```

## Runtime Ports

| Runtime | Port | URL                   |
| ------- | ---- | --------------------- |
| gateway | 3000 | http://localhost:3000 |
| core    | 8080 | http://localhost:8080 |
| signal  | 8081 | http://localhost:8081 |
| ai      | 8082 | http://localhost:8082 |
| ops     | 8083 | http://localhost:8083 |

## Cleanup

```bash
# Delete cluster
k3d cluster delete csprng

# Remove helm releases
helm uninstall postgresql nats openbao -n csprng
```
