<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-382 — Tenant-status widening: admin (new home) consumer sweep

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, architecture
- **Status:** open
- **Responsible agent:** frontend-lead (coordination pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) frontend-dev (implementers); (pending) frontend-testing (testing); (pending) frontend-lead (QA review); (pending) frontend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

One authoritative ticket for the complete refactor of every surface in the **new home (`apps/admin`)** affected by the two-phase tenant-status widening (ADR-011a / ADR-049 / ADR-049a: `pending`, `pending_accept`, `waiting_for_payment`, `past_due`, `payment_failed`). Every affected admin consumer references this ticket. No more per-symptom fixes.

## Requirements

- **R1 — Full admin status-consumer inventory recorded.** Every `apps/admin/src/**/*.{ts,tsx}` file (non-spec) carrying tenant-status vocabulary (`wizard_in_progress|pending_accept|waiting_for_payment|past_due|payment_failed|TenantStatus`) has a matrix row in this ticket with a recorded disposition. Supersedes: none.
- **R2 — Per-status verdict coverage.** Each of the 4 admin status-consuming pages has a 12-value verdict table; every cell value is one of three canonical literals: `HONEST`, `UNREACHABLE`, or `FIXED:<sha>`. One row per persisted status. Supersedes: none.
- **R3 — Terminal honesty.** Where a widened status is reachable on an admin page, that page renders a truthful labeled state and affordance — no raw-status-only display, no infinite poll, no fabricated state. Supersedes: none.
- **R4 — Payment result posture.** Where a paid `waiting_for_payment`/`active` state is reachable on `tenant-onboard/complete`, the verdict table records either paid-at+status (if the wire carries it) or `not available on wire` — never a fabricated timestamp. Supersedes: none.
- **R5 — No regressions.** Affected admin lint/typecheck/tests green (minus the two disclosed foreign files), doc-integrity REGRESSION=0, every slice carrying `Refs: TKT-382`. Supersedes: none.

## Scope boundary (user ruling 2026-11-21)
- **IN SCOPE:** `apps/admin/**` only — the new home (Next.js admin UI that replaced the old web/gateway surfaces).
- **OUT OF SCOPE (explicitly excluded):** `apps/gateway/**`, `apps/web/**` (frozen oracle / not on the live path), and all backend (`apps/core/**`, `apps/ops/**`) — those are owned by other tickets. Recorded here only for cross-reference.

## Background / why (user ruling, verbatim 2026-11-21)
"should have been proactive on this one already. after the widening landed you should have dispatched the refactoring on the affected surfaces/consumers/callsites" and "put this in new ticket. all areas affected ref this new ticket" and "only on the new home."

This session widened the status machine and fixed admin consumers reactively as each broke live. This ticket is the single completeness matrix for the admin home; it closes only when every admin status consumer has a recorded disposition.

## Affected-surface matrix — apps/admin (authoritative; audit 2026-11-21, file:line evidence)

### Already refactored this session (reference — do not redo; record SHAs at close)
| Surface | Owning ticket | Commit |
| --- | --- | --- |
| `lib/tenant-journey/api.ts` TenantStatus union (12 values) | TKT-381 | 76e0eb0d0 |
| `app/onboarding/complete/page.tsx` Phase 1 terminal (pending_accept/active) | TKT-316z | a2d725f5f |
| `app/tenant-onboard/welcome/page.tsx` checklist (no repeated status) | TKT-371 | a48d12d05 |
| `app/tenant-onboard/payment/page.tsx` IN_WINDOW_STAGES + shell Elements form | TKT-316z / TKT-316g | 4e80266c8 / 0d1bc3a15 |

