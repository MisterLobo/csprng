# Ticket: Canonical protocol text — concurrency-safe autonomous atomic commits

- **Type:** docs
- **Priority:** P5
- **Tags:** process, docs, architecture
- **Status:** open
- **Responsible agent:** architect
- **Agents (lifecycle):** supervisor (author/cutter); architect (implementer, landed 2026-10-05); devops-qa (pending, doc-integrity gate); supervisor (closer)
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
| 2026-10-05 | The `AGENTS.md` section is **appended at EOF**, and the "Commit ownership" bullet gets a **single in-place clause edit** carrying the cross-reference, rather than the section being inserted beside the bullet. | `AGENTS.md` is itself cited by line number: `AGENTS.md:136` carries 19 corpus citations (including the standing `house-rules.md:153` governance-conflict row), `AGENTS.md:133`/`:139` are cited from five session records, `AGENTS.md:123-130` from the committed comment at `apps/core/scripts/provision-rls-venue.sh:12`, and `AGENTS.md:46` from a session record. Appending at EOF moves **zero** existing lines, so all of those keep resolving; the in-place clause edit is confined to one line and adds no line. Placing the section next to the bullet would read better but shift ~34 lines. | (a) Insert the section immediately before `## Ticket-first workflow`, next to the bullet — rejected: reads better but moves `AGENTS.md:136`/`:133`/`:139`/`:123-130`, i.e. 25+ citations including one inside a committed shell script, for zero normative gain. (b) Edit the bullet only, no new section — rejected at filing: invisible to a scanning reader, and a named heading is what TKT-219c's per-agent clause and TKT-219b's gate output can point at. (c) Fold the eight elements into the bullet — rejected: two directives blur together and none of the elements stays quotable as a standalone sentence, which the ticket's own Risks section requires. |
| 2026-10-05 | In `docs/house-rules.md` the `### All Agents` bullets go **after the last existing bullet** (`:37`) and the forbidden-table row goes at the **end of that table**, chosen so no existing line moves and no existing row is re-padded. | The forbidden table is hand-aligned at a col-1 content width of 72 and a col-2 width of 70. A row exceeding either forces a whole-table re-pad — the exact incident `.prettierignore:29-32` records ("deleted one blank line ... shifted every later line by -1 ... leaving 47 citations pointing at the wrong sentence"). Measured and enforced: the new row's cells are 72 and 63, both inside the existing widths, so the file's 18 table rows keep their bytes **and** their line numbers. Appending the bullets after `:37` leaves every heavily-cited anchor (`:36` x19, `:35` x5, `:25` x3, `:1` x2, `:27` x2, `:28` x2, `:29` x1, `:34` x1) at its original line. | (a) Group the new bullets beside the existing commit bullets at `:34-35` — rejected: shifts the 19-citation `:36` anchor and the 5-citation `:35` anchor, the two most-cited lines in the corpus, for zero benefit. (b) Put the forbidden row inside the commit cluster (after "Never batch unrelated changes in one commit") for legibility — rejected: shifts every row below it for no citation benefit, since no citation in the corpus targets a table row accurately. (c) Widen the two columns so the full seven-command list fits in the table — rejected: that is a whole-table re-pad, i.e. the recorded incident, reproduced on purpose. The full seven-command list lives in the bullet instead, where width is not a constraint. |
| 2026-10-05 | Citation rotation is **accepted for exactly two lines, measured and reported, not silently absorbed**: `house-rules.md:98` → `:104` and `house-rules.md:103` → `:109`. | Any insertion above `:98` shifts it; zero insertions is impossible while Scope requires new bullets under `### All Agents` and a new row in the forbidden table. Measured, not estimated: before this edit `:98` was the accurate home of hard rule 5 and `:103` the accurate home of `## Documentation Integrity Gate`; after it they sit at `:104` and `:109`, and both lines are unchanged in content. Their two citing rows are `TKT-125:234` and `TKT-217:621` — append-only-frozen decision rows in tickets this lane does not own. The `house-rules.md:29` citation from TKT-217 and the 40+ anchors at or above `:37` are unaffected. Reported so a later reader is not sent to the wrong sentence by a citation that used to be right. | (a) Extend the existing `:34`/`:35` bullets instead of adding new ones — rejected: zero shift, but Scope says new bullets, and packing five protocol elements into two existing lines destroys the quotable-sentence property TKT-219c needs; it also leaves the forbidden table without its required row. (b) Edit `TKT-125`/`:217` to refresh the two citations — rejected: append-only, and both tickets are other owners' frozen records. (c) File the new content at the very end of `house-rules.md` to get zero shift — rejected: a "Concurrent lanes" rule filed under "Documentation Integrity Gate" is misfiled, and Scope names the two insertion points explicitly. (d) A durable fix — cite `house-rules.md` rules by heading name rather than line number — rejected as out of scope: it is a cross-corpus convention change touching many files and needs its own ticket with its own evidence. |
| 2026-10-05 | The harness default is named in a sentence that states the override **and enumerates what it does not authorise**, written so it never reproduces the `only commit .*when explicitly requested` string. | The tension is real: a fresh session loads harness guidance that says commit only on request, and it wins by tie-break unless the canonical doc says otherwise. So the tension is named at `AGENTS.md:187` ("Harness guidance says to commit only when explicitly requested; in this repo an agent commits its own slice without waiting for explicit instruction"). But AC5's pass bar is a regex for `only commit .*when explicitly requested`, so a verbatim quotation would make AC5 unfalsifiable — it could then never detect a future regression. The same sentence then lists what stays forbidden (`git push`, `--force`, `--no-verify`, staging another lane's paths, rewriting history), which is what stops the override reading as a blanket licence. | (a) Omit the mention entirely — rejected: the harness default wins by default in exactly the fresh-session case the ticket exists for. (b) Quote the harness default in its own words so AC5 matches — rejected: it converts AC5 from a contradiction detector into a tautology. (c) A blanket "ignore harness commit guidance" — rejected: too broad, it would license force-push and amend, both of which remain forbidden. |
| 2026-10-05 | `docs/dos-and-donts.md` gets ✅ **and** ❌ lines inside the existing `### Process` subsections beside the existing commit one-liners, and **neither `_Last updated:` line is bumped**. | The file's register is one glanceable line per rule, so both directions must be visible without reading prose: AC4 requires the ❌ and a fresh agent needs the ✅. On the date lines, the convention was measured rather than assumed — `git show 1f7bb280 -- docs/dos-and-donts.md` and `git show dd265b6a -- docs/dos-and-donts.md` contain **no** `Last updated` change, and `git show 177fb33e -- docs/house-rules.md` likewise, so three recent content commits declined to maintain the field. Bumping it would assert a convention the repo does not follow. | (a) Bump both `_Last updated:` lines to 2026-10-05 — rejected: touches `:193` and `:107` for a convention three recent commits declined, and adds a fourth claim about "last updated" to the file that most needs to stay short and true. (b) New `### Concurrency` sub-heading in each half — rejected: four headings for four lines, and it breaks the one-glanceable-list register. (c) DOs only, leaving the ❌ to `house-rules.md` — rejected: AC4 and the ticket's own mirror requirement. |
| 2026-10-05 | The enforcement paragraph **forward-references TKT-219b as not yet landed** and states that the prose binds in full until it does. | Verified absent, not assumed: `scripts/gate-atomic-commit.mjs` does not exist, and `.husky/_` holds only husky's own seven stub hooks while the live `.husky/pre-commit` is exactly `npx --no -- lint-staged`. Describing the gate as live would assert behaviour never observed, which the filing brief forbids and which would rot the moment TKT-219b lands differently. The sentence also says that when the gate lands it is a floor under the prose rather than a licence to skip it, which is the only relationship that keeps the prose authoritative in the interim. | (a) No enforcement mention — rejected: leaves the directive's "this must be enforced" unaddressed in the canonical text and gives TKT-219b nothing to point at. (b) Describe the gate as live — rejected: false at the time of writing. (c) Enumerate the gate's four checks in detail here — rejected: duplicates TKT-219b's ACs and creates a second source of truth for a file that does not exist yet. |

