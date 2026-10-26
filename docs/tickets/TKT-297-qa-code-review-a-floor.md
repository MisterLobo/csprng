<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, implementing -->

# TKT-297 — The QA-stage code review, its A floor, and the closure gate

- **Type:** docs
- **Priority:** P5
- **Tags:** process, docs, dx
- **Status:** open
- **Responsible agent:** architect
- **Agents (lifecycle):** supervisor (author/cutter); architect (propagation — canonical docs, the 36 agent briefs, the Hermes skill tree); devops-qa (gate owner — `L8` in [gate-doc-integrity.mjs](../scripts/gate-doc-integrity.mjs)); project-manager (index row); backend-lead (QA lane — executes every AC pass bar, grades the rubric); devops-qa (doc-integrity gate, final, read-only); supervisor (closer)
- **Created:** 2026-10-26
- **Linked sessions:** `docs/sessions/2026-10-26.md`
- **Parent:** none — this is a **repo-wide process** ticket: the rule it owns applies to EVERY code-change ticket, not to one change.
- **Depends on:** none.
- **Blocks:** every code-change ticket's closure from the rule's adoption date onward.

## Goal

Give the QA stage a **code review** — a graded, evidence-backed review of the code a ticket delivered, performed by a reviewer who did not write it — and make its grade a **hard gate for closure**: a ticket whose delivered code does not meet the bar does not close, whatever its AC boxes say.

The repository already grades two *other* artifacts and neither of them is the delivered code: the draft-ticket promotion review grades a ticket's `## Implementation details` ([house-rules.md](../house-rules.md), user directive 2026-10-15), and the ADR review rubric grades a *decision* ([docs/adr/README.md](../adr/README.md), user directive 2026-10-22). Both use the house scale with a `B−` floor. **The delivered code had no graded review at all** — a ticket could ship a stub, a drive-by rewrite, or a hardcoded credential and still close on green mechanical AC bars (the "stub passes mechanical bars" class, recorded in the [nx-workflow skill](../../.hermes/skills/productivity/nx-workflow/SKILL.md)). This ticket adds that review, with a deliberately stricter floor, and enforces it.

## Background / context

