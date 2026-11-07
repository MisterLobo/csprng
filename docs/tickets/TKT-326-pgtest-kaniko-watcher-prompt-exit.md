<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Make pgtest-kaniko watcher exit promptly on warm tilt up (duration-idempotent)

- **Type:** patch
- **Priority:** P5
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** devops (subagent)
- **Agents (lifecycle):** subagent (author/cutter); subagent (implementer); testing; QA; devops-lead (closer)
- **Created:** 2026-11-07
- **Linked sessions:** `docs/sessions/2026-11-07.md`

## Goal

On a warm `tilt up` (pgtest image already in the registry, the `pgtest-image` hook no-ops, the `pgtest-kaniko` Job never appears), the Tilt `pgtest-kaniko-logs` local_resource exits promptly as a no-op (single immediate check, `PGTEST_KANIKO_WATCH_SECONDS` default 0 — the Tiltfile no longer overrides it to 3600), instead of holding a Tilt resource running for up to 3600s. If the Job is present at check time, its retained logs are still streamed.

## Background / context

- `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` is read-only and exit-0 (TKT-324 fixed its NotFound noise, commit `593ee5bec`; TKT-325 fixed stale `emptyDir` headers, commit `9668f034d`), but the Tiltfile sets `PGTEST_KANIKO_WATCH_SECONDS=3600` (`Tiltfile:127`), so on every warm tilt up the watcher holds a Tilt resource for up to an hour before exiting as a no-op.
- User ruling (explicit, 2026-11-07): the watcher on a warm tilt up should exit promptly as a no-op (short window 0–30s), sacrificing live streaming of a late-appearing Job; retained logs remain available if a Job is ever present at check time. A 30s window cannot cover the hook's worst-case pre-apply latency (120s wait-available + 60s `/v2/` poll in `ensure-pgtest-image.sh`), so any short window buys no live-stream value — 0 is the most prompt and duration-idempotent choice.
- Hard Rule 5: no real `kubectl`/`tilt`/cluster processes are run; verification uses a fake `kubectl` only.

## Scope

