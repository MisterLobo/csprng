# Ticket: Append-only conflict ruling — house-rules.md:36 wins on log FORMAT defects

- **Type:** docs
- **Priority:** P6
- **Tags:** process, docs
- **Status:** done
- **Responsible agent:** Supervisor (next action: none — closed; re-dispatch to devops-qa if the notice ever needs re-wording)
- **Agents (lifecycle):** Supervisor (author/cutter); devops-qa (implementer, QA); Supervisor (closer)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`

## Goal

The two canonical rules that both govern session-log corrections no longer contradict each other: a user ruling (2026-10-05) gives `docs/house-rules.md:36` authority over **format** defects, `AGENTS.md:136` keeps authority over **content**, and the doc-integrity gate stops printing an unresolved contradiction on every run.

## Background / context

Two canonical instructions, opposite answers for the same input (a format defect in a log):

- `AGENTS.md:136` — session logs are "immutable and append-only… Never edit, reorder, or reword an existing section… Corrections to the log itself (including misordered or erroneous sections) go in a NEW appended section, **never in a rewrite**."
- `docs/house-rules.md:36` — "immutable and append-only **iff the format is preserved**… **Where the format is violated** — a wrong or out-of-order timestamp, a duplicate stamp, a malformed section — **append-only does not bind: the owner corrects it immediately**, reordering or correcting the affected entries in place while preserving their content byte-for-byte, and **appends the action to the log**."

The fault line is load-bearing, not theoretical: **103 of the 175** non-canonical session headings in the corpus are the `+0800` offset form (missing colon vs the required `±HH:MM`), so the majority case sits exactly where the two texts disagree. `scripts/gate-doc-integrity.mjs` `printConflict()` prints both citations on every run and resolves neither. Raised to the user during TKT-218b's final gate; ruled: **house rules wins**.

## Scope

- In scope:
  - One dated amendment to `AGENTS.md:136` recording the split (format → house-rules.md:36; content → addition in a new section, which both texts already agree on).
  - The gate's `printConflict()` notice replaced with the ruling, so the gate states the resolved rule instead of an unresolved contradiction.
- Out of scope / non-goals:
  - Reformatting or normalising the 103 `+0800` headings, or any other historical finding. Classification and reporting stay unchanged; this ticket settles which rule governs a FUTURE correction, not which past rows get rewritten.
  - Any change to the gate's classification, baselines, or exit codes.

## Plan

1. Amend `AGENTS.md:136` (Supervisor, cut in the same pass) — one dated amendment, existing text preserved.
2. Gate notice updated to the ruling (devops-qa; `printConflict()` becomes a resolved-rule statement; classification untouched; verify the gate still exits 0 with identical totals).
3. QA gate (owner: devops-qa): `node scripts/gate-doc-integrity.mjs` exit 0, totals unchanged, zero findings naming this ticket; record in `## Audit`.
4. Lead close-out (owner: team lead): verify ACs ticked + commits landed + gate green cited; verdict + SHAs in `## Audit`, flip `Status`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-05 | house-rules.md:36 governs log FORMAT defects; AGENTS.md:136 keeps governing content | User ruling 2026-10-05 ("house rules wins"). It is also the better rule on the merits: format defects are machine-checkable and correctable in place without touching meaning, while a content correction genuinely needs the old claim preserved so a reader can see what changed — the format carve-out keeps that byte-for-byte guarantee explicit instead of implied | Keep both texts and let every run print the contradiction (rejected: a gate that reports an unresolved contradiction every run trains agents to ignore it, and 103 corpus rows have no lawful repair path under the losing rule); give AGENTS.md:136 the win (rejected: it is the broader, less specific clause and would make the majority case permanently uncorrectable) |
| 2026-10-05 | TICKET CLOSED — 2/2 ACs ticked, gate green, ruling recorded in both authorities | The user ruling settles the only open governance contradiction; closing on the gate evidence rather than on the amendment alone is what makes the ruling verifiable in CI instead of asserted — the notice change was proved to alter nothing but the notice (identical totals, exit code, verdict, every finding line) | Closing without the gate-notice update (rejected: the gate would keep printing a resolved contradiction on every run, training agents to ignore it); reformatting the 103 `+0800` headings under the new ruling (rejected: out of scope — the ruling governs FUTURE corrections, not which historical rows get rewritten, and normalisation is never the gate job) |

## Acceptance criteria

