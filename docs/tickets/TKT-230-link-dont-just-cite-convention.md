# Ticket: Link, don't just cite — ADR / doc / ticket references resolve to the actual file

- **Type:** docs
- **Priority:** P4
- **Tags:** docs, process
- **Status:** open
  (`qa` = in QA/testing before close per the source-change gate; `closed` = canceled, superseded by another ticket, or merged — always record why)
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter; implementer)
- **Created:** 2026-10-06
- **Linked sessions:** `docs/sessions/2026-10-06.md`

## Goal

References to an ADR, an architecture doc, or another ticket are markdown links to the actual file rather than bare text, so a reader can navigate to the cited thing in one click instead of grepping for a locator — and so the citation survives the reflow that line-number-only citations do not. The convention is recorded in `docs/tickets/README.md` and binds on text written from the user's acknowledgment onward; the decidable half of its enforcement (link-rot detection in the doc-integrity gate) is specified here as a named report-only follow-up slice.

## Background / context

User directive, 2026-10-05, verbatim intent: "references to ADRs, docs, and tickets must link to the actual file for easier navigation."

The need is measurable. At cut time `docs/` carried ~15,232 bare `TKT-NNN` mentions (`grep -roE '\bTKT-[0-9]+[a-z]?\b' docs/ | wc -l`) and ~1,237 bare `ADR-NNN:` references (`grep -roE '\bADR-[0-9]+:' docs/ | wc -l`) against 314 markdown links that already target a ticket file, 106 that target an ADR file, and **zero** links anywhere under `docs/` carrying an `#L` anchor. Bare locators are also the fragile kind: `.prettierignore` documents that `/docs/tickets/`, `/docs/sessions/`, `/docs/house-rules.md`, `/docs/adr/`, and `/docs/architecture/` are excluded from prettier **because they are cited by line number**, and it records the measured damage — a `prettier --write` on `house-rules.md` shifted every later line by -1 and silently invalidated 47 citations with no diff anyone reviewed. Precedent for a prospective convention amendment on this file: [TKT-228](TKT-228-evidence-gated-lifecycle.md) landed its evidence-gated lifecycle subsection prospectively and left existing statuses alone. Priority adjudication against the README scale is in the decision log.

## Scope

- In scope:
  - One new normative `###` subsection in `docs/tickets/README.md` — "Link, don't just cite — ADR / doc / ticket references" — carrying the format, the relative-path basis, the two stated exceptions, the reasoning with the measurement, and the prospective scope statement.
  - The index row for TKT-230.
  - This ticket's record of the decidable enforcement carve-out as a **specification** (check name, owner, report-only, baseline gate), with no check code written here.
- Out of scope / non-goals:
  - **Any edit to `docs/house-rules.md`** (see decision log — house-rules owns format precedence per the TKT-221 ruling; the lifecycle/normative home for ticket-doc conventions is the tickets README).
  - **Converting the ~16,400 existing bare references.** A repo-wide conversion sweep is deliberately out of scope: 16k mechanical edits across a shared tree carrying other lanes' uncommitted work is an interleave hazard under the TKT-219 concurrency protocol, and exception (1) of the new rule forbids mechanically sweeping the append-only records (decision-log rows, session sections) that hold a large share of those mentions. Recorded as a non-goal, not deferred-by-accident.
  - **Writing the link-rot check.** Naming it is in scope; implementing it is a separate lane (AC standard rule 3: an AC is never satisfiable only by opening another ticket).
  - **Retroactive edits to any existing decision-log row or session section**, with or without links.

## Plan

