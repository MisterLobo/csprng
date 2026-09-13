#!/usr/bin/env bash
#
# apps/signal/scripts/dev.sh — run csprng-signal natively on the host.
#
# Rust service: cargo run --bin signal-cli (CWD apps/signal).
# Watch mode: cargo loco watch --server-and-worker
# HTTP serves through Loco (`config/development.yaml`, PORT/BINDING honored);
# gRPC sidecar listens on GRPC_PORT.
#
# Usage:
#   apps/signal/scripts/dev.sh [--watch] [--help]
#
# Runnable from any CWD (resolves its own APP_DIR and cds there before cargo run).
# Env defaults are localhost port-forwards; override by exporting before running.
# LOCO_ENV selects the Loco config file (config/<env>.yaml, default development).
# No sudo, no secrets, no hardcoded K8s names.

set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REPO_ROOT="$(cd "$APP_DIR/../.." && pwd)"
cd "$APP_DIR"

usage() {
  cat <<'EOF'
Usage: apps/signal/scripts/dev.sh [--watch] [--help]

Run csprng-signal natively (cargo run --bin signal-cli, CWD apps/signal).
With --watch, uses loco CLI (cargo loco watch --server-and-worker) to recompile and restart on file changes.

Env (localhost defaults, override by exporting before running):
  DATABASE_URL=postgres://csprng:csprng@localhost:5432/csprng
  NATS_URL=nats://localhost:4222
  OPENBAO_ADDR=http://localhost:8200
  VALKEY_ADDR=localhost:6379
  OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
  OTEL_SERVICE_NAME=csprng-signal
  PORT=8081 (Loco server.port via config/development.yaml, honors PORT)
  GRPC_PORT=50051 (tonic sidecar, honors GRPC_PORT)
  LOCO_ENV=development (selects config/<env>.yaml)

Options:
  -h, --help   Show this help and exit.
  -w, --watch  Run in watch mode using loco CLI (recompiles and restarts on file changes).
EOF
}

case "${1:-}" in
  -h|--help)
    usage
    exit 0
    ;;
  -w|--watch)
    WATCH=true
    ;;
  "")
    ;;
  *)
    printf 'dev.sh [signal]: unknown argument %q (see --help)\n' "$1" >&2
    exit 2
    ;;
esac

# --- Shared env defaults (localhost port-forwards; override via environment) ---
: "${DATABASE_URL:=postgres://csprng:csprng@localhost:5432/csprng}"
: "${NATS_URL:=nats://localhost:4222}"
: "${OPENBAO_ADDR:=http://localhost:8200}"
: "${VALKEY_ADDR:=rediss://default:valkey-dev-password@localhost:6380}"
: "${OTEL_EXPORTER_OTLP_ENDPOINT:=http://localhost:4317}"
: "${OTEL_SERVICE_NAME:=csprng-signal}"
: "${PORT:=58088}"
: "${GRPC_PORT:=50051}"
export VALKEY_ADDR
#export DATABASE_URL NATS_URL OPENBAO_ADDR VALKEY_ADDR
#export OTEL_EXPORTER_OTLP_ENDPOINT OTEL_SERVICE_NAME
export PORT GRPC_PORT

# --- Prerequisite checks (hard fail on missing binary; no sudo-install) ---
if ! command -v cargo >/dev/null 2>&1; then
  printf 'dev.sh [signal]: missing required tool %q (%s)\n' "cargo" "install stable Rust (edition2024-capable)" >&2
  printf 'dev.sh [signal]: missing prerequisites (no sudo-install attempted) — install the tool above and retry.\n' >&2
  exit 1
fi
cargo --version >/dev/null 2>&1 || printf 'dev.sh [signal]: warning: `cargo --version` failed (best-effort check)\n' >&2

if [ "${WATCH:-}" = "true" ]; then
  # Watch mode: loco CLI watches and restarts server + worker on file changes
  exec cargo loco watch --server-and-worker
else
  exec cargo run --bin signal-cli
fi