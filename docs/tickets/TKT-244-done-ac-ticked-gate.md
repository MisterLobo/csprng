# Ticket: done-ticket AC gate — no unticked AC without a recorded waiver

- **Type:** feature
- **Priority:** P6
- **Tags:** process, devops
- **Status:** qa
- **Responsible agent:** devops-ci
- **Agents (lifecycle):** project-manager (author/cutter, 2026-10-07); devops-qa (implementer, 2026-10-07); devops-ci (testing, pending); devops-lead (QA, pending); devops-lead (closer, pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`

## Goal

A ticket whose `- **Status:**` is `done` can no longer carry an unticked
acceptance-criteria box unless that box is waived, and a waiver only counts when
it is recorded twice — the token `WAIVED` or `DEFERRED` on the AC line itself,
plus a row in the ticket's `## AC waivers` section carrying a reason, an
approver and a date. A new read-only gate, `scripts/gate-done-ac-ticked.mjs`,
asserts this across `docs/tickets/*.md` and blocks on a violation.

## Background / context

`docs/house-rules.md` carries the rule twice — hard rule 3 ("No ticket done with
unchecked ACs — 100% ACs required") and the forbidden-rules table ("Never mark a
ticket done until all ACs are checked") — and `docs/dos-and-donts.md:100`
restates it ("Don't leave unchecked ACs on done tickets"). Nothing enforces it.
Measured at cut time on the live corpus: **151 `done` tickets, 9 of which carry
unticked AC boxes** — 59 unticked boxes in total (TKT-011 13, TKT-046 2,
TKT-047 9, TKT-070 13, TKT-098 4, TKT-109 4, TKT-114 5, TKT-125a 1, TKT-214 8).

The count moved during reconnaissance and that is itself evidence for the
ticket: TKT-125c and TKT-125d were also `done` with unticked ACs when this
ticket's recon began (11 offenders, 87 boxes) and were ticked by a parallel lane
in commit `db3fadf0` before the recon finished. So the corpus is live, and a
baseline keyed by ticket number (never by line number) is required for the pin
below to survive a concurrent edit.

There is no existing gate for this. `scripts/gate-doc-integrity.mjs` (TKT-217)
has an `L4` check that a ticket *has* an acceptance-criteria section, but it
never reads the boxes inside it, so a `done` ticket with every box unticked
passes it. `scripts/gate-ticket-uniqueness.mjs` is the closest sibling in shape:
a small, whole-corpus, fail-closed ticket-integrity gate wired into
`.husky/pre-commit`.

## Scope

- In scope:
  - New read-only gate `scripts/gate-done-ac-ticked.mjs`, fail-closed by
    default, with `--root <dir>` (hermetic fixture mode), `--quiet` and
    `--self-test`.
  - The waiver convention, defined in one place: inline `WAIVED`/`DEFERRED`
    token on the AC line **and** a `## AC waivers` table row (AC | Reason |
    Approver | Date), both required, both validated.
  - The pinned baseline for the 9 pre-existing offenders, keyed by ticket
    number, so the gate is green at adoption and blocks only NEW violations.
  - A commented `## AC waivers` block in `docs/tickets/TEMPLATE.md` so new
    tickets carry the shape.
  - Wiring into `.husky/pre-commit` (fail-closed) and a `scripts/README.md`
    entry.
- Out of scope / non-goals:
  - Fixing the 9 baseline tickets. They are pre-existing defects on append-only
    records; ticking their boxes now would fabricate an evidence trail for work
    nobody re-ran, and adding waiver rows retroactively would fabricate an
    approver. They stay pinned and reported, exactly as `gate-doc-integrity.mjs`
    treats its pre-existing findings.
  - Any `--fix` path. The gate never writes; a gate that edits the record it
    audits is worse than no gate (`docs/house-rules.md` → "Documentation
    Integrity Gate" → Prohibitions).
  - Checking unticked ACs on tickets that are not `done`. Unticked boxes are
    normal and expected on `draft`/`open`/`in-progress`/`qa`. `closed` is also
    excluded: a closed ticket may be canceled or superseded, which is a
    legitimate reason for its ACs to go unmet.
  - Re-litigating the AC standard in `docs/tickets/TEMPLATE.md`.

## Plan

1. devops-qa: write `scripts/gate-done-ac-ticked.mjs` — AC-section and
   `## AC waivers` parsing, the six checks, the ticket-number-keyed baseline,
   `--root`/`--quiet`/`--self-test`, exit contract 0/1/2.
2. devops-qa: add the `## AC waivers` block to `docs/tickets/TEMPLATE.md`; wire
   `.husky/pre-commit`; add the `scripts/README.md` entry.
3. devops-qa: run the gate against the live corpus (expect exit 0, 9 pinned
   HISTORICAL-DISCLOSED rollups) and the built-in self-test (expect PASS);
   paste both into Verification.
4. QA gate (owner: devops-ci + devops-lead): self-test green, live-corpus run
   green, gate exits 0 on a clean fixture and 1 on each violation fixture;
   record results in `## Audit`.
5. Lead close-out (owner: devops-lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict + commit
   SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-07 | Waiver is recorded TWICE — inline token on the AC line plus a `## AC waivers` table row | An unticked box with no inline mark is indistinguishable from an oversight when a reader scans the AC list, so the mark belongs on the line; a mark with no reason is an unexplained hole, so the reason belongs in an auditable row with an approver and a date. Each half alone is weaker than both (user ruling 2026-10-07) | Inline-only (rejected: an unexplained waiver leaves no accountability trail); section-only (rejected: the AC list still reads as work not done); a `Gate-Override`-style token in the header block (rejected: the waiver is per-AC, not per-ticket, so a ticket-level token cannot say WHICH box was waived) |
| 2026-10-07 | Two distinct inline tokens, `WAIVED` and `DEFERRED` | They record different facts: `WAIVED` = the criterion is not required for this ticket; `DEFERRED` = the criterion is real but its verification moved to a named follow-up. Collapsing them into one token loses the distinction the closer needs (user ruling 2026-10-07) | A single token (rejected: erases the waived-vs-deferred distinction); free-text inline reasons (rejected: duplicates the section, and two copies of one reason drift) |
| 2026-10-07 | Inline tokens are matched UPPERCASE only, as standalone words | Lowercase `deferred`/`waived` occurs in ordinary AC prose (e.g. "the ruling is deferred to the follow-up"), so a case-insensitive match would fire on ACs that were never waived. Uppercase-only is a deliberate, greppable signal with no false positives | Case-insensitive matching (rejected: manufactures false waivers out of ordinary prose) |
| 2026-10-07 | Standalone script, not a new check inside `gate-doc-integrity.mjs` | That gate is the heavy FINAL gate of the QA pipeline, run once per close; this assertion must fire at commit time, when a `Status` flips to `done`. A pre-commit hook that runs the whole doc-integrity corpus on every commit is the wrong shape and the wrong cost (user ruling 2026-10-07) | Extending `gate-doc-integrity.mjs` (rejected: wrong pipeline position and cost); extending `gate-ticket-uniqueness.mjs` (rejected: one script, one rule — a second rule inside the uniqueness gate makes its name a lie) |
| 2026-10-07 | The 9 pre-existing offenders are pinned HISTORICAL-DISCLOSED, keyed by ticket number, with a per-ticket count | Blocking on them would leave the gate red until someone fabricates evidence for work nobody re-ran, which the same rules forbid — and a gate that is red on its first run is a gate that gets switched off. This is the adoption posture `gate-doc-integrity.mjs` already uses (`GATE_ADOPTED_FROM` + `LIFECYCLE_BASELINE`) | Blocking on all 9 now (rejected: forces fabricated evidence or a permanently red gate); report-only for everything (rejected: then the gate enforces nothing) |
| 2026-10-07 | The pin stores a per-ticket COUNT, not just the ticket number | A bare per-ticket pin would also suppress a NEW unticked box added to a pinned ticket after adoption, which is a real regression. With the count, the first N unticked boxes are pinned and any excess blocks | Bare per-ticket pin (rejected: hides new violations inside pinned tickets); pinning by line number (rejected: a reflow or a concurrent tick invalidates it, and this corpus proved live during recon that tickets change underfoot); pinning by AC text hash (rejected: brittle against a legitimate reword, and noisy in a way that invites deleting the pin) |
| 2026-10-07 | The pin is guarded by `Created < GATE_ADOPTED_FROM`, as in `gate-doc-integrity.mjs` | Two conjuncts are required to suppress a finding — the ticket is pinned AND it predates the gate. Without the date guard a pinned ticket id could be reused by a later ticket and inherit an exemption it never earned | Ticket-number-only pin (rejected: an id reused or back-filled after adoption would inherit the exemption) |
| 2026-10-07 | Wired into `.husky/pre-commit` fail-closed | The violation is created by exactly one act — a commit that flips `Status` to `done` — so commit time is where the rule must bind, and the gate is green at adoption so the block is not spurious. This matches `gate-ticket-uniqueness.mjs`, the closest sibling: whole-corpus, read-only, fail-closed in pre-commit | Advisory in pre-commit (rejected: `gate-decision-log-table.mjs` is advisory because a decision-log edit is frequent and easily tripped mid-flight, whereas a `done` flip is deliberate and rare — advisory here would enforce nothing); commit-msg only (rejected: commit-msg is where a message-bearing waiver is judged, and this gate has no message-borne waiver) |
| 2026-10-07 | The gate reports other lanes' tickets honestly but the whole-corpus scan can block on a foreign `done` flip | Stated rather than hidden, because it is the same property `gate-ticket-uniqueness.mjs` already has: a lane that flips a ticket to `done` with unticked ACs will block its OWN next commit, and if it lands first it can block a parallel lane's. The finding names the ticket, so the blocked lane can see it is not theirs. The alternative — scoping the scan to staged paths only — would make the gate blind to a ticket committed by another lane and to any ticket in the corpus not touched by the commit, which is the hole this gate exists to close | Scoping to staged paths (rejected: blind to the corpus, so a bad ticket could sit unnoticed until someone happens to edit it); advisory mode (rejected above) |
| 2026-10-07 | `closed` tickets are exempt, `done` only | `closed` means canceled, superseded or merged — all legitimate reasons for ACs to go unmet, and the status vocabulary in `TEMPLATE.md:6` says so explicitly. Requiring a waiver to cancel a ticket would be ceremony | Including `closed` (rejected: forces a waiver record onto every cancellation) |

## Acceptance criteria

- [x] **AC1** — The gate exists and is executable. Pass bar: `node scripts/gate-done-ac-ticked.mjs --help` exits 0 and prints the waiver convention. — checked 2026-10-07 (`node scripts/gate-done-ac-ticked.mjs --help`, exit 0; prints the waiver convention and the F1-F8 check list).
- [x] **AC2** — The gate is green on the live corpus. Pass bar: `node scripts/gate-done-ac-ticked.mjs` exits 0, reports 9 pinned tickets, and its TOTALS line reads `REGRESSION=0`. — checked 2026-10-07 (`node scripts/gate-done-ac-ticked.mjs`, exit 0; `290 ticket files, 151 done, 59 unticked`; `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59`; `VERDICT: PASS`; pinned table lists 9 tickets).
- [x] **AC3** — The self-test proves every case. Pass bar: `node scripts/gate-done-ac-ticked.mjs --self-test` exits 0 and reports every case PASS. — checked 2026-10-07 (`node scripts/gate-done-ac-ticked.mjs --self-test`, exit 0; `self-test VERDICT: PASS — 12/12 case(s)`).
- [x] **AC4** — An unticked AC on a `done` ticket with no waiver blocks. Pass bar: the self-test case for it exits 1 and the finding names the ticket and the AC line. — checked 2026-10-07 (self-test case 2 `unticked AC, no waiver -> block`, exit 1, expected 1).
- [x] **AC5** — An unticked AC marked inline but with no `## AC waivers` row blocks. Pass bar: the self-test case for it exits 1. — checked 2026-10-07 (self-test case 3 `inline token, no row -> block`, exit 1, expected 1).
- [x] **AC6** — A `## AC waivers` row with no inline token blocks. Pass bar: the self-test case for it exits 1. — checked 2026-10-07 (self-test case 4 `row present, no inline token -> block`, exit 1, expected 1).
- [x] **AC7** — A waiver row with an empty Reason (or missing Approver/Date) blocks. Pass bar: the self-test case for it exits 1. — checked 2026-10-07 (self-test case 5 `empty Reason`, exit 1; case 6 `empty Approver`, exit 1).
- [x] **AC8** — A waiver row naming no unticked AC blocks. Pass bar: the self-test case for it exits 1. — checked 2026-10-07 (self-test case 7 `waiver row naming no unticked AC -> block`, exit 1, expected 1).
- [x] **AC9** — A fully-waived unticked AC passes. Pass bar: the self-test case for it exits 0. — checked 2026-10-07 (self-test case 8 `fully waived (inline + row) -> pass`, exit 0, expected 0).
- [x] **AC10** — Unticked ACs on a non-`done` ticket pass. Pass bar: the self-test case for an `open` ticket exits 0. — checked 2026-10-07 (self-test case 9 `unticked ACs on an open ticket -> pass`, exit 0; case 10 `lowercase prose "deferred" is not a waiver -> block`, exit 1).
- [x] **AC11** — The gate writes nothing on the real corpus. Pass bar: every `writeFileSync`/`mkdirSync` call site in `scripts/gate-done-ac-ticked.mjs` is inside `selfTest()` — `rg -n 'writeFileSync|appendFileSync|createWriteStream' scripts/gate-done-ac-ticked.mjs` returns only lines at or after the `selfTest()` definition, and `rg -n 'writeFileSync' scripts/gate-done-ac-ticked.mjs | wc -l` equals the count of such calls inside `selfTest()`. — checked 2026-10-07 (`rg -n 'writeFileSync|mkdirSync|rmSync'` returns only :756, :757, :784 — all after the `selfTest()` definition at :747; no write call exists outside `selfTest()`).
- [x] **AC12** — The convention is documented for new tickets. Pass bar: `rg -n 'AC waivers' docs/tickets/TEMPLATE.md` exits 0 and the block names both inline tokens and all four columns. — checked 2026-10-07 (`rg -n 'AC waivers' docs/tickets/TEMPLATE.md` -> :243 and :251; the block names both inline tokens and all four columns).
- [x] **AC13** — The gate is wired into the commit path. Pass bar: `rg -n 'gate-done-ac-ticked' .husky/pre-commit` exits 0. — checked 2026-10-07 (`rg -n 'gate-done-ac-ticked' .husky/pre-commit` -> :59, fail-closed `node scripts/gate-done-ac-ticked.mjs`).
- [x] **AC14** — The gate is discoverable. Pass bar: `rg -n 'gate-done-ac-ticked' scripts/README.md` exits 0 with the exit-code contract stated. — checked 2026-10-07 (`rg -n 'gate-done-ac-ticked' scripts/README.md` -> :14 with the exit-code contract stated).

## Verification

Implementer run 2026-10-07 (owner devops-qa, implementer pass — QA gate and lead close-out still owed):

- `node scripts/gate-done-ac-ticked.mjs --self-test`: `self-test VERDICT: PASS — 12/12 case(s)`, exit 0. The 12 cases cover every check F1-F8 plus the baseline guard (pinned id with a post-adoption `Created` still blocks) and the lowercase-prose non-waiver.
- `node scripts/gate-done-ac-ticked.mjs` (live corpus): `290 ticket files, 151 done, 59 unticked AC box(es)`, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59`, `VERDICT: PASS`, exit 0. The 9 pinned tickets report their box counts (TKT-011 13, TKT-046 2, TKT-047 9, TKT-070 13, TKT-098 4, TKT-109 4, TKT-114 5, TKT-125a 1, TKT-214 8).
- Pin non-vacuity, proven on the real corpus, not asserted: (a) a new `done` ticket with one unticked AC, added to a fixture copy of the corpus, drives `TOTALS REGRESSION=1`, `VERDICT: FAIL`, exit 1; (b) an extra unticked box inserted INSIDE the AC section of the pinned TKT-046 drives `TOTALS REGRESSION=1`, exit 1 — so the per-ticket count pin blocks a new box on a pinned ticket rather than swallowing it.
- `node --check scripts/gate-done-ac-ticked.mjs`: syntax OK.
- No-regression on the other gates after the wiring change: `gate-ticket-uniqueness.mjs` PASS (290 files, 236 unique ids, 0 duplicates); `gate-session-stamp-order.mjs` PASS (620 stamps, 0 violations); `gate-decision-log-table.mjs` and `gate-doc-integrity.mjs` report only pre-existing foreign findings (TKT-236 unindexed, TKT-203/206b/213 decision-log table splits, TKT-192 malformed row) — none touched by this slice. The two doc-integrity REGRESSIONs this ticket itself introduced at filing (unindexed ticket, C4/C6) were cleared by adding the index row; the remaining 2 are TKT-236's, another lane's.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-07 | project-manager | cut: scope, ACs and baseline measured | Filed 2026-10-07 with the live corpus measured (151 `done`, 9 offenders, 59 unticked boxes). QA gate and lead close-out owed. |
| 2026-10-07 | devops-qa | implementer pass: gate script, TEMPLATE block, pre-commit wiring, README entry | AC1-AC14 implementer-green with evidence in Verification above; self-test 12/12, live corpus exit 0 with 9 pinned, pin non-vacuity proven on the real corpus both ways. QA gate plus lead close-out owed; `Status` set to `qa` for the verifiers. |
| 2026-10-07 | devops-qa | landing commit | `d1c59b3` `feat(scripts): add done-ticket AC gate TKT-244` — 6 files, 1112 insertions: `scripts/gate-done-ac-ticked.mjs`, `scripts/README.md`, `.husky/pre-commit`, `docs/tickets/TEMPLATE.md`, `docs/tickets/README.md`, `docs/tickets/TKT-244-done-ac-ticked-gate.md`. Committed via the repo's `Gate-Override` waiver (one logical change spanning `scripts/` · `.husky/` · `docs/`), reason greppable with `git log --grep=Gate-Override`. |

## Risks / open questions

- The whole-corpus scan can block a lane on another lane's `done` flip (decision
  row above). Mitigated by the finding naming the ticket; if it proves noisy in
  practice, softening it is a follow-up ticket with its own decision row, not an
  inline edit.
- The AC-section matcher is the tolerant one (`#{2,4}` + case-insensitive +
  `\b`) borrowed from `gate-doc-integrity.mjs`'s `L4`. A ticket whose ACs live
  outside such a heading is invisible to this gate — the same blindness `L4`
  already discloses, stated rather than papered over.
- Every checkbox inside the AC section is treated as an AC, including a nested
  checklist. No ticket in the corpus does this today; if one does, the gate
  reports it and the fix is to move the checklist out of the section.