### REMAINING — in scope (each slice commits `Refs: TKT-382`)
1. **`app/tenant-onboard/complete/page.tsx`** — displays `status.status` raw (`:129`, `:163`) and has no branch for `pending_accept`/`waiting_for_payment`/`payment_failed`/`past_due` beyond a label. Audit the whole page: does it render an honest state for the widened statuses, show payment result when paid, and a retry affordance on `payment_failed`? Fix any raw/incorrect terminal handling; record a per-status verdict table (one row per 12 values). Refs: TKT-382.
2. **`app/provisioning/status/page.tsx`** — `failed = status?.status === 'provisioning_failed'` (`:91`) only; header shows raw `${status.status}`. Audit whether any widened status can reach this legacy provisioning view and, if so, render a truthful label/action (or record that this view only ever sees provisioning/provisioning_failed/active and is therefore correct). Refs: TKT-382.
3. **`app/onboarding/complete/page.tsx`** — `phase1Terminal()` handles only pending_accept + active; poll loop handles provisioning / wizard_in_progress / provisioning_failed (`:147-155, 190-192`). Audit whether any widened status can reach this founder-lane completion view; record the disposition per status. Refs: TKT-382.
4. **`app/tenant-onboard/payment/page.tsx`** — IN_WINDOW_STAGES now admits the widened stages; the shell skip gate is fixed. Audit remaining status branches (`:135` `echo.status !== 'succeeded'` is a Stripe Echo status, not tenant status — confirm; `:328` skip condition) against the full 12-value union; record verdicts. Refs: TKT-382.
5. **`lib/tenant-journey/api.ts`** — TenantStatus union already widened (12 values). Verify no other type/const in this file hardcodes the old 7 (e.g. status-name maps, guards); fix + record. Refs: TKT-382.
6. **`lib/bootstrap-tenant-journey/api.ts`** — surfaced by the inventory command only via the `TenantStatusResponse` type import; audit whether it consumes tenant-status values (vs numeric HTTP status) and record its disposition. Refs: TKT-382.
7. **Any other `apps/admin` status consumer** found by the inventory command below that is not in rows 1-6 — enumerate and give a disposition. Refs: TKT-382.

### Matrix dispositions (recorded at TKT-382 implementation, 2026-11-21)

| Row | Surface | Disposition |
| --- | ------- | ----------- |
| 1 | `app/tenant-onboard/complete/page.tsx` | **FIXED** — `404e620469801e15c6f71a6cd837d44d8266c7d3`: raw `${status.status}` at `:129`/`:163` replaced by a truthful `STATUS_LABELS` label for all 12 values, with a payment affordance for the widened payment states; no paid-at timestamp fabricated. Per-status table below. |
| 2 | `app/provisioning/status/page.tsx` | **HONEST** — legacy provisioning view only serves the provisioning window (`wizard_in_progress`/`provisioning`/`provisioning_failed`/`active`); the raw diagnostic header is a recorded acceptable choice, and `provisioning_failed` carries the retry affordance (`:91`, `:155-164`). No widened status enters this view. Per-status table below. |
| 3 | `app/onboarding/complete/page.tsx` | **HONEST** — founder/bootstrap lane; `phase1Terminal()` (`:97-103`) handles `pending_accept`/`active` and the poll loop handles `provisioning`/`wizard_in_progress`/`provisioning_failed` (`:147-156`). Widened statuses are post-accept and unreachable here; the `else → done` fallback (`:158-161`) is moot for those. Per-status table below. |
| 4 | `app/tenant-onboard/payment/page.tsx` | **HONEST** — `IN_WINDOW_STAGES` (`:76-82`) and the skip gate (`:326-334`) are correct across the 12-value union; `:135` `echo.status !== 'succeeded'` confirmed to be the Stripe SetupIntent echo status, NOT a tenant status. Per-status table below. |
| 5 | `lib/tenant-journey/api.ts` | **HONEST** — `TenantStatus` (`:31-43`) is the single 12-value source; no second old-7 hardcode/status-name map/guard exists elsewhere in the file; all `status` fields type to `TenantStatus`. No change. |
| 6 | `lib/bootstrap-tenant-journey/api.ts` | **HONEST** — imports `TenantStatusResponse` as a type only (`:49`); its error path keys on numeric HTTP status (`res.status === 503`, `:101`), not tenant-status values. No tenant-status logic to widen. No change. |
| 7 | catch-all | No additional non-spec `apps/admin` source consumer exists — the inventory command returns exactly 6 files, all covered by rows 1-6. (Spec files are filtered by `grep -v spec`.) |

