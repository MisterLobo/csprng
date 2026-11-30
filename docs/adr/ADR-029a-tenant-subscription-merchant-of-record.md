# ADR-029a: The consumer/provider subscription's merchant of record is the tenant (by-addition amendment to ADR-029)

- **Status:** accepted
- **Tags:** security, backend
- **Date:** 2026-11-25
- **Linked ticket:** none. This is ADR authoring only — no implementation ticket is opened, no acceptance criterion is ticked, and nothing is dispatched. A consuming ticket, if any, is the user's later cut after acceptance.
- **Author:** architect · **Reviewers:** security, backend-lead — named by the tags above; the author is not a reviewer of this ADR.
- **Decision source:** user ruling 2026-11-25 (verbatim): **"the consumer/provider Subscription MoR is the tenant not platform"**. The related rulings carried in the authoring brief — a Connect Account created during provider onboarding; KYC mandatory during onboarding; identity verification after onboarding possibly serving a badge and a purpose-bound money gate; either consumer or provider needing a Stripe Subscription — are **not** decided here; each is a Deferred row below. *(Trued 2026-11-25: the account-type, actor, Connect-creation and KYC/identity questions beneath that sentence were subsequently **ruled** by the 2026-11-25 user rulings recorded in the Amendment at EOF (A1–A4) and carry a `RULED` disposition in the Deferred table; this sentence stands as the record of what was open at cut.)*
- **Vehicle:** a lettered sibling of accepted ADR-029 (`docs/adr/ADR-029-settlement-merchant-of-record.md:3`) — the repository's rule that verdict-level amendments to an accepted ADR take a lettered suffix under the parent number (`docs/adr/README.md:3`) — written **by addition**. ADR-029's bytes are untouched; the MoR attribution this ruling narrows is pinned at ADR-029 D1 (`:166-172`).
- **Framing:** this ADR states the tenant side of the subscription only. The Supersession map records exactly which accepted pins are narrowed; it does not re-argue any other arrangement.
- **Amendment (2026-11-25, by addition):** five further user rulings are recorded in `## Amendment (by addition, 2026-11-25) — five further user rulings` at EOF. They supersede the "not decided here" clause of the Decision-source line above and the Deferred rows D-S1, D-S2, D-S4 and D-S5 **by reference only** — every prior row stands byte-identical. The status remains `reviewed`; `accepted` remains the user's act alone.

## Purpose

Tenant-side Stripe Products and Prices for market-catalogue rungs already exist: TKT-316n builds the consuming mint lane on the tenant's own Stripe account with the tenant's own wrapped restricted key (`docs/tickets/TKT-316n-market-catalogue-stripe-mint-lane.md:20`), and it is `done` (`:195`). The tenant-customer subscription is named as a `Subscription.create` operation on that same account (`docs/adr/ADR-041c-tenant-mor-onboarding-artifacts.md:134`), and the tenant is named as merchant of record for its market customers (`docs/adr/ADR-041f-tenant-authored-market-catalogue.md:83`). What was never pinned is **the merchant of record of the consumer/provider subscription itself**: the two C-side subscription rows still read `TBD` / `UNRESOLVED` (`docs/architecture/monetization.md:93-94`; `docs/architecture/marketplace-settlement-model.md:65-66`). The user ruling supplies that missing attribution now, so the subscription's account, credentials, ledger and custody have one named owner instead of being inferred per lane. A SKU/cadence/vocabulary decision cannot be cut until the owner is named; that decision stays Deferred here.

## Audience

- **architect:** owns this ADR — the vehicle choice, the normative rule, the Supersession map, and the shape of the Deferred rows. Owns no implementation.
- **security:** reviewer. Owns the custody half — the tenant's wrapped restricted key, tenant-sponsored Connect/KYC custody, the tenant ledger, and the fail-closed refusal direction.
- **backend-lead:** reviewer. Owns the subscription-contract half — the tenant-customer Subscription on the tenant's account, the tenant-issued catalogue Price artefacts, and buildability against the wired seams.
- **product:** owns the Deferred product facts — which C-side actor subscribes *(ruled 2026-11-25 by A2: consumer and provider only; this clause stands as the cut-time record)*; the subscription SKU/cadence/vocabulary; whether a market rung becomes the subscription's Price; and the onboarding surface's product shape.
- **user:** owns the STOP-and-surface rows — account type and the identity/verification money gate.
- **project-manager:** owns the index row on promotion only (never at cut); no index byte is written by this lane.

## Context

Facts only; every claim is checkable at the cited location.

**1. The tenant-MoR principle exists for market customers and for the tenant-customer subscription, but the subscription's own MoR was unattributed.**

- `docs/adr/ADR-041f-tenant-authored-market-catalogue.md:35` — "the tenant is the merchant of record for its own marketplace customers ... consumers are Stripe Customer objects on the tenant's ordinary account"; `:83` — "Each tenant that operates a market catalogue is the merchant of record for its own marketplace customers on the market lane".
- `docs/adr/ADR-041c-tenant-mor-onboarding-artifacts.md:99` — one ordinary subscription shell is created Stripe-side on the tenant's ordinary account, empty, conferring nothing; population happens later by explicit tenant-scoped act.
- `docs/adr/ADR-041c-tenant-mor-onboarding-artifacts.md:134` — U2 `Subscription.create`: "Create a subscription for **the tenant's own customers only** — the tenant is the merchant of record on this leg".
- `docs/architecture/monetization.md:93-94` — `Premium Consumer` / `Premium Provider` price cells read `TBD — see §9`; `docs/architecture/marketplace-settlement-model.md:65-66` — both subscription rows read `**UNRESOLVED — see §12.1**`. The MoR attribution is absent from those cells; this ADR supplies it without supplying a price.

**2. Tenant-side Product/Price artefacts for catalogue rungs are already minted — they are not absent.**

- `docs/tickets/TKT-316n-market-catalogue-stripe-mint-lane.md:20` — the lane is "the corpus's only path to a tenant-bound Stripe artefact set that booking payments ride", on "the tenant's own Stripe account, peer of the tenant's Connect platform, with the tenant's own wrapped restricted key — never CSPRNG's".
- `docs/tickets/TKT-316n-market-catalogue-stripe-mint-lane.md:195` — close row: `open → done`, all QA stages green. `:33` — the market catalogue mints tenant-side artefacts; seeded rows are `type='plan'`; the consumer-segment Free rung mints a `$0` Product/Price under the 2026-11-17 ruling; `:166` — that Free `$0` mint supersedes the earlier Free pin by addition; `:142` — the mint consumer is scoped to `type='plan'` rows.
- `docs/tickets/TKT-316n-market-catalogue-stripe-mint-lane.md:39`, `:45`, `:128`, `:194` — the mint is a tenant-scoped JetStream consumer, all-or-nothing, using the tenant's wrapped key under `kek/market/v{n}`; the closed operation kinds are `Product.create` and `Price.create` — account-management kinds are excluded. *(Citation precision, trued 2026-11-25: the earlier anchor `:60` is the M-MintRecovery ruling; the claim is carried by `:39`, `:45`, `:128` and `:194`.)*
- `apps/core/internal/catalogprovision/stripe_production.go:229` — `V1Prices.Create`; `:128`, `:155`, `:190` — Price list/retrieve; `apps/core/internal/catalogprovision/market_seed.go:52` — `INSERT INTO public.market_template` seed rows. These are landed call sites, not a design sketch.
- `docs/tickets/TKT-316n-market-catalogue-stripe-mint-lane.md:172` — the tenant market `WebhookEndpoint` was ruled as an artefact at first mint (its build was later deferred out of that lane at `:176`; not load-bearing for this ADR); the Customer is a join-provisioning artefact (`TKT-316i` / `ADR-041c:139`, U4 `Customer.create`).

**3. What is not wired at HEAD — the subscription attach is a build obligation, not a present fact.**

- `apps/core/internal/server/stripe_wiring.go:185` — the only wired subscription port; no tenant-account subscription port is wired.
- `apps/core/internal/payments/consumer_customer.go:93-157` — the consumer-Customer seam creates a Stripe Customer on its wired account.
- `apps/core/internal/models/tenant.go:215-223` — the tenant row's identity/credential columns; no durable consumer-Customer reference or provider Connect-account id column exists **on `public.tenants`** (the unrelated `connected_account_id` at `apps/core/internal/models/public.go:153` is a `public.webhook_endpoints` column, not a tenant-row carrier); `:220` — `KYCStatus` is a local string with default `'pending'`, inert.
- No `Account.create` / `AccountLink.create` call site exists anywhere under `apps/` (measured: zero hits); `docs/adr/ADR-041f-tenant-authored-market-catalogue.md:157` excludes account-management kinds on the market lane; `:309` and `:330` carry `M-ProviderAccountType` as STOP-and-surface to the user.

## Decision

Numbering: `D1`–`D3` are fresh within this amendment; no parent ADR number is reused or renumbered.

**D1 — The merchant of record of the consumer/provider subscription is the tenant.** The subscription sold to a consumer or a provider of a tenant's marketplace is the tenant's sale, on the tenant's rails, in the tenant's name. The five carriers of that attribution:

- **Who sells:** the tenant, in its own marketplace, to its own consumers and providers. The tenant authors the catalogue rungs (`docs/tickets/TKT-316n-market-catalogue-stripe-mint-lane.md:33`; `apps/core/internal/catalogprovision/market_seed.go:52`) and mints the tenant-side Product/Price artefacts during onboarding (`:20`, `:195`; `stripe_production.go:229`).
- **Whose Stripe account:** the tenant's own Stripe account — the ordinary account that is the peer of the tenant's Connect platform (`TKT-316n:20`; `ADR-041c:134`; `ADR-041f:35`, `:83`).
- **Whose credentials:** the tenant's own wrapped restricted key, tenant-scoped under `tenant/{tid}/kek/...`, unwrapped per call with AAD binding, never a standing platform-side credential (`TKT-316n:20`, `:45`, `:128`, `:194`; `ADR-041c:114-118`).
- **Whose ledger:** the tenant's — the tenant-side money-flow ledger is the canonical one and the platform does not write into or widen it (`ADR-008a:72-74`).
- **Whose Connect/KYC custody:** tenant-sponsored. The tenant is the Connect platform for its providers and the KYC sponsor; the platform has no KYC surface, document handling or review queue (`ADR-008a:54-56`, `:60`). *(Trued 2026-11-25: the account type is **Express**, ruled by A1 at EOF; the former D-S1 row below is retained only as the historical record of what was open.)*

**The compact prohibition this ruling carries:** a consumer/provider Subscription, its Price, its Customer, or its charge does not belong on any account other than the tenant's; a wiring that places any of them elsewhere, or that gives the platform a standing tenant credential or a KYC surface, is refused at creation or at the wiring gate — not corrected downstream. This is the whole of what is excluded; no other arrangement is narrated here.

**D2 — The charging seam is the tenant-customer Subscription on the tenant's own account.** Its shape is the already-pinned U2 `Subscription.create` / `Subscription.retrieve`, scoped to the tenant's own customers only (`ADR-041c:134-135`); the empty shell at the tenant-MoR onboarding flip stays as pinned (`ADR-041c:99`) and is populated by explicit tenant-scoped act, not by this ADR. The Price attached is a tenant-issued catalogue Price (`TKT-316n:20`, `:33`; `stripe_production.go:229`). Which rung, cadence and vocabulary attach — and whether a market rung *becomes* the subscription's Price — are Deferred D-S3; no number is invented here. A Stripe Subscription is a charge fact, not an entitlement fact (`ADR-012:178`); entitlement consequences stay in their own lanes.

**D3 — Fail-closed direction.** Any subscription artefact whose account, credential or ledger cannot be resolved to the tenant is refused, never defaulted to an available seam, never repaired after the fact. This is the all-or-nothing and refuse-by-default posture already pinned for the tenant-side mint (`ADR-041c:112`; `ADR-041f:157`), applied to the subscription attach.

## Supersession map (by addition; the named artifacts are not edited)

