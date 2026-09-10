#!/bin/bash
# fetch-openbao-token.sh - Host-side OpenBao readiness wait (TKT-072 manual delivery).
# The sidecar `openbao-init` owns init → auto-unseal → key-file write
# (/openbao/unseal/openbao-init.json on the openbao-data PVC, JSON
# {"unseal_key":"<b64>","root_token":"<b64>"} base64 of raw values) + login
# via token-from-keyfile → mounts (bao CLI only). This script ONLY waits for
# the key file, then ensures mounts via login with the token-from-keyfile.
# It NEVER writes .env and NEVER prints the token. Token delivery is MANUAL
# via infrastructure/scripts/openbao-status.sh (operator eyes, dev-only).
# Usage: ./infrastructure/scripts/fetch-openbao-token.sh
# Invoked by the Tilt `openbao-token` local_resource; also safe to run manually.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

NAMESPACE="csprng"
DEPLOY="deploy/openbao"
CONTAINER="openbao"
KEY_FILE="/openbao/unseal/openbao-init.json"
DATA_DIR="/openbao/data"

# Dev-only escape hatch: wipe pod + PVC, then run the normal ceremony fresh.
# Default path (no flag) never deletes anything.
if [ "${1:-}" = "--reset" ]; then
  echo "WARNING: --reset DEV-ONLY: deleting OpenBao pod + PVC openbao-data; ALL keys/data will be DESTROYED." >&2
  kubectl -n "$NAMESPACE" scale deploy/openbao --replicas=0
  kubectl -n "$NAMESPACE" wait --for=delete pod -l app=openbao --timeout=120s || true
  kubectl -n "$NAMESPACE" delete pvc openbao-data
  echo "Reset complete; running normal ceremony fresh..."
  if [ "$(kubectl -n "$NAMESPACE" get "$DEPLOY" -o jsonpath='{.spec.replicas}' 2>/dev/null || echo 1)" = "0" ]; then
    echo "re-run setup-local.sh to restore replicas"
    exit 0
  fi
fi

# Remote `bao status -format=json` (empty on failure; caller retries).
# TLS env inlined (host never logs in; sidecar owns mounts).
remote_status() {
  kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'export VAULT_ADDR=https://127.0.0.1:8200 VAULT_CACERT=/tls/ca.crt; bao status -format=json' 2>/dev/null || true
}

key_file_present() {
  kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- test -f "$KEY_FILE" >/dev/null 2>&1
}

data_dir_nonempty() {
  kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'test -n "$(ls -A /openbao/data 2>/dev/null)"' >/dev/null 2>&1
}

# $1=key-file JSON; $2=field name; echoes base64-decoded raw value (empty on failure).
key_field() {
  printf '%s' "$1" | grep -o "\"$2\"[[:space:]]*:[[:space:]]*\"[^\"]*\"" | head -n 1 | cut -d'"' -f4 | base64 -d 2>/dev/null || true
}

# Ensure required mounts exist via login with the token-from-keyfile
# ($ROOT_TOKEN set). Mirrors the sidecar enable_mounts; token never printed.
ensure_mounts() {
  kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c '
    export VAULT_ADDR=https://127.0.0.1:8200 VAULT_CACERT=/tls/ca.crt
    bao login -no-print "$0" >/dev/null 2>&1 || exit 1
    MOUNTS=$(bao secrets list -format=json 2>/dev/null || printf "{}")
    if ! printf "%s" "$MOUNTS" | grep -q "\"transit/\""; then
      bao secrets enable -path=transit/ transit >/dev/null 2>&1 || exit 1
    fi
    if ! printf "%s" "$MOUNTS" | grep -q "\"secret/\""; then
      bao secrets enable -path=secret/ -version=2 kv >/dev/null 2>&1 || exit 1
    fi
  ' "$ROOT_TOKEN"
}

# Bounded wait loop (~10 min: 120 x 5s). The sidecar owns init/unseal/mounts;
# this loop only waits for the key file, then ensures mounts via login.
POLLS=0
while [ "$POLLS" -lt 120 ]; do
  # Terminal fast branch FIRST each iteration: initialized server + key file
  # absent + data dir non-empty = keys unrecoverable; exit now, never burn
  # the 10-min poll on this state.
  if ! key_file_present; then
    STATUS_JSON="$(remote_status)"
    if printf '%s' "$STATUS_JSON" | grep -q '"initialized"[[:space:]]*:[[:space:]]*true' && data_dir_nonempty; then
      echo "Error: keys unrecoverable (initialized server, no key file). To start over: kubectl -n csprng scale deploy/openbao --replicas=0 && kubectl -n csprng delete pvc openbao-data && re-run setup-local.sh" >&2
      exit 1
    fi
  else
    KEY_JSON="$(kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- cat "$KEY_FILE" 2>/dev/null || true)"
    ROOT_TOKEN="$(key_field "$KEY_JSON" root_token)"
    KEY_JSON=""
    if [ -z "${ROOT_TOKEN:-}" ]; then
      echo "Error: key file '$KEY_FILE' present but root_token unreadable." >&2
      echo "Inspect the init sidecar: kubectl logs -n $NAMESPACE -l app=openbao -c openbao-init" >&2
      exit 1
    fi
    if ! ensure_mounts; then
      echo "Error: login/mount check failed after key file appeared." >&2
      echo "Inspect the init sidecar: kubectl logs -n $NAMESPACE -l app=openbao -c openbao-init" >&2
      ROOT_TOKEN=""
      exit 1
    fi
    ROOT_TOKEN=""
    echo "OpenBao key file present; mounts ensured (no .env writes; token manual via openbao-status.sh)."
    exit 0
  fi
  POLLS=$((POLLS + 1))
  sleep 5
done

echo "Error: key file '$KEY_FILE' did not appear within 600s." >&2
echo "Inspect the init sidecar: kubectl logs -n $NAMESPACE -l app=openbao -c openbao-init" >&2
exit 1
