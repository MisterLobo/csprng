#!/usr/bin/env bash
# check-ports.sh — verify all documented platform ports are reachable across every protocol
#
# Covers every port in docs/architecture/ports.md and checks:
#   - TCP reachability (connection refused / accepted)
#   - UDP reachability (send + ICMP port-unreachable detection)
#   - HTTP response (status code)
#   - HTTPS / TLS certificate validity
#   - gRPC health (grpcurl if available, TCP fallback)
#   - Temporal internal ports (in-pod, via /proc/net/tcp)
#   - Temporal databases (in-pod, via psql)
#
# Usage:
#   ./scripts/check-ports.sh [--verbose] [--namespace <ns>] [--timeout <sec>] [--observability]
#
# Requires: bash 4+, curl, nc (netcat-openbsd), openssl
# Optional:  grpcurl (for gRPC health checks), kubectl (for in-pod checks)
#
# Exit 0 = all reachable, 1 = at least one failure

set -euo pipefail

# ── Args ──────────────────────────────────────────────────────────────────────
VERBOSE=false
NAMESPACE="${NAMESPACE:-csprng}"
TIMEOUT=5
OBSERVABILITY=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --verbose|-v)       VERBOSE=true; shift ;;
    --namespace|-n)     NAMESPACE="$2"; shift 2 ;;
    --timeout|-t)       TIMEOUT="$2"; shift 2 ;;
    --observability)    OBSERVABILITY=true; shift ;;
    --help|-h)
      grep '^#' "$0" | head -18
      exit 0
      ;;
    *) echo "Unknown arg: $1" >&2; exit 2 ;;
  esac
done

# ── Colors ────────────────────────────────────────────────────────────────────
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
CYAN='\033[0;36m'
BOLD='\033[1m'
NC='\033[0m'

PASSED=0
FAILED=0
WARNED=0

log_ok()   { echo -e "  ${GREEN}✓${NC} $1"; ((PASSED++)) || true; }
log_fail() { echo -e "  ${RED}✗${NC} $1"; ((FAILED++)) || true; }
log_warn() { echo -e "  ${YELLOW}!${NC} $1"; ((WARNED++)) || true; }
log_info() { [[ "$VERBOSE" == true ]] && echo "    $1" || true; }
log_section() { echo -e "\n${BOLD}${CYAN}── $1${NC}"; }

# ── Helpers ───────────────────────────────────────────────────────────────────

# TCP check via bash /dev/tcp
check_tcp() {
  local host="$1" port="$2" label="$3"
  log_info "TCP $host:$port ($label)"
  if (echo > /dev/tcp/"$host"/"$port") 2>/dev/null; then
    log_ok "TCP $host:$port ($label)"
  else
    log_fail "TCP $host:$port ($label) — connection refused"
  fi
}

# UDP check — send a byte, detect ICMP port-unreachable via nc -z -u
check_udp() {
  local host="$1" port="$2" label="$3"
  log_info "UDP $host:$port ($label)"
  if command -v nc &>/dev/null; then
    # nc -z -u returns 0 if no ICMP unreachable received within timeout
    if nc -z -u -w "$TIMEOUT" "$host" "$port" 2>/dev/null; then
      log_ok "UDP $host:$port ($label)"
    else
      log_fail "UDP $host:$port ($label) — unreachable (ICMP port-unreachable or timeout)"
    fi
  else
    log_warn "nc not available, skipping UDP check for $label"
  fi
}

# HTTP check — expect 2xx/3xx
check_http() {
  local url="$1" label="$2"
  log_info "HTTP $url ($label)"
  local code
  code=$(curl -s -o /dev/null -w '%{http_code}' --max-time "$TIMEOUT" "$url" 2>/dev/null) || true
  if [[ "$code" =~ ^[23] ]]; then
    log_ok "HTTP $url ($label) — $code"
  elif [[ "$code" == "000" ]]; then
    log_fail "HTTP $url ($label) — connection failed"
  else
    log_fail "HTTP $url ($label) — unexpected status $code"
  fi
}

