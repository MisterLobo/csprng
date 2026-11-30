#!/usr/bin/env bash
#
# apps/gateway/scripts/dev.sh — run the gateway dev server natively on the host.
#
# Complements Tilt infra mode (infra runs in k8s, apps run on host).
# Gateway is offset to PORT=3001 so web keeps 3000 (Playwright baseURL expects 3000).
#
# Usage:
#   apps/gateway/scripts/dev.sh [--watch] [--help]
#
# Native command (verified):
#   PORT=3001 node apps/gateway/dist/main.js
# (nx is unusable repo-wide: the project graph chokes on apps/ops .NET
# bin/obj artifact dirs — so this script drives tsc + node directly and
# adds no new dependencies.)
#
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$REPO_ROOT"

usage() {
  cat <<'EOF'
Usage: apps/gateway/scripts/dev.sh [--watch] [--help]

Run the gateway (Nest API) dev server natively on host
(infra stays in k8s via Tilt infra mode).

Target:  PORT=3001 node apps/gateway/dist/main.js  (built by tsc --watch)
Port:    3001 (offset so web keeps 3000 for Playwright; override via PORT)

Options:
  -h, --help   Show this help and exit.
  -w, --watch  Run in watch mode (re-runs server on file changes).

Env (localhost defaults, override by exporting before running):
  DATABASE_URL=postgres://csprng:csprng@localhost:5432/csprng
  NATS_URL=nats://localhost:4222
  OPENBAO_ADDR=http://localhost:8200
  VALKEY_ADDR=localhost:6379
  OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
  OTEL_SERVICE_NAME=csprng-gateway
  SEARCH_GRPC_URL=dns://localhost:50051
EOF
}

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
  usage
  exit 0
fi

if [ "${1:-}" = "-w" ] || [ "${1:-}" = "--watch" ]; then
  WATCH=true
elif [ "$#" -gt 0 ]; then
  printf 'gateway dev: unknown argument %q (see --help)\n' "$1" >&2
  exit 2
fi

# --- Shared env defaults (localhost port-forwards; override via environment) ---
: "${PORT:=3001}"
: "${DATABASE_URL:=postgres://csprng:csprng@localhost:5432/csprng}"
: "${NATS_URL:=nats://localhost:4222}"
: "${OPENBAO_ADDR:=http://localhost:8200}"
: "${VALKEY_ADDR:=localhost:6379}"
: "${OTEL_EXPORTER_OTLP_ENDPOINT:=http://localhost:4317}"
: "${OTEL_SERVICE_NAME:=csprng-gateway}"
: "${SEARCH_GRPC_URL:=localhost:50051}"
# TKT-156g: the dev-only booking-payment simulation route is gated on this
# token. This script does not source apps/gateway/.env, so default it here;
# the Gateway refuses the route (404) whenever it is absent or prod-shaped.
: "${CSPRNG_BOOKING_PAYMENT_NOOP:=1}"

export PORT DATABASE_URL NATS_URL OPENBAO_ADDR VALKEY_ADDR OTEL_EXPORTER_OTLP_ENDPOINT OTEL_SERVICE_NAME SEARCH_GRPC_URL CSPRNG_BOOKING_PAYMENT_NOOP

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

# --- Run server (tsc + node directly; nx graph is broken repo-wide) ---
TSC_PROJECT="apps/gateway/tsconfig.app.json"
ENTRY="apps/gateway/dist/main.js"

# NOTE: tsconfig.base.json sets emitDeclarationOnly, so plain `tsc -p`
# emits .d.ts only — EMIT_JS flips it back for runnable output.
EMIT_JS="--emitDeclarationOnly false"

if [ "${WATCH:-}" = "true" ]; then
  # Watch mode: tsc --watch rebuilds dist/ on every save, and
  # node --watch (stdlib, Node 22) restarts the server on dist changes.
  # (The old branch backgrounded the same nx command — nothing watched.)
  # shellcheck disable=SC2086  # intentional word-splitting of EMIT_JS flags
  npx tsc -p "$TSC_PROJECT" $EMIT_JS --watch --preserveWatchOutput &
  TSC_PID=$!
  trap 'kill $TSC_PID 2>/dev/null; exit 0' INT TERM EXIT
  # Wait for the first emit so node starts with a real entry file.
  for _ in $(seq 1 60); do
    [ -f "$ENTRY" ] && break
    sleep 1
  done
  echo "Gateway watch mode running (tsc PID=$TSC_PID). Ctrl+C to stop."
  node --watch "$ENTRY"
else
  # shellcheck disable=SC2086  # intentional word-splitting of EMIT_JS flags
  npx tsc -p "$TSC_PROJECT" $EMIT_JS
  exec node "$ENTRY"
fi
