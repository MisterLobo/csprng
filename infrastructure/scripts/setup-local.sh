#!/bin/bash
# setup-local.sh - Set up local k3d cluster for csprng development
# Usage: sudo ./infrastructure/scripts/setup-local.sh [--infra-only] [--staging] [--recreate]
#          [--observability] [--mtls] [-h|--help]
#   --infra-only   Native-dev mode: hand off to Tilt in `infra-only` mode
#                  (infra in k8s, apps natively on the host reaching infra via
#                  localhost port-forwards). Omitting means `fullstack` default.
#   --staging      Staging mode: hand off to Tilt in `staging` mode, applying
#                  `infrastructure/kustomize/overlays/staging` on this same
#                  local cluster. Mutually exclusive with --infra-only.
#   --recreate     Delete the existing cluster first, then create it fresh.
#                  Omitting --recreate reuses a healthy existing cluster.
#   --observability Include loki/tempo/mimir/grafana (excluded by default).
#   --mtls         Enable mutual TLS: services verify each other's certificates.
#                  Implies TLS (always enabled). Takes longer to start.
#   -h, --help     Show help and exit.
#
# --infra-only / --staging ARE the mode switches: they ONLY select the Tilt
# handoff mode — `--infra-only` → `infra-only`, `--staging` → `staging`,
# neither → `fullstack` (default). They are mutually exclusive; provisioning
# is identical either way. Dev always runs through Tilt — there is no
# skip-Tilt path.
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

# k3d node registry mirrors (in-cluster registry pull). The k3d node kubelet
# cannot resolve *.svc.cluster.local and defaults to HTTPS, so image refs use
# the pinned ClusterIP directly (10.43.109.94:5000, infra/registry/registry.yaml)
# and the node mirrors 10.43.109.94:5000 -> http://10.43.109.94:5000.
# --registry-config only applies at cluster create; an existing cluster needs
# one manual node mirror application until the next recreate (a live node that
# predates the IP mirror entry will try HTTPS to the IP and fail; apply the
# k3d-registries.yaml stanza to the node and restart k3s/containerd).
# See k3d-registries.yaml header.
REGISTRIES_CONFIG="$SCRIPT_DIR/k3d-registries.yaml"

CLUSTER_NAME="${CLUSTER_NAME:-csprng}"
REGISTRY_NAME="${REGISTRY_NAME:-localhost:5000}"

# --infra-only / --staging are the mode switches: they derive the Tilt handoff mode.
# Parsed before step 1 so --help/invalid usage exits before any cluster command.
INFRA_ONLY="false"
STAGING="false"
# --recreate restores the old delete-first behavior explicitly; default reuses
# a healthy existing cluster.
RECREATE="false"
# --observability includes loki/tempo/mimir/grafana (excluded by default).
OBSERVABILITY="false"
# --mtls enables mutual TLS (each service verifies its peers' certificates).
MTLS="false"

print_usage() {
  cat <<'USAGE'
Usage: sudo ./infrastructure/scripts/setup-local.sh [--infra-only] [--staging] [--recreate]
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
  --staging
      Staging mode: hand off to Tilt in `staging` mode, applying
      `infrastructure/kustomize/overlays/staging` on this same local cluster.
      Mutually exclusive with --infra-only. Omitting means `fullstack` (default).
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
  sudo ./infrastructure/scripts/setup-local.sh --staging                  # staging on the local cluster
  sudo ./infrastructure/scripts/setup-local.sh --mtls                     # mutual TLS
USAGE
}

while [ $# -gt 0 ]; do
  case "$1" in
    --infra-only)
      INFRA_ONLY="true"
      shift
      ;;
    --staging)
      STAGING="true"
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

# --staging and --infra-only are mutually exclusive Tilt handoff modes. Guard
# here, before step 1, so invalid usage never touches the cluster.
if [ "$STAGING" = "true" ] && [ "$INFRA_ONLY" = "true" ]; then
  echo "Error: --staging and --infra-only are mutually exclusive" >&2
  exit 2
fi

# --infra-only / --staging derive the Tilt handoff mode.
if [ "$STAGING" = "true" ]; then
  TILT_MODE="staging"
elif [ "$INFRA_ONLY" = "true" ]; then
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
  # --registry-config injects the node-side insecure mirror (see
  # k3d-registries.yaml) at cluster-create time; existing clusters reuse the
  # create path only on --recreate, otherwise this is skipped.
  k3d cluster create "$CLUSTER_NAME" \
    --registry-create "$REGISTRY_NAME" \
    --registry-config "$REGISTRIES_CONFIG" \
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

# Step 6: Core infra overlay (valkey, nats, openbao).
# --force: needed when migrating from Helm or when live objects were created
# by a prior kustomize run with different transforms.
echo "[6/9] Applying infra overlay..."
kubectl apply -k infrastructure/kustomize/overlays/infra --force

