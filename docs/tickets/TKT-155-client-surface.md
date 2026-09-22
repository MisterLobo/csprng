# Ticket: Client surface for the scheduling engine (parent)

- **Type:** feature
- **Tags:** frontend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Created:** 2026-09-23
- **Linked sessions:** `docs/sessions/2026-09-23.md`
- **Linked ADRs:** [ADR-007 booking/scheduling engine](../adr/ADR-007-booking-scheduling-engine.md) (incl. 2026-09-22 audit appendix A1–A6)
- **Linked tickets:** TKT-050 (provider journey), TKT-051 (client journey), TKT-107/108 (e2e harness), engine lane TKT-142–TKT-154; visual precedent: TKT-044 (onboarding mockups), TKT-096 (front-door mockups), TKT-092 (admin/ops console mockups) — behavior specified here, visuals live there (a dedicated booking-mockups ticket may follow as TKT-155e)

## Goal

Shippable booking product motion on top of the scheduling engine: a provider schedule console, a consumer booking UX, shared client contracts (idempotency + timezone discipline), and notifications display covered by booking e2e — all rendering engine state correctly with no backend scope (engine tickets own the server side).

## Background / context

- The engine lane (TKT-142–TKT-154) owns the server side: schema reconciliation + DDL build (142/149), audit emitters (143/150), notification transport (144/151), config authZ (145/152), retention (146), query hardening (147/153), PK sweep (148/154). This group consumes those contracts; it builds no API, migration, or workflow.
- Journey owners already exist: TKT-050 (provider invite → profile → availability) and TKT-051 (client signup → discovery → first booking). This group adds the client-surface slices that sit inside those journeys — link them, don't duplicate them.
- Binding client rules come from the ADR-007 audit appendix: transition authZ preconditions + server-derived `cancelledBy` (A3), blinding baseline (A4), opaque-random idempotency keys with no user refs (A6), PaymentIntent webhook semantics (A1), UTC API + consumer-side display conversion with IANA DST handling (§1, §7.7).
- E2E precedent: TKT-107 (auth flow browser tests, `apps/web-e2e/`) and TKT-108 (Serenity WASM integration test) establish the Playwright harness this group reuses.
- Neighbor context (not a dependency): TKT-106h (search DB schema) touches adjacent availability querying; track for shape drift only.

## Scope

- In scope:
  - Phase map + sequencing for children a–d (below); frontend-lead review of each child for App Router discipline, a11y, and performance budgets.
  - Closing gate: parent closes only when all four children close (or defer explicitly with follow-ups).
- Out of scope / non-goals:
  - Any backend scope: APIs, migrations, Temporal workflows, webhook handlers, notification transport — engine lane TKT-142–TKT-154 owns those.
  - Journey internals (invite issuance, auth flows, discovery ranking) — TKT-050/TKT-051 own those.

## Plan

1. **Phase c first — client contracts (TKT-155c):** land opaque-random idempotency minting + timezone discipline (storage vs display vs DST) with negative tests. Nothing in a/b builds until c's contract is accepted.
2. **Phases a + b in parallel against c — provider console (TKT-155a) + consumer booking UX (TKT-155b):** build strictly against c contracts and engine/journey APIs; no parallel private conventions.
3. **Phase d last — notifications display + booking e2e (TKT-155d):** needs a/b surfaces plus the TKT-107/108 harness; auth + booking + hold-expiry Playwright paths.
4. **frontend-lead:** review each child close (slices defined, files changed, verification evidence, a11y/perf notes); close parent when children close.

## Decision log (reasoning required)

| Date       | Decision                                                     | Reasoning                                                                                                                                                                             | Alternatives rejected (and why)                                                                       |
| ---------- | ------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| 2026-09-23 | Contracts (c) before surfaces (a/b); e2e (d) last            | a/b both depend on identical idempotency + timezone rules; building surfaces first guarantees two divergent implementations and a reconciling rewrite. d needs live surfaces to test. | Parallel a/b/c with post-hoc reconciliation (rejected: doubles timezone/DST bug surface, rewrites UI) |
| 2026-09-23 | No backend scope in this group; engine lane owns server side | Splits review cleanly (frontend-lead here, backend-lead there) and prevents duplicate contract authorship; client consumes typed contracts, never invents them.                       | Full-stack slices per child (rejected: duplicates engine lane ownership, splits authZ accountability) |
| 2026-09-23 | Link TKT-050/051 journeys instead of duplicating             | Journey tickets already own invite/auth/discovery scope and sequencing; duplication would fork acceptance criteria for the same pages.                                                | Re-specifying journey pages here (rejected: two owners for one page, divergent ACs)                   |

## Acceptance criteria

- [ ] TKT-155c accepted (contracts + negative tests green) before TKT-155a/b build starts (sequencing recorded in Decision log).
- [ ] TKT-155a, 155b, 155c, 155d each closed by their own ACs/gates; no backend scope leaked into any child.
- [ ] Parent closes only when all children close (or explicit deferral follow-ups filed).

## Verification

- Index + file contiguity: `ls docs/tickets/ | grep TKT-155`; `git show --stat HEAD` shows 5 new files + index (one logical group).
- Per-child verification evidence lives in each child ticket.

## Risks / open questions

- **Risk (engine drift):** availability shapes (TKT-142), authZ matrix (TKT-145/152), notification transport (TKT-144/151) are still moving — a/b/d must track those Decision logs; contract drift breaks surfaces silently.
- **Risk (timeout-value contradiction):** ADR-007 ruled-outstanding item (15min vs 2h hold timeout) directly affects the 155b hold-countdown UX — needs architect ruling before b finalizes countdown copy.
- **Open question:** provisional-guest "enter-now-join-later" CTA placement (155b hooks) — where decided is still open; b ships hooks, not the final product decision.