## Acceptance criteria

- [x] **AC1.** `AGENTS.md` contains a top-level heading naming concurrency and
      autonomous commit. Pass bar:
      `rg -n '^#+ .*([Cc]oncurrency|Concurrent)' AGENTS.md` exits 0 and prints at
      least one line — paste the output.
- [x] **AC2.** `AGENTS.md` states the no-waiting duty in words that cannot be read
      as permission to wait. Pass bar:
      `rg -n 'without waiting' AGENTS.md` exits 0 and prints at least one
      non-comment line — paste the output.
- [x] **AC3.** `docs/house-rules.md` gains at least one concurrency bullet and
      one autonomous-commit bullet under `### All Agents`, and names the unsafe
      command class. Pass bar:
      `rg -n 'git add -A' docs/house-rules.md` exits 0 — paste the output.
- [x] **AC4.** `docs/dos-and-donts.md` mirrors both directions — a ✅ for
      path-scoped autonomous commit and a ❌ for blanket staging. Pass bar:
      `rg -n 'git add -A' docs/dos-and-donts.md` exits 0 — paste the output.
- [x] **AC5.** No contradictory statement survives anywhere in the three docs.
      Pass bar: `rg -n 'only commit .*when explicitly requested' AGENTS.md docs/house-rules.md docs/dos-and-donts.md`
      exits **1** (no match) — paste the output; a match is a failure.
