#!/bin/bash
# ensure-core-image.sh - Idempotent Core image build/push (Tilt hook, TKT-425).
# Static-verified only by agents; the user runs it via Tilt.
#
# Core's image is built IN-CLUSTER by Kaniko and pushed straight to the pinned
# in-cluster registry Service DNS (10.43.109.94:5000). A host `docker_build`
# push to localhost:5000 cannot work: the shell's rootless dockerd is in its
# own network namespace (infra/registry/registry.yaml:4-12).
#
# The host side of this hook only packages a build context from the LOCAL
# working tree: a tarball of apps/core's go.mod, go.sum, cmd/, internal/ plus
# the EXISTING infrastructure/dockerfiles/core.Dockerfile at the tarball root.
# No Go toolchain runs on the host: core.Dockerfile already builds a static
# CGO_ENABLED=0 binary in its Go 1.26 builder stage (TKT-423), so the
# glibc(host)-vs-musl(alpine) interpreter failure cannot occur. Kaniko's Job
# extracts the tarball into a shared emptyDir with an init container and
# builds from there.
#
#   1. Wait for the registry Deployment to be Available.
#   2. Probe GET /v2/csprng/core/manifests/latest via a short-lived
#      kubectl port-forward to svc/registry (the pinned ClusterIP is not
#      dialable from the host). 200 -> image present: NO-OP, exit 0, UNLESS
#      FORCE_CORE_IMAGE=1 (see below).
#   3. 404, or 200 with FORCE_CORE_IMAGE=1 -> build the tarball, ensure the
#      build-context PVC, copy the tarball into it via a short-lived helper
#      pod, delete the helper, apply the Core Kaniko Job, wait for completion
#      (30m), then re-probe and fail if the image is still absent.
#   4. Any other probe result (5xx / unreachable) -> exit 2, fail closed:
#      never rebuild blindly and never claim success.
#
# FORCE_CORE_IMAGE=1 exists because a stale `:latest` left by an EARLIER FAILED
# build (e.g. the glibc/musl `exec /app/core: no such file or directory`
# image) answers 200 and would otherwise block a corrected build forever.
# Force replaces that one tag by rebuilding it — it never deletes registry
# data, never touches other tags, and the post-build re-probe still fail-closes.
# Default (unset/0) is byte-identical behavior: 200 still no-ops and exits 0.
#
# Concurrency: if a core-kaniko Job is already Running (e.g. a manual rebuild
# in flight), it is NOT deleted - the script waits for it and re-probes, so
# two actors never collide on the Job.
#
# Usage: infrastructure/scripts/ensure-core-image.sh
#   Env: NAMESPACE (default csprng), PF_PORT (default 15501, host-side port
#     for the short-lived registry port-forward; deliberately different from
#     the pgtest-image hook's 15500 so the two hooks can run together),
#     FORCE_CORE_IMAGE (default 0; set to 1 to skip the 200 no-op and rebuild
#     the same :latest tag over a stale image).
#   Exit 0 = image present (found or just built). Exit 1 = build finished
#   but image still absent / build failed. Exit 2 = probe/cluster error.
# Invoked by the Tilt `core-image` local_resource; also safe to run manually.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

NAMESPACE="${NAMESPACE:-csprng}"
PF_PORT="${PF_PORT:-15501}"
FORCE_CORE_IMAGE="${FORCE_CORE_IMAGE:-0}"
JOB_NAME="core-kaniko"
PVC_NAME="build-context"
HELPER_NAME="core-context-helper"
JOB_YAML="$REPO_ROOT/infrastructure/kustomize/infra/registry/core-kaniko-job.yaml"
PVC_YAML="$REPO_ROOT/infrastructure/kustomize/data/build-context-pvc.yaml"
DOCKERFILE="$REPO_ROOT/infrastructure/dockerfiles/core.Dockerfile"
DEV_CA="$REPO_ROOT/infrastructure/certs/dev-ca.crt"

# All host-side output is under the repo's gitignored tmp/ tree, never
# committed. STAGE_DIR is the tarball root: the Dockerfile and Go inputs sit
# at its top level so Kaniko's --context can point at the extracted dir.
BUILD_DIR="$REPO_ROOT/tmp"
STAGE_DIR="$BUILD_DIR/core-image-context"
TARBALL="$BUILD_DIR/core-build-context.tar.gz"
HELPER_YAML="$BUILD_DIR/core-context-helper.yaml"

BASE="http://127.0.0.1:${PF_PORT}"
MANIFEST_URL="${BASE}/v2/csprng/core/manifests/latest"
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

