#!/bin/bash
# ensure-app-image.sh - Generic, idempotent app image build/push (Tilt hook,
# TKT-427). Static-verified only by agents; the user runs it via Tilt.
#
# Parameterised twin of the proven ensure-core-image.sh (TKT-425): the app
# image is built IN-CLUSTER by Kaniko and pushed straight to the pinned
# in-cluster registry Service DNS (10.43.109.94:5000). A host `docker_build`
# push to localhost:5000 cannot work: the shell's rootless dockerd is in its
# own network namespace (infra/registry/registry.yaml:4-12).
#
# The host side only PACKAGES a build context from the local working tree:
# the app's context files, any extra shared inputs, and that app's existing
# infrastructure/dockerfiles/<app>.Dockerfile at the tarball root. No host
# compiler runs. Kaniko's Job extracts the tarball into a shared emptyDir
# with an init container and builds from there.
#
#   1. Wait for the registry Deployment to be Available.
#   2. Probe GET /v2/csprng/<app>/manifests/latest via a short-lived
#      kubectl port-forward to svc/registry (the pinned ClusterIP is not
#      dialable from the host). 200 -> image present: NO-OP, exit 0, UNLESS
#      FORCE_APP_IMAGE=1.
#   3. 404, or 200 with FORCE_APP_IMAGE=1 -> build the tarball, ensure the
#      build-context PVC, copy the tarball into it via a short-lived helper
#      pod, delete the helper, apply the rendered Kaniko Job, wait for
#      completion (30m), then re-probe and fail if the image is still absent.
#   4. Any other probe result (5xx / unreachable) -> exit 2, fail closed:
#      never rebuild blindly and never claim success.
#
# Force replaces one stale tag; it never deletes registry data or other
# tags, and the post-build re-probe still fail-closes. Concurrency: a Running
# <app>-kaniko Job belongs to another actor — it is waited on, never deleted.
#
# Usage: infrastructure/scripts/ensure-app-image.sh <app> <context-dir>
#   Env (alternative to argv): APP_NAME, APP_CONTEXT_DIR
#   Optional env:
#     APP_CONTEXT_FILES  space-separated allowlist of paths relative to the
#                        context dir (default: whole dir minus known junk).
#                        Signal passes "Cargo.toml build.rs src config" so
#                        gitignored .env and local binaries never enter the
#                        tarball at all.
#     APP_EXTRA_PATHS    space-separated repo-relative shared inputs staged
#                        at the same relative path (Signal passes "proto";
#                        apps/signal/build.rs:7-10 anchors on ../../proto).
#     NAMESPACE          (default csprng)
#     PF_PORT            (default 15502; deliberately distinct from the
#                        Core hook's 15501 so both hooks can run together)
#     FORCE_APP_IMAGE    (default 0; set 1 to replace a stale :latest tag)
#   Exit 0 = image present (found or just built). Exit 1 = build finished
#   but image still absent / build failed. Exit 2 = probe/cluster/arg error.
# Invoked by a Tilt local_resource; also safe to run manually.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

APP="${1:-${APP_NAME:-}}"
CONTEXT_ARG="${2:-${APP_CONTEXT_DIR:-}}"
if [ -z "$APP" ] || [ -z "$CONTEXT_ARG" ]; then
  echo "Usage: $0 <app> <context-dir> (or set APP_NAME / APP_CONTEXT_DIR)" >&2
  exit 2
fi
case "$APP" in
  ''|*[!a-z0-9-]*|-*|*-) echo "Error: app name must be lowercase alphanumeric/hyphen: $APP" >&2; exit 2 ;;
