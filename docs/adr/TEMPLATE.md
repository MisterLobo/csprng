# ADR-NNN: <decision, stated as the thing decided>

- **Status:** draft
- **Tags:** <area, area, area> — max 3, most-specific first (`architecture`, `backend`, `frontend`, `database`, `devops`, `security`, `crypto`, `research`, `process`, `docs`, `dx`, `vision`, `design`)
- **Date:** <YYYY-MM-DD>
- **Linked ticket:** `docs/tickets/TKT-NNN-<slug>.md` (this ADR must be `accepted` before that ticket implements it)
- **Author:** <agent> · **Reviewers:** <agent(s) — the tags name them; the author may not be the sole reviewer

<!-- ADR STRUCTURE (user directive 2026-10-02, binding on new ADRs):
  - PURPOSE and AUDIENCE are required in every ADR and may not be omitted
    or merged into Context. Purpose answers "what problem does this settle
    and why now"; Audience names each agent that acts on this ADR and what
    it owns here. An ADR whose audience cannot be named has no owner and
    does not go to review.
  - The spine is Context → Decision → Alternatives rejected → Consequences
    → References, plus Deferred when something was consciously postponed
    (with owner + what it blocks).
  - Review loop: submit to the reviewers above, address every requested
    change immediately, resubmit until ACCEPT, then promote Status to
    `reviewed` with dated verdicts in the Review record, then prompt the
    user for acceptance. No agent sets `accepted`.
  - REVIEW RUBRIC (user directive 2026-10-22): the six criteria, the house
    scale with the `B−` floor, the one-half-per-reviewer rule, the hard
    10-round cap and the class ledger live in `docs/adr/README.md` ->
    "The review rubric and the round cap". THIS TEMPLATE carries its slots:
    `## Review rubric` (the per-criterion grade and the overall grade), the
    Review record (the grade and half in the verdict cell, the class token
    in the disposition cell), and `## Review rubric and round ledger` (only
    past the cap).
  - Decision logs are append-only (see the block at the end).
-->

## Purpose

What problem this ADR settles, and why it needs deciding now. Two to four sentences, concrete: the forcing function (the bug, the unrepresentable flow, the collision), not an abstract topic statement. If the answer is "we should write this down sometime", it is not ready for review.

## Audience

- **<agent>:** owns <what this ADR decides for them>
- **<agent>:** <what they review or implement>

One row per agent that acts on this ADR. Cross-team decisions (architect, security, performance, product, PM) name their DRI here. This list is also what "submit to the reviewers" resolves against.

## Context

The state before the decision, with evidence: code paths with `file:line`, ticket numbers, measured numbers, the analysis that forced the question. A reader must be able to check every claim. Facts and measurements only — the preference for a direction belongs in Decision.

## Decision

What is decided, stated as the decision and not as the discussion. Then the load-bearing specifics an implementer needs: the shape of the thing (contract, schema, boundary, algorithm), the invariant that must hold, and the rule that fails closed. Numbered sub-decisions (`D1 —`, `D2 —`) when there are more than one, each with its reasoning.

## Alternatives rejected

Each option considered and not taken, with **why**. A rejected option without a reason is not a decision — it is an omission. Record the option a reader would most expect to see argued here, even if the rejection is short.

## Consequences

What becomes true, what becomes harder, what someone else must now do. Include the enforcement surfaces (what gate, test, or contract carries this decision after the ADR closes) and the cost/limitations accepted. Name the trust assumptions this rests on.

## Deferred

Anything consciously postponed, one row each: item, owner, what it blocks, trigger to revisit. If a rejected alternative belongs here instead, it needs the owner and the trigger too — a deferral without them is a silent drop.

## References

- [file or ADR](../../…) — what it contributes

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade.

One row per criterion the reviewer graded. **A bare letter with no finding is not a grade** — the third column is the evidence that sets it, and the reviewer audits its own grade.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | <A+..F> | <the tree-state reason that is cited, or the one that is re-derived> |
| B — Goal | <A+..F> | <how the decision is stated, or what is implicit> |
| C — Substance | <A+..F> | <the rule that is unreachable or inexpressible, or why none is> |
| D — Alternatives | <A+..F> | <the rejection with no reason, or why each has one> |
| E — Deferred | <A+..F> | <the open item with no owner or trigger, or why each has one> |
| F — Exposure | <A+..F> | <the rule that fails open, or why each fails closed> |

**Halves and the overall grade:** <reviewer> — <half> — <grade>; <reviewer> — <half> — <grade>. **Overall: <grade>** (the lowest half grade; the floor is `B−`).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| YYYY-MM-DD | <agent> | REQUEST-CHANGES — <half> half, grade <A+..F> (house floor B−) | <CLASS> ×<n> — <items and how each was resolved> |

Append one row per review round. `Status: reviewed` requires an ACCEPT row here.

**The verdict cell carries the grade and the half**, and **the disposition cell BEGINS with the round's class token** (`DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE`, with its count) so the ledger is machine-readable and the loop can see why it is long. A round dominated by `PROPAGATE`/`MECHANIC`/`STALE` means the propagation is manual: build the check that would have caught it, run it, then resubmit.

**The round cap is 10, and it is hard.** An ADR that has not reached ACCEPT within 10 rounds does not get another round and is not promoted — the author records the ledger below and escalates to the user.

## Review rubric and round ledger

*Only when the ADR passed the 10-round cap: the per-round ledger that shows WHY the loop was long. Omit this section otherwise.*

| Rounds | Items | Dominant class | What it SHOULD have triggered |
| ------ | ----- | -------------- | ------------------------------ |
| <1-N> | <n> | <CLASS> | <the response the class calls for> |

**The diagnosis:** <why the loop was long, and which part of it was mechanical> — **Overall: <grade>**

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| YYYY-MM-DD | ... | ... | ... |