| Accepted pin | What this ruling narrows | Why |
| ------------ | ------------------------ | --- |
| ADR-029 D1 (`:168`) — the unqualified token "subscriptions" in the platform-side list | The token names SaaS subscriptions only; a consumer/provider subscription is not in that list | The ruling names the tenant as merchant of record of the consumer/provider subscription |
| ADR-029 Deferred D-5 (`:395`) — C-side premium tiers "removed, or tenant-billed?" | The MoR half is settled as the tenant; the offer/existence half stays with product (Deferred D-S3) | The ruling answers whose subscription it is, not whether it is offered |
| `TKT-316h` P5 close row (`:198`) — "rebill as tenant-purchased subscription" rejected as recreating a C-side I1 event | That rejection is narrowed to its then-current SKU framing: on the tenant's own account and credential, a tenant-issued subscription is not the event it named. The row stands byte-identical as record | The MoR attribution changed; this row declares exactly what changed and nothing more |

Every pin not named above is unchanged by this ADR.

## Alternatives rejected

| Rejected option | Why rejected |
| --------------- | ------------ |
| A consumer/provider subscription sold on any account other than the tenant's own | Contradicts the ruling: the tenant is the seller, and the account, credential, ledger and custody follow that attribution |
| A tenant subscription using a standing or full-access credential | The tenant's wrapped restricted key with per-call unwrap is the pinned custody (`TKT-316n:45`, `:60`; `ADR-041c:114-118`) |
| Platform-sponsored Connect or platform-run KYC for the tenant's consumers/providers | The tenant is the Connect platform and KYC sponsor; the platform has no KYC surface (`ADR-008a:54-56`, `:60`) |
| One global Price shared across tenants | Prices are tenant-issued artefacts minted on the tenant's account (`TKT-316n:20`; `stripe_production.go:229`; `market_seed.go:52`) |
| Reintroducing the removed consumer/provider SKUs | `ADR-012a:123-125` requires a new user ruling for reintroduction; this ruling is not one |

## Consequences

- **What becomes true:** the consumer/provider subscription has a named owner — the tenant — and its account, credential, ledger and Connect/KYC custody resolve to that owner. No new account class, credential class or KYC surface is authorized by this ADR.
- **Enforcement surfaces (honest HEAD state, future tense):** the tenant-side mint exists (`stripe_production.go:229`; `TKT-316n:195`), but no tenant-account subscription port is wired (`stripe_wiring.go:185`), no durable customer reference exists on the tenant row (`tenant.go:215-223`), and no Connect Account creation call site exists. *(Trued 2026-11-25: the identity status posture is ruled by A4 at EOF — mandatory provider KYC during onboarding, identity verification offered but skippable, skip fail-closed. The subscription attach and its credential carrier remain owed by the **still-open** Deferred rows D-S3, D-S6 and D-S7, not claimed present.)* No enforcement bar in this ADR asserts a ticket criterion.
- **Cost and limitations:** this ADR decides attribution only. It does not choose an account type, a subscriber persona, a SKU, a cadence, a price, an onboarding surface or an identity status carrier. No number is invented.
- **Trust assumptions:** the tenant's restricted key stays tenant-scoped and per-call; the ledger stays tenant-side; the tenant operates its own Stripe dashboard for any out-of-envelope disposal. If any of these three is false at a build gate, the build does not implement this ADR.

## Deferred

> **Living-text note (added 2026-11-25):** this section is living text, not a frozen record. Rows D-S1, D-S2, D-S4 and D-S5 were **ruled** by the 2026-11-25 user rulings recorded in the Amendment at EOF (A1, A2, A3 and A4 respectively); they are retained here only as the historical record of what was open at cut, and their `Disposition` cells name the ruling that superseded them. The genuinely open rows are **D-S3** (SKU/cadence/vocabulary and rung-to-Price binding) and the new **D-S6** and **D-S7** in the Amendment. No Decision-log or Review-record row was rewritten by this truing. *(Trued again 2026-11-25 by the dispatched-packet fold: D-S3, D-S6 and D-S7 are now **PARTLY RULED** — see their Disposition cells and the Amendment at EOF; their open remainders are the named user/wizard-owned rows D-S8 through D-S13.)* *(Trued a third time 2026-11-25 by the four-ruling fold at EOF: D-S8, D-S12 and D-S13 are RULED, D-S11 is PARTLY RULED with field-level wire spec open as D-S11a; D-S9 and D-S10 remain OPEN. The SKU/amount remainder of D-S3 is closed by C1.)* *(Trued a fourth time 2026-11-25: D-S9 is RULED as to ownership/dispatch and its copy contract has returned and been folded at E1/E2 — build remains gated on ADR acceptance. D-S10 remains OPEN with the user as owner.)* *(Trued a fifth time 2026-11-25: D-S10 is RULED — Free consumer-only, providers paid-only (F1, by addition). A5 is narrowed by addition; no prior row rewritten.)* *(Pointer added by a later 2026-11-25 fold: provider bookability now also requires the composite gate at the EOF `## Amendment (by addition, 2026-11-25) — composite bookability gate` — active-or-trialing subscription AND KYC complete AND identity verification complete; unbookable providers are hidden. This is a new predicate, not a reopening of any ruled row above.)*

| # | Item | Owner | What it blocks | Trigger to revisit | Disposition |
| - | ---- | ----- | -------------- | ------------------ | ----------- |
| D-S1 | **Standard vs Express / `M-ProviderAccountType`.** Accepted ADR-008a D1 pins tenant-owned Standard (`:54-56`); the 2026-11-23 Express amendment is appended and **not accepted** (`:181-183`); ADR-041f carries `M-ProviderAccountType` as STOP-and-surface (`:309`, `:330`) and ADR-041c U4 names `Account.create` (`:136`). No call site exists at HEAD. | **user** (STOP-and-surface) | Any provider-onboarding carrier or Connect-account creation surface on this lane | The user's ruling | **RULED 2026-11-25 — A1** (see Amendment at EOF); historical open text retained |
| D-S2 | **Which C-side actor is the subscriber** — consumer, provider, or both. The ruling names "consumer/provider" but does not pick a persona; the earlier related ruling ("either consumer or provider needs a Stripe Subscription") remains open. | **product** (with user if a persona expansion is needed) | The subscription attach seam and its admission rule | A product ruling before any subscription build | **RULED 2026-11-25 — A2** (see Amendment at EOF); historical open text retained |
| D-S3 | **Subscription SKU / cadence / vocabulary, and whether a market-catalogue rung becomes the subscription's Price.** Tenant-side rungs and their `$0` Free artefact already exist (`TKT-316n:33`, `:166`; `market_seed.go:52`; `stripe_production.go:229`), but the C-side cells remain `TBD` / `UNRESOLVED` (`monetization.md:93-94`; `msm:65-66`). No number, tier name or rung binding is invented here. | **product** | The subscription attach, its Price selection and any pricing surface | A product ruling; never by an implementer's inference | **PARTLY RULED 2026-11-25 — B1** (rung-to-Price class, cadence/currency vocabulary, closed rung keys, floors-as-minimums); OPEN remainder: UI copy — copy contract dispatched and returned 2026-11-25 (E2/D-S9); build gated on ADR acceptance. Specific plan/SKU per persona and tenant-authored amounts closed 2026-11-25 by C1 (D-S8). Historical open text retained |
| D-S4 | **Which onboarding surface owns Connect creation.** The B2 first-admin currently owns Connect configuration through Stripe-hosted onboarding on the tenant journey (`ADR-008a:56`); the market lane excludes account-management kinds (`ADR-041f:157`; `TKT-316n:60`); no `Account.create`/`AccountLink.create` call site exists. | **product** + **backend-lead** (user ruling for any new surface) | Provider onboarding; the durable Connect-account reference carrier | The onboarding wizard dispatch, with the user's ruling on a new surface | **RULED 2026-11-25 — A3** (actor and timing; the exact surface/route remains open as D-S7); historical open text retained |
| D-S5 | **KYC / identity status carrier.** `Provider.kyc_status` is a local inert string (`tenant.go:220`); no durable status carrier exists. The open related ruling allows identity verification after onboarding to serve a badge and a purpose-bound money gate; neither is ruled here. | **product** + **security** for the badge; **user** for the money gate | The badge surface and any purpose-bound money gate | The user's identity-verification ruling; before any gate is built | **RULED 2026-11-25 — A4** (see Amendment at EOF); historical open text retained |

## References

- `docs/adr/ADR-029-settlement-merchant-of-record.md:3`, `:166-172` — accepted parent; the MoR D1 pin this amendment narrows by addition.
- `docs/adr/README.md:3` — lettered-sibling naming rule for verdict-level amendments to an accepted ADR; `:5` — status lifecycle (`reviewed` awaits user acceptance).
- `docs/adr/ADR-041f-tenant-authored-market-catalogue.md:35`, `:83`, `:157`, `:309`, `:330` — tenant as MoR for market customers; customer object on the tenant account; account-management exclusion; STOP-and-surface account type.
- `docs/adr/ADR-041c-tenant-mor-onboarding-artifacts.md:99`, `:114-118`, `:134-139` — tenant subscription shell, tenant-scoped credential custody, U2 tenant-customer subscription and U4 Customer.
- `docs/adr/ADR-008a-connect-adoption-tenant-marketplace.md:54-60`, `:72-74`, `:181-183` — tenant-owned Connect, tenant KYC sponsor, no platform KYC surface; tenant-side ledger canonical; unaccepted Express amendment.
- `docs/tickets/TKT-316n-market-catalogue-stripe-mint-lane.md:20`, `:33`, `:45`, `:60`, `:128`, `:142`, `:166`, `:172`, `:176`, `:194`, `:195` — the tenant-side mint lane and its done state; tenant account and wrapped key; closed operation kinds; Free `$0` supersession; webhook artefact ruling and deferral.
- `docs/tickets/TKT-316h-saas-connect-subscriptions.md:198` — the P5 row narrowed in the Supersession map.
- `docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md:123-125` — reintroduction of the removed SKUs requires a new user ruling.
- `docs/adr/ADR-012-premium-feature-gating.md:178` — a subscription charge is a charge fact, not an entitlement fact.
- `docs/architecture/monetization.md:93-94`; `docs/architecture/marketplace-settlement-model.md:65-66` — the unattributed C-side subscription cells.
- `apps/core/internal/catalogprovision/stripe_production.go:128`, `:155`, `:190`, `:229`; `apps/core/internal/catalogprovision/market_seed.go:52` — landed tenant-catalogue Price artefacts.
- `apps/core/internal/server/stripe_wiring.go:185`; `apps/core/internal/payments/consumer_customer.go:93-157`; `apps/core/internal/models/tenant.go:215-223` — the unwired subscription attach, customer seam, and absent durable carriers.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades its own domain's half; the overall grade is the lowest half grade. Rows are filled from the review record below; a bare letter without per-criterion evidence is not a grade.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | A− | Forcing problem named concretely at `ADR-029a:14`; every custody tree-state reason cited and resolved (`ADR-041f:35`/`:83`, `ADR-041c:99`/`:114-118`, `TKT-316n:20`/`:45`, `ADR-008a:54-56`/`:60`/`:72-74`). Two anchor imprecisions (since trued) set A− rather than A: the `:60` citation for the mint-lane claim and the over-broad absence phrase at `:48` beside `public.go:153`. |
| **B — Goal** | A | Shape, invariant and boundary all explicit: D1's five carriers (`:55-61`), the U2 attach seam (`:65`, resolving at `ADR-041c:134-135`), the invariant at `:63`, and the attribution-only boundary at `:93` — an implementer knows when it is done. |
| **C — Substance** | A | Every rule correct and reachable in the record: tenant account (`TKT-316n:20`, `ADR-041c:134`), credentials (`:45`/`:128`/`:194`, `ADR-041c:114-118`), ledger (`ADR-008a:72-74`), KYC custody (`ADR-008a:54-56`/`:60`), tenant-issued Price class (`TKT-316n:33`/`:142`, `stripe_production.go:229`, `market_seed.go:52`); no number, SKU, cadence or rung binding invented. |
| **D — Alternatives** | A | All five rejections carry reasons (`:83-87`); the expected other-arrangement option is deliberately not narrated per the user's framing directive and is covered by the compact prohibition at `:63`. |
| **E — Deferred** | A | All five rows carry owner, blocker and trigger (D-S1/D-S5: `:100`/`:104`; D-S2/S3/S4: `:101`/`:102`/`:103`); citations resolve; each fails closed until its owning act. |
| **F — Exposure** | A | `:63` and `:67` refuse at creation/wiring gate, never default or repair after the fact; whole-decision exposure stated at `:91-94`. No fail-open rule found. |

