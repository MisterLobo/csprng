<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-012a — Plan registry & subscription-to-entitlement mechanics (amendment to ADR-012)

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** open
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter); architect (implementer); security (QA/reviewer half); backend-lead (QA/reviewer half); devops-qa (doc-integrity gate); supervisor (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`

## Goal

A lettered amendment `ADR-012a-plan-registry-and-subscription-mechanics.md`, under accepted-overdue-but-lettered-rule precedent (ADR-018a/b, ADR-022a/b/c carry lettered amendments), pinning the unwritten parts of entitlement support that remain after the ADR-012 re-scope: where a plan lives, how a paying tenant's subscription maps onto a plan row, how the catalog and the Stripe price objects synchronise, and how entitlement resolution reads the catalog at admission time. Product's numeric choices (tier prices, counts) are **not** decided here and remain deferred to product's R-number rulings.

## Background / context

- ADR-012 exists (`reviewed`, 2026-11-12) pinning the per-layer ownership of entitlement matrices (`ADR-012:14-16`, D1–D8) but leaving the mechanics undefined: where plan rows live, how paying-plan subscription events bind to entitlement rows, how the platform catalog relates to Stripe `Price` objects, and how a plan is minted on first activation.
- User ruling, 2026-11-12: "pin this in a lettered amendment eg ADR-012a" — the pin set reproduces the last unblocked list (see the conversation record):
  1. Plan/price registry-of-truth location (which schema, which row type, which `tenants.plan` semantics)
  2. Subscription-to-plan activation flow (event, mutating op, failure mode)
  3. Stripe `Price` ↔ catalog-key synchronisation rule
  4. Plan acceptance dependency (which event entitlements key off)
  5. Tier composition (platform side only; the tenant catalog stays ADR-012's)
- Constraints enforced by the corpus that the amendment must respect: ADR-008 (Stripe only, Kill Bill rejected, no billing engine anywhere); ADR-041 (`accepted`: plan change rides `patchTenant(slug, {plan})`, confirm/change only, mask-only read discipline, no card fields on plan-change screens); ADR-029 (accepted; platform MoR on B2B only; I1 fail-closed); TKT-093 (2026-10-05 ruling; platform collects only from tenants; never from C-side actors); the paying-only ruling (2026-11-12); `monetization.md:95` (fixed 3-tier guardrail, Enterprise TBD per-tenant) — cited as the recorded prose, not as a binding number.

## Scope

- In scope:
  - Authoring `docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md` — lettered sibling to ADR-012; Status stays `proposed` until the review loop returns ACCEPT (acceptance is the user's alone).
  - Decision set (D1…) pinning:
    - **Where plan rows live** (proposed pin: `public.plans` — catalog row per plan; opaque `plan_key` text identity (e.g. `starter`, `pro`, `enterprise_custom`); never tenant-scoped; RLS-on not applicable for system table (platform-owned table like `public.tenants`); `tenants.plan` column remains the tenant's plan pointer (string), now capped at `plan_key` values
    - **Catalog → entitlement binding** (codeset via D8 PlanCatalogLock — `plan_id`/`plan_key` ↔ entitlement set keyset; no per-tenant entitlement overrides)
    - **Stripe ↔ catalog binding** — Stripe `Price` objects carry the `plan_key` in metadata; a catalog row is value-free authority (currency/price lives on Stripe); the catalog row's display cells are read-backable (`price_present`, never the number); the `PlanCatalogLock` assertion covers the catalog rows against the middleware keyset — NOT against Stripe (Stripe price deletion does not create entitlements, it retires this tier)
    - **Activation flow** — the ONLY event that re-grants/re-revokes a plan's entitlements is a commerce gate: `PatchTenantPlanOp` change (already shipped and accepted — ADR-041 D6/D12) does pages; first purchase path goes through the same ops call (`AcceptInvite` →
  （first-admin `billing` page) confirm, or external `plan_change` via API if we ever expose it); the subscription events on the platform's own Stripe (`customer.subscription.created|updated|deleted`) are **corroborating telemetry**, never the granting surface; a plan is recognized at confirm/change time exactly as ADR-041 pins, with the Stripe metadata `plan_key` as a sanity-check (and absent metadata → misrouted → refuse, never guess)
    - **Plan row creation/retirement** — platform-owned, migration-seeded, never tenant-written; `admin/seed` builds rows on first activation if absent (idempotent), else the acceptance lists `plan_key` values as a closed enum — anything off it is misrouted
    - **Entitlement resolution signature** at the seam — read platform catalog row by `tenants.plan` → plan row → entitlement keyset; zero joins into Stripe; fail-closed if plan cell absent/mismatch/any catalog row unreadable
    - **The paying-only ruling** recorded or reaffirmed verbatim (no $0 Free tier exists; not a decision to revisit at this amendment)
    - **N explicit non-decisions (Deferred)** — pricing, tier names/counts, per-plan entitlement inclusion matrices, Enterprise floor, Enterprise custom netting; owner product; trigger: R-number rulings + this amendment's user acceptance
  - References updated in the amendment citing ADR-041 D6/D12/D10, ADR-008, ADR-029 I1, ADR-012 (D1–D8), TKT-093, `monetization.md:95`, the paying-only ruling
- Out of scope:
  - Pricing, names, counts of tiers — product's; the amendment takes no position beyond reaffirming paying-only
  - Any change to ADR-012's Decision text, tag routing, or Status (`ADR-012` stands at `reviewed`; ADR-012a is a sibling by letter, never an in-place edit)
  - Consumer-side catalog (passes) — ADR-012 governs the tenant catalog; this amendment governs the platform catalog only
  - Any build: this ticket ships an ADR, not code

## Implementation details

- Record four rows (`D-1..`) refusing to decide the values: **every non-decision carries an owner + a trigger** (the D-9/D-10-shape the corpus requires).
- Cite every load-bearing claim at HEAD with `file:line` (catalog examples: `apps/core/internal/models/public.go`, `models/tenants.plan` — plan column, `apps/core/.../patchTenant...`).
- D6 audit obligations mirror ADR-012's shape: every plan-change → audit row (already binding); a plan-accept → audit row (row `TenantPlanConfirmed` / `TenantPlanConfirmedFailed`) — named here for implementation to inherit.
- The amendment must NOT name Stripe price object ids, price numbers, or tier names as decided (they remain app-config/product); may reference `metadata.plan_key` as the linkage — that is a format decision, not a product decision.

## Plan

1. Verify zero code depends on ADR-012a's conclusions today; list the cites the amendment must land against (or explicitly Deferred items it doesn't touch).
2. `architect` authors the amendment (all D-blocks per Scope), commits on this ticket.
3. `security` full re-read — verdict row appended on the ADR.
4. `backend-lead` full re-read — verdict row appended on the ADR.
5. Supervisor promotes to `reviewed` only if both ACCEPT at ≥B−; user acceptance alone flips `accepted`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Pin plan / price registry + subscription-to-entitlement mechanics in a lettered sibling `ADR-012a` | User ruling (2026-11-12). A lettered sibling keeps the two-layer ownership ADR's blast radius bounded to its single concern (ownership), moves the mechanics into a "how it works" sibling; mirrors how ADR-022a/b/c were lettered against ADR-022 | New top-level ADR (rejected: forks the archaeology for no benefit — ADR-012 already exists and already binds the ownership axes; lettering rides its blast radius); in-place amendment of ADR-012 (rejected: breaks the lettered instrumentation the corpus already uses, and the ADR is `reviewed` — editing a reviewed artifact without a new letter violates the house routing) |

## Acceptance criteria

- [x] AC1: ADR-012a exists; Status is `proposed`; D1…-set decisions are explicitly named and each non-decision carries owner + trigger; the paying-only ruling is reaffirmed verbatim or cited verbatim
- [x] AC2: Plan row source-of-truth, seed mechanics, plan_key closed enum, fail-closed resolution at the seam, Stripe ↔ catalog sync rule all stated; nothing prices a plan
- [ ] AC3: security + backend-lead both ACCEPT at ≥B− (Full re-read, not delta) recorded in the amendment
- [ ] AC4: integrity gates exit 0 at every commit on this ticket; nothing outside the amendment + session log touched
- [x] AC5: acceptance is the user's alone; Status flips to `accepted` only on user instruction

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
grep -n -E "^- \*\*Status" docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md  → - **Status:** proposed
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | architect | Draft — commit `ffc16d0a2` | PASS — gates green; Status stayed `proposed`; acceptance is the user's alone |
| 2026-11-12 | security | Round-1 — REQUEST-CHANGES, grade C+ — commit `9c736eed4` | FAIL vs floor B− — TKT-356 open; AC3 unchecked; items: grant-path payment verification; allow-path audit unpinned; D3 inexistent prior-art; refusal-class vocabulary; citation drift |
| 2026-11-12 | backend-lead | Round-1 — REQUEST-CHANGES, grade C — commit `a59f6ec8` | FAIL vs floor B− — TKT-356 open; AC3 unchecked; items: confirm-seam sanity check inexpressible (EXPRESS HIGH, new); allow-path audit (re-verified); D3 mint unspecifiable (re-verified); citation drift (re-verified) |
| 2026-11-13 | security | Round-2 — ACCEPT, grade B+ — commit `18d4e368c` | PASS vs floor B− — five round-1 items verified folded (seam relocation + D-12; D-6 fail-closed allow-path obligation; Go-first migration-time mint; eight refusal classes; citations); one LOW residual (grep-evidence imprecision, next touch) |
| 2026-11-13 | backend-lead | Round-2 — ACCEPT, grade B+ — commit `97965cd07` | PASS vs floor B− — round-1 items re-measured folded (object/seam reconciliation D5/D6/D-8; construction/fail-closed pin; first-activation mint; citations; advisory emit site named); same LOW residual recorded by both reviewers (MECHANIC) |
| 2026-11-13 | architect | Round-3 fold — registry shape pinned (D10–D13) — commit `e7fd4606` | PASS vs floor B− (amendment) — carriers `public.entitlement_catalog` (platform) + `tenant_template.entitlement_catalog` (tenant); keyset = `string_agg`; `EntitlementKeyset` compile-time constant + build-time symmetric-difference `PlanCatalogLock` test; migration-only creation; `lock_red` class + mask-only payload; `Status` flips `reviewed`→`proposed`; round-3 re-review owed by both halves |
| 2026-11-13 | security | Round-3 — ACCEPT, grade B+ — commit `3559d5e3` | PASS vs floor B− — full re-read of the folded text; D10–D13 verified against HEAD; two LOW EXPRESS notes for D-6/next-touch (EntitlementKeyset layer scope; tenant_keyset dangling mirror); Status stays `proposed` pending backend-lead |
| 2026-11-13 | backend-lead | Round-3 — ACCEPT, grade B+ — commit `41f2b752` | PASS vs floor B− — D10–D13 re-measured against HEAD; both LOW EXPRESS notes endorsed (build-lane); Status flipped to `reviewed` at the promotion commit |
| 2026-11-12 | devops-qa | **Doc-integrity gate (FINAL gate, read-only)** | <pending> |
| 2026-11-12 | supervisor | Close verdict + commits | <pending> |

## Files touched (TKT-356)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-356-plan-registry-subscription-mechanics.md | Cut | (cut commit) |
| docs/tickets/README.md | Index row | (cut commit) |
| docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md | New lettered sibling amendment | (architect commit) |

## Risks / open questions

- ADR-012 is `reviewed` but not `accepted`; a lettered sibling of a non-accepted ADR is, in-form, a slightly off-precedent shape — the audit rows must name that honestly and the user is the one who can authorize the lettered form; if product/lead vetoes, we re-pin as in-place amendment with a further ruling.
- The paying-only ruling rules OUT a $0 Free tier; nothing here re-opens it.
- Consumer-side plans/tiers stay untouched — tenant catalog governed by ADR-012 alone.
- If architect's draft wanders into pricing or names it dies re-cut at review; product is explicitly never dispatched on this ticket.
