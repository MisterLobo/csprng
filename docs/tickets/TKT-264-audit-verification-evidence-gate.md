# Ticket: Done-ticket audit/verification evidence gate

- **Type:** patch
- **Priority:** P2
- **Tags:** process, docs
- **Status:** done
- **Responsible agent:** devops-qa
- **Agents (lifecycle):** devops-qa (author/cutter; implementer; testing; QA; closer)
- **Created:** 2026-10-12
- **Linked sessions:** `docs/sessions/2026-10-12.md`

## Goal

A ticket that reaches `done` must not be able to carry an `## Audit` row still
filled with its template tokens (`<YYYY-MM-DD>`, `<testing/qa agent>`,
`<command>`, `<exit 0 + summary, coverage %>`), nor an empty or
placeholder-only `## Verification` section. `scripts/gate-audit-placeholder.mjs`
asserts both at commit time, wired fail-closed into `.husky/pre-commit`, and is
green by construction at adoption so it catches new drift only.

## Background / context

The ticket template ([TEMPLATE.md:285-291](TEMPLATE.md#L285)) declares the
`## Audit` table as the QA record — each row names the owner agent, the exact
command, the exit code and the date — and
[TEMPLATE.md:261-263](TEMPLATE.md#L261) declares `## Verification` as the
record of commands run and their evidence. Neither invariant was enforced by
any gate. The corpus measured on 2026-10-12 carries **20 `done` tickets with
43 such findings**: unfilled audit rows on TKT-125m (3), TKT-125r (4),
TKT-125s (4), TKT-217 (3), TKT-253 (4), TKT-254 (2), TKT-255 (3), TKT-256 (4),
TKT-260 (2), TKT-262 (4), and a missing / empty / placeholder-only
`## Verification` on TKT-020, TKT-022, TKT-024, TKT-025, TKT-040, TKT-047,
TKT-073, TKT-124, TKT-125l, TKT-208a, TKT-253.

Sibling gates establish the pattern this ticket follows:
[gate-done-ac-ticked.mjs](gate-done-ac-ticked.mjs) (TKT-244) pins its
pre-existing offenders HISTORICAL-DISCLOSED and blocks new drift;
[gate-decision-log-table.mjs](gate-decision-log-table.mjs) (TKT-236) is
advisory in pre-commit because a full-corpus table gate would block on
historical violations; [gate-ticket-uniqueness.mjs](gate-ticket-uniqueness.mjs)
scans the whole corpus because the violation is created by one act. This gate
takes the gate-done-ac-ticked posture: the violation is created by exactly one
act — flipping a ticket to `done` with unfilled rows — so a whole-corpus scan
with a pinned baseline is the right shape, and the finding names the ticket so
a blocked lane can see the offender is not its own.

## Scope

- In scope:
  - `scripts/gate-audit-placeholder.mjs` — the gate (F1–F4, `--root`,
    `--quiet`, `--self-test`, `--help`, pinned baseline, read-only).
  - Wiring the gate fail-closed into `.husky/pre-commit`.
  - This ticket + the `docs/tickets/README.md` index row + a
    `scripts/README.md` entry + the session-log section.
- Out of scope / non-goals:
  - Repairing the 20 pre-existing offenders — backfilling audit rows would
    fabricate gate evidence for runs nobody made, and the append-only rules
    forbid rewriting them. They are pinned and reported, never rewritten.
  - Checking any status other than `done` (user directive 2026-10-12).
    Draft/open/in-progress/qa tickets legitimately carry the unfilled
    template; `closed` is exempt for the same reason gate-done-ac-ticked.mjs
    exempts it.

## Plan

1. Write the gate with the F1–F4 checks, the pinned baseline, the
   HISTORICAL-DISCLOSED classification and the exit-code contract (0/1/2).
2. Prove the classifier with the built-in `--self-test` (14 cases: every
   check, one canonical case, one exempt case, one boundary case).
3. Run the corpus scan and confirm green at adoption (43 findings, all
   pinned, 0 REGRESSION).
4. Wire fail-closed into `.husky/pre-commit` after the TKT-244 gate.
5. Update `scripts/README.md` + `docs/tickets/README.md` index.
6. Commit script and hook wiring as two single-root commits, each with its
   own `Refs:` footer (scripts/ and .husky/ are two scope roots per the
   atomic-commit gate).
7. QA gate (owner: devops-qa): `node scripts/gate-audit-placeholder.mjs
   --self-test` exit 0, corpus scan exit 0, `node scripts/gate-doc-integrity.mjs`
   shows no new REGRESSION finding naming TKT-264; record results in `## Audit`.
8. Lead close-out (owner: devops-qa as sole lifecycle agent): verify ACs
   ticked, commits landed, QA cited from `## Audit`; record close verdict +
   SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-12 | Scope the gate to `done` tickets only | User directive 2026-10-12. The terminal state is the one that claims a close; draft/open/in-progress tickets legitimately carry the unfilled template until their gates run, and a gate that blocked on those would block every new ticket's first commit. `closed` inherits gate-done-ac-ticked.mjs's exemption (canceled/superseded/merged are legitimate reasons for unmet evidence). | Check all statuses (rejected: template rows on an `open` ticket are normal, not drift); check `qa` too (rejected: `qa` means evidence is being gathered — the rows are filled during that state, not before it) |
| 2026-10-12 | A placeholder is a whole-cell / whole-line angle-bracket token, never an inline mention | TKT-125a's real audit row legitimately writes `columns named \`<missing>\`` while reporting a genuine gate run. Whole-cell matching separates the unfilled template from honest evidence; an inline-mention rule would false-positive on exactly the good rows the corpus already has. | Any `<...>` occurrence (rejected: false positives on real evidence prose); a fixed token list (rejected: every new template row shape would need a new list entry — the whole-cell shape is the invariant, the tokens are examples) |
| 2026-10-12 | Pin the 20 pre-existing offenders per ticket by finding COUNT, measured 2026-10-12 | Backfilling 43 audit rows would fabricate evidence for runs nobody made, and deleting them would rewrite history — both forbidden. A count pin (not a bare ticket pin) still blocks a NEW unfilled row added to a pinned ticket, which is real drift. Mirrors gate-done-ac-ticked.mjs's AC_BASELINE exactly. | Backfill the rows (rejected: fabricates evidence); suppress whole tickets (rejected: a new placeholder row in a pinned ticket would ride the exemption); no baseline, leave the gate red (rejected: a red gate blocks every commit tree-wide) |
| 2026-10-12 | GATE_ADOPTED_FROM = 2026-10-13 (the day after the measurement) | The rule ships WITH this gate, so there is no pre-rule window whose violations the pin would launder; every finding measured on adoption day is genuinely pre-gate. The guard's only remaining job is refusing a pinned ticket NUMBER reused or back-filled from 2026-10-13 on, so a `Created >= GATE_ADOPTED_FROM` ticket never inherits the suppression. | Same-day adoption (2026-10-12, rejected: the pinned TKT-125m/125r/125s/262 tickets were created 2026-10-10/12 and would lose their pin, making the gate red at adoption); no guard at all (rejected: a future TKT-125m reuse would silently inherit a 3-finding exemption) |
| 2026-10-12 | Fail-closed wiring in `.husky/pre-commit` (not `--advisory`) | The violation is created by exactly one act — a commit flipping Status to `done` — so an advisory gate would print the finding and still let the bad close land, which is the hole this gate exists to close. gate-decision-log-table.mjs is advisory only because a full-corpus table gate cannot be green at adoption; this gate is green by construction, so fail-closed costs nothing and blocks real drift. | `--advisory` (rejected: reports without refusing — the bad `done` still lands); staged-only scanning (rejected: blind to a bad ticket committed by any other lane, the same hole gate-done-ac-ticked.mjs documents) |
| 2026-10-12 | Commit script and hook wiring as two single-root commits | scripts/ and .husky/ are two scope roots under the atomic-commit gate (E2 refuses a staged set spanning more than one without a `Gate-Override:`). One commit each, each with its own `Refs: TKT-264`, keeps both green. | One commit with `Gate-Override:` (rejected: the two changes are not cross-cutting — they are two independently landable units, and the waiver exists for genuinely cross-cutting work, not for convenience) |

## Acceptance criteria

- [x] **AC1** — the gate exists at `scripts/gate-audit-placeholder.mjs`, is
  read-only (only `readdirSync` + `readFileSync` on the real corpus, writes
  confined to the `--self-test` temp fixtures), and carries no `--fix` flag.
  Pass bar: `rg -n 'writeFileSync\|appendFileSync\|createWriteStream' scripts/gate-audit-placeholder.mjs`
  matches only the self-test fixture path, and `node scripts/gate-audit-placeholder.mjs --help`
  exits 0.
- [x] **AC2** — `--self-test` proves every check F1–F4 plus the baseline pin,
  the baseline excess and the pin's date guard. Pass bar:
  `node scripts/gate-audit-placeholder.mjs --self-test` → `self-test VERDICT:
  PASS — 14/14 case(s)`, exit 0.
- [x] **AC3** — the corpus scan is green at adoption: the 20 pre-existing
  offenders are pinned HISTORICAL-DISCLOSED and the verdict is PASS.
  Pass bar: `node scripts/gate-audit-placeholder.mjs` → `TOTALS
  REGRESSION=0 HISTORICAL-DISCLOSED=43` / `VERDICT: PASS`, exit 0.
- [x] **AC4** — a NEW unfilled audit row on a `done` ticket blocks. Pass bar:
  run the gate against a fixture root holding a `done` ticket with one
  `<YYYY-MM-DD>` audit row (the AC2 self-test case) — exit 1.
- [x] **AC5** — a NEW missing / empty / placeholder-only `## Verification`
  section on a `done` ticket blocks (F2/F3/F4). Pass bar: the AC2 self-test
  cases — exit 1 each.
- [x] **AC6** — an unfilled template row on a non-`done` ticket does NOT
  block. Pass bar: the AC10/AC10b self-test cases (open + closed) — exit 0.
- [x] **AC7** — the gate is wired fail-closed into `.husky/pre-commit`.
  Pass bar: `rg -n 'gate-audit-placeholder' .husky/pre-commit` shows one
  invocation line with no `--advisory` flag.
- [x] **AC8** — the doc-integrity gate reports no REGRESSION-class finding
  naming TKT-264 (its own green-vs-red state on foreign lanes' files is
  out of scope for this AC). Pass bar:
  `node scripts/gate-doc-integrity.mjs 2>&1 | grep -c 'TKT-264'` → `0`.

## Verification

All commands run from the repository root on 2026-10-12 by devops-qa.

    $ node scripts/gate-audit-placeholder.mjs --self-test
    self-test — 14 case(s) under /home/algae/.hermes/cache/scratch/gate-audit-placeholder-XXXXXXXX
      PASS  AC1 clean done ticket (real audit row, real verification) -> pass  (exit 0, expected 0)
      PASS  AC2 audit row still carrying <YYYY-MM-DD> -> block  (exit 1, expected 1)
      PASS  AC3 placeholder cell inside real prose is NOT a placeholder -> pass  (exit 0, expected 0)
      PASS  AC4 separator rows are never data rows -> pass  (exit 0, expected 0)
      PASS  AC5 no Verification section on a done ticket -> block  (exit 1, expected 1)
      PASS  AC6 empty Verification section -> block  (exit 1, expected 1)
      PASS  AC7 Verification only template placeholder -> block  (exit 1, expected 1)
      PASS  AC8 Verification content inside HTML comment is not content -> block  (exit 1, expected 1)
      PASS  AC9 Verification with a real table of evidence -> pass  (exit 0, expected 0)
      PASS  AC10 open ticket with unfilled template rows -> pass  (exit 0, expected 0)
      PASS  AC10b closed ticket with unfilled template rows -> pass  (exit 0, expected 0)
      PASS  baseline: pinned ticket, pre-adoption, 2 findings -> pass (reported)  (exit 0, expected 0)
      PASS  baseline excess: pinned ticket with a 3rd finding -> block  (exit 1, expected 1)
      PASS  baseline guard: pinned id but Created inside gated window -> block  (exit 1, expected 1)
    self-test VERDICT: PASS — 14/14 case(s)   [exit 0]

    $ node scripts/gate-audit-placeholder.mjs ; echo exit=$?
    done-ticket audit/verification gate — 339 ticket files, 184 `done`, 32 audit
    placeholder row(s), 184 Verification section(s) examined
    HISTORICAL-DISCLOSED — 43 (pinned, reported, never rewritten)
    Pinned baseline — 20 ticket(s), 43 finding(s) HISTORICAL-DISCLOSED
    TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43
    VERDICT: PASS   [exit 0]

    $ node --check scripts/gate-audit-placeholder.mjs   [exit 0]
    $ node scripts/gate-doc-integrity.mjs 2>&1 | grep -c 'TKT-264'   → 0
      (the gate's 1 REGRESSION is a foreign finding — TKT-125u, another
      lane's uncommitted file with no Status header; it does not name
      TKT-264 and is not this lane's scope)

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-12 | devops-qa | Self-test: `node scripts/gate-audit-placeholder.mjs --self-test` | exit 0 — 14/14 cases PASS (F1–F4, canonical, exempt, baseline pin/excess/guard) |
| 2026-10-12 | devops-qa | Corpus scan: `node scripts/gate-audit-placeholder.mjs` | exit 0 — TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43, VERDICT PASS (green at adoption) |
| 2026-10-12 | devops-qa | Syntax + doc-integrity: `node --check`, `gate-doc-integrity.mjs` | `node --check` exit 0; doc-integrity names TKT-264 in 0 findings (its 1 REGRESSION is foreign: TKT-125u missing Status header) |
| 2026-10-12 | devops-qa | Close verdict + commits: `cb43aa05` `feat(gate): done-ticket audit/verification evidence gate` (scripts/), `6360dbbc` `chore(hooks): wire gate-audit-placeholder fail-closed` (.husky/), `a5da0bb2` `docs(tickets): add TKT-264 gate ticket + index row + session section`, `46ed01be` `docs(sessions): append TKT-264 gate session section` | ACs 8/8 ticked with pasted evidence above; QA self-test + corpus scan cited; Status → done |

## Risks / open questions

- The 20 pinned offenders stay `done` with unfilled audit rows until their
  owning lanes (or a future sweep) land real evidence. Any new finding on
  those tickets beyond the pinned count blocks immediately, so drift cannot
  accumulate silently.
- The baseline is a count, so a lane that legitimately fills rows on a pinned
  ticket observes HEALED reporting in the gate output — the signal to remove
  the ticket from `BASELINE` via a new dated decision-log row.
- Verification emptiness is judged on content outside HTML comments; a
  Verification section whose evidence lives entirely inside a comment block
  is treated as empty by design (a comment is not evidence).
