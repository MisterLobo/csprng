#!/usr/bin/env bash
#
# apps/gateway/scripts/dev.sh — run the gateway dev server natively on the host.
#
# Complements Tilt infra mode (infra runs in k8s, apps run on host).
# Gateway is offset to PORT=3001 so web keeps 3000 (Playwright baseURL expects 3000).
#
# Usage:
#   apps/gateway/scripts/dev.sh [--help]
#
# Native command (verified):
#   PORT=3001 npx nx run gateway:serve
#

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$REPO_ROOT"

usage() {
  cat <<'EOF'
Usage: apps/gateway/scripts/dev.sh [--help]

Run the gateway (Nest API) dev server natively on host
(infra stays in k8s via Tilt infra mode).

Target:  PORT=3001 npx nx run gateway:serve
Port:    3001 (offset so web keeps 3000 for Playwright)

Options:
  -h, --help  Show this help and exit.

Env (localhost defaults, override by exporting before running):
  DATABASE_URL=postgres://csprng:csprng@localhost:5432/csprng
  NATS_URL=nats://localhost:4222
  OPENBAO_ADDR=http://localhost:8200
  VALKEY_ADDR=localhost:6379
  OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
  OTEL_SERVICE_NAME=csprng-gateway
EOF
}

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
  usage
  exit 0
fi
if [ "$#" -gt 0 ]; then
  printf 'gateway dev: unknown argument %q (see --help)\n' "$1" >&2
  exit 2
fi

# --- Shared env defaults (localhost port-forwards; override via environment) ---
: "${DATABASE_URL:=postgres://csprng:csprng@localhost:5432/csprng}"
: "${NATS_URL:=nats://localhost:4222}"
: "${OPENBAO_ADDR:=http://localhost:8200}"
: "${VALKEY_ADDR:=localhost:6379}"
: "${OTEL_EXPORTER_OTLP_ENDPOINT:=http://localhost:4317}"
: "${OTEL_SERVICE_NAME:=csprng-gateway}"
export DATABASE_URL NATS_URL OPENBAO_ADDR VALKEY_ADDR OTEL_EXPORTER_OTLP_ENDPOINT OTEL_SERVICE_NAME

# --- Prerequisite checks (hard fail on missing binary; no sudo-install) ---
need_cmd() {
  local bin="$1" hint="$2"
  if ! command -v "$bin" >/dev/null 2>&1; then
    printf 'gateway dev: missing required tool %q (%s)\n' "$bin" "$hint" >&2
    return 1
  fi
  return 0
}

missing=0
need_cmd "node" "install nodejs" || missing=1
need_cmd "npx" "install nodejs" || missing=1
if [ "$missing" -ne 0 ]; then
  printf 'gateway dev: missing prerequisites (no sudo-install attempted) — install the tools above and retry.\n' >&2
  exit 1
fi

PORT=3001 \
OTEL_SERVICE_NAME="$OTEL_SERVICE_NAME" \
  npx nx run gateway:serve
