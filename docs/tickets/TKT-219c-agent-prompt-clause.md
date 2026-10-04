# Ticket: Propagate the concurrency + autonomous-commit clause to every agent prompt file

- **Type:** docs
- **Priority:** P5
- **Tags:** process, docs, dx
- **Status:** open
- **Responsible agent:** architect
- **Agents (lifecycle):** supervisor (author/cutter); architect (pending, implementer); devops-qa (pending, doc-integrity gate); supervisor (closer)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **Parent:** [TKT-219](TKT-219-concurrent-atomic-commit-protocol.md)

## Goal

Every one of the 36 `.opencode/agents/*.md` definitions carries the
concurrency-assumption and autonomous-atomic-commit clause, because a subagent
starts with its own agent file as its brief and cannot be relied on to have read
`AGENTS.md`.

## Background / context

An opencode subagent is invoked with its agent definition as the operating brief
for that call. A directive that lives only in `AGENTS.md` is therefore, for a
fresh subagent, something it may never see — and this directive is exactly the
kind that is easy to honour in the abstract ("yes, I should commit") and drop in
practice ("I'll commit after the ticket is done, or when the Supervisor asks").

The clause must be **short and identical everywhere**. Thirty-six hand-varied
paraphrases is how a rule acquires thirty-six meanings, and a per-file edit is
also a per-file chance to introduce drift. One canonical block, propagated
verbatim, with a pointer to the full text in `AGENTS.md` for the detail.

TKT-219a owns the full normative text in `AGENTS.md` /
`docs/house-rules.md`. This ticket owns only the short clause inside the agent
prompt files. Read TKT-219a's landed wording and quote it — do not invent a
second phrasing of the same rule.

## Scope

- In scope:
  - All 36 files in `.opencode/agents/*.md`.
  - `supervisor.md` gets a slightly fuller treatment, because its workflow step 7
    currently describes committing as a step the Supervisor performs *after*
    subagents finish — which contradicts the directive. Step 7 must be rewritten
    so subagents commit their own slice themselves, and the Supervisor's role
    becomes verifying their commits, not making them.
- Out of / non-goals:
  - `AGENTS.md`, `docs/house-rules.md`, `docs/dos-and-donts.md` — TKT-219a.
  - `scripts/`, `.husky/` — TKT-219b.
  - Reorganising, merging, splitting, or otherwise restructuring any agent file,
    including their frontmatter (`description`, `mode`). The clause is the only
    change.
  - Fixing any pre-existing issue found in an agent file. Record it as a
    follow-up in `## Risks` and move on.

## Plan

1. Read TKT-219a's landed `AGENTS.md` section and the full text of
   `docs/tickets/TKT-219c-agent-prompt-clause.md` first.
2. Write the canonical short clause once, as a standalone block that makes sense
   outside `AGENTS.md`'s context (it will be pasted into 36 files whose authors
   never see each other).
3. Insert it into all 36 agent files at the consistent location for each file's
   existing structure — do not invent a new section name per file; use whatever
   heading level that file already uses for rules.
4. Rewrite `supervisor.md` workflow step 7 per the Scope note.
5. Verify coverage and consistency mechanically (AC1-AC3), and format-check.
6. QA gate (owner: devops-qa): run the AC commands verbatim, record in `## Audit`.
7. Lead close-out (owner: supervisor): tick ACs, inspect the landing SHA's file
   list contains **exactly** the agent files touched and nothing else, record
   verdict + SHA, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-04 | One verbatim clause block, identical in all 36 files, rather than a per-domain rewording. | The rule has no domain variation — a database lane and a frontend lane have exactly the same concurrency exposure. Variants would be 36 opportunities to drift and 36 places a future edit must be applied correctly, with no compensating benefit. It also makes AC1 mechanically checkable, which is what makes the propagation verifiable rather than hopeful. | A tailored clause per domain (no domain difference exists to tailor to; unverifiable by grep); a single shared include file (opencode agent definitions do not have an include mechanism — the text must be physically present in each file). |
