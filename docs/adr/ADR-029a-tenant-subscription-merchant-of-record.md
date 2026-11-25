# ADR-029a: The consumer/provider subscription's merchant of record is the tenant (by-addition amendment to ADR-029)

- **Status:** reviewed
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

> **Living-text note (added 2026-11-25):** this section is living text, not a frozen record. Rows D-S1, D-S2, D-S4 and D-S5 were **ruled** by the 2026-11-25 user rulings recorded in the Amendment at EOF (A1, A2, A3 and A4 respectively); they are retained here only as the historical record of what was open at cut, and their `Disposition` cells name the ruling that superseded them. The genuinely open rows are **D-S3** (SKU/cadence/vocabulary and rung-to-Price binding) and the new **D-S6** and **D-S7** in the Amendment. No Decision-log or Review-record row was rewritten by this truing.

| # | Item | Owner | What it blocks | Trigger to revisit | Disposition |
| - | ---- | ----- | -------------- | ------------------ | ----------- |
| D-S1 | **Standard vs Express / `M-ProviderAccountType`.** Accepted ADR-008a D1 pins tenant-owned Standard (`:54-56`); the 2026-11-23 Express amendment is appended and **not accepted** (`:181-183`); ADR-041f carries `M-ProviderAccountType` as STOP-and-surface (`:309`, `:330`) and ADR-041c U4 names `Account.create` (`:136`). No call site exists at HEAD. | **user** (STOP-and-surface) | Any provider-onboarding carrier or Connect-account creation surface on this lane | The user's ruling | **RULED 2026-11-25 — A1** (see Amendment at EOF); historical open text retained |
| D-S2 | **Which C-side actor is the subscriber** — consumer, provider, or both. The ruling names "consumer/provider" but does not pick a persona; the earlier related ruling ("either consumer or provider needs a Stripe Subscription") remains open. | **product** (with user if a persona expansion is needed) | The subscription attach seam and its admission rule | A product ruling before any subscription build | **RULED 2026-11-25 — A2** (see Amendment at EOF); historical open text retained |
| D-S3 | **Subscription SKU / cadence / vocabulary, and whether a market-catalogue rung becomes the subscription's Price.** Tenant-side rungs and their `$0` Free artefact already exist (`TKT-316n:33`, `:166`; `market_seed.go:52`; `stripe_production.go:229`), but the C-side cells remain `TBD` / `UNRESOLVED` (`monetization.md:93-94`; `msm:65-66`). No number, tier name or rung binding is invented here. | **product** | The subscription attach, its Price selection and any pricing surface | A product ruling; never by an implementer's inference | **OPEN — product-owned (unchanged)** |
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

| # | Item | Owner | What it blocks | Trigger to revisit |
| - | ---- | ----- | -------------- | ------------------ |
| D-S6 | **What "Free" grants for providers** — the entitlement content of the consumer-pinned `$0` Free rung when bought by a provider. No grant, badge or verification is invented; Free never purchases verification or a badge (`ADR-012a:39`). | **product** | Any provider Free entitlement row or badge outcome | A product ruling before any provider plan-chooser build |
| D-S7 | **Exact provider-onboarding surface and route owning Connect creation.** The actor and timing are ruled (A3); the carrier is not. The `/provider/join` wizard (`apps/web/src/app/provider/join/`) has no Connect step at HEAD, and `ProviderJourneyService` (`apps/gateway/src/provider-journey/backends.ts:262`) is the onboarding carrier today. | **product** + **backend-lead** | The provider Connect onboarding build; the durable connected-account reference carrier | The onboarding wizard dispatch; never by implementer inference |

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
