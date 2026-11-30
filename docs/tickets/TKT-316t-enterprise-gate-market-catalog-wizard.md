<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316t — Enterprise gating on the market-catalog wizard (post-316q park) (child of TKT-316; sibling of TKT-316q)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** draft
- **Responsible agent:** frontend-dev (implementer at dispatch); owner ui-ux-design for the gate-rendering ruling
- **Agents (lifecycle):** architect (author/cutter, 2026-11-17); ui-ux-design (ruling on gate shape at dispatch — restore / retire / parked seam); frontend-dev (implementer); frontend-lead (QA code review); project-manager (index mirror)
- **Created:** 2026-11-17
- **Created at HEAD:** `d970fc234f34cb570de28bb73b6f1f75ba6ad0cf4e`
- **Linked ADRs:** [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — **accepted** (the wizard itself; this ticket changes nothing about it; it concerns a product gate dropped during 316q and now parked by user ruling)
- **Depends on:** TKT-316q (`open`) — the lane whose un-ruled removal triggered this cut
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)

> **Priority justification (P3).** The removal is real but nothing breaks on any path; the question is a product/marketing ruling about who sees the wizard pre-launch. Below P2 because no server surface is reachable differently because of it; above P4 because the flip of 316q rides this parking being recorded.

## Goal

Track the one un-ruled product act shipped by TKT-316q: the TKT-371 stub's enterprise-only gate (the wizard visible only for enterprise-tier tenants) was removed during the 316q page build's extension of the stub. The user ruled (in-session 2026-11-17): **park** — i.e., the removal stands until a future dispatch rules restore / keep / tie to a sibling capability. This ticket is the park itself: it owns the ruling ceremony, not a silent revert.

## Scope

In scope — exactly these acts, no more:

1. **Ruling at dispatch** — ui-ux-design + product jointly produce the dispatch-time fold proposal naming the gate's intended final shape (three candidates, openly labeled): **(A)** restore the stub's enterprise gate byte-for-byte semantics (visible landing announcement + waitlist for non-eligible plans, no wizard access), **(B)** keep the removal as a deliberate permanent product act (`market-catalog` merges into the standard tenant-admin flow — gate NEVER returns; copy debt paid via a follow-on note), **(C)** a timed/announced rollout seam (invite-list or cohort flag, gated inside the journey store, no plan-tier gate) — the ruling act itself is the user's, this ticket only preps the three options with evidence on how the stub behaved and what the removal changed.
2. **The gate bytes for the ruled shape** — restore: wholesale restore of the gate elements deleted at `2ad35c8e6` (the `isEnterprise` branch, `market-upsell` block, tier-chip stubs) on top of the current page; keep: a docs/decision-log note referencing this ticket and the ruling ceremony; flag: journey-store cohort flag + gate reads it (byte surface pinned at dispatch).
3. **Tests** — the ruled shape must land with tests asserting the ruled behaviour byte-exactly; no test for the removed-content question until dispatch rules.
4. **Session record** — the dispatch records the outcome with the user ruling quoted verbatim.

Out of scope / non-goals: any journey-wide gating changes; any other tenant-onboard page; any change to the market-catalog wizard itself (the wizard stays exactly as 316q ships it); any registry/cohort service build-out for (C) before dispatch rules it; any marketing review.

## Acceptance criteria

- [ ] **AC1 — ruling recorded.** Dispatch carries the user's explicit ruling worded verbatim (restore / keep / flag); follow-through matches the ruling exactly; no speculative fallback.
- [ ] **AC2 — bytes match ruling.** The landed diff implements exactly the ruled shape; for restore, the decorator tree downstream of the ruled gate renders identically to the TKT-371 stub posture for ineligible personas.
- [ ] **AC3 — tests pin the ruled shape.** Per-branch specs assert eligible / ineligible rendering for the ruled shape; no spec without a matching ruling branch.
- [ ] **AC4 — nothing else moves.** Diff over this ticket's paths carries the ruled shape and the record only; no drive-by hunks; `git diff --name-only` at close shows exactly the page file + spec file (+ small docs rows).

## Risks / open questions

- The original TKT-371 stub's gate byte material is `git show 2ad35c8e6^:apps/admin/src/app/tenant-onboard/market-catalog/page.tsx` — free for the restoring route; no archaeology required.
- (C) flag route implies product-ownership of a cohort definition service; it does NOT exist yet anywhere in the tree at HEAD — any (C) ruling must either scope it explicitly into its own dispatch or rule it impossible now.
- The flip of TKT-316q surfaces this act explicitly; nothing here reads as absorbing the removal by silence.

## Implementation details

Cut at dispatch by ruling; not implemented at cut time.

## Verification

- `cd apps/admin && npx tsc --noEmit` — exit 0 (at close time)
- `cd apps/admin && npx jest` — full suite exit 0 (at close time)

## Audit

| Date | Owner | Gate | Result + refs |
| ---- | ----- | ---- | ------------- |
| (pending) | (pending) | Pre-flight loop (two read-only halves) + dispatch ruling (user) | owed at dispatch |

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-17 | **Cut — park issued by user ruling (in-session, 'F-5: park'): the un-ruled enterprise-gate removal from TKT-316q is parked by explicit ruling, never absorbed; the path forward rides this ticket's dispatch** | The 2026-11-17 316q page build's removal canonicalised nothing; the F-5 brief filed at the frontend-lead A-floor re-review must resolve through named choice, not silence. Frontend-lead classified the removal as a MEDIUM-HIGH un-ruled product act; security re-scored UNCHANGEDMEDIUM-HIGH; both flagged that the flip must surface it. Parking here binds the surface: one of the three shapes (A/B/C) is ruled at dispatch and lands as the "ruled outcome" row, closing the act. | Reverting the removal in-flight under 316q (rejected — user ruled park, not revert; park is its own traceable ticket, not a same-day fix); holding 316q hostage to F-5 further propagation (rejected — the ruling unblocks the flip; this ticket inherits the open question); silent absorption (rejected — a money-path product change stays named forever in this log). |
