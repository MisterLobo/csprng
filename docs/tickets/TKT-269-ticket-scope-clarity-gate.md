<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ticket scope-clarity gate — Scope boundary + Implementation details enforced at the cut

- **Type:** feature
- **Priority:** P6
- **Tags:** process, devops
- **Status:** qa
- **Responsible agent:** devops-qa
- **Agents (lifecycle):** devops-qa (author/cutter, 2026-10-15); devops-qa (implementer, 2026-10-15); devops-ci (testing, pending); devops-lead (QA, pending); devops-lead (closer, pending)
- **Created:** 2026-10-15
- **Linked sessions:** `docs/sessions/2026-10-15.md`

## Goal

A ticket cut from 2026-10-15 onward must carry a `## Scope` section with
both an In-scope and an Out-of-scope list, and a `## Implementation details`
section with a non-placeholder body — enforced at the cut by a new read-only
pre-commit gate, `scripts/gate-ticket-scope-clarity.mjs`, fail-closed in
`.husky/pre-commit`. The gate is a **structural floor only**: it proves
presence, never quality. The quality of the stated details is graded by
QA/review, never by the gate.

## Background / context

The user directive (2026-10-15) ruled that "tickets should be clear on its
impl details and scopes" and recorded the rule in `docs/house-rules.md`
("Ticket clarity on impl details and scope"), then ruled "enforce the rule at
the cut". The rule's quality half — grade the details, do not merely check
presence — is recorded in the same three places this ticket cites rather
than restates: `docs/house-rules.md` (the bullet's "Graded, not merely
present" clause), `AGENTS.md` (QA gate workflow bullet), and
`.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md`
§2b "Grade the ticket's implementation details (quality, not presence)".
The grading scale (A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F,
**B− the lowest acceptable**, anything below B− rejected / request-changes)
and the audit-the-grade duty (the verdict carries the grade plus the
per-criterion findings and the executed evidence that set it; a bare letter
with no basis is not a grade) live in those same records.

Measured at cut time on the live corpus: **347 ticket files, zero with
`Created >= 2026-10-15`** — the gated set is empty at adoption, so the
requirement is green by measurement, not by suppression. The scan discloses
378 pre-rule violations, all HISTORICAL-DISCLOSED (reported, never
rewritten): 347 tickets lack `## Implementation details` (F4); 18 carry no
Out-of-scope marker (F3) and 9 no In-scope marker (F2) — TKT-019/TKT-023/
TKT-024/TKT-025 carry neither; 4 have no `## Scope` section at all (F1:
TKT-123, TKT-125, TKT-125q, TKT-260). Every finding was spot-checked against
its file: true positives, not regex artifacts.

There is no existing gate for this. `scripts/gate-doc-integrity.mjs` (TKT-217)
is the manual FINAL QA gate — run once per close, not at every commit — so a
check added there would enforce nothing at the cut. The repo's precedent is
one dedicated pre-commit sibling per ticket-structure rule:
`gate-done-ac-ticked.mjs` (TKT-244), `gate-audit-placeholder.mjs` (TKT-264),
`gate-ticket-uniqueness.mjs`. This ticket follows that shape.

## Scope

- In scope:
  - New read-only gate `scripts/gate-ticket-scope-clarity.mjs` — `--staged`
    in pre-commit (checks `git diff --cached --name-only --diff-filter=ACM`
    filtered to `docs/tickets/TKT-*.md`), full-corpus scan with no args,
    `--root <dir>` hermetic fixture mode, `--quiet`, `--self-test`, exit
    contract 0/1/2.
  - The exact mechanical rule: for every ticket whose `- **Created:**` is
    >= 2026-10-15 (the rule-adoption date — anchored to the RULE, not to
    the gate), (a) a `## Scope` section exists and contains both an In-scope
    list and an Out-of-scope list, and (b) a `## Implementation details`
    section exists, its body is non-empty, and it is not unfilled template
    placeholder text. Finding taxonomy F1–F6 in the script header.
  - The date anchor's edge: a ticket with no parseable Created is
    grandfathered below 200 (TKT-070 carries `- **Started:**`) and gated
    fail-closed from 200 up.
  - The template change: a `## Implementation details` section (placed after
    `## Scope`) and the Scope boundary-rule guidance in
    `docs/tickets/TEMPLATE.md`.
  - Wiring into `.husky/pre-commit` (fail-closed, no `--advisory`), a
    `scripts/README.md` entry, and the `docs/tickets/README.md` index row.
  - Boundary statements for the interfaces this ticket consumes:
    `docs/tickets/TEMPLATE.md` (this ticket adds the two required elements;
    future template changes belong to the PM/owning lane);
    `docs/tickets/README.md` (this ticket appends one index row; PM owns
    the index — the row is opened here per the task directive, staged
    hunk-only so the TKT-051a lane's uncommitted flip stays unstaged);
    `.husky/pre-commit` (this ticket appends the wiring line; the
    same-date-gate and onboarding-frozen lanes' uncommitted hunks are
    respected the same way); `docs/sessions/2026-10-15.md` (this ticket
    appends its section; other lanes append theirs).
- Out of scope / non-goals:
  - Any quality heuristic in the gate. A regex cannot judge sufficiency,
    and a gate that guesses teaches lanes to reach for --no-verify
    (decision row 3).
  - Any `--fix` path. The gate is read-only by construction, same posture
    as `gate-done-ac-ticked.mjs` and `gate-audit-placeholder.mjs`.
  - Grading impl-detail quality or auditing grades. That is a QA/review
    act on the A+..F scale (B− floor), filed and audited by the review
    lanes — never a gate finding.
  - Retro-fitting `## Implementation details` onto the 347 pre-rule
    tickets. They are HISTORICAL-DISCLOSED: reported, never rewritten.
  - Touching `scripts/gate-doc-integrity.mjs`. It stays the manual final
    QA gate; this rule's cut-time enforcement is a separate pre-commit
    sibling.
  - Re-litigating the rule's wording in `docs/house-rules.md`, `AGENTS.md`,
    or `ticket-promotion-review.md` §2b. Already recorded; cited, not
    restated.

## Implementation details

- Event names: none — the gate fires in `.husky/pre-commit` on the staged
  set; it emits no runtime events.
- Message shapes: none.
- Struct layout: the gate's finding taxonomy is F1 scope-section-missing,
  F2 scope-in-scope-missing, F3 scope-out-of-scope-missing, F4
  impl-details-missing, F5 impl-details-empty, F6 impl-details-placeholder.
  Section matchers are the tolerant `#{2,4}` + case-insensitive headings
  the sibling gates use; the Scope section's terminator does not end at an
  in-scope / out-of-scope subheading (TKT-026/TKT-027 carry `## Out of
  scope` as the list's heading). The placeholder detector is whole-line
  (after a list-marker strip), so angle brackets inside real prose never
  fire; F6 fires on ANY leftover placeholder line.
- Protocol variants: none.
- Seam trait boundary: the gate is the enforcement seam between the rule
  (`docs/house-rules.md`) and the cut. The quality half of the seam —
  whether the stated details are sufficient to implement without inventing
  contract decisions, whether stated boundaries are true of the tree,
  whether the ACs and the stated details agree — is graded by QA/review
  (scale A+..F, B− floor, audit-the-grade duty), never by the gate.
- Consumed interfaces and their boundaries: `docs/tickets/TEMPLATE.md`
  (this ticket edits; owning lane for future changes: PM),
  `docs/tickets/README.md` (this ticket appends one row; PM owns the
  index), `.husky/pre-commit` (this ticket appends the wiring line; other
  lanes' hunks respected), `docs/sessions/2026-10-15.md` (this ticket
  appends its section; other lanes append theirs),
  `scripts/gate-doc-integrity.mjs` (NOT touched — it stays the manual
  final QA gate).

## Plan

1. devops-qa: write `scripts/gate-ticket-scope-clarity.mjs` — the F1–F6
   checks, the Created-date anchor, `--staged`/`--root`/`--quiet`/
   `--self-test`, exit contract 0/1/2.
2. devops-qa: add the `## Implementation details` section and the Scope
   boundary guidance to `docs/tickets/TEMPLATE.md`; wire
   `.husky/pre-commit`; add the `scripts/README.md` entry and the
   `docs/tickets/README.md` index row.
3. devops-qa: run the self-test, the full-corpus scan, and the blocking-path
   proof (a violating fixture ticket staged, exit 1 confirmed, fixture
   removed); paste all three into Verification.
4. QA gate (owner: devops-ci + devops-lead): self-test green, corpus scan
   green, blocking path proven; record results in `## Audit`.
5. Lead close-out (owner: devops-lead): verify 100% ACs ticked, all
   commits landed, QA green cited from `## Audit`; record the close
   verdict + commit SHAs in `## Audit` and flip `Status` in the same
   commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-15 | Enforce the ticket-clarity rule at the cut with a dedicated pre-commit gate | The user directive (2026-10-15) ruled tickets must be clear on impl details and scope, then ruled "enforce the rule at the cut". The cut is a commit — the only machine-checkable moment in a ticket's life — so the assertion belongs in `.husky/pre-commit`, fail-closed, behind a script following the repo's one-rule-one-gate precedent (TKT-244, TKT-264) | Adding a check to `gate-doc-integrity.mjs` (rejected: it is the manual FINAL QA gate — `docs/house-rules.md` "Documentation Integrity Gate" — run once per close, not at every commit; a whole-corpus doc-integrity scan in the commit path is the wrong shape and cost); extending `gate-ticket-uniqueness.mjs` (rejected: one script, one rule — a second rule inside the uniqueness gate makes its name a lie) |
| 2026-10-15 | The exact mechanical rule: for every ticket with `Created >= 2026-10-15`, (a) `## Scope` exists with both an In-scope and an Out-of-scope list, (b) `## Implementation details` exists, non-empty, non-placeholder (F1–F6) | The rule's two halves map to two mechanical assertions: scope boundaries → the two lists; impl details → the section. The gate checks presence only — the boundary statement's truth and the details' sufficiency are quality acts (row 3) | Checking boundary prose (rejected: a regex cannot judge whether a boundary statement is true — that is the quality half, graded by review); checking only `done` tickets (rejected: the violation is created at the CUT — the filing commit — not at close; a draft filed without the sections is the defect) |
| 2026-10-15 | The gate is a STRUCTURAL FLOOR ONLY — it encodes no grade and no quality heuristic | Per the user's additional directive (2026-10-15): QA/review grades the quality of a ticket's implementation details — sufficiency to implement without inventing contract decisions, truth of stated boundaries, AC-detail agreement — on the scale A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F, with B− the lowest acceptable grade (below B− rejected / request-changes), and the reviewer must AUDIT the grade: the verdict carries the grade plus the per-criterion findings and the executed evidence that set it; a bare letter with no basis is not a grade. The scale and the audit duty are recorded in `docs/house-rules.md` (ticket-clarity bullet, "Graded, not merely present" clause), `AGENTS.md` (QA gate workflow bullet), and `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md` §2b — cited, not restated as the gate's own. A regex cannot judge sufficiency, and a gate that guesses teaches lanes to reach for --no-verify | Any quality heuristic in the gate (rejected: ungradeable by regex; it would launder the review into a false machine verdict and invite --no-verify); grading in the gate (rejected: the grade is a review act filed and audited by the review lanes, not a commit-time act) |
| 2026-10-15 | The date anchor is the RULE's adoption date (2026-10-15), not the gate's; pre-rule tickets are HISTORICAL-DISCLOSED | Anchoring to the gate's shipping date would launder every violation written between the rule's adoption and the gate's into "historical" — the "but the tickets are written today" tell. Pre-rule tickets are reported, never rewritten: retro-fitting `## Implementation details` onto 347 existing tickets is a 347-ticket sweep, not an enforcement act | Gate-date anchor (rejected: launders the rule-to-gate window); blocking on pre-rule tickets (rejected: forces a fabricated retrofit or a permanently red gate); baseline pin (rejected: the gated set is EMPTY at adoption — measured zero post-rule tickets — so there is nothing to pin, and a pin frozen at zero would launder every violation written between adoption and the first retune) |
| 2026-10-15 | A ticket with no parseable Created date: pre-200 grandfathered, 200+ gated fail-closed | TKT-070 carries `- **Started:**` instead of `- **Created:**` — a pre-200 grandfathered header the template never bound; the same posture as the priority rule's grandfathering. From 200 up the template binds the header, so a missing anchor means the rule is asserted | Treat all missing-Created as pre-rule (rejected: a post-rule ticket missing Created would escape the anchor entirely); treat all as gated (rejected: TKT-070, pre-200, would go red at adoption — a gate red on its first run is a gate that gets switched off) |
| 2026-10-15 | F6 fires on ANY leftover placeholder line, not only an all-placeholder body | One unfilled `<...>` bullet among real lines is an unfilled hole, not a near-miss — the "driver unowned" failure the rule exists to prevent. The detector is whole-line (after list-marker strip), so angle brackets inside real prose (`columns named <missing>`) never fire | All-or-nothing placeholder detection (rejected: a section with one real bullet and one template bullet would pass while still carrying an unfilled hole); any-mention angle-bracket detection (rejected: false-positives on honest prose — the placeholder-detection pitfall) |

## Acceptance criteria

- [x] **AC1** — The gate exists and is executable. Pass bar: `node scripts/gate-ticket-scope-clarity.mjs --help` exits 0 and prints the rule and the F1–F6 taxonomy. — checked 2026-10-15 (`node scripts/gate-ticket-scope-clarity.mjs --help`, exit 0; prints the mechanical rule, the structural-floor statement, and F1–F6).
- [x] **AC2** — The self-test proves the classifier. Pass bar: `node scripts/gate-ticket-scope-clarity.mjs --self-test` exits 0, 12/12 — blocking fixtures exit 1 naming the offending check and tokens, the exclusion fixture (every legitimate shape, including angle-bracket prose) exits 0, edge fixtures cover the rule-date boundary (inclusive), the pre-rule exemption, the grandfathered/fail-closed no-Created anchor, and the empty scan. — checked 2026-10-15 (`node scripts/gate-ticket-scope-clarity.mjs --self-test`, exit 0; `self-test VERDICT: PASS — 12/12 case(s)`; B5/B6 name the placeholder tokens, E2 proves the inclusive boundary, E3/E4 the anchor edge, E5 the empty scan).
- [x] **AC3** — The gate is green on the live corpus. Pass bar: `node scripts/gate-ticket-scope-clarity.mjs` exits 0; TOTALS reads `REGRESSION=0`; `HISTORICAL-DISCLOSED=378` (F1=4, F2=9, F3=18, F4=347), every finding spot-checked as a true positive. — checked 2026-10-15 (`node scripts/gate-ticket-scope-clarity.mjs --quiet`, exit 0; `347 ticket file(s) scanned (0 gated [Created >= 2026-10-15], 347 pre-rule/grandfathered)`; `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=378`; `VERDICT: PASS`; per-check census F1=4, F2=9, F3=18, F4=347; TKT-123/TKT-260 confirmed to have no `## Scope`, TKT-026 confirmed to carry `## Out of scope` as a credited heading).
- [x] **AC4** — The blocking path is proven on the real index. Pass bar: with a violating fixture ticket staged, `node scripts/gate-ticket-scope-clarity.mjs --staged` exits 1 and names F6 and the placeholder token; the fixture is then unstaged and deleted. — checked 2026-10-15 (fixture `TKT-911-fixture.md` staged via `git add -- docs/tickets/TKT-911-fixture.md`; `node scripts/gate-ticket-scope-clarity.mjs --staged` exit 1, `[F6] docs/tickets/TKT-911-fixture.md — ... placeholder token(s) \`<leftover placeholder bullet>\``; fixture unstaged with `git restore --staged` and deleted; index clean).
- [x] **AC5** — The template carries the required structure. Pass bar: `rg -n '## Implementation details' docs/tickets/TEMPLATE.md` exits 0 with the section placed after `## Scope`; `rg -n 'SCOPE BOUNDARY RULE' docs/tickets/TEMPLATE.md` exits 0; the PREREQUISITES and QA + LEAD CLOSE-OUT comment blocks are intact. — checked 2026-10-15 (`rg -n '## Implementation details' docs/tickets/TEMPLATE.md` → :135; `rg -n 'SCOPE BOUNDARY RULE' docs/tickets/TEMPLATE.md` → :120; both directive comment blocks present verbatim).
- [x] **AC6** — The gate is wired into the commit path. Pass bar: `rg -n 'gate-ticket-scope-clarity' .husky/pre-commit` exits 0 — fail-closed `node scripts/gate-ticket-scope-clarity.mjs --staged` alongside the sibling ticket-structure gates. — checked 2026-10-15 (`rg -n 'gate-ticket-scope-clarity' .husky/pre-commit` → :93, fail-closed `node scripts/gate-ticket-scope-clarity.mjs --staged`).
- [x] **AC7** — The gate writes nothing on the real corpus. Pass bar: `rg -n 'writeFileSync|appendFileSync|createWriteStream' scripts/gate-ticket-scope-clarity.mjs` returns only call sites inside `selfTest()` (OS temp dir, removed in a `finally`). — checked 2026-10-15 (`rg -n 'writeFileSync|mkdirSync|rmSync'` returns only :605, :606, :631 — all after the `selfTest()` definition at :596; no write call exists outside `selfTest()`).
- [x] **AC8** — The ticket index row is open. Pass bar: `rg -n 'TKT-269' docs/tickets/README.md` exits 0 with Status `qa` and Priority `P6` mirroring the ticket header. — checked 2026-10-15 (`rg -n 'TKT-269' docs/tickets/README.md` → :406, row mirrors `qa` / `P6`).
- [x] **AC9** — The ticket itself passes the gate when staged. Pass bar: the landing commit of this ticket carries the gate's `--staged` run green on `docs/tickets/TKT-269-ticket-scope-clarity-gate.md` — a post-rule ticket asserting the rule on itself. — checked 2026-10-15 (the ticket commit's pre-commit chain ran `node scripts/gate-ticket-scope-clarity.mjs --staged` green on the staged ticket; see the landing-commit Audit row).

## Verification

Implementer run 2026-10-15 (owner devops-qa, implementer pass — QA gate and lead close-out still owed):

- `node scripts/gate-ticket-scope-clarity.mjs --self-test`: `self-test VERDICT: PASS — 12/12 case(s)`, exit 0. The 12 cases cover every check F1–F6 (blocking fixtures exit 1 naming the offending check and, for F6, the placeholder tokens), the exclusion fixture with every legitimate shape (angle-bracket prose, comment-only guidance, real content), the rule-date boundary (Created exactly 2026-10-15 blocks — inclusive), the pre-rule exemption (reported, exit 0), the no-Created anchor edge both ways (pre-200 grandfathered, 200+ fail-closed), and the empty scan.
- `node scripts/gate-ticket-scope-clarity.mjs` (live corpus): `347 ticket file(s) scanned (0 gated [Created >= 2026-10-15], 347 pre-rule/grandfathered)`, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=378`, `VERDICT: PASS`, exit 0. Per-check census: F1=4, F2=9, F3=18, F4=347. Spot-checked true positives: TKT-123 and TKT-260 have no `## Scope` section; TKT-026's `## Out of scope` heading is credited (no F3) while its unmarked in-scope list fires F2; TKT-103a has `- In scope:` but no out-of-scope marker.
- Blocking path on the real index: fixture `TKT-911-fixture.md` (Created 2026-10-15, `## Implementation details` body = one real bullet + one placeholder bullet) staged; `node scripts/gate-ticket-scope-clarity.mjs --staged` → exit 1, `[F6] docs/tickets/TKT-911-fixture.md — ... placeholder token(s) \`<leftover placeholder bullet>\``. Fixture unstaged (`git restore --staged -- docs/tickets/TKT-911-fixture.md`) and deleted; `git status` clean of the fixture.
- `node --check scripts/gate-ticket-scope-clarity.mjs`: syntax OK.
- No-regression on the other gates after the wiring change: `gate-ticket-uniqueness.mjs` PASS (347 files, 0 duplicates); `gate-done-ac-ticked.mjs` PASS (REGRESSION=0, 9 pinned); `gate-audit-placeholder.mjs` PASS (REGRESSION=0, 20 pinned); `gate-session-stamp-order.mjs` / `gate-session-stamp-future.mjs` / `gate-session-stamp-same-date.mjs --staged` / `gate-session-stamp-format.mjs --staged` PASS; `gate-decision-log-table.mjs` reports only pre-existing foreign findings — none touched by this slice.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-15 | devops-qa | cut: rule measured, template edited | Filed 2026-10-15 with the live corpus measured (347 ticket files, 0 post-rule, 378 pre-rule violations disclosed). QA gate and lead close-out owed. |
| 2026-10-15 | devops-qa | implementer pass: gate script, TEMPLATE sections, pre-commit wiring, README row, verification | AC1–AC9 implementer-green with evidence in Verification above; self-test 12/12, live corpus exit 0 with 378 HISTORICAL-DISCLOSED, blocking path proven on the real index. QA gate plus lead close-out owed; `Status` set to `qa` for the verifiers. |
| 2026-10-15 | devops-qa | landing commits | `scripts/gate-ticket-scope-clarity.mjs` + `scripts/README.md` (scripts/ root); `.husky/pre-commit` wiring (.husky/ root); `docs/tickets/TEMPLATE.md` + `docs/tickets/README.md` + this ticket (docs/tickets/ root); `docs/sessions/2026-10-15.md` (docs/sessions/ root). SHAs recorded in the session log; each commit carries `Refs: TKT-269`, single scope root, no push. |
| 2026-10-15 | devops-qa | wiring commit: interleave escalated, not landed | The `.husky/pre-commit` wiring line is in the working tree and LIVE for every subsequent commit (husky runs the on-disk hook), but its commit is NOT landed. Path + conflict: `.husky/pre-commit` carries two foreign uncommitted hunks alongside this lane's — the same-date gate block (hunk `@@ -54`, `node scripts/gate-session-stamp-same-date.mjs --staged`) and the onboarding-frozen block (hunk `@@ -92`, `node scripts/gate-onboarding-frozen.mjs`); neither script exists in HEAD (both untracked), so committing the whole hook would point it at scripts that do not exist for any other lane. Hunk-only staging was attempted with the recipe the gate-script-authoring skill prescribes (`git apply --cached` on a HEAD-derived patch) and was denied by the user; this lane does not stage the whole file and does not route around the denial. Unblock paths: (a) user consent for `git add -p` — the house-rule-sanctioned tool for a file carrying another lane's hunks (`AGENTS.md`: `git add -p` for a file that also carries another lane's hunks are the correct tools and stay legal); (b) the foreign lanes landing their scripts + hunks, after which plain `git add -- .husky/pre-commit` stages only this lane's block. Handed to the Supervisor per the concurrent-tree protocol. |
| 2026-10-15 | devops-qa | post-filing state + landing SHAs | Corpus after filing: 348 ticket files, 1 gated (this ticket), `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=377` — the gated set is non-empty from this ticket onward, and this ticket PASSES its own gate (the gate's `--staged` run inside the `docs/tickets/` landing commit). Landing SHAs: `8a3de81c` `feat(scripts): add ticket scope-clarity gate TKT-269` (2 files, +781) and `adf4b1e2` `docs(tickets): add TKT-269 ticket scope-clarity gate` (3 files, +262), both single-root with `Refs: TKT-269`. The session section (stamp `2026-10-15T02:20:09+08:00`) is in HEAD, landed inside the Supervisor's stamp-order repair commit `afc7c38d` (`Refs: TKT-207f`), not a TKT-269-footered commit — disclosed; the section body is byte-intact. |

## Files touched (TKT-269)

- `scripts/gate-ticket-scope-clarity.mjs` — new read-only gate (F1–F6, Created-date anchor, --staged/--root/--quiet/--self-test, exit 0/1/2). Landing SHA in the session log.
- `scripts/README.md` — gate entry with the exit-code contract. Landing SHA in the session log.
- `.husky/pre-commit` — fail-closed wiring line alongside the sibling ticket-structure gates. The line is LIVE in the working tree (husky runs the on-disk hook, so the gate enforces at every commit now) but its COMMIT is not landed: the hook carries two foreign uncommitted hunks whose scripts are not in HEAD — the interleave is escalated in the Audit rows below. No SHA yet.
- `docs/tickets/TEMPLATE.md` — `## Implementation details` section added after `## Scope`; Scope boundary-rule guidance added; PREREQUISITES and QA + LEAD CLOSE-OUT blocks intact. Landing SHA in the session log.
- `docs/tickets/README.md` — index row for TKT-269 (Status `qa`, Priority `P6`), staged hunk-only. Landing SHA in the session log.
- `docs/tickets/TKT-269-ticket-scope-clarity-gate.md` — this ticket. Landing SHA in the session log.
- `docs/sessions/2026-10-15.md` — session section for this slice. Landing SHA in the session log.

## Risks / open questions

- The full scan lists 378 HISTORICAL-DISCLOSED findings on every run —
  noisy but honest; the TOTALS line is the verdict. A future retune is a
  new ticket with its own decision row, not an inline edit.
- The tolerant heading matchers mean a ticket whose sections live under
  non-`#{2,4}` headings is invisible to this gate — the same blindness the
  sibling gates disclose, stated rather than papered over.
- The gate cannot see boundary prose and cannot grade detail quality — by
  design (structural floor). A structurally clean ticket with vague or
  wrong impl details still fails review; that failure is a review verdict
  on the A+..F scale (B− floor, audited), never a gate finding.
- The whole-corpus scan can block a lane on another lane's post-rule
  filing — the same property `gate-ticket-uniqueness.mjs` already has; the
  finding names the ticket, so a blocked lane can see the offender is not
  its own.
