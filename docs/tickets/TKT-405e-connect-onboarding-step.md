<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Provider Connect onboarding step and D-S11a wire contract (405e)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); security (pre-flight technical); frontend-qa (pre-flight lifecycle); frontend-dev + backend-dev (implementers, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`

## Goal

The provider's tenant-sponsored Express Connect account is created during `/provider/join` after enrollment (token/password leg), through a field-level wire contract ruled by backend-lead, with only an opaque non-credential `connected_account_id` reference persisted.

## Requirements

- **R1 — D-S11a first.** The field-level `CreateProviderConnectAccount` wire spec is resolved and recorded before build; no implementer inference. Supersedes: none
- **R2 — Stage.** Connect step sits after enrollment in the existing wizard stage machine; no new stage invented. Supersedes: none
- **R3 — Tenant-sponsored Express.** Account type and sponsorship as ruled by ADR-008a/029a A1; no platform-sponsored variant. Supersedes: none
- **R4 — Opaque ref only.** Only an opaque `connected_account_id` reference may be persisted; no credential, KYC state, `whsec`, key or payout instrument. Supersedes: none
- **R5 — Copy.** Wizard copy from the returned D-S9 contract; nothing invented. Supersedes: none

## Background / context

Parent [TKT-405](TKT-405-adr029a-impl-family.md). D-S11a is the ADR's sole open atom, owner backend-lead ([`:355`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L355)); D-S11 path/identity and D-S12 stage are ruled ([`:342`,`:357`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L342)); D-S13/C4 rules opaque persistence only ([`:390-392`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L390)). `/provider/join` has no Connect step at HEAD.

## Scope

- In scope: D-S11a ruling record, wizard step UI, Core/gateway wire, opaque ref carrier.
- Out of scope: provider subscription chooser implementation (405d), key custody changes, KYC ceremony changes.

### Interface boundaries consumed

- `ProviderJourneyService` — **owned by the provider-journey lane;** the wire rides the existing carrier.
- Web `/provider/join` wizard — **owned by the frontend lane;** step inserted into its existing machine.

## Implementation details

- Record D-S11a field-level contract (request/response fields, idempotency, re-entry) in the ADR or a linked ticket decision before code; this child's own Decision log names the source.
- Insert the Connect step after enrollment in the existing stage machine; "back" re-enters without creating a second Connect account (idempotent by provider ref).
- Persist only the opaque `connected_account_id` on the tenant-scoped provider; never a secret or KYC payload.
- Tests: anonymous/own-row stage reachability, idempotent re-entry, no credential in any persisted field or log.

## Plan

1. Resolve D-S11a (backend-lead); pre-flight; promote. 2. Implement wire + wizard (frontend-dev + backend-dev); commit `Refs: TKT-405e`. 3. QA gate. 4. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-26 | D-S11a is a pre-build gate | The ADR names backend-lead owner at dispatch; wire fields must not be inferred. | Implementing candidate strings from open atoms (rejected). |
| 2026-11-26 | Opaque ref only | C4 rules non-credential persistence. | Storing KYC/credential material (rejected). |

## Acceptance criteria

- [ ] **AC1 — D-S11a ruled (R1).** A linked record with the field-level contract exists; grep of this ticket's Decision log names it.
- [ ] **AC2 — Stage placement (R2).** Named wizard test asserts step after enrollment; PASS line.
- [ ] **AC3 — Idempotent re-entry (R1,R2).** Named test asserts no second Connect account on back/re-enter; PASS line.
- [ ] **AC4 — Opaque ref (R4).** Named test asserts no credential/key/KYC field in persisted row or logs; PASS line.
- [ ] **AC5 — Copy (R5).** Named test uses D-S9 copy verbatim; PASS line.
- [ ] **AC6 — No platform hop (R3).** Core test asserts tenant-sponsored Express; PASS line.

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

## Files touched (TKT-405e)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-405e-connect-onboarding-step.md | 2026-11-26 | (cut, uncommitted) |

## Risks / open questions

- D-S11a is user+backend-lead; no build until ruled.
