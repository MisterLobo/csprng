#!/bin/bash
# ensure-pgtest-image.sh - Idempotent pgtest image repopulation (Tilt hook).
#
# The in-cluster registry (infra/registry/registry.yaml) is PVC-backed
# (registry-data, 10Gi RWO) — durable across registry pod recreates, Tilt
# cycles, and node restarts; NOT durable across k3d/cluster delete
# (local-path, node-local). After a cluster delete the PVC binds empty, so
# csprng/pgtest:latest is absent (404) and the durable postgres Deployment
# (imagePullPolicy Always) goes ImagePullBackOff until this hook repopulates
# it; on a warm PVC the hook is a no-op.
# The Kaniko Job is deliberately NOT in the kustomize resources (Tilt must
# not recreate it on every tilt up), so this script is the Tilt-side hook:
#
#   1. Wait for the registry Deployment to be Available.
#   2. Probe GET /v2/csprng/pgtest/manifests/latest via a short-lived
#      kubectl port-forward to svc/registry (the pinned ClusterIP
#      10.43.109.94 is not dialable from the host).
#   3. 200 -> image present: NO-OP, exit 0. A warm tilt up never rebuilds.
#   4. 404 -> absent only: create/update ConfigMap pgtest-dockerfile from
#      infra/pgtest/Dockerfile, delete any stale pgtest-kaniko Job, apply
#      infra/registry/pgtest-kaniko-job.yaml, wait for completion (30m),
#      then re-probe and fail if the image is still absent.
#   5. Any other probe result (5xx / unreachable) -> exit 2, fail closed:
#      never trigger a rebuild blindly and never claim success.
#
# Concurrency: if a pgtest-kaniko Job is already Running (e.g. a manual
# rebuild in flight), it is NOT deleted — the script waits for it to
# complete and re-probes, so two actors never collide on the Job.
#
# Usage: infrastructure/scripts/ensure-pgtest-image.sh
#   Env: NAMESPACE (default csprng), PF_PORT (default 15500, host-side
#     port for the short-lived registry port-forward; must be free).
#   Exit 0 = image present (found or just built). Exit 1 = build finished
#   but image still absent / build failed. Exit 2 = probe/cluster error.
# Invoked by the Tilt `pgtest-image` local_resource; also safe to run manually.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

NAMESPACE="${NAMESPACE:-csprng}"
PF_PORT="${PF_PORT:-15500}"
JOB_NAME="pgtest-kaniko"
CM_NAME="pgtest-dockerfile"
JOB_YAML="$REPO_ROOT/infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml"
DOCKERFILE="$REPO_ROOT/infrastructure/kustomize/infra/pgtest/Dockerfile"
BASE="http://127.0.0.1:${PF_PORT}"
MANIFEST_URL="${BASE}/v2/csprng/pgtest/manifests/latest"
ACCEPT_HDR="Accept: application/vnd.docker.distribution.manifest.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json"

cleanup() {
  if [ -n "${PF_PID:-}" ]; then
    kill "$PF_PID" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

echo "=== ensure-pgtest-image (namespace: $NAMESPACE) ==="

# 1. Registry Deployment Available (Tilt resource_deps already orders this,
#    but a manual run needs the same gate).
kubectl -n "$NAMESPACE" wait --for=condition=available deployment/registry --timeout=120s

# 2. Short-lived port-forward to the registry Service.
kubectl -n "$NAMESPACE" port-forward svc/registry "${PF_PORT}:5000" >/dev/null 2>&1 &
PF_PID=$!

# Poll /v2/ until the registry answers (bounded, ~60s).
READY=0
for _ in $(seq 1 30); do
  CODE="$(curl -s -o /dev/null -w '%{http_code}' "${BASE}/v2/" 2>/dev/null || echo 000)"
  if [ "$CODE" = "200" ]; then
    READY=1
    break
  fi
  sleep 2
done
if [ "$READY" -ne 1 ]; then
  echo "Error: registry did not answer ${BASE}/v2/ within 60s." >&2
  exit 2
fi

# Probe: 200 = present, 404 = absent, anything else = probe error.
probe_image() {
  curl -s -o /dev/null -w '%{http_code}' -H "$ACCEPT_HDR" "$MANIFEST_URL" 2>/dev/null || echo 000
}

CODE="$(probe_image)"
if [ "$CODE" = "200" ]; then
  echo "csprng/pgtest:latest present in registry — no-op."
  exit 0
fi
if [ "$CODE" != "404" ]; then
  echo "Error: unexpected probe status $CODE for csprng/pgtest:latest (want 200 or 404); refusing to rebuild blindly." >&2
  exit 2
fi
echo "csprng/pgtest:latest absent (404) — repopulating via Kaniko Job."

# 4a. Concurrency guard: a Running job belongs to another actor — wait for
#     it instead of deleting it, then re-probe.
ACTIVE="$(kubectl -n "$NAMESPACE" get job "$JOB_NAME" -o jsonpath='{.status.active}' 2>/dev/null || echo '')"
if [ -n "$ACTIVE" ] && [ "$ACTIVE" != "0" ] && [ "$ACTIVE" != "null" ]; then
  echo "Job $JOB_NAME is already Running — waiting for it (not deleting)..."
  kubectl -n "$NAMESPACE" wait --for=condition=complete "job/$JOB_NAME" --timeout=1800s || true
  CODE="$(probe_image)"
  if [ "$CODE" = "200" ]; then
    echo "csprng/pgtest:latest present after in-flight build — no-op."
    exit 0
  fi
  echo "In-flight Job finished but image still absent (probe $CODE) — recreating Job."
fi

# 4b. Absent only: ConfigMap -> delete stale Job -> apply -> wait complete.
kubectl -n "$NAMESPACE" create configmap "$CM_NAME" \
  --from-file="Dockerfile=$DOCKERFILE" --dry-run=client -o yaml | kubectl -n "$NAMESPACE" apply -f -
kubectl -n "$NAMESPACE" delete job "$JOB_NAME" --ignore-not-found
kubectl -n "$NAMESPACE" apply -f "$JOB_YAML"
kubectl -n "$NAMESPACE" wait --for=condition=complete "job/$JOB_NAME" --timeout=1800s

CODE="$(probe_image)"
if [ "$CODE" != "200" ]; then
  echo "Error: Job $JOB_NAME complete but csprng/pgtest:latest still absent (probe $CODE)." >&2
  echo "Inspect: kubectl logs -n $NAMESPACE job/$JOB_NAME" >&2
  exit 1
fi
echo "RESULT: OK — csprng/pgtest:latest repopulated and present in registry."
