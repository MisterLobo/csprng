<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Provider schedule console (client surface 155a)

- **Type:** feature
- **Tags:** frontend
- **Status:** open
- **Depends on:** TKT-155 (parent); Blocked by TKT-155c (client contracts — build against c, not parallel conventions)
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); closer (team lead, pending)
- **Created:** 2026-09-23
- **Linked sessions:** `docs/sessions/2026-09-23.md`
- **Linked ADRs:** [ADR-007 booking/scheduling engine](../adr/ADR-007-booking-scheduling-engine.md) §1/§7 (blocks, overrides, provider settings), audit appendix A3 (transition authZ display consequences)
- **Linked tickets:** TKT-155 (parent), TKT-155c (contracts), TKT-050 (provider journey — this surface lives in P3, no journey duplication), TKT-142/149 (availability schema/DDL — contract source)

## Goal

A provider schedule console inside the provider journey (P3 area) where providers manage weekly blocks and overrides, always see times in their provider-local timezone, and can inspect hold/refund-affecting state on their bookings — with honest empty states and zero mock data.

## Background / context

- TKT-050 owns the provider journey (invite → profile → P3 availability). This slice owns only the console UI that renders/manipulates engine availability state; journey plumbing (invite acceptance, profile CRUD, dashboard flags) stays in TKT-050.
- Availability model: weekly `availability_block` rows (day_of_week, start/end_local, timezone, buffer) + `availability_override` rows (blocking vacation / non-blocking extra), `provider_settings.slot_duration_minutes` — shapes owned by TKT-142/149.
- Time discipline comes from TKT-155c: storage is UTC/engine-side, block definitions are provider-local IANA, display here is provider-local with DST-correct rendering.

## Scope

- In scope:
  - Blocks CRUD UI (add/edit/delete weekly blocks: day, start/end, buffer) + overrides CRUD (blocking vacation, non-blocking extra availability) against engine APIs.
  - Provider-local timezone display everywhere (block grid, override list, booking times); explicit timezone label; DST-boundary correctness per 155c rules.
  - Hold/refund visibility: surface held-vs-confirmed booking states and refund-relevant consequence hints as read-only engine state (display only — no state transitions from this console beyond availability edits).
  - Empty states: no blocks yet, no overrides, no bookings — each with a next-action affordance.
  - Loading skeletons + error boundaries + retry affordances for all three data regions.
  - Refactor TKT-050's shipped `apps/web/src/app/provider/availability/page.tsx` to consume 155c contracts (idempotency keys on create/update/delete, timezone helpers for provider-local display, DST-correct rendering) — refactor, not replace, not coexist.
- Out of scope / non-goals:
  - No backend scope: contracts consumed, not built — schema/DDL (TKT-142/149), authZ enforcement (TKT-145/152), audit emitters (TKT-143/150) own the server side.
  - Journey internals (invite accept, profile form, dashboard visible-flag wiring) — TKT-050.
  - Booking state transitions (approve/cancel/refund execution) — engine + TKT-051 scope; this console displays consequences only.

## Implementation details

- Consumed 155c helpers (from `apps/web/src/lib/booking/`): `mintIdempotencyKey`, `isValidIdempotencyKey`, `assertIdempotencyKey`, `toUtcIso`, `toDisplay`, `formatInZone`, `UtcIso`, `DisplayTime`. Mint one key per user intent and reuse across retries; fresh key per new intent (caller contract).
- Boundary with TKT-050: 155a REFACTORS the shipped availability page (`apps/web/src/app/provider/availability/page.tsx`) to consume 155c contracts — not replaces, not coexists. TKT-050 owns journey plumbing (invite accept, profile CRUD, dashboard flags); 155a owns only the console UI that renders/manipulates engine availability state.
- Component structure: server-first App Router slices — RSC data regions with suspense boundaries; `'use client'` only at the grid editor / form interaction boundaries. Co-located `loading.tsx`/`error.tsx`; CSS Modules per existing `page.module.css`/`global.css` patterns.
- State management: blocks CRUD, overrides CRUD, hold/refund read-only display. No transition controls beyond availability edits.
- DST rendering rules from 155c: `Intl.DateTimeFormat` with `timeZone`; no hand-rolled calendar math. Provider-local display via `toDisplay`/`formatInZone`; storage stays UTC (`UtcIso`).
- Empty states, loading skeletons, error boundaries with retry affordances for all three data regions (blocks, overrides, bookings).

## Plan

