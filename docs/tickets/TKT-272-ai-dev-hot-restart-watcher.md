<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# TKT-272 — apps/ai: dev hot-restart watcher (whole dual-server process)

- **Status:** `open` (cut by Supervisor 2026-10-18, user direct instruction — user asked for uvicorn watch mode for the dev P)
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

## Acceptance criteria

- [ ] AC1: watcher starts the dev child exactly once on launch (no double-spawn), full env inherited (a recorded env var is visible to the child). Pass bar: scripted run with a stub child printing an env value → value appears in watcher stdout.
- [ ] AC2: changing a watched `.py` restarts the child with a greppable marker; changing a non-watched file (a `.txt`, `__pycache__`, a test file) does NOT. Pass bar: stub-child counter increments exactly once after one watched-file touch and zero times after excluded touches.
- [ ] AC3: SIGTERM to the watcher terminates the child (≤10s) and exits 0. Pass bar: stub-child "shutdown marker" observed; watcher exit code 0.
- [ ] AC4: no new dependencies — script runs with stdlib-only python3; grep of the script shows no pip/uv/uvicorn/watchdog imports. Pass bar: grep evidence pasted.
- [ ] AC5: `npx nx run ai:lint` → exit 0 (the watcher is bash — lint stays green because it only lints py; run to confirm no regression), and the script passes `bash -n` + shellcheck if shellcheck exists (else `bash -n` only, documented). Pass bar: exit codes pasted.
- [ ] AC6: doc-integrity gate green at close — `node scripts/gate-doc-integrity.mjs` → exit 0 (REGRESSION=0) at the closing commit.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<commands pasted at close>
```

## Files touched

- `apps/ai/scripts/dev-watch.sh` — NEW, the watcher. SHA: (pending)
- `docs/tickets/TKT-272-ai-dev-hot-restart-watcher.md` — this ticket. SHA: (cutting commit)
- `docs/tickets/README.md` — index row (cut).

## Risks

- LOW: polling misses sub-second rapid saves — debounce + 0.5s poll is ample for human-scale dev edits; a future inotify upgrade is incremental.
- LOW: the watcher restarts on generated stub churn (`src/gen/**` — intended); stub regeneration without code changes produces a restart with no visible delta — acceptable for dev.
- FOREIGN STATE: `src/config.py` (50052→50051) and the bearer-forward remain another lane's uncommitted work; the watcher inherits their runtime state as-is and does not judge it.

## Audit

| Date | Agent | Gate | Results |
| ---- | ----- | ---- | ------- |
| (pending) | (promotion review ×2) | TKT-258 preflight: ACs mechanically checkable + true of the tree | (pending) |
| (pending) | (testing) | (pending) | (pending paste) |
| (pending) | (qa) | (pending) | (pending paste) |
| (pending) | (devops-qa) | (pending) | (pending) |
| (pending) | (team lead) | (pending) | (pending) |
