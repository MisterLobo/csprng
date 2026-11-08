<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Native Ops build baseline and capacity diagnosis (measurement-first, no fixes)

- **Type:** research
- **Priority:** P3
- **Tags:** devops, dx, research
- **Status:** open
- **Responsible agent:** devops-lead
- **Agents (lifecycle):** project-manager (author/cutter); devops-lead (pending implementer); (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-08
- **Linked sessions:** `docs/sessions/2026-11-08.md`

## Goal

A measured, reproducible baseline of the native Ops developer path (`apps/ops/scripts/dev.sh`) exists, with build/start timings and process-tree memory recorded per mode, a diagnosis of the suspected toolchain memory peak grounded in that evidence, and the proposed capacity targets (peak at or below 1.5 Gi; ready at or below 30 s cold / 8 s warm) confirmed or re-ratified against measurement. The measured baseline (recorded in commit `4486d9d5`, see `## Verification`) is retained as background evidence for the amended direction below. No code fixes land under this amendment; the amendment is docs-only.

Amended direction (user direction 2026-11-08): `dotnet run` works fine, but live reload is useful in dev. `dev.sh` defaults to `dotnet run`; `--watch` is opt-in for live reload; when watch is used, a GC heap cap (for example `DOTNET_GCHeapHardLimit`) is set so the tree cannot climb past about 2 Gi; optionally pair watch with a pre-built Release binary.

## Background / context

- Native path: [apps/ops/scripts/dev.sh](../..//apps/ops/scripts/dev.sh) runs `dotnet watch run --project CsPrng.Ops.csproj --no-restore` from `apps/ops` (`dev.sh:82`). The script is the only dev entry for the Ops service; it records no timing or memory instrumentation.
- Project profile: [apps/ops/CsPrng.Ops.csproj](../..//apps/ops/CsPrng.Ops.csproj) targets `net10.0`, carries no GC tuning (`ServerGC`, `ConcurrentGC`, heap caps, `DOTNET_GC_*` settings), and uses Grpc.Tools code generation for the signal, health, tenant protos.
- Suspected diagnosis (unmeasured, pending Workstream B evidence): `dotnet watch` + MSBuild + Roslyn + file watcher can explain the reported ~10 Gi toolchain peak; no GC ceiling exists; cold build time and server start time are conflated in current reports; invite-token refresh blocks startup on Core; several in-memory stores are unbounded.
- Proposed targets (suspected, unmeasured — proposals until measured): peak process-tree memory at or below 1.5 Gi, and ready at or below 30 s cold / 8 s warm. These numbers are the ticket's initial close bar and must be re-ratified by a dated decision-log row once measured.
- User approval (2026-11-08): cut this ticket and run a measured native baseline. This approval is not authorization to implement fixes, change code, or invent results.
- Amended direction (user direction 2026-11-08): `dotnet run` works fine, but live reload is useful in dev. The agreed direction: `dev.sh` defaults to `dotnet run`; `--watch` is opt-in for live reload; when watch is used, set a GC heap cap (for example `DOTNET_GCHeapHardLimit`) so the tree cannot climb past about 2 Gi; optionally pair watch with a pre-built Release binary.
- Verified `dev.sh` diff (uncommitted in the shared tree at amendment time, verified 2026-11-08): the working-tree diff on `apps/ops/scripts/dev.sh` changes the header comment and usage text to present live reload as the default (`dotnet watch run --project CsPrng.Ops.csproj`, "no separate --watch flag needed") while the actual run line at the end of the script remains `dotnet run --project CsPrng.Ops.csproj` — i.e. the diff as it stands does not match its own comment and does not implement an opt-in `--watch` flag or a GC heap cap. This ticket's follow-up work makes the script match the amended direction: default `dotnet run`, opt-in `--watch`, GC cap for watch. No `dev.sh` code is changed by this amendment itself.
- Measured baseline numbers already recorded (commit `4486d9d5`, `## Verification`): no-build warm `dotnet run` peak process-tree RSS 260 MiB (0.254 Gi); `dotnet watch` start peak 630 MiB (0.615 Gi, fresh/warm); the suspected 10 Gi toolchain peak was NOT reproduced on this host. These numbers are background evidence for the amended direction, not a re-measurement.

## Scope

- In scope:
  - This ticket, its `docs/tickets/README.md` index row, and the session-log section.
  - A measured baseline of the native Ops path, distinguishing three modes with separate timings: (a) a Release build, (b) a no-build server start, (c) a `dotnet watch` start via `apps/ops/scripts/dev.sh`. Records build time, time to health endpoint, total process-tree RSS, and elapsed time, each with the exact command, environment, and output.
  - A diagnosis note grounded in the measured evidence, covering each suspected cause (toolchain memory without a GC ceiling, cold-build vs server-start conflation, invite-token refresh blocking startup on Core, unbounded in-memory stores) and marking each as confirmed, refuted, or still-open by measurement.
  - A dated decision-log row confirming or re-ratifying the proposed capacity targets (peak at or below 1.5 Gi; ready at or below 30 s cold / 8 s warm) once measured.
  - Follow-up work (amended direction, user 2026-11-08): the `apps/ops/scripts/dev.sh` launcher-default change and GC cap — default `dotnet run`, opt-in `--watch` live reload, a GC heap cap (for example `DOTNET_GCHeapHardLimit` at about 2 Gi) when watch is used. This amendment itself is docs-only; the launcher change is in-scope follow-up work for the implementing lane, verified by the new AC bars below. Pairing watch with a pre-built Release binary is explicitly out of scope / deferred (see Out of scope below).
- Out of scope / non-goals:
  - App runtime logic — **boundary (amended 2026-11-08):** this ticket now covers the launcher default + opt-in flag + GC cap; app runtime logic (Ops/Core application code, invite-token refresh behaviour, in-memory stores) stays out. The original measurement-only boundary is superseded for the launcher files only by the decision-log row dated 2026-11-08 below; the amendment commit itself changes no code.
  - Any change to `apps/ops/CsPrng.Ops.csproj`, Core startup, or the in-memory stores — **boundary:** those files belong to their owning lanes; this ticket cites them as evidence and must leave them byte-identical. `apps/ops/scripts/dev.sh` is in scope only for the launcher default + opt-in flag + GC cap described above, and only in a follow-up implementation slice — this amendment leaves it byte-identical.
  - Re-litigating the proposed targets before measurement — the numbers stand as proposals on the record until Workstream B evidence lands and the re-ratification row is appended.
  - Optional pairing of watch with a pre-built Release binary — **explicitly out of scope / deferred:** no AC covers it, so it is not part of this ticket's close bar; it is deferred to a separate follow-up decision.
  - Marking any acceptance criterion complete at cut time, or flipping `Status` past `draft` before the measured evidence is recorded.

## Prerequisites

- .NET 10 SDK on the measuring host: probe with `dotnet --list-sdks` (exit 0, a `10.`-band SDK listed) before any measurement.
- The script's localhost dependency surface (`apps/ops/scripts/dev.sh:61-72`): Postgres on `localhost:5432`, NATS on `localhost:4222`, OpenBao on `localhost:8200`, Valkey on `localhost:6379`, OTLP collector on `localhost:4317`, and Ops itself on `localhost:8083`. Owner lane for those services is the infra/Core lane; this ticket only consumes them read-only at start time.
- Stop line: if the SDK probe fails or a required port is unreachable, record the missing path in `## Verification` and stop. Never provision infra inline, never touch the durable or scratch database venues as a fallback, never install the SDK with elevated privileges.

## Implementation details

- Measurement procedure (exact commands the Workstream B measurement lane executes; each with exit code and wall time recorded):
  1. `dotnet build apps/ops/CsPrng.Ops.csproj -c Release` — Release-build time.
  2. `dotnet run --project apps/ops/CsPrng.Ops.csproj -c Release --no-build` (or the repo's supported no-build start equivalent, recorded verbatim) — no-build server start time to health endpoint.
  3. `apps/ops/scripts/dev.sh` — watch-mode start time to health endpoint.
- Each mode records: exact command line, environment variables in effect, time to the health endpoint (`/health` on `localhost:8083`), total process-tree RSS (peak, Gi), and total elapsed time. Cold vs warm is stated explicitly per run (clean `obj/`/`bin/` vs reused build).
- Consumed interface boundary: [apps/ops/scripts/dev.sh](../..//apps/ops/scripts/dev.sh) — this ticket owns only the act of running it and reading its stdout; the script's content (env defaults, watch invocation) belongs to the Ops lane and is not modified. [apps/ops/CsPrng.Ops.csproj](../..//apps/ops/CsPrng.Ops.csproj) — read-only. Core's invite-token refresh — this ticket records whether it blocks the measured start; unblocking it belongs to the Core lane.
- Cleanup: every process the measurement starts is killed immediately after its run; the lane verifies `pgrep -f CsPrng.Ops` returns nothing before closing the slice.
- Capped watch run (follow-up implementing lane must execute verbatim and record the result in `## Verification` for AC9): command `DOTNET_GCHeapHardLimit=2147483648 apps/ops/scripts/dev.sh --watch` from `apps/ops`; environment `DOTNET_GCHeapHardLimit=2147483648` (2 Gi = 2147483648 bytes) in effect for the watch invocation; sampling every 30ms; process-tree defined as the `dev.sh` root process plus all of its descendants at each sample (`dotnet watch`, MSBuild, VBCSCompiler/Roslyn, and the Ops app), with peak process-tree RSS as the maximum summed RSS across samples; cleanup by killing the whole tree and verifying `pgrep -f CsPrng.Ops` returns nothing before closing the slice. Record the exact command, the `DOTNET_GCHeapHardLimit=2147483648` environment, the peak, and the elapsed time in `## Verification`.
- GC-cap semantics (correction): `DOTNET_GCHeapHardLimit` bounds the managed heap, not process-tree RSS, which includes native processes such as VBCSCompiler/Roslyn. The about-2-Gi cap therefore does not by itself cap process-tree RSS at 2 Gi; the capped-run peak is still measured and recorded against the section-scoped AC9 bar.
- Measurement results live in this ticket's `## Verification` section; the ticket is not overwritten until baseline results are supplied in code (per the brief).

## Plan

1. Cut this ticket from `docs/tickets/TEMPLATE.md` (next free number TKT-327 verified against `ls docs/tickets/` — TKT-326 is the highest), set Priority P3, add the structured scope boundaries, decision log, mechanical ACs with proposed-but-unmeasured targets, and QA gate plan; add the `docs/tickets/README.md` index row; append the session-log section. No fixes, no AC ticked.
2. Run the Workstream B measured baseline (owner: devops-lead): probe prerequisites, then capture the three modes' build time, time-to-health, process-tree RSS, and elapsed time with exact commands and environment; record the diagnosis and the target re-ratification row; clean up every process immediately. Report failures and timeouts honestly; if the baseline reveals a dangerous or dirty tree state, stop and hand back to the Supervisor.
3. Commit the slice atomically by explicit pathspec (`git add -- <paths>`), conventional message with `Refs: TKT-327`. Never push.
4. QA gate (owner: testing + QA agents + team lead): re-run the ticket's AC pass bars with the recorded measurement, run static analysis for the touched paths (no code touched — recorded as N/A with reason), run the doc-integrity gate (final, read-only), and **have the team lead perform the review** of the measurement record — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.
6. Launcher amendment and its verification lane (owner: devops-lead, follow-up to this docs-only amendment): change `apps/ops/scripts/dev.sh` so it defaults to `dotnet run`, `--watch` is opt-in for live reload, a GC heap cap (for example `DOTNET_GCHeapHardLimit` at about 2 Gi) is set when watch is used, using the verbatim capped-run method in Implementation details; then run the new AC7–AC9 pass bars, measure the watch-mode process-tree peak against the cap, and record the result in `## Verification`. Pairing watch with a pre-built Release binary is deferred out of scope (no AC covers it). Keep the QA gate sequence in step 4: testing + QA re-run the AC pass bars, static analysis on the touched path, doc-integrity gate as the final read-only gate, and team-lead review before any close.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-08 | New ticket TKT-327 (next free number verified against `ls docs/tickets/`: TKT-326 is the highest present, no TKT-327 file exists). | Ticket-first rule: the measurement work needs a ticket before it starts; TKT-327 is the next unused numeric identifier. | Reusing an existing Ops ticket: none carries a measurement-first close bar; each existing Ops ticket's bar is its own implementation concern. |
| 2026-11-08 | Priority P3. | README band P3 = enabling work on an accepted decision (user approval 2026-11-08) where nothing is currently broken; other Ops work waits on the measured baseline. | P5 would fit build/CI enablement narrowly, but the user directed this ticket's cut as enabling work on the accepted baseline decision, and P3 is the brief's explicit instruction; P1/P2 require a live broken path, which this is not. |
| 2026-11-08 | The capacity numbers (peak at or below 1.5 Gi; ready at or below 30 s cold / 8 s warm) are recorded as proposed targets, labeled as proposals until measured, and carried as the ticket's initial AC bars. | The brief states these are proposals until measured; writing them as unqualified bars would claim evidence that does not exist yet, while writing no bars would leave the ACs uncheckable. The honest form is bars with a mandatory re-ratification row once measured. | Asserting the numbers as already-met facts (fabricated evidence); leaving the bars out (uncheckable ACs that fail the draft pre-flight). |
| 2026-11-08 | Measurement-only scope: no fixes, no code changes under this ticket. | The brief is explicit — approval to cut the ticket and run a measured baseline, not authorization to implement fixes, change code, or invent results. A measurement lane that also edits the system it measures cannot produce an honest baseline. | Including the suspected fixes (GC tuning, bounded stores, invite-refresh unblock): each belongs to its owning lane's follow-up ticket with its own close bar, and bundling them here would break one-lane/one-close-bar. |
| 2026-11-08 | Status `draft` at cut; no AC ticked. | The lifecycle reserves `open` for scope agreed and dispatched, and the measured evidence does not exist yet; `draft` honestly reflects a cut ticket awaiting Workstream B measurement. | `open`: implies dispatch readiness that the unmeasured targets do not yet support. Ticking ACs: forbidden — no AC has been verified. |
| 2026-11-08 | AC5 reworded from a worktree-diff check to a commit-scoped check (`git show --stat <landing SHA>`). | At cut time `git diff --name-only HEAD -- apps/ops/scripts/dev.sh` shows that file dirty from another lane's uncommitted work; a worktree-diff AC would fail on foreign state and could never be honestly ticked by this lane. The commit-scoped form checks exactly what this ticket owns: its own landing commit leaves the measured files byte-identical. | Worktree-diff AC5: unsatisfiable without touching another lane's dirty file, which the concurrency protocol forbids. |
| 2026-11-08 | Re-ratification against measured baseline (Workstream B): the 10Gi toolchain-memory claim is NOT reproduced and the suspected cause it was built on is refuted for this run; invite-token refresh blocking startup is REFUTED for this run; cold-build vs server-start conflation is CONFIRMED as a measurement hazard (two cold Release builds were 4.71s–6.61s while the no-build start reached health in ~1.22s and watch took ~8.85s — three distinct numbers that must stay separate); toolchain memory without a GC ceiling remains STILL-OPEN (no GC ceiling exists in the project profile, but measured peaks were only 0.458 Gi cold-build / 0.615 Gi watch, so the ceiling's absence did not produce the suspected 10Gi peak on this host); unbounded in-memory stores remain STILL-OPEN (the short baseline runs cannot observe steady-state growth). Targets re-ratified without silent adjustment: peak at or below 1.5 Gi, ready at or below 30 s cold and 8 s warm — none contradicted (measured peak 0.615 Gi watch; cold build 4.71s–6.61s; warm no-build health 1.215s), but host-specific (warm NuGet cache, MSBuild/VBCSCompiler reuse) and not universal. | The measurements are the first evidence this ticket has; the seat of the 10Gi report must be re-sourced from the 0.458–0.615 Gi measured peaks, not asserted. Re-ratification inherits the numbers verbatim rather than re-typing them, because silent adjustment is the failure mode the ticket forbids. | Silently adjusting targets to the measured values (hides the host-specific caveat); treating the unrefuted 10Gi claim as confirmed (contradicted by 0.458–0.615 Gi direct measurement); confirming the still-open causes from short-run data (cannot observe steady-state growth without a long run). |
| 2026-11-08 | Amended direction (user 2026-11-08): `dev.sh` defaults to `dotnet run`; `--watch` is opt-in for live reload; when watch is used, a GC heap cap (for example `DOTNET_GCHeapHardLimit` at about 2 Gi) is set so the tree cannot climb past about 2 Gi; optionally pair watch with a pre-built Release binary. The measured baseline (commit `4486d9d5`) is retained as background evidence. This amendment is docs-only: no code changed, no AC ticked, Status stays `draft`. | `dotnet run` works fine as the default (measured 260 MiB peak, health about 1.2s), while watch is useful for live reload but unbounded (measured 630 MiB fresh, no GC ceiling in the project profile, and the 10 Gi claim was host-specific, not reproduced here). The compromise keeps both: run as the safe default, watch as an opt-in with a GC cap so a long watch session cannot climb toward the reported 10 Gi. | Keeping watch as the unconditional default: it leaves the tree unbounded and contradicts the measured evidence that run is sufficient for the normal dev path. Removing watch entirely: discards live reload that is useful in dev. Amending code in this slice: the brief is amendment-only, so the launcher change is recorded as in-scope follow-up work with new AC bars, not implemented here. |
| 2026-11-08 | Fix pass 1 (1): AC7 count leg replaced with an arg-parser check on the `--watch` case arm, so a comment mentioning `--watch` cannot satisfy it; no count threshold remains. | The misleading header comment at `dev.sh:13` already contains the text `--watch`, so the old `grep -c` count could green without any parser change; the case-arm pattern requires executable dispatch. | Keeping a count threshold above the current count: a raised count still counts comment text and does not prove the flag is parsed. |
| 2026-11-08 | Fix pass 1 (2): AC9 scoped by `sed` to the `## Verification` section and requires the capped-run record there (`DOTNET_GCHeapHardLimit=2147483648`, a peak in Gi, and the exact `apps/ops/scripts/dev.sh --watch` command); ticket-wide prose alone cannot green it, and the pre-cap 0.615 Gi watch peak must not tick it. | The old ticket-wide grep could be satisfied by direction prose elsewhere in the ticket with no capped measurement ever recorded. | Keeping a ticket-wide grep: prose in Goal or Scope would pass the bar with zero capped-run evidence. |
| 2026-11-08 | Fix pass 1 (3): capped-run method prescribed verbatim in Implementation details (command, environment, 30ms sampling, process-tree definition, `pgrep` cleanup) and the GC-cap semantics sentence corrected to state that `DOTNET_GCHeapHardLimit` bounds the managed heap, not process-tree RSS, which includes native VBCSCompiler/Roslyn. | Without a verbatim method the implementing lane would invent sampling and tree definitions, making peaks incomparable; the old sentence implied the cap bounds the whole tree, which is false for native processes. | Leaving the method to implementer discretion: peaks would not be reproducible or comparable across runs. |
| 2026-11-08 | Fix pass 1 (4): `apps/ops/scripts/dev.sh` added to Files touched as a follow-up-slice row, so Scope, Plan, and Files touched agree. | Scope and Plan already put the launcher change in scope as follow-up work, but Files touched omitted the file, so the three sections disagreed about what the ticket touches. | Leaving Files touched unchanged: reviewers could not reconcile the stated scope against the file list. |
| 2026-11-08 | Fix pass 1 (5): AC5 placeholder replaced with a `git log` sweep on the `Refs: TKT-327` footer plus `git show --stat` on every returned SHA, requiring only a subset of the three TKT-327 paths. | An unbound placeholder cannot be run mechanically, and naming a future landing SHA in advance is impossible before the commit exists; the footer sweep binds the same invariant to real commits (verified: it returns exactly the three TKT-327 commits, each listing only a subset of the three paths). | Naming an intended SHA: unknowable pre-commit and would go stale on the first rewrite. A path-based sweep over the shared session file: it would return other lanes' commits and fail on foreign state. |
| 2026-11-08 | Fix pass 1 (6): the optional pre-built Release pairing marked explicitly out of scope / deferred in Scope and Plan, since no AC covers it. | An in-scope item with no AC bar is unclosable and ungradeable; deferring it keeps the close bar equal to what AC7–AC9 actually verify. | Leaving it in scope without an AC: the ticket could never be honestly closed or could be closed while silently skipping it. |
| 2026-11-08 | Promotion draft -> open: technical ACCEPT (implementation-detail quality A-) and lifecycle ACCEPT, both read-only at HEAD 94d878c09 (fix commit 94d878c0901e34f5b796572bc1d31647e97b624f). Per-criterion: Goal/Background scope is coherent and matches the amended direction (run default, opt-in watch, GC cap) — passes; AC1–AC9 bars are mechanical (grep/sed/git-show checks with explicit pass conditions, pre-cap peak excluded from AC9) — passes; Implementation details prescribe verbatim capped-run method and corrected GC-cap semantics (managed heap, not process-tree RSS) — passes; Scope/Plan/Files touched agree (`dev.sh` as follow-up slice only, Release pairing deferred) — passes; no AC ticked and no code changed in the fix pass — passes, hence A- rather than A (two harmless phrasings remain, see nits). Lifecycle: Status transition, roster, Priority P3, and append-only logs conform — passes. Non-blocking nits: (1) Release-pairing phrasing in Goal/Background still mentions pairing as an option while Scope/Plan mark it deferred — no AC depends on that phrasing, so it cannot affect the close bar; (2) sweep-count wording in one decision row describes the `Refs: TKT-327` sweep qualitatively — the count is not itself an AC bar (AC5 checks the sweep result, not the row's wording), so it cannot affect verification. Neither nit changes scope, a bar, or a file boundary, so neither blocks promotion. | Promoting on two ACCEPT verdicts records that scope, bars, method, and lifecycle are dispatch-ready; the nits are editorial and are left for the implementing lane to tidy if it wishes. | Holding at draft over editorial nits: would block dispatch without changing any measurable bar. Ticking ACs at promotion: no implementation evidence exists for AC7–AC9 yet. |

## Acceptance criteria

- [ ] AC1: `grep -c 'dotnet watch run --project CsPrng.Ops.csproj --no-restore' docs/tickets/TKT-327-native-ops-build-baseline.md` returns `>= 1` (the native path is recorded verbatim).
- [ ] AC2: `grep -E 'Peak.*process-tree RSS.*[0-9]+\.[0-9]+ Gi|process-tree RSS.*[0-9]+\.[0-9]+ Gi' docs/tickets/TKT-327-native-ops-build-baseline.md` exits 0 with a numeric Gi value recorded (peak process-tree RSS is measured, not asserted).
- [ ] AC3: `grep -E 'cold.*[0-9]+.*s|warm.*[0-9]+.*s' docs/tickets/TKT-327-native-ops-build-baseline.md` exits 0, and `## Verification` records separate cold and warm times to the health endpoint with exact commands and environments for all three modes (Release build, no-build start, watch start).
- [ ] AC4: `grep -E '((<=|at or below) 1\.5 Gi)|((<=|at or below) 30 s)|((<=|at or below) 8 s)' docs/tickets/TKT-327-native-ops-build-baseline.md` exits 0, and the decision log carries a dated row re-ratifying or replacing the proposed targets (peak at or below 1.5 Gi; ready at or below 30 s cold / 8 s warm) against measurement.
- [ ] AC5: `git log --oneline --all --grep='Refs: TKT-327'` returns at least one commit, and `git show --stat` for every SHA returned by that sweep lists only a subset of `docs/tickets/TKT-327-native-ops-build-baseline.md`, `docs/tickets/README.md`, and `docs/sessions/2026-11-08.md` (every TKT-327 landing commit leaves `apps/ops/CsPrng.Ops.csproj` and `apps/ops/scripts/dev.sh` byte-identical).
- [ ] AC6: `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0` in its output.
- [ ] AC7: `grep -E -- '--watch\)' apps/ops/scripts/dev.sh` exits 0 (the `--watch` case arm is present — a comment mentioning `--watch` cannot satisfy this check), `grep -E 'dotnet run --project CsPrng.Ops.csproj' apps/ops/scripts/dev.sh` exits 0 (the default invocation is `dotnet run`), and `grep -Ei 'opt-in' apps/ops/scripts/dev.sh` exits 0 with `--watch` documented as opt-in and off by default.
- [ ] AC8: `grep -E 'DOTNET_GCHeapHardLimit' apps/ops/scripts/dev.sh` exits 0, and `grep -E 'DOTNET_GCHeapHardLimit.*(2147483648|2 ?Gi)' apps/ops/scripts/dev.sh` exits 0 (the GC heap cap for watch is set with a documented value at about 2 Gi).
- [ ] AC9: `sed -n '/^## Verification/,/^## Audit/p' docs/tickets/TKT-327-native-ops-build-baseline.md | grep -E 'DOTNET_GCHeapHardLimit=2147483648'` exits 0, the same `sed` range piped to `grep -E 'Peak.*process-tree RSS.*[0-9]+\.[0-9]+ Gi'` exits 0 with a peak at or below 2 Gi, and the same `sed` range records the exact capped-run command `apps/ops/scripts/dev.sh --watch` (ticket-wide prose outside `## Verification` cannot satisfy this AC; the existing 0.615 Gi watch peak predates the cap and must not tick it).

## Verification

Measured baseline (Workstream B, measurement-only — no code changed, no AC ticked):

Host, environment, and artifacts:

- Host: dev host, Linux 7.2.5-1-cachyos, 16 cores / 31GiB RAM, .NET SDK 10.0.300.
- Environment: dev.sh defaults, `PORT=8083`, `ASPNETCORE_URLS=http://localhost:8083`, `OTEL_SERVICE_NAME=csprng-ops`, `ADMIN_EDGE_ALLOW_ANY_ORIGIN=true`.
- Port note: 8082 occupied by an unrelated python3 process; gRPC 50054.
- Scratch artifacts (filenames only): `ops-baseline-results.json`, `ops-baseline-results2.json`, `ops-baseline-build.log`, `ops-baseline-build2.log`, `ops-baseline-nobuild.log`, `ops-baseline-nobuild2.log`, `ops-baseline-watch.log`.

Measured baseline table:

| Mode | Exact command | Cold / warm | Result |
| ---- | ------------- | ----------- | ------ |
| Release build, cold pass 1 | `dotnet build CsPrng.Ops.csproj -c Release --nologo` (cwd `apps/ops`) | cold pass 1 | elapsed 6.61s, MSBuild 6.34s, exit 0. Peak process-tree RSS 0.494 Gi (506MiB). |
| Release build, cold pass 2 | `dotnet build CsPrng.Ops.csproj -c Release --nologo` (cwd `apps/ops`, `bin`/`obj` removed first, 30ms sampling) | cold (bin/obj removed) | elapsed 4.71s, MSBuild 4.47s, exit 0. Peak process-tree RSS 0.458 Gi (469MiB: dotnet 205MB + VBCSCompiler 275MB). Build log: `Restored in 253ms`, `CsPrng.Ops -> bin/Release/net10.0/CsPrng.Ops.dll`, `Build succeeded. 0 warnings, 0 errors.` |
| No-build warm Release start | `dotnet run --project CsPrng.Ops.csproj -c Release --no-build` (cwd `apps/ops`) | warm (no-build) | Health at 1.22s. `/healthz` 1.215s, `/readyz` 1.218s, body `{"status":"ok"}`. Peak process-tree RSS 0.254 Gi (260MiB: dotnet-run parent 151MB + app 115MB). |
| Watch start via dev.sh | `dotnet watch run --project CsPrng.Ops.csproj --no-restore` (cwd `apps/ops`, Debug build inside, via `apps/ops/scripts/dev.sh`) | warm (watch) | 8.85s to health. `/healthz` 8.844s, `/readyz` 8.847s, body `{"status":"ok"}`. Peak process-tree RSS 0.615 Gi (630MiB, 4 processes). |

Caveats:

- The proposed 1.5GiB / 30s-cold / 8s-warm targets were not contradicted, but the 10Gi toolchain claim was **NOT reproduced** on this host.
- The NuGet cache was warm and MSBuild/VBCSCompiler reuse may lower peaks; results are host-specific, not universal.
- Startup did not block on Core: the log shows the Pending admin invite poll registered 2 invites and health in about 1.2s with no Core running — invite-refresh blocking is refuted for this run.
- The watch-mode RSS (0.615 Gi) is the highest measured tree peak; the cold-build RSS does not approach 10Gi on this host.

Shutdown bug (found during measurement, not fixed here):

- On SIGTERM the app logs `Application is shutting down` then crashes: unhandled `ObjectDisposedException` "Cannot access a disposed object. 'IServiceProvider'" at `Program.cs:134` (`app.WaitForShutdown` after `RunAsync`), exit 134.
- Watch had to be SIGKILLed (`-9`) because watch survives the child crash.

Kestrel warnings:

- `Overriding address(es) 'http://localhost:8083'` (Program ConfigureKestrel wins over ASPNETCORE_URLS), plus an HTTP/2-over-cleartext warning on 8083.

Cleanup verification:

- No dotnet/CsPrng.Ops/VBCSCompiler processes left; ports 8083/50054 free.
- No repo files modified by measurement; `bin`/`obj` are gitignored.

Status remains `draft`; all AC boxes remain unchecked — the testing/QA lanes re-run the AC pass bars before any AC is claimed met.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-08 | project-manager | Ticket cut (TKT-327): this file + `docs/tickets/README.md` index row + session-log section | ACs stated with pass bars; no AC ticked; Status `draft` |
| 2026-11-08 | (pending) testing/QA | QA gate: re-run AC1–AC6 pass bars | (pending) |
| 2026-11-08 | (pending) team lead | **Code review (QA stage) — grade (pending)** | (pending) |
| 2026-11-08 | (pending) devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | (pending) |
| 2026-11-08 | (pending) team lead | Close verdict + commits | (pending) |
| 2026-11-08 | (pending) testing/QA + (pending) team lead | Promotion draft -> open: technical ACCEPT (quality A-) and lifecycle ACCEPT, read-only at HEAD 94d878c09; fix commit 94d878c0901e34f5b796572bc1d31647e97b624f; two non-blocking nits recorded in Decision log; doc-integrity REGRESSION=0 | Promotion verdicts recorded; Status `open`; no AC ticked |

## Risks / open questions

- The proposed targets may be wrong in either direction once measured; the mandatory re-ratification row absorbs that, but the lane must not silently adjust them mid-measurement.
- The invite-token refresh block on Core may make the no-build start measurement fail locally (Core unreachable); the honest outcome is a recorded failure, not a skipped run.
- Unbounded in-memory stores may grow during a long watch session; a short baseline run could understate steady-state RSS — the diagnosis note should state the run length so later readers can judge.

## Files touched (TKT-327)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-327-native-ops-build-baseline.md` | New ticket (this file) | `Refs: TKT-327` (SHA at close-out) |
| `docs/tickets/README.md` | Index row for TKT-327 | `Refs: TKT-327` (SHA at close-out) |
| `docs/sessions/2026-11-08.md` | Session section for the ticket-cut slice | `Refs: TKT-327` (SHA at close-out) |
| `apps/ops/scripts/dev.sh` | Follow-up implementation slice only (launcher default + opt-in `--watch` + GC cap); byte-identical in this docs-only fix pass | `Refs: TKT-327` (SHA at close-out) |
