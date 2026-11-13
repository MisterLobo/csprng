<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-012b: Recording storage expansion — Enterprise-included envelope and the platform add-on class

- **Status:** proposed
- **Tags:** backend, security — **no `architecture` tag.** The author is the architect; an `architecture` tag would self-route structural review to the author (ADR-012a, ADR-041a carry the same recorded reason). `backend` routes `backend-lead`; `security` routes `security`. Both review the whole text; acceptance is the user's alone; no agent flips `reviewed` or `accepted`.
- **Date:** 2026-11-13
- **Linked ticket:** `docs/tickets/TKT-363-recording-storage-expansion-adr.md` (this ADR must be `accepted` before any slice builds the surface it pins)
- **Author:** architect · **Reviewers:** `security` + `backend-lead` — **both full re-reads owed; neither has read this text.** House floor **`B−`**. This ADR is a draft; acceptance is the user's alone; no agent sets `reviewed` or `accepted`.
- **Parent artifacts (cited, never edited):** [ADR-012](./ADR-012-premium-feature-gating.md) (`accepted` — user, 2026-11-12, `d4d18327c`), [ADR-012a](./ADR-012a-plan-registry-and-subscription-mechanics.md) (`reviewed` at HEAD, 2026-11-13), [ADR-041](./ADR-041-tenant-admin-journey-transport.md) (`accepted`), ADR-041a (`proposed`), ADR-029 (`accepted`), ADR-008a (`accepted`), ADR-043 (`reviewed`), ADR-026 (`accepted`). This is a **lettered sibling of ADR-012**, the corpus form for pinning rulings against an accepted artifact. Every constraint those ADRs record is carried by citation, never rewritten, never widened.

## Purpose

On 2026-11-13 the user ruled a recording-storage expansion onto the platform leg: Enterprise customers get included storage; any paying tenant can buy an add-on to expand later, at any time; units are cumulative (GB at rest, never per-month); the first month at a tier carries whatever overage policy product rules for it, thereafter hard refusal at cap; every figure is product's. Nothing binding exists yet for that surface — `recording_gb` is an unbuilt meter row (ADR-012 `:107`), the gate-registry carriers are decided but unbuilt (ADR-012a), and the tenant-admin toggle (ADR-041a) surfaces presence only. This ADR pins the platform-leg contract for the included envelope and the add-on class — purchase path, ceiling/overage direction, mask-only audit posture — and decides **no number, tier, price, meter constant, eligibility rubric or refund semantic**; those are product's (Deferred, D-A…D-F).

The user's direction (2026-11-13 conversation, verbatim substance, recorded in TKT-363):

> "Enterprise customers get free storage say 10GB + can buy add-on to expand later" — the figures are **examples, never a ruling**; not indicative; every figure is user/product's to rule.
>
> cumulative storage pool (not per month) · "auto-overage on first month then hard-refuse at cap succeeding" · "adopt" (a lettered sibling of ADR-012) · the add-on is **available to purchase anytime** — not gated on invite acceptance or any precondition beyond paying status · "product decision" — all numbers are product's lane

Nothing below re-derives those words beyond them. Anything not ruled by them is an explicit **Deferred** row with owner + trigger, never a decision smuggled in.

## Audience

- **architect:** owns this ADR — the scope fence (D1), the Enterprise inclusion pin (D2), the add-on class pin (D3), the ceiling/overage direction (D4), the mask-only/audit discipline (D5) and the fence restated (D6); author.
- **security:** **reviewer.** Owns the trust model — fail-closed semantics at the ceiling (D4), the no-default-allow / no-last-known-good-ceiling discipline (D5), the mask-only audit pairs (D3, D5), and the negative test surface (see Enforcement surfaces).
- **backend-lead:** **reviewer.** Owns buildability — whether the named seams are real at HEAD (they are not, and every row here says so), whether the add-on purchase path is expressible over the ADR-041 carrier (it is not, at HEAD — see D3 and Deferred D-G), and whether the Enforcement surfaces table is an admission view rather than a wish list.
- **backend-dev:** implementer of the build lanes this ADR unblocks — the `public.entitlement_catalog` add-on row(s) (ADR-012a D10/D12), the ceiling check at the recording ingest seam, the `TenantStorageAddonPurchased`/`TenantStorageAddonPurchasedFailed` action strings (constants at emit sites; no migration owed, per the ADR-012a D8/D-9 pattern). **Not dispatched by this ADR; implementation follows user acceptance.**
- **database-lead:** owns the migration chain for the add-on catalog row (Go-first: Bun model → `PublicModels()` registration → diff-generated SQL → same commit; `migrate` has no `diff` subcommand at HEAD — the obligation lands with the build, carried by ADR-012a Deferred D-6).
- **backend-qa:** owns the refuse-paths suite — every fail-closed rule in D2/D3/D4/D5 states a refusal, and a refusal with no test is an aspiration.
- **product:** owns Deferred D-A…D-F — every figure, unit semantic, tier, eligibility rubric and refund semantic. **Not dispatched on this ticket.**
- **frontend-lead:** owns nothing here. No browser surface renders this ADR; the tenant-admin toggle (ADR-041a D4) is ADR-041a's lane and stays its own.
- **project-manager:** owns the ADR index row for this file on promotion; the user owns acceptance.
- **devops-qa:** the doc-integrity gate stays read-only; no ADR is edited by it.

## Context

Facts only; every claim below was re-measured at HEAD (2026-11-13) or is cited to a record that was.

