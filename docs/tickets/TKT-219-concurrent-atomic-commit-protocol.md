# Ticket: Concurrency-safe autonomous atomic commits

- **Type:** patch
- **Priority:** P5
- **Tags:** process, devops, architecture
- **Status:** in-progress
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter); architect (pending, TKT-219a + TKT-219c implementers); devops-ci (pending, TKT-219b implementer); devops-qa (pending, static + doc-integrity gate); supervisor (closer)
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
| [TKT-219a](TKT-219a-canonical-rule-text.md) | Canonical protocol text (AGENTS.md, house-rules, dos-and-donts) | architect | open | — |
| [TKT-219b](TKT-219b-commit-time-enforcement-gate.md) | Commit-time enforcement gate + pre-commit wiring | devops-ci | open | — |
| [TKT-219c](TKT-219c-agent-prompt-clause.md) | Clause propagated to all 36 agent prompt files | architect | open | — |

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

- [ ] **AC1 (parent, end-to-end).** In an isolated temp git repo wired to this
      repo's real `scripts/gate-atomic-commit.mjs` and the real `.husky/pre-commit`
      body, a commit created by blanket-staging two unrelated scope roots is
      **blocked**: exit non-zero, stderr names both scope roots. Pass bar:
      `node scripts/gate-atomic-commit.mjs --self-test` exits 0 and its output
      contains a case id proving the blocked case was exercised, plus the
      temp-repo run's exit code and stderr pasted into `## Verification`.
- [ ] **AC2.** Every child (219a, 219b, 219c) is `done` with its own QA row and
      its own landing SHAs recorded in the map above. Pass bar: the map's
      `Landing SHAs` column is non-empty for all three, and each cited SHA
      exists: `git cat-file -t <sha>` exits 0 for each.
- [ ] **AC3.** Each landing commit contains **zero foreign-lane paths**. Pass
      bar: for each cited SHA, `git show --stat --format= <sha>` lists only
      paths inside its child's declared file set — pasted output in
      `## Verification`.
- [ ] **AC4.** Doc-integrity gate green at close. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.
- [ ] **AC5.** No push occurred and no existing commit was rewritten. Pass bar:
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

_(filled at close with pasted command output)_

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-04 | supervisor | Filed TKT-219 + children 219a/219b/219c; opened index rows | `git status --porcelain` at filing = 111 dirty paths, 0 staged — concurrency premise measured, not assumed |
| 2026-10-04 | devops-qa (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending |
| 2026-10-04 | supervisor (pending) | Close verdict + commits: _(SHAs)_ | pending |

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