**Halves and the overall grade:** `security` — custody half — **A−**; `backend-lead` — subscription-contract half — **A**. **Overall: A−** (the lowest half grade; the floor is `B−`). Both halves ACCEPT at the same HEAD in round 1.

### Round-2 rubric (amended ADR, 2026-11-25) — added by addition; round-1 rows above stand byte-identical

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | A− | Every new custody tree-state reason cited and resolved at HEAD: A1 → `ADR-008a:181-234`/`:187`/`:191`/`:54-56`/`:60`, `ADR-041f:309`/`:330`/`:444`; A3 → `ADR-041c:139`, `ADR-041g:80`, zero-hit measurement on `apps/web/src/app/provider/join/`; A4 → `ADR-008a:54-56`/`:60`; A5 → `TKT-316n:33`/`:166`/`:195`, `market_seed.go:52`. One non-blocking over-broad anchor (`ADR-012a:39` cited for badge token; corroborated at `ADR-041g:82-84`) sets A− rather than A. |
| **B — Goal** | A | Shape, invariant, boundary and timing explicit for all five rulings: Express account type (A1), named actor table (A2), provider-only onboarding Connect with route deferred (A3), mandatory KYC plus skippable verification with a real fail-closed state (A4), and the provider-onboarding / consumer-dashboard timing split (A5). |
| **C — Substance** | A | Every new rule correct and reachable at a named seam/record: U4 `Account.create` (`ADR-041c:136`), `ProviderJourneyService` (`backends.ts:262`), Customer + identity seams (`ADR-041c:139`, `ADR-041g:80`, `consumer_customer.go:93-157`), already-minted tenant Prices (`TKT-316n:33`/`:166`/`:195`; `market_seed.go:52`; `stripe_production.go:229`). No SKU, number, cadence or route invented (D-S3, D-S6, D-S7). |
| **D — Alternatives** | A | Every exclusion carries a reason: guardian/plain org reserved for later ADRs, consumer Connect a firm user prohibition, skip-as-absence and platform-run KYC rejected, inventing a SKU or claiming prices absent rejected. No other settlement arrangement re-argued. |
| **E — Deferred** | A | Original D-S3 stands byte-identical and is reaffirmed; new D-S6 (product / provider Free entitlement / product ruling) and D-S7 (product + backend-lead / provider Connect onboarding carrier / wizard dispatch) carry owner, blocker and trigger; ruled rows D-S1/S2/S4/S5 stand as historical record with their supersession named. |
| **F — Exposure** | A | Consumer Connect refusal at creation (A3), skip state fail-closed with hidden badge and unavailable money-gate attestation (A4), unchanged compact prohibition at `:64` and D3 at `:68`, and whole-decision exposure at `:91-95`: no fail-open rule, no hole opened. |

**Round-2 halves and current grade:** `security` — custody half — **A−**; `backend-lead` — subscription-contract half — **A**. **Overall grade after round 2: A−** (lowest half; floor `B−`). Both halves ACCEPT at the same amended HEAD; `Status` stays `reviewed`.

### Round-3 rubric (trued living text, 2026-11-25) — added by addition; earlier rubric rows stand byte-identical

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | A− | Every custody tree-state reason still cited and resolved (`:59-62`, `:86`, `:115`); the living-text note at `:99` maps ruled vs open rows; original citations preserved by the four pointer edits. The already-disclosed `ADR-012a:39` badge-token imprecision (`:241`) holds A− rather than A. |
| **B — Goal** | A | Shape, invariant and boundary unchanged (`:56-68`, `:94`); the round-3 pointers are annotation-only and alter none of them. |
| **C — Substance** | A | Dispositions map 1:1 to A1/A2/A3/A4 (`:103`/`:104`/`:106`/`:107`); D-S3 still open (`:105`); D-S6/D-S7 open (`:222-223`); custody substance intact — Express tenant-sponsored (`:180`), mandatory provider KYC (`:201`), skippable identity fail-closed (`:201`), consumer Connect refused at creation (`:197`). |
| **D — Alternatives** | A | The five original rejections (`:83-88`), the by-addition Supersession rows (`:213-216`), the guardian/plain-org boundary (`:190-191`) and the consumer-Connect rejection (`:197`) each carry a reason; no other settlement arrangement re-argued. |
| **E — Deferred** | A | Ruled rows carry dispositions and the note at `:99`; open rows D-S3/D-S6/D-S7 carry owner, blocker and trigger; uniform six-cell Deferred table and five-cell additions table measured by the reviewers. |
| **F — Exposure** | A | Compact prohibition (`:64`), D3 (`:68`), consumer-Connect refusal (`:197`), skip-state fail-closed (`:201`) and whole-decision exposure (`:91-95`) unchanged; the trued Enforcement bullet names only the still-open carriers. |

**Round-3 halves and current grade:** `security` — custody half — **A−**; `backend-lead` — subscription-contract half — **A**. **Overall grade after round 3: A−** (lowest half; floor `B−`). Both halves ACCEPT on the trued text; `Status` stays `reviewed`.

### Round-4 rubric (dispatched-packet fold, 2026-11-25) — added by addition; earlier rubric rows stand byte-identical

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | A− | Every folded tree-state reason cited and resolved at HEAD: tenant/platform hops (`stripe_wiring.go:162-172` vs `:173-191`), both recorded conflicts (`TKT-316n:244` vs A5; `public.go:153`/`ADR-008a:179` vs D1 `:56`), unratified `universal` (`market_catalogue_bun.go:39-46`), closed vocabularies (`floor.go:63-77`, `TKT-316n:223`), seeded rungs (`market_seed.go:54-65`, `000052:194-205`). The carried `ADR-012a:39` badge-token imprecision holds A−. |
| **B — Goal** | A | Decided/open boundary explicit for each fold: B1 closes the class binding, vocabulary, rung set and floor posture with open remainder D-S8/D-S9; B2 closes the Free badge/verification prohibition with open D-S10; B3 closes surface and seam with open D-S11/D-S12/D-S13. |
| **C — Substance** | A | Every decided atom reachable and expressible at a named carrier (`stripe_production.go:229`, `consumer.go:648-656`, `catalog.go:43-52`, `page.tsx:6-11`, `route.ts:8-33`, U4 kinds `ADR-041c:136-138`); no SKU, amount, wire, column or copy asserted as decided. |
| **D — Alternatives** | A | Each fold carries reasoned rejections (open class binding, invented Price, third cadence, non-USD, SaaS-key reuse, floor-as-charge, new surface, platform hop, new operation kind, Free badge/verification). |
| **E — Deferred** | A | Six open atoms D-S8–D-S13 carry owner + trigger; D-S3/D-S6/D-S7 trued to PARTLY RULED with original row text retained; neither recorded conflict resolved by an agent. |
| **F — Exposure** | A | Consumer-Connect refusal (`:212`), skip-state fail-closed (`:216`), compact prohibition (`:64`) and D3 (`:68`) unchanged; tenant-hop seam stated fail-closed; no default or downstream repair introduced. |

**Round-4 halves and current grade:** `security` — custody half — **A−**; `backend-lead` — subscription-contract half — **A**. **Overall grade after round 4: A−** (lowest half; floor `B−`). Both halves ACCEPT on the folded text; `Status` stays `reviewed`.

### Round-5 rubric (four-ruling fold, 2026-11-25) — added by addition; earlier rubric rows stand byte-identical

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | A− | Every fold reason cited and resolved (`market_seed.go:54-65`, `floor.go:101-119`/`:28-29`, `provider.proto:73-132`/`:68-72`, `provider-join-wizard.ts:27-40`, `public.go:153`, `ADR-008a:56`/`:58-60`/`:179`); carried `ADR-012a:39` badge-token imprecision holds A−. |
| **B — Goal** | A | Decided/open boundary explicit per ruling: D-S8 corpus-ruled, D-S11 identity/path ruled with D-S11a open, D-S12 after-enrollment, D-S13 opaque-id only; build unauthorized at `reviewed`. |
| **C — Substance** | A | Rules reachable at named carriers; no amount/field/step/column invented; ADR-008a D1 frozen; C2 response carries no credential/KYC/payout material. |
| **D — Alternatives** | A | Each ruling carries reasoned rejections (new SKU/amount, fully open wire, pre-approved strings, sixth stage, credential persistence, rewriting ADR-008a D1). |
| **E — Deferred** | A | D-S9 acceptance-gated handoff, D-S10 user-owned with both readings recorded, D-S11a backend-lead at dispatch; all carry owner + trigger; D-S3/D-S11 trued with row text retained. |
| **F — Exposure** | A | C4 excludes credentials/KYC/payout data, consumer-Connect prohibition and skip-state fail-closed unchanged, no fail-open rule. |

**Round-5 halves and current grade:** `security` — custody half — **A−**; `backend-lead` — subscription-contract half — **A**. **Overall grade after round 5: A−** (lowest half; floor `B−`). Both halves ACCEPT on the four-ruling fold; `Status` stays `reviewed`.

### Round-6 rubric (D-S9 copy fold + D-S10 final ruling, 2026-11-25) — added by addition; earlier rubric rows stand byte-identical

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | A− | All copy and D-S10 tree-state reasons cited and resolved (`TKT-316n:211-214`/`:240-242`/`:244`/`:166`, `floor.go:63-77`/`:79-83`/`:101-119`, `plan-catalog.ts`, `plan-cards.tsx`, `source.ts`, `provider-join-wizard.ts:27-40`, `consumer.go:659-677`); carried `ADR-012a:39` badge-token imprecision holds A−. |
| **B — Goal** | A | E1 rules dispatch as decision-lane only; E2 states the copy contract is recorded not implemented; F1 rules Free consumer-only; every atom RULED except D-S11a (owner + trigger). Build gated on acceptance at `:422`. |
| **C — Substance** | A | No invented label/amount/field/step/column; provider $0 reuse, chargeability-only Free and a new provider-free rung all rejected; A5 narrowed by addition; disclosure strings unchanged. |
| **D — Alternatives** | A | Both amendments carry reasoned rejections (SaaS class names, stale labels, floor-as-price, Stripe-at-render, inferred provider Free, new stage/surface, purchasable-verification copy; three rejected provider-Free readings). |
| **E — Deferred** | A | D-S6 disposition trued to B2+F1; D-S10 RULED; D-S9 RULED for copy only; sole open atom D-S11a carries owner + trigger. |
| **F — Exposure** | A | Six disclosure strings pin no-purchasable-verification/KYC and skip fail-closed; consumer `$0` sole amount renderable without verified row; compact prohibition, D3, consumer-Connect refusal unchanged. |

**Round-6 halves and current grade:** `security` — custody half — **A−**; `backend-lead` — subscription-contract half — **A**. **Overall grade after round 6: A−** (lowest half; floor `B−`). Both halves ACCEPT on the fully amended text; `Status` stays `reviewed`.

### Round-7 rubric (composite bookability gate, 2026-11-25) — added by addition; earlier rubric rows stand byte-identical

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | A− | Booking gate cited at `bun_store.go:503-527` and `saga.go:1008-1019`; trialing refusal at `subscription_port.go:286`/`:674`; inert KYC column at `tenant.go:220`, unenforced `verification_status` at `auto_release.go:91-95`, ident-only write at `authz/tenant_identity_bun.go:1217-1230`, no ident read at `booking_wiring.go:96-109`; carried `ADR-012a:39` advisory holds A−. |
| **B — Goal** | A | Three AND-ed predicates with the trial-not-a-bypass invariant, placement boundary at the booking/domain gate, unbookable-hidden rule with no new wire field, 1-month trial default, and authoritative-state requirement with carriers owed by future tickets; decided vs owed boundary explicit. |
| **C — Substance** | A | Predicate reachable at the actually-enforced gate; no schema, wire, SKU or column invented; A5/F1/D-S10 not narrowed and MoR unchanged; trial is a paid-plan state. |
| **D — Alternatives** | A | Every exclusion reasoned: visible-disabled card, trial bypass, trial-as-Free, code-default duration, discovery badge/field, wizard-only/render-only gating, inert KYC source. |
| **E — Deferred / gaps** | A | Four implementation gaps named as future tickets with governing sections; no new open decision row; all prior dispositions untouched; none authorizes a build while `reviewed`. |
| **F — Exposure** | A | Any missing predicate ⇒ unbookable; skip ⇒ unbookable until verification; unbookable ⇒ hidden; no fail-open rule; compact prohibition and consumer-Connect refusal unchanged. |