## Implementation details

- **Slice ownership:** each matrix row is implemented as its own atomic commit under `Refs: TKT-382`; a row that needs a ruling (frozen surface, semantics question) is resolved with a recorded verdict before any edit.
- **Per-status verdict method:** for each of the 4 admin status-consuming pages, enumerate all 12 persisted statuses (`wizard_in_progress`, `provisioning`, `active`, `provisioning_failed`, `pending`, `pending_accept`, `waiting_for_payment`, `past_due`, `payment_failed`, `suspended`, `deleted`, `abandoned`) and record exactly one canonical cell literal: `HONEST` (rendered as-is), `UNREACHABLE` (with a reason in an adjacent cell), or `FIXED:<sha>` (the commit that made it honest). These are the SAME literals pinned in R2 and checked by AC2/AC3 — do not substitute prose variants. No status is left without a cell.
- **Raw-status display:** where a page shows `${status.status}` in a header (e.g. `provisioning/status/page.tsx:100`, `tenant-onboard/complete/page.tsx:129,163`), the raw value is acceptable only if the ticket records that choice; otherwise map to a labeled state. Do not invent new status vocabulary.
- **Payment result:** if a paid state (`active` or post-payment `waiting_for_payment`) reaches `tenant-onboard/complete`, the page may show paid-at + status only if a field exists; the wire carries no payment timestamp, so record "not available on wire" rather than fabricating one.
- **No fabricated step states:** `steps[]` remains backend-owned; the admin never synthesizes step statuses.
- **Inventory command (record output in `## Verification`):** `git grep -rl -E 'wizard_in_progress|pending_accept|waiting_for_payment|past_due|payment_failed|TenantStatus' -- 'apps/admin/src/**/*.ts' 'apps/admin/src/**/*.tsx' | grep -v spec`.

## Cross-cutting requirements (binding on every slice)
- Every admin status consumer MUST have a per-status verdict (one of 12 values) recorded in the ticket — "renders honestly / not reachable / fixed with SHA" — no stone unturned.
- Every slice carries `Refs: TKT-382`.
- Fail-closed posture preserved; no fabricated step states; no raw status shown where a labeled state is expected without recording the decision.
- This ticket closes only when every matrix row + every status verdict is recorded.

## Acceptance criteria

Bar convention: each AC is a SINGLE outcome with one exact command. `TKT382=<ticket path>` = `docs/tickets/TKT-382-tenant-status-widening-consumer-sweep.md`. Verdict tables live under `## Verification` with headers `### VERDICT: <page>` and cells using only R2's canonical literals `HONEST|UNREACHABLE|FIXED:<sha>`.

- [ ] **AC1 — full admin inventory (R1).** Command: `git grep -rl -E 'wizard_in_progress|pending_accept|waiting_for_payment|past_due|payment_failed|TenantStatus' -- 'apps/admin/src/**/*.ts' 'apps/admin/src/**/*.tsx' | grep -v spec | while read f; do grep -qF "$f" "$TKT382" || echo "MISSING:$f"; done` → expected: zero output lines (every inventoried file has a matrix row). Output recorded in `## Verification`.
- [ ] **AC2 — four 12-row verdict tables (R2).** Command: `awk '/^### VERDICT: /{p=$0; next} /^### |^## /{p=""} p && /^\| (wizard_in_progress|provisioning|active|provisioning_failed|pending|pending_accept|waiting_for_payment|past_due|payment_failed|suspended|deleted|abandoned) \|/{c[p]++} END{for(k in c) if(c[k]!=12) print "BAD:"k"="c[k]; print "TABLES="length(c)}' "$TKT382"` → expected: exactly `TABLES=4` and no `BAD:` line.
- [ ] **AC3 — verdict cells use canonical literals (R3).** Command: `awk '/^### VERDICT: /{p=1;next} /^### |^## /{p=0} p && /^\| (wizard_in_progress|provisioning|active|provisioning_failed|pending|pending_accept|waiting_for_payment|past_due|payment_failed|suspended|deleted|abandoned) \|/ && $0 !~ /HONEST|UNREACHABLE|FIXED:[0-9a-f]+/{print "BADCELL:"NR}' "$TKT382"` → expected: zero output lines (every status row carries a canonical literal).
- [ ] **AC4 — payment-result posture recorded for both paid states (R4).** Command: `awk '/^### VERDICT: tenant-onboard\/complete/{p=1;next} /^### |^## /{p=0} p && (/^\| active \|/||/^\| waiting_for_payment \|/){n++} END{print n+0}' "$TKT382"` → expected: `2`.
- [ ] **AC5 — doc-integrity clean (R5).** Command: `node scripts/gate-doc-integrity.mjs` → expected: exit 0, `REGRESSION=0`. (The other R5 instruments — `cd apps/admin && bunx tsc --noEmit -p tsconfig.json`, `bunx nx lint admin`, `bunx nx test admin` — are recorded in `## Verification` as the regression evidence; their baseline is the 2026-11-21 HEAD measured at close, with only the 3 known foreign tsc errors in `onboarding/contract/page.tsx` ×2 and `market-wrap/wrap.ts` ×1.) Refs: TKT-382.

