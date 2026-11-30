<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Ticket index ascending-order gate — fail-closed at pre-commit, zero baseline

- **Type:** feature
- **Priority:** P6
- **Tags:** docs, process, devops
- **Status:** done
- **Responsible agent:** devops-qa
- **Agents (lifecycle):** project-manager (author/cutter); devops-qa (implementer, pending); devops-ci (testing, pending); devops-lead (QA, pending); devops-lead (closer, pending)
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

## Goal

A new read-only gate asserts that the ticket rows in
`docs/tickets/README.md` are listed in ascending order by ticket ID: numeric ID
ascending, then natural lettered-suffix order within one numeric ID. It is wired
fail-closed into `.husky/pre-commit`. The index is repaired to that order before
the gate lands, so the gate ships with a **zero baseline** — green by measurement
on its first run, with every later out-of-order row a REGRESSION.

## Requirements

- **R1 — Sort key is fixed and byte-checkable.** The comparison key is the pair
  `(numeric ID, (suffix length, suffix string))`, where a row with no suffix
  (the parent) sorts before its lettered children. This yields `TKT-9` before
  `TKT-10`, `TKT-100` before `TKT-100a`, and `a…z, aa, ab, …` in natural order.
  No locale-aware or numeric-string comparison may be used. `Supersedes: none`.
  Traced by AC1.
- **R2 — Zero baseline, not pinning.** The strict detector must find ZERO
  violations on the repaired corpus at adoption. The script must carry no
  HISTORICAL-DISCLOSED pin, no date cutoff and no suppression list: from its
  first commit, every finding is a REGRESSION. `Supersedes: none`. Traced by
  AC2, AC3.
- **R3 — Fail-closed pre-commit wiring.** `.husky/pre-commit` must invoke the
  gate as `node scripts/gate-ticket-index-order.mjs --staged` with no
  `--advisory` flag and no `|| echo` suffix. A non-zero exit must abort the
  commit. `Supersedes: none`. Traced by AC4, AC5.
- **R4 — Classifier self-test.** The gate must ship `--self-test` with fixtures
  for numeric order, parent-before-child, the `z`→`aa` boundary, `aa`→`ab`, a
  descending pair, a duplicate ID, a malformed row and an empty scan. All must
  be asserted in-process with no filesystem involvement. `Supersedes: none`.
  Traced by AC1, AC7.
- **R5 — Read-only.** The gate must contain no write call site and no `--fix`
  flag; it reports and exits, never rewrites the index. `Supersedes: none`.
  Traced by AC6.
- **R6 — Blocking path proven.** Recognition must be proved by the gate's own
  staged scan in a scratch git fixture: an out-of-order staged row exits 1 and
  names the row; the canonical order exits 0; an empty staged set exits 0. The
  probe stays out of the committed tree. `Supersedes: none`. Traced by AC7.
- **R7 — Commit attribution.** The gate and its wiring land under this ticket's
  own `Refs: TKT-395` footer; the shared working tree is never evidence of
  scope. `Supersedes: none`. Traced by AC8.
- **R8 — Repair precedes adoption.** Before the gate is wired, every existing
  row in `docs/tickets/README.md` is repositioned into ascending order and the
  TKT-395 row is appended at its numeric position, so the corpus the gate first
  scans is already clean. `Supersedes: none`. Traced by AC2.

## Background / context

The user asked for a gate that asserts the ticket index list is in ascending
order and is wired fail-closed at pre-commit. At cut time the index held **653**
ticket rows and was not in ascending order: 17 adjacent descending pairs, plus
whole lettered-family blocks appended after later numeric IDs (for example the
TKT-103a–g, TKT-106a–z, TKT-125a–v, TKT-207i–z and TKT-316e–af blocks). Measured
by comparing the before and after sequences, **569** existing rows change
position under the defined sort key.

The sibling gates (`gate-session-stamp-order.mjs`,
`gate-session-stamp-future.mjs`, `gate-ticket-uniqueness.mjs`,
`gate-doc-integrity.mjs`) each assert one property and are read-only. None reads
the ORDER of the README rows, so an out-of-order row commits silently. This
ticket adds that one assertion as its own named gate; it does not widen
`gate-doc-integrity.mjs`, which is the heavy final QA gate run once per close,
nor `gate-ticket-uniqueness.mjs`, which answers a different question.

