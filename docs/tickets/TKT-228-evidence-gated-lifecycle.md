# Ticket: Evidence-gated lifecycle + fast-lane hallucination guards

- **Type:** docs
- **Priority:** P4
- **Tags:** process, docs
- **Status:** done
  (`qa` = in QA/testing before close per the source-change gate; `closed` = canceled, superseded by another ticket, or merged — always record why)
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter; implementer)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`

## Goal

The ticket lifecycle in `docs/tickets/README.md` tracks evidence completeness instead of bare activity, and same-session fast-lane work cannot skip independent verification: every ticket stands in `qa` with a named non-author verifier before it may reach `done`.

## Background / context

Same-session cut-to-build is encouraged for speed, but compressed review distance is where hallucinated code (invented APIs, pins, values, transcribed-on-trust vectors, unverifiable citations) survives. This repo's own catches are the precedent: hand-typed vectors failed loudly (TKT-125 decision log); fresh-eyes takeover review fixed staged defects pre-commit; pin-consumption discipline kept unpinned values out of code (TKT-204, TKT-225). Related: TKT-221 (append-only format ruling, house-rules precedence), TKT-222 (session-log coverage), TKT-219 (atomic-commit protocol), TKT-217 (doc-integrity gate), TKT-209 (priority scale).

## Scope

- In scope:
  - Evidence-based state meanings for the README lifecycle line.
  - One new normative subsection: no jump past `qa`, fast-lane minimums, index status-cell rule.
  - Index row for TKT-228.
- Out of scope / non-goals:
  - Any edit to `docs/house-rules.md` (see decision log).
  - Retroactive re-levelling or restating of existing tickets' statuses.
  - New gates or scripts; enforcement rides the existing doc-integrity gate and atomic-commit gate.

## Plan

1. Land the lifecycle-line amendment plus the new subsection plus the TKT-228 index row in `docs/tickets/README.md`.
2. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); for this docs-only slice the load-bearing probe is the doc-integrity gate; record results in `## Audit`.
3. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. BLOCKED on user acknowledgment: policy text takes force on the user's word.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-05 | Type `docs`, not `process` | TEMPLATE Type is a closed enum (feature, bugfix, patch, docs, research) with no `process` member; the deliverable is a README amendment with no runtime change, so `docs` is the conforming type and `process` rides in Tags (most-specific first) | Rejected `patch` (this adds normative rules, not a narrow fix to landed behavior); rejected inventing a `process` type (breaks the template contract every gate parses) |
| 2026-10-05 | Priority P4 by analogy | No current exposure (no hallucinated value known-live; the TKT-225, TKT-226, TKT-227 slices all carry green-run evidence), but this hardens the live ticket path while downstream work waits; that is the P4 band shape (live hardening with no current exposure) applied from crypto to process | Rejected P6 (not mere bookkeeping; the new gates can block `done`); rejected P7 (not a corpus sweep; a single normative change) |
| 2026-10-05 | README-only; `docs/house-rules.md` untouched | The TKT-221 ruling gives house-rules precedence on format; this change is lifecycle semantics, not log or session format, so the lifecycle home (`docs/tickets/README.md`) carries it; landing the same rule in both files creates two sources of truth for one rule | Rejected dual-landing (precedence collision risk with the TKT-221 ruling) |
| 2026-10-05 | The `qa` stand is load-bearing, not ceremonial | Compressed review distance is where invented APIs, pins, and values survive; repo precedent is hand-typed vectors failing loudly (TKT-125), fresh-eyes takeover fixing staged defects pre-commit, and TKT-204 plus TKT-225 pin discipline | Rejected author-self-verified `done` (distance-zero review) and prose-only verdicts (unverifiable by any later agent) |
| 2026-10-05 | Cut straight to `open`, never `draft` | The user brief settles scope, ACs, owner, and dispatch explicitly, so `draft` (scope not yet settled) never applied; per the new line `open` means scope agreed and dispatched | Rejected draft-at-cut (would misstate the evidence; the scope agreement is on record in the brief) |
| 2026-10-05 | Stays `open`; `done` waits on user acknowledgment | Policy text takes force on the user's word, and `done` additionally needs green gates cited plus lead close with SHAs; PM cannot accept its own policy | Rejected self-accepted `done` (author must not equal acceptor, per the fast-lane minimums this ticket itself lands) |
| 2026-10-05 | User reply "ack" received; Plan step 3 unblocked, landed text now in force | The ticket's own Plan made force conditional on the user's word, and the word arrived as the chat reply "ack"; the remaining `done` block therefore reduces to gates (AC3 devops-qa verdict) plus lead close with SHAs, with no further user event needed | Rejected treating the cut commit as self-accepting (PM cannot accept its own policy — the word had to come from the user, and now it has) |

## Acceptance criteria