## Verification

Inventory command (AC1) and its recorded output:
```
git grep -rl -E 'wizard_in_progress|pending_accept|waiting_for_payment|past_due|payment_failed|TenantStatus' -- 'apps/admin/src/**/*.ts' 'apps/admin/src/**/*.tsx' | grep -v spec
```
Expected output (6 files; recorded at cut, re-run at close):
```
apps/admin/src/app/onboarding/complete/page.tsx
apps/admin/src/app/provisioning/status/page.tsx
apps/admin/src/app/tenant-onboard/complete/page.tsx
apps/admin/src/app/tenant-onboard/payment/page.tsx
apps/admin/src/lib/bootstrap-tenant-journey/api.ts
apps/admin/src/lib/tenant-journey/api.ts
```

### Verdict table format (so the AC2/AC3/AC4 awk bars are well-defined)
Each of the 4 tables is a markdown table under a `### VERDICT: <page>` header. Every status row has the exact form `| <status> | <LITERAL> | <note> |` where `<status>` is one of the 12 persisted values, `<LITERAL>` is one of `HONEST` / `UNREACHABLE` / `FIXED:<sha>`, and `<note>` is prose (reason or SHA description). The header row is `| status | literal | note |` and the separator row is `| ------ | ------- | ---- |` (neither matches the status-row regex, so they are not counted). The 4 real tables are filled in at close; no example rows are pinned here to avoid inflating the AC2/AC4 counts.

The 4 tables, each slice's SHA, and the R5 baseline (tsc/lint/test output at close HEAD) are filled in at close. Foreign errors in `onboarding/contract/page.tsx` ×2 and `market-wrap/wrap.ts` ×1 are disclosed, not fixed by this ticket.

Fill at implementation (2026-11-21). FIXED SHA = `404e620469801e15c6f71a6cd837d44d8266c7d3` (the `Refs: TKT-382` admin slice that made the raw-status render honest). One row per persisted status, in the canonical order.

### VERDICT: onboarding/complete

