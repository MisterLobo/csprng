#!/usr/bin/env bash
#
# gen-proto.sh — generate Python gRPC stubs from the shared repo-root contracts.
#
# Uses grpcio-tools via `uv run --with` (ephemeral env, pinned version — no
# repo lockfile change needed). Local codegen only, no remote plugins, per the
# self-hosted posture. Output apps/ai/src/gen/ is per-runtime-local and
# gitignored except __init__.py; never commit *_pb2*.py (TKT-058).
#
# Runnable from any CWD. Requires: uv, network for the first grpcio-tools
# resolve (cached afterwards).
#
# Usage:
#   ./apps/ai/scripts/gen-proto.sh
#
# Canonical grpc_tools.protoc equivalent (if uv is unavailable):
#   python3 -m grpc_tools.protoc \
#     -I../../proto \
#     --python_out=src/gen --grpc_python_out=src/gen \
#     ../../proto/csprng/signal/v1/signal.proto \
#     ../../proto/grpc/health/v1/health.proto

set -euo pipefail

# Pinned codegen toolchain (Apache-2.0, grpc/grpc — license row in TKT-058).
GRPCIO_TOOLS_PIN="grpcio-tools==1.76.0"

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PROTO_ROOT="$APP_DIR/../../proto"
OUT_DIR="$APP_DIR/src/gen"

for tool in uv python3; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    printf 'gen-proto: missing required tool %q\n' "$tool" >&2
    exit 1
  fi
done

mkdir -p "$OUT_DIR"
# Committed package marker so `python3 -m src` stays importable (TKT-058).
touch "$OUT_DIR/__init__.py"

uv run --with "$GRPCIO_TOOLS_PIN" --no-project -- python -m grpc_tools.protoc \
  "-I$PROTO_ROOT" \
  "--python_out=$OUT_DIR" \
  "--grpc_python_out=$OUT_DIR" \
  "$PROTO_ROOT/csprng/signal/v1/signal.proto" \
  "$PROTO_ROOT/csprng/search/v1/search.proto" \
  "$PROTO_ROOT/grpc/health/v1/health.proto"

# The vendored grpc.health.v1 stubs land in a top-level `grpc/` tree that
# collides with the grpcio runtime package of the same name. Follow the
# ecosystem convention (grpcio-health-checking ships `grpc_health_v1`):
# relocate to `grpc_health/` and rewrite ONLY the intra-package import line.
# Wire routes ('/grpc.health.v1.Health/...') are untouched — contract intact.
rm -rf "$OUT_DIR/grpc_health"
mkdir -p "$OUT_DIR/grpc_health"
mv "$OUT_DIR/grpc/health/v1" "$OUT_DIR/grpc_health/v1"
rm -rf "$OUT_DIR/grpc"
python3 - "$OUT_DIR/grpc_health/v1/health_pb2_grpc.py" <<'EOF'
import pathlib
import sys

target = pathlib.Path(sys.argv[1])
text = target.read_text()
old = "from grpc.health.v1 import health_pb2"
new = "from grpc_health.v1 import health_pb2"
assert old in text, f"expected import not found in {target}"
target.write_text(text.replace(old, new))
EOF

printf 'gen-proto: wrote %s\n' "$OUT_DIR"
ls "$OUT_DIR"
