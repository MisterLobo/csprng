<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-370 — First-billing preview on /tenant-onboard/payment — additive mask-safe plan_preview projection

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, backend, ops, wire-shape
- **Status:** draft
- **Responsible agent:** user (dispatch ruling owner) — until then, no agent implements
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); frontend-dev (build lane when dispatched); frontend-lead / security / frontend-testing (QA ladder when dispatched — money-adjacent display class); devops-qa (doc-integrity FINAL at close); not-dispatched-until-user-rules
- **Created:** 2026-11-16
- **Created at HEAD:** `91e34c326fd0a554aa5e529b50c96d9c362057ac` (2026-11-16, measuring at cut)

> **Priority justification (P2).** Money-facing display on the first-admin payment step: the tenant is being asked to save a card against an invisible invoice. User-reported at the 2026-11-16 live rehearsal ("the payment page did not show a preview of first billing"). Not P1 (no money moves, no authz, no tenant isolation touched — display-only), P0); not P3+ (a money-display gap on the exact step where the user must consent to a charge).

## Goal

The first-admin payment step shows the tenant a read-only preview of their first invoice — amount, currency, cadence — sourced from the **committed operator policy artefact** (the same rows the deploy-time provisioner converges Stripe against), server-pinned, never fabricated: if the source is absent, unparseable, or carries no row for the tenant's pinned plan key, the preview renders **nothing**. No Stripe call is added anywhere on this path; no money moves; no PAN crosses anything new.

Source of truth for list prices: `infrastructure/catalog/artefacts.json` (deploy copy) / `apps/core/artefacts.json` (module copy — an existing accepted duplicate; both rows at HEAD are byte-identical: `pro` 9900 usd month · `scale` 39900 usd month · `enterprise-monthly` 150000 usd month · `enterprise-annual` 1800000 usd year; `interval_count = 1`; **USD-only by artefact rule; no trial cells exist**). `public.plans` is a presence ledger only — it carries no amount, currency, interval or period cell and structurally **fails closed on any amount-class column** (migration 000050) — and is therefore never the source.

## Acceptance criteria

