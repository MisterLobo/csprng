#!/usr/bin/env bash
# ticket-stats.sh — display open/closed ticket counts and completion rate
#
# Reads docs/tickets/README.md (the ticket index) for status data.
#
# Usage:
#   ./scripts/ticket-stats.sh [--verbose]
#
# Exit 0 always (report-only script)

set -euo pipefail

VERBOSE=false
if [[ "${1:-}" == "--verbose" ]]; then
  VERBOSE=true
fi

INDEX="docs/tickets/README.md"

if [[ ! -f "$INDEX" ]]; then
  echo "Error: $INDEX not found" >&2
  exit 1
fi

# Parse the index table — extract ticket ID and status columns
# Table rows look like: | [TKT-NNN-slug](path) | description | type | agents | status | priority |
declare -A status_counts
total=0
open_count=0
closed_count=0
other_count=0

while IFS='|' read -r _empty _link _desc _type _agents _status _prio _; do
  # Skip non-table rows — only match rows where the link column starts with [TKT-
  [[ "$_link" == *"[TKT-"* ]] || continue

  # Extract status word (first word, strip markdown/backticks/whitespace)
  status=$(echo "$_status" | sed 's/^[[:space:]]*//' | sed 's/`//g' | awk '{print $1}' | tr '[:upper:]' '[:lower:]')

  # Normalize: done, closed = closed; draft, open, in-progress, qa = open
  case "$status" in
    done|closed)
      closed_count=$((closed_count + 1))
      status_counts["closed"]=$(( ${status_counts["closed"]:-0} + 1 ))
      ;;
    draft|open|in-progress|qa)
      open_count=$((open_count + 1))
      status_counts["$status"]=$(( ${status_counts["$status"]:-0} + 1 ))
      ;;
    *)
      other_count=$((other_count + 1))
      status_counts["$status"]=$(( ${status_counts["$status"]:-0} + 1 ))
      ;;
  esac

  total=$((total + 1))
done < "$INDEX"

# Calculate completion rate
if [[ $total -gt 0 ]]; then
  completion_rate=$(awk "BEGIN { printf \"%.1f\", ($closed_count / $total) * 100 }")
else
  completion_rate="0.0"
fi

# Output
echo "========================================"
echo "  Ticket Statistics"
echo "  Source: $INDEX"
echo "========================================"
echo ""
echo "  Total:    $total"
echo "  Open:     $open_count"
echo "  Closed:   $closed_count"
echo "  Other:    $other_count"
echo ""
echo "  Completion rate: ${completion_rate}%"
echo ""

if [[ "$VERBOSE" == true ]]; then
  echo "--- Per-status breakdown ---"
  for status in "${!status_counts[@]}"; do
    count=${status_counts[$status]}
    printf "  %-20s %d\n" "$status:" "$count"
  done | sort
  echo ""
fi

echo "========================================"
