<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# TKT-294 — The ADR review rubric, the hard round cap, and the integrity gate

- **Status:** in-progress
- **Priority:** P2
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter, owner); devops-qa (gate owner); backend-lead (rubric reviewer of record)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Parent:** none — this is a **repo-wide process** ticket: the rule it owns applies to EVERY ADR, not to one decision.
- **Depends on:** none.
- **Blocks:** none.

## Goal

Give the ADR review a **pass bar** and a **ceiling**, so an ADR's review loop is bounded and its verdict is auditable — and make the rule's mechanical half **machine-enforced**, so the defect classes that make a review long are caught by a script rather than by another review round.

The repository already had both for TICKETS (`AGENTS.md`'s rubric: an `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F` scale with a `B−` floor, and a 10-pass cap under TKT-258) and neither for ADRs: `docs/adr/README.md` said only "resubmit until the reviewers return ACCEPT" — a **stopping rule**, not a pass bar, with no ceiling. ADR-038 ran **12 rounds** against that, and nothing in the process could say *why* it was long.

## Background / context

- **The asymmetry is the finding.** The ticket promotion review has a rubric AND a cap; the ADR review had NEITHER. The rubric that actually governed ADR-038's late rounds was the six questions the USER supplied mid-flight — ad-hoc, from the user, not from the repo.
- **The rubric was already house practice, just not written down.** The ADR-039 lane grades ADRs on the house scale (`C+`, `B−`, "house floor B−") and puts the grade in the review record's verdict cell, and splits the grade by domain half ("the buildability half only (the `backend` tag); the `security` half is the security reviewer's"). This ticket makes that practice explicit rather than inventing a parallel shape.
- **ADR-038's loop was long for a diagnosable reason, and the reason is now a rule.** Its 12 rounds broke down as: rounds 1-6 and 9-10 legitimately `DESIGN`/`STALE` (the withdrawal-annotation discipline); rounds 7-8 **43 items, all mechanical** (`REACH` + `STALE`); rounds 11-12 **~20 of 31 items were defects the previous round's own hand-derived propagation introduced** (`PROPAGATE` + `MECHANIC`). **The loop's cost was the manual propagation, not the decisions.**
- **A gate that has never been wrong has not been tested.** The new gate was proven three ways before it was landed: it fires on the historical pre-fix ticket content (19 findings on TKT-103g, 17 on TKT-103d, where it reports 0 today); it **blocks** on a deliberate injection (exit 1, 8 findings); and it is green by construction at adoption (`REGRESSION=0`).
- **Provenance.** The rule was extracted from the ADR-038 review (TKT-103). The process commits made before this ticket existed carried `Refs: TKT-103` because the commit-time gate requires a footer and **no ticket owned the rule** — that ownership gap is what this ticket closes. The ADR-038-specific artefacts (its per-criterion rubric table, its class-token ledger) remain TKT-103's and keep that ref.

## Scope

- In scope:
  - **The rubric** — six criteria (**A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure**), the house scale with the `B−` floor, and the **BARS**: what a reviewer must SEE to set each grade, so the grade is auditable rather than asserted. Lives in `docs/adr/README.md` → *The review rubric and the round cap*.
  - **The one-half-per-reviewer rule** — each reviewer grades its own domain's half and names it; the overall grade is the **lowest** half grade.
  - **The hard 10-round cap** — past it: no more rounds, not promoted, the author records the ledger and escalates to the user. Not waivable by the author.
  - **The class ledger** — every round files its findings under a class (`DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE`), **machine-readably**, in the review record's disposition cell. A round dominated by `PROPAGATE`/`MECHANIC`/`STALE` means the propagation is MANUAL: build the check, run it, then resubmit.
  - **The template slots** — `docs/adr/TEMPLATE.md` carries `## Review rubric` (the per-criterion grade table), the graded verdict cell, the class token, and `## Review rubric and round ledger`.
  - **The gate** — `scripts/gate-adr-review-integrity.mjs`, wired into `.husky/pre-commit` (fail-closed).
- Out of scope / non-goals:
  - **Judging the substance** — the rubric's GRADED criteria are review verdicts, never gate findings. A regex cannot judge sufficiency, and a gate that guesses teaches lanes to reach for `--no-verify`.
  - **Re-grading the ADRs that predate the rubric** — ADR-022a, ADR-030 and ADR-035 are at `reviewed` without a rubric grade; the gate reports them HISTORICAL-DISCLOSED and they are not re-litigated. Any ADR entering the loop NOW must carry a grade.
  - **The TKT-103 family** — ADR-038's own rubric record and class tokens are TKT-103's work.

## Implementation details

### 1. The rubric's three homes, and why three

- **`docs/adr/README.md`** — the rule itself, where an ADR author reads it.
- **`AGENTS.md`'s ADR bullet** — the auto-loaded house rules, so an agent that reads only those sees the rubric, the cap and the gate's name.
- **`docs/adr/TEMPLATE.md`** — the SLOTS, so a new ADR has somewhere to put the grade and the ledger without inventing a shape.

A rule with no slot is a convention; a slot with no rule is a form. Both, or neither works.

### 2. The gate's finding classes, and what it deliberately does NOT judge

| Class | Finding | What it means |
| ----- | ------- | ------------- |
| F1 | an Enforcement-surface bar states a test bar but carries no carrier | `REACH` |
| F2 | a carrier does not resolve to a real acceptance criterion | `REACH` |
| F3 | a `-run` selects a test no assertion requires to exist | `MECHANIC` |
| F3b | a `-list` and its `grep -cE` alternation disagree | `MECHANIC` |
| F4 | a `-list` scope does not cover its `-run` scope | `MECHANIC` |
| F5 | a threshold exceeds the alternation it counts | `MECHANIC` |
| F6 | an acceptance criterion's code span is unbalanced | `MECHANIC` |
| F7 | a `grep -cE` alternation is not `$`-anchored | `MECHANIC` |
| F8 | an ADR at `reviewed` carries no overall grade or no dated verdict | the rubric's record |
| F9 | an ADR past the 10-round cap carries no class ledger | the cap |
| F10 | the rubric table has no graded row for a criterion | the rubric's record |
| F11 | a review round's disposition does not begin with a class token | the ledger |

**F3b is the one that mattered most**: an assertion's effective set is the **INTERSECTION** of its `-list` pattern and its `grep -cE` alternation, because the command prints the `-list`'s matches and the grep counts the ones the alternation matches. Reading either side alone is how a bar ends up counting a test it never asked for — the exact defect that cost ADR-038's rounds 11-12.

**The gate's boundary is in its own header**: the graded criteria are review verdicts; the gate proves STRUCTURE (a carrier resolves, a bar is real, a record exists) and never QUALITY.

### 3. The adoption anchor, and why it is the house one

An artifact created **on or after** the rule's adoption date (`2026-10-22`) is subject to the rule; anything older is grandfathered, and an artifact with no parseable date is grandfathered too. This is the same anchor `gate-ticket-scope-clarity.mjs` uses (`Created >= RULE_ADOPTED_FROM`). The gate is therefore green by construction at adoption and catches NEW drift only.

## Acceptance criteria

- [ ] **AC1 — the rubric is in both homes, and an agent that reads only `AGENTS.md` sees it.** Pass bar: `grep -c "Review rubric (user directive 2026-10-22)" AGENTS.md` → exit 0, output ≥ 1, and `grep -c "The review rubric and the round cap" docs/adr/README.md` → exit 0, output ≥ 1.
- [ ] **AC2 — the rubric carries BARS, not just questions.** Pass bar: `grep -c "The six criteria, and the BARS that set each grade" docs/adr/README.md` → exit 0, output ≥ 1, and `grep -cE "^\| \*\*A — Context\*\*" docs/adr/README.md` → exit 0, output ≥ 1 (a bar table with a row per criterion).
- [ ] **AC3 — the template carries the slots.** Pass bar: `grep -c "## Review rubric" docs/adr/TEMPLATE.md` → exit 0, output ≥ 1, `grep -c "## Review rubric and round ledger" docs/adr/TEMPLATE.md` → exit 0, output ≥ 1, and `grep -c "house floor B−" docs/adr/TEMPLATE.md` → exit 0, output ≥ 1.
- [ ] **AC4 — the gate is fail-closed and green by construction.** Pass bar: `node scripts/gate-adr-review-integrity.mjs` → exit 0, `REGRESSION=0`; and the gate's own finding classes are present in its source (`grep -c "F3b" scripts/gate-adr-review-integrity.mjs` → output ≥ 1, `grep -c "F11" scripts/gate-adr-review-integrity.mjs` → output ≥ 1).
- [ ] **AC5 — the gate is wired into the commit path.** Pass bar: `grep -c "gate-adr-review-integrity.mjs" .husky/pre-commit` → exit 0, output ≥ 1.
- [ ] **AC6 — an ADR in the loop carries the rubric's record.** Pass bar: `node scripts/gate-adr-review-integrity.mjs` → exit 0 with no `F8`/`F10`/`F11` finding against any ADR at `reviewed`; and `grep -c "## Review rubric" docs/adr/ADR-038-vertical-policy-subject.md` → exit 0, output ≥ 1.
- [ ] **AC7 — the class ledger is machine-readable, not a convention.** Pass bar: `node scripts/gate-adr-review-integrity.mjs` → exit 0 with no `F11` finding, and the ADR-038 review record's rows carry class tokens (`grep -cE "^\| 2026-10-22 .*\| (DESIGN|REACH|EXPRESS|PROPAGATE|MECHANIC|STALE|NONE) " docs/adr/ADR-038-vertical-policy-subject.md` → output ≥ 30).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

- `node scripts/gate-adr-review-integrity.mjs` → exit 0, `REGRESSION=0`, `HISTORICAL-DISCLOSED=22` (ADR-022a, ADR-030, ADR-035 — at `reviewed` without a rubric grade; the rubric did not exist to require one of them).
- `node scripts/gate-doc-integrity.mjs` → exit 0, `REGRESSION=0`, `HISTORICAL-DISCLOSED=264`.
- `gate-ticket-uniqueness.mjs`, `gate-ticket-scope-clarity.mjs`, `gate-path-leak.mjs`, `gate-session-stamp-order.mjs`, `gate-session-stamp-future.mjs` → all PASS.
- **The gate was proven, not assumed**: against the pre-fix ticket content (`git show a6addde3:docs/tickets/TKT-103g-...md`) the same checks produced **19 findings on TKT-103g and 17 on TKT-103d**, where they report **0** today; and a deliberate injection (three `-run` names dropped from AC12b's existence assertion) made the gate exit **1** with 8 findings. The injection was reverted.

## Audit

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_

## Risks / open questions

- **The class ledger's provenance is retrospective for ADR-038.** Its per-round class tokens are the Supervisor's classification of each round's item text, not the reviewers' own filing. New rounds file the class at review time, so the ledger stops being a reconstruction.
- **The graded half is still a human act.** The gate proves the rubric's record EXISTS and is well-formed; it cannot prove a grade is correct, and the rubric says so in its own header.
- **The ADRs at `reviewed` without a grade** (ADR-022a, ADR-030, ADR-035) are reported and grandfathered. If the user wants them graded, that is a separate ask — the rubric's own rule is that a grade is issued by a reviewer of the half, and those ADRs' review loops are closed.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | **This ticket OWNS the ADR review rubric, the 10-round cap, the class ledger and the integrity gate — as a repo-wide PROCESS rule, not as ADR-038's work.** | The rule applies to every ADR, and until this ticket existed no ticket owned it: the process commits had to borrow `Refs: TKT-103` because the commit-time gate demands a footer and no owner existed. A process rule with no owner has no lifecycle, and its commits mis-state their scope. | Keep borrowing TKT-103 (rejected: a repo-wide rule stamped with one decision's ticket is a false traceability claim); make ADR-038 own it (rejected: the rule is not ADR-038's — ADR-038 is where the need was found); leave the rule unowned (rejected: that is the gap this ticket closes). |
| 2026-10-22 | **The rubric REUSES the house scale, the house floor and the ADR-039 lane's existing practice** — the same `A+ … F` scale with `B−` as the floor, the grade in the verdict cell, and the half-split. | The ticket rubric's scale is already in `AGENTS.md`, and the ADR-039 lane already grades ADRs with it. A second scale for ADRs would split the corpus's vocabulary for no gain; the gap was that the practice was unwritten, not that it was absent. | Invent an ADR-specific scale (rejected: a second scale for the same judgement is a fork); leave the scale implicit (rejected: a grade with no stated scale is not auditable). |
| 2026-10-22 | **The rubric's mechanical half is a GATE, not a review convention, and it was proven before it was landed.** | ADR-038's rounds 7-8 (43 items) and 11-12 (~20 of 31) were mechanical — a rule with no carrier, a bar that cannot fail, a `-list` scoped to the wrong package. Those are decidable by a script, and a review round that finds them is a wasted round. A gate catches them once, for every future ADR. | Keep the class ledger as a convention (rejected: a convention is not checked, and the ledger's value is that it makes the loop's cost visible); review the mechanical classes by hand (rejected: that is the treadmill that produced 12 rounds). |
| 2026-10-22 | **The gate is deliberately scoped to the MECHANICAL half and says so in its header.** | The rubric's graded criteria (is the decision right? is the context grounded?) are review verdicts. A regex cannot judge sufficiency, and a gate that guesses teaches lanes to reach for `--no-verify` — the house doctrine, and the reason `gate-ticket-scope-clarity.mjs` declares itself a structural floor. | Grade the substance in the gate (rejected: unjudgeable by regex, and a wrong guess teaches the wrong lesson); drop the gate and keep the rubric (rejected: a pass bar with no enforcement is prose). |
