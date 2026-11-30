<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: <short title>

- **Type:** feature | bugfix | patch | docs | research
- **Priority:** <P0 | P1 | … | P10>
- **Tags:** <area tags, max 3 — see taxonomy in `docs/tickets/README.md`>
- **Status:** draft | open | in-progress | qa | done | closed
  (`qa` = in QA/testing before close per the source-change gate; `closed` = canceled, superseded by another ticket, or merged — always record why)
- **Responsible agent:** <agent-name, e.g. backend-lead>
- **Agents (lifecycle):** <author/cutter>; <implementer(s)>; <testing>; <QA>; <closer>
- **Created:** <YYYY-MM-DD>
- **Linked sessions:** `docs/sessions/<YYYY-MM-DD>.md`

<!-- AGENTS-IN-LIFECYCLE (user directive 2026-10-04, binding on new tickets):
  - `**Agents (lifecycle):**` is a LIST, not a single owner. It names EVERY
    agent that touched this ticket's lifecycle, each tagged with its role,
    roles separated by `;`. Two implementers are two entries, not one
    merged name. A role that never happened is omitted — never invent an
    attribution; an agent that has not run yet is written `(pending)`.
  - Roles, in lifecycle order:
      author/cutter — wrote and filed the ticket; opened the index row.
      implementer(s) — wrote the change or the doc. One or more.
      testing — ran the test suite and coverage.
      QA — ran the static gate / filed a gate verdict in `## Audit`.
      closer — the team lead who filed the close verdict + commit SHAs.
  - APPEND-ONLY: a role is added when that agent does the work, in the same
    commit as the work. The field grows left-to-right as the lifecycle
    advances, so the roster is also the record of who signed off, in order.
    Never reorder or delete an entry that already happened; supersede it by
    appending a new dated one.
  - `**Responsible agent:**` is KEPT but SUPERSEDED as the attribution
    record. It now carries exactly one meaning: the single agent
    accountable for the ticket's NEXT action right now (the dispatch
    pointer). It is NOT the roster, and must never be read to infer who did
    the work. It is kept because 6 `.opencode/agents/*-doc.md` definitions
    and `benchmark/benchmark_spike_template.md` select ticket ownership by
    this field NAME; deleting it would orphan that tooling. The lifecycle
    list is the single source of truth for attribution.
  - FORWARD-ONLY: a ticket filed before 2026-10-04 carries no roster and is
    NOT backfilled — fabricating historical attribution is worse than a
    missing field, and a 235-ticket sweep is unreviewable. Absence means out
    of scope for this rule; it does NOT mean "no agent was involved".
-->

<!-- TICKET STRUCTURE (user directive 2026-09-30, binding on new tickets):
  - Child tickets carry the parent number + letter suffix:
    TKT-106a, TKT-106b, TKT-106c…; file `TKT-106a-<short-slug>.md`.
    (TKT-141's next-free-number children 191/192/193 are grandfathered;
    that naming decision is SUPERSEDED for future tickets, not rewritten.)
  - New features split into TWO child axes: (1) PHASE children — design,
    build, research/doc, etc. (e.g. TKT-2XXa-design, TKT-2XXb-build,
    TKT-2XXc-research); (2) SCOPED children — one lane / one close bar
    each, with simple runnable ACs per the AC standard below.
    Parent keeps goal + phase/scope map; children link parent.
  - One ticket = one lane, one close bar. A child that needs a second
    lane is two children.
  - EXCEPTION (user directive 2026-09-30): design-only / spec-only
    tickets do NOT need subtickets. A design or spec ticket is already
    phase-sized — its deliverable is the document/decision itself, and
    splitting it further is bureaucracy, not decomposition. The close
    bar is the accepted artifact, not children closed.
  - TRACKING (user directive 2026-09-30): the parent keeps a subticket
    table — child, status, landing commit SHAs — so reverting is easy
    and safe (reverse-chronological `git revert` per atomic commit).
    Each child landing appends its SHA to the parent map in the same
    pass that files its close evidence; a revert cites the SHA and the
    reason in the same row. No SHA, no traceability; no traceability,
    no close.
-->

