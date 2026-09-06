#!/bin/bash
# setup-local.sh - Set up local k3d cluster for csprng development
# Usage: sudo ./infrastructure/scripts/setup-local.sh [--infra-only] [-h|--help]
#   --infra-only  Native-dev mode: skip ingress-nginx (step 3), then hand off
#                 to Tilt in `infra-only` mode (infra in k8s, apps natively on
#                 the host reaching infra via localhost port-forwards).
#                 Omitting --infra-only means `fullstack`: Tilt watch-builds
#                 runtime images into k8s (default).
#   -h, --help    Show help and exit.
#
# --infra-only IS the mode switch: present → Tilt `infra-only`, omitted →
# Tilt `fullstack` (default). Dev always runs through Tilt — there is no
# skip-Tilt path.
#
# NOTE: Percona Server for PostgreSQL with pg_tde requires the Percona Operator.
# This script clones percona-helm-charts and deploys via the operator.

set -euo pipefail

CLUSTER_NAME="${CLUSTER_NAME:-csprng}"
REGISTRY_NAME="${REGISTRY_NAME:-localhost:5000}"
HELM_CHART_ROOT="${HELM_CHART_ROOT:-$PWD/infrastructure/helm}"

# --infra-only selects the Tilt handoff mode AND skips ingress (step 3):
# present → Tilt `infra-only` (native apps on host); omitted → Tilt
# `fullstack` (default, watch-build images into k8s). Dev always uses Tilt.
# Parsed before step 1 so --help/invalid usage exits before any cluster command.
INFRA_ONLY="false"

print_usage() {
  cat <<'USAGE'
Usage: sudo ./infrastructure/scripts/setup-local.sh [--infra-only] [-h|--help]

Set up local k3d cluster for csprng development, then hand off to Tilt.
Dev always runs through Tilt: this script provisions the cluster + data-plane
infra and execs into `tilt up`.

Options:
  --infra-only
      Native-dev mode: skip ingress-nginx (step 3), then hand off to Tilt in
      `infra-only` mode (infra in k8s, apps natively on the host reaching
      infra via localhost port-forwards/env defaults).
      Omitting --infra-only means `fullstack`: Tilt watch-builds runtime
      images into k8s (default).
  -h, --help
      Show this help and exit.

Examples:
  sudo ./infrastructure/scripts/setup-local.sh              # fullstack (default)
  sudo ./infrastructure/scripts/setup-local.sh --infra-only # native dev via Tilt
USAGE
}

while [ $# -gt 0 ]; do
  case "$1" in
    --infra-only)
      INFRA_ONLY="true"
      shift
      ;;
    -h|--help)
      print_usage
      exit 0
      ;;
    --)
      shift
      break
      ;;
    -*)
      echo "Error: unknown option: $1" >&2
      print_usage >&2
      exit 2
      ;;
    *)
      echo "Error: unexpected argument: $1" >&2
      print_usage >&2
      exit 2
      ;;
  esac
done

# --infra-only IS the mode switch: it derives the Tilt handoff mode.
if [ "$INFRA_ONLY" = "true" ]; then
  TILT_MODE="infra-only"
else
  TILT_MODE="fullstack"
fi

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

# Step 3: Install ingress-nginx (skipped with --infra-only; slot kept stable).
if [ "$INFRA_ONLY" = "true" ]; then
  echo "[3/8] Skipping ingress-nginx (--infra-only: dev apps run natively)..."
