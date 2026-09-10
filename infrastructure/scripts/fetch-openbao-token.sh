#!/bin/bash
# fetch-openbao-token.sh - Host-side OpenBao init ceremony + token handoff (TKT-072 redesign).
# Drives init/mounts/.env sync via `kubectl exec` + local shell (no pod-side
# K8s API, no Secret). Key file contract: /openbao/unseal/openbao-init.json
# on the openbao-data PVC, JSON {"unseal_key":"<b64>","root_token":"<b64>"}
# (base64 of raw values). Written ONLY here (host ceremony), read-only for
# the openbao-init sidecar (unseal + mount enables).
# Rerun-safe: key file present -> ensure mounts + overwrite .env
# unconditionally; all other .env lines stay byte-identical. Secrets travel
# via stdin/env only (never argv) and are never printed.
# Usage: ./infrastructure/scripts/fetch-openbao-token.sh
# Invoked by the Tilt `openbao-token` local_resource; also safe to run manually.
# Remote commands are POSIX sh (busybox ash: no arrays, no [[ ]]).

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

# Idempotent check-then-enable of transit/ + secret/ (kv-v2), mirroring the
# sidecar logic. Login pipes the token on stdin (never argv). Warns (returns
# non-zero) when the server is not yet login-ready; the sidecar converges.
ensure_mounts() {
  MOUNTS="$(printf '%s' "$ROOT_TOKEN" | kubectl exec -i -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'export VAULT_ADDR=https://127.0.0.1:8200 VAULT_CACERT=/tls/ca.crt; VAULT_TOKEN=$(cat); bao login -no-print >/dev/null 2>&1 && bao secrets list -format=json' 2>/dev/null || printf '{}')"
  if printf '%s' "$MOUNTS" | grep -q '"transit/"'; then
    echo "mount transit/ present"
  else
    if printf '%s' "$ROOT_TOKEN" | kubectl exec -i -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'export VAULT_ADDR=https://127.0.0.1:8200 VAULT_CACERT=/tls/ca.crt; VAULT_TOKEN=$(cat); bao login -no-print >/dev/null 2>&1 && bao secrets enable -path=transit/ transit >/dev/null' 2>/dev/null; then
      echo "mount transit/ enabled"
    else
      echo "Warning: transit/ enable failed (server may still be sealed; sidecar retries)." >&2
      return 1
    fi
  fi
  if printf '%s' "$MOUNTS" | grep -q '"secret/"'; then
    echo "mount secret/ present"
  else
    if printf '%s' "$ROOT_TOKEN" | kubectl exec -i -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'export VAULT_ADDR=https://127.0.0.1:8200 VAULT_CACERT=/tls/ca.crt; VAULT_TOKEN=$(cat); bao login -no-print >/dev/null 2>&1 && bao secrets enable -path=secret/ -version=2 kv >/dev/null' 2>/dev/null; then
      echo "mount secret/ enabled (kv-v2)"
    else
      echo "Warning: secret/ enable failed (server may still be sealed; sidecar retries)." >&2
      return 1
    fi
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

# (a) Uninitialized + key file absent: run init via exec, capture JSON on the
# HOST, extract unseal key + root token, write the key file, unseal, mounts, .env.
do_init() {
  echo "Server uninitialized and key file absent; initializing via host ceremony..."
  INIT_JSON="$(kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'export VAULT_ADDR=https://127.0.0.1:8200 VAULT_CACERT=/tls/ca.crt; bao operator init -key-shares=1 -key-threshold=1 -format=json')"
  UNSEAL_KEY="$(printf '%s' "$INIT_JSON" | sed -n 's/.*"unseal_keys_b64"[[:space:]]*:[[:space:]]*\["\([^"]*\)".*/\1/p')"
  ROOT_TOKEN="$(printf '%s' "$INIT_JSON" | sed -n 's/.*"root_token"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')"
  INIT_JSON=""
  if [ -z "${UNSEAL_KEY:-}" ] || [ -z "${ROOT_TOKEN:-}" ]; then
    echo "Error: init succeeded but output parse failed; keys NOT stored. Operator recovery required." >&2
    echo "Inspect the init sidecar: kubectl logs -n $NAMESPACE -l app=openbao -c openbao-init" >&2
    return 1
  fi
  printf '{"unseal_key":"%s","root_token":"%s"}\n' \
    "$(printf '%s' "$UNSEAL_KEY" | base64 | tr -d '\n')" \
    "$(printf '%s' "$ROOT_TOKEN" | base64 | tr -d '\n')" \
    | kubectl exec -i -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'mkdir -p /openbao/unseal && cat > /openbao/unseal/openbao-init.json' || true
  # Verify-before-continue: transient exec failures (set -euo pipefail host)
  # can strand an initialized+sealed server with no key file. Never proceed
  # to unseal/mounts/.env on an unverified write.
  WRITE_OK=0
  if kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- test -s "$KEY_FILE" >/dev/null 2>&1; then
    WRITE_OK=1
  else
    for ATTEMPT in 2 3; do
      echo "Warning: key file write verify failed; retrying write (attempt $ATTEMPT/3)..." >&2
      sleep 2
      printf '{"unseal_key":"%s","root_token":"%s"}\n' \
        "$(printf '%s' "$UNSEAL_KEY" | base64 | tr -d '\n')" \
        "$(printf '%s' "$ROOT_TOKEN" | base64 | tr -d '\n')" \
        | kubectl exec -i -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'mkdir -p /openbao/unseal && cat > /openbao/unseal/openbao-init.json' || true
      if kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- test -s "$KEY_FILE" >/dev/null 2>&1; then
        WRITE_OK=1
        break
      fi
    done
  fi
  if [ "$WRITE_OK" -ne 1 ]; then
    echo "Error: key file write FAILED verification after 3 attempts; keys NOT stored. Operator recovery required." >&2
    echo "Inspect the init sidecar: kubectl logs -n $NAMESPACE -l app=openbao -c openbao-init" >&2
    UNSEAL_KEY=""
    ROOT_TOKEN=""
    return 1
  fi
  echo "Key file written to $KEY_FILE (in-pod, mode via volume defaults)."
  # Fresh init leaves the server sealed: unseal with the key on stdin (never argv).
  if printf '%s' "$UNSEAL_KEY" | kubectl exec -i -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'export VAULT_ADDR=https://127.0.0.1:8200 VAULT_CACERT=/tls/ca.crt; bao operator unseal "$(cat)" >/dev/null' 2>/dev/null; then
    echo "Server unsealed."
  else
    echo "Warning: unseal after init failed; sidecar retries." >&2
  fi
  UNSEAL_KEY=""
  ensure_mounts || true
  sync_env
  ROOT_TOKEN=""
}

# (b) Key file present: ensure mounts + ensure .env (overwrite unconditionally).
do_sync() {
  echo "Key file present; ensuring mounts and .env..."
  load_token_from_key_file || return 1
  ensure_mounts || true
  sync_env
  ROOT_TOKEN=""
}

# Bounded loop (~10 min: 120 x 5s). Status poll is the true gate — no pod-Ready wait.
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
    if [ -n "$STATUS_JSON" ] && printf '%s' "$STATUS_JSON" | grep -q '"initialized"[[:space:]]*:[[:space:]]*false'; then
      do_init || exit 1
      exit 0
    fi
  else
    do_sync
    exit 0
  fi
  POLLS=$((POLLS + 1))
  sleep 5
done

echo "Error: key file '$KEY_FILE' did not appear within 600s." >&2
echo "Inspect the init sidecar: kubectl logs -n $NAMESPACE -l app=openbao -c openbao-init" >&2
exit 1
