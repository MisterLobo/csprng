#!/bin/bash
# openbao-status.sh - Manual OpenBao token delivery (TKT-072 raft world).
# READ-ONLY: prints only, writes nothing — no .env writes, no file exports.
# Token printed to terminal is INTENDED (operator eyes, dev-only).
# Usage: infrastructure/scripts/openbao-status.sh
#   Prints Initialized/Sealed state, then — if the key file exists — the
#   root token as `export OPENBAO_TOKEN=<token>` on the FINAL line.
set -euo pipefail

NAMESPACE="${NAMESPACE:-csprng}"
DEPLOY="deploy/openbao"
CONTAINER="openbao"
KEY_FILE="/openbao/unseal/openbao-init.json"

STATUS_JSON="$(kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- sh -c 'export VAULT_ADDR=https://127.0.0.1:8200 VAULT_CACERT=/tls/ca.crt; bao status -format=json' 2>/dev/null || true)"

if printf '%s' "$STATUS_JSON" | grep -q '"initialized"[[:space:]]*:[[:space:]]*true'; then
  INITIALIZED="true"
elif printf '%s' "$STATUS_JSON" | grep -q '"initialized"[[:space:]]*:[[:space:]]*false'; then
  INITIALIZED="false"
else
  INITIALIZED="unknown"
fi
if printf '%s' "$STATUS_JSON" | grep -q '"sealed"[[:space:]]*:[[:space:]]*true'; then
  SEALED="true"
elif printf '%s' "$STATUS_JSON" | grep -q '"sealed"[[:space:]]*:[[:space:]]*false'; then
  SEALED="false"
else
  SEALED="unknown"
fi

echo "=== OpenBao Status ==="
echo "Initialized: $INITIALIZED, Sealed: $SEALED"

if [ "$INITIALIZED" = "false" ]; then
  echo "ceremony running, re-run this script"
  exit 0
fi

if [ "$SEALED" = "true" ]; then
  echo "waiting on sidecar unseal"
fi

if ! kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- test -f "$KEY_FILE" >/dev/null 2>&1; then
  echo "key file absent; ceremony running, re-run this script"
  exit 0
fi

ROOT_TOKEN="$(kubectl exec -n "$NAMESPACE" "$DEPLOY" -c "$CONTAINER" -- cat "$KEY_FILE" 2>/dev/null | grep -o '"root_token"[[:space:]]*:[[:space:]]*"[^"]*"' | head -n 1 | cut -d'"' -f4 | base64 -d 2>/dev/null || true)"
if [ -z "${ROOT_TOKEN:-}" ]; then
  echo "key file present but root_token unreadable; re-run this script" >&2
  exit 1
fi

echo "dev CA: infrastructure/certs/dev-ca.crt (generated)"
echo "after exporting, login via: kubectl exec -n csprng deploy/openbao -c openbao -- bao login"
echo "export OPENBAO_TOKEN=$ROOT_TOKEN"
