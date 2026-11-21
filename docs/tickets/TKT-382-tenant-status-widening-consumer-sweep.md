<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-382 — Tenant-status widening: admin (new home) consumer sweep

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, architecture
- **Status:** draft
- **Responsible agent:** frontend-lead (coordination pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) frontend-dev (implementers); (pending) frontend-testing (testing); (pending) frontend-lead (QA review); (pending) frontend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

One authoritative ticket for the complete refactor of every surface in the **new home (`apps/admin`)** affected by the two-phase tenant-status widening (ADR-011a / ADR-049 / ADR-049a: `pending`, `pending_accept`, `waiting_for_payment`, `past_due`, `payment_failed`). Every affected admin consumer references this ticket. No more per-symptom fixes.

## Requirements

- **R1 — Full admin status-consumer inventory recorded.** Every `apps/admin/src/**/*.{ts,tsx}` file (non-spec) carrying tenant-status vocabulary (`wizard_in_progress|pending_accept|waiting_for_payment|past_due|payment_failed|TenantStatus`) has a matrix row in this ticket with a recorded disposition. Supersedes: none.
- **R2 — Per-status verdict coverage.** Each of the 4 admin status-consuming pages has a 12-value verdict table; every cell is one of `honest render` / `unreachable (reason)` / `fixed (SHA)`, one row per persisted status. Supersedes: none.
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

## Implementation details

- **Slice ownership:** each matrix row is implemented as its own atomic commit under `Refs: TKT-382`; a row that needs a ruling (frozen surface, semantics question) is resolved with a recorded verdict before any edit.
- **Per-status verdict method:** for each of the 4 admin status-consuming pages, enumerate all 12 persisted statuses (`wizard_in_progress`, `provisioning`, `active`, `provisioning_failed`, `pending`, `pending_accept`, `waiting_for_payment`, `past_due`, `payment_failed`, `suspended`, `deleted`, `abandoned`) and record one of: (a) rendered honestly as-is, (b) not reachable on this surface (with reasoning), (c) fixed with commit SHA. No status is left without a cell.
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
- [ ] **AC1 — full admin inventory (R1).** Pass bar: `git grep -rl -E 'wizard_in_progress|pending_accept|waiting_for_payment|past_due|payment_failed|TenantStatus' -- 'apps/admin/src/**/*.ts' 'apps/admin/src/**/*.tsx' | grep -v spec | wc -l` → `6`; and for each of those 6 paths `grep -qF '<path>' docs/tickets/TKT-382-tenant-status-widening-consumer-sweep.md` → exit 0. Record the inventory output in `## Verification`.
- [ ] **AC2 — per-status verdict tables (R2).** Pass bar: in `## Verification`, 4 sections named `### VERDICT: <page>` (the 4 pages: `onboarding/complete`, `provisioning/status`, `tenant-onboard/complete`, `tenant-onboard/payment`) each hold a 12-row table — `awk '/^### VERDICT:/{p=$0} /^\| (wizard_in_progress|provisioning|active|provisioning_failed|pending|pending_accept|waiting_for_payment|past_due|payment_failed|suspended|deleted|abandoned) \|/{c[p]++} END{for(k in c) print c[k]}' <ticket>` → 4 lines each = `12`.
- [ ] **AC3 — terminal honesty (R3).** Pass bar: `grep -nEi 'raw-status-only|stuck polling|no verdict|TBD|TODO' docs/tickets/TKT-382-tenant-status-widening-consumer-sweep.md` → exit 1, zero matches; and every VERDICT table cell is one of the three R2 verdict literals (checked by the AC2 table shape + review).
- [ ] **AC4 — payment-result posture (R4).** Pass bar: `grep -c 'not available on wire' docs/tickets/TKT-382-tenant-status-widening-consumer-sweep.md` → `>=1`; and the `### VERDICT: tenant-onboard/complete` table contains rows for both `active` and `waiting_for_payment` (each appears once in the AC2 count).
- [ ] **AC5 — no regressions (R5).** Pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0 / REGRESSION=0; `cd apps/admin && bunx tsc --noEmit -p apps/admin/tsconfig.json` → only the 2 disclosed foreign files (`onboarding/contract/page.tsx`, `lib/market-wrap/wrap.ts`) appear in errors, zero in touched files; `npx nx lint admin` and `npx nx test admin` → no NEW failures vs baseline. Refs: TKT-382.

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

The 4 per-page verdict tables (`### VERDICT: <page>`) and each slice's SHA are filled in at close. Foreign errors in `onboarding/contract/page.tsx` and `market-wrap/wrap.ts` are disclosed, not fixed by this ticket.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | One umbrella ticket scoped to apps/admin; every affected consumer refs it | User ruling (proactive sweep, "new home" only) | Per-symptom fixes (rejected); backend/gateway/web scope (excluded by user) |
| 2026-11-21 | P1 | Walk blockers fixed under owning tickets (316g etc.); this is the completeness/anti-recurrence sweep for the new home | P0 (would duplicate in-flight fixes) |
| 2026-11-21 | **Status correction `open → draft` — pre-flight wasn't run at cut.** | The standing draft-ticket pre-flight directive (TKT-258; AGENTS.md) requires the two read-only review lanes (technical + lifecycle) to execute every AC pass bar and return ACCEPT on BOTH halves at one HEAD BEFORE a draft ticket is promoted/opened/dispatched. I cut this ticket directly as `open`, skipping that gate — a process violation the user caught. Reverting to `draft` so the pre-flight runs first; re-promotion to `open` only after both halves ACCEPT. | Leaving it `open` (rejected — bypasses the mandatory gate); dispatching slices against an un-preflighted ticket (rejected — precisely what the pre-flight forbids). |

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
