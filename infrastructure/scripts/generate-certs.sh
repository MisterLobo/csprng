#!/bin/bash
# Generate TLS certificates for infra services (dev only).
# With --mtls: also generates client certs per service for mutual TLS.
# Usage:
#   ./generate-certs.sh [--mtls]
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CERTS_DIR="${CERTS_DIR:-/tmp/csprng-certs}"
CERTS_OUT_DIR="${CERTS_OUT_DIR:-$(pwd)/infrastructure/certs}"
NAMESPACE="${NAMESPACE:-csprng}"
MTLS="${MTLS:-false}"

# ---------------------------------------------------------------------------
# Parse flags
# ---------------------------------------------------------------------------
SERVICES=""
remaining=()
while [ $# -gt 0 ]; do
  case "$1" in
    --mtls) MTLS=true; shift ;;
    --services|--services=*)
      if [[ "$1" == *=* ]]; then
        SERVICES="${1#*=}"
      else
        SERVICES="$2"
        shift
      fi
      shift ;;
    *) remaining+=("$1"); shift ;;
  esac
done
set -- "${remaining[@]}"

# Default services if none specified
if [ -z "$SERVICES" ]; then
  SERVICES="postgres nats valkey openbao"
else
  # Convert comma-separated to space-separated
  SERVICES="${SERVICES//,/ }"
fi

echo "[certgen] MTLS mode: $MTLS"
echo "[certgen] CERTS_DIR=$CERTS_DIR"

mkdir -p "$CERTS_DIR"

# Cleanup on normal exit only — preserves certs for debugging on failure
failed=0
cleanup_on_exit() {
    if [ $failed -eq 0 ]; then
        rm -rf "$CERTS_DIR"
    else
        echo "[certgen] Leaving certs in $CERTS_DIR for debugging (failed=$failed)"
    fi
}
trap 'failed=$?; cleanup_on_exit' EXIT

# ---------------------------------------------------------------------------
# CA
# ---------------------------------------------------------------------------
echo "[certgen] Generating dev CA..."
openssl genrsa -out "$CERTS_DIR/ca.key" 2048
openssl req -x509 -new -nodes -sha256 \
    -key "$CERTS_DIR/ca.key" \
    -out "$CERTS_DIR/ca.crt" \
    -subj "/CN=csprng-dev-CA" \
    -days 365

# ---------------------------------------------------------------------------
# Per-service server + optional client certs.
# openbao is excluded — it uses -dev-tls which auto-generates its own CA/certs.
OPENSSL_EXT_FILE="$CERTS_DIR/openssl-exts.cnf"

for service in $SERVICES; do
    echo "[certgen] Generating $service server cert..."

    # Write per-service SAN extension config (openssl req -addext is not portable)
    cat > "$OPENSSL_EXT_FILE" <<EOF
[v3_san]
subjectAltName = DNS:${service}.${NAMESPACE}.svc,DNS:${service},DNS:localhost,IP:127.0.0.1
EOF

    # Generate key + CSR + signed cert with SAN
    openssl genrsa -out "$CERTS_DIR/${service}.key" 2048
    openssl req -new -nodes -sha256 \
        -key "$CERTS_DIR/${service}.key" \
        -out "$CERTS_DIR/${service}.csr" \
        -subj "/CN=${service}.${NAMESPACE}.svc"
    openssl x509 -req -sha256 \
        -in "$CERTS_DIR/${service}.csr" \
        -CA "$CERTS_DIR/ca.crt" \
        -CAkey "$CERTS_DIR/ca.key" \
        -CAcreateserial \
        -out "$CERTS_DIR/${service}.crt" \
        -days 365 \
        -extfile "$OPENSSL_EXT_FILE" \
        -extensions v3_san

    if $MTLS; then
        echo "[certgen] Generating $service client cert for mTLS..."
        openssl genrsa -out "$CERTS_DIR/${service}-client.key" 2048
        openssl req -new -nodes -sha256 \
            -key "$CERTS_DIR/${service}-client.key" \
            -out "$CERTS_DIR/${service}-client.csr" \
            -subj "/CN=${service}-client"
        openssl x509 -req -sha256 \
            -in "$CERTS_DIR/${service}-client.csr" \
            -CA "$CERTS_DIR/ca.crt" \
            -CAkey "$CERTS_DIR/ca.key" \
            -CAcreateserial \
            -out "$CERTS_DIR/${service}-client.crt" \
            -days 365 \
            -extfile "$OPENSSL_EXT_FILE" \
            -extensions v3_san
    fi
