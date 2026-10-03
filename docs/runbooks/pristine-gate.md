# Runbook: Pristine HEAD Gate (`gate-pristine.sh`)

**Linked ticket:** TKT-211
**Script:** `scripts/gate-pristine.sh`

## When to run it

Before declaring a commit green, when you need evidence the **committed**
state (HEAD) passes the cross-runtime gate — not the room's uncommitted
working tree. Any agent gating a commit against pristine state should use
this mechanism instead of a prose `git worktree` recipe.

## What it does

1. Resolves `HEAD` of the current repo.
2. Creates a detached git worktree at `HEAD` under a `mktemp` directory.
3. Runs the gate **inside that worktree only** — the caller's working tree
   is never read or written.
4. Guaranteed teardown: the worktree and temp dir are removed on `EXIT`
   via `trap`, on success, failure, or signal.
5. Exit-code contract: the script exits with the gate's exit code.

## Default gate stages

`gofmt -l` (apps/core, must be empty) → `go vet ./...` →
`go test ./... -count=1` + `go tool cover` (internal/ func-coverage avg
≥ 60%) → Signal `cargo check --all-targets` → gateway
`gateway:typecheck` / `gateway:lint` / `gateway:test` via nx.

> **Known limitation:** the default full run is currently expected to be RED
> in a pristine tree until TKT-191 follow-ups 3+4 land (gitignored codegen
> absent). This runbook documents the mechanism; a green full run is a
> follow-up execution record, not a property of this script.

## Reading the exit code

- `0` — gate passed on pristine HEAD.
- non-zero — that number is the gate's exit code; the worktree has still
  been torn down.

## Test-only seam

`--gate <cmd>` replaces the default stages with `<cmd>` (run inside the
pristine worktree via `bash -c`). It exists so the lifecycle (purity,
teardown, exit-code propagation) is testable before the green full run:

```bash
scripts/gate-pristine.sh --gate true        # AC2 purity check
scripts/gate-pristine.sh --gate 'exit 7'    # AC3 lifecycle check
```

Never treat a `--gate true` run as a real gate result.

## Recovery

If a signal path ever bypasses the trap and a worktree leaks:

```bash
git worktree prune
git worktree list
```
