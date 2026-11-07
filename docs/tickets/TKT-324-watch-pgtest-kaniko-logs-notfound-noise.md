<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Silence expected NotFound in the pgtest-kaniko log watcher (keep real kubectl errors visible)

- **Type:** bugfix
- **Priority:** P5
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** devops (subagent)
- **Agents (lifecycle):** subagent (author/cutter); subagent (implementer); testing; QA; devops-lead (closer)
- **Created:** 2026-11-07
- **Linked sessions:** `docs/sessions/2026-11-07.md`

## Goal

The Tilt `pgtest-kaniko-logs` local_resource no longer prints `Error from server (NotFound): jobs.batch "pgtest-kaniko" not found` every 5s poll for its whole 3600s window when the Job is absent (the normal warm-`tilt up` case), while any other kubectl failure (connection refused, forbidden, kubeconfig missing) is still printed to stderr so it stays distinguishable from a genuinely absent Job.

## Background / context

- [TKT-322](TKT-322-registry-durability.md) created the watcher shape: the `pgtest-kaniko` Job is applied on demand **only** by `infrastructure/scripts/ensure-pgtest-image.sh` (on a registry 404) and is deliberately out of the kustomize resources; `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` is the read-only Tilt-side log-visibility path (Tiltfile `local_resource('pgtest-kaniko-logs', ...)`, `PGTEST_KANIKO_WATCH_SECONDS=3600`).
- The Job being absent is therefore an expected, routine state (warm tilt up, image already present, hook no-ops). Pre-fix, the watcher's poll at `watch-pgtest-kaniko-logs.sh:66` ran `kubectl -n csprng get job pgtest-kaniko` without capturing stderr, so the expected NotFound spammed Tilt logs every 5s for up to 3600s before the script exited 0 as a no-op. Confirmed by code reading (Supervisor), not by running a cluster.

## Scope

- In scope:
  - `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` ONLY, and only its Job-presence poll loop plus the header/inline comments that describe kubectl-error visibility. The poll captures the combined output; an expected absent-Job NotFound (`NotFound` / `"pgtest-kaniko" not found`) is treated as silently absent; ANY other kubectl failure is re-emitted to stderr. Read-only behaviour, exit-0-on-absent/complete, `PGTEST_KANIKO_WATCH_SECONDS=3600` Tilt usage, poll interval, and the stream/re-attach completion logic are unchanged.
  - This ticket, its `docs/tickets/README.md` index row, and the session-log section.
- Out of scope / non-goals:
  - `infrastructure/scripts/ensure-pgtest-image.sh` — **boundary:** that script owns Job lifecycle (registry probe, delete/apply, completion wait); this ticket owns only the log-visibility watcher's stderr classification. The watcher never applies, deletes, or waits on the Job, before or after.
  - The `kubectl get pods` / `kubectl logs` / Job-status calls later in the watcher (only reachable once the Job is present) — unchanged.
  - `Tiltfile:85-127` — its comment describes the no-op/streaming behaviour and makes no claim about kubectl-error visibility, so it does not lie; left untouched for a minimal diff.
  - Any kustomize/registry change, any cluster/kubeconfig change, any real `kubectl`/`tilt` run (house-rules Hard Rule 5: verification is fake-kubectl only).

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. On a warm `tilt up` where the pgtest image already exists in the registry, the `pgtest-image` hook no-ops and the `pgtest-kaniko` Job is never applied.
2. The `pgtest-kaniko-logs` local_resource runs `watch-pgtest-kaniko-logs.sh` with `PGTEST_KANIKO_WATCH_SECONDS=3600`.
3. The script polls `kubectl -n csprng get job pgtest-kaniko`. The Job does not exist, so kubectl exits 1 and prints `Error from server (NotFound): jobs.batch "pgtest-kaniko" not found` to stderr.
4. Pre-fix the poll did not capture stderr, so the error printed to the Tilt log every poll (5s) for the entire 3600s window, then the script printed the no-op line and exited 0.

**Expected:** an absent Job is silent while polling; only the final `pgtest-kaniko Job not present — nothing to stream (no-op).` line appears, and the script exits 0. A real kubectl failure (e.g. connection refused) prints its error to stderr.

**Actual (pre-fix):** `Error from server (NotFound): jobs.batch "pgtest-kaniko" not found` in the Tilt log every 5s for up to 3600s on a healthy warm tilt up; exit 0 no-op at the end.

**Reproduces on:** `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` pre-fix (poll at line 66) under Tilt's `pgtest-kaniko-logs` local_resource (Tiltfile:127); state is code-confirmed (Supervisor read the poll loop), and the fixed behaviour is reproduced with a fake kubectl (see Verification) — no real cluster was used.

