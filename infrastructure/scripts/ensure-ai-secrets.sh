#!/bin/bash
# ensure-ai-secrets.sh - Mirror AI-only credentials from the gitignored
# apps/ai/.env into a cluster-only Secret (TKT-428, two-tier env).
# Static-verified only by agents; the user runs it via Tilt.
#
# Pattern: ensure-signal-secrets.sh (TKT-427), itself modelled on
# fetch-openbao-token.sh's sync_secret (TKT-425). A pod cannot read a host
# .env file, so credential-shaped keys are delivered as Secret data; non-secret
# keys live in csprng-app-env / ai-config ConfigMaps.
#
# Only key NAMES are logged. Values stay in shell arrays and are handed to
# kubectl --from-literal; nothing is echoed, written into the repo, or baked
# into an image. Absent keys are OMITTED — no value is ever invented. Host
# endpoints are translated to in-cluster DNS before mirroring, and a value
# still carrying a localhost endpoint is omitted (fail closed). Create/update
# is idempotent (dry-run + apply), so Tilt reruns are safe.
#
# Usage: infrastructure/scripts/ensure-ai-secrets.sh
#   Env: NAMESPACE (default csprng)
#        AI_ENV_FILE (default <repo>/apps/ai/.env)
#   Exit 0 = Secret mirrored. Exit 1 = no credential values available.
# Invoked by the Tilt `ai-secrets` local_resource; also safe manually.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

NAMESPACE="${NAMESPACE:-csprng}"
ENV_FILE="${AI_ENV_FILE:-$REPO_ROOT/apps/ai/.env}"
SECRET_NAME="ai-secrets"

if [ ! -f "$ENV_FILE" ]; then
  echo "Error: AI env file not found: $ENV_FILE" >&2
  exit 1
fi

# Read ONE value from the gitignored host .env by key name. NEVER print it.
env_value() {
  local key="$1"
  grep -m1 "^${key}=" "$ENV_FILE" 2>/dev/null | cut -d= -f2- || true
}

# Host-dev endpoints cannot be dialed from a pod. Translate the Valkey host
# (both the URL form `rediss://<creds>@localhost:6380` and the bare
# `localhost:6380` form read at apps/ai/src/embedding_servicer.py:126) to the
# in-cluster Service DNS `valkey:6380` pinned in
# infrastructure/kustomize/infra/env/csprng-app-env.yaml:23 (VALKEY_ADDR).
# Tiltfile:229 forwards both Valkey ports 6379/6380 on the same Service.
translate_endpoint() {
  local value="$1"
  value="$(printf '%s' "$value" | sed -E \
    -e 's#(://[^/@]*@)(localhost|127\.0\.0\.1)#\1valkey#g' \
    -e 's#(^|[^[:alnum:]])localhost:6380#\1valkey:6380#g' \
    -e 's#(^|[^[:alnum:]])127\.0\.0\.1:6380#\1valkey:6380#g')"
  printf '%s' "$value"
}

# Add one key to the Secret args. Absent/empty/untranslated keys are OMITTED;
# only the key NAME is logged, never its value.
SECRET_ARGS=()
add_secret_from_env() {
  local key="$1" value=""
  value="$(env_value "$key")"
  if [ -z "$value" ]; then
    echo "  $key: absent — omitted (no invented value)."
    return 0
  fi
  value="$(translate_endpoint "$value")"
  if printf '%s' "$value" | grep -qE '(localhost|127\.0\.0\.1)'; then
    echo "  $key: omitted — untranslated localhost endpoint (no value printed)."
    return 0
  fi
  SECRET_ARGS+=("--from-literal=${key}=${value}")
  echo "  $key: included."
  value=""
}

echo "=== ensure-ai-secrets (namespace: $NAMESPACE, secret: $SECRET_NAME) ==="

# Credential-shaped AI keys, each with a read site or a credential shape
# recorded in TKT-428's env-source map. Never add these to a ConfigMap:
# CSPRNG_JWT_SECRET (embedding_servicer.py:220),
# REDIS_URL / VALKEY_URL (embedding_servicer.py:126 — URLs carry credentials),
# OPENBAO_TOKEN (env.example:74 — token, credential-shaped by name).
for key in \
  CSPRNG_JWT_SECRET \
  OPENBAO_TOKEN \
  REDIS_URL \
  VALKEY_URL; do
  add_secret_from_env "$key"
done

if [ "${#SECRET_ARGS[@]}" -eq 0 ]; then
  echo "Error: no AI credential values available to mirror into Secret $SECRET_NAME." >&2
  exit 1
fi

kubectl -n "$NAMESPACE" create secret generic "$SECRET_NAME" \
  "${SECRET_ARGS[@]}" --dry-run=client -o yaml | kubectl -n "$NAMESPACE" apply -f -
SECRET_ARGS=()
echo "Cluster Secret $SECRET_NAME updated (keys listed above; values not printed)."
