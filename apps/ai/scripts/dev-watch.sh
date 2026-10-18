#!/usr/bin/env bash
#
# dev-watch.sh — run the ai dev process under a stdlib hot-restart watcher.
#
# Restarts the ENTIRE dev process (`python3 -m src` — HTTP + gRPC together,
# one shutdown path, one relaunch) when watched sources change. Uvicorn's
# built-in --reload cannot serve this entrypoint (programmatic uvicorn.Config
# with an app OBJECT rejects reload; verified TKT-272 Decision log), so the
# whole-process restart is the correct shape.
#
# Runnable from any CWD. No sudo, no secrets, no new dependencies
# (stdlib-only poller; no watchdog/watchexec/entr adoption).
#
# Usage:
#   ./apps/ai/scripts/dev-watch.sh [--help]
#
# Options:
#   -h, --help      Show this help and exit.
#
# Env (inherited by the child; localhost defaults per src/config.py):
#   CSPRNG_AI_WATCH_CHILD_CMD   child command (default: "python3 -m src";
#                               verification seam only — scratch-tree stub
#                               harness is the primary technique, TKT-272)
#   PORT / GRPC_PORT            HTTP / gRPC listen ports (defaults per config)
#   CORE_GRPC_URL               core target — NOTE: this grpcio build rejects
#                               "dns://localhost:..." ("no server name supplied
#                               in dns URI", the TKT-106q finding); use the
#                               bare target, e.g. CORE_GRPC_URL=localhost:50051
#   DATABASE_URL, NATS_URL, ... — passed through untouched
#
# Watch domain: apps/ai/src/**/*.py (generated src/gen/** included on
# purpose: regenerating stubs restarts the server). Skips __pycache__.
# Tests are outside src/ and are NOT watched.
#
# Behavior:
#   - poll 0.5s, restart after a 0.25s-stable change (debounce)
#   - on restart: SIGTERM → wait ≤10s → SIGKILL → relaunch
#   - crashed child is REPORTED, not restarted (crash-loop avoidance)
#   - SIGINT/SIGTERM to the watcher → SIGTERM child → wait → exit 0

set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
	sed -n '2,40p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
	exit 0
fi

if ! command -v python3 >/dev/null 2>&1; then
	printf 'dev-watch: missing required tool "python3" (install python3)\n' >&2
	exit 1
fi

CHILD_CMD="${CSPRNG_AI_WATCH_CHILD_CMD:-python3 -m src}"

# exec replaces the shell with the poller, so SIGTERM/SIGINT land on python.
exec python3 - "$APP_DIR" "$CHILD_CMD" <<'PYEOF'
import os
import shlex
import signal
import subprocess
import sys
import time

APP_DIR = sys.argv[1]
CHILD_CMD = sys.argv[2]
WATCH_ROOT = os.path.join(APP_DIR, "src")
POLL_S = 0.5
DEBOUNCE_S = 0.25
KILL_GRACE_S = 10
SKIP_DIRS = {"__pycache__"}


def snapshot():
    snap = {}
    for root, dirs, files in os.walk(WATCH_ROOT):
        dirs[:] = [d for d in dirs if d not in SKIP_DIRS]
        for name in files:
            if name.endswith(".py"):
                p = os.path.join(root, name)
                snap[p] = os.stat(p).st_mtime_ns
    return snap


class Watcher:
    def __init__(self):
        self.child = None
        self.restarts = 0
        self.stopping = False

    def spawn(self):
        self.child = subprocess.Popen(
            shlex.split(CHILD_CMD), cwd=APP_DIR
        )
        self.restarts += 1
        print(
            f"[watch] started child pid={self.child.pid} "
            f"({CHILD_CMD!r})",
            flush=True,
        )

    def stop_child(self, reason):
        if self.child is None or self.child.poll() is not None:
            return
        print(f"[watch] stopping child (pid={self.child.pid}): {reason}", flush=True)
        self.child.terminate()
        try:
            self.child.wait(timeout=KILL_GRACE_S)
        except subprocess.TimeoutExpired:
            print("[watch] child did not exit in grace — SIGKILL", flush=True)
            self.child.kill()
            self.child.wait()

    def request_stop(self, signum, frame):
        self.stopping = True
        self.stop_child(signal.Signals(signum).name)

    def stable_changed(self, first, second):
        """Diff two snapshots. Returns (changed_paths, is_any) — with debounce applied upstream."""
        changed = [p for p, m in second.items()
                   if first.get(p) != m]
        gone = [p for p in first if p not in second]
        added = [p for p in second if p not in first]
        items = changed + gone + added
        return items


def main():
    w = Watcher()
    signal.signal(signal.SIGINT, w.request_stop)
    signal.signal(signal.SIGTERM, w.request_stop)

    w.spawn()
    prev = snapshot()
    while not w.stopping:
        time.sleep(POLL_S)
        if w.stopping:
            break
        rc = w.child.poll()
        if rc is not None and not w.stopping:
            print(
                f"[watch] child exited (code={rc}) — waiting for a source "
                "change to restart (crash-loop avoidance)",
                flush=True,
            )
            # fall through to the change loop; spawn happens on next change
        cur = snapshot()
        if cur != prev:
            items = w.stable_changed(prev, cur)
            # debounce: wait until the view is stable
            for _ in range(16):
                time.sleep(DEBOUNCE_S)
                if w.stopping or snapshot() == cur:
                    break
                prev = cur
                cur = snapshot()
                items = w.stable_changed(prev, cur)
            if w.stopping:
                break
            if rc is not None or w.child.poll() is not None:
                # child is dead; restart counts a fresh spawn with no stop
                pass
            else:
                w.stop_child("source change")
            shown = ", ".join(
                os.path.relpath(i, APP_DIR) for i in items[:3]
            )
            printed = shown if len(items) <= 3 else f"{shown}, …"
            print(f"[watch] restart #{w.restarts + 1} — {printed}", flush=True)
            w.spawn()
            prev = cur
    print("[watch] watcher exiting", flush=True)


main()
PYEOF
