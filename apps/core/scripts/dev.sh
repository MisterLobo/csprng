#!/usr/bin/env bash
#
# apps/core/scripts/dev.sh — run csprng-core natively on the host.
#
# Go service (HTTP PORT 8080, gRPC GRPC_PORT 50051): air live-reload from apps/core
# Health endpoint: http://localhost:8080/healthz (no other service has one yet).
# Default (nodebug live-reload): air -c .air.toml
# Debug (Delve :8999, DEBUG=1): air -c .air.debug.toml
# Fallback alternative: go run -race ./cmd/core
# Note: -race needs cgo/gcc on the host (best-effort hint; no install attempted here).
#
# Usage:
#   apps/core/scripts/dev.sh [--debug] [--help]
#
# Runnable from any CWD (resolves its own APP_DIR and cds there before air).
# Env defaults are localhost port-forwards; override by exporting before running.
# No sudo, no secrets, no hardcoded K8s names.

set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REPO_ROOT="$(cd "$APP_DIR/../.." && pwd)"
cd "$APP_DIR"

usage() {
  cat <<'EOF'
Usage: apps/core/scripts/dev.sh [--debug] [--help]

Run csprng-core via air live-reload (CWD apps/core).
  Default (no flags): air -c .air.toml (nodebug live-reload)
  Debug:              air -c .air.debug.toml (Delve :8999, DEBUG=1)

Env (localhost defaults, override by exporting before running):
  DATABASE_URL=postgres://csprng:csprng@localhost:5432/csprng
  NATS_URL=nats://localhost:4222
  OPENBAO_ADDR=https://localhost:8200
  OPENBAO_CACERT=<repo>/infrastructure/certs/dev-ca.crt (absolute via APP_DIR)
  # Valkey provisioner uses TLS port 6380 (rediss:// convention, TKT-091).
  # Plaintext 6379 stays available for debug (valkey-cli -p 6379) only.
  VALKEY_ADDR=localhost:6380
  OTEL_EXPORTER_OTLP_ENDPOINT=localhost:4317 (scheme-less, see note below)
  OTEL_SERVICE_NAME=csprng-core
  PORT=8080
  GRPC_PORT=50051
  CSPRNG_BOOTSTRAP_SESSION_TTL=8760h (dev-only 1y wizard sessions; prod default 30m)

Notes:
  - Health endpoint: http://localhost:8080/healthz
  - HTTP PORT 8080, gRPC GRPC_PORT 50051
  - Debug mode serves Delve on :8999 with DEBUG=1 (see .air.debug.toml full_bin)
  - Debug mode also appends console output to apps/core/logs/core-debug.log (gitignored).

Options:
  --debug     Run with Delve via air -c .air.debug.toml (:8999, DEBUG=1).
  -h, --help  Show this help and exit.
EOF
}

DEBUG_MODE=0
ARGS=()

# Collect server CLI args (e.g. --auto-migrate) to pass to air
for arg in "$@"; do
  case $arg in
    --debug)
      DEBUG_MODE=1
      ;;
    --auto-migrate)
      ARGS+=("--auto-migrate")
      ;;
    --help)
      usage
      exit 0
      ;;
    *)
      printf 'dev.sh [core]: unknown argument %q (see --help)\n' "$arg" >&2
      exit 2
      ;;
  esac
done
case "${1:-}" in
  -h|--help)
    usage
    exit 0
    ;;
  --debug)
    DEBUG_MODE=1
    ;;
  "")
    ;;
  *)
    printf 'dev.sh [core]: unknown argument %q (see --help)\n' "$1" >&2
    exit 2
    ;;
esac