<!-- PRIORITY (user directive 2026-10-03, binding on new tickets):
  - REQUIRED on every ticket from this directive forward: exactly one
    `- **Priority:** P<N>` header line, N in 0..10. LOWER number = HIGHER
    priority — P0 is the highest band, P10 the lowest.
  - Header order is fixed: Type → Priority → Tags → Status →
    Responsible agent → Agents (lifecycle) → Created → Linked
    sessions.
  - Priority ORDERS selection among open work. It never overrides a
    ticket's acceptance criteria, the QA gate, or a recorded
    dependency/blocker.
  - The band definitions (which levels mean critical / normal / low /
    no-action-owed) live in `docs/tickets/README.md`. This template
    points at that table and never duplicates it — one source of truth
    for the bands.
  - GRANDFATHERED: tickets numbered BELOW 200 predate this directive and
    MUST NOT be given a `Priority:` line. Backfill covers 200 and up
    only. Absence on a pre-200 ticket means "out of scope for this rule"
    — it does NOT mean P10 / lowest, and those tickets must never be
    read as lowest.
  - TOKEN DISAMBIGUATION: this header field is the ONLY place where the
    bare token `P0`/`P1` means ticket priority. The same tokens already
    carry two other meanings in this corpus, and both are reviewed,
    cross-linked vocabularies that must NOT be renumbered:
      (1) provider-journey step codes — TKT-096 / TKT-097 and
          `docs/design/glossary.md:62` ("Journey step codes (`T1`, `P0`,
          `P1`, `C1–C3`, `T1–T4`)"; the T/P/C scheme originates in
          TKT-044) and `docs/design/front-door/README.md:21`;
      (2) ADR / auth invariant severity — TKT-070 ("P0 invariant
          (auth.md §2)", §-mapped invariants).
    A `P0` anywhere other than this header line is one of the two above,
    never a priority.
-->

## Goal

<One paragraph: what will be true when this ticket is done.>

## Requirements

<!-- REQUIREMENTS RULE (user directive 2026-11-18, standing house-wide):
  Requirements are the binding implementation RULES of this ticket, named
  by ID (R1, R2, …). Every rule of how the work is done lives here —
  custody, venue discipline, mask-safety, idempotence, determinism,
  rollback, error envelopes, byte-cited constraints — stated as testable
  constraints. They are NOT restatements of the Goal and NOT
  implementation notes (file names belong in Implementation details).

  Applicability (standing; 2026-11-18):
  - Every ticket cut from this template carries this section. New tickets
    that lack it are defective at cut time and do not pass pre-flight.
  - Tickets that pre-date this rule (old tickets) only gain the section
    when they are dispatched for implementation — backfilled in the same
    commit that records the dispatch. Old tickets never gain it
    retroactively for vanity, closure, or hygiene; done and closed tickets
    are never touched; an in-flight old ticket backfills at its next
    stage-flip after dispatch, never mid-review.

  Binding contract:
  - Every Requirement here MUST be satisfied, and MUST be traced by at
    least one AC — an AC that cites no Requirement verifies nothing
    binding; a Requirement no AC traces is decoration, not law.
  - Every AC MUST cite the Requirement ID(s) it verifies on the AC line
    (e.g. "- [ ] **AC1 — ... (R3)**").
  - Requirements are implementation law, not implementation detail: they
    constrain the HOW, never name the WHERE only. "Use foo.go :182" is not
    a requirement; "no code path may produce plaintext market key bytes"
    is.
  - A requirement that cannot be judged at review (no byte-expressible,
    grep-able, or exit-coded pin) is a defect in the ticket — never a
    judgement call for the reviewer to make silently.
  - Requirements never supersede an accepted ADR's pin silently. A
    requirement that contradicts, narrows, widens, or re-routes any pin in
    an accepted ADR MUST name the ADR and the superseded pin by file+line
    and carry the amendment marker (`Supersedes: <ADR-NNN> <pin ID|clause>,
    via <amendment fold|ratifying ruling>`). Requirements with no
    supersession must state `Supersedes: none` on the requirement line. An
    unnamed supersession is a blocking defect at pre-flight.

  Requirements are binding on the implementer and on the review; the
  review grades them exactly as it grades the ACs. The Requirements list
  is not optional and not placeholder when a ticket is drafted.
-->

- **R1 — <rule class>.** <the binding rule, testable, byte-checkable where applicable; never vague; never a non-goal; Supersedes: <none | ADR path + pin>>

## Background / context

<Why this work exists. Link related tickets, code paths, or prior session files.>

## Scope

- In scope:
  - ...
- Out of scope / non-goals:
  - ...

<!-- SCOPE BOUNDARY RULE (user directive 2026-10-15, binding on new tickets):
  For every interface this ticket CONSUMES, the Scope must state where
  the boundary sits: which half is this ticket's work and which half
  belongs to the ticket that owns the interface. Naming a dependency is
  not enough — "driven against the TKT-207b primitives" without saying
  WHICH primitives this ticket drives leaves the driver unowned (that is
  how the media plane went unbuilt under 16 green ACs, TKT-207c).
  Enforced structurally by `scripts/gate-ticket-scope-clarity.mjs`
  (fail-closed in `.husky/pre-commit`): F2/F3 require both lists to be
  present. The TRUTH of the stated boundaries is graded by QA/review,
  never by the gate. -->

## Reproduction (bugfix tickets — REQUIRED)

<!-- BUGFIX RULE (user directive 2026-10-26, binding on `fix`-type tickets):
  A bugfix ticket MUST record BOTH halves, here or in `## Plan`:

  1. REPRODUCTION — the exact steps that trigger the bug, the expected
     result, the actual result, and the environment/commit where it
     reproduces. "It doesn't work" is not a reproduction; a reproduction
     another engineer can follow without asking a question is.
  2. THE FIX — the steps taken, or the code snippet that constitutes the
     fix, with `file:line`. This is what makes the 5-line threshold
     auditable, and what lets a later reader see the defect and its
     correction in one place.

  The fix must be SCOPED AND NARROW — only the defective code path, no
  drive-by refactors, no opportunistic features, no reformatting of
  untouched lines. A fix whose production-code change exceeds 5 lines
  takes the FULL QA-stage code review (`A` floor, team lead, `## Audit`
  row, `L8`); 5 lines or fewer may close on the narrow path. The count is
  `git diff --numstat` over production paths, excluding tests, docs,
  migrations, generated code, lockfiles and formatting-only changes. It
  counts ADDED AND REMOVED lines, so "5" is really about 2-3 lines
  rewritten, and it is counted PER TICKET, not per commit — splitting one
  fix across several small commits does not earn the exemption. Ambiguity
  counts as MORE than 5.

  Risk escalates regardless of size — any fix touching auth/authz, crypto
  or key handling, tenant isolation / RLS, schema or migrations, a PII
  path, CONCURRENCY OR LOCKING, RESOURCE LIMITS (timeouts, pool/buffer/
  retry sizes), SERIALIZATION OR A WIRE FORMAT, or CACHE INVALIDATION
  takes the full review.

  A fix that makes the reproduction pass while the cause survives is a
  SYMPTOM PATCH — a `C` under criterion `F` at best, regardless of size.
  Source of truth: `docs/house-rules.md` -> "Bugfix tickets". -->

**Steps to reproduce**

1. ...
2. ...

**Expected:** <what should happen>
**Actual:** <what happens instead>
**Reproduces on:** <commit / environment>

**The fix** — <the steps taken, or the code snippet, with `file:line`>

## Implementation details

<!-- IMPL-DETAILS RULE (user directive 2026-10-15, binding on new tickets):
  The details this ticket COMMITS TO — event names, message shapes,
  struct layout, protocol variants, the seam's trait boundary — are
  written in the ticket, not left to the implementer's discretion. A
  detail the ticket does not fix is a detail free to drift from the
  ticket's own ACs.
  For every interface this ticket CONSUMES, state where the boundary
  sits (which half is this ticket's work, which half belongs to the
  owning ticket) — the same boundary rule as Scope, applied to the
  details.
  This section is a STRUCTURAL FLOOR target: the gate proves the
  section is present and non-placeholder. It does not grade quality —
  whether the stated details are sufficient to implement without
  inventing contract decisions is graded by QA/review (scale A+..F,
  B− floor; see docs/house-rules.md, AGENTS.md, and
  .hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md
  §2b). -->

- <the details this ticket commits to — event names, message shapes, struct layout, protocol variants, the seam's trait boundary>
- <for every interface this ticket consumes: where the boundary sits — which half is this ticket's work, which half belongs to the ticket that owns the interface>

<!-- PREREQUISITES (user directive 2026-09-30, binding on new tickets):
  If the work requires LIVE INFRA (database, cluster, ports, credentials,
  server binaries, port-forwards, Tilt/K8s context), the ticket MUST carry
  either a `## Prerequisites` section or a prereq subticket (e.g.
  `TKT-2XX0-provision`), stating: WHAT infra (exact hosts/ports/roles),
  HOW to reach it (command or context), WHO provisions it (owner lane),
  and the STOP LINE — what the lane does if unreachable (record the
  missing path and stop; never improvise access, never touch shared
  venues as fallback). Venue is asserted before use, never assumed.
  A ticket whose proof needs infra it does not provision gets the
  prereq subticket first; implementation slices never provision inline.
-->

## Plan

<!-- QA + LEAD CLOSE-OUT (user directive 2026-10-04, binding on new tickets):
  - The Plan MUST end with these two steps, in this order, with no work
    after them. Renumber so they are the final numbered items.
  - QA owns the gate evidence; the team lead owns the close verdict.
    Neither step is skippable and neither is satisfiable by opening
    another ticket.
-->

1. ...
2. ...
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped
   suite with coverage (`go test ./... -coverprofile=coverage.out`,
   `go tool cover -func=coverage.out`), run static analysis
   (`go vet ./...`), and **have the team lead perform the code review** —
   seven criteria, `A` floor, grade + per-criterion findings recorded in
   `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict +
   commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| <YYYY-MM-DD> | ...      | ...       | ...                             |

<!-- DOC-AGENT RULE (user directive 2026-09-30, binding):
  A team doc agent touching another lane's ticket own is a GUEST in that
  file. It MUST ensure the owning agent's ticket structure is not broken:
  (1) verify decision-log table integrity BEFORE and AFTER every edit —
  contiguous pipe-prefixed rows, uniform cell counts, no blank-line
  splits, no reflowed/reworded/reordered rows; (2) additive-only — file
  the requested record, never repair, reformat, or "clean up" existing
  rows (table-split repairs belong to the owning lane); (3) narrow scope
  — only the requested change, one ticket per edit, never batch across
  tickets; (4) never run formatters over ticket files (prettierignored
  per d1117fc — a reflowed table is a broken table). A doc edit that
  breaks the table is worse than no edit: revert it and report.
-->

## Acceptance criteria

<!-- AC STANDARD (2xx+; user directive 2026-09-30, binding on new tickets):
  0. Requirements coverage: every AC cites the Requirements it verifies
     on the AC line (`… (R3)`). An AC citing no Requirement is not a pass
     bar. Every Requirement appears in at least one AC.
  1. Direct to the point: each AC names ONE checkable outcome, no compound
     conditions. If an AC needs "and", split it.
  2. Runnable + agent-verifiable: every AC carries its own pass bar — the
     exact command (or probe) and the expected output/exit code — so any
     agent can run it and paste the result. No AC may require a manual
     check by the user, an eyeball test, or "confirm in the UI by hand".
  3. No recursive ticket dependencies: an AC must never be satisfiable only
     by opening another ticket. Cross-ticket coordination goes in Scope/
     Risks as a named handoff with an owner, never inside an AC box.
     (Pre-2xx tickets with chained ACs are grandfathered, not rewritten.)
  4. Decomposition: a big feature ticket MUST be broken into scoped
     dependent tickets first (parent keeps goal + map; children carry
     simple runnable ACs per rules 1–3), each independently landable and
     gateable. One ticket = one lane, one close bar.
-->

<!-- SUBTICKET EXECUTION (user directive 2026-09-30, binding on new tickets):
  1. Test ownership: if the work adds a test suite, a SUBTICKET owns
     running it (venue, command, pasted output) and its run serves as
     the parent's QA evidence. Execution subticket, acceptance parent:
     the subticket produces the run; the PARENT DRI checks the box.
     One file never plays and referees.
  2. Parent close = children closed + ONE parent-owned end-to-end AC.
     Children-closed boxes make the close mechanical; the parent proof
     (composed behavior on a real venue) is what stops N green parts
     from passing as a working whole.
  3. Order constrains START, never CLOSE. Subtickets run in letter
     order; each closes on its own ACs alone. Forward order only —
     no backward gates (a later ticket must never hold an earlier
     one's close hostage), no close conditioned on another ticket's
     future state.
  4. Handoff is a line, not an implication. The closing lane appends
     one handoff line to the parent map (next ticket, entry state,
     pointer to close evidence) in the same commit as its last
     checked box. No line, no close.
  5. Parallel by default. Sequential only where the plan states the
     dependency (irreversible steps, detector-before-change). Letters
     encode order; the plan says which adjacencies are gates.
  6. Parent follows the children (user directive 2026-10-04). First
     child start flips parent `open` → `in-progress` (no-op if already
     there; mirror the index in the same commit). Each close appends
     handoff line(s) per the parent plan's adjacencies — one next
     ticket if sequential, one per next ticket if parallel, max 2
     running at once. A wider front runs in waves: the plan names
     wave 1 (2 tickets) and the handoff fires wave 2 on the first
     close; order within/between waves by the README tie-break
     (blocking breadth → open-AC depth → older Created). When all
     children are closed, the final handoff points at the parent's
     own end-to-end AC and DRI verdict, which alone closes the
     parent — children-closed never auto-closes it.
-->

- [ ] ...
- [ ] ...

<!-- AC WAIVERS (user directive 2026-10-07, binding): a `done` ticket may not
  carry an unticked AC box (`- [ ]`) unless the box is waived. A waiver is
  recorded TWICE, and both halves are required — enforced by
  `scripts/gate-done-ac-ticked.mjs` (fail-closed in `.husky/pre-commit`):
  (1) an INLINE UPPERCASE token on the AC line itself:
        `WAIVED`   — the criterion is not required for this ticket.
        `DEFERRED` — the criterion is real, but its verification moved to a
                     named follow-up (name it in the Reason cell).
      Uppercase only: lowercase `deferred`/`waived` in ordinary AC prose is
      NOT a waiver, so a sentence like "the ruling is deferred to TKT-999"
      never marks a box waived.
  (2) a row in the `## AC waivers` section below, naming the AC by the id it
      carries on the line (AC1, AC2, …) with a reason, an approver and a date.
  A half-waiver is refused: an inline token with no row is an unexplained
  hole, and a row with no inline token is invisible to a reader scanning the
  AC list. `closed` tickets are exempt — canceled, superseded and merged are
  legitimate reasons for ACs to go unmet; only `done` is checked.
-->

## AC waivers

<!-- Only for unticked ACs on a `done` ticket. Every row's AC cell must name
  an AC whose box is unticked AND marked inline (see the block above). Leave
  the table out entirely when there are no waivers — a row that names no
  unticked box is a finding. -->

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

<!-- FILES-TOUCHED REQUIREMENT (user directive 2026-10-13, binding on new tickets):
  see the `## Files touched (TKT-XXX)` section below — it carries the
  full placement, format, append-only and close-out-gate rules -->

<Commands run and their evidence, e.g. `npx nx run @csprng/web:test` — output summary.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

<!-- AUDIT RULE:
  - QA result MUST be logged here, not only in `## Verification`.
    Each gate row names the owner agent, the exact command, the exit
    code / output summary, and the date.
  - Row ORDER is the gate order: test → static → **code review** → doc integrity → close.
    The doc-integrity gate is the FINAL gate and always sits immediately
    above the close-verdict row. It is READ-ONLY: it reports, it never
    edits, and every finding is classed REGRESSION (blocks) vs
    HISTORICAL-DISCLOSED (reported, never blocked, never rewritten) —
    a pre-existing finding is never a reason to rewrite history.
  - Every landing commit for this ticket MUST be listed here with its
    full SHA (`git log --format='%H %s'`) and one-line scope note.
    No SHA, no traceability; no traceability, no close.
  - The team-lead close verdict is a dated row citing the QA rows +
    the commit SHAs it closes on. Status flips to `done` only in the
    same commit that files this verdict.
-->

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-XXX)

