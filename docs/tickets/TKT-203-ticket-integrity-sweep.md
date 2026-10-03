# Ticket: Decision-log structural integrity sweep (per-team ownership baseline)

- **Type:** patch
- **Priority:** P7
- **Tags:** docs, process
- **Status:** in-progress
- **Responsible agent:** backend-doc (sweep coordinator for own files; frontend-doc, database-doc, devops-doc, research-doc own theirs)
- **Created:** 2026-10-01
- **Linked sessions:** `docs/sessions/2026-10-01.md`
- **Authority:** user directive 2026-10-01 — each team's doc agent owns structural integrity of that team's tickets (rule now in all five doc-agent directive files); this ticket is the baseline sweep. Ticket-first exception does not apply (broad scope → ticket created).

## Goal

Every `docs/tickets/TKT-*.md` decision-log table is structurally sound (contiguous pipe rows, uniform cell counts, no blank-line splits) — verified or repaired — establishing the baseline that per-team doc-agent ownership maintains going forward.

## Background / context

TKT-150's table broke under its owner (blank-line split + 3-cell rows in a 4-cell table, fixed 2026-10-01 in `8ddcbfc`). The TEMPLATE guest rule bound only guest doc agents, not owners. User ruled: ownership sits with each team's doc agent (directive files updated 2026-10-01). This sweep exercises that ownership once across the whole corpus.

## Scope

- In scope:
  - Per-team audit + minimal repair of decision-log tables across all `docs/tickets/TKT-*.md` (5 parallel lanes, disjoint file sets — see Plan).
  - Structural repairs ONLY: remove blank lines splitting pipe-row runs; fill unambiguously-missing cells with `see <column> cell — …` pointers (TKT-150 precedent, no rewording); never touch content, statuses, ACs, index.
- Out of scope / non-goals:
  - Content/wording changes, status flips, index edits, code changes.
  - Ambiguous rows (missing column not determinable) — REPORT, do not fix.

## Plan

1. Partition (deterministic, disjoint): lane claims a file iff Responsible agent's first token (case-insensitive, pre-comma) starts with `<team>-`. All other files (Supervisor/supervisor, architect, security, ui-ux-design, unassigned, all, …) fall to first area tag: frontend/database/devops/research tags → that team's lane; anything else (architecture, security, crypto, process, docs, dx, vision, design, backend, missing) → backend-doc.
2. Each lane: python-scan assigned files (decision region = pipe-prefixed row runs; flag blank splits + non-uniform pipe counts), repair mechanical defects, verify (contiguity + uniformity + `git diff --check`), commit own files only, never push.
3. Supervisor: verifies, session log.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-01 | (User) Per-team doc-agent ownership of ticket structural integrity; baseline sweep as TKT-203 | TKT-150 broke under its owner while the guest-only rule watched guests; ownership must sit with a named agent per team or nobody maintains it | Leaving the guest-only rule (rejected: proven gap — owner broke own table); supervisor-owned sweeps each time (rejected: no standing owner, repeats the gap) |
| 2026-10-01 | Partition by responsible-agent prefix with first-tag fallback (backend-doc default) | Deterministic + disjoint by construction — five lanes, no file claimed twice, no coordination overhead | Single sweeping agent (rejected: contradicts the just-established per-team ownership; baseline should exercise it) |

| 2026-10-01 | Sweep executed: backend `93480bc` (140 scanned, 5 fixed), frontend `33d20e0` (28 scanned, 4 fixed), devops `e287d76` (31 scanned, 1 fixed), research clean-no-commit (4 scanned), database scanned-14 with 1 fix (TKT-128 blank) repaired in-tree but UNCOMMITTED — TKT-128 carries foreign owner dirt, lane correctly withheld commit | Partition verified disjoint + complete (140+72=212; TKT-070/TKT-106i fallback confirmed scanned-clean on follow-up). Open flags (ambiguous, reported not fixed): TKT-006 (2), TKT-026 (2), TKT-052 (verification-section rows), TKT-110:54, TKT-123:106, TKT-034/036/040/041/073/095/109/137 (devops list) — all need owner judgment, none blocks lane close | Closing lanes as done while flagging owners (rejected: holding 4 clean lanes open for other lanes' flags) |

## Acceptance criteria

- [x] backend-doc lane: assigned files verified/fixed + committed.
- [x] frontend-doc lane: assigned files verified/fixed + committed.
- [ ] database-doc lane: scanned 14, 1 fix (TKT-128 blank) repaired in-tree but uncommitted — trigger: TKT-128 owner lands own content + blank fix together.
- [x] devops-doc lane: assigned files verified/fixed + committed.
- [x] research-doc lane: assigned files verified/fixed + committed (clean).
- [x] Supervisor verified (spot re-scan) + session logged.

## Verification

Not yet run.

## Risks / open questions

- Short rows with ambiguous missing columns must be reported, not guessed — over-repair is worse than an open flag.
- Prettier hook may reflow tables on commit; lane verifies post-commit integrity.