- [x] **AC6.** The QA-gate sequence and hard rule 4 are not weakened. Pass bar:
      `rg -n 'Never push' docs/house-rules.md` exits 0 **and**
      `rg -n 'QA gate workflow' AGENTS.md` exits 0 — paste both outputs.
- [x] **AC7.** Doc-integrity gate green. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.
- [x] **AC8.** The pre-commit formatter cannot silently reflow either new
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

Implementer evidence, `architect`, 2026-10-05. Every command below was run from
the repo root against the working tree as committed by this slice; output is
verbatim. **AC1-AC6.**

```
$ rg -n '^#+ .*([Cc]oncurrency|Concurrent)' AGENTS.md
172:## Concurrency and autonomous atomic commits (all agents must follow)
exit=0

$ rg -n 'without waiting' AGENTS.md
138:- **Commit ownership:** the agent that made a code change owns committing it — atomically (one logical change per commit) and scoped (narrowest conventional scope + ticket scope, message `<type>(<scope>): <subject>` with body `Refs: TKT-NNN`). Repo-wide/general commits with no slice owner (baseline adoptions, cross-cutting sweeps) are owned by the Supervisor. Commit only after that slice's gates pass (QA/testing green) — and commit then, on your own initiative, without waiting to be asked (see [Concurrency and autonomous atomic commits](#concurrency-and-autonomous-atomic-commits-all-agents-must-follow)); never commit another agent's scope, never batch unrelated units, never push.
178:- **Commit on your own initiative, without waiting for explicit instruction.** When your slice is complete and its gates are green, commit it. Do not wait to be asked, and do not hold a finished slice back "until the ticket is done". Exactly two conditions justify holding a complete, green slice, and both must be written into your ticket:
187:- **The override is scoped to committing locally, in this repository.** Harness guidance says to commit only when explicitly requested; in this repo an agent commits its own slice without waiting for explicit instruction, and this section is that override. It is exactly that much and nothing more: `git push` stays forbidden (`docs/house-rules.md` hard rule 4), and amending or rebasing a commit that is not HEAD-and-yours stays forbidden. Nothing here authorises `git push`, `--force`, `--no-verify`, staging another lane's paths, or rewriting history.
exit=0

$ rg -n 'git add -A' docs/house-rules.md
40:- Staging is by explicit pathspec only: `git add -- <paths>` with every path named, or `git add -p` for a file carrying another lane's hunks. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore .`, `git checkout -- .`, or `git reset --hard` — each one reaches into other lanes' work, and a dirty index or working tree is not yours to clean.
96:| **Never `git add -A`, `git stash`, `git restore .`, `git reset --hard`** | Each reaches into other lanes' work; stage by explicit pathspec        |
exit=0

