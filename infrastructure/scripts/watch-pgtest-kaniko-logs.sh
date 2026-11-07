#!/bin/bash
# watch-pgtest-kaniko-logs.sh - Read-only Kaniko Job log watcher (Tilt).
#
# The pgtest-kaniko Job is applied on demand BY ensure-pgtest-image.sh,
# never by Tilt, and stays out of the kustomize resources on purpose
# (see pgtest-kaniko-job.yaml's header). This script is the Tilt-side
# log-visibility path, replacing the former k8s_custom_deploy block:
# a local_resource needs no live Job UID, so it cannot fail with
# 'Build Failed: Resource missing uid: pgtest-kaniko' when the Job
# does not exist yet (or ever, on a warm tilt up).
#
#   - Job absent  -> a single immediate check (TKT-326: the Tilt
#                    local_resource sets no watch window, so a warm
#                    tilt up exits promptly); it prints
#                    "pgtest-kaniko Job not present", exit 0 (clean
#                    no-op; a warm tilt up never rebuilds). Live
#                    streaming of a late-appearing Job is the
#                    accepted loss (see Tiltfile); retained logs
#                    remain available when the Job is present at
#                    check time.
#   - Job present -> stream `kubectl logs -f` for the Job's pod LIVE
#                    to stdout, which Tilt shows as the local_resource's
#                    log output in the UI. If the stream ends before
#                    the Job completes, re-attach; exit 0 only once the
#                    Job has completed (success or failure) and its
#                    logs have been streamed. Already-completed pods
#                    print their retained logs and exit.
#
# This script NEVER applies, deletes, or waits on the Job: it only
# reads (`kubectl get job`, `kubectl get pods`, `kubectl logs`).
# A Running build is never disturbed, and `tilt down` has nothing
# to delete.
#
# Usage: infrastructure/scripts/watch-pgtest-kaniko-logs.sh
#   Env: NAMESPACE (default csprng)
#        JOB_NAME (default pgtest-kaniko)
#        PGTEST_KANIKO_WATCH_SECONDS (default 0): how long to poll for
#          the Job to appear before giving up as a no-op. The Tilt
#          local_resource sets no override, so under Tilt the watcher
#          does a single immediate check and exits promptly (TKT-326:
#          a warm tilt up is a prompt no-op; live streaming of a
#          late-appearing Job is the accepted loss — a short window
#          cannot cover the hook's 120s+60s pre-apply latency anyway).
#          A manual run may set this explicitly for a longer poll.
#          Once the Job is found the watch window no longer applies:
#          the script keeps streaming/re-attaching until the Job
#          completes (success or failure). The expected absent-Job
#          NotFound (`jobs.batch "pgtest-kaniko" not found`) is
#          treated as silently absent — it is the normal case here,
#          not an error — while ANY other kubectl failure (connection
#          refused, forbidden, kubeconfig missing, …) is still printed
#          to stderr: it must stay distinguishable from a genuinely
#          absent Job in the logs.
#        PGTEST_KANIKO_POLL_INTERVAL (default 5): seconds between polls.
#   Exit 0 in all cases: this resource is visibility only and must
#   never fail `tilt up` (a missing or already-finished Job is not
#   an error for anything it gates; nothing gates on it).
set -uo pipefail

NAMESPACE="${NAMESPACE:-csprng}"
JOB_NAME="${JOB_NAME:-pgtest-kaniko}"
WATCH_SECONDS="${PGTEST_KANIKO_WATCH_SECONDS:-0}"
POLL_INTERVAL="${PGTEST_KANIKO_POLL_INTERVAL:-5}"

echo "=== watch-pgtest-kaniko-logs (namespace: $NAMESPACE, job: $JOB_NAME) ==="

