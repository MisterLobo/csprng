#!/usr/bin/env bash
#
# dev-native.sh — run app dev servers natively on the host.
#
# Complements `Tiltfile --mode=infra` (infra runs in k8s, apps run on host).
# Env defaults mirror the Tiltfile native-dev-info block (localhost port-forwards).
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
# Native commands (verified):
#   gateway: npx nx run gateway:serve        (Nest, PORT||3000, prefix /api)
#   web:     npx nx run @csprng/web:dev      (next dev, port 3000)
#   core:    go run ./cmd/core               (CWD apps/core; live-reload alt: air -c .air.toml)
#   signal:  cargo run --bin csprng-signal   (CWD apps/signal)
#   ai:      python3 -m src                  (CWD apps/ai; BROKEN today — no entrypoint)
#   ops:     dotnet run --project CsPrng.Ops.csproj (CWD apps/ops)

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

ALL_SERVICES=(gateway web core signal ai ops)
STRICT=0

usage() {
  cat <<'EOF'
Usage: scripts/dev-native.sh [OPTIONS] [SERVICE...]

Run app dev servers natively on host (infra stays in k8s via Tilt infra mode).

Services (default: all):
  gateway   Nest API            (PORT 3001)  npx nx run gateway:serve
  web       Next.js frontend    (PORT 3000)  npx nx run @csprng/web:dev
  core      Go service          (PORT 8080, GRPC_PORT 50051)  go run ./cmd/core
  signal    Rust service        (PORT 8081, placeholder)      cargo run --bin csprng-signal
  ai        Python service      (PORT 8082, placeholder)      python3 -m src
  ops       .NET service        (PORT 8083, placeholder)      dotnet run --project CsPrng.Ops.csproj

Options:
  -h, --help      Show this help and exit.
  --list          List services with ports and exit.
  --strict        Exit non-zero when ai has no entrypoint (default: skip with message).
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
  - Core live-reload alternative: cd apps/core && air -c .air.toml
  - ai is skipped unless apps/ai/src/__main__.py exists (see --strict).
EOF
}

list_services() {
  cat <<'EOF'
gateway  PORT=3001  npx nx run gateway:serve
web      PORT=3000  npx nx run @csprng/web:dev
core     PORT=8080 GRPC_PORT=50051  go run ./cmd/core (CWD apps/core)
signal   PORT=8081  cargo run --bin csprng-signal (CWD apps/signal)
ai       PORT=8082  python3 -m src (CWD apps/ai)
ops      PORT=8083  dotnet run --project CsPrng.Ops.csproj (CWD apps/ops)
EOF
}

# --- Shared env defaults (localhost port-forwards; override via environment) ---
: "${DATABASE_URL:=postgres://csprng:csprng@localhost:5432/csprng}"
: "${NATS_URL:=nats://localhost:4222}"
: "${OPENBAO_ADDR:=http://localhost:8200}"
: "${VALKEY_ADDR:=localhost:6379}"
: "${OTEL_EXPORTER_OTLP_ENDPOINT:=http://localhost:4317}"
export DATABASE_URL NATS_URL OPENBAO_ADDR VALKEY_ADDR OTEL_EXPORTER_OTLP_ENDPOINT

# --- Prerequisite checks (best-effort versions, hard fail on missing binary) ---
need_cmd() {
  local svc="$1" bin="$2" hint="$3"
  if ! command -v "$bin" >/dev/null 2>&1; then
    printf 'dev-native: [%s] missing required tool %q (%s)\n' "$svc" "$bin" "$hint" >&2
    return 1
  fi
  return 0
}