$ rg -n 'git add -A' docs/dos-and-donts.md
92:- ❌ Don't use `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore .`, `git checkout -- .`, or `git reset --hard` — every one reaches into another lane's work
exit=0

$ rg -n 'only commit .*when explicitly requested' AGENTS.md docs/house-rules.md docs/dos-and-donts.md
exit=1                      <-- MUST be 1; no output, no match

$ rg -n 'Never push' docs/house-rules.md
88:| **Never push**                                                           | All commits local; a remote IS configured (`origin`) — see hard rule 4 |
103:4. **Never push** — all commits stay local. Premise corrected 2026-10-02: the earlier "no remote configured" was FALSE — `origin` is configured, which made the old wording ("never push _without_ a remote") read as licensing a push once one exists. The prohibition is unconditional and matches AGENTS.md.
exit=0

$ rg -n 'QA gate workflow' AGENTS.md
140:### QA gate workflow (all agents must follow)
174:This repository has **one shared working tree, one shared index, and one shared set of ticket files**, and several lanes use them at the same time. The rules below are the protocol every agent follows in that tree. They extend the "Commit ownership" bullet above; they do not replace it, and nothing here relaxes the `### QA gate workflow` section.
exit=0
```

**AC8 — the formatter cannot reflow the new sections.**

```
$ npx prettier --check AGENTS.md docs/dos-and-donts.md
Checking formatting...
All matched files use Prettier code style!
REAL_EXIT=0
```

The new lines were written in prettier style rather than formatted afterwards:
`npx prettier AGENTS.md` and `npx prettier docs/dos-and-donts.md` were each
piped to a scratch file under `/tmp/opencode/` and `diff -u` against the working
file returned empty for both — "NO PRETTIER DIFF". Prettier never ran with
`--write` against either file. One nested-continuation indent (the "Outside those
two conditions" line under the ordered list) was hand-corrected to the 5-space
form prettier asked for, after prettier's own output showed the request.

**Format-stability proof, measured rather than asserted.** `AGENTS.md` was
compared region-by-region against `HEAD`:

```
$ diff -u <(git show HEAD:AGENTS.md | sed -n '1,28p')  <(sed -n '1,28p'  AGENTS.md)
AGENTS.md lines 1-28 (the nx configuration block) BYTE-IDENTICAL to HEAD
$ diff -u <(git show HEAD:AGENTS.md | sed -n '29,137p') <(sed -n '29,137p' AGENTS.md)
AGENTS.md lines 29-137 BYTE-IDENTICAL to HEAD
$ diff -u <(git show HEAD:AGENTS.md | sed -n '139,170p')<(sed -n '139,170p' AGENTS.md)
AGENTS.md lines 139-170 BYTE-IDENTICAL to HEAD
$ rg -n 'nx configuration (start|end)' AGENTS.md
1:<!-- nx configuration start-->
27:<!-- nx configuration end-->
```

The `<!-- nx configuration start -->` / `end -->` markers and their whole
enclosed block are byte-for-byte unchanged. Exactly **one** existing line was
edited in place (`AGENTS.md:138`, the "Commit ownership" bullet, one clause
substituted) and **19 lines were appended**; nothing else in the file moved, so
every `AGENTS.md:NNN` citation in the corpus still resolves.

**`docs/house-rules.md` — hand-alignment and no-reflow proof.** The forbidden
table is padded at col-1 cell 74 / col-2 cell 72 (72 and 70 content widths). The
new row's cells measure 72 and 63, both inside those widths, so **no existing row
was re-padded** and every row stays 149 chars:

```
$ node -e '…split the table on "|" and assert cells[1].length===74 && cells[2].length===72 for every row…'
TABLE ALIGNMENT OK (every row: 74/72 cells, 149 chars)
| **Never `git add -A`, `git stash`, `git restore .`, `git reset --hard`** | Each reaches into other lanes' work; stage by explicit pathspec        |

