#!/usr/bin/env bash
# recover-session-log.sh — break-glass replay for a fused session-log file.
#
# Runbook: docs/runbooks/session-log-recovery.md (read it first; this script
# implements §2-§6 mechanically and refuses anywhere the runbook says stop).
# Linked ticket: TKT-252.
#
# Fail-closed: default is --dry-run (report only, writes nothing in the repo).
# --execute requires --file (single path under docs/sessions/, --root
# override for hermetic fixtures, mirroring gate-doc-integrity.mjs /
# gate-session-stamp-future.mjs --root precedent) + --backup-dir (OUTSIDE the
# repo). Refuses on: quiesce drift, missing/unverified backup, non-conforming
# headings, out-of-order stamps, per-section ticket ambiguity (zero or >1
# distinct TKT refs — the replay commit cannot carry Refs otherwise; refuse,
# never waive silently), and any hash mismatch.
#
# This script NEVER amends, NEVER rebases, NEVER pushes. No such code path
# exists below; do not add one.
#
# Exit codes: 0 clean / dry-run-ok · 1 finding/block · 2 usage error.
set -euo pipefail
export LC_ALL=C   # deterministic lexicographic stamp comparison

ROOT=""
MODE="dry-run"
FILE=""
BACKUP_DIR=""
BACKUP_NAME=""

usage() {
  cat <<'EOF'
recover-session-log.sh — break-glass session-log replay (fail-closed)

USAGE:
  scripts/recover-session-log.sh [--root <dir>] --file <path> [--backup-dir <dir>]
  scripts/recover-session-log.sh --execute --file <path> --backup-dir <dir> [--root <dir>]

MODES (default --dry-run: report only, writes nothing in the repo):
  --dry-run    List section blocks, order verdict, per-block ticket refs,
               and what WOULD commit. Requires --file.
  --execute    Quiesce-check, back up, byte-verify, reset that ONE file to
               HEAD, replay blocks programmatically with per-block hash
               checks, one commit per lane-section, then run the stamp gates.
               Requires --file + --backup-dir.

OPTIONS:
  --file <path>       Single session file. Must resolve under
                      <root>/docs/sessions/ and end in .md; refused otherwise.
  --backup-dir <dir>  Directory OUTSIDE the repo holding the backup copy
                      (basename-identical). Required for --execute.
  --root <dir>        Repo root override (default: git top-level). Hermetic:
                      exercise the script against a throwaway fixture without
                      touching the real corpus — the proof mode.
  --help, -h          This text.

REFUSALS (exit 1): quiesce drift since announcement; backup missing or hash
mismatch; any `## ` heading not matching the canonical stamp shape;
stamps out of order; any section block with zero or multiple distinct
TKT refs; any per-block hash mismatch on replay; stamp-gate FAIL.

EXIT: 0 clean/dry-run-ok · 1 finding/block · 2 usage.
EOF
}

die_usage() { echo "error: $1" >&2; echo "Run with --help." >&2; exit 2; }
refuse() { echo "REFUSED: $1" >&2; exit 1; }

STAMP_RE='^## [0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}[+-][0-9]{2}:[0-9]{2} — '

# ── arg parsing ──────────────────────────────────────────────────────────
while [ $# -gt 0 ]; do
  case "${1:-}" in
    --dry-run) MODE="dry-run"; shift ;;
    --execute) MODE="execute"; shift ;;
    --file) FILE="${2:-}"; shift 2 ;;
    --backup-dir) BACKUP_DIR="${2:-}"; shift 2 ;;
    --root) ROOT="${2:-}"; shift 2 ;;
    --help|-h) usage; exit 0 ;;
    *) die_usage "unknown argument: $1" ;;
  esac
done

[ -n "$FILE" ] || die_usage "--file <path> is required"
if [ "$MODE" = "execute" ] && [ -z "$BACKUP_DIR" ]; then
  die_usage "--execute requires --file + --backup-dir"
fi

