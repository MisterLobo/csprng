#!/bin/bash
# fetch-openbao-token.sh - Host-side copy-only token handoff (TKT-072 single-authority sidecar).
# The openbao-init SIDECAR is the SINGLE init authority (init → auto-unseal →
# mount enables, pod-local via `bao` CLI only); this host script NEVER inits,
# unseals, or enables mounts — it only waits for the key file then copies the
# root token to apps/core/.env. Key file contract: /openbao/unseal/openbao-init.json
# on the openbao-data PVC, JSON {"unseal_key":"<b64>","root_token":"<b64>"}
# (base64 of raw values). Written ONLY by the sidecar (pod-local write, no
# exec boundary); read-only for this host copy path.
# Rerun-safe: key file present -> overwrite .env OPENBAO_TOKEN line
# unconditionally; all other .env lines stay byte-identical. Secrets travel
# via local shell vars and are never printed. TKT-425 adds ONE exception: the
# cluster-only Secret core-openbao is delivered via kubectl --from-literal so
# the in-cluster Core pod can read the same token through secretKeyRef; it is
# never echoed and never written into a committed file. The mode-600 .env
# behavior stays unchanged.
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
# TLS env inlined in every remote string.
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

# Reads the root token from the in-pod key file into $ROOT_TOKEN (never printed).
load_token_from_key_file() {
  KEY_JSON="$(kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- cat "$KEY_FILE" 2>/dev/null || true)"
  ROOT_TOKEN="$(key_field "$KEY_JSON" root_token)"
  KEY_JSON=""
  if [ -z "${ROOT_TOKEN:-}" ]; then
    echo "Error: key file '$KEY_FILE' present but root_token unreadable." >&2
    echo "Inspect the init sidecar: kubectl logs -n $NAMESPACE -l app=openbao -c openbao-init" >&2
    return 1
  fi
}

# Overwrites the single OPENBAO_TOKEN= line in apps/core/.env ($ROOT_TOKEN set).
sync_env() {
  if [ ! -d "$REPO_ROOT/apps/core" ]; then
    echo "Error: $REPO_ROOT/apps/core not found; cannot write .env." >&2
    return 1
  fi
  CORE_ENV="$REPO_ROOT/apps/core/.env"
  [ -f "$CORE_ENV" ] || touch "$CORE_ENV"
  OPENBAO_ENV_TMP="$(mktemp)"
  awk -v token="$ROOT_TOKEN" '
    BEGIN { done = 0 }
    /^OPENBAO_TOKEN=/ { if (!done) { print "OPENBAO_TOKEN=" token; done = 1 } next }
    { print }
    END { if (!done) print "OPENBAO_TOKEN=" token }
  ' "$CORE_ENV" > "$OPENBAO_ENV_TMP"
  mv "$OPENBAO_ENV_TMP" "$CORE_ENV"
  chmod 600 "$CORE_ENV"
  echo "OpenBao root token written to apps/core/.env (OPENBAO_TOKEN set, file mode 600)."
}

# TKT-425: mirror the SAME root token into the in-cluster Secret core-openbao.
# The host .env path only serves native dev; Core inside the cluster has no
# access to it and needs the token for the OpenBao Transit client
# (server.go:1782 -> transit.go:104 client.SetToken). Secret material is
# cluster-only: never printed, never written into the repo. Create/update is
# idempotent (dry-run + apply), so reruns of this Tilt resource are safe.
sync_secret() {
  kubectl -n "$NAMESPACE" create secret generic core-openbao \
    --from-literal="OPENBAO_TOKEN=$ROOT_TOKEN" \
    --dry-run=client -o yaml | kubectl -n "$NAMESPACE" apply -f -
  echo "OpenBao root token mirrored to cluster Secret core-openbao (not printed)."
}

# Copy-only loop (~10 min: 120 x 5s). Status poll is the true gate — no pod-Ready wait.
# The sidecar owns init/unseal/enables; here: key present -> copy token to
# .env; else terminal keyless check -> else poll.
POLLS=0
while [ "$POLLS" -lt 120 ]; do
  if key_file_present; then
    echo "Key file present; copying token to .env..."
    load_token_from_key_file || exit 1
    sync_env
    sync_secret
    ROOT_TOKEN=""
    exit 0
  fi
  # Terminal fast branch each iteration: initialized server + key file
  # absent + data dir non-empty = keys unrecoverable; exit now, never burn
  # the 10-min poll on this state.
  STATUS_JSON="$(remote_status)"
  if printf '%s' "$STATUS_JSON" | grep -q '"initialized"[[:space:]]*:[[:space:]]*true' && data_dir_nonempty; then
    echo "Error: keys unrecoverable (initialized server, no key file). To start over: kubectl -n csprng scale deploy/openbao --replicas=0 && kubectl -n csprng delete pvc openbao-data && re-run setup-local.sh" >&2
    exit 1
  fi
  POLLS=$((POLLS + 1))
  sleep 5
done

echo "Error: key file '$KEY_FILE' did not appear within 600s." >&2
echo "Inspect the init sidecar: kubectl logs -n $NAMESPACE -l app=openbao -c openbao-init" >&2
exit 1