else
  echo "[3/8] Installing ingress-nginx..."
  # Idempotent repo registration, reconciled by URL: a stale client entry
  # (right name, wrong URL) is removed and re-added; any real failure stays
  # loud and aborts (set -e). Probes never mask errors — only the mutating
  # add/remove commands decide success.
  ensure_helm_repo() {
    local repo_name="$1" repo_url="$2" listed_url
    listed_url="$(helm repo list -o yaml | awk -v want="$repo_name" '/^- name: / {found=($3==want); next} found && /^  url: / {print $2; exit}' || true)"
    if [ "$listed_url" = "$repo_url" ]; then
      echo "helm repo '$repo_name' already registered ($repo_url); skipping add."
    elif [ -n "$listed_url" ]; then
      echo "helm repo '$repo_name' points at '$listed_url' (expected '$repo_url'); removing and re-adding..."
      helm repo remove "$repo_name"
      helm repo add "$repo_name" "$repo_url"
    else
      helm repo add "$repo_name" "$repo_url"
    fi
  }
  ensure_helm_repo ingress-nginx https://kubernetes.github.io/ingress-nginx
  ensure_helm_repo valkey https://valkey.io/valkey-helm/
  ensure_helm_repo nats https://nats-io.github.io/k8s/helm/charts
  ensure_helm_repo openbao https://openbao.github.io/openbao-helm
  helm repo update
  # Resolve proof: each required repo must serve cached charts before the
  # install steps — list-membership alone cannot catch a stale/broken entry,
  # and installs resolve from this same cache.
  for repo_spec in \
    "ingress-nginx|https://kubernetes.github.io/ingress-nginx" \
    "valkey|https://valkey.io/valkey-helm/" \
    "nats|https://nats-io.github.io/k8s/helm/charts" \
    "openbao|https://openbao.github.io/openbao-helm"; do
    repo_name="${repo_spec%%|*}"
    repo_url="${repo_spec#*|}"
    if ! helm search repo "$repo_name/" | awk 'END {exit (NR>1 ? 0 : 1)}'; then
      echo "Error: helm repo '$repo_name' ($repo_url) serves no charts after 'helm repo update'." >&2
      exit 1
    fi
  done
  helm upgrade --install ingress-nginx ingress-nginx/ingress-nginx \
    --namespace ingress-nginx \
    --create-namespace \
    --set controller.ingressClassResource.default=true \
    --wait
fi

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

# Step 9: Hand off to Tilt (ALWAYS — dev runs through Tilt in every mode).
# --infra-only selected `infra-only` above; otherwise the mode is `fullstack`.
# Tilt blocks by design, so it replaces this script via exec. Tilt must never
# run as root: under sudo it is re-executed as the invoking user ($SUDO_USER).
if ! command -v tilt >/dev/null 2>&1; then
  echo "Error: 'tilt' binary not found in PATH; cannot hand off to Tilt." >&2
  echo "Install Tilt (https://docs.tilt.dev/install.html), then run: tilt up -- --mode=$TILT_MODE" >&2
  exit 1
fi

# Tiltfile lives at the repo root; this script may be invoked from any CWD.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

if [ "${EUID:-$(id -u)}" -eq 0 ]; then
  INVOKING_USER="${SUDO_USER:-}"
  if [ -z "$INVOKING_USER" ] || [ "$INVOKING_USER" = "root" ]; then
    echo "Error: refusing to run Tilt as root (no invoking non-root user found)." >&2
    echo "Re-run this script via 'sudo' as a normal user, or launch Tilt manually:" >&2
    echo "  tilt up -- --mode=$TILT_MODE" >&2
    exit 1
  fi
  # Under sudo, HOME is typically /root, which would mis-resolve the invoking
  # user's kubeconfig (~/.kube). Restore the invoking user's HOME instead.
  TILT_HOME="${HOME:-/root}"
  if [ "$TILT_HOME" = "/root" ]; then
    RESOLVED_HOME="$(getent passwd "$INVOKING_USER" 2>/dev/null | cut -d: -f6 || true)"
    if [ -n "$RESOLVED_HOME" ]; then
      TILT_HOME="$RESOLVED_HOME"
    fi
  fi
  echo ""
  echo "[9/9] Handing off to Tilt (mode: $TILT_MODE, user: $INVOKING_USER)..."
  echo "Running from $REPO_ROOT: tilt up -- --mode=$TILT_MODE"
  cd "$REPO_ROOT" || exit 1
  if command -v runuser >/dev/null 2>&1; then
    exec runuser -u "$INVOKING_USER" -- env "HOME=$TILT_HOME" tilt up -- --mode="$TILT_MODE"
  else
    exec sudo -u "$INVOKING_USER" env "HOME=$TILT_HOME" tilt up -- --mode="$TILT_MODE"
  fi
else
  echo ""
  echo "[9/9] Handing off to Tilt (mode: $TILT_MODE, user: $(id -un))..."
  echo "Running from $REPO_ROOT: tilt up -- --mode=$TILT_MODE"
  cd "$REPO_ROOT" || exit 1
  exec tilt up -- --mode="$TILT_MODE"
fi