done

# ---------------------------------------------------------------------------
# Apply to k8s
# ---------------------------------------------------------------------------
echo "[certgen] Creating k8s TLS secrets..."

# CA cert — used by all services and clients to verify peer certs.
# || true: the secret may already exist from a prior run.
echo "[certgen]   Creating tls-ca..."
kubectl create secret generic tls-ca \
    --namespace="$NAMESPACE" \
    --from-file=ca.crt="$CERTS_DIR/ca.crt" \
    --dry-run=client -o yaml | kubectl apply -f - || true

# Per-service secrets: server cert + key (+ client cert/key + CA if mTLS).
# openbao excluded — uses -dev-tls auto-generated certs.
# Use `generic` type (not `tls`) since TLS type only accepts tls.crt + tls.key.
# || true: secret may already exist from a prior run; apply is idempotent.
for service in $SERVICES; do
    echo "[certgen]   Creating ${service}-tls..."
    svc_key="$CERTS_DIR/${service}.key"
    svc_crt="$CERTS_DIR/${service}.crt"
    svc_client_key="$CERTS_DIR/${service}-client.key"
    svc_client_crt="$CERTS_DIR/${service}-client.crt"
    ca_crt="$CERTS_DIR/ca.crt"
    if $MTLS; then
        kubectl create secret generic "${service}-tls" \
            --namespace="$NAMESPACE" \
            --from-file="${service}.crt=$svc_crt" \
            --from-file="${service}.key=$svc_key" \
            --from-file="ca.crt=$ca_crt" \
            --from-file="${service}-client.crt=$svc_client_crt" \
            --from-file="${service}-client.key=$svc_client_key" \
            --dry-run=client -o yaml | kubectl apply -f - || true
    else
        kubectl create secret generic "${service}-tls" \
            --namespace="$NAMESPACE" \
            --from-file="${service}.crt=$svc_crt" \
            --from-file="${service}.key=$svc_key" \
            --from-file="ca.crt=$ca_crt" \
            --dry-run=client -o yaml | kubectl apply -f - || true
    fi
    echo "[certgen]   ${service}-tls secret applied"
done

echo "[certgen] Done — TLS secrets created in namespace $NAMESPACE (MTLS=$MTLS)"

# ---------------------------------------------------------------------------
# Export to filesystem for app use
# ---------------------------------------------------------------------------
mkdir -p "$CERTS_OUT_DIR"

# Export dev CA — apps mount this to verify infra service certs.
cp "$CERTS_DIR/ca.crt" "$CERTS_OUT_DIR/dev-ca.crt"

# Export per-service certs + keys for apps that need direct TLS access.
# Apps can also use the k8s secrets directly via env or volume mounts.
for service in $SERVICES; do
    cp "$CERTS_DIR/${service}.crt" "$CERTS_OUT_DIR/${service}.crt"
    cp "$CERTS_DIR/${service}.key" "$CERTS_OUT_DIR/${service}.key"
done

# openbao uses -dev-tls (auto-generated certs), not our CA — skip its certs.

echo "[certgen] Exported dev CA to $CERTS_OUT_DIR/dev-ca.crt"
echo "[certgen] Exported service certs to $CERTS_OUT_DIR/"
echo "[certgen] NOTE: $CERTS_OUT_DIR/ is gitignored — do NOT commit these files."