**The fix** — `infrastructure/scripts/watch-pgtest-kaniko-logs.sh`, poll loop (was lines 64–75, now lines 64–82): capture `kubectl get job` combined output into `JOB_OUT`; on exit 0 echo it and break (Job present, previous behaviour); on non-zero, a `case` match treats `*NotFound*` / `*"<JOB_NAME>" not found*` as expected-absent (discard) and re-emits anything else to stderr via `printf '%s\n' "$JOB_OUT" >&2`. Header comment (lines 43–49) and inline comment (lines 64–67) updated to state the new rule. This fixes the cause (unfiltered expected error in the poll path), not the symptom (the Job state itself is unchanged and correct).

## Implementation details

- File: `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` only. No other production path is touched.
- Poll semantics (committed): `JOB_OUT="$(kubectl -n "$NAMESPACE" get job "$JOB_NAME" 2>&1)"`; `$?` distinguishes present (0 → echo output, break) from absent-or-error (non-zero → classify). Classification is a `case` on the captured text: `*NotFound*` or `*"<JOB_NAME>" not found*` ⇒ silently absent (poll continues / no-op at window end); anything else ⇒ `printf '%s\n' "$JOB_OUT" >&2` (visible, poll continues, exit 0 at window end — the resource is visibility-only and must never fail `tilt up`, unchanged).
- Unchanged by design: namespace/job-name env defaults, `PGTEST_KANIKO_WATCH_SECONDS` / `PGTEST_KANIKO_POLL_INTERVAL` defaults, the 300s pod-wait, the stream/re-attach loop, the succeeded/failed/active completion checks, and `set -uo pipefail`.
- Consumed interface boundary: the Kubernetes API via `kubectl get job` — this ticket owns only stderr classification in the watcher; cluster/kubeconfig health and the Job lifecycle itself belong to `ensure-pgtest-image.sh` and the cluster, not to this ticket.
- Bugfix line count: `git diff --numstat` over the production path counts added+removed lines and exceeds 5, so per the bugfix rule this ticket takes the **full QA-stage code review** (A floor, team-lead reviewer, `## Audit` row) before close, even though the change is confined to one poll loop. No escalation-list surface (auth/crypto/RLS/schema/PII/concurrency/resource-limits/serialization/cache) is touched: watch window and poll interval are byte-identical.

## Plan

1. Cut this ticket from `docs/tickets/TEMPLATE.md` (TKT-324 verified next-free against `ls docs/tickets/`), add the `docs/tickets/README.md` index row, implement the poll-loop fix in `watch-pgtest-kaniko-logs.sh`, and update its header/inline comments. Tiltfile untouched (no false claim to correct).
2. Verify without a cluster: `bash -n`; shellcheck if available (recorded unavailable if not); run the watcher in no-op mode with a short window against a fake `kubectl` on PATH in three modes — (a) NotFound ⇒ exit 0, zero `NotFound` text in stdout+stderr, no-op line printed; (b) connection error ⇒ exit 0, error visible on stderr; (c) present Job ⇒ streams logs and exits 0 completed. Run `node scripts/gate-doc-integrity.mjs` (read-only) and the session-stamp gates before appending the session log.
3. Commit atomically by explicit pathspec (`git add -- <paths>`), conventional message with `Refs: TKT-324`. Never push.
4. QA gate (owner: testing + QA agents + team lead): re-run the AC pass bars above with the fake kubectl, run the doc-integrity gate read-only, and **have the team lead perform the full code review** (required: >5 production lines) — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-07 | New ticket TKT-324 for this bugfix (next free number verified against `ls docs/tickets/`; TKT-323 was the highest). | Ticket-first rule: a bugfix needs a ticket before work starts; the watcher was created under TKT-322 but this noise is a distinct defect with its own reproduction and ACs. | Reusing TKT-322: it is the parent feature ticket and already the wrong close bar for a narrow watcher fix. |
| 2026-11-07 | Priority P5. | README band P5 = build/CI/venue enablement with no product behaviour change; this is Tilt-time log noise on a devops venue. | P6 (record correctness) is docs-only and this changes runtime script behaviour; P1/P2 bands require a live product path, which this is not. |
| 2026-11-07 | Fix by capturing poll output and pattern-matching the expected NotFound, re-emitting any other failure to stderr. | Explicit and version-agnostic: the exact expected error is filtered while every other kubectl message stays visible, which is the required contract. | `kubectl --ignore-not-found`: relies on flag support across kubectl versions and conflates presence detection. Blanket `2>/dev/null`: hides real cluster/kubeconfig errors — a symptom patch that fails criterion F. |
| 2026-11-07 | Tiltfile left untouched. | Tiltfile:85-127 describes no-op/streaming and makes no claim about kubectl-error visibility, so nothing in it is false after the fix; the minimal-diff rule for bugfixes says do not touch it. | Editing it anyway: a drive-by comment change outside the defective path, graded down under criterion B. |
| 2026-11-07 | Status `in-progress` (not `draft`, not `done`): the implementation slice landed in the same session that cut the ticket. | The work is underway and verified at slice level; draft would misstate that implementation has not started, and `done` is forbidden until the full QA review (Plan step 4) and lead close-out (step 5) complete. | `draft`: inaccurate once code is landed. `done`/`qa`: no QA or lead verdict exists yet. |
| 2026-11-07 | Index row added by this lane and flagged for PM mirroring. | The doc-integrity gate (L2) flags an orphan ticket file, so the row must exist in the same commit; the PM lane owns the index and must verify/mirror it. | Leaving the row to PM in a later commit: the gate would report an orphan in the interim commit. |

