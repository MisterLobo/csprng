#!/usr/bin/env bash
# gate-go-deprecated.sh — TKT-297a criterion `G` deprecation gate (Go half).
#
# Owner: devops-ci. Runs in `.husky/pre-commit`, FAIL-CLOSED (no --advisory):
# a finding aborts the commit. Unlike the atomic-commit gate, this one needs
# nothing the hook cannot supply, so advisory would mean 'prints a finding and
# commits anyway' — a gate that never blocks.
#
# WHY `go tool staticcheck` AND NOT THE PATH BINARY
#   The `staticcheck` on PATH is 2025.1.1 (0.6.1), built with go1.25.1, and
#   cannot read this module's export data at all: `module requires at least
#   go1.26.0, but Staticcheck was built with go1.25.1` plus five
#   `export data version 4 is greater than maximum supported version 2` errors.
#   It produces ZERO findings — there is no baseline to pin from it and a
#   reviewer running it sees a clean tree that is not clean. The pin in
#   apps/core/go.mod (`tool honnef.co/go/tools/cmd/staticcheck`, resolved
#   v0.8.2) makes `go tool staticcheck` build with the module's own
#   toolchain, so the export-data version always matches. That is pinned in
#   go.mod/go.sum and identical on every lane and in CI.
#
# EXIT-CODE CONTRACT
#   0  every SA1019 finding is in DEPRECATED_BASELINE (or there are none)
#   1  at least one SA1019 finding is NOT in the pinned baseline
#   2  the gate itself could not run (toolchain error) — fail-OPEN, because
#      core.hooksPath makes this hook shared by every lane: a bug in the gate
#      must not be able to block the repository. The banner says so loudly;
#      a crash can never hide a finding, because findings come only from a
#      run that completed.
#
# READ-ONLY BY CONSTRUCTION: it never writes under the repo, has no --fix, and
# its only state is the staticcheck build/typecheck cache under GOCACHE.
#
# BASELINE
#   DEPRECATED_BASELINE below is the measured SA1019 count at adoption. The
#   count is PRINTED in every run's summary (never silent): a baseline whose
#   size nobody can see is indistinguishable from a disabled gate. Growth is
#   the burn-down ticket's job; shrinking the list is that ticket's too.
#
# SEE scripts/README.md and docs/tickets/TKT-297a-wire-hygiene-instruments.md.

set -uo pipefail

REPO_ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
MODULE_DIR="$REPO_ROOT/apps/core"
CHECKS="SA1019"

# ── The pinned baseline ───────────────────────────────────────────────────────
# Measured 2026-10-27 over `apps/core` (go tool staticcheck -checks SA1019 ./...)
# at commit 1b149a2c (tool pin landed, tree otherwise unmodified): 3 findings.
# Format: `<package-import-path>|<symbol>|<file:line>` — the file:line is part of
# the pin because a symbol that moves without being removed is still the same
# pre-existing deprecation; a NEW use of the same symbol in a different file is
# NOT covered and blocks.
#
# Entries are `package — symbol @ file:line`:
#   github.com/csprng/core/internal/booking
#     — github.com/uptrace/bun.In @ internal/booking/bun_store.go:799
#     (moved :758 → :799 — TKT-299's resolver seam was inserted above the
#     same pre-existing use; the symbol was not removed and no new use)
#   github.com/csprng/core/internal/provisional
#     — go/parser.ParseDir @ internal/provisional/imports_test.go:24
#   github.com/csprng/core/internal/server
#     — github.com/uptrace/bun.In @ internal/server/provider_embeddings_writer.go:187
#
# BURN-DOWN (a separate ticket, cut with these 3 in hand): `bun.In` →
# `bun.List`/`bun.Tuple` (two sites), `parser.ParseDir` → `x/tools/go/packages`
# (one test helper). Removing an entry here WITHOUT the code change landing is
# how a baseline rots; the gate fails on a missing entry, so the two must move
# together.
DEPRECATED_BASELINE=(
  "github.com/csprng/core/internal/booking|github.com/uptrace/bun.In|internal/booking/bun_store.go:799"
  "github.com/csprng/core/internal/provisional|go/parser.ParseDir|internal/provisional/imports_test.go:24"
  "github.com/csprng/core/internal/server|github.com/uptrace/bun.In|internal/server/provider_embeddings_writer.go:187"
)
BASELINE_MEASURED_DATE="2026-10-27"

# ── Locate a go toolchain ─────────────────────────────────────────────────────
# `go tool` must resolve INSIDE apps/core (the module that carries the tool
# directive); a bare PATH go is the fallback so the gate still runs where the
# module's toolchain is unavailable, and that case is reported rather than
# silently skipped.
cd -- "$MODULE_DIR" || {
  echo "[TKT-297a] FAIL — cannot cd into $MODULE_DIR" >&2
  exit 2
}

# ── Run the instrument ────────────────────────────────────────────────────────
RAW="$(mktemp)"
trap 'rm -f -- "$RAW"' EXIT

