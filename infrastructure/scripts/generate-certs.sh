#!/bin/bash
# Generate TLS certificates for infra services (dev only).
# With --mtls: also generates client certs per service for mutual TLS.
# Usage:
#   ./generate-certs.sh [--mtls] [--services svc1,svc2] [--force|--rotate]
#   --force/--rotate: regenerate even when certs exist (rotation; roll pods — TKT-094).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CERTS_DIR="${CERTS_DIR:-/tmp/csprng-certs}"
CERTS_OUT_DIR="${CERTS_OUT_DIR:-$(pwd)/infrastructure/certs}"
NAMESPACE="${NAMESPACE:-csprng}"
MTLS="${MTLS:-false}"
FORCE="${FORCE:-false}"

# ---------------------------------------------------------------------------
# Parse flags
# ---------------------------------------------------------------------------
SERVICES=""
remaining=()
while [ $# -gt 0 ]; do
  case "$1" in
    --mtls) MTLS=true; shift ;;
    --force|--rotate) FORCE=true; shift ;;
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

# Default services if none specified (temporal pair included: server mounts
# temporal-tls, nginx sidecar mounts temporal-frontend-tls — without these
# temporal-0 never starts and the headless Service has no endpoints).
if [ -z "$SERVICES" ]; then
  SERVICES="postgres nats valkey openbao temporal temporal-frontend"
else
  # Convert comma-separated to space-separated
  SERVICES="${SERVICES//,/ }"
fi

echo "[certgen] MTLS mode: $MTLS"
echo "[certgen] CERTS_DIR=$CERTS_DIR"
echo "[certgen] CERTS_OUT_DIR=$CERTS_OUT_DIR"
echo "[certgen] FORCE mode: $FORCE"

mkdir -p "$CERTS_DIR"

# Idempotency guard keyed on DURABLE state under $CERTS_OUT_DIR (TKT-095).
# Previous guard also required $CERTS_DIR/ca.crt, but CERTS_DIR defaults to
# ephemeral /tmp staging wiped by the EXIT trap on every success, so the guard
# never fired and every setup-local run minted a fresh CA (TKT-094 skew).
# Expected set: dev-ca.crt + each effective-SERVICES crt/key, plus -client
# crt/key pairs when MTLS is active. NOTE: toggling --mtls changes the
# expected set, so a later --mtls run after a non-mTLS run (or vice versa)
# sees an "incomplete" set and fully regenerates (new CA) — keep the flag
# stable across runs or pass --force deliberately and roll serving pods.
# Incomplete set → full regen (no incremental signing: ca.key is deliberately
# never persisted, rotation-only model), never a partial top-up.
if [ "$FORCE" = true ]; then
  echo "[certgen] WARNING: --force/--rotate requested: regenerating dev CA + all service certs."
  echo "[certgen] WARNING: serving pods still hold the previous generation — roll/restart them after apply (see TKT-094 CA-rotation skew)."
  SKIP_GENERATION=false
else
  MISSING=""
  [ -f "$CERTS_OUT_DIR/dev-ca.crt" ] || MISSING="$MISSING dev-ca.crt"
  for service in $SERVICES; do
    [ -f "$CERTS_OUT_DIR/${service}.crt" ] || MISSING="$MISSING ${service}.crt"
    [ -f "$CERTS_OUT_DIR/${service}.key" ] || MISSING="$MISSING ${service}.key"
    if [ "$MTLS" = true ]; then
      [ -f "$CERTS_OUT_DIR/${service}-client.crt" ] || MISSING="$MISSING ${service}-client.crt"
      [ -f "$CERTS_OUT_DIR/${service}-client.key" ] || MISSING="$MISSING ${service}-client.key"
    fi
  done
  if [ -z "$MISSING" ]; then
    echo "[certgen] Certs already exist in $CERTS_OUT_DIR; skipping generation."
    SKIP_GENERATION=true
  else
    # All-or-nothing regen: ca.key is never persisted (by design), so a
    # missing file cannot be incrementally signed — regenerate the whole set.
    # ca.key itself is intentionally NOT part of the durable set and is never
    # written to $CERTS_OUT_DIR.
    if [ -f "$CERTS_OUT_DIR/dev-ca.crt" ]; then
      echo "[certgen] Incomplete set in $CERTS_OUT_DIR (missing:$MISSING); regenerating full set (no incremental signing — ca.key is never persisted)."
    else
      echo "[certgen] No existing certs found; generating new dev CA + service certs..."
    fi
    SKIP_GENERATION=false
  fi
