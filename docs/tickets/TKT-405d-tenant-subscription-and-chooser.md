<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-MoR subscription port and per-persona plan chooser (405d)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend, booking
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); frontend-lead (pre-flight technical); frontend-qa (pre-flight lifecycle); frontend-dev + backend-dev (implementers, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`

## Goal

A consumer or provider sees the ruled tenant-authored catalogue for their persona, chooses a plan, and subscribes through a tenant-MoR `Subscription.create` port on the tenant's own Stripe account — with no invented SKU, amount, name or copy.

## Requirements

- **R1 — Persona catalogue.** Consumer sees `consumer-basic`, `consumer-pro`, `consumer-premium` plus the single `free` row; provider sees only `provider-basic`, `provider-pro`, `provider-premium` (no Free). Supersedes: none
- **R2 — Tenant-authored amounts.** Amounts come from tenant-authored values above pinned floors; USD, month/year, 10× rules from the returned D-S9 copy contract. No client-supplied price. Supersedes: none
- **R3 — Tenant MoR.** Subscription created on the tenant's own account with the tenant's wrapped restricted key; no platform hop, no `public.*` ref. Supersedes: none
- **R4 — Copy contract.** Rung labels and disclosure strings are the returned D-S9 corpus contract; no invented copy. Supersedes: none
- **R5 — Trial.** Trial is a temporary state of a paid plan with a 1-month default; no other period in code. Supersedes: none

## Background / context

Parent [TKT-405](TKT-405-adr029a-impl-family.md). ADR-029a D2 ([`:66`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L66)) names the charging seam; C1/F1 rule personas and Free ([`:378`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L378), [`:457`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L457)); E2 returns the copy contract ([`:444`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L444)). Tenant-side mint already exists (TKT-316n). No tenant-account subscription port is wired ([`:93`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L93)).

## Scope

- In scope: tenant-side subscription port (Core) and the two chooser surfaces (web), with their tests.
- Out of scope: Connect step (405e), discovery filter (405c), carrier schema (405a), guardian/plain-org plans.

### Interface boundaries consumed

- `payments.StripeSubscriptionPort` — **owned by the payments lane;** reused, no new port verb.
- `catalogprovision` market rungs / tenant-authored prices — **owned by the catalogue lane;** read-only here.
- Web `bookingRequest`/BFF — **owned by the web lane;** used unchanged for authenticated calls.

## Implementation details

- Core: expose a tenant-scoped subscribe operation taking `{tenant scope, persona, rungKey}` and resolving the tenant's Price artefact from the seeded catalogue; call `Subscription.create` on the tenant account via the existing port; store only an opaque tenant-scoped ref (no public model/column).
- Web: consumer chooser on the consumer dashboard; provider chooser mounted in `/provider/join` after enrollment (405e owns the stage). Both render only the ruled rung set with tenant-authored amounts and the exact D-S9 labels/disclosures.
- No provider Free; no new rung; no amount from the client.

## Plan

1. Pre-flight, promote. 2. Implement Core port + web choosers (backend-dev + frontend-dev); commit `Refs: TKT-405d`. 3. QA gate. 4. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-26 | Reuse seeded rung vocabulary | C1 rules it from the corpus; a new SKU would invent a contract. | New SKU or amount (rejected). |
| 2026-11-26 | Tenant account only | ADR D2; platform hop would change MoR. | Platform subscription (rejected). |

## Acceptance criteria

- [ ] **AC1 — Consumer rungs (R1).** Named web test asserts exactly 4 choices incl `free`; PASS line.
- [ ] **AC2 — Provider rungs (R1).** Named web test asserts exactly 3 paid choices, no Free; PASS line.
- [ ] **AC3 — Amount source (R2).** Named test asserts amounts come from tenant-authored config; no client amount field.
- [ ] **AC4 — Tenant port (R3).** Core test asserts `Subscription.create` on tenant account; no platform credential.
- [ ] **AC5 — Copy (R4).** Named test asserts D-S9 labels/disclosures verbatim.
- [ ] **AC6 — No public ref (R3).** `git log --grep='Refs: TKT-405d' -- <public models>` → empty.

## Verification

```
<command>  → <exit 0 + summary>
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `tsc`/`go vet` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs ticked, Status → done> |

## Files touched (TKT-405d)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-405d-tenant-subscription-and-chooser.md | 2026-11-26 | (cut, uncommitted) |

## Risks / open questions

- Provider chooser mount point is 405e's stage; named handoff required.
