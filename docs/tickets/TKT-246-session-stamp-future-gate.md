# Ticket: session-stamp future gate — no stamp ahead of the system clock

- **Type:** feature
- **Priority:** P6
- **Tags:** process, devops
- **Status:** qa
- **Responsible agent:** devops-ci
- **Agents (lifecycle):** project-manager (author/cutter, 2026-10-07); devops-qa (implementer, 2026-10-07); devops-ci (testing, pending); devops-lead (QA, pending); devops-lead (closer, pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`

## Goal

A session-log section stamp can no longer sit in the future. A new read-only
gate, `scripts/gate-session-stamp-future.mjs`, asserts every
`## YYYY-MM-DDTHH:MM:SS±HH:MM` heading stamp in `docs/sessions/*.md` is at or
before the local system clock (plus a small clock-skew allowance), and blocks
on a stamp that is ahead of it.

## Background / context

`docs/house-rules.md:36` and `AGENTS.md` both require session sections to be
"stamped with the exact local system clock time at writing (never estimated,
never backdated)". A stamp **ahead** of the clock is the one shape of
non-exact stamp neither existing gate can see:

- `scripts/gate-session-stamp-order.mjs` checks stamps are in **non-decreasing
  order within a file**. A future stamp in ascending position passes it
  cleanly — a file stamped 09:00 then 23:00 today is perfectly "ordered" and
  entirely fictional.
- `scripts/gate-doc-integrity.mjs` checks heading conformance (`S1`), ordering
  (`S2`) and stamp-date-vs-file-date (`S3`), all of which a same-day future
  stamp satisfies.

So today a stamp of tomorrow morning passes every gate. This gate closes that
hole, and only that hole: ordering stays with `gate-session-stamp-order.mjs`,
and this script deliberately does not duplicate it.

The corpus is clean at cut time: 626 stamps across 34 session files, **0**
ahead of the system clock (measured 2026-10-07T09:44+08:00). So unlike TKT-244
there is no pre-existing baseline to pin — the gate is green at adoption by
measurement, not by exemption, and blocks from its first run. Two stamps are
`(est.)`-style Supervisor estimates in the corpus's history; the gate exempts
any stamp whose heading carries the disclosed `(est.)` marker, because that
stamp is declared a non-reading and AGENTS.md bars touching it.

## Scope

- In scope:
  - New read-only gate `scripts/gate-session-stamp-future.mjs`, fail-closed,
    with `--root <dir>` (hermetic fixture mode), `--skew <seconds>`,
    `--quiet`, `--self-test` and `--help`.
  - Wiring into `.husky/pre-commit` (fail-closed) and a `scripts/README.md`
    entry.
  - Naming the new gate in the enforcement sentence of `docs/house-rules.md:36`
    and `AGENTS.md:138`, both of which currently name only
    `gate-session-stamp-order.mjs`.
- Out of scope / non-goals:
  - Ordering, duplicates, or heading conformance. Those belong to
    `gate-session-stamp-order.mjs` and `gate-doc-integrity.mjs`; this gate
    asserts exactly one thing.
  - Any `--fix` path. The gate never writes; it is read-only like its sibling.
  - Rewriting or normalising any existing stamp. No stamp in the corpus is
    ahead of the clock, so there is nothing to fix; a future-dated stamp found
    later is reported for its owner to correct under `house-rules.md:36`, never
    silently rewritten by the gate.
  - Non-canonical offsets (one `-08:00` stamp exists in the corpus). The gate
    parses and checks it; normalising it is `gate-doc-integrity.mjs`'s `S1`
    business.

## Plan

1. devops-qa: write `scripts/gate-session-stamp-future.mjs` — heading matcher,
   future comparison, skew allowance, `(est.)` exemption, `--root`/`--skew`/
   `--quiet`/`--self-test`, exit contract 0/1/2.
2. devops-qa: wire `.husky/pre-commit`; add the `scripts/README.md` entry;
   correct the stale sentence in `docs/house-rules.md:36` and `AGENTS.md`.
3. devops-qa: run the gate against the live corpus (expect exit 0) and the
   self-test (expect PASS); paste both into Verification.