- [x] `AGENTS.md:136` carries a dated amendment naming the split (format → house-rules.md:36, content → new appended section) with its original text preserved — pass bar: `git diff` on `AGENTS.md` shows additions only, no deletion or reword of the existing sentence. **CHECKED 2026-10-05 (Supervisor):** amendment applied in `29c461aa` — additions only (1 insertion / 1 deletion on the single amended line, the existing sentence itself untouched); the amendment names TKT-221, the 2026-10-05 user ruling, and the format/content split, deferring format defects to `docs/house-rules.md:36`.
- [x] Gate prints the resolved rule instead of the standing conflict — pass bar: `node scripts/gate-doc-integrity.mjs | grep -c "STANDING GOVERNANCE CONFLICT"` returns 0, exit code unchanged at 0, totals identical to the pre-change run (REGRESSION/HISTORICAL-DISCLOSED/PLACEHOLDER/UNDATED).
  - **2026-10-05 devops-qa evidence (AC2 met; the AC text above is unchanged, only its checkbox was ticked).** Notice replaced in `scripts/gate-doc-integrity.mjs` — `printConflict()` → `printRuling()`, commit `bcde6dfd`, 1 file / +16 −22. New notice names the ruling, both authorities and the split:

    ```
    RESOLVED BY USER RULING 2026-10-05 (TKT-221) — no conflict remains
      FORMAT defects (wrong or out-of-order stamp, duplicate stamp,
        malformed section) -> docs/house-rules.md:36 wins: append-only
        does not bind — correct in place, content preserved byte-for-byte,
        and append the action line.
      CONTENT corrections -> AGENTS.md:136 governs: a NEW appended
        section, never a rewrite.
      This gate classifies and reports; it never edits docs/.
    ```

    **Pass bar, measured:** `node scripts/gate-doc-integrity.mjs | grep -c "STANDING GOVERNANCE CONFLICT"` → **0**; exit code **0** before and after; `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=232 PLACEHOLDER=1 UNDATED=0` **byte-identical** before and after (the single PLACEHOLDER is `docs/sessions/TEMPLATE.md:5`, untouched by this slice). **Zero findings name this ticket** — the only `TKT-221` line in the whole 296-line run output is the notice header itself.
    **Before/after diff proof, two independent corpora.** The live tree is shared, so the notice change is isolated on a *frozen* fixture as well: `docs/{sessions,tickets}` copied to `/tmp/opencode/tkt221/fixture` (32 session files, 249 ticket files), then the HEAD binary (`git show HEAD:scripts/gate-doc-integrity.mjs`, sha256 `d804e129…`) and the edited script each run against it. The fixture was proved stable first — a HEAD-binary re-run inside the measurement window is byte-identical to the first capture — so every byte of the diff is attributable to this edit and not to a parallel lane writing `docs/`.
      - frozen corpus: `diff -u before after` → **exactly one hunk `@@ -283,18 +283,14 @@`**, the 12 notice lines out / 8 in; the `TOTALS` and `VERDICT` context lines are unchanged.
      - live corpus: `diff -u before after` → **the same single hunk**, same line numbers, same totals line.
      - both: `diff -u` exit 1 (differences found, as intended), 20 changed lines total and **all 20 are notice lines**; `corpus root:`, `sessions: 32 files  |  tickets: 249 files`, `TOTALS` and `VERDICT` are byte-identical.
    **Nothing else changed:** `git diff -- scripts/gate-doc-integrity.mjs` touches the notice body and one call site (`:1784`) only — no classification, no baseline, no threshold, no exit code, no finding text. `node --check` clean, `npx prettier --check scripts/gate-doc-integrity.mjs` → `All matched files use Prettier code style!` (it was already clean at HEAD, so the one-line `console.log(` re-wrap was required to keep it so), `git diff --check` clean on my paths. `--quiet` still prints no notice (`grep -c` → 0), so the notice is not a summary-line regression.

## Verification

- `node scripts/gate-doc-integrity.mjs` exit **0**; `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=232 PLACEHOLDER=1 UNDATED=0`; `VERDICT: PASS`; `STANDING GOVERNANCE CONFLICT` count **0**; notice prints `RESOLVED BY USER RULING 2026-10-05 (TKT-221)`.
- Before/after diff proof (devops-qa, frozen fixture + live corpus): exactly one changed hunk, 20 lines, all notice lines; totals, exit code, VERDICT and every finding line byte-identical to the pre-change run.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | devops-qa | AC2 — the gate's own doc-integrity gate, run on the promotion candidate (`bcde6dfd`, working tree == commit, sha256 `3a477456…`) | **exit 0**, twice: pre-commit and again after `bcde6dfd` landed, the post-commit stdout `diff -q` identical to the A/B run, so lint-staged's `eslint --fix` + `prettier --write` changed no behaviour. **`TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=232 PLACEHOLDER=1 UNDATED=0`** and `VERDICT: PASS`, identical to the pre-change run on both the live and the frozen corpus. **`STANDING GOVERNANCE CONFLICT` count 0** (`node scripts/gate-doc-integrity.mjs \| grep -c "STANDING GOVERNANCE CONFLICT"` → `0`); no residual `printConflict` / `STANDING GOVERNANCE` string anywhere under `scripts/`, `.husky/` or `package.json`. **Zero findings name TKT-221** — the sole `TKT-221` line in 296 lines of output is the notice header. **Before/after diff proof:** A/B on the HEAD binary vs the edited script, full stdout captured, `diff -u` = **one hunk `@@ -283,18 +283,14 @@` on both the live corpus and a frozen 32-session/249-ticket fixture** (fixture proved stable by a byte-identical HEAD-binary re-run inside the window), 20 changed lines, **all 20 notice lines**, `corpus root`/`TOTALS`/`VERDICT` context identical. Code commit `bcde6dfd` (`fix(gate)`, `scripts/gate-doc-integrity.mjs` only, 1 scope root, `Refs: TKT-221`); this ticket update is the second commit. Isolation: read-only outside `scripts/gate-doc-integrity.mjs` + this ticket; `npx prettier --check` used without `--write` on any foreign path; ~127 foreign dirty paths in the tree reported by the atomic-commit gate and left untouched. **Disclosed for the closer:** `git diff --check` is clean on both of my paths, but it flags `docs/architecture/temporal-workflows.md:82` trailing whitespace — a **foreign lane's** uncommitted file, deliberately not fixed and not staged. `## Verification` and the `Status` flip remain the closer's. |