**Round-7 halves and current grade:** `security` — custody half — **A−**; `backend-lead` — subscription-contract half — **A**. **Overall grade after round 7: A−** (lowest half; floor `B−`). Both halves ACCEPT on the composite-gate fold; `Status` stays `reviewed`.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-25 | architect (author) | **Draft cut submitted** (round 1) | `NONE ×0` — submitted to `security` (custody half) and `backend-lead` (subscription-contract half), the reviewers named by the ADR's tags; the author is not a reviewer. |
| 2026-11-25 | `security` | **ACCEPT — custody half, grade A− (house floor B−)** (round 1) | MECHANIC ×2 — two non-blocking citation/precision advisories: (1) `TKT-316n:60` is the M-MintRecovery row, not the mint-lane anchor — trued to `:39`/`:45`/`:128`/`:194` at Context 2 and D1; (2) the absence phrase at `:48` could read past the tenant row — scoped to `public.tenants` with `public.go:153` named as an unrelated webhook-endpoint column. Neither sets a grade below A−; no blocker. |
| 2026-11-25 | `backend-lead` | **ACCEPT — subscription-contract half, grade A (house floor B−)** (round 1) | NONE ×0 — no blocking findings; B=A, C=A, D=A, E=A; three Supersession pins and D-S2/S3/S4 owners/triggers verified against read lines; no number, SKU, cadence or rung-to-Price binding invented; security's two advisories noted and not re-raised. |
| 2026-11-25 | `security` | **ACCEPT — custody half, grade A− (house floor B−)** (round 2, full re-read of the amended ADR) | MECHANIC ×1 — one non-blocking citation-precision advisory: A4 and D-S6 cite `ADR-012a:39` for "Free never purchases verification or a badge"; `:39` pins "verification never purchasable" without a literal badge token (badge posture corroborated at `ADR-041g:82-84`). Substance resolves; no blocker. Byte-integrity verified additive-only (ADR-029a 68/0, ADR-008a 35/0), ADR-041f untouched; status stays `reviewed`. |
| 2026-11-25 | `backend-lead` | **ACCEPT — subscription-contract half, grade A (house floor B−)** (round 2, full re-read of the amended ADR) | MECHANIC ×1 — one disclosed, non-blocking line-anchor drift from the additive header insertion (`:63` → `:64` for the compact prohibition); corrected anchor published here, no prior row rewritten. Zero DESIGN / REACH / EXPRESS / PROPAGATE / STALE findings; zero blockers; all five folded rulings reachable and expressible at named seams; ADR-008a D1 and every prior ADR-029a row byte-intact; status remains `reviewed`, acceptance user-only. |
| 2026-11-25 | `security` | **ACCEPT — custody half, grade A− (house floor B−)** (round 3, full re-read of the trued ADR) | MECHANIC ×1 — STALE drift corrected: the four ruled Deferred rows now read `RULED 2026-11-25 — A1/A2/A3/A4`, D-S3 remains open, D-S6/D-S7 named as the open rows, prior Decision-log and Review-record rows byte-identical (verified by diff), custody substance unchanged. Zero blockers. |
| 2026-11-25 | `backend-lead` | **ACCEPT — subscription-contract half, grade A (house floor B−)** (round 3, full re-read of the trued ADR) | NONE ×0 — no DESIGN / REACH / EXPRESS / PROPAGATE / MECHANIC / STALE findings; six-cell Deferred table measured; no prior Decision-log or Review-record row rewritten; timing split and actor boundary intact; no SKU, number or route invented; three implementation gaps remain gaps; cap not approached (round 3 of 10). |
| 2026-11-25 | `security` | **ACCEPT — custody half, grade A− (house floor B−)** (round 4, full re-read of the folded ADR) | MECHANIC ×1, EXPRESS ×2 — carried `ADR-012a:39` badge-token advisory; "every prior row byte-identical" reads as "every frozen row" (the three living-text dispositions were trued and disclosed); candidate wire/route/column tokens appear only inside OPEN atoms with user/backend-lead owners and explicit "no wire/column invented" triggers, so a dispatcher must not read them as pre-approved. Zero blockers; tenant-hop seam and fail-closed posture verified. |
| 2026-11-25 | `backend-lead` | **ACCEPT — subscription-contract half, grade A (house floor B−)** (round 4, full re-read of the folded ADR) | MECHANIC ×1 — `floor.go:101-119` is the values map; the "floors are minimums" posture phrase sits at `floor.go:28-29`. Substance is carried verbatim by `TKT-316n:178`/`:233`. Zero DESIGN / REACH / EXPRESS / PROPAGATE / STALE; zero blockers; no Decision-log or Review-record row rewritten; status reviewed. |
| 2026-11-25 | `security` | **ACCEPT — custody half, grade A− (house floor B−)** (round 5, full re-read of the four-ruling fold) | MECHANIC ×1 — carried, disclosed `ADR-012a:39` badge-token imprecision; zero new findings, zero blockers, zero DESIGN / REACH / EXPRESS / PROPAGATE / STALE. Byte integrity verified: Review-record and Decision-log sections compare identical to HEAD; changes confined to living text and EOF append. |
| 2026-11-25 | `backend-lead` | **ACCEPT — subscription-contract half, grade A (house floor B−)** (round 5, full re-read of the four-ruling fold) | MECHANIC ×2 — non-blocking anchor/label drift: `provider-join-wizard.tsx:27-40` points past EOF (stage comment at `:7`, component comment at `provider-join-wizard-component.tsx:37-40`; substance carried by `provider-join-wizard.ts:27-40`); D-S10 readings are in the handoff bullet and B2, not C4. Zero DESIGN / REACH / EXPRESS / PROPAGATE / STALE; zero blockers; no frozen row rewritten. |
| 2026-11-25 | `security` | **ACCEPT — custody half, grade A− (house floor B−)** (round 6, full re-read of the copy fold and D-S10 ruling) | STALE ×1, MECHANIC ×2 — carried `ADR-012a:39` advisory; F1's A5 anchor published as stale (A5 now at the actor-boundary section, quoted verbatim); D-S6 disposition cell still read "OPEN: provider Free …" — trued by addition to RULED B2+F1 in this fold. Zero blockers; no frozen Decision-log or Review-record row rewritten; no credential/KYC/payout object created. |
| 2026-11-25 | `backend-lead` | **ACCEPT — subscription-contract half, grade A (house floor B−)** (round 6, full re-read of the copy fold and D-S10 ruling) | MECHANIC ×2, STALE ×5 — non-blocking anchor drift from the inserted round-5 rubric/review rows (published by addition below) and historical "D-S10 stays OPEN" phrasing in E2 that F1 supersedes; canonical D-S10 row reads RULED. Zero DESIGN / REACH / EXPRESS / PROPAGATE; zero blockers; status `reviewed`. |
| 2026-11-25 | `security` | **ACCEPT — custody half, grade A− (house floor B−)** (round 7, full re-read of the composite-gate fold) | MECHANIC ×2 — carried `ADR-012a:39` advisory; new G4 directory-path imprecision (`models/` → `authz/` for `tenant_identity_bun.go:1217-1230`, substance verified) corrected in this fold's living text. Zero DESIGN / REACH / EXPRESS / PROPAGATE / STALE; zero blockers; fail-closed predicate and authoritative-state requirement verified. |
| 2026-11-25 | `backend-lead` | **ACCEPT — subscription-contract half, grade A (house floor B−)** (round 7, full re-read of the composite-gate fold) | MECHANIC ×2 — non-blocking citation precision: G4 ident path corrected to `authz/tenant_identity_bun.go:1217-1230`; G2 hot reads attributed to TKT-401 `:50`/`:144-148` (not TKT-396). Both corrected in this fold's living text. Zero DESIGN / REACH / EXPRESS / PROPAGATE / STALE; zero blockers; no frozen row rewritten. |
| 2026-11-25 | user (acceptance) | **ACCEPT — user acceptance** | Verbatim user reply: **"accept"** (2026-11-25), in answer to the author's acceptance prompt. Final review state reached at round 7 of 10: `security` **ACCEPT — custody half, grade A−** and `backend-lead` **ACCEPT — subscription-contract half, grade A**; overall **A−**, above the `B−` floor (`docs/adr/README.md:15-73`). Acceptance is the user's act alone; no agent set it. This row records it; no prior Review-record or Decision-log row is rewritten. |

Append one row per review round; `Status: reviewed` requires ACCEPT rows. The verdict cell carries the grade and the half; the disposition cell begins with the round's class token.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | The consumer/provider subscription's MoR is the tenant, and this is recorded as a lettered sibling of ADR-029 (ADR-029a) by addition | The user ruled verbatim that the consumer/provider Subscription MoR is the tenant; `docs/adr/README.md:3` routes verdict-level amendments to an accepted ADR to a lettered sibling; the attribution being narrowed lives at ADR-029 D1 (`:166-172`). ADR-041c is not amended because its U2 already carries the tenant-customer subscription (`:134`) and its D2 artefact enumeration is closed (`ADR-041f:53-54` prefers a sibling over widening it). | Amending ADR-041c in place (rejected — its artefact enumeration is closed and the MoR attribution is not an artefact enumeration); a standalone unnumbered ADR (rejected — the parent is the MoR decision artifact); editing ADR-029's bytes (rejected — by-addition only) |
| 2026-11-25 | Tenant-side Product/Price artefacts are recorded as already existing via TKT-316n; the unpinned part is the subscription SKU/cadence/vocabulary and the rung-to-Price question, carried as Deferred D-S3 with product as owner | `TKT-316n:20`, `:33`, `:166`, `:195` and `stripe_production.go:229`, `market_seed.go:52` are landed evidence; the C-side cells in `monetization.md` and `marketplace-settlement-model.md` remain `TBD`/`UNRESOLVED` (`monetization.md:93-94`; `marketplace-settlement-model.md:65-66`), while the tenant-side artefacts are the landed mint evidence cited above. The earlier premise that no C-side price exists was rejected by the user; no number is invented here. | Stating that tenant-side prices are absent (rejected — contradicts the landed mint lane); inventing a SKU or cadence (rejected — product's row, no agent may fill it) |
| 2026-11-25 | The narrative is framed on the tenant side only; the accepted pins narrowed are recorded in a compact Supersession map | The user ruled that introducing the other settlement context confuses the decision; the map names each narrowed pin and its reason without narrating what is excluded. | Re-arguing other MoR arrangements in Context or Consequences (rejected — adds no rule and obscures the one decided) |
| 2026-11-25 | The related open rulings are Deferred with owners and triggers, not decided | Connect account type is user-owned STOP-and-surface (`ADR-041f:309`, `:330`); subscriber persona, SKU/cadence and onboarding surface are product's; the identity status carrier is split between product/security and the user's money-gate ruling. No agent may record any of them. | Deciding any of them by implication from the MoR ruling (rejected — the ruling answers attribution only) |
| 2026-11-25 | Round-1 review: both summoned halves ACCEPT (security A− custody, backend-lead A subscription-contract); the two non-blocking citation advisories are trued; `Status` promoted `draft → reviewed` by the author on the step-4 bar | `docs/adr/README.md:10-12` — the author is not the sole reviewer, every requested change is addressed, and ACCEPT on both halves at the same HEAD permits the `reviewed` flip. The advisories were citation precision (`:60` → `:39`/`:45`/`:128`/`:194`; absence phrase scoped to the tenant row), not design changes; both were trued before the flip. Overall grade is the lowest half grade, A−, above the B− floor. `accepted` is the user's act alone (`README.md:13`) and no agent sets it. | Recording `accepted` on an ACCEPT verdict (rejected — acceptance is user-only); promoting on one half (rejected — both halves at one HEAD required); spending a second round on already-trued non-blocking advisories (rejected — no blocking item remained) |

## Amendment (by addition, 2026-11-25) — five further user rulings

Every prior byte of this ADR stands as recorded: no Decision-log row, Deferred row, map row or prior review verdict is rewritten. The five rulings below are user acts of 2026-11-25; the author records them, never invents them. Framing stays strictly tenant MoR — no other settlement arrangement is re-argued.

### A1 — Connected-account type: Express (D-S1 ruled)

The provider connected-account type is **Express**, inside the tenant's own Connect platform, tenant-sponsored. The user's 2026-11-25 ruling **accepts** the proposal appended at `ADR-008a:181-234` (the 2026-11-23 "providers are Express connected accounts not Standard" ruling as corrected the same day at `:187` and `:191`) and **discharges `M-ProviderAccountType`** (`ADR-041f:309`, `:330`, named again as owed at its acceptance `:444`). ADR-008a D1's "Standard only" bytes are not rewritten; acceptance is recorded by addition in ADR-008a in the same change. All other D1 topology survives: one tenant Stripe account, providers as the tenant's connected accounts, no standing platform-to-provider Connect relation. The tenant remains KYC sponsor; the platform has no KYC surface (`ADR-008a:54-56`, `:60`).

### A2 — Actor scope: consumer and provider only (D-S2 ruled); named boundary

The subscriptions governed by this ADR are bought by **consumers and providers** of the tenant's marketplace and by no other actor class. The boundary is named, not implied:

| Actor class | In scope | Consequence |
| ----------- | -------- | ----------- |
| Consumer | yes | Tenant-account Stripe Customer; plan choice from the dashboard (A5); no Connect account (A3) |
| Provider | yes | Express connected account on the tenant's Connect platform; plan choice during onboarding (A5); mandatory KYC (A4) |
| Guardian | no | Reserved for a later ADR or amendment — nothing here grants, prices or attaches a subscription to a guardian |
| Plain org | no | Reserved for a later ADR or amendment — nothing here grants, prices or attaches a subscription to a plain org |

Guardian and plain-org plans and entitlements are explicitly outside this ADR; no implementer may infer one from a tenant catalogue rung.

### A3 — Connect creation: providers only, during onboarding (D-S4 partly ruled); consumer prohibition

Only **providers** create Connect accounts, and they do so **during provider onboarding**, tenant-sponsored inside the tenant's Connect platform (A1). **Consumers do not get Connect accounts — a firm prohibition.** A consumer is anchored by the tenant-account Stripe Customer seam (`ADR-041c:139`, U4 `Customer.create`; `TKT-316i`) plus the identity-verification seam (`ADR-041g:80`, D1's Stripe-Identity default); neither is a payout-bearing Connect account. Any code path that creates a Connect account for a consumer, or grants a consumer a payout capability, is refused at creation. The exact onboarding surface and route that hosts provider Connect creation remain open (Deferred D-S7) — the actor and timing are ruled; the route is not invented here.