| 2026-10-04 | The clause is a short operational summary plus a pointer to `AGENTS.md`, not the full rule text. | 36 copies of the full protocol would be ~36 chances for the protocol to drift on its next edit, and the harness already loads `AGENTS.md` as canonical. The clause's job is to make the rule unmissable at delegation time; the detail's job is to live in exactly one place. | Full text duplicated 36× (guaranteed drift on the next edit, and a contradiction in any one copy silently wins for that agent); no clause at all (back to relying on the agent reading `AGENTS.md`). |
| 2026-10-04 | `supervisor.md`'s workflow step 7 is rewritten, not merely annotated. | Its current wording has the Supervisor performing the commits "once the ticket's gates pass" — i.e. after subagents finish, which is precisely the wait the directive forbids, and it also implies the Supervisor touching subagents' scope. Annotating it would leave two contradictory instructions in one file, with the wrong one first. | An annotation below the existing text (two contradicting instructions, order decides the winner); leaving it alone (the file that most influences other agents would carry the wrong behaviour). |
| 2026-10-04 | One atomic commit for all 36 files. | The clause's value is coverage — a single agent file missing it is the failure mode. Splitting 36 files across commits creates intermediate states where some agents have the rule and some don't, with no way to tell which from the history. It is one logical change: "every agent file carries the clause". | One commit per file (36 commits, intermediate inconsistent states, absurd); one commit per domain group (same defect, larger). |

## Acceptance criteria

- [ ] **AC1.** Full coverage. Pass bar:
      `ls .opencode/agents/*.md | wc -l` and
      `rg -l '<clause-marker>' .opencode/agents/*.md | wc -l` print the **same
      number** — paste both.
- [ ] **AC2.** Byte-identical clause. Pass bar: extract the clause from two files
      on different domains (e.g. `backend-dev.md` and `frontend-qa.md`) with
      `rg -A <n>` and `diff` the two extractions — `diff` exits 0 — paste the
      command and its empty output. State the `<clause-marker>` token you chose
      so a future agent can re-run this.
- [ ] **AC3.** The directive's two load-bearing halves are present in the clause
      text, not merely implied. Pass bar: the clause text contains both a
      concurrency-assumption statement and an explicit no-waiting-to-be-asked
      statement — paste `rg -n '<both phrases>' .opencode/agents/backend-dev.md`.
- [ ] **AC4.** `supervisor.md` no longer tells the Supervisor to make subagents'
      commits. Pass bar:
      `rg -n 'have each owning subagent commit' .opencode/agents/supervisor.md`
      exits **1** (no match) — paste the output; a match is a failure. And
      `rg -n 'own scope' .opencode/agents/supervisor.md` exits 0 — paste it.
- [ ] **AC5.** Formatting is clean. Pass bar:
      `npx prettier --check '.opencode/agents/*.md'` exits 0 — paste the output.
- [ ] **AC6.** No frontmatter or structural damage. Pass bar:
      `head -4 .opencode/agents/backend-dev.md` still shows the `---` /
      `description:` / `mode:` frontmatter intact for a representative sample of
      three files — paste the output.
- [ ] **AC7.** Doc-integrity gate green. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.

## Verification

_(fill at close)_

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-04 | devops-qa (pending) | AC1-AC7 evidence | pending |
| 2026-10-04 | devops-qa (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending |
| 2026-10-04 | supervisor (pending) | Close verdict + commits: _(SHA)_ | pending |

## Risks / open questions

- **Depending on TKT-219a's exact wording.** This ticket should quote, not
  paraphrase. If 219a has not landed when this lane starts, either wait for it or
  write the clause against TKT-219's Protocol section and record that choice as a
  dated decision-log row — never silently invent a third phrasing.
- **`AGENTS.md` itself carries the agent table** listing all 36 agents. That is
  TKT-219a's file; do not edit `AGENTS.md` from this lane.