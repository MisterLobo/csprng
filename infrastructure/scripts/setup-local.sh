#!/bin/bash
# setup-local.sh - Set up local k3d cluster for csprng development
# Usage: sudo ./infrastructure/scripts/setup-local.sh [--infra-only] [--recreate] [-h|--help]
#   --infra-only  Native-dev mode: hand off to Tilt in `infra-only` mode
#                 (infra in k8s, apps natively on the host reaching infra via
#                 localhost port-forwards).
#                 Omitting --infra-only means `fullstack`: Tilt watch-builds
#                 runtime images into k8s (default).
#   --recreate    Delete the existing cluster first, then create it fresh.
#                 Omitting --recreate reuses a healthy existing cluster
#                 (step 1 prints a skip notice; provisioning is idempotent).
#   -h, --help    Show help and exit.
#
# --infra-only IS the mode switch: present → Tilt `infra-only`, omitted →
# Tilt `fullstack` (default). It ONLY selects the Tilt handoff mode —
# provisioning is identical either way. Dev always runs through Tilt — there
# is no skip-Tilt path.
#
# Infra is applied from static Kustomize manifests (no Helm in dev):
#   kubectl apply -k infrastructure/kustomize/overlays/infra
# Percona needs staging — the PerconaPGCluster CR can only exist once its
# CRDs are Established and the operator is Available — so the script applies
# CRDs + operator first behind `kubectl wait` gates, then the whole overlay
# (which re-applies the staged objects idempotently). Whole-overlay-apply
# with a retry loop was rejected: it is noisy under `set -e` and masks real
# failures; staged gates fail loud and rerun cleanly. Every apply here is
# declarative, so reruns are idempotent.
#
# NOTE: Percona Server for PostgreSQL with pg_tde requires the Percona Operator.

set -euo pipefail

CLUSTER_NAME="${CLUSTER_NAME:-csprng}"
REGISTRY_NAME="${REGISTRY_NAME:-localhost:5000}"

# --infra-only IS the mode switch: it derives the Tilt handoff mode.
# Parsed before step 1 so --help/invalid usage exits before any cluster command.
INFRA_ONLY="false"
# --recreate restores the old delete-first behavior explicitly; default reuses
# a healthy existing cluster.
RECREATE="false"

print_usage() {
  cat <<'USAGE'
Usage: sudo ./infrastructure/scripts/setup-local.sh [--infra-only] [--recreate] [-h|--help]

Set up local k3d cluster for csprng development, then hand off to Tilt.
Dev always runs through Tilt: this script provisions the cluster + data-plane
infra (Kustomize static manifests, no Helm) and execs into `tilt up`.

Options:
  --infra-only
      Native-dev mode: hand off to Tilt in `infra-only` mode (infra in k8s,
      apps natively on the host reaching infra via localhost port-forwards).
      Omitting --infra-only means `fullstack`: Tilt watch-builds runtime
      images into k8s (default).
      This flag ONLY selects the Tilt handoff mode; provisioning is
      identical either way.
  --recreate
      Delete the existing cluster (if any) and create it fresh.
      By default an existing healthy cluster is reused: step 1 prints a
      skip notice and provisioning proceeds idempotently onto it.
  -h, --help
      Show this help and exit.

Examples:
  sudo ./infrastructure/scripts/setup-local.sh              # fullstack (default)
  sudo ./infrastructure/scripts/setup-local.sh --infra-only # native dev via Tilt
  sudo ./infrastructure/scripts/setup-local.sh --recreate   # wipe and recreate cluster
USAGE
}

while [ $# -gt 0 ]; do
  case "$1" in
    --infra-only)
      INFRA_ONLY="true"
      shift
      ;;
    --recreate)
      RECREATE="true"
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

# Step 1: Ensure k3d cluster with local registry — reuse a healthy existing
# cluster (skip), delete + create only with --recreate.
echo "[1/6] Ensuring k3d cluster..."
create_cluster() {
  k3d cluster create "$CLUSTER_NAME" \
    --registry-create "$REGISTRY_NAME" \
    --k3s-arg "--disable=traefik@server:0" \
    --port "80:80@loadbalancer" \
    --port "443:443@loadbalancer" \
    --k3s-arg "--disable=metrics-server@server:0"
}
if [ "$RECREATE" = "true" ]; then
  k3d cluster delete "$CLUSTER_NAME" 2>/dev/null || true
  create_cluster