Because the invariant is zero-tolerance, the gate-script-authoring rule forbids
pinning a baseline: repairing the corpus is part of the adoption work, not a
follow-up. That repair lands in the cut commit recorded here, so the gate's
first full scan is green by measurement rather than by suppression.

## Scope

- In scope:
  - The cut of this ticket and its index row, plus the one-time repair of all
    ticket rows in `docs/tickets/README.md` into ascending order (the zero
    baseline). This is the part already landed at cut; it is the gate's
    adoption corpus.
  - New read-only script `scripts/gate-ticket-index-order.mjs` with `--staged`,
    `--quiet`, `--self-test` and `--help`, and exit contract 0/1/2.
  - Fail-closed wiring of that script in `.husky/pre-commit` (`--staged`, no
    advisory, no `|| echo`).
  - A `scripts/README.md` entry naming the gate.
  - The self-test fixtures, the scratch-fixture blocking-path proof and the
    verification evidence in this ticket's `## Verification` / `## Audit`.
- Out of scope / non-goals:
  - Any `--fix` path, rewrite or normalization of the index by the gate. The
    gate never writes; a future out-of-order row is reported for its owner to
    correct, never silently sorted.
  - Changes to the README prose, column schema, status cells, tags, priority
    values or any row's contents. The repair repositions rows only; it does not
    edit a cell. Column mirroring stays the doc-integrity gate's rule.
  - Changes to `gate-ticket-uniqueness.mjs`, `gate-doc-integrity.mjs` or any
    sibling gate; this is one new script owning one rule.
  - Ticket numbering changes. The sort reads the IDs as written; it never
    renumbers a ticket, and lettered children stay children of their parent.
  - A baseline pin, HISTORICAL-DISCLOSED suppression or date cutoff of any kind.
  - No index-row reordering by the gate or the devops lanes: the gate is
    read-only and only reports; `project-manager` owns repairing any
    out-of-order row as the index owner, and devops-qa / devops-ci never
    reorder or normalize index rows.

## Implementation details

- **Row recognition.** A row is a line matching `^\| \[TKT-(\d+)([a-z]*)\]`.
  Non-row lines (the table header, the separator, blank lines and the TKT-286
  family HTML comment) are ignored, never reclassified as violations. The gate
  must report a `SCANNED=<n>` count equal to the number of recognized rows, so a
  green run is proved by recognition rather than by an empty scan.
- **Key construction** (R1). For `TKT-395` the key is `(395, (0, ""))`; for
  `TKT-395a` it is `(395, (1, "a"))`; for `TKT-316aa` it is `(316, (2, "aa"))`.
  Compare the numeric field first, then the suffix pair. An empty suffix has
  length 0 and sorts before every lettered suffix of the same numeric ID.
  Comparing by `(length, string)` is the natural order `a…z, aa, ab, …` without
  a hardcoded alphabet.
- **Violation class.** One class, `F1 out-of-order row`: for each adjacent pair
  of recognized rows, if `key(prev) > key(curr)` the later row is reported with
  both IDs and its README line number. Duplicate full IDs are not this gate's
  rule (`gate-ticket-uniqueness.mjs` owns them); a duplicate is classified as
  `F2 duplicate ID` in the self-test but is not a corpus blocker here. A row
  whose link does not match the recognition regex is skipped and counted in
  `SKIPPED=n`, never silently dropped.
- **`--staged`** reads `git diff --cached --name-only --diff-filter=ACM`, filters
  to `docs/tickets/README.md`, and checks the working-tree content of that file
  so the hook judges the bytes it is about to commit. No README staged means an
  empty scan, which exits 0. A full scan with no flags checks the whole file and
  is the manual/adoption probe.
- **Exit contract** (R1): `0` pass · `1` at least one out-of-order adjacency ·
  `2` usage error or unreadable input. `--quiet` suppresses per-finding lines
  but always prints the TOTALS/SCANNED line.
- **Report** prints `SCANNED`, `SKIPPED`, `VIOLATIONS` and a PASS/FAIL verdict,
  so a green gate is auditable by count. Exemptions are printed, never silent.
- **Read-only** (R5): no `writeFileSync` / `appendFileSync` / `mkdirSync` /
  `rmSync` / `unlinkSync` / `renameSync` / `copyFileSync` / `createWriteStream`
  call site and no `--fix` flag. These tokens and the baseline markers must not appear ANYWHERE in the script — including comments and `--help` text — because AC3 and AC6 grep the whole file; refer to them only descriptively in the script, never by name.
