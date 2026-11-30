<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331n — D7 Step 6 profile/availability pre-booking obligation (product decision + proof)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend, architecture
- **Status:** draft
- **Responsible agent:** product
- **Agents (lifecycle):** project-manager (author/cutter); product (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); product (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

Step 6's two NOT-PRESENT-TODAY items (profile-details obligation and availability schedule-presence obligation) are decided by product and proven against the booking path: either they become enforced pre-booking gates with named carriers, or the decision that neither is an obligation is recorded with a composed proof that a provider with neither profile details nor a schedule books successfully at the first `CreateBooking`.

## Background / context

[ADR-040 D7 Step 6](../adr/ADR-040-unauthenticated-provider-intake.md#L107): (a) profile details — `/provider/profile` exists but is not a precondition on any booking-path carrier, NOT PRESENT TODAY as an obligation (owner `product`/`frontend`); (b) email verified via the click (Step 3 — owned by TKT-331i/f, not this ticket); (c) availability/booking-config — `/provider/availability` exists but no schedule-presence gate exists on the booking path (`CreationArgs.Validate` at `apps/core/internal/booking/saga.go:189-217` checks window/ref shape only, `ValidateSlot` at `saga.go:910` checks the requested window), NOT PRESENT TODAY as an obligation (owner `product`/`backend`). The TKT-103a predicate (`apps/core/internal/policy/predicate.go:22`) is the discovery-side gate satisfied by the Part-2 release write — cited, not a checklist item. Partial ownership today: TKT-331j builds profile GET/PUT transport and TKT-331i's wizard renders profile/availability stages, but neither decides whether either is a pre-booking obligation, and no ticket proves bookability without them (Steps 7–8: `BunStore.ResolveProvider` at `apps/core/internal/booking/bun_store.go:455`, `SagaService.ReserveSlot` refusal at `saga.go:986-1007`, earliest call `CreateBooking` at `proto/csprng/booking/v1/booking.proto:225`).

## Scope

- In scope:
  - Product decision (recorded in the Decision log with reasoning): profile details — obligation or not; availability schedule-presence — obligation or not. The decision names the booking-path carrier that enforces it, or records the no-obligation ruling.
  - If obligation: the gate on the booking path (named `file:function` at implementation) + tests.
  - If no-obligation: the composed proof — a provider with no profile details and no schedule reaches Step 8's first `CreateBooking` successfully (named test/command at implementation).
  - Reconcile with the landed wizard (TKT-331i renders profile/availability stages): the wizard's stage order is navigation, never a booking-path gate — recorded here so the two are not conflated.
- Out of scope / non-goals:
  - Profile storage/transport (TKT-331j) and wizard stage rendering (TKT-331i) — consumed unchanged.
  - The TKT-103a discovery predicate (cited, never rewritten).
  - Email verification (Step 3, TKT-331i/f).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Pre-booking obligation decision | Product ruling + recorded carrier or no-obligation proof | TKT-331j/i own the profile/availability surfaces themselves |
| Booking-path gate (if obligation) | Gate placement + tests | `booking/saga.go` owners own the saga; this ticket adds only the named gate |
| Bookability proof (if no-obligation) | Composed Step 7→8 run | Parent (TKT-331) owns the composed journey ACs; this ticket proves the step-6 slice |

## Implementation details

- **Decision (committed):** the product ruling is recorded in the Decision log before any code; the booking-path carrier is named there (`file:function`), or the no-obligation ruling is recorded with its proof plan.
- **Gate/proof (committed):** if obligation — the gate refuses `ReserveSlot` (`saga.go:986`) when the decided item is absent, with the generic unavailable shape; if no-obligation — a named test drives a schedule-less, profile-less `active` provider through `ResolveProvider` (`bun_store.go:455`) to a successful `CreateBooking`.
- **Boundary:** the wizard's availability stage (TKT-331i AC16/AC17) is never cited as the booking gate — wizard navigation and booking admission are different seams.

## Plan

1. Product decision recorded in the Decision log (obligation or not, per item, with the carrier or proof named).
2. Implement the gate (if obligation) or the composed bookability proof test (if no-obligation).
3. Reconcile the ruling with TKT-331i/j in the parent map (handoff line).
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./apps/core/internal/providerjourney/ ./apps/core/internal/journey/ ./apps/core/internal/authz/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./apps/core/internal/providerjourney/ ./apps/core/internal/journey/ ./apps/core/internal/authz/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Cut as the Step-6 obligation owner (product) rather than folding into TKT-331j/i | ADR-040:107 assigns both items to product owners and the audit found the surfaces built (331j transport, 331i wizard) but the obligation undecided and unproven — a decision with a proof, which neither transport ticket owns. Folding it into 331j/i would let a transport close silently decide a product obligation. | Deciding inside TKT-331j — rejected: 331j is transport, its close bar cannot carry a product obligation. Assuming obligation — rejected: the ADR says NOT PRESENT TODAY; obligation is product's to rule, not the implementer's to invent. |

## Acceptance criteria

- [ ] AC1 — Decision recorded: this ticket's Decision log carries the product ruling per item (profile, availability) with the named carrier or no-obligation proof → exit 0 (grep for the ruling rows returns ≥2).
- [ ] AC2 — Gate or proof landed: if obligation, `go test ./apps/core/internal/booking/ -run '^TestStep6ObligationGate$' -count=1 -v` → exit 0 with exactly 1 `--- PASS` line; if no-obligation, `go test ./apps/core/internal/booking/ -run '^TestStep6NoObligationBookable$' -count=1 -v` → exit 0 with exactly 1 `--- PASS` line (one of the two bars is struck as WAIVED with the ruling, never both live).
- [ ] AC3 — Wizard not cited as gate: `grep -n 'provider/availability' docs/tickets/TKT-331n-step6-profile-availability-obligation.md` (Scope/Implementation) shows the wizard recorded as navigation only → exit 0 with ≥1 match.
- [ ] AC4 — Static gate: `go vet ./apps/core/internal/booking/` run from the repo root → exit 0.

## Verification

```
AC1  grep Decision log for product ruling rows (profile + availability)  → exit 0, ≥2 rows
AC2  go test ./apps/core/internal/booking/ -run '^TestStep6(ObligationGate|NoObligationBookable)$' -count=1 -v  → exit 0, exactly 1 PASS line (the non-applicable bar WAIVED)
AC3  grep -n 'provider/availability' TKT-331n Scope/Implementation  → exit 0, ≥1 match
AC4  go vet ./apps/core/internal/booking/  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331n-step6-profile-availability-obligation.md` | draft; cut by the ADR-040 coverage audit (ruling → owner mapping in TKT-331 parent); no code, no ACs ticked |

## Risks / open questions

- A no-obligation ruling makes the wizard's profile/availability stages pure navigation; future product pressure to gate booking on them needs a new ruling, recorded here as the trigger.
- An obligation ruling touches the saga admission test (Step 7) and must not break Step 8's earliest-call proof.

## Files touched (TKT-331n)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-331n-step6-profile-availability-obligation.md | New ticket (this file) | — |