# Resolve root (default: enclosing git top-level) and confine --file.
if [ -z "$ROOT" ]; then
  ROOT="$(git rev-parse --show-toplevel 2>/dev/null)" \
    || die_usage "not inside a git repo and no --root given"
fi
case "$FILE" in
  /*) ABS_FILE="$FILE" ;;
  *) ABS_FILE="$ROOT/$FILE" ;;
esac
SESSIONS_DIR="$ROOT/docs/sessions"
case "$ABS_FILE" in
  "$SESSIONS_DIR"/*.md) ;;
  *) die_usage "--file must be a single .md path under docs/sessions/ (got: $FILE)" ;;
esac
[ -f "$ABS_FILE" ] || die_usage "--file not found: $ABS_FILE"
REL_FILE="${ABS_FILE#"$ROOT"/}"
BACKUP_NAME="$(basename "$ABS_FILE")"

# --backup-dir must be OUTSIDE the repo (a stray in-tree scope gets swept).
if [ -n "$BACKUP_DIR" ]; then
  case "$BACKUP_DIR" in
    /*) ABS_BACKUP_DIR="$BACKUP_DIR" ;;
    *) ABS_BACKUP_DIR="$ROOT/$BACKUP_DIR" ;;
  esac
  case "$ABS_BACKUP_DIR/" in
    "$ROOT"/*) die_usage "--backup-dir must be OUTSIDE the repo (got: $BACKUP_DIR)" ;;
  esac
fi

hash_of() { sha256sum -- "$1" | awk '{print $1}'; }

# ── section inventory (byte-exact slices via sed; never hand-copied) ──────
block_tickets() { # <blockfile> -> comma list of distinct TKT refs
  grep -o -E 'TKT-[0-9]+[a-z]*' "$1" | sort -u | tr '\n' ',' | sed 's/,$//'
}

# Build block bounds: "start end" pairs, end = next start - 1 (or EOF).
mapfile -t HEADING_LINES < <(grep -n '^## ' -- "$ABS_FILE" | cut -d: -f1)
TOTAL_LINES="$(wc -l < "$ABS_FILE")"
NBLOCKS="${#HEADING_LINES[@]}"
[ "$NBLOCKS" -gt 0 ] || refuse "no '## ' section blocks found in $REL_FILE"

TMPD="$(mktemp -d 2>/dev/null || mktemp -d -t recovery)"
trap 'rm -rf -- "$TMPD"' EXIT

echo "recover-session-log.sh — mode=$MODE file=$REL_FILE blocks=$NBLOCKS"
echo "inventory (mechanical, from file bytes — nothing retyped):"
echo ""

FINDING=0
PREV_STAMP=""
i=0
while [ "$i" -lt "$NBLOCKS" ]; do
  s="${HEADING_LINES[$i]}"
  if [ "$((i + 1))" -lt "$NBLOCKS" ]; then
    e="$((HEADING_LINES[$((i + 1))] - 1))"
  else
    e="$TOTAL_LINES"
  fi
  idx="$((i + 1))"
  head_line="$(sed -n "${s}p" -- "$ABS_FILE")"
  if [[ "$head_line" =~ $STAMP_RE ]]; then
    stamp="${BASH_REMATCH[0]#\#\# }"
    stamp="${stamp% — }"
    ok=1
  else
    stamp="NON-CONFORMING"
    ok=0
  fi
  sed -n "$s,${e}p" -- "$ABS_FILE" > "$TMPD/block-$idx.txt"
  bh="$(hash_of "$TMPD/block-$idx.txt")"
  tix="$(block_tickets "$TMPD/block-$idx.txt" || true)"
  [ -z "$tix" ] && tix="(none)"
  n_tix=0
  if [ "$tix" != "(none)" ]; then
    n_tix="$(tr ',' '\n' <<<"$tix" | wc -l)"
  fi
  echo "  block $idx  lines $s-$e  stamp=$stamp  tickets=$tix  sha256=${bh:0:16}…"
  if [ "$ok" -ne 1 ]; then
    echo "    FINDING: non-conforming heading at line $s: $head_line"
    FINDING=1
  else
    if [ -n "$PREV_STAMP" ] && [[ "$stamp" < "$PREV_STAMP" ]]; then
      echo "    FINDING: out-of-order stamp $stamp follows $PREV_STAMP"
      FINDING=1
    fi
    PREV_STAMP="$stamp"
  fi
  if [ "$tix" = "(none)" ]; then
    echo "    FINDING: block $idx names no TKT ref — replay commit cannot carry Refs"
    FINDING=1
  elif [ "$n_tix" -gt 1 ]; then
    echo "    FINDING: block $idx names $n_tix tickets ($tix) — ambiguous, operator must split by hand per runbook §8"
    FINDING=1
  fi
  i="$((i + 1))"
done
echo ""
if [ "$FINDING" -eq 0 ]; then
  echo "order verdict: PASS ($NBLOCKS stamps, non-decreasing)"
else
  echo "order verdict: FAIL (see FINDING lines above)"
fi

if [ "$MODE" = "dry-run" ]; then
  echo ""
  echo "WOULD commit (one commit per lane-section, operator as committer, no impersonation):"
  i=0
  while [ "$i" -lt "$NBLOCKS" ]; do
    s="${HEADING_LINES[$i]}"
    head_line="$(sed -n "${s}p" -- "$ABS_FILE")"
    echo "  - $head_line  →  docs(sessions): replay <stamp> <lane> + Refs:<its single TKT>"
    i="$((i + 1))"
  done
  echo ""
  if [ "$FINDING" -ne 0 ]; then
    echo "VERDICT: BLOCK — resolve FINDINGs before --execute."
    exit 1
  fi
  echo "VERDICT: DRY-RUN-OK — no finding. Re-run with --execute --backup-dir <outside-repo-dir> to replay."
  exit 0
fi

# ── --execute past this point ────────────────────────────────────────────
[ "$FINDING" -eq 0 ] || refuse "dry-run findings unresolved — will not execute"

echo ""
echo "quiesce check (hash twice with pause; drift → stop):"
H1="$(hash_of "$ABS_FILE")"
sleep 10
H2="$(hash_of "$ABS_FILE")"
echo "  hash-1=$H1"
echo "  hash-2=$H2"
[ "$H1" = "$H2" ] || refuse "file drifted during quiesce pause — a lane is still writing; re-announce freeze (§2)"

mkdir -p -- "$ABS_BACKUP_DIR"
BACKUP_PATH="$ABS_BACKUP_DIR/$BACKUP_NAME"
if [ -f "$BACKUP_PATH" ]; then
  HB="$(hash_of "$BACKUP_PATH")"
  echo "existing backup: $BACKUP_PATH sha256=$HB"
  [ "$HB" = "$H2" ] || refuse "drift since backup (live $H2 != backup $HB) — re-backup by moving it aside, never auto-overwrite"
else
  cp -- "$ABS_FILE" "$BACKUP_PATH"
  HB="$(hash_of "$BACKUP_PATH")"
  [ "$HB" = "$H2" ] || refuse "backup byte-verify failed after copy — will not reset"
  echo "backup written + byte-verified: $BACKUP_PATH sha256=$HB"
fi

echo "scoped reset of that ONE file (verified-backup exception, runbook §4):"
HEAD_BLOB="$TMPD/head.txt"
git -C "$ROOT" show "HEAD:$REL_FILE" > "$HEAD_BLOB" \
  || refuse "file has no HEAD blob (untracked?) — no safe reset exists; escalate per §8"
git -C "$ROOT" show "HEAD:$REL_FILE" > "$ABS_FILE"
echo "  reset done; backup holds all $NBLOCKS blocks ($BACKUP_PATH)"
# Already-committed prefix: blocks at/before HEAD's last stamp are NOT replayed
# (replaying them would duplicate committed sections).
HEAD_LAST="$(grep '^## ' -- "$HEAD_BLOB" | tail -n 1 | sed -E 's/^## ([0-9T:+-]+) — .*/\1/')"
echo "  HEAD last stamp: ${HEAD_LAST:-(none)}"

