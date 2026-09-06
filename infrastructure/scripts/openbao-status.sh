#!/bin/bash
# Print OpenBao vault status, root token, and CA cert.
# Exports the TLS CA to infrastructure/certs/openbao-ca.crt for app use.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NAMESPACE="${NAMESPACE:-csprng}"
CERTS_OUT_DIR="${CERTS_OUT_DIR:-$(pwd)/infrastructure/certs}"

POD_NAME=$(kubectl get pod -n "$NAMESPACE" -l app=openbao \
    -o jsonpath='{.items[0].metadata.name}' 2>/dev/null)

if [ -z "$POD_NAME" ]; then
    echo "[openbao-status] No openbao pod found in namespace $NAMESPACE" >&2
    exit 1
fi

PHASE=$(kubectl get pod -n "$NAMESPACE" "$POD_NAME" \
    -o jsonpath='{.status.phase}' 2>/dev/null)

LOGS=$(kubectl logs -n "$NAMESPACE" "$POD_NAME" 2>/dev/null)

ROOT_TOKEN=$(echo "$LOGS" | grep -m1 "Root Token:" | sed 's/.*Root Token: //')
UNSEAL_KEY=$(echo "$LOGS" | grep -m1 "Unseal Key:" | sed 's/.*Unseal Key: //')
CA_CERT_PATH=$(echo "$LOGS" | grep -m1 "BAO_CACERT=" | sed "s/.*BAO_CACERT='//" | sed "s/'.*//")
VERSION=$(echo "$LOGS" | grep -m1 "OpenBao v" | sed 's/.*OpenBao //' | awk '{print $1}')

echo "=== OpenBao Status ==="
echo "  Pod:       $POD_NAME"
echo "  Phase:     $PHASE"
echo "  Version:   $VERSION"
echo "  Root Token: $ROOT_TOKEN"
echo ""

# Export CA cert to filesystem for app use.
# The auto-generated CA is at /tmp/vault-tls*/vault-ca.pem inside the pod.
mkdir -p "$CERTS_OUT_DIR"

if [ -n "$CA_CERT_PATH" ]; then
    if kubectl exec -n "$NAMESPACE" "$POD_NAME" -- \
            test -f "$CA_CERT_PATH" 2>/dev/null; then
        kubectl exec -n "$NAMESPACE" "$POD_NAME" -- \
            cat "$CA_CERT_PATH" > "$CERTS_OUT_DIR/openbao-ca.crt" 2>/dev/null
        echo "[openbao-status] CA exported to $CERTS_OUT_DIR/openbao-ca.crt"
    else
        echo "[openbao-status] WARNING: CA cert not yet available at $CA_CERT_PATH (pod may still be starting)"
    fi
else
    echo "[openbao-status] WARNING: Could not determine CA cert path from logs"
fi

echo ""
echo "CLI access:"
echo "  kubectl exec -n $NAMESPACE $POD_NAME -- ao login $ROOT_TOKEN"
echo "  kubectl exec -n $NAMESPACE $POD_NAME -- ao status"
echo ""
echo "CA for app TLS:"
echo "  cat $CERTS_OUT_DIR/openbao-ca.crt"