# Single immediate check for the Job to appear (default window 0
# under Tilt), then stream its pod's logs live until the Job
# completes. The expected absent-Job
# NotFound is captured and treated as silently absent; ANY other
# kubectl failure is echoed to stderr so a cluster/kubeconfig error
# stays visible and distinguishable from a genuinely absent Job.
ELAPSED=0
while true; do
  JOB_OUT="$(kubectl -n "$NAMESPACE" get job "$JOB_NAME" 2>&1)"
  if [ $? -eq 0 ]; then
    echo "$JOB_OUT"
    break
  fi
  case "$JOB_OUT" in
    *NotFound*|*"\"$JOB_NAME\" not found"*) ;;
    *) printf '%s\n' "$JOB_OUT" >&2 ;;
  esac
  if [ "$ELAPSED" -ge "$WATCH_SECONDS" ]; then
    echo "pgtest-kaniko Job not present — nothing to stream (no-op)."
    exit 0
  fi
  sleep "$POLL_INTERVAL"
  ELAPSED=$((ELAPSED + POLL_INTERVAL))
done

echo "Job $JOB_NAME present — streaming pod logs live (read-only)..."

# Stream/re-attach until the Job has completed (success or failure).
# `kubectl logs -f` blocks live while the pod runs and exits when the
# pod ends; if the stream ends while the Job is still active, loop
# and re-attach instead of exiting early. Read-only throughout.
while true; do
  # Wait for the Job's pod to exist: a just-applied Job may have no
  # pod yet, and `kubectl logs` on a podless Job would error. Bounded
  # per attempt; if no pod appears, re-check Job completion below
  # rather than giving up while the Job is still active.
  POD=""
  ELAPSED=0
  while true; do
    POD="$(kubectl -n "$NAMESPACE" get pods -l "job-name=$JOB_NAME" \
      -o jsonpath='{.items[0].metadata.name}' || true)"
    if [ -n "$POD" ]; then
      break
    fi
    if [ "$ELAPSED" -ge 300 ]; then
      break
    fi
    sleep "$POLL_INTERVAL"
    ELAPSED=$((ELAPSED + POLL_INTERVAL))
  done

  if [ -n "$POD" ]; then
    # Stream until the one-shot pod completes (exits on its own), or
    # print the retained logs of an already-completed pod. Read-only.
    # No output redirection: kubectl errors stay visible in Tilt logs.
    # A logs failure is reported but does not exit (visibility only);
    # the completion check below decides whether to re-attach.
    kubectl -n "$NAMESPACE" logs -f "pod/$POD" || echo "warning: kubectl logs failed for pod/$POD (see error above); re-checking Job status" >&2
  else
    echo "Job $JOB_NAME present but no pod appeared within 300s — re-checking Job status..."
  fi

  # Exit 0 only once the Job has completed (success or failure) and
  # its logs have been streamed. No stderr redirection here either.
  JOB_STATUS="$(kubectl -n "$NAMESPACE" get job "$JOB_NAME" \
    -o jsonpath='{.status.succeeded}/{.status.failed}/{.status.active}')"
  SUCCEEDED="${JOB_STATUS%%/*}"
  REST="${JOB_STATUS#*/}"
  FAILED="${REST%%/*}"
  ACTIVE="${REST##*/}"
  if [ "${SUCCEEDED:-0}" != "0" ] && [ "${SUCCEEDED:-0}" != "<nil>" ] && [ "${SUCCEEDED:-0}" != "null" ]; then
    echo "Job $JOB_NAME completed successfully — logs streamed."
    exit 0
  fi
  if [ "${FAILED:-0}" != "0" ] && [ "${FAILED:-0}" != "<nil>" ] && [ "${FAILED:-0}" != "null" ]; then
    echo "Job $JOB_NAME failed — logs streamed."
    exit 0
  fi
  if [ "${ACTIVE:-0}" = "0" ] || [ "${ACTIVE:-0}" = "<nil>" ] || [ "${ACTIVE:-0}" = "null" ] || [ -z "${ACTIVE:-}" ]; then
    echo "Job $JOB_NAME is no longer active (succeeded=$SUCCEEDED failed=$FAILED active=$ACTIVE) — logs streamed."
    exit 0
  fi
  echo "Job $JOB_NAME still active (active=$ACTIVE) — re-attaching to pod logs..."
  sleep "$POLL_INTERVAL"
done
