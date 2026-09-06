#!/bin/bash
# Print OpenBao vault status and root token from the running pod.
set -euo pipefail

NAMESPACE="${NAMESPACE:-csprng}"
POD_NAME="${POD_NAME:-}"

# Find pod if not specified
if [ -z "$POD_NAME" ]; then
    POD_NAME=$(kubectl get pod -n "$NAMESPACE" -l app=openbao \
        -o jsonpath='{.items[0].metadata.name}' 2>/dev/null)
fi

if [ -z "$POD_NAME" ]; then
    echo "[openbao-status] No openbao pod found in namespace $NAMESPACE" >&2
    exit 1
fi

PHASE=$(kubectl get pod -n "$NAMESPACE" "$POD_NAME" \
    -o jsonpath='{.status.phase}' 2>/dev/null)

LOGS=$(kubectl logs -n "$NAMESPACE" "$POD_NAME" 2>/dev/null)

ROOT_TOKEN=$(echo "$LOGS" | grep -m1 "Root Token:" | sed 's/.*Root Token: //')
UNSEAL_KEY=$(echo "$LOGS" | grep -m1 "Unseal Key:" | sed 's/.*Unseal Key: //')
VERSION=$(echo "$LOGS" | grep -m1 "OpenBao v" | sed 's/.*OpenBao //' | awk '{print $1}')

echo "=== OpenBao Status ==="
echo "  Pod:       $POD_NAME"
echo "  Phase:     $PHASE"
echo "  Version:   $VERSION"
echo "  Root Token: $ROOT_TOKEN"
echo ""
echo "CLI access:"
echo "  kubectl exec -n $NAMESPACE $POD_NAME -- ao login $ROOT_TOKEN"
echo "  kubectl exec -n $NAMESPACE $POD_NAME -- ao status"
