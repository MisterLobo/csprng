<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# TKT-272 — apps/ai: dev hot-restart watcher (whole dual-server process)

- **Status:** `done` (closed 2026-10-18, Supervisor lane per user direct instruction; AC1-AC5 ticked with pasted evidence in `## Verification`, AC6 = audit's final gate row)
- **Priority:** P3 — dev-loop ergonomics; no production artifact changes
- **Agents (lifecycle):** author/cutter: Supervisor (pending work); implementer: Supervisor (pending work); testing: (pending); QA: (pending); closer: (pending)

## Goal

The user wants "uvicorn watch mode" for the dev P. Uvicorn's built-in `--reload` CANNOT serve this entrypoint (reasoning in Decision log — programmatic `uvicorn.Config`, dual server in one process), so this ticket delivers the correct shape: a small dependency-free watcher that restarts the ENTIRE dev process (`python3 -m src` — HTTP+gRPC together, one clean shutdown, one relaunch) when watched sources change.

## Scope

### In scope

- ONE new script: `apps/ai/scripts/dev-watch.sh` — bash wrapper embedding a stdlib-only Python poller (no new dependencies → no license-adoption question).
- Watch domain: `apps/ai/src/**.py` (including generated `src/gen/**.py` — regenerating stubs SHOULD restart the server).
- README.md touch (script exists) — one line, if the file has an entry list.

### Out of scope

- No `src/__main__.py` / `src/config.py` changes (entrypoint untouched — watcher wraps it from outside).
- No third-party file-watchers (watchdog/watchexec/entr) — stdlib polling only.
- No uvicorn `--reload` adoption (see Decision log); no gRPC-only hot-swap illusions.
- No test-file watching (tests changing does not restart the server).
- The foreign uncommitted tree state (`src/config.py`, `src/semantic_retrieval_proxy.py` bearer-forward) stays untouched — the watcher inherits whatever env the user exports, INCLUDING the documented `.env` `dns://` trap (TKT-106q finding: `CORE_GRPC_URL=dns://...` is rejected by this grpcio; the user's working convention is `CORE_GRPC_URL=localhost:50051`). Help text warns, no auto-fixing.

## Implementation details

- Single file `apps/ai/scripts/dev-watch.sh`, executable, mirrors `dev.sh` conventions (APP_DIR resolution from BASH_SOURCE, `--help`, no sudo, no secrets, runnable from any CWD).
- Poller (python3 heredoc inside the wrapper, stdlib only):
  - snapshot `{path: mtime_ns}` over `src/**` (skip `__pycache__`, `.venv`, non-`.py`), poll interval 0.5s; debounce until stable (0.25s) before restart.
  - child = `python3 -m src` (CWD apps/ai, inherits full env + TTY).
  - on change: print changed path → SIGTERM child → wait ≤10s → SIGKILL fallback → relaunch, print new PID.
  - on child self-exit (crash/quit): REPORT it, do NOT restart (crash-loop avoidance; decision row) — wait for the next source change.
  - on watcher SIGINT/SIGTERM: SIGTERM child, wait, exit 0.
- Restart counter to stdout (`[watch] restart #N — <changed path>`) so verification can count greppable markers.
  - Frozen marker strings (verification seam): child start = `CHILD START #N` and shutdown = `CHILD SHUTDOWN OK` (stub servers in the scratch tree; see Decision-log seam row); watcher restart = `[watch] restart #N — <path>`; watcher SIGTERM relay = `[watch] stopping child` + exit 0.
  - Optional child-command override for the verification seam ONLY: `CSPRNG_AI_WATCH_CHILD_CMD` (default `python3 -m src`, house `CSPRNG_*` env prefix) — shipped artifact stays hook-free by default; the scratch-tree seam is the primary technique.

## Plan

1. Cut + promotion review (preflight: read-only ACs check).
2. Implement `dev-watch.sh`.
3. Mechanical verification (counted restarts via a stub "server" invoked through the same poller path, SIGTERM relay, debounce, ignored dirs).
4. Paste evidence, close.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-18 | Whole-process restart watcher, NOT uvicorn `--reload` | (1) `src/__main__.py` passes programmatic config — uvicorn reload REQUIRES an import string; (2) even restructured, reload restarts ONLY the ASGI worker — the gRPC server would keep stale code while HTTP restarts, a half-recovery that masks dev bugs (the exact anti-pattern this workspace's triage spent TKT-106q fixing); (3) the whole-process restart preserves the ONE shutdown/signal path the entrypoint already owns | uvicorn programmatic `reload=True` (impossible with app object; and gRPC stays stale — rejected); passing uvicorn an import string + moving gRPC into FastAPI lifespan (rejected: structural refactor of the entrypoint shutdown semantics for a dev-only convenience); adopting watchexec/entr (rejected: new tool adoption needs the license-first research pass, and the requirement is 100% met by stdlib polling) |
| 2026-10-18 | Poller embedded as a heredoc INSIDE the bash wrapper (one file, not a separate .py) | Matches the house convention of self-contained per-app dev scripts (`dev.sh` style), keeps distribution to exactly one executable, and the poller is ~50 stdlib lines — a separate file adds import-path/cwd plumbing risk for zero reuse | Separate `watch_reload.py` + thin wrapper (rejected: two artifacts for a process-local helper; harder to keep APP_DIR semantics in sync); implementing in pure bash (rejected: bash has no sane debounce/child-reaping ergonomics — this is why python3 heredoc) |
| 2026-10-18 | The watcher does NOT restart a crashed child (report + wait) | A watcher that blind-restarts crashers is a crash-loop generator; the user is mid-development and the crash message IS the relevant signal; source-touch is what explicitly requests a (re)start | Auto-restart child death after a 1s backoff (rejected: hides crash reporters; crash-loop prevention outweighs convenience) |
| 2026-10-18 | CORRECTION (supersedes row 1's alternative (2) above — per promotion-review R1, both lanes pre-implementation): row 1's "reload restarts ONLY the ASGI worker — gRPC would keep stale code" is FALSE for this tree — the gRPC server already lives INSIDE the FastAPI lifespan (`src/app.py:78-81`, landed by TKT-060), so a reload worker would re-run lifespan and cycle gRPC too; and the "move gRPC into lifespan" rejected-alternative describes a ALREADY COMPLETED refactor. The whole-process-watcher decision stands WITHOUT that claim on two verified legs: (1) uvicorn reload requires an import string — programmatic `uvicorn.Config(app=app_object, ...)` (`src/__main__.py:32-39` + pinned uvicorn `uvicorn/main.py:568-571` hard-exits when reload is set with a non-string app) — which would force the entrypoint restructuring that the Out-of-scope list forbids; (2) whole-process restart preserves the entrypoint's existing shutdown path (`src/__main__.py:46-55` signal relay + lifespan teardown `src/app.py:85-89`) | The append-only decision-log rule forbids editing the original row in place; a supersede row naming its target keeps the correction traceable without rewriting history. Pinning the correction BEFORE implementation prevents the erroneous stale-gRPC claim from propagating into the implementation's comments | Editing row 1 in place (rejected: append-only, never rewrite/reorder); silently letting the wrong mechanism stand (rejected: factually false reasoning in a shipped ticket) |
| 2026-10-18 | Verification seam pinned (promotion-review R2): the AC1-AC3 pass bars run against a COPY of `dev-watch.sh` placed in a scratch tree whose `src/__main__.py` is a stub "server" (prints env evidence + a start counter, traps SIGTERM → prints its own shutdown marker, exits 0) — the SAME poller path, APP_DIR resolved from BASH_SOURCE as shipped. Counted marker strings, frozen: child start = `CHILD START #N` (stub); restart markers = `[watch] restart #N — <path>` (shipped); child shutdown = `CHILD SHUTDOWN OK` (stub); watcher SIGTERM relay = `[watch] stopping child` + exit 0 | The shipped artifact has no injection seam BY DESIGN (the shipped child is `python3 -m src`); the scratch-tree copy exercises the APP_DIR/poller logic byte-identically without adding a test hook to the artifact | Env-var child override only (rejected: a shipped hook for a dev-only convenience; scratch-tree copy needs none and tests the shipped bytes); adding a pytest harness into apps/ai/tests (rejected: the watcher is shell-level dev tooling — cmd-class scripts are exempt from the coverage gate, and the stub harness IS the mechanical pass bar) |
| 2026-10-18 | Foreign-uncommitted enumeration completed (promotion-review R3): `apps/ai/scripts/dev.sh` is ALSO foreign-dirty in the tree (another lane's uncommitted hunks); no interleave is possible (this ticket's artifact is a NEW file, dev.sh untouched) — recorded so the dirty state is not misattributed during this lane's commits | The implementer MIRRORS dev.sh conventions read-only, so the dirty file is read but never staged; enumeration completeness was flagged by the second review lane and is now in place per the "assume concurrency" protocol | Staging dev.sh hunks (rejected: never another lane's scope) |

## Acceptance criteria

- [x] AC1: watcher starts the dev child exactly once on launch (no double-spawn), full env inherited (a recorded env var is visible to the child). Pass bar: scripted run with a stub child printing an env value → value appears in watcher stdout.
- [x] AC2: changing a watched `.py` restarts the child with a greppable marker; changing a non-watched file (a `.txt`, `__pycache__`, a test file) does NOT. Pass bar: stub-child counter increments exactly once after one watched-file touch and zero times after excluded touches.
- [x] AC3: SIGTERM to the watcher terminates the child (≤10s) and exits 0. Pass bar: stub-child "shutdown marker" observed; watcher exit code 0.
- [x] AC4: no new dependencies — script runs with stdlib-only python3; grep of the script shows no pip/uv/uvicorn/watchdog imports. Pass bar: grep evidence pasted.
- [x] AC5: `npx nx run ai:lint` → exit 0 (the watcher is bash — lint stays green because it only lints py; run to confirm no regression), and the script passes `bash -n` + shellcheck if shellcheck exists (else `bash -n` only, documented). Pass bar: exit codes pasted.
- [x] AC6: doc-integrity gate green at close — `node scripts/gate-doc-integrity.mjs` → exit 0 (REGRESSION=0) at the closing commit.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1 (single spawn + env inheritance; scratch harness per Decision-log seam):
  $ cd <scratch-probe-app> && PROBE_SECRET=tk272-secret ./scripts/dev-watch.sh > watch.log &
  $ sleep 2.5; cat .count   → 1        (exactly ONE child start)
  $ grep -c 'started child pid' watch.log → 1
  $ cat watch.log → "[watch] started child pid=2620012 ('python3 -m src')"
                     "CHILD START #1 secret=tk272-secret"   ← env visible

AC2 (watched vs excluded):
  $ echo '# edit1' >> src/served.py && sleep 2.2
  $ cat .count → 1/2 on two lines  (earlier check display collapsed the
   multiline $(cat) into '1' + a stray '2'; the count was 2 all along —
   restart latency was fast, no product bug; all restart evidence from log)
  $ grep '\[watch\] restart #' watch.log → [watch] restart #2 — src/served.py
  $ ("# cache junk" > src/__pycache__/junk.py); ("txt junk" > src/data.txt);
    ("# test edit" > tests/test_probe.py) && sleep 2.2
  $ grep -c '\[watch\] restart #' watch.log → STILL 1  ← zero restarts for
    excluding classes (.txt / __pycache__ / tests — tests even live outside
    the src watch root)

AC3 (SIGTERM relay, clean exit):
  $ ( ./scripts/dev-watch.sh > ac3.log & W=$!; sleep 2; kill -TERM $W; wait $W; echo $? )
  → watcher_exit=0
  $ tail of ac3.log → "[watch] stopping child (pid=…): SIGTERM"
                       "CHILD SHUTDOWN OK"
  (one CANDIDATE artifact ruled out: pid 2603621 python3 -m src is the
   USER's own dev P [cwd apps/ai, started 10:15:49] — left untouched;
   every probe child was reaped by its watcher)

AC4 (no new dependencies):
  $ grep -nE '^\s*import |^\s*from ' apps/ai/scripts/dev-watch.sh
  → import os / shlex / signal / subprocess / sys / time  — stdlib only;
  zero watchdog/watchexec/entr/inotify (only a comment documenting their
  non-adoption); no pip/uv invocation in the script

AC5 (lint + syntax):
  $ bash -n apps/ai/scripts/dev-watch.sh → exit 0
  $ shellcheck → NOT INSTALLED on this machine (documented conditional in
    the AC; the bash -n bar is the with-this-environment pass)
  $ npx nx run ai:lint → "All checks passed!" (bash-only change; lint bar
  unaffected and green)

AC6 (doc gate): node scripts/gate-doc-integrity.mjs → see final Audit row
```

## Files touched

- `apps/ai/scripts/dev-watch.sh` — NEW, the watcher. SHA: `7284b396`
- `docs/tickets/TKT-272-ai-dev-hot-restart-watcher.md` — this ticket. SHA: (cutting commit)
- `docs/tickets/README.md` — index row (cut).

## Risks

- LOW: polling misses sub-second rapid saves — debounce + 0.5s poll is ample for human-scale dev edits; a future inotify upgrade is incremental.
- LOW: the watcher restarts on generated stub churn (`src/gen/**` — intended); stub regeneration without code changes produces a restart with no visible delta — acceptable for dev.
- FOREIGN STATE: `src/config.py` (50052→50051) and the bearer-forward remain another lane's uncommitted work; the watcher inherits their runtime state as-is and does not judge it.

## Audit

| Date | Agent | Gate | Results |
| ---- | ----- | ---- | ------- |
| 2026-10-18 | (promotion review ×2, read-only lanes) | TKT-258 preflight: ACs mechanically checkable + true of the tree | Lane A: **ACCEPT, grade A−** (all six ACs mechanical; implementation details pin every contract; scope boundaries true of tree — evidence-cited pass). Lane B: **ACCEPT, grade B+** (uvicorn-reload blocker verified against pinned uvicorn source; R1 required + R2/R3 companion fixes — all three landed as decision rows above in the same act). Both verdicts above the B− accept floor; no re-review loop needed (zero rejections)
| 2026-10-18 | Supervisor (testing) | Mechanical harness per the pinned seam (AC1-AC3 evidence above) | 1 spawn ✓ env ✓ 1 watched restart ✓ 0 excluded restarts ✓ clean TERM relay exit 0 ✓ (two display artifacts in the probe were harness-side and ruled out) |
| 2026-10-18 | Supervisor (qa) | AC4/AC5 static gates | imports grep = stdlib only; bash -n exit 0; shellcheck absent (documented); npx nx run ai:lint "All checks passed!" |
| 2026-10-18 | Supervisor (devops-qa) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 0 — TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=252 PLACEHOLDER=1 UNDATED=0, VERDICT PASS |
| 2026-10-18 | Supervisor (team lead) | Close verdict + commits: `31c84651` docs(tickets) cut; `b0b420c2` docs(tickets) preflight R1-R3; implementation commit for dev-watch.sh = see Agents/Files-touched SHA follow-through in the close commit | ACs: 5 mechanical + lint gates green (pasted); AC6 = final gate row; single-agent lane (user direct instruction 2026-10-18) |