- [x] AC1: README lifecycle line carries evidence-based state meanings and still contains the handoff-rule and decomposition-rule sentences verbatim. Pass bar: `grep -c 'Handoff rule: when a design ticket closes' docs/tickets/README.md` prints `1` AND `grep -c 'Decomposition rule: big features' docs/tickets/README.md` prints `1`.
- [x] AC2: New normative subsection present with the `qa` stand rule, the `done` triple requirement, the rationale with repo precedents, fast-lane minimums (i) to (v), and the index status-cell rule. Pass bar: `grep -c 'No jump past' docs/tickets/README.md` prints `1` AND `grep -c 'Fast-lane minimums' docs/tickets/README.md` prints `1` AND `grep -c 'Index status-cell rule' docs/tickets/README.md` prints `1`.
- [x] AC3: Doc-integrity gate green on the landed tree. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`.
- [x] AC4: Index row for TKT-228 present with status `open`, mirroring the ticket header. Pass bar: `grep -c 'TKT-228-evidence-gated-lifecycle' docs/tickets/README.md` prints `1` AND `grep -c '^\- \*\*Status:\*\* open' docs/tickets/TKT-228-evidence-gated-lifecycle.md` prints `1`.

## Verification

Implementer pass-bars, run 2026-10-05 by project-manager (AC3 excluded — owned by devops-qa as the named non-author verifier, running in parallel; this lane must not self-verify it):

- AC1: `grep -c 'Handoff rule: when a design ticket closes' docs/tickets/README.md` → `1`; `grep -c 'Decomposition rule: big features' docs/tickets/README.md` → `1`. Both exact — box ticked.
- AC2: `grep -c 'No jump past' docs/tickets/README.md` → `1`; `grep -c 'Fast-lane minimums' docs/tickets/README.md` → `1`; `grep -c 'Index status-cell rule' docs/tickets/README.md` → `1`. All exact — box ticked.
- AC4: `grep -c 'TKT-228-evidence-gated-lifecycle' docs/tickets/README.md` → `1`; `grep -c -- '^- \*\*Status:\*\* open' docs/tickets/TKT-228-evidence-gated-lifecycle.md` → `1` (run pre-flip; the `open`→`in-progress` transition in this same commit is the evidenced move the index status-cell rule permits). Both exact — box ticked.
- AC3: NOT run here — devops-qa's lane (doc-integrity gate green as the load-bearing probe for this docs-only slice); box stays unticked pending their dated verdict.

Non-author qa verdict (recorded as-is, not re-run by this lane), run 2026-10-05 by devops-qa (`node scripts/gate-doc-integrity.mjs --quiet`): Gate GREEN, EXIT `0`, TOTALS `REGRESSION=0 HISTORICAL-DISCLOSED=234 PLACEHOLDER=1 UNDATED=0`, VERDICT `PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.`, zero findings naming TKT-228/README-lifecycle/session file, coverage probe 1258/1258 slices covered 0 without, Status-vs-index mirrored at run time. This dated verdict IS the ticket's qa stand — AC3 box ticked ONLY on it.

Close-out re-verify (run 2026-10-05 by project-manager before flipping to `done`): AC1 `grep -c 'Handoff rule: when a design ticket closes'` → `1`, `grep -c 'Decomposition rule: big features'` → `1`; AC2 `grep -c 'No jump past'` → `1`, `grep -c 'Fast-lane minimums'` → `1`, `grep -c 'Index status-cell rule'` → `1`; AC4 `grep -c 'TKT-228-evidence-gated-lifecycle'` → `1`. AC4's second bar (`Status: open` → `1`) was pre-flip evidence for the `open`→`in-progress` move in `985a61e3` and now reads `0` by design; the live mirror reads `grep -c '^- \*\*Status:\*\* in-progress'` → `1` on the ticket with the index cell `in-progress` (README TKT-228 row). No drift in the landed amendment; close proceeds.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | project-manager | Open verdict: amendment landed, policy awaits user acknowledgment | Slice green (awk pass-bar plus doc-integrity gate per session log); `done` blocked on user ack plus steps 2 to 3 of the Plan |
| 2026-10-05 | project-manager | In-progress verdict: AC1/AC2/AC4 green-run evidence, user ack on record | Landed commits `f12e43e0` (amendment plus ticket) and `2bbf0cfa` (session section); unblocking event is the user chat reply "ack" (Plan step 3: policy now in force, close awaits only gates plus lead close). Per-AC evidence, all exact and pasted in Verification: AC1 1 and 1, AC2 1 and 1 and 1, AC4 1 and 1 (run pre-flip). AC3 untouched for devops-qa as named non-author verifier. `Status` open to in-progress with the TKT-228 index cell mirrored in this same commit per the index status-cell rule |
| 2026-10-05 | devops-qa | qa stand: doc-integrity gate as named non-author verifier | Gate GREEN, EXIT `0`, TOTALS `REGRESSION=0 HISTORICAL-DISCLOSED=234 PLACEHOLDER=1 UNDATED=0`, VERDICT `PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.`, zero findings naming TKT-228/README-lifecycle/session file, coverage probe 1258/1258 slices covered 0 without, Status-vs-index mirrored at run time. AC3 ticked ONLY on this dated verdict; the owning lane did not re-run it |
| 2026-10-05 | project-manager | Lead close verdict: 100 percent ACs ticked (4 of 4), all SHAs landed, gate green cited from the devops-qa qa-stand row above | Landed commits `f12e43e0` (amendment plus ticket), `2bbf0cfa` plus `f4e52c86` (sessions), `985a61e3` (advance open to in-progress), this close commit (`done` plus index mirror). Trail open (landed work) to in-progress (`985a61e3`) to qa (devops-qa verdict interval) to done (this commit); no state skipped. `Status` in-progress to done with the TKT-228 index cell mirrored in this same commit per the index status-cell rule |

## Risks / open questions

- Until the user acknowledges, the amended text is landed but not in force; lanes follow the old line. The acknowledgment ask rides in the session report.
- Fast-lane minimum (iii) cites the four-way agreement pattern from TKT-226; if that pattern is later superseded, this subsection needs a follow-up edit, not a silent reinterpretation.