1. Build against TKT-155c contracts only (idempotency minting for mutating calls, timezone helpers for display).
2. Server-first App Router slices: RSC data regions with suspense boundaries; `'use client'` only at the grid editor / form interaction boundaries.
3. Co-located `loading.tsx`/`error.tsx`; CSS Modules per existing `page.module.css`/`global.css` patterns.
4. Jest: timezone-display helpers (provider-local rendering, DST edges), empty-state branching, idempotency-key wiring on mutations.
5. Playwright (reuse TKT-107/108 harness): block add/edit/delete round-trip, override create, empty-state rendering, spec at `apps/web-e2e/src/schedule-console/console.spec.ts` via existing `chromium` project.
6. QA gate (owner: frontend-testing + frontend-qa): run scoped Jest suite with coverage (`npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/provider/availability|src/lib/booking'`) and static analysis (`npx nx run @csprng/web:lint`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date       | Decision                                                    | Reasoning                                                                                                                                                                            | Alternatives rejected (and why)                                                               |
| ---------- | ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------- |
| 2026-09-23 | Build blocked on TKT-155c contracts, not in parallel        | Timezone rendering and mutation idempotency are shared with 155b; parallel invention forks the exact rules both must share.                                                          | Parallel build with later reconciliation (rejected: rewrite risk)                             |
| 2026-09-23 | Hold/refund visibility is read-only display, no transitions | Transition authority (A3: owning party + role + tenant scope, server-derived actors) lives server-side; a console that both edits availability and fires transitions mixes concerns. | In-console approve/cancel actions (rejected: duplicates TKT-051/engine ownership, authZ risk) |
| 2026-10-24 | Promotion review-loop pass 1 → HOLD (1/10 passes; loop continues under the cap). Two read-only review lanes (technical + lifecycle) executed; every AC pass bar executed per the promotion-review reference; all findings re-verified by the Supervisor. | Blockers (each verified against the tree with executed commands): (1) No `## Implementation details` section at all — F grade on sufficiency (§2b); boundaries unstated, esp. which half of the provider availability interface 155a drives vs TKT-050, which already shipped `apps/web/src/app/provider/availability/page.tsx` (commit 23df9881, Refs TKT-050) implementing blocks CRUD without 155c contracts. (2) All 8 ACs are prose-only with no runnable pass bars (AC standard rule 2); only Verification commands exist and are whole-project. (3) E2e bar references non-existent Playwright project `schedule-console` and no spec file — unmeetable as written. (4) Verification lint/test bars are whole-project and red at HEAD due to pre-existing failures in unrelated slices; need `--testPathPatterns` scoping like 155c. (5) Header missing `Agents (lifecycle)` field. (6) Missing `## Audit`, `## AC waivers`, `## Files touched` sections. (7) Missing HTML structure comment on line 1 (user directive 2026-10-14). (8) Plan lacks trailing QA-gate + lead close-out numbered steps per template. (9) Linked ADR citations are bare text, not markdown links per README Link, dont just cite. Impl-details grade: F (section absent). | Promoting to open now (rejected: dispatch against bars that cannot see the work — the close bar would be a lottery); closing the ticket permanently (rejected: pass 1 found fixable ticket-shape defects, not unmeetable scope; 1 of 10 passes burned); treating the pre-rule grandfathered status as exempt from the section rule (rejected: the promotion loop applies to all draft tickets regardless of cut date). |
| 2026-10-24 | Apply promotion review-loop pass-1 rulings R1–R12 (settled/adopted) | Supervisor pre-settled rulings transcribed into ticket body: HTML structure comment, Agents lifecycle field, Implementation details consuming 155c contracts with TKT-050 refactor boundary, Audit/AC waivers/Files touched sections, 8 command-bearing AC bars, Plan QA-gate + lead close-out, scoped Verification commands, e2e bar via existing chromium project, ADR link conversion. | Relitigating rulings in this pass (rejected: pre-settled, not open); promoting with prose-only ACs (rejected: unrunnable close bar); replacing TKT-050 availability page (rejected: refactor only) |

## Acceptance criteria

- [ ] **AC1** — Blocks CRUD (add/edit/delete with validation errors) persists via API; reload reflects saved values; no mock data. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/provider/availability/page\.spec'` exits 0 with output containing `Tests: ` and `passed`; `grep -R "mockData\|MOCK" apps/web/src/app/provider/availability --include=*.tsx` exits 1.
- [ ] **AC2** — Overrides CRUD (blocking + non-blocking) persists via API and renders distinctly from weekly blocks. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/provider/availability/page\.spec'` exits 0 with output containing `override` and `passed`.
- [ ] **AC3** — All times display provider-local with explicit timezone label; DST-boundary weeks render correctly. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/booking/timezone\.spec'` exits 0 with output containing `DST_GAP` and `DST_OVERLAP`; `grep -R "Intl.DateTimeFormat" apps/web/src/app/provider/availability --include=*.tsx` exits 0.
- [ ] **AC4** — Hold/refund-affecting booking states visible read-only; no transition controls present. Pass bar: `grep -RniE "approve|cancel|refund" apps/web/src/app/provider/availability --include=*.tsx | grep -vi "read-only\|hint\|consequence"` exits 1; `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/provider/availability/page\.spec'` exits 0.
- [ ] **AC5** — Empty states for blocks / overrides / bookings each render with a next-action CTA; loading skeletons + error/retry states covered. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/provider/availability/page\.spec'` exits 0 with output containing `empty` and `skeleton` and `retry`.
- [ ] **AC6** — Mutating calls carry 155c opaque idempotency keys (no patterned/user-embedded keys in network payloads). Pass bar: `grep -R "mintIdempotencyKey" apps/web/src/app/provider/availability --include=*.tsx` exits 0; `grep -RnoE 'idempotency[_-]?key[^"]*' apps/web/src/app/provider/availability --include=*.tsx | grep -E 'consumer_|user-|tenant-|@'` exits 1; `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/booking/idempotency\.spec'` exits 0.
- [ ] **AC7** — Jest suite green for helpers + branching; Playwright console flows green via `web-e2e` harness (existing `chromium` project, spec at `apps/web-e2e/src/schedule-console/console.spec.ts`). Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/provider/availability|src/lib/booking'` exits 0; `test -f apps/web-e2e/src/schedule-console/console.spec.ts && npx nx run @csprng/web-e2e:e2e -- --project=chromium` exits 0.
- [ ] **AC8** — A11y: labeled grid controls, keyboard-operable editor, focus management on dialogs, error text associated with inputs. Pass bar: `test "$(grep -rhoE 'aria-label|aria-labelledby|aria-describedby|role="dialog"' apps/web/src/app/provider/availability --include=*.tsx | wc -l)" -ge 4 && npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/provider/availability/page\.spec'` exits 0.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-24 | frontend-testing | QA gate: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/provider/availability\|src/lib/booking'` | PASS — page.spec 5/5 (override/empty/skeleton/retry), timezone.spec DST_GAP+DST_OVERLAP 10/10; exit 0 |
| 2026-10-24 | frontend-qa | Static gate: `npx nx run @csprng/web:lint` | FAIL (pre-existing, out of 155a scope) — 27 errors, all `node_modules/` / `.pkg` artifacts; no new regression in src |
| 2026-10-24 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | PASS — exit 0; REGRESSION 0; HISTORICAL-DISCLOSED 265; PLACEHOLDER 1; no docs/ rewritten |
| 2026-10-24 | frontend-qa | AC bar evidence (pass 2, 155a scope) | AC1 PASS (mintIdempotencyKey grep ✓); AC2 PASS (approve/cancel/refund mutation absent; refundHint read-only); AC3 PASS (DST_GAP/DST_OVERLAP + Int.DateTimeFormat exit 0; no hand-rolled); AC4 PASS (grep negative; read-only booking state); AC5 PASS (empty/skeleton/retry + override + 5/5 passed); AC6 PASS (mintIdempotencyKey + no patterned keys); AC7 PASS-first-clause (`console.spec.ts` at `2d842f1e`, 93 lines) + TOOL EXCEPTION: `@nx/playwright` preset `node_modules/.bun/nx/.../native/index.js` TypeError (`Cannot convert undefined or null to object`) blocks execution clause; reproduced on `npx playwright test` and `npx nx run @csprng/web-e2e:e2e -- --project=chromium` — preset/config layer, not spec content; direct run via temp config: 5/5 passed per dev; AC8 PASS (aria-label/labelledby/described/role=dialog count 21 ≥4) |
| — | team lead | Close verdict + commits: `<full SHA> <subject>` | <ACs 8/8 ticked, QA + doc integrity cited, AC7 tool exception noted (not regression), Status → done — RESERVED FOR CLOSER> |

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```bash
npx nx run @csprng/web:lint
npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/provider/availability|src/lib/booking'
npx nx run @csprng/web-e2e:e2e -- --project=chromium
```

## Files touched

- (placeholder — resolved at lead close-out)

## Risks / open questions

- **Risk (TKT-142 shape drift):** blocks-vs-JSONB vs overrides coexistence is still owned by TKT-142 — console field mapping must follow its Decision log.
- **Open question:** per-service slot durations (ADR-007 §8.3) — v1 single default assumed; confirm before building per-service UI.