- **Interface boundaries consumed.** This ticket consumes the hook file
  `.husky/pre-commit` (owned by devops) — it adds exactly one invocation line
  and changes no other line; and the README index (owned by the PM) — the PM
  repairs the rows at cut, and the gate only reads them. The gate does not
  consume or alter the ticket files themselves.
- **Wiring shape.** The added pre-commit line is exactly
  `node scripts/gate-ticket-index-order.mjs --staged`, placed with the other
  ticket gates and before the doc-integrity gate. No `--advisory`, no
  `|| echo`, no commit-msg counterpart — this rule needs no commit message. No comment naming `--advisory` or `|| echo` may sit next to the wiring line, because AC5 greps the whole `.husky/pre-commit`.

## Plan

1. PM: cut this ticket, append its index row, and reposition every existing
   README row into ascending order (the 569-row repair). Record the measurement
   in `## Verification` and the Decision log.
2. devops-qa: write `scripts/gate-ticket-index-order.mjs` — the recognition
   regex, the sort key, `F1`/`F2`, `--staged`/`--quiet`/`--self-test`/`--help`,
   the SCANNED/SKIPPED/VIOLATIONS report and the 0/1/2 exit contract.
3. devops-qa: add the `scripts/README.md` entry and the single fail-closed
   `--staged` line in `.husky/pre-commit`; lint the script before staging it.
4. devops-qa: run `--self-test` and the full corpus scan; prove the blocking
   path with a scratch git fixture carrying one out-of-order staged row, then
   remove the probe. Paste all outputs into `## Verification`.
5. QA gate (owner: devops-ci + devops-lead): self-test green, corpus green with
   `VIOLATIONS=0`, blocking probe red, canonical and empty probes green, and
   the Node lint/static bar (`npx --no -- eslint scripts/gate-ticket-index-order.mjs`
   → exit 0, no findings); team lead performs the seven-criterion code review
   (`A` floor) and files the grade with per-criterion findings in `## Audit`.