- [ ] **AC1 — additive `plan_preview` cell on `TenantDetail` (proto3, optional).** Fields exactly: `plan_key` (string, echo of the tenant's pinned plan key), `unit_amount` (int64, minor units), `currency` (string), `interval` (string, `month`|`year`), `interval_count` (int32, =1 at HEAD). Server-pinned; never client-supplied; no other cells added. When absent, proto field omitted (absence semantics of `optional` presence).
- [ ] **AC2 — one source, one parser.** Core resolves the preview by parsing the artefact with the **existing** `catalogprovision.ParsePolicyArtefact` semantics (closed schema, fail-closed). No second parser. Startup behaviour mirrors the provisioner's fail-closed posture: artefact unreadable at wire-up ⇒ the preview field is absent for all tenants; unparseable artefact at a cold boot ⇒ the wire serves what the boot path rules (implementer pins this in `## Implementation details` at fold time) — **never** a partial row set, never a guessed price, never a fixture value.
- [ ] **AC3 — the four cells only across every hop.** proto `TenantDetail` → core projection → ops endpoints (`TenantJourneyEndpoints`) → admin DTO (`apps/admin/src/lib/tenant-journey/api.ts`). No id, no lookup_key, no metadata cell, no Stripe object echo, no subscription id, never any pm material; never a new log line at any hop; no `payment_method_present|…` leakage into the preview cells.
- [ ] **AC4 — render contract (`/tenant-onboard/payment`).** When `plan_preview` is present: render one read-only line in a `wzField` placed **before** the Payment Element form (banner-class copy): plan id + `First charge: $<formatted> <CURRENCY> — every <month|year> — when your card is confirmed.` Amounts formatted from minor units for `usd` (e.g. `9900 → $99.00`, `1800000 → $18,000.00`), currency shown as-is uppercase; no conversion, no FX, no rounding invention beyond minor-unit formatting; no trial sentence (no trial exists — render nothing, never "trial: none" copy). When absent, render nothing (today's HEAD behaviour preserved).
- [ ] **AC5 — hidden on the skip path.** No preview renders when the AC9/TKT-369 mount gate fires (`subscription_present === true`); the existing `router.replace` behaviour is byte-untouched. Preview lives inside `PaymentInner`'s rendered form area only.
- [ ] **AC6 — spec pins (`page.spec.tsx`).** (i) present-case: preview line renders with the exact formatted amount for each of the four artefact rows (fixture parse of the same rows — no hard-coded copies); (ii) absent-field case: nothing renders, form and mount gate unchanged; (iii) skip-path case: zero preview renders post-redirect; (iv) no `organization` hand-off change — `return_url`, save/PATCH legs, mount-gate `subscription_present === true` rule, and `payment_method_present` never-skip rule are all byte-untouched.
- [ ] **AC7 — money-leg freeze.** No Stripe SDK call introduced, no new invocation, no new money movement, no new idempotency/key semantics; `setup_intent_unexpected_state` handling (TKT-369) byte-untouched; IN_WINDOW_STAGES foreign hunk (another lane's, `page.tsx`) untouched — if the build must touch that hunk's file, byte-identity of the foreign hunk is verified at every intermediate commit.
- [ ] **AC8 — gates + QA ladder at close.** jest payment suite green (58/58 + new cases) · `tsc --noEmit` 0 · eslint 0 on touched paths · `doc-integrity` FINAL exit 0 · `frontend-testing` PASS · `frontend-lead` A-floor code review (money-adjacent display strictness as for TKT-316g/TKT-369) · `security` fail-closed co-review (fail-closed on any parse/absence deviation — no number shown beats a wrong number shown) · session record + README mirror + `## Audit` grade row.

## Scope

In scope:
1. proto `TenantDetail` — additive `optional PlanPreview plan_preview = 15;` + `message PlanPreview { plan_key = 1; unit_amount = 2; currency = 3; interval = 4; interval_count = 5; }` (wire numbers pinned at fold, gaps verified against HEAD).
2. core `getTenant` projection (`internal/journey` contracts + handler wiring; reuse `catalogprovision` artefact load once at wiring time; map `plan_key → row`; rows not in artefact ⇒ absent).
3. ops `apps/ops/TenantJourneyEndpoints.cs` — explicit cell mapping for the new message (positional/explicit each, following the `subscription_present` pattern).
4. admin `apps/admin/src/lib/tenant-journey/api.ts` — `TenantDetail.plan_preview?: { … }` (additive, `optional` semantics).
5. `apps/admin/src/app/tenant-onboard/payment/{page.tsx,page.spec.tsx}` — the AC4 render + AC6 cases.

Out of scope (never part of this ticket):
1. No Stripe SDK call anywhere on this path (not even reads) — the artefact is the only permitted price source.
2. No `public.plans` schema or row changes; no artefact file bytes edited (either copy); no deploy-manifest changes.
3. No change to payment legs, confirm semantics, idempotency keys, IN_WINDOW_STAGES, the AC9 mount gate, or `payment.go` (bypass lane).
4. No `settings/tenant`, organization, billing page rendering (preview is payment-page-only).
5. No preview of future invoices beyond the first; no subscription state display; `subscription_present` stays the only projection signal and stays unchanged.
6. apps/web frozen lane; 5432; migration files; `.env`.

## Implementation details

- Artefact resolve at boot: parse once, build `map[plan_key]row` from the closed five-key artefact; any parse error ⇒ the loader exits (fatal) in environments where the artefact is required for the provisioner (shared gate), and the preview field is simply absent where it is not — the implementer states at fold which gate each environment hits; both states are AC2-compliant (nothing fabricated either way).
- `unit_amount` formats as minor units per currency **usd** only at HEAD (artefact rule): format helper in the page (`99.00/399.00/1500.00/18000.00`), `interval` → `every month|every year`, trailing `interval_count === 1` silent (always 1 today — carried on the wire for shape, never rendered).
- Render placement: inside `wzBody`, immediately before the `Elements` block; `wzAlert wzAlertInfo` tone; single line of text; no button, no link, no emphasis beyond semibold amount; `data-testid="first-billing-preview"` for spec.
- Absent-field elision: `tenant.plan_preview ? … : null` — identical elision family as the PM-present banner.
- Spec fixtures: four rows parsed from a test artefact fixture (write minimal `artefacts.fixture.json` under `apps/core` testdata or an inline array in the Go projection test; do **not** fork parser logic in the spec; the admin spec mocks `getTenant` responses directly, so copy the committed rows into the fixture verbatim with a comment naming the file).
- Wire-number pinning at fold: verify `tenant.proto` HEAD next free tag (15) and `contracts_draft.go` FieldPlanPreview? (no — core wire mapping goes through the existing projection, no new RPC; the additive message rides the existing `GetTenantResponse`).
- If strictness of the admin DTO mapper (`handleTenantJourneyError`/DTO guard) rejects unknown cells during the intermediate window: all hops land in ONE landing commit-set per QA ladder — no mixed-deploy window objections are handled by the fold, not here.

## Notes

- 2026-11-16, user report at live rehearsal: "the payment page did not show a preview of first billing". User ruling recorded here by the cutter, verbatim decision: **additive wire-shape addition** (chosen over text-only preview without an amount, and over deferring to the SaaS billing surface). Mask-first ruling stands: no PII in the cells, catalog list prices only.
- `public.plans` value-free invariant is load-bearing — ADR/migration 000050 pins "fails closed on any amount-class column name"; the preview must never route through it.
- Related: TKT-365b (plans registry), TKT-365c/f (provisioner), TKT-365g (seed), TKT-316g (the payment step itself), TKT-369 (confirm idempotency), TKT-369a (bfcache residual — workspace sibling of the same page).
- The two committed artefacts (`apps/core/artefacts.json`, `infrastructure/catalog/artefacts.json`) are byte-identical at HEAD — drift guard would be a finding in G (hygiene) at review if they ever diverge; not in scope to fix here.

## Verification

- [ ] jest payment suite green incl. AC6 cases; `tsc --noEmit` exit 0; eslint exit 0 on touched paths
- [ ] four artefact rows render correct preview text in spec (fixture-pinned)
- [ ] absence ⇒ byte-identical HEAD render (regression case in spec)
- [ ] mount-skip path renders zero preview (spec)
- [ ] no Stripe symbols in the diff (`grep -E 'stripe|Stripe' page.tsx page.spec.tsx` ⇒ none added)
- [ ] doc-integrity FINAL exit 0 at close
- [ ] security co-review + frontend-lead A-floor on file at close

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | jest payment suite + `tsc --noEmit` + eslint on touched paths; `doc-integrity` FINAL exit 0 | owed at close |
| (pending) | (pending) | **Code review (QA stage) — frontend-lead, `A` floor, money-adjacent display class** | owed at close — never the implementer |
| (pending) | (pending) | **security fail-closed co-review** (fail-closed on any parse/absence deviation) | owed at close |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-16 | **Additive `TenantDetail.plan_preview` projection sourced from the committed artefact — never Stripe, never `public.plans`** | User ruling 2026-11-16 chose the wire-shape addition; measured constraints: `public.plans` is a value-free presence ledger (000050 fails closed on amount-class columns) — no amount exists there by law; Stripe holds the live truth but a Stripe read on the payment path is a new runtime money-system dependency for a one-time display, and requires a live connection to the correct account in every environment — the artefact is the deploy-time seeded truth for list prices, committed, reproducible, and already parsed fail-closed by the provisioner; a read of the artefact has zero money-path risk. | Text-only preview with no amount (rejected by user); defer to SaaS billing surface (rejected by user); `public.plans` with new amount columns (violates the value-free invariant; never); live Stripe Price read at page load (rejected: adds a money-system read to a view path; correct source of list price but wrong layer — revisit only if the artefact ever cannot carry the preview). |
| 2026-11-16 | **Render on the payment page above the Payment Element, hidden on the subscription mount-skip path** | The one page whose every visitor is about to consent to a charge; the skip path must be byte-identical to HEAD; no second surface gains the money display. | Render on org/settings pages too (rejected — scope creep; settings/tenant is general-purpose, money display there invites confusion); always-render incl. skip path (rejected — the skip path redirects before chrome; preview would be invisible or leaky). |
| 2026-11-16 | **Catalog list-price cells (unit_amount, currency, interval, interval_count, plan_key echo) are permanently NOT mask-class and cross the wire in plaintext; a DHKE-wrap phase is cut, not deferred** | User ruling 2026-11-16: the preview ships plaintext with the `mask-class` ruling recorded here; list prices are catalog-public (committed twice at HEAD); the artefact is the server's own source of truth, so DHKE hides nothing from anyone who can act on it and nothing from packet observers who hold the committed file; the E2EE carrier in this repo exists for tenant-owned secrets the server must be unable to read — the price is server-served by design; encryption would add a nested handshake and per-reload keypair churn on the consent surface for zero capability removal. | Text-only placeholder with no amount (rejected at the original cut ruling); defer-to-billing-surface (rejected); Phase-1-now + Phase-2-deferred DHKE wrap (rejected by the user 2026-11-16 — cut: `record the ruling, wrap nothing`); `public.plans` new amount columns (rejected — value-free invariant, 000050). |
| 2026-11-16 | **SUPERSEDES my 2026-11-16 row above (and the draft shape as cut): list prices are not mask-class but class is the wrong test — the confirm surface is pinned amount-free by accepted ADR-012e; this ticket as drafted is not buildable at HEAD's corpus** | Found by the user 2026-11-16: (i) accepted ADR-012e (user, 2026-11-15) Not-decided rule 7 — "Amount echoes on the payment page — the confirm surface renders the cadence-qualified label only, never an amount"; binding product R-number ruling 9(5) (`bb152754`, cited at ADR-012e:49) — "UI: `/tenant-onboard/payment` readout = cadence-qualified plan label only — never an amount"; (ii) rule 6 — "The app/boot loading the policy artefact — boot reads the manifest only; the file is provisioner + CI + humans only" — my AC2 (core parses the artefact at boot) crosses it; (iii) rule 5 — amount cells nowhere in Postgres; (iv) ADR-012d accepted (D5/D10) + ADR-012a accepted (D1/D7) pin value-free/zero-Stripe-join; (v) the display-source ruling (2026-11-15, static product copy + CI sync guard, TKT-366) governs display surfaces only, expressly "not this confirm surface". The `9e661032` ruling ("plaintext fine / NOT mask-class / DHKE phase cut") treated masking as the only gate; masking is not permission — an explicit accepted-ADR pin beats it. Runtime Stripe reads are likewise excluded (zero-Stripe-join confirm discipline). **Blocked pending user ruling — (A) re-cut to the label-qualify pin only (no amount, no artefact, no wire); (B) a new explicit user ruling amending accepted ADR-012e by addition (lettered sibling) plus new review halves — only then does the amount echo build; (C) amount shown under the display-source ruling on a display surface (e.g. TKT-366 shape after it lands), never the confirm surface.** | Amount echo under the display-source ruling on the confirm page (rejected — ruling governs display surfaces; confirm surface is not one); static-copy amount on the confirm page (rejected — still an amount echo on the confirm surface, rule 7; needs (B)); Stripe Price read at render time (rejected — zero-Stripe-join discipline and rule 7 regardless of source); quiet narrowing of AC1/AC2/AC4 (rejected — supersedes by addition, not edit; the user rules, then the plan re-pins here). |

## Amendment (2026-11-16) — re-pinned under the ADR-012e amendment (user ruling): static CI-guarded first-charge line; the wire plan is void (superseded by addition, not edited)

**Effect of the user's ruling (2026-11-16, in session) and the ADR-012e amendment (2026-11-16):** the build for this ticket is the static-copy page line only. Everything else in this ticket is void by addition:

- **Void (never buildable, stands only as record):** `## Goal` as drafted; **AC1–AC8 as drafted**; `## Scope` (wire/proto/ops/projection work — none); `## Implementation details`; the earlier commit `bab291dbbab` (draft as cut) and commit `9e661032` ("list-price money cells permanently NOT mask-class" — itself already superseded at `91f20953e`). The ISO/currency `usd→USD` wording inside Decision-log already ruled stands as record.
- **This amendment's contract (binding for this ticket's fold, pre-flight, dispatch, QA ladder, close):**
  1. One read-only line in a `wzField` immediately before the Payment Element: `data-testid="first-charge-amount"`, one of exactly four fixed strings keyed by the pinned plan (see the ADR-012e amendment table — `pro $99.00`, `scale $399.00`, `enterprise-monthly $1,500.00`, `enterprise-annual $18,000.00`, each `USD — every month/every year, starting when your card is confirmed.`).
  2. Renders only when `plan_preview` **does not exist**; there is **no wire cell**: no new DTO field, no proto change, no ops change, no projection change. The page reads `tenant.plan` (already present) to select one of the four strings; anything else renders nothing.
  3. Hidden on the subscription mount-skip path (`subscription_present === true` → `router.replace`, byte-untouched) and rendered exactly once per ready-phase mount.
  4. **CI-class guard owed:** a spec case parses `apps/core/artefacts.json` (and asserts equality with `infrastructure/catalog/artefacts.json` — drift between the two is a finding) and asserts the page's four copies byte-equal. `apps/admin/src/app/tenant-onboard/payment/page.spec.tsx` companion spec pins render/absence/skip/all-four-keys.
  5. Mint/refusal/idempotency/masking/`IN_WINDOW_STAGES`/`page.spec` fixture semantics: byte-untouched (foreign hunk discipline unchanged).
  6. No Stripe SDK call anywhere new; no new network; no `public.plans`/manifest/artefact read anywhere in the app tree; no boot-path change.
- **Gates owed at close:** jest payment suite green incl. new cases · `tsc --noEmit` 0 · eslint 0 on touched paths · doc-integrity FINAL exit 0 · QA halves before dispatch (design-lane review of the re-pin fold) · `frontend-lead` A-floor code review (money-adjacent display class as ruled) · `security` fail-closed co-review · session record.
- **Out of scope unchanged in addition:** the apps/web frozen lane; the `IN_WINDOW_STAGES` foreign hunk; TKT-371; the bypass lane.

This amendment mirrors (by addition) the user's ruling recorded in the ADR-012e amendment at the same date; nothing in this file prior to this section is edited.