$ git diff --stat -- docs/house-rules.md
 docs/house-rules.md | 6 ++++++
 1 file changed, 6 insertions(+)
```

Six insertions, **zero deletions** — no existing line reflowed, re-padded, or
reworded. `git diff -- docs/house-rules.md` shows one five-bullet hunk after
`:37` and one one-line hunk after the last table row.

**Citation-rotation cost, measured.** Any insertion above `house-rules.md:98`
shifts it; zero-shift is impossible while Scope requires new rows. Measured
exactly two previously-**accurate** citations break, and they are recorded rather
than silently absorbed (see the 2026-10-05 decision row on citation rotation):
`house-rules.md:98` (hard rule 5) → now `:104`, and `house-rules.md:103`
(`## Documentation Integrity Gate`) → now `:109`. Their citing rows are
`TKT-125:234` and `TKT-217:621` — append-only-frozen records owned by other
lanes, so they were left exactly as found. The heavy anchors are untouched:
`:36` x19, `:35` x5, `:25` x3, `:1` x2, `:27` x2, `:28` x2, `:29` x1, `:34` x1
all sit at or above `:37`. (`:76` x6 and `:70` x2 were already stale before this
change — `TKT-125:234` records that drift — and are not made accurate or
inaccurate here.)

**AC7 — doc-integrity gate.**

```
$ node scripts/gate-doc-integrity.mjs --quiet
Documentation-integrity gate — READ-ONLY (never writes docs/)
corpus root: /mnt/EXTRA/dev/csprng-project/csprng  |  gate in force from: 2026-10-05  |  sessions: 31 files  |  tickets: 247 files
… (per-check table omitted; every one of S1-S3, D1-D3, L1-L7 reported blocks=no,
    REGRESSION 0) …
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=232  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
GATE_EXIT=0
```