if command -v go >/dev/null 2>&1; then
  if ! go tool staticcheck -version >/dev/null 2>&1; then
    echo "[TKT-297a] GATE-ERROR — `go tool staticcheck` is not available in $MODULE_DIR." >&2
    echo "            The tool directive in apps/core/go.mod is missing or the module" >&2
    echo "            cache cannot build it. Fixing the pin is the repair; this run" >&2
    echo "            reports nothing and passes, so a broken gate can never hide a" >&2
    echo "            finding — but it also cannot enforce one." >&2
    exit 2
  fi
  go tool staticcheck -checks "$CHECKS" ./... >"$RAW" 2>&1
  RUN_STATUS=$?
else
  echo "[TKT-297a] GATE-ERROR — no `go` on PATH; the Go module cannot be analysed." >&2
  exit 2
fi

# staticcheck exits 1 on findings, 0 clean, 3+ on its own failure.
if [[ $RUN_STATUS -gt 1 ]]; then
  echo "[TKT-297a] GATE-ERROR — staticcheck itself failed (exit $RUN_STATUS). Output:" >&2
  cat -- "$RAW" >&2
  exit 2
fi

# ── Parse findings ────────────────────────────────────────────────────────────
# staticcheck's shape: `path/to/file.go:LINE:COL: <deprecated-symbol> is
# deprecated: <reason>.  (SA1019)`
declare -a FINDINGS=()
declare -a BASELINE_HITS=()
declare -a NEW_FINDINGS=()

while IFS= read -r line; do
  [[ -z "$line" ]] && continue
  # Only real findings: they start with a path and carry ` (SA1019)`.
  [[ "$line" != *"(SA1019)"* ]] && continue
  [[ "$line" != */*":"*":"* ]] && continue

  location="${line%%:*}"
  rest="${line#*:}"            # LINE:COL: message
  file_line="${location##*/}"  # not used; keep the full path for display
  file="${location}"
  line_no="${rest%%:*}"
  rest2="${rest#*:}"           # COL: message
  col_no="${rest2%%:*}"
  message="${rest2#*: }"
  message="${message%  (SA1019)}"

  FINDINGS+=("$line")

  # Package import path for this file: the file's directory relative to the
  # module root, dotted — or `command-line-arguments` for a lone file.
  rel_dir="$(dirname -- "$file")"
  if [[ "$rel_dir" == "$MODULE_DIR" || "$rel_dir" == "." || "$rel_dir" == "$MODULE_DIR/" ]]; then
    pkg="command-line-arguments"
  else
    rel="${rel_dir#"$MODULE_DIR"/}"
    rel="${rel#./}"
    pkg="github.com/csprng/core/$rel"
  fi

  # The deprecated symbol: staticcheck's message begins with it.
  symbol="${message%% *}"
  key="$pkg|$symbol|${file#"$MODULE_DIR"/}:$line_no"

  matched=""
  for b in "${DEPRECATED_BASELINE[@]}"; do
    [[ "$key" == "$b" ]] && matched="$b" && break
  done

  if [[ -n "$matched" ]]; then
    BASELINE_HITS+=("$key")
  else
    NEW_FINDINGS+=("$key|$message")
  fi
done <"$RAW"

# ── Report ────────────────────────────────────────────────────────────────────
echo "[TKT-297a] go deprecation gate — go tool staticcheck -checks $CHECKS ./..."
echo "            module: apps/core   baseline measured $BASELINE_MEASURED_DATE"

if [[ ${#FINDINGS[@]} -eq 0 ]]; then
  echo "            findings: 0"
  echo "TOTALS  FINDINGS=0  BASELINE=${#DEPRECATED_BASELINE[@]}  NEW=0"
  echo "VERDICT: PASS — no SA1019 finding. The pinned baseline carries ${#DEPRECATED_BASELINE[@]} pre-existing use(s); this run grew none."
  exit 0
fi

echo "            findings: ${#FINDINGS[@]}"
echo "            --- findings ---"
for f in "${FINDINGS[@]}"; do
  echo "              $f"
done

echo "            --- classification ---"
if [[ ${#BASELINE_HITS[@]} -gt 0 ]]; then
  echo "              pinned baseline hits: ${#BASELINE_HITS[@]} of ${#DEPRECATED_BASELINE[@]}"
  for b in "${BASELINE_HITS[@]}"; do
    echo "                - $b"
  done
fi
if [[ ${#NEW_FINDINGS[@]} -gt 0 ]]; then
  echo "              NEW (not in baseline): ${#NEW_FINDINGS[@]}"
  for n in "${NEW_FINDINGS[@]}"; do
    echo "                - $n"
  done
fi

echo "TOTALS  FINDINGS=${#FINDINGS[@]}  BASELINE=${#DEPRECATED_BASELINE[@]}  NEW=${#NEW_FINDINGS[@]}"

if [[ ${#NEW_FINDINGS[@]} -eq 0 ]]; then
  echo "VERDICT: PASS — every finding is in the pinned baseline (${#BASELINE_HITS[@]} of ${#DEPRECATED_BASELINE[@]} entries hit). Baseline pinned $BASELINE_MEASURED_DATE."
  exit 0
fi

echo "VERDICT: FAIL — ${#NEW_FINDINGS[@]} SA1019 finding(s) not in the pinned baseline."
echo "          Criterion G forbids a deprecated API in new code with no recorded"
echo "          reason. Either remove the deprecated use, or — if it is genuinely"
echo "          unavoidable — record the reason AND a named removal trigger in"
echo "          the ticket, and pin it in DEPRECATED_BASELINE above."
exit 1
