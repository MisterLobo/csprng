<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-029a consuming build — tenant-MoR subscriptions and composite provider bookability (parent)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); security (pre-flight technical, from the `security` tag); backend-qa (pre-flight lifecycle, from the roster); backend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`
- **Linked ADR:** [ADR-029a](../adr/ADR-029a-tenant-subscription-merchant-of-record.md) (`accepted`, 2026-11-25; acceptance note in [ADR README](../adr/README.md#L243))

## Goal

The accepted ADR-029a pins are implemented: a consumer/provider subscription is a tenant-merchant-of-record artefact, and a provider is bookable and visible **iff** active-or-trialing paid subscription AND authoritative KYC complete AND identity verification complete. Lapses after onboarding remove bookability at the existing booking gate, and the same predicate hides the provider from discovery — no visible-but-disabled card, no new discovery wire field, no invented amount or SKU.

## Requirements

- **R1 — Tenant MoR.** All subscription artefacts and refs are tenant-scoped; no `public.*` table or column carries a customer/subscription ref for this family. Supersedes: none
- **R2 — Composite predicate.** Active (paid or `trialing`) AND KYC complete AND identity complete; trial satisfies only the subscription term. Supersedes: none
- **R3 — Gate placement.** Enforcement at the existing booking-domain provider check ([`bun_store.go:503-527`](../../apps/core/internal/booking/bun_store.go#L503), consumed by [`saga.go:1008-1019`](../../apps/core/internal/booking/saga.go#L1008)), never wizard-only or render-only. Supersedes: none
- **R4 — Hide, don't disable.** Unbookable means absent from rankings and discovery results; no new wire/UI field (ADR G2). Supersedes: none
- **R5 — Authoritative carriers.** KYC from authoritative tenant-side state, not inert `Provider.kyc_status`; identity from the provider's `user_id` ident; trial from mapped Stripe `trialing`. Supersedes: none
- **R6 — Plan authority.** Providers paid-only; Free consumer-only; six ruled rungs plus `free`; tenant-authored amounts above floors; trial default 1 month. Supersedes: none
- **R7 — Wire contract.** D-S11a field-level Connect wire spec is resolved by backend-lead before 405e builds. Supersedes: none
- **R8 — Migration discipline.** Any new column follows Go-first: Bun model → `TenantModels()` → `migrate diff` → model + SQL in one commit (migration-policy §1). Supersedes: none

## Background / context

ADR-029a is accepted but explicitly cut no implementation ticket ([`:6`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L6)); the acceptance note states implementation tickets may be cut under ticket-first and pre-flight rules ([ADR README:243](../adr/README.md#L243)). User ruling 2026-11-26: "then also cut the ADR-029a projected impl tickets" and "405 is reserved for ADR-029a". The composite gate and its gaps are in the ADR's EOF amendment ([`:485`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L485)). This parent holds the map; children carry the scope/ACs and close independently.

## Scope

- In scope: five children a–e below, their QA gates, and one parent-owned composed end-to-end AC.
- Out of scope: guardian/plain-org subscriptions (later ADRs), new discovery wire fields, amounts beyond ruled floors, edits to ADR-029/029a bytes.

### Child map (one lane / close bar each)

| Child | Scope | Owning lane (decision + review) | Implementer | Status |
| ---- | ---- | ------------------------------ | ----------- | ------ |
| [405a](TKT-405a-kyc-identity-carriers.md) | Authoritative KYC + identity carriers, tenant-scoped | backend-lead + security; product defines "complete" | backend-dev | draft |
| [405b](TKT-405b-subscription-state-and-gate.md) | Shared subscription state mapping incl. `trialing` + provider predicate at booking gate | backend-lead; product owns non-default trial | backend-dev | draft |
| [405c](TKT-405c-discovery-visibility-filter.md) | Hide unbookable providers from discovery/ranking | backend-lead | backend-dev | draft |
| [405d](TKT-405d-tenant-subscription-and-chooser.md) | Tenant-MoR subscription port + per-persona chooser | product + frontend-lead + backend-lead | frontend-dev + backend-dev | draft |
| [405e](TKT-405e-connect-onboarding-step.md) | Provider Connect step in `/provider/join` + D-S11a wire | backend-lead + user; product owns copy | frontend-dev + backend-dev | draft |

Sequencing: 405a and 405b may run in parallel; 405c starts after 405b (same predicate); 405d after 405b; 405e after D-S11a is ruled and 405d's chooser exists. Parent closes only when all five close and the composed AC passes.

## Implementation details

- The parent commits to **no production code of its own**: every carrier, predicate, filter, port and wizard step is implemented by exactly one child (table above), with one lane and one close bar each.
- The shared predicate is a single Go function (`CompositeEligibility(subscriptionState, kycState, identityState) bool`) owned by [405b](TKT-405b-subscription-state-and-gate.md); [405c](TKT-405c-discovery-visibility-filter.md) consumes that function and does not define a second visibility rule. Both read tenant-local state only.
- Carrier columns, if any, are Bun fields registered in `TenantModels()` with `migrate diff` SQL against `tenant_template`, model + SQL in one commit; no `public.*` model or column (R1/R8).
- The rung vocabulary is the seeded closed set (`free`, `consumer-basic|pro|premium`, `provider-basic|pro|premium`); amounts are tenant-authored above pinned floors; no client supplies a price or SKU (R6).
- D-S11a (field-level Connect wire) is ruled before [405e](TKT-405e-connect-onboarding-step.md) builds; until then its candidate strings are not contracts (R7).
- Interface boundaries consumed: `payments.SubscriptionStatus` and `catalogprovision` market rungs are owned by their lanes and read/called, not redefined; the Core booking gate and discovery reads are the only enforcement surfaces.

## Plan

1. Parent + children cut; pre-flight (TKT-258) per child before dispatch; promotions flip status and index in one commit.
2. Children land in the order above with their own QA gates and `A`-floor reviews.
3. Parent-owned composed AC runs on the assembled build.
4. Lead close-out: tick ACs, cite child SHAs, flip parent status.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-26 | Parent TKT-405 + five lettered children | ADR names five distinct carriers/surfaces with different owners and QA instruments; one lane/one close bar. | One mega-ticket (multi-lane close bar); no parent (loses composed proof). |
| 2026-11-26 | Tenant-scoped refs only | D2 puts subscriptions on the tenant account and the gate reads tenant-local state; a public ref would break schema-per-tenant isolation. | Columns on `public.tenants`/SaaS `subscription_id` (wrong boundary and disjoint catalogue). |

## Acceptance criteria

- [ ] **AC1 — ADR accepted (R1-R8).** `grep -q 'Status: accepted' docs/adr/ADR-029a-tenant-subscription-merchant-of-record.md && echo OK` → `OK`.
- [ ] **AC2 — Five children indexed (R2-R7).** `grep -cE 'TKT-405[a-e]' docs/tickets/README.md` → `5`.
- [ ] **AC3 — Composite predicate exists (R2,R3).** Named Go test over the booking gate: active+trialing/KYC/identity ⇒ bookable; any missing ⇒ `ErrTargetProviderUnavailable`.
- [ ] **AC4 — Trial maps to active (R5).** `SubscriptionStatus` maps Stripe `trialing` to the predicate's active term; `subscription_port.go:286,674` no longer refuse it.
- [ ] **AC5 — Discovery hides (R4).** Named test over `search.Search`/`FilterByAvailability` asserts absence of an unbookable provider; no new wire field.
- [ ] **AC6 — No inert source (R5).** Negative grep over gate code for `Provider.kyc_status` as authority.
- [ ] **AC7 — Tenant-only carriers (R1,R8).** Child 405a lands model + `migrate diff` SQL for `tenant_template` in one commit; no `public.*` model change.
- [ ] **AC8 — Composed end-to-end (parent).** Trialing paid provider with KYC+identity complete is bookable+visible; cancelling the subscription makes it unbookable+hidden with no wire change.

## Verification

```
<command>  → <exit 0 + summary>
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs ticked, QA cited, Status → done> |

## Files touched (TKT-405)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-405-adr029a-impl-family.md | 2026-11-26 | (cut, uncommitted) |
| docs/tickets/README.md | 2026-11-26 | (index rows, uncommitted) |

## Risks / open questions

- D-S11a remains backend-lead's open atom; 405e cannot dispatch until ruled.
- Carrier schema is not decided by the ADR; 405a must pin names and follow migration policy.
- Cut only; no build is authorized by this ticket.
