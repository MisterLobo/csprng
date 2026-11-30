# Independent-provider model

> **Ownership**: architect — pins the org-less design end-to-end; owns the rejection record and gap list.
> **Crossrefs**: `rbac-rls.md` (roles, schema isolation, §6), `table-schemas.md` (schema layout), `tenancy-data.md` (org vs independent), `crypto-layers.md` (key path), `key-hierarchy-lifecycle.md` (DEK namespace), `security.md` (boundary key), `monetization.md` (pricing), `marketplace-settlement-model.md` (settlement), `TKT-050` (provider journey), `TKT-093` (settlement).

---

This doc is a consolidation point, not a new decision: the org-less Independent-provider design already exists, scattered across the arch docs below. It links instead of restating — no DDL, matrix, or pricing tables are duplicated here. The single load-bearing line it pins is:

```text
└── Independent — self-onboarded, same as Provider but individual (no org)
```

([`rbac-rls.md:37`](./rbac-rls.md)). Everything else is cited, not copied.

## 1. Org-less status and self-onboarding

Independents are not members of an org and not an org of one — they are providers without an org. Role source: [`rbac-rls.md:37`](./rbac-rls.md) (self-onboarded, individual, no org) with the §6 statement at [`rbac-rls.md:213-215`](./rbac-rls.md). "Self-onboarded" describes the role shape (no org joins or manages them); it does not mean open signup — entry stays invite-gated per [`TKT-050:57`](../tickets/TKT-050-provider-journey-impl.md) (see §6, §8).

Pin 2026-10-13 per TKT-103:53 — blanket "invite-gated" above now reads as org-member-attach plus tenant-closed-intake cases only, with solo self-join with evidence as the default; prose at :18 and :38 unchanged (architect owns).

## 2. Schema: `ind_{provider_id}`

One schema per independent provider, same tables as a tenant schema but scoped to that single provider — and the provider IS the schema owner, so there is no providers/consumers membership table. Sources: [`table-schemas.md:339-345`](./table-schemas.md) (section + table list + owner rule), schema-layout entry at [`table-schemas.md:35`](./table-schemas.md), naming row at [`rbac-rls.md:140-145`](./rbac-rls.md).

## 3. `org_id` namespace: `provider:{provider_id}`

Independents reuse the tenancy tuple with a disjoint type-tagged `org_id`, so provider IDs can never collide with org IDs. Sources: [`tenancy-data.md:45-50`](./tenancy-data.md) (disjoint namespace, example scoping, shared offboard ceremony), tuple restatement at [`rbac-rls.md:95-105`](./rbac-rls.md), shape-only statement at [`overview.md:62`](./overview.md).

## 4. Key path: org DEK path, disjoint tag

A solo provider gets the same envelope scoping as an org without a second key hierarchy: the org DEK path under the `provider:` namespace, Vault policy authorizing the exact `kid` prefix, and the same dual-control re-wrap-vs-destroy offboard ceremony. Sources: [`crypto-layers.md:56-59`](./crypto-layers.md) (ride-the-org-path rule), DEK path form at [`key-hierarchy-lifecycle.md:69-79`](./key-hierarchy-lifecycle.md), boundary restatement at [`security.md:52-55`](./security.md).

## 5. Pricing: individual rate, 0% fee, individual subscription

Independents set their own session rate, pay 0% of the session fee, and take the individual (not organization-tier) subscription. Source: [`monetization.md:101-110`](./monetization.md) (§4 actor split and pricing rows). Settlement mechanics built on top of this split live in [`marketplace-settlement-model.md`](./marketplace-settlement-model.md) (see §8).

## 6. P0 entry branch