**Concurrency discipline observed by this lane (dogfooding the rule it wrote).**
The tree carried **111 dirty paths from other live lanes** at start and at stage
time, with 0 staged. This slice staged by explicit pathspec only — `git add --
AGENTS.md docs/house-rules.md docs/dos-and-donts.md
docs/tickets/TKT-219a-canonical-rule-text.md` — and used none of the seven
forbidden commands. The doc-integrity gate was run **before** staging (it reads
the working tree, so its result covers this ticket's own edits), never after
staging, and never as a reason to edit another ticket. Note for the closer:
`docs/tickets/TKT-219c-agent-prompt-clause.md` appeared in `git status` and grew
during this slice — that is TKT-219c's lane, untracked by this commit and left
untouched.

**Not claimed.** TKT-219b is not landed: `scripts/gate-atomic-commit.mjs` does
not exist and `.husky/pre-commit` is exactly `npx --no -- lint-staged`. The
`AGENTS.md` enforcement paragraph describes that gate as **specified under
TKT-219b and not yet landed**, and asserts no behaviour of it. The eight
elements are prose only until then, which is why the section states that it
binds in full in the interim.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | devops-qa | AC1-AC7 evidence, independently re-run by a lane with no stake in this slice | **AC1 exit 0** — `172:## Concurrency and autonomous atomic commits (all agents must follow)` · **AC2 exit 0** — three non-comment hits, `138` / `178` / `187` · **AC3 exit 0** — `docs/house-rules.md:40` (the `### All Agents` bullet naming the full seven-command class) and `:96` (the forbidden-table row) · **AC4 exit 0** — `docs/dos-and-donts.md:92`, a ❌ line · **AC5 exit 1** — `rg -n 'only commit .*when explicitly requested' AGENTS.md docs/house-rules.md docs/dos-and-donts.md` produced NO output and exited **1**, which is the pass bar; no contradiction survives in any of the three docs · **AC6 exit 0 twice** — `Never push` still at `docs/house-rules.md:88` and `:103`, `QA gate workflow` still at `AGENTS.md:140` · **AC7 exit 0** — `node scripts/gate-doc-integrity.mjs --quiet` gives `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=232 PLACEHOLDER=1 UNDATED=0` / `VERDICT: PASS` · **AC8 exit 0** — `npx prettier --check AGENTS.md docs/dos-and-donts.md` → `All matched files use Prettier code style!` |
| 2026-10-05 | devops-qa | Landing SHA scope inspection (`git show --stat --format= b18befc8`) | 4 files, 189 insertions / 11 deletions: `AGENTS.md`, `docs/dos-and-donts.md`, `docs/house-rules.md`, `docs/tickets/TKT-219a-canonical-rule-text.md`. All four inside this child's declared scope; zero foreign-lane paths. `git cat-file -t b18befc8` → `commit`; `git merge-base --is-ancestor b18befc8 HEAD` → ancestor |
| 2026-10-05 | devops-qa | **F1 — ACCURACY FINDING against this child's own file, NOT fixed here.** The `**Enforcement.**` paragraph at `AGENTS.md:189` | **CONFIRMED, two false claims.** (1) "which is **not yet landed**. Until it lands, this section is the whole rule" — the gate has landed (`38500018`, `b0ba4677`, `453f5d66`, `767b0904`) and this QA run exercised it live end-to-end (C1-C7, all seven cases green through both real hooks). (2) "refusal of the blanket-add / **stash / restore** class" — the gate refuses a *swept index* (E3) only; it **cannot detect `git stash` or `git restore` at all**, since neither touches the index and `collectState` reads only `git diff --cached --name-only`, `git diff --name-only`, `git ls-files --others --exclude-standard`. The paragraph also credits only `.husky/pre-commit`, which is the advisory phase; the fail-closed binding point is `.husky/commit-msg`. `docs/house-rules.md` and `docs/dos-and-donts.md` do **not** repeat either claim — a repo-wide `rg -n` for `gate-atomic-commit`, `blanket-add / stash` and `stash / restore` across all three docs matches only `AGENTS.md:189` — so the fix is one paragraph in one file. **Exact verbatim replacement text** for the whole paragraph is recorded in TKT-219's `## Risks` → F1, for the supervisor who owns this file to apply. `AGENTS.md` was **not** edited by devops-qa — it is TKT-219a's file and QA does not fix the implementation it is gating |
| 2026-10-05 | devops-qa | Isolation record for this lane's own slice | Read-only for everything in scope: this lane staged and edited no `AGENTS.md`, `docs/house-rules.md`, or `docs/dos-and-donts.md` line. `npx prettier --check` (no `--write`) only; no formatter was run over `/docs/tickets/`. ~113-127 foreign dirty paths present throughout and untouched |
| 2026-10-04 | devops-qa (pending) | AC1-AC7 evidence | superseded by the 2026-10-05 devops-qa row above, which carries the pasted result |
| 2026-10-04 | supervisor (pending) | Close verdict + commits: _(SHA)_ | pending |

## Risks / open questions

- **AGENTS.md is large and load-bearing.** A careless reflow can break the
  `nx configuration` comment markers at the top that Nx auto-updates. Touch only
  the sections named in Scope; if a formatting tool wants to rewrap the file,
  do not let it — check `git diff --stat` shows only your lines.
- **TKT-219c will quote this text.** Keep the normative statements quotable as
  standalone sentences; a clause that only parses in context cannot be
  propagated into 36 agent files.