# Step 6b: Re-assert the dev app role (TKT-196 durability L2) — NON-BLOCKING.
# L1 (the ConfigMap-mounted init script) fires only on empty PGDATA, so it
# covers the from-scratch re-apply but never re-asserts on a live cluster and
# cannot correct drift. This step runs the SAME idempotent SQL
# (infrastructure/kustomize/infra/percona/role-init.sql — the single source)
# against the live postgres Deployment: first point where it exists is here,
# right after step 6 applied the overlay. Cluster-scoped role declaration
# ONLY — no REASSIGN OWNED (Temporal DBs may not exist yet; ownership moves
# belong to the Plan 6 swap window), no state change beyond ensuring the role
# exists with its declared attributes. PGPASSWORD is dev-only parity with the
# committed dev manifests (never printed); `env` keeps it out of argv.
#
# Non-blocking contract: this step does NOT wait on postgres. A single quick
# probe (seconds) checks deploy/postgres readyReplicas. If postgres is not
# Ready — e.g. ImagePullBackOff because the in-cluster registry is still
# empty and csprng/pgtest:latest has not been repopulated yet — both L2
# re-asserts (role-init.sql, ext-init.sql) are DEFERRED, never failed, and
# setup-local proceeds to step 9 (Tilt handoff). Image repopulation is
# handled by Tilt's pgtest-image local_resource
# (infrastructure/scripts/ensure-pgtest-image.sh), gated before postgres via
# resource_deps, so Tilt itself repopulates the image before postgres is
# expected to run. Re-run setup-local (or the psql steps below) after Tilt
# reports postgres Ready to complete the L2 re-asserts.
echo "[6b/9] Re-asserting dev app role (TKT-196 L2, non-blocking)..."
POSTGRES_READY_REPLICAS="$(kubectl get deploy/postgres -n csprng -o jsonpath='{.status.readyReplicas}' 2>/dev/null || true)"
if [ -z "${POSTGRES_READY_REPLICAS:-}" ] || [ "$POSTGRES_READY_REPLICAS" = "0" ] || ! [ "$POSTGRES_READY_REPLICAS" -ge 1 ] 2>/dev/null; then
  echo "Warning: postgres not ready yet; skipping L2 re-asserts (role-init.sql, ext-init.sql)."
  echo "Warning: image repopulation is handled by Tilt pgtest-image hook / ensure-pgtest-image.sh."
  echo "Warning: re-run setup-local or the psql steps after Tilt reports postgres Ready."
else
  ROLE_INIT_SQL="$(cd "$SCRIPT_DIR/../kustomize/infra/percona" && pwd)/role-init.sql"
  kubectl exec -i -n csprng deploy/postgres -- env PGPASSWORD=csprng-dev psql -h localhost -U csprng -d csprng -v ON_ERROR_STOP=1 -f /dev/stdin < "$ROLE_INIT_SQL"
  echo "Dev app role re-asserted from $ROLE_INIT_SQL."

  # Step 6b-2: Re-assert extensions (same L2 pattern as the role above).
  # L1 (the ConfigMap-mounted 20-extensions.sql) fires only on empty PGDATA, so
  # an existing PVC never gets age/pgvector/pg_tde created — the exact gap that
  # left the cluster with pg_available_extensions listing them and
  # installed_version NULL. Runs the SAME idempotent SQL
  # (infrastructure/kustomize/infra/percona/ext-init.sql — the single source)
  # against the live postgres Deployment, same stdin-pipe shape as the role.
  # Idempotent (IF NOT EXISTS); pg_tde needs its shared_preload args, which the
  # deployment already carries.
  EXT_INIT_SQL="$(cd "$SCRIPT_DIR/../kustomize/infra/percona" && pwd)/ext-init.sql"
  kubectl exec -i -n csprng deploy/postgres -- env PGPASSWORD=csprng-dev psql -h localhost -U csprng -d csprng -v ON_ERROR_STOP=1 -f /dev/stdin < "$EXT_INIT_SQL"
  echo "Extensions (age/pgvector/pg_tde) re-asserted from $EXT_INIT_SQL."
fi

# Step 7: Observability stack (loki, tempo, mimir, grafana) — only if requested.
if [ "$OBSERVABILITY" = "true" ]; then
  echo "[7/9] Applying observability stack..."
  kubectl apply -k infrastructure/kustomize/infra/observability --force
fi

# Step 8: OpenBao root-token handoff is MANUAL (TKT-072 manual delivery).
# No automation writes .env anywhere, ever. The operator fetches the token
# via openbao-status.sh and exports it. Single echo notice so setup never
# blocks and never fails here.
echo "[8/9] OpenBao token handoff..."
echo "OpenBao token is manual: run infrastructure/scripts/openbao-status.sh, then export OPENBAO_TOKEN as shown (no automation writes .env)."

# Step 9: Hand off to Tilt. Tilt UI shows live status for all infra workloads —
# no need to wait sequentially here. Tilt blocks by design so it replaces this
# script via exec. Tilt must never run as root: under sudo it is re-executed
# as the invoking user ($SUDO_USER).
# --staging → `staging`, --infra-only → `infra-only`, otherwise `fullstack`.
# Tilt blocks by design, so it replaces this script via exec. Tilt must never
# run as root: under sudo it is re-executed as the invoking user ($SUDO_USER).
if ! command -v tilt >/dev/null 2>&1; then
  echo "Error: 'tilt' binary not found in PATH; cannot hand off to Tilt." >&2
  echo "Install Tilt (https://docs.tilt.dev/install.html), then run: tilt up -- --mode=$TILT_MODE" >&2
  exit 1
fi

# Tiltfile lives at the repo root; this script may be invoked from any CWD.
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

DOCKER_HOST="unix:///run/user/1001/docker.sock"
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
    exec runuser -u "$INVOKING_USER" -- env "HOME=$TILT_HOME" env "DOCKER_HOST=$DOCKER_HOST" tilt up -- --mode="$TILT_MODE"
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
