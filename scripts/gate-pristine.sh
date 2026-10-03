#!/usr/bin/env bash
# gate-pristine.sh — run the cross-runtime gate against a pristine checkout of HEAD
#
# Creates a detached worktree at HEAD, runs the gate inside it (never the
# caller's working tree), guarantees teardown on every exit path, and
# propagates the gate's exit code.
set -euo pipefail

usage() {
  cat <<'EOF'
gate-pristine.sh — pristine HEAD gate

USAGE:
  scripts/gate-pristine.sh [--help] [--gate <cmd>]

WHAT IT DOES:
  1. Resolves the committed state: HEAD of the current repo.
  2. Creates a detached git worktree at HEAD under a mktemp dir.
  3. Runs the gate inside that worktree (never the caller's tree):
     default gate stages = gofmt -l, go vet ./..., go test ./... -count=1
     with go tool cover (internal/ >= 60%), Signal cargo check --all-targets,
     gateway typecheck/lint/test via nx.
  4. Teardown: the worktree and temp dir are removed on EXIT via trap,
     on success, failure, or signal ("teardown guarantee").
  5. Exit-code contract: the script exits with the gate's exit code.

OPTIONS:
  --help        Print this usage and exit 0.
  --gate <cmd>  TEST-ONLY seam: replace the default gate stages with <cmd>
                (run inside the pristine worktree, via bash -c). Used to
                exercise the lifecycle in AC2/AC3. NOT a substitute for the
                real gate — the default remains the full cross-runtime gate.

RECOVERY:
  If a signal ever bypasses the trap, run: git worktree prune
EOF
}

GATE_CMD=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --help|-h)
      usage
      exit 0
      ;;
    --gate)
      [[ $# -ge 2 ]] || { echo "error: --gate requires a command" >&2; exit 2; }
      GATE_CMD="$2"
      shift 2
      ;;
    *)
      echo "error: unknown argument: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

CALLER_CWD="$(pwd)"
ROOT="$(git rev-parse --show-toplevel)"
TMP="$(mktemp -d)"
WORKTREE="$TMP/worktree"

cleanup() {
  cd "$CALLER_CWD" 2>/dev/null || true
  if [[ -n "${WORKTREE:-}" && -d "${WORKTREE:-}" ]]; then
    git -C "$ROOT" worktree remove --force "$WORKTREE" 2>/dev/null || true
  fi
  [[ -n "${TMP:-}" && -d "${TMP:-}" ]] && rm -rf "$TMP" || true
}
trap cleanup EXIT

echo "gate-pristine: HEAD=$(git -C "$ROOT" rev-parse --short HEAD) worktree=$WORKTREE"
git -C "$ROOT" worktree add --detach "$WORKTREE" HEAD >/dev/null
cd "$WORKTREE"

run_full_gate() {
  echo "gate-pristine: stage 1/5 gofmt -l"
  local fmt_out
  fmt_out="$(cd apps/core && gofmt -l .)"
  if [[ -n "$fmt_out" ]]; then
    echo "gofmt -l (apps/core): unformatted files:" >&2
    echo "$fmt_out" >&2
    return 1
  fi

  echo "gate-pristine: stage 2/5 go vet ./..."
  (cd apps/core && go vet ./...)

  echo "gate-pristine: stage 3/5 go test + coverage"
  (cd apps/core && go test ./... -count=1 -coverprofile=coverage.out)
  (cd apps/core && go tool cover -func=coverage.out | awk '/internal\//{s+=$3; n++} END{ if (n==0) exit 1; printf "internal/ func-coverage avg: %.1f%% (n=%d)\n", s/n, n; exit (s/n >= 60.0 ? 0 : 1) }')

  echo "gate-pristine: stage 4/5 signal cargo check"
  (cd apps/signal && cargo check --all-targets)

  echo "gate-pristine: stage 5/5 gateway typecheck/lint/test"
  pnpm nx run gateway:typecheck
  pnpm nx run gateway:lint
  pnpm nx run gateway:test
}

rc=0
if [[ -n "$GATE_CMD" ]]; then
  echo "gate-pristine: running injected --gate command (test seam): $GATE_CMD"
  bash -c "$GATE_CMD" || rc=$?
else
  run_full_gate || rc=$?
fi

echo "gate-pristine: gate exit code = $rc; teardown of worktree follows"
exit "$rc"
