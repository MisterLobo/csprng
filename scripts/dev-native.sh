#!/usr/bin/env bash
#
# dev-native.sh — thin orchestrator for native app dev servers.
#
# Complements `Tiltfile --mode=infra-only` (infra runs in k8s, apps run on host).
# Each service delegates to its per-app script (single source of truth for the
# service command, env defaults, and prereq checks — each is runnable standalone):
#   gateway → apps/gateway/scripts/dev.sh
#   web     → apps/web/scripts/dev.sh
#   core    → apps/core/scripts/dev.sh
#   signal  → apps/signal/scripts/dev.sh
#   ai      → apps/ai/scripts/dev.sh
#   ops     → apps/ops/scripts/dev.sh
#
# This script only parses args, exports shared env defaults, and supervises the
# per-app scripts (background each with prefixed logs, trap cleanup, wait).
#
# Env contract: root exports shared localhost defaults (override by exporting
# before running); per-app scripts repeat the same defaults as `:=` fallbacks.
# Exception: core is pinned to a scheme-less OTEL_EXPORTER_OTLP_ENDPOINT
# (localhost:4317) — server.go uses otlptracegrpc WithEndpoint, which does not
# accept a URL scheme.
#
# Usage:
#   ./scripts/dev-native.sh [OPTIONS] [gateway web core signal ai ops]
#
# Examples:
#   ./scripts/dev-native.sh                  # run all services
#   ./scripts/dev-native.sh gateway web      # only gateway + web
#   ./scripts/dev-native.sh --no-web core    # all except web (plus explicit core)
#   ./scripts/dev-native.sh --list           # list services and exit
#

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

ALL_SERVICES=(gateway web core signal ai ops)
STRICT=0

usage() {
  cat <<'EOF'
Usage: scripts/dev-native.sh [OPTIONS] [SERVICE...]

Run app dev servers natively on host (infra stays in k8s via Tilt infra-only mode).
Each service delegates to its per-app script (see list below).

Services (default: all):
  gateway   Nest API            (PORT 3001)  apps/gateway/scripts/dev.sh
  web       Next.js frontend    (PORT 3000)  apps/web/scripts/dev.sh
  core      Go service          (PORT 8080, GRPC_PORT 50051)  apps/core/scripts/dev.sh
  signal    Rust service        (PORT 8081, placeholder)      apps/signal/scripts/dev.sh
  ai        Python service      (PORT 8082, placeholder)      apps/ai/scripts/dev.sh
  ops       .NET service        (PORT 8083, placeholder)      apps/ops/scripts/dev.sh

Options:
  -h, --help      Show this help and exit.
  --list          List services with ports and exit.
  --strict        Forward --strict to the ai per-app script (exit non-zero when
                  ai has no entrypoint; default: skip with message).
  --no-<service>  Exclude a service (e.g. --no-web). May be repeated.

Env (localhost defaults, override by exporting before running):
  DATABASE_URL=postgres://csprng:csprng@localhost:5432/csprng
  NATS_URL=nats://localhost:4222
  OPENBAO_ADDR=http://localhost:8200
  VALKEY_ADDR=localhost:6379
  OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317 (core override: localhost:4317, scheme-less)
  OTEL_SERVICE_NAME=csprng-<service>

Notes:
  - Gateway is offset to PORT=3001 so web keeps 3000 (Playwright baseURL expects 3000).
  - Core health endpoint is /healthz; other services have no health endpoint yet.
  - Core OTEL endpoint stays scheme-less (host:port) — server.go uses
    otlptracegrpc WithEndpoint, which does not accept a URL scheme.
  - Core live-reload alternative: cd apps/core && air -c .air.toml
  - ai is skipped unless apps/ai/src/__main__.py exists (see --strict).
  - Per-app scripts are runnable standalone, e.g. apps/core/scripts/dev.sh.
EOF
}

list_services() {
  cat <<'EOF'
gateway  PORT=3001  apps/gateway/scripts/dev.sh
web      PORT=3000  apps/web/scripts/dev.sh
core     PORT=8080 GRPC_PORT=50051  apps/core/scripts/dev.sh
signal   PORT=8081  apps/signal/scripts/dev.sh (placeholder)
ai       PORT=8082  apps/ai/scripts/dev.sh (placeholder)
ops      PORT=8083  apps/ops/scripts/dev.sh (placeholder)
EOF
}

