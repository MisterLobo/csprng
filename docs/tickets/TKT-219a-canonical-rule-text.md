# Ticket: Canonical protocol text — concurrency-safe autonomous atomic commits

- **Type:** docs
- **Priority:** P5
- **Tags:** process, docs, architecture
- **Status:** open
- **Responsible agent:** architect
- **Agents (lifecycle):** supervisor (author/cutter); architect (pending, implementer); devops-qa (pending, doc-integrity gate); supervisor (closer)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **Parent:** [TKT-219](TKT-219-concurrent-atomic-commit-protocol.md)

## Goal

The canonical agent documents — `AGENTS.md`, `docs/house-rules.md`,
`docs/dos-and-donts.md` — state, in normative form and without contradiction,
that every agent must assume other agents are working concurrently and must
commit its own slice atomically **on its own initiative, without waiting to be
asked**, while every existing rule still binds.

## Background / context

The current text requires atomic, scoped, ownership-respecting commits
(`AGENTS.md` "Commit ownership", `docs/house-rules.md:34-35`) but omits the three
things that make those words actionable in a shared tree:

- It never says **concurrency is the default assumption**.
- It never says **commit without being asked** — a fresh agent reading only the
  current text is licensed to sit on a finished, gated slice indefinitely.
- It never names the **concrete unsafe commands** (`git add -A`, `git add .`,
  `git commit -a`, `git stash`, `git restore .`, `git checkout -- .`,
  `git reset --hard`), each of which reaches into other lanes' work.

The harness's own default guidance ("only commit when explicitly requested")
also sits in tension with the user's standing directive. A fresh agent needs the
override stated plainly in the canonical doc, or the harness default wins by
default. See TKT-219's Protocol section for the eight numbered elements this
ticket must land.

## Scope

- In scope:
  - `AGENTS.md` — a new top-level section for the concurrency + autonomous-commit
    protocol, and any correction to the "Commit ownership" bullet so the two do
    not read as contradicting each other.
  - `docs/house-rules.md` — new bullets under `### All Agents`, plus a row in the
    forbidden-rules table for the blanket-add/stash/restore class.
  - `docs/dos-and-donts.md` — the mirrored ✅ / ❌ one-liners.
  - `_Last updated:` date lines in the two files that carry them, if this
    repository's convention requires it.
- Out of / non-goals:
  - `.opencode/agents/*.md` — that is TKT-219c, a different lane with a
    different file set. Do not touch it here.
  - `scripts/` and `.husky/` — that is TKT-219b.
  - `docs/architecture/**` — architecture docs are design/spec-only per
    `AGENTS.md`; a process protocol belongs in the canonical agent docs, not
    there. Do not create an architecture doc for this.
  - Any session-log section, any existing commit, any other ticket file.

## Plan

1. Read TKT-219's Protocol section and the current wording of all three target
   documents before editing anything.
2. Draft the `AGENTS.md` section; make the autonomous-commit element explicit
   enough that it overrides the harness default without arguing with it.
3. Mirror into `docs/house-rules.md` (All Agents bullets + forbidden table row)
   and `docs/dos-and-donts.md` (✅ + ❌), keeping each doc's existing register —
   house-rules is terse normative bullets, dos-and-donts is a glanceable list.
4. Self-review for internal contradiction against the rest of `AGENTS.md`,
   especially the QA-gate sequence (committing early is fine, committing red is
   not) and hard rule 4 (never push — autonomy is local-only).
5. QA gate (owner: devops-qa): run every command in the ACs verbatim and record
   results in `## Audit`.
6. Lead close-out (owner: supervisor): tick ACs, inspect the landing SHA's file
   list for foreign paths, record the verdict + SHA, flip `Status` in the same
   commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-04 | The protocol gets its own top-level section in `AGENTS.md` rather than being folded into the existing "Commit ownership" bullet. | The existing bullet is one sentence inside a list of workflow rules; a reader scanning it would not see a concurrency protocol, and the directive's whole point is that it be unmissable. A named section can also be pointed at by TKT-219c's per-agent clause and by TKT-219b's gate output, which a sentence in a list cannot. | Folding into the existing bullet (invisible to a scanning reader, and the two directives would blur together); a new standalone doc under `docs/` (creates a third place to look, and `AGENTS.md` is the canonical file the harness already loads). |