### A4 — Provider KYC and skippable identity verification (D-S5 ruled)

Provider **KYC is mandatory during onboarding**, tenant-sponsored, inside the tenant's Connect platform; the platform has no KYC surface, document handling or review queue (`ADR-008a:54-56`, `:60`). Identity verification is **offered but skippable**: the actor may choose "continue later". A skipped verification is a **real state, not an absence**: (i) the badge stays hidden; (ii) the purpose-bound money-gate attestation is unavailable; (iii) both fail closed until verification completes. No surface may render a badge or exercise the money gate from a skipped state, and "skip" must never be read as an implicit pass. This does not widen Free: Free never purchases verification or a badge (`ADR-012a:39`).

### A5 — Plan choice and timing

Every in-scope actor chooses **either Free or one of the paid subscription plans**. The consumer `$0` Free artefact is already pinned tenant-side (`TKT-316n:166`) and tenant market-catalogue Products/Prices are already minted on the tenant's own account (`TKT-316n:33`, `:195`; `market_seed.go:52`); this rule adds the choice and its timing split only. **Providers choose during onboarding; consumers choose from their dashboard.** No number, SKU, cadence or rung-to-Price binding is invented: what Free grants **for providers** is product-owned Deferred D-S6, and the exact subscription SKU/cadence/vocabulary and rung-to-Price binding remain product-owned Deferred D-S3 (reaffirmed, unchanged).

### Supersession map additions (by addition; the named artifacts are not edited)

The three rows in the original Supersession map stand byte-identical. These rows are appended to it:

| Accepted pin | What this ruling narrows | Why |
| ------------ | ------------------------ | --- |
| ADR-008a D1 (`:54-56`) "providers are Standard only" | The account type is Express; all other D1 topology survives unchanged | A1, user ruling 2026-11-25; ADR-008a is byte-frozen and its acceptance is recorded by addition |
| ADR-008a 2026-11-23 Express amendment (`:181-234`, status note `:183` "NOT accepted") | That proposal is accepted by the user 2026-11-25; its recommendation status ends | A1; no agent set any status |
| ADR-041f `M-ProviderAccountType` (`:309`, `:330`, `:444`) | The STOP-and-surface row is discharged | A1; the user ruled the account type |
| This ADR's Deferred D-S1, D-S2, D-S4, D-S5 | Ruled by A1–A4; the rows stand as the historical open record | Dated user rulings supersede them by addition |

### Deferred additions (open rows, not decided)

| # | Item | Owner | What it blocks | Trigger to revisit | Disposition |
| - | ---- | ----- | -------------- | ------------------ | ----------- |
| D-S6 | **What "Free" grants for providers** — the entitlement content of the consumer-pinned `$0` Free rung when bought by a provider. No grant, badge or verification is invented; Free never purchases verification or a badge (`ADR-012a:39`). | **product** | Any provider Free entitlement row or badge outcome | A product ruling before any provider plan-chooser build | **RULED 2026-11-25 — B2 + F1** (Free grants no badge and no verification; Free is consumer-only, providers paid-only — provider Free entitlement content closed by F1). Historical text retained |
| D-S7 | **Exact provider-onboarding surface and route owning Connect creation.** The actor and timing are ruled (A3); the carrier is not. The `/provider/join` wizard (`apps/web/src/app/provider/join/`) has no Connect step at HEAD, and `ProviderJourneyService` (`apps/gateway/src/provider-journey/backends.ts:262`) is the onboarding carrier today. | **product** + **backend-lead** | The provider Connect onboarding build; the durable connected-account reference carrier | The onboarding wizard dispatch; never by implementer inference | **PARTLY RULED 2026-11-25 — B3** (existing `/provider/join` surface, tenant hop, pinned U4 kinds); OPEN: wire contract, stage placement, `connected_account_id` persistence, owner **user + backend-lead** (D-S11/D-S12/D-S13). Historical text retained |

### Implementation gaps (recorded, not decided here)

- **No consumer plan chooser exists at HEAD** (measured: zero plan-chooser code under `apps/`). A future ticket owns it; this ADR rules the choice and its timing only.
- **No tenant-side subscription port is wired** (`apps/core/internal/server/stripe_wiring.go:185`). A future ticket owns the attach seam.
- **No Connect step exists in the provider onboarding wizard** (`apps/web/src/app/provider/join/` carries zero `Connect` references; `ProviderJourneyService` is the onboarding carrier). D-S7 owns the surface question; no code decision is made here.

### Decision-log additions (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | D-S1 ruled: provider connected accounts are Express, tenant-sponsored inside the tenant's Connect platform; M-ProviderAccountType discharged | The user ruled the account type; ADR-008a's 2026-11-23 Express proposal (`ADR-008a:181-234`) is accepted by that ruling, and the owed row at ADR-041f:444 is discharged. ADR-008a D1's Standard-only bytes stay frozen; acceptance is recorded by addition there and in this ADR's Supersession map. | Keeping Standard (rejected — user ruled Express); rewriting ADR-008a D1 in place (rejected — by-addition only); leaving M-ProviderAccountType open (rejected — the user discharged it) |
| 2026-11-25 | D-S2 ruled: consumer and provider only; guardian and plain-org are named out of scope | The user picked the two actor classes; a named boundary row prevents a tenant catalogue rung from being read as a guardian/org subscription. | Including guardian or plain org (rejected — reserved for later ADRs); leaving the boundary implied (rejected — an implementer would infer one) |
| 2026-11-25 | D-S4 partly ruled: providers create Connect accounts during onboarding; consumers get no Connect account, as a firm prohibition | The user ruled the actor and timing. Consumer identity/customer anchoring stays the tenant-account Customer seam plus the identity-verification seam, neither a payout-bearing account. A Connect account for a consumer is refused at creation. | Consumer Connect accounts (rejected — firm user prohibition); inventing the onboarding route (rejected — D-S7 owns it) |
| 2026-11-25 | D-S5 ruled: provider KYC mandatory during onboarding; identity verification offered but skippable, with skip as a real fail-closed state | The user ruled both halves. A skipped state hides the badge and withholds the purpose-bound money-gate attestation; neither opens until verification completes. The platform still has no KYC surface. | Treating skip as absence or implicit pass (rejected — fail closed); platform-run KYC (rejected — tenant-sponsored, no platform KYC surface) |
| 2026-11-25 | Plan choice ruled: in-scope actors choose Free or a paid plan; providers during onboarding, consumers from the dashboard | The user ruled the choice and the timing split. Tenant-side Free `$0` and catalogue Prices already exist (`TKT-316n:166`, `:195`, `:33`); only the choice is added. Provider Free content and SKU/cadence/rung binding stay product Deferred (D-S6, D-S3). | Inventing a SKU, cadence or provider Free grant (rejected — product-owned); claiming prices are absent (rejected — TKT-316n minted them) |
| 2026-11-25 | Round-2 review of the amended ADR: both summoned halves ACCEPT (security A− custody, backend-lead A subscription-contract); `Status` stays `reviewed` | `docs/adr/README.md:10-12` — full re-reads of the amended text by both non-author reviewers, no blocking findings, overall A− above the B− floor. The amendment is additive (68/0 on ADR-029a, 35/0 on ADR-008a); ADR-041f untouched; every prior row stands byte-identical. | Re-opening the round-1 verdicts (rejected — append-only); promoting to `accepted` on ACCEPTs (rejected — acceptance is user-only); rewriting the frozen ADR-008a D1 bytes (rejected — by-addition only) |
| 2026-11-25 | Two non-blocking citation disclosures filed by addition, no prior byte rewritten | (1) `ADR-012a:39` pins "verification never purchasable" but carries no literal badge token; the badge posture is corroborated at `ADR-041g:82-84` — the substance holds and the anchor is disclosed, not silently broadened. (2) The additive header-bullet insertion shifted the round-1 compact-prohibition anchor from `:63` to `:64`; the corrected anchor is published in the round-2 Review record, and the frozen line is not edited. | Editing frozen round-1 rubric/record rows or the ADR-012a anchor (rejected — append-only; disclose by addition) |
| 2026-11-25 | Trued the living `## Deferred` section: added a `Disposition` column marking D-S1/S2/S4/S5 as `RULED 2026-11-25` and D-S3 as still open; added the living-text note; added pointers at the Decision-source line, the product Audience row, D1's account-type clause and the Enforcement-surfaces bullet. Every Decision-log and Review-record row stands byte-identical | A Deferred table is living text: leaving four user-ruled decisions in an open-rows table with owners, blockers and triggers tells a reader and a dispatcher the opposite of the decision. A `Disposition` marker plus a note preserves the historical open text for audit while making the current state unambiguous. The genuinely open carriers are D-S3, D-S6 and D-S7; the identity posture is ruled by A4. Prior decision/review rows are the audit record and are superseded only by this new appended row, never rewritten. | Rewriting the four Deferred rows to remove their open text (rejected — destroys the historical record); editing prior Decision-log or Review-record rows to reflect the rulings (rejected — append-only; the EOF amendment and its map rows already carry the supersession); leaving the table as-is because the EOF amendment rules them (rejected — the user correctly flagged the contradiction at the discovery surface) |

## Amendment (by addition, 2026-11-25) — dispatched decision packets (D-S3 / D-S6 / D-S7)

Every prior row of this ADR stands byte-identical; this section adds rulings from the dispatched product and backend-lead packets and supersedes the relevant open halves by addition. Only what the record decides is folded. Each atom that the record leaves to the user or the wizard is named below as an open row with an owner and a trigger. Framing stays strictly tenant MoR.

### B1 — D-S3, the decidable half: rung→Price class, cadence, currency, rung keys, floor posture