## Acceptance criteria

- [x] AC1: `bash -n infrastructure/scripts/watch-pgtest-kaniko-logs.sh` exits 0.
- [x] AC2: with a fake `kubectl` on PATH emitting `Error from server (NotFound): jobs.batch "pgtest-kaniko" not found` on stderr with exit 1, `FAKE_KUBECTL_MODE=notfound PGTEST_KANIKO_WATCH_SECONDS=6 PGTEST_KANIKO_POLL_INTERVAL=3 ./infrastructure/scripts/watch-pgtest-kaniko-logs.sh` exits 0, `grep -c NotFound` over stdout+stderr returns 0, and stdout contains `pgtest-kaniko Job not present — nothing to stream (no-op).`. (Fake kubectl used for this evidence, mode `notfound`: prints the NotFound line to stderr, exit 1. Full fake heredoc is recorded in `## Verification` so the pass bar is self-contained.)
- [x] AC3: with a fake `kubectl` emitting `error: error validating "x.yaml": dial tcp 10.0.0.1:6443: connect: connection refused` on stderr with exit 1, the same watcher invocation exits 0 and stderr contains `connection refused` (grep count ≥ 1) — real failures are visible, never silently swallowed.
- [x] AC4: with a fake `kubectl` reporting the Job present (get job exit 0 with a table, get pods returns a pod name, logs prints a line, job status `1/0/0`), the watcher exits 0 and stdout contains `Job pgtest-kaniko completed successfully — logs streamed.` — present-Job behaviour is unchanged.
- [x] AC5: `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`.
- [x] AC6: the landing commit touches only the slice paths — `git show --stat <landing SHA>` lists only `infrastructure/scripts/watch-pgtest-kaniko-logs.sh`, `docs/tickets/TKT-324-*.md`, `docs/tickets/README.md`, and `docs/sessions/2026-11-07.md`.

## Verification

Commands run and their evidence (slice-level, 2026-11-07; QA re-runs at Plan step 4):

```
bash -n infrastructure/scripts/watch-pgtest-kaniko-logs.sh  → exit 0 (no output)
command -v shellcheck  → not available on this host; shellcheck could not run (recorded, not waived silently)
node scripts/gate-doc-integrity.mjs --quiet  → exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1; VERDICT: PASS
node scripts/gate-session-stamp-order.mjs  → PASS (0 violations, run before appending the new session file)
node scripts/gate-session-stamp-future.mjs  → PASS (AHEAD=0)
```

Fake kubectl (scratch, never committed; placed on PATH ahead of any real kubectl; the watcher only ever invokes the fake):

```bash
mkdir -p "$SCRATCH/fakebin"
cat > "$SCRATCH/fakebin/kubectl" <<'EOF'
#!/bin/bash
if [ "$FAKE_KUBECTL_MODE" = "notfound" ]; then
  echo 'Error from server (NotFound): jobs.batch "pgtest-kaniko" not found' >&2; exit 1
fi
if [ "$FAKE_KUBECTL_MODE" = "connerror" ]; then
  echo 'error: error validating "x.yaml": dial tcp 10.0.0.1:6443: connect: connection refused' >&2; exit 1
fi
if [ "$1" = "-n" ]; then shift 2; fi
if [ "$1" = "get" ]; then
  shift
  if [ "$1" = "job" ]; then shift; shift
    case "$*" in *jsonpath*) echo '1/0/0' ;; *) echo 'pgtest-kaniko Complete 1/1 30s 30s' ;; esac
  elif [ "$1" = "pods" ]; then echo 'pgtest-kaniko-abc'; fi
elif [ "$1" = "logs" ]; then echo 'fake kaniko log line'; fi
exit 0
EOF
chmod +x "$SCRATCH/fakebin/kubectl"
export PATH="$SCRATCH/fakebin:$PATH"
```