4. QA gate (owner: devops-ci + devops-lead): self-test green, live-corpus run
   green, gate exits 0 on a clean fixture and 1 on a future-stamp fixture;
   record results in `## Audit`.
5. Lead close-out (owner: devops-lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict + commit
   SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-07 | A new standalone gate, not a check added to `gate-session-stamp-order.mjs` | The sibling gate is named for ordering and documented as "a pre-append sanity check". Its single rule is "stamps ascend down the file", and a future stamp in ascending position is not an ordering defect — so bolting a second rule onto it would make its name a lie and its exit-1 mean two different things. One script, one rule keeps each gate's failure readable | Extending `gate-session-stamp-order.mjs` (rejected: two rules under one name); extending `gate-doc-integrity.mjs` (rejected: that is the heavy FINAL gate run once per close, and this assertion must fire at commit time, when a section is written) |
| 2026-10-07 | A clock-skew allowance, default 120s, overridable with `--skew` | The comparison is against a live clock read, so a container, VM or NTP-corrected host whose clock trails the developer's by a few seconds would otherwise red the gate on a stamp that was honest at the moment it was written. 120s absorbs ordinary skew while still catching a stamp that is minutes or hours ahead, which is the actual defect (a fabricated or guessed timestamp) | Zero tolerance (rejected: reds an honest stamp written seconds before a clock correction, which teaches lanes to reach for `--no-verify`); a large window like 1h (rejected: a stamp an hour ahead is exactly the fabrication this gate exists to catch) |
| 2026-10-07 | The comparison is same-offset, by lexicographic string order, NOT a `Date.parse` instant comparison | `Date.parse` converts to an absolute instant, so a stamp written at a true instant but carrying a wrong offset — a `+08:00` typo for `-08:00`, which would make it 16h "ahead" — would false-block on an offset bug, not on a future time. `house-rules.md` defines the stamp as "the exact local system clock time", a same-zone reading, so the honest comparator is the local reading against the local reading. Comparing the wall-clock string also means a `+08:00` file is compared against the local clock only when the local zone is also `+08:00` (true for this corpus), so a stamp from another zone is not silently misjudged | `Date.parse` instant comparison (rejected: false-blocks a same-instant stamp with a mistyped offset, and silently mis-blocks across zones); stripping the offset and comparing bare local strings (rejected: loses the zone, so a genuinely different-zone stamp compares as if local) |
| 2026-10-07 | A stamp whose heading carries the disclosed `(est.)` marker is exempt | The corpus's template and history declare pre-rule stamps as Supervisor **estimates** in true occurrence order, not clock readings — `docs/sessions/TEMPLATE.md:3` says so verbatim. A non-reading cannot be "ahead of the clock" because it is not a reading, and both `AGENTS.md` and `house-rules.md:36` bar touching a disclosed `(est.)` stamp. Exempting it is the only reading consistent with the immutability rule | Checking `(est.)` stamps anyway (rejected: reds a stamp the append-only rule forbids anyone to correct, so the gate could never go green); ignoring `(est.)` silently (rejected: the exemption must be printed, not invisible) |
| 2026-10-07 | No baseline and no date cutoff — the gate blocks from its first run | Unlike TKT-244, the corpus has **0** stamps ahead of the clock (measured, 626 stamps), so there is nothing to pin and nothing to exempt. A baseline here would be a fiction that could only ever hide a future stamp. This is stated rather than left implicit because it is the opposite posture from the sibling gate, and a reader comparing the two deserves to know why | A `GATE_ADOPTED_FROM` cutoff (rejected: there is no pre-existing violation to disclose, so a cutoff would only suppress future findings); a pinned offender list (rejected: the list is empty) |
| 2026-10-07 | Wired into `.husky/pre-commit` fail-closed | The violation is created by exactly one act — writing a section heading — so commit time is where the rule must bind, and the gate is green at adoption so the block is never spurious. This matches `gate-session-stamp-order.mjs`, which already runs fail-closed in pre-commit | Advisory in pre-commit (rejected: advisory is for a check that trips easily mid-flight; a future stamp is a deliberate, rare defect and advisory would enforce nothing); a separate manual command only (rejected: the sibling gate's whole value is that it runs on every commit) |
| 2026-10-07 | The gate reports other lanes' session files but the whole-corpus scan can block on a foreign future stamp | The same property `gate-session-stamp-order.mjs` and `gate-ticket-uniqueness.mjs` already have, stated rather than hidden. The finding names the file and line, so a blocked lane can see the offender is not its own. Scoping to staged paths would make the gate blind to a stamp committed by another lane, which is the hole it exists to close | Scoping to staged paths (rejected: blind to the corpus); advisory mode (rejected above) |
| 2026-10-07 | The enforcement sentence in `house-rules.md:36` and `AGENTS.md:138` is extended to name this gate | Both documents already name `gate-session-stamp-order.mjs` for ordering, and this gate adds a second assertion on the same heading format; leaving it unnamed would make the canonical source of truth describe only half of what is enforced, and the docs are what an agent resolves against. The sentence is a live rule statement, not an append-only record, so extending it is a doc update, not a history rewrite | Editing only one of the two (rejected: `AGENTS.md` and `house-rules.md` are both canonical and carry the sentence, so fixing one leaves the other incomplete); leaving both (rejected: an agent reading either doc would not learn the future-check exists) |

## Acceptance criteria

- [x] **AC1** — The gate exists and is executable. Pass bar: `node scripts/gate-session-stamp-future.mjs --help` exits 0 and prints the skew default and the `(est.)` exemption. — checked 2026-10-07 (`node scripts/gate-session-stamp-future.mjs --help`, exit 0; prints the 120s skew default and the `(est.)` / non-local-offset exemptions).
- [x] **AC2** — The gate is green on the live corpus. Pass bar: `node scripts/gate-session-stamp-future.mjs` exits 0 and reports `0` stamps ahead of the clock. — checked 2026-10-07 (`node scripts/gate-session-stamp-future.mjs`, exit 0; `33 file(s), 626 stamp(s), 625 comparable`; `TOTALS AHEAD=0 COMPARABLE=625 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`; `VERDICT: PASS`).
- [x] **AC3** — The self-test proves every case. Pass bar: `node scripts/gate-session-stamp-future.mjs --self-test` exits 0 and reports every case PASS. — checked 2026-10-07 (`node scripts/gate-session-stamp-future.mjs --self-test`, exit 0; `self-test VERDICT: PASS — 8/8 case(s)`).
- [x] **AC4** — A stamp ahead of the clock by more than the skew blocks. Pass bar: the self-test case for it exits 1 and the finding names the file and line. — checked 2026-10-07 (self-test case `G1 stamp 1h ahead -> block`, exit 1, expected 1; the finding names file and line).
- [x] **AC5** — A stamp within the skew window passes. Pass bar: the self-test case for it exits 0. — checked 2026-10-07 (self-test case `skew: stamp 60s ahead, default 120s allowance -> pass`, exit 0, expected 0).
- [x] **AC6** — A past stamp passes. Pass bar: the self-test case for it exits 0. — checked 2026-10-07 (self-test case `G1 past stamp -> pass`, exit 0, expected 0).
- [x] **AC7** — A `(est.)`-marked future stamp is exempt. Pass bar: the self-test case for it exits 0 and the exemption is printed. — checked 2026-10-07 (self-test case `G0 (est.) future stamp -> exempt, pass`, exit 0; the run prints `Exempt: 1 (est.) disclosed estimate stamp(s)`).
- [x] **AC8** — `--skew 0` makes a stamp seconds ahead block. Pass bar: the self-test case for it exits 1. — checked 2026-10-07 (self-test case `skew: stamp 60s ahead, --skew 0 -> block`, exit 1, expected 1).
- [x] **AC9** — The gate writes nothing. Pass bar: every `writeFileSync`/`mkdirSync` call site in `scripts/gate-session-stamp-future.mjs` is inside `selfTest()`. — checked 2026-10-07 (`rg -n 'writeFileSync|mkdirSync|rmSync'` returns only :406, :410, :439 — all after the `selfTest()` definition at :328; no write call exists outside `selfTest()`).
- [x] **AC10** — The gate is wired into the commit path. Pass bar: `rg -n 'gate-session-stamp-future' .husky/pre-commit` exits 0. — checked 2026-10-07 (`rg -c 'gate-session-stamp-future' .husky/pre-commit` -> 1, fail-closed `node scripts/gate-session-stamp-future.mjs`).
- [x] **AC11** — The gate is discoverable. Pass bar: `rg -n 'gate-session-stamp-future' scripts/README.md` exits 0 with the exit-code contract stated. — checked 2026-10-07 (`rg -c 'gate-session-stamp-future' scripts/README.md` -> 1, with the exit-code contract stated).
- [x] **AC12** — The stale enforcement claim is corrected. Pass bar: `rg -n 'gate-session-stamp-future' docs/house-rules.md AGENTS.md` exits 0 in both files. — checked 2026-10-07 (`rg -c 'gate-session-stamp-future' docs/house-rules.md AGENTS.md` -> 1 in each).

## Verification

Implementer run 2026-10-07 (owner devops-qa, implementer pass — QA gate and lead close-out still owed):

- `node scripts/gate-session-stamp-future.mjs --self-test`: `self-test VERDICT: PASS — 8/8 case(s)`, exit 0. The 8 cases cover past stamp, 1h-ahead block, 5min-ahead block, within-skew pass, `--skew 0` block, `(est.)` exemption, non-local-offset exemption, and a mixed file (one past + one ahead) that blocks.
- `node scripts/gate-session-stamp-future.mjs` (live corpus): `33 file(s), 626 stamp(s), 625 comparable`, `TOTALS AHEAD=0 COMPARABLE=625 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, `VERDICT: PASS`, exit 0. The one exempt stamp is `docs/sessions/2026-09-22.md:1` (`-08:00`, not the local `+08:00`).
- Non-vacuity proven on the real corpus, not asserted: a 1h-future stamp injected into a fixture copy of `docs/sessions/2026-10-07.md` drives `TOTALS AHEAD=1`, names `docs/sessions/2026-10-07.md:547`, `VERDICT: FAIL`, exit 1.
- `node --check` syntax OK; `eslint` 0 findings; `prettier --check` clean.
- No-regression on the sibling gates after the wiring change: `gate-session-stamp-order.mjs` PASS (621 stamps, 0 violations), `gate-ticket-uniqueness.mjs` PASS, `gate-done-ac-ticked.mjs` PASS (REGRESSION=0).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-07 | project-manager | cut: scope, corpus measured, ACs | Filed 2026-10-07. Live corpus measured at 626 stamps across 34 files, 0 ahead of the clock — no baseline needed. QA gate and lead close-out owed. |
| 2026-10-07 | devops-qa | implementer pass: gate script, pre-commit wiring, README entry, doc enforcement sentence | AC1-AC12 implementer-green with evidence in Verification above; self-test 8/8, live corpus exit 0 (1 exempt non-local offset), non-vacuity proven on the real corpus. QA gate plus lead close-out owed; `Status` set to `qa`. |
| 2026-10-07 | devops-qa | landing commit | `78a829e` `feat(scripts): add session-stamp future gate TKT-246` — 7 files, 710 insertions, 2 deletions: `scripts/gate-session-stamp-future.mjs`, `.husky/pre-commit`, `scripts/README.md`, `docs/tickets/TKT-246-session-stamp-future-gate.md`, `docs/tickets/README.md`, `docs/house-rules.md`, `AGENTS.md`. Committed via the repo's `Gate-Override` waiver (one logical change spanning `scripts/` · `.husky/` · `docs/`). |

## Risks / open questions

- The whole-corpus scan can block a lane on another lane's future stamp
  (decision row above). Mitigated by the finding naming the file and line; if
  it proves noisy, softening it is a follow-up ticket, not an inline edit.
- The gate compares against a live clock read, so it is only as good as the
  host clock. The skew allowance absorbs the ordinary case; a host whose clock
  is badly wrong is an environment fault this gate reports rather than fixes.
- One corpus stamp uses `-08:00` against 625 `+08:00`. It is parsed and checked
  by the same-offset rule; normalising it belongs to `gate-doc-integrity.mjs`
  `S1`, and is out of scope here.