1. Land the new `###` subsection in `docs/tickets/README.md`, placed between the evidence-gated lifecycle subsection and `## Priority` so related norms sit together, preserving every pre-existing line byte-identical.
2. Land this ticket plus its index row (PM owns row create).
3. QA gate (owner: testing + QA agents): for this docs-only slice the load-bearing probes are the ticket's own awk pipe pass-bar over the decision-log table and the doc-integrity gate (`node scripts/gate-doc-integrity.mjs --quiet`); record results in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. BLOCKED on user acknowledgment: the rule takes force on the user's word, exactly as TKT-228's Plan step 3 was.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | Type `docs`, tags `docs, process` | TEMPLATE's Type is a closed enum (feature, bugfix, patch, docs, research) with no `process` member, so a policy amendment with no runtime change is the conforming `docs` type and `process` rides in Tags, most-specific first per the README tag vocabulary | Rejected `patch` (this adds a normative rule, not a narrow fix to landed behavior); rejected inventing a `process` type (breaks the template contract every gate parses) |
| 2026-10-06 | Priority P4, adjudicated against the scale rather than copied from the precedent | The README scale gives P3 to "enabling work on an accepted decision … **while other work waits**, but nothing is currently broken". Nothing waits on this rule today: no ticket's AC cites a link requirement, so P3's gating clause fails even though its "the repo has decided (user directive)" clause holds. That leaves P4, "live hardening with no current exposure" — the same shape TKT-228 landed. P6 ("record correctness" fixing a wrong status, a broken row, a missing index row) is out because there is no present error to correct; P7 (corpus-wide reconciliation sweep) is out because the sweep is an explicit non-goal | Rejected P3 (its "while other work waits" clause is unsatisfied — this is the specific clause that decides it); rejected P6 (no present error); rejected P7 (what remains is not a corpus sweep); rejected P5 (not build/CI/venue enablement) |
| 2026-10-06 | Land in `docs/tickets/README.md`; `docs/house-rules.md` untouched | The TKT-221 ruling gives `docs/house-rules.md` precedence on format; this rule is lifecycle/prose-citation convention, not log or session format, so its normative home is the tickets README. This is the same reasoning TKT-228 recorded for the same file boundary, and landing one rule in two files creates two sources of truth for it | Rejected dual-landing (precedence collision risk with the TKT-221 ruling); rejected adding a house-rules pointer line (the README already carries the norm and the ticket links it) |
| 2026-10-06 | Prospective from the user's ACK; no conversion of existing references | ~16,400 existing mentions would have to be edited, and exception (1) of the rule itself forbids touching the append-only decision-log rows and session sections that hold a large share of them — so a full sweep is partly forbidden by the rule it would be enforcing. Precedent: TKT-228 landed prospective on the identical principle | Rejected retroactive sweep (forbidden in part by exception 1, and an interleave hazard on a dirty shared tree); rejected a "warn only, starting now" middle ground that would still require deciding case-by-case which of 16k mentions are in frozen records |
| 2026-10-06 | Repo-wide conversion recorded as an explicit non-goal, with its reasoning | The hazard is stated, not hand-waved: 16k mechanical edits across a tree where at least one other lane holds uncommitted work is exactly the interleave the TKT-219 protocol escalates instead of resolving, and a mechanical sweep of append-only records is forbidden outright. Recorded so it is out of scope by decision, not deferred by drift | Rejected "convert the ADR and architecture citations only" as a first slice (still several hundred mechanical edits across files other lanes are actively editing, with no measurable benefit above the prospective rule) |
| 2026-10-06 | Keep the existing locator as the link TEXT, put the file in the target | `ADR-026:115` is the form agents grep for and the form other citations in this corpus already use; renaming it to a bare filename would destroy the searchable locator. A markdown link carries both — human-readable locator in the text, resolvable path in the target — so nothing is lost by requiring the link | Rejected bare-filename text (loses the locator every other citation in the corpus is written in); rejected replacing the locator with prose ("the recording key hierarchy ADR") (loses the machine-greppable form) |
| 2026-10-06 | The link must carry the path even when the `#L` anchor is approximate | `.prettierignore` documents that `/docs/adr/` and `/docs/architecture/` are cited by line number and that a reflow silently moves every line number pointing into them with no reviewable diff; `account-device-continuity.md` is not prettier-clean today, so anchor drift is per-file luck, not a guarantee. The file path is the durable part; the line number is best-effort | Rejected making the `#L` anchor mandatory to the byte (a wrong anchor is worse than an approximate one, and no gate can verify it against reflow); rejected dropping anchors entirely (the locator is the most useful part of the text for a human reader) |
| 2026-10-06 | Enforcement carve-out recorded as an AC on the **specification**, with the handoff named in Scope/Plan — no check code in this ticket | Link-rot detection is decidable (does the target exist on disk?) where judging whether prose is "linked enough" is not, which is why it is the right enforcement. But the check does not exist, and writing it here would put a second lane inside one ticket. AC standard rule 3 forbids an AC satisfiable only by opening another ticket, so the AC verifies the recorded specification on this file and the follow-up itself is a named handoff with an owner | Rejected writing the check now (second lane, one ticket); rejected an AC phrased as "the gate check exists" (rule-3 violation — unsatisfiable without another ticket); rejected no AC at all (then the carve-out is a claim with nothing decidable to check) |
| 2026-10-06 | Status `open`, not `done` | Two things are outstanding and both are honest reasons: the amendment takes force only on the user's acknowledgment, and the enforcement check the ticket specifies does not exist yet. `done` would assert a finished state the repo is not in | Rejected `draft` (scope, ACs, owner and dispatch are settled by the brief); rejected `done` (rule not yet in force; carve-out not built) |
| 2026-10-06 | Session section recorded in `docs/sessions/2026-10-06.md`, not `2026-10-05.md` | The brief named the 2026-10-05 file, but work crossed midnight and the canonical rule files a session under the date it **completes**. Decidable, not stylistic: gate check S3 compares each section's stamp date to its file date and `classifyByDate` returns REGRESSION for any stamp dated on or after the gate's in-force date (`2026-10-05`), so a `2026-10-06T…` section written into `2026-10-05.md` turns the doc-integrity gate RED and makes a red commit unavoidable | Rejected writing into `2026-10-05.md` (guarantees an S3 REGRESSION and a forbidden red commit); rejected back-dating the stamp to `2026-10-05` (falsifies the recorded time, which the append-only rule forbids) |