- **Rung→Price binding (class level) is CLOSED.** The Price attached to the tenant-customer Subscription is a **tenant-issued catalogue Price** (`ADR-029a:66`; `TKT-316n:20`, `:33`, `:195`; `apps/core/internal/catalogprovision/stripe_production.go:229`). That half of D-S3 is decided and no longer open. *Reasoning:* the tenant mints the Products/Prices on its own account, so a class-level binding is already carried by the record; only a specific selection was ever open. *Rejected:* leaving the class-level binding open (it would deny a decided fact); inventing a Price outside the tenant-issued class (contradicts the mint lane).
- **Cadence and currency vocabulary are CLOSED.** Exactly `interval ∈ {month, year}` with `interval_count = 1` (`apps/core/internal/cataloginfo/floor.go:63-71`; `TKT-316n:223`), and **USD only at launch**, byte-exact `USD` (`floor.go:73-77`; `TKT-316n:223`). One Price per `(rung, interval, currency)` with item token `<rung>.<interval>.<currency>` (`apps/core/internal/mint/consumer.go:648-656`). *Reasoning:* the packet pinned a closed pair and one currency so the mint grammar is total. *Rejected:* a third cadence token, a non-USD currency, or a second Price per tuple (each would widen the closed mint enumeration without a ruling).
- **Market rung keys are the CLOSED seeded set** — `free`, `consumer-basic`, `consumer-pro`, `consumer-premium`, `provider-basic`, `provider-pro`, `provider-premium`, plus the guardian/org rungs (`apps/core/internal/catalogprovision/market_seed.go:54-65`; `apps/core/migrations/000052_market_catalogue.up.sql:194-205`). The SaaS enum `{pro, scale, enterprise-monthly, enterprise-annual}` is **strictly disjoint** (`apps/core/internal/catalogprovision/catalog.go:43-52`; `TKT-316n:221`). *Reasoning:* exact-token byte freeze keeps the two catalogues from colliding. *Rejected:* reusing a SaaS key as a market rung; adding an unseeded rung (both would break the closed set).
- **Floors are minimums; the tenant authors final amounts** (`TKT-316n:178`, `:233`; `floor.go:101-119`). *Reasoning:* the floor artefact is a Save-time refusal bar, not a price. *Rejected:* treating a floor as a charged amount (would decide pricing the record leaves open).
- **Still OPEN from D-S3:** which specific plan/SKU per persona, the final amount, and wizard UI copy (`docs/architecture/monetization.md:93-94`; `TKT-316n:231`). These are user/wizard-owned rows D-S8 and D-S9 below; no number or copy is invented here.

### B2 — D-S6, the decidable half: Free grants no badge and no verification

Free grants **no badge and no verification** — recorded from `ADR-012a:39`, `ADR-041g:82-84` and this ADR's A4 (`:216`). *Reasoning:* verification is never purchasable, and A4 already fails closed from a skipped state; a Free grant of either would reverse both. *Rejected:* a Free verification or badge entitlement (forbidden by the cited pins).

**Still OPEN from D-S6:** what "Free" otherwise grants **for providers**. The record conflicts — `TKT-316n:244` says "provider Free does not exist" while A5 says providers choose Free — and this fold does **not** resolve it: reuse of `free.month.usd` versus chargeability-only is not picked. The seed persona token `universal` is **unratified** (`apps/core/internal/models/market_catalogue_bun.go:39-46`), and the mint emits Free with `Persona: "consumer"` (`consumer.go:659-677`); both are recorded as measured facts, not rulings. Owner **user**; open row D-S10.

### B3 — D-S7, the decidable halves: surface and seam

- **Surface is the EXISTING web `/provider/join` wizard** — no new top-level surface and no admin page (`apps/web/src/app/provider/join/page.tsx:6-11`; `provider-join-wizard.tsx:13`; the same-origin catch-all proxy `apps/web/src/app/api/provider-journey/[...path]/route.ts:8-33`; provider invite accept is web-owned at `apps/web/src/lib/provider-journey/api.ts:198-204`). Actor, timing and surface are now decided; **no new surface is authorized by this fold**. *Reasoning:* the wizard is the named onboarding carrier with an existing proxy; a parallel page would fork the journey's gate class. *Rejected:* a new admin page or top-level route (unauthorized new surface).
- **Seam: the Connect call rides the TENANT hop over the tenant's wrapped key, never the platform hop** (`ADR-008a:58-60`; `apps/core/internal/server/stripe_wiring.go:162-172` tenant hop versus `:173-191` platform hop). The operation kinds U4 `Account.create` / `AccountLink.create` are already pinned (`ADR-041c:136-138`) and are not new kinds. *Reasoning:* the tenant is the Connect platform and sponsor; the platform hop would put a standing credential/relationship on the wrong account. *Rejected:* platform-hop wiring; a new operation kind (beyond the pinned U4 set).
- **Still OPEN from D-S7** (owner **user + backend-lead**, no wire or column invented): (i) the exact wire contract — RPC name `CreateProviderConnectAccount`, route `POST /api/v1/provider/connect`, request/response fields, idempotency and re-entry; (ii) wizard stage placement; (iii) platform persistence of `connected_account_id` — the precedent at `apps/core/internal/models/public.go:153` and `ADR-008a:179` contradicts ADR-008a D1's "platform stores nothing" (`:56`), a real conflict requiring a user ruling. Open rows D-S11, D-S12 and D-S13.

### Disposition changes to living text (by addition)

D-S3, D-S6 and D-S7 are **PARTLY RULED**, not fully open and not fully closed. Their Disposition cells in the two Deferred tables are trued to name the decided halves and the open remainders; the original row text is retained. The living-text note under `## Deferred` is annotated with a pointer to this amendment.

### Named user-ruling list (open atoms — owner + trigger)

| # | Open atom | Owner | What it blocks | Trigger to revisit | Disposition |
| - | --------- | ----- | -------------- | ------------------ | ----------- |
| D-S8 | Which specific plan/SKU per consumer and per provider, and the final tenant amount (floors are minimums only) | **user** | Any plan chooser, final-amount render or catalogue selection build | A user ruling or ratification of the product packet; never an implementer's choice | **RULED 2026-11-25 — C1** (ruled by corpus: six named rungs plus `free`; tenant authors amounts above floors). Historical text retained |
| D-S9 | Wizard UI copy and rendered amounts | **wizard lane (product + frontend-lead)** | The consumer dashboard and provider onboarding plan-choice UI | The wizard build dispatch; no copy is invented here | **RULED — copy contract dispatched and returned; build still gated on ADR acceptance** (E1/E2). Historical open text retained |
| D-S10 | Provider Free entitlement content — `free.month.usd` reuse versus chargeability-only; the `universal` persona token is unratified and the mint emits `Persona: "consumer"` | **user** | Any provider Free plan-choice behaviour; the conflict with `TKT-316n:244` | The user's ruling resolving provider Free; before any provider chooser build | **RULED 2026-11-25 — Free consumer-only; providers paid-only** (F1). Historical open text retained |
| D-S11 | Exact Connect wire contract: RPC `CreateProviderConnectAccount`, route `POST /api/v1/provider/connect`, request/response fields, idempotency, re-entry | **user** + **backend-lead** | The provider Connect onboarding call | A user ruling with backend-lead's seam design; no wire invented | **PARTLY RULED 2026-11-25 — C2** (contract identity and paths adopted); OPEN remainder D-S11a — field-level wire spec, owner **backend-lead**, at dispatch |
| D-S12 | Wizard stage placement of the Connect step inside `/provider/join` | **user** + **backend-lead** | The onboarding build | The wizard dispatch ruling; no stage invented | **RULED 2026-11-25 — C3** (after enrollment; token/password leg). Exact copy stays D-S9 |
| D-S13 | Platform persistence of `connected_account_id` — `public.go:153` / `ADR-008a:179` versus D1's "platform stores nothing" (`:56`) | **user** | Any durable connected-account reference carrier | The user's ruling resolving that contradiction; no column invented | **RULED 2026-11-25 — C4** (opaque, non-credential reference only). Historical text retained |

### Decision-log addition (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Dispatched packets folded: D-S3's rung-to-Price class, cadence/currency vocabulary, closed rung keys and floors-as-minimums ruled; D-S6's "Free grants no badge/verification" ruled; D-S7's existing `/provider/join` surface and tenant-hop Connect seam with pinned U4 kinds ruled; the remaining halves stay open with named user/wizard owners | The read-only packets cited each decidable atom to a resolved record; only those atoms are folded. D-S3/D-S6/D-S7 are PARTLY RULED, and their open remainders are user-owned (D-S8, D-S10–D-S13) or wizard-owned (D-S9). The provider-Free conflict and the `connected_account_id` contradiction are recorded, not resolved by an agent. Status stays `reviewed`; `accepted` remains the user's act alone. | Deciding the open atoms by implication (rejected — user/wizard-owned); inventing a wire, column, SKU, amount or UI copy (rejected — no record); treating the packets as a full close of D-S3/D-S6/D-S7 (rejected — each has an explicit open remainder); rewriting prior Decision-log or Review-record rows (rejected — append-only) |

## Reading and citation notes (added by addition, round 4)

- The opening sentence of the packet fold ("Every prior row of this ADR stands byte-identical") is to be read as **every frozen row** — all Decision-log and Review-record rows and all prior normative rulings. The three living-text Disposition cells (D-S3, D-S6, D-S7) and the living-text note were trued by addition in this same fold and are disclosed in "Disposition changes to living text".
- The wire/route/column strings named in B3 and in D-S11/D-S12/D-S13 (`CreateProviderConnectAccount`, `POST /api/v1/provider/connect`, `connected_account_id`) and the artefact token `free.month.usd` in B2/D-S10 are **candidate strings from the record inside OPEN atoms**, not pre-approved contracts. A dispatcher must obtain the user ruling named in each atom's trigger before building any of them.
- `floor.go:101-119` is the values map; the "floors are minimums / price nothing" posture phrase sits at `floor.go:28-29`. The rule in B1 is carried verbatim by `TKT-316n:178` and `:233`; the anchor is published here precisely rather than silently widened.
- The carried `ADR-012a:39` badge-token imprecision remains as disclosed in round 2 (badge posture corroborated at `ADR-041g:82-84`). No prior row is rewritten by these notes.

## Amendment (by addition, 2026-11-25) — four further user rulings (D-S8 / D-S11 / D-S12 / D-S13)

Every frozen row of this ADR stands byte-identical; the four rulings below supersede the named open atoms by addition. Framing stays strictly tenant MoR. No implementation ticket is opened and no build is authorized: `Status` remains `reviewed`, and `accepted` is the user's alone.

### C1 — D-S8 closed from the corpus: plan set and tenant-authored amounts

The catalogue is minted by the tenant during TOJ, and the rung→persona mappings **are** the corpus mapping. The specific plans are therefore exactly **`consumer-basic`, `consumer-pro`, `consumer-premium`** for consumers and **`provider-basic`, `provider-pro`, `provider-premium`** for providers, plus the existing single `free` row (`apps/core/internal/catalogprovision/market_seed.go:54-65`; `apps/core/migrations/000052_market_catalogue.up.sql:194-205`; `TKT-316n:20`, `:33`, `:195`). **Final amounts are tenant-authored above the already-pinned floors** (`TKT-316n:178`, `:233`; `apps/core/internal/cataloginfo/floor.go:101-119`; B1 of the packet fold at `:281-284`). D-S8 is closed as **ruled by corpus** — not "user ruling pending". *Reasoning:* the seeded rung set and the tenant mint lane already carry the mapping; a separate product packet would duplicate a decided fact. *Rejected:* inventing a new SKU or amount (none is decided here); deferring to a pending product packet (the corpus has already ruled); reusing a SaaS enum key (B1 keeps the sets disjoint). The open remainder of D-S3 is now only the wizard UI copy (D-S9).

### C2 — D-S11 partly ruled: Connect wire contract identity and path

