<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316e — Tenant-admin onboard — Booking-fee settings page (config stub until TKT-316f)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** frontend-dev (implementer 2026-11-13 — landed bca7535e2); frontend-testing (not dispatched as a separate lane — the closer's QA-stage review re-ran jest/tsc/eslint read-only at HEAD, exit 0); frontend-qa (not dispatched separately — QA-stage code review performed by frontend-lead, grade A); frontend-lead (QA-stage code review 2026-11-13 — grade A, seven criteria; closer 2026-11-13 — ACs ticked, Status flipped)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) — family governor; this ticket is Slice E (new), a sibling of Slices A–D.
- **Depends on:** TKT-316f (schema + contract + live wiring) for persistence; this ticket stubs the page until 316f lands.
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — the carrier the page rides; [ADR-007](../adr/ADR-007-booking-scheduling-engine.md) — booking engine whose deposits the fee applies to; [ADR-008](../adr/ADR-008-payment-provider.md) — Stripe manual capture; [ADR-034](../adr/ADR-034-client-state-architecture.md) — client-state posture (bounded zustand store for the page's form state; no API cache, no tenant query — D3 blocks tenant keys today).

## Goal

A production page at `apps/admin/src/app/tenant-onboard/fees/page.tsx` lets the tenant-admin pick the booking-fee policy: **application mode** (`commission` — deducted from the tenant's payout, the Stripe Connect app-fee model; `surcharge` — an additional charge on top of the session price paid by the booker) and **value kind** (`percent` — a percentage of the booking deposit base; `fixed` — a fixed amount) plus a **value**; Save is explicitly a no-op with a stub notice until TKT-316f wires the live config through the frozen client and the `PATCH /v1/tenants/{slug}` contract. The stub notice names TKT-316f and says "not persisted yet".

## Background / context

- Nothing about this config exists: `PatchTenantRequest` carries no fee fields, the frozen client has no fee endpoint, the tenant Bun model has no fee columns, and no mockup authorised a page. The user ruling 2026-11-12 defines the feature: **fee application (commission vs surcharge) and value kind (percent vs fixed)** on the tenant-admin onboard surface.
- The stub posture mirrors TKT-316b/c/d (honest stubs — never fabricated live state); TKT-316f carries the backend contract, migration, ops forward, and admin-client widen, plus the stub→live flip on this page (one focused edit, same file).

## Scope

- In scope:
  - `apps/admin/src/app/tenant-onboard/fees/page.tsx` — client component ('use client'), tenant-origin-only, following the established slice conventions (`?slug=` selection; `useSearchParams`; `wizard-ui` classes; `handleTenantJourneyError` NOT required here — no fetch in this slice).
  - Fields:
    - `feeApplication`: segmented radio — `commission` ("Commission — deducted from your payout (like Stripe app fees)") · `surcharge` ("Surcharge — added to the booker's price on top of the session fee").
    - `feeKind`: segmented radio — `percent` ("Percentage of the booking deposit") · `fixed` ("Fixed amount in the tenant's currency").
    - `feeValue`: numeric input — percent values 0–100 inclusive; fixed values 0–999 999 999.99 (two decimals); non-negative; empty = 0 (a draft state, harmless).
    - Save button + "Restore defaults" (commission / percent / 0) button.
  - Bounded ephemeral state per ADR-034: one feature-local instance-scoped zustand store (`useFinanceUiStore`, mirroring `calendar/store.ts` / `stripe/store.ts`) holding the four values + a `notice` string; disabled inputs revert on `reset()`; nothing persisted; no `fetch`; no `localStorage`/`sessionStorage`/`document.cookie` (greps = 0).
  - Stub notice: persistent banner naming TKT-316e by number and TKT-316f as "the ticket that will wire this to the live config" — wording pinned: `"Not persisted — TKT-316f wires this to the live fee config (this page is the stub)."` No active-fetch surface exists; Save renders the same stub notice instead of calling `patchTenant`.
  - Jest spec alongside the page: store semantics (toggles, feeValue clamps at bounds), save no-ops without any fetch (spy), stub notice text present, restore-defaults resets to (commission, percent, 0).
- Out of scope / non-goals:
  - Any network call; any persistence; any contract widen (`patchTenant` stays untouched in this ticket); any payment-path wiring (the fee is inert until TKT-316f+ wire it — and the charge pipeline itself is out of 316f's scope too, see that ticket).
  - `/onboarding/*` (B1 wizard, bootstrap perimeter); the `tenant-onboard` gate already owns the perimeter.
  - Changes to billing page, settings page, any other page.

## Implementation details

Concrete, implementer-facing steps — verbatim where feasible.

1. Route files to create:
   - `apps/admin/src/app/tenant-onboard/fees/page.tsx` — `'use client'`, mirrors the `billing/page.tsx` skeleton in this family (same Suspense wrapper, same `wz*` classes, `useSearchParams` for `?slug=`, support `handleTenantJourneyError` if wiring lands later).
   - `apps/admin/src/app/tenant-onboard/fees/store.ts` — instance-scoped zustand store (ADR-034 D1/D5): shape = `{ application: 'commission' | 'surcharge'; kind: 'percent' | 'fixed'; value: number; notice: string; setApplication; setKind; setValue; reset }`.
   - `apps/admin/src/app/tenant-onboard/fees/page.spec.tsx` — jest spec; covers store bounds (percent clamp 0–100, fixed validate `^\d{1,8}(\.\d{1,2})?$`), toggle rendering, stub notice text, no fetch() call.
2. Page contract: see `## Scope` — commission / surcharge application axis; percent / fixed kind axis; numeric value capped by kind's own rule (100 for percent; uncapped for fixed).
3. Stub posture: NO `"@tanstack/react-query"` import, NO `tenantJourneyApi.patchTenant` call, NO `patchTenant` anywhere in the file.
4. Verdict visual freshens: the stub notice text `"Not persisted — TKT-316f wires this to the live fee config (this page is the stub)."` appears verbatim at the top of the page.
5. Save button: render disabled with `disabled` attribute, `title="TKT-316f..."` and `aria-disabled` set. On click it displays the same stub notice (no fetch, no navigation).
6. No new dependencies; no `package.json` change; reuse wizard-ui + ADR-034 instance-scoped store pattern.
7. AC bars (see `## Acceptance criteria`): the grep bars here point at this page only — do not change AC texts in the file.
8. It must NOT call the ops backend. It must NOT import `tenantJourneyApi`. It must NOT set any env var (no NEXT_PUBLIC_TENANT_*).

## Acceptance criteria

- [x] AC1 — Route exists: `test -f apps/admin/src/app/tenant-onboard/fees/page.tsx && echo routes-ok` prints `routes-ok`.
- [x] AC2 — Zero network calls / zero storage writes: `grep -rn "fetch(" apps/admin/src/app/tenant-onboard/fees/ | wc -l` prints `0` and `grep -rni "localStorage\|sessionStorage\|document.cookie" apps/admin/src/app/tenant-onboard/fees/ | wc -l` prints `0`.
- [x] AC3 — Bounded store: `ls apps/admin/src/app/tenant-onboard/fees/store.ts && grep -c "createStore" apps/admin/src/app/tenant-onboard/fees/store.ts` prints `1` (only the instance store; no module-level `create`); `grep -rn "create(" apps/admin/src/app/tenant-onboard/fees/ | grep -v store.ts | wc -l` prints `0`.
- [x] AC4 — Stub notice pinned: `grep -c "TKT-316f" apps/admin/src/app/tenant-onboard/fees/page.tsx` prints `>= 1`.
- [x] AC5 — Model bounds: `grep -rni "commission\|surcharge" apps/admin/src/app/tenant-onboard/fees/page.tsx | wc -l` prints `>= 2` and `grep -rni "percent\|fixed" apps/admin/src/app/tenant-onboard/fees/page.tsx | wc -l` prints `>= 2`.
- [x] AC6 — Scoped tests green: `(cd apps/admin && npx jest --runInBand src/app/tenant-onboard/fees)` exits `0`.
- [x] AC7 — Typecheck green: `(cd apps/admin && npx tsc --noEmit)` exits `0`.
- [x] AC8 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0`.
- [x] AC9 — Gate stays consistent: `grep -c "tenant-onboard" apps/admin/src/middleware.ts` prints `>= 1` (unchanged; this ticket does not edit the middleware).

| 2026-11-13 | Supervisor (user directive — review-promote) | docs-only; flips `Status: draft → open` and records the promotion | **NOT A VERDICT on code; this row records promotion only, not QA.** Pre-flight halves at HEAD: security ACCEPT B+ (floor met; evidence `file:line` carried in the ticket verdict files — the security verdict is at `/tmp/opencode/tkt-316e-security-preflight.md`); frontend-lead ACCEPT at floor (C Substance B−) (evidence at `/tmp/opencode/tkt-316e-frontend-lead-preflight.md`). Implementation landed at `bca7535e2` (pathspec-limited commit; both halves accepted on the same HEAD terms). The promotion resolves the pre-flight gate only. The ticket remains un-executed for: closer QA-stage code review of `bca7535e`, AC ticking, closer flip draft → open → done, parent TKT-316 child-map row, AC cross-check; AC boxes stay `- [ ]` until the closer dispatch runs them. Refs: TKT-316e. |

## Plan

1. Cut `draft`; promotion pre-flight; build the page + store + spec; gates; merge in TKT-316a-style flow; the stub→live flip happens inside TKT-316f (its scope row edits this same `fees/page.tsx`).
2. `fetch(` stays 0 in this slice by construction; jest + tsc gates (AC6/AC7); eslint clean on the touched path.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Stub page now; live wiring later in TKT-316f | User ruling 2026-11-12: "B now + paired backend ticket TKT-316f". The fee model is (application, kind, value); persistence requires schema+migration+proto+svc+ops+admin-client — too much for this slice without fanning out blast radius. Honest stub mirrors TKT-316b/c/d discipline. | Immediate live wiring inside this ticket (rejected: drags migration/contract/svc/fetch fanning into the UI ticket; unreviewable in one lane). |
| 2026-11-12 | Application semantics pinned: commission = deducted from the tenant's payout (Stripe Connect app-fee class), surcharge = added on top of the session price paid by the booker | User wording 2026-11-12: "fees are commission or additional charges on top of the session price". Stripe Connect precedent pins commission; surcharge is the complementary client-facing class. | One fee "mode" only (rejected: two distinct payout paths diverge later and cannot be expressed). |
| 2026-11-12 | Value kind pinned: percent | User wording 2026-11-12: "whether percent or fixed amount/value". Percent mode allows 0–100 inclusive; fixed carries up to two decimals in the tenant's currency (structurally `decimal(10,2)` later — 316f). | Only percent (rejected: floor; flat fee models are common booking-fee patterns). |
| 2026-11-12 | Instance-scoped feature store (mirrors `integrations/stripe/store.ts` + ADR-034) | ADR-034 D1/D6: bounded ephemeral UI state belongs in an instance-scoped store; module-level `create` is forbidden; the store dies with the page. | useState (acceptable for leaf fields but the page groups four mutually-coupled fields; the store keeps one owner); module-level `create` (rejected: ADR-034 prohibition). |
| 2026-11-12 | Save binds the stub notice, not patchTenant | Preserves zero-fetch pin for this slice; the flip to the real `patchTenant` ride persists the fields; honest degradation, same class as integrations/branding/stub pages. | Optimistic local-only persist (rejected: fabricated persistence; forbidden). |
| 2026-11-13 | Slice E implementation landed as pinned: `fees/store.ts` (new, instance-scoped `createStore`, one occurrence of the token; exports `createFinanceUiStore` + `useFinanceUiStore` hook), `fees/page.tsx` rewritten to the pinned skeleton (Suspense + `useSearchParams` for `?slug=`, pinned notice verbatim at top, disabled+`aria-disabled` Save titled for TKT-316f, active Restore defaults → commission/percent/0), `fees/page.spec.tsx` (12 tests: bounds/clamps both kinds, kind-switch re-clamp, NaN/empty=0, toggles, reset, pinned notice text, inert Save spy, zero-network render). Landed as commit `bca7535e`. | The ACs are the binding contract; the earlier draft (`56481e2db`, `Refs: TKT-316e`) created `lib/stores/fees.ts` + a page that did not match this ticket's pins (wrong notice text, no Restore defaults path), so the slice was rebuilt at the pinned paths. Gates at HEAD: jest exits 0 (12/12), `tsc --noEmit` exits 0, eslint on the touched path exits 0, doc-integrity --quiet exits 0 (REGRESSION=0), middleware `tenant-onboard` grep = 1, AC greps 0/0/1/0/4/8/13 — all as pinned. | Implementing against `lib/stores/fees.ts` instead of the pinned feature-local path (rejected: AC3 pins `fees/store.ts` and its one-`createStore` bar); keeping the draft page (rejected: notice text and structure not the pins). The now-unused committed `lib/stores/fees.ts` is left untouched (outside this slice's staged pathspec); the closer may remove it in 316f or a hygiene row — recorded, not silently deleted. |
| 2026-11-13 | Fixed-kind bound implemented at 0–999,999,999.99 (two decimals); the `^\\d{1,8}(\\.\\d{1,2})?$` line in `## Implementation details` step 1 (fixed validate) is NOT consistent with that pin (`\\d{1,8}` caps at 99,999,999.99) and was NOT rewritten — the pinning stays as filed | Two sources pin the numeric bound (`## Scope` line: "fixed values 0–999 999 999.99 (two decimals)" and the dispatch of this slice), one source (`## Implementation details`) carries the 8-digit regex; where the file disagrees with itself the numeric pin wins here because the dispatch restates it, and no AC references the regex. The spec therefore asserts the numeric clamps (two decimals, 999,999,999.99 ceiling, above-ceiling clamp) rather than the regex. The ticket text is unchanged; the closer (frontend-lead) should reconcile one of the two `## Implementation details`/`## Scope` lines. | Rewriting the ticket pin (rejected: this lane must not rewrite ticket pinning — a decision-log row is the append-only mechanism); implementing the regex instead (rejected: contradicts the scope line and the dispatch; would silently shrink the pinned range by 10×). |
| 2026-11-13 | Close reconciliation folded with the closer commit: the `## Implementation details` step 1 fixed-validate regex vs the `## Scope` numeric pin is reconciled by ruling the **numeric pin binding** — one line noting the spec contradiction with the numeric pin as binding; neither pinning line rewritten; AC bars stand ticked (AC5 covers the model bounds; AC6 green) | The prior 2026-11-13 fixed-bound row recorded the contradiction and delegated the reconciliation to the closer; the close dispatch folds it here. The numeric pin (0–999 999 999.99, two decimals) is doubly sourced (Scope + dispatch), the regex is singly sourced and caps the range at 99,999,999.99 (10× narrower); no AC references the regex; the delivered code and the spec follow the numeric pin as filed. | Rewriting the regex line to match Scope (rejected: rewrite of filed pins beyond the recorded reconciliation is outside the closer's remit — a decision-log row is the append-only mechanism); rewriting the Scope line to match the regex (rejected: contradicts the delivered code and narrows the pinned range by 10×); unticking AC5/AC6 pending reconciliation (rejected: both ACs execute green as pinned). |
| 2026-11-13 | Ticket hygiene: `apps/admin/src/lib/stores/fees.ts` — the wrong-path draft committed at `56481e2db` (`Refs: TKT-316e`) — is recorded as committed-but-unused; NOT deleted or edited in this close; removal rides TKT-316f (or a dedicated hygiene ticket) | The implementer disclosed the draft in the 2026-11-13 landing row (rebuilt at the pinned feature-local path instead); the QA-stage review (grade A) lists it as an open red flag, non-grade-reducing; the file is outside this close's pathspec (the pinned `fees/` slice only) and a silent delete of another lane's committed artifact is not the closer's call. Removing it in 316f's live-flip diff keeps the removal reviewed in context. | Deleting the file in this commit (rejected: outside the close commit's pathspec; unrecorded silent deletion); folding removal into this ticket's scope retroactively (rejected: 316e is an honest-stub slice; the stub→live flip and its cleanup belong to 316f); editing the draft in place (rejected: it is committed, unused, and superseded — edits would fabricate a live alternative to the pinned store). |

## Files touched

`apps/admin/src/app/tenant-onboard/fees/page.tsx`, `apps/admin/src/app/tenant-onboard/fees/store.ts`, `apps/admin/src/app/tenant-onboard/fees/page.spec.tsx` (or `fees.spec.tsx`), this ticket, `docs/tickets/README.md`, `docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md` (child map), `docs/sessions/2026-11-12.md`.

## Verification

To be filled per ACs.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Stub page per user 2026-11-12 ruling C option; pre-flight owed. |
| 2026-11-13 | QA-stage Code review · frontend-lead (reviewer; not the implementer) | frontend-lead (not the implementer; implementer = frontend-dev) | **grade A — PASS** (floor met; all seven criteria A) | `bca7535e2` (implementation, reviewed) · `e81e1e8f` (QA-verdict + AC ticks); `aede1e986` (landing log, also verified) | Preconditions: (1) ticket paths carried only a foreign path-leak elision hunk (the 2026-11-13 promotion row) — a repo-wide sweep lane's work, not this slice's; excluded from the review's commit by a rebuilt staged blob; not staged/absorbed/reverted. (2) `bca7535e2`, `aede1e986` and `e81e1e8f` carry `Refs: TKT-316e` — verified verbatim. (3) Toolchain clean at HEAD: jest exit 0 (12/12) · `tsc --noEmit` exit 0 · `eslint` on the fees path exit 0 · `gate-doc-integrity --quiet` exit 0 (REGRESSION=0). Per-criterion — **A Quality** A · **B Pragmatic** A · **C Secure** A · **D Production-grade** A · **E Testability** A · **F Goal & Scope conformance** A · **G Hygiene & currency** A — full evidence carried in the review verdict (dispatch artifact; machine-local path elided per the pre-commit path-leak gate; not committed to this repo). Not re-graded by this close. |
| 2026-11-13 | Close-out | frontend-lead (closer) | done — close verdict | this commit | Status open→done; Agents (lifecycle) flipped; ACs 9/9 ticked (ticked by `e81e1e8f` after the grade-A review; re-confirmed at close); README index row E flipped open→done; parent TKT-316 build-slice row E flipped open→done with landing SHAs (`bca7535e2` slice · `e81e1e8f` QA-verdict/AC-tick · close: this commit); decision log appended (2026-11-13 close-reconciliation row — spec contradiction recorded with the numeric pin binding, neither pinning line rewritten; 2026-11-13 ticket-hygiene row — unused committed `apps/admin/src/lib/stores/fees.ts` wrong-path draft at `56481e2db` recorded, removal rides TKT-316f, not deleted/edited); session 2026-11-13.md appended. Verification evidence: AC1 routes-ok exit 0 · AC2 0/0 · AC3 store.ts listed / `createStore` 1 / `create(` outside store 0 · AC4 4 · AC5 8/13 · AC6 jest exit 0 (12/12) · AC7 tsc exit 0 · AC8 `gate-doc-integrity --quiet` exit 0 re-run at close · AC9 1. Close verdict reason: QA-stage grade A at the floor + 9/9 ACs green + all four gates green ⇒ flip to done. Refs: TKT-316e |