- **The gap is a graded review of the ARTIFACT, not of the ticket.** `AGENTS.md`'s QA gate workflow runs tests, then static analysis, then the doc-integrity gate, then close. Nothing in that sequence asks whether the code is *good*, *pragmatic*, *secure*, *production-grade*, *testable*, or whether it actually meets the ticket's own `## Goal` and `## Scope`. The AC bars can all be green on a stub.
- **The user's directive (2026-10-26), verbatim intent.** The QA stage must include code reviews where the delivered code is graded on quality and on whether it meets the ticket's `## Goal` and `## Scope`; the minimum pass bar is `A`; anything lower is subject to requested changes or rejection; the grade is a hard gate for closure; and every agent must be aware of it at all times.
- **The reviewer must be independent.** The review is performed by the **team lead** (or the owning lane's lead) — **never** the implementer and **never** the dev agent that wrote the change. This is the same independence principle the repo already holds for the ADR review loop (the authoring agent may not be the sole reviewer of its own ADR) and for the fast-lane minimums ("non-author acceptor for every normative value/pin/claim — author is never acceptor", [docs/tickets/README.md](../tickets/README.md)).
- **The floor is deliberately stricter than the other two rubrics, and the user ruled on the interaction.** The new code review floors at `A`; the ticket-clarity review and the ADR review keep their `B−` floor unchanged. The user was asked directly and chose "only the new code review" (2026-10-26). Rationale: the other two grade *documents* (a ticket's stated details, a decision's context) whose cost of being slightly loose is rework; this one grades *shipped code* whose cost of being loose is a defect in the tree.
- **Precedent for the shape.** [TKT-294](TKT-294-adr-review-rubric-and-cap.md) added the ADR review rubric + hard round cap + integrity gate as a repo-wide process rule owned by `supervisor`; [TKT-219c](TKT-219c-agent-prompt-clause.md) and [TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md) propagated a rule clause to all 36 `.opencode/agents/*.md` briefs with `architect` as the implementing lane. This ticket is the same class of work.
- **The gate is green by construction at adoption.** No ticket in the corpus was `Created` on or after 2026-10-25 (measured at cut: the newest tickets are dated 2026-10-24 or earlier), so an adoption anchor of **2026-10-26** grandfathers every one of the 237 `done` tickets. No `LIFECYCLE_BASELINE` pin is required — but the lane MUST re-measure this at implementation time and pin any exception it finds, recording the pin in this ticket's decision log.

## Scope

- In scope:
  - **The rule** — the QA-stage code review, its six criteria and their bars, the `A` floor, the reviewer-independence rule, the audited verdict, and the hard closure gate. Lives in [house-rules.md](../house-rules.md) (canonical) and `AGENTS.md` (auto-loaded).
  - **The rubric's record slots** — the `## Audit` row a `done` ticket must carry, and the Plan step that produces it, in [docs/tickets/TEMPLATE.md](../tickets/TEMPLATE.md).
  - **The awareness propagation** — the rule clause in all 36 `.opencode/agents/*.md` briefs, in [docs/dos-and-donts.md](../dos-and-donts.md), and in the `.hermes/skills/productivity/nx-workflow/` tree (`SKILL.md` + `references/ticket-promotion-review.md`).
  - **The mechanical floor** — check `L8` in [gate-doc-integrity.mjs](../scripts/gate-doc-integrity.mjs), the doc-integrity gate's ticket-lifecycle lane (its `L1`–`L7` checks live there and `devops-qa` owns the file).
  - **The cross-reference** — one qualifying line in [docs/adr/README.md](../adr/README.md), whose rubric section currently claims the ADR review "uses the SAME scale and the SAME floor" as the ticket rubric.
- Out of scope / non-goals:
  - **Re-grading the delivered code of tickets that already closed.** Pre-anchor `done` tickets are grandfathered and reported as an aggregate count, never re-litigated and never edited.
  - **Changing the `B−` floor of the ticket-clarity review or the ADR review rubric.** The user ruled the `A` floor applies to the new code review only (2026-10-26).
  - **Judging the substance in the gate.** The gate proves the code-review record EXISTS, names a `-lead` owner, and carries a passing grade token. Whether the grade is *correct* is a review verdict, never a gate finding — a regex cannot judge quality, and a gate that guesses teaches lanes to reach for `--no-verify`.
  - **Grading the ticket's own `## Audit` prose** — no new ticket sections beyond the `Code review` row.
  - **Any product/runtime code.** This ticket changes governance text and one gate script; it changes no runtime behaviour.

## Implementation details

### 1. The rule — the verbatim text the propagation lane lands

The propagation lane lands this text (headings and tokens are load-bearing: the AC pass bars grep for them).

**In [house-rules.md](../house-rules.md)** — a new subsection under `### All Agents`, heading `### QA-stage code review (user directive 2026-10-26)`:

> **QA-stage code review (user directive 2026-10-26).** Every code-change ticket's QA stage includes a **code review** of the delivered code, graded on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`.
>
> - **Who performs it.** The **team lead** (`backend-lead` / `frontend-lead` / `database-lead` / `devops-lead`) or the owning lane's lead. **Never the implementer, and never the dev agent that wrote the change.** Independence is the point — the author is never the acceptor.
> - **What it grades** — six criteria (the rubric's bar table lives with it):
>   - **A — Quality** — follows the repo's established patterns; lint/format/type-clean; explicit error handling; no dead code, no invented patterns, no debug leftovers.
>   - **B — Pragmatic** — the smallest change that meets the Goal; no over-engineering, no speculative generality, no drive-by refactors, no scope creep.
>   - **C — Secure** — fail-closed defaults; no secrets or credentials in code; no authz or tenant-isolation bypass; no PII in logs; least privilege; safe constructs.
>   - **D — Production-grade** — observable; resilient (timeouts, retries, graceful degradation); configurable via env; no hardcoded env-specific values; deployable as committed. **If the code is deliberately NOT production-grade, the reviewer MUST state the reasoning** (spike, prototype, disabled-by-default flag).
>   - **E — Testability** — behaviour is testable: seams exist, tests are deterministic, negative paths covered, assertions on behaviour not implementation, coverage for new logic.
>   - **F — Goal & Scope conformance** — the delivered code meets the ticket's `## Goal` and its `## Scope`: every in-scope item delivered; no out-of-scope work; **no stub** (hardcoded data, no real logic or API call, `unwired`/`TODO` markers); no contract drift from the established client/module.
> - **The floor.** **`A` is the minimum pass bar.** `A` and `A+` pass; `A−` and below **FAIL** — the verdict is REQUESTED-CHANGES or REJECTED and the ticket does not close. This is deliberately stricter than the `B−` floor of the ticket-clarity review and the ADR review rubric, which grade documents, not shipped code; those floors are unchanged.
> - **The verdict is audited.** A bare letter is not a grade: the reviewer records the grade, the per-criterion findings that set it (each with its executed evidence — `file:line`, command output), and the reasoning.
> - **Hard gate for closure.** A `done` ticket MUST carry a `## Audit` row recording the code-review grade `A` or `A+`, filed by a `-lead` owner. The team-lead close verdict cites that row. No row, no close. Enforced mechanically by [gate-doc-integrity.mjs](../scripts/gate-doc-integrity.mjs) (`L8`): a `done` ticket created on or after **2026-10-26** whose `## Audit` carries no code-review row with a `-lead` owner and a `grade A`/`grade A+` token is a **REGRESSION** finding and blocks. `done` tickets created before that date are grandfathered — reported as an aggregate count, never edited, never re-litigated.
> - **Where it sits.** test → static → **code review** → doc integrity (final, read-only) → close. The doc-integrity gate remains the FINAL gate.

**In `AGENTS.md`** — the same rule in the `### QA gate workflow` section, as a new step between the static gate and the doc-integrity gate, plus one bullet in the `## All Agents`-equivalent rule list so an agent that reads only `AGENTS.md` sees the floor, the reviewer rule and the gate's name. The load-bearing token is `QA-stage code review (user directive 2026-10-26)`.

**In [docs/dos-and-donts.md](../dos-and-donts.md)** — a DO (`Grade the delivered code in the QA stage — six criteria, `A` floor, team lead, never the implementer`) and a DON'T (`Don't close a ticket without a recorded code-review grade of `A` or `A+``).

**In [docs/tickets/TEMPLATE.md](../tickets/TEMPLATE.md)** — two slots:
1. The Plan's QA step names the code review: step 3 becomes "QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage, run static analysis, and **have the team lead perform the code review** — six criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`". The Plan still ends with exactly two steps (QA gate, then lead close-out) — the code review is *inside* the QA step, not a third final step.
2. The `## Audit` table gains a row template between the static row and the doc-integrity row:
   `| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |`
   The Audit RULE comment's row order becomes: test → static → **code review** → doc integrity → close.

**In [docs/adr/README.md](../adr/README.md)** — one qualifying line in *The review rubric and the round cap*, after the sentence claiming the ADR review "uses the SAME scale and the SAME floor": the QA-stage code review (user directive 2026-10-26, [TKT-297](TKT-297-qa-code-review-a-floor.md)) reuses the **same scale** but floors at **`A`**, and its rubric is the code's, not the ADR's. Without this line the ADR section reads as the only reading of the scale's floor.

**In the 36 `.opencode/agents/*.md` briefs** — a block headed `<!-- rule:code-review-a-floor -->` carrying: the reviewer rule (team lead, never the implementer/dev), the six criteria by name, the `A` floor with "A− and below fail", and the closure gate (a `done` ticket must carry the `## Audit` code-review row; `L8` blocks without it). Same block, all 36 files — a clause that lands in 35 of 36 briefs is not propagated.

**In the `.hermes/skills/productivity/nx-workflow/` tree** — `SKILL.md`'s `### 3. QA Gate Workflow` gains the code review step and a pitfall entry (a stub can pass every mechanical bar; the code review is what catches it); `references/ticket-promotion-review.md` gains a `## 2c. The QA-stage code review (the A floor)` section carrying the rubric and the bars, cross-linked from `§2b`.

### 2. The rubric's bars — what the reviewer must SEE to set each grade

The bar table is what makes the grade auditable rather than asserted. It lands with the rule in [house-rules.md](../house-rules.md) and in the `§2c` reference.

| Criterion | **A** | **B** | **C** | **F** |
| --- | --- | --- | --- | --- |
| **A — Quality** | every file follows the repo's own patterns (verified against a sibling file), lint/format/type-clean, error paths explicit, no dead code | one file departs from the established pattern with no recorded reason | several files invent patterns, or dead code / debug leftovers are committed | the change does not build, or lint/type errors are committed |
| **B — Pragmatic** | the smallest change that meets the Goal; no drive-by refactors, no speculative generality, no out-of-scope files | one drive-by edit or one speculative abstraction | multiple out-of-scope edits, or an abstraction no caller needs | the diff rewrites unrelated code, or implements a second solution to the same problem |
| **C — Secure** | fail-closed defaults, no secrets or credentials in code, no authz or tenant-isolation bypass, no PII in logs, least privilege | one control relies on a caller's discipline rather than the code's own default | a secret is configurable but defaults to a hardcoded value, or an authz path is unverified | a credential in code, an isolation bypass, or PII in a log |
| **D — Production-grade** | observable, resilient (timeouts/retries/graceful degradation), env-configurable, no hardcoded env-specific values, deployable as committed | one production concern unaddressed with no recorded reason | several production concerns unaddressed, **or the reasoning for a deliberately non-production state is absent** | committed code that cannot run outside the author's machine, with no stated reasoning |
| **E — Testability** | behaviour is testable — seams exist, tests deterministic, negative paths covered, assertions on behaviour; coverage for new logic | one new path untested, or a test asserts implementation detail | several new paths untested, or tests are non-deterministic | no tests for new logic, or tests cannot run |
| **F — Goal & Scope conformance** | every in-scope item delivered and verified; no out-of-scope work; no stub; no contract drift | one in-scope item delivered but unverified, or one out-of-scope file touched | a stub (hardcoded data / no real logic / `unwired`/`TODO`) or contract drift from the established client | the delivered code does not meet the ticket's `## Goal` |

**A reviewer that cannot set a grade with the evidence at hand says so and names what it would need** — it does not guess a letter, and it does not withhold a grade to keep a ticket moving.

### 3. The mechanical floor — `L8` in [gate-doc-integrity.mjs](../scripts/gate-doc-integrity.mjs)

The gate already carries the ticket-lifecycle checks `L1`–`L7` (finding ids `L1/C8:<tid>` … `L7/C12:<tid>`) and is owned by `devops-qa`. Add:

- **`L8/C13:<tid>` — `done` ticket without a code-review record.** For each ticket file whose `- **Status:**` is `done`, scan its `## Audit` section for a row that carries **all three** of:
  1. the token `Code review` (case-insensitive);
  2. a `-lead` owner token in the Owner cell (`/\b[a-z]+-lead\b/`) — the reviewer-independence carrier;
  3. a passing grade token: `/\bgrade\s*A(?:\+)?(?![−-])/i` — i.e. `grade A` or `grade A+`, and **not** `grade A−` / `grade A-`. The `grade` keyword is required so a prose mention of "the `A` floor" cannot satisfy the check.
  Absent all three → the finding.
- **Classification.** A `done` ticket whose `- **Created:**` is **before** `CODE_REVIEW_RULE_ADOPTED_FROM = '2026-10-26'` is **grandfathered**: the lane MUST NOT emit a per-ticket finding for it. It MUST instead emit **one aggregate disclosure line** in the gate's summary — `L8: <N> pre-anchor done tickets grandfathered (no code-review row required)` — so the grandfathering is visible and counted rather than silent. A `done` ticket created **on or after** the anchor without the row is a **REGRESSION** finding (exit 1, blocks). This is the same anchor discipline `gate-ticket-scope-clarity.mjs` uses (`RULE_ADOPTED_FROM`), and it keeps the gate **green by construction at adoption** with no `LIFECYCLE_BASELINE` pin.
- **Exempt states.** `closed` tickets (canceled/superseded/merged — a legitimate reason for a close without a review) and any non-`done` state (`draft`/`open`/`in-progress`/`qa`) are not checked: the gate must not flag in-flight work.
- **Report wiring.** Add `L8` to the gate's own check list and summary output (the file prints `L5 … L7` and a `DELEGATED_CHECKS` line; both become `L8`-inclusive), and update the file header's check list.
- **No new wiring.** The gate is already in `.husky/pre-commit`; nothing new is wired.

**The gate's boundary, stated in the check's own text:** it proves the record exists, is owned by a lead, and carries a passing grade token. It cannot prove the grade is *correct* — that is the reviewer's verdict and QA's audit.

### 4. The adoption anchor

`CODE_REVIEW_RULE_ADOPTED_FROM = '2026-10-26'`. At cut time **no ticket in the corpus was `Created` on or after 2026-10-25**, so all 237 `done` tickets are grandfathered. The gate lane MUST re-measure at implementation time (`for f in docs/tickets/TKT-*.md; do grep -m1 '^- \*\*Created:\*\*' "$f"; done` filtered to `>= 2026-10-26`, cross-checked against `- **Status:** done`); if any exists, pin its finding key in `LIFECYCLE_BASELINE` and record the pin as a dated decision row here.

## Plan

1. **Propagation lane (owner: `architect`).** Land the rule text in §1 verbatim across [house-rules.md](../house-rules.md), `AGENTS.md`, [docs/dos-and-donts.md](../dos-and-donts.md), [docs/tickets/TEMPLATE.md](../tickets/TEMPLATE.md), [docs/adr/README.md](../adr/README.md), all 36 `.opencode/agents/*.md` briefs, and the `.hermes/skills/productivity/nx-workflow/` tree. Do NOT reword the rule, do NOT add a second scale, do NOT restate the rubric elsewhere. Commit by explicit pathspec, `Refs: TKT-297`. **Do not touch** `scripts/gate-doc-integrity.mjs`, `docs/tickets/README.md`, or any other lane's paths.
2. **Gate lane (owner: `devops-qa`).** Implement `L8` per §3 in [gate-doc-integrity.mjs](../scripts/gate-doc-integrity.mjs). Commit by explicit pathspec, `Refs: TKT-297`. **Do not touch** any docs file or brief.
3. **Index row (owner: `project-manager`).** Append the TKT-297 row to the index table in [docs/tickets/README.md](../tickets/README.md) (`| [TKT-297](TKT-297-qa-code-review-a-floor.md) | <title> | docs | process, docs, dx | open | P5 |`), after the TKT-296 row. Narrow pathspec, `Refs: TKT-297`. **Do not touch** any other index cell.
4. **QA gate (owner: testing + QA agents + team lead).** `backend-lead` is the QA lane of record: execute **every** AC pass bar in this ticket as written (the promotion-review technique — a review is not a read-through), grade the rubric it finds against the `A` floor, and record the verdict with its per-criterion findings and evidence in `## Audit`. `devops-qa` runs the doc-integrity gate (read-only, final gate) and records its totals line.
5. **Lead close-out (owner: supervisor as closer).** Verify 100% ACs ticked, all commits landed, the code-review row present in `## Audit` with a `-lead` owner and `grade A`/`grade A+`, and the doc-integrity gate cited; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-26 | **This ticket OWNS the QA-stage code review, its rubric, its `A` floor and the closure gate — as a repo-wide PROCESS rule.** | The rule binds every code-change ticket, and until now no ticket owned it: `AGENTS.md`'s QA gate workflow ran tests → static → doc integrity → close, and nothing graded the delivered code. A repo-wide rule with no owner has no lifecycle and no carrier. | Attach it to an existing QA ticket (rejected: no existing ticket owns the QA gate's shape); leave it as prose in `AGENTS.md` only (rejected: a rule with no gate is a convention, and the user asked for enforcement); scope it to one domain's tickets (rejected: the defect class — a stub closing on green bars — is repo-wide). |
| 2026-10-26 | **The code review floors at `A`; the ticket-clarity review and the ADR review keep their `B−` floor.** | The user was asked directly (2026-10-26) and chose "only the new code review". The three rubrics grade different artifacts: a ticket's stated details and a decision's context are documents whose cost of being loose is rework; shipped code's cost is a defect in the tree. One scale, three floors, each named with its artifact. | Raise all three to `A` (rejected: it would silently tighten two standing user directives the user chose to leave alone); lower the code review to `B−` (rejected: that is the bar the user explicitly replaced, and it makes the new gate indistinguishable from the existing ones); invent a second scale for code (rejected: a second scale forks the corpus's vocabulary for no gain). |
| 2026-10-26 | **The reviewer is the team lead or the owning lane's lead — enforced mechanically as a `-lead` owner token in the `## Audit` row.** | The user's rule is "team lead or owning lane, not the implementer or dev". In this repo every owning lane is led by a team lead (`backend-lead`/`frontend-lead`/`database-lead`/`devops-lead`), so the `-lead` suffix is the carrier for both readings, and it is checkable by a regex. Independence is the substance; the token is how the gate sees it. | Let any agent self-review (rejected: that is the exact defect — the author as acceptor — the repo already forbids for ADRs and fast-lane pins); check the reviewer's name against a hardcoded lead list (rejected: brittle, and it breaks the moment a lane is led by a non-`-lead` agent); leave independence unenforced (rejected: the user asked for it to be enforced). |
| 2026-10-26 | **The mechanical floor is a new `L8` check in `gate-doc-integrity.mjs`, not a new gate script.** | `L1`–`L7` already are the ticket-lifecycle checks in that file and `devops-qa` owns it; the code-review record is a ticket-lifecycle fact (does a `done` ticket carry its review?). A second gate would duplicate the finding machinery and the wiring. | New standalone gate script (rejected: a second copy of the finding/exit-code machinery, and one more thing to wire); add it to `gate-done-ac-ticked.mjs` (rejected: that gate checks AC boxes, not review records — a different lifecycle fact); leave it unenforced (rejected: the user asked for a hard gate). |
| 2026-10-26 | **Grandfathering is by `- **Created:**` date, with pre-anchor `done` tickets disclosed as ONE aggregate count rather than 237 per-ticket findings.** | The anchor discipline is the house one (`RULE_ADOPTED_FROM` in `gate-ticket-scope-clarity.mjs`) and it makes the gate green by construction at adoption — verified at cut: no ticket was `Created` on or after 2026-10-25. Emitting 237 HISTORICAL-DISCLOSED rows would flood the gate's output and drown the findings that matter; a counted, disclosed grandfather is honest without being noise. | Emit a per-ticket finding for every grandfathered ticket (rejected: 237 findings of a class that never blocks is report noise, and it would bury new REGRESSION findings); report nothing for grandfathered tickets (rejected: silent grandfathering is indistinguishable from a check that does not run); pin all 237 in `LIFECYCLE_BASELINE` (rejected: a 237-entry pin list is a maintenance burden and a smell). |
| 2026-10-26 | **The grade token must follow the literal word `grade` (`/\bgrade\s*A(?:\+)?(?![−-])/i`).** | A bare `A` anywhere in the row is a false-negative machine: a row reading `Code review: grade A− (below the A floor) — reopened` contains a standalone `A` in "the `A` floor" and would wrongly pass. Anchoring on `grade` makes the check tight, and the TEMPLATE mandates the row shape that carries it. | Match a bare `A`/`A+` token (rejected: false negatives, as above); match `A−` as a pass too (rejected: that is the failure the floor exists to catch); require a free-form prose verdict (rejected: not machine-readable, and the user asked for enforcement). |
| 2026-10-26 | **This ticket is cut straight to `open`, not `draft`.** | The draft-ticket pre-flight binds a `draft` ticket being picked up (promoted, dispatched, or started). This ticket is cut with its scope, owners and command-based AC pass bars settled and is dispatched in the same pass, so no `draft` state exists to pre-flight. The pre-flight's substance — every AC bar executed before the verdict — is preserved: the QA lane (step 4) runs every bar as written. | Cut `draft` and run the 10-pass loop first (rejected: the bars are grep probes against files this ticket creates, so they are red at HEAD by construction — the case `ticket-promotion-review.md` §2a already handles — and the loop would spend passes re-deriving that); cut `open` and skip bar execution (rejected: that drops the pre-flight's substance, which step 4 keeps). |
| 2026-10-26 | **Priority P5.** | P5 is "build, CI, and venue enablement … a structural gate … no product behaviour changes" — this ticket adds a structural QA gate and changes no runtime behaviour. | P2 (rejected: the closest precedent [TKT-294](TKT-294-adr-review-rubric-and-cap.md) carried P2, but P2 is the data-integrity band for landed code and this ticket touches no data path — following the precedent's number over the band's definition would mis-state the band); P3 (rejected: P3 is build-enabling work for an accepted *product* decision, and the user's directive is a process ruling, not a product decision); P6 (rejected: P6 is record correctness for a broken trail, and nothing is currently broken — a gate is missing, which is P5's own wording). |