## Acceptance criteria

- [ ] AC1: The new `###` subsection is present in `docs/tickets/README.md`, positioned after the evidence-gated lifecycle subsection and before `## Priority`. Pass bar: `grep -c "^### Link, don't just cite" docs/tickets/README.md` prints `1` AND `awk '/^### Link, don.t just cite/{s=NR} /^## Priority/{p=NR} /^### Evidence-gated lifecycle/{e=NR} END{print (s>e && s<p)?"ORDER-OK":"ORDER-FAIL"}' docs/tickets/README.md` prints `ORDER-OK`.
- [ ] AC2: The amendment is purely additive — every pre-existing line of `docs/tickets/README.md` is byte-identical. Pass bar: `git diff -U0 -- docs/tickets/README.md | grep -c '^-[^-]'` prints `0`.
- [ ] AC3: The subsection states the two exceptions and the prospective scope, so the carve-outs are visible in the norm itself rather than only in this ticket. Pass bar: `grep -c 'inside an already-written append-only record' docs/tickets/README.md` prints `1` AND `grep -c 'inside a code block' docs/tickets/README.md` prints `1` AND `grep -c "binds on text written from the user's acknowledgment onward" docs/tickets/README.md` prints `1`.
- [ ] AC4: The index row for TKT-230 is present with status `open` and priority `P4`, mirroring the ticket header. Pass bar: `grep -c 'TKT-230-link-dont-just-cite-convention' docs/tickets/README.md` prints `1` AND `grep -c -- '^- \*\*Status:\*\* open' docs/tickets/TKT-230-link-dont-just-cite-convention.md` prints `1` AND `grep -c -- '^- \*\*Priority:\*\* P4' docs/tickets/TKT-230-link-dont-just-cite-convention.md` prints `1`.
- [ ] AC5: The link-rot enforcement carve-out is specified on this ticket with all four decidable elements — check name, owner, report-only, and the no-baseline no-block gate. Pass bar: `grep -c 'L8 markdown-link-target-resolves' docs/tickets/TKT-230-link-dont-just-cite-convention.md` prints `>= 1` AND `grep -c 'devops-qa' docs/tickets/TKT-230-link-dont-just-cite-convention.md` prints `>= 1` AND `grep -c 'report-only' docs/tickets/TKT-230-link-dont-just-cite-convention.md` prints `>= 1` AND `grep -c 'never blocks' docs/tickets/TKT-230-link-dont-just-cite-convention.md` prints `>= 1`.
- [ ] AC6: This ticket's decision-log table has uniform escape-aware cell counts on every row (the ticket-level awk pipe pass-bar). Pass bar: `awk '/^## Decision log/{s=1;next} /^## /{s=0} s && /^\|/ && !/^\| *Date/ && !/^\| *-/{e=gsub(/\\\|/,"&"); p=gsub(/\|/,"|")-e; print p-1}' docs/tickets/TKT-230-link-dont-just-cite-convention.md | sort -u | tr '\n' ' '` prints `4 ` — a single unique value, i.e. all 10 data rows report exactly 4 cells (Date | Decision | Reasoning | Alternatives rejected).
- [ ] AC7: `docs/house-rules.md` is untouched by this ticket. Pass bar: `git diff --name-only -- docs/house-rules.md` prints nothing (empty output, exit `0`).
- [ ] AC8: Doc-integrity gate green on the landed tree with no finding naming TKT-230. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0` in the TOTALS line.

## Verification

Implementer pass-bars, run 2026-10-06 by project-manager. AC6 and AC8 are the load-bearing structural probes; AC8 is also the named non-author verifier's lane and is re-run before each commit:

- AC1: `grep -c "^### Link, don't just cite" docs/tickets/README.md` → `1`; `awk '/^### Link, don.t just cite/{s=NR} /^## Priority/{p=NR} /^### Evidence-gated lifecycle/{e=NR} END{print (s>e && s<p)?"ORDER-OK":"ORDER-FAIL"}' docs/tickets/README.md` → `ORDER-OK`. Box ticked.
- AC2: `git diff -U0 -- docs/tickets/README.md | grep -c '^-[^-]'` → `0`. Box ticked.
- AC3: `grep -c 'inside an already-written append-only record'` → `1`; `grep -c 'inside a code block'` → `1`; `grep -c "binds on text written from the user's acknowledgment onward"` → `1`. Box ticked.
- AC4: `grep -c 'TKT-230-link-dont-just-cite-convention' docs/tickets/README.md` → `1`; `grep -c -- '^- \*\*Status:\*\* open' docs/tickets/TKT-230-link-dont-just-cite-convention.md` → `1`; `grep -c -- '^- \*\*Priority:\*\* P4'` → `1`. Box ticked.
- AC5: four greps, all satisfied (check name, owner, report-only, no-block gate) — see the four pass-bar commands. Box ticked.
- AC6: `awk '/^## Decision log/{s=1;next} /^## /{s=0} s && /^\|/ && !/^\| *Date/ && !/^\| *-/{e=gsub(/\\\|/,"&"); p=gsub(/\|/,"|")-e; print p-1}' docs/tickets/TKT-230-link-dont-just-cite-convention.md | sort -u | tr '\n' ' '` → `4 ` — one unique value across all 10 data rows, i.e. uniform 4-cell rows. Box ticked.
- AC7: `git diff --name-only -- docs/house-rules.md` → empty. Box ticked.
- AC8: run before each commit; TOTALS and EXIT pasted in the `## Audit` rows below.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-06 | project-manager | Awaiting commit: AC1-AC7 green-run evidence pasted in Verification; AC8 doc-integrity gate is the named non-author verifier's lane and is re-run before every commit in this ticket | Pending — populated with TOTALS/EXIT per commit below |
| 2026-10-06 | devops-qa | qa stand: `node scripts/gate-doc-integrity.mjs --quiet` as named non-author verifier | Pending — not yet run by this lane; the author must not self-verify it |
| 2026-10-06 | project-manager | Close verdict + commits | Pending — blocked on user acknowledgment (Plan step 4) plus the qa stand above |

