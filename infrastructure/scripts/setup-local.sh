#!/bin/bash
# setup-local.sh - Set up local k3d cluster for csprng development
# Usage: sudo ./infrastructure/scripts/setup-local.sh [--infra-only] [--recreate]
#          [--observability] [--mtls] [-h|--help]
#   --infra-only   Native-dev mode: hand off to Tilt in `infra-only` mode
#                  (infra in k8s, apps natively on the host reaching infra via
#                  localhost port-forwards). Omitting means `fullstack` default.
#   --recreate     Delete the existing cluster first, then create it fresh.
#                  Omitting --recreate reuses a healthy existing cluster.
#   --observability Include loki/tempo/mimir/grafana (excluded by default).
#   --mtls         Enable mutual TLS: services verify each other's certificates.
#                  Implies TLS (always enabled). Takes longer to start.
#   -h, --help     Show help and exit.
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

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"

CLUSTER_NAME="${CLUSTER_NAME:-csprng}"
REGISTRY_NAME="${REGISTRY_NAME:-localhost:5000}"

# --infra-only IS the mode switch: it derives the Tilt handoff mode.
# Parsed before step 1 so --help/invalid usage exits before any cluster command.
INFRA_ONLY="false"
# --recreate restores the old delete-first behavior explicitly; default reuses
# a healthy existing cluster.
RECREATE="false"
# --observability includes loki/tempo/mimir/grafana (excluded by default).
OBSERVABILITY="false"
# --mtls enables mutual TLS (each service verifies its peers' certificates).
MTLS="false"

print_usage() {
  cat <<'USAGE'
Usage: sudo ./infrastructure/scripts/setup-local.sh [--infra-only] [--recreate]
         [--observability] [--mtls] [-h|--help]

Set up local k3d cluster for csprng development, then hand off to Tilt.
Dev always runs through Tilt: this script provisions the cluster + data-plane
infra (Kustomize static manifests, no Helm) and execs into `tilt up`.

Options:
  --infra-only
      Native-dev mode: hand off to Tilt in `infra-only` mode (infra in k8s,
      apps natively on the host reaching infra via localhost port-forwards).
      Omitting --infra-only means `fullstack`: Tilt watch-builds runtime
      images into k8s (default).
  --recreate
      Delete the existing cluster (if any) and create it fresh.
      By default an existing healthy cluster is reused.
  --observability
      Include loki/tempo/mimir/grafana (observability stack).
      Excluded by default — add this flag to enable.
  --mtls
      Enable mutual TLS between services. Implies TLS.
      Each service presents a client cert to its peers.
  -h, --help
      Show this help and exit.

Examples:
  sudo ./infrastructure/scripts/setup-local.sh                           # fullstack (default)
  sudo ./infrastructure/scripts/setup-local.sh --infra-only              # native dev via Tilt
  sudo ./infrastructure/scripts/setup-local.sh --infra-only --observability  # with observability
  sudo ./infrastructure/scripts/setup-local.sh --mtls                     # mutual TLS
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
    --observability)
      OBSERVABILITY="true"
      shift
      ;;
    --mtls)
      MTLS="true"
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
echo "Observability: $OBSERVABILITY"
echo "mTLS: $MTLS"
echo

# Step 1: Ensure k3d cluster with local registry — reuse a healthy existing
# cluster (skip), delete + create only with --recreate.
echo "[1/9] Ensuring k3d cluster..."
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
echo "[2/9] Waiting for cluster to be ready..."
sleep 5
kubectl cluster-info

# Pin current-context: the kubeconfig may default to another cluster
# (e.g. k3d-dispatch-dev). Tilt and kubectl must target this cluster.
kubectl config use-context "k3d-$CLUSTER_NAME" >/dev/null

# Share cluster access with the invoking (non-root) user: merge this
# kubeconfig into theirs so plain (non-sudo) kubectl/Tilt target k3d-csprng too.
# (No-op when run as root directly.)
if [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != "root" ]; then
  USER_HOME="$(getent passwd "$SUDO_USER" | cut -d: -f6)"
  if [ -n "$USER_HOME" ]; then
    SRC_KUBE="${KUBECONFIG:-$HOME/.kube/config}"
    USER_KUBE="$USER_HOME/.kube/config"
    mkdir -p "$USER_HOME/.kube"
    [ -f "$USER_KUBE" ] || install -o "$SUDO_USER" -m 600 /dev/null "$USER_KUBE"
    KUBECONFIG="$SRC_KUBE:$USER_KUBE" kubectl config view --flatten > "$USER_KUBE.merged"
    kubectl --kubeconfig="$USER_KUBE.merged" config use-context "k3d-$CLUSTER_NAME" >/dev/null
    mv "$USER_KUBE.merged" "$USER_KUBE"
    chown -R "$SUDO_USER:$(id -gn "$SUDO_USER")" "$USER_HOME/.kube"
    chmod 600 "$USER_KUBE"
    echo "Shared kubeconfig with $SUDO_USER ($USER_KUBE → k3d-$CLUSTER_NAME)."
  fi
fi

# Step 3: Namespace. Postgres is applied by the overlay in step 6 (after certs).
echo "[3/9] Installing namespace..."
kubectl apply -f infrastructure/kustomize/infra/namespace.yaml

# Step 4: Persistent data volumes (TKT-071). These PVCs live OUTSIDE Tilt
# management so `tilt down` cannot delete them and dev data survives Tilt
# cycles and pod restarts. Plain apply (never --force): PVCs must never be
# force-replaced (that would wipe bound volumes); re-apply of an identical
# name/namespace/spec is a server-side no-op, so reruns are idempotent.
echo "[4/9] Applying persistent data volumes..."
kubectl apply -k infrastructure/kustomize/data

