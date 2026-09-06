#!/bin/bash
# Generate TLS certificates for infra services (dev only).
# With --mtls: also generates client certs per service for mutual TLS.
# Usage:
#   ./generate-certs.sh [--mtls]
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CERTS_DIR="${CERTS_DIR:-/tmp/csprng-certs}"
NAMESPACE="${NAMESPACE:-csprng}"
MTLS="${MTLS:-false}"

# ---------------------------------------------------------------------------
# Parse flags
# ---------------------------------------------------------------------------
for arg in "$@"; do
  case $arg in
    --mtls) MTLS=true ;;
    *) echo "Unknown flag: $arg" >&2; exit 2 ;;
  esac
done

echo "[certgen] MTLS mode: $MTLS"

mkdir -p "$CERTS_DIR"

cleanup() {
    rm -rf "$CERTS_DIR"
}
trap cleanup EXIT

# ---------------------------------------------------------------------------
# CA
# ---------------------------------------------------------------------------
echo "[certgen] Generating dev CA..."
openssl genrsa -out "$CERTS_DIR/ca.key" 2048 2>/dev/null
openssl req -x509 -new -nodes -sha256 \
    -key "$CERTS_DIR/ca.key" \
    -out "$CERTS_DIR/ca.crt" \
    -subj "/CN=csprng-dev-CA" \
    -days 365 2>/dev/null

# ---------------------------------------------------------------------------
# Per-service server + optional client certs
# ---------------------------------------------------------------------------
for service in postgres nats valkey openbao; do
    echo "[certgen] Generating $service server cert..."
    openssl genrsa -out "$CERTS_DIR/$service.key" 2048 2>/dev/null
    openssl req -new -nodes -sha256 \
        -key "$CERTS_DIR/$service.key" \
        -out "$CERTS_DIR/$service.csr" \
        -subj "/CN=$service.$NAMESPACE.svc" \
        -addext "subjectAltName=DNS:$service.$NAMESPACE.svc,DNS:$service" 2>/dev/null
    openssl x509 -req -sha256 \
        -in "$CERTS_DIR/$service.csr" \
        -CA "$CERTS_DIR/ca.crt" \
        -CAkey "$CERTS_DIR/ca.key" \
        -CAcreateserial \
        -out "$CERTS_DIR/$service.crt" \
        -days 365 2>/dev/null

    if $MTLS; then
        echo "[certgen] Generating $service client cert for mTLS..."
        openssl genrsa -out "$CERTS_DIR/${service}-client.key" 2048 2>/dev/null
        openssl req -new -nodes -sha256 \
            -key "$CERTS_DIR/${service}-client.key" \
            -out "$CERTS_DIR/${service}-client.csr" \
            -subj "/CN=$service-client" \
            -addext "subjectAltName=DNS:$service.$NAMESPACE.svc,DNS:$service" 2>/dev/null
        openssl x509 -req -sha256 \
            -in "$CERTS_DIR/${service}-client.csr" \
            -CA "$CERTS_DIR/ca.crt" \
            -CAkey "$CERTS_DIR/ca.key" \
            -CAcreateserial \
            -out "$CERTS_DIR/${service}-client.crt" \
            -days 365 2>/dev/null
    fi
done

# ---------------------------------------------------------------------------
# Apply to k8s
# ---------------------------------------------------------------------------
echo "[certgen] Creating k8s TLS secrets..."

# CA cert — used by all services and clients to verify peer certs
kubectl create secret generic tls-ca \
    --namespace="$NAMESPACE" \
    --from-file=ca.crt="$CERTS_DIR/ca.crt" \
    --dry-run=client -o yaml | kubectl apply -f -

# Per-service secrets: server cert + key (+ client cert/key if mTLS)
for service in postgres nats valkey openbao; do
    if $MTLS; then
        kubectl create secret tls "${service}-tls" \
            --namespace="$NAMESPACE" \
            --from-file=tls.crt="$CERTS_DIR/${service}.crt" \
            --from-file=tls.key="$CERTS_DIR/${service}.key" \
            --from-file=ca.crt="$CERTS_DIR/ca.crt" \
            --from-file=client.crt="$CERTS_DIR/${service}-client.crt" \
            --from-file=client.key="$CERTS_DIR/${service}-client.key" \
            --dry-run=client -o yaml | kubectl apply -f -
    else
        kubectl create secret tls "${service}-tls" \
            --namespace="$NAMESPACE" \
            --from-file=tls.crt="$CERTS_DIR/${service}.crt" \
            --from-file=tls.key="$CERTS_DIR/${service}.key" \
            --from-file=ca.crt="$CERTS_DIR/ca.crt" \
            --dry-run=client -o yaml | kubectl apply -f -
    fi
    echo "[certgen]   ${service}-tls secret applied"
done

echo "[certgen] Done — TLS secrets created in namespace $NAMESPACE (MTLS=$MTLS)"