echo "replaying uncommitted blocks from backup (per-block hash-checked):"
REPLAYED=0
FIRST_MSG_DONE=0
i=0
while [ "$i" -lt "$NBLOCKS" ]; do
  s="${HEADING_LINES[$i]}"
  if [ "$((i + 1))" -lt "$NBLOCKS" ]; then
    e="$((HEADING_LINES[$((i + 1))] - 1))"
  else
    e="$TOTAL_LINES"
  fi
  idx="$((i + 1))"
  # Slice from BACKUP (never the pre-reset bytes, never retyped).
  sed -n "$s,${e}p" "$BACKUP_PATH" > "$TMPD/replay-$idx.txt"
  want="$(hash_of "$TMPD/replay-$idx.txt")"
  head_line="$(sed -n "1p" "$TMPD/replay-$idx.txt")"
  stamp="$(sed -E 's/^## ([0-9T:+-]+) — .*/\1/' <<<"$head_line")"
  if [ -n "$HEAD_LAST" ] && [[ ! "$stamp" > "$HEAD_LAST" ]]; then
    echo "  block $idx already committed (stamp=$stamp <= HEAD $HEAD_LAST) — skipped"
    i="$((i + 1))"
    continue
  fi
  # Surgery-record carrier: first replay commit body names backup + hash (runbook §7).
  if [ "$FIRST_MSG_DONE" -eq 0 ]; then
    SURGERY="break-glass replay of $REL_FILE from verified backup $BACKUP_PATH (sha256 $HB), $NBLOCKS blocks inventoried"
  fi
  cat "$TMPD/replay-$idx.txt" >> "$ABS_FILE"
  # Hash-check the appended tail against the backup slice.
  tail_lines="$(wc -l < "$TMPD/replay-$idx.txt")"
  tail -n "$tail_lines" -- "$ABS_FILE" > "$TMPD/got-$idx.txt"
  got="$(hash_of "$TMPD/got-$idx.txt")"
  [ "$want" = "$got" ] || refuse "block $idx hash mismatch after append (want $want, got $got) — stopped per §8"
  tix="$(block_tickets "$TMPD/replay-$idx.txt" || true)"
  if [ "$FIRST_MSG_DONE" -eq 0 ]; then
    git -C "$ROOT" add -- "$REL_FILE"
    git -C "$ROOT" commit -m "docs(sessions): replay $stamp (break-glass, backup ${HB:0:8})" \
      -m "$SURGERY." -m "Refs: $tix" -- "$REL_FILE" \
      || refuse "commit failed for block $idx — stopped per §8"
    FIRST_MSG_DONE=1
  else
    git -C "$ROOT" add -- "$REL_FILE"
    git -C "$ROOT" commit -m "docs(sessions): replay $stamp (break-glass, backup ${HB:0:8})" \
      -m "Replayed verbatim from verified backup $BACKUP_PATH (sha256 $HB)." -m "Refs: $tix" -- "$REL_FILE" \
      || refuse "commit failed for block $idx — stopped per §8"
  fi
  echo "  block $idx replayed + committed (stamp=$stamp Refs:$tix)"
  REPLAYED="$((REPLAYED + 1))"
  i="$((i + 1))"
done
[ "$REPLAYED" -gt 0 ] || refuse "nothing to replay (all blocks already committed) — no-op, freeze can lift"

echo "gate-check (PASS required on both):"
# NOTE: the order gate takes bare file args (no `--` separator — it has no
# flag parser); the future gate scans the corpus and takes no file argument.
node "$ROOT/scripts/gate-session-stamp-order.mjs" "$ABS_FILE" \
  || refuse "stamp-order gate FAIL after replay — stopped per §8"
node "$ROOT/scripts/gate-session-stamp-future.mjs" \
  || refuse "stamp-future gate FAIL after replay — stopped per §8"
echo "VERDICT: CLEAN — $REPLAYED blocks replayed, gates PASS. Lift the freeze explicitly."
exit 0