# Step 5: TLS cert generation. All infra services use TLS (server certs);
# with --mtls each service also gets a client cert for mutual auth.
echo "[5/9] Generating TLS certificates..."
MTLS="$MTLS" bash "${SCRIPT_DIR}/generate-certs.sh" ${MTLS:+"--mtls"}

# Step 5b: Pre-baked openbao-init sidecar image (TKT-072 LIVE-PROOF fix).
# The sidecar runs as uid=100 non-root so runtime `apk add curl` can NEVER
# work (/lib/apk/db unwritable, proven live); curl must be baked into the
# image at build time (see infrastructure/dockerfiles/openbao-init.Dockerfile).
# Built + pushed here BEFORE the overlay apply (local registry exists since
# step 1; k3d proves docker is present). Failures are HARD: no image means
# the openbao-init pod goes ImagePullBackOff, so fail loud, never silent-skip
# (no `|| true` on this path; `set -e` exits non-zero on build/push failure).
echo "[5b/9] Building openbao-init sidecar image..."
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
OPENBAO_INIT_IMAGE="localhost:5000/csprng/openbao-init:2.6.2"
if docker images -q "$OPENBAO_INIT_IMAGE" | grep -q .; then
  echo "Image '$OPENBAO_INIT_IMAGE' already present locally; skipping build."
else
  docker build -f "$REPO_ROOT/infrastructure/dockerfiles/openbao-init.Dockerfile" -t "$OPENBAO_INIT_IMAGE" "$REPO_ROOT"
  docker push "$OPENBAO_INIT_IMAGE"
fi

# Step 6: Core infra overlay (valkey, nats, openbao).
# --force: needed when migrating from Helm or when live objects were created
# by a prior kustomize run with different transforms.
echo "[6/9] Applying infra overlay..."
kubectl apply -k infrastructure/kustomize/overlays/infra --force

# Step 7: Observability stack (loki, tempo, mimir, grafana) — only if requested.
if [ "$OBSERVABILITY" = "true" ]; then
  echo "[7/9] Applying observability stack..."
  kubectl apply -k infrastructure/kustomize/infra/observability --force
fi

# Step 8: OpenBao root-token handoff, fast path only (TKT-072). The
# openbao-init sidecar stores the root token in Secret `openbao-init`;
# single-shot check here so setup never blocks: if the Secret exists now,
# copy it into apps/core/.env as OPENBAO_TOKEN (same single-line semantics
# as the Tilt resource; reruns overwrite unconditionally; token never
# printed). If absent, the Tilt `openbao-token` resource fetches it async.
echo "[8/9] Fetching OpenBao root token (fast path)..."
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
CORE_ENV="$REPO_ROOT/apps/core/.env"
if kubectl get secret openbao-init --namespace=csprng >/dev/null 2>&1; then
  OPENBAO_TOKEN="$(kubectl get secret openbao-init --namespace=csprng -o 'jsonpath={.data.root_token}' | base64 -d || true)"
  if [ -z "${OPENBAO_TOKEN:-}" ]; then
    echo "Warning: Secret 'openbao-init' contains an empty root_token; leaving .env untouched." >&2
    echo "Tilt resource 'openbao-token' will retry it (UI not blocked)." >&2
  else
    if [ ! -d "$REPO_ROOT/apps/core" ]; then
      echo "Warning: $REPO_ROOT/apps/core not found; cannot write .env now." >&2
      echo "Tilt resource 'openbao-token' will retry it (UI not blocked)." >&2
    else
      [ -f "$CORE_ENV" ] || touch "$CORE_ENV"
      OPENBAO_ENV_TMP="$(mktemp)"
      awk -v token="$OPENBAO_TOKEN" '
        BEGIN { done = 0 }
        /^OPENBAO_TOKEN=/ { if (!done) { print "OPENBAO_TOKEN=" token; done = 1 } next }
        { print }
        END { if (!done) print "OPENBAO_TOKEN=" token }
      ' "$CORE_ENV" > "$OPENBAO_ENV_TMP"
      mv "$OPENBAO_ENV_TMP" "$CORE_ENV"
      chmod 600 "$CORE_ENV"
      echo "OpenBao root token written to apps/core/.env (OPENBAO_TOKEN set, file mode 600)."
    fi
  fi
  unset OPENBAO_TOKEN || true
else
  echo "OPENBAO_TOKEN pending — Tilt resource 'openbao-token' will fetch it (UI not blocked)"
fi

# Step 9: Hand off to Tilt. Tilt UI shows live status for all infra workloads —
# no need to wait sequentially here. Tilt blocks by design so it replaces this
# script via exec. Tilt must never run as root: under sudo it is re-executed
# as the invoking user ($SUDO_USER).
# --infra-only selected `infra-only` above; otherwise the mode is `fullstack`.
# Tilt blocks by design, so it replaces this script via exec. Tilt must never
# run as root: under sudo it is re-executed as the invoking user ($SUDO_USER).
if ! command -v tilt >/dev/null 2>&1; then
  echo "Error: 'tilt' binary not found in PATH; cannot hand off to Tilt." >&2
  echo "Install Tilt (https://docs.tilt.dev/install.html), then run: tilt up -- --mode=$TILT_MODE" >&2
  exit 1
fi

# Tiltfile lives at the repo root; this script may be invoked from any CWD.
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