# --- Shared env defaults (localhost port-forwards; override via environment) ---
# Exported here so every per-app script inherits them; each per-app script also
# declares the same values as `:=` fallbacks for standalone runs.
: "${DATABASE_URL:=postgres://csprng:csprng@localhost:5432/csprng}"
: "${NATS_URL:=nats://localhost:4222}"
: "${OPENBAO_ADDR:=http://localhost:8200}"
: "${VALKEY_ADDR:=localhost:6379}"
: "${OTEL_EXPORTER_OTLP_ENDPOINT:=http://localhost:4317}"
export DATABASE_URL NATS_URL OPENBAO_ADDR VALKEY_ADDR OTEL_EXPORTER_OTLP_ENDPOINT

# --- Service → per-app script mapping (commands live in the per-app scripts) ---
service_script() {
  case "$1" in
    gateway) printf 'apps/gateway/scripts/dev.sh' ;;
    web)     printf 'apps/web/scripts/dev.sh' ;;
    core)    printf 'apps/core/scripts/dev.sh' ;;
    signal)  printf 'apps/signal/scripts/dev.sh' ;;
    ai)      printf 'apps/ai/scripts/dev.sh' ;;
    ops)     printf 'apps/ops/scripts/dev.sh' ;;
  esac
}

# --- Arg parsing ---
SELECTED=()
EXCLUDED=()
POSITIONAL=()

for arg in "$@"; do
  case "$arg" in
    -h|--help)
      usage
      exit 0
      ;;
    --list)
      list_services
      exit 0
      ;;
    --strict)
      STRICT=1
      ;;
    --no-*)
      svc="${arg#--no-}"
      case " ${ALL_SERVICES[*]} " in
        *" $svc "*) EXCLUDED+=("$svc") ;;
        *)
          printf 'dev-native: unknown service in %q (known: %s)\n' "$arg" "${ALL_SERVICES[*]}" >&2
          exit 2
          ;;
      esac
      ;;
    --*)
      printf 'dev-native: unknown flag %q (see --help)\n' "$arg" >&2
      exit 2
      ;;
    *)
      case " ${ALL_SERVICES[*]} " in
        *" $arg "*) POSITIONAL+=("$arg") ;;
        *)
          printf 'dev-native: unknown service %q (known: %s)\n' "$arg" "${ALL_SERVICES[*]}" >&2
          exit 2
          ;;
      esac
      ;;
  esac
done

if [ "${#POSITIONAL[@]}" -gt 0 ]; then
  SELECTED=("${POSITIONAL[@]}")
else
  SELECTED=("${ALL_SERVICES[@]}")
fi

if [ "${#EXCLUDED[@]}" -gt 0 ]; then
  FILTERED=()
  for svc in "${SELECTED[@]}"; do
    skip=0
    for ex in "${EXCLUDED[@]}"; do
      if [ "$svc" = "$ex" ]; then
        skip=1
        break
      fi
    done
    if [ "$skip" -eq 0 ]; then
      FILTERED+=("$svc")
    fi
  done
  SELECTED=("${FILTERED[@]}")
fi

if [ "${#SELECTED[@]}" -eq 0 ]; then
  printf 'dev-native: no services selected (all excluded)\n' >&2
  exit 2
fi

# --- Supervision: background each per-app script with prefixed logs; kill all on exit ---
PIDS=()

cleanup() {
  for pid in ${PIDS[*]:-}; do
    kill "$pid" 2>/dev/null || true
  done
  wait 2>/dev/null || true
}
trap cleanup EXIT INT TERM

start_service() {
  local svc="$1"
  local script
  script="$(service_script "$svc")"
  local svc_args=()
  # --strict is only meaningful to ai; other per-app scripts accept no flags,
  # so forward it exclusively to the ai per-app script.
  if [ "$svc" = "ai" ] && [ "$STRICT" -eq 1 ]; then
    svc_args=(--strict)
  fi
  printf 'dev-native: starting %s\n' "$svc"
  # ai-skip must not kill the whole script: the ai per-app script exits 0 on
  # skip (unless --strict), so run it in the foreground and don't supervise it.
  if [ "$svc" = "ai" ] && [ ! -f apps/ai/src/__main__.py ]; then
    "$script" "${svc_args[@]}" || exit "$?"
    return 0
  fi
  # Stream output with a per-service prefix.
  if [ "$svc" = "core" ]; then
    # Core OTEL endpoint must stay scheme-less (see header).
    OTEL_EXPORTER_OTLP_ENDPOINT=localhost:4317 \
      "$script" "${svc_args[@]}" 2>&1 | while IFS= read -r line; do
      printf '[%s] %s\n' "$svc" "$line"
    done &
  else
    "$script" "${svc_args[@]}" 2>&1 | while IFS= read -r line; do
      printf '[%s] %s\n' "$svc" "$line"
    done &
  fi
  PIDS+=("$!")
}

for svc in "${SELECTED[@]}"; do
  start_service "$svc"
done

printf 'dev-native: running [%s] — Ctrl-C to stop.\n' "${SELECTED[*]}"
wait