Case A (NotFound, AC2) → `rc=0`; stdout: header line + `pgtest-kaniko Job not present — nothing to stream (no-op).`; stderr empty; `NotFound` count over stdout+stderr = 0.

Case B (connection error, AC3) → `rc=0`; stdout: header + no-op line; stderr: `error: error validating "x.yaml": dial tcp 10.0.0.1:6443: connect: connection refused` (once per poll, 3 polls in the 6s/3s window); `connection refused` count in stderr = 3.

Case C (present, AC4) → `rc=0`; stdout: header, job table, `Job pgtest-kaniko present — streaming pod logs live (read-only)...`, `fake kaniko log line`, `Job pgtest-kaniko completed successfully — logs streamed.`; stderr empty.

Note: an early harness run used a syntactically invalid fake kubectl (a `;;` after an `elif` line); its output was discarded and all three cases above were re-run against the corrected fake. No real `kubectl`/`tilt` was ever invoked (house-rules Hard Rule 5).

### Testing lane re-run (2026-11-07, owner: testing)

Fake kubectl on PATH only (scratch harness, never committed; no real kubectl/tilt/cluster - Hard Rule 5). Re-ran all test/run AC bars verbatim:

- `bash -n infrastructure/scripts/watch-pgtest-kaniko-logs.sh` -> exit 0 (no output) [AC1 PASS]
- FAKE_KUBECTL_MODE=notfound PGTEST_KANIKO_WATCH_SECONDS=6 PGTEST_KANIKO_POLL_INTERVAL=3 watcher -> rc=0, elapsed 6.0s; stdout header + 'pgtest-kaniko Job not present - nothing to stream (no-op).'; stderr empty; NotFound count stdout+stderr=0 [AC2 PASS]
- FAKE_KUBECTL_MODE=connerror same invocation -> rc=0; stderr 'connection refused' count=3 (once per poll) [AC3 PASS]
- present-Job mode same invocation -> rc=0, elapsed 0.0s; stdout contains 'Job pgtest-kaniko completed successfully - logs streamed.' [AC4 PASS]
- `node scripts/gate-doc-integrity.mjs --quiet` -> exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1; VERDICT: PASS [AC5 PASS]
- `git show --stat 593ee5bec` -> 4 files: docs/sessions/2026-11-07.md, docs/tickets/README.md, docs/tickets/TKT-324-*.md, infrastructure/scripts/watch-pgtest-kaniko-logs.sh only [AC6 PASS]