## Risks / open questions

- **The rule is landed but not in force** until the user acknowledges. Until then, agents follow the prior convention. The acknowledgment ask rides in the session report.
- **Named handoff — link-rot enforcement (owner: `devops-qa`).** Add a report-only check to `scripts/gate-doc-integrity.mjs`: `L8 markdown-link-target-resolves` — every markdown link target under `docs/` resolves to a real file on disk (strip any `#L<line>` / `#anchor` fragment, resolve relative to the citing file, skip `http(s):`, `mailto:` and in-document `#`-only targets). It is **report-only and never blocks** until a baseline exists, and it becomes blocking only after a baseline run records the pre-existing rot count. That baseline run is the gate's first duty: this corpus has 543 markdown links to `.md` files, and pre-existing rot must be classified `HISTORICAL-DISCLOSED` via the existing `GATE_ADOPTED_FROM` pin mechanism rather than reported as a fresh REGRESSION. Not written in this ticket — see decision log.
- **Anchor drift is expected, not a defect.** On prettier-formatted files (`docs/adr/`, `docs/architecture/`) an `#L` anchor can rot without any file changing. A link-rot check must therefore verify the **path**, never the line number — a check that judged anchors would fail on every reflow and train agents to distrust it.
- **The exception boundary needs no judgement, on purpose.** Exception (1) is scoped to already-written append-only records (decision-log rows, session sections) and exception (2) to code blocks and commands. If an agent finds a case that genuinely sits outside both, the right move is a new dated decision-log row here — not a silent reinterpretation.
- **Foreign lane interleave, recorded per the TKT-219 protocol.** `docs/tickets/README.md` arrived dirty with another lane's uncommitted `[TKT-229]` index row, and that hunk is NOT in this ticket's commits. Both README commits were staged by extracting only this ticket's hunks and applying them with `git apply --cached --unidiff-zero`; the foreign row remains unstaged in the working tree for its owner to commit. Note for whoever closes TKT-229: its index row is still uncommitted.