| status | literal | note |
| ------ | ------- | ---- |
| wizard_in_progress | HONEST | Founder/bootstrap lane; poll loop keeps polling (`:153-156`), "Working… progress updates every few seconds" — no false terminal, no stuck poll. |
| provisioning | HONEST | Founder/bootstrap lane; poll continues (`:153-156`), real `steps[]` rendered, no fabricated state. |
| active | HONEST | Legacy Phase 1 terminal via `phase1Terminal()` (`:101`); "🎉 Setup complete" / "live and ready to go" (`:276-299`). |
| provisioning_failed | HONEST | `:147-152` halts the poll, phase=`failed`, "Nothing was charged and your data is intact" + Retry setup affordance (`:418-429`). |
| pending | UNREACHABLE | Widened billing status; the bootstrap founder lane (pre-accept) cannot produce it — the registration-session bearer is destroyed at accept. |
| pending_accept | HONEST | Pinned Phase 1 terminal via `phase1Terminal()` (`:100`); "🎉 Setup complete — invite sent" / "Waiting for the first administrator to accept" (`:272-299`). |
| waiting_for_payment | UNREACHABLE | Post-accept billing status; unreachable on the bootstrap lane. The `else → done` fallback (`:158-161`) is moot for it — it never arrives here. |
| past_due | UNREACHABLE | Post-accept billing status; unreachable on the bootstrap/founder lane. |
| payment_failed | UNREACHABLE | Post-accept billing status; unreachable on the bootstrap/founder lane. |
| suspended | UNREACHABLE | Lifecycle-admin terminal; never produced during founder onboarding. |
| deleted | UNREACHABLE | Lifecycle-admin terminal; never produced during founder onboarding. |
| abandoned | UNREACHABLE | Lifecycle-admin terminal; never produced during founder onboarding. |

### VERDICT: provisioning/status

| status | literal | note |
| ------ | ------- | ---- |
| wizard_in_progress | HONEST | Provisioning-window state; header shows the factual raw token (recorded acceptable choice for this diagnostic view) and real `steps[]`; no false claim. |
| provisioning | HONEST | Provisioning-window state; factual header + steps, poll-free status view. |
| active | HONEST | Provisioning resolves to `active`; factual header, no retry button shown (correct — `failed` is false). |
| provisioning_failed | HONEST | Explicit failure affordance: `failed = status === 'provisioning_failed'` (`:91`) drives the "Retry provisioning" button (`:155-164`); header raw token is diagnostic, not a completion claim. |
| pending | UNREACHABLE | Widened billing status; this legacy view only ever sees the provisioning window. |
| pending_accept | UNREACHABLE | Founder-lane terminal; not a provisioning-window state. |
| waiting_for_payment | UNREACHABLE | Billing-lane status; never enters the provisioning view. |
| past_due | UNREACHABLE | Billing-lane status; never enters the provisioning view. |
| payment_failed | UNREACHABLE | Billing-lane status; never enters the provisioning view. |
| suspended | UNREACHABLE | Lifecycle-admin terminal; outside the provisioning window. |
| deleted | UNREACHABLE | Lifecycle-admin terminal; outside the provisioning window. |
| abandoned | UNREACHABLE | Lifecycle-admin terminal; outside the provisioning window. |

### VERDICT: tenant-onboard/complete

| status | literal | note |
| ------ | ------- | ---- |
| wizard_in_progress | FIXED:404e620469801e15c6f71a6cd837d44d8266c7d3 | Reachable in first-admin lane; raw `${status.status}` replaced by truthful "Setup in progress" label; no false completion claim. |
| provisioning | FIXED:404e620469801e15c6f71a6cd837d44d8266c7d3 | Reachable; raw token replaced by "Provisioning" label. |
| active | FIXED:404e620469801e15c6f71a6cd837d44d8266c7d3 | Reachable; now rendered as "Active". Payment result **not available on wire** (`TenantDetail` carries no paid-at field) — no timestamp fabricated. |
| provisioning_failed | FIXED:404e620469801e15c6f71a6cd837d44d8266c7d3 | Reachable; labeled "Provisioning failed"; existing Complete CTA fails closed at the backend gate (no fabricated completion). |
| pending | FIXED:404e620469801e15c6f71a6cd837d44d8266c7d3 | Widened status reachable (no status gate on this page); raw token replaced by "Pending" label. |
| pending_accept | UNREACHABLE | Founder-lane terminal (invite not yet accepted); a first-admin tenant session cannot exist before acceptance, so this never reaches the tenant-onboard summary. |
| waiting_for_payment | FIXED:404e620469801e15c6f71a6cd837d44d8266c7d3 | Widened status reachable; labeled "Waiting for payment" + payment-method affordance. Payment result **not available on wire** (no paid-at field) — no timestamp fabricated. |
| past_due | FIXED:404e620469801e15c6f71a6cd837d44d8266c7d3 | Widened status reachable; labeled "Past due" + payment-method affordance. |
| payment_failed | FIXED:404e620469801e15c6f71a6cd837d44d8266c7d3 | Widened status reachable; labeled "Payment failed" + "Add or update a payment method" retry affordance; no fabricated state. |
| suspended | UNREACHABLE | Lifecycle-admin terminal; never produced during the tenant-onboard journey. |
| deleted | UNREACHABLE | Lifecycle-admin terminal; never produced during the tenant-onboard journey. |
| abandoned | UNREACHABLE | Lifecycle-admin terminal; never produced during the tenant-onboard journey. |

