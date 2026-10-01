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

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| YYYY-MM-DD | <agent> | REQUEST-CHANGES / ACCEPT | <items and how each was resolved> |

Append one row per review round. `Status: reviewed` requires an ACCEPT row here.

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| YYYY-MM-DD | ... | ... | ... |