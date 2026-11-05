#!/usr/bin/env bash
#
# dev.sh — run the ops service natively on the host.
#
# Mirrors `scripts/dev-native.sh` run_ops (CWD apps/ops, PORT 8083,
# ASPNETCORE_URLS=http://localhost:8083).
# Runnable from any CWD. No sudo, no secrets, no hardcoded K8s names.
#
# Usage:
#   ./apps/ops/scripts/dev.sh [--help]
#
# NOTE: PORT is a placeholder until a real server lands.
# Live-reload alternative: dotnet watch run --project CsPrng.Ops.csproj

set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REPO_ROOT="$(cd "$APP_DIR/../.." && pwd)"

usage() {
  cat <<'EOF'
Usage: apps/ops/scripts/dev.sh [OPTIONS]

Run the ops service natively (dotnet run --project CsPrng.Ops.csproj, CWD apps/ops).

Options:
  -h, --help      Show this help and exit.

Env (localhost defaults, override by exporting before running):
  DATABASE_URL=postgres://csprng:csprng@localhost:5432/csprng
  NATS_URL=nats://localhost:4222
  OPENBAO_ADDR=http://localhost:8200
  VALKEY_ADDR=localhost:6379
  OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
  PORT=8083
  ASPNETCORE_URLS=http://localhost:8083
  OTEL_SERVICE_NAME=csprng-ops
EOF
}

for arg in "$@"; do
  case "$arg" in
    -h|--help)
      usage
      exit 0
      ;;
    *)
      printf 'dev-native: ops: unknown flag %q (see --help)\n' "$arg" >&2
      exit 2
      ;;
  esac
done

if ! command -v dotnet >/dev/null 2>&1; then
  printf 'dev-native: [ops] missing required tool "dotnet" (install .NET net10.0 SDK)\n' >&2
  printf 'dev-native: missing prerequisites (no sudo-install attempted) — install the tools above and retry.\n' >&2
  exit 1
fi
dotnet --list-sdks >/dev/null 2>&1 || printf 'dev-native: [ops] warning: `dotnet --list-sdks` failed (best-effort check)\n' >&2

: "${DATABASE_URL:=postgres://csprng:csprng@localhost:5432/csprng}"
: "${NATS_URL:=nats://localhost:4222}"
: "${OPENBAO_ADDR:=http://localhost:8200}"
: "${VALKEY_ADDR:=localhost:6379}"
: "${OTEL_EXPORTER_OTLP_ENDPOINT:=http://localhost:4317}"
: "${ADMIN_TENANT_ORIGIN:=http://ggwp.csprng.io:3002,http://localhost:3002}"
# Native HTTP dev only: browsers will not store Secure cookies over plain
# HTTP, so the CSRF cookie must be non-Secure here (production keeps true).
: "${ADMIN_SESSION_COOKIE_SECURE:=false}"
# Native HTTP dev only: the origin check (CORS + Host gate) is cumbersome in
# dev, so allow any Origin/Host here (production never sets this — the
# origin gate only; session/auth/token checks are unchanged).
: "${ADMIN_EDGE_ALLOW_ANY_ORIGIN:=true}"
export ADMIN_SESSION_COOKIE_SECURE ADMIN_EDGE_ALLOW_ANY_ORIGIN
export DATABASE_URL NATS_URL OPENBAO_ADDR VALKEY_ADDR OTEL_EXPORTER_OTLP_ENDPOINT

cd "$APP_DIR"
PORT=8083 \
ASPNETCORE_URLS=http://localhost:8083 \
OTEL_SERVICE_NAME=csprng-ops \
  dotnet run --project CsPrng.Ops.csproj
