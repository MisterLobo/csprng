#!/usr/bin/env bash
# check-ports.sh — verify all documented platform ports are bound and reachable
# Usage: ./scripts/check-ports.sh [--verbose]
# Requires: kubectl, nc (or nc -z from netcat-openbsd)

set -euo pipefail

VERBOSE=false
if [[ "${1:-}" == "--verbose" ]]; then
  VERBOSE=true
fi

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

FAILED=0
PASSED=0

log_ok() { echo -e "${GREEN}✓${NC} $1"; ((PASSED++)) || true; }
log_fail() { echo -e "${RED}✗${NC} $1"; ((FAILED++)) || true; }
log_warn() { echo -e "${YELLOW}!${NC} $1"; }
log_info() { [[ "$VERBOSE" == true ]] && echo "  $1" || true; }

# Check if kubectl context is set
if ! kubectl cluster-info &>/dev/null; then
  log_fail "Cannot connect to kubernetes cluster. Is kubectl configured?"
  exit 1
fi

NAMESPACE="${NAMESPACE:-csprng}"

echo "========================================"
echo "Platform Port Check — namespace: $NAMESPACE"
echo "========================================"
echo ""

# Check services are running
echo "--- Service Status ---"
for svc in postgres nats openbao valkey temporal temporal-web; do
  case "$svc" in
    postgres)     LABEL="app=postgres" ;;
    nats)          LABEL="app=nats" ;;
    openbao)       LABEL="app=openbao" ;;
    valkey)        LABEL="app=valkey" ;;
    temporal)      LABEL="app.kubernetes.io/name=temporal" ;;
    temporal-web)  LABEL="app.kubernetes.io/name=temporal,app.kubernetes.io/component=web" ;;
  esac
  if kubectl get pods -n "$NAMESPACE" -l "$LABEL" -o jsonpath='{.items[*].status.phase}' 2>/dev/null | grep -q "Running"; then
    log_ok "$svc is Running"
  else
    log_fail "$svc is NOT Running"
  fi
done
echo ""

# Check documented ports (service ports that should be listening)
echo "--- Port Reachability (localhost port-forwards) ---"

# Define port checks: port -> expected service
declare -A PORT_CHECKS=(
  [5432]="postgres"
  [6379]="valkey"
  [4222]="nats"
  [7233]="temporal (gRPC)"
  [8088]="temporal-web (HTTP)"
  [8200]="openbao"
)

for PORT in "${!PORT_CHECKS[@]}"; do
  SERVICE="${PORT_CHECKS[$PORT]}"
  log_info "Checking port $PORT ($SERVICE)..."

  # Try bash /dev/tcp (works on most linux systems)
  if (echo > /dev/tcp/localhost/"$PORT") 2>/dev/null; then
    log_ok "localhost:$PORT ($SERVICE) is reachable"
  else
    log_fail "localhost:$PORT ($SERVICE) is NOT reachable (connection refused)"
  fi
done
echo ""

# --- TLS Checks ---
echo "--- TLS Certificate Verification ---"

check_tls() {
  local HOST=$1
  local PORT=$2
  local NAME=$3
  local SAN=${4:-}

  log_info "Checking TLS on $HOST:$PORT ($NAME)..."

  if ! (echo > /dev/tcp/"$HOST"/"$PORT") 2>/dev/null; then
    log_fail "$NAME is not reachable"
    return 1
  fi

  if command -v openssl &>/dev/null; then
    # Build openssl command with optional -servername flag (only if SAN is non-empty)
    local CERT_INFO
    if [[ -n "$SAN" ]]; then
      CERT_INFO=$(echo | timeout 3 openssl s_client -connect "$HOST:$PORT" -servername "$SAN" 2>/dev/null | timeout 3 openssl x509 -noout -dates -subject 2>&1) || true
    else
      CERT_INFO=$(echo | timeout 3 openssl s_client -connect "$HOST:$PORT" 2>/dev/null | timeout 3 openssl x509 -noout -dates -subject 2>&1) || true
    fi
    if [[ -n "$CERT_INFO" ]] && echo "$CERT_INFO" | grep -q "notAfter"; then
      local NOT_AFTER=$(echo "$CERT_INFO" | grep 'notAfter' | head -1 | cut -d= -f2)
      local SUBJECT=$(echo "$CERT_INFO" | grep 'subject=' | head -1 | cut -d= -f2)
      log_ok "$NAME TLS certificate valid (expires: $NOT_AFTER)"
      log_info "  Subject: $SUBJECT"
      return 0
    else
      log_fail "$NAME TLS certificate NOT available"
      return 1
    fi
  else
    log_warn "openssl not available, skipping TLS check for $NAME"
    return 1
  fi
}

# openbao TLS on 8200
if (echo > /dev/tcp/localhost/8200) 2>/dev/null; then
  check_tls localhost 8200 "openbao"
