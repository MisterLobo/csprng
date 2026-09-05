#!/bin/bash
# setup-local.sh - Set up local k3d cluster for csprng development
# Usage: sudo ./infrastructure/scripts/setup-local.sh

set -euo pipefail

CLUSTER_NAME="${CLUSTER_NAME:-csprng}"
REGISTRY_NAME="${REGISTRY_NAME:-localhost:5000}"

echo "=== csprng local cluster setup ==="
echo "Cluster: $CLUSTER_NAME"
echo "Registry: $REGISTRY_NAME"
echo

# Step 1: Create k3d cluster with local registry
echo "[1/5] Creating k3d cluster..."
k3d cluster delete "$CLUSTER_NAME" 2>/dev/null || true
k3d cluster create "$CLUSTER_NAME" \
  --registry-create "$REGISTRY_NAME" \
  --k3s-arg "--disable=traefik@server:0" \
  --port "80:80@loadbalancer" \
  --port "443:443@loadbalancer" \
  --k3s-arg "--disable=metrics-server@server:0"

# Step 2: Wait for cluster
echo "[2/5] Waiting for cluster to be ready..."
sleep 5
kubectl cluster-info

# Step 3: Install ingress-nginx
echo "[3/5] Installing ingress-nginx..."
helm repo add ingress-nginx https://kubernetes.github.io/ingress-nginx
helm repo update
helm upgrade --install ingress-nginx ingress-nginx/ingress-nginx \
  --namespace ingress-nginx \
  --create-namespace \
  --set controller.ingressClassResource.default=true \
  --wait

# Step 4: Deploy shared infrastructure
echo "[4/5] Deploying shared infrastructure..."
helm upgrade --install postgresql bitnami/postgresql \
  --namespace csprng \
  --create-namespace \
  --values infrastructure/helm/postgres-values.yaml \
  --wait --timeout 5m

helm upgrade --install nats nats/nats \
  --namespace csprng \
  --create-namespace \
  --values infrastructure/helm/nats-values.yaml \
  --wait --timeout 5m

helm upgrade --install openbao openbao/openbao \
  --namespace csprng \
  --create-namespace \
  --values infrastructure/helm/openbao-values.yaml \
  --wait --timeout 5m

# Step 5: Verify
echo "[5/5] Verifying deployment..."
kubectl get pods -n csprng
kubectl get svc -n csprng

echo
echo "=== Cluster ready ==="
echo "Next steps:"
echo "  1. Build images: docker buildx bake -f infrastructure/docker-bake.hcl --load"
echo "  2. Deploy runtimes: kubectl apply -k infrastructure/kustomize/overlays/dev"
echo "  3. Or use Tilt: tilt up"