| 2026-10-04 | The unsafe-command class is named explicitly (`git add -A`, `git stash`, `git restore .`, …) rather than described as "stage only your own files". | In a 111-path dirty tree the difference between correct and catastrophic behaviour is one flag on one command. A named command is checkable by any reviewer; an intention statement is not, and "stage only your own files" is exactly what an agent believes it is doing when it types `git add -A`. | Intent-only phrasing (unenforceable and already the status quo); forbidding `git add` outright (breaks the ordinary path — path-scoped `git add <paths>` is the correct tool and must stay legal). |
| 2026-10-04 | The autonomous-commit element is stated as a **default duty with one narrow exception** (blocked on a gate or an unreconcilable interleave), not as an unconditional "always commit". | A duty without an exception invites agents to commit red or to resolve an interleave by reverting, both of which are worse than waiting. Naming the two legitimate stop conditions keeps the duty absolute in the normal case and honest at its edges. | Unconditional "commit immediately" (produces red commits and revert-theft under contention); "commit when asked" (the status quo this ticket exists to replace). |
| 2026-10-04 | The harness's commit-by-request default is overridden in explicit words, and the override is scoped to this repo. | The directive and the harness default genuinely conflict for a fresh session. Leaving it unstated means the harness default wins by tie-break, and the rule would be unenforceable in the one situation it exists for. Stating the override, scoped to this repo and conditioned on the existing gates, resolves the conflict in the direction the user asked for. | Ignoring the conflict (the rule is unenforceable exactly when it matters); a blanket "ignore harness commit guidance" (too broad — it would license force-push and amend, which remain forbidden). |
| 2026-10-04 | `AGENTS.md` and `docs/dos-and-donts.md` must be left prettier-clean, and `docs/house-rules.md` must be hand-aligned as its existing tables are. | `.prettierignore` covers `/docs/tickets/`, `/docs/sessions/`, `/docs/adr/`, `/docs/architecture/` and `docs/house-rules.md` — but **not** `AGENTS.md` or `docs/dos-and-donts.md`. lint-staged's `prettier --write` therefore runs on those two at commit time and rewrites any line not already in prettier style. `.prettierignore:25-36` records the measured damage this class of reflow caused: a plain `prettier --write` shifted house-rules lines by -1 and silently invalidated line-number citations in 47 places. A new section written in non-prettier style would do the same to a file that is read on every session. | Running prettier over either file to "fix" formatting (rewrites lines this change did not touch, moving unrelated citations — the exact incident recorded in `.prettierignore`); adding both files to `.prettierignore` (a scope expansion into the repo's formatting policy that this ticket does not own, and it needs its own evidence). |

## Acceptance criteria

- [ ] **AC1.** `AGENTS.md` contains a top-level heading naming concurrency and
      autonomous commit. Pass bar:
      `rg -n '^#+ .*([Cc]oncurrency|Concurrent)' AGENTS.md` exits 0 and prints at
      least one line — paste the output.
- [ ] **AC2.** `AGENTS.md` states the no-waiting duty in words that cannot be read
      as permission to wait. Pass bar:
      `rg -n 'without waiting' AGENTS.md` exits 0 and prints at least one
      non-comment line — paste the output.
- [ ] **AC3.** `docs/house-rules.md` gains at least one concurrency bullet and
      one autonomous-commit bullet under `### All Agents`, and names the unsafe
      command class. Pass bar:
      `rg -n 'git add -A' docs/house-rules.md` exits 0 — paste the output.
- [ ] **AC4.** `docs/dos-and-donts.md` mirrors both directions — a ✅ for
      path-scoped autonomous commit and a ❌ for blanket staging. Pass bar:
      `rg -n 'git add -A' docs/dos-and-donts.md` exits 0 — paste the output.
- [ ] **AC5.** No contradictory statement survives anywhere in the three docs.
      Pass bar: `rg -n 'only commit .*when explicitly requested' AGENTS.md docs/house-rules.md docs/dos-and-donts.md`
      exits **1** (no match) — paste the output; a match is a failure.
- [ ] **AC6.** The QA-gate sequence and hard rule 4 are not weakened. Pass bar:
      `rg -n 'Never push' docs/house-rules.md` exits 0 **and**
      `rg -n 'QA gate workflow' AGENTS.md` exits 0 — paste both outputs.
- [ ] **AC7.** Doc-integrity gate green. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.
- [ ] **AC8.** The pre-commit formatter cannot silently reflow either new
      section. `AGENTS.md` and `docs/dos-and-donts.md` are **not** in
      `.prettierignore` (unlike `/docs/tickets/`, `/docs/sessions/`,
      `/docs/house-rules.md`), so lint-staged runs `prettier --write` on them at
      commit time and will rewrap any line written in non-prettier style — which
      would silently shift the 47+ line-number citations into
      `docs/house-rules.md`. All three files are prettier-clean at filing
      (`npx prettier --check` exits 0). Pass bar:
      `npx prettier --check AGENTS.md docs/dos-and-donts.md` still exits 0 after
      your edit — paste the output. If it fails, reformat **your** lines to
      prettier style yourself, never by running prettier over the whole file.

## Verification

_(fill at close)_

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-04 | devops-qa (pending) | AC1-AC7 evidence | pending |
| 2026-10-04 | devops-qa (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending |
| 2026-10-04 | supervisor (pending) | Close verdict + commits: _(SHA)_ | pending |

## Risks / open questions

- **AGENTS.md is large and load-bearing.** A careless reflow can break the
  `nx configuration` comment markers at the top that Nx auto-updates. Touch only
  the sections named in Scope; if a formatting tool wants to rewrap the file,
  do not let it — check `git diff --stat` shows only your lines.
- **TKT-219c will quote this text.** Keep the normative statements quotable as
  standalone sentences; a clause that only parses in context cannot be
  propagated into 36 agent files.