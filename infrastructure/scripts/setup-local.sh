#!/bin/bash
# setup-local.sh - Set up local k3d cluster for csprng development
# Usage: sudo ./infrastructure/scripts/setup-local.sh
#
# NOTE: Percona Server for PostgreSQL with pg_tde requires the Percona Operator.
# This script clones percona-helm-charts and deploys via the operator.

set -euo pipefail

CLUSTER_NAME="${CLUSTER_NAME:-csprng}"
REGISTRY_NAME="${REGISTRY_NAME:-localhost:5000}"
HELM_CHART_ROOT="${HELM_CHART_ROOT:-$PWD/infrastructure/helm}"

echo "=== csprng local cluster setup ==="
echo "Cluster: $CLUSTER_NAME"
echo "Registry: $REGISTRY_NAME"
echo

# Step 1: Create k3d cluster with local registry
echo "[1/8] Creating k3d cluster..."
k3d cluster delete "$CLUSTER_NAME" 2>/dev/null || true
k3d cluster create "$CLUSTER_NAME" \
  --registry-create "$REGISTRY_NAME" \
  --k3s-arg "--disable=traefik@server:0" \
  --port "80:80@loadbalancer" \
  --port "443:443@loadbalancer" \
  --k3s-arg "--disable=metrics-server@server:0"

# Step 2: Wait for cluster
echo "[2/8] Waiting for cluster to be ready..."
sleep 5
kubectl cluster-info

# Step 3: Install ingress-nginx
echo "[3/8] Installing ingress-nginx..."
helm repo add ingress-nginx https://kubernetes.github.io/ingress-nginx
helm repo add valkey https://valkey.io/charts 2>/dev/null || true
helm repo add nats https://nats-io.github.io/k8s/helm/charts 2>/dev/null || true
helm repo add openbao https://openbao.github.io/openbao-helm 2>/dev/null || true
helm repo update
helm upgrade --install ingress-nginx ingress-nginx/ingress-nginx \
  --namespace ingress-nginx \
  --create-namespace \
  --set controller.ingressClassResource.default=true \
  --wait

# Step 4: Clone Percona helm charts (required; no public helm repo exists)
echo "[4/8] Cloning Percona helm charts..."
PERCONA_CHARTS_DIR="/tmp/percona-helm-charts"
if [ ! -d "$PERCONA_CHARTS_DIR" ]; then
  git clone --depth 1 https://github.com/percona/percona-helm-charts.git "$PERCONA_CHARTS_DIR"
fi

# Step 5: Install Percona Operator for PostgreSQL
echo "[5/8] Installing Percona Operator for PostgreSQL..."
helm upgrade --install pg-operator "$PERCONA_CHARTS_DIR/charts/pg-operator" \
  --namespace csprng \
  --create-namespace \
  --wait --timeout 5m

# Step 6: Deploy Percona Server for PostgreSQL via operator
echo "[6/8] Deploying Percona Server for PostgreSQL..."
helm upgrade --install postgresql "$PERCONA_CHARTS_DIR/charts/pg-db" \
  --namespace csprng \
  --values infrastructure/helm/postgres-values.yaml \
  --wait --timeout 10m

# Step 7: Deploy remaining infrastructure
echo "[7/8] Deploying remaining infrastructure..."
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

helm upgrade --install valkey valkey/valkey \
  --namespace csprng \
  --create-namespace \
  --values infrastructure/helm/valkey-values.yaml \
  --wait --timeout 5m

# Step 8: Verify
echo "[8/8] Verifying deployment..."
kubectl get pods -n csprng
kubectl get svc -n csprng

echo
echo "=== Cluster ready ==="
echo "Next steps:"
echo "  1. Build images: docker buildx bake -f infrastructure/docker-bake.hcl --load"
echo "  2. Deploy runtimes: kubectl apply -k infrastructure/kustomize/overlays/dev"
echo "  3. Or use Tilt: tilt up"
echo ""
echo "=== Cluster tools ==="
echo "  - Kubernetes Dashboard: kubectl port-forward -n kubernetes-dashboard svc/kubernetes-dashboard 8443:443"
echo "  - Valkey CLI: kubectl exec -n csprng deploy/valkey -- valkey-cli"
echo "  - PostgreSQL: kubectl exec -n csprng -it postgresql-instance1-0 -- psql -U postgres"
echo ""
echo "=== Percona notes ==="
echo "  - pg_tde is enabled by default in Percona Server for PostgreSQL"
echo "  - Percona Operator docs: https://docs.percona.com/percona-operator-for-postgresql/"