esac
if [[ "$CONTEXT_ARG" = /* ]]; then
  CONTEXT_DIR="$CONTEXT_ARG"
else
  CONTEXT_DIR="$REPO_ROOT/$CONTEXT_ARG"
fi
[ -d "$CONTEXT_DIR" ] || { echo "Error: context dir not found: $CONTEXT_DIR" >&2; exit 2; }

# App-specific context contract lives here, not only in the Tilt cmd string:
# Tilt's local_resource cmd does not reliably propagate inline VAR=value
# assignments to this script, so keep the defaults intrinsic to the app name.
case "$APP" in
  signal)
    APP_CONTEXT_FILES="${APP_CONTEXT_FILES:-Cargo.toml build.rs src config}"
    APP_EXTRA_PATHS="${APP_EXTRA_PATHS:-proto Cargo.lock}"
    ;;
  ai)
    # TKT-428: pyproject.toml:5 pins readme = "README.md"; hatchling's
    # editable build fails without it. Keep this contract intrinsic: Tilt
    # inline VAR=value assignments were proven unreliable (TKT-427).
    APP_CONTEXT_FILES="${APP_CONTEXT_FILES:-pyproject.toml uv.lock src README.md}"
    ;;
esac

NAMESPACE="${NAMESPACE:-csprng}"
PF_PORT="${PF_PORT:-15502}"
FORCE_APP_IMAGE="${FORCE_APP_IMAGE:-0}"
JOB_NAME="${APP}-kaniko"
PVC_NAME="build-context"
HELPER_NAME="${APP}-context-helper"
JOB_TEMPLATE="$REPO_ROOT/infrastructure/kustomize/infra/registry/app-kaniko-job.yaml"
PVC_YAML="$REPO_ROOT/infrastructure/kustomize/data/build-context-pvc.yaml"
DOCKERFILE="$REPO_ROOT/infrastructure/dockerfiles/${APP}.Dockerfile"
[ -f "$JOB_TEMPLATE" ] || { echo "Error: missing Job template: $JOB_TEMPLATE" >&2; exit 2; }
[ -f "$DOCKERFILE" ] || { echo "Error: missing Dockerfile: $DOCKERFILE" >&2; exit 2; }

# Host-side output is under the repo's gitignored tmp/ tree, never committed.
# STAGE_DIR is the tarball root: the Dockerfile and app inputs sit at its top
# level so Kaniko's --context can point at the extracted dir.
BUILD_DIR="$REPO_ROOT/tmp"
STAGE_DIR="$BUILD_DIR/${APP}-image-context"
TARBALL="$BUILD_DIR/${APP}-build-context.tar.gz"
HELPER_YAML="$BUILD_DIR/${APP}-context-helper.yaml"
JOB_YAML="$BUILD_DIR/${APP}-kaniko-job.yaml"

BASE="http://127.0.0.1:${PF_PORT}"
MANIFEST_URL="${BASE}/v2/csprng/${APP}/manifests/latest"
ACCEPT_HDR="Accept: application/vnd.docker.distribution.manifest.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json"

cleanup() {
  if [ -n "${PF_PID:-}" ]; then
    kill "$PF_PID" >/dev/null 2>&1 || true
  fi
  # Best-effort: never leave the short-lived context-copy helper behind.
  if [ "${HELPER_STARTED:-0}" = "1" ]; then
    kubectl -n "$NAMESPACE" delete pod "$HELPER_NAME" --ignore-not-found --wait=false >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

echo "=== ensure-app-image (app: $APP, namespace: $NAMESPACE) ==="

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
if [ "$CODE" = "200" ] && [ "$FORCE_APP_IMAGE" != "1" ]; then
  echo "csprng/${APP}:latest present in registry — no-op."
  exit 0
fi
if [ "$CODE" != "200" ] && [ "$CODE" != "404" ]; then
  echo "Error: unexpected probe status $CODE for csprng/${APP}:latest (want 200 or 404); refusing to rebuild blindly." >&2
  exit 2
fi
if [ "$CODE" = "200" ]; then
  echo "FORCE_APP_IMAGE=1 — stale csprng/${APP}:latest present (200); rebuilding the same tag."
else
  echo "csprng/${APP}:latest absent (404) — repopulating via in-cluster Kaniko Job."
fi

# Concurrency guard: a Running job belongs to another actor — wait for it and
# re-probe instead of deleting it.
ACTIVE="$(kubectl -n "$NAMESPACE" get job "$JOB_NAME" -o jsonpath='{.status.active}' 2>/dev/null || echo '')"
if [ -n "$ACTIVE" ] && [ "$ACTIVE" != "0" ] && [ "$ACTIVE" != "null" ]; then
  echo "Job $JOB_NAME is already Running — waiting for it (not deleting)..."
  kubectl -n "$NAMESPACE" wait --for=condition=complete "job/$JOB_NAME" --timeout=1800s || true
  CODE="$(probe_image)"
  if [ "$CODE" = "200" ]; then
    echo "csprng/${APP}:latest present after in-flight build — no-op."
    exit 0
  fi
  echo "In-flight Job finished but image still absent (probe $CODE) — rebuilding."
fi

# Package the build context from the LOCAL working tree. No host compiler:
# the app Dockerfile compiles inside the Kaniko builder stage.
rm -rf -- "$STAGE_DIR"
mkdir -p "$STAGE_DIR"
if [ -n "${APP_CONTEXT_FILES:-}" ]; then
  # Explicit allowlist: only these paths are staged. No .env, no local binaries.
  for rel in $APP_CONTEXT_FILES; do
    src="$CONTEXT_DIR/$rel"
    [ -e "$src" ] || { echo "Error: context input missing: $src" >&2; exit 2; }
    mkdir -p "$STAGE_DIR/$(dirname "$rel")"
    cp -R "$src" "$STAGE_DIR/$rel"
  done
else
  # Default: whole context minus known local junk; .env is ALWAYS excluded.
  tar -cf - -C "$CONTEXT_DIR" \
    --exclude='./.env' --exclude='.env' --exclude='./target' \
    --exclude='./tmp' --exclude='./node_modules' --exclude='./.git' \
    --exclude='./.cargo' --exclude='./__pycache__' . | tar -xf - -C "$STAGE_DIR"
fi
# Shared inputs (e.g. repo-root proto/ for Signal's build.rs) keep their
# repo-relative path at the tarball root.
for rel in ${APP_EXTRA_PATHS:-}; do
  src="$REPO_ROOT/$rel"
  [ -e "$src" ] || { echo "Error: extra context input missing: $src" >&2; exit 2; }
  mkdir -p "$STAGE_DIR/$(dirname "$rel")"
  cp -R "$src" "$STAGE_DIR/$rel"
done
cp "$DOCKERFILE" "$STAGE_DIR/Dockerfile"
# No cert material in the build context: ConfigMap csprng-dev-ca is mounted
# into the pod at /app/certs.
tar -czf "$TARBALL" -C "$STAGE_DIR" .
echo "Packaged local ${APP} build context: $TARBALL"

# Ensure the build-context PVC exists (plain apply; never --force).
kubectl -n "$NAMESPACE" apply -f "$PVC_YAML"

# Deliver the tarball into the PVC via a short-lived helper pod, then delete
# it so the RWO PVC is free for the Job. The Job's init container extracts
# this tarball into its shared emptyDir workspace (/workspace).
cat > "$HELPER_YAML" <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: $HELPER_NAME
  namespace: $NAMESPACE
spec:
  restartPolicy: Never
  containers:
    - name: helper
      image: busybox:1.36
      command: ['sh', '-c', 'sleep 3600']
      volumeMounts:
        - name: build-context
          mountPath: /context
  volumes:
    - name: build-context
      persistentVolumeClaim:
        claimName: $PVC_NAME
EOF
kubectl -n "$NAMESPACE" delete pod "$HELPER_NAME" --ignore-not-found --grace-period=0 >/dev/null 2>&1 || true
kubectl -n "$NAMESPACE" apply -f "$HELPER_YAML"
HELPER_STARTED=1
kubectl -n "$NAMESPACE" wait --for=condition=ready "pod/$HELPER_NAME" --timeout=180s
kubectl -n "$NAMESPACE" exec "$HELPER_NAME" -- mkdir -p /context
kubectl -n "$NAMESPACE" cp "$TARBALL" "$HELPER_NAME:/context/${APP}-build-context.tar.gz"
kubectl -n "$NAMESPACE" delete pod "$HELPER_NAME" --ignore-not-found
HELPER_STARTED=0

# Render the parameterised Job template (no machine-specific paths in the
# committed YAML), delete a completed/failed predecessor, apply, wait, probe.
sed "s/__APP__/${APP}/g" "$JOB_TEMPLATE" > "$JOB_YAML"
kubectl -n "$NAMESPACE" delete job "$JOB_NAME" --ignore-not-found
kubectl -n "$NAMESPACE" apply -f "$JOB_YAML"
kubectl -n "$NAMESPACE" wait --for=condition=complete "job/$JOB_NAME" --timeout=1800s

CODE="$(probe_image)"
if [ "$CODE" != "200" ]; then
  echo "Error: Job $JOB_NAME complete but csprng/${APP}:latest still absent (probe $CODE)." >&2
  echo "Inspect: kubectl logs -n $NAMESPACE job/$JOB_NAME" >&2
  exit 1
fi
echo "RESULT: OK — csprng/${APP}:latest (and :staging) built in-cluster and present in registry."
