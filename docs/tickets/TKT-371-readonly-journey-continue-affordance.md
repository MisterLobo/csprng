<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-371 — Continue affordance on every readonly/preconfigured market first-admin surface (incl. the inert stubs)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, ux
- **Status:** draft
- **Responsible agent:** user (dispatch ruling owner) — until then, no agent implements
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); frontend-dev (build lane when dispatched); frontend-lead / frontend-testing (QA ladder when dispatched); devops-qa (doc-integrity FINAL at close)
- **Created:** 2026-11-16
- **Created at HEAD:** `91e34c326fd0a554aa5e529b50c96d9c362057ac` (2026-11-16, measuring at cut; body re-pinned 2026-11-16 — full perimeter incl. the inert stubs + team skip + journey-store ruling)

> **Priority justification (P3).** Dead-ends on every readonly/preconfigured market first-admin surface + the inability to complete the journey without a backend confirmation at each step — user-reported at the 2026-11-16 live rehearsal; not P2 (no money, no authz, no isolation, no data); not P4+ (hard dead-ends + no in-journey navigation break a legitimate walk).

## Goal

Every readonly/preconfigured market first-admin surface in `/tenant-onboard/*`, plus the `/settings/tenant` mirror and the relocated `/dashboard` terminus, renders as a real interactive surface with live form state in a **shared journey-scoped zustand store**, and exposes exactly one forward navigation affordance — a **Continue** button naming the destination route — with **no writes other than the existing pinned contract routes**. When `PRECONFIGURED_READONLY` flips false, Continue never renders for an editable form; where a save control may exist (exactly organization, onboard-settings, `/settings/tenant`), the save control returns in its place.

**Pinned linear walk (user rulings 2026-11-16, by addition):**

`welcome → payment → organization → team → billing → fees → market-catalog → add-ons → cart-preview → identity → branding → certifications → public-directory → integrations → consent → settings → complete → dashboard`

`/settings/tenant` → complete per the earlier ruling. `payment` is the money gate; its forward progression is the card CTA (no Continue); `team` is live input (invitation form) with an inert `Continue to Billing` skippable CTA; `complete` renders the inert `Continue to Dashboard` CTA per path (b) ruling (mint deferred).

**Interactivity (user ruling 2026-11-16 — journey-scoped, memory-only):**

- **`apps/admin/src/lib/journey-store.ts`** — one `useJourneyStore` zustand store covering the whole walk; **memory-only; dies on refresh**; hydrated from `getTenant` at each mount (server truth wins on conflict for: name, slug, plan, timezone, currency, website); **no `sessionStorage`/`localStorage` references anywhere**; no persistence of any kind; **no ADR-034 amendment owed** (ADR-034 governs the web/marketplace lane, not `apps/admin` — user ruling 2026-11-16).
- Slices: `planSlice` (read-only, hydrated from `getTenant`) · `orgSlice` (name/industry/timezone/currency/website) · `teamSlice` (pending invite email + role) · `addonsSlice` (booleans per pinned add-on) · `marketSlice` (Enterprise tier readouts) · `consentSlice` (per-artefact booleans) · `settingsSlice` (timezone/currency/website restated) · `identitySlice` (display-only).
- **`PATCH`/`POST` wire pins unchanged** — interactivity is form-state, never new network surface; no new server-side read or write joins this ticket.
- **State never reaches the wire with a server-unverifiable value** (name/slug/plan/timezone/currency/website only, reconciled from `getTenant`).

**CONTROL CONTRACT (identical everywhere):** `<button type="button" className={wzBtn + ' ' + wzBtnPrimary} data-testid="continue-step" onClick={() => router.push(…)}>Continue to <TargetLabel></button>` — literal label per the route table; never a bare `Continue`; no `<a href>`; no shared handler module; each page imports only `useRouter` (the build lane adds the `useRouter` import where absent at HEAD — `integrations/page.tsx` imports none; `fees`, `consent`, `branding`, `certifications`, `public-directory` import only `useSearchParams`; those imports ship with this ticket, never added silently); `wzField` wraps the affordance wherever practical.

**Pages and route targets (pinned):**

