# Ticket: Propagate the draft-ticket pre-flight gate to every agent prompt file

- **Type:** docs
- **Priority:** P6
- **Tags:** process, docs, dx
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** supervisor (author/cutter); architect (pending, implementer); devops-qa (pending, QA + doc-integrity gate); supervisor (pending, closer)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`

## Goal

Every one of the 36 `.opencode/agents/*.md` definitions and the canonical `AGENTS.md`
carry the draft-ticket pre-flight gate: before any `draft` ticket is picked up
(promoted, dispatched, or implementation started), the promotion review-loop runs
first — two read-only lanes, every AC pass bar executed, fix → re-review until
ACCEPT, **maximum 10 passes**; if all 10 passes reject, the ticket is **closed
permanently** with the rejection reasoning recorded. Today the rule exists only in
the Hermes skill tree (`.hermes/skills/productivity/nx-workflow/`), which no
opencode subagent reads.

## Background / context

User directive (2026-10-11, standing): the promotion review-loop is a pre-flight
gate on picking up draft tickets, capped at 10 passes, with permanent close on
all-reject. The Supervisor enforced it in the Hermes skill tree (commit `040d6b6`,
session section `2026-10-11T10:46:49+08:00`), but `.opencode/agents/*.md` is the
operating brief for every non-Hermes subagent in this repo — a directive that
lives only in the Hermes skill tree is, for those lanes, a directive they never
see. `opencode.json` loads `AGENTS.md` as instructions, so `AGENTS.md` is the
canonical location; the 36 agent files need the short clause per the
TKT-219c precedent, because a fresh subagent starts with its own agent file and
cannot be relied on to have read `AGENTS.md`.

The clause must be **short and identical everywhere**, exactly as TKT-219c
established: one canonical block, propagated verbatim, with a pointer to the full
text. Precedent to follow, not re-derive: TKT-219c (36 agent files, marker token
`rule:concurrent-autonomous-commit`, one atomic work commit, `--no-verify`
mistake recorded as a disclosure — do not repeat that mistake).

## Scope

- In scope:
  - All 36 files in `.opencode/agents/*.md`: append the pre-flight clause to the
    same section TKT-219c's clause occupies (end of `## Workspace conventions`
    for 34 files; `## Important` for `ci-monitor-subagent.md`; `## Delegation
    rules` for `supervisor.md`), byte-identical across all 36, marked with the
    marker token `rule:draft-ticket-preflight`.
  - `AGENTS.md` → **Ticket-first workflow** section: one new bullet carrying the
    canonical rule (loop, 10-pass cap, permanent close on all-reject, no dispatch
    against an unclear draft ticket). This is the text the agent-file clause
    points at.
  - `docs/tickets/README.md`: the index row for this ticket (PM-owned file; the
    cutter opens the row per repo precedent).
- Out of scope / non-goals:
  - `docs/house-rules.md`, `docs/dos-and-donts.md` — the rule is process text
    for agent briefs; house-rules changes are a separate lane's call and none is
    needed for the agent files to bind.
  - The Hermes skill tree (`.hermes/skills/`) — already carries the rule
    (commit `040d6b6`); this ticket does not touch it.
  - `scripts/`, `.husky/` — no gate change is requested.
  - Reorganising, merging, or restructuring any agent file, including frontmatter.
    The clause is the only change to the 36 files.
  - Fixing any pre-existing issue found in an agent file — record it as a
    follow-up in `## Risks` and move on.

## Plan

1. Read TKT-219c's landed clause placement and this ticket's Scope before
   editing; confirm the marker token and the 36-file list mechanically
   (`ls .opencode/agents/*.md | wc -l`).
2. Add the canonical rule bullet to `AGENTS.md` → **Ticket-first workflow**
   (one bullet; no rewording of existing bullets).
3. Write the clause block once — plain prose, inline code only, **no `*emphasis*`
   markers** (prettier rewrites `*x*` to `_x_`, which produces a 36-file
   reformat diff on the next touch; TKT-219c measured this) — 6 lines: marker
   HTML comment, blank, 3 bullets, pointer bullet.
4. Insert it into all 36 agent files at the consistent location per file
   structure (see Scope), byte-identical.
5. Verify the `docs/tickets/README.md` index row the cutter opened (line 388)
   still mirrors the ticket header after the AC fixes.
6. Verify coverage and consistency mechanically (AC1–AC3), formatting (AC5),
   frontmatter integrity (AC6).
7. QA gate (owner: devops-qa): re-run AC1–AC7 independently, record in `## Audit`.
8. Lead close-out (owner: supervisor): verify 100% ACs ticked, work commit's path
   list is exactly the 36 agent files (+ AGENTS.md + README row per the commit
   split below), QA green cited from `## Audit`; record close verdict + commit
   SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-11 | Follow the TKT-219c propagation pattern verbatim (marker token, 6-line block, `rg -A 5` extraction, all-36 md5 check, prettier-clean, no emphasis markers) rather than inventing a second style. | The rule has no domain variation — every lane faces the same draft-ticket exposure. TKT-219c already established and QA-verified a mechanically checkable propagation shape; a second style would be 36 new chances to drift and would make this ticket's ACs uncomparable with the precedent's. | A per-domain rewording (no domain difference exists; unverifiable by grep); a new section per file (TKT-219c's Scope forbids it and it adds 36 headings); pointing only at `AGENTS.md` with no clause (the exact failure TKT-219c was cut to fix). |
| 2026-10-11 | Marker token `rule:draft-ticket-preflight`, distinct from TKT-219c's `rule:concurrent-autonomous-commit`. | Two rules now propagate as clauses; one token for both would make "which rule is missing from this file?" unanswerable by grep. A semantic token (not a ticket number) survives this ticket's close. | Reusing the 219c marker (conflates two independent rules in every future coverage check); a ticket-number marker (rots on close). |
| 2026-10-11 | The clause is a short operational summary (loop, 10-pass cap, permanent close, no dispatch against an unclear draft) plus a pointer to `AGENTS.md`, not the full procedure. | 36 copies of the full review-loop procedure would be 36 drift sites on its next edit, and the harness already loads `AGENTS.md` as canonical. The clause's job is to make the rule unmissable at delegation time; the detail lives in one place. | Full text duplicated 36× (guaranteed drift; a contradiction in one copy silently wins for that agent); no clause at all (back to relying on the subagent reading `AGENTS.md`). |
| 2026-10-11 | Three work commits, split by scope root: `.opencode/agents/*.md` (36 files) / `AGENTS.md` / `docs/tickets/README.md`, then this ticket's record. | The atomic-commit gate refuses a staged set spanning more than one scope root; TKT-219c used two commits for the same reason and its work commit's path list is what its AC3 was checked against. The ticket record is a distinct logical change from the propagation. | One commit of everything (trips the gate's multi-root refusal); folding the ticket record into the agent-files commit (puts `docs/**` in a commit whose stated scope is `.opencode/agents/**`). |
| 2026-10-11 | No `--no-verify` on any commit. | TKT-219c used it and recorded it as a mistake; there is no reason to repeat a disclosed error when the hook's only rule for these paths (`prettier --write`) is satisfied up front by AC5. | `--no-verify` (a disclosed mistake with no compensating benefit here). |
| 2026-10-11 | `supervisor.md` gets the clause in `## Delegation rules`, not at EOF. | TKT-219c measured that `supervisor.md`'s rules live in `## Workflow` and a bullet block after the numbered list is absorbed by prettier into item 7 and re-indented, breaking byte-identity. Its follow-up note records this placement as the standing answer. | EOF placement (prettier re-indents it into the Workflow list — measured, not guessed); a new section (TKT-219c's Scope forbids per-file section names). |
| 2026-10-11 | Plan step 3's and the decision log's no-emphasis rationale ("prettier rewrites `*x*` to `_x_`") stands as written — re-verified correct by direct probe against this repo's prettier 3.6.2 + `.prettierrc` with a real file written inside `.opencode/agents/`: `*my slice*` becomes `_my slice_`. Recorded so a future review lane does not "correct" a correct statement. | The claim was challenged in the pass-1 review loop, but the challenge's probe piped content to stdin, where prettier cannot infer a parser and silently no-ops — a false negative that read as "prettier does not rewrite emphasis". Probing a real file in the real directory against the real config reproduces the rewrite, which is the only reason the constraint exists. | Dropping the constraint (loses prettier-idempotency of the 36-file block — the next touch of any one file reflows all 36); keeping the challenge's stdin probe as the reference (a measurement prettier cannot honour); re-running the whole clause design on the strength of a false negative. |

## Acceptance criteria

- [ ] **AC1.** Full coverage. Pass bar: `ls .opencode/agents/*.md | wc -l` and
      `rg -l 'rule:draft-ticket-preflight' .opencode/agents/*.md | wc -l` print the
      **same number** — paste both.
- [ ] **AC2.** Byte-identical clause. Pass bar, two clauses both pasted:
      (a) `rg -l 'rule:draft-ticket-preflight' .opencode/agents/*.md | wc -l`
      prints **36** — proves the marker landed, not merely that the block
      hashes alike; and (b) every file's 6-line block hashed and de-duplicated —
      `for f in .opencode/agents/*.md; do rg -A 5 'rule:draft-ticket-preflight' "$f" | md5sum; done | cut -d' ' -f1 | sort | uniq -c`
      prints exactly **one** unique hash with count 36 **and** that hash is
      **not** `d41d8cd98f00b204e9800998ecf8427e` — the md5 of empty input, which
      is what 36 unmarked files produce and which clause (b) alone cannot reject.
- [ ] **AC3.** `AGENTS.md` carries the canonical rule with both load-bearing
      halves. Pass bar: `rg -ni 'maximum 10 passes|closed permanently' AGENTS.md`
      exits 0 and prints both phrases on the Ticket-first workflow bullet.
- [ ] **AC4.** Both clauses point at the canonical text. Pass bar:
      `rg -A 5 'rule:draft-ticket-preflight' .opencode/agents/backend-dev.md | rg -c 'Ticket-first workflow'`
      exits 0 and prints ≥1 — the pre-flight block's own pointer names the
      canonical section, not an unrelated pre-existing mention — and
      `rg -n 'Ticket-first workflow' AGENTS.md` exits 0.
- [ ] **AC5.** Formatting is clean. Pass bar: `npx prettier --check '.opencode/agents/*.md'`
      exits 0 — paste the output.
- [ ] **AC6.** No frontmatter or structural damage. Pass bar: `head -4` on three
      files from three domains still shows the `---` / `description:` / `mode:`
      frontmatter intact — paste the output.
- [ ] **AC7.** Doc-integrity gate green. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.

## AC waivers

## Verification

<Commands run and their evidence, e.g. `npx nx run @csprng/web:test` — output summary.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **The clause marker will appear in 37 files, not 36** once `AGENTS.md` and this
  ticket carry the rule text. AC1 is scoped to `.opencode/agents/*.md` and still
  returns 36; anyone re-running the check must keep the path scope (same shape as
  TKT-219c's follow-up note).
- **Read-only agent profiles carry a gate clause they cannot act on.**
  `ci-monitor-subagent.md`, `research-doc.md`, and `research-analyst.md` have no
  dispatch authority over draft tickets, so the clause is inert there. TKT-219c
  left the same shape unexempted to keep AC1's grep checkable; recorded, not
  "fixed".
- **Pre-flight runs before this very ticket is picked up** (user directive,
  standing): the review-loop executes on TKT-258 in `draft` before any dev lane
  is dispatched against it. If the loop rejects 10 times, this ticket closes
  permanently and the propagation does not happen — that outcome is the rule
  working, not a failure to record.