else
  log_fail "openbao (8200) is NOT reachable"
fi

# Note: 8443 is handled by ingress controller (nginx), not by the pod directly.
# TLS termination happens at ingress level - the pod only serves HTTP on 8088.
log_info "8443 (HTTPS) is handled by ingress controller, not by pod directly"

# --- gRPC Health Check ---
echo ""
echo "--- gRPC Health Check ---"

check_grpc() {
  local HOST=$1
  local PORT=$2
  local SERVICE=$3

  log_info "Checking gRPC on $HOST:$PORT ($SERVICE)..."

  if command -v grpcurl &>/dev/null; then
    if grpcurl -plaintext "$HOST:$PORT" list 2>/dev/null | grep -q .; then
      log_ok "$SERVICE gRPC is responding"
      log_info "  Services: $(grpcurl -plaintext "$HOST:$PORT" list 2>/dev/null | tr '\n' ' ')"
      return 0
    else
      log_fail "$SERVICE gRPC is NOT responding"
      return 1
    fi
  else
    # Fallback: check if port is open (gRPC uses HTTP/2 which is harder to verify without grpcurl)
    if (echo > /dev/tcp/"$HOST"/"$PORT") 2>/dev/null; then
      log_ok "$SERVICE gRPC port ($PORT) is open (grpcurl not available for deeper check)"
      return 0
    else
      log_fail "$SERVICE gRPC port ($PORT) is NOT reachable"
      return 1
    fi
  fi
}

check_grpc localhost 7233 "temporal-frontend"

# Check temporal frontend with TLS (mTLS cert available in cluster)
echo ""
echo "--- Temporal mTLS Connectivity ---"
log_info "Checking if temporal frontend accepts TLS connections..."

if command -v openssl &>/dev/null; then
  # Test TLS connection to frontend (verify cert)
  TLS_RESULT=$(echo | timeout 3 openssl s_client -connect localhost:7233 -servername frontend 2>/dev/null | timeout 3 openssl x509 -noout -subject -dates 2>/dev/null) || true
  if [[ -n "$TLS_RESULT" ]]; then
    log_ok "temporal-frontend TLS/MTLS port is accepting connections"
    log_info "  Cert: $(echo "$TLS_RESULT" | grep subject | cut -d= -f2)"
  else
    log_info "temporal-frontend TLS check (expected if using plain gRPC)"
  fi
fi

# Check that temporal internal ports are bound inside the pod
echo "--- Temporal Internal Ports (inside pod) ---"
POD=$(kubectl get pods -n "$NAMESPACE" -l "app.kubernetes.io/name=temporal" -o jsonpath='{.items[0].metadata.name}' 2>/dev/null)
if [[ -n "$POD" ]]; then
  log_info "Checking internal ports on pod $POD..."

  # Ports to check (hex from /proc/net/tcp): 7233=1C41, 7234=1C42, 7235=1C43, 7239=1C4B
  # Membership: 6933=1B15, 6934=1B16, 6935=1B17, 6939=1B1B
  declare -A PORTS=(
    [6933]="1B15"
    [6934]="1B16"
    [6935]="1B17"
    [6939]="1B1B"
    [7233]="1C41"
    [7234]="1C42"
    [7235]="1C43"
    [7239]="1C4B"
  )

  for PORT in "${!PORTS[@]}"; do
    HEX="${PORTS[$PORT]}"
    # Check if port appears in /proc/net/tcp as a listening port (state 0A = LISTEN)
    if kubectl exec -n "$NAMESPACE" "$POD" -c server -- sh -c "grep -q ':${HEX} 0A' /proc/net/tcp" 2>/dev/null; then
      log_ok "Pod $POD port $PORT is listening"
    else
      log_fail "Pod $POD port $PORT is NOT listening"
    fi
  done
else
  log_warn "No temporal pod found, skipping internal port check"
fi
echo ""

# Check postgres databases exist
echo "--- Temporal Databases ---"
for DB in temporal temporal_visibility; do
  if kubectl exec -n "$NAMESPACE" deploy/postgres -- psql -U csprng -d postgres -c "SELECT 1 FROM pg_database WHERE datname='$DB'" -t 2>/dev/null | grep -q 1; then
    log_ok "Database '$DB' exists"
  else
    log_fail "Database '$DB' does NOT exist"
  fi
done
echo ""

# Check temporal web UI responds to HTTP
echo "--- Web UI Health ---"
if curl -sf http://localhost:8088/ -o /dev/null 2>/dev/null; then
  log_ok "temporal-web HTTP (8088) responds"
else
  log_fail "temporal-web HTTP (8088) does NOT respond"
fi
echo ""

# Summary
echo "========================================"
echo "Summary: $PASSED passed, $FAILED failed"
echo "========================================"

if [[ $FAILED -gt 0 ]]; then
  exit 1
fi
exit 0
