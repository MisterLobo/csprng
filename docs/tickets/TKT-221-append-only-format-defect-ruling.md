# Ticket: Append-only conflict ruling — house-rules.md:36 wins on log FORMAT defects

- **Type:** docs
- **Priority:** P6
- **Tags:** process, docs
- **Status:** open
- **Responsible agent:** devops-qa (next action: gate notice update after the AGENTS.md amendment)
- **Agents (lifecycle):** Supervisor (author/cutter)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`

## Goal

The two canonical rules that both govern session-log corrections no longer contradict each other: a user ruling (2026-10-05) gives `docs/house-rules.md:36` authority over **format** defects, `AGENTS.md:136` keeps authority over **content**, and the doc-integrity gate stops printing an unresolved contradiction on every run.

## Background / context

Two canonical instructions, opposite answers for the same input (a format defect in a log):

- `AGENTS.md:136` — session logs are "immutable and append-only… Never edit, reorder, or reword an existing section… Corrections to the log itself (including misordered or erroneous sections) go in a NEW appended section, **never in a rewrite**."
- `docs/house-rules.md:36` — "immutable and append-only **iff the format is preserved**… **Where the format is violated** — a wrong or out-of-order timestamp, a duplicate stamp, a malformed section — **append-only does not bind: the owner corrects it immediately**, reordering or correcting the affected entries in place while preserving their content byte-for-byte, and **appends the action to the log**."

The fault line is load-bearing, not theoretical: **103 of the 175** non-canonical session headings in the corpus are the `+0800` offset form (missing colon vs the required `±HH:MM`), so the majority case sits exactly where the two texts disagree. `scripts/gate-doc-integrity.mjs` `printConflict()` prints both citations on every run and resolves neither. Raised to the user during TKT-218b's final gate; ruled: **house rules wins**.

## Scope

- In scope:
  - One dated amendment to `AGENTS.md:136` recording the split (format → house-rules.md:36; content → addition in a new section, which both texts already agree on).
  - The gate's `printConflict()` notice replaced with the ruling, so the gate states the resolved rule instead of an unresolved contradiction.
- Out of scope / non-goals:
  - Reformatting or normalising the 103 `+0800` headings, or any other historical finding. Classification and reporting stay unchanged; this ticket settles which rule governs a FUTURE correction, not which past rows get rewritten.
  - Any change to the gate's classification, baselines, or exit codes.

## Plan

1. Amend `AGENTS.md:136` (Supervisor, cut in the same pass) — one dated amendment, existing text preserved.
2. Gate notice updated to the ruling (devops-qa; `printConflict()` becomes a resolved-rule statement; classification untouched; verify the gate still exits 0 with identical totals).
3. QA gate (owner: devops-qa): `node scripts/gate-doc-integrity.mjs` exit 0, totals unchanged, zero findings naming this ticket; record in `## Audit`.
4. Lead close-out (owner: team lead): verify ACs ticked + commits landed + gate green cited; verdict + SHAs in `## Audit`, flip `Status`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-05 | house-rules.md:36 governs log FORMAT defects; AGENTS.md:136 keeps governing content | User ruling 2026-10-05 ("house rules wins"). It is also the better rule on the merits: format defects are machine-checkable and correctable in place without touching meaning, while a content correction genuinely needs the old claim preserved so a reader can see what changed — the format carve-out keeps that byte-for-byte guarantee explicit instead of implied | Keep both texts and let every run print the contradiction (rejected: a gate that reports an unresolved contradiction every run trains agents to ignore it, and 103 corpus rows have no lawful repair path under the losing rule); give AGENTS.md:136 the win (rejected: it is the broader, less specific clause and would make the majority case permanently uncorrectable) |

## Acceptance criteria

- [ ] `AGENTS.md:136` carries a dated amendment naming the split (format → house-rules.md:36, content → new appended section) with its original text preserved — pass bar: `git diff` on `AGENTS.md` shows additions only, no deletion or reword of the existing sentence.
- [ ] Gate prints the resolved rule instead of the standing conflict — pass bar: `node scripts/gate-doc-integrity.mjs | grep -c "STANDING GOVERNANCE CONFLICT"` returns 0, exit code unchanged at 0, totals identical to the pre-change run (REGRESSION/HISTORICAL-DISCLOSED/PLACEHOLDER/UNDATED).

## Verification

Not yet run.

## Audit

Not yet run.