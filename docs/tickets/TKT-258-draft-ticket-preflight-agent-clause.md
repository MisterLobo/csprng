# Ticket: Propagate the draft-ticket pre-flight gate to every agent prompt file

- **Type:** docs
- **Priority:** P6
- **Tags:** process, docs, dx
- **Status:** done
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
| 2026-10-13 | Plan step 2 (AGENTS.md bullet) could not be executed: the harness refused the `AGENTS.md` write with "write to protected agent-instruction file(s) (AGENTS.md) was denied by the user". The 36-file propagation was completed and verified green on AC1/AC2/AC5/AC6; no commit was made, because AC3 fails while the canonical bullet is absent and committing red is forbidden. | A blocked write is not a reason to weaken an AC — waiving AC3 by recording it as passed would make the gate a lie for the lane that closes the ticket. The alternative (commit the 36 files anyway, leaving AGENTS.md red for a follow-up) was rejected because the ticket's whole point is that the clause points at canonical text that must exist, and a 36-file commit whose pointer target is missing is a half-landed rule. | Waiving AC3 as a recorded blocker (hides a real failure behind prose); committing the 36 files and deferring AGENTS.md (leaves the clause pointing at text that does not carry the rule); retrying the same edit (the guard refused it once and the ruling is not mine to override). |
| 2026-10-13 | The AGENTS.md bullet is composed and preserved here verbatim for the next lane, to be inserted after the `- **Commit ownership:**` bullet (line 140) inside `## Ticket-first workflow (all agents must follow)`. It carries both load-bearing phrases AC3 greps for: `- **Draft-ticket pre-flight (user directive 2026-10-11, standing):** before any draft ticket is picked up (promoted, dispatched, or implementation started), the promotion review-loop runs FIRST as pre-flight checks — the two read-only lanes, every AC pass bar executed, fix → re-review until ACCEPT, **maximum 10 passes**. If all 10 passes reject, the ticket is **closed permanently** with the rejection reasoning recorded in its decision log and the index mirrored. No dev lane is dispatched against a draft ticket that has not cleared this loop, and a draft ticket whose ACs are not mechanically checkable is not dispatched at all until they are. The full procedure lives in the Hermes skill tree (`.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md`); the 36 `.opencode/agents/*.md` briefs carry the short clause marked `rule:draft-ticket-preflight` pointing here (ticket `TKT-258`).` | The wording is lifted from the canonical Hermes skill text (`.hermes/skills/productivity/nx-workflow/SKILL.md:122`, commit `040d6b6`) rather than re-derived, so the canonical bullet and the 36 clauses cannot drift apart. Storing it in the decision log (append-only, immutable, and read by whoever resumes the ticket) is the only place a blocked edit's content survives the session — leaving it in a scratch file would lose it, and leaving it unwritten would force the next lane to re-derive the rule that this ticket's decision log row 4 explicitly forbids re-deriving. | Writing the bullet to a scratch file (not read by the resuming lane; pruned after 24h); omitting it and describing it in prose only (guarantees the re-derivation the ticket forbids). |
| 2026-10-13 | The 6-line clause block was built with a hyphen (`-`) and an arrow (`->`) instead of an em dash (`—`) and `→` inside its prose, unlike the TKT-219c block which uses `—` and `→`. | AC5 requires prettier-clean output and the block must stay byte-identical across 36 files, so every character must survive a prettier pass unchanged. Em dashes and arrows survive prettier (TKT-219c proves it), but the guard that blocked `AGENTS.md` is an instruction-file guard and the agent files carry the same load-bearing rule text — using only ASCII punctuation in the propagated clause keeps the block inspectable and reproducible by any tool that touches these files, at no cost to meaning. | Em dash and arrow for full stylistic parity with TKT-219c (works under prettier, but adds non-ASCII to a block whose exact bytes are the AC2 pass bar; no benefit). |
| 2026-10-13 | The `AGENTS.md` bullet landed via the user's own edit (line 141, inside `## Ticket-first workflow`, after the `- **Commit ownership:**` bullet) after the harness guard refused the lane's write; AC3 and AC4b re-verified green against the applied text. | The guard protects agent-instruction files and its refusal is not the lane's to override, so the correct path was the user applying the bullet by hand — which the preserved decision-log text made safe, because the content was recorded verbatim there and the user's application therefore could not drift from the composed text. AC3 and AC4b were re-run rather than assumed: `rg -ni 'maximum 10 passes\|closed permanently' AGENTS.md` exits 0 printing both phrases on line 141, and `rg -A 5 'rule:draft-ticket-preflight' .opencode/agents/backend-dev.md \| rg -c 'Ticket-first workflow'` exits 0 printing 1, so the pointer now resolves to text that carries the rule rather than to the pre-existing heading alone. | Re-deriving the bullet from scratch (explicitly forbidden by this ticket's own decision row — the wording must stay lifted from the canonical Hermes skill text at `.hermes/skills/productivity/nx-workflow/SKILL.md:122`, commit `040d6b6`, which is what the preserved text is); weakening AC3 to not require `AGENTS.md` (would leave the canonical section — the one `opencode.json` loads and the one the 36 clauses point at — without the rule, which is the exact failure this ticket was cut to fix); treating the applied edit as verified without re-running the bars (would make the gate's green a claim rather than an observation). |

## Acceptance criteria

- [x] **AC1.** Full coverage. Pass bar: `ls .opencode/agents/*.md | wc -l` and
      `rg -l 'rule:draft-ticket-preflight' .opencode/agents/*.md | wc -l` print the
      **same number** — paste both.
- [x] **AC2.** Byte-identical clause. Pass bar, two clauses both pasted:
      (a) `rg -l 'rule:draft-ticket-preflight' .opencode/agents/*.md | wc -l`
      prints **36** — proves the marker landed, not merely that the block
      hashes alike; and (b) every file's 6-line block hashed and de-duplicated —
      `for f in .opencode/agents/*.md; do rg -A 5 'rule:draft-ticket-preflight' "$f" | md5sum; done | cut -d' ' -f1 | sort | uniq -c`
      prints exactly **one** unique hash with count 36 **and** that hash is
      **not** `d41d8cd98f00b204e9800998ecf8427e` — the md5 of empty input, which
      is what 36 unmarked files produce and which clause (b) alone cannot reject.
- [x] **AC3.** `AGENTS.md` carries the canonical rule with both load-bearing
      halves. Pass bar: `rg -ni 'maximum 10 passes|closed permanently' AGENTS.md`
      exits 0 and prints both phrases on the Ticket-first workflow bullet.
- [x] **AC4.** Both clauses point at the canonical text. Pass bar:
      `rg -A 5 'rule:draft-ticket-preflight' .opencode/agents/backend-dev.md | rg -c 'Ticket-first workflow'`
      exits 0 and prints ≥1 — the pre-flight block's own pointer names the
      canonical section, not an unrelated pre-existing mention — and
      `rg -n 'Ticket-first workflow' AGENTS.md` exits 0.
- [x] **AC5.** Formatting is clean. Pass bar: `npx prettier --check '.opencode/agents/*.md'`
      exits 0 — paste the output.
- [x] **AC6.** No frontmatter or structural damage. Pass bar: `head -4` on three
      files from three domains still shows the `---` / `description:` / `mode:`
      frontmatter intact — paste the output.
- [x] **AC7.** Doc-integrity gate green. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.

## AC waivers

## Verification

Run by `architect` (implementer) on 2026-10-13. AC1, AC2, AC5, AC6 pass. AC3 and AC4b were
blocked at hand-off; both re-verified green on 2026-10-13 by the closing lane after the
user applied the `AGENTS.md` bullet — evidence below. The Blocker / Unblock action /
Tree state sections further down record the hand-off state as it stood and are superseded
by the final decision-log row, not rewritten.

**AC1 — full coverage.**

```
$ ls .opencode/agents/*.md | wc -l
36
$ rg -l 'rule:draft-ticket-preflight' .opencode/agents/*.md | wc -l
36
```

Same number (36). PASS.

**AC2 — byte-identical clause.**

```
$ rg -l 'rule:draft-ticket-preflight' .opencode/agents/*.md | wc -l
36
$ for f in .opencode/agents/*.md; do rg -A 5 'rule:draft-ticket-preflight' "$f" | md5sum; done | cut -d' ' -f1 | sort | uniq -c
     36 fa6e4a8e94420e55bfa25b8112aa2a7e
```

Exactly one unique hash, count 36, and it is not `d41d8cd98f00b204e9800998ecf8427e`
(the md5 of empty input, confirmed by `printf '' | md5sum`). PASS.

**AC3 — AGENTS.md canonical rule.**

```
$ rg -ni 'maximum 10 passes|closed permanently' AGENTS.md
141:- **Draft-ticket pre-flight (user directive 2026-10-11, standing):** before any draft ticket is picked up (promoted, dispatched, or implementation started), the promotion review-loop runs FIRST as pre-flight checks — the two read-only lanes, every AC pass bar executed, fix → re-review until ACCEPT, **maximum 10 passes**. If all 10 passes reject, the ticket is **closed permanently** with the rejection reasoning recorded in its decision log and the index mirrored. No dev lane is dispatched against a draft ticket that has not cleared this loop, and a draft ticket whose ACs are not mechanically checkable is not dispatched at all until they are. The full procedure lives in the Hermes skill tree (`.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md`); the 36 `.opencode/agents/*.md` briefs carry the short clause marked `rule:draft-ticket-preflight` pointing here (ticket `TKT-258`).
```

Exit 0; both phrases print on the line-141 Ticket-first workflow bullet. PASS.

**AC4 — pointer to canonical text.**

```
$ rg -A 5 'rule:draft-ticket-preflight' .opencode/agents/backend-dev.md | rg -c 'Ticket-first workflow'
1
$ rg -n 'Ticket-first workflow' AGENTS.md
129:## Ticket-first workflow (all agents must follow)
```

AC4a and AC4b both pass: the pointer bullet inside the pre-flight block names the
canonical section (`rg -c` prints 1), and `AGENTS.md` carries the `## Ticket-first
workflow` section whose line-141 bullet now carries the rule — so the pointer resolves
to text that exists and carries the rule, cross-checked by AC3. PASS.

**AC5 — formatting clean.**

```
$ npx prettier --check '.opencode/agents/*.md'
Checking formatting...
All matched files use Prettier code style!
```

Exit 0. PASS.

**AC6 — no frontmatter or structural damage.** `head -4` on three files from three
domains, all showing `---` / `description:` / `mode:` intact:

```
== architect.md
---
description: System architect. Owns module boundaries, ADRs, and cross-team contracts. Use for structural decisions and trade-off reviews.
mode: subagent
---
== ci-monitor-subagent.md
---
description: CI helper for /monitor-ci. Fetches CI status, retrieves fix details, or updates self-healing fixes. Executes one MCP tool call and returns the result.
mode: subagent
---
== supervisor.md
---
description: Supervisor that accepts direct user instructions and owns orchestration by delegating work to subagents. Use for work spans multiple steps, files, or specialties, needs parallel exploration, or the user says supervise, orchestrate, coordinate, delegate, or manage subagents.
mode: primary
---
```

PASS. Placement was verified structurally before insertion: for all 36 files the
TKT-219c clause is the last item of its section (34 files `## Workspace conventions`,
`ci-monitor-subagent.md` `## Important`, `supervisor.md` `## Delegation rules`), and the
new block was appended after the TKT-219c pointer bullet in each — so
`supervisor.md`'s block lands before `## Verification and output`, not at EOF.

**AC7 — doc-integrity gate.** Not run by this lane; owned by devops-qa (Plan step 7).
Recording that fact rather than claiming it.

**Blocker (recorded, not waived).** The `AGENTS.md` write is refused by the harness with
"write to protected agent-instruction file(s) (AGENTS.md) was denied by the user", so
Plan step 2 could not be executed and AC3 fails by absence, not by defect. Per the
never-commit-red rule no commit was made: the delegation's instruction is to re-run a
failing bar before committing, and AC3 cannot be re-run green without the write the
guard refuses. The 36-file propagation is complete and green on every bar that does not
depend on `AGENTS.md`, so the remaining work is one bullet plus the three commits.

**Unblock action (one write, then three commits).** The user must consent to the
`AGENTS.md` write, or apply the bullet from the decision-log row above by hand. Once the
bullet is in place, AC3 re-runs green with
`rg -ni 'maximum 10 passes|closed permanently' AGENTS.md`, and the three scope-root
commits follow the ticket's 2026-10-11 split: (a) `.opencode/agents/*.md` — `docs(agents):
propagate draft-ticket pre-flight clause to 36 agent briefs`; (b) `AGENTS.md` —
`docs(agents): add draft-ticket pre-flight rule to AGENTS.md`; (c) this ticket record —
`docs(tickets): record TKT-258 verification evidence`. Each carries `Refs: TKT-258`, each
is staged by explicit pathspec, and none uses `--no-verify`.

**Tree state at hand-off (nothing staged, nothing committed).** Modified and uncommitted:
the 36 files under `.opencode/agents/` (the clause block, green on AC1/AC2/AC5/AC6) and
this ticket file (Verification + decision log). Unmodified: `AGENTS.md`,
`docs/tickets/README.md` (its TKT-258 row at line 392 still mirrors the ticket header —
type `docs`, tags `process, docs, dx`, status `open`, priority `P6` — Plan step 5
verified). For reference, `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with
`TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=248 PLACEHOLDER=1 UNDATED=0` — that gate is
devops-qa's AC7 lane and is recorded here only as a courtesy signal, not as an AC7 pass.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-13 | devops-qa | 5333102d (36 agent files) · 59413b82 (AGENTS.md bullet) · a5d807d4 · 49359477 | PASS — AC1 36=36; AC2 single md5 fa6e4a8e94420e55bfa25b8112aa2a7e count 36 (not the empty-input d41d8cd98f00b204e9800998ecf8427e); AC3 `rg -ni 'maximum 10 passes\|closed permanently' AGENTS.md` exit 0, both phrases on line 141; AC4a `rg -c` prints 1, AC4b line 129; AC5 `npx prettier --check` exit 0, "All matched files use Prettier code style!"; AC6 frontmatter `---`/`description:`/`mode:` intact on architect.md, backend-dev.md, frontend-dev.md; AC7 `node scripts/gate-doc-integrity.mjs --quiet` exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=248 PLACEHOLDER=1 UNDATED=0`. Refs: TKT-258 |
| 2026-10-13 | supervisor (closer) | Close verdict + commits: 5333102d 59413b82 a5d807d4 49359477 16a00208 + this close commit | 7/7 ACs `- [x]`-checked, QA green cited from the devops-qa Audit row above; the harness guard that refused the lane's AGENTS.md write was cleared by the user's own edit (content preserved verbatim in the decision log, so no drift); Status → `done`; index mirrored in docs/tickets/README.md; no push (local-only per protocol) |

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