Provider onboarding branches at P0 between Organization and Independent before profile setup. Sources: P0 row at [`README.md:25`](../design/onboarding/README.md), branch-at-type-selection at [`provider-onboarding-flow.html:70`](../design/onboarding/provider-onboarding-flow.html), Independent card at [`provider-type-select.html:101-112`](../design/onboarding/provider-type-select.html). Entry discipline is invite-only — no open provider signup ([`TKT-050:57`](../tickets/TKT-050-provider-journey-impl.md)); submissions without a valid invite token go to an approval queue or are rejected, never attached ([`TKT-050:58`](../tickets/TKT-050-provider-journey-impl.md).

Pin 2026-10-13 per TKT-103:53 — "invite-only" here means org-member tenant-attach plus tenant-closed-intake; solo self-join is the default (see the §1 pin).

## 7. Rejected alternative: single-person orgs — decided and closed

Proposal (never adopted; no doc ever stated it): model each Independent as a one-member org. Status: **rejected, decided and closed** under TKT-098 on 2026-09-15. Do not relitigate without a new ADR that overturns each reason below.

1. **Provisioning weight** — a full org provision (tenant-schema lifecycle, org settings, billing/plan surface per the T1–T4 journey) for one human is heavyweight machinery with no second member to justify it.
2. **Ceremony mismatch** — org ceremonies (admin roles, team invites, dual-control approvals) assume multiple humans; a solo provider has nobody to countersign, so every ceremony either blocks or degrades into self-approval theater.
3. **Pricing break** — monetization prices orgs and individuals on different tiers ([`monetization.md:101-110`](./monetization.md)); a single-person org falls between tiers and forces either overcharging solo providers or a carve-out that defeats the model.
4. **Matrix security surface** — an org shell adds `org_admin`-over-one-member edges to the RBAC matrix and every enforcement point that reads them; each edge is audit and review surface with zero isolation gain over the disjoint namespace (§3).
5. **Revision cost** — adoption would rewrite six arch docs plus DDL, the RBAC matrix, and key-policy prefixes for a relabel with no behavioral gain; the org-less record is already consistent end-to-end (§§1–6).

## 8. Open gaps

| #   | Gap                                           | State                                                                                                                                                                                                      |
| --- | --------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `ind_`-scope creation path unbuilt            | P0 branches the journey (§6) and the schema/namespace/key rules exist (§§2–4), but no built path mints the `ind_{provider_id}` schema and binds the provider into it.                                      |
| 2   | Settlement specifics                          | Pricing split is pinned (§5); charge/capture/payout mechanics, verification records, and blockers live under TKT-093 — see [`marketplace-settlement-model.md`](./marketplace-settlement-model.md) §§8, 12. |
| 3   | Approval/verification for regulated verticals | Certification upload and tenant-admin approval are contextual (vertical-based, not universal) per the 2026-09-15 session record; no backend upload endpoint or verification ceremony is wired yet.         |

## 9. Source index

| Aspect                     | Canonical source(s)                                                                                                                                      |
| -------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Org-less + self-onboarding | [`rbac-rls.md:37`](./rbac-rls.md), [`rbac-rls.md:213-215`](./rbac-rls.md)                                                                                |
| Schema                     | [`table-schemas.md:339-345`](./table-schemas.md), [`rbac-rls.md:140-145`](./rbac-rls.md)                                                                 |
| `org_id` namespace         | [`tenancy-data.md:45-50`](./tenancy-data.md), [`overview.md:62`](./overview.md)                                                                          |
| Key path                   | [`crypto-layers.md:56-59`](./crypto-layers.md), [`key-hierarchy-lifecycle.md:69-79`](./key-hierarchy-lifecycle.md), [`security.md:52-55`](./security.md) |
| Pricing                    | [`monetization.md:101-110`](./monetization.md)                                                                                                           |
| P0 branch                  | [`README.md:25`](../design/onboarding/README.md), [`TKT-050:57-58`](../tickets/TKT-050-provider-journey-impl.md)                                         |
| Settlement detail          | [`marketplace-settlement-model.md`](./marketplace-settlement-model.md) §§8, 12 under TKT-093                                                             |