### VERDICT: tenant-onboard/payment

| status | literal | note |
| ------ | ------- | ---- |
| wizard_in_progress | HONEST | In `IN_WINDOW_STAGES` (`:76-82`); Elements form renders, skip gate (`:326-334`) not triggered absent an active subscription. |
| provisioning | HONEST | In-window; Elements form rendered; no tenant-status branch error. |
| active | HONEST | In-window; with `subscription_present === true` the skip gate replaces to `/tenant-onboard/organization` (`:326-334`) — correct paid skip. |
| provisioning_failed | UNREACHABLE | Not in `IN_WINDOW_STAGES`; out-of-window state → redirect to `/settings/tenant` (`:311-314`). |
| pending | UNREACHABLE | Not in `IN_WINDOW_STAGES`; out-of-window state → redirect (`:311-314`). |
| pending_accept | HONEST | In-window; Elements form rendered for the founder terminal while the window is open. |
| waiting_for_payment | HONEST | In-window; skip gate explicitly excludes `waiting_for_payment` (`:328`), so the Elements form stays for the unpaid shell. `:135` `echo.status !== 'succeeded'` confirmed to be the Stripe SetupIntent echo status, NOT a tenant status. |
| past_due | UNREACHABLE | Not in `IN_WINDOW_STAGES`; out-of-window state → redirect (`:311-314`). |
| payment_failed | UNREACHABLE | Not in `IN_WINDOW_STAGES`; out-of-window state → redirect (`:311-314`). |
| suspended | UNREACHABLE | Not in `IN_WINDOW_STAGES`; out-of-window state → redirect (`:311-314`). |
| deleted | UNREACHABLE | Not in `IN_WINDOW_STAGES`; out-of-window state → redirect (`:311-314`). |
| abandoned | UNREACHABLE | Not in `IN_WINDOW_STAGES`; out-of-window state → redirect (`:311-314`). |

### R5 baseline (measured at implementation HEAD `404e6204`)

Regression instruments, recorded as the no-regression baseline (no AC ticks — closer owns those):

