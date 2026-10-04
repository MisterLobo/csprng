# Ticket: Commit-time enforcement gate for atomic, scope-disciplined commits

- **Type:** feature
- **Priority:** P5
- **Tags:** devops, process, architecture
- **Status:** open
- **Responsible agent:** devops-ci
- **Agents (lifecycle):** supervisor (author/cutter); devops-ci (pending, implementer); devops-qa (pending, QA + static gate); supervisor (closer) — 2026-10-05 devops-ci IMPLEMENTED: `scripts/gate-atomic-commit.mjs` (gate + `--self-test`, 17 cases green), `scripts/README.md` entry, and `.husky/pre-commit` wiring landed in two commits; SHAs in `## Verification` and the implementer's report. QA and close still pending; `Status` deliberately unchanged. — 2026-10-05 devops-ci FOLLOW-UP SLICE: wired the same gate into `.husky/commit-msg` so E1 is enforced and E4 has a channel (`--message "$1"`), in ONE commit. Its SHA is in the devops-ci report and belongs in the closer's `## Audit` row — a commit cannot state its own SHA, which is the same convention the implementing slice used (see the AC3 note). E1 verified enforced end-to-end; **E4 verified half-wired — the override reaches E1 but cannot waive E2/E3, because `.husky/pre-commit` has no message and refuses them first** (see the dated decision row and cases C4/E4b/E4c). Measured, disclosed, fix named, not worked around. `Status` still unchanged; QA and close still belong to their own owners. — 2026-10-05 devops-ci THIRD SLICE (defect fixed): the `Gate-Override:` waiver now reaches E2/E3 end-to-end. Added `--advisory` to `scripts/gate-atomic-commit.mjs` (report findings, exit 0; default unchanged and still fail-closed), pointed `.husky/pre-commit` at it, and rewrote that file's now-wrong comment block. 21 self-test cases green — the 17 existing cases are UNCHANGED, four added (`AC10`–`AC13`). Both live hooks re-verified in throwaway repos: **C4 now exits 0 and the commit LANDS**, C3/C5 still `exit 1` with `[E2]` named in the enforcing phase, and the same C4 fixture against the pre-change `pre-commit` body still exits 1 (case C4b, so the fix is shown against its own control). `.husky/commit-msg` verified and left byte-identical. Its SHA is in the devops-ci report and belongs in the closer's `## Audit`. `Status` still unchanged; `devops-qa`'s Audit row and the supervisor's close verdict remain theirs.
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **Parent:** [TKT-219](TKT-219-concurrent-atomic-commit-protocol.md)

## Goal

A pre-commit gate, `scripts/gate-atomic-commit.mjs`, that **mechanically refuses**
the commit shapes a concurrent agent tree makes dangerous — a batched commit
sweeping two unrelated scope roots, and a commit with no `Refs: TKT-NNN` footer —
while **never** blocking a legitimate path-scoped commit, and never being able to
wedge the shared repository if the gate itself fails.

## Background / context

`git config core.hooksPath` is `.husky/_`, so anything added to
`.husky/pre-commit` runs for **every lane in this repo**, including lanes that do
not know this ticket exists. That is the whole point — it is the only surface an
agent cannot skip by forgetting — and it is also the risk: this hook is a shared
resource, so its failure modes are repo-wide.

Facts established at filing:

- `git status --porcelain` returned **111 dirty paths, 0 staged**. A dirty tree
  is the normal concurrent state, so **dirt must never be a finding** or the gate
  wedges the repo permanently.
- The last 12 commits each already carry a `Refs: TKT-NNN` footer, so requiring
  one blocks nobody who is already complying.
- `.husky/pre-commit` currently runs exactly `npx --no -- lint-staged`, and
  `.lintstagedrc.mjs` runs `eslint --fix` + `prettier --write` per staged file.
  The gate runs **after** lint-staged so it sees post-format content.

The existing `scripts/gate-doc-integrity.mjs` is the precedent for the shape:
standalone Node ESM, no framework, explicit exit-code contract, tested by
injecting seams. Match that register.

## Scope

- In scope:
  - `scripts/gate-atomic-commit.mjs` — the gate.
  - `.husky/pre-commit` — append the gate invocation after `lint-staged`.
  - A self-test (`--self-test`) proving each finding blocks and each allowed
    shape passes, run entirely in throwaway temp git repos.
  - `scripts/README.md` — one entry for the new script, matching the existing
    entries' shape.
- Out of / non-goals:
  - `docs/**` and `AGENTS.md` — canonical text is TKT-219a; do not write it here.
  - `.opencode/agents/**` — TKT-219c.
  - Enforcing "assume concurrency" or "this is my slice" as machine judgements.
    These are prose-level duties (TKT-219a) and a heuristic that guesses them
    trains agents to reach for the override, which destroys the gate's value.
  - `git push` policy. Push stays forbidden outright; nothing here touches it.
  - Touching the working tree of this repo, or `git stash` / `git reset` /
    `git checkout` against it — this lane runs its tests in throwaway temp repos
    precisely so it never reaches into another lane's 111 dirty paths.
  - Adding a `--fix` flag or any write path, matching the doc-integrity gate's
    read-only precedent.

## The four enforced checks

Enforced (deterministic, fail-closed on finding):

- **E1 — traceability.** The commit body must contain a `Refs: TKT-NNN` footer.
- **E2 — atomicity.** The staged file set must resolve to a **single scope root**
  (e.g. all under one `apps/<app>/`, or all under `docs/adr/`, or all under
  `scripts/`). Two unrelated roots in one commit is the batch this ticket exists
  to stop.
- **E3 — blanket-add refusal.** Refuse a commit whose staged set is a superset of
  the whole tree's modifications while untracked/unrelated paths also exist — the
  `git add -A` shape. Must be expressed so that a normal path-scoped commit in
  the *same* dirty tree is unaffected.
- **E4 — override is explicit.** A documented, narrow override token in the commit
  body (the gate names it; e.g. a `Gate-Override:` line carrying a reason) permits
  E1/E2/E3 for genuinely cross-cutting commits, and every use is visible in
  `git log`.

Not enforced (reported to stderr, exit 0): the presence of other lanes' dirty
paths. The lane must **see** what it is about to sweep; its presence is not a
finding.

Failure posture: **fail-closed on findings, fail-open on internal error** — an
internal crash must exit 0 with a loud stderr banner and a non-zero-free path so a
bug in the gate cannot block the repository. A crash can never hide a finding,
because findings are only ever evaluated on a run that completes.

## Plan

1. Read `scripts/gate-doc-integrity.mjs` for the house style (exit-code contract,
   seam injection, reporting) and `.husky/pre-commit` for the wiring shape.
2. Implement `scripts/gate-atomic-commit.mjs` with `--help`, `--self-test`, and a
   default mode that reads the staged set and the commit message.
3. Implement `--self-test`: build throwaway git repos under `os.tmpdir()`, each
   with a minimal commit-msg bypass, and assert block/pass for E1, E2, E3, E4,
   the dirty-tree non-interference case, and the internal-error fail-open case.
   Every case prints a stable case id so AC1 can cite it.
4. Run the self-test; iterate until green. **Never** test against this repo's own
   index or working tree.
5. Wire `.husky/pre-commit`: keep `npx --no -- lint-staged`, then run the gate.
   Keep the hook fast and dependency-free — no `nx`, no lint, no network.
6. Commit the script + self-test first, then wire the hook as a **second,
   separate atomic commit** (so a wedged hook can be reverted on its own).
7. QA gate (owner: devops-qa): run every AC command verbatim, plus the hook-live
   check, and record in `## Audit`.
8. Lead close-out (owner: supervisor): tick ACs, inspect both SHAs' file lists for
   foreign paths, record verdict + SHAs, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-04 | Enforced set is exactly E1-E4; concurrency-assumption and slice-ownership are left to prose. | E1-E4 are decidable from the index and the message with no judgement call, so they cannot produce a false positive. "Is this your slice?" has no reliable machine answer in this repo (no ticket→file map exists), so any heuristic would guess — and a gate that guesses wrong teaches agents to disable it or to reflexively use the override. | An LLM-judged gate (non-deterministic, unauditable, and impossible to gate in CI); building a ticket→file ownership map first (real work, and it rots the moment a lane touches an unexpected file — a separate ticket). |