All AC1-AC6 executed and passed by testing. No static-analysis grading, code review, or close performed (later lanes).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-07 | subagent (implementer) | Implementation slice verification: `bash -n`, fake-kubectl cases A/B/C, doc-integrity gate read-only, session-stamp gates | bash -n exit 0; case A rc 0 no NotFound text; case B rc 0 error on stderr; case C rc 0 completed; doc-integrity exit 0 REGRESSION=0; stamp gates PASS. Shellcheck unavailable on host. Landing commit: `fix(devops): silence expected NotFound in pgtest-kaniko log watcher` with `Refs: TKT-324` (full SHA recorded by the closer at close-out). |
| 2026-11-07 | (pending) testing + QA + team lead | **Full QA-stage code review (required: >5 production lines) + QA gate** | Pending — Plan step 4. Grade `A`/`A+` with per-criterion findings required before close. |
| 2026-11-07 | (pending) team lead | Close verdict + commits | Pending — Plan step 5. |
| 2026-11-07 | QA | QA static (step 2): `bash -n infrastructure/scripts/watch-pgtest-kaniko-logs.sh` exit 0; `bash -n infrastructure/scripts/ensure-pgtest-image.sh` exit 0; shellcheck UNAVAILABLE (`command -v shellcheck` exit 1, recorded not waived); `go vet`/`gofmt` N/A no Go touched; Tiltfile eval skipped (no safe read-only tilt eval, Hard Rule 5); `node scripts/gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0 | PASS static. No code-review grade, no AC tick, no close. Ready for devops-lead full code review (>5 production lines). |
| 2026-11-07 | devops-lead | QA-stage CODE REVIEW step 3 (full review, >5 production lines: watcher 18+/8- per `git diff 593ee5bec^..593ee5bec --numstat`) — **grade A** — Preconditions: `git status --short -- watch-pgtest-kaniko-logs.sh TKT-324` empty; landing `593ee5bec` + testing `20f793ff` + static `eddc0e09` all carry `Refs: TKT-324`; `bash -n` re-run exit 0. A Quality A: poll loop follows script pattern (`set -uo pipefail` watcher:58, env defaults watcher:60-63), explicit `case` classification watcher:80-83, no dead/debug code. B Pragmatic A: diff confined to poll loop + header/inline comments, Tiltfile untouched per Scope (no false claim), no drive-by. C Secure A: read-only kubectl only (watcher:75,106,124,131), no secrets/PII, non-NotFound failures fail-visible to stderr watcher:82. D Production-grade A (shell-script scope): dev-only visibility resource, exit-0 never fails `tilt up` (watcher:55-57,85-86); no-infra fake-kubectl mode and real-kubectl mode are the same code path (PATH seam), fake mode exercised by testing + reviewer re-runs below; deliberately not a prod service — no prod deployment exists to parity-check, reasoning stated here per rubric. E Testability A: fake-kubectl PATH seam, deterministic, negative connerror + present cases; reviewer re-ran: notfound rc0 NotFound count 0 + no-op line, connerror rc0 stderr count 3, present rc0 completed line. F Goal & Scope A: NotFound silenced, real errors visible, Reproduction + fix (file:line) recorded, no stub, no out-of-scope file. G Hygiene A: `bash -n` exit 0, no deprecated APIs; shellcheck unavailable on host (`command -v shellcheck` exit 1) recorded not waived — no lint evidence beyond `bash -n`, hence A not A+. Verdict: PASS A floor met; ready for doc-integrity FINAL gate; no close, Status unchanged. |
| 2026-11-07 | devops-qa | Doc-integrity FINAL gate step 4 read-only: `node scripts/gate-doc-integrity.mjs` exit 0; `node scripts/gate-doc-integrity.mjs --quiet` exit 0 | PASS — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1 UNDATED=0`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` L8 code-review record verified present: `devops-lead` Audit row with `Code review` token and `grade A` (review commit `812c379a`). No gate fix, no close, Status unchanged. Ready for lead close. |
| 2026-11-07 | devops-lead | Close verdict (QA gate step 5): Status in-progress -> qa -> done; ACs 6/6 ticked with evidence (AC1-AC6 testing re-run PASS, fake-kubectl no cluster); gates cited: landing `593ee5bec5a381d3813131d6ae6740269712e5ab`, testing `20f793ff7840a2cf538515cc8df834ed255d2491` PASS, QA static `eddc0e0951c7476baed87f9a5caeb0e145db24a9` PASS, devops-lead CODE REVIEW grade A `812c379a6a421cfe2ed161388cafb151998d073b`, devops-qa doc-integrity FINAL `2254cdc6fed27e86d96205cc87b0bd0eae340586` exit 0 REGRESSION=0. README row mirrored to done in this commit (PM to verify). Verdict: DONE. |

## Files touched (TKT-324)

- `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` — poll loop captures kubectl output; expected NotFound treated as silently absent, other failures re-emitted to stderr; header + inline comments updated to the new rule. Landing commit: `fix(devops): silence expected NotFound in pgtest-kaniko log watcher` (`Refs: TKT-324`); full SHA recorded in `## Audit` at close-out.
- `docs/tickets/TKT-324-watch-pgtest-kaniko-logs-notfound-noise.md` — this ticket. Same landing commit as above.
- `docs/tickets/README.md` — index row for TKT-324 (PM to mirror/verify; see Decision log 2026-11-07). Same landing commit as above.
- `docs/sessions/2026-11-07.md` — session section for this slice (ticket, decisions with reasoning, verification evidence, open follow-ups). Same landing commit as above.

| 2026-11-07 | testing | Testing lane: re-ran AC1-AC6 (bash -n, fake-kubectl notfound/connerror/present, doc-integrity, landing-commit stat) | All PASS - see Testing lane re-run in Verification. ACs ticked only for bars personally executed and passed. No close; Status unchanged. |

## Risks / open questions

- Pattern surface: classification matches `NotFound` or `"<job-name>" not found` in kubectl's combined output. A future kubectl that rewords its NotFound message without either token would re-noise (fail-visible: the error prints, behaviour otherwise unchanged). Acceptable: the failure mode is the old noise, never silence.
- Shellcheck was unavailable on this host; the QA lane should run it if present in their environment.
- The >5-line bugfix count triggers the full QA code review before close; this ticket is deliberately left `in-progress` for the team lead, not closed by the implementer.
