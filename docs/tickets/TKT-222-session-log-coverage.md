# Ticket: Session-log coverage — Supervisor owns it, and the gate probes it

- **Type:** docs
- **Priority:** P6
- **Tags:** process, docs
- **Status:** open
- **Responsible agent:** devops-qa (next action: coverage probe after the AGENTS.md amendment)
- **Agents (lifecycle):** Supervisor (author/cutter); devops-qa (implementer, QA); Supervisor (closer)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`
- **Related:** TKT-221 (the format-vs-content ruling this extends)

## Goal

Every delegated slice that lands work has a session-log section naming it, and the omission is caught mechanically rather than by luck — with the Supervisor owning coverage (who logs what) while each agent keeps writing its own section.

## Background / context

`docs/house-rules.md:36` assigns session writing to **all agents**, each for its own work; nothing assigns the cross-cutting question of whether a slice got logged at all. The gate checks session **format and ordering** (S1 heading conformance, S2 stamp ordering, S3 stamp-vs-file-date) — it cannot see a missing section, because "missing" is not a format defect.

The gap is not theoretical. During the TKT-218/218b chain, three lanes (database-lead twice, project-manager) each reported: *"no session log written — my file boundary excluded `docs/sessions/`."* Each exclusion came from a **Supervisor-authored brief**, and the Supervisor then wrote those sections after the fact. The lanes complied with the scope they were given; the coverage was lost at the delegation, and it was recovered by hand. Nothing in the corpus would have flagged it.

## Scope

- In scope:
  - One dated amendment to `AGENTS.md` naming the Supervisor the owner of session-log **coverage**, keeping each agent the writer of its **own** section, and making a slice that closes with no section an incomplete delegation rather than a lane omission.
  - A **coverage probe** in the gate that reports session-log coverage gaps for committed `Refs: TKT-NNN` work, classified so it never blocks on historical commits (same discipline as every other gate class).
- Out of scope / non-goals:
  - Writing session sections on a lane's behalf as a routine act (that stays the exception it was this session, not the rule).
  - Any change to S1/S2/S3 semantics, baselines, thresholds, or exit codes.
  - Back-filling sections for pre-existing commits.

## Plan

1. Amend `AGENTS.md` (Supervisor, same pass as the cut) — one dated amendment, existing text preserved.
2. Coverage probe landed in `scripts/gate-doc-integrity.mjs` (devops-qa): measure, report, classify; no writes.
3. QA gate (owner: devops-qa): `node scripts/gate-doc-integrity.mjs` exit 0, totals for existing classes unchanged, probe output reviewed, zero findings naming this ticket; record in `## Audit`.
4. Lead close-out (owner: team lead): verify ACs ticked + commits landed + gate green cited; verdict + SHAs in `## Audit`, flip `Status`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-05 | Supervisor owns session-log COVERAGE; each agent still writes its OWN section | Coverage is cross-cutting and was demonstrably lost at the delegation layer three times in one chain — no domain agent owns "did every slice get logged", and the gate structurally cannot see it. Ownership stays with the Supervisor; the ACT of writing stays with the lane, because a section written by someone else is a report, not a record | Supervisor writes every section (rejected: makes the log a supervisor narrative about other agents' work, and the brief that excluded `docs/sessions/` is the actual defect to fix); assign coverage to a doc agent or the gate (rejected: a lane cannot know which slices closed without cross-lane knowledge it does not have — that is orchestration state, which is the Supervisor's) |
| 2026-10-05 | The gate gains a coverage probe that reports and never blocks on historical commits | A probe that blocks would fail on adoption for the entire pre-existing corpus, which is the same mistake TKT-217 avoided by pinning lifecycle findings and dating log findings. Reporting without blocking keeps the signal and keeps the gate green | Blocking on new gaps only (rejected: it makes the gate red for the first gap any lane leaves, in a repo with no CI, so it would be ignored — the failure mode this ticket exists to prevent); no probe at all (rejected: the whole finding is that nothing catches it) |

## Acceptance criteria

