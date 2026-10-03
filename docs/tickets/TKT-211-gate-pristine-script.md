# Ticket: Gate pristine script — documented cross-runtime gate on a detached HEAD worktree

- **Type:** bugfix
- **Priority:** P5
- **Tags:** devops, process
- **Status:** done
- **Responsible agent:** devops-lead
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`

## Goal

A documented, tracked `scripts/gate-pristine.sh` exists that creates a detached worktree at `HEAD`, runs the cross-runtime gate inside it (`gofmt`, `go vet`, `go test` + `internal/` coverage ≥60%, Signal `cargo check`, gateway `tsc`/lint/test), tears the worktree down on both success and failure paths, reports the gate's exit code, and never touches the caller's working tree — so any agent can gate a commit against the repo's **committed** state rather than the room's uncommitted state, and TKT-195's Gate mechanism AC has a real mechanism to point at instead of a future-dated promise.

## Background / context

This ticket is the Wave-3 Option-A follow-up to TKT-195. [TKT-195:131](TKT-195-head-does-not-build.md) is the **Gate mechanism AC** — a documented command that gates a commit against a pristine checkout of `HEAD`, creates the detached worktree, runs the cross-runtime gate, tears it down, and reports the exit code. It is still unchecked. TKT-195's decision log records the ruling at `:121`: **devops-lead chose Option A** — a documented `scripts/gate-pristine.sh`, tracked here in TKT-211, blocked on TKT-191 follow-ups 3+4 for a green run; the box stays UNCHECKED until the script exists and a recorded run is attached, and TKT-195 must not be closed on a scoped-out mechanism. TKT-195's "Still open" section (`:344-345`) records the same gap and names devops lead as owner.

The defect this mechanism closes is the one TKT-195 was created for: every prior "green" and "red" was measured in a working tree full of other sessions' uncommitted files, so neither a green nor a red meant anything (`TKT-195:19-25`). A gate that reads the working tree cannot distinguish the repo's state from the room's state. The fix is to run the gate inside `git worktree add --detach "$tmp" HEAD` and never read the caller's tree.

**Why a script and not just a runbook line.** TKT-195's Verification (`:140-145`) already documents the four-line `mktemp` + `git worktree add --detach` + `cd` + `git worktree remove` recipe, but that recipe has no teardown-on-failure guarantee, no coverage/cargo/tsc stage definitions, and no exit-code contract. A prose recipe is re-typed differently each time and leaks worktrees when a stage fails; a tracked script is reviewable, identical for every agent, and testable. This is the difference between a gate and a suggestion.

**Why the green run is currently blocked.** TKT-195's Workspace AC and the Gate mechanism AC are both blocked on **TKT-191 follow-ups 3 (whole-module `buf generate` breakage) and 4 (codegen-in-CI / `nx:noop` build targets / no `.github/workflows`)** — the generated `pb/`/`proto/*` codegen is gitignored and absent in a pristine tree, so the default full gate cannot run green until codegen runs in the pristine worktree. This ticket delivers the **mechanism** (create → gate → teardown → exit-code) and the testable lifecycle; the **green full run** is an execution follow-up gated on f/u 3+4 and is not an AC here.

## Scope

- In scope:
  - `scripts/gate-pristine.sh` — creates `git worktree add --detach <tmp> HEAD`, runs the cross-runtime gate inside it, tears it down on every exit path, reports the gate's exit code, and never reads or writes the caller's working tree.
  - Default gate stages (exact commands chosen at execution after `nx` target verification, never guessed): `gofmt -l`; `go vet ./...`; `go test ./... -count=1` (or the recorded `npx nx run core:test` substitution per `TKT-195:130`); `internal/` coverage ≥60%; Signal `cargo check --all-targets`; gateway `tsc -p tsconfig.app.json --noEmit` + lint + test.
  - A testable gate seam so the lifecycle is verifiable before the green full run: `--help`, and a documented `--gate <cmd>` override (default = the full cross-runtime gate) used only to inject a pass/fail command for AC2/AC3.
  - One entry in `scripts/README.md` describing the script and its contract.
  - One entry in `docs/runbooks/pristine-gate.md` (new file) — when to run it, what it does, how to read the exit code, and the teardown guarantee.
- Out of scope / non-goals:
  - **Codegen fixes** — the whole-module `buf generate` breakage and the missing-codegen-in-CI gap are **TKT-191 follow-ups 3+4**. Link, do not duplicate. This ticket does not make a green full run reachable.
  - **CI setup** — no `.github/workflows` exists and no CI job is created here; TKT-172/TKT-199 own the runner question.
  - **Checking TKT-195's Gate mechanism AC** — that box is TKT-195's owner's call once a recorded run is attached; this ticket produces the mechanism, not the check.
  - Capturing, staging, or committing any other lane's in-flight work; the working tree currently holds ~30 modified files from other sessions.
  - Re-running, redefining, or editing any other ticket's ACs.

## Prerequisites

N/A-with-venue — no live infra required. Venue is the repo checkout plus the host toolchains the gate needs (Go, Rust/cargo, Node/pnpm with the `nx` workspace installed, and `git worktree` support). STOP LINE: if a required toolchain or `git worktree` is unavailable, or the checkout cannot be resolved, record the missing path and stop — never improvise access, never run the gate against the caller's working tree as a fallback, never substitute a shared venue. No credentials and no PII are involved.

## Plan

1. Write `scripts/gate-pristine.sh` (`bash`, `set -euo pipefail`): parse `--help` and optional `--gate <cmd>`; resolve `HEAD`; `mktemp -d`; register a `trap` that removes the worktree and temp dir on EXIT so teardown is guaranteed on every path; `git worktree add --detach "$tmp" HEAD`; `cd "$tmp"`; run the gate; capture and propagate its exit code; on exit remove the worktree; never `cd` the caller or touch its tree.
2. Define the default gate stage list, using the exact commands the repo already records (TKT-191 gate lines, TKT-195 Workspace AC) and re-verifying each against the `nx` project targets before writing — never guess flags.
3. Add the `scripts/README.md` entry and the new `docs/runbooks/pristine-gate.md` entry.
4. Run AC1–AC3 and paste the verbatim output into Verification.
5. Leave the **green full run** as an execution dependency on TKT-191 f/u 3+4; record that dependency rather than faking a green.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-03 | **Option A confirmed for this ticket's own delivery: a tracked `scripts/gate-pristine.sh` + README/runbook entries, with the TKT-195 Gate mechanism AC left to TKT-195's owner.** | This restates and executes TKT-195:121's ruling from the delivery side. A gate box checked on a mechanism that does not exist is a false green — the exact failure mode TKT-195 exists to close — so the mechanism must be a real, reviewable, tracked artifact, not prose. Keeping the script and its ticket separate from TKT-195 preserves one owner per lane and lets TKT-195 stay open without re-opening its file. | Option B — scope the box out of TKT-195 as accepted risk (rejected: closes TKT-195 with its headline AC unmet); routing the mechanism into TKT-191 f/u 4 (rejected: f/u 4 is scoped to codegen-in-CI, conflating the two hides both); a runbook line only, no script (rejected: no teardown-on-failure guarantee and no exit-code contract — a suggestion, not a gate). |
| 2026-10-03 | **Priority P5 (provisional, `verify` — product-DRI ratification).** | P5's band is "Build, CI, and venue enablement — pipelines, test-runner/`vet`/coverage gates, local or cluster venues … no product behaviour changes", which names this artifact verbatim: a test-runner/vet/coverage gate harness that changes no product behaviour. Adopting TKT-210's P4 was considered first because TKT-210 is the sibling cut the same day, but P4's structural-gate clause sits inside "Live security/crypto hardening" — a ruled *security* control left unenforced — and this gate is build/test reproducibility, not a security control, so P4 would mis-band it. P5 is provisional and carries `verify` because the final band rests with the product DRI per the priority directive. | P4 aligned to TKT-210 (rejected: its structural-gate clause is a security-control band; this gate has no security consequence and no live exposure); P6 record-correctness (rejected: this changes runtime tooling, not bookkeeping); P3 (rejected: nothing's close bar is gated solely on the script — TKT-195's box is blocked on f/u 3+4, not on this delivery). |
| 2026-10-03 | **Type `bugfix`, not `docs`/`patch`.** | The deliverable is executable tooling that closes a known defect path (untrackable gate claims), and it is filed under the TKT-195 defect remediation whose type is `bugfix`. `docs` would undersell a script with a lifecycle and an exit-code contract; `patch` is not in the Type vocabulary labels used for gate tooling in this corpus. | `docs` (rejected: the primary artifact is runnable code, the runbook entry is secondary); `patch` (rejected: no prior `patch`-typed gate/venue ticket precedent; `bugfix` matches TKT-195's remediation family). |
| 2026-10-03 | **A `--gate <cmd>` test seam is part of the script's interface, documented as test-only.** | AC2 (purity) and AC3 (teardown + exit-code propagation) must be verifiable **now**, but the default full gate is red until TKT-191 f/u 3+4 lands (gitignored codegen absent pristine). Without a seam the only honest AC would be "the script exists", which is not a gate. The seam injects an arbitrary command in place of the default stage list so the lifecycle can be exercised deterministically; the default remains the real cross-runtime gate. | No seam, ACs run the full gate (rejected: red for a reason unrelated to this ticket, so the ACs become dependent-ticket blockers, violating AC standard rule 3); a separate test script (rejected: duplicates lifecycle code, and the lifecycle is exactly what must be tested in place — "one file never plays and referees" is satisfied by the test agent running the seam, not by a second copy). |
| 2026-10-04 | **Closed draft→done directly by the owner after AC1–AC3 passed verbatim at HEAD e5bc722a.** | Whole ticket scoped to the mechanism + lifecycle proofs; all three ACs ran green, no partial state left to justify an `open` phase. | Route through `open` (rejected: no intermediate reviewer hand-off needed; owner verified every AC bar). |

## Acceptance criteria

- [x] **AC1 — documented entry point.** `scripts/gate-pristine.sh` exists, is executable, and its help exits 0 while naming the detached-`HEAD` worktree, the gate stages, teardown, and the exit-code contract. Bar: `test -x scripts/gate-pristine.sh && bash scripts/gate-pristine.sh --help; echo "exit=$?"` → prints usage containing `HEAD`, `worktree`, `teardown`, and `exit`, and prints `exit=0`.
- [x] **AC2 — working-tree purity.** After a run, the caller's working tree is byte-identical to before, i.e. the script never reads/writes it. Bar: `before=$(git status --porcelain=v1 | sha256sum); scripts/gate-pristine.sh --gate true >/dev/null 2>&1; after=$(git status --porcelain=v1 | sha256sum); [ "$before" = "$after" ] && echo PURE` → prints `PURE`, exit `0`.
- [x] **AC3 — failure-path lifecycle.** On a failing gate the script propagates the gate's exit code and leaves no worktree behind. Bar: `n0=$(git worktree list | wc -l); scripts/gate-pristine.sh --gate 'exit 7'; rc=$?; n1=$(git worktree list | wc -l); printf 'rc=%s leaked=%s\n' "$rc" "$((n1-n0))"` → prints `rc=7 leaked=0`.

## Verification

HEAD at execution: `e5bc722a` (post `make proto` go_package fix). Default gate stage list (as recorded in `scripts/gate-pristine.sh --help` and `docs/runbooks/pristine-gate.md`): `gofmt -l` (apps/core) → `go vet ./...` → `go test ./... -count=1` + `go tool cover` (internal/ ≥ 60%) → signal `cargo check --all-targets` → gateway `gateway:typecheck`/`gateway:lint`/`gateway:test`.

AC1 verbatim:

```
$ test -x scripts/gate-pristine.sh && bash scripts/gate-pristine.sh --help; echo "exit=$?"
... (usage; names detached HEAD worktree, gate stages, teardown, exit-code contract) ...
exit=0
```

AC2 verbatim:

```
$ before=$(git status --porcelain=v1 | sha256sum); scripts/gate-pristine.sh --gate true >/dev/null 2>&1; after=$(git status --porcelain=v1 | sha256sum); [ "$before" = "$after" ] && echo PURE
PURE
```

AC3 verbatim:

```
$ n0=$(git worktree list | wc -l); scripts/gate-pristine.sh --gate 'exit 7'; rc=$?; n1=$(git worktree list | wc -l); printf 'rc=%s leaked=%s\n' "$rc" "$((n1-n0))"
gate-pristine: HEAD=e5bc722a worktree=/tmp/tmp.Rjm6l9DTmx/worktree
Preparing worktree (detached HEAD e5bc722a)
gate-pristine: running injected --gate command (test seam): exit 7
gate-pristine: gate exit code = 7; teardown of worktree follows
rc=7 leaked=0
```

The **green full run** is NOT claimed here: it is blocked on TKT-191 follow-ups 3+4 (gitignored codegen absent in a pristine tree) and belongs to a follow-up execution once that lands.

## Risks / open questions

- **The green full run remains blocked on TKT-191 f/u 3+4.** This ticket delivers the mechanism and its lifecycle proofs; it does not make a pristine full gate pass. TKT-195's Gate mechanism AC stays unchecked until a recorded run is attached, and TKT-195 must not be closed on the mechanism alone (TKT-195:121).
- **`--gate` is a test seam and must not become the default path.** If an operator runs `--gate true` against the real repo they get a vacuous green. The runbook and `scripts/README.md` must label it test-only, and `--help` must show the default is the full cross-runtime gate.
- **Stage-command drift.** The default stage list must match the repo's current `nx` targets and the TKT-191/TKT-195 gate lines; flags are re-verified at execution and never guessed. If a target changes, the script is the single place to update — that is the point of tracking it.
- **Worktree teardown is the leak risk.** A stage that exits or signals mid-run could strand a worktree in `.git/worktrees`; the `trap … EXIT` teardown plus AC3's `leaked=0` bar is the guard. `git worktree prune` is a documented manual recovery if a future signal path bypasses the trap.