## Acceptance criteria

- [ ] **AC1 — the rule is in the canonical homes, and an agent that reads only `AGENTS.md` sees it.** Pass bar: `grep -c "QA-stage code review (user directive 2026-10-26)" docs/house-rules.md` → exit 0, output `1`; `grep -c "QA-stage code review (user directive 2026-10-26)" AGENTS.md` → exit 0, output `1`; and `grep -c "Code review (A floor)" docs/dos-and-donts.md` → exit 0, output ≥ 1.
- [ ] **AC2 — the rubric carries SIX criteria AND a bar table, not just names.** Pass bar: `grep -cE "^\| \*\*[A-F] — (Quality|Pragmatic|Secure|Production-grade|Testability|Goal & Scope conformance)\*\*" docs/house-rules.md` → exit 0, output ≥ 6; and `grep -c "The rubric's bars" docs/house-rules.md` → exit 0, output ≥ 1.
- [ ] **AC3 — the `A` floor and the hard closure gate are stated where an agent reads them.** Pass bar: `grep -c "\*\*`A` is the minimum pass bar\.\*\*" docs/house-rules.md` → exit 0, output ≥ 1; and `grep -c "No row, no close" docs/house-rules.md` → exit 0, output ≥ 1.
- [ ] **AC4 — reviewer independence is stated and mechanically specified.** Pass bar: `grep -c "Never the implementer, and never the dev agent" docs/house-rules.md` → exit 0, output ≥ 1; and `grep -cF '[a-z]+-lead' scripts/gate-doc-integrity.mjs` → exit 0, output ≥ 1 (the independence carrier is the lead-suffix regex in the gate's source, not a comment's wording).
- [ ] **AC5 — every one of the 36 agent briefs carries the clause.** Pass bar: `grep -rl "rule:code-review-a-floor" .opencode/agents/ \| wc -l` → exit 0, output `36`.
- [ ] **AC6 — the Hermes skill tree carries the rule, and the ADR index no longer reads as the only floor.** Pass bar: `grep -c "QA-stage code review" .hermes/skills/productivity/nx-workflow/SKILL.md` → exit 0, output ≥ 1, and `grep -c "QA-stage code review" .hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md` → exit 0, output ≥ 1; and `grep -c "floors at" docs/adr/README.md` → exit 0, output ≥ 1.
- [ ] **AC7 — the mechanical floor is present and the gate is green by construction at adoption.** Pass bar: `grep -c "CODE_REVIEW_RULE_ADOPTED_FROM" scripts/gate-doc-integrity.mjs` → exit 0, output ≥ 1; `grep -c "L8/C13" scripts/gate-doc-integrity.mjs` → exit 0, output ≥ 1; and `node scripts/gate-doc-integrity.mjs` → **exit 0**, `REGRESSION=0`, and the summary carries the `L8:` aggregate grandfather line with a count ≥ 1 and **zero** per-ticket pre-anchor `L8` findings.
- [ ] **AC8 — the gate BLOCKS a post-anchor `done` ticket without the row, and PASSES the same ticket with it.** Pass bar (hermetic, `--root` — build the probe corpus under `$TMPDIR`, never inside the repo): `mkdir -p "$S/docs/tickets" "$S/docs/sessions"`; write `$S/docs/tickets/README.md` carrying one index row `| [TKT-900](TKT-900-code-review-floor-probe.md) | probe | docs | process | done | P5 |`; write `$S/docs/tickets/TKT-900-code-review-floor-probe.md` carrying `- **Type:** docs`, `- **Priority:** P5`, `- **Tags:** process`, `- **Status:** done`, `- **Responsible agent:** backend-lead`, `- **Agents (lifecycle):** supervisor (author); backend-lead (QA)`, `- **Created:** 2026-10-26`, a `## Goal`, `## Acceptance criteria` (one ticked box), a `## Decision log (reasoning required)` table, and a `## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)` table whose only row is a `Close verdict` row. Then:
  - `node scripts/gate-doc-integrity.mjs --root "$S"` → **exit 1**, and the output names an `L8` finding against `TKT-900`;
  - add the row `\| 2026-10-26 \| backend-lead \| **Code review (QA stage) — grade A** \| all six criteria met \|` to the probe's `## Audit` table and re-run → **exit 0**;
  - add instead `\| 2026-10-26 \| backend-lead \| **Code review (QA stage) — grade A−** \| below the A floor — reopened \|` and re-run → **exit 1** (the `A−` must NOT satisfy the check);
  - and with `\| 2026-10-26 \| backend-dev \| **Code review (QA stage) — grade A** \| ... \|` (a `-dev` owner) → **exit 1** (the independence carrier must fail).
  The probe scaffold must satisfy the other `L` checks so `L8` is the reported finding; adjust the scaffold until that holds and record the adjustment in `## Verification`.