# HTTPS / TLS check — verify certificate
check_https() {
  local host="$1" port="$2" label="$3" san="${4:-}"
  log_info "HTTPS $host:$port ($label)"

  if ! (echo > /dev/tcp/"$host"/"$port") 2>/dev/null; then
    log_fail "HTTPS $host:$port ($label) — TCP not reachable"
  fi

  if ! command -v openssl &>/dev/null; then
    log_warn "openssl not available, skipping TLS verification for $label"
  fi

  local cert_info
  if [[ -n "$san" ]]; then
    cert_info=$(echo | timeout "$TIMEOUT" openssl s_client -connect "$host:$port" -servername "$san" 2>/dev/null \
      | timeout "$TIMEOUT" openssl x509 -noout -dates -subject 2>&1) || true
  else
    cert_info=$(echo | timeout "$TIMEOUT" openssl s_client -connect "$host:$port" 2>/dev/null \
      | timeout "$TIMEOUT" openssl x509 -noout -dates -subject 2>&1) || true
  fi

  if [[ -n "$cert_info" ]] && echo "$cert_info" | grep -q "notAfter"; then
    local not_after
    not_after=$(echo "$cert_info" | grep 'notAfter' | head -1 | cut -d= -f2)
    log_ok "HTTPS $host:$port ($label) — cert valid until $not_after"
  else
    log_fail "HTTPS $host:$port ($label) — no valid TLS certificate"
  fi
}

# gRPC health check — grpcurl if available, TCP fallback
check_grpc() {
  local host="$1" port="$2" label="$3"
  log_info "gRPC $host:$port ($label)"

  if ! (echo > /dev/tcp/"$host"/"$port") 2>/dev/null; then
    log_fail "gRPC $host:$port ($label) — TCP not reachable"
  fi

  if command -v grpcurl &>/dev/null; then
    if grpcurl -plaintext -max-time "$TIMEOUT" "$host:$port" list 2>/dev/null | grep -q .; then
      log_ok "gRPC $host:$port ($label) — services responding"
      log_info "  Services: $(grpcurl -plaintext -max-time "$TIMEOUT" "$host:$port" list 2>/dev/null | tr '\n' ' ')"
    else
      log_fail "gRPC $host:$port ($label) — no services responding"
    fi
  else
    log_warn "grpcurl not available, TCP-only check for $label"
    log_ok "gRPC $host:$port ($label) — TCP open (no grpcurl for deep check)"
  fi
}

# ── Header ────────────────────────────────────────────────────────────────────
echo -e "${BOLD}========================================"
echo "  Platform Port Reachability Check"
echo "  Namespace: $NAMESPACE   Timeout: ${TIMEOUT}s"
echo "  Observability: $OBSERVABILITY"
echo -e "========================================${NC}"

# ══════════════════════════════════════════════════════════════════════════════
# INFRASTRUCTURE — TCP
# ══════════════════════════════════════════════════════════════════════════════
log_section "TCP — Infrastructure"

check_tcp localhost 5432  "postgres"
check_tcp localhost 6379  "valkey (plaintext)"
check_tcp localhost 6380  "valkey-tls"
check_tcp localhost 4222  "nats"
check_tcp localhost 31311  "nui (dev)"
check_tcp localhost 8200  "openbao (HTTPS)"
check_tcp localhost 8088  "temporal-web (HTTP)"
check_tcp localhost 8443  "temporal-web (nginx TLS)"
check_tcp localhost 5000  "k3d registry"
check_tcp localhost 5050  "pgadmin (host)"
check_tcp localhost 3478  "coturn (TCP)"
check_tcp localhost 8333  "seaweedfs-s3"
check_tcp localhost 9333  "seaweedfs-master"
check_tcp localhost 8201  "openbao raft"

if [[ "$OBSERVABILITY" == true ]]; then
  check_tcp localhost 3030  "grafana (host)"
  check_tcp localhost 3100  "loki/tempo"
  check_tcp localhost 7946  "loki/mimir memberlist"
  check_tcp localhost 9095  "loki/mimir gRPC"
  check_tcp localhost 9094  "grafana gossip"
  check_tcp localhost 8889  "otel-collector (Prometheus)"
fi

# ══════════════════════════════════════════════════════════════════════════════
# INFRASTRUCTURE — Temporal internal
# ══════════════════════════════════════════════════════════════════════════════
log_section "TCP — Temporal Internal"

check_tcp localhost 7233 "temporal frontend"
check_tcp localhost 7234 "temporal history"
check_tcp localhost 7235 "temporal matching"
check_tcp localhost 7239 "temporal worker"
check_tcp localhost 6933 "temporal membership frontend"
check_tcp localhost 6934 "temporal membership history"
check_tcp localhost 6935 "temporal membership matching"
check_tcp localhost 6939 "temporal membership worker"