fi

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
if [ "$SKIP_GENERATION" = false ]; then
  echo "[certgen] Generating dev CA..."
  openssl genrsa -out "$CERTS_DIR/ca.key" 2048
  openssl req -x509 -new -nodes -sha256 \
      -key "$CERTS_DIR/ca.key" \
      -out "$CERTS_DIR/ca.crt" \
      -subj "/CN=csprng-dev-CA" \
      -days 365
fi

if [ "$SKIP_GENERATION" = true ]; then
  echo "[certgen] Restoring existing certs from $CERTS_OUT_DIR to $CERTS_DIR for apply/export..."
  cp "$CERTS_OUT_DIR/dev-ca.crt" "$CERTS_DIR/ca.crt"
  for service in $SERVICES; do
    [ -f "$CERTS_OUT_DIR/${service}.crt" ] && cp "$CERTS_OUT_DIR/${service}.crt" "$CERTS_DIR/${service}.crt"
    [ -f "$CERTS_OUT_DIR/${service}.key" ] && cp "$CERTS_OUT_DIR/${service}.key" "$CERTS_DIR/${service}.key"
    # mTLS client pairs live in the durable set when MTLS is active (TKT-095);
    # restore them too so the skip path can still apply ${service}-tls secrets.
    if [ "$MTLS" = true ]; then
      [ -f "$CERTS_OUT_DIR/${service}-client.crt" ] && cp "$CERTS_OUT_DIR/${service}-client.crt" "$CERTS_DIR/${service}-client.crt"
      [ -f "$CERTS_OUT_DIR/${service}-client.key" ] && cp "$CERTS_OUT_DIR/${service}-client.key" "$CERTS_DIR/${service}-client.key"
    fi
  done
fi

# ---------------------------------------------------------------------------
# Per-service server + optional client certs.
# Includes openbao — CA-signed openbao.crt/openbao.key (+ ca.crt) mount at
# /tls via the openbao-tls Secret for the raft listener (TKT-072).
OPENSSL_EXT_FILE="$CERTS_DIR/openssl-exts.cnf"

if [ "$SKIP_GENERATION" = false ]; then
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
fi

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
# Covers openbao-tls (openbao.crt/openbao.key/ca.crt) like postgres/nats/valkey.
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

# Temporal server reads /tls/tls.crt + /tls/tls.key (not temporal.crt/key),
# so remap the generated cert onto the expected key names. Guarded: skipped
# when temporal was excluded via an explicit --services list.
if [ -f "$CERTS_DIR/temporal.crt" ]; then
    echo "[certgen]   Remapping temporal-tls to tls.crt/tls.key..."
    kubectl create secret generic "temporal-tls" \
        --namespace="$NAMESPACE" \
        --from-file=tls.crt="$CERTS_DIR/temporal.crt" \
        --from-file=tls.key="$CERTS_DIR/temporal.key" \
        --from-file=ca.crt="$CERTS_DIR/ca.crt" \
        --dry-run=client -o yaml | kubectl apply -f - || true
    echo "[certgen]   temporal-tls secret remapped"
fi

echo "[certgen] Done — TLS secrets created in namespace $NAMESPACE (MTLS=$MTLS)"

# ---------------------------------------------------------------------------
# Export to filesystem for app use
# ---------------------------------------------------------------------------
mkdir -p "$CERTS_OUT_DIR"

# Export dev CA — apps mount this to verify infra service certs.
cp "$CERTS_DIR/ca.crt" "$CERTS_OUT_DIR/dev-ca.crt"

# Export per-service certs + keys for apps that need direct TLS access.
# Apps can also use the k8s secrets directly via env or volume mounts.
# mTLS client pairs are exported when MTLS is active so the durable set stays
# complete for the skip guard (TKT-095); ca.key is deliberately never exported.
for service in $SERVICES; do
    cp "$CERTS_DIR/${service}.crt" "$CERTS_OUT_DIR/${service}.crt"
    cp "$CERTS_DIR/${service}.key" "$CERTS_OUT_DIR/${service}.key"
    if [ "$MTLS" = true ]; then
      cp "$CERTS_DIR/${service}-client.crt" "$CERTS_OUT_DIR/${service}-client.crt"
      cp "$CERTS_DIR/${service}-client.key" "$CERTS_OUT_DIR/${service}-client.key"
    fi
done

# All SERVICES (incl. openbao) use the CA above — no per-service skips.

echo "[certgen] Exported dev CA to $CERTS_OUT_DIR/dev-ca.crt"
echo "[certgen] Exported service certs to $CERTS_OUT_DIR/"
echo "[certgen] NOTE: $CERTS_OUT_DIR/ is gitignored — do NOT commit these files."
