<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-012b — Recording storage expansion (lettered sibling of ADR-012)

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** open
- **Responsible agent:** supervisor
- **Agents (lifecycle):** architect (implementer); security (reviewer); backend-lead (reviewer); supervisor (closer)
- **Created:** 2026-11-13
- **Linked sessions:** `docs/sessions/2026-11-13.md`

## Goal

A lettered sibling `docs/adr/ADR-012b-recording-storage-expansion.md` pinning the recording-storage expansion capability on the **platform leg** as user-ruled: an Enterprise-included envelope entitlement via the ADR-012a inclusion matrix, and an add-on SKU class purchasable at any time by any paying tenant through the same `patchTenant` confirm/change path (ADR-012a D6), with cumulative GB units and a month-1 overage / thereafter hard-refuse ceiling policy — numbers deferred to product.

## Background / context

- User rulings 2026-11-13 (conversation), verbatim: cumulative storage pool (not per month); "auto-overage on first month then hard-refuse at cap succeeding"; "adopt" (ADR-012b lettered sibling); "product decision" (all numbers = product's lane); context supplied by the user: "Enterprise customers get free storage say 10GB + can buy add-on to expand later" — **the figures are examples, not a ruling placeholder note; nothing indicative, all numbers are product's**.
- Companion pin ladder: ADR-012 D7.1 platform layer `recording_gb` meter row exists at HEAD (`ADR-012:113`); ADR-012a pins the `public.entitlement_catalog` carriers (D10) and the confirm-seam (D6); D-6 owns all build obligations; D-3 owns the inclusion matrix; PlanCatalogLock (ADR-012 D8, `ADR-012:139-141`) covers any new inventory row.
- Enough has been ruled verbatim to fold without inventing: units shape (cumulative), purchase timing (anytime), lane (lettered sibling of ADR-012), ceiling policy (month-1 overage / thereafter hard refuse at cap).
- The recording-storage toggle in accepted ADR-041a/ADR-041 surfaces what a tenant already owns — this sibling pins the sellable expansion that feeds it.

## Scope

- In scope:
  - Cut this ticket; README index on promotion; gates exit 0.
  - Author `docs/adr/ADR-012b-recording-storage-expansion.md` — house shape; Status `proposed`; reviewers `security` + `backend-lead`; acceptance is the user's alone; tags `backend, security`.
  - Pin, as D-blocks:
    - **D1 scope fence** — only the platform-leg recording-storage surface; nothing else; no Stripe object pins; no prices/tiers/GB values anywhere; ADR-012/ADR-012a/ADR-041 untouched.
    - **D2 Enterprise inclusion** — included `recording_gb` envelope bound to the Enterprise plan key only via ADR-012a's D3 inclusion matrix; this ADR pins only that the inclusion exists as plan-conditioned envelope-bearing; included amount = product Deferred D; never here; granted by `patchTenant` confirm.
    - **D3 Add-on class** — platform-leg entitlement class on the platform catalog (Carrier A row class; platform-owned); any paying tenant any tier any time; purchase path = `patchTenant(slug, {plan})`-class confirm/change per ADR-012a D6 — never a checkout, never freeform; mask-only; Stripe Price carries `metadata.plan_key`/class; `PlanCatalogLock` covers; audit pair `TenantStorageAddonPurchased`/`TenantStorageAddonPurchasedFailed`; value-free catalog; tenant-leg code paths never write it.
    - **D4 Ceiling/overage policy** — steady state fail-closed: hard refuse at cap for consumption that exceeds included+owned expansion. The month-1 exception (auto-overage for whichever tier product RULES ships it) is **observed from Stripe**, never computed platform-side; month 2+ refuses until expansion bought (ADR-012a D6 path); overage mechanics/rulings Deferred (product; trigger = user/product ruling); this ADR does not pin any overage eligibility.
    - **D5 Mask-only + audit** — every purchase/activate/deactivate/dispute/refuse writes IDs/versioned-policy/hashes; never bytes, amounts, or names; refusal at ceiling surfaces as mask-only notice; no default-allow.
    - **D6 Scope fence** — nothing else: no pricing/currency/tiers/included GB/window lengths/plan matrix entries/refund semantics; no gate on Enterprise purchase (any paying tenant buys any time).
    - **Deferred rows**: D-A record storage unit (product; trigger user/product ruling); D-B Enterprise envelope amount (owner product); D-C add-on shape/tiers (owner product); D-D month-1 overage eligibility rubric + billing mechanics (owner product); D-E downgrade/refund semantics of a partly-consumed envelope (owner product); D-F retention/erasure for purchases (ADR-043 D-2 lane).
  - Session-log append.
- Out of scope / non-goals:
  - Any value, amount, tier, currency, price, GB figure, invoice line item — all product; this ADR deliberately decides nothing numeric.
  - Any edit to ADR-012/ADR-012a/ADR-029/ADR-008a/ADR-041/ADR-012a; everything cited, nothing edited.
  - Build, migration, key issuance; `public.entitlement_catalog` rows land only with the build lane (ADR-012a D10/D12).
  - Acceptance — user's alone.

## Implementation details

- Fresh decision numbers; attribution-carried user rulings; every cited HEAD anchor file:line re-measured; Status proposed; both reviewers full re-reads; floor B−; no values anywhere.

## Plan

1. Verify zero code depends on this ADR's conclusions today; list cites.
2. `architect` authors; commits on this ticket; Status stays `proposed`.
3. `security` + `backend-lead`; both ACCEPT ≥B−.
4. Supervisor promotes; user acceptance alone flips `accepted`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | Cut the recording-storage expansion as a lettered sibling `ADR-012b` of ADR-012 | User ruling 2026-11-13 (cumulative units; month-1 overage then hard refuse; "adopt"; numbers deferred to product; Enterprise-included context). Lettered sibling preserves the accepted artifacts' blast radius; ADR-012a pins the plan/envelope carriers and the granting path — sibling addresses exactly the one remaining money-class of record language: a new platform-leg entitlement feature with its own purchase/ceiling contract | In-place amendment of ADR-012 (rejected: accepted ADR, per lettered discipline; in-place edits fork the review record); bulged ADR-012a (rejected: 012a pins registry mechanics; this pins a domain capability with own ceiling/overage/inclusion rules; separate lanes); a Deferred-only entry without ADR (rejected: the rulings already pin the units and the ceiling; the floor/ceiling contract must be binding text before the build, else it fails open at dispatch) |

## Acceptance criteria

- [ ] AC1: ADR-012b exists; Status `proposed`; D1–D6 pin only what's ruled; nothing invents a value
- [ ] AC2: patchTenant/change remains the granting path; `monthly`/`per month` or GB counts appear only inside NEVERs
- [ ] AC3: security + backend-lead ACCEPT ≥ B− recorded in the amendment
- [ ] AC4: integrity gates exit 0 at every commit; nothing outside the sibling + ticket + session log touched
- [ ] AC5: acceptance is the user's alone; Status flips to `accepted` only on user instruction

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
grep -n -E "^- \*\*Status" docs/adr/ADR-012b-recording-storage-expansion.md  → - **Status:** proposed
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-13 | supervisor | Cut — TKT-363 created | PASS |
| 2026-11-13 | architect | Draft | <pending> |
| 2026-11-13 | architect | Draft — commit `19d8d9fc` (mis-attribution cured) | PASS vs floor B− (amendment) — lettered sibling cut; honest anchor repairs recorded in-file (recording_gb row at `ADR-012:107`; D3 binding shape at `ADR-012a:83-85`; Deferred D-G covers the carrier expressibility finding — HEAD patchTenant carries plan only) |
| 2026-11-13 | security | Round-1 verdict | <pending> |
| 2026-11-13 | backend-lead | Round-1 verdict | <pending> |
| 2026-11-13 | devops-qa | Doc-integrity gate (FINAL) | <pending> |
| 2026-11-13 | supervisor | Close verdict | <pending> |

## Risks / open questions

- Enterprise included-GB amount is the most likely product pressure point — deliberate Deferred with owner product.
- Overage eligibility rubric unruled; must not leak into this ADR as a default.
- The D-22 build lane (ADR-012a) is sequenced after this; this sibling's dispatch depends on ADR-012/012a acceptance (ADR-012 accepted; ADR-012a reviewed).
- Cumulative semantics vs GB-years pricing is the most impactful product ruling yet to come.