- [ ] `AGENTS.md` carries a dated amendment naming the Supervisor the owner of session-log coverage, each agent the writer of its own section, and an unlogged closed slice an incomplete delegation — pass bar: `git diff -- AGENTS.md` shows additions only, no deletion or reword of existing text.
- [x] Gate reports a session-coverage measure for committed `Refs: TKT-NNN` work and names gaps — pass bar: `node scripts/gate-doc-integrity.mjs` prints a coverage line with a count, exit code unchanged at 0, and `TOTALS REGRESSION/HISTORICAL-DISCLOSED/PLACEHOLDER/UNDATED` byte-identical to the pre-change run.
  - **2026-10-05 devops-qa evidence (AC2 met; the AC text above is unchanged, only its checkbox was ticked).** The probe lives in `scripts/gate-doc-integrity.mjs` (`ccf5210e`, 1 file / +329). Population: every **committed** non-merge commit whose message carries a `Refs: TKT-NNN` footer, from `git log --no-merges --date=short` — never the working tree, so the 127 foreign dirty paths in this shared tree are out of scope by construction. A commit counts covered when some session section names its ticket (a `TKT-NNN` token or a `Refs:` line in the section body) **and** carries a stamp date on/after the commit date. Reported: population, corpus size, covered/uncovered counts, a per-ticket rollup, the most recent 10 uncovered commits, and the top 10 uncovered tickets by count (`COVERAGE_COMMIT_SAMPLE` / `COVERAGE_TICKET_SAMPLE`). **Report-only by construction** — no `addFinding`, no class, no baseline, no exit-code contribution, emitted outside the per-check table (whose `blocks` column a never-blocking measure must not appear under); `--root` fixture mode skips it with a stated reason; it prints under `--quiet` too, because `--quiet` suppresses the per-finding listing and a measure a reviewer can switch off is one nobody reads. **Blindness stated in its own output:** the corpus cannot prove a section DESCRIBES a commit, only that both name the same ticket on the same day or later, so a false "covered" and a false "uncovered" are both possible, and it names the asymmetry it inherits (commits from committed history, sections from the working tree, so a slice can read as covered before its work is committed).

    **Pass bar, measured.** `node scripts/gate-doc-integrity.mjs` exit **0**, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=232 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS` — the `TOTALS` line **byte-identical** to the pre-change capture (`diff` of the `^TOTALS` lines produces no output). **Before/after diff proof on the live corpus,** full stdout captured both sides: `diff` reports **0 removed lines** and 24 added, **all 24 probe lines**; `corpus root:`, the per-check table, all 232 findings, `HEALED`, `Delegated checks`, the TKT-221 ruling notice, `TOTALS` and `VERDICT` are byte-identical. Two HEAD-script re-runs inside the measurement window are byte-identical to each other, so no byte of the diff is a parallel lane writing `docs/`. **Frozen-corpus A/B as well:** `docs/{sessions,tickets}` extracted from HEAD to a throwaway fixture; pre-change binary (`3a477456…`) vs HEAD binary (`465b174f…`) → one hunk, 4 added lines (the probe's fixture-mode skip notice), `TOTALS` identical on that corpus too. **Live numbers:** first run 1201 committed slices · 1200 covered · **1 without** (`9cb87922`, this ticket's own `AGENTS.md` commit, uncovered because nothing named `TKT-222` yet — the defect class made visible on the ticket that fixes it); final run, with this ticket's session section in the working tree, **every committed slice covered, 0 without**, 685 sections across 31 files, 250/250 tickets clean. The population grows by one per `Refs:` commit, this ticket's own included, so a later run reports a higher figure; the uncovered count is the invariant. **Zero findings name TKT-222** — the only `TKT-222` line in the run output is inside the probe's own block. `node --check` clean, `npx prettier --check` clean, `git diff --check` clean on my paths. **Disclosed:** two in-slice amends, both on this lane's own HEAD — `e26b04d4` → `ccf5210e` (code, correcting the blindness text: it claimed the probe could not see an uncommitted section, which is backwards, sections are read from the working tree) and `bd664ca` → `478b506` (message only, commitlint `footer-leading-blank` warning from a body line starting `Refs: slices,`). `Status` stays `open` and AC1 stays the Supervisor's.

## Verification

- `node scripts/gate-doc-integrity.mjs` exit **0**; `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=232 PLACEHOLDER=1 UNDATED=0`; `VERDICT: PASS`; `TOTALS` **byte-identical** to the pre-change capture.
- Before/after diff proof (devops-qa, live corpus + frozen HEAD fixture): on the pure code change, **0 lines removed, 24 added, every one a probe line**. After this ticket's session section landed, exactly **3** further lines move — the `S1` row (685→686 examined), the `S2` row (675→676 stamps) and the `S1` note (509→510 canonical) — because the corpus gained one canonical section, this lane's own. Those are **denominators, not findings**: every finding line, `TOTALS` and `VERDICT` stay byte-identical. `node --check`, `npx prettier --check`, `git diff --check` clean on my paths.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | devops-qa | AC2 — the gate's own doc-integrity gate, run on the promotion candidate (working tree == commit `ccf5210e`) | **exit 0**, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=232 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS` — the `TOTALS` line **byte-identical** to the pre-change capture. **Before/after diff:** live corpus, full stdout both sides → **0 removed lines, 24 added, every one a probe line**; `corpus root`, the per-check table, all 232 findings, `HEALED`, `Delegated`, the TKT-221 ruling notice, `TOTALS` and `VERDICT` unchanged. Two HEAD re-runs inside the window byte-identical to each other, so no byte is attributable to a parallel lane writing `docs/`. Frozen-corpus A/B (HEAD `docs/{sessions,tickets}` extracted to a fixture; pre-change binary `3a477456…` vs HEAD `465b174f…`): one hunk, 4 added lines — the probe's fixture-mode skip notice — TOTALS identical there too. **Probe output reviewed, not merely executed:** as of `4dc98ba` the population was **1204** committed work-carrying slices · **1204 covered · 0 without**; 685 sections / 31 files / 250 tickets named; 250/250 tickets clean. The population is **not a constant** — it grows by one per `Refs:` commit, including this ticket's own, so a reader's own run will legitimately report a higher figure. The invariant worth reading is the uncovered count: **0**, and the first run's **1** (this ticket's own `AGENTS.md` commit, before any section named `TKT-222`). **Zero findings name TKT-222** — its only appearance in the output is inside the probe's own block, which is a report and carries no class. Two commits: code `ccf5210e` (`feat(gate)`, `scripts/gate-doc-integrity.mjs` only, 1 scope root, `Refs: TKT-222`) and this ticket + session section `478b506` (`docs(tickets)` + `docs/sessions/2026-10-05.md`, both companion roots). **Disclosed — two in-slice amends, neither touching a commit that was not HEAD-and-this-lane's-own:** `e26b04d4` → `ccf5210e` (code, one path, blindness-text correction) and `bd664ca` → `478b506` (message only — commitlint's `footer-leading-blank` warning came from a body line beginning `Refs: slices,` which reads as a second footer; reworded to "work-carrying slices"). Isolation: nothing outside my three paths was touched or staged; the 127 foreign dirty paths the atomic-commit gate reported were left alone, and `npx prettier --check` was used without `--write`. `Status` not flipped, AC1 not ticked, and the close verdict remains the closer's. |