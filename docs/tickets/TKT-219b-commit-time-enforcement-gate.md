# Ticket: Commit-time enforcement gate for atomic, scope-disciplined commits

- **Type:** feature
- **Priority:** P5
- **Tags:** devops, process, architecture
- **Status:** open
- **Responsible agent:** devops-ci
- **Agents (lifecycle):** supervisor (author/cutter); devops-ci (pending, implementer); devops-qa (pending, QA + static gate); supervisor (closer)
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

## Acceptance criteria

- [ ] **AC1.** The gate runs and self-tests green. Pass bar:
      `node scripts/gate-atomic-commit.mjs --self-test` exits 0 and its stdout
      contains a blocked-case id for E1, E2 and E3 — paste the full output.
- [ ] **AC2.** `--help` works. Pass bar:
      `node scripts/gate-atomic-commit.mjs --help` exits 0 and prints usage that
      names every enforced check and the override token — paste the output.
- [ ] **AC3.** The hook is live for every lane. Pass bar:
      `git config core.hooksPath` prints `.husky/_`, and
      `rg -n 'gate-atomic-commit' .husky/pre-commit` exits 0 — paste both.
- [ ] **AC4.** A batched commit is refused. Pass bar: inside a throwaway temp repo
      created by the self-test, a commit whose staged set spans two unrelated
      scope roots exits non-zero and its stderr names both roots — paste the
      output (this is AC1's E2 case; cite the case id).
- [ ] **AC5.** A legitimate path-scoped commit in a **dirty** tree is allowed.
      Pass bar: the self-test's dirty-tree case exits 0 — paste the case id and
      its result. This is the anti-wedge AC; if it cannot be made to pass, the
      gate is not shippable and the finding goes back to TKT-219.
- [ ] **AC6.** Internal error fails open, loudly. Pass bar: the self-test's fault
      case exits 0 and its stderr contains the loud banner — paste the output.
- [ ] **AC7.** Fast enough to sit in every commit. Pass bar:
      `time node scripts/gate-atomic-commit.mjs --help` reports well under 2
      seconds on this repo's 111-dirty-path tree — paste the timing.
- [ ] **AC8.** The gate writes nothing and reaches no network. Pass bar: `rg -n
      'writeFile|appendFile|createWriteStream|fetch\(|https?://' scripts/gate-atomic-commit.mjs`
      exits 1 (no match), and the file imports only `node:` builtins plus
      `child_process` — paste both outputs.
- [ ] **AC9.** `scripts/README.md` documents it. Pass bar:
      `rg -n 'gate-atomic-commit' scripts/README.md` exits 0 — paste the output.
- [ ] **AC10.** Doc-integrity gate green. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.

## Verification

_(fill at close)_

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