elif k3d cluster list --no-headers | awk -v want="$CLUSTER_NAME" '$1 == want {found=1; exit} END {exit (found ? 0 : 1)}'; then
  if kubectl cluster-info >/dev/null; then
    echo "Cluster '$CLUSTER_NAME' already exists and is reachable; skipping creation..."
  else
    echo "Error: cluster '$CLUSTER_NAME' exists but is unreachable." >&2
    echo "Check that Docker is running and k3d can reach it, or re-run with --recreate to delete and recreate the cluster." >&2
    exit 1
  fi
else
  create_cluster
fi

# Step 2: Wait for cluster
echo "[2/6] Waiting for cluster to be ready..."
sleep 5
kubectl cluster-info

# Step 3: Percona CRDs + operator first, wait-gated. The PerconaPGCluster CR
# (applied in step 4 via the overlay) is rejected while its CRD is unknown,
# so the CRD must be Established and the operator Available up front.
# --force is required on first apply when Helm-managed predecessors exist
# (Helm does not set kubectl.kubernetes.io/last-applied-configuration,
# so kubectl cannot do its three-way merge; --force replaces objects and
# establishes the annotation so subsequent applies work normally).
echo "[3/6] Installing Percona CRDs and operator (wait-gated)..."
kubectl apply -f infrastructure/kustomize/infra/namespace.yaml
kubectl apply -f infrastructure/kustomize/infra/percona/crds.yaml
kubectl wait --for condition=Established crd/perconapgclusters.pgv2.percona.com --timeout=180s
kubectl apply -f infrastructure/kustomize/infra/percona/operator.yaml --namespace csprng --force
kubectl rollout status deployment/pg-operator --namespace csprng --timeout=300s

# Step 4: Full infra overlay (valkey, nats, openbao, percona cluster + alias,
# observability). Re-applies the step-3 objects idempotently.
# --force: same reason as step 3 — needed when migrating from Helm or when
# live objects were created by a prior kustomize run with different transforms.
echo "[4/6] Applying infra overlay..."
kubectl apply -k infrastructure/kustomize/overlays/infra --force
echo "Waiting for infra workloads to be ready..."
for workload in \
  deployment/valkey \
  deployment/nats \
  deployment/openbao \
  deployment/mimir \
  deployment/grafana \
  statefulset/loki \
  statefulset/tempo; do
  kubectl rollout status "$workload" --namespace csprng --timeout=300s
done

# Step 5: Verify
echo "[5/6] Verifying deployment..."
kubectl get perconapgcluster -n csprng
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
echo "  - PostgreSQL: kubectl port-forward -n csprng svc/postgresql 5432:5432  # then: psql -h localhost -U csprng csprng"
echo ""
echo "=== Percona notes ==="
echo "  - pg_tde is enabled by default in Percona Server for PostgreSQL"
echo "  - Percona Operator docs: https://docs.percona.com/percona-operator-for-postgresql/"

# Step 6: Hand off to Tilt (ALWAYS — dev runs through Tilt in every mode).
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
  echo "[6/6] Handing off to Tilt (mode: $TILT_MODE, user: $INVOKING_USER)..."
  echo "Running from $REPO_ROOT: tilt up -- --mode=$TILT_MODE"
  cd "$REPO_ROOT" || exit 1
  if command -v runuser >/dev/null 2>&1; then
    exec runuser -u "$INVOKING_USER" -- env "HOME=$TILT_HOME" tilt up -- --mode="$TILT_MODE"
  else
    exec sudo -u "$INVOKING_USER" env "HOME=$TILT_HOME" tilt up -- --mode="$TILT_MODE"
  fi
else
  echo ""
  echo "[6/6] Handing off to Tilt (mode: $TILT_MODE, user: $(id -un))..."
  echo "Running from $REPO_ROOT: tilt up -- --mode=$TILT_MODE"
  cd "$REPO_ROOT" || exit 1
  exec tilt up -- --mode="$TILT_MODE"
fi