# --- Shared env defaults (localhost port-forwards; override via environment) ---
: "${DATABASE_URL:=postgres://csprng:csprng@localhost:5432/csprng}"
: "${NATS_URL:=nats://localhost:4222}"
# NOTE: 8200 is TLS-only (dev OpenBao serves HTTPS with no tls_disable) —
# plaintext http:// dies as EOF (TKT-089). OPENBAO_CACERT soft-defaults to
# the repo dev CA (dev-ca.crt, CN=csprng-dev-CA — NOT openbao-ca.crt, a
# different self-signed CN=Vault Dev CA decoy) and deliberately does NOT
# hard-fail when momentarily absent: infrastructure/certs regenerates on
# setup reruns, so a missing file warns and continues; OpenBao TLS calls
# then fail at handshake time until certs exist.
: "${OPENBAO_ADDR:=https://localhost:8200}"
: "${OPENBAO_CACERT:=$REPO_ROOT/infrastructure/certs/dev-ca.crt}"
: "${VALKEY_ADDR:=localhost:6380}"
# NOTE: VALKEY_URL (rediss://default:valkey-dev-password@localhost:6380) is
# the convention other consumers read; the provisioner parses the embedded
# password from it (or uses VALKEY_PASSWORD if set) and connects over TLS
# to VALKEY_ADDR (TKT-091). The TLS CA is exported separately so both the
# provisioner and other TLS clients share the same CA path.
: "${VALKEY_URL:=rediss://default:valkey-dev-password@localhost:6380}"
# VALKEY_TLS_CA soft-defaults to the repo dev CA (same CA that signs the
# valkey server cert per generate-certs.sh). Missing file warns and
# continues (certs regenerate on setup reruns); unreadable path errors
# at TLS handshake time, never silently falls back to system roots when
# explicitly configured — matching openbao_tls.go fail-closed behavior.
: "${VALKEY_TLS_CA:=$REPO_ROOT/infrastructure/certs/dev-ca.crt}"
# NOTE: OTEL endpoint must stay scheme-less (host:port) — server.go uses
# otlptracegrpc WithEndpoint, which does not accept a URL scheme.
: "${OTEL_EXPORTER_OTLP_ENDPOINT:=localhost:4317}"
: "${OTEL_SERVICE_NAME:=csprng-core}"
: "${PORT:=8080}"
: "${GRPC_PORT:=50051}"
# NOTE: bootstrap registration-session lifetime, dev-only extension
# (TKT-088): 8760h ≈ 1y so wizard credentials survive long dev
# loops without re-minting. The PROD default stays 30m
# (authz.BootstrapSessionTTL) — nothing outside this dev script
# sets the knob, and empty/garbage/zero/negative values fail
# closed to 30m in config.GetDurationEnv.
: "${CSPRNG_BOOTSTRAP_SESSION_TTL:=8760h}"
# TKT-416f / ADR-017c: production defaults are the named Core constants
# authz.DefaultAccessTTL and authz.DefaultRefreshTTL. These DEV-ONLY
# overrides keep long development loops alive; config.GetDurationEnv
# fails closed to those named defaults for unset/empty/invalid/zero/
# negative values. No dev literal reaches prod config or a binding section.
export CSPRNG_ACCESS_TOKEN_TTL=1h
export CSPRNG_REFRESH_TOKEN_TTL=336h
export DATABASE_URL NATS_URL OPENBAO_ADDR OPENBAO_CACERT VALKEY_ADDR VALKEY_URL VALKEY_TLS_CA
export OTEL_EXPORTER_OTLP_ENDPOINT OTEL_SERVICE_NAME
export PORT GRPC_PORT CSPRNG_BOOTSTRAP_SESSION_TTL

if [ ! -f "$OPENBAO_CACERT" ]; then
  printf 'dev.sh [core]: warning: OPENBAO_CACERT %q not present (certs regenerate on setup reruns) — continuing; OpenBao TLS will fail until certs exist.\n' "$OPENBAO_CACERT" >&2
fi
if [ ! -f "$VALKEY_TLS_CA" ]; then
  printf 'dev.sh [core]: warning: VALKEY_TLS_CA %q not present (certs regenerate on setup reruns) — continuing; Valkey TLS will fail until certs exist.\n' "$VALKEY_TLS_CA" >&2
fi

# --- Prerequisite check (best-effort version, hard fail on missing binary) ---
if ! command -v go >/dev/null 2>&1; then
  printf 'dev.sh [core]: missing required tool %q (%s)\n' "go" "install go >= 1.25 (see apps/core/go.mod)" >&2
  printf 'dev.sh [core]: missing prerequisites (no sudo-install attempted) — install the tool above and retry.\n' >&2
  exit 1
fi
gov="$(go version 2>/dev/null | grep -oE '[0-9]+\.[0-9]+(\.[0-9]+)?' | head -n1 || true)"
if [ -n "${gov:-}" ]; then
  major="${gov%%.*}"
  minor="$(printf '%s' "$gov" | cut -d. -f2)"
  if [ "$major" -lt 1 ] || { [ "$major" -eq 1 ] && [ "${minor:-0}" -lt 25 ]; }; then
    printf 'dev.sh [core]: warning: go %s < required 1.25 (best-effort check)\n' "$gov" >&2
  fi
fi
if ! command -v air >/dev/null 2>&1; then
  printf 'dev.sh [core]: missing required tool %q (%s)\n' "air" "install air (see https://github.com/air-verse/air)" >&2
  printf 'dev.sh [core]: missing prerequisites (no sudo-install attempted) — install the tool above and retry.\n' >&2
  exit 1
fi

if [ "$DEBUG_MODE" -eq 1 ]; then
  # Keep both channels: console stays live, and every byte is appended to a
  # file outside tmp/ (Air's clean_on_exit wipes tmp/ when it exits).
  LOG_DIR="$APP_DIR/logs"
  mkdir -p "$LOG_DIR"
  LOG_FILE="$LOG_DIR/core-debug.log"
  LOG_MAX_BYTES=$((5 * 1024 * 1024))
  LOG_KEEP_LINES=2000
  # Fresh file per dev.sh run; Air rebuilds append to it within that run.
  (umask 077; : >"$LOG_FILE")
  printf 'dev.sh [core]: debug log -> %s (console output preserved, capped at %s bytes)\n' "$LOG_FILE" "$LOG_MAX_BYTES" >&2
  set +e
  lines=0
  air -c .air.debug.toml 2>&1 | while IFS= read -r line || [ -n "$line" ]; do
    printf '%s\n' "$line"
    printf '%s\n' "$line" >>"$LOG_FILE"
    lines=$((lines + 1))
    if [ "$lines" -ge 200 ] && [ "$(wc -c <"$LOG_FILE")" -gt "$LOG_MAX_BYTES" ]; then
      tail -n "$LOG_KEEP_LINES" "$LOG_FILE" >"$LOG_FILE.tmp" && mv "$LOG_FILE.tmp" "$LOG_FILE"
      lines=0
    fi
  done
  status=$?
  set -e
  exit "$status"
fi
exec air -c .air.toml