The Connect contract identity and path are **adopted**: RPC **`CreateProviderConnectAccount` on `ProviderJourneyService`** (the service defined at `proto/csprng/provider/v1/provider.proto:73-132`), gateway route **`POST /api/v1/provider/connect`**, web proxy **`POST /api/provider-journey/provider/connect`**. The request carries **no tenant id and no provider id** — both are server-derived from validated JWT claims (the service's subject-binding rule at `provider.proto:68-72`). Idempotency rides a header. The response carries **only** the opaque connected-account id and the Stripe-hosted `AccountLink` URL — no credential, no KYC material, no payout instrument.

**Honest HEAD state:** the RPC and the two routes do not exist in the tree at HEAD (measured: zero hits outside this ADR); `provider.proto:73-132` is the service definition that will host the RPC. Therefore the **contract identity and path are ruled**, while the **field-level wire shape** (request/response messages, header name, idempotency and re-entry semantics) remains a named **backend-lead specification atom D-S11a**, owner **backend-lead**, trigger: a backend-lead ticket specification at dispatch. *Reasoning:* the user named the RPC and paths; the field-level shape is implementation detail no packet fixed. *Rejected:* leaving D-S11 fully open (the identity/path are decided); inventing field names or treating the candidate strings as pre-approved build authorization (the spec atom owns them).

### C3 — D-S12 ruled: Connect step after enrollment

The provider Connect step is placed **after the enrollment stage** in the existing `/provider/join` wizard. The stage machine is `intake → token → password → profile → availability` (`apps/web/src/app/provider/join/provider-join-wizard.tsx:13`, `:27-40`; `apps/web/src/lib/stores/provider-join-wizard.ts:27-40` `WIZARD_STAGES`), and enrollment is the token/password leg. D-S12 is closed at that level; **exact UI stage copy remains D-S9 / wizard-owned**, and no further step order is invented. *Reasoning:* the record fixes the topology of the existing wizard; the user placed the step relative to enrollment. *Rejected:* a new stage beyond the fixed five; a different placement (e.g. before enrollment — would put Connect ahead of the actor's enrollment); inventing copy (D-S9).

### C4 — D-S13 ruled: opaque, non-credential persistence only

The platform **may persist the provider's Express connected-account id as an opaque, non-credential reference only** — never a secret, key, `whsec`, KYC document, KYC state or payout instrument. This resolves the contradiction between `apps/core/internal/models/public.go:153` / `ADR-008a:179` (a `connected_account_id` reference precedent) and ADR-008a D1's "platform stores nothing" (`:56`) **by addition**; ADR-008a D1's bytes stay frozen, and its D2 standing-credential ban (`ADR-008a:58-60`) is unaffected — an opaque id is not a credential. *Reasoning:* the two pins speak of different classes of object; the user ruled that only the opaque reference may be kept. *Rejected:* persisting any credential or KYC/payout material (forbidden by D2); leaving the contradiction open (the user resolved it); rewriting ADR-008a D1 (by-addition only).

### Disposition changes to living text (by addition)

The named user-ruling list's Disposition column now reads D-S8 `RULED 2026-11-25 — C1`, D-S9 `OPEN`, D-S10 `OPEN`, D-S11 `PARTLY RULED 2026-11-25 — C2`, D-S12 `RULED 2026-11-25 — C3`, D-S13 `RULED 2026-11-25 — C4`. D-S3's disposition is annotated to show its SKU-per-persona remainder closed by C1. All original row text is retained.

### Named handoff and open remainders (gated, not authorized)

- **D-S9 handoff — wizard UI copy and rendered amounts.** The user's dispatch intent is recorded as a **named handoff gated on user acceptance of this ADR**; no implementation ticket may be dispatched while the ADR is `reviewed`, and this ADR authorizes no build. *(Trued by addition: the wizard-copy decision lane was dispatched to product + frontend-lead and its contract returned; it is folded at E1/E2 above. This is a decision-lane dispatch only — no UI code, chooser implementation or build ticket is authorized.)*
- **D-S10 — provider Free content stays OPEN, owner user.** The user's "expound" does not choose between the two readings in the record: (i) reuse the existing `free.month.usd` artefact, or (ii) treat provider Free as chargeability-only with no artefact. The ADR cannot pick because `TKT-316n:244` says "provider Free does not exist" while A5 says providers choose Free, and the `universal` persona token is unratified (`market_catalogue_bun.go:39-46`) while the mint emits `Persona: "consumer"` (`consumer.go:659-677`). Trigger: the user's ruling resolving provider Free, before any provider chooser build. *(Superseded by addition at F1: the user has ruled — Free is consumer-only and providers choose only a paid plan. This paragraph stands as the historical open record.)*
- **D-S11a — field-level wire specification stays OPEN, owner backend-lead.** Request/response fields, the idempotency header name, and re-entry semantics; trigger: a backend-lead ticket specification at dispatch.

### Decision-log addition (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Four rulings folded: D-S8 closed from the corpus (six named consumer/provider rungs plus the single `free` row, tenant-authored amounts above pinned floors); D-S11 partly ruled (Connect contract identity and paths adopted, field-level shape open as D-S11a); D-S12 ruled (Connect step after enrollment in the existing wizard); D-S13 ruled (opaque non-credential connected-account id only) | Each atom was decided by the user and is cited to the record; only the stated remainder of D-S11, plus D-S9 and D-S10, stay open with named owners and triggers. The ADR-008a contradiction is resolved by addition with D1 byte-frozen. The user's dispatch intent for D-S9 is recorded as an acceptance-gated handoff, not a build authorization, because this ADR is `reviewed`. | Inventing a SKU, amount, field name or UI copy (rejected — no record); leaving D-S8 fully open pending a packet (rejected — corpus already rules it); treating candidate wire strings as pre-approved (rejected — field spec is D-S11a); rewriting ADR-008a D1 or prior Decision-log/Review-record rows (rejected — by-addition only) |

### Reading note (added by addition, this fold)

The earlier round-4 note called the wire/route strings "candidate strings inside OPEN atoms, not pre-approved contracts". That is now superseded in part by C2: the **contract identity and paths are ruled**; only the field-level shape remains open as D-S11a, and no implementation is authorized by this ADR at `reviewed`.

## Amendment (by addition, 2026-11-25) — D-S9 dispatch ruling and returned copy contract

Every frozen row of this ADR stands byte-identical; this section adds two user acts and supersedes the named open row by addition. Framing stays strictly tenant MoR. No UI code, plan-chooser implementation or implementation ticket is authorized: `Status` remains `reviewed`, and `accepted` is the user's alone.

### E1 — D-S9 ruled as to ownership and dispatch (not build)

The user's "dispatch" is a **dispatch ruling for the wizard-copy DECISION lane**, not an implementation authorization. The wizard-copy decision is dispatched to the **wizard lane (product + frontend-lead)** to produce the consumer-dashboard and provider-onboarding plan-chooser copy and rendered-amount rules. The copy values are not in this ADR; they are the output of that decision lane, to be folded by addition when they return. *Reasoning:* the user's word "dispatch" names a decision lane, and this ADR is `reviewed`, not `accepted`; `docs/adr/README.md:12-13` makes acceptance user-only and keeps `reviewed` insufficient for implementation. *Rejected:* treating "dispatch" as build authorization (rejected — no implementation ticket or UI code is authorized here); keeping the copy decision unowned (rejected — the wizard lane is named); writing copy values into this ADR before the lane returns (rejected — they are that lane's output).

### E2 — D-S9 copy contract returned and folded by addition

The dispatched wizard-copy decision lane returned the following contract; it is recorded here, not implemented.

- **Chooser labels use ONLY corpus rung names:** `Free` (key `free`), `Basic`, `Pro`, `Premium` (`TKT-316n:211-214`, `:240-242`; `docs/architecture/monetization.md:92`). Persona-qualified forms are composed from the pinned actor nouns at A2 (`:218-219`): `Consumer Basic` / `Consumer Pro` / `Consumer Premium` and `Provider Basic` / `Provider Pro` / `Provider Premium`; `Free` is unqualified. Do **not** use the SaaS `Pro/Scale/Enterprise` classes (`apps/admin/src/app/onboarding/billing/plan-catalog.ts:30-36`) or the stale reversed-order `Premium Consumer` / `Premium Provider` cells (`monetization.md:93-94`). Guardian and org rungs are out of scope by A2.
- **Amount rendering:** tenant-authored amounts above the pinned floors (`TKT-316n:178`, `:233`; `apps/core/internal/cataloginfo/floor.go:101-119`); **never render a floor constant as a price**. USD only (`floor.go:73-77`), cadence exactly `{month, year}` with `interval_count=1` (`floor.go:63-71`), annual exactly 10× monthly (`floor.go:79-83`). Format via the pinned precedent `Intl.NumberFormat('en-US', { style: 'currency' })` on minor/100 (`plan-catalog.ts:99-108`); suffixes `per month` / `per year` (`plan-cards.tsx:56`, `:67`).
- **Not-yet-reconciled amounts:** the admin seam returns `[]` honestly (`apps/admin/src/lib/plan-prices/source.ts:4-25`); reuse the exact strings `Not yet reconciled` and `prices appear once the catalogue reconciles` (`plan-cards.tsx:45-54`), gated on verified envelope rows (`plan-catalog.ts:6-8`, `:19-27`, `:73-91`). No invented number and no Stripe call at render. The Free `$0` artefact is the sole amount renderable without a verified row (`TKT-316n:166`, `:211`; `floor.go:111`).
- **Provider Free display stays OPEN as D-S10:** do not render provider `$0` by inference (`TKT-316n:244`; B2 `:290`, the D-S10 row, and the handoff section). This fold does not choose between `free.month.usd` reuse and chargeability-only.
- **Surfaces:** provider copy attaches after enroll in the existing `/provider/join` stage machine `intake → token → password → profile → availability` (`apps/web/src/lib/stores/provider-join-wizard.ts:27-40`); no new stage and no top-level surface. The consumer dashboard chooser is a **copy contract only** — no chooser exists at HEAD (`:257`).
- **Required disclosure strings (exact semantics; polished rephrasing may not imply a paid plan buys verification/KYC):** `Free grants no badge and no verification.` · `Identity verification is optional — you can continue later.` · `Your badge appears only after identity verification is complete.` · `Some features remain unavailable until identity verification is complete.` · `KYC is required to complete onboarding.` · `No plan includes identity verification or KYC.` (`ADR-012a:39`; A4 `:216`; A2 boundary `:231`; `ADR-041g:82-84`).

*Reasoning:* the copy vocabulary is the corpus rung set, not the SaaS catalogue; the amount rules are the already-pinned floor/cadence/currency discipline; the honest "not yet reconciled" state avoids inventing a price on an unverified carrier; the disclosure strings restate A4 and the no-purchasable-verification pin at the point of choice. *Rejected:* SaaS class names and the stale `Premium Consumer/Provider` cells (wrong catalogue/order); rendering a floor as price (would fabricate an amount); a Stripe call at render or an invented number (no verified row); inferring provider Free `$0` (D-S10 open); a new wizard stage or top-level surface (C3/B3); copy implying a paid plan buys verification or KYC (forbidden by the cited pins).

### Disposition changes to living text (by addition)

D-S9 now reads `RULED — copy contract dispatched and returned; build still gated on ADR acceptance`. Its earlier "OPEN/handoff" text stands as the historical record. D-S3's UI-copy remainder is annotated to point at E2; D-S10 stays OPEN with the user as owner. No Decision-log or Review-record row was rewritten.

### Decision-log additions (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | D-S9 ruled as to ownership and dispatch: wizard-copy decision dispatched to the wizard lane (product + frontend-lead); not a build authorization; values folded by addition when the lane returns | The user's "dispatch" names a decision lane, and this ADR is `reviewed` — acceptance is user-only and still gates implementation (`docs/adr/README.md:12-13`). No UI code, chooser implementation or ticket is authorized. | Treating "dispatch" as build authorization (rejected — status is `reviewed`); leaving the copy decision unowned (rejected — wizard lane named); writing copy values before the lane returns (rejected — its output) |
| 2026-11-25 | D-S9 returned copy contract folded by addition: corpus rung labels only, persona-qualified forms from A2 nouns, tenant-authored amounts above floors with USD/month-year/10× rules, exact not-yet-reconciled strings, provider Free display left to D-S10, existing wizard stage machine only, six required disclosure strings | The packet is a copy contract, not an implementation; every value is corpus-cited and the honest unverified state avoids fabricated prices. Provider Free and any UI code remain out of scope; build stays gated on acceptance. | SaaS class names, stale reversed labels, floor-as-price, invented numbers, Stripe at render, inferred provider Free `$0`, new stage/surface, or copy implying verification is purchasable (all rejected by the cited records) |

### Reading notes (added by addition, this fold)

- Round-5's C3 anchor `provider-join-wizard.tsx:27-40` pointed past that file's end (30 lines); the stage comment is at `provider-join-wizard.tsx:7` and the owning component comment at `provider-join-wizard-component.tsx:37-40`. The substance is carried exactly by `provider-join-wizard.ts:27-40` (`WIZARD_STAGES`).
- The D-S10 disposition phrase "both recorded in C4's handoff section" reads as "in the `Named handoff and open remainders` bullet and in B2" — C4 is the D-S13 persistence ruling. The two readings are unchanged and remain user-owned. *(Superseded by addition below: the user has now ruled D-S10 — Free is consumer-only.)*

## Amendment (by addition, 2026-11-25) — final D-S10 ruling: Free is consumer-only, providers are paid-only

Every frozen row of this ADR stands byte-identical; A5, the D-S9 copy contract and the D-S10 open row are superseded by addition, never rewritten. Framing stays strictly tenant MoR. No build is authorized; `Status` remains `reviewed` and `accepted` is the user's alone.

### F1 — D-S10 ruled: Free is consumer-only

The single `free` row and its already-minted `$0` artefact `free.month.usd` (`TKT-316n:166`, `:211`; `apps/core/internal/mint/consumer.go:659-677`) serve the **consumer segment only**. A provider choosing Free is **not admitted**: the provider plan chooser offers only `provider-basic`, `provider-pro` and `provider-premium` (`TKT-316n:240-242`; `apps/core/internal/cataloginfo/floor.go:101-119`). **No provider `$0` Price is attached, no `free.month.usd` reuse for providers, and no new provider-free rung is created.** This reconciles with `TKT-316n:244` ("provider Free does not exist") rather than conflicting with it. *Reasoning:* the mint emits the `$0` Product/Price only for the consumer/universal persona and refuses the guardian/org lanes; a provider Free would therefore require a payout/entitlement object the mint never emits, which no record defines. *Rejected:* provider `$0` artefact reuse (rejected — user); chargeability-only provider Free (rejected — user); a new provider-free rung (rejected — no contract, would widen the closed 12-rung seed set).

### Supersession map addition (by addition)

| Accepted pin | What this ruling narrows | Why |
| ------------ | ------------------------ | --- |
| A5 `:220` — "in-scope actors choose either Free or one of the paid subscription plans" | Consumers choose Free **or** paid; providers choose **only** a paid plan. Every other A5 clause (who chooses, and when) survives | User ruling 2026-11-25; A5's bytes stand as record |

### Copy-contract consequence (D-S9 living text, by addition)

The provider chooser shows **no Free option** — only `Provider Basic`, `Provider Pro`, `Provider Premium`. The consumer chooser keeps `Free` plus `Consumer Basic` / `Consumer Pro` / `Consumer Premium`. **All six disclosure strings from E2 stay unchanged**; `Free grants no badge and no verification.` continues to apply to consumer Free. No new label is invented. The consumer `$0` remains the sole amount renderable without a verified row (`TKT-316n:166`, `:211`; `floor.go:111`).

### Disposition changes to living text (by addition)

D-S10 now reads `RULED 2026-11-25 — Free consumer-only; providers paid-only`; its original row text is retained as history. D-S9 stays ruled for the copy contract only — build remains gated on ADR acceptance. The `Named handoff and open remainders` bullet's provider-Free paragraph and the round-4/5 reading notes are superseded by F1 by addition.

### Decision-log addition (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | D-S10 ruled: Free is consumer-only; providers choose only a paid plan; A5 narrowed by addition; D-S9 provider chooser drops the Free option | The user ruled the last open actor atom. The consumer/universal $0 mint is the only emitted Free artefact; a provider Free would need a payout/entitlement object the mint never creates. Every prior row stands byte-identical and the supersession is recorded by addition. | Provider `$0` reuse (rejected — user); chargeability-only provider Free (rejected — user); a new provider-free rung (rejected — no contract and closed seed set); rewriting A5 or prior rows (rejected — append-only); build authorization (rejected — status `reviewed`, acceptance user-only) |

## Anchor and disposition notes (added by addition, round 6)

- Round-6 reviewers published these internal anchor corrections after the round-5 rubric/review rows shifted the file: A2 actor nouns `ADR-029a:218-219` → the named actor-boundary table in A2; B2 `ADR-029a:290` → the B2 subsection at EOF; the no-chooser gap `ADR-029a:257` → the implementation-gaps bullet; E2's "A4 `:216`" → the A4 subsection at EOF; F1's "A5 `:220`" → the A5 section. All quoted text is carried verbatim and searchable; no rule depends on a bare line number.
- E2's historical "D-S10 stays OPEN" statements (in the copy-contract bullets and the D-S9 disposition) are superseded by F1: D-S10 is RULED — Free consumer-only, providers paid-only. The canonical D-S10 disposition cell and the F1 section are authoritative; the earlier text stands as history.
- The D-S6 disposition cell was trued by addition from "OPEN: provider Free entitlement content" to RULED B2+F1, since F1 discharges that remainder. No Decision-log or Review-record row was rewritten.

## Amendment (by addition, 2026-11-25) — composite bookability gate

Every prior row of this ADR stands byte-identical: A5, F1, D-S10 and all dispositions are untouched, and no merchant-of-record rule is changed. This section adds a provider-eligibility predicate only. No code, no schema decision, no implementation ticket and no build authorization: `Status` remains `reviewed`, and `accepted` is the user's alone.

### G1 — The composite predicate

A provider is **bookable** iff **all three** predicates hold together:

1. **Active subscription** — a paid plan in `active` **or** `trialing` state (trialing counts as an active subscription for this predicate only);
2. **KYC complete** — authoritative tenant-side KYC state, tenant-sponsored during onboarding (`ADR-008a:54-56`, `:60`; A4 at the identity section);
3. **Identity verification complete** — the skippable verification of A4, completed (not skipped).

Any missing predicate ⇒ **unbookable**. A trial is **not a bypass**: it satisfies only the subscription predicate; KYC and identity verification remain mandatory. The predicate belongs in the existing **booking/domain gate**, not in the wizard: today's enforced check is `providers.status = 'active'` at `apps/core/internal/booking/bun_store.go:503-527` (`Active: row.Status == providerStatusActive`, literal pinned at `:527`) consumed by `apps/core/internal/booking/saga.go:1008-1019` (`ErrTargetProviderUnavailable` on `!provider.Active`). Placing the composite check there means a **post-onboarding lapse** (subscription cancellation, KYC/identity regression) also removes bookability. *Reasoning:* a wizard-only check would be true at enrollment and false forever after the first lapse; the booking gate is the single surface every reservation already crosses. *Rejected:* a wizard-only gate (misses lapses); treating trialing as satisfying KYC or identity (a trial buys neither); placing the check in discovery rendering (too late for the booking saga).

### G2 — Unbookable means hidden

An unbookable provider is **hidden**: absent from **rankings** and from **discovery results**. There is **no visible-but-disabled card**. The rule is stated as a **predicate on provider eligibility** — the same composite predicate at G1 gates both bookability and visibility — and **no new wire or UI field is invented** for it. The read paths named in the TKT-401 record (`:50`, `:144-148`: `search.Search`, `search.FilterByAvailability`, `provider.GetPublicProviderProfile`, `availability.QuerySlots`) are hot discovery reads; no discovery route carries plan, KYC or identity state today, so this amendment does not add one. *Reasoning:* a visible-but-disabled card advertises a provider the system refuses to book, which is a false offer; hiding removes the inconsistency without a new client contract. *Rejected:* a visible disabled card (false offer); a discovery wire field carrying plan/KYC/identity state (unauthorized surface expansion); a render-time filter that leaves the booking gate unguarded (G1 keeps both on one predicate).

### G3 — Trial duration and non-exposure

Default trial duration is **1 month**. **Any other period requires a product ruling**, never implementer inference. Trial is a **temporary state of a paid plan** — not Free, not `free.month.usd` — consistent with D-S10's provider-paid-only rule. The Stripe `trialing` value is currently refused/unhandled in `apps/core/internal/payments/subscription_port.go:286` and `:674`; the mapping to bookability is owed by a future ticket, not decided here. **Trial status is not rendered on discovery results** — no new field on the discovery wire, and no trial badge. *Reasoning:* the one-month default is a decided value; other durations are product's; the enrolment state must not leak into the discovery contract. *Rejected:* an implementer-chosen duration (rejected — product ruling required); trial as Free (rejected — D-S10); a discovery trial badge/field (rejected — no new wire field).

### G4 — Authoritative state sources and the identity link

- **KYC:** the gate reads **authoritative tenant-side KYC state**, not the inert `Provider.kyc_status` local string (`apps/core/internal/models/tenant.go:220`). `memberships.verification_status` is stored but not enforced at HEAD (`apps/core/internal/providerjourney/auto_release.go:91-95` writes `'verified'`), and `policy.PredicateClause` has no production consumer. A durable authoritative KYC carrier is **owed by a future ticket**; no schema decision is made here.
- **Identity:** A4's skip is a real fail-closed state (badge hidden, money-gate attestation unavailable); this amendment adds: **skip also means unbookable until verification completes**. Enrollment writes only the ident with `user_id = providers.user_id` (`apps/core/internal/authz/enrollment.go:1480-1539`; `apps/core/internal/authz/tenant_identity_bun.go:1217-1230`), while provider booking resolves via `providers.user_id` with **no ident read** (`apps/core/internal/server/booking_wiring.go:96-109`). An identity-state carrier readable by the booking gate is **owed by a future ticket**; no schema decision is made here.

*Reasoning:* the gate must read authoritative state, and neither inert column nor the unread ident is authoritative today; naming the gap is safer than inventing a column. *Rejected:* gating on `kyc_status`'s inert string (would assert a state nobody writes); gating on an ident read that does not exist (would assert a join the booking path never makes); deciding a schema here (future ticket's).

### Supersession / clarification map (by addition)

| Earlier artifact | What is narrowed or clarified | Why |
| ---------------- | ----------------------------- | --- |
| The earlier "plan choice optional, gates bookability" proposal | Replaced by the composite predicate: active-or-trialing subscription **AND** KYC complete **AND** identity complete; unbookable ⇒ hidden | User ruling 2026-11-25; a plan alone never gated bookability |
| A5, F1, D-S10 (`:248`, F1 section, D-S10 disposition) | **Not narrowed** — providers remain paid-only, trial is a state of a paid plan | The trial predicate changes no plan authority |
| Merchant-of-record rule (D1 and following) | **Unchanged** | This amendment is a provider-eligibility predicate only |

### Implementation gaps (future tickets, not ADR decisions)

- **Authoritative KYC carrier** readable by the booking gate (G4).
- **Trial-status mapping** from Stripe `trialing` to the bookability predicate (G3).
- **Discovery/ranking filter predicate** applying the composite gate on the named hot read paths (G2).
- **Identity-state carrier** readable by the booking gate from the provider's `user_id` ident (G4).

No gap is a decision here, and none authorizes a build while the ADR is `reviewed`.

### Decision-log addition (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Composite bookability gate added: active subscription (paid or trialing) AND KYC complete AND identity verification complete; unbookable providers hidden from rankings and discovery; trial default 1 month with product ruling for any other period; trial status not rendered on discovery | The user ruled each atom; the gate is placed at the existing booking/domain check so post-onboarding lapses remove bookability. Trial satisfies only the subscription predicate. Authoritative KYC and identity state are read by the gate; their carriers are future-ticket gaps, not schema decisions. No MoR or plan-authority rule changes. | Visible-but-disabled providers (rejected — false offer); trial bypassing KYC/identity (rejected — user); trial as Free (rejected — D-S10); 1 month as a code default for other durations (rejected — product ruling required); trial badge/field on discovery (rejected — no new wire field); wizard-only or render-only gating (rejected — lapses); inert `kyc_status` as the source (rejected — not authoritative) |

## Acceptance (by addition, 2026-11-25)

The user replied verbatim **"accept"** on 2026-11-25 to the author's prompt asking whether to accept ADR-029a. This is the user's acceptance act, recorded here and in the appended `## Review record` row; no agent decided it. The final review state was round 7 of 10 with both summoned halves ACCEPT — `security` custody half **A−**, `backend-lead` subscription-contract half **A**, overall **A−**, above the `B−` floor. `Status` is now `accepted`.

Acceptance permits implementation tickets to be **cut** under the normal ticket-first and pre-flight rules; **no implementation ticket is cut by this change**, and no code, schema, wire, build or dispatch is authorized here. The sole remaining open decision atom is D-S11a (field-level Connect wire specification, owner backend-lead), plus the named implementation gaps; each rides its own future ticket. PM will mirror the index status separately; no index byte was written by this change.
