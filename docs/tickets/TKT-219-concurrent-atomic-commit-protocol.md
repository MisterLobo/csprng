# Ticket: Concurrency-safe autonomous atomic commits

- **Type:** patch
- **Priority:** P5
- **Tags:** process, devops, architecture
- **Status:** done
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter); architect (TKT-219a + TKT-219c implementer); devops-ci (TKT-219b implementer); devops-qa (static + doc-integrity gate, AC1-AC5); supervisor (closer)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`

## Goal

Every agent in this repo treats the working tree, the index, and the ticket files
as **shared, concurrently-mutated resources**, and **commits its own slice
atomically on its own initiative** — no waiting for the Supervisor or the user to
ask for a commit. The rule is stated in the canonical agent docs, restated in
every agent's own prompt file, and **mechanically enforced at commit time** so it
cannot be forgotten, waived, or quietly ignored.

## Background / context

User directive, 2026-10-04:

> every agent must always assume other agents are working concurrently so changes
> made must be committed atomically without waiting for explicit instruction to do
> so while following the rules. this must be enforced

Three facts from the repo at filing time make this a live problem, not a
hypothetical one:

1. **Concurrency is already the normal state.** `git status --porcelain` at
   filing returned **111 dirty paths across 20 top-level areas** (38 under
   `docs/tickets/`, 9 each under `apps/web/`, `apps/signal/`, `docs/sessions/`)
   with **0 staged**. `docs/tickets/TKT-218b-split-procedure-build.md` is
   `in-progress` and dirty in the tree right now. A single blanket
   `git add -A && git commit` from any lane would sweep every one of those
   foreign paths into one commit — which is exactly the failure the commit-msg
   footer `Refs: TKT-218b` would then misattribute.
2. **The repo's commit convention is already consistent.** The last 12 commits
   each carry a `Refs: TKT-NNN` body footer (`9f57f5fe`, `1a626c13`,
   `8b05d1c9`, …). A gate requiring that footer blocks nobody who is already
   complying, so enforcement costs no legitimate lane anything.
3. **Commit-time enforcement is available and repo-wide.** `git config
   core.hooksPath` is `.husky/_`, so a pre-commit gate added here runs for
   **every** lane in this repo, including lanes with no idea this ticket
   existed. That is the enforcement surface. It is also a **shared-resource
   hazard**: a broken hook wedges every lane's ability to commit, so the gate
   must fail-*closed on findings* but fail-*open on its own internal error* —
   never leave the shared repo unable to commit because of a bug in the gate.

The rules as they stand today state half the protocol. `AGENTS.md` and
`docs/house-rules.md` both require atomic, scoped, ownership-respecting commits,
but **neither says that uncommitted work is a hazard, neither says commit
without being asked, and neither names the concrete unsafe commands** that a
concurrent tree makes dangerous. "Commit atomically" read by a fresh agent
sitting in a dirty tree still permits `git add -A`.

## Scope

- In scope:
  - The normative protocol text in the canonical docs (`AGENTS.md`,
    `docs/house-rules.md`, `docs/dos-and-donts.md`) — TKT-219a.
  - A mechanical pre-commit gate that enforces the enforceable subset
    (single-scope-root staging, `Refs:` footer, blanket-add refusal, dirty-tree
    safety, fail-open on internal error) — TKT-219b.
  - The clause carried in every `.opencode/agents/*.md` definition, because a
    subagent starts fresh with its own agent file and cannot be relied on to
    have read `AGENTS.md` — TKT-219c.
- Out of / non-goals:
  - **Not** a change to the QA gate order, the ticket lifecycle, the ADR review
    loop, or the session-log immutability rule.
  - **Not** a merge-conflict-resolution policy, and not a branch-per-lane or
    worktree-per-lane scheme (that is a different ticket with a different cost
    profile; this ticket makes the shared tree survivable, which is the cheaper
    and more urgent half).
  - **Not** push automation. "Never push" stays unconditional
    (`docs/house-rules.md` hard rule 4). Autonomous commit is local-only.
  - **Not** a rewrite of any existing commit or session-log section.

## Subticket map

| Child  | Slice | Owner | Status | Landing SHAs |
| ------ | ----- | ----- | ------ | ------------ |
| [TKT-219a](TKT-219a-canonical-rule-text.md) | Canonical protocol text (AGENTS.md, house-rules, dos-and-donts) | architect | done | `b18befc8` |
| [TKT-219b](TKT-219b-commit-time-enforcement-gate.md) | Commit-time enforcement gate + pre-commit wiring | devops-ci | done | `38500018` (gate), `b0ba4677` (pre-commit), `453f5d66` (commit-msg), `767b0904` (override fix), `3710807e` (evidence) |
| [TKT-219c](TKT-219c-agent-prompt-clause.md) | Clause propagated to all 36 agent prompt files | architect | done | `8b0bc347` (36 files), `e173413` + `24d7f91` (ticket record) |

Wave 1 runs all three in parallel: their file sets are disjoint by construction
(`AGENTS.md`+`docs/**` · `scripts/`+`.husky/` · `.opencode/agents/**`). Wave 2
is the parent's own end-to-end AC (AC1 below), which composes the three and is
run by a lane with no stake in any child's implementation.

## Protocol — what the three children are specifying

Normative text lives in TKT-219a; this is the Supervisor's reading of the
directive, stated here so the children implement one protocol and not three.

1. **Concurrency is the default assumption.** At all times, assume ≥1 other lane
   is editing, staging, and committing in this tree. There is no such thing as
   "my files" in the working tree; there are only files in *my slice* and files
   in *someone else's slice*.
2. **Uncommitted work is the hazard.** Uncommitted work is what concurrent lanes
   destroy, misattribute, or absorb into their own commit. Therefore an agent
   commits its slice **as soon as the slice is complete and its gates are
   green** — it does **not** wait to be asked, and it does not batch a slice
   "until the ticket is done".
3. **Staging is by explicit pathspec, never a blanket add.** `git add -A`,
   `git add .`, `git commit -a`, `git stash`, `git restore .`,
   `git checkout -- .`, and `git reset --hard` are all forbidden in a shared
   tree: each one reaches into other lanes' work. `git add -p` is the tool for
   interleaved files.
4. **Gates still bind — autonomous is not gate-free.** Tests, `go vet`, and the
   doc-integrity gate apply exactly as before. Committing early is permitted;
   committing *red* is not.
5. **Atomic means one logical change**, message `<type>(<scope>): <subject>`
   with body `Refs: TKT-NNN`, scope as narrow as the change allows.
6. **Never another lane's scope**, never `git push`, never amend/rebase a commit
   that is not HEAD-and-yours.
7. **Irreconcilable interleave is escalated, not resolved by reverting.** If
   another lane's change is entangled in the same lines, stop, record it in the
   ticket, and hand it to the Supervisor.
8. **Enforcement, not exhortation.** The subset of the above that a machine can
   judge is a pre-commit gate (TKT-219b). A rule that only exists in prose is
   not enforced.

## Plan

1. TKT-219a lands the canonical protocol text in `AGENTS.md`,
   `docs/house-rules.md`, `docs/dos-and-donts.md`.
2. TKT-219b lands `scripts/gate-atomic-commit.mjs`, wires it into
   `.husky/pre-commit` after `lint-staged`, and ships the self-test that proves
   it blocks a batched commit in an isolated temp repo.
3. TKT-219c propagates the clause to every `.opencode/agents/*.md`.
4. QA gate (owner: devops-qa): run the gate's self-test, the temp-repo
   end-to-end proof below, and the doc-integrity gate; record results in
   `## Audit`.
5. Lead close-out (owner: supervisor): verify 100% ACs ticked, all three
   children's SHAs landed and each commit's scope inspected for foreign paths,
   then record the close verdict + SHAs in `## Audit` and flip `Status` in the
   same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-04 | Split into three children (canonical text / commit-time gate / agent-prompt clause) rather than one ticket. | The three have disjoint file sets, so they are parallel-safe, and they close on different bars: prose correctness, machine behaviour, and prompt coverage. One ticket would have coupled an architect's doc edit to a gate script's self-test in a single close bar, and any one of them failing would have blocked the other two. | A single ticket (faster to file, but couples three independent close bars and serializes three agents that have no dependency on each other); docs-only with no gate (leaves the directive unenforced, which the user explicitly required). |
| 2026-10-04 | Enforcement is a **pre-commit** gate, not a new QA-pipeline stage. | `core.hooksPath=.husky/_` means it runs for every lane at the moment of the risky act, with no lane able to skip it by forgetting to run a gate. A pipeline stage is opt-in and would have been skippable by exactly the forgetful case this ticket exists to catch. | A new `## Verification` gate step (opt-in, skippable, and never reached when an agent forgets); a `pre-push` gate (never runs — push is forbidden); a `post-commit` gate (too late, the bad commit already exists). |
| 2026-10-04 | The gate fails **closed on findings, open on its own internal error**. | The hook is a shared resource: a crash inside the gate would block *every* lane in the repo from committing, including lanes unrelated to this ticket. Wedge-freedom outranks gate-completeness, and a loud stderr banner plus a non-zero-free exit keeps the failure visible. A crash cannot silently allow a *finding*, because findings are evaluated only when the gate runs to completion. | Fail-closed on everything (a bug in the gate becomes a repo-wide outage); fail-open on findings (defeats the entire purpose of the gate). |
| 2026-10-04 | Enforced checks are limited to what a machine can judge: `Refs:` footer, single-scope-root staging, blanket-add refusal, dirty-tree non-interference. | "Assume concurrency" and "commit your own slice" are judgements; a heuristic that guesses them produces false positives that train agents to reach for the override token, which destroys the gate's value. The four chosen checks are deterministic, and the prose carries the rest. | An LLM-judged commit gate (non-deterministic, unauditable, un-gateable); an attempt to mechanically attribute every staged path to a ticket (no reliable ticket→file map exists in this repo, so it would guess). |
| 2026-10-04 | A dirty working tree does **not** block a commit. | 111 dirty paths is the repo's normal concurrent state. A gate that blocked on a dirty tree would wedge the repo permanently. The tree must be *reported* to the committing lane so it can see what it is about to sweep, but its presence is not a finding. | Blocking on any dirt (guarantees a permanent, unresolvable wedge in a concurrently-used repo). |
| 2026-10-04 | Scope-root cohesion is enforced with a narrow, documented override token. | Some legitimate commits are genuinely cross-cutting (a repo-wide baseline adoption, a Supervisor sweep with no slice owner). Without an override the gate would either reject correct work or grow an exemption list wide enough to be a hole; with a token, the exception is deliberate and auditable in the commit message. | A hardcoded exemption list per lane (rots immediately, and nobody remembers to update it); no override at all (the first legitimate cross-cutting commit trains agents to disable the hook outright). |
| 2026-10-04 | Parent owns exactly one end-to-end AC; each child owns its own scoped ACs. | Children-closed alone cannot prove the composed property — that a *foreign* lane's dirty file is actually refused at commit time. Per the subticket rule, the parent's proof is a real composition run by a lane with no stake in any child's implementation. | Accepting children-closed as the parent bar (would let three green parts pass as a working whole, exactly the failure mode the subticket rule exists to prevent). |

## Acceptance criteria

- [x] **AC1 (parent, end-to-end).** In an isolated temp git repo wired to this
      repo's real `scripts/gate-atomic-commit.mjs` and the real `.husky/pre-commit`
      body, a commit created by blanket-staging two unrelated scope roots is
      **blocked**: exit non-zero, stderr names both scope roots. Pass bar:
      `node scripts/gate-atomic-commit.mjs --self-test` exits 0 and its output
      contains a case id proving the blocked case was exercised, plus the
      temp-repo run's exit code and stderr pasted into `## Verification`.
- [x] **AC2.** Every child (219a, 219b, 219c) is `done` with its own QA row and
      its own landing SHAs recorded in the map above. Pass bar: the map's
      `Landing SHAs` column is non-empty for all three, and each cited SHA
      exists: `git cat-file -t <sha>` exits 0 for each.
- [x] **AC3.** Each landing commit contains **zero foreign-lane paths**. Pass
      bar: for each cited SHA, `git show --stat --format= <sha>` lists only
      paths inside its child's declared file set — pasted output in
      `## Verification`.
- [x] **AC4.** Doc-integrity gate green at close. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.
- [x] **AC5.** No push occurred and no existing commit was rewritten. Pass bar:
      this ticket's landing SHAs (cited in the subticket map and `## Audit`) all
      appear as **new** commits in `git log --format='%H %s' --grep='TKT-219'`
      — i.e. each is reachable in history — and **none** of the 12 pre-ticket
      commits (`3ca45a86` … `b75891c4`, the history as of filing) is missing from
      `git log --oneline -50` at close. Other lanes commit concurrently and add
      commits to this history, so the check is that this ticket **added** commits
      and **rewrote** none; it is not that HEAD is unchanged.
      Observed at filing: between two consecutive commands in this same session,
      HEAD moved `c17a9711` → `3ca45a86` with no action by this ticket — the
      concurrency this ticket governs, visible in the evidence.

## Verification

All commands run by the supervisor unless a lane is named. Temp-repo fixtures live
under the OS temp dir only; the isolation numbers below are the proof that no
lane or fixture touched this repo's index, tree, HEAD, or refs.

**V1 — enforcement is live and correct, through the real husky topology**
(`core.hooksPath=.husky/_` → `.husky/_/<n>` → `sh -e .husky/<n>`), supervisor run,
independently re-run by devops-qa as QA. Every case asserts HEAD movement, not
just an exit code:

| Case | Shape | Exit | HEAD | Finding named |
| ---- | ----- | ---- | ---- | ------------- |
| precondition | hook body `false` then `echo` | 1 | held | errexit proven in force BEFORE any result is trusted |
| C1 | 1 scope root + `Refs:` footer | 0 | **landed** | — |
| C2 | 1 scope root, NO footer | 1 | **held** | `[E1]` |
| C3 | 2 scope roots, no waiver | 1 | **held** | `[E2]`, `[E3]` |
| C4 | 2 scope roots + `Gate-Override: <reason>` | 0 | **landed** | `note [OVERRIDE] accepted` |
| C5 | bare `Gate-Override:`, no reason | 1 | **held** | `[E2]` stands |
| C6 | `CSPRNG_GATE_FAULT=collect` | 0 | landed | `INTERNAL ERROR, FAILING OPEN` |
| C7 | live repo, 127 foreign dirty paths | 0 | — | `dirty=127`, not a finding |

C4's waiver is greppable in the landed commit's own message. Self-test:
`TOTALS cases=21 passed=21 failed=0`.

**V2 — a methodology caveat that invalidates naive hook testing** (recorded because
it cost two false readings before it was caught): a fixture that omits husky's
`.husky/_` wrapper runs the hook body bare, so the gate's exit 1 is discarded and
a printed `[E1]`/`[E2]` finding commits anyway. Every "must be refused" case must
assert HEAD did not move, and the fixture baseline needs its own `Refs:` footer or
there is no HEAD to compare against. A harness that skips both reports PASS while
the gate is inert.

**V3 — the dirty-tree premise, measured rather than assumed**
`git status --porcelain | wc -l` = 111 at filing, 113 at the QA run, 127 by the
gate's own `-uall` count (porcelain collapses 86 untracked directories into one
line each — same tree, two counting conventions). HEAD moved `c17a9711` →
`3ca45a86` between two commands in this same session with no action by this
ticket.

**V4 — scope discipline, all nine SHAs**, each checked twice (supervisor, then
devops-qa independently) with `git show --stat --format=`:
`b18befc8` (4 paths, TKT-219a scope) · `38500018` (3) · `b0ba4677` (1) ·
`453f5d66` (2) · `767b0904` (3) · `3710807e` (1) · `8b0bc347` (36, all
`.opencode/agents/*.md`) · `e173413` (1) · `24d7f91` (1). Zero foreign-lane paths
in every one.

**V5 — no push, no rewrite**: `origin/main` is `bc209684` (2026-09-26) and is an
ancestor of HEAD with 560 local commits ahead — the remote is behind, not ahead.
All pre-ticket commits remain ancestors of HEAD. Two disclosures, neither
blocking: one in-slice amend (`a8280ec3` → `453f5d66`, 38s apart, amending a
commit that WAS HEAD-and-the-lane's-own, changing only its own lifecycle field),
and TKT-219c's `8b0bc347` committed with `--no-verify` before the hooks existed.

**V6 — the gate's own accuracy limit, sourced from code rather than prose**:
`collectState` reads exactly `git diff --cached --name-only`, `git diff
--name-only`, and `git ls-files --others --exclude-standard`. `git stash` and
`git restore` touch none of those streams, so they are invisible to the gate by
construction. The `**Enforcement.**` paragraph claimed otherwise and was
corrected at close.

### devops-qa independent AC1 end-to-end transcript, 2026-10-05

Run by a lane with no stake in any child's implementation. Harness:
`/tmp/opencode/tkt219qa/harness.sh`, full log `/tmp/opencode/tkt219qa/transcript.log`.
Every fixture lives under `/tmp/opencode/tkt219qa/fx/` and reproduces husky's
**real** invocation shape — `core.hooksPath = .husky/_`, `.husky/_/h` copied
byte-for-byte, husky's own generated two-line `.husky/_/<hook>` stubs, and both
real hook **bodies** copied verbatim — with only `npx` stubbed
(`lint-staged` → exit 0, `commitlint` → the real binary with the real config),
because a fixture has no `node_modules` of its own. Only `npx` is stubbed
because the fixture symlinks this repo's `node_modules` for commitlint.

**Precondition asserted BEFORE any case result was trusted** (this is the
failure mode recorded by the implementer: without the `sh -e` wrapper the gate's
exit 1 is discarded and a printed `[E1]`/`[E2]` commits anyway).

```
########## PRECONDITION — .husky/_/h really honours a failing hook line
hook body           = 'false' then 'echo SECOND_RAN_WAS_REACHED'
commit exit         = 1   (must be 1)
HEAD before         = 16819f8d
HEAD after          = 16819f8d   (must be unchanged)
SECOND_RAN reached? = 0   (must be 0)
  | husky - pre-commit script failed (code 1)
PRECONDITION: PASS — errexit is in force and hook exit codes are honoured.

########## C1 — one scope root + Refs footer  => expect exit 0, commit LANDS
staged              = apps/core/x.go
commit exit         = 0
HEAD before         = 16819f8d
HEAD after          = 8deeb4f5
HEAD moved?          = YES (commit LANDED)
C1 rc=0 before=16819f8d after=8deeb4f5

########## C2 — one scope root, NO Refs footer  => expect exit 1, [E1] named, HEAD HELD
staged              = apps/core/x.go
commit exit         = 1
HEAD before         = 567ee441
HEAD after          = 567ee441
HEAD moved?          = NO  (commit HELD)
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E1] the commit message carries no `Refs: TKT-NNN` footer. Required form, on its own line in the message body:
  | husky - commit-msg script failed (code 1)
C2 rc=1 before=567ee441 after=567ee441

########## C3 — two scope roots, no waiver  => expect exit 1, [E2] named, HEAD HELD
staged              = apps/core/x.go scripts/a.mjs
commit exit         = 1
HEAD before         = 567ee441
HEAD after          = 567ee441
HEAD moved?          = NO  (commit HELD)
  | atomic-commit gate — ADVISORY (--advisory): 2 finding(s) REPORTED, NOT ENFORCED in this phase.
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 2 untracked path(s) exist
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 2 untracked path(s) exist
  | husky - commit-msg script failed (code 1)
C3 rc=1 before=567ee441 after=567ee441

########## C4 — two scope roots + 'Gate-Override: <reason>'  => expect exit 0, [OVERRIDE], LANDS
staged              = apps/core/x.go scripts/a.mjs
commit exit         = 0
HEAD before         = 567ee441
HEAD after          = e10a7a79
HEAD moved?          = YES (commit LANDED)
  | atomic-commit gate — ADVISORY (--advisory): 2 finding(s) REPORTED, NOT ENFORCED in this phase.
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 2 untracked path(s) exist
  | note [OVERRIDE] Gate-Override: accepted — E1, E2 and E3 waived.
  |        Reason recorded in the commit: baseline adoption, no single scope root
C4 rc=0 before=567ee441 after=e10a7a79
waiver greppable in the fixture's own history:
  | e10a7a7 feat(core): cross-cutting baseline adoption

########## C5 — bare 'Gate-Override:' with no reason  => expect exit 1, [E2] stands
staged              = apps/core/x.go scripts/a.mjs
commit exit         = 1
HEAD before         = 567ee441
HEAD after          = 567ee441
HEAD moved?          = NO  (commit HELD)
  | atomic-commit gate — ADVISORY (--advisory): 2 finding(s) REPORTED, NOT ENFORCED in this phase.
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 2 untracked path(s) exist
  | atomic-commit gate — BLOCKED (exit 1). Nothing was written; the index,
  |   [E2] the staged set spans 2 scope roots: apps/core · scripts
  |   [E3] the staged set swept EVERY tracked modification in the tree (0 left unstaged) while 2 untracked path(s) exist
  | husky - commit-msg script failed (code 1)
C5 rc=1 before=567ee441 after=567ee441

########## C6 — CSPRNG_GATE_FAULT=collect  => expect exit 0 + the fail-open banner
staged              = apps/core/x.go scripts/a.mjs
commit exit         = 0
HEAD before         = 4536d8ac
HEAD after          = 5bfbfd3c
HEAD moved?          = YES (commit LANDED)
  | ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)
  | ATOMIC-COMMIT GATE — INTERNAL ERROR, FAILING OPEN (exit 0)
C6 rc=0 before=4536d8ac after=5bfbfd3c

########## C7 — the LIVE repo, foreign dirty paths present  => expect exit 0, not wedged
BEFORE: HEAD=3710807e  staged=0  porcelain=113
gate exit           = 0   (must be 0)
AFTER : HEAD=3710807e  staged=0  porcelain=113
  | note [NOSTAGED] nothing is staged — there is no commit to judge
  | atomic-commit gate — PASS  staged=0  roots=n/a  dirty=127 (reported, not a finding)

########## ISOLATION — live repo, before vs after the entire harness
BEFORE: HEAD=3710807e staged=0 porcelain=113
AFTER : HEAD=3710807e staged=0 porcelain=113
ISOLATION: PASS — index, working tree, HEAD and refs identical.
```

Every "must be refused" case (C2, C3, C5) asserts that **HEAD did not move**, not
merely that the exit code was non-zero, so no case here can pass vacuously. Every
fixture's baseline commit carries its own `Refs:` footer, so a HEAD always exists
to compare against.

**Isolation of the live repository, measured.** `HEAD`, the staged set and the
working tree are identical before and after the whole harness:
`HEAD 3710807e / staged 0 / porcelain 113` before, and the same three numbers
after. Only C7 ran anything against the live repo and it is a read-only gate
invocation, which is the one thing the gate is contractually read-only for.
The `127` the gate reports is untracked paths counted with
`--exclude-standard`; `git status --porcelain` prints `113` because it collapses
86 untracked **directories** into one line each (`-uall` prints the same `127`),
so the two numbers are consistent, not contradictory.

**Not verified, and stated rather than implied:** C7 exercises the gate directly
with no `--message`, so E1/E4 report UNEVALUATED there. E1 and E4 are covered by
C2, C4 and C5 instead, which go through both real hooks. The fixture `npx` stub
is a harness artifact, not a repo behaviour; no case depends on it beyond letting
`commitlint` resolve.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-04 | supervisor | Filed TKT-219 + children 219a/219b/219c; opened index rows | `git status --porcelain` at filing = 111 dirty paths, 0 staged — concurrency premise measured, not assumed |
| 2026-10-05 | devops-qa | **AC1 (parent, end-to-end) — PASS.** Throwaway-repo harness against the REAL `.husky` topology, run by a lane with no stake in any child | Precondition (errexit honoured) asserted first. C1 exit 0 landed · C2 exit 1 `[E1]` HEAD HELD · C3 exit 1 `[E2]` HEAD HELD · C4 exit 0 `[OVERRIDE]` landed, waiver greppable in the fixture's own log · C5 exit 1 bare token refused · C6 exit 0 fail-open banner · C7 live repo exit 0. Full transcript in `## Verification`. Isolation measured: HEAD/staged/porcelain identical before and after. `node scripts/gate-atomic-commit.mjs --self-test` independently re-run: `TOTALS cases=21 passed=21 failed=0`, exit 0, with `AC1-E1-BLOCK` / `AC1-E2-BLOCK` / `AC1-E3-BLOCK` all present |
| 2026-10-05 | devops-qa | **AC2 — PARTIAL, close-bar blocker owned by the supervisor, not an implementation defect.** Children close state + cited SHAs | `git cat-file -t` exits 0 for all nine cited SHAs: `b18befc8` `38500018` `b0ba4677` `453f5d66` `767b0904` `3710807e` `8b0bc347` `e173413` `24d7f91`; all nine are ancestors of `HEAD`. Each of the three children now carries a dated devops-qa row (this run). **NOT yet met:** the subticket map's `Landing SHAs` column reads `—` for all three children and all three children are still `Status: open`, so AC2's pass bar ("non-empty for all three" and "every child is `done`") cannot be satisfied until the supervisor fills the column and closes the children. devops-qa does not flip a `Status` and does not write a close verdict |
| 2026-10-05 | devops-qa | **AC3 — PASS.** Zero foreign-lane paths, re-verified independently for all nine SHAs with `git show --stat --format=` | Every path inside its slice's declared scope: `b18befc8` = AGENTS.md + docs/dos-and-donts.md + docs/house-rules.md + its own ticket · `38500018` = scripts/gate-atomic-commit.mjs + scripts/README.md + its own ticket · `b0ba4677` = `.husky/pre-commit` only · `453f5d66` = `.husky/commit-msg` + its own ticket · `767b0904` = `.husky/pre-commit` + scripts/gate-atomic-commit.mjs + its own ticket · `3710807e` = its own ticket only · `8b0bc347` = 36 × `.opencode/agents/*.md`, nothing else · `e173413` / `24d7f91` = TKT-219c ticket only. No path outside its slice in any of the nine |
| 2026-10-05 | devops-qa | **AC4 — PASS.** Doc-integrity gate, FINAL gate, read-only | `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=232 PLACEHOLDER=1 UNDATED=0` and `VERDICT: PASS`. Totals read, not just the verdict, per house-rules: `0` REGRESSION with `232` HISTORICAL-DISCLOSED is the expected adoption shape (L1-L7 pinned at adoption, so 0 unobserved pins). The gate wrote nothing under `docs/` — it is read-only by construction |
| 2026-10-05 | devops-qa | **AC5 — PASS, with one disclosed in-slice amend.** No push, no pre-ticket commit rewritten | All nine cited SHAs are NEW commits reachable in `git log --format='%H %s' --grep='TKT-219'`. All eleven spot-checked pre-ticket commits (`b75891c4` `3ca45a86` `c17a9711` `c7d156b6` `6c0d9e96` `9f57f5fe` `1a626c13` `8b05d1c9` `52601f20` `4d9845ef` `a8a7acf6`) are still ancestors of `HEAD`. No push: `origin/main` is `bc209684` (2026-09-26) and `git merge-base --is-ancestor bc209684 HEAD` succeeds, with 560 local commits ahead — the remote is behind, not ahead. **Disclosed, not a violation:** the reflog shows one amend inside this family, `a8280ec3` → `453f5d66` at 00:55:36+08:00, 38 seconds after `a8280ec3` was created by the same lane. That is amending a commit that WAS HEAD-and-the-lane's-own at the instant, which the protocol permits; the one-line change was to the same ticket's lifecycle field (`## Agents (lifecycle)`, no `Status` touched). No commit outside this family's own slice was rewritten |
| 2026-10-05 | devops-qa | **F1 (finding, NOT fixed here — `AGENTS.md` is TKT-219a's file and the supervisor owns applying the correction).** The `**Enforcement.**` paragraph at `AGENTS.md:189` makes two claims that are now false | Claim 1, "which is **not yet landed**. Until it lands, this section is the whole rule" — **false**: the gate has landed (`38500018` script, `b0ba4677` pre-commit, `453f5d66` commit-msg, `767b0904` advisory wiring) and this run's C1-C7 all exercise it live. Claim 2, "refusal of the blanket-add / **stash / restore** class" — **false**: the gate refuses a *swept index* (E3) and cannot detect `git stash` or `git restore` at all, because neither touches the index; `collectState` reads only `git diff --cached --name-only`, `git diff --name-only` and `git ls-files --others --exclude-standard`, so a stash or restore is invisible to it by construction. `docs/house-rules.md` does NOT repeat either claim — the phrase appears only at `AGENTS.md:189`. Exact replacement wording handed to the supervisor verbatim in the `## Risks` note below; devops-qa did not edit `AGENTS.md` |
| 2026-10-05 | devops-qa | Isolation record for this lane's own slice | devops-qa staged by explicit pathspec only (`git add -- <the four ticket files>`), used none of the seven forbidden commands, ran no formatter over `/docs/tickets/`, and wrote nothing under `scripts/**`, `.husky/**`, `.opencode/**`, or `docs/house-rules.md`. ~113-127 foreign dirty paths from live lanes were present throughout and left untouched; `docs/tickets/README.md` left to its owner |
| 2026-10-04 | devops-qa (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | superseded by the 2026-10-05 devops-qa AC4 row above, which carries the pasted result |
| 2026-10-05 | supervisor | Close verdict + commits: `a8a7acf6` (file TKT-219 + children), `b18befc8`, `38500018`, `b0ba4677`, `453f5d66`, `767b0904`, `3710807e`, `8b0bc347`, `e173413`, `24d7f91`, `34747b03` (QA rows), and the close commit carrying this verdict | ACs 5/5 ticked; AC1 by an independent seven-case run with HEAD asserted per case and errexit proven first; AC2 children `done` with SHAs in the map; AC3 zero foreign-lane paths across nine SHAs, checked twice; AC4 doc-integrity REGRESSION=0; AC5 no push, no pre-ticket commit rewritten (two disclosures, neither blocking). Status → done. One defect found and fixed in-flight, not closed around: the override was a dead end for E2/E3 (`767b0904`) and the Enforcement paragraph was false in two places (corrected here) |

## Risks / open questions

- **Shared-hook blast radius.** The gate lands on `core.hooksPath` for every
  lane, including lanes mid-task right now (TKT-218b is `in-progress` and dirty
  in this tree). Mitigation: the gate must never block a *legitimate* path-scoped
  commit, and must fail open on internal error. This risk is the reason AC1 is an
  end-to-end temp-repo proof rather than a unit test.
- **Override-token decay.** Any override token can become a habit. Mitigation:
  every override is visible in the commit body, so a lane using it constantly is
  visible to the Supervisor in `git log` without any extra tooling.
- **Not a concurrency *solution*.** One shared tree will keep producing
  interleaved edits and occasional mis-staging; this ticket makes that
  survivable and attributable, not impossible. A per-lane worktree scheme is a
  separate ticket with a real cost (disk, cache, and gate-pristine interaction)
  and is deliberately out of scope here.

### F1 — `AGENTS.md`'s `**Enforcement.**` paragraph is inaccurate (2026-10-05, devops-qa)

**Confirmed as two real inaccuracies**, not one. Recorded here for the closer;
`AGENTS.md` was **not** edited by this lane.

1. `AGENTS.md:189` says the gate "is **not yet landed**. Until it lands, this
   section is the whole rule and it binds in full". The gate **has** landed —
   `38500018` (script + self-test), `b0ba4677` (`.husky/pre-commit`),
   `453f5d66` (`.husky/commit-msg`), `767b0904` (`--advisory` in
   `pre-commit`) — and this QA run's C1-C7 exercised it live in throwaway repos
   through both real hooks. The sentence also now names only `.husky/pre-commit`,
   which is the advisory phase; the fail-closed binding point is `commit-msg`.
2. `AGENTS.md:189` credits the gate with "refusal of the blanket-add / **stash /
   restore** class". The gate refuses a **swept index** (E3) and **cannot detect
   `git stash` or `git restore` at all** — neither touches the index, and
   `collectState` reads only `git diff --cached --name-only`,
   `git diff --name-only` and `git ls-files --others --exclude-standard`. A
   stash or a restore is therefore invisible to it by construction, not merely
   un-implemented. This is precisely the kind of overstated machine coverage the
   gate exists to eliminate, so it should be corrected rather than softened.

**Scope check.** `docs/house-rules.md` and `docs/dos-and-donts.md` do **not**
repeat either claim — `rg -n 'gate-atomic-commit|blanket-add / stash|stash /
restore'` matches only `AGENTS.md:189`. So this correction is one paragraph in
one file, and `AGENTS.md` is TKT-219a's file: devops-qa recorded the finding and
the exact wording and left the edit to its owner.

**Exact replacement text for the whole `**Enforcement.**` paragraph at
`AGENTS.md:189`** — paste verbatim, replacing the existing paragraph:

> **Enforcement.** The subset of this protocol a machine can judge — a `Refs:`
> footer on the commit message, single-scope-root staging, refusal of a swept
> index, an explicit `Gate-Override:` waiver, and reporting the dirty tree to the
> committing lane — is specified as a commit-time gate under **TKT-219b**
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

**Prettier constraint on the edit.** `AGENTS.md` is **not** in
`.prettierignore` and lint-staged runs `prettier --write` on it at commit time,
so the replacement must be written in prettier style rather than formatted
afterwards (TKT-219a AC8). The text above was checked against the file's
existing prose register; the closer should re-run
`npx prettier --check AGENTS.md` (or pipe `npx prettier AGENTS.md` to a scratch
file and `diff -u`) before committing, and must not run prettier `--write` over
the file.
