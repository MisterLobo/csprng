#!/usr/bin/env bash
#
# dev.sh — run the ai service natively on the host.
#
# Mirrors `scripts/dev-native.sh` run_ai (CWD apps/ai, PORT 8082).
# Runnable from any CWD. No sudo, no secrets, no hardcoded K8s names.
#
# Usage:
#   ./apps/ai/scripts/dev.sh [--strict] [--help]
#
# NOTE: PORT is a placeholder until a real server lands.

set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REPO_ROOT="$(cd "$APP_DIR/../.." && pwd)"

usage() {
  cat <<'EOF'
Usage: apps/ai/scripts/dev.sh [OPTIONS]

Run the ai service natively (python3 -m src, CWD apps/ai).

Options:
  -h, --help      Show this help and exit.
  --strict        Exit non-zero when src/__main__.py is missing (default: skip with message).

Env (localhost defaults, override by exporting before running):
  EMBEDDING_BACKEND=vllm
  EMBEDDING_FASTEMBED_THREADS=
  EMBEDDING_FASTEMBED_BATCH_SIZE=256
  EMBEDDING_FASTEMBED_CACHE_DIR=
  EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY=0
  # EMBEDDING_FASTEMBED_CUDA is auto|true|false; auto (the default) uses CUDA
  # when the runtime offers it and a device is usable, else the CPU.
  EMBEDDING_FASTEMBED_CUDA=auto
  DATABASE_URL=postgres://csprng:csprng@localhost:5432/csprng
  NATS_URL=nats://localhost:4222
  OPENBAO_ADDR=http://localhost:8200
  VALKEY_ADDR=localhost:6379
  OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
  PORT=8082
  OTEL_SERVICE_NAME=csprng-ai
EOF
}

STRICT=0
for arg in "$@"; do
  case "$arg" in
    -h|--help)
      usage
      exit 0
      ;;
    --strict)
      STRICT=1
      ;;
    *)
      printf 'dev-native: ai: unknown flag %q (see --help)\n' "$arg" >&2
      exit 2
      ;;
  esac
done

if ! command -v python3 >/dev/null 2>&1; then
  printf 'dev-native: [ai] missing required tool "python3" (install python3)\n' >&2
  printf 'dev-native: missing prerequisites (no sudo-install attempted) — install the tools above and retry.\n' >&2
  exit 1
fi

if [ ! -f "$APP_DIR/src/__main__.py" ]; then
  printf 'dev-native: ai has no entrypoint yet (src/__main__.py missing) — skipping\n'
  if [ "$STRICT" -eq 1 ]; then
    exit 1
  fi
  exit 0
fi

: "${DATABASE_URL:=postgres://csprng:csprng@localhost:5432/csprng}"
: "${NATS_URL:=nats://localhost:4222}"
: "${OPENBAO_ADDR:=http://localhost:8200}"
: "${VALKEY_ADDR:=localhost:6379}"
: "${OTEL_EXPORTER_OTLP_ENDPOINT:=http://localhost:4317}"
export DATABASE_URL NATS_URL OPENBAO_ADDR VALKEY_ADDR OTEL_EXPORTER_OTLP_ENDPOINT

cd "$APP_DIR"
PORT=8082 \
OTEL_SERVICE_NAME=csprng-ai \
  python3 -m src