| Surface | Continue → | Button label | Save/mutation control in readonly render |
| --- | --- | --- | --- |
| `apps/admin/src/app/tenant-onboard/welcome/page.tsx` | `/tenant-onboard/payment?slug=<enc>` | `Continue to Payment` | none (display-only) |
| `apps/admin/src/app/tenant-onboard/payment/page.tsx` | (no Continue — money gate; card CTA progresses) | — | unchanged (TKT-369 lane) |
| `apps/admin/src/app/tenant-onboard/organization/page.tsx` | `/tenant-onboard/team?slug=<enc>` | `Continue to Team` | **removed** (was no-op submit) |
| `apps/admin/src/app/tenant-onboard/team/page.tsx` | `/tenant-onboard/billing?slug=<enc>` | `Continue to Billing` (skippable; inert, separate control from the invitation form; **`wzBtnSecondary` variant** — not the page's primary CTA) | live invite form untouched |
| `apps/admin/src/app/tenant-onboard/billing/page.tsx` | `/tenant-onboard/fees?slug=<enc>` | `Continue to Fees` | none at HEAD; **renders unconditionally** (permanent read-only; no flag import, no flag guard) |
| `apps/admin/src/app/tenant-onboard/fees/page.tsx` | `/tenant-onboard/market-catalog?slug=<enc>` | `Continue to Market catalogue` | disabled stub save exists — **untouched** |
| `apps/admin/src/app/tenant-onboard/market-catalog/page.tsx` | `/tenant-onboard/add-ons?slug=<enc>` | `Continue to Add-ons` | none — **Enterprise-gated inert stub** (readout for Enterprise; upsell for non-Enterprise; no price figures anywhere) |
| `apps/admin/src/app/tenant-onboard/add-ons/page.tsx` | `/tenant-onboard/cart-preview?slug=<enc>` | `Continue to Cart Preview` | none — **static catalogue read-only** (four corpus-pinned candidates, never amounts) |
| `apps/admin/src/app/tenant-onboard/cart-preview/page.tsx` | `/tenant-onboard/identity?slug=<enc>` | `Continue to Identity` | none — **inert invoice & cart preview** (no amounts; banner pinned) |
| `apps/admin/src/app/tenant-onboard/identity/page.tsx` | `/tenant-onboard/branding?slug=<enc>` | `Continue to Branding` | none — inert stub (ADR-041g `reviewed`, not accepted; zero Identity code at HEAD) |
| `apps/admin/src/app/tenant-onboard/branding/page.tsx` | `/tenant-onboard/certifications?slug=<enc>` | `Continue to Certifications` | inert "Nothing to save" — **untouched** |
| `apps/admin/src/app/tenant-onboard/certifications/page.tsx` | `/tenant-onboard/public-directory?slug=<enc>` | `Continue to Public directory` | disabled stub save — **untouched** |
| `apps/admin/src/app/tenant-onboard/public-directory/page.tsx` | `/tenant-onboard/integrations?slug=<enc>` | `Continue to Integrations` | inert "Nothing to save" `cursor-not-allowed` — **untouched** |
| `apps/admin/src/app/tenant-onboard/integrations/page.tsx` | `/tenant-onboard/consent?slug=<enc>` | `Continue to Consent` | static mock statuses only (external doc links) — **untouched** |
| `apps/admin/src/app/tenant-onboard/consent/page.tsx` | `/tenant-onboard/settings?slug=<enc>` | `Continue to Settings` | disabled buttons — **untouched** |
| `apps/admin/src/app/tenant-onboard/settings/page.tsx` | `/tenant-onboard/complete?slug=<enc>` | `Continue to Complete` | **removed** in readonly (was disabled Save settings) |
| `apps/admin/src/app/tenant-onboard/complete/page.tsx` | `/dashboard` | `Continue to Dashboard` (inert — banner names the ADR-041f defer) | none — display-only summary; no mint, no save |
| `apps/admin/src/app/settings/tenant/page.tsx` | `/tenant-onboard/complete?slug=<enc>` | `Continue to Complete` | **removed** in readonly |

## Acceptance criteria

- [ ] **AC1 — welcome.** `Continue to Payment`, `wzBtn wzBtnPrimary`, `data-testid="continue-step"`; unconditional render (entry step); push-only; zero API calls.
- [ ] **AC2 — payment.** Money gate never frames a Continue; unchanged from TKT-369; foreign `IN_WINDOW_STAGES 'active',` untouched.
- [ ] **AC3 — organization.** While `PRECONFIGURED_READONLY` is true: renders `Continue to Team` (type="button", wzBtnPrimary, `data-testid="continue-step"`); the no-op `Save organization` submit control is **not rendered** in the readonly render; flag false renders HEAD byte-visibly (save back, Continue absent).
- [ ] **AC4 — team (skippable).** Renders `Continue to Billing` (`wzBtnSecondary`, `data-testid="continue-step"`); **zero interactions on the invitation form**; zero API calls from Continue; team invitation flow untouched; spec asserts push-arg + secondary class + zero writes + `Send invitation` remains wired.
- [ ] **AC5 — billing.** Renders `Continue to Fees`, unconditionally (no flag import); billing permanently read-only per TKT-316g ruling 3; render-only.
- [ ] **AC6 — fees.** `Continue to Market catalogue`; disabled stub save untouched.
- [ ] **AC7 — market-catalog (Enterprise-gated inert stub).** Route `/tenant-onboard/market-catalog`: reads tenant record (`getTenant`) for the plan cell, server-resolved. **Non-Enterprise plan ⇒ upsell stub** (`data-testid="market-upsell"`): honest copy naming `Market catalogue is an Enterprise feature`; renders no price figure anywhere. **Enterprise plan ⇒ inert readout stub**: mock tier chips (Free / Basic / Starter / Family) as static `data-testid="market-tier-chip"`, no price figures anywhere (pin-bound rule); `cursor-not-allowed` mock controls; `Continue to Add-ons`. Spec asserts both gated branches + absence of any amount on the page.
- [ ] **AC8 — add-ons (static catalogue).** Renders corpus-pinned read-only candidates (`data-testid="addon-catalog"`): **Recording-storage expansion** (ADR-012b — cumulative GB at rest; opt-in add-on purchasable anytime; numbers product's); **Enterprise catalog-integrity attestation (`catalog_attestation`)** (ADR-012 D7.2/D-21 — opt-in, badged, platform-verified, tenant-pays; second pricing path; no price encoded); **Analytics dashboard (`analytics_dashboard`)** (ADR-012 D-14 — not built); **Enterprise admission flags** (`priority_support` D-15 / `dedicated_support` D-16 / `sso_sla` D-10 / `custom_integrations` — not built; sales-led on dispatch). Banner pinned verbatim: `Add-ons are pinned in the corpus but none are instruments at HEAD — they ship with the entitlement-enforcement build and the ADR-012b storage-expansion lane. Buying opens when the instrument exists; every price is product's.` Zero price figures anywhere; zero buying controls; `Continue to Cart Preview`.
- [ ] **AC9 — cart-preview (inert).** Route `/tenant-onboard/cart-preview`: renders read-only cart/invoice preview; banner pinned verbatim: `Invoice preview is inert — instruments are provisioned with the entitlement-enforcement build. No amounts render here.`; plan name only via `getTenant`; add-ons catalogue static (same candidates as AC8, disabled); `Continue to Identity`; zero writes; spec asserts banner + absence of amount literals (`/\$|price|USD|month|year/i` non-match) + zero writes.
- [ ] **AC10 — identity.** `Continue to Branding`; inert page; banner pinned verbatim: `Identity verification is pinned (ADR-041g, reviewed 2026-11-16 — acceptance pending the user). No Identity code is wired yet. Nothing on this page is collected, transmitted or saved.` Renders no verdict; no document upload; no KYC status read.
- [ ] **AC11 — branding.** `Continue to Certifications`; inert "Nothing to save" control untouched.
- [ ] **AC12 — certifications.** `Continue to Public directory`; stub save untouched; nothing persisted/transmitted.
- [ ] **AC13 — public-directory.** `Continue to Integrations`; inert `cursor-not-allowed` button untouched.
- [ ] **AC14 — integrations (+ inert restricted-key block + inert authorized-scope checkboxes).** `Continue to Consent` on the index page; external doc links unchanged; **the Stripe integration panel (`integrations/stripe/page.tsx`) carries new inert blocks pinned per ADR-041g `reviewed` 2026-11-16 (Identity — the platform never runs Identity; yes/no verdict tag only) and ADR-041f D6 (restricted key + Catalogue artefacts), in this order**: (1) banner pinned verbatim: `Restricted key arrives with the ADR-041f/41g build lanes — deferred 2026-11-16 by user ruling. Nothing on this page collects, transmits or saves anything.` (2) disabled masked restricted-key field (`wzInput type="password" autoComplete="off" disabled`); label pinned: `Restricted key — Stripe restricted access key`; `data-testid="restricted-key-block"`; (3) **inert authorized-scope checkboxes** (`wzField`, `data-testid="authorized-scope-checkboxes"`): two disabled checkboxes (`disabled`, `aria-disabled="true"`, `type="checkbox"`) labelled exactly: `I authorize CSPRNG to perform Identity checks on behalf of this account` (refs ADR-041g `reviewed` 2026-11-16) and `I authorize CSPRNG to create and manage catalogue artefacts in Stripe on behalf of this account` (refs ADR-041f restricted-key scope set: Product/Price/WebhookEndpoint/Invoice/Transfer/Subscription); spec asserts verbatim label equality + disabled state + zero network + no new CTA; spec assertions land in the existing `integrations/pages.spec.tsx` (it renders `<StripePage />` at HEAD).
- [ ] **AC15 — consent.** `Continue to Settings`; disabled buttons untouched.
- [ ] **AC16 — onboard settings.** `Continue to Complete`; disabled Save control **not rendered** in readonly; flag false restores HEAD byte-visibly.
- [ ] **AC17 — `/settings/tenant` (mirror).** `Continue to Complete`; disabled Save **removed** in readonly; flag false restores HEAD.
- [ ] **AC18 — complete (inert CTA redirect).** Route `/tenant-onboard/complete`: renders the derived existing summary unchanged; inert CTA labelled `Continue to Dashboard` (`wzBtn wzBtnPrimary`, `data-testid="continue-step"`, type="button"); clicking `router.push('/dashboard')`; renders `wzAlert wzAlertInfo` banner pinned verbatim: `Market catalogue authoring arrives with the ADR-041f build lane — deferred 2026-11-16 by user ruling. Nothing on this page provisions, persists or mints anything today.`; outstanding-items CTAs to `/settings/tenant` unchanged; zero `patchTenant`/`tenantJourneyApi` calls from the inert CTA.
- [ ] **AC19 — journey store (memory-only, walk-scoped).** New `apps/admin/src/lib/journey-store.ts` (`useJourneyStore`); new `apps/admin/src/lib/journey-store.spec.tsx` covers: hydration from `getTenant` (server-truth wins on conflict for name/slug/plan/timezone/currency/website); per-slice set/selectors; walk-order behaviour (org draft visible at team page re-mount); add-ons toggles persist across mounts; store is empty at fresh mount; **no `sessionStorage`/`localStorage` references anywhere in the module**; no middleware in prod bundle; dies on refresh.
- [ ] **AC20 — never a write.** Every Continue/interactivity path performs `router.push` only or `getTenant`/existing pinned routes; no new network surface; `patchTenant`/save legs unreachable from Continue by construction.
- [ ] **AC21 — exact targets + labels.** Targets are exactly the pinned local routes with `?slug=<enc>`-encoded slug; labels exactly the pinned literals from the route table; spec asserts `mockRouter.push` arg + label match per page.
- [ ] **AC22 — specs.** Per-page spec: Continue renders with pinned `data-testid`/class/type/label + route; flag-false coverage for organization + onboard-settings + `/settings/tenant` restores the save control byte-visible and drops Continue — **new flag-false spec file** `pages.flag-false.spec.tsx` with `jest.mock('@/lib/preconfigured', () => ({ PRECONFIGURED_READONLY: false }))`. Existing specs folded: `billing/page.spec.tsx` — `:88` / `:93` (`expect(container.querySelector('button')).toBeNull()` / `expect(screen.queryByRole('button')).toBeNull()`) invert to exactly one `button type="button"`, className containing `wzBtnPrimary`, `data-testid="continue-step"`, label `Continue to Fees`; **`:89` (`expect(container.querySelector('a')).toBeNull()`) stays VERBATIM — Continue is a `<button>`, never an anchor**; module-source needles unchanged; `pages.spec.tsx` organization + onboard-settings specs fold to the flag-conditional contract; `settings/tenant/page.spec.tsx` mirror asserts Continue-only readonly chrome; `mockSearch` may flip to `let`. **`apps/admin/src/app/dashboard/` kept zero-diff** — verified by `git status --short -- apps/admin/src/app/dashboard/` printing empty and `npx jest src/app/dashboard` reporting 13 passed, 13 total at build time.
- [ ] **AC23 — gates.** jest green for **all touched specs** (payment `page.spec.tsx` **untouched, 22/22 at HEAD `a8e2e0c`**) · `tsc --noEmit` exit 0 · eslint 0 on touched paths · doc-integrity FINAL exit 0 at close · `frontend-testing` PASS · `frontend-lead` A-floor review (UI-only class — not the money class) · session record + README mirror + `## Audit` grade row. **No security co-review owed** (no money, no authz, no PII, no wire change).

## Scope

In scope — exactly these paths:
1. `apps/admin/src/app/tenant-onboard/welcome/page.tsx` (+spec)
2. `apps/admin/src/app/tenant-onboard/organization/page.tsx` (+spec)
3. `apps/admin/src/app/tenant-onboard/team/page.tsx` (+spec)
4. `apps/admin/src/app/tenant-onboard/billing/page.tsx` (+spec)
5. `apps/admin/src/app/tenant-onboard/fees/page.tsx` (+spec)
6. `apps/admin/src/app/tenant-onboard/market-catalog/page.tsx` (+spec)
7. `apps/admin/src/app/tenant-onboard/add-ons/page.tsx` (+spec)
8. `apps/admin/src/app/tenant-onboard/cart-preview/page.tsx` (+spec)
9. `apps/admin/src/app/tenant-onboard/identity/page.tsx` (+spec)
10. `apps/admin/src/app/tenant-onboard/branding/page.tsx` (+spec)
11. `apps/admin/src/app/tenant-onboard/certifications/page.tsx` (+spec)
12. `apps/admin/src/app/tenant-onboard/public-directory/page.tsx` (+spec)
13. `apps/admin/src/app/tenant-onboard/integrations/page.tsx` (+spec)
13b. `apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` (the inert restricted-key block + inert authorized-scope checkboxes land here per AC14; the spec assertions land in the existing `integrations/pages.spec.tsx`, which already renders `<StripePage />`)
14. `apps/admin/src/app/tenant-onboard/consent/page.tsx` (+spec)
15. `apps/admin/src/app/tenant-onboard/settings/page.tsx` (+spec)
16. `apps/admin/src/app/tenant-onboard/complete/page.tsx` (+spec)
17. `apps/admin/src/app/settings/tenant/page.tsx` (+spec)
18. `apps/admin/src/lib/journey-store.ts` + `journey-store.spec.tsx`
19. `pages.flag-false.spec.tsx` (new)

Out of scope (never part of this ticket):
1. `/tenant-onboard/payment` — money gate; TKT-369; foreign `IN_WINDOW_STAGES 'active',` untouched; save-method chain untouched.
2. `apps/admin/src/app/dashboard/` — **relocated here by user ruling 2026-11-16**; untouched by this build (except as a redirect target from /complete); its suite remains 13/13 byte-identical.
3. Any change to `PRECONFIGURED_READONLY` semantics or its removal trigger; any save-path behaviour when the flag is false; any write leg exercised by Continue.
4. apps/web frozen lane; 5432; migration files; `.env`.
5. The uncommitted foreign hunk in `apps/admin/src/app/tenant-onboard/organization/page.tsx` — never edited/staged/adapted by this build.
6. Any change to ADR-041/ADR-041f/ADR-041g/ADR-012b/ADR-012 bytes — all cited, never rewritten.

## Implementation details

- **Control contract:** pinned per page (`wzBtn wzBtnPrimary`; `wzBtnSecondary` only for `/team` skip); literal `data-testid="continue-step"`; literal label string per page (do NOT template at runtime — each page carries its own static literal); `router.push(…)` with `encodeURIComponent(slug)`; placed inside `wzField`.
- **Welcome renders unconditionally** (entry step). **Billing renders unconditionally** (permanent read-only). **Market-catalog gate:** read plan cell via existing `tenantJourneyApi.getTenant` — never client-supplied.
- **Inert authorized-scope checkboxes (user ruling 2026-11-16, ADR-041g `reviewed` 2026-11-16 — Identity; ADR-041f D6):** land inside the existing `/integrations/stripe` panel as two `disabled` `type="checkbox"` / `aria-disabled="true"` controls — labels pinned verbatim: `I authorize CSPRNG to perform Identity checks on behalf of this account` and `I authorize CSPRNG to create and manage catalogue artefacts in Stripe on behalf of this account`; `data-testid="authorized-scope-checkboxes"` wraps both; the checkboxes commit nothing to any store; they gate nothing; they signal the exact scope set the restricted key would carry at the ADR-041f/41g build lane; spec asserts both labels by exact equality + disabled state + zero network + no new CTAs.
- **Journey-store shape (pinned):** one instance, typed; plain zustand `create()` — no middleware, no devtools in prod bundle; **memory-only**, store instance reused across walk mounts; `resetWorkspace()` empties all slices; hydration reconciles `getTenant` truths on conflict only for: name/slug/plan/timezone/currency/website; slice reset on `complete`.
- **Journey store hydration wins** only for server-truth cells; all other pins render from store.
- **Complete inert path (ruling 2026-11-16, option (b)):** mint is NOT here; CTA pushes `/dashboard`; banner names the ADR-041f defer verbatim; no carrier/pg-write/outbox/Stripe ever fires from this page.
- **cart-preview pinned**: plan name only via `getTenant`; add-ons catalogue static slice per AC8; no amounts ever; banner pinned verbatim; zero network.
- **add-ons catalogue pins**: four corpus-pinned candidates per ADR-012b/ADR-012 D7.2/D-21/D-14/D-15/D-16/D-10; renders read-only; no instruments; no prices; no buying; `data-testid="addon-catalog"`.
- Harness: extend per-page existing specs; `next/navigation` module mock (module-level `mockRouter.push`) — **the `fees/page.spec.tsx` and `branding/slice-c.spec.tsx` mocks lack `useRouter` at HEAD and must gain `useRouter: () => mockRouter`; `integrations/pages.spec.tsx` has **no `next/navigation` mock at all** at HEAD (no `jest.mock` calls) and must **gain** the `jest.mock('next/navigation', …)` block with `useSearchParams: () => new URLSearchParams(mockSearch)` + `useRouter: () => mockRouter`** (the pages gain the import); `jest.mock('@/lib/tenant-journey/api')` for getTenant at market-catalog/cart-preview; fetch-stub counting for zero-write asserts; flag-false harness in a **new** `pages.flag-false.spec.tsx`; `jest.mock('@/lib/preconfigured', () => ({ PRECONFIGURED_READONLY: false }))`.
- **`pages.spec.tsx` organization + onboard-settings specs are folded** to the flag-conditional contract — the build lane names each folded assertion in its PR, never silently.

## Notes

- **2026-11-16, live rehearsal evidence (user):** "there should be a skip/continue button if no input is needed eg for /tenant-onboard/organization everything is pre-configured and readonly so it should allow user to proceed anyway".
- **Perimeter correction (user, 2026-11-16):** "the corpus HEAD has 10+ pages but the ticket has less" — all inert surfaces carry Continue; re-pin route table to cover every surface.
- **Team skippable ruling (user, 2026-11-16):** "why /team is out-of-scope it could still be skippable" — /team joins the walk as an inert-skippable CTA (no invitations required).
- **Order ruling (user, 2026-11-16):** walk: `welcome → payment → organization → team → billing → fees → market-catalog → add-ons → cart-preview → identity → branding → certifications → public-directory → integrations → consent → settings → complete → dashboard`.
- **Entry ruling (user, 2026-11-16):** `welcome` is BEFORE `payment` (`1. welcome before payment`).
- **Complete→dashboard redirect ruling (user, 2026-11-16):** option (b) — inert complete; market-mint deferred; redirect after inert CTA.
- **cart-preview addition ruling (user, 2026-11-16):** "also add the cart+invoice preview step (inert, stubbed)"; placement: "no — it's payment - add-ons - cart - invoice preview - whatever comes next" → `add-ons → cart-preview → identity`.
- **add-ons static catalogue ruling (user, 2026-11-16):** "the /add-ons step lists static catalog (storage gb, attestation SLAs, whatever was already ruled/pinned, etc)" — four pinned candidates, never prices.
- **First-admin restricted-key paste + inert authorized-scope checkboxes ruling (user, 2026-11-16):** the paste's inert restricted-key panel + two inert checkboxes land **inside** `apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx`; walk unchanged (`integrations → consent`).
- **Interactivity ruling (user, 2026-11-16):** "make the whole path interactive + zustand store" — journey-scoped, memory-only; ADR-034 governs the web/marketplace lane, not admin; no amendment owed.
- **Verification numbers at HEAD `a8e2e0c` (2026-11-16):** tsc exit 0 · eslint 0 · doc-integrity FINAL exit 0 · payment `page.spec.tsx` **22/22** · `pages.spec.tsx` working-tree red from another lane's uncommitted `organization/page.tsx` hunk — green at committed HEAD, not this ticket's concern.
- **Frozen lanes/materials:** nothing under the frozen lanes touched; payment's foreign hunk untouched; `apps/web` frozen; 5432 untouched; `.env` untouched; migration scripts untouched.
- **Migration:** four new inert stub routes (`market-catalog`, `add-ons`, `cart-preview`, `identity`) land inside the payment-gate-window class of the middleware; no `middleware.ts` window widening is implied for these (a fold for the window belongs at the user's ruling on dispatch).

## Verification

- [ ] jest green for **all touched specs** incl. new stubs + flag-false harness; payment `page.spec.tsx` **22/22, byte-untouched**
- [ ] every `tenant-onboard` page + `settings/tenant` renders `Continue to <TargetLabel>` with pinned `data-testid`/class/type/label; route table byte-equal to pinned args
- [ ] journey-store `journey-store.spec.tsx` green incl. memory-only enforcement
- [ ] zero new API calls from Continue in every touched spec; zero cross-page state loss except at refresh
- [ ] flag false (organization, onboard-settings, `/settings/tenant`): HEAD byte-visible save restored, Continue absent
- [ ] `tsc --noEmit` exit 0; eslint exit 0 on touched paths; doc-integrity FINAL exit 0 at close
- [ ] README mirror + session record + `## Audit` grade rows

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | jest (touched specs) + `tsc --noEmit` + eslint on touched paths; doc-integrity FINAL exit 0 | owed at close |
| (pending) | (pending) | **Code review (QA stage) — frontend-lead, `A` floor** (UI-only; not the money class) | owed at close — never the implementer |
| (pending) | (pending) | **Doc-integrity FINAL exit 0** (devops-qa, read-only) | owed at close |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-16 | **Continue renders only when `PRECONFIGURED_READONLY === true`, replacing the dead no-op save control in that render** | The user's ask is "if no input is needed … allow proceed anyway" — a Continue that sits next to a no-op Save is a fork in the woods; the flag is the single existing discriminant for "no input needed"; the flag's false branch is HEAD unchanged, making the flip-trigger removal path a one-line delete. | Always-render Continue (rejected — strands the editable path into silent data skip); keep both controls (rejected — dead control below a live one; no signal which wins); wire Continue to the same no-op handler (rejected — fakes a save attempt path; Continue must never touch a write leg). |
| 2026-11-16 | **Route table pinned: organization→team · billing→settings · onboard settings→complete · /settings/tenant→complete; team and complete excluded** | Team creates invitations (a live write path — not a preconfigured readonly step); complete is the welcome-checklist terminus with no next target (its outstanding items already link to /settings/tenant); `/settings/tenant` mirror ruled in scope explicitly by the user and routes to the journey terminus per the checklist map. | Team→billing (rejected — not readonly; breaks the editable path's natural Continue semantics); complete→dashboard (rejected — no defined terminus route exists at HEAD; nothing to pin to; the user can veto cheaply); organization→welcome (rejected — an overview, not the next step; the checklist's own link semantics point forward). |
| 2026-11-16 | **Whole-walk Continue affordance; full inert-stub perimeter; interactive **(journey-scoped store, memory-only)** landed in this ticket** | User rulings 2026-11-16 across the session: (1) "dead-end on every preconfigured readonly step" → Continue on every surface; (2) "the corpus HEAD has 10+ pages but the ticket has less" → re-scope to the full family incl. `team`, `fees`, `market-catalog`, `add-ons`, `cart-preview`, `identity`, `complete` + `/settings/tenant` mirror; (3) "why /team is out-of-scope it could still be skippable" → /team joins with skip button; (4) "1. welcome before payment" → entry pin moved ahead of the money gate; (5) "Continue to Payment" and later labels naming the destination → inline-label contract; (6) "remove /dashboard from page route targets" + earlier dashboard relocation → consent re-routed to settings, dashboard out of family; (7) "make the whole path interactive + zustand store" + "journey-scoped but not necessary for an amendment" + "Memory-only" → one shared journey store, memory-only, server-truth hydration; (8) "'static Add-ons page' with the catalogue" → corpus-pinned four candidates; (9) "add the cart+invoice preview step" → cart-preview pinned between add-ons and identity; (10) option (b) for complete→dashboard → inert CTA redirect. | Scoping to 4 pages (initial cut — rejected, user re-scoped); keeping Continue bare (rejected — user ruled inline destination names); keeping dashboard as walk stop (rejected — ruling); /team skip without inert CTA discipline (rejected — explicit inert-CTA ruling); persistence (rejected — memory-only ruled); ADR-034 amendment (rejected — no amendment required; admin lane not marketplace); prod build for ADR-041f (rejected — deferred by user). |
| 2026-11-16 | **The two rows restored above (verbatim from the cut commit) are SUPERSEDED BY ADDITION — retained as record, never rewritten — by the walk-pinning row + the billing-unconditional row appended below** | Administrative by addition; never rewrite history. The user re-ruled across the session: (1) billing's Continue renders unconditionally (billing permanently read-only per T-kT-316g ruling 3, ruling 2026-11-16 in-session); (2) the four-page perimeter was under-scoped ("the corpus HEAD has 10+ pages but the ticket has less"); the walk was pinned (plus re-pinned, welcome-before-payment, /dashboard relocated out of the family, inline destination labels, `/team` skippable, `complete` → `/dashboard`, journey-scoped zustand store) — see rows below. | In-place rewrite of the deleted rows (rejected — append-only discipline); silently leaving the restoration absent (rejected — the gate exists to catch exactly this class); reordering older cut rows to fold them in (rejected — every row stays in its original chronological slot). |
| 2026-11-16 | **Inert authorized-scope checkboxes pinned (ADR-041g D4 + ADR-041f D6)** | User ruling 2026-11-16 in-session: inert placeholders for the authorized scopes; user's example: "I authorize CSPRNG to perform Identity checks on behalf of this account"; the catalogue-artefact scope is the second pinned load-bearing authorization; both labels inert (`disabled`, no submit path, zero network — spec pinned in AC14); banner names the defer verbatim. | Leaving only the Identity box (rejected — hiding half the authorization); wiring either checkbox (rejected — inert by design until ADRs-041f/41g dispatch); runtime consent copy request (rejected — labels pinned verbatim per user directive). |
| 2026-11-16 | **Billing's Continue renders unconditionally — no flag import, no flag guard (TKT-316g ruling 3, billing permanently read-only)** | Billing at HEAD carries no editable plan path (no select, no save leg); the user ruled billing permanently read-only, so `PRECONFIGURED_READONLY` has no meaning there; the route table and AC5 pin the same substance — this row makes row 169's supersede-by-addition pointer ("the billing-unconditional row appended below") resolve. | Flag-gated Continue on billing (rejected — the flag exists to mark preconfigured readonly org surfaces; billing is unconditionally readonly, so the gate would be dead weight and would strand the Continue the walk pins); excluding billing from the walk (rejected — the 2026-11-16 route-table ruling includes billing). |
| 2026-11-16 | **Correction by addition to the `Inert authorized-scope checkboxes pinned (ADR-041g D4 + ADR-041f D6)` row earlier in this log: "ADR-041g D4" was a mis-citation there — ADR-041g D4 (`docs/adr/ADR-041g-in-house-manual-identity-verification.md:86`) is the Pro/Scale Path-A/B caps rule and pins no authorization scope; the honest cite is `ADR-041g reviewed 2026-11-16` (the platform never runs Identity; yes/no verdict tag only). The ticket body previously said "ADR-041g D4 (Identity)" in AC14 and carried the same cite in the checkboxes note above — both are fixed in place; the logged row is left intact and corrected here by addition. The pinned labels, disabled state, testid, zero-network pin and the catalogue-artefact cite (ADR-041f D6; matches the ADR-041f ten-scope mint envelope, `accepted` 2026-11-16) are unchanged.** | The user asked specifically that both ADRs be cited correctly; the catalogue-artefact cite verified correct; the Identity cite did not survive re-reading the ADR (frontend-lead re-review at `b5982204`). | Rewriting the erroneous row in place (rejected — append-only discipline); leaving the mis-cite unflagged anywhere (rejected — the ticket is built from, and the citation feeds the consent copy). |
