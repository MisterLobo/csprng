<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-369 — The payment-step confirm is not idempotent — Stripe `setup_intent_unexpected_state` (400) on an already-succeeded SetupIntent

- **Type:** bugfix
- **Priority:** P2
- **Tags:** frontend, security, backend
- **Status:** draft
- **Responsible agent:** frontend-dev (implementer) — frontend-lead reviews (`A` floor, money-adjacent strictness); security co-owns the fail-closed half at the close ladder; backend-lead not owed unless a review surfaces a blocking defect (named the moment it surfaces, never pre-named as required)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); frontend-dev (implementation — owed, user-ruled only); frontend-testing (testing — owed); QA (static gate — owed); frontend-lead (code review, `A` floor — owed at close, money-adjacent, same strictness as the payment-step lane); security (co-review fail-closed half — owed at close); devops-qa + doc-integrity FINAL gate — owed at close
- **Created:** 2026-11-16
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — **byte-frozen**; D9 `:121-155` carries the payment step (mandatory, `:147`); cited, never re-decided. The confirm-leg semantics live in the page; this ticket changes no ADR byte.
- **Depends on:** none (the binding ruling below is the user's). The payment step at `/tenant-onboard/payment` and its spec exist at HEAD.
- **Created at HEAD:** `3fa39f55521d675baa88538a466d691229822555` (2026-11-16, measuring, never inherited)

> **Priority justification (P2).** The money gate of the market-lane first-admin journey dead-ends mid-flow: the live tenant strands with an invitation consumed, no pm row read back, and no honest completion — the 401-recovery class this journey exists to dissolve, on the money path, where it is least tolerable. Not P1 (no security exploit, no data loss, no privilege change; the failure is loud, not silent); not P3+ (it blocks the intended first-admin payment run — the live gate every `/tenant-onboard/*` journey routes through). P2.

## Goal

Make the payment-step `confirm` leg idempotent per the user's 2026-11-16 in-session ruling (verbatim: **"confirmSetup should be idempotent - skip if already done"**). An already-confirmed (succeeded) SetupIntent must complete the save path — same `(iii) save + (iv) activation confirm` sequence — instead of surfacing Stripe's `setup_intent_unexpected_state` 400 as a card failure that strands the tenant mid-gate. Nothing else moves: no mint semantics, no subscription fire, no refusal-class behaviour on the in-flight/failed path, no page re-render rule beyond the already-on-file informational banner.

## Reproduction

- **Where it reproduces:** the market-lane first-admin step at HEAD — `apps/admin/src/app/tenant-onboard/payment/page.tsx` — `onSave` at `:124-160` (re-measured; content anchor).
- **Expected (post-fix):** the confirm resolves; an already-confirmed (succeeded) SetupIntent lands the pm ref and the unchanged `(iii) save + (iv) activation confirm` legs complete the step with the mount-stable `saveKey` idempotency key; the page reaches `done` state.
- **Actual at HEAD (the user's in-session live evidence, 2026-11-16T09:45:44Z, test mode):** Stripe answers `400 {"code":"setup_intent_unexpected_state","type":"invalid_request_error","message":"You cannot confirm this SetupIntent because it has already succeeded.",…,"setup_intent":{"id":"seti_1UcMTsHMAa8GfovOclQCkXQi",…,"status":"succeeded",…,"payment_method":"pm_1UcMUVHMAa8GfovOwgrlUYKy",…}}` — pasted by the user in-session 2026-11-16T09:50Z+. The page maps this to `GENERIC_CARD_FAILURE` as a card-auth refusal, `setSaving(false)`, offers no recovery: the tenant strands, its one-time invite already consumed, the payment step terminal.
- **Race twins producing the class:** (a) a save-response-lost / save-timeout leg drives the user to retry → the second `confirmSetup` on the same Elements instance fires on the already-succeeded intent; (b) the browser-back restore of the pre-push Mount DOM makes the user re-submit against the succeeded intent. Both surface identically.
- **ACs below bind at implementation time; this bugfix is money-adjacent — full seven-criteria `A`-floor review, never the narrow path.**

## Scope

In scope:
1. `apps/admin/src/app/tenant-onboard/payment/{page.tsx,page.spec.tsx}` — the confirm-leg error-detection and the save chain. Nothing else.
2. `IN_WINDOW_STAGES` — **foreign in-flight change owned by another lane (adds `'active'`; uncommitted at HEAD). Never edited, never staged by this lane, never at this ticket.**

Out of scope:
- The SaaS `/onboarding/*` founder lane (untouched; never read as context; deprecated/retired at `apps/web` regardless).
- `apps/web` — frozen lane, untouchable by this ticket.
- The `payment_method_present` banner semantics (stays informational; no new skip-render rule in this ticket — if the user rules a skip-render after the fix lands, that is a new cut, not a fold).
- `api.ts`, `handleTenantJourneyError`, `modal.tsx`, any other module.
- Any migration, any proto, any env name, any reordering.

## Acceptance criteria

- [ ] **AC1 — already-succeeded echo completes the save chain.** `confirmSetup` resolves `{ error: { code: 'setup_intent_unexpected_state', type: 'invalid_request_error', setup_intent: { id: 'seti_…', status: 'succeeded', payment_method: 'pm_…' } } }` (shape from the user's pasted live evidence, 2026-11-16T09:45:44Z): the page **must not** raise `GENERIC_CARD_FAILURE`; it extracts the pm ref via the existing `paymentMethodRef` helper (`page.tsx:98-108`) and proceeds through the `(iii) save → (iv) activation confirm` legs in order with the mount-stable `saveKey`; the fetch stub records the save call with the same `idempotency-key` recorded at mint; the activation PATCH follows; the page reaches `done`. Pasted from the spec.
- [ ] **AC2 — the fail-closed path is untouched.** When the resolved error carries **no** `setup_intent` echo, OR `setup_intent.status !== 'succeeded'`, OR the echo's `payment_method` is unusable, behaviour is **byte-identical to HEAD**: `GENERIC_CARD_FAILURE`, `setSaving(false)`, nothing advances. Pinned by the existing failure-path spec cases passing unchanged + one NEW spec case added whose bar is the current refusal, fail-closed by assertion — never by inspection.
- [ ] **AC3 — idempotency keys unchanged.** One `saveKey` per attempt minted at intent creation (`mintIdempotencyKey`, `:90-96`), one `idempotency-key` header on the save call; the activation PATCH rides the same key (existing Head behavior); a re-submission on the same mounted form carries the same key ⇒ the `(iv) activation confirm` replays deterministically against the seam (no double-fire, no second subscription — attach/swap reuses the stored `tenants.subscription_id` anchor, `paymentRefSelection` semantics; pasted from the spec order assertion + the code path).
- [ ] **AC4 — nothing outside the two paths.** `git status --short -- <outside paths>` ⇒ empty; `git show --name-only` on every slice commit lists only the two files (or empty set for evidence-only); the foreign `IN_WINDOW_STAGES` hunk lands **byte-identical in its owner's working tree before and after this lane lands** (checked by the Supervisor at close).
- [ ] **AC5 — the raw user-pasted body completes the chain (verbatim).** The spec stub arranges Stripe's reply to the pasted live body (`seti_1UcMTsHMAa8GfovOclQCkXQi` class) and asserts the page reaches `done`. The raw body lives in this ticket; the spec fixture must match it, field for field, in the class members the fix reads.
- [ ] **AC6 — the two race twins are covered or recorded.** (a) save-response-lost → retry on the same mounted form ⇒ idempotent path (AC1 class of the fix); (b) browser-back stale-mount re-submit ⇒ the same class; **jsdom cannot emulate the browser's history-restore of the stale mount faithfully — if the implementer cannot land (b) by pure jsdom, record it in `## Notes` with a named manual verification step for the rehearsal venue + a tracking follow-up named in Deferred, never silently dropped.**
- [ ] **AC7 — full QA ladder at close (money-adjacent, `A` floor).** Evidence pasted in `## Verification`: jest (full payment suite, no baseline red chased outside this slice — any failure elsewhere in the suite is reported verbatim, never repaired), `tsc --noEmit` clean or the spec-exclusion rule re-pinned identical to HEAD, eslint on the touched paths, no new env names anywhere, no `price_present`-class writes anywhere for this lane, `git log --oneline -- '*.sql'` empty, `git log --oneline -- '.env'` empty, `git diff 0dc4e79e..HEAD -- apps/core/migrations/` empty. Close adds: frontend-lead seven-criteria `A`-floor code review (never the implementer) + security co-review of the fail-closed half + the devops-qa doc-integrity FINAL gate exit 0 + commit SHAs in `## Audit`; all ACs unticked until evidence lands in the close commit.

## Implementation details

- Detection order in `onSave` (`page.tsx:124-160`): (i) `!stripe || !elements || saving` (untouched); (ii) `stripe.confirmSetup` — unchanged call site; (iii) **NEW**: `const idempotentSuccess = (e) => e && e.code === 'setup_intent_unexpected_state' && e.setup_intent?.status === 'succeeded' && paymentMethodRef(e.setup_intent); if (idempotentSuccess) { const pm = paymentMethodRef(e.setup_intent); goto(iii-iv) with pm } else { existing path }` — ONE new named predicate + one pm extraction; never a duplicated save chain; (iv) with carrier unchanged: mono-line guards + the existing `try/catch` swallow-classes untouched. The predicate lives in `page.tsx` (no new module; file size unchanged in class).
- `paymentMethodRef` (`:98-108`) — already accepts the echo shape (`{ payment_method?: string | { id?: string } | null }`) — reused verbatim; never re-implemented, never copied.
- Spec: add `it('completes idempotently when the confirm resolves the already-succeeded Stripe body (AC1/AC5)')`, `it('keeps the HEAD refusal when no setup_intent echo is present (AC2)')`, `it('keeps the refusal when the echo status is not succeeded (AC2)')`; mock shape = the user-pasted body minimally adapted (id/status/payment_method/type/code only, plus doc_url if the harness echoes it). The "one save per attempt" assertion extends the existing exhaustive-order spec (`c.url.endsWith('/payment/setup-intent')` visitor arm at spec line ~165 already audits call order — extend, do not fork).
- Out-of-window + SSR + card-gate spec cases stay byte-untouched; `PaymentElement` stays `null` in the harness mock.

## Verification

Commands owed, run by the implementer and re-run by the closer at the close commit:

```
cd apps/admin && npm run test -- page.spec      # or the package's pinned jest invocation; record the exact command + config found
cd apps/admin && npx tsc --noEmit
cd apps/admin && npx eslint src/app/tenant-onboard/payment/page.tsx src/app/tenant-onboard/payment/page.spec.tsx
git status --short -- <everything outside the two paths>   # ⇒ empty
git log --oneline 0dc4e79e..HEAD -- '*.sql'                # ⇒ empty
git log --oneline 0dc4e79e..HEAD -- '.env'                 # ⇒ empty
```

## Risks / open questions

- **Runtime shape of the caught error**: client-side `stripe.confirmSetup` promise resolves `{error}` whose body is the gateway-proxied API error — the user's pasted live body is an Stripe API error and is the ground truth for the fields read (`code`, `setup_intent.status`, `setup_intent.payment_method`). If the implementer cannot resolve the echo at runtime, the predicate stays fail-closed (no idempotent path) and the refusal stays visible — never fabricate.
- **Other lanes' bytes on the same file**: the `IN_WINDOW_STAGES` `'active'` hunk — preserved byte-identical; the closing commit confirms it lands untouched with `git diff` around the close (Supervisor verifies at close; any drift = STOP-LINE).
- **jsdom cannot reproduce bfcache re-restore** — see AC6 (b); never silently dropped.
- **Not decided here**: skip-render when `payment_method_present === true` (a user ruling); the SaaS founder lane; any re-titling of the UX copy; the 316g/316h seam's own dispatch.

## Notes

- The fail-closed posture is not weakened: only the `succeeded`-status echo unlocks the idempotent path; absent any of the pinned class members ⇒ HEAD behaviour.
- The user-pasted body is the AC5 fixture; it contains no secrets-worthy fields (test-mode object ids, `client_secret` NEVER asserted as sensitive — it is deliberately excluded from the fixture because it is a live credential; the spec stub constructs the echo from the class members only).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: jest (payment suite) + `tsc --noEmit` + eslint on touched paths; 15432-only for any venue work (none owed) | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — team lead, `A` floor, money-adjacent full seven-criteria review** | owed at close — never the implementer |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed at close; exit 0 |
| (pending) | (pending) | commit SHAs (slice / testing / close) — full close record | owed at close |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | ------------------- |
| 2026-11-16 | **Cut as TKT-369 under ADR-041's byte-frozen D9 — P2 bugfix, money-adjacent, full seven-criteria A-floor ladder owed; lane dispatch remains user-ruled** | The user live-tested the payment step at 2026-11-16T09:45:44Z and pasted the Stripe 400 (`setup_intent_unexpected_state` — "already succeeded"). The in-session routing answered by evidence (code path, spec path, Stripe error shape): the confirm leg has no idempotent class — the save side is replay-safe by the minted `idempotency-key`, the confirm side is not. The user ruled, in-session 2026-11-16: **"confirmSetup should be idempotent - skip if already done."** A money-adjacent bugfix bypass is forbidden, so the narrow path is explicitly denied; the full ladder applies. | Folding the fix into the live `/tenant-onboard/payment` file without a ticket (rejected — ticket-first rule + the file carries another lane's in-flight hunk); opening the skip-render scope (rejected — user ruled only the confirm leg; skip-render is a separate ruling owed by the user); treating the 400 as "expected Stripe behaviour, no fix owed" (rejected — the page swallows it as a card failure and strands the tenant mid-gate; the pm is already saved server-side at that moment and the code path owns that fact). |
| 2026-11-16 | **Foreign in-flight hunk isolation**: `IN_WINDOW_STAGES` `'active'` (uncommitted at HEAD) is another lane's change; this ticket never edits, stages, or relies on it; the closing commit proves byte-identity with `git diff --cached -- src/app/tenant-onboard/payment/page.tsx` carrying only this slice's hunks | Coordination by disjointing scopes only — any absorb would misattribute another lane's ruling to this ticket's commit; the freeze/joining rules of the shared tree are absolute here, and the banner never goes anywhere but the owner's commit. | Wholesale staging of the file at close (rejected — sweep-class defect, third of the session); rebasing around the foreign hunk (rejected — never amend/rebase anything not HEAD-and-yours). |
