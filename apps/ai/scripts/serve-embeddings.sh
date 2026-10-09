#!/usr/bin/env bash
#
# serve-embeddings.sh — start the serve process that owns the pinned embedding
# model (TKT-106l).
#
# The FastAPI app in apps/ai is an HTTP CLIENT of that process: it reads
# EMBEDDING_BASE_URL and forwards /v1/embeddings to it. This script is the other
# half — the separately-launched process that holds the weights. It exists so the
# serve command is DERIVED from the app's own config surface instead of being
# hand-written a second time in a manifest, which is how the client gate and the
# serve sizing would otherwise drift apart.
#
# Runnable from any CWD. No sudo, no secrets, no hardcoded K8s service names:
# every knob is an EMBEDDING_* environment variable.
#
# Usage:
#   apps/ai/scripts/serve-embeddings.sh [--print] [--help]
#
#   (default)  exec the serve process with the derived argv
#   --print   print the argv instead of starting anything (dry run)
#
# House rule 5: starting the process is an operator action. Nothing in the test
# suite or in CI runs this script.

set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

usage() {
  cat <<'EOF'
Usage: apps/ai/scripts/serve-embeddings.sh [OPTIONS]

Start the serve process that owns the pinned embedding model. The FastAPI app is
its HTTP client (EMBEDDING_BASE_URL).

Options:
  -h, --help   Show this help and exit.
  --print      Print the derived serve argv without starting the process.

Env (localhost defaults, override by exporting before running):
  EMBEDDING_BASE_URL=http://localhost:8000
  EMBEDDING_MODEL_REVISION=<hf-commit-sha of the weights actually loaded>
  EMBEDDING_MAX_MODEL_LEN=512
  EMBEDDING_MAX_NUM_SEQS=8
  EMBEDDING_MAX_NUM_BATCHED_TOKENS=8192
  EMBEDDING_DTYPE=auto
  EMBEDDING_CLIENT_POOL_SIZE=8
  EMBEDDING_REQUEST_TIMEOUT_SECONDS=30
  EMBEDDING_PROBE_TIMEOUT_SECONDS=5
  EMBEDDING_MAX_INPUTS_PER_REQUEST=32
  EMBEDDING_MAX_INPUT_CHARS=8192

Model: BAAI/bge-base-en-v1.5 (ADR-019 D1, accepted). The pin lives in exactly
one place — apps/ai/src/embedding_service.py — and this script reads it from
there rather than repeating it.
EOF
}

PRINT=0
for arg in "$@"; do
  case "$arg" in
    -h | --help)
      usage
      exit 0
      ;;
    --print)
      PRINT=1
      ;;
    *)
      printf 'serve-embeddings: unknown flag %q (see --help)\n' "$arg" >&2
      exit 2
      ;;
  esac
done

PYTHON="$APP_DIR/.venv/bin/python"
SERVE="$APP_DIR/.venv/bin/vllm"

if [ ! -x "$PYTHON" ]; then
  printf 'serve-embeddings: apps/ai/.venv is missing — run "uv sync" in apps/ai first\n' >&2
  exit 1
fi

# One argument per line, so no argv is exposed to shell word splitting.
mapfile -t SERVE_ARGS < <(cd "$APP_DIR" && "$PYTHON" -m src.embedding_service --print-serve-command)

if [ "$PRINT" -eq 1 ]; then
  printf 'vllm serve'
  printf ' %q' "${SERVE_ARGS[@]}"
  printf '\n'
  exit 0
fi

if [ ! -x "$SERVE" ]; then
  printf 'serve-embeddings: %s is missing — run "uv sync" in apps/ai first\n' "$SERVE" >&2
  exit 1
fi

exec "$SERVE" serve "${SERVE_ARGS[@]}"
