#!/bin/bash
# ensure-signal-secrets.sh - Mirror Signal-only credentials from the
# gitignored apps/signal/.env into a cluster-only Secret (TKT-427, two-tier
# env). Static-verified only by agents; the user runs it via Tilt.
#
# Pattern: fetch-openbao-token.sh's sync_secret (TKT-425), which mirrors the
# Core-only credential set into Secret core-openbao. Signal's pod cannot read
# a host .env file, so credential-shaped keys are delivered as Secret data;
# non-secret keys live in signal-config / csprng-app-env ConfigMaps.
#
# Only key NAMES are logged. Values stay in shell arrays and are handed to
# kubectl --from-literal; nothing is echoed, written into the repo, or baked
# into an image. Absent keys are OMITTED — no value is ever invented.
# Create/update is idempotent (dry-run + apply), so Tilt reruns are safe.
#
# Usage: infrastructure/scripts/ensure-signal-secrets.sh
#   Env: NAMESPACE (default csprng)
#        SIGNAL_ENV_FILE (default <repo>/apps/signal/.env)
#   Exit 0 = Secret mirrored. Exit 1 = no credential values available.
# Invoked by the Tilt `signal-secrets` local_resource; also safe manually.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

NAMESPACE="${NAMESPACE:-csprng}"
ENV_FILE="${SIGNAL_ENV_FILE:-$REPO_ROOT/apps/signal/.env}"
SECRET_NAME="signal-secrets"

if [ ! -f "$ENV_FILE" ]; then
  echo "Error: Signal env file not found: $ENV_FILE" >&2
  exit 1
fi

# Read ONE value from the gitignored host .env by key name. NEVER print it.
env_value() {
  local key="$1"
  grep -m1 "^${key}=" "$ENV_FILE" 2>/dev/null | cut -d= -f2- || true
}

# Add one key to the Secret args. Absent/empty keys are OMITTED; only the key
# NAME is logged, never its value.
SECRET_ARGS=()
add_secret_from_env() {
  local key="$1" value=""
  value="$(env_value "$key")"
  if [ -z "$value" ]; then
    echo "  $key: absent — omitted (no invented value)."
    return 0
  fi
  SECRET_ARGS+=("--from-literal=${key}=${value}")
  echo "  $key: included."
  value=""
}

echo "=== ensure-signal-secrets (namespace: $NAMESPACE, secret: $SECRET_NAME) ==="

# Credential-shaped Signal keys, each with a code read site or a credential
# shape recorded in TKT-427's env-source map. Never add these to a ConfigMap.
for key in \
  OPENBAO_TOKEN \
  CSPRNG_JOIN_TICKET_SECRET \
  CSPRNG_JWT_SECRET \
  CSPRNG_TENANT_ADMIN_ASSERTION_SECRET \
  CSPRNG_TURN_SECRET \
  REDIS_URL \
  CSPRNG_SIGNAL_ASSERTION_KEY; do
  add_secret_from_env "$key"
done

if [ "${#SECRET_ARGS[@]}" -eq 0 ]; then
  echo "Error: no Signal credential values available to mirror into Secret $SECRET_NAME." >&2
  exit 1
fi

kubectl -n "$NAMESPACE" create secret generic "$SECRET_NAME" \
  "${SECRET_ARGS[@]}" --dry-run=client -o yaml | kubectl -n "$NAMESPACE" apply -f -
SECRET_ARGS=()
echo "Cluster Secret $SECRET_NAME updated (keys listed above; values not printed)."