echo "=== ensure-core-image (namespace: $NAMESPACE) ==="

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
# Default: 200 is a no-op. FORCE_CORE_IMAGE=1 deliberately walks past it so a
# stale image from a failed earlier build can be replaced without wiping the
# registry PVC or any other tag.
if [ "$CODE" = "200" ] && [ "$FORCE_CORE_IMAGE" != "1" ]; then
  echo "csprng/core:latest present in registry — no-op."
  exit 0
fi
if [ "$CODE" != "200" ] && [ "$CODE" != "404" ]; then
  echo "Error: unexpected probe status $CODE for csprng/core:latest (want 200 or 404); refusing to rebuild blindly." >&2
  exit 2
fi
if [ "$CODE" = "200" ]; then
  echo "FORCE_CORE_IMAGE=1 — stale csprng/core:latest present (200); rebuilding the same tag."
else
  echo "csprng/core:latest absent (404) — repopulating via in-cluster Kaniko Job."
fi

# 4a. Concurrency guard: a Running job belongs to another actor — wait for
#     it instead of deleting it, then re-probe.
ACTIVE="$(kubectl -n "$NAMESPACE" get job "$JOB_NAME" -o jsonpath='{.status.active}' 2>/dev/null || echo '')"
if [ -n "$ACTIVE" ] && [ "$ACTIVE" != "0" ] && [ "$ACTIVE" != "null" ]; then
  echo "Job $JOB_NAME is already Running — waiting for it (not deleting)..."
  kubectl -n "$NAMESPACE" wait --for=condition=complete "job/$JOB_NAME" --timeout=1800s || true
  CODE="$(probe_image)"
  if [ "$CODE" = "200" ]; then
    echo "csprng/core:latest present after in-flight build — no-op."
    exit 0
  fi
  echo "In-flight Job finished but image still absent (probe $CODE) — rebuilding."
fi

# 4b. Package the build context from the LOCAL working tree. No host Go
#     toolchain: core.Dockerfile's Go 1.26 builder compiles CGO_ENABLED=0.
rm -rf -- "$STAGE_DIR"
mkdir -p "$STAGE_DIR/cmd" "$STAGE_DIR/internal" "$STAGE_DIR/certs"
cp "$DOCKERFILE" "$STAGE_DIR/Dockerfile"
cp "$REPO_ROOT/apps/core/go.mod" "$STAGE_DIR/go.mod"
cp "$REPO_ROOT/apps/core/go.sum" "$STAGE_DIR/go.sum"
cp -R "$REPO_ROOT/apps/core/cmd/." "$STAGE_DIR/cmd/"
cp -R "$REPO_ROOT/apps/core/internal/." "$STAGE_DIR/internal/"
# The Dockerfile COPYs certs/dev-ca.crt into the runtime image for
# OPENBAO_CACERT / VALKEY_TLS_CA. The certs dir is gitignored and generated by
# setup-local.sh; fail closed if absent so the build never ships a broken-TLS
# image (dev.sh warns-and-continues for native dev, but the image has no
# host-side cert regeneration).
if [ ! -s "$DEV_CA" ]; then
  echo "Error: dev CA $DEV_CA is missing; run setup-local.sh to generate certs." >&2
  exit 1
fi
cp "$DEV_CA" "$STAGE_DIR/certs/dev-ca.crt"
tar -czf "$TARBALL" -C "$STAGE_DIR" .
echo "Packaged local Core build context: $TARBALL"

# 4c. Ensure the build-context PVC exists (plain apply; never --force).
kubectl -n "$NAMESPACE" apply -f "$PVC_YAML"

# 4d. Deliver the tarball into the PVC via a short-lived helper pod, then
#     delete it so the RWO PVC is free for the Job. The Job's init container
#     extracts this tarball into its shared emptyDir workspace (/workspace).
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
kubectl -n "$NAMESPACE" cp "$TARBALL" "$HELPER_NAME:/context/core-build-context.tar.gz"
kubectl -n "$NAMESPACE" delete pod "$HELPER_NAME" --ignore-not-found
HELPER_STARTED=0

# 4e. Absent only: apply the Job (delete a completed/failed predecessor
#     first), wait for completion (30m), then re-probe.
kubectl -n "$NAMESPACE" delete job "$JOB_NAME" --ignore-not-found
kubectl -n "$NAMESPACE" apply -f "$JOB_YAML"
kubectl -n "$NAMESPACE" wait --for=condition=complete "job/$JOB_NAME" --timeout=1800s

CODE="$(probe_image)"
if [ "$CODE" != "200" ]; then
  echo "Error: Job $JOB_NAME complete but csprng/core:latest still absent (probe $CODE)." >&2
  echo "Inspect: kubectl logs -n $NAMESPACE job/$JOB_NAME" >&2
  exit 1
fi
echo "RESULT: OK — csprng/core:latest (and :staging) built in-cluster and present in registry."
