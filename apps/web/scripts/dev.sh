#!/usr/bin/env bash
#
# apps/web/scripts/dev.sh — run the web dev server natively on the host.
#
# Complements Tilt infra mode (infra runs in k8s, apps run on host).
# Web keeps PORT=3000 (Playwright baseURL expects 3000; gateway is offset to 3001).
#
# Usage:
#   apps/web/scripts/dev.sh [--help]
#
# Native command (verified):
#   PORT=3000 next dev apps/web
# (nx is unusable repo-wide: the project graph chokes on apps/ops .NET
# bin/obj artifact dirs — so this script drives next directly and adds
# no new dependencies. next dev hot-reloads on save; no --watch flag.)
#

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$REPO_ROOT"

usage() {
  cat <<'EOF'
Usage: apps/web/scripts/dev.sh [--help]

Run the web (Next.js frontend) dev server natively on host
(infra stays in k8s via Tilt infra mode).

Target:  PORT=3000 next dev apps/web  (hot-reload on save, no --watch needed)
Port:    3000 (Playwright baseURL expects 3000; override via PORT)

Options:
  -h, --help  Show this help and exit.

Env (localhost defaults, override by exporting before running):
  DATABASE_URL=postgres://csprng:csprng@localhost:5432/csprng
  NATS_URL=nats://localhost:4222
  OPENBAO_ADDR=http://localhost:8200
  VALKEY_ADDR=localhost:6379
  OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
  OTEL_SERVICE_NAME=csprng-web
EOF
}

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
  usage
  exit 0
fi
if [ "$#" -gt 0 ]; then
  printf 'web dev: unknown argument %q (see --help)\n' "$1" >&2
  exit 2
fi

# --- Shared env defaults (localhost port-forwards; override via environment) ---
: "${PORT:=3000}"
: "${DATABASE_URL:=postgres://csprng:csprng@localhost:5432/csprng}"
: "${NATS_URL:=nats://localhost:4222}"
: "${OPENBAO_ADDR:=http://localhost:8200}"
: "${VALKEY_ADDR:=localhost:6379}"
: "${OTEL_EXPORTER_OTLP_ENDPOINT:=http://localhost:4317}"
: "${OTEL_SERVICE_NAME:=csprng-web}"
export PORT DATABASE_URL NATS_URL OPENBAO_ADDR VALKEY_ADDR OTEL_EXPORTER_OTLP_ENDPOINT OTEL_SERVICE_NAME

# --- Prerequisite checks (hard fail on missing binary; no sudo-install) ---
need_cmd() {
  local bin="$1" hint="$2"
  if ! command -v "$bin" >/dev/null 2>&1; then
    printf 'web dev: missing required tool %q (%s)\n' "$bin" "$hint" >&2
    return 1
  fi
  return 0
}

missing=0
need_cmd "node" "install nodejs" || missing=1
need_cmd "npx" "install nodejs" || missing=1
if [ "$missing" -ne 0 ]; then
  printf 'web dev: missing prerequisites (no sudo-install attempted) — install the tools above and retry.\n' >&2
  exit 1
fi

exec npx next dev apps/web