- [ ] **AC9 — the rule did not leak a second scale, and the ticket template's gate order is intact.** Pass bar: `grep -c "B− is the lowest acceptable grade" docs/house-rules.md` → exit 0, output ≥ 1 (the ticket-clarity floor is untouched); `grep -c "test → static → \*\*code review\*\* → doc integrity" docs/tickets/TEMPLATE.md` → exit 0, output ≥ 1; and `grep -c "Code review (QA stage)" docs/tickets/TEMPLATE.md` → exit 0, output ≥ 1.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<to be pasted per lane at close — the QA lane executes every AC bar as written>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | backend-lead | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | supervisor (closer) | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, code review + doc integrity cited, Status → done> |

## Files touched (TKT-297)

| File | Change | Commit SHA |
| ---- | ------ | ----------- |
| `docs/house-rules.md` | new `### QA-stage code review (user directive 2026-10-26)` subsection + the bar table | _pending_ |
| `AGENTS.md` | QA gate workflow step + the rule bullet | _pending_ |
| `docs/dos-and-donts.md` | DO + DON'T | _pending_ |
| `docs/tickets/TEMPLATE.md` | Plan QA step + `## Audit` row template + the Audit RULE row order | _pending_ |
| `docs/adr/README.md` | one qualifying line on the floor | _pending_ |
| `.opencode/agents/*.md` (36 files) | `<!-- rule:code-review-a-floor -->` block | _pending_ |
| `.hermes/skills/productivity/nx-workflow/SKILL.md` | QA gate step + pitfall | _pending_ |
| `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md` | new `## 2c` rubric section | _pending_ |
| `scripts/gate-doc-integrity.mjs` | `L8` check + aggregate grandfather disclosure + header/summary wiring | _pending_ |
| `docs/tickets/README.md` | TKT-297 index row | _pending_ |

