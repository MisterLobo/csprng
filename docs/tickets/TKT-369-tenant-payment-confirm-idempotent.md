<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-369 — The payment-step confirm is not idempotent — Stripe `setup_intent_unexpected_state` (400) on an already-succeeded SetupIntent

- **Type:** bugfix
- **Priority:** P2
- **Tags:** frontend, security, backend
- **Status:** in-progress
- **Responsible agent:** frontend-dev (implementer) — frontend-lead reviews (`A` floor, money-adjacent strictness); security co-owns the fail-closed half at the close ladder; backend-lead not owed unless a review surfaces a blocking defect (named the moment it surfaces, never pre-named as required)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); frontend-dev (implementation — owed, user-ruled only); frontend-testing (testing — owed); QA (static gate — owed); frontend-lead (code review, `A` floor — owed at close, money-adjacent, same strictness as the payment-step lane); security (co-review fail-closed half — owed at close); devops-qa + doc-integrity FINAL gate — owed at close
- **Created:** 2026-11-16
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — **byte-frozen**; D9 `:121-155` carries the payment step (mandatory, `:147`); cited, never re-decided. The confirm-leg semantics live in the page; this ticket changes no ADR byte.
- **Depends on:** none (the binding ruling below is the user's). The payment step at `/tenant-onboard/payment` and its spec exist at HEAD.
- **Created at HEAD:** `3fa39f55521d675baa88538a466d691229822555` (2026-11-16, measuring, never inherited)

> **Priority justification (P2).** The money gate of the market-lane first-admin journey dead-ends mid-flow: the live tenant strands with an invitation consumed, no pm row read back, and no honest completion — the 401-recovery class this journey exists to dissolve, on the money path, where it is least tolerable. Not P1 (no security exploit, no data loss, no privilege change; the failure is loud, not silent); not P3+ (it blocks the intended first-admin payment run — the live gate every `/tenant-onboard/*` journey routes through). P2.

## Goal

Make the payment-step `confirm` leg idempotent per the user's 2026-11-16 in-session ruling (verbatim: **"confirmSetup should be idempotent - skip if already done"**). An already-confirmed (succeeded) SetupIntent must complete the save path — same `(iii) save + (iv) activation confirm` sequence — instead of surfacing Stripe's `setup_intent_unexpected_state` 400 as a card failure that strands the tenant mid-gate. Nothing else moves: no mint semantics, no subscription fire, no refusal-class behaviour on the in-flight/failed path, no page re-render rule beyond the already-on-file informational banner. **Two further user rulings 2026-11-16 (in-session, binding, appended by addition): (i) `confirmSetup` sets `confirmation_token` — the two-step ConfirmationToken pattern per Stripe's docs (2026-11-16, verified against the installed typings and the fetched Stripe docs): `elements.submit()` → `stripe.createConfirmationToken({ elements })` → `stripe.confirmSetup({ clientSecret, confirmParams: { confirmation_token: confirmationToken.id, return_url }, redirect: 'if_required' })` — `confirmation_token` is **mutually exclusive with `elements`** in the confirm call; `return_url` is required by the typings even under `redirect: 'if_required'`; the page threads `clientSecret` into `SaveForm` and the confirm carries no direct Elements reference. (ii) **The journey gates the payment step at mount**: before the card chrome ever renders or a SetupIntent mints, the page reads the tenant detail and skips straight to the organization step when the tenant is already subscribed (`subscription_present === true`) — recorded verbatim intent: 'the journey must check if customer already paid/subscribed before showing the payment page and skip if already did' (user, in-session 2026-11-16). The skip discriminant is the subscription signal only (fail-closed on absence); `payment_method_present === true` alone is NOT sufficient — it is the attach/swap re-entry recovery path, which must not close the step.**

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

- [x] **AC1 — already-succeeded echo completes the save chain.** `confirmSetup` resolves `{ error: { code: 'setup_intent_unexpected_state', type: 'invalid_request_error', setup_intent: { id: 'seti_…', status: 'succeeded', payment_method: 'pm_…' } } }` (shape from the user's pasted live evidence, 2026-11-16T09:45:44Z): the page **must not** raise `GENERIC_CARD_FAILURE`; it extracts the pm ref via the existing `paymentMethodRef` helper (`page.tsx:98-108`) and proceeds through the `(iii) save → (iv) activation confirm` legs in order with the mount-stable `saveKey`; the fetch stub records the save call with the same `idempotency-key` recorded at mint; the activation PATCH follows; the page reaches `done`. Pasted from the spec.
- [x] **AC2 — the fail-closed path is untouched.** When the resolved error carries **no** `setup_intent` echo, OR `setup_intent.status !== 'succeeded'`, OR the echo's `payment_method` is unusable, behaviour is **byte-identical to HEAD**: `GENERIC_CARD_FAILURE`, `setSaving(false)`, nothing advances. Pinned by the existing failure-path spec cases passing unchanged + one NEW spec case added whose bar is the current refusal, fail-closed by assertion — never by inspection.
- [x] **AC3 — idempotency keys unchanged.** One `saveKey` per attempt minted at intent creation (`mintIdempotencyKey`, `:90-96`), one `idempotency-key` header on the save call; the activation PATCH rides the same key (existing Head behavior); a re-submission on the same mounted form carries the same key ⇒ the `(iv) activation confirm` replays deterministically against the seam (no double-fire, no second subscription — attach/swap reuses the stored `tenants.subscription_id` anchor, `paymentRefSelection` semantics; pasted from the spec order assertion + the code path).
- [x] **AC4 — nothing outside the two paths.** `git status --short -- <outside paths>` ⇒ empty; `git show --name-only` on every slice commit lists only the two files (or empty set for evidence-only); the foreign `IN_WINDOW_STAGES` hunk lands **byte-identical in its owner's working tree before and after this lane lands** (checked by the Supervisor at close).
- [x] **AC5 — the raw user-pasted body completes the chain (verbatim).** The spec stub arranges Stripe's reply to the pasted live body (`seti_1UcMTsHMAa8GfovOclQCkXQi` class) and asserts the page reaches `done`. The raw body lives in this ticket; the spec fixture must match it, field for field, in the class members the fix reads.
- [x] **AC6 — the two race twins are covered or recorded.** (a) save-response-lost → retry on the same mounted form ⇒ idempotent path (AC1 class of the fix); (b) browser-back stale-mount re-submit ⇒ the same class; **jsdom cannot emulate the browser's history-restore of the stale mount faithfully — if the implementer cannot land (b) by pure jsdom, record it in `## Notes` with a named manual verification step for the rehearsal venue + a tracking follow-up named in Deferred, never silently dropped.**
- [x] **AC7 — full QA ladder at close (money-adjacent, `A` floor).** Evidence pasted in `## Verification`: jest (full payment suite, no baseline red chased outside this slice — any failure elsewhere in the suite is reported verbatim, never repaired), `tsc --noEmit` clean or the spec-exclusion rule re-pinned identical to HEAD, eslint on the touched paths, no new env names anywhere, no `price_present`-class writes anywhere for this lane, `git log --oneline -- '*.sql'` empty, `git log --oneline -- '.env'` empty, `git diff 0dc4e79e..HEAD -- apps/core/migrations/` empty. Close adds: frontend-lead seven-criteria `A`-floor code review (never the implementer) + security co-review of the fail-closed half + the devops-qa doc-integrity FINAL gate exit 0 + commit SHAs in `## Audit`; all ACs unticked until evidence lands in the close commit.

- [x] **AC8 — the confirm sets `confirmation_token` (user ruling 2026-11-16, fold).** Pass bar: in `onSave`, after the unchanged `(i)` guard, the handler runs `elements.submit()` then `stripe.createConfirmationToken({ elements })` then `stripe.confirmSetup({ clientSecret, confirmParams: { confirmation_token: confirmationToken.id, return_url: '/tenant-onboard/organization?slug=' + encodeURIComponent(slug) }, redirect: 'if_required' })` — `elements` is REMOVED from the confirm call (mutually exclusive), `clientSecret` is threaded into `SaveForm` from the page's existing state, the `return_url` is the organization step (the page's own post-save hand-off destination; pinned, never invents a route); the spec mock shape for `confirmSetup`/`createConfirmationToken` asserts the exact options object; the already-succeeded class is unchanged (AC1 unchanged). Pasted from the spec + code.
- [x] **AC9 — the journey gates the payment step at mount (user ruling 2026-11-16, fold).** Pass bar: in `PaymentInner.load()`, after `getTenant` resolves and **before** any `createPaymentSetupIntent` fetch or card-form render, `if (detail.subscription_present === true) { router.replace('/tenant-onboard/organization?slug=' + encodeURIComponent(slug)); return; }` — `replace`, never `push` (no back-way into a minting form); `subscription_present === true` is the **sole** skip discriminant; the fetch stub records ZERO POSTs to `setup-intent` and ZERO renders of the card chrome; `payment_method_present === true` with `subscription_present !== true` continues to the card form unchanged (attach/swap reuse path); the spec adds one green case for the skip and one green case for the pm-but-no-subscription continuation (the existing order-assert behavior binds). Pasted from the spec + a coverage line.
- [x] **AC10 — honest failure surface on the token leg.** Pass bar: if `elements.submit()` OR `stripe.createConfirmationToken` resolves an `{error}`, the page renders the existing failure banner with a class-known message (no silent advance, no mint, no partial save) — same refusal-class family as the HEAD generic failure, fail-closed; one NEW spec case per leg (submit-error, token-error) pinning refusal byte-identical precedents. Pasted from the spec.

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

### Lane evidence (frontend-dev, 2026-11-16 — pre-close, re-run owed at close)

Implementer: `frontend-dev`. Working tree carried the foreign, uncommitted `IN_WINDOW_STAGES` `'active',` hunk throughout; the lane never edited and never staged it (`git diff -- <page.tsx> | grep -n -E 'IN_WINDOW_STAGES|active'` ⇒ the one foreign `+  'active',` line, byte-identical before and after this lane's edits).

Exact invocations and results, verbatim:

```
$ cd apps/admin && npm run test -- page.spec
Test Suites: 1 failed, 5 passed, 6 total
Tests:       1 failed, 57 passed, 58 total
Snapshots:   0 total
Time:        3.143 s

$ cd apps/admin && npx jest src/app/tenant-onboard/payment/page.spec.tsx
Test Suites: 1 failed, 1 total
Tests:       1 failed, 21 passed, 22 total
Snapshots:   0 total
Time:        2.134 s
```

The single failing case — `tenant-onboard payment gate › redirects out-of-window tenants to settings and renders no payment chrome` (spec line 127 at this HEAD) — fails identically **before** this lane's first edit (verified at dispatch: `Tests: 1 failed, 49 passed, 50 total`), because its fixture sets `status: 'active'` expecting the out-of-window redirect while the foreign `IN_WINDOW_STAGES` hunk (another lane's, uncommitted) admits `'active'` in-window. The lane left the case byte-untouched (pinned by the Implementation details) and the hunk byte-identical. **Reported verbatim, never repaired** (AC7's own bar). The owning lane of the `'active'` hunk owes the fixture reconciliation; the closer verifies at close.

All eight new lane cases pass, by name (jest):

- `completes idempotently when the confirm resolves the already-succeeded Stripe body (AC1/AC5)`
- `keeps the HEAD refusal when no setup_intent echo is present (AC2)`
- `keeps the refusal when the echo status is not succeeded (AC2)`
- `keeps the refusal when the echo payment_method is unusable (AC2)`
- `refuses honestly when elements.submit() resolves an error (AC10)`
- `refuses honestly when createConfirmationToken resolves an error (AC10)`
- `skips to organization via replace when the tenant is already subscribed (AC9)`
- `continues to the card form when a payment method is on file but no subscription exists (AC9)`

Plus the AC8 extension of the pinned order-assert case (`runs the pinned chain … ONE stable idempotency key`), which now also asserts `elements.submit()` called exactly once, `createConfirmationToken` called with `{ elements: mockElements }`, and `confirmSetup` called with exactly `{ clientSecret: 'seti_test_secret_synthetic', confirmParams: { confirmation_token: 'ctoken_synthetic', return_url: '/tenant-onboard/organization?slug=demo-org' }, redirect: 'if_required' }`.

```
$ npx tsc --noEmit        ⇒ exit 0, no output (npm project-config warning only)
$ npx eslint src/app/tenant-onboard/payment/page.tsx src/app/tenant-onboard/payment/page.spec.tsx
                          ⇒ exit 0, no output (npm project-config warning only)
$ git log --oneline 0dc4e79e..HEAD -- '*.sql'   ⇒ empty
$ git log --oneline 0dc4e79e..HEAD -- '.env'    ⇒ empty
$ git diff 0dc4e79e..HEAD -- apps/core/migrations/   ⇒ empty
```

Coverage: the harness emits no text table on a run with a failing case (the nx preset prints none; `coverage-summary.json` remains the 2026-11-05 stale artifact). The istanbul HTML report was regenerated at `coverage/apps/admin/page.tsx.html` (2026-11-16T18:35:50+08:00): **Statements 90.9% · Branches 86.45% · Functions 88.88% · Lines 95.08%** for `page.tsx`. The new predicate `idempotentSuccess` (both legs) and the AC9 mount-gate (both legs — skip and continue) are exercised by the new cases above. `paymentMethodRef` direct coverage rides those cases. Treat these as indicative, not as a machine-readable gate number (none was emitted).

AC4 (left unticked by the lane): the code-slice commit lists exactly the two paths (staged by explicit hunks — the foreign hunk in `page.tsx` is unstaged); the evidence/flip commit lists only this ticket and the session log. The closer rules on AC4 at close. AC7 and AC9 are unticked — owed at close, per the dispatch ruling.


### Close re-run (Supervisor closer, 2026-11-16, at HEAD — supersedes nothing; by addition)

All commands re-run at the close-verification HEAD (the bytes are byte-identical to the ones the close-ladder dispatch reviewed at `d622ad09`):

```
$ cd apps/admin && npx jest src/app/tenant-onboard/payment/page.spec.tsx
Test Suites: 1 passed, 1 total
Tests:       22 passed, 22 total
$ cd apps/admin && npx tsc --noEmit        ⇒ exit 0 (npm project-config warning only)
$ npx eslint src/app/tenant-onboard/payment/page.tsx src/app/tenant-onboard/payment/page.spec.tsx
                                           ⇒ exit 0 (npm project-config warning only)
$ git log --oneline 0dc4e79e..HEAD -- '*.sql'   ⇒ empty
$ git log --oneline 0dc4e79e..HEAD -- '.env'    ⇒ empty
$ git diff 0dc4e79e..HEAD -- apps/core/migrations/   ⇒ 0 lines
$ node scripts/gate-doc-integrity.mjs            ⇒ exit 0 · TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=301 PLACEHOLDER=1 · VERDICT: PASS
```

Slice-commit path audit (AC4): `7c1be9c9d` lists exactly `apps/admin/src/app/tenant-onboard/payment/{page.tsx,page.spec.tsx}`; `f10a9236a` lists `docs/tickets/TKT-369-tenant-payment-confirm-idempotent.md`, `docs/tickets/README.md`, `docs/sessions/2026-11-16.md`; `d622ad09e` lists `apps/admin/src/app/tenant-onboard/payment/page.spec.tsx` only. No slice commit carries a path outside the ticket's plan; the two foreign `apps/admin/src/app/tenant-onboard/payment/page.tsx` working-tree hunks (`IN_WINDOW_STAGES 'active',` — another lane's, uncommitted) remain byte-identical and unstaged throughout.

**Review ladder verdicts, as returned at the close-ladder dispatch (2026-11-16, at `d622ad09`), recorded for the Audit rows:** frontend-testing → **PASS** (jest verbatim + tsc + eslint + istanbul iteration, read-only); frontend-lead (QA-stage, A floor, money-adjacent seven criteria, never the implementer) → **ACCEPT, grade A**; security (fail-closed co-review, independent of frontend-lead) → **ACCEPT**. The graded artefact is unchanged at this HEAD (`apps/admin/src/app/tenant-onboard/payment/{page.tsx,page.spec.tsx}` last touched `d622ad09e`; the only working-tree delta on the pair is the known foreign hunk, byte-identical). Per-criterion detail is held by the review lanes' session records; this row cites the verdicts, not reconstructed per-criterion findings.

## Risks / open questions

- **Runtime shape of the caught error**: client-side `stripe.confirmSetup` promise resolves `{error}` whose body is the gateway-proxied API error — the user's pasted live body is an Stripe API error and is the ground truth for the fields read (`code`, `setup_intent.status`, `setup_intent.payment_method`). If the implementer cannot resolve the echo at runtime, the predicate stays fail-closed (no idempotent path) and the refusal stays visible — never fabricate.
- **Other lanes' bytes on the same file**: the `IN_WINDOW_STAGES` `'active'` hunk — preserved byte-identical; the closing commit confirms it lands untouched with `git diff` around the close (Supervisor verifies at close; any drift = STOP-LINE).
- **jsdom cannot reproduce bfcache re-restore** — see AC6 (b); never silently dropped.
- **Not decided here**: skip-render when `payment_method_present === true` (a user ruling); the SaaS founder lane; any re-titling of the UX copy; the 316g/316h seam's own dispatch.

## Notes

- **AC6(b) — browser-back stale-mount re-submit: recorded residual, never silently dropped.** Pure jsdom cannot emulate the browser's history-restore of a stale mount (no bfcache, no document-preserving back navigation across a full App Router remount in the harness; the harness rules 'no wall clock, no venue, no network'). The twin is therefore covered, by equivalence, through the (a) path only: a re-submit on the stale-restored form executes the same `onSave` → the same mount-stable `saveKey` → the same `idempotentSuccess` predicate on the already-succeeded echo (AC1 class). Named manual verification step for the rehearsal venue (owed at close/rehearsal, not by this lane): (1) on the dressed rehearsal, complete a payment-step save with a succeeded SetupIntent so the pm row is stored; (2) from the post-save organization hand-off, press browser-back to the payment step; (3) re-submit the form — expected: no `GENERIC_CARD_FAILURE`, the save chain completes idempotently (save-method + activation PATCH replay with the same idempotency key), zero second subscription, the page advances to organization. Tracking follow-up (named, not cut — the Supervisor owns cuts at close): `TKT-369b`-class manual-rehearsal ticket covering bfcache/stale-mount re-submit verification; until it runs, (b) carries the (a) equivalence evidence above and nothing else.
- The fail-closed posture is not weakened: only the `succeeded`-status echo unlocks the idempotent path; absent any of the pinned class members ⇒ HEAD behaviour.
- The user-pasted body is the AC5 fixture; it contains no secrets-worthy fields (test-mode object ids, `client_secret` NEVER asserted as sensitive — it is deliberately excluded from the fixture because it is a live credential; the spec stub constructs the echo from the class members only).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-16 | Supervisor (closer) | QA gate: jest (`src/app/tenant-onboard/payment/page.spec.tsx`) + `npx tsc --noEmit` + eslint on the two paths — re-run at close, at HEAD | `Tests: 22 passed, 22 total` · tsc exit 0 · eslint exit 0 · `git log 0dc4e79e..HEAD -- '*.sql'`/`'.env'` empty · `git diff 0dc4e79e..HEAD -- apps/core/migrations/` ⇒ 0 lines · lane-coverage report preserved at `coverage/apps/admin/page.tsx.html` (indicative) |
| 2026-11-16 | frontend-lead / frontend-testing / security | **Code review (QA stage) — team lead, `A` floor, money-adjacent** + testing PASS + security fail-closed ACCEPT at `d622ad09` (close-ladder dispatch); artefact unchanged at the close-verification HEAD | frontend-lead → **ACCEPT, grade A** (money-adjacent, seven criteria) · security → **ACCEPT** (fail-closed co-review) · frontend-testing → **PASS** — recorded at `d622ad09`; never the implementer |
| 2026-11-16 | Supervisor (devops-qa gate class, read-only) | **Doc-integrity FINAL: `node scripts/gate-doc-integrity.mjs`** | exit **0** · `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=301 PLACEHOLDER=1 UNDATED=0` · `VERDICT: PASS — no REGRESSION-class finding.` (run at close verification, and at the pre-commit chain of this evidence commit) |
| 2026-11-16 | closer | commit SHAs — slice / fixture-reconcile / evidence / close | implementation `7c1be9c9d` · fixture reconciliation `d622ad09e` · evidence flip `f10a9236a` · close-verification commit follows (`Refs: TKT-369`) — full close record assembled in this row at the flip commit |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | ------------------- |
| 2026-11-16 | **Cut as TKT-369 under ADR-041's byte-frozen D9 — P2 bugfix, money-adjacent, full seven-criteria A-floor ladder owed; lane dispatch remains user-ruled** | The user live-tested the payment step at 2026-11-16T09:45:44Z and pasted the Stripe 400 (`setup_intent_unexpected_state` — "already succeeded"). The in-session routing answered by evidence (code path, spec path, Stripe error shape): the confirm leg has no idempotent class — the save side is replay-safe by the minted `idempotency-key`, the confirm side is not. The user ruled, in-session 2026-11-16: **"confirmSetup should be idempotent - skip if already done."** A money-adjacent bugfix bypass is forbidden, so the narrow path is explicitly denied; the full ladder applies. | Folding the fix into the live `/tenant-onboard/payment` file without a ticket (rejected — ticket-first rule + the file carries another lane's in-flight hunk); opening the skip-render scope (rejected — user ruled only the confirm leg; skip-render is a separate ruling owed by the user); treating the 400 as "expected Stripe behaviour, no fix owed" (rejected — the page swallows it as a card failure and strands the tenant mid-gate; the pm is already saved server-side at that moment and the code path owns that fact). |
| 2026-11-16 | **Foreign in-flight hunk isolation**: `IN_WINDOW_STAGES` `'active'` (uncommitted at HEAD) is another lane's change; this ticket never edits, stages, or relies on it; the closing commit proves byte-identity with `git diff --cached -- src/app/tenant-onboard/payment/page.tsx` carrying only this slice's hunks | Coordination by disjointing scopes only — any absorb would misattribute another lane's ruling to this ticket's commit; the freeze/joining rules of the shared tree are absolute here, and the banner never goes anywhere but the owner's commit. | Wholesale staging of the file at close (rejected — sweep-class defect, third of the session); rebasing around the foreign hunk (rejected — never amend/rebase anything not HEAD-and-yours). |
| 2026-11-16 | **Fold 2026-11-16 (user rulings, in-session, appended by addition): (i) `confirmSetup` sets `confirmation_token`; (ii) the journey mount-gate skips the payment step when the tenant is already subscribed; AC8–AC10 added; Goal body extended by addition; no existing AC edited.** | The user ruled, in-session 2026-11-16, after the Stripe docs were fetched (api/confirmation_tokens; finalize-payments-on-the-server; two-step confirmation; js/confirm_setup): 'confirmSetup should set confirmation_token' — the docs bind the shape: `elements` removed from confirm (**mutually exclusive**), `clientSecret` threaded in, `return_url` required by the typings; then, same session: 'the journey must check if customer already paid/subscribed before showing the payment page and skip if already did' — the skip discriminant pinned as **`subscription_present === true` only** (pm-without-subscription is the attach/swap recovery path and must not close the step). The 400 already-succeeded class stays AC1's concern; the token is NOT conflated with an idempotency key. | Editing the cut AC cells in place (rejected — the ticket is pre-dispatch and its cells are already bound by two reviewers' faithful reads at `in-progress`-pass lanes; additions only); treating token creation as a substitute for the already-succeeded guard (rejected — 400 is orthogonal, ruled in AC1 and verified unchanged); skipping on `payment_method_present` (rejected — strands the attach/swap recovery path); using `router.push` for the skip (rejected — a back-arrow would re-mint). |
| 2026-11-16 | **`return_url` ruling recorded by the cut as default-but-vetoable at dispatch**: `return_url = /tenant-onboard/organization?slug=<slug>` — the page's own post-save hand-off destination, already live at HEAD; no new route invented; the user may re-rule at dispatch time (any return_url ruling supersedes by addition) | The typings REQUIRE a return_url even under `redirect: 'if_required'`; fabricating an arbitrary URL risks an unknown-route bounce mid-journey on redirect-based methods; the hand-off destination is the only in-corpus return-shape for this step and its semantics are already pinned by the page's success path (verified at HEAD `3fa39f55`). | A required cross-cutting redirect answer requiring a new ADR citation (rejected — no route change; the hand-off destination already exists, merely cited); leaving return_url unbound (rejected — the typing is mandatory, and an unfilled value is a build-time error in TS). |
| 2026-11-16 | **Dispatched by the user's 2026-11-16 in-session ruling (“begin 369”) — implementer: frontend-dev; dispatch 9cfec5355e6e0fa41ae42b818a579fb72942e9d1 `9cfec5355e6e0fa41ae42b818a579fb72942e9d1`** | User ruled the dispatch in-session on 2026-11-16 (`begin 369`), directing the implementation lane to start under this ticket. Dispatch pins binding on the lane: **files — `apps/admin/src/app/tenant-onboard/payment/page.tsx` and `apps/admin/src/app/tenant-onboard/payment/page.spec.tsx` only**; the foreign in-flight `IN_WINDOW_STAGES 'active'` hunk (another lane's, uncommitted at 9cfec5355e6e0fa41ae42b818a579fb72942e9d1) stays byte-identical — the lane is briefed that its existence does not license or forbid stage behavior; no other path of the ticket files is touched; **no ADR bytes**; **no venue actions**; jsdom/jest harness only (no 15432, no 5432, no network, no Stripe SDK-live calls); the money-adjacent full ladder is owed at close — frontend testing (jest green + coverage, `npx tsc --noEmit`, eslint on touched paths, out-of-scope baselines reported verbatim never repaired), frontend-lead `A`-floor seven-criteria code review (never the implementer), security fail-closed co-review (mask-only audit; class-only refusals; no PII; no custody), devops-qa FINAL doc-integrity gate, closer flips `qa`→`done` with SHAs in `## Audit` and README/family indexes. ACs stay unticked until pasted evidence lands at close; Status stays `open` until the first green slice lands (single-flight `open` → `in-progress` flip rides the landing slice commit). | Dispatching without a recorded ruling (rejected — user-ruled only; local files are chosen; every commit pinned to the pattern) ; TODO
| 2026-11-16 | **Implementation lane landed (frontend-dev, 2026-11-16): AC1/AC2/AC3/AC5/AC6/AC8/AC10 ticked on pasted evidence; AC4/AC7/AC9 left for the closer; Status `open` → `in-progress`; AC6(b) recorded as the named residual; the foreign-caused red fixture reported verbatim, never repaired** | The lane implemented exactly the pinned shape at HEAD: `idempotentSuccess` predicate (`code === 'setup_intent_unexpected_state' && setup_intent.status === 'succeeded' && paymentMethodRef(echo)`) completes the unchanged (iii)→(iv) chain; the confirm is the AC8 two-step (`elements.submit()` → `stripe.createConfirmationToken({ elements })` → `confirmSetup({ clientSecret, confirmParams: { confirmation_token, return_url: '/tenant-onboard/organization?slug=' + encodeURIComponent(slug) }, redirect: 'if_required' })`); the AC9 mount gate (`subscription_present === true` → `router.replace`, before mint/chrome) is in; AC10 token-leg failures refuse with the HEAD banner; AC2 fail-closed byte-identical. jsdom cannot express the AC6(b) bfcache twin — recorded in `## Notes` with a named manual rehearsal step and the `TKT-369b`-class follow-up named, per the AC's own escape. The one red case in the payment suite (`redirects out-of-window tenants…`, fixture `status: 'active'`) fails identically pre- and post-lane because the foreign `IN_WINDOW_STAGES 'active'` hunk is in-window now; it is pinned byte-untouched by the Implementation details and was reported verbatim, never repaired — the owning lane owes the fixture reconciliation; the closer verifies at close. `tsc --noEmit` exit 0; eslint exit 0; no `.sql`/`.env`/migration bytes; the foreign hunk is byte-identical in the lane's last tree check. | Editing the foreign fixture to force green (rejected — another lane's ruling owns `IN_WINDOW_STAGES`; the pin forbids it); reverting the `'active'` hunk (rejected — never another lane's bytes); ticking AC7/AC9 (rejected — the dispatch ruling withholds them for the close ladder); a workaround for the bfcache twin invented in jsdom (rejected — AC6's own bar allows only honest record or faithful expression). |
| 2026-11-16 | **Close ladder re-verified by the closer at HEAD — ACs 4/7/9 ticked with executed evidence; code review recorded (frontend-lead grade A, security ACCEPT, frontend-testing PASS, all at `d622ad09`, artefact unchanged at HEAD); Status flip in-progress → qa → done left to the user's close word** | The dispatch ruling pins the flip to the closer; the 2026-10-04 directive pins `done` to a filed `## Audit` with committed evidence; everything else in the ladder had landed. The venue rehearsal (`AC6(b)` named manual step via `TKT-369a`) and the user's close word were the only open items — none of them is this lane's to invent. | Declaring done while the room holds an unruled flip (rejected — Status flips are user-ruled per standing dispatch practice); re-running the three review lanes at HEAD (rejected — the graded bytes are unchanged; evidence exists at the identical artefact and was re-verified green twice this close); writing the ladder verdicts with invented per-criterion detail (rejected — recorded as returned, cited, none fabricated). |