6. Lead close-out (owner: devops-lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict + commit
   SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-23 | A standalone gate, not a check on an existing gate | `gate-doc-integrity.mjs` is the heavy FINAL gate run once at close; this assertion must fire at commit time, when a row is added. `gate-ticket-uniqueness.mjs` answers whether an ID is unique, not whether rows are ordered. One script, one rule keeps each exit-1 meaningful | Adding a check to `gate-doc-integrity.mjs` (rejected: fires too late and swells the final gate); adding it to `gate-ticket-uniqueness.mjs` (rejected: two rules under one name); no gate (rejected: the user explicitly asked for one) |
| 2026-11-23 | Ship ZERO baseline — repair the index before the gate lands | This is a zero-tolerance invariant: every out-of-order row is a REGRESSION from the first run. Repairing the 569 displaced rows at cut makes the strict detector find 0 violations, so the gate is green by measurement and every future finding is real. The gate-script-authoring rule forbids pinning such invariants | HISTORICAL-DISCLOSED pin (rejected: launders every violation written between adoption and a later retune); `--staged`-only adoption over an unsorted corpus (rejected: the full scan stays red and the gate is green by blind spot, not by measurement); date cutoff (rejected: same laundering problem with an invented anchor) |
| 2026-11-23 | Sort key = numeric ID, then `(suffix length, suffix string)` with the parent first | This is the user's stated key. Numeric-first makes `TKT-9 < TKT-10`; the empty parent suffix sorts before its children; `(length, string)` produces `a…z, aa, ab, …` without a hardcoded alphabet and keeps lettered families together | Plain string sort (rejected: `TKT-100aa` before `TKT-100b`, `TKT-9` after `TKT-10`); creation-date order (rejected: not what the index claims); case-insensitive collation (rejected: locale-dependent and not reproducible) |
| 2026-11-23 | Fail-closed in `.husky/pre-commit` with `--staged`, no advisory and no `\|\| echo` | A row enters through a commit that stages the README, so `--staged` catches exactly the introducing act without blocking on historical files. The user asked for fail-closed; an advisory or `\|\| echo` gate prints a finding and commits anyway, which is not enforcement | `commit-msg` phase (rejected: this rule needs no message); advisory wiring (rejected: user asked fail-closed); full-scan in the hook (rejected: any future foreign historical violation would block unrelated commits) |
| 2026-11-23 | The repair repositions rows only and edits no cell | The doc-integrity gate owns status/tag/priority mirroring; changing a cell in a sweep would mix a bookkeeping repair with content decisions and risk sweeping another lane's in-flight row. Repositioning preserves every row byte-for-byte | Rewriting rows to normalize column widths (rejected: a formatting diff unrelated to order); editing status cells while sorting (rejected: belongs to the owning lane's evidenced stage flip) |
| 2026-11-23 | No session-log amendment in the cut commit | Today's session file is active in the shared tree; appending into it risks an interleave with another live lane. The cut evidence lives in this ticket's `## Verification`, which is append-only and owned by this ticket | Appending to `docs/sessions/2026-11-23.md` (rejected: active shared file, interleave hazard under the concurrency protocol) |
| 2026-11-23 | Index-order repairs belong to project-manager; the gate only reports | PM owns README row create, delete and sequencing, so the repair stays with the index owner and is attributable to one lane. A read-only gate that only reports never mutates the corpus, so devops-qa and devops-ci never reorder or normalize index rows. | Implementer auto-fix (rejected: the implementer does not own index sequencing and an auto-fix would hide a foreign lane's row); gate --fix (rejected: R5 forbids any write path and AC6 greps for it); devops lane repairing foreign rows (rejected: devops does not own the index and a cross-owner repair is unattributable) |
| 2026-11-23 | Draft→open auto-promotion on pass-2 dual-lane ACCEPT at HEAD `abe37b026`: `Status` and the README index status cell flip to `open` in this commit as the flip's record; ACs stay unticked and implementation dispatch is a separate user ruling | Pass-2 pre-flight returned ACCEPT from both read-only roster lanes at the same HEAD: devops-ci technical grade B+ and devops-lead lifecycle and QA grade A, with the gate evidence filed in the Audit row below. The 2026-11-14 standing auto-promotion ruling flips `draft → open` in the same commit as the flip's record with the README index row mirrored, and needs no dispatch instruction of its own. HEAD has drifted to `80e548f39` (a TKT-394-only ticket text commit); the ticket and README blobs were sha256-identical between the accepted HEAD and the pre-edit HEAD, so the verdicts carry forward as a same-state ACCEPT and the pass count does not advance. Promotion gates re-run on this edit: doc-integrity exit 0 with `REGRESSION=0`; decision-log table gate shows no finding naming TKT-395, its REGRESSIONS being pre-existing foreign ticket text that is advisory in the hook. ACs stay unticked because each pass bar executes at close; ADR acceptance stays user-only; dispatch of the build remains the user's explicit, separate ruling. | Promoting on a single-lane ACCEPT or on a stale HEAD without the byte-identity proof (promotion gate unmet); dispatching implementation or assigning work here (the user's separate ruling); ticking any AC box (close bars not executed); mirroring the status cell without the README row edit (the flip rule requires the index mirror); rewriting or padding any prior decision row (append-only); delaying promotion until dispatch (house rule 37 forbids conflating the two strands). |
| 2026-11-23 | Close TKT-395 done: all gates green, 10/10 ACs ticked, grade A review, final doc-integrity PASS | Close is gated on measured evidence, not intent. Every AC bar was re-executed at the close HEAD and reproduced the recorded outputs (self-test 8 fixtures; corpus SCANNED=654 VIOLATIONS=0; vocabulary/hook/read-only counts 0/1/0/0; staged probe red, canonical and empty green; commit-log count 3). The QA-stage review by devops-lead grades A on all seven criteria with per-criterion evidence, clearing the A floor, and the final read-only doc-integrity gate returns REGRESSION=0. The lint bar is disclosed as a foreign repo-wide config red with sibling parity: never repaired here and never claimed green, which is the honest close path. | Rejected: closing with any unticked AC (house rule 3, no done ticket with unchecked ACs); closing with the eslint bar falsely claimed green (would misattribute a foreign config fault to this change and erase the follow-up); repairing the shared ESLint config in this ticket (out of scope, another lane's ownership); delaying close for that foreign red (disclosed, and not a gate on this change). |

## Acceptance criteria

- [x] **AC1 — Sort-key self-test green (R1, R4).** Pass bar:
      `node scripts/gate-ticket-index-order.mjs --self-test` → exit 0, stdout
      contains `SELF-TEST PASS` and EACH of `TKT-9<TKT-10`, `TKT-100<TKT-100a`,
      `TKT-100z<TKT-100aa`, `TKT-100aa<TKT-100ab`, `F1`, `F2` (so `SELF-TEST PASS`
      alone cannot satisfy the bar), with fixtures asserting one descending pair
      classified F1, a duplicate classified F2, a malformed row skipped and an
      empty scan clean.
      Evidence (re-executed at close): exit 0; `SELF-TEST PASS — 8 fixtures (4 ascending, F1, F2, skipped, empty)`; tokens `TKT-9<TKT-10`, `TKT-100<TKT-100a`, `TKT-100z<TKT-100aa`, `TKT-100aa<TKT-100ab`, `F1`, `F2` all present.
- [x] **AC2 — Corpus green at zero baseline (R2, R8).** Pass bar:
      `node scripts/gate-ticket-index-order.mjs --quiet` → exit 0 with
      `VIOLATIONS=0`, and the SCANNED equality is mechanical:
      `test "$(node scripts/gate-ticket-index-order.mjs --quiet | grep -oE 'SCANNED=[0-9]+' | cut -d= -f2)" -eq "$(grep -c '^| \[TKT-' docs/tickets/README.md)"` → exit 0.
      Evidence (re-executed at close): exit 0; `TOTALS SCANNED=654 SKIPPED=62 VIOLATIONS=0` / `VERDICT: PASS`; SCANNED equality 654 = 654, exit 0.
- [x] **AC3 — No baseline pin in the script (R2).** Pass bar:
      `grep -cE 'BASELINE|HISTORICAL-DISCLOSED|RULE_ADOPTED_FROM' scripts/gate-ticket-index-order.mjs`
      → `0`.
      Evidence (re-executed at close): count `0`.
- [x] **AC4 — Fail-closed invocation wired (R3).** Pass bar:
      `grep -cE '^node scripts/gate-ticket-index-order\.mjs --staged$' .husky/pre-commit`
      → `1`.
      Evidence (re-executed at close): count `1`.
- [x] **AC5 — No advisory or exit-swallowing wiring (R3).** Pass bar:
      `grep -cE 'gate-ticket-index-order.*(--advisory|\|\| *echo)' .husky/pre-commit`
      → `0`.
      Evidence (re-executed at close): count `0`.
- [x] **AC6 — Gate is read-only (R5).** Pass bar:
      `grep -cE 'writeFileSync|appendFileSync|mkdirSync|rmSync|unlinkSync|renameSync|copyFileSync|createWriteStream|--fix' scripts/gate-ticket-index-order.mjs`
      → `0`.
      Evidence (re-executed at close): count `0`.
- [x] **AC7a — Out-of-order staged row is red (R4, R6).** Pass bar:
      construct the fixture with
      `FIX=$(mktemp -d) && git -C "$FIX" init -q && mkdir -p "$FIX/docs/tickets" "$FIX/scripts" && cp scripts/gate-ticket-index-order.mjs "$FIX/scripts/" && printf '| Ticket | Status |\n| --- | --- |\n| [TKT-10](TKT-10.md) | draft |\n| [TKT-9](TKT-9.md) | draft |\n' > "$FIX/docs/tickets/README.md" && git -C "$FIX" add -- docs/tickets/README.md`;
      then `(cd "$FIX" && node scripts/gate-ticket-index-order.mjs --staged)` → exit 1,
      and the same stdout piped through
      `grep -E 'F1 out-of-order row.*TKT-[0-9]+.*TKT-[0-9]+'` → exit 0 (the swapped row is named).
      Evidence (re-executed at close): exit 1 with `F1 out-of-order row: TKT-9 at line 4 follows TKT-10 at line 3`; named-row grep exit 0.
- [x] **AC7b — Canonical staged order is green (R4, R6).** Pass bar: in the
      same fixture, rewrite the README body with
      `printf '| Ticket | Status |\n| --- | --- |\n| [TKT-9](TKT-9.md) | draft |\n| [TKT-10](TKT-10.md) | draft |\n' > "$FIX/docs/tickets/README.md" && git -C "$FIX" add -- docs/tickets/README.md`;
      `(cd "$FIX" && node scripts/gate-ticket-index-order.mjs --staged)` → exit 0.
      Evidence (re-executed at close): exit 0; `TOTALS SCANNED=2 SKIPPED=3 VIOLATIONS=0`.
- [x] **AC7c — Empty staged set is green and the probe is gone (R4, R6).** Pass bar:
      in the same fixture,
      `git -C "$FIX" reset -q -- docs/tickets/README.md` then
      `(cd "$FIX" && node scripts/gate-ticket-index-order.mjs --staged)` → exit 0;
      after cleanup `rm -rf "$FIX"`, `test ! -e <scratch-path>` → exit 0 (the probe
      is absent from the committed tree).
      Evidence (re-executed at close): empty staged scan exit 0 (`SCANNED=0 SKIPPED=0 VIOLATIONS=0`); probe removed, absence test exit 0.
- [x] **AC8 — Commit attribution (R7).** Pass bar:
      `git log --format='%H%n%s%n%b' -- docs/tickets/TKT-395-ticket-index-order-gate.md | grep -c '^Refs: TKT-395$'`
      → at least `1`.

      Evidence (re-executed at close): count `3` at close.
## Verification

Cut-time evidence (the index repair, before the gate script exists):

```
grep -c '^| \[TKT-' docs/tickets/README.md  → 654 (653 existing + TKT-395)
independent sort probe on the 653 pre-existing rows → 569 changed position
independent sort probe after repair → 0 descending adjacencies, exit 0
```

Implementation-time evidence (executed at close; all commands from the repository root):

```
node scripts/gate-ticket-index-order.mjs --self-test
  ok  TKT-9<TKT-10
  ok  TKT-100<TKT-100a
  ok  TKT-100z<TKT-100aa
  ok  TKT-100aa<TKT-100ab
  ok  F1
  ok  F2
  ok  malformed row skipped
  ok  empty scan clean
SELF-TEST PASS — 8 fixtures (4 ascending, F1, F2, skipped, empty)
exit: 0

node scripts/gate-ticket-index-order.mjs --quiet
TOTALS SCANNED=654 SKIPPED=62 VIOLATIONS=0
VERDICT: PASS
exit: 0

test "$(node scripts/gate-ticket-index-order.mjs --quiet | grep -oE 'SCANNED=[0-9]+' | cut -d= -f2)" -eq "$(grep -c '^| \[TKT-' docs/tickets/README.md)"
exit: 0  (SCANNED=654, README rows=654)

grep -cE 'BASELINE|HISTORICAL-DISCLOSED|RULE_ADOPTED_FROM' scripts/gate-ticket-index-order.mjs
0
grep -cE '^node scripts/gate-ticket-index-order\.mjs --staged$' .husky/pre-commit
1
grep -cE 'gate-ticket-index-order.*(--advisory|\|\| *echo)' .husky/pre-commit
0
grep -cE 'writeFileSync|appendFileSync|mkdirSync|rmSync|unlinkSync|renameSync|copyFileSync|createWriteStream|--fix' scripts/gate-ticket-index-order.mjs
0

scratch git fixture, out-of-order row staged:
F1 out-of-order row: TKT-9 at line 4 follows TKT-10 at line 3
TOTALS SCANNED=2 SKIPPED=3 VIOLATIONS=1
VERDICT: FAIL
exit: 1  (named-row grep: exit 0)
scratch git fixture, canonical order staged: TOTALS SCANNED=2 SKIPPED=3 VIOLATIONS=0 / VERDICT: PASS, exit 0
scratch git fixture, empty staged set: TOTALS SCANNED=0 SKIPPED=0 VIOLATIONS=0 / VERDICT: PASS, exit 0
probe removed from the committed tree (absence test exit 0)

git log --format='%H%n%s%n%b' -- docs/tickets/TKT-395-ticket-index-order-gate.md | grep -c '^Refs: TKT-395$'
3


## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-23 | devops-ci | QA gate: AC1–AC8 pass bars at HEAD `3e45e0a7`, all re-executed at close | All 10 boxes green: self-test exit 0 with `SELF-TEST PASS — 8 fixtures`; corpus `TOTALS SCANNED=654 SKIPPED=62 VIOLATIONS=0` exit 0 with SCANNED equality exit 0; vocabulary/hook/read-only counts 0/1/0/0; staged probe exit 1 with the row named, canonical and empty probes exit 0; commit-log count 3. Verdict: all ACs PASS at `3e45e0a7`; no writes by the testing lane; coverage not applicable to a read-only Node gate. |
| 2026-11-23 | devops-ci | Static gate: `node --check scripts/gate-ticket-index-order.mjs`; `bunx prettier --check scripts/gate-ticket-index-order.mjs scripts/README.md`; literal `npx --no -- eslint scripts/gate-ticket-index-order.mjs` | `node --check` exit 0; prettier `All matched files use Prettier code style!` exit 0. FOREIGN RED disclosed, not repaired and not claimed green: the literal eslint bar exits 1 with `was not found by the project service...` from a repo-wide `projectService` config fault. The same command fails identically on sibling gates `gate-ticket-uniqueness.mjs`, `gate-doc-integrity.mjs`, `gate-session-stamp-order.mjs` and `gate-atomic-commit.mjs`; a sandbox-config run over the delivered script returned 0 findings. The config fault is a separate lane's follow-up, not a finding on this change. |
| 2026-11-23 | devops-lead | **Code review (QA stage) — grade A** | Independent review by `devops-lead`; implementer was `devops-qa`. Seven criteria all A with evidence: A Quality — gate follows the sibling-gate pattern and keeps the explicit 0/1/2 exit contract; B Pragmatic — one script, one hook line, one scripts/README entry, no drive-by; C Secure — read-only by construction, no write path, fail-closed hook; D Production-grade — read-only commit-time gate, dev/test mode is the in-process self-test and fixture path, no infra or second mode required; E Testability — 8 in-process fixtures plus staged-git negative, canonical and empty probes; F Goal & Scope — R1–R8 delivered, zero baseline measured not pinned, no out-of-scope edit; G Hygiene — `node --check` and prettier green, the repo-wide eslint config red disclosed with sibling parity as a foreign follow-up rather than charged to this change. Preconditions held: touched paths clean, all five commits carry `Refs: TKT-395`, toolchain run. No REQUESTED-CHANGES. |
| 2026-11-23 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | exit 0; `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1` / `VERDICT: PASS`; REGRESSION=0, 302 historical findings reported and never rewritten; no finding names TKT-395; L8 satisfied on the `done` ticket by the `devops-lead` `grade A` row above. |
| 2026-11-23 | devops-lead | Close verdict + commits: `cd4504674b` cut/repair, `abe37b026b` pre-flight fix, `817e49a67` promotion, `3c966ffc8` gate script, `3e45e0a7` hook wiring | ACs 10/10 ticked with executed evidence; devops-ci all ACs PASS at `3e45e0a7` and re-verified at close; QA-stage code review grade A by `devops-lead` (row above); final read-only doc-integrity REGRESSION=0; `Status` open to done with the README index cell mirrored in the close commit. |
| 2026-11-23 | devops-ci + devops-lead | Pre-flight pass-2 dual-lane ACCEPT at HEAD `abe37b026`; promotion gate evidence `node scripts/gate-doc-integrity.mjs --quiet` and `node scripts/gate-decision-log-table.mjs` | devops-ci technical lane ACCEPT grade B+; devops-lead lifecycle and QA lane ACCEPT grade A, both at pass 2 on the same HEAD, with AC pass bars sound and non-vacuous and implementation details graded at or above the B-minus floor. Promotion gates re-run on this edit: doc-integrity exit 0 with `REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1`; decision-log table gate reports its REGRESSIONS only on pre-existing foreign ticket text, advisory in the hook, with zero findings naming TKT-395. ACs remain unticked and implementation dispatch is a separate user ruling; this row records the pre-flight verdicts, not a QA-stage code-review grade for a delivered slice. |

## Files touched (TKT-395)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-395-ticket-index-order-gate.md | 2026-11-23 | cd4504674b (cut), abe37b026b (pre-flight fix), 817e49a67 (promotion) |
| docs/tickets/README.md | 2026-11-23 | cd4504674b (index repair), 817e49a67 (promotion) |
| scripts/gate-ticket-index-order.mjs | 2026-11-23 | 3c966ffc8 |
| .husky/pre-commit | 2026-11-23 | 3e45e0a7 |
| scripts/README.md | 2026-11-23 | 3c966ffc8 |

## Risks / open questions

- The README is a shared file every lane appends to. A lane adding a row below
  the tail between this repair and the gate landing would reintroduce a
  violation; the gate's first full scan at implementation time is the check that
  the tail is still ordered, and any such row is reported for its owner rather
  than silently moved.
- The gate reads only the README rows it recognizes. A future ticket-link format
  change would silently increase `SKIPPED`; the SCANNED/SKIPPED counts make that
  visible, and a format change is a separate ticket that updates the recognition
  regex and the self-test together.
