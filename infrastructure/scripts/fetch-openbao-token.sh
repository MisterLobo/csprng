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
# via local shell vars and are never printed. TKT-425 mirrors the CORE-ONLY
# credential set into cluster-only Secret core-openbao via kubectl
# --from-literal: DSN, Valkey URL, OpenBao token and every minting/assertion
# credential, sourced from the gitignored apps/core/.env. Values are NEVER
# echoed or committed; only key NAMES appear in this script's log. The
# mode-600 .env behavior stays unchanged.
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

# Pre-existing documented dev defaults, used ONLY when the gitignored .env has
# no value: DSN credentials from config.go:136 (in-cluster host from the
# former Dockerfile ENV) and the Valkey dev password from valkey.yaml:12-16.
DEV_DATABASE_URL='postgres://csprng_app:csprng-dev@postgres:5432/csprng?sslmode=require&standard_conforming_strings=on&client_encoding=UTF8'
DEV_VALKEY_URL='rediss://default:valkey-dev-password@valkey:6380'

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

# Read ONE value from the gitignored host .env. NEVER print the value.
env_value() {
  local key="$1" file="$REPO_ROOT/apps/core/.env"
  [ -f "$file" ] || return 0
  grep -m1 "^${key}=" "$file" 2>/dev/null | cut -d= -f2- || true
}

# Add one key to the Secret args. Absent keys are OMITTED (never invented);
# only the key NAME is logged. $2 is an optional documented dev fallback.
SECRET_ARGS=()
add_secret_from_env() {
  local key="$1" fallback="${2-}" value=""
  value="$(env_value "$key")"
  if [ -z "$value" ] && [ -n "$fallback" ]; then value="$fallback"; fi
  if [ -z "$value" ]; then
    echo "  $key: absent — omitted (no invented value)."
    return 0
  fi
  SECRET_ARGS+=("--from-literal=${key}=${value}")
  echo "  $key: included."
  value=""
}

# TKT-425: mirror the CORE-ONLY credential set into Secret core-openbao.
# The host .env path only serves native dev; Core inside the cluster has no
# access to it. Secret material is cluster-only: never printed, never written
# into the repo. Create/update is idempotent (dry-run + apply), so reruns of
# this Tilt resource are safe.
sync_secret() {
  SECRET_ARGS=()
  add_secret_from_env OPENBAO_TOKEN "$ROOT_TOKEN"
  # Host .env DSN points at localhost:5432 (native dev); the pod must dial
  # the in-cluster postgres Service. Translate host form before mirroring.
  local dsn=""
  dsn="$(env_value DATABASE_URL)"
  if [ -z "$dsn" ]; then dsn="$DEV_DATABASE_URL"; fi
  dsn="$(printf '%s' "$dsn" | sed -e 's#@localhost:5432/#@postgres:5432/#g' -e 's#@\[::1\]:5432/#@postgres:5432/#g' -e 's#postgres://csprng:#postgres://csprng_app:#')"
  SECRET_ARGS+=("--from-literal=DATABASE_URL=${dsn}")
  echo "  DATABASE_URL: included (in-cluster host)."
  dsn=""
  add_secret_from_env VALKEY_URL "$DEV_VALKEY_URL"
  local key
  # VAULT_TOKEN IS mirrored: credential-shaped by name, even though cmd/core
  # uses OPENBAO_TOKEN (transit.go:104). It must never land in a ConfigMap.
  for key in \
    CSPRNG_JOIN_TICKET_SECRET \
    CSPRNG_TENANT_ADMIN_ASSERTION_SECRET \
    STRIPE_SECRET_KEY \
    STRIPE_WH_SECRET \
    CSPRNG_BOOKING_NOOP_SIGNING_KEY \
    VAULT_TOKEN; do
    add_secret_from_env "$key"
  done
  # Prod boot requires a STABLE availability cursor secret >= 16 bytes
  # (server.go:1073). The host dev .env often carries a short value; derive
  # a deterministic 64-byte hex from it so restarts keep one cursor identity.
  # Never print the source or derived value.
  local cursor=""
  cursor="$(env_value CSPRNG_AVAILABILITY_CURSOR_SECRET)"
  if [ -n "$cursor" ] && [ "${#cursor}" -lt 16 ]; then
    cursor="$(printf '%s' "$cursor" | sha256sum | cut -d' ' -f1)"
    SECRET_ARGS+=("--from-literal=CSPRNG_AVAILABILITY_CURSOR_SECRET=${cursor}")
    echo "  CSPRNG_AVAILABILITY_CURSOR_SECRET: included (derived, stable, 64 bytes)."
    cursor=""
  fi
  if [ "${#SECRET_ARGS[@]}" -eq 0 ]; then
    echo "Error: no Core credential values available to mirror into Secret core-openbao." >&2
    return 1
  fi
  kubectl -n "$NAMESPACE" create secret generic core-openbao \
    "${SECRET_ARGS[@]}" --dry-run=client -o yaml | kubectl -n "$NAMESPACE" apply -f -
  SECRET_ARGS=()
  echo "Cluster Secret core-openbao updated (keys listed above; values not printed)."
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