## Risks / open questions

- **The grandfather proxy is `Created`, not the close date.** The gate cannot see when a ticket flipped to `done`; `Created >= 2026-10-26` is the mechanical proxy, matching `RULE_ADOPTED_FROM` precedent. Consequence, disclosed: a ticket created before the anchor that closes after it escapes the gate. At cut time no ticket was created on/after 2026-10-25, so the window is empty today; it opens only for tickets cut before the anchor and closed after it. The gate lane re-measures and pins any exception.
- **The gate proves the record, not the grade.** A `-lead` owner and a `grade A` token can be written without a real review. That is the standing boundary of every gate in this repo (`gate-ticket-scope-clarity.mjs` declares the same); the grade's correctness is the QA lane's audit and the reviewer's own accountability.
- **A `done` ticket can be flipped back to `qa` to dodge the check.** Not handled — the same hazard exists for every ticket-lifecycle gate in this repo and is left to the review lane's judgement.
- **237 grandfathered `done` tickets carry no code-review record.** Reported as one counted aggregate line, never edited. If the user wants them reviewed, that is a separate ask — the rule's own text is that a review is issued by a reviewer at close time, and those closes are history.
- **The `L8` check reads the `## Audit` table.** A lane that writes its code-review verdict only in `## Verification` fails the gate. The TEMPLATE's Audit RULE already requires the QA result in `## Audit`, so this is a restatement of an existing rule with a carrier.
