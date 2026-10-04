# Ticket: Session-log coverage — Supervisor owns it, and the gate probes it

- **Type:** docs
- **Priority:** P6
- **Tags:** process, docs
- **Status:** open
- **Responsible agent:** devops-qa (next action: coverage probe after the AGENTS.md amendment)
- **Agents (lifecycle):** Supervisor (author/cutter)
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
- [ ] Gate reports a session-coverage measure for committed `Refs: TKT-NNN` work and names gaps — pass bar: `node scripts/gate-doc-integrity.mjs` prints a coverage line with a count, exit code unchanged at 0, and `TOTALS REGRESSION/HISTORICAL-DISCLOSED/PLACEHOLDER/UNDATED` byte-identical to the pre-change run.

## Verification

Not yet run.

## Audit

Not yet run.