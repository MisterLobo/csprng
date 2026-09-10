#!/bin/bash
# fetch-openbao-token.sh - Async OpenBao root-token handoff for Tilt (TKT-072).
# Polls Secret `openbao-init` (the true init gate) and copies the root token
# into apps/core/.env as a single OPENBAO_TOKEN= line for native-dev.
# Rerun-safe: overwrites the line unconditionally; all other lines stay
# byte-identical. The token value is never printed.
# Usage: ./infrastructure/scripts/fetch-openbao-token.sh
# Invoked by the Tilt `openbao-token` local_resource; also safe to run manually.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

NAMESPACE="csprng"
SECRET_NAME="openbao-init"

# Poll up to 10 minutes (120 x 5s). Secret poll is the true gate — no pod-Ready wait.
SECRET_OK="false"
POLLS=0
while [ "$POLLS" -lt 120 ]; do
  if kubectl get secret "$SECRET_NAME" -n "$NAMESPACE" >/dev/null 2>&1; then
    SECRET_OK="true"
    break
  fi
  POLLS=$((POLLS + 1))
  sleep 5
done

if [ "$SECRET_OK" != "true" ]; then
  echo "Error: Secret '$SECRET_NAME' did not appear within 600s." >&2
  echo "Inspect the init sidecar: kubectl logs -n csprng -l app=openbao -c openbao-init" >&2
  exit 1
fi

OPENBAO_TOKEN="$(kubectl get secret "$SECRET_NAME" -n "$NAMESPACE" -o 'jsonpath={.data.root_token}' | base64 -d)"
if [ -z "$OPENBAO_TOKEN" ]; then
  echo "Error: Secret '$SECRET_NAME' contains an empty root_token." >&2
  echo "Inspect the init sidecar: kubectl logs -n csprng -l app=openbao -c openbao-init" >&2
  exit 1
fi

if [ ! -d "$REPO_ROOT/apps/core" ]; then
  echo "Error: $REPO_ROOT/apps/core not found; cannot write .env." >&2
  exit 1
fi
CORE_ENV="$REPO_ROOT/apps/core/.env"
[ -f "$CORE_ENV" ] || touch "$CORE_ENV"
OPENBAO_ENV_TMP="$(mktemp)"
awk -v token="$OPENBAO_TOKEN" '
  BEGIN { done = 0 }
  /^OPENBAO_TOKEN=/ { if (!done) { print "OPENBAO_TOKEN=" token; done = 1 } next }
  { print }
  END { if (!done) print "OPENBAO_TOKEN=" token }
' "$CORE_ENV" > "$OPENBAO_ENV_TMP"
mv "$OPENBAO_ENV_TMP" "$CORE_ENV"
chmod 600 "$CORE_ENV"
unset OPENBAO_TOKEN
echo "OpenBao root token written to apps/core/.env (OPENBAO_TOKEN set, file mode 600)."