# ══════════════════════════════════════════════════════════════════════════════
# INFRASTRUCTURE — Tempo trace receivers
# ══════════════════════════════════════════════════════════════════════════════
if [[ "$OBSERVABILITY" == true ]]; then
  log_section "TCP — Tempo Trace Receivers"

  check_tcp localhost 9411  "tempo zipkin"
  check_tcp localhost 14250 "tempo jaeger-grpc"
  check_tcp localhost 14268 "tempo jaeger-http"
  check_tcp localhost 4318  "tempo otlp-http"
  check_tcp localhost 55678 "tempo opencensus"
  check_tcp localhost 55680 "tempo otlp-legacy"
  check_tcp localhost 55681 "tempo otlp-legacy-alt"
fi

# ══════════════════════════════════════════════════════════════════════════════
# INFRASTRUCTURE — NATS monitoring
# ══════════════════════════════════════════════════════════════════════════════
log_section "TCP — NATS Monitoring"

check_tcp localhost 8222 "nats HTTP monitor"
check_tcp localhost 6222 "nats cluster route"

# ══════════════════════════════════════════════════════════════════════════════
# INFRASTRUCTURE — UDP
# ══════════════════════════════════════════════════════════════════════════════
log_section "UDP — Tempo Jaeger Thrift & coturn"

if [[ "$OBSERVABILITY" == true ]]; then
  check_udp localhost 6831 "tempo jaeger-thrift"
  check_udp localhost 6832 "tempo jaeger-thrift-alt"
fi
check_udp localhost 3478 "coturn TURN/STUN"

# ══════════════════════════════════════════════════════════════════════════════
# INFRASTRUCTURE — HTTP
# ══════════════════════════════════════════════════════════════════════════════
log_section "HTTP — Infrastructure Web UIs & APIs"

check_http "http://localhost:8088/"                "temporal-web UI"
check_http "http://localhost:8200/v1/sys/health"   "openbao health (may redirect)"
check_http "http://localhost:8333/"                "seaweedfs-s3"
check_http "http://localhost:9333/"                "seaweedfs-master"
check_http "http://localhost:8222/varz"            "nats monitor"
check_http "http://localhost:31311/health"         "nui health"
if [[ "$OBSERVABILITY" == true ]]; then
  check_http "http://localhost:3030/"                "grafana"
fi
check_http "http://localhost:5050/"                "pgadmin"

# ══════════════════════════════════════════════════════════════════════════════
# INFRASTRUCTURE — HTTPS / TLS
# ══════════════════════════════════════════════════════════════════════════════
log_section "HTTPS — Infrastructure TLS"

check_https localhost 8200 "openbao"
check_https localhost 8443 "temporal-web nginx"
check_https localhost 6380 "valkey-tls"

# Temporal frontend mTLS (cert available in cluster)
if command -v openssl &>/dev/null; then
  log_info "Checking if temporal frontend accepts TLS connections..."
  TLS_RESULT=$(echo | timeout 3 openssl s_client -connect localhost:7233 -servername frontend 2>/dev/null | timeout 3 openssl x509 -noout -subject -dates 2>/dev/null) || true
  if [[ -n "$TLS_RESULT" ]]; then
    log_ok "temporal-frontend TLS/MTLS port is accepting connections"
    log_info "  Cert: $(echo "$TLS_RESULT" | grep subject | cut -d= -f2)"
  else
    log_info "temporal-frontend TLS check (expected if using plain gRPC)"
  fi
fi

# ══════════════════════════════════════════════════════════════════════════════
# INFRASTRUCTURE — gRPC
# ══════════════════════════════════════════════════════════════════════════════
log_section "gRPC — Infrastructure Services"

check_grpc localhost 7233  "temporal-frontend"

# ══════════════════════════════════════════════════════════════════════════════
# APP RUNTIMES — TCP
# ══════════════════════════════════════════════════════════════════════════════
log_section "TCP — App Runtimes"

check_tcp localhost 3000  "gateway"
check_tcp localhost 3001  "gateway (native-dev)"
check_tcp localhost 8080  "core"
check_tcp localhost 8081  "ai (code default)"
check_tcp localhost 8082  "ops (code default)"
check_tcp localhost 8083  "ops (host)"
check_tcp localhost 58088 "signal (host)"
check_tcp localhost 8999  "core (Delve debug)"

# ══════════════════════════════════════════════════════════════════════════════
# APP RUNTIMES — gRPC
# ══════════════════════════════════════════════════════════════════════════════
log_section "TCP — App gRPC Services"

check_tcp localhost 50051 "core gRPC"
check_tcp localhost 50053 "ai gRPC"
check_tcp localhost 50054 "ops gRPC"
check_tcp localhost 55005 "gateway gRPC"
check_tcp localhost 61666 "signal gRPC (host)"