**ADR-012 (`accepted` at HEAD, `ADR-012-premium-feature-gating.md:3`) already binds the ownership axes — cited, not re-derived.** Platform owns the platform catalog (ADR-012 D1 `:64-69`); both legs fail-closed (`:71-79`); mask-only reads (`:81-83`); D7 inventory, extensible only by amendment (`:93-141`; D7.5 `:137`); D8 `PlanCatalogLock` (`:139-141`) — `middleware.enrolled_keyset ≡ catalog.keyset`, platform catalog rows keyset, mismatch ⇒ REJECT; the platform-side recording **capabilities** and the `recording_gb` envelope meter are platform-catalog artifacts (`:49`, Context pin 5) — the recording-tier decision stays in ADR-026 (`ADR-026:146`, Option A only at v1). **The `recording_gb` D7.1 meter row is at `:107`, marked not built at HEAD** (`:107`; Enforcement-surfaces row `:153`). Note on the cited anchor: TKT-363's Background and this dispatch cite that row as `ADR-012:113`; re-measured at HEAD, `:113` is the `priority_support` row and `recording_gb` is at `:107` — `:107` is cited throughout this file, and TKT-363's stale anchor is reported to its owner, not repaired here (never edit another lane's ticket).

**ADR-012a (`reviewed` at HEAD, `ADR-012a-plan-registry-and-subscription-mechanics.md:5`) pins the registry shape and the granting path — cited, not re-derived.**

- **D6 (`:98-104`)** — `patchTenant(slug, { plan })` is the **single granting surface**: an ADR-041 journey operation admitting **only on the confirmation of the `TKT-316h` subscription attach/swap seam** (`:100`); nothing else grants or revokes — not checkout, not webhook, not operator script, not activation hook (`:101`); Stripe consulted only at that seam (`:94`); an undecidable/mismatched/absent state ⇒ `TenantPlanConfirmedFailed` (`:103`). `TKT-316h` dispatch is a **named dependency** of the granting path. At HEAD `patchTenant` carries **`optional string plan = 7` and nothing else** (`proto/csprng/tenant/v1/tenant.proto:207-215` — cited from ADR-012a `:94,:103`).
- **D8 (`:112-119`)** — audit action strings `TenantPlanConfirmed`/`TenantPlanConfirmedFailed` are named for implementation to inherit; they are **not registered at HEAD**; actions register as Go constants at emit sites (no migration owed — `platform_audit_log.action` is `TEXT NOT NULL` with no CHECK, `000019_platform_audit_log.up.sql:26`); mask-only payload `(tenant_id, plan_key-or-`unresolved`, verdict)` (`:117`); refuse-without-row forbidden (`:118`); the ADR-012 D6 carrier is `platform_logger.go` → `public.platform_audit_log` (`:115`).
- **D10 (`:127-141`)** — Carrier A `public.entitlement_catalog`: platform-owned, never tenant-scoped, RLS N/A; one row per D7.1 platform inventory row; columns value-free — `key TEXT PRIMARY KEY` (the D7 key verbatim), `layer` CHECK `IN ('platform','tenant')`, `seam`, `failure`, `meter` — **no price/currency/cadence/plan-pointer/SKU/tenant column** (`:129-136`); creation **only by migration**, Go-first, idempotent seed (D12 `:151-157`), never a runtime mint (`:156-157`); `PlanCatalogLock` coverage owed by the build (D11 `:143-150`; ADR-012a D-6); `lock_red` semantics in D13 (`:159-165`) — missing row on read ⇒ refuse; the registry is **not a granting path** (`:140`). Nothing at HEAD creates either carrier.
- **D9 (`:121-125`)** — paying-only reaffirmed verbatim; saleable or not, never free-but-listed.
- **Deferred D-6 (`:236`)** — owns all build obligations for the carriers/seeds/lock-test; **D-3 (`:233`)** — per-plan entitlement **inclusion matrix** (which `plan_key` buys which D7 keys) is **product's ruling**; the binding shape (each plan row binds an entitlement keyset) is D4 (`:83-85`); the matrix itself is never decided by any agent. The dispatch brief's phrase "ADR-012a's D3 inclusion matrix" resolves to **D4's binding shape + Deferred D-3** — ADR-012a D3 (`:77`) is plan-row creation/retirement, not the matrix. Recorded here as an explicit naming resolution, not silently decided.

**ADR-041 (`accepted`, `:5`) carries the carrier mechanics — cited, not re-derived.** The journey operation allowlist (D4, `:73`), the billing step binding `patchTenant(slug, { plan })` (D9 step map, `/tenant-onboard/billing` row, `:139`), fail-closed failure behavior (D6, `:101-107`), mask-only integration rows (D10, `:157`) and the dual webhook lanes (D11, `:173`) — none widens, and this ADR adds no operation to the allowlist; D-G below names the carrier question as owed, not answered.

**ADR-041a (`proposed`, `:5`) pins the tenant-admin journey surface for the recording-storage add-on toggle (its D4, `:99-110`) and names the SKU row as its D-B (ADR-012 amendment lane, owner product/user + security, `:213`).** This ADR is the economics seat ADR-041a's D4 points at: it pins the platform-leg entitlement class and the purchase/ceiling contract, never the toggle's rendering. ADR-041a is not accepted; nothing here depends on its text beyond citation.

**ADR-029 (`accepted`) binds the money boundary.** D1 (`:166`) — two MoR legs; the platform is MoR on the B2B SaaS leg only; the add-on is a B2B subscription sale to the tenant with the platform as MoR. I1 (`:174`) — the platform revenue ledger is B2B-only; a C-side charge in it is an I1 event that **errors rather than warns**. I2 (`:182`) — no fee crosses an MoR boundary. The add-on is sold to the tenant; the tenant never on-sells platform entitlements to its consumers through this class.

**Two-MoR custody boundary for the inclusion grant itself.** The Enterprise included envelope is an entitlement fact, not a charge fact (ADR-012 rejected-Alternatives row, 2026-11-12: a charge fact is not an entitlement fact; ADR-029 I1). It rides the plan granting path — nothing else.

**HEAD state of the whole surface — measured, not assumed.** No entitlement middleware, no plan-check seam, no catalog, no `PlanCatalogLock` test, no envelope meter, no add-on code anywhere in `apps/core`, `apps/gateway`, `apps/signal`, `apps/ops` or `apps/web` (grep clean 2026-11-13 over `entitlement_catalog|recording_storage_addon|storage_addon|recording_gb`; consistent with ADR-012 Context pin 13 and ADR-012a's re-measurements). No migration creates any plan/catalog/entitlement table. The `tenants.plan` column remains an unconstrained `TEXT` (`000001_init.up.sql:34`; `apps/core/internal/models/public.go:66`). **Every surface named below is contract-at-ADR-altitude; none exists at HEAD, and no row below may be read as present.**

**Appeal access is never gated (TKT-247 break-glass/appeal; ADR-012 Context pin 14).** No entitlement row in this ADR, in ADR-012's D7 inventory, or in the add-on catalog class may name the appeal path as a gate point.

## Decision

Fresh numbers `D1…D6`. ADR-012's and ADR-012a's numbers are never reused or renumbered; nothing in either file is superseded, edited or widened.

**D1 — Scope fence: the platform leg only, and only this surface.**

This ADR pins **only** the two coupled elements of the user's 2026-11-13 ruling on the platform leg:

1. the **Enterprise included-envelope entitlement** (D2), and
2. the **add-on SKU class** (D3) with its purchase path, ceiling/overage direction and audit posture (D4, D5).

No Stripe object is pinned beyond the one format fact D3 carries (a Price's `metadata` linkage discipline). **No price, currency, tier name, tier count, GB figure, envelope constant, meter constant, reset period, window length, plan-matrix entry, refund/pro-rata semantic, tier-locking rule or boolean (AND/OR) eligibility composition is decided anywhere in this file** — every one of those is a Deferred row with product as owner (D-A…D-F) or out of scope entirely. ADR-012 is untouched; ADR-012a is untouched; ADR-041 is untouched; ADR-029, ADR-008a, ADR-026, ADR-043 and ADR-041a are cited, never edited. Nothing here creates a table, a row, a migration, a key, a constant, a column or a code path — those land with the build lanes under their own gates.

**D2 — Enterprise inclusion: the included envelope EXISTS, plan-conditioned to Enterprise; its amount is Deferred.**

- An **included recording-storage envelope entitlement class exists** on the platform leg, **plan-conditioned to the Enterprise plan key only** — bound via the ADR-012a inclusion-matrix lane (D4's binding shape at `ADR-012a:83-85`; the matrix itself is product's — ADR-012a Deferred **D-3**, `ADR-012a:233`). This ADR pins **only that the class exists as plan-conditioned** and that it binds nothing else: no tier, no count, no constant, no other plan key — including the worked example shape ("a few GB included for Enterprise") remains unruled here and everywhere in this corpus until product rules it.
- **The included amount is Deferred D-B (owner: product; trigger: user/product ruling).** No value appears in this file, and no example value may be read as indicative.
- Granting of the included envelope rides the Enterprise plan's own granting event — the `patchTenant(slug, { plan })` confirm/change of ADR-012a D6 (`:98-104`). There is no separate purchase, activation or checkout for the inclusion; the inclusion is a property of the confirmed Enterprise plan row's binding keyset, not a transaction.
- The inclusion is **value-free end-to-end**: no catalog cell carries an amount (ADR-012a D10 Carrier A value-free column set, `ADR-012a:129-136`); the envelope constant, wherever it is eventually bound, is product's ruling recorded in D-B, never a hardcode in code.
- Any unreadable, absent, ambiguous or off-catalog state at the seam — including an Enterprise record whose included-envelope cell is absent — **refuses**; there is no inherited envelope, no default, no "reasonable" fallback (ADR-012a D7 `:108-110`; fail-closed, ADR-012 D2/D3).
- The inclusion is additive with, and never substitutes for, a purchased expansion (D3): an Enterprise tenant that has consumed its included envelope **and** any owned expansion is hard-refused per D4 until an add-on is purchased through the D3 path. The inclusion does not cap, and is not capped by, the add-on class.
- PlanCatalogLock coverage: any catalog key carrying this class rides ADR-012 D8's lock (`ADR-012:139-141`) — an unenforced inclusion key or an unenforced inclusion check = REJECT.

**D3 — Add-on class: a platform-catalog entitlement class, purchasable by any paying tenant at any time through the D6-class confirm/change path.**

- **Platform-leg entitlement class on the platform catalog.** The add-on is a row class in `public.entitlement_catalog` (ADR-012a D10 Carrier A, `ADR-012a:127-141`): `key TEXT PRIMARY KEY` keyed for the add-on class (worked example key `recording_storage_addon` — **illustrative, not a pin**; the literal key is the build lane's, entered by migration under ADR-012a D12's idempotent-seed rule, `ADR-012a:151-157`), with `layer = 'platform'`; **never tenant-scoped**; RLS N/A by the platform-lane posture; columns value-free — **no price, currency, amount, cadence, SKU pointer, inclusion-matrix cell, plan-pointer or tenant column exists** (ADR-012a D10, reaffirmed). Creation by migration only; never a runtime mint, never an activation hook, never an admin action at runtime (ADR-012a D12). This lettered sibling is the ADR-012 **D7.5** amendment route the add-on key takes to join the platform inventory (new gate = new inventory row + same fail-closed class + `PlanCatalogLock` coverage; `ADR-012:137`).
- **Any paying tenant, any tier, any time.** Purchase requires an existing paying plan — paying-only stands (ADR-012 pin 8, `ADR-012:52`; ADR-012a D9, `:121-125`) — and no other precondition. It is **not gated on invite acceptance**, onboarding completion, Enterprise status, or any tier; Tier composition is product's (Deferred D-C), eligibility for the purchase itself is not. A non-paying tenant does not purchase; that is the whole eligibility rule this ADR pins.
- **Purchase path = `patchTenant(slug, { plan })`-class confirm/change, per ADR-012a D6 — never a checkout, never freeform, never a one-off REST call, never a webhook.** The add-on purchase rides the ADR-041 carrier and the ADR-012a D6 granting semantics: an operation on the ADR-041 allowlist class whose confirm admits **only on the `TKT-316h` attach/swap seam's confirmation** (ADR-012a D6 `:98-104`, a named dependency of the granting path). Stripe is the charge site only; the Stripe `Checkout`-class redirect flow is rejected for this class (see Alternatives rejected) — a grant without the seam's confirmation is exactly the unfail-closable shape D6 forbids. **Carrier expressibility gap, recorded honestly:** at HEAD `patchTenant` carries `optional string plan = 7` only (`proto/csprng/tenant/v1/tenant.proto:207-215`), and an add-on cell is **not expressible over it today**. How the carrier carries the add-on — a sibling add-on cell on the same operation (widening the proto + ops validators, by amendment, with version discipline), or a sibling operation of the same allowlist class riding the same D6 confirmation semantics — is **not decidable here** and is pinned as **Deferred D-G** (owner backend-lead + backend-dev; trigger: dispatch of the add-on purchase build). Nothing in this D3 is read as deciding the widening; what is pinned, now and binding, is the **class**: same carrier family, same allowlist discipline, same seam confirmation, same granting event — never a second granting surface.
- **Granting rides the same D6 event; nothing else grants.** The add-on is granted iff the D6-class confirm/change admits (the attach/swap seam confirms the Stripe object whose `metadata` carries the add-on's class linkage; see next bullet). Subscription events remain corroborating telemetry with alert-only divergence handling (ADR-012a D6, `:102`); no fact about the purchase revokes, grants, or resizes an entitlement anywhere but this path.
- **Stripe `Price` objects carry the add-on linkage in `metadata`; the catalog never carries an amount.** The add-on's Stripe `Price` carries the class linkage alongside the `metadata.plan_key` mechanism ADR-012a D5 pins (`ADR-012a:90-96`) — an add-on descriptor keyed for this class, binding Price ↔ catalog row; the catalog asserts presence and identity only. **No amount, currency, interval or cadence exists in any catalog cell, ever** (ADR-012a D10/D5, reaffirmed). A Price disappearing/archiving fails the next confirm closed (ADR-012a D5, `:95`) and touches nothing already granted.
- **`PlanCatalogLock` covers the class.** `middleware.enrolled_keyset ≡ catalog.keyset` over the same carrier class — platform catalog rows keyset (`ADR-012:139-141`); mismatch ⇒ REJECT the deploy, no artifact carries a split. Coverage is owed by the build (ADR-012a D-6/D-11), not claimed present at HEAD.
- **Audit pair — `TenantStorageAddonPurchased` / `TenantStorageAddonPurchasedFailed`.** Named here for the implementation to inherit (the ADR-012a D8/D-9 pattern, `ADR-012a:114`): not registered at HEAD; registration lands as Go constants at the emit sites of the confirm seam; **no migration is owed** (`platform_audit_log.action` is `TEXT NOT NULL` with no CHECK, `000019_platform_audit_log.up.sql:26`). Payload is **mask-only**: `(tenant_id, key-or-unresolved, verdict)` plus request/trace identity — `unresolved` when the refusal occurs before a key is known — never a GB count, a byte figure, a price, an amount, a Price id, a subscription id, a name or an email, and never a key listing (ADR-012a D13 `:161-164`; the mask-only discipline, ADR-012 D4 `:81-83`). Rows are written on **every** path — allow and refuse — before any response is returned; **a refusal with no audit row is indistinguishable from a bug** (ADR-012 D6, `:89-91`; ADR-012a D8, `:118`). The **tenant leg never writes this row**; no tenant-scoped code path writes the platform catalog row either.
- **Activation and deactivation** of the add-on (enable at purchase; operator/tenant-initiated deactivation semantics) **write the same pair** and carry no special case; the deactivation path never deletes a catalog row (retirement only per ADR-012a D3's lifecycle rule).

**D4 — Ceiling/overage policy: fail-closed at cap; first-month overage is observed from Stripe only; after month 1, hard refuse.**

- **Steady state is fail-closed refusal at cap.** Consumption beyond **included envelope + owned expansion** ⇒ the **next** request on the recording seam is **hard-refused with notice** — blocked, alerted, with a renegotiation/expansion path surfaced — on **every** mode, every path, every time. Never a silent degrade, never warn-then-allow, never "allow now, block later", never a cached ceiling, never a "last known good" read (ADR-012 D3 `:77-79`; ADR-012a D7 `:109`).
- **The first month at a tier carries whatever overage policy product RULES for that tier** (user ruling, 2026-11-13: "auto-overage on first month then hard-refuse at cap succeeding"). The overage — if any — is **observed from Stripe only**: a Stripe-side overage `Price`/descriptor on the relevant Subscription is the entire observation surface. It is **never computed platform-side**, never estimated, never extrapolated, never synthesised from meter bytes; and it is **never invoiced platform-side** — overage billing mechanics and eligibility are Stripe's lane and product's ruling (Deferred D-D); the platform is not a charge authority for overage any more than it is for the add-on.
- **After month 1 at a tier: hard refuse at cap** until the tenant purchases expansion through the D3 path. There is no drift, no grace window, no soft landing encoded anywhere in this file.
- **Which tiers gain a first-month exception, the eligibility rubric, the mechanics and the window length are Deferred D-D (owner: product; trigger: user/product ruling).** This ADR decides **no eligibility**, for any tier, by omission or otherwise — the rubric is not implicit anywhere below.
- **Refusal notice is mask-only** — presence/class of the condition, never a GB count, never a meter reading, never a price, never a plan internal; **an audit row is written on every refuse** (the ADR-012 D6 refusal obligation; tuple `(tenant_id, feature, verdict)`, ADR-012 D4 `:81-83`).

**D5 — Mask-only and audit: IDs and versions only, everywhere on this surface.**

- Every purchase, activation, deactivation, dispute or refuse writes an audit row carrying **identifiers, hashes and versions only** — request/trace identity, the D3 pair on purchase paths, the ADR-012 D6 refusal tuple on ceiling refusals. **Never** bytes, GB figures, amounts, currencies, names, org names, slugs, emails, provider or consumer identifiers, Price ids, subscription ids or key listings — nothing enumerable, nothing numeric, nothing custody-adjacent.
- **Dispute transitions** (billing-dispute states on the purchase) audit identically: IDs/versions/verdict only. The **semantics** of a dispute — evidence, window, resolution classes — are Deferred D-E and are **not** pinned here; the audit obligation is pinned regardless.
- **Refusal at ceiling renders mask-only** (D4); a refusal renders as presence-of-condition only, never with figures.
- **No default-allow, ever. No "last known good" ceiling read, ever.** An unreadable, absent or ambiguous inclusion cell, expansion row, meter read or catalog state at the seam **refuses** — full stop; the fail-closed direction is the only permitted direction (ADR-012a D7 `:108-110`).

**D6 — Scope fence, restated and binding.**

- **Nothing else is pinned.** No prices, currencies, tiers, tier-locking rules, window lengths, plan-matrix entries, cross-product selections, boolean (AND/OR) eligibility compositions, refund or pro-rata semantics, or retro-price claims on downgrades/removals mid-tier or mid-cycle — each is Deferred (D-A…D-F), out of scope, or (in the refund/downgrade case) **Deferred D-E**.
- **No gate on Enterprise's purchase.** An Enterprise tenant may purchase, activate and deactivate the add-on at any time under the D3 rule — inclusion never gates expansion, expansion never gates inclusion, and neither is conditioned on invite acceptance or any onboarding state.
- **The appeal path is never gated** (TKT-247; ADR-012 Context pin 14); this ADR names no gate point that touches it.
- **This ADR widens nothing:** not the ADR-041 allowlist, not the ADR-012 inventory's existing rows, not ADR-012a's carriers or their column sets, not paying-only, not ADR-041a's toggle discipline. An add-on key joining the D7 inventory rides D7.5's route with this file as the amendment (D3).
- **Paying-only stands verbatim** (ADR-012 pin 8; ADR-012a D9): no free, trial, self-serve, comped or unpriced grant of the included envelope or the add-on exists or may be seeded; saleable or not — never free-but-listed.

## Alternatives rejected

| Candidate | Why rejected |
| --- | --- |
| Amend ADR-012 in place with the expansion rules | Rejected: ADR-012 is `accepted` (`ADR-012:3`); editing it forks its review record. Lettered sibling is the corpus form — accepted artifacts stay byte-frozen, the ruling lands here, the parent is cited only |
| Bulge ADR-012a (registry mechanics) with the add-on class | Rejected: the lanes are distinct — ADR-012a pins carrier/granting mechanics, this pins a domain capability with its own ceiling/overage/inclusion rules; folding them mixes two authorities and re-opens round-3-accepted text unnecessarily (ADR-012a `:127` fold discipline) |
| Record a Deferred-only entry without an ADR | Rejected: the rulings already fix the units (cumulative GB at rest), the ceiling direction (month-1 overage → hard refuse) and the purchase path class; a build dispatched without binding ceiling text fails open at exactly the point the spec is silent — the refusal class must exist before the gate does |
| Stripe Checkout (or a portal) as the add-on purchase path | Rejected 2026-11-13: the ruling pins the `patchTenant`-class confirm/change path (ADR-012a D6); a redirect-based grant performs no seam-confirmed admit — precisely the unfail-closable shape D6 forbids (`ADR-012a:100-101`); it would be a second granting surface by construction |
| Grant the add-on straight from a Stripe webhook (`customer.subscription.created`) | Rejected: a charge fact is not an entitlement fact (ADR-012 rejected-alternatives row, 2026-11-12; ADR-029 I1 `:174`); webhooks are corroborating telemetry with alert-only divergence (ADR-012a D6 `:102`); never a grant, never a revoke |
| Compute or invoice overage platform-side | Rejected 2026-11-13 (the ruling): overage is observed from Stripe only, never invoiced platform-side; a platform-side computation is a second money authority holding numbers it may not price — ADR-029 I1/I2 shape exactly |
| Units as GB-per-month / monthly quota reset | Rejected 2026-11-13 (the ruling): GB at rest, cumulative; a monthly reset is a different product with a different failure mode (breach restarts monthly, envelope meaning evaporates) and was not ruled |
| Gate the add-on purchase on Enterprise inclusion / invite acceptance / an onboarding milestone | Rejected 2026-11-13 (the ruling): purchasable anytime by any paying tenant, any tier; a precondition invents eligibility the ruling does not carry — the only eligibility is a paying plan |
| Pin the Enterprise included amount / add-on tier constants here | Rejected: figures are product's lane (user, 2026-11-13); every example was marked illustrative; a pinned figure here would be invented contract and die at review — Deferred D-B/D-C instead |
| Machine-readable `price_present`-style amount cell in `public.entitlement_catalog` for the add-on | Rejected: `public.entitlement_catalog` carries no price/amount/SKU column by pin (ADR-012a D10 value-free set); a second price truth anywhere off-Stripe reopens the drift class ADR-012 D8 exists to reject |
| Per-tenant add-on overrides (custom GB per tenant at platform config) | Rejected: no per-tenant overrides exist on this platform's catalog classes — the keyset is total and the lock asserts it (ADR-012a D4 `:87`); a negotiated expansion is a product-ruled tier or a new plan row, never a config delta |
| Track purchase/activation by widening `patchTenant` in-place, decided in this ADR | Rejected: the carrier expressibility gap is real (at HEAD `plan`-only); deciding the widening here invents journey-contract change without the ADR-041/ADR-012a amendment ruling that must carry it — pinned as Deferred D-G instead; the **class** is decided (D3), the mechanics are not |

## Consequences

### What becomes true

- The platform leg gains a **binding contract for the recording-storage expansion before any build dispatches**: included envelope (plan-conditioned, value-free) and add-on class (purchasable anytime by any paying tenant, one granting path, fail-closed ceiling).
- The granting surface stays **single**: Enterprise inclusion rides the plan grant; add-on purchase rides the D6-class confirm/change; nothing else grants either (D2, D3).
- The tenant leg gains no new surface: the toggle (ADR-041a D4) is presence-only; it never reads Stripe, never writes the catalog, never grants.
- `PlanCatalogLock` coverage is extended by this amendment's class join; the build inherits it (ADR-012a D-6).
- Every refuse/unaudited ambiguity the house discipline forbids on this surface is closed: the D3 pair and the D4/D5 tuples exist on paper now and are owed by the build on every path.

### What becomes harder — evidenced, not hedged

1. **The granting path still does not exist at HEAD.** Until ADR-012a D6's dependency (`TKT-316h` attach/swap seam) dispatches and the registry build lands (ADR-012a D-6), no add-on can be purchased and no inclusion can be resolved — the ADR is contract only. This is recorded, not papered over; the sequencing (012a accepted → registry build → enforcement build) is TKT-363's recorded risk.
2. **The carrier expressibility gap is real and load-bearing**: `patchTenant` cannot express an add-on today (Deferred D-G). Until product/build lanes resolve it by amendment, the add-on purchase is a pinned class with no reachable carrier — honestly unreachable at HEAD, by construction, and never by an invented one.
3. **The first-month overage is deliberately weakly specified** — only the direction is pinned (observed-from-Stripe; month 1 → product's ruled policy; thereafter hard refuse). Any reader needing the eligibility rubric or window length must wait for D-D; that is the ruling, not an omission.
4. **Ambiguity of `recording_storage_addon` key name** — D3's example key is not a binding name; the build lands the literal key and the lock covers it. A reader who needs the key before the build exists must wait.

### What breaks

- Nothing at HEAD changes, at all, until the user accepts this ADR and the paired tickets land under their gates. No code, migration, key, constant, seed, allowlist widening or plan-registry row is created by this file.
- Any build that ships the add-on with the ceiling unenforced — admitting past included+owned expansion — violates D4 on the day it exists; the refusal and its audit row are the contract, not a polish item.
- Any read of "overage expected this month" computed platform-side violates D4 the moment it lands; observation from Stripe is the only permitted source.
- The toggle surfaces (ADR-041a) must not render GB counts or free/used figures — any such render on either surface after this ADR is a defect of the ADR-041a build, catchable at its review.

### Enforcement surfaces (none present at HEAD; each row named honestly)

| Seam → check | Failure direction | Audit / measurement hook | HEAD state · owner · trigger |
| --- | --- | --- | --- |
| Recording ingest seam → cumulative consumption vs included+owned expansion (meter rides the ADR-012 D7.1 `recording_gb` seam, `ADR-012:107`) | hard refuse over ceiling + mask-only notice | ADR-012 D6 refusal row + meter attribution row | **not built**; owner backend-dev; trigger: entitlement-enforcement build (ADR-012 D-22) + registry build (ADR-012a D-6) |
| `patchTenant`-class confirm/change → add-on admit (D3; confirmation at the `TKT-316h` attach/swap seam, ADR-012a D6) | refuse confirm; tenant record unwritten | `TenantStorageAddonPurchasedFailed` | **not built** (carrier cannot express the add-on; Deferred D-G); owner backend-dev; trigger: add-on purchase build dispatch |
| `public.entitlement_catalog` row class `recording_*`-addon (Carrier A; `layer='platform'`) | n/a (creation path) | migration row; idempotence assertion | **does not exist**; owner database-lead + backend-dev; trigger: registry build (ADR-012a D-6) |
| `TenantStorageAddonPurchased`/`TenantStorageAddonPurchasedFailed` action constants at emit sites | refusal never unaudited | `public.platform_audit_log` | **not registered**; owner backend-dev; trigger: add-on purchase build dispatch (no migration owed — `platform_audit_log.action` is `TEXT NOT NULL`, no CHECK) |
| `PlanCatalogLock` coverage of the add-on key (ADR-012 D8; ADR-012a D11) | REJECT on mismatch | lock run; refuse-paths suite | **not built**; owner backend-dev + backend-qa; trigger: registry build dispatch |
| Refusal-at-ceiling refuse-path negative tests (every rule in D2/D3/D4/D5 states a refusal) | the refusal classes each refuse | refuse-paths suite | **not built**; owner backend-qa; trigger: add-on purchase build / enforcement dispatch |
| Appeal path (`TKT-247`) | **never gated** | appeal's own audit rows | unaffected by this ADR; invariant recorded, not implemented here |

## Deferred

Every row carries owner + what-it-blocks + trigger. **No item is decided by omission.**

| # | Item | Owner | What it blocks | Trigger to revisit |
| --- | --- | --- | --- | --- |
| D-A | **Record-storage unit-of-account** — the unit is ruled as **cumulative GB at rest** (never per-month, 2026-11-13); what remains open is the measurement semantics: instantaneous possession vs high-water mark vs period average, and the boundary/reset handling at period edges | **product** | any meter constant, envelope constant or billing reconciliation on this surface | user/product ruling recorded against this file (or a superseding ADR) |
| D-B | **Enterprise included-envelope amount** — the included storage figure for the Enterprise plan key, in the D-A unit | **product** | the D2 grant producing a real constant at any seam; the Enterprise inclusion being anything more than a class | product's ruling (R-number lane); recorded against this file |
| D-C | **Add-on shape/tiers** — the add-on's unit increment(s), tier composition, and the closed vocabulary of expansion classes product rules for sale | **product** | the add-on being saleable at all; the D3 class gaining its real row shape in the catalog | product's ruling (R-number lane) |
| D-D | **First-month overage eligibility rubric + mechanics** — which tiers carry a first-month exception, the observed-from-Stripe mechanics (overage `Price`/descriptor shape), the window length, and the transition at month end | **product** | D4's month-1 clause being anything more than direction; any Stripe-side overage object being minted | user/product ruling recorded against this file |
| D-E | **Downgrade/refund semantics mid/adjusted-cycle** — what happens to a partly-consumed included/owned envelope on removal, downgrade, or a dispute resolved against the tenant; any retroactive price/claim handling (none is licensed by this ADR either way) | **product** | any deactivation of the add-on or plan change touching this surface; every dispute-class path on the purchase | product's ruling (R-number lane) |
| D-F | **Retention/erasure for purchases** — how purchase audit artefacts, refusal rows and version history are retained and erased, including interaction with erasure requests | **product/legal** (ADR-043 D-2 lane, `ADR-043-minor-safeguarding-mode.md:298`) | any retention claim on this axis's audit trail; erasure-request handling touching purchase rows | the ADR-043 D-2 ruling |
| D-G | **Add-on purchase carrier expressibility** — at HEAD `patchTenant` carries `optional string plan = 7` only; the carrier shape for the D3-class purchase (sibling add-on cell on the same operation by amendment with version discipline, or a sibling operation of the same ADR-041 allowlist class riding the same D6 confirmation semantics) | **backend-lead + backend-dev** | the add-on purchase being reachable at all; `TKT-316h`-class attach/swap coverage of the class; every Enforcement row that needs a seam | dispatch of the add-on purchase build (after this ADR's acceptance), entered by amendment to ADR-012a/ADR-041 as owed — never by build-time invention |

## References

- [ADR-012 — Premium feature gating](ADR-012-premium-feature-gating.md) — `Status: accepted` (`:3`). Cited: D1 `:64-69`; D2 `:71-75`; D3 `:77-79`; D4 `:81-83`; D6 `:89-91`; D7.1 `:99-116` (`recording_gb` `:107` — **the row TKT-363/the dispatch cite at `:113`; `:113` is `priority_support`; `:107` cited here**); D7.5 `:137`; D8 `:139-141`; D-8 `:215`; D-22 `:229`; Context pin 5 `:49`; pin 8 `:52`; pin 13 `:57`; pin 14 `:58`. **Never edited by this file.**
- [ADR-012a — Plan registry and subscription-to-entitlement mechanics](ADR-012a-plan-registry-and-subscription-mechanics.md) — `Status: reviewed` (`:5`). Cited: D4 `:83-85`; D5 `:90-96`; D6 `:98-104`; D7 `:106-110`; D8 `:112-119`; D9 `:121-125`; D10 `:127-141`; D11 `:143-150`; D12 `:151-157`; D13 `:159-165`; Deferred D-3 `:233`; D-6 `:236`. **Never edited by this file.** Not yet accepted — acceptance sequencing recorded in TKT-363 (risks) and here: this ADR's acceptance does not imply ADR-012a's.
- [ADR-041 — Tenant admin journey transport](ADR-041-tenant-admin-journey-transport.md) — `accepted` (`:5`); allowlist D4 `:73-89`; billing step / `patchTenant` binding D9 `:139`; fail-closed failure behaviour D6 `:101-107`; integration lanes D10 `:157`, D11 `:173`. **Never edited by this file.**
- [ADR-041a — Tenant configuration settings](ADR-041a-tenant-configuration-settings.md) — `proposed` (`:5`); the tenant-admin recording-storage toggle (its D4, `:99-110`); its Deferred D-B names this ADR's lane (`:213`). **Cited, never edited.** Not accepted; independent of this file's content.
- [ADR-029 — Settlement merchant of record](ADR-029-settlement-merchant-of-record.md) — `accepted`. D1 `:166`; I1 `:174`; I2 `:182`.
- [ADR-008a — Connect adoption (tenant marketplace)](ADR-008a-connect-adoption-tenant-marketplace.md) — `accepted`. D1 `:54-56` (tenant-owned custody); D2 `:58-62` (the platform is never a conduit); D7 scope fence `:84-86`.
- [ADR-026 — Recording key hierarchy](ADR-026-recording-key-hierarchy.md) — the recording-tier boundary is not this ADR's; `:146` (Option A v1 only).
- [ADR-043 — Minor safeguarding mode](ADR-043-minor-safeguarding-mode.md) — `reviewed`; D-2 `:298` owns the retention/erasure lane D-F points at.
- `proto/csprng/tenant/v1/tenant.proto:207-215` — `PatchTenantRequest{ optional string plan = 7 }`, the HEAD carrier fact D3 and Deferred D-G rest on.
- `apps/core/migrations/000019_platform_audit_log.up.sql:22,:26,:48` — the D3/D5 audit carrier: `platform_audit_log` (`:22`), `action TEXT NOT NULL` with no CHECK (`:26`), the outbox insert (`:48`).
- `docs/architecture/monetization.md:95` — Enterprise prose, recorded prose only; no number is licensed from it.
- `docs/tickets/TKT-363-recording-storage-expansion-adr.md` — this ADR's linked ticket; Status `open`.
- `docs/tickets/TKT-316h-saas-connect-subscriptions.md` — the attach/swap seam D3 depends on; `docs/tickets/TKT-247-recording-appeal-break-glass.md` — appeal never gated.
- `docs/adr/README.md` — the review rubric, the lettered-sibling form, and the acceptance-is-the-user's-alone rule.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade.

One row per criterion the reviewer graded. **A bare letter with no finding is not a grade** — the third column is the evidence that sets it, and the reviewer audits its own grade.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | — | NOT YET GRADED — both halves owe full re-reads |
| B — Goal | — | NOT YET GRADED |
| C — Substance | — | NOT YET GRADED |
| D — Alternatives | — | NOT YET GRADED |
| E — Deferred | — | NOT YET GRADED |
| F — Exposure | — | NOT YET GRADED |

**Halves and the overall grade:** none graded — `security` and `backend-lead` both owe full re-reads; house floor `B−`; acceptance is the user's alone.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| --- | --- | --- | --- |
| 2026-11-13 | — | **NOT YET REVIEWED — both halves owe full re-reads (security + backend-lead), house floor `B−`** | No verdict exists. The author may not review its own ADR. Acceptance is the user's alone. |

Append one row per review round. `Status: reviewed` requires ACCEPT rows; `Status: accepted` is the user's act and nothing else.

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | **CUT — lettered sibling `ADR-012b` of accepted ADR-012; pins the recording-storage expansion on the platform leg (D1–D6): Enterprise-included envelope (plan-conditioned, value-free, amount Deferred) + the add-on class purchasable anytime by any paying tenant via the `patchTenant`-class confirm/change path; cumulative GB at rest; month-1 overage (observed-from-Stripe only) then hard refuse; all numbers product's. `Status` = `proposed`; acceptance is the user's alone.** | User rulings 2026-11-13 (TKT-363 Background, verbatim substance): cumulative pool not per-month; "auto-overage on first month then hard-refuse at cap succeeding"; "adopt" (lettered sibling); add-on purchasable anytime — not gated on invite acceptance; Enterprise included + expandable by add-on; every figure illustrative, never a value; all numbers deferred to product ("product decision"). Lettered sibling preserves the accepted artifacts' blast radius (ADR-012 byte-frozen `accepted`; ADR-012a `reviewed` under its own loop). The D3 class is a platform-catalog key joining the inventory via this file's D7.5 route; the granting path stays singled on the ADR-012a D6 event; the fail-closed ceiling and mask-only/audit disciplines are inherited, not reinvented | In-place amendment of ADR-012 (rejected: accepted artifact; lettered form is the corpus rule); bulge into ADR-012a (rejected: two authorities, one text — registry mechanics vs domain capability; see Alternatives rejected); a Deferred-only note with no ADR (rejected: ceiling class must be binding before dispatch — a build against silence fails open exactly where the contract is missing); deciding the D-G carrier widening here (rejected: journey-contract change without its amendment ruling — class pinned, mechanics deferred); pinning any figure (rejected: product's lane; every figure in the ruling was illustrative) |
| 2026-11-13 | **Anchor resolutions recorded — two citations in the dispatch brief do not resolve as written; re-measured anchors cited instead; nothing silently re-derived** | (1) The brief/TKT-363 cite the `recording_gb` D7.1 row as `ADR-012:113`; re-measured at HEAD, `:113` is the `priority_support` row — `recording_gb` is at **`:107`**, cited throughout (and TKT-363's stale anchor is reported to its owner, not edited — never another lane's ticket). (2) The brief's "ADR-012a's D3 inclusion matrix" does not name a matrix: ADR-012a D3 (`:77`) is plan-row creation/retirement; the plan↔keyset inclusion binding is D4 (`:83-85`) and the matrix itself is **Deferred D-3 (product)** (`:233`) — resolved as "D4 binding shape + Deferred D-3", recorded here and in Context, not silently decided | Treating `:113` as correct (rejected: a reader resolving the cite lands on `priority_support`; the envelope pin would point at the wrong row); treating "D3 inclusion matrix" as ADR-012a D3 (rejected: re-derives a mechanics rule as a matrix and misroutes the plan↔keyset binding); repairing TKT-363's anchor from this lane (rejected: not this lane's ticket to edit) |
