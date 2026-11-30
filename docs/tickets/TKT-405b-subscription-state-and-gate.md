<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Subscription state mapping and provider bookability predicate (405b)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, booking, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); security (pre-flight technical); backend-qa (pre-flight lifecycle); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`

## Goal

The shared subscription-state vocabulary maps Stripe `active` and `trialing` to the composite predicate's active term, and the booking-domain provider check enforces active subscription AND authoritative KYC AND identity, so a post-onboarding lapse removes bookability immediately.

## Requirements

- **R1 — Trial mapping.** `SubscriptionStatus` maps `trialing` to the active predicate term; the current refusal at `subscription_port.go:286,674` is removed for this value only. Supersedes: none
- **R2 — Composite predicate.** Single predicate: active subscription AND KYC complete AND identity complete; trial satisfies only the subscription term. Supersedes: none
- **R3 — Gate placement.** Enforced at `bun_store.go:503-527` / `saga.go:1008-1019`, not in wizard or renderer. Supersedes: none
- **R4 — Fail closed.** Missing any input ⇒ `ErrTargetProviderUnavailable`. Supersedes: none
- **R5 — Tenant scope.** All reads use the booking's tenant scope; no cross-tenant fallback. Supersedes: none

## Background / context

Parent [TKT-405](TKT-405-adr029a-impl-family.md). ADR-029a G1/G3 ([`:485`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L485)) pins the predicate, the placement, and trial as a state of a paid plan (`trialing` currently refused in `subscription_port.go`). 405a supplies the KYC/identity resolver; this ticket consumes it.

## Scope

- In scope: subscription state mapping, the composite predicate, wiring into the provider availability read, negative tests.
- Out of scope: discovery filtering (405c), schema (405a), chooser/subscription creation (405d).

### Interface boundaries consumed

- `payments.SubscriptionStatus` — **owned by the payments lane;** mapping changed here for `trialing` only.
- 405a `ProviderEligibilityState` — **owned by 405a;** consumed read-only.
- `booking.SlotChecker`/provider availability — **owned by the booking lane;** predicate inserted at the existing check.

## Implementation details

- Extend `mapProviderStatus`-style mapping in `subscription_port.go` so Stripe `trialing` yields the same mapped active value as `active`; keep all other states closed and unknown ⇒ error.
- Define `CompositeEligibility(subState, kycState, identityState) bool` returning true only when all three are true; a single function reused by booking and 405c.
- Wire the predicate into `provider.Active` derivation at `bun_store.go:503-527`; on false, `saga.go:1008-1019` returns `ErrTargetProviderUnavailable` unchanged.
- Trial default 1 month; no other duration in code (product-ruled elsewhere).

## Plan

1. Pre-flight, promote. 2. Implement mapping + predicate (backend-dev); commit `Refs: TKT-405b`. 3. QA gate (tests, static, `A`-floor review). 4. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-26 | One predicate reused by booking and discovery | G1/G2 require the same predicate for both; split logic would drift. | Separate discovery predicate (rejected). |
| 2026-11-26 | Gate at domain provider check | Post-onboarding lapses must remove bookability; wizard-only misses them. | Wizard/render gating (rejected). |

## Acceptance criteria

- [ ] **AC1 — Trial maps (R1).** Named test asserts `trialing` maps to active; PASS line.
- [ ] **AC2 — Predicate exists (R2).** `grep -q 'CompositeEligibility' apps/core/internal/booking/*.go && echo OK` → `OK`.
- [ ] **AC3 — Composite truth table (R2,R4).** Named test covers all 8 input combinations; PASS line.
- [ ] **AC4 — Gate wiring (R3).** Named test over the provider availability check asserts unbookable ⇒ `ErrTargetProviderUnavailable`; PASS line.
- [ ] **AC5 — No wizard gate (R3).** Negative grep over wizard code for the predicate symbol → exit 1.
- [ ] **AC6 — Toolchain (R1-R5).** `cd apps/core && go build ./... && go vet ./...` → exit 0.

## Verification

```
<command>  → <exit 0 + summary>
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs ticked, Status → done> |

## Files touched (TKT-405b)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-405b-subscription-state-and-gate.md | 2026-11-26 | (cut, uncommitted) |

## Risks / open questions

- Depends on 405a's resolver contract; dispatch order must respect it.
