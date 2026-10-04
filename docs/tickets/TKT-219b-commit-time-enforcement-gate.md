# Ticket: Commit-time enforcement gate for atomic, scope-disciplined commits

- **Type:** feature
- **Priority:** P5
- **Tags:** devops, process, architecture
- **Status:** open
- **Responsible agent:** devops-ci
- **Agents (lifecycle):** supervisor (author/cutter); devops-ci (pending, implementer); devops-qa (pending, QA + static gate); supervisor (closer) — 2026-10-05 devops-ci IMPLEMENTED: `scripts/gate-atomic-commit.mjs` (gate + `--self-test`, 17 cases green), `scripts/README.md` entry, and `.husky/pre-commit` wiring landed in two commits; SHAs in `## Verification` and the implementer's report. QA and close still pending; `Status` deliberately unchanged.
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

## Acceptance criteria

- [x] **AC1.** The gate runs and self-tests green. Pass bar:
      `node scripts/gate-atomic-commit.mjs --self-test` exits 0 and its stdout
      contains a blocked-case id for E1, E2 and E3 — paste the full output.
- [x] **AC2.** `--help` works. Pass bar:
      `node scripts/gate-atomic-commit.mjs --help` exits 0 and prints usage that
      names every enforced check and the override token — paste the output.
- [ ] **AC3.** The hook is live for every lane. Pass bar:
      `git config core.hooksPath` prints `.husky/_`, and
      `rg -n 'gate-atomic-commit' .husky/pre-commit` exits 0 — paste both.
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

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-04 | devops-qa (pending) | AC1-AC10 evidence | pending |
| 2026-10-04 | devops-qa (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending |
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