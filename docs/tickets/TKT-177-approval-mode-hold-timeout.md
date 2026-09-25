# Ticket: Approval mode + 2h hold timeout

- **Type:** feature
- **Tags:** backend, database
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-25
- **Linked sessions:** `docs/sessions/2026-09-25.md`
- **Depends on:** TKT-142 (schema shape, done), TKT-149 (availability DDL, done)
- **Related:** TKT-145 (allowlist for new keys), TKT-143 (row-5 auto-path amendment), TKT-155b (hold-countdown UX), TKT-158 (reschedule grace), TKT-164 (slot-duration floor — separate value, do not conflate)

## Goal

Bookings auto-confirm by default with per-provider opt-in to approval-only, scoped global + per-block (block wins, NULL inherits), and the `PENDING → HELD` hold timeout is 2h (120 min) — all live in code, seeds, and specs with tests proving resolution, pinning, and precedence.

## Background / context

Product decisions recorded `docs/sessions/2026-09-25.md` (20:47 hold-timeout 2h; 20:54 approval-mode two-level + pin-at-hold): auto-confirm is `HELD → CONFIRMED` with `actor_type=system` + `auto_approved` trigger (state kept, actor split); the shipped `15` hold literal is attributed to the `slot_duration_minutes` 15-literal, not policy; `slot_duration_minutes = 15` stays. Related: ADR-007 §2.3/A3, TKT-142:75 + ADR-007:824 (now answered).

## Scope

- In scope:
  - `ProviderSettings.approval_mode` (`auto` | `manual`, default `auto`) + nullable `AvailabilityBlock.approval_mode` (NULL = inherit; block non-NULL wins, else global).
  - Hold default 15 → 120 (`availability.go` + seeds; `slot_duration_minutes` untouched).
  - Pin-at-hold resolution (`PENDING → HELD` locks mode; `approval_source: provider | block` in hold path for audit/disputes).
  - Spec hunks: TKT-145 allowlist amendment (new keys, else atomic-422 rejects), TKT-143 row-5 auto-path amendment (system actor + `auto_approved` trigger).
  - Tests: resolution/precedence/pinning unit + integration through hold path; 48h manual window unchanged (regression test).
- Out of scope / non-goals:
  - Per-service granularity (future extension, no state changes).
  - Block-editor UX (TKT-155a surface work; show inherit state explicitly when built).
  - Audit emitter wiring itself (TKT-150, HOLD) and notification transport (TKT-151).
  - Live money movement (TKT-156 lane).

## Plan

1. Bun models first per migration-policy (settings key + nullable block column) → `TenantModels()` → `migrate diff` → model + SQL same commit; seeds to 120 / `auto`.
2. Hold-path resolution + pinning + `approval_source`; manual path keeps 48h window (regression test).
3. Spec amendments (TKT-145 allowlist, TKT-143 row-5) in the same slice; QA gates per ticket-first (tests + `go vet`, ≥60% touched `internal/`).

## Decision log (reasoning required)

| Date       | Decision                                                               | Reasoning                                                                                                                                                    | Alternatives rejected (and why)                                                                                                               |
| ---------- | ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-25 | Cut as draft build ticket carrying the 20:47 + 20:54 product decisions | No open ticket owns approval-mode/hold-timeout code (149/145 done-sealed, 154/153 wrong slices); one atomic slice keeps model + SQL + seeds + specs together | Folding into TKT-154/153 (rejected: unrelated slices, blurs ownership); splitting mode vs timeout (rejected: same hold-path code, one review) |
| 2026-09-25 | Keep `HELD`, auto path = system-actor `HELD → CONFIRMED`               | Preserves refund/no-show attribution and one-row-per-transition audit; manual path untouched                                                                 | Skipping `HELD` (rejected: collapses pending/confirmed, breaks attribution)                                                                   |
| 2026-09-25 | Block-wins precedence with NULL-inherit; pin at hold time              | Covers peak/off-peak curation without new states; mid-flight flips must not reroute live holds (predictability + reconstructibility)                         | Third inherit mode value (rejected: NULL already means inherit); live re-resolution (rejected: nondeterministic fate)                         |

## Acceptance criteria

- [ ] `approval_mode` global + per-block override live with block-wins/NULL-inherit proven by tests.
- [ ] Hold timeout 120 min live (seeds + default); `slot_duration_minutes` still 15.
- [ ] Pin-at-hold proven (mid-flight flip does not reroute); `approval_source` recorded.
- [ ] TKT-145 allowlist + TKT-143 row-5 amendments recorded; `go test` + `go vet` gates green on touched packages.

## Verification

Not yet run (draft; no code).

## Risks / open questions

- Commit hold stands — slice builds uncommitted until lifted; landing order after 154/153 merges to avoid migration-sequence conflicts.
- Manual-only providers concentrate `HELD → EXPIRED` 48h volume; no-show exposure rises for auto providers (business risk, not technical).