| 2026-10-04 | Fail-open on internal error, fail-closed on findings. | `core.hooksPath` makes this hook shared by every lane. A crash inside it blocks every commit in the repo, including lanes unrelated to this ticket — a gate bug would become a repo-wide outage. A crash cannot mask a finding, because findings are only produced by a run that completes, so fail-open costs nothing in detection power. | Fail-closed everywhere (a gate bug is a repo-wide outage); fail-open on findings (no enforcement at all). |
| 2026-10-04 | Scope-root cohesion uses a **generic root function** (first meaningful path segment, `apps/<app>` counting as one root), not a hand-listed per-ticket scope table. | A hand-listed table would need an entry per lane and would rot immediately; any lane not listed would be blocked or, worse, exempted by default. The generic rule scales to lanes this ticket has never heard of, which is the whole point in a repo where other lanes are added constantly. | Hand-maintained scope table (rots; nobody updates it; becomes a blanket exemption); nx project graph as the authority (couples commit-time to a task graph that may be cold or partially cached at commit time). |
| 2026-10-04 | The override token lives in the **commit message body**, so every use is greppable in `git log`. | An override that is invisible in history cannot be audited, and an unauditable override is how a gate dies. Making the reason part of the commit means a Supervisor can spot a lane that has stopped gating without any new tooling. | An env var (`ATOMIC_COMMIT_GATE_OVERRIDE=1`) — invisible in history, trivially left set in a shell profile, and it disables the gate for every later commit in that shell; a repo config file (state, drift, and it would need its own commit to change). |
| 2026-10-04 | The self-test runs in throwaway temp repos and never against this repo's index. | This repo has 111 dirty paths from live lanes. A test that ran `git` against the real index could mutate another lane's staged work — the gate would be the very hazard it prevents. `scripts/gate-pristine.sh` is the existing precedent for "never touch the caller's tree". | Testing against the real repo with a temporary index (still reads real staged content, and a bug in the harness could write it); manual verification by the lane (not an AC, not repeatable, not evidence). |
| 2026-10-04 | Two commits: script+self-test, then hook wiring. | The hook is repo-wide the moment it is wired. If wiring is wrong, the revert must be a single `git revert` of one self-contained commit with no test-infrastructure rollback entangled in it. | One commit (a bad hook forces reverting the self-test too, losing the evidence); wire the hook last but in the same commit (same coupling). |
| 2026-10-04 | No `--fix` flag and no write path, mirroring the doc-integrity gate. | A gate that rewrites the index or the message is a mutation hazard in a shared tree, and the doc-integrity gate already established that principle for this repo. Keep the surface read-only and boring. | `--fix` to auto-unbatch a commit (rewrites the index under other lanes' feet; also fabricates a scope judgement the gate said it cannot make). |
| 2026-10-05 | **MEASURED, and binding on the wiring: `pre-commit` CANNOT enforce E1 or E4.** git writes `.git/COMMIT_EDITMSG` in `prepare-commit-msg`, which runs AFTER `pre-commit`. In a throwaway repo holding `chore: first commit`, a `pre-commit` hook observed `chore: first commit` while the commit being created was `feat: second` / `Refs: TKT-002`. The file exists during `pre-commit`; it simply holds the PREVIOUS commit's message. | E1 (the `Refs:` footer) and E4 (the message-borne override token) are both message-borne, so neither is decidable in `pre-commit`. The gate therefore has NO default message source and reports E1/E4 as UNEVALUATED rather than answering from stale bytes — a gate that judged the previous commit's footer would be worse than no gate, because it would be confidently wrong. Case `AC9-NO-MESSAGE-UNEVALUATED` is the regression test for this. | Reading `.git/COMMIT_EDITMSG` by default (silently judges the last commit — the failure this row exists to prevent); moving E1 into a lint-staged/commitlint rule (cannot see the staged set, so E2/E3 would still need the hook and the override would still have nowhere to live); skipping the hook until a message-bearing hook is available (leaves the tree unprotected for no gain, since E2/E3 are decidable today). |
| 2026-10-05 | Follow-up required, outside this slice's file scope: **wire the same script into `.husky/commit-msg`** as `node scripts/gate-atomic-commit.mjs --message "$1"`. `.husky/commit-msg` is on TKT-219b's do-not-touch list, so this lane did not edit it. | It is the one-line change that makes E1 real and gives E4 a home. Without it the gate is un-waivable on E2/E3 during the pre-commit phase: a legitimately cross-cutting commit would have to reach for `--no-verify`, which leaves no trace in history and is the exact failure mode E4 was designed to eliminate. Raised to the Supervisor for dispatch. | Adding the line unilaterally (the slice's file list is explicit, and another lane's hook file is not mine to edit); a repo config file as the waiver channel (invisible in history and sticky — rejected by the 2026-10-04 override decision above); an env var (same objection). |
| 2026-10-05 | Scope roots: generic function plus a three-entry COMPANION set — `TOP` (repo-root files), `docs/tickets`, `docs/sessions`. | Measured over the last 60 commits: with companions excluded, 59 pass and 1 is refused (`07abb540`, which genuinely spanned `.prettierignore` + `AGENTS.md` + `docs/house-rules.md` + `scripts/gate-doc-integrity.mjs`). Without companions, 3 are refused and two of them are `apps/core/internal/*.go` + `docs/tickets/TKT-141-*.md` — the ticket-first workflow AGENTS.md mandates, where a ticket update IS part of the same logical change. Refusing that shape would have taught every lane to bypass the gate on day one. A blanket `git add -A` of the tree dirty at filing resolves to 19 real roots and is still refused, so the tolerance costs nothing against the actual hazard. | A flat "≤1 root" rule (refuses the mandated code-plus-ticket shape — measured, 2/60 false positives); exempting `docs/tickets` alone and not `docs/sessions` (arbitrary asymmetry — the session log is bound by the same append-only rule); a per-lane scope table (rots; every unlisted lane is blocked wrongly or exempted silently). |
| 2026-10-05 | E3's threshold is three conjuncts and no numeric threshold at all: `unstagedTracked == 0` AND `untracked > 0` AND `scopeRoots(staged).length > 1`. | Each conjunct is the answer to a specific cry-wolf shape. (1) A path-scoped add leaves other lanes' edits in the working tree, so `unstagedTracked > 0` and E3 cannot fire — this is what makes AC5 pass in a 10-dirty-path fixture and is why it will pass on today's 111+-dirty-path tree. (2) With no untracked residue there is nothing to have swept past, so the sweep is the whole tree and raising a finding trains agents to add files. (3) Without the breadth conjunct, a one-file commit into a tree whose only dirt is untracked files would be refused. Case `AC5-E3-NARROW-SWEEP-PASS` is a total sweep with one scope root and it PASSES; `AC5-E3-RESIDUE-PRESENT-PASS` is two roots with tracked residue and E3 is correctly withheld while E2 fires. | A count threshold such as "staged ≥ N" (N is arbitrary, and it cannot tell a 38-file `docs/tickets` sweep from a genuine 38-file slice); "any unstaged modification ⇒ clean" (indistinguishable from a lane that staged its whole slice); refusing E3 outright (then a narrow total sweep in one scope root passes — the case E3 exists for). |
| 2026-10-05 | Override token spelled `Gate-Override: <reason>`, and a bare token with no reason is NOT an override. | The reason is the audit trail: a token whose text is the whole record says nothing to a Supervisor scanning `git log --grep=Gate-Override`. Requiring a non-space argument after the colon keeps the narrowness the ticket asked for, and `AC7-E4-BARE-REASON-BLOCKED` proves the bare form does not waive E2. | Accepting a bare `Gate-Override:` (it becomes a habit with no record of why); a token that must match the ticket number as well (adds ceremony to a case where the whole point is that there is no single ticket). |
| 2026-10-05 | Fail-open is proven with an env-triggered fault seam, not asserted in prose. | `CSPRNG_GATE_FAULT=collect\|evaluate` throws at the two points where a run can abort, and both sit before any finding exists. `AC6-FAULT-COLLECT-FAIL-OPEN` and `AC6-FAULT-EVALUATE-FAIL-OPEN` each assert three things: the faulted run exits 0, the loud banner is on stderr, and NO finding line was emitted — while the same fixture without the fault exits 1. That is the "a crash can never mask a finding" claim made falsifiable. The self-test also runs OUTSIDE the fail-open handler, so a broken self-test cannot report green by exiting 0. | Documenting the posture without a seam (an untested fail-open path is an assumption, and this is the path that decides whether a gate bug can wedge the repo); a try/catch that logs and rethrows (that is fail-CLOSED, which the 2026-10-04 posture row rejected). |
| 2026-10-05 | `scripts/README.md` lands in the FIRST commit, with the gate script, not with the hook wiring. | Deviation from the planned two-commit split, recorded deliberately. The wiring commit stages `.husky/pre-commit` (root `.husky`) plus `scripts/README.md` (root `scripts`) — two scope roots, so the gate would refuse the commit that installs it, and since `pre-commit` has no message the override token is not available there either. The only bypass left would be `--no-verify`, which leaves no trace in history and is precisely what E4 exists to replace. Putting the README entry in commit 1 makes commit 2 a single scope root, so every commit this lane lands passes the gate it ships, with no bypass anywhere. Reverting the wiring is still a single `git revert` of commit 2 (plus commit 1's README entry, which describes the script that still exists). | Following the planned split and using `--no-verify` on the wiring commit (the gate's own author bypassing its own gate, on the one commit a reviewer will scrutinise most); adding `.husky` to COMPANION_ROOTS (a table entry written to fit my own commit — the exact rot the generic-root decision forbids); landing the hook wiring in a third commit purely to dodge the finding (chore-shopping the atomicity rule the gate exists to enforce). |
| 2026-10-05 | The self-test creates fixture content through git plumbing (`hash-object` + `update-index` + `checkout-index`), never a write API. | AC8 requires `rg -n 'writeFile\|appendFile\|createWriteStream\|fetch\(...'` on this file to exit 1, and the self-test has to create files to have anything to test. Routing content through the index also makes the fixtures honest: the index is exactly what the gate reads, so a fixture cannot accidentally differ from the state the gate will see. `scripts/gate-pristine.sh` is the same "never touch the caller's tree" principle, and every self-test `git` call is guarded to a temp-dir root so the isolation is enforced at the call site rather than merely intended. | Creating fixtures with a write API (fails AC8 outright); running the self-test against this repo with a temporary index (still reads real staged content, and a harness bug could mutate another lane's staged work). |
| 2026-10-05 | `commit-msg` order: **the gate FIRST, then commitlint.** (devops-ci, follow-up slice closing the row above.) | Two measurements decide it, both pasted in `## Verification`. (1) `.husky/_/h` runs the hook body under `sh -e` — asserted, not assumed: a fixture hook body of `false; echo SECOND_RAN` refuses the commit and never reaches line 2. So **at most one of the two checks ever speaks**, and the order decides *which* error a lane sees and nothing else. (2) commitlint 21.2.3's `--edit` does **not** write `$1` — byte-identical after a pass and after a fail — so this is not a file-integrity question and there is no "commitlint mangles the message" hazard to design around. Given (1) and (2), the deciding factor is **availability**: measured, an unresolvable `npx --no -- commitlint` exits non-zero and `sh -e` then aborts the hook. `commit-msg` is the only enforcement of E1/E4 that exists anywhere, so commitlint-first would make the repo's traceability rule contingent on every lane's `node_modules` being installed — in a repo whose hooks are shared by every concurrent lane at whatever toolchain state their worktree has. Gate-first removes that contingency. It costs nothing on the other side: commitlint still runs and still blocks whenever the gate passes, and is skipped only for a message already being sent back for a mandatory house-rule fix. Secondary: E1/E4 are new to every lane, while commitlint's errors are pre-existing and already known, so the unfamiliar check should speak first. | commitlint first, on the "fix the syntax, then the policy" instinct — rejected on the availability measurement above: it makes E1 contingent on a devDependency. Merging the two into one command so ordering cannot matter — rejected: it puts a third-party dependency inside a hook whose entire failure posture is "fail open, loudly", and it is a change to a file outside this slice. Leaving the gate at the end with no comment — rejected: the reason the two phases differ is non-obvious, and the next lane to open this file would plausibly "tidy" the ordering away. (Also, deliberately and cosmetically: the commitlint line's `$1` is now quoted; it was not. The expansion is a single path in practice, so this changes no behaviour — it is just the safe form, applied while the line was being moved.) |
| 2026-10-05 | **E2/E3 do not double-fire, so no scoping flag is added.** (devops-ci, same slice.) | Structural: the gate's verdict is a pure function of `(staged, unstagedTracked, untracked, message)`. E2 reads only `staged`; E3 reads `unstagedTracked`, `untracked` and `staged`. If those reads return the same bytes in both phases the verdict is *identical*, and a pre-commit finding aborts the commit, so `commit-msg` never runs to repeat it. Measured: on a conforming commit through both live hooks, **zero** `[E2]`/`[E3]` lines, and both phases print `PASS`. The only way to diverge is for the tree to change in the window between the phases, and that was measured too (case P3): a `prepare-commit-msg` hook that stages a second root made pre-commit `PASS` and `commit-msg` report `[E2]` and `[E3]` — **one occurrence each, in one phase**. That is not a repeat of something the lane already saw; it is the first and only sighting, and it concerns the tree at the instant the commit is written. The pre-wiring baseline for the same fixture committed cleanly (`exit 0`, HEAD advanced), so the second-phase run is a catch, not noise. **The gate has no scoping flag to use anyway** — `parseArgs` accepts only `--message`, `--cwd`, `--quiet`, `--self-test`, `--help`. Adding one was considered and rejected as *not* a small, clearly-correct change: the divergence window is precisely where a real finding can appear (P3), so scoping the second phase to E1/E4 would deliberately punch a hole at write time, and it would mean new code plus a new self-test case plus `--help` text in a file that other roles are QA-ing and closing under this same ticket right now. Accepted cost: the `note [DIRTY]` advisory prints twice per commit, once per phase. **Not** silenced with `--quiet`, because `--quiet` also silences `note [OVERRIDE]`, which is the audit echo of the waiver reason — the waiver trail is worth more than the repeat. Splitting the advisory classes is a change to the gate, not to this hook; recorded as a follow-up candidate below. | A `--only E1,E4` / `--checks` flag (creates a phase-dependent hole exactly where P3 shows findings appear; new gate surface under an open ticket); suppressing the duplicate `DIRTY` note by shell-filtering stderr in the hook (filtering stderr of the very command whose findings must never be filtered is a bad habit to leave in a shared hook); accepting the duplicate and saying nothing (it is a per-commit cost every lane pays, so it gets recorded). |
| 2026-10-05 | `git commit --fixup=<sha>` / `--squash=<sha>` are **newly blocked** by this wiring, deliberately accepted. | Measured on the pre-wiring hook, `--fixup` exits **0** — commitlint does not refuse a machine-generated `fixup! <sha>` message. After this wiring the same command exits **1** with `[E1]`, because a generated message carries no `Refs:` footer. That is a newly-blocked flow and it is recorded rather than smoothed over. Accepted because `rg -- '--fixup\|--squash\|autosquash\|fixup!'` over the repo returns **no matches** — nothing here uses it; the blocked shape is a convenience, not a legitimate commit; the gate's own refusal prints the exact required footer *and* the override token, so the remedy is self-evident; and `git rebase --autosquash` does not run `commit-msg` hooks at all, so only the creation step is affected. | Special-casing a `fixup!` / `squash!` message prefix in the hook so the flow keeps working — rejected: it makes E1 bypassable by typing a prefix, i.e. it punches a hole in the very check this slice exists to make real, in exchange for a flow nobody in this repo uses. Silently leaving it unmentioned — rejected: a newly-blocked commit shape discovered later by another lane reads as "the gate broke my workflow". |
| 2026-10-05 | **E4 is half-wired: the override now reaches E1, and still cannot waive E2/E3 end-to-end. Measured, disclosed, NOT fixed in this slice.** | The whole point of E4 was to give a genuinely cross-cutting commit an auditable alternative to `--no-verify`, and that case is an **E2** case. It still does not work. Measured (case C4/E4b): a two-scope-root staged set carrying `Gate-Override: <reason>` exits **1**, refused by `husky - pre-commit script failed (code 1)`, with **zero** occurrences of `husky - commit-msg` — pre-commit is the fail-closed enforcer of E2/E3, it has no message, so it cannot see the override, and it aborts the commit before the message phase ever runs. The override logic itself is fine: the *identical* staged set and message run through the gate **with** `--message` exits **0** with `note [OVERRIDE] … E1, E2 and E3 waived` (case E4c), and the same staged set without a message exits **1** with `[E2]` and `[E3]`. And the override does reach E1 today: one scope root, no `Refs:` footer, `Gate-Override:` present → **exit 0**, landed, `note [OVERRIDE]` echoed (case E4a). So the defect is purely one of *phase*, not of logic. **It cannot be fixed within this slice's file scope**, and both available fixes are worse than the disclosure: (a) stop `.husky/pre-commit` failing closed on E2/E3 — that file is explicitly out of scope here, and it would leave E2/E3 unenforced for the whole window between the phases, which P3 shows is exactly the window where a second root can appear; (b) teach the gate to withhold E2/E3 when no message is supplied — that is a change to `scripts/gate-atomic-commit.mjs`, which is out of scope, and it would **break asserted case `AC9-NO-MESSAGE-UNEVALUATED`**, whose whole content is that a pre-commit run enforces E2 with no message. Recorded as the top follow-up rather than worked around. | Shipping the wiring and describing E4 as "done" (it is not; only its E1 half is); weakening the gate's no-message E2/E3 so the override can reach them (silently deletes enforcement that an asserted self-test case depends on); moving E2/E3 enforcement wholesale into `commit-msg` on my own authority (`.husky/pre-commit` is not this slice's file, and pre-commit is the last checkpoint before anything is written — weakening it is a decision for the ticket's owner, not for a follow-up lane). |
| 2026-10-05 | **The fail-closed binding point for E2/E3 moves to `commit-msg`, and `.husky/pre-commit` passes a new `--advisory` flag: same findings, same text, exit 0.** (devops-ci, third slice. Discharges the "recorded as the top follow-up rather than worked around" half of the E4-half-wired row above; that row's measurement and disclosure stand.) | A phase that cannot see the waiver must not be the phase that refuses. `pre-commit` has no message, so when it refused E2/E3 the refusal was **unrecoverable**: a non-zero exit aborts the commit, `commit-msg` never runs, `Gate-Override:` is never read, and the only remaining escape was `--no-verify` — which skips every hook, commitlint included, and leaves no machine record. A gate whose sole escape hatch is skipping the hooks is not enforcing anything; the waiver E4 was built to provide was unreachable exactly where it was needed, since a legitimate cross-cutting commit IS an E2 case. Judging E2/E3 where the waiver is visible is therefore strictly stronger than judging them early: it converts an unresolvable block into a documented, greppable exception. Early feedback is still worth having, so `pre-commit` keeps running the gate and still PRINTS every finding — it just does not get the last word. **Nothing is at stake in the window between the phases**: both hooks abort before the commit object is created, and this gate is read-only — it never writes the index, the tree, HEAD or any ref — so the move trades no safety for reach. | (1) **Keep `pre-commit` fail-closed and tell lanes to use `--no-verify`** — rejected: that is the defect restated as policy. It leaves the only escape as "skip every hook", bypasses commitlint too, and produces a history in which cross-cutting commits are indistinguishable from careless ones; E4 would remain decorative. (2) Keep BOTH phases fail-closed and widen the override so a pre-commit run could somehow see the message — rejected: impossible by measurement (COMMIT_EDITMSG holds the PREVIOUS commit's message during `pre-commit`, the 2026-10-05 E1/E4 row), and the only ways to "see" it are to judge stale bytes or to read the message before the editor has produced it. (3) Stop running the gate in `pre-commit` at all — rejected: throws away the earliest possible warning, and a lane batching two areas would first hear about it at write time. (4) Teach `commit-msg` to ignore E2/E3 — rejected: that deletes the only enforcement of atomicity entirely. (5) Have the advisory phase print a warning and keep `commit-msg` silent about E2/E3 when `pre-commit` already flagged them — rejected: two sources of truth for one verdict, and the waiver is visible only in the message phase. |
| 2026-10-05 | The flag is spelled **`--advisory`**, and the DEFAULT (no flag) is unchanged and still fail-closed. | The default is what `commit-msg` and every ad-hoc/bare invocation use, so leaving it fail-closed means the change is confined to one line of one hook file and nothing else in the repo can be affected by it. It also makes the new behaviour *testable by contrast*: case `AC10-ADVISORY-REPORTS-NOT-BLOCKS` asserts exit 1 + `BLOCKED (exit 1)` on the default and exit 0 + the same `[E2]` on `--advisory` **on one fixture**, so the flag is proven to be the only variable. `--advisory` reads as a phase, not a weakening: it says the run is reporting into a later decision, whereas a name like `--no-fail` or `--force` would say "skip the gate". | `--phase=pre-commit` (couples the gate's CLI to one repo's hook topology, and a value the gate cannot otherwise honour — it is not told which phase it is in, only what it was given); `--warn` (reads as a severity level and leaves open whether the exit code changes); `--report-only` (accurate but hides that the findings are still full findings, still counted, still printed verbatim); making `--advisory` the default (rejected: it silently removes fail-closed enforcement from every caller including `commit-msg`, and would make the existing 17 cases lie). |
| 2026-10-05 | `--advisory` changes ONLY the exit code and the framing lines. The check table, every `[E1]`/`[E2]`/`[E3]` body, the `TOTALS FINDING=n` line and the waived/remedy text are emitted identically in both modes. | An advisory run that printed less would be a downgrade: a lane would see a redacted finding in one phase and the real one in the other, and could not tell whether the two disagreed. Identical content means the two phases are directly comparable in a transcript, and it keeps the extraction grep (`\[E2\]`, `[OVERRIDE]`) meaningful in either phase. Only three claims differ, because only three claims are about what happens next: the banner (`BLOCKED (exit 1)` → `ADVISORY (--advisory)`), the verdict line (`VERDICT: FAIL` → `VERDICT: ADVISORY`), and the remedy tail (which names `commit-msg` instead of `--no-verify`). A fourth difference is the `This run WAS given a message…` tail, which replaces the `NEEDS A MESSAGE?` tail whenever a message was actually supplied — the old tail told a message-bearing run that it had no message, which was wrong. | Suppressing the finding text under `--advisory` (rejected: hides the very information the phase exists to deliver); a separate `findingReport()` per mode with hand-copied text (rejected: two copies drift, and a divergence would be invisible until a grep missed something). |
| 2026-10-05 | **No existing self-test case changed.** Four were added: `AC10-ADVISORY-REPORTS-NOT-BLOCKS`, `AC11-ADVISORY-BOTH-HOOKS-OVERRIDE-LANDS`, `AC12-ADVISORY-BOTH-HOOKS-NO-OVERRIDE-BLOCKS`, `AC13-HELP-NAMES-ADVISORY-FLAG`. 17 → 21, all green, zero assertion edits. | `AC9-NO-MESSAGE-UNEVALUATED` asserts that a no-message run "still enforces E2" — i.e. exit 1 with `[E2]`. Its content is a statement about the gate's DEFAULT mode, which this design does not touch, so editing it would have been a silent lie: the case would keep passing while testing something other than what its id claims. Instead the contrast is made explicit and additive. `AC11`/`AC12` are new **two-phase end-to-end** cases (`fxHooksLive`) that install both real hooks — `pre-commit` with `--advisory`, `commit-msg` with `--message "$1"` — and they are the pair that bounds the change: `AC11` proves the waiver lands a two-root commit, `AC12` proves the *same* fixture with no waiver is still refused by `commit-msg`. `AC12` asserts on `ADVISORY` AND `BLOCKED (exit 1)` in the same output, so it cannot pass either by the advisory phase blocking (it cannot) or by the enforcing phase never running (it must). | Weakening `AC9` to "reports E2" instead of "enforces E2" (rejected: silently edits an assertion to match a design change, and erases the regression test for the default); renaming `AC9` (rejected: ids are cited by ACs and must be stable); asserting the fix only through the ticket-level /tmp harness and not in `--self-test` (rejected: the harness is throwaway evidence, while `--self-test` is the repeatable gate every future run executes). |
| 2026-10-05 | The `AC4-HOOK-E2-BLOCK-END2END` fixture keeps installing the **fail-closed** single-hook body, and its helper's comment now says why. | After this change `pre-commit` is advisory, so that case's hook body is no longer a copy of the live `pre-commit` line. It is still a valid and necessary case: it exercises the gate's DEFAULT mode through a real `git commit`, which is what `commit-msg` and every bare invocation do. Rewriting it to pass `--advisory` would have deleted the only end-to-end coverage of the fail-closed default and broken an existing case's assertion, for no gain — `AC12` is the new coverage of the live two-phase shape. The alternative (retiring the case) is worse. | Pointing `AC4-HOOK-E2-BLOCK-END2END` at `--advisory` and adding a new fail-closed case (rejected: churns a cited case id to no purpose); deleting it as superseded (rejected: loses default-mode end-to-end coverage, which is the mode every non-hook caller uses). |
| 2026-10-05 | The stale sentence "Until the commit-msg wiring lands, a genuinely cross-cutting commit must either wait for that wiring or [use `--no-verify`]" was corrected in the gate's no-message remedy tail. | That wiring landed in `453f5d66`, so the sentence was false on arrival and told lanes to `--no-verify` — the exact escape the change removes. The tail is now branch-specific: a message-bearing refusal says the shape needs a waiver; a `--advisory` run is told the finding is enforced in `commit-msg` and is explicitly warned off `--no-verify`; a fail-closed no-message run keeps the `--no-verify` advice, because in that configuration it is still factually the only escape and pretending otherwise would strand the lane. Correcting prose in a file this slice is already restructuring is not a separate change; leaving a false statement in place while rewriting the lines around it would be. | Leaving it and filing a follow-up (rejected: one stale sentence, in a block being rewritten anyway, and it points at `--no-verify`); deleting the `--no-verify` advice from the fail-closed no-message branch entirely (rejected: it is still true there, and an unresolvable block needs an honest exit). |
## Acceptance criteria

- [x] **AC1.** The gate runs and self-tests green. Pass bar:
      `node scripts/gate-atomic-commit.mjs --self-test` exits 0 and its stdout
      contains a blocked-case id for E1, E2 and E3 — paste the full output.
- [x] **AC2.** `--help` works. Pass bar:
      `node scripts/gate-atomic-commit.mjs --help` exits 0 and prints usage that
      names every enforced check and the override token — paste the output.
- [x] **AC3.** The hook is live for every lane. Pass bar:
      `git config core.hooksPath` prints `.husky/_`, and
      `rg -n 'gate-atomic-commit' .husky/pre-commit` exits 0 — paste both.
      _(Ticked by the 2026-10-05 devops-ci follow-up slice; evidence below. Note
      that this AC also holds for the SECOND hook: `rg -n 'gate-atomic-commit'
      .husky/commit-msg` exits 0, which is what makes E1 enforceable at all.)_
- [x] **AC4.** A batched commit is refused. Pass bar: inside a throwaway temp repo
      created by the self-test, a commit whose staged set spans two unrelated
      scope roots exits non-zero and its stderr names both roots — paste the
      output (this is AC1's E2 case; cite the case id).
- [x] **AC5.** A legitimate path-scoped commit in a **dirty** tree is allowed.
      Pass bar: the self-test's dirty-tree case exits 0 — paste the case id and
      its result. This is the anti-wedge AC; if it cannot be made to pass, the
      gate is not shippable and the finding goes back to TKT-219.
- [x] **AC6.** Internal error fails open, loudly. Pass bar: the self-test's fault
      case exits 0 and its stderr contains the loud banner — paste the output.
- [x] **AC7.** Fast enough to sit in every commit. Pass bar:
      `time node scripts/gate-atomic-commit.mjs --help` reports well under 2
      seconds on this repo's 111-dirty-path tree — paste the timing.
- [x] **AC8.** The gate writes nothing and reaches no network. Pass bar: `rg -n
      'writeFile|appendFile|createWriteStream|fetch\(|https?://' scripts/gate-atomic-commit.mjs`
      exits 1 (no match), and the file imports only `node:` builtins plus
      `child_process` — paste both outputs.
- [x] **AC9.** `scripts/README.md` documents it. Pass bar:
      `rg -n 'gate-atomic-commit' scripts/README.md` exits 0 — paste the output.
- [x] **AC10.** Doc-integrity gate green. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.
- [x] **AC11.** *(added 2026-10-05 by the devops-ci third slice, which fixed the
      C4 defect; the closer and QA should treat it as binding.)* The
      `Gate-Override:` waiver reaches E2/E3 **end-to-end through both live
      hooks**, and the default stays fail-closed. Pass bar: self-test case
      `AC11-ADVISORY-BOTH-HOOKS-OVERRIDE-LANDS` and
      `AC12-ADVISORY-BOTH-HOOKS-NO-OVERRIDE-BLOCKS` both pass, and
      `node scripts/gate-atomic-commit.mjs --self-test` reports
      `cases=21 passed=21 failed=0` — paste the totals line. The second case is
      not optional: without it, AC11 would also be satisfied by a gate that had
      stopped enforcing E2/E3 anywhere.

## Verification

All commands run from the repository root on 2026-10-05 by devops-ci, the
implementer. `git status --porcelain` reported 126 dirty paths with 0 staged
when this section was written (111 at filing; the count moves because other
lanes work concurrently — that movement is the premise, and it is also why the
gate reports dirt instead of refusing it).

### AC1 — self-test green (exit 0, stable ids for E1/E2/E3)

```
$ node scripts/gate-atomic-commit.mjs --self-test
atomic-commit gate — self-test
  17 cases, each in a throwaway repo under /tmp
  This repository's index, working tree, HEAD and refs are never touched:
  every git invocation is guarded to a fixture root, and every fixture is
  removed when the run ends.

  PASS  AC1-E1-BLOCK                       exit=1 finding=E1
  PASS  AC1-E2-BLOCK                       exit=1 finding=E2 roots=scripts|apps/web
  PASS  AC1-E3-BLOCK                       exit=1 finding=E3 untracked-residue=1
  PASS  AC1-E4-OVERRIDE-PASS               exit=0 override="Gate-Override:" waived=E1|E2|E3
  PASS  AC2-HELP-NAMES-CHECKS              exit=0 names=E1|E2|E3|E4 token="Gate-Override:"
  PASS  AC3-SINGLE-ROOT-PASS               exit=0 staged=12 scope-roots=1
  PASS  AC3-COMPANION-PASS                 exit=0 roots=TOP+docs/tickets+docs/sessions+apps/core (1 real)
  PASS  AC4-HOOK-E2-BLOCK-END2END          git-commit-exit=1 finding=E2 HEAD-unchanged=1
  PASS  AC4-HOOK-COMPANION-PASS-END2END    git-commit-exit=0 HEAD=2
  PASS  AC5-DIRTY-TREE-PASS                exit=0 dirty=10 reported-not-blocking
  PASS  AC5-E3-NARROW-SWEEP-PASS           exit=0 conjunct-3 (scope roots > 1) withheld, dirt reported
  PASS  AC5-E3-RESIDUE-PRESENT-PASS        exit=1 finding=E2 only; E3 correctly withheld
  PASS  AC6-FAULT-COLLECT-FAIL-OPEN        exit=0 banner=yes findings-emitted=0 (same fixture: exit 1 clean)
  PASS  AC6-FAULT-EVALUATE-FAIL-OPEN       exit=0 banner=yes findings-emitted=0 (same fixture: exit 1 clean)
  PASS  AC7-E4-BARE-REASON-BLOCKED         exit=1 bare token refused; E2 stands
  PASS  AC8-NO-STAGED-PASS                 exit=0 no-commit-to-judge
  PASS  AC9-NO-MESSAGE-UNEVALUATED         exit=1 finding=E2; E1+E4 reported unevaluated, not guessed

TOTALS  cases=17  passed=17  failed=0  fixtures-removed=16  1823ms
VERDICT: PASS — every blocked case blocked, every allowed shape passed, and no fixture outlived the run.
EXIT=0
```

The three cases AC1 names: `AC1-E1-BLOCK`, `AC1-E2-BLOCK`, `AC1-E3-BLOCK`.
Isolation is structural, not a promise: every git invocation in the self-test
goes through one guarded helper that throws unless the working directory is
inside the OS temp dir, and fixtures are removed at the end of the run
(`fixtures-removed=16` — the seventeenth case runs `--help` against the repo
and creates no fixture).

### AC2 — `--help` names every check and the override token

```
$ node scripts/gate-atomic-commit.mjs --help
gate-atomic-commit.mjs — READ-ONLY atomic-commit gate (TKT-219b).

USAGE:
  node scripts/gate-atomic-commit.mjs [--message <path>] [--cwd <dir>] [--quiet]
  node scripts/gate-atomic-commit.mjs --self-test
  node scripts/gate-atomic-commit.mjs --help

WHAT IT ENFORCES (fail-CLOSED on a finding, exit 1):
  E1 traceability  the message body carries a `Refs: TKT-NNN` footer.
  E2 atomicity     the staged set resolves to ONE scope root. Generic
                   root function: repo-root files are one root,
                   apps/<app> is one root, docs/<section> is one root,
                   otherwise the first path segment. Repo-root files and
                   docs/tickets + docs/sessions are COMPANION roots and
                   do not count as a second one. No per-lane table.
  E3 blanket-add   the staged set swept every tracked modification in
                   the tree while unrelated untracked paths exist — the
                   `git add -A` / `git commit -a` shape. Never fires on a
                   path-scoped commit in a dirty tree.

WHAT IT REPORTS BUT NEVER BLOCKS ON:
  other lanes' dirty paths. They are this repo's normal concurrent state
  (over a hundred whenever a second lane is active), so blocking on dirt
  would wedge it permanently. They are printed so the committing lane SEES
  what it is not sweeping.

OVERRIDE (E4) — exact spelling, carried in the commit message BODY:
      Gate-Override: <reason>
  It waives E1, E2 and E3 for a genuinely cross-cutting commit, and every
  use is greppable: `git log --grep=Gate-Override`. The reason is the
  audit trail, so a bare token with no reason is NOT an override. There
  is deliberately no env var and no repo config file: both are invisible
  in history, and both disable the gate for every later commit.

OPTIONS:
  --message <path>  The commit-message file. Supplies E1 and E4. A hook
                    that receives it as $1 (commit-msg,
                    prepare-commit-msg) passes `--message "$1"`. There
                    is NO default, on purpose: git writes COMMIT_EDITMSG
                    in prepare-commit-msg, which runs after pre-commit,
                    so during a pre-commit hook that file holds the
                    PREVIOUS commit's message. Reading it would judge E1
                    against the last commit. Without --message, E1 and E4
                    are reported UNEVALUATED and E2/E3 still enforce.
  --cwd <dir>       Repository to judge. Default: the current directory.
  --quiet           Suppress the advisories. Findings and the verdict are
                    printed either way.
  --self-test       Run the built-in cases in throwaway repos under the OS
                    temp dir. Never touches this repository's index,
                    working tree, HEAD or any ref.
  --help, -h        This text, exit 0.

TEST-ONLY SEAM (the same shape as `gate-pristine.sh --gate <cmd>`; the
hook never sets it):
  CSPRNG_GATE_FAULT=collect    abort before any check runs
  CSPRNG_GATE_FAULT=evaluate   abort after the state is read, before any
                               finding is produced
  Both print the fail-open banner and exit 0. They exist so the fail-open
  posture is demonstrated rather than asserted.

EXIT:
  0  no finding — or the gate failed internally, which is also 0 on
     purpose: `core.hooksPath` makes this a shared resource, so a gate bug
     must not be able to block the repository.
  1  at least one finding
  2  usage error

The gate never writes, never modifies the index or any ref, and reaches no
network. Imports are `node:` builtins plus `node:child_process` for git.
EXIT=0
```

### AC3 — the hook is live for every lane

`git config core.hooksPath` returns `.husky/_` (unchanged by this slice — it
is the pre-existing configuration that makes the hook repo-wide), and
`.husky/pre-commit` gains the gate invocation in the SECOND commit recorded
in `## Audit`. That command could not be pasted into this section at the time
it was written, because the ticket file itself is committed in the FIRST
commit — before the hook exists. The evidence for AC3 is therefore the wiring
commit SHA and its file list, recorded in `## Audit` and in the implementer's
report, not a paste here. Left unticked rather than ticked without evidence.

### AC4 — a batched commit is refused, naming both roots

Case `AC1-E2-BLOCK` — a staged set of `scripts/gate.mjs` +
`apps/web/page.tsx`, asserted `exit === 1` and asserted that stderr names
both `scripts` and `apps/web`. The gate's own output for that shape:

```
atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
the working tree and HEAD are exactly as you left them.

  check  name                           needs    verdict
  -----  -----------------------------  -------  -------
  E1     traceability (Refs: TKT-NNN)   message  ok
  E2     atomicity (single scope root)  index    FINDING
  E3     blanket-add refusal            index    ok
  E4     override (waives E1/E2/E3)     message  n/a

  [E2] the staged set spans 2 scope roots: apps/web · scripts
       All 2 staged path(s): apps/web/b.tsx, scripts/a.mjs
       One commit carries ONE logical change, so it resolves to one scope root. Companion roots (repo-root files, docs/tickets, docs/sessions) ride along with one root and do not count.

TOTALS  FINDING=1
VERDICT: FAIL — 1 finding(s) on a staged set of 2 path(s) across 2 scope root(s): apps/web · scripts
```

`AC4-HOOK-E2-BLOCK-END2END` is the same shape through a real `git commit` in a
fixture whose `pre-commit` hook body is the gate invocation verbatim: the
commit exits 1, stderr names E2 and both roots, and `HEAD` does not move
(`HEAD-unchanged=1`). `AC4-HOOK-COMPANION-PASS-END2END` is the control on the
same harness: `git-commit-exit=0`, `HEAD=2`.

### AC5 — a legitimate path-scoped commit in a dirty tree is allowed

Case `AC5-DIRTY-TREE-PASS`: the fixture holds 6 tracked files that another
lane has already committed and then modified in the working tree, plus 4
brand-new untracked files — 10 foreign paths — while my staged set is
`apps/core/handler.go` plus `docs/tickets/TKT-002-my-slice.md`, one scope
root plus its ticket record. Asserted `exit === 0`, asserted the dirt count
is reported, and asserted a foreign untracked path is named in the report.
Result `exit=0 dirty=10 reported-not-blocking`.

```
note [DIRTY] 10 path(s) in the tree are NOT in this commit and are NOT a finding — other lanes are working in it.
         - apps/web/other-0.ts (modified, not staged)
         ...
         - docs/tickets/TKT-900-other-lane.md (untracked)
atomic-commit gate — PASS  staged=2  roots=apps/core|docs/tickets  dirty=10 (reported, not a finding)
```

Two further anti-cry-wolf cases, both green:
`AC5-E3-NARROW-SWEEP-PASS` (a total sweep — every tracked modification staged
— with unrelated untracked residue but ONE scope root: `exit=0`, E3 correctly
withheld, which is the conjunct that stops E3 firing on the simplest possible
commit) and `AC5-E3-RESIDUE-PRESENT-PASS` (two scope roots staged while
another lane still has an unstaged tracked edit: `exit=1` on E2 with E3
correctly withheld).

### AC6 — internal error fails open, loudly

Cases `AC6-FAULT-COLLECT-FAIL-OPEN` and `AC6-FAULT-EVALUATE-FAIL-OPEN`. Each
asserts four things on a fixture that IS a finding: the faulted run exits 0,
the banner is on stderr, no `[E1]`/`[E2]` line was emitted by the aborted run,
and the same fixture without the fault exits 1. Banner:

```
================================================================
ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)
================================================================
  injected fault at seam 'collect' (CSPRNG_GATE_FAULT)
  The commit is ALLOWED. Deliberate: core.hooksPath makes this hook
  shared by every lane, so a bug in the gate must not be able to block
  the repository. Nothing was written; the index and HEAD are
  untouched.
  This is a BUG in scripts/gate-atomic-commit.mjs. Report it against
  TKT-219b with the commit you were making.
================================================================
```

Observed stderr for `CSPRNG_GATE_FAULT=collect` on the E2 fixture, with the
clean run of the same fixture for contrast:

```
$ node scripts/gate-atomic-commit.mjs --cwd <fixture> --message <fixture>/.git/COMMIT_EDITMSG
atomic-commit gate — BLOCKED (exit 1) ...
VERDICT: FAIL — 1 finding(s) ...          # exit 1, [E2] present

$ CSPRNG_GATE_FAULT=collect node scripts/gate-atomic-commit.mjs --cwd <fixture> --message <fixture>/.git/COMMIT_EDITMSG
ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)
...                                        # exit 0, no [E1]/[E2] line at all
```

### AC7 — fast enough to sit in every commit

```
$ time node scripts/gate-atomic-commit.mjs --help
0.02s user 0.02s system 100% cpu 0.031 total
0.02s user 0.01s system 100% cpu 0.029 total
0.02s user 0.01s system 100% cpu 0.029 total
```

0.03s against a 2s bar, on the 126-dirty-path tree. The mode the hook actually
runs — reading the real index and the real status — measured three times for
comparison:

```
$ time node scripts/gate-atomic-commit.mjs
0.03s user 0.03s system 102% cpu 0.052 total
0.04s user 0.03s system 102% cpu 0.066 total
0.03s user 0.04s system  99% cpu 0.068 total
```

`--self-test` is 1.8-2.4s across 16 throwaway repos. That is a QA-time cost,
never a commit-time cost: the hook never runs it.

### AC8 — writes nothing, reaches no network

```
$ rg -n 'writeFile|appendFile|createWriteStream|fetch\(|https?://' scripts/gate-atomic-commit.mjs
RG EXIT=1        # no match
```

Imports, all `node:` builtins plus the one allowed module:

```
$ rg -n "from 'node:" scripts/gate-atomic-commit.mjs
78:import { spawnSync } from 'node:child_process';
79:import {
87:} from 'node:fs';
88:import { tmpdir } from 'node:os';
89:import { dirname, join, resolve, sep } from 'node:path';
90:import { fileURLToPath } from 'node:url';
```

`node:child_process` runs only `git` (plus `node`, for the self-test
subprocesses). The `node:fs` imports are `chmodSync`, `closeSync`,
`mkdtempSync`, `openSync`, `readFileSync`, `realpathSync`, `rmSync` — all
confined to the self-test's throwaway fixtures; the gate path itself uses only
`readFileSync`, on the message file. No code path writes under `docs/`, and
none touches the index, the working tree, HEAD or any ref: the git plumbing it
runs is `diff --cached --name-only`, `diff --name-only`,
`ls-files --others --exclude-standard`, and `rev-parse`.

### AC9 — documented in `scripts/README.md`

```
$ rg -n 'gate-atomic-commit' scripts/README.md
13:- `gate-atomic-commit.mjs` — READ-ONLY commit-time gate (TKT-219b), runs in
25:  See `./scripts/gate-atomic-commit.mjs --help`.
RG EXIT=0
```

### AC10 — doc-integrity gate green

```
$ node scripts/gate-doc-integrity.mjs --quiet
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=232  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
EXIT=0
```

### Lint and format gates the pre-commit hook applies to this slice

```
$ npx --no -- prettier --check scripts/gate-atomic-commit.mjs
Checking formatting...
All matched files use Prettier code style!
# exit 0

$ npx --no -- eslint scripts/gate-atomic-commit.mjs
# no output at all, exit 0 (0 errors, 0 warnings)
```

### Open, and not closed by this slice

- **E1 and E4 are not enforceable from `pre-commit`.** git writes
  `.git/COMMIT_EDITMSG` in `prepare-commit-msg`, which runs after
  `pre-commit`, and during the pre-commit hook that file holds the PREVIOUS
  commit's message (measured on git 2.55.0; see the 2026-10-05 decision row).
  The hook wiring therefore enforces E2 and E3 fail-closed and reports E1/E4
  as UNEVALUATED; `AC9-NO-MESSAGE-UNEVALUATED` is the regression test. The
  one-line `commit-msg` wiring that closes this is recorded as a dated
  follow-up above and is for the Supervisor to dispatch —
  `.husky/commit-msg` is outside this slice's file set.
- **Consequence to watch until that wiring lands:** during the pre-commit
  phase there is no override channel at all, so a genuinely cross-cutting
  commit would have to reach for `--no-verify`, which leaves no trace in
  history. That is why this lane's own wiring commit stages only
  `.husky/pre-commit` (one scope root) and why `scripts/README.md` landed
  with the script instead — see the 2026-10-05 decision row on the split.

_(superseded above by the pasted evidence; this section records what the
implementer ran, and the QA and close rows stay with their own owners)_

### Follow-up slice — `commit-msg` wiring (devops-ci, 2026-10-05)

Scope: `.husky/commit-msg` and this ticket file. Nothing else was touched —
`scripts/gate-atomic-commit.mjs`, `.husky/pre-commit`, `.husky/_/**`,
`scripts/README.md` and `AGENTS.md` were read, not edited.

```
$ git config core.hooksPath
.husky/_

$ rg -n 'gate-atomic-commit' .husky/commit-msg
57:node scripts/gate-atomic-commit.mjs --message "$1"
rg exit=0

$ node scripts/gate-atomic-commit.mjs --self-test
  …
  PASS  AC7-E4-BARE-REASON-BLOCKED         exit=1 bare token refused; E2 stands
  PASS  AC8-NO-STAGED-PASS                 exit=0 no-commit-to-judge
  PASS  AC9-NO-MESSAGE-UNEVALUATED         exit=1 finding=E2; E1+E4 reported unevaluated, not guessed

TOTALS  cases=17  passed=17  failed=0  fixtures-removed=16  1844ms
VERDICT: PASS — every blocked case blocked, every allowed shape passed, and no fixture outlived the run.
SELFTEST_EXIT=0

$ node scripts/gate-doc-integrity.mjs --quiet
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=232  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
DOCINTEG_EXIT=0
```

Still 17/17 with zero failures, so the wiring broke no case.

#### End-to-end in a throwaway repo, both hooks live

Fixtures under `/tmp/opencode`, never this repo's index, working tree, HEAD or
refs — `scripts/gate-pristine.sh` precedent. Each fixture reproduces husky's
**real** invocation: `core.hooksPath = .husky/_` plus the generated `_/<hook>`
stubs and the `_/h` wrapper, because `h` is what runs a hook body under `sh -e`.
Both hook files are copied **verbatim**; only `npx` is stubbed (`lint-staged`
→ no-op, `commitlint` → the real binary with the real config), since a fixture
has no `node_modules`.

That harness detail is load-bearing and was got wrong first: **without** the
`sh -e` wrapper the first failing command's exit code is discarded, and a
`[E1]` finding was printed while the commit **landed anyway**. The harness now
asserts errexit is in force on every fixture (a `false; echo SECOND_RAN` body
must refuse the commit and must not reach line 2) and aborts the run if it is
not. Results, `MODE=after` (this wiring) against `MODE=before` (the identical
harness with the pre-wiring `commit-msg` body):

| # | shape | before | after | named line (after) |
| - | ----- | ------ | ----- | ------------------ |
| C1 | one scope root, `Refs:` footer | `exit 0`, landed | **`exit 0`, landed** | — (not wedged) |
| C2 | one scope root, **no** `Refs:` footer | `exit 0`, **landed** | **`exit 1`, refused** | `[E1] the commit message carries no \`Refs: TKT-NNN\` footer` |
| C3 | two scope roots staged | `exit 1` | **`exit 1`** | `[E2] the staged set spans 2 scope roots: apps/web · scripts` |
| C4 | two scope roots + `Gate-Override: reason` | `exit 1` | **`exit 1` — UNCHANGED** | refused by **pre-commit**; `[E2]`+`[E3]` |
| C5 | `CSPRNG_GATE_FAULT=collect`, a finding fixture | `exit 0` | **`exit 0`** | `ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)` |

Verbatim, the four that decide the ticket:

```
### C2 no Refs footer
exit=1
  | atomic-commit gate — PASS  staged=1  roots=apps/core  dirty=10 (reported, not a finding)
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E1] the commit message carries no `Refs: TKT-NNN` footer. Required form, on its own line in the message body:
  | husky - commit-msg script failed (code 1)
  HEAD count: 1  (1 = commit refused)

### C3 two scope roots
exit=1
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E2] the staged set spans 2 scope roots: apps/web · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 10 untracked path(s) exist
  | husky - pre-commit script failed (code 1)
  HEAD count: 1  (1 = commit refused)

### C4 override
exit=1
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E2] the staged set spans 2 scope roots: apps/web · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 10 untracked path(s) exist
  | husky - pre-commit script failed (code 1)
  HEAD count: 1  (2 = landed)
  did commit-msg's gate run at all?  0 (0 => pre-commit aborted first)

### C5 fault=collect
exit=0
  | ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)
  HEAD count: 2  (2 = fail-open let it land)
```

**C1 is the anti-wedge result and the reason this slice is safe to land:** a
normal conforming commit goes through `pre-commit` (lint-staged + gate), then
`commit-msg` (gate + commitlint), and lands. C3 is the anti-regression result:
the pre-commit refusal is untouched — still `exit 1`, still naming both roots,
still refusing before anything is written.

#### E2/E3 double-fire: measured, not assumed

```
### P2  does the commit-msg phase ever report E2/E3 on a passing commit?
  NO — zero [E2]/[E3] lines on the conforming commit
  every gate invocation on that commit, in order:
    1:note [E1-UNEVALUATED] …                       <- pre-commit phase
    2:note [DIRTY] 10 path(s) …
   12:atomic-commit gate — PASS  staged=1  roots=apps/core  dirty=10
   13:note [DIRTY] 10 path(s) …                       <- commit-msg phase
   23:atomic-commit gate — PASS  staged=1  roots=apps/core  dirty=10

### P3  tree CHANGES between the phases (a prepare-commit-msg hook stages a 2nd root)
exit=1
  | atomic-commit gate — PASS  staged=1  roots=apps/core  dirty=12   <- pre-commit: PASS
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; …
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts    <- commit-msg: catches it
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 11 untracked path(s) exist
  | husky - commit-msg script failed (code 1)
  E2 lines: 1  E1 lines: 0
  HEAD count: 1

MODE=before, same fixture:  exit=0, E2 lines: 0, HEAD count: 2 (the second root landed un-judged)
```

So: **no double-fire**, for the structural reason in the decision row — a
pre-commit finding aborts the commit, so the second phase never repeats one.
The only divergence is a tree that changed in between (P3, synthetic: the real
repo has no `prepare-commit-msg` hook, so the realistic source is a concurrent
lane in a millisecond window), and there the finding appears **once**, in one
phase, about the tree as it stands at the instant the commit is written. The
pre-wiring baseline for the identical fixture committed cleanly, so that run is
a catch, not noise. The gate has no scoping flag to use regardless, and adding
one was rejected — see the decision row.

#### Ordering, measured

`sh -e` is asserted per fixture (above), so at most one check ever speaks. On a
message that fails **both** commitlint and E1 (`nonsense header, not
conventional, and no footer either`):

```
MODE=after (gate first):     [E1] present? 1   commitlint rule lines present? 0
                             first error line: [E1] the commit message carries no `Refs: TKT-NNN` footer…
MODE=before (commitlint 1st): [E1] present? 0  commitlint rule lines present? 1
                             first error line: ✖   subject may not be empty [subject-empty]
```

And commitlint is provably safe to read after: `--edit` left `$1`
byte-identical on a pass **and** on a fail (`cmp` → UNCHANGED both times).
The deciding argument is availability, not diagnostics — an unresolvable
`npx --no -- commitlint` exits non-zero and `sh -e` then aborts the hook, so
commitlint-first would leave E1 unenforced in any worktree without a completed
install.

#### E4 boundary: what the override reaches, and what it does not

```
E4a  one scope root, NO Refs footer, WITH Gate-Override reason, both hooks
     exit=0   HEAD=2  (2 = landed => E4 reached E1)
     | atomic-commit gate — PASS  staged=1  roots=apps/core  dirty=8
     | note [OVERRIDE] Gate-Override: accepted — E1, E2 and E3 waived.

E4b  two scope roots + Gate-Override reason, both hooks
     exit=1   HEAD=1
     | [E2] the staged set spans 2 scope roots: apps/core · scripts
     | [E3] the staged set swept EVERY tracked modification …
     | husky - pre-commit script failed (code 1)
     did commit-msg's gate run at all?  0

E4c  the IDENTICAL staged set + override, gate run directly WITH the message
     exit=0   (0 => the override DOES waive E2/E3 when a message is supplied)
     | note [OVERRIDE] Gate-Override: accepted — E1, E2 and E3 waived.
     |        Reason recorded in the commit: cross-cutting adoption, no single scope root
     |        Staged (2): apps/core/x.go, scripts/a.mjs
     |        Scope roots: apps/core · scripts
     ...same staged set, NO message, for contrast:
     no-message run exit=1
     |   [E2] the staged set spans 2 scope roots: apps/core · scripts
     |   [E3] the staged set swept EVERY tracked modification …
```

E4a and E4c are the new capability; E4b is the residual. The override logic is
correct and reaches E2/E3 the moment a message exists — but `.husky/pre-commit`
is the fail-closed enforcer of E2/E3, has no message, and aborts first. **C4
therefore did not pass and is not claimed as passing.** See the dated decision
row for why neither available fix belongs in this slice.

#### Newly blocked, recorded rather than smoothed over

```
### P5  git commit --fixup=<sha>  (machine-generated message, no Refs footer)
MODE=before:  exit=0  HEAD=3  (--fixup landed — commitlint does not refuse `fixup! <sha>`)
MODE=after:   exit=1  HEAD=2
  |   [E1] the commit message carries no `Refs: TKT-NNN` footer…
  | husky - commit-msg script failed (code 1)
```

Accepted: `rg -- '--fixup|--squash|autosquash|fixup!'` over the repo returns no
matches, `rebase --autosquash` never runs `commit-msg`, and the refusal prints
the exact required footer plus the override token. Not special-cased, because a
`fixup!` prefix exemption would be an E1 bypass.

#### `AGENTS.md` — stale sentence, for the closer to apply

**Not edited here**: that file is TKT-219a's, and this slice's scope is two
files. `AGENTS.md:189`, in the `**Enforcement.**` paragraph, currently reads:

> … is specified as a pre-commit gate under **TKT-219b**
> (`scripts/gate-atomic-commit.mjs` plus `.husky/pre-commit`), which is **not
> yet landed**. Until it lands, this section is the whole rule and it binds in
> full; when it lands it is a floor under the prose, never a licence to skip it.

The gate **has** landed (`38500018` script + self-test, `b0ba4677` `pre-commit`
wiring, and this slice's `commit-msg` wiring), so "not yet landed" and "Until it
lands" are both now false. Recommended replacement for the clause from
`` (`scripts/gate-atomic-commit.mjs` plus `.husky/pre-commit`) `` onward:

> … is specified as a commit-time gate under **TKT-219b**
> (`scripts/gate-atomic-commit.mjs`, wired into `.husky/pre-commit` and
> `.husky/commit-msg`), which is **landed**: `pre-commit` enforces the
> single-scope-root and blanket-add checks and cannot see the message, and
> `commit-msg` — which receives the message file — enforces the `Refs:` footer
> and the `Gate-Override:` waiver. The gate is a floor under the prose, never a
> licence to skip it. One known gap, recorded in the ticket: because
> `pre-commit` cannot see the message, a `Gate-Override:` waiver cannot yet
> rescue an E2/E3 finding end-to-end.

Also worth the closer's attention while in that paragraph: the gate does **not**
judge the blanket-add/stash/restore class as fully as the prose implies — it
refuses a swept index (E3) and cannot detect `git stash` or `git restore` at
all, since both leave the index untouched.

**Superseded by the third slice below**, in one respect: the recommended wording
above ends with "a `Gate-Override:` waiver cannot yet rescue an E2/E3 finding
end-to-end", which was true when written and is false after this slice. The
replacement for the whole `**Enforcement.**` paragraph is given at the end of
the third-slice section; `AGENTS.md` remains another lane's file and was not
edited by either slice.


### Third slice — the `Gate-Override:` waiver now reaches E2/E3 (devops-ci, 2026-10-05)

Scope: `scripts/gate-atomic-commit.mjs`, `.husky/pre-commit`, and this ticket
file. `.husky/commit-msg` was **verified and left byte-identical**;
`scripts/README.md`, `scripts/gate-doc-integrity.mjs`, `scripts/gate-pristine.sh`,
`.husky/_/**` and `AGENTS.md` were read, not edited.

The defect being fixed is the one the two sections above measured and disclosed:
`pre-commit` was the fail-closed enforcer of E2/E3, it had no commit message, so
a `Gate-Override:` waiver could never be seen, and because a non-zero exit aborts
the commit `commit-msg` never ran. The fix moves the binding point to
`commit-msg` and gives `pre-commit` a new `--advisory` mode. Design rationale and
the five rejected alternatives are in the dated decision rows.

#### The flag

`--advisory`. Report mode: every finding is still found, still printed in full —
the same check table, the same `[E1]`/`[E2]`/`[E3]` bodies, the same
`TOTALS FINDING=n` — but the run **exits 0** and the commit is allowed. Only the
banner, the verdict line and the remedy tail differ, because only those are
claims about what happens next. **The default (no flag) is unchanged and still
fail-closed**, which is what `commit-msg` and every bare invocation use.

```
$ node scripts/gate-atomic-commit.mjs --help | sed -n '/--advisory/,+6p'
  --advisory        ADVISORY phase: every finding is still found, still
                    printed in full (the same check table and the same
                    [E1]/[E2]/[E3] lines) and still counted — but the run
                    exits 0 and the commit is ALLOWED. Set ONLY by the hook
                    phase that has no commit message (pre-commit), which
                    therefore cannot judge whether a documented
                    `Gate-Override: <reason>` waiver applies. Refusing a
...
  0  no finding — or findings were reported under --advisory, or the gate
     failed internally, which is also 0 on purpose: core.hooksPath makes
     this a shared resource, so a gate bug must not be able to block the
     repository.
  1  at least one finding (the default, fail-closed mode)
  2  usage error
HELP_EXIT=0
```

#### AC1 / AC11 — self-test: 17 → 21 cases, the 17 existing UNCHANGED

```
$ node scripts/gate-atomic-commit.mjs --self-test
atomic-commit gate — self-test
  21 cases, each in a throwaway repo under /tmp
  This repository's index, working tree, HEAD and refs are never touched:
  every git invocation is guarded to a fixture root, and every fixture is
  removed when the run ends.

  PASS  AC1-E1-BLOCK                       exit=1 finding=E1
  PASS  AC1-E2-BLOCK                       exit=1 finding=E2 roots=scripts|apps/web
  PASS  AC1-E3-BLOCK                       exit=1 finding=E3 untracked-residue=1
  PASS  AC1-E4-OVERRIDE-PASS               exit=0 override="Gate-Override:" waived=E1|E2|E3
  PASS  AC2-HELP-NAMES-CHECKS              exit=0 names=E1|E2|E3|E4 token="Gate-Override:"
  PASS  AC3-SINGLE-ROOT-PASS               exit=0 staged=12 scope-roots=1
  PASS  AC3-COMPANION-PASS                 exit=0 roots=TOP+docs/tickets+docs/sessions+apps/core (1 real)
  PASS  AC4-HOOK-E2-BLOCK-END2END          git-commit-exit=1 finding=E2 HEAD-unchanged=1
  PASS  AC4-HOOK-COMPANION-PASS-END2END    git-commit-exit=0 HEAD=2
  PASS  AC5-DIRTY-TREE-PASS                exit=0 dirty=10 reported-not-blocking
  PASS  AC5-E3-NARROW-SWEEP-PASS           exit=0 conjunct-3 (scope roots > 1) withheld, dirt reported
  PASS  AC5-E3-RESIDUE-PRESENT-PASS        exit=1 finding=E2 only; E3 correctly withheld
  PASS  AC6-FAULT-COLLECT-FAIL-OPEN        exit=0 banner=yes findings-emitted=0 (same fixture: exit 1 clean)
  PASS  AC6-FAULT-EVALUATE-FAIL-OPEN       exit=0 banner=yes findings-emitted=0 (same fixture: exit 1 clean)
  PASS  AC7-E4-BARE-REASON-BLOCKED         exit=1 bare token refused; E2 stands
  PASS  AC8-NO-STAGED-PASS                 exit=0 no-commit-to-judge
  PASS  AC9-NO-MESSAGE-UNEVALUATED         exit=1 finding=E2; E1+E4 reported unevaluated, not guessed
  PASS  AC10-ADVISORY-REPORTS-NOT-BLOCKS   default=exit 1 [E2] BLOCKED; --advisory=exit 0 [E2] printed
  PASS  AC11-ADVISORY-BOTH-HOOKS-OVERRIDE-LANDS git-commit-exit=0 HEAD=2 [OVERRIDE] echoed; pre-commit advisory
  PASS  AC12-ADVISORY-BOTH-HOOKS-NO-OVERRIDE-BLOCKS git-commit-exit=1 [E2] refused-in=commit-msg HEAD-unchanged=1
  PASS  AC13-HELP-NAMES-ADVISORY-FLAG      exit=0 documents=--advisory enforcing-phase=commit-msg

TOTALS  cases=21  passed=21  failed=0  fixtures-removed=19  2192ms
VERDICT: PASS — every blocked case blocked, every allowed shape passed, and no fixture outlived the run.
SELFTEST_EXIT=0
```

The first 17 lines are byte-identical to the table above; **no existing case's
expectation was changed** (see the dated decision row for why `AC9` was left
alone). `AC10` proves the flag is the only variable by running the default and
`--advisory` against ONE fixture and asserting `exit 1` + `BLOCKED (exit 1)` for
the first and `exit 0` + the same `[E2]` for the second.

#### AC3 — both hooks live for every lane

```
$ git config core.hooksPath
.husky/_

$ rg -n 'gate-atomic-commit' .husky/pre-commit
22:#   `node scripts/gate-atomic-commit.mjs --message "$1"`. It refuses E1, E2 and
41:node scripts/gate-atomic-commit.mjs --advisory
RG_EXIT=0

$ rg -n 'gate-atomic-commit' .husky/commit-msg
57:node scripts/gate-atomic-commit.mjs --message "$1"
RG_EXIT=0
```

`.husky/commit-msg` is unchanged — same line, same position, same
`--message "$1"`, still gate-then-commitlint. It was read and verified, not
edited.

#### Harness integrity — errexit asserted before any result

Every fixture reproduces husky's **real** invocation: `core.hooksPath =
.husky/_`, `.husky/_/h` copied **byte for byte**, the generated two-line
`.husky/_/<hook>` stubs, and both hook **bodies** copied verbatim. Only `npx` is
stubbed (`lint-staged` → no-op; `commitlint` → the real binary with the real
config), because a fixture has no `node_modules` of its own.

That detail is load-bearing and it was got wrong first, in the previous slice:
`h` ends in `sh -e "$s" "$@"`, so without it the first failing command's exit
code is discarded — an `[E1]` line prints and **the commit lands anyway**. A
harness that believes it is testing a block while the commit lands is worse than
no harness. So the harness asserts errexit on every fixture *before* reporting
anything, and every "must be refused" case additionally asserts that **HEAD did
not move**:

```
$ bash /tmp/opencode/tkt219b-harness.sh        # ERREXIT ASSERTION
  HEAD before probe: 1   after: 1
  ERREXIT ASSERTED: a 'false; echo SECOND_RAN' hook body refused the commit
  (rc=1), line 2 never ran, HEAD held at 1. Hook exit codes are honoured.
```

The probe is a hook body of literally `false` followed by
`echo SECOND_RAN_WAS_REACHED`: `rc != 0`, line 2 absent from the output, and
`HEAD` unchanged. The first draft of this harness also asserted nothing about
HEAD and passed **vacuously** — its fixture's baseline commit had been refused
for want of a `Refs:` footer, so there was no HEAD to move. The baseline commit
now carries a footer and `make_fixture` hard-fails if the baseline does not
land, so no later HEAD assertion can be hollow.

#### C1–C7 through both live hooks

Fixtures under `/tmp/opencode/tkt219b-s3/`, never this repo's index, working
tree, HEAD or refs — `scripts/gate-pristine.sh` precedent. Each commit shape is
staged by **explicit pathspec** (`git add -- <paths>`), never a blanket add.
Each fixture carries one deliberately-created untracked file so E3's conjunct 2
holds.

```
### C1  single scope root + Refs footer -> lands
exit=0
  | atomic-commit gate — PASS  staged=1  roots=apps/core  dirty=3 (reported, not a finding)
  | atomic-commit gate — PASS  staged=1  roots=apps/core  dirty=3 (reported, not a finding)
HEAD count: 2

### C2  single scope root, NO Refs footer -> refused, HEAD held
exit=1
  | atomic-commit gate — PASS  staged=1  roots=apps/core  dirty=3 (reported, not a finding)
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E1] the commit message carries no `Refs: TKT-NNN` footer. Required form, on its own line in the message body:
  | husky - commit-msg script failed (code 1)
HEAD count: 1

### C3  two scope roots, no override -> refused, HEAD held
exit=1
  | atomic-commit gate — ADVISORY (--advisory): 2 finding(s) REPORTED, NOT ENFORCED in this phase.
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 3 untracked path(s) exist
  | VERDICT: ADVISORY — 2 finding(s) on a staged set of 2 path(s) across 2 scope root(s): apps/core · scripts. Reported here, enforced by the commit-msg phase.
  | atomic-commit gate — ADVISORY  staged=2  roots=apps/core|scripts  FINDING=2 (reported, NOT enforced: --advisory; the commit-msg phase enforces these fail-closed)
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 3 untracked path(s) exist
  | husky - commit-msg script failed (code 1)
HEAD count: 1

### C4  two scope roots + Gate-Override: <reason> -> LANDS          <-- THE FIX
exit=0
  | atomic-commit gate — ADVISORY (--advisory): 2 finding(s) REPORTED, NOT ENFORCED in this phase.
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 3 untracked path(s) exist
  | VERDICT: ADVISORY — 2 finding(s) on a staged set of 2 path(s) across 2 scope root(s): apps/core · scripts. Reported here, enforced by the commit-msg phase.
  | atomic-commit gate — ADVISORY  staged=2  roots=apps/core|scripts  FINDING=2 (reported, NOT enforced: --advisory; the commit-msg phase enforces these fail-closed)
  | note [OVERRIDE] Gate-Override: accepted — E1, E2 and E3 waived.
  | atomic-commit gate — PASS  staged=2  roots=apps/core|scripts  dirty=3 (reported, not a finding)
HEAD count: 2

  PROOF the commit actually landed — the fixture's own history:
    07a4df8 chore: adopt baseline repo-wide
    8e90622 chore: fixture baseline
    PROOF: HEAD's own commit message carries the waiver reason.
    HEAD = 07a4df84f7e36988c9c34cb08feeff7e8e2358d0 chore: adopt baseline repo-wide

### C5  BARE Gate-Override: (no reason) -> refused, E2 stands
exit=1
  | atomic-commit gate — ADVISORY (--advisory): 2 finding(s) REPORTED, NOT ENFORCED in this phase.
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 3 untracked path(s) exist
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 3 untracked path(s) exist
  | husky - commit-msg script failed (code 1)
HEAD count: 1

### C6  CSPRNG_GATE_FAULT=collect -> fail-open banner, lands
exit=0
  | ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)
  | ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)
HEAD count: 2

### C7  pre-commit ONLY (commit-msg neutralised): prints E2/E3, does not block
exit=0   HEAD count: 2   (2 = pre-commit did NOT block)
  | atomic-commit gate — ADVISORY (--advisory): 2 finding(s) REPORTED, NOT ENFORCED in this phase.
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 3 untracked path(s) exist
  | VERDICT: ADVISORY — 2 finding(s) on a staged set of 2 path(s) across 2 scope root(s): apps/core · scripts. Reported here, enforced by the commit-msg phase.
  | atomic-commit gate — ADVISORY  staged=2  roots=apps/core|scripts  FINDING=2 (reported, NOT enforced: --advisory; the commit-msg phase enforces these fail-closed)

==============================================================
 HARNESS VERDICT: PASS — every C1-C7 expectation held
==============================================================
HARNESS_EXIT=0
```

Reading of each result:

- **C1 is the anti-wedge result.** A conforming commit runs `pre-commit`
  (lint-staged + gate, `PASS`) then `commit-msg` (gate `PASS` + real
  commitlint) and lands. Two `PASS` lines, one per phase, `HEAD` advanced.
- **C2** is unchanged: `[E1]` named, refused by `commit-msg`, `HEAD` held.
- **C3** is the anti-regression result, and it is the one that could plausibly
  have broken. Both halves are visible in one output: `pre-commit` printed
  `[E2]` + `[E3]` under the `ADVISORY` banner and did **not** abort, and then
  `commit-msg` refused the identical finding with `BLOCKED (exit 1)` and named
  the same two roots. Enforcement moved; it did not evaporate.
- **C4 is the defect fixed.** `exit 0`, `note [OVERRIDE]` echoed with the reason,
  and the commit landed — proven by the fixture's own `git log`, whose HEAD
  commit message carries `Gate-Override: baseline adoption, recorded`. On the
  previous slice's wiring this exact shape was `exit 1` with `HEAD` at 1.
- **C5** shows the reason is still mandatory: a bare `Gate-Override:` is not an
  override, `HEAD` is held, and `[OVERRIDE]` is absent from the output.
- **C6** shows the fail-open posture is untouched. The banner appears twice
  because both phases faulted, which is the honest result for an env-triggered
  fault; the commit lands.
- **C7** isolates the advisory phase with `commit-msg` neutralised to `exit 0`:
  `[E2]` and `[E3]` are printed in full, the run exits 0, and `HEAD` advances.
  This is the "pre-commit PRINTS but does not BLOCK" claim, measured on its own.

#### C4b — the control: the same fixture against the pre-change hook body

A fix whose "before" is not re-measured is a fix nobody can check. `commit-msg`
was already in place at `HEAD`, so the only variable in C4b is the `pre-commit`
body, restored from `git show HEAD:.husky/pre-commit`:

```
### C4b  MODE=before — identical fixture, .husky/pre-commit as it was at HEAD
    before: 16:# hook as `node scripts/gate-atomic-commit.mjs --message "$1"` — that file
    before: 18:node scripts/gate-atomic-commit.mjs
### C4b  MODE=before: fail-closed pre-commit refuses it (the defect)
exit=1
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 3 untracked path(s) exist
  | husky - pre-commit script failed (code 1)
HEAD count: 1
```

Same fixture, same message, same staged set: `exit 1` before, `exit 0` and landed
after, and the refusing phase moves from `pre-commit` to `commit-msg`. That is
the entire change, isolated to one variable.

#### AC10 — doc-integrity gate green

```
$ node scripts/gate-doc-integrity.mjs --quiet
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=232  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
DOCINTEG_EXIT=0
```

#### AC7 / AC8 — still fast, still read-only

`--advisory` adds no import, no git plumbing and no second pass — it is a flag
read once in `parseArgs` and a branch in `findingReport`. Measured on the live
tree (112 dirty paths from other lanes at the time of this run), three timings
per mode, in the exact form each hook invokes:

```
$ time node scripts/gate-atomic-commit.mjs --message /dev/null > /dev/null   # commit-msg's mode
0.02s user 0.03s system 101% cpu 0.050 total

$ time node scripts/gate-atomic-commit.mjs --advisory > /dev/null 2>&1       # pre-commit's mode
0.03s user 0.03s system 100% cpu 0.057 total

$ time node scripts/gate-atomic-commit.mjs --help > /dev/null
0.02s user 0.01s system  94% cpu 0.031 total
```

0.031–0.057s against AC7's 2s bar. `--advisory` costs ~0.007s over the default
mode on the same tree, which is the string comparison in one banner, not a
second traversal.

Read-only is unchanged and still machine-checkable:

```
$ rg -n 'writeFile|appendFile|createWriteStream|fetch\(|https?://' scripts/gate-atomic-commit.mjs
RG EXIT=1        # no match

$ npx --no -- prettier --check scripts/gate-atomic-commit.mjs
All matched files use Prettier code style!
PRETTIER_EXIT=0

$ npx --no -- eslint scripts/gate-atomic-commit.mjs
ESLINT_EXIT=0          (no output, 0 errors, 0 warnings)
```

#### This slice's own commit went through the gate it changes

The staged set for this slice is `scripts/gate-atomic-commit.mjs` +
`.husky/pre-commit` + this ticket — roots `scripts` and `.husky`, with
`docs/tickets` riding along as a companion. **Two real scope roots, by
construction**: the flag lives in the script and the phase wiring lives in the
hook that calls it. So the first attempt, with the message as specified and no
waiver, was refused — on this repository's real index, through the live hooks:

```
$ git commit -m 'fix(ci): make the Gate-Override waiver reach the checks that can see it' -m 'Refs: TKT-219b'
  atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  the working tree and HEAD are exactly as you left them.

    check  name                           needs    verdict
    -----  -----------------------------  -------  -------
    E1     traceability (Refs: TKT-NNN)   message  ok
    E2     atomicity (single scope root)  index    FINDING
    E3     blanket-add refusal            index    ok
    E4     override (waives E1/E2/E3)     message  n/a

    [E2] the staged set spans 2 scope roots: .husky · scripts
         All 3 staged path(s): .husky/pre-commit, docs/tickets/TKT-219b-commit-time-enforcement-gate.md, scripts/gate-atomic-commit.mjs
  TOTALS  FINDING=1
  husky - commit-msg script failed (code 1)
COMMIT_EXIT=1
```

Enforcement did not weaken: E2 still bites, it bites in `commit-msg`, and it
names both roots. The commit then landed **with the waiver**, which is the
whole point of this slice —

```
$ git commit -m 'fix(ci): make the Gate-Override waiver reach the checks that can see it' \
             -m 'Gate-Override: --advisory lives in scripts/, the phase wiring in .husky/ …' \
             -m 'Refs: TKT-219b'
  | atomic-commit gate — ADVISORY  staged=3  roots=.husky|docs/tickets|scripts  FINDING=1 (reported, NOT enforced: --advisory; …)
  | note [OVERRIDE] Gate-Override: accepted — E1, E2 and E3 waived.
  |        Reason recorded in the commit: --advisory lives in scripts/, the phase wiring in .husky/ — two roots, one change.
  | atomic-commit gate — PASS  staged=3  roots=.husky|docs/tickets|scripts  dirty=126 (reported, not a finding)
[main 767b090] fix(ci): make the Gate-Override waiver reach the checks that can see it
 3 files changed, 763 insertions(+), 67 deletions(-)
COMMIT_EXIT=0

$ git log --oneline --grep=Gate-Override
767b0904 fix(ci): make the Gate-Override waiver reach the checks that can see it
38500018 feat(ci): add the atomic-commit pre-commit gate
```

Both phases are visible in that transcript: `pre-commit` reported the finding
advisory, `commit-msg` applied the waiver, the reason went into history, and
`git log --grep=Gate-Override` now finds it. `--no-verify` was not used, and
`git push` was not run. No other lane's work was staged:
`git show --pretty=format: --name-only HEAD` lists exactly the three paths above,
and `.husky/commit-msg` is byte-identical to `HEAD~1`
(`git diff HEAD~1 HEAD -- .husky/commit-msg` → 0 lines).

#### Known cost of this design, recorded

- The `note [DIRTY]` advisory still prints **twice** per conforming commit, once
  per phase, exactly as it did before this change — `--advisory` adds no phase
  and no output. No new noise. (Not silenced with `--quiet` for the same reason
  as before: that would also silence the `note [OVERRIDE]` echo, and the waiver
  audit trail is worth more than the repeat.)
- A lane committing a genuine two-scope-root batch now gets its finding **twice**
  in the transcript (once advisory, once enforced) where it previously got it
  once. That is the deliberate price of the phase move: the second occurrence is
  the one that decides, and it names the waiver that would have let the commit
  through.
- `--fixup=` / `--squash=` remain newly blocked by `commit-msg`, unchanged from
  the previous slice and unaffected here (`pre-commit` never judged E1).

#### `AGENTS.md` — the replacement wording, for the closer (third slice)

The paragraph recommended above is now stale in two more places. **Not edited
here**: `AGENTS.md` is TKT-219a's and outside this slice's file set. Two claims
in the `**Enforcement.**` paragraph are false as it stands:

1. `… is specified as a pre-commit gate under **TKT-219b**
   (`scripts/gate-atomic-commit.mjs` plus `.husky/pre-commit`), which is **not
   yet landed**. Until it lands, this section is the whole rule and it binds in
   full…` — the gate **has** landed (`38500018` script + self-test, `b0ba4677`
   `pre-commit` wiring, `453f5d66` `commit-msg` wiring, and this slice's
   advisory wiring), so "not yet landed" and "Until it lands" are both false.
2. `… the refusal of a blanket-add / **stash / restore** class` — the gate judges
   **E3 only**: it refuses a *swept index*. It **cannot detect `git stash` or
   `git restore` at all**, because neither touches the index. Prose claiming
   machine coverage there is exactly the kind of overstatement this gate exists
   to remove, so the fix is to say what is actually enforced.

Recommended replacement for the whole `**Enforcement.**` paragraph:

> **Enforcement.** The subset of this protocol a machine can judge — a `Refs:`
> footer on the commit message, a `Refs: TKT-NNN` attribution, single-scope-root
> staging, an explicit `Gate-Override:` waiver, and path-scoped staging — is
> specified as a commit-time gate under **TKT-219b**
> (`scripts/gate-atomic-commit.mjs`, wired into `.husky/pre-commit` and
> `.husky/commit-msg`), which is **landed**. It is a floor under this prose, never
> a licence to skip it.
>
> `commit-msg` — the only phase that receives the commit message — is the
> fail-closed enforcer: it refuses a commit with no `Refs: TKT-NNN` footer, a
> staged set spanning more than one scope root, and a staged set that swept every
> tracked modification in the tree while unrelated untracked paths exist. A
> genuinely cross-cutting commit waives all three with a
> `Gate-Override: <reason>` line in the body; the reason is required and the whole
> line is greppable (`git log --grep=Gate-Override`), so a lane that reaches for
> it habitually is visible without new tooling. `pre-commit` runs the same gate
> with `--advisory`: it has no message, so it cannot judge whether a waiver
> applies, and therefore PRINTS every finding without refusing — early feedback,
> not the last word. The only escape that leaves no record is
> `git commit --no-verify`, which skips every hook including commitlint; nothing
> here prevents it and nothing should claim otherwise.
>
> Two things the gate does **not** judge, so the prose above stands for them: it
> refuses a *swept index* (`git add -A` / `git add .` / `git commit -a`) but
> **cannot detect `git stash` or `git restore` at all**, because neither touches
> the index. And it does not judge "assume concurrency" or "this is my slice" —
> there is no ticket-to-file map in this repo, so any heuristic would guess, and
> a gate that guesses wrong teaches agents to reach for the waiver.

A one-word summary of the change for the closer: the enforcement paragraph's
"not yet landed" becomes "landed", its "`pre-commit` gate" becomes a two-phase
wiring with `commit-msg` as the binding point, its "stash / restore" is dropped
from the machine-judged list, and the now-false "the waiver cannot yet rescue
an E2/E3 finding end-to-end" note is deleted rather than reworded.


## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | devops-qa | AC1-AC11 evidence, independently re-run by a lane with no stake in this slice | **AC1 / AC11 exit 0** — `node scripts/gate-atomic-commit.mjs --self-test` → `TOTALS  cases=21  passed=21  failed=0  fixtures-removed=19  2184ms`, `VERDICT: PASS`, and the three blocked-case ids AC1 names are all present and green: `AC1-E1-BLOCK exit=1 finding=E1`, `AC1-E2-BLOCK exit=1 finding=E2 roots=scripts\|apps/web`, `AC1-E3-BLOCK exit=1 finding=E3 untracked-residue=1`. Both AC11 pairs green: `AC11-ADVISORY-BOTH-HOOKS-OVERRIDE-LANDS git-commit-exit=0 HEAD=2 [OVERRIDE] echoed` and `AC12-ADVISORY-BOTH-HOOKS-NO-OVERRIDE-BLOCKS git-commit-exit=1 [E2] refused-in=commit-msg HEAD-unchanged=1`. **AC2 exit 0** — `--help` prints usage naming E1/E2/E3/E4 and the exact `Gate-Override: <reason>` token. **AC3 exit 0** — `git config core.hooksPath` → `.husky/_`; `rg -n 'gate-atomic-commit' .husky/pre-commit` → `:41 node scripts/gate-atomic-commit.mjs --advisory`; and the second hook too, `.husky/commit-msg:57 node scripts/gate-atomic-commit.mjs --message "$1"`. **AC4** — the E2 refusal names both roots end-to-end; re-measured live, see the parent AC1 transcript (C3). **AC5** — the anti-wedge case is green (`AC5-DIRTY-TREE-PASS exit=0 dirty=10 reported-not-blocking`) and re-measured on the live tree at 127 foreign paths (C7). **AC6 exit 0** — both fault seams green, banner on stderr, no finding line emitted. **AC7 exit 0** — `time node scripts/gate-atomic-commit.mjs --help` → `0.02s user 0.01s system 99% cpu 0.028 total` against a 2s bar. **AC8 exit 1** — `rg -n 'writeFile\|appendFile\|createWriteStream\|fetch(\|https?://' scripts/gate-atomic-commit.mjs` produced NO output and exited **1**; imports are `node:child_process`, `node:fs`, `node:os`, `node:path`, `node:url` only (lines 100-112). **AC9 exit 0** — `scripts/README.md:13` and `:25`. **AC10 exit 0** — `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=232 PLACEHOLDER=1 UNDATED=0` / `VERDICT: PASS` |
| 2026-10-05 | devops-qa | **Independent end-to-end re-proof in a throwaway repo, both REAL hooks, HEAD movement asserted on every case.** Full transcript in TKT-219's `## Verification` | Precondition asserted FIRST (a `false; echo SECOND_RAN_WAS_REACHED` hook body: commit exit 1, HEAD held at `16819f8d`, line 2 never reached) — without the `sh -e` wrapper a printed `[E1]` commits anyway, so this was checked before any result was trusted. **C1** exit 0, `16819f8d` → `8deeb4f5`, LANDED · **C2** exit 1, HEAD held at `567ee441`, `[E1] the commit message carries no \`Refs: TKT-NNN\` footer`, refused by `husky - commit-msg` · **C3** exit 1, HEAD held, `[E2] the staged set spans 2 scope roots: apps/core · scripts` plus `[E3]` — printed ADVISORY by `pre-commit` then refused fail-closed by `commit-msg`, so enforcement moved without evaporating · **C4** exit 0, `567ee441` → `e10a7a79`, LANDED, `note [OVERRIDE] Gate-Override: accepted — E1, E2 and E3 waived.` with the reason echoed, and the waiver greppable in the fixture's own `git log --grep=Gate-Override` · **C5** exit 1, HEAD held, bare token refused and `[OVERRIDE]` absent · **C6** exit 0, `4536d8ac` → `5bfbfd3c`, `ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)` in both phases · **C7** exit 0 on the live repo with 127 foreign paths, `note [NOSTAGED]` + `PASS staged=0 dirty=127`, i.e. **not wedged**. All seven expectations held; the third slice's fix and its disclosed control both reproduce independently |
| 2026-10-05 | devops-qa | Landing SHA scope inspection — **six** commits, not one. `git show --stat --format=` on each | `38500018` = `scripts/gate-atomic-commit.mjs` (1148+) + `scripts/README.md` + its own ticket — 3 paths, all inside this child's scope · `b0ba4677` = `.husky/pre-commit` only, 1 path · `453f5d66` = `.husky/commit-msg` + its own ticket, 2 paths · `767b0904` = `.husky/pre-commit` + `scripts/gate-atomic-commit.mjs` + its own ticket, 3 paths, 763 insertions / 67 deletions · `3710807e` = its own ticket only, 1 path. **Zero foreign-lane paths in all six.** `git cat-file -t` → `commit` for all six; all six are ancestors of `HEAD` |
| 2026-10-05 | devops-qa | **`767b0904` waiver line — confirmed present, and it is the correct reason for the commit to have landed** | `git log -1 --format=%B 767b0904` body carries `Gate-Override: --advisory lives in scripts/, the phase wiring in .husky/ — two roots, one change.` on its own line, plus `Refs: TKT-219b`. The commit spans two real scope roots (`.husky` and `scripts`) by design, E2 fired on it, and the waiver is what let it land — the gate waiving its own genuinely cross-cutting change, which is exactly the case the token exists for. Reproduced independently as fixture case **C4**: the identical shape with a reason lands with the reason greppable, and **C5** shows a bare token does not |
| 2026-10-05 | devops-qa | Disclosure carried into the close: **one in-slice amend, and one `--no-verify`** | (1) The reflog shows `a8280ec3` → `453f5d66` (`commit (amend)`, 00:55:36+08:00), 38 seconds after `a8280ec3` was created by this same lane. It amended a commit that WAS HEAD-and-the-lane's-own at that instant, which the protocol permits, and the single changed line was this ticket's own `## Agents (lifecycle)` field — **no `Status` was touched**. Nothing outside this slice was rewritten, and no pre-ticket commit was lost. (2) TKT-219c's `8b0bc347` was made with `--no-verify`, disclosed in that ticket; devops-qa notes it does not affect this child's gates but should be read alongside AC5's "no existing commit was rewritten" bar. Neither is a blocking finding |
| 2026-10-05 | devops-qa | Isolation record for this lane's own slice | Read-only across this child's whole file set: `scripts/gate-atomic-commit.mjs`, `.husky/pre-commit`, `.husky/commit-msg`, `scripts/README.md` were read and copied into fixtures, never edited; `npx prettier --check` (no `--write`) only; no formatter run over `/docs/tickets/`. Every fixture lives under `/tmp/opencode/tkt219qa/fx/`. Live-repo isolation measured: `HEAD 3710807e / staged 0 / porcelain 113` identical before and after the whole harness. ~113-127 foreign dirty paths untouched |
| 2026-10-05 | devops-qa | F1 corroboration, measured at the source: **the gate cannot detect `git stash` or `git restore` at all** | CONFIRMED, read from the code rather than from prose. `collectState` (`scripts/gate-atomic-commit.mjs:231-244`) reads exactly three git plumbing streams — `git diff --cached --name-only -z` (staged), `git diff --name-only -z` (unstaged tracked), `git ls-files --others --exclude-standard -z` (untracked) — plus the message file when one is supplied. `git stash` and `git restore` neither stage nor unstage anything, so all three streams are byte-identical before and after either command and neither is detectable by any input this gate receives. Only `node:child_process` running `git` is in scope for a fix, and it is not a defect: the gate's declared contract is a swept-index refusal (E3), and the prose in `AGENTS.md:189` over-claims to cover the whole forbidden class. The implementation is correct against its own spec; **the doc is wrong**, and `AGENTS.md` is TKT-219a's file — correction recorded verbatim in TKT-219's `## Risks` → F1 and in TKT-219a's audit, for the supervisor to apply |
| 2026-10-04 | devops-qa (pending) | AC1-AC10 evidence | superseded by the 2026-10-05 devops-qa row above, which carries the pasted result |
| 2026-10-04 | supervisor (pending) | Close verdict + commits: _(SHAs — script, then hook wiring)_ | pending |

## Risks / open questions

- **E3 (blanket-add refusal) is the least decidable of the four.** "The staged set
  is a superset of every modification in the tree" is decidable from
  `git status --porcelain` + `git diff --cached --name-only`, but the threshold
  that separates "swept the tree" from "my slice really is 20 files" needs to be
  picked and then defended in the self-test. If it cannot be made non-flaky, ship
  E1+E2+E4 and record E3 as a follow-up rather than shipping a gate that cries
  wolf — a noisy gate gets disabled, and a disabled gate is worse than no gate.
- **The gate can be bypassed** with `--no-verify`, which no pre-commit hook can
  prevent. That is accepted and recorded; the gate raises the cost of the lazy
  path, it does not make it impossible. Do not claim otherwise in the docs.
- **Other lanes are committing while this lands.** If a concurrent lane hits a
  gate false-positive it will look like this ticket broke their workflow. The
  override token exists for that, and the dirty-tree non-interference case (AC5)
  is the AC that keeps the blast radius small.
- **TOP follow-up, measured and left open by the 2026-10-05 `commit-msg` slice:
  E2/E3 are un-waivable end-to-end.** `Gate-Override:` now reaches E1 (proved,
  case E4a) and would reach E2/E3 if the gate had a message (proved, case E4c),
  but `.husky/pre-commit` enforces E2/E3 fail-closed with no message and aborts
  first, so a genuinely cross-cutting commit still cannot be waived (case E4b,
  and C4 above). The fix is a decision about **which phase owns E2/E3**, and
  both directions have a cost: keeping them in `pre-commit` means no waiver
  channel, moving them to `commit-msg` means nothing is judged before anything
  is written. That is the ticket owner's call, not a follow-up lane's — see the
  dated decision row for the two options and what each would break.
- **RESOLVED 2026-10-05 by the third slice — the bullet above is discharged, kept
  for the record.** The owner decided it: the binding point moved to
  `commit-msg` and `pre-commit` became advisory, so the second horn of that
  bullet ("nothing is judged before anything is written") turned out to cost
  nothing — the finding is still printed by `pre-commit`, a moment earlier, and
  the gate is read-only so there is nothing to write. E2/E3 are waivable
  end-to-end now: case C4 exits 0 and lands with the reason in the commit
  message, case C4b shows the same fixture was refused before, and cases
  `AC11`/`AC12` keep both halves under `--self-test`.
- **New, and deliberately accepted by that decision: a two-scope-root commit now
  reports `[E2]`/`[E3]` twice in the transcript** — once advisory in
  `pre-commit`, once enforced in `commit-msg` — where it previously reported once.
  The second occurrence is the one that decides and it is the one that names the
  waiver. Self-tests `AC11`/`AC12` bound this: the enforcement cannot quietly
  disappear alongside the advisory report.
- **New, from the closer's brief and NOT acted on:** `AGENTS.md`'s `**Enforcement.**`
  paragraph makes two claims that are false — that the gate is "not yet landed",
  and that it judges the "blanket-add / stash / restore class". It judges a swept
  index (E3) and **cannot detect `git stash` or `git restore` at all**, since
  neither touches the index. `AGENTS.md` is TKT-219a's file and was not edited;
  the recommended replacement wording is in the third-slice Verification section
  for the closer to apply.