# ══════════════════════════════════════════════════════════════════════════════
# APP RUNTIMES — HTTP
# ══════════════════════════════════════════════════════════════════════════════
log_section "HTTP — App Runtime Health"

check_http "http://localhost:3000/health"          "gateway health"
check_http "http://localhost:8080/health"          "core health"

# ══════════════════════════════════════════════════════════════════════════════
# APP RUNTIMES — gRPC health
# ══════════════════════════════════════════════════════════════════════════════
log_section "gRPC — App Service Health"

check_grpc localhost 50051 "core"
check_grpc localhost 50053 "ai"
check_grpc localhost 50054 "ops"
check_grpc localhost 55005 "gateway"
check_grpc localhost 61666 "signal (host)"

# ══════════════════════════════════════════════════════════════════════════════
# IN-POD CHECKS (kubectl)
# ══════════════════════════════════════════════════════════════════════════════
if command -v kubectl &>/dev/null && kubectl cluster-info &>/dev/null 2>&1; then

  # ── Temporal internal ports (inside pod) ──
  log_section "In-Pod — Temporal Internal Ports"

  POD=$(kubectl get pods -n "$NAMESPACE" -l "app.kubernetes.io/name=temporal" \
        -o jsonpath='{.items[0].metadata.name}' 2>/dev/null) || true

  if [[ -n "$POD" ]]; then
    log_info "Checking internal ports on pod $POD"

    # Port → hex for /proc/net/tcp grep (state 0A = LISTEN)
    declare -A HEX_PORTS=(
      [6933]="1B15" [6934]="1B16" [6935]="1B17" [6939]="1B1B"
      [7233]="1C41" [7234]="1C42" [7235]="1C43" [7239]="1C4B"
    )

    for port in "${!HEX_PORTS[@]}"; do
      hex="${HEX_PORTS[$port]}"
      if kubectl exec -n "$NAMESPACE" "$POD" -c server -- \
           sh -c "grep -q ':${hex} 0A' /proc/net/tcp" 2>/dev/null; then
        log_ok "Pod $POD port $port is listening"
      else
        log_fail "Pod $POD port $port is NOT listening"
      fi
    done
  else
    log_warn "No temporal pod found, skipping in-pod port check"
  fi

  # ── Temporal databases ──
  log_section "In-Pod — Temporal Databases"

  for DB in temporal temporal_visibility; do
    if kubectl exec -n "$NAMESPACE" deploy/postgres -- psql -U csprng -d postgres -c "SELECT 1 FROM pg_database WHERE datname='$DB'" -t 2>/dev/null | grep -q 1; then
      log_ok "Database '$DB' exists"
    else
      log_fail "Database '$DB' does NOT exist"
    fi
  done

  # ── Service status ──
  log_section "In-Pod — Service Status"

  for svc in postgres nats openbao valkey temporal temporal-web coturn; do
    case "$svc" in
      postgres)    LABEL="app=postgres" ;;
      nats)         LABEL="app=nats" ;;
      openbao)      LABEL="app=openbao" ;;
      valkey)       LABEL="app=valkey" ;;
      temporal)     LABEL="app.kubernetes.io/name=temporal" ;;
      temporal-web) LABEL="app.kubernetes.io/name=temporal,app.kubernetes.io/component=web" ;;
      coturn)       LABEL="app=coturn" ;;
    esac
    if kubectl get pods -n "$NAMESPACE" -l "$LABEL" -o jsonpath='{.items[*].status.phase}' 2>/dev/null | grep -q "Running"; then
      log_ok "$svc is Running"
    else
      log_fail "$svc is NOT Running"
    fi
  done

else
  log_section "In-Pod Checks"
  log_warn "kubectl not available or cluster unreachable, skipping in-pod checks"
fi

# ══════════════════════════════════════════════════════════════════════════════
# SUMMARY
# ══════════════════════════════════════════════════════════════════════════════
echo -e "\n${BOLD}========================================"
echo "  Summary"
echo -e "========================================${NC}"
echo -e "  ${GREEN}Passed:  $PASSED${NC}"
echo -e "  ${RED}Failed:  $FAILED${NC}"
echo -e "  ${YELLOW}Warnings: $WARNED${NC}"
echo ""

if [[ $FAILED -gt 0 ]]; then
  echo -e "${RED}${BOLD}RESULT: FAIL${NC} — $FAILED port(s) unreachable"
  exit 1
else
  echo -e "${GREEN}${BOLD}RESULT: PASS${NC} — all ports reachable"
  exit 0
fi
