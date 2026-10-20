<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Corpus sweep: ripgrep close bars whose alternation is written `\|` — three unfalsifiable bars on closed tickets, plus a guard

- **Type:** bugfix
- **Priority:** P7
- **Tags:** process, docs, devops
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending); pre-flight reviewer (technical lane): (pending); pre-flight reviewer (lifecycle lane): (pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`

## Goal

Every `rg` close bar in `docs/tickets/*.md` whose author meant an **alternation** is written so that ripgrep reads it as an alternation. The three bars that today are written with an escaped pipe — and are therefore unfalsifiable (they can only ever be green) — are corrected in the three tickets that own them, each correction recorded in that ticket's own dated decision log, and a read-only guard lands that classifies every `rg` pattern containing an escaped pipe in the ticket corpus as alternation-intent or literal-pipe-intent, so the class cannot recur silently.

## Background / context

**The defect class.** A close bar whose ripgrep pattern is written `A\|B` LOOKS like an alternation and is not one. **In ripgrep (Rust regex) `\|` matches a LITERAL pipe character; in GNU grep's BRE `\|` IS the alternation operator.** The escape is therefore correct for `grep` and wrong for `rg` — and wrong only where the author wanted an alternation rather than a literal pipe. Measured on a scratch file containing `alpha`, `beta` and `alpha|beta` (2026-10-21, this ticket's cut):

```
$ rg -n 'alpha\|beta' f.txt     →  3:alpha|beta          ← only the line with a real pipe
$ rg -n 'alpha|beta'  f.txt     →  1:alpha 2:beta 3:alpha|beta
$ grep -n 'alpha\|beta' f.txt   →  1:alpha 2:beta 3:alpha|beta    ← grep: \| IS alternation
```

**Where it came from.** The [TKT-106z](TKT-106z-adr018b-p-side-embedding-service.md) promotion pre-flight **pass 6** found this class in TKT-106z itself: five close bars (AC2's Conditions 1–3, AC9, AC11) carried it. **AC2 — the bar certifying that the P→G direction is gone — reported GREEN on a tree where `SemanticRetrievalProxy`, `core_grpc_url` and `CORE_GRPC_URL` were all still present**, and AC11 (P's own guard against minting Core tenant assertions because HS256 is symmetric) had zero discriminating power corpus-wide. TKT-106z's F75 corrected its own five and recorded the family-wide instance in its **`## Risks`** bullet **F79** — naming five other tickets, giving each a named owner, and stating the distinction that separates the defect from the correct form. **TKT-286 is the sweep F79 asks for.** F79 named the **PM lane** as the owner of the corpus-wide sweep (PM owns ticket content and `docs/tickets/README.md`) and each ticket's own lane as the owner of its own instance.

**The corpus census (measured 2026-10-21, this cut).** Every backticked command in every `docs/tickets/*.md`, on non-table lines, was scanned. The contract is fixed in `## Implementation details` and the counts below are its output. **The counts are of the corpus as it stood BEFORE this ticket was added** — this ticket's own file adds exactly one candidate, its own AC4 control bar, which the `TKT-286-control` marker makes `EXEMPT`, and it adds six `grep` spans (the guard only REPORTS the `grep` count, never asserts it):

| class | count | verdict |
| ----- | ----- | ------ |
| `rg` spans containing an escaped pipe | **48** | — |
| …wants a **literal** pipe (the `^\| …` family — a table row's leading pipe) | **43** | **CORRECT — do not touch.** TKT-205 (8), TKT-206a (1), TKT-207a (28), TKT-207c (2), TKT-207d (2), TKT-248d (1), and TKT-106z's own F79 example (1) |
| …wants an **alternation** | **3** | **DEFECTIVE — this ticket's work** |
| …is not a live bar (a quotation of an already-fixed cell, or a transcript of a past run) | **2** | leave alone — see below |
| `grep` spans containing an escaped pipe | **83** | **ALL CORRECT** — GNU grep's BRE treats `\|` as alternation. Correcting these would BREAK them. |

**The three defective bars — all `rg`, all on CLOSED tickets, all with ticked ACs:**

1. **`docs/tickets/TKT-106y-adr018b-g-side-reorder.md:137`** — AC8 Condition 1 (ticked; the ticket is `done`). Its pass-bar command, as written:

   ```
   rg -n "req\.GetModelVersion\(\)\|request\.GetModelVersion\(\)" apps/core/internal/server/pipeline_wiring.go
   ```

   The AC expects **exit 1** (the forbidden construct absent). Escaped form: **exit 1, 0 hits** — the bar is green on a tree where the construct is absent, and it would ALSO be green on a tree where the construct is present. Unescaped form: **exit 1, 0 hits** today, because `apps/core/internal/server/pipeline_wiring.go:404` carries only `resp.GetModelVersion()` — the **response's** accessor, which the AC *requires*. **The AC's conclusion survives; the bar as written is unfalsifiable** — reintroducing `req.GetModelVersion()` or `request.GetModelVersion()` would not turn it red, because the escaped form is looking for a literal pipe. (The ticket's own AC8 text already discloses a related weakness — a third variable name would slip past even the corrected bar.)
2. **`docs/tickets/TKT-264-audit-verification-evidence-gate.md:100`** — AC1 (ticked; `done`). Its pass-bar command, as written:

   ```
   rg -n 'writeFileSync\|appendFileSync\|createWriteStream' scripts/gate-audit-placeholder.mjs
   ```

   The AC claims it "matches only the self-test fixture path". Escaped: **exit 1, 0 hits** — the bar shows nothing. Unescaped: **exit 0, 2 hits** — `scripts/gate-audit-placeholder.mjs:91` (`writeFileSync,` — the import the self-test writes through) and `:713` (`writeFileSync(join(dir, c.file), c.text, 'utf8')` — the fixture write). **The AC's conclusion survives; the bar as written shows nothing.**
3. **`docs/tickets/TKT-265-heading-one-per-line-gate.md:88`** — AC1 (ticked; `done`). Its pass-bar command, as written:

   ```
   rg -n 'checkHeadingLines\|id: .H1.' scripts/gate-doc-integrity.mjs
   ```

   The AC claims it "shows the definition, the call site and the table row". **0 hits in either form** — and `checkHeadingLines` **no longer exists anywhere in the repo** (`rg -ln "checkHeadingLines" scripts/ apps/` → no output; `rg -n "checkHeadingLines" scripts/gate-doc-integrity.mjs` → no output). The gate now declares **13 checks** (S1–S3, D1–D3, L1–L7) and has **no `H1` row**; the check TKT-265 landed is GONE. **This instance is additionally a STALE-SYMBOL finding**: the bar's target moved. **Correcting the escape alone will not make it fire**, so this instance needs the live symbol re-identified or the bar recorded as superseded.

**The two non-bar occurrences (NOT defects, and NOT to be touched):**

- `docs/tickets/artifact-TKT-106u-authz-inventory.md:28` — the escaped pipe is inside a backticked **quotation of a cell the security reviewer already fixed on 2026-10-20**; the paragraph states the fix (the cell now names the two commands separately: `rg -n "CanActivate" apps/gateway/src` and `rg -n "UseGuards" apps/gateway/src`). It is prose about a resolved event, not a live bar.
- `docs/tickets/TKT-125u-own-data-leg-ceremony.md:125` — the escaped span is a **transcript of a past run** in the `## Verification` section. The ticket's **live** AC8 bar (at `:105`) is `rg -n 'ownDataKek|own_data_kek' …` — **unescaped and correct**. The ticket's other escaped spans use `grep`, which is correct.

**Parent ticket: none.** This is a standalone corpus sweep. It is **not** part of the ADR-018b family and has no parent; it discharges the sweep obligation that TKT-106z's F79 recorded, and TKT-106z remains `done` and unedited.

**No live infrastructure is required.** No database, no cluster, no ports, no credentials, no running service. The whole ticket is text plus one Node script.

## Scope

- In scope:
  - **The three defective bars, and only the three**, corrected in the three tickets that own them:
    - `docs/tickets/TKT-106y-adr018b-g-side-reorder.md` — AC8 Condition 1's pass-bar command: the escaped pipe is removed so the pattern is a real alternation. The AC's **claim, conclusion, expected exit code and tick state are NOT changed.**
    - `docs/tickets/TKT-264-audit-verification-evidence-gate.md` — AC1's pass-bar command: same one-token correction. The AC's claim, conclusion, expected exit code and tick state are NOT changed.
    - `docs/tickets/TKT-265-heading-one-per-line-gate.md` — AC1's pass-bar command: the escaped pipe is removed **and** the stale target is disposed of per `## Implementation details` (Disposition A or B). The AC's claim and tick state are NOT rewritten; where the claim is false of the tree, the dated decision-log row DISCLOSES that, and the disclosure is not erased.
  - **A dated, appended decision-log row in each of the three owning tickets** recording the correction, the re-measured conclusion and the named disposition. Append-only: a closed ticket's ticked AC, its existing decision-log rows and its `## Risks` bullets are never rewritten; the new row supersedes by name.
  - **A read-only guard** at `scripts/gate-rg-escaped-alternation.mjs` that scans `docs/tickets/**/*.md`, classifies every `rg` pattern containing an escaped pipe as alternation-intent, literal-pipe-intent or non-bar, and holds the 43-instance `^\|` literal-pipe family as known-correct **by rule**, so a future sweep cannot break the working bars.
  - **The guard's own positive/negative controls** (its `--self-test`, and the two `--root` fixtures named in `## Implementation details`).
  - **The pre-commit wiring** for the guard, in `.husky/pre-commit`, in the mode recorded in `## Implementation details`.
- Out of scope / non-goals:
  - **The 83 `grep` bars.** GNU grep's BRE treats `\|` as the alternation operator; those bars are CORRECT and "correcting" them would BREAK them. The guard classifies every `grep` candidate as known-correct and never flags one.
  - **The 43 `^\|` literal-pipe bars** in TKT-205, TKT-206a, TKT-207a, TKT-207c, TKT-207d, TKT-248d and TKT-106z. They are correct, and they are the guard's known-correct baseline.
  - **The two non-bar occurrences** (`artifact-TKT-106u-authz-inventory.md:28`, `TKT-125u-own-data-leg-ceremony.md:125`). They are a resolved quotation and a past-run transcript respectively; neither is a live bar, and an append-only record is not edited to make a scan tidy.
  - **Changing any AC's conclusion.** Only the bars change, and only where the corrected bar supports the same conclusion. Where it cannot — TKT-265 — the discrepancy is disclosed in a dated row, not silently rewritten.
  - **Rewriting a closed ticket's ticked AC claim, its existing decision-log rows, or its `## Risks` bullets.** The TKT-106z F79 bullet and every pre-existing row stand as they were written.
  - **Any other index row.** `docs/tickets/README.md` gains exactly one row (this ticket's) and no other cell of any other row changes.
  - **Any file under `apps/**`.** This ticket changes no product code, no Go module, no proto, no schema.

### Scope boundaries — the interfaces this ticket consumes

| interface | boundary |
| --------- | -------- |
| `docs/tickets/TKT-106y-adr018b-g-side-reorder.md` | **This ticket owns exactly one line of it** — AC8 Condition 1's pass-bar command — plus one appended decision-log row. Everything else in that file (its other ACs, its `## Verification` block, its `## Audit` table, its `## Files touched` table, its `## Risks` bullets) belongs to the TKT-106y lane and is **not** this ticket's to touch. |
| `docs/tickets/TKT-264-audit-verification-evidence-gate.md` | Same shape: **one pass-bar command plus one appended decision-log row**; nothing else. |
| `docs/tickets/TKT-265-heading-one-per-line-gate.md` | Same shape: **one pass-bar command plus one appended decision-log row**; nothing else. |
| `scripts/gate-rg-escaped-alternation.mjs` | **Entirely this ticket's.** New file; the guard's own contract is in `## Implementation details`. |
| `.husky/pre-commit` | **This ticket owns exactly one added block** (the guard's invocation, in the recorded mode). Every other hook in that file — `gate-atomic-commit.mjs`, the three session-stamp gates, `gate-ticket-uniqueness.mjs`, `gate-done-ac-ticked.mjs`, `gate-audit-placeholder.mjs`, `gate-ticket-scope-clarity.mjs`, `gate-decision-log-table.mjs`, `gate-session-stamp-format.mjs`, `gate-onboarding-frozen.mjs`, `gate-path-leak.mjs` — is owned by the gate that introduced it and is **not** this ticket's to touch. |
| `docs/tickets/README.md` | **One added row** (this ticket's). The PM owns the index; no other row's cells are touched. |
| `docs/sessions/2026-10-21.md` | **One appended section** (this cut, then the implementing lane's). Never a rewrite, never a reorder. |

## Implementation details

The details this ticket **commits to** — the exact command strings, the exact row shapes, the exact guard contract — are fixed here. A detail not fixed here is a detail free to drift, and the pre-flight's technical lane grades this section on whether an implementer can land it without inventing a contract decision.

### 1. The three corrections — before and after, verbatim

**TKT-106y — `docs/tickets/TKT-106y-adr018b-g-side-reorder.md`, AC8 Condition 1's pass bar.**

- BEFORE:

  ```
  rg -n "req\.GetModelVersion\(\)\|request\.GetModelVersion\(\)" apps/core/internal/server/pipeline_wiring.go
  ```

- AFTER:

  ```
  rg -n "req\.GetModelVersion\(\)|request\.GetModelVersion\(\)" apps/core/internal/server/pipeline_wiring.go
  ```

The one-character change is the removal of the two backslashes. **The expected exit code stated in the AC (`exit 1`) is NOT changed**, and the AC's evidence paragraph (which already carries the unescaped form) is NOT changed. The AC's own disclosure about a third variable name slipping past the bar is NOT changed.

**TKT-264 — `docs/tickets/TKT-264-audit-verification-evidence-gate.md`, AC1's pass bar.**

- BEFORE:

  ```
  rg -n 'writeFileSync\|appendFileSync\|createWriteStream' scripts/gate-audit-placeholder.mjs
  ```

- AFTER:

  ```
  rg -n 'writeFileSync|appendFileSync|createWriteStream' scripts/gate-audit-placeholder.mjs
  ```

Same one-character-class change. The AC's prose ("matches only the self-test fixture path"), its `node scripts/gate-audit-placeholder.mjs --help` half and its tick state are NOT changed.

**TKT-265 — `docs/tickets/TKT-265-heading-one-per-line-gate.md`, AC1's pass bar — TWO defects, and the escape is the smaller one.**

The named target no longer exists. **Measured 2026-10-21:** `checkHeadingLines` appears in NO file under `scripts/` or `apps/`; `scripts/gate-doc-integrity.mjs` declares 13 checks (S1–S3, D1–D3, L1–L7) and has no `H1` row; a glued-heading fixture line IS still caught, but by **S1 `session-heading-conformance`** (fixture-measured: `[S1] … non-canonical separator between stamp and topic`), not by an `[H1]` finding. The lane takes exactly ONE of these two dispositions, and records which in the dated decision-log row:

- **Disposition A — RE-ANCHORED.** The pass bar is replaced by a command that names a **live** symbol in `scripts/gate-doc-integrity.mjs` and carries a stated expected exit code. The lane's choice of symbol is a measured fact, not a preference: it must be a symbol that EXISTS in the file today (verify with a read-only probe before writing it) and whose behaviour the AC's claim describes. **If the lane cannot name a live symbol whose behaviour matches the AC's claim, Disposition A is unavailable and Disposition B is mandatory.**
- **Disposition B — SUPERSEDED.** The pass bar is replaced by an explicit supersession marker that carries the literal token `TKT-286-SUPERSEDED` and names the re-measured fact (the `H1` check is gone; the gate declares 13 checks; the glued-heading case is caught by S1). The AC's claim is NOT rewritten; the marker records that the bar it replaced no longer had a target.

**The token `TKT-286-SUPERSEDED` (Disposition B) or `TKT-286-RE-ANCHORED` (Disposition A) MUST appear in the AC1 block itself, at the position the old command occupied**, and in the dated decision-log row. Whatever disposition is taken, the escaped pipe is gone from the AC1 block.

### 2. The dated decision-log row — shape, position, tokens

Each of the three owning tickets gets **exactly one** appended row in its existing `## Decision log` table:

- **Position:** appended at the END of the table, after the last existing row. No existing row is edited, reordered, reworded or removed. The table's header and separator are unchanged.
- **Cell count:** the table's own header cell count. **All three tables are 4 cells** (`Date | Decision | Reasoning | Alternatives rejected (and why)`) — measured 2026-10-21. The new row therefore has **exactly 4 cells**. The repo's `scripts/gate-decision-log-table.mjs` is escape-aware and fail-closed on a cell-count mismatch, so a 5-cell row is a REGRESSION.
- **Date cell:** the calendar date on which the row lands, in `YYYY-MM-DD` form. **The row is dated when it is written, never backdated.**
- **Row order:** the `D3` check asserts decision rows are in non-decreasing date order, and the last row of each of the three tables is dated 2026-10-12 (TKT-264, TKT-265) or 2026-10-20 (TKT-106y) — measured 2026-10-21. A row dated on or after those dates, appended last, keeps the order.
- **Mandatory tokens:** the row's **Decision** cell carries the literal token `TKT-286`. For TKT-265 the row additionally carries `TKT-286-SUPERSEDED` or `TKT-286-RE-ANCHORED` per the disposition taken. The **Reasoning** cell states the re-measured conclusion (the corrected command's exit code and hit count) and the positive-control result that proves the corrected bar is non-vacuous. The **Alternatives rejected** cell records at least: (a) editing the AC's claim or conclusion — rejected, because the AC's conclusion does not change and a closed ticket's ticked AC claim is not rewritten; (b) leaving the bar as written — rejected, because the bar is unfalsifiable; (c) for TKT-265, Disposition A when no live symbol matches — rejected, because a bar naming a symbol that does not exist is a bar that can never fire.

### 3. The guard — `scripts/gate-rg-escaped-alternation.mjs`

**Path:** `scripts/gate-rg-escaped-alternation.mjs`. Node ESM, shebang `#!/usr/bin/env node`, like every other gate in `scripts/`.

**Read-only by construction.** No `--fix` flag, no in-place repair path, and no write call anywhere except inside `selfTest()`, which writes throwaway fixtures under the OS temp dir and removes them (the `scripts/gate-audit-placeholder.mjs` precedent). **A gate that edits the record it audits is worse than no gate.**

**CLI surface:**

| invocation | behaviour | exit |
| ---------- | --------- | ---- |
| `node scripts/gate-rg-escaped-alternation.mjs --help` | prints the usage and the classification rules | 0 |
| `node scripts/gate-rg-escaped-alternation.mjs --self-test` | runs the four-case self-test; prints `self-test VERDICT: PASS` | 0 on pass, 1 on fail |
| `node scripts/gate-rg-escaped-alternation.mjs` | scans the corpus and reports | 0 when there is no unpinned alternation-intent instance, 1 when there is, 2 on a usage error or an unreadable corpus |
| `node scripts/gate-rg-escaped-alternation.mjs --quiet` | same scan, summary only | same as above |
| `node scripts/gate-rg-escaped-alternation.mjs --root DIR` | scans `DIR/docs/tickets/**/*.md` instead of the repo's own | same as above |

**Scan scope and extraction — FIXED, so the counts are reproducible:**

1. Scope: every `*.md` file under `docs/tickets/` **recursively**, including `docs/tickets/README.md`. Under `--root DIR`, the scope is `DIR/docs/tickets/**/*.md`.
2. A line whose first non-space character is `|` is **skipped** (a Markdown table row). A line whose first non-space characters are `<!--` is **skipped** (an HTML comment). **Every other line is scanned**, including lines inside fenced code blocks — a close bar can live in a fenced transcript.
3. Within a scanned line, **inline code spans** are extracted with the single-backtick rule: a span is the text between a pair of backticks on the same line, with no backtick inside it. A line with an odd number of backticks yields the spans up to the last complete pair.
4. A span is a **`rg` candidate** iff it contains the word `rg` (word-bounded) **and** contains the two-character sequence `\|`. A span is a **`grep` candidate** iff it contains the word `grep` (word-bounded) **and** contains `\|`. A span matching neither is ignored.
5. **Every `grep` candidate is known-correct by rule** — GNU grep's BRE reads `\|` as the alternation operator — and is reported as `GREP-BRE-OK`. It is NEVER a finding and NEVER contributes to a defect count. *(Measured 2026-10-21 under this contract: 83 `grep` candidates. The count is reported, not asserted — this ticket's own bars add `grep` spans and move it.)*

**Classification of an `rg` candidate — in this order, first match wins:**

1. **`EXEMPT`** — the span's own text carries the literal token `TKT-286-control`. This is the single, greppable escape hatch, and it exists for exactly one purpose: **this ticket's own AC positive control must run the pre-fix escaped form to prove it had no power, and that command must not read as a new defect in this ticket's own file.** Exempt spans are reported separately and are excluded from every other class's count, so they never move a reported count. *(Measured 2026-10-21: 1 instance — this ticket's own AC4 bar.)*
2. **`LITERAL-PIPE-INTENT`** — the span's text contains the three-character sequence `^\|`. **Known-correct by rule, NOT by pinning**: such a bar legitimately matches a literal pipe (a table row's leading pipe), so it is never a finding wherever it appears, including in a synthetic fixture. *(Measured 2026-10-21: 43 instances — TKT-205 (8), TKT-206a (1), TKT-207a (28), TKT-207c (2), TKT-207d (2), TKT-248d (1), TKT-106z (1). All 43 were inspected: every one is a table-row match.)*
3. **`NON-BAR`** — the span is **not inside a `## Acceptance criteria` section** of its file. A span in a `## Verification` transcript, a `## Background` paragraph or a `## Risks` bullet is not a close bar. *(Measured 2026-10-21: 2 instances — `docs/tickets/artifact-TKT-106u-authz-inventory.md:28` and `docs/tickets/TKT-125u-own-data-leg-ceremony.md:125`.)*
4. **`ALTERNATION-INTENT`** — everything else. **This is the defect class.** *(Measured 2026-10-21: 3 instances — TKT-106y:137, TKT-264:100, TKT-265:88 — all three of which this ticket corrects.)*

**Output.** One line per candidate, each carrying its class token, so a reviewer can grep the class: `LITERAL-PIPE-INTENT`, `NON-BAR`, `GREP-BRE-OK`, `ALTERNATION-INTENT`, `EXEMPT`. The summary (also printed under `--quiet`) reports, at minimum: the candidate count per class, and the **finding count** — the number of `ALTERNATION-INTENT` candidates that are not `EXEMPT`. **The finding count is the number that drives the exit code.**

**The baseline is a RULE, not a pinning table** — and that is the design decision that makes this guard safe. The 43 `^\|` instances and the 2 non-bar instances are known-correct **by shape and by section**, not by a hand-maintained list of file names, so a lane that edits an unrelated ticket cannot turn the guard red by accident, and a lane cannot add a defect by adding a line to a pinned file. **The only thing the guard flags is a NEW alternation-intent bar** — which is the entire point.

### 4. The guard's controls

**The self-test** (`--self-test`) creates four fixtures under a temp dir and asserts each outcome, failing closed:

| # | fixture content | expected classification | expected finding? |
| - | --------------- | ------------------------ | ----------------- |
| 1 | a backticked `rg -n 'alpha\|beta' f.txt` | `ALTERNATION-INTENT` | **YES** — a finding |
| 2 | a backticked `rg -n '^\| 2026-10-21 \|' f.md` | `LITERAL-PIPE-INTENT` | no |
| 3 | a backticked `grep -n 'alpha\|beta' f.txt` | `GREP-BRE-OK` | no |
| 4 | a backticked `rg -n 'alpha\|beta' f.txt` with the **unescaped** alternation | not a candidate | no |

Case 4 is the thesis in one line: the **unescaped** form is not a candidate at all, because there is nothing to flag — it is a correct alternation.

**The two `--root` fixtures** the acceptance criteria run against, with their content fixed here so any reviewer can reproduce them. `<TMP>` is a directory the lane creates with `mktemp -d`. Each fixture is ONE non-table line. **The backtick around the command is written `<BT>` below, and `<BT>` stands for exactly one backtick** — a literal backtick in this ticket's own file would be extracted as an inline code span and counted as a guard candidate, which would move the very counts AC20 asserts. The byte-exact creation command (which produces the backtick through `printf`'s `\x60` escape) is in AC16–AC19.

- **Fixture A (the positive control)** — `<TMP>/docs/tickets/TKT-900-tkt286-guard-fixture.md`:

  ```
  - [x] **AC1** — the bar. Pass bar: <BT>rg -n 'alpha\|beta' f.txt<BT>
  ```

- **Fixture B (the negative control)** — `<TMP>/docs/tickets/TKT-901-tkt286-guard-fixture.md`:

  ```
  - [x] **AC1** — the bar. Pass bar: <BT>rg -n '^\| 2026-10-21 \|' f.md<BT>
  ```

**Fixture B must NOT be flagged**, which is the property that proves the guard does not fire on the 43-instance literal-pipe family.

**Why the quotations in this ticket are in fenced blocks and not in inline code spans.** An inline code span that contains BOTH the `rg` token and an escaped pipe is exactly what the guard classifies — so quoting a defective bar inline in this ticket would make this ticket's own file carry new candidates, and the counts this ticket asserts would move with its own prose. **Every quotation of a defective bar in this ticket is therefore written in a fenced block**, where the extraction rule (which reads inline code spans) does not see it. The ONE exception is AC4's own control command, which must be a runnable inline bar and therefore carries the `TKT-286-control` marker. This is stated here so an implementer does not "tidy" a fenced block into an inline span and silently move the counts AC20 asserts.

### 5. The pre-commit wiring — the mode is ADVISORY, and the reason is measured

The guard is wired into `.husky/pre-commit` in the **report-only (advisory)** mode:

```
node scripts/gate-rg-escaped-alternation.mjs || echo "[TKT-286 advisory] ripgrep escaped-alternation findings above — review before committing any docs/tickets edit."
```

**The mode is ADVISORY, and the reason is a measured property of this repo, not a preference.** The guard scans the **whole** `docs/tickets/` corpus, not the staged set — the same scope `scripts/gate-decision-log-table.mjs` already scans advisory, and for the same reason. In a shared working tree, a blocking whole-corpus gate would abort **other** lanes' commits for an edit those lanes did not make, which is the same cross-lane hazard the repo already accepted for `gate-decision-log-table.mjs`. A blocking wiring is therefore **not** justified here, and the choice is recorded rather than left implicit: **ADVISORY, with the whole-corpus-scan reason stated.** (The guard's own CLI still exits 1 on a finding, so a future blocking wiring is one line away once the corpus is stable enough for a whole-corpus block to be fair.)

**One added block, one place.** The wiring is added as a single block near the other `docs/tickets/`-scanning advisory gate's block. **No existing hook line is edited, reordered or removed.**

### 6. The commands this ticket does NOT touch, and why

- the ripgrep pattern `req\.GetModelVersion\(\)\|request\.GetModelVersion\(\)` **as a live bar anywhere** — the escaped form is the defect.
- the BRE pattern `…\|…` **anywhere** — correct in `grep`.
- the ripgrep pattern `^\| …` **anywhere** — correct: it matches a literal leading pipe.

## Plan

1. **Re-measure before editing.** Re-run the census under the contract in `## Implementation details` and confirm the three numbers: 43 `LITERAL-PIPE-INTENT`, 2 `NON-BAR`, 3 `ALTERNATION-INTENT` — and that the three `ALTERNATION-INTENT` instances are still TKT-106y:137, TKT-264:100, TKT-265:88. If the corpus has moved, re-derive the counts and record the new measurement in the ticket's `## Verification`; do not edit against a stale number.
2. **Correct TKT-106y.** Remove the two backslashes from AC8 Condition 1's pass-bar command; change nothing else in that file.
3. **Correct TKT-264.** Remove the two backslashes from AC1's pass-bar command; change nothing else in that file.
4. **Correct TKT-265.** Remove the two backslashes from AC1's pass-bar command AND take Disposition A or B per `## Implementation details`; change nothing else in that file. The disposition is decided by a **measured** read of `scripts/gate-doc-integrity.mjs` (does a live symbol matching the AC's claim exist?), not by preference.
5. **Append the three dated decision-log rows**, one per owning ticket, in the shape fixed in `## Implementation details` (4 cells, appended last, dated on the day, carrying the mandated tokens).
6. **Land the guard** at `scripts/gate-rg-escaped-alternation.mjs` with the contract, the classification order, the four-case self-test and the `--root` mode as fixed above.
7. **Wire the guard into `.husky/pre-commit`** in the advisory mode fixed above, as one added block, editing nothing else in that file.
8. **Run the guard's controls and paste the outputs** into this ticket's `## Verification`: the self-test verdict, the Fixture-A finding, the Fixture-B non-finding, and the corpus scan's summary.
9. **Run the whole gate set** and paste the outputs (see `## Acceptance criteria` for the exact list and expected values).
10. **QA gate** (owner: testing + QA agents): run this ticket's scoped suite — the guard's self-test, the two `--root` fixture runs, the corpus scan, and the repo's five gates — and record the results in `## Audit`. Grade the ticket's implementation-detail quality on the A+…F scale with **B− as the floor**, and record the grade with its per-criterion evidence.
11. **Lead close-out** (owner: team lead): verify 100% of the ACs are ticked, all commits are landed, and the QA rows plus the doc-integrity row are green; record the close verdict + the commit SHAs in `## Audit` and flip `Status` to `done` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-21 | **The number is `TKT-286`, and it is a STANDALONE sweep with no parent ticket.** | The `TKT-286` join-ticket family was cut on 2026-10-20, closed `superseded` and FREED the same day by user direction (folded under TKT-207 as children TKT-207i/j/k/l). `docs/tickets/README.md` carries the record and states expressly that "The numbering is free for other purposes". Verified before cutting: `ls docs/tickets/ \| grep TKT-286` → no output, and `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 386 ticket files, 277 unique numeric IDs, 0 duplicates`. The sweep is **not** a child of the ADR-018b family: TKT-106z is `done`, its F79 bullet asks for a corpus-wide sweep, and the sweep's subject is the whole ticket corpus — attaching it to a family ticket would misstate both the scope and the owner. | A child of TKT-106z (rejected: TKT-106z is `done`; a `done` parent does not own a new sweep, and the sweep's subject is the corpus, not the ADR-018b family); a child of TKT-207 (rejected: the freed number is explicitly released from that family); reusing `TKT-286` for the join-ticket family (rejected: the family is closed and its records are frozen in git history — a reused number would make two histories collide in every `git log --grep` and every "TKT-286" mention). |
| 2026-10-21 | **Priority `P7`, and the ticket's TYPE is `bugfix`.** | `P7` is the README's own band: "Reconciliation and hygiene sweeps — corpus-wide or docs reconciliation whose value is preventing future confusion rather than fixing a present error." This ticket prevents future confusion (three bars that read as proofs and prove nothing, plus the guard) rather than fixing a present runtime error — no product behaviour is wrong. The TYPE is `bugfix` rather than `docs` or `patch` because the deliverable corrects **defective verification bars** and adds a guard: the artefact is a corrected proof plus a detector, and calling it `docs` would read it as prose. | `P6` "Record correctness" (rejected: P6 is bookkeeping that keeps the trail trustworthy; the three bars are wrong as PROOFS, and a bar that can only ever be green is a defective verifier, not a bookkeeping slip); `P1`/`P2` (rejected: nothing is live-red — no product path returns a wrong answer and no data is at risk); `docs` (rejected: the deliverable is a corrected close bar plus a guard script, not a documentation change); `patch` (rejected: `patch` is used in this corpus for narrow single-file changes — this is a corpus sweep with a new script). |
| 2026-10-21 | **The three defective bars are corrected IN PLACE inside their owning tickets' ticked AC blocks, and the correction is a dated, APPENDED decision-log row — the AC's claim, conclusion, expected exit code and tick state are NOT rewritten.** | The bar **is** the defect, and the bar lives inside the ticked AC block: if the three bars are left as written, the corpus keeps three close bars that can never go red, and the guard's baseline would have to pin three known-defective instances as "known" — which is exactly the state this ticket exists to end. A one-token change to a command string, with the AC's claim and conclusion left standing and the change recorded in a dated appended row, is the smallest edit that removes the defect. The append-only discipline is preserved where it is load-bearing: the existing decision-log rows and the `## Risks` bullets are never rewritten, and the new row supersedes by name. | Editing the AC's claim or conclusion (rejected: the AC's conclusion is CORRECT in all three cases — the P→G direction really is gone, the write surface really is the self-test fixture — so rewriting the claim would change a true statement to accommodate a wrong command); leaving the three bars untouched and only recording the finding (rejected: that leaves three unfalsifiable bars standing in a corpus whose whole point is that its bars are proofs); moving the corrected commands into the decision log and leaving the AC boxes alone (rejected: the AC box is where a reader looks for the bar — a corrected command hidden in a decision row leaves the unfalsifiable command in place, still green, still cited); un-ticking the three ACs (rejected: the three conclusions are true; un-ticking would assert that the P→G direction might still be present, which is false). |
| 2026-10-21 | **TKT-265 is a TWO-defect instance, and the stale symbol is disposed of by ONE of two named dispositions — never by a silent re-point.** | The escape is the smaller defect: the bar's target, `checkHeadingLines`, no longer exists anywhere in the repo, and the gate now declares 13 checks with no `H1` row. Correcting the escape alone produces a command that still cannot fire — a bar that is correct about what it looks for and pointed at nothing. Because the AC's claim ("the gate contains a `checkHeadingLines` function … as check H1") is FALSE of the tree, the two dispositions differ in what they assert: Disposition A re-points the bar at a live symbol and keeps the claim's intent alive; Disposition B records the bar as superseded, because the check it named is gone. The lane takes one, records which, and the choice is decided by a **measured** probe for a live symbol, not by preference. | Correcting the escape only (rejected: the bar still names a symbol that does not exist and can still never fire — the defect survives the correction); rewriting the AC's claim to describe the gate as it is today (rejected: the brief's scope keeps the claim standing, and the claim's falsity is a pre-existing condition that this ticket DISCLOSES through a dated row rather than erases); leaving TKT-265 out of the sweep because its conclusion cannot be preserved (rejected: the conclusion that the check is gone is preserved; the bar is what is defective, and it is defective for two reasons that both have to be discharged). |
| 2026-10-21 | **The guard's baseline is a RULE, not a hand-maintained pinning table.** | The 43 `^\|` instances are known-correct **by shape** (a bar that starts `^\|` is matching a literal leading pipe) and the 2 non-bar instances are known-correct **by section** (a span outside an `## Acceptance criteria` block is not a close bar). Pinning them by file and line instead would make the guard red whenever any lane edits any of those tickets — in a shared tree with concurrent lanes, that is a cross-lane blocking hazard dressed as a baseline, and it is the same reason the doc-integrity gate pins findings rather than rewriting them. A rule-based baseline cannot go stale on an unrelated edit, and it makes the guard's one finding — a NEW alternation-intent bar — the only thing it can ever report. | Pinning (file, line) for all 48 instances (rejected: brittle under any concurrent edit to a pinned file, and it would punish lanes for touching tickets they are entitled to touch); a regex allowlist of the 48 literal texts (rejected: same brittleness, worse — the texts are longer and the regex would need to survive every rewording); a class-only baseline with no file awareness (rejected: that is the rule-based baseline, and it is what was chosen). |
| 2026-10-21 | **The pre-commit wiring is ADVISORY (report-only), with the whole-corpus-scan reason stated, and the guard's own CLI still exits 1 on a finding.** | The guard scans the whole `docs/tickets/` corpus, not the staged set. In a shared working tree, a blocking whole-corpus gate aborts **other** lanes' commits for edits they did not make — the same reason `scripts/gate-decision-log-table.mjs` is already wired advisory in this repo's `.husky/pre-commit`. The corpus is green against this rule at adoption (the finding count is 0 once this ticket's three corrections land), so a blocking wiring would not be red — but "not red" is not the same as "fair to block other lanes", and the whole-corpus scope is what makes blocking unfair here. Keeping the CLI's exit code at 1 means a future blocking wiring is one line away once the corpus is stable enough for a whole-corpus block to be fair. | Fail-closed (blocking) pre-commit wiring (rejected: a whole-corpus scan that blocks would fail unrelated lanes' commits on a shared tree — the precedent already set by `gate-decision-log-table.mjs` is advisory for exactly this reason); not wiring the guard into `.husky/pre-commit` at all (rejected: a guard nobody runs is a comment); making the guard report-only in its CLI too (rejected: then the exit code carries no signal and a future blocking wiring would need the detector rewritten — the exit code is the cheap part to keep). |
| 2026-10-21 | **The census was re-measured at cut time, and ONE number differs from the brief: the `grep` count is 83, not 84.** | The brief's census was re-run from scratch under the extraction contract this ticket fixes (skip Markdown table rows, skip HTML-comment-starting lines, single-backtick inline code spans). The result: **48 `rg` candidates, 83 `grep` candidates, 20 other spans** — every other number in the brief reproduced exactly (43 `^\|` literal-pipe, distributed TKT-205 (8), TKT-206a (1), TKT-207a (28), TKT-207c (2), TKT-207d (2), TKT-248d (1), TKT-106z (1); 3 alternation-intent; 2 non-bar). The `grep` count is 83 under every variant of the extraction contract that skips table rows, and no span in the corpus contains both the `rg` and the `grep` token, so no span is being double-classified. **The ticket carries 83 and says so**, because the ticket's own bars add `grep` spans and move the count anyway — the count is therefore REPORTED by the guard, never asserted. | Carrying 84 (rejected: it was not reproduced by any execution of the stated method, and a ticket that asserts a count nobody can reproduce is the exact unfalsifiable-bar defect this ticket exists to remove); asserting the `grep` count as an AC (rejected: this ticket's own bars add `grep` spans, so the count moves the moment the ticket lands — asserting it would be a bar that is red on its own implementation). |
| 2026-10-21 | **This ticket's own AC positive control runs the PRE-FIX escaped form, and that one span carries the literal marker `TKT-286-control` so the guard does not read this ticket's own file as a new defect.** | The proof that the pre-fix bar had no power requires **running the escaped form against a control file** — and the escaped form is an `rg` span containing `\|`, which is exactly what the guard looks for. Without an exemption the ticket's own AC would make its own guard fire. The exemption is a single greppable token inside the affected span, it is the only exemption the guard has, and it exists for exactly one purpose. The alternative — putting the control in `## Verification` where it is not a close bar — was rejected because the brief requires the positive control to be part of the acceptance criteria, and an AC that is not an AC is not a close bar. | No exemption (rejected: the ticket's own AC would turn the ticket's own guard red, and a guard that fires on its own author is a guard nobody trusts); the control moved to `## Verification` (rejected: the brief requires the positive control inside the acceptance criteria, where a reviewer looks for it); a whole-file exemption for this ticket (rejected: far broader than the one span that needs it, and it would hide a real defect if the lane later added a second bad bar to this file). |

## Acceptance criteria

<!-- AC STANDARD: every AC names ONE checkable outcome, carries its own pass bar (the exact command, the expected exit code and the expected hit count), is runnable by any agent, and can go RED. A bar that can only ever be green is the defect class this ticket removes, so no AC here is a vacuous green: each names a command whose expected state DIFFERS from the state measured at cut time, and each states the cut-time state so the reviewer can see the transition. -->

- [ ] **AC1** — TKT-106y's AC8 block carries **no** ripgrep-escaped pipe token. Pass bar: `sed -n '/^- \[x\] AC8:/,/^- \[x\] AC9:/p' docs/tickets/TKT-106y-adr018b-g-side-reorder.md | grep -c '\\|'` → **exit 1, count 0**. *(Cut-time state: exit 0, count 1 — the escaped token is on AC8's pass bar today. The block is scoped from the AC8 marker to the AC9 marker, so a reflow of AC8 across lines does not change the answer, and the token is counted only inside the block — TKT-106y's `## Audit` rows and `## Risks` bullets legitimately quote escaped-pipe commands and are outside it.)*
- [ ] **AC2** — TKT-106y's AC8 block carries the **corrected, unescaped** alternation. Pass bar: `sed -n '/^- \[x\] AC8:/,/^- \[x\] AC9:/p' docs/tickets/TKT-106y-adr018b-g-side-reorder.md | grep -c 'GetModelVersion\\(\\)|request'` → **exit 0, count ≥ 1**. *(This is the PRESENCE half; AC1 is the discriminating half. The two together are the pair — the same shape TKT-106y's own AC8 uses for its Condition 1 / Condition 2 pair.)*
- [ ] **AC3** — **POSITIVE CONTROL** — the corrected alternation FIRES on a control file that carries the forbidden construct. Pass bar: `CTRL="$(mktemp -d)/control.go"; printf 'x := req.GetModelVersion()\n' > "$CTRL"; rg -n 'req\.GetModelVersion\(\)|request\.GetModelVersion\(\)' "$CTRL"` → **exit 0, exactly 1 hit**. *(This is the proof that the corrected bar is a real bar: reintroduce `req.GetModelVersion()` and it goes red. The escaped form against the same control is AC4.)*
- [ ] **AC4** — **POSITIVE CONTROL** — the pre-fix escaped form does NOT fire on the same control file. Pass bar: `CTRL="$(mktemp -d)/control.go"; printf 'x := req.GetModelVersion()\n' > "$CTRL"; rg -n 'req\.GetModelVersion\(\)\|request\.GetModelVersion\(\)' "$CTRL" # TKT-286-control` → **exit 1, 0 hits**. *(This is the proof that the bar as written was unfalsifiable: it stayed green on a tree carrying the forbidden construct. The trailing `# TKT-286-control` is the guard's single, greppable exemption, and it exists so this ticket's own control command is not read as a new defect — see `## Implementation details` §3.)*
- [ ] **AC5** — TKT-264's AC1 block carries **no** ripgrep-escaped pipe token. Pass bar: `sed -n '/^- \[x\] \*\*AC1\*\*/,/^- \[x\] \*\*AC2\*\*/p' docs/tickets/TKT-264-audit-verification-evidence-gate.md | grep -c '\\|'` → **exit 1, count 0**. *(Cut-time state: exit 0, count 1 — the escaped token is on AC1's pass bar today.)*
- [ ] **AC6** — TKT-264's AC1 block carries the **corrected, unescaped** alternation. Pass bar: `sed -n '/^- \[x\] \*\*AC1\*\*/,/^- \[x\] \*\*AC2\*\*/p' docs/tickets/TKT-264-audit-verification-evidence-gate.md | grep -c 'writeFileSync|appendFileSync|createWriteStream'` → **exit 0, count ≥ 1**. *(Cut-time state: exit 1, count 0 — the unescaped form appears nowhere in that file today. This half is discriminating on its own; AC5 is its pair.)*
- [ ] **AC7** — the corrected TKT-264 bar, run against the tree, returns the hit count the AC claims. Pass bar: `rg -n 'writeFileSync|appendFileSync|createWriteStream' scripts/gate-audit-placeholder.mjs` → **exit 0, exactly 2 hits** — `scripts/gate-audit-placeholder.mjs:91` and `scripts/gate-audit-placeholder.mjs:713`. *(Cut-time state: the same 2 hits, under the UNESCAPED form; the escaped form returns exit 1 / 0 hits. This AC makes the AC's own claim — "matches only the self-test fixture path" — mechanical: two hits, both in the self-test write path.)*
- [ ] **AC8** — the other two write APIs the AC names are absent from the gate, which is what makes "only the self-test fixture path" true. Pass bar: `rg -n 'appendFileSync|createWriteStream' scripts/gate-audit-placeholder.mjs` → **exit 1, 0 hits**. *(Cut-time state: the same — exit 1, 0 hits. This AC is the negative half of AC7's pair: AC7 says the write surface is two lines of `writeFileSync`; AC8 says it is not `appendFileSync` and not `createWriteStream`.)*
- [ ] **AC9** — TKT-265's AC1 block carries **no** ripgrep-escaped pipe token. Pass bar: `sed -n '/^- \[x\] \*\*AC1\*\*/,/^- \[x\] \*\*AC2\*\*/p' docs/tickets/TKT-265-heading-one-per-line-gate.md | grep -c '\\|'` → **exit 1, count 0**. *(Cut-time state: exit 0, count 1. TKT-265's `## Risks` bullet at `:163` legitimately quotes a `^\|` table-row exclusion and is outside the AC1 block.)*
- [ ] **AC10** — TKT-265's AC1 block carries the disposition token for the stale symbol. Pass bar: `sed -n '/^- \[x\] \*\*AC1\*\*/,/^- \[x\] \*\*AC2\*\*/p' docs/tickets/TKT-265-heading-one-per-line-gate.md | grep -Ec 'TKT-286-(SUPERSEDED|RE-ANCHORED)'` → **exit 0, count ≥ 1**. *(Cut-time state: exit 1, count 0 — no such token exists today. The token sits where the defective command was, so a reader of the AC sees the bar's disposition without opening the decision log.)*
- [ ] **AC11** — TKT-265 carries a **dated** decision-log row naming this sweep and the disposition. Pass bar: `sed -n '/^## Decision log/,/^## Acceptance criteria/p' docs/tickets/TKT-265-heading-one-per-line-gate.md | grep -Ec '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \|.*TKT-286-(SUPERSEDED|RE-ANCHORED)'` → **exit 0, count ≥ 1**. *(Cut-time state: exit 1, count 0. The row is appended at the END of the 4-cell table; the `D3` order check holds because the last existing row is dated 2026-10-12.)*
- [ ] **AC12** — TKT-106y carries a **dated** decision-log row naming this sweep. Pass bar: `sed -n '/^## Decision log/,/^## Acceptance criteria/p' docs/tickets/TKT-106y-adr018b-g-side-reorder.md | grep -Ec '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \|.*TKT-286'` → **exit 0, count ≥ 1**. *(Cut-time state: exit 1, count 0. TKT-106y's decision log is a 4-cell table whose last row is dated 2026-10-20, so a row dated on or after that date, appended last, keeps `D3` green.)*
- [ ] **AC13** — TKT-264 carries a **dated** decision-log row naming this sweep. Pass bar: `sed -n '/^## Decision log/,/^## Acceptance criteria/p' docs/tickets/TKT-264-audit-verification-evidence-gate.md | grep -Ec '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \|.*TKT-286'` → **exit 0, count ≥ 1**. *(Cut-time state: exit 1, count 0. TKT-264's decision log is a 4-cell table whose last row is dated 2026-10-12.)*
- [ ] **AC14** — the guard exists at the named path and is a runnable CLI. Pass bar: `node scripts/gate-rg-escaped-alternation.mjs --help` → **exit 0**, and the output names the path's usage and the three classification classes. *(Cut-time state: exit 1 — the file does not exist. `node --check scripts/gate-rg-escaped-alternation.mjs` → exit 0 is the syntax half.)*
- [ ] **AC15** — the guard's self-test is green. Pass bar: `node scripts/gate-rg-escaped-alternation.mjs --self-test` → **exit 0**, and the output contains the literal line `self-test VERDICT: PASS`. *(Cut-time state: exit 1 — the file does not exist. The self-test is fail-closed and covers the four fixed cases in `## Implementation details` §4, including case 1 — the alternation-intent bar IS a finding — and case 2 — the `^\|` bar is NOT.)*
- [ ] **AC16** — **POSITIVE CONTROL** — the guard classifies an alternation-intent bar as a finding. Pass bar (the last command's output is what the count is read from):

  ```
  TMP="$(mktemp -d)"; mkdir -p "$TMP/docs/tickets"
  printf -- '- [x] **AC1** — the bar. Pass bar: \x60rg -n %s f.txt\x60\n' "'alpha\|beta'" > "$TMP/docs/tickets/TKT-900-tkt286-guard-fixture.md"
  node scripts/gate-rg-escaped-alternation.mjs --root "$TMP" | grep -Ec 'ALTERNATION-INTENT'
  ```

  → **exit 0, count 1**. *(The fixture content is fixed in `## Implementation details` §4, Fixture A; `\x60` is `printf`'s backtick escape, so the fixture's command line is reproduced byte-for-byte. The pass bar is a fenced block, not an inline span, so this ticket's own file does not itself become a guard candidate — see `## Implementation details` §4. Cut-time state: exit 1 — the guard does not exist.)*
- [ ] **AC17** — the guard is fail-closed on that finding. Pass bar (the last command's exit code is the assertion):

  ```
  TMP="$(mktemp -d)"; mkdir -p "$TMP/docs/tickets"
  printf -- '- [x] **AC1** — the bar. Pass bar: \x60rg -n %s f.txt\x60\n' "'alpha\|beta'" > "$TMP/docs/tickets/TKT-900-tkt286-guard-fixture.md"
  node scripts/gate-rg-escaped-alternation.mjs --root "$TMP"
  ```

  → **exit 1**. *(The guard's own CLI must exit 1 on a finding even though its pre-commit wiring is advisory — that is what keeps a future blocking wiring one line away.)*
- [ ] **AC18** — **NEGATIVE CONTROL** — the guard does NOT classify a `^\|` bar as alternation-intent. Pass bar:

  ```
  TMP="$(mktemp -d)"; mkdir -p "$TMP/docs/tickets"
  printf -- '- [x] **AC1** — the bar. Pass bar: \x60rg -n %s f.md\x60\n' "'^\| 2026-10-21 \|'" > "$TMP/docs/tickets/TKT-901-tkt286-guard-fixture.md"
  node scripts/gate-rg-escaped-alternation.mjs --root "$TMP" | grep -Ec 'ALTERNATION-INTENT'
  ```

  → **exit 1, count 0**. *(The fixture content is fixed in `## Implementation details` §4, Fixture B. This is the property that proves a future sweep cannot break the 43 working literal-pipe bars.)*
- [ ] **AC19** — the guard classifies that `^\|` bar as literal-pipe-intent. Pass bar:

  ```
  TMP="$(mktemp -d)"; mkdir -p "$TMP/docs/tickets"
  printf -- '- [x] **AC1** — the bar. Pass bar: \x60rg -n %s f.md\x60\n' "'^\| 2026-10-21 \|'" > "$TMP/docs/tickets/TKT-901-tkt286-guard-fixture.md"
  node scripts/gate-rg-escaped-alternation.mjs --root "$TMP" | grep -Ec 'LITERAL-PIPE-INTENT'
  ```

  → **exit 0, count 1**. *(AC18 and AC19 are the pair: the negative control is not "the guard is quiet", it is "the guard says the right thing".)*
- [ ] **AC20** — the guard's corpus scan is clean against the fixed classification rules, with the 43-instance literal-pipe family as its known-correct set. Pass bar: `node scripts/gate-rg-escaped-alternation.mjs --quiet` → **exit 0**, and the summary reports `LITERAL-PIPE-INTENT: 43`, `NON-BAR: 2` and an `ALTERNATION-INTENT` finding count of **0**. *(Cut-time state: the guard does not exist; the corpus under the same rules measures 43 / 2 / 3, and the 3 are exactly the three bars this ticket corrects. The `grep` candidate count is REPORTED, never asserted — this ticket's own bars add `grep` spans.)*
- [ ] **AC21** — the guard is wired into `.husky/pre-commit` in the advisory mode, as one added block, editing no existing hook line. Pass bar: `grep -n 'gate-rg-escaped-alternation' .husky/pre-commit` → **exit 0, count 1**, and the matched line is the `node scripts/gate-rg-escaped-alternation.mjs || echo "[TKT-286 advisory] …` form. *(Cut-time state: exit 1, count 0 — the guard is not wired. The `count 1` asserts the guard is wired ONCE, so a second copy of the invocation cannot accumulate.)*
- [ ] **AC22** — the documentation-integrity gate stays green. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → **exit 0**, `TOTALS REGRESSION=0`. *(Cut-time state: exit 0, `REGRESSION=0 HISTORICAL-DISCLOSED=260 PLACEHOLDER=1 UNDATED=0`. The three appended decision-log rows must each be 4 cells and dated in order, or this gate's `D2`/`D3` checks go red.)*
- [ ] **AC23** — the ticket-uniqueness gate is green and this ticket's number is unique. Pass bar: `node scripts/gate-ticket-uniqueness.mjs` → **exit 0**, `0 duplicates`. *(Cut-time state: exit 0 — `PASS — 386 ticket files, 277 unique numeric IDs, 0 duplicates`. The count moves as other lanes cut tickets; the DUPLICATE count is the invariant.)*
- [ ] **AC24** — the ticket-scope-clarity gate is green. Pass bar: `node scripts/gate-ticket-scope-clarity.mjs` → **exit 0**, `TOTALS REGRESSION=0`. *(Cut-time state: exit 0. This ticket is inside the gated window (Created 2026-10-21 ≥ 2026-10-15), so it is itself gated: its `## Scope` must keep both lists and its `## Implementation details` must stay non-placeholder.)*
- [ ] **AC25** — the session-log stamp gates are green. Pass bar: `node scripts/gate-session-stamp-order.mjs` → **exit 0**; `node scripts/gate-session-stamp-future.mjs` → **exit 0**, `TOTALS AHEAD=0`. *(Cut-time state: both exit 0. The implementing lane's session section must be stamped at write time and appended at EOF, ascending.)*

## Verification

Commands run and their evidence (the implementer pastes outputs at close).

**Cut-time measurement (2026-10-21, the PM lane, this cut).** Every number below was produced by executing the command shown, not asserted.

```
$ ls docs/tickets/ | grep TKT-286                    →  (no output — the number is free)
$ node scripts/gate-ticket-uniqueness.mjs            →  PASS — 386 ticket files, 277 unique numeric IDs, 0 duplicates   [exit 0]

# the defect class, on a scratch file holding `alpha`, `beta`, `alpha|beta`:
$ rg -n 'alpha\|beta' f.txt                          →  3:alpha|beta            [exit 0, 1 hit]
$ rg -n 'alpha|beta'  f.txt                          →  1:alpha 2:beta 3:alpha|beta   [exit 0, 3 hits]
$ grep -n 'alpha\|beta' f.txt                        →  1:alpha 2:beta 3:alpha|beta   [exit 0, 3 hits]

# the three defective bars, as written (escaped) and as corrected (unescaped):
$ rg -n 'req\.GetModelVersion\(\)\|request\.GetModelVersion\(\)' apps/core/internal/server/pipeline_wiring.go
                                                    →  (no output)  [exit 1, 0 hits]
$ rg -n 'req\.GetModelVersion\(\)|request\.GetModelVersion\(\)' apps/core/internal/server/pipeline_wiring.go
                                                    →  (no output)  [exit 1, 0 hits]
$ rg -n 'GetModelVersion\(\)' apps/core/internal/server/pipeline_wiring.go
                                                    →  404:	modelVersion := strings.TrimSpace(resp.GetModelVersion())   [exit 0, 1 hit]
$ rg -n 'writeFileSync\|appendFileSync\|createWriteStream' scripts/gate-audit-placeholder.mjs
                                                    →  (no output)  [exit 1, 0 hits]
$ rg -n 'writeFileSync|appendFileSync|createWriteStream' scripts/gate-audit-placeholder.mjs
                                                    →  91:  writeFileSync,
                                                       713:      writeFileSync(join(dir, c.file), c.text, 'utf8');   [exit 0, 2 hits]
$ rg -n 'checkHeadingLines\|id: .H1.' scripts/gate-doc-integrity.mjs
                                                    →  (no output)  [exit 1, 0 hits]
$ rg -n 'checkHeadingLines|id: .H1.' scripts/gate-doc-integrity.mjs
                                                    →  (no output)  [exit 1, 0 hits]
$ rg -ln "checkHeadingLines" scripts/ apps/          →  (no output)  [exit 1]  ← the symbol is GONE

# the corpus census, under the contract fixed in `## Implementation details` §3:
$ (scan of docs/tickets/*.md, non-table lines, single-backtick spans)
  rg candidates ................ 48
    LITERAL-PIPE-INTENT (`^\|`)  43   (TKT-205 8, TKT-206a 1, TKT-207a 28, TKT-207c 2,
                                          TKT-207d 2, TKT-248d 1, TKT-106z 1)
    NON-BAR .....................  2   (artifact-TKT-106u:28, TKT-125u:125)
    ALTERNATION-INTENT ..........  3   (TKT-106y:137, TKT-264:100, TKT-265:88)
  grep candidates ............... 83   (all correct — BRE reads \| as alternation)
```

**The guard's own gates, to be pasted by the implementing lane at close:** the `--self-test` verdict, the Fixture-A finding, the Fixture-B non-finding, the corpus-scan summary, and the outputs of AC21–AC25.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-21 | project-manager (cutter) | Cut-time gates, run by the cutter at cut: `node scripts/gate-doc-integrity.mjs --quiet`, `node scripts/gate-ticket-uniqueness.mjs`, `node scripts/gate-ticket-scope-clarity.mjs`, `node scripts/gate-session-stamp-order.mjs`, `node scripts/gate-session-stamp-future.mjs` | All five exit 0. `gate-doc-integrity`: `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=260 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`. `gate-ticket-uniqueness`: `PASS — 386 ticket files, 277 unique numeric IDs, 0 duplicates`. `gate-ticket-scope-clarity`: `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=372`, `VERDICT: PASS`. `gate-session-stamp-order`: `TOTAL: 1104 stamps across 48 file(s), 0 violation(s)`, `VERDICT: PASS`. `gate-session-stamp-future`: `TOTALS AHEAD=0 COMPARABLE=1103 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, `VERDICT: PASS`. The cut commit's SHA is recorded by the Supervisor in `docs/sessions/2026-10-21.md` (a commit cannot name itself). |
| 2026-10-21 | (pending) | QA gate: `<the ticket's scoped suite — the guard's --self-test, both --root fixture runs, the corpus scan>` | pending |
| 2026-10-21 | (pending) | Static gate: `go vet ./...` — N/A for this slice (no Go file is touched); the slice's static gate is `node --check scripts/gate-rg-escaped-alternation.mjs` → exit 0 | pending |
| 2026-10-21 | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending — must exit 0, `REGRESSION=0` |
| — | (pending) | Close verdict + commits: `<full SHA> <subject>` | pending |

## Files touched (TKT-286)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-286-corpus-sweep-ripgrep-escaped-alternation.md` | **The cut** — this ticket: the ripgrep escaped-alternation corpus sweep (the three unfalsifiable bars plus the guard) | `pending` |
| `docs/tickets/README.md` | **The index row** — one row added for TKT-286, in numerical order, mirroring the header's 6 escape-aware cells (id, title, type, tags, status, priority). No other row's cell is touched. | `pending` |
| `docs/sessions/2026-10-21.md` | **The session section** — the cut's own coverage section | `pending` |
| `docs/tickets/TKT-106y-adr018b-g-side-reorder.md` | **The correction** — AC8 Condition 1's pass-bar command loses the escaped pipe; one dated decision-log row appended | `pending` — implementing lane |
| `docs/tickets/TKT-264-audit-verification-evidence-gate.md` | **The correction** — AC1's pass-bar command loses the escaped pipe; one dated decision-log row appended | `pending` — implementing lane |
| `docs/tickets/TKT-265-heading-one-per-line-gate.md` | **The correction** — AC1's pass-bar command loses the escaped pipe AND takes a disposition on the stale symbol; one dated decision-log row appended | `pending` — implementing lane |
| `scripts/gate-rg-escaped-alternation.mjs` | **The guard** — the read-only classifier with its `--self-test` and `--root` modes | `pending` — implementing lane |
| `.husky/pre-commit` | **The wiring** — one added advisory block for the guard; no existing hook line edited | `pending` — implementing lane |

## Risks / open questions

- **The three owning tickets are CLOSED (`done`), and the correction touches a ticked AC's command string.** The edit is one command string and one appended row per file; the AC's claim, conclusion, expected exit code and tick state are untouched, and every pre-existing row and bullet is left byte-for-byte. The alternative — leaving the bars — leaves three unfalsifiable proofs standing in the corpus, which is the defect this ticket exists to remove. **If the pre-flight's technical lane reads the brief's "a closed ticket's ticked AC is never edited" as barring the bar correction itself, this ticket's scope is wrong and the brief must be re-ruled before dispatch.** This is the one place where the brief's in-scope list ("Correct the three bars") and its out-of-scope list ("Any rewrite of a closed ticket's ticked AC box") can be read against each other; this ticket reads "rewrite" as "change the claim, the conclusion or the tick", not "change the command the bar runs".
- **TKT-265's Disposition A may be unavailable.** Measured: the `H1` check is gone and the gate declares 13 checks; the glued-heading case is caught by S1, whose finding class is a heading-conformance finding, not an "one heading per line" check. If no live symbol matches the AC's claim, Disposition B (superseded) is mandatory. The lane must not invent a symbol to make Disposition A work.
- **TKT-265's decision-log table carries a PRE-EXISTING REGRESSION.** `node scripts/gate-decision-log-table.mjs` reports `[D2] docs/tickets/TKT-265-heading-one-per-line-gate.md:78 [REGRESSION] — malformed row: 5 cells vs 4 in header`. The new row must be **4 cells** and must not repair or reflow the pre-existing 5-cell row (that is another lane's scope, and repairing it here would be an unreviewed edit to a closed ticket). The pre-existing finding stays as it is; the lane records that it did not worsen it.
- **The guard's own corpus scan is whole-corpus, and the corpus moves under it.** That is why the pre-commit wiring is advisory and the baseline is rule-based rather than pinned by file and line. A reviewer who expects the guard to be a blocker will find it is not, and that is the recorded decision, not an omission.
- **The `\|`-shaped literal-pipe family is a HOUSE STYLE, not a slip.** It is correct in 43 places and correct in the `grep` bars. The guard's job is to distinguish, not to normalise. A future sweep that "fixes" the 43 would break every one of them — which is why the ticket pins them as known-correct **by rule** and why the negative control (AC18/AC19) is an acceptance criterion and not a nicety.
- **The TKT-125u live bar is already correct and must stay that way.** `docs/tickets/TKT-125u-own-data-leg-ceremony.md:105` carries the unescaped alternation in its AC8 bar; only its `## Verification` transcript at `:125` carries the escaped form, and that transcript is an append-only record of a past run, not a live bar. A sweep that "corrects" `:125` would edit a historical record to make a scan tidy. It is out of scope and stays as it is.
- **Open question for the user (not blocking the cut):** the brief's census reported **84** `grep` spans; this cut measured **83** under the extraction contract the ticket fixes, and 83 under every table-row-skipping variant. The ticket carries 83 and the guard only *reports* the grep count, so the discrepancy does not change any acceptance criterion — but if the 84th instance is a real one that this cut's scanner missed, the rule-based classification is unaffected (a `grep` span is never a finding either way).
