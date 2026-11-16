<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-012g: SaaS add-ons ride the SaaS catalogue — `public.plans` gains `type ∈ {plan, addon}`, the closed SaaS add-on enum, and the four paying-only plan keys stay byte-frozen

- **Status:** draft (in authoring loop; `reviewed` → `accepted` owed by the user alone)
- **Tags:** backend, security, database
- **Created:** 2026-11-17
- **Parent artifacts (cited, never edited):** [ADR-012](./ADR-012-premium-feature-gating.md) (`accepted`), [ADR-012a-plan-registry-and-subscription-mechanics](./ADR-012a-plan-registry-and-subscription-mechanics.md) (`accepted`), [ADR-012b-recording-storage-expansion](./ADR-012b-recording-storage-expansion.md) (`accepted` — its D3 pins the add-on class as *"a platform-catalog key joining the inventory via this file's D7.5 route"*; its Deferred D-G — the purchase-path carrier — is **not** this ADR's to decide), [ADR-012c-payment-method-eligibility](./ADR-012c-payment-method-eligibility.md) (`accepted`), [ADR-012d-platform-stripe-catalog-provisioning](./ADR-012d-platform-stripe-catalog-provisioning.md) (`accepted` — the deploy-time one-shot provisioner this ADR extends), [ADR-012e-enterprise-standard-cadence-artefacts](./ADR-012e-enterprise-standard-cadence-artefacts.md) (`accepted` — the closed-addition pattern this ADR rides), [ADR-041f-tenant-authored-market-catalogue](./ADR-041f-tenant-authored-market-catalogue.md) (`accepted` — **superseded in part by addition at its own Decision log, 2026-11-17**: the M-Carrier byte-freeze clause is re-ruled narrowly by this ADR; that re-ruling names the collision in words).
- **Deferred by owners:** every amount, floor, currency, cadence — **product's**, none pinned here and none to be invented at build.
- **Reviewers (per tags):** `security` (fail-closed / custody), `backend-lead` (buildable half), `database-lead` (registry/seed/migration half).
- **Owner of the fleeting carrier once accepted:** the ADR-012g build lane (cut on the user's word; not cut here).

## Purpose and audience

**Purpose:** decide — nothing more — that the platform's SaaS add-on class (ADR-012b) is carried in the existing platform SaaS catalogue carrier (`public.plans`) as rows of a new `type='addon'` class, discriminated from the paying-only plan class by a new `type` column, with the closed SaaS add-on enum enumerated in full and every value-free, presence-only, true-only-flip semantic inherited verbatim. This is the inventory side only; it changes no bytes of the four paying-only plan keys, and it decides nothing about the add-on *purchase path* (ADR-012b D3 — never decided here).

**Audience:** backend-dev (the ADR-012g build lane, when cut) · database-lead (registry/seed/migration half — the `type` column, the closed enum at the seams) · backend-lead (buildable half) · security (fail-closed half — mask-only render, no amount-class cell anywhere, true-only flip) · project-manager / the Supervisor (index and ticket linkage) · the user (acceptance — binding, undelegateable).

## Context

- **The add-on inventory has no carrier anywhere at HEAD.** `public.plans` carries exactly the four paying-only SaaS keys (`pro`, `scale`, `enterprise-monthly`, `enterprise-annual`; ADR-012e D1 closed enum; `apps/core/migrations/000050_plan_registry.up.sql:21-37`; binding model `apps/core/internal/models/plans_bun.go`). ADR-012b (`accepted` 2026-11-13) pins the recording-storage expansion and the platform add-on class — but explicitly Deferred its mechanics, and the inventory question was never given a carrier: no add-on SKU row exists in any table, seed, registry or manifest.
- **The candidate routes were enumerated** (in-session 2026-11-17, by the user): (A) a new shared `addon_template(topology)` table; (C) add-ons on their *respective* catalogues under a `type` discriminator (`public.plans` for SaaS, `public.market_template` for market) — **the user ruled (2) and (3) in-session today: SaaS add-ons take route C via this sibling ADR; the byte-freeze clause in ADR-041f's M-Carrier addendum is superseded in part, by addition, naming the collision in words.** Route D (market rows folded into `public.plans` under `topology` too) was considered and rejected by the user (2026-11-17 in-session, option (A)): predicate-discipline everywhere on the accepted monetisation lane, carrying the `pro` keyspace collision, in exchange for one table's operational tidiness.
- **ADR-041f's 2026-11-16 M-Carrier amendment is superseded in part (by addition, see its own Decision log row 2026-11-17):** the clause "`public.plans`, `public.plan_manifest` and the four paying-only keys remain byte-frozen" is re-ruled to permit exactly this ADR's class (`type ∈ {plan, addon}` + the closed SaaS add-on enum) and nothing wider; the four paying-only keys' bytes never move; nothing else widens anything.
- **`apps/web` remains frozen** in every ruling that touched this lane (not implicated here at all — this ADR lands zero UI).

## Goal

`public.plans` carries the platform's whole SaaS inventory — exactly two closed classes under one discriminator — with every existing invariant intact and every new rule fail-closed:

- the four paying-only plan keys are byte-frozen forever (identity, spellings, semantics);
- the SaaS add-on class is one closed enum (D2), value-free, `price_present=false` at birth, true-only flip at provision (ADR-012d D3 discipline);
- no amount, currency, cadence, interval, floor or tier cell ever rides the carrier — the value-free gate (`plans_valuefree_test.go`) widens rather than exempts;
- an add-on row exists nowhere until its contract exists (see D7) — the seed stays closed-pair `--topology=saas|market` (ADR-041f ruling) and the SaaS seed refuses `type='addon'` tuples until this ADR is accepted and its build lane lands;
- the health re-verifier's rule (`green only when every public.plans key with price_present=true is manifest-covered`) holds, unqualified, for both classes;
- nothing about the add-on *purchase path* (how a tenant is charged for/granted an add-on) is decided here — ADR-012b Deferred D-G owns that; this ADR is the inventory only.

## Decision

**D1 — `public.plans` gains `type TEXT NOT NULL DEFAULT 'plan'` with the closed class enum `{plan, addon}`, enforced at every seam (seed/insert refusal, Go model validation, the value-free gate widened to name the class cell), never at DDL `CHECK` (house discipline, 2026-11-16: no CHECK at DDL).**

**D2 — The closed SaaS add-on enum is exactly these keys (corpus-pinned spellings; never widened by a migration): `recording_storage_expansion` (ADR-012b D3/D6, accepted 2026-11-13) · `catalog_attestation` (ADR-012 D7.2/D-21) · `analytics_dashboard` (ADR-012 D-14 — admissible to the registry, unbuilt) · the enterprise admission family `priority_support` (D-15) · `dedicated_support` (D-16) · `sso_sla` (D-10) · `custom_integrations` (ADR-012 D-10/D-15/D-16 lineage).** Any addition is a named user ruling + a sibling/ amendment — never migration drift.

**D3 — The four paying-only SaaS plan keys stay byte-frozen forever.** Their spellings, their identity, their membership in the enum, their lifecycle semantics — unchanged by any carrier move; `enterprise` bare stays never-minted (ADR-012e).

**D4 — Value-free law, both classes, identically.** `status` ∈ {`active`,`retired`}; `retired_at` null-while-active; `price_present` birth `false` for every row; flip true-only, provisioner-only (ADR-012d D3); no price, currency, amount, cadence, interval, period, floor, tier, or plan-pointer-to-Price cell rides the carrier. The value-free gate gains the sibling assertion it already owes the class discipline (or widens to cover the `type` cell) at the ADR-012g build lane; a green run is empty of amount-class findings, never exempting.

**D5 — `public.plan_manifest` (the deploy-time manifest carrier) keeps its existing rows byte-frozen. Add-on presence rows arrive only through the deploy-time provisioner at the ADR-012g build lane (the same one-shot lookup-before-create/verify-after-create path the SaaS artefacts take); no runtime path inserts manifest rows; no row is ever edited or deleted, only born and (at most) retired.**

**D6 — The add-on purchase path is UNRELATED to this ADR.** ADR-012b Deferred **D-G** — the carrier expressibility question (`patchTenant` carries `optional string plan = 7` only at HEAD) — remains owner **backend-lead + backend-dev**, with trigger *dispatch of the add-on purchase build*, entered by amendment to ADR-012a/ADR-041. A grant without a carrier remains refused; nothing in this ADR makes an add-on purchasable, and nothing here is to be read as lifting the month-1 overage refusal discipline (ADR-012b D4/D5) or the undecidable-refusal clause.

**D7 — No add-on row exists anywhere before honest contracts land.** `public.plans` receives zero `type='addon'` rows until (a) this ADR is `accepted` (user only), and (b) the ADR-012g build lane lands the column, the closed-enum seed discipline, the manifest carriage, the gate sibling and the health re-verifier's class-scoped reasoning — atomically, at 15432 venue proof, Go-first chain, same commit. The SaaS seed's refusal is fail-closed: any add-on tuple before the gate refuses whole.

**D8 — Market add-ons are untouched.** The market carrier is `public.market_template` with `type ∈ {plan, addon}` pinned 2026-11-17 (ADR-041f addendum, by addition). No market add-on row rides `public.plans` ever, under any ruling but a fresh governing amendment — and no such amendment exists.

## Alternatives rejected

- **A new shared `addon_template(topology)` table** (route A) — clean separation, zero accepted-artifact touch. Rejected by user ruling 2026-11-17, in-session, option (2): the user pinned *respective catalogues* (SaaS add-ons belong on `public.plans`); the platform add-on class is an inventory sibling of the plan keys, not a third registry to own, gate and health-check.
- **Market rows folded into `public.plans` under `type`/`topology` discriminators** (route D) — one registry, one keyspace, the `pro` collision, predicate-everywhere on the accepted monetisation lane. Rejected by user ruling 2026-11-17 option (A) / in-session statement: the SaaS closed enum rides a byte-frozen carrier precisely so this class of coupling cannot happen.
- **Inventing an add-on SKU set including the enterprise family's figures** — every figure is product's (ADR-012b). Rejected twice: once by ADR-012b (values deferred), once implicitly by the absence of a product packet for the market add-on class (D7/D8).
- **Granting D-G implicitly because the inventory now "admits" add-ons** — rejected: inventory and purchase are different decisions, different owners, different triggers; D6 restates it.
- **Shipping the `type` column by migration drift ahead of this ADR's acceptance** — rejected: D7; the seed refuses until the gate, and this ADR is the gate's contract.

## Consequences

- The platform SaaS inventory becomes exactly two classes under one discriminator; product and ops can reason about both from one place (`SELECT plan_key, type FROM public.plans`).
- The four paying-only keys stay byte-frozen forever (D3); nobody re-derives the enum.
- The SaaS side of the add-on story is finally *representable* — unborn, explicitly `price_present=false`, unpurchasable, unmintable until the build lane and ADR-012b D-G both land.
- `plans_valuefree_test.go` widens to name the `type` cell (or gains a sibling) — a red run is the cost; an invented amount is refused there, never shipped past it.
- No clause anywhere widens the marketplace; no clause touches `apps/web`; no clause mints anything.

## Deferred (owners + triggers)

- **Every amount, floor, currency, cadence, tier of the add-on rows** — owner **product**; trigger: the ADR-012g build dispatch ruling (packet first, always).
- **ADR-012b Deferred D-G** (purchase-path carrier: `patchTenant` add-on cell vs sibling operation, by amendment) — owner **backend-lead + backend-dev**; trigger: dispatch of the add-on purchase build. **Never this ADR.**
- **The `analytics_dashboard` key** (ADR-012 D-14, not built) — registry admission now (`product's` to sequence); build still unscheduled; trigger: an explicit user ruling naming it.
- **Enterprise envelope mechanics for `recording_storage_expansion`** (ADR-012b D1–D6) — wait on ADR-012b's own Deferred register, not here.
- **Market add-on rows** — owner **product** + the tenant-authored add-ons packet (does not exist); trigger: the market product packet; never rides `public.plans` (D8).

## References

- `apps/core/migrations/000050_plan_registry.up.sql` — the carrier DDL; the four paying-only keys.
- `apps/core/internal/models/plans_bun.go` — the Go model the class cell extends.
- `apps/core/internal/models/plan_manifest_bun.go` — the manifest carrier (D5).
- `apps/core/internal/server/health.go:374-390` — the health re-verifier the classes inherit (D4/D5).
- `apps/core/internal/catalogprovision/` — provisioner seams (D4/D5/D7); the `type` cell rides the same one-shot path.
- `apps/core/internal/models/plans_valuefree_test.go` — the value-free gate (D4).
- `docs/adr/ADR-012b-recording-storage-expansion.md` — the add-on class this ADR inventories; its Deferred D-G (D6).
- `docs/adr/ADR-041f-tenant-authored-market-catalogue.md` — the superseded-in-part M-Carrier clause; the market carrier.
- `docs/sessions/2026-11-17.md` — the ruling record of 2026-11-17 (user, in-session): route C, "on their respective catalogues", options (1)–(5) and (A) of the D-branch were ruled in words.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-17 | **CUT as draft — the inventory-join discharge of ADR-012b D3's 'platform-catalog key joining the inventory via this file's D7.5 route'; route C ruled by the user 2026-11-17 in-session; the four paying-only plan keys byte-frozen forever; the purchase path (D-G) explicitly untouched** | The user ruled the carrier shape in words today (options (2) inventory route, (3) freeze re-rule by addition, (1) respective-catalogue pinning on the market side); this ADR is the ADR-012b inventory Deferred they pointed at; cutting it as a lettered sibling is the corpus pattern (012a/b/c/d/e); nothing here buys purchasing anything; every value is product's; acceptance is the user's alone after the review loop (security + backend-lead + database-lead halves). | A new `addon_template(topology)` table (rejected — user route ruling); folding market rows into `public.plans` (rejected — user route-D rejection); deciding D-G here (rejected — its owner class and trigger are pinned in ADR-012b); a bare amendment to ADR-012d (rejected — a lettered sibling keeps the parent byte-frozen). |
| 2026-11-17 | **The byte-freeze clause in ADR-041f's M-Carrier amendment is re-ruled IN PART by addition, and this ADR records the scope: public.plans MAY gain `type ∈ {plan, addon}` and the closed SaaS add-on row set ONLY under this ADR; plan_manifest rows byte-frozen forever; the four paying-only keys never move** | The M-Carrier amendment invited exactly this shape of re-rule (supervision by addition, named plainly, never an in-place rewrite); without this ADR's slice there would be two live contracts disagreeing in the corpus; the freeze discipline survives for everything the user did not rule open. | Rewriting the M-Carrier clause (rejected — append-only); leaving the freeze unqualified (rejected — contradiction in corpus); pinning D-G-style purchase rows in this amendment (rejected — purchase is not inventory). |

## Refs

`docs/adr/ADR-012b-recording-storage-expansion.md` — the class this ADR inventories. `Refs: TKT-363` (the ADR-012b lane's ticket — it owns the Deferred register this ADR discharges; recording the lineage for the reviewers).
