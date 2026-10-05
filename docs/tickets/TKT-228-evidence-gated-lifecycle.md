# Ticket: Evidence-gated lifecycle + fast-lane hallucination guards

- **Type:** docs
- **Priority:** P4
- **Tags:** process, docs
- **Status:** open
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

## Acceptance criteria

- [ ] AC1: README lifecycle line carries evidence-based state meanings and still contains the handoff-rule and decomposition-rule sentences verbatim. Pass bar: `grep -c 'Handoff rule: when a design ticket closes' docs/tickets/README.md` prints `1` AND `grep -c 'Decomposition rule: big features' docs/tickets/README.md` prints `1`.
- [ ] AC2: New normative subsection present with the `qa` stand rule, the `done` triple requirement, the rationale with repo precedents, fast-lane minimums (i) to (v), and the index status-cell rule. Pass bar: `grep -c 'No jump past' docs/tickets/README.md` prints `1` AND `grep -c 'Fast-lane minimums' docs/tickets/README.md` prints `1` AND `grep -c 'Index status-cell rule' docs/tickets/README.md` prints `1`.
- [ ] AC3: Doc-integrity gate green on the landed tree. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`.
- [ ] AC4: Index row for TKT-228 present with status `open`, mirroring the ticket header. Pass bar: `grep -c 'TKT-228-evidence-gated-lifecycle' docs/tickets/README.md` prints `1` AND `grep -c '^\- \*\*Status:\*\* open' docs/tickets/TKT-228-evidence-gated-lifecycle.md` prints `1`.

## Verification

Pending. Empty until the QA run (step 2 of the Plan).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | project-manager | Open verdict: amendment landed, policy awaits user acknowledgment | Slice green (awk pass-bar plus doc-integrity gate per session log); `done` blocked on user ack plus steps 2 to 3 of the Plan |

## Risks / open questions

- Until the user acknowledges, the amended text is landed but not in force; lanes follow the old line. The acknowledgment ask rides in the session report.
- Fast-lane minimum (iii) cites the four-way agreement pattern from TKT-226; if that pattern is later superseded, this subsection needs a follow-up edit, not a silent reinterpretation.