- In scope:
  - `Tiltfile` only: the `local_resource('pgtest-kaniko-logs', ...)` `cmd` (remove the `PGTEST_KANIKO_WATCH_SECONDS=3600` env override so the script's default 0 applies) and the comment block above it (lines ~85–127) — remove live-streaming / 3600s long-lived claims and state the prompt-exit trade-off.
  - `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` header comments only: remove the 3600s long-lived behaviour description (env-var paragraph and the Job-absent bullet) so the header matches prompt-exit semantics. Script logic and defaults (`PGTEST_KANIKO_WATCH_SECONDS:-0`) are unchanged.
  - Sweep: grep live paths (`Tiltfile`, `infrastructure/scripts/`, `infrastructure/kustomize/`) for any other `3600` / `PGTEST_KANIKO_WATCH_SECONDS=3600` references and fix any found. Historical tickets/sessions are immutable history and untouched.
  - This ticket, its `docs/tickets/README.md` index row, and the session-log section.
- Out of scope / non-goals:
  - `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` logic/defaults — **boundary:** this ticket owns only the Tilt-side invocation window and the comments describing it; the script's poll/stream logic and its `:-0` default belong to TKT-324's lane and are not changed. The consumed interface (`kubectl get job`/`get pods`/`logs`) is driven read-only in present-Job mode, unchanged.
  - `infrastructure/scripts/ensure-pgtest-image.sh` — **boundary:** that script owns Job lifecycle (registry probe, delete/apply, completion wait); this ticket owns only the log-visibility watcher's invocation. The hook is not modified.
  - Any kustomize/registry change, any cluster/kubeconfig change, any real `kubectl`/`tilt` run.
  - Marking this ticket `done` — QA gate and team-lead close-out remain pending (Plan steps 4–5).

## Reproduction

**Steps to reproduce**

1. On a warm `tilt up` where the pgtest image already exists in the registry, the `pgtest-image` hook no-ops and the `pgtest-kaniko` Job is never applied.
2. The `pgtest-kaniko-logs` local_resource runs `watch-pgtest-kaniko-logs.sh` with `PGTEST_KANIKO_WATCH_SECONDS=3600` (`Tiltfile:127`).
3. The script polls for the Job to appear for up to 3600s, holding the Tilt resource, before printing the no-op line and exiting 0.

**Expected:** the watcher performs a single immediate check, prints `pgtest-kaniko Job not present — nothing to stream (no-op).`, and exits 0 promptly (no 3600s hold). If the Job is present at check time, its retained logs are streamed.

**Actual (pre-fix):** the watcher holds the resource up to 3600s on every warm tilt up before exiting 0 as a no-op.

**Reproduces on:** `Tiltfile:127` pre-fix (code-confirmed by reading the Tiltfile and script header); fixed behaviour verified with a fake `kubectl` (see Verification) — no real cluster was used.

**The fix** — `Tiltfile`: `cmd` becomes `./infrastructure/scripts/watch-pgtest-kaniko-logs.sh` (no env override, so the script default `PGTEST_KANIKO_WATCH_SECONDS=0` applies — one immediate check); the comment block above it drops the live-streaming/3600s claims and states the prompt-exit trade-off. `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` header comments updated to match (no logic change).

## Implementation details

- `Tiltfile`: `local_resource('pgtest-kaniko-logs', cmd='./infrastructure/scripts/watch-pgtest-kaniko-logs.sh', labels=['infra'])` — the `PGTEST_KANIKO_WATCH_SECONDS=3600` prefix is removed entirely (not replaced with `=0`), so there is exactly one source of truth for the window (the script's `:-0` default).
- `Tiltfile` comment block (~85–127): rewritten to state that the watcher does a single immediate check at Tilt up, exits promptly as a no-op when the Job is absent (warm tilt up), streams retained logs when the Job is present at check time, and accepts the loss of live streaming for a late-appearing Job (the hook's 120s+60s pre-apply latency exceeds any short window, so no short window would cover it anyway). No claim of a 3600s window, live attach, or re-attaching to late Jobs remains.
- `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` header: the Job-absent bullet and the `PGTEST_KANIKO_WATCH_SECONDS` env paragraph describe a single immediate check by default (default 0); the manual-run note says to set the var explicitly for a long poll. No code lines change.
- Consumed interface boundary: the Kubernetes API via `kubectl` — this ticket owns only the invocation window in the Tiltfile and the comments describing it; Job lifecycle belongs to `ensure-pgtest-image.sh`, cluster health belongs to the cluster. Nothing gates on this resource, so its exit code never fails `tilt up` (unchanged).
- Bugfix line count: this is a `patch` (config/comment) ticket; production-code line count is 0 (one Tiltfile `cmd` token removal + comments). Per the resource-limits note, a window change would escalate — but the script's window logic is untouched (default was already 0); only the Tilt invocation stops overriding it.

## Plan

1. Cut this ticket from `docs/tickets/TEMPLATE.md` (TKT-326 verified next-free against `ls docs/tickets/`), add the `docs/tickets/README.md` index row, edit the `Tiltfile` `cmd` + comment block and the script header comments, and sweep live paths for other `3600`/`PGTEST_KANIKO_WATCH_SECONDS=3600` references.
2. Verify without a cluster: `bash -n` on the watcher; `grep` shows no `3600` in `Tiltfile` or the script header; run the watcher with a fake `kubectl` (TKT-324 harness pattern) with **no** `PGTEST_KANIKO_WATCH_SECONDS` env in notfound mode → exits promptly rc0, prints the no-op line, zero `NotFound` text; run `node scripts/gate-doc-integrity.mjs --quiet` and the session-stamp gates before appending the session log.
3. Commit atomically by explicit pathspec (`git add -- <paths>`), conventional message with `Refs: TKT-326`. Never push.
4. QA gate (owner: testing + QA agents + team lead): re-run the AC pass bars above with the fake kubectl, run `go vet` scope check (no Go touched — recorded as N/A), run the doc-integrity gate read-only, and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-07 | New ticket TKT-326 for this change (next free number verified against `ls docs/tickets/`; TKT-325 was the highest). | Ticket-first rule: the change needs a ticket before work starts; the watcher window is a distinct follow-up to TKT-324 (NotFound noise) and TKT-325 (stale headers), not part of either. | Reusing TKT-324/TKT-325: both are the wrong close bars for a window-semantics change. |
| 2026-11-07 | Priority P5. | README band P5 = build/CI/venue enablement with no product behaviour change; this is Tilt-time resource hold on a devops venue. | P6 is docs-only and this changes Tilt invocation behaviour; P1/P2 bands require a live product path, which this is not. |
| 2026-11-07 | Chosen window = 0, implemented by removing the env override entirely (plain `./infrastructure/scripts/watch-pgtest-kaniko-logs.sh`) so the script default `PGTEST_KANIKO_WATCH_SECONDS=0` applies. | 0 is the most prompt and duration-idempotent: one immediate check, then exit. A 30s window still cannot cover the hook's worst-case pre-apply latency (120s wait-available + 60s `/v2/` poll, `ensure-pgtest-image.sh`), so 30s would add no live-stream value over 0 while still holding the resource 30s per warm tilt up. Single source of truth: the script default already is 0, so no `=0` duplication is needed. | `PGTEST_KANIKO_WATCH_SECONDS=0` inline: same semantics but duplicates the default in two places, inviting future drift. 30s: pays 30s of resource hold for zero additional live-stream coverage (cannot reach the hook's 180s+ pre-apply path). Keeping 3600: contradicts the user's explicit ruling. |
| 2026-11-07 | Accepted loss recorded: live streaming of a late-appearing Job is sacrificed; retained logs still stream when the Job is present at check time. | The user's explicit trade-off ruling (2026-11-07): prompt no-op exit on warm tilt up wins over catching a Job that appears after the check. Present-Job behaviour (stream retained logs until completion) is unchanged in the script logic. | Partial-window compromise (e.g. 30s): rejected for the latency reason above — it would look like a compromise while covering nothing. |
| 2026-11-07 | Status `draft` (not `done`): implementation slice landed in this session but QA + lead close-out are pending. | Per ticket lifecycle, `done` requires the QA gate and lead close verdict (Plan steps 4–5); `draft` honestly reflects that the ticket was cut and the slice implemented this session without claiming close. | `done`: forbidden until ACs are QA-verified and the lead closes. `in-progress`: reserved for a slice landed with gates pending under an already-dispatched ticket; this lane files it as draft for QA dispatch. |
| 2026-11-07 | Index row added by this lane and flagged for PM mirroring. | The doc-integrity gate flags an orphan ticket file, so the row must exist in the same commit; the PM lane owns the index and must verify/mirror it. | Leaving the row to PM in a later commit: the gate would report an orphan in the interim commit. |

## Acceptance criteria

- [x] AC1: `bash -n infrastructure/scripts/watch-pgtest-kaniko-logs.sh` exits 0.
- [x] AC2: `grep -n 3600 Tiltfile infrastructure/scripts/watch-pgtest-kaniko-logs.sh` exits 1 (no match — no 3600 remains in either live file).
- [x] AC3: `grep -n "PGTEST_KANIKO_WATCH_SECONDS=3600" Tiltfile` exits 1 (no match) and `grep -n "watch-pgtest-kaniko-logs.sh" Tiltfile` shows `local_resource('pgtest-kaniko-logs', cmd='./infrastructure/scripts/watch-pgtest-kaniko-logs.sh'` with no env prefix.
- [x] AC4: with a fake `kubectl` on PATH in notfound mode (prints `Error from server (NotFound): jobs.batch "pgtest-kaniko" not found` to stderr, exit 1) and **no** `PGTEST_KANIKO_WATCH_SECONDS` env set, `timeout 20 ./infrastructure/scripts/watch-pgtest-kaniko-logs.sh` exits 0, `grep -c NotFound` over stdout+stderr returns 0, stdout contains `pgtest-kaniko Job not present — nothing to stream (no-op).`, and the run completes well under 20s (prompt exit, not a 3600s hold).
- [x] AC5: `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`.
- [x] AC6: the landing commit touches only the slice paths — `git show --stat <landing SHA>` lists only `Tiltfile`, `infrastructure/scripts/watch-pgtest-kaniko-logs.sh`, `docs/tickets/TKT-326-*.md`, `docs/tickets/README.md`, and `docs/sessions/2026-11-07.md`.

## Verification

Commands run and their evidence (slice-level, 2026-11-07; QA re-runs at Plan step 4):

```
bash -n infrastructure/scripts/watch-pgtest-kaniko-logs.sh  → exit 0
grep -n 3600 Tiltfile infrastructure/scripts/watch-pgtest-kaniko-logs.sh  → exit 1 (no match)
grep -n "PGTEST_KANIKO_WATCH_SECONDS=3600" Tiltfile  → exit 1 (no match)
grep -n "watch-pgtest-kaniko-logs.sh" Tiltfile  → 117:local_resource('pgtest-kaniko-logs', cmd='./infrastructure/scripts/watch-pgtest-kaniko-logs.sh', labels=['infra'])
fake-kubectl notfound run, NO PGTEST_KANIKO_WATCH_SECONDS env, timeout 20  → exit 0, elapsed 0s; stdout: "pgtest-kaniko Job not present — nothing to stream (no-op)."; grep -c NotFound over stdout+stderr → 0/0
live-path sweep: grep -rn 'PGTEST_KANIKO_WATCH_SECONDS=3600|3600' Tiltfile infrastructure/scripts/ infrastructure/kustomize/  → only match is pgtest-kaniko-job.yaml:44 ttlSecondsAfterFinished: 3600 (Job TTL, unrelated to the watch window — untouched)
node scripts/gate-doc-integrity.mjs --quiet  → exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1; VERDICT: PASS
node scripts/gate-session-stamp-order.mjs  → PASS (0 violations, run before appending the session section)
node scripts/gate-session-stamp-future.mjs  → PASS (AHEAD=0)
```

Fake kubectl (from TKT-324's harness; scratch only, never committed; placed on PATH ahead of any real kubectl):

```bash
mkdir -p "$SCRATCH/fakebin"
cat > "$SCRATCH/fakebin/kubectl" <<'EOF'
#!/bin/bash
if [ "$FAKE_KUBECTL_MODE" = "notfound" ]; then
  echo 'Error from server (NotFound): jobs.batch "pgtest-kaniko" not found' >&2; exit 1
fi
exit 0
EOF
chmod +x "$SCRATCH/fakebin/kubectl"
```

### Testing lane re-run (2026-11-07, owner: testing)

Fake kubectl on PATH only (same scratch harness as TKT-324; no real kubectl/tilt/cluster - Hard Rule 5). Re-ran all test/run AC bars verbatim:

- `bash -n infrastructure/scripts/watch-pgtest-kaniko-logs.sh` -> exit 0 [AC1 PASS]
- `grep -n 3600 Tiltfile infrastructure/scripts/watch-pgtest-kaniko-logs.sh` -> exit 1 (no match) [AC2 PASS]
- `grep -n "PGTEST_KANIKO_WATCH_SECONDS=3600" Tiltfile` -> exit 1 AND `grep -n "watch-pgtest-kaniko-logs.sh" Tiltfile` -> 117:local_resource('pgtest-kaniko-logs', cmd='./infrastructure/scripts/watch-pgtest-kaniko-logs.sh', labels=['infra']) no env prefix [AC3 PASS]
- fake-kubectl notfound mode, NO PGTEST_KANIKO_WATCH_SECONDS env, `timeout 20` watcher -> rc=0, elapsed 0.0s; stdout 'pgtest-kaniko Job not present - nothing to stream (no-op).'; NotFound count stdout+stderr=0 [AC4 PASS]
- `node scripts/gate-doc-integrity.mjs --quiet` -> exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1; VERDICT: PASS [AC5 PASS]
- `git show --stat 938515b48` -> 5 files: Tiltfile, docs/sessions/2026-11-07.md, docs/tickets/README.md, docs/tickets/TKT-326-*.md, infrastructure/scripts/watch-pgtest-kaniko-logs.sh only [AC6 PASS]
- live-path sweep grep 3600 -> only pgtest-kaniko-job.yaml:44 ttlSecondsAfterFinished: 3600 (Job TTL, unrelated, untouched)

All AC1-AC6 executed and passed by testing. No static-analysis grading, code review, or close performed (later lanes).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-07 | subagent (implementer) | Implementation slice (fake-kubectl verified, no cluster) | AC1–AC5 evidence in `## Verification`; landing commit `Refs: TKT-326` (SHA recorded at close-out) |
| 2026-11-07 | (pending) testing/QA | QA gate: re-run AC1–AC5 pass bars | (pending) |
| 2026-11-07 | (pending) team lead | **Code review (QA stage) — grade (pending)** | (pending) |
| 2026-11-07 | (pending) devops-qa | **Doc-integrity gate (FINAL gate, read-only)** | (pending) |
| 2026-11-07 | (pending) team lead | Close verdict + commits | (pending) |
| 2026-11-07 | QA | QA static (step 2): `bash -n infrastructure/scripts/watch-pgtest-kaniko-logs.sh` exit 0; `bash -n infrastructure/scripts/ensure-pgtest-image.sh` exit 0; shellcheck UNAVAILABLE (`command -v shellcheck` exit 1, recorded not waived); `go vet`/`gofmt` N/A no Go touched; Tiltfile eval skipped (no safe read-only tilt eval, Hard Rule 5); `node scripts/gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0 | PASS static. No code-review grade, no AC tick, no close. Ready for devops-lead code review per QA gate (Plan step 4). |

| 2026-11-07 | testing | Testing lane: re-ran AC1-AC6 (bash -n, greps, fake-kubectl prompt-exit, doc-integrity, landing-commit stat) | All PASS - see Testing lane re-run in Verification. ACs ticked only for bars personally executed and passed. No close; Status unchanged. |
| 2026-11-07 | devops-lead | QA-stage CODE REVIEW step 3 (Tiltfile cmd + header comments; script logic untouched) — **grade A** — Preconditions: `git status --short -- Tiltfile watch-pgtest-kaniko-logs.sh TKT-326` empty; landing `938515b4` + testing `68099d50` + static `64bd4b6b` all carry `Refs: TKT-326`; `bash -n` re-run exit 0. A Quality A: Tiltfile:117 plain cmd, no env override, single source of truth (script `:-0` default watcher:62); comment block Tiltfile:101-116 and header watcher:12-20,37-44 agree, trade-off + 120s+60s latency reasoning recorded. B Pragmatic A: removal-not-duplication (`=3600` prefix deleted, no `=0` copy), smallest change, no logic edit. C Secure A: read-only watcher, no secrets, exit-0 never fails `tilt up` Tiltfile:115-116. D Production-grade A (shell-script scope): dev-only visibility resource; fake-kubectl no-infra mode exercised, real-kubectl mode same PATH seam; deliberately not a prod service — reasoning stated here. E Testability A: reviewer re-ran no-env fake notfound under `timeout 20` — rc0 in 0.005s, NotFound count 0, no-op line present; grep bars re-ran: `grep 3600 Tiltfile watcher` exit 1, sweep only `pgtest-kaniko-job.yaml:44 ttlSecondsAfterFinished: 3600` (unrelated Job TTL). F Goal & Scope A: prompt-exit on warm tilt up delivered, present-Job retained-log streaming unchanged, Reproduction + fix recorded, no stub. G Hygiene A: `bash -n` exit 0, no deprecated APIs; shellcheck unavailable recorded — hence A not A+. Verdict: PASS A floor met; ready for doc-integrity FINAL gate; no close, Status unchanged. |

| 2026-11-07 | devops-qa | Doc-integrity FINAL gate step 4 read-only: `node scripts/gate-doc-integrity.mjs` exit 0; `node scripts/gate-doc-integrity.mjs --quiet` exit 0 | PASS — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1 UNDATED=0`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` L8 code-review record verified present: `devops-lead` Audit row with `Code review` token and `grade A` (review commit `bb02eef7`). No gate fix, no close, Status unchanged. Ready for lead close. |
| 2026-11-07 | devops-lead | Close verdict (QA gate step 5): Status draft -> open -> in-progress -> qa -> done; ACs 6/6 ticked with evidence (AC1-AC6 testing re-run PASS, fake-kubectl prompt exit, no cluster); gates cited: landing `938515b4858cfd5a175aebd9aff0e4cdf1e7f7c3`, testing `68099d504eccfc6169e467e7513758e7d3479f76` PASS, QA static `64bd4b6bc9ee944df023674cf7bdd99b3cb665af` PASS, devops-lead CODE REVIEW grade A `bb02eef761d584240203cea1a9730431676161c7`, devops-qa doc-integrity FINAL `4055569934c2a3cf82c41e808e1051bdf14943e7` exit 0 REGRESSION=0. README row mirrored to done in this commit (PM to verify). Verdict: DONE. |

## Risks / open questions

- A Job applied by the hook *after* the watcher's single check will not be live-streamed in the Tilt UI; its retained logs remain available via `kubectl logs` on the Job's pod (the accepted loss in the user ruling). Nothing gates on this resource, so `tilt up` is unaffected.
- If a future workflow needs live streaming again, the script still supports it: set `PGTEST_KANIKO_WATCH_SECONDS` explicitly in the Tiltfile `cmd` (or run the script manually with the var set).

## Files touched (TKT-326)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-326-pgtest-kaniko-watcher-prompt-exit.md` | New ticket (this file) | `Refs: TKT-326` (SHA at close-out) |
| `Tiltfile` | Remove `PGTEST_KANIKO_WATCH_SECONDS=3600` env override; rewrite comment block (~85–127) to prompt-exit semantics | `Refs: TKT-326` (SHA at close-out) |
| `infrastructure/scripts/watch-pgtest-kaniko-logs.sh` | Header comments only: remove 3600s long-lived description; no logic change | `Refs: TKT-326` (SHA at close-out) |
| `docs/tickets/README.md` | Index row for TKT-326 (PM mirrors) | `Refs: TKT-326` (SHA at close-out) |
| `docs/sessions/2026-11-07.md` | Session section for this slice | `Refs: TKT-326` (SHA at close-out) |