check_prereqs() {
  local svc missing=0
  for svc in "$@"; do
    case "$svc" in
      gateway|web)
        need_cmd "$svc" "node" "install nodejs" || missing=1
        need_cmd "$svc" "npx" "install nodejs" || missing=1
        ;;
      core)
        if need_cmd "$svc" "go" "install go >= 1.25 (see apps/core/go.mod)"; then
          local gov
          gov="$(go version 2>/dev/null | grep -oE '[0-9]+\.[0-9]+(\.[0-9]+)?' | head -n1 || true)"
          if [ -n "${gov:-}" ]; then
            local major minor
            major="${gov%%.*}"
            minor="$(printf '%s' "$gov" | cut -d. -f2)"
            if [ "$major" -lt 1 ] || { [ "$major" -eq 1 ] && [ "${minor:-0}" -lt 25 ]; }; then
              printf 'dev-native: [core] warning: go %s < required 1.25 (best-effort check)\n' "$gov" >&2
            fi
          fi
        else
          missing=1
        fi
        ;;
      signal)
        if need_cmd "$svc" "cargo" "install stable Rust (edition2024-capable)"; then
          cargo --version >/dev/null 2>&1 || printf 'dev-native: [signal] warning: `cargo --version` failed (best-effort check)\n' >&2
        else
          missing=1
        fi
        ;;
      ai)
        need_cmd "$svc" "python3" "install python3" || missing=1
        ;;
      ops)
        if need_cmd "$svc" "dotnet" "install .NET SDK (net10.0)"; then
          dotnet --list-sdks >/dev/null 2>&1 || printf 'dev-native: [ops] warning: `dotnet --list-sdks` failed (best-effort check)\n' >&2
        else
          missing=1
        fi
        ;;
    esac
  done
  if [ "$missing" -ne 0 ]; then
    printf 'dev-native: missing prerequisites (no sudo-install attempted) — install the tools above and retry.\n' >&2
    return 1
  fi
}

# --- Service runners (each blocks; caller backgrounds them) ---
run_gateway() {
  PORT=3001 \
  OTEL_SERVICE_NAME=csprng-gateway \
    npx nx run gateway:serve
}

run_web() {
  PORT=3000 \
  OTEL_SERVICE_NAME=csprng-web \
    npx nx run @csprng/web:dev
}

run_core() {
  # NOTE: OTEL endpoint must stay scheme-less (host:port) — server.go uses
  # otlptracegrpc WithEndpoint, which does not accept a URL scheme.
  # Live-reload alternative: cd apps/core && air -c .air.toml
  cd apps/core
  PORT=8080 \
  GRPC_PORT=50051 \
  OTEL_EXPORTER_OTLP_ENDPOINT=localhost:4317 \
  OTEL_SERVICE_NAME=csprng-core \
    go run ./cmd/core
}

run_signal() {
  # NOTE: PORT is a placeholder today — the app ignores it.
  cd apps/signal
  PORT=8081 \
  OTEL_SERVICE_NAME=csprng-signal \
    cargo run --bin csprng-signal
}

run_ai() {
  if [ ! -f apps/ai/src/__main__.py ]; then
    printf 'dev-native: ai has no entrypoint yet (src/__main__.py missing) — skipping\n'
    if [ "$STRICT" -eq 1 ]; then
      return 1
    fi
    return 0
  fi
  # NOTE: PORT is a placeholder until a real server lands.
  cd apps/ai
  PORT=8082 \
  OTEL_SERVICE_NAME=csprng-ai \
    python3 -m src
}

run_ops() {
  # NOTE: PORT is a placeholder until a real server lands.
  cd apps/ops
  PORT=8083 \
  ASPNETCORE_URLS=http://localhost:8083 \
  OTEL_SERVICE_NAME=csprng-ops \
    dotnet run --project CsPrng.Ops.csproj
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

check_prereqs "${SELECTED[@]}"

# --- Supervision: background each service with prefixed logs; kill all on exit ---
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
  printf 'dev-native: starting %s\n' "$svc"
  # ai-skip must not kill the whole script: run_ai returns 0 on skip (unless --strict).
  if [ "$svc" = "ai" ] && [ ! -f apps/ai/src/__main__.py ]; then
    run_ai || exit "$?"
    return 0
  fi
  # Stream output with a per-service prefix.
  "run_${svc}" 2>&1 | while IFS= read -r line; do
    printf '[%s] %s\n' "$svc" "$line"
  done &
  PIDS+=("$!")
}

for svc in "${SELECTED[@]}"; do
  start_service "$svc"
done

printf 'dev-native: running [%s] — Ctrl-C to stop.\n' "${SELECTED[*]}"
wait