<!-- FILES-TOUCHED REQUIREMENT (user directive 2026-10-13, binding on new tickets):
  Every ticket includes this section from the outset; a `done` ticket MUST
  carry it. It lists every file modified or created while working on the
  ticket. This section:
  - Lists each file path with the date it landed and the short SHA the
    landing commit is known by (as `git log --oneline` prints it — the
    corpus convention); the same commits carry a `Refs: TKT-XXX` footer
  - Is placed before `## Risks / open questions` (at the end of the ticket;
    after the Audit section)
  - Follows the append-only principle — never rewrite, reorder, or delete
    existing rows; supersede with a new dated entry if the scope changes
  - Serves as the canonical record of scope, complementary to the Decision
    log (which records why) and the Plan (which records what was planned)
  - Is checked by the Supervisor as part of the close-out gate: a `done`
    ticket found without a `## Files touched` section is incomplete and
    stays `in-progress` until the section is added
  - Rows are filled at landing time — the Commit cells cannot exist at
    cut time; the placeholder row is expected at cut and is filled by the
    landing lane, one short-SHA per row (the `git log --oneline` form)
  - New tickets MUST include this section from the outset; it is not
    optional or addable after the fact
  - Exception: design-only / spec-only tickets may reference "no code
    changes" but must still list the artifacts (doc files, ADRs, etc.) that
    were created or modified, with commit SHAs where applicable -->

| File | Date | Commit |
| ---- | ---- | ------ |
| <path> | <YYYY-MM-DD> | <short SHA> |

## Risks / open questions

- ...