- `cd apps/admin && bunx tsc --noEmit -p tsconfig.json` → only the 3 disclosed foreign errors: `src/app/onboarding/contract/page.tsx(41,3)` `'wzAlertError' is declared but its value is never read`, `src/app/onboarding/contract/page.tsx(59,9)` `'teamConfirmed' is declared but its value is never read`, `src/lib/market-wrap/wrap.ts(175,4)` `Function lacks ending return statement...`. Zero errors in TKT-382-touched files.
- `bunx nx lint admin` → 1 pre-existing config error (`apps/admin/jest.config.cts was not found by the project service`) + 3 foreign warnings (`onboarding/contract/page.tsx` ×2, `tenant-onboard/integrations/stripe/page.spec.tsx` ×1). Zero errors/warnings in the TKT-382-touched page or spec.
- `bunx nx test admin` → 4 pre-existing failed suites / 14 failed tests, all in disclosed foreign-lane files (`src/lib/admin-accept/no-gateway.spec.tsx`, `src/lib/market-wrap/wrap.spec.ts`, `src/app/onboarding/contract/page.spec.tsx`, `src/app/tenant-onboard/integrations/pages.spec.tsx`). The TKT-382-touched spec `src/app/tenant-onboard/complete/page.spec.tsx` passes 6/6, including the new TKT-382 widened-payment-state test. No new failures introduced.
- `node scripts/gate-doc-integrity.mjs` → `TOTALS REGRESSION=0 ...` / `VERDICT: PASS — no REGRESSION-class finding`.
- Stamp gates `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` → PASS (no session section written by this slice; `docs/sessions/` is outside its scope — Supervisor-owned per this ticket's decision log).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | One umbrella ticket scoped to apps/admin; every affected consumer refs it | User ruling (proactive sweep, "new home" only) | Per-symptom fixes (rejected); backend/gateway/web scope (excluded by user) |
| 2026-11-21 | P1 | Walk blockers fixed under owning tickets (316g etc.); this is the completeness/anti-recurrence sweep for the new home | P0 (would duplicate in-flight fixes) |
| 2026-11-21 | **Status correction `open → draft` — pre-flight wasn't run at cut.** | The standing draft-ticket pre-flight directive (TKT-258; AGENTS.md) requires the two read-only review lanes (technical + lifecycle) to execute every AC pass bar and return ACCEPT on BOTH halves at one HEAD BEFORE a draft ticket is promoted/opened/dispatched. I cut this ticket directly as `open`, skipping that gate — a process violation the user caught. Reverting to `draft` so the pre-flight runs first; re-promotion to `open` only after both halves ACCEPT. | Leaving it `open` (rejected — bypasses the mandatory gate); dispatching slices against an un-preflighted ticket (rejected — precisely what the pre-flight forbids). |
| 2026-11-21 | **Pre-flight ACCEPT both halves → `draft → open` (auto-promotion).** | Two unprimed read-only lanes at HEAD `60b6bd70`: technical (frontend-lead) **ACCEPT** — all 5 AC bars executable/meetable (AC2/3/4 proven with synthetic fills), all load-bearing claims verified, implementation-detail grade A; lifecycle (backend-lead) **ACCEPT** — TEMPLATE/README/sections (incl. Requirements, 5 Audit rows, Files touched, Risks) all pass, ACs cite R-IDs with mechanical bars, doc gates REGRESSION=0. Both halves ACCEPT at the same HEAD → the 2026-11-14 auto-promotion directive applies: flip Status and mirror README in the same change as this record. Dispatch of slices still requires a separate explicit ruling. | Keeping `draft` (rejected — both halves ACCEPTed at one HEAD, directive requires the flip); dispatching before the flip (rejected — dispatch remains user-ruled). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | frontend-testing | QA gate: scoped tests + coverage | (pending) |
| (pending) | QA | Static gate: lint/typecheck | (pending) |
| (pending) | frontend-lead | Code review (QA stage) — grade A floor | (pending) |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | frontend-lead | Close verdict + commits | (pending) |

## Files touched (TKT-382)

| File | Date | Commit |
| ---- | ---- | ------ |
| (filled at close from the commits carrying `Refs: TKT-382`) | — | — |

## Risks / open questions

- **Frozen surfaces excluded by user ruling**: `apps/gateway/**` and `apps/web/**` still carry the 7-value status unions and `toRestStatus` (10 cases max). They are out of scope here; if the live path ever routes through them, they will need a separate frozen-contract amendment (TKT-277 process). Tracked here for visibility only — do not edit under this ticket.
- **Wire has no payment timestamp**: `TenantDetail` carries no paid-at field, so AC4's "show when payment was made" can only be recorded as `not available on wire` until a wire-contract change is ruled. Not a blocker for this ticket's close-bar (RC4 escape is legitimate).
- **Raw-status display**: several pages show `${status.status}` directly in headers. Whether that is truthful or needs a label is a per-cell verdict in AC2/R3 — decided at slice time, not now.
- **Foreign dirty files**: `onboarding/contract/page.tsx` and `market-wrap/wrap.ts` have uncommitted work from other lanes; tsc errors there are disclosed, never fixed/reverted by this ticket.
- **Session coverage**: the two TKT-382 bookkeeping commits (`082fbf0b3` cut, `8cccb347f` draft correction) plus this pre-flight fix need a wall-clock-stamped section in `docs/sessions/2026-11-21.md` (Supervisor-owned) — recorded in the fix pass.
