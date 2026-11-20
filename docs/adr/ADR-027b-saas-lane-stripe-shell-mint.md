<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-027b: SaaS-lane plan selection mints a Stripe Customer, an unactivated Subscription and an unpaid first Invoice — amendment by addition to ADR-027a D12

- **Status:** draft
- **Tags:** architecture, backend, security
- **Date:** 2026-11-20
- **Linked ticket:** [TKT-316z](../tickets/TKT-316z-saas-lane-admit-and-walk.md) (open; this ADR must be `accepted` before the consuming mint lands)
- **Author:** Supervisor (cutter at the 2026-11-20 user ruling) · **Reviewers:** architect, backend-lead, security
- **Parent:** [ADR-027a](ADR-027a-saas-bootstrap-on-tenant-origin.md) (**accepted**; its D12 clause stays byte-frozen — this ADR amends it by addition only)

## Purpose

ADR-027a D12 pins that no Stripe Customer/Subscription/first-invoice is minted at the SaaS lane, on the ruling that subscription revenue rides the FA lane. The consuming build's plan-confirm seam (`apps/core/internal/journey/plan_confirm_saas.go:104-109`) refuses a confirm when the tenant row carries no subscription anchor; with no SaaS-lane mint permitted, plan selection cannot be confirmed, provisioning never starts, and the tenant never exists. This ADR settles that deadlock: the SaaS lane mints a **structural** Customer (admin email only), an **unactivated** Subscription and an **unpaid** first Invoice at plan selection — no charge, no activated entitlement — so the SaaS lane can proceed to provision. Revenue activation remains the FA lane's.

## Audience

- **architect:** owns the by-addition amendment to ADR-027a D12 and the boundary between structural shell mint and revenue activation.
- **backend-lead:** owns buildability of the plan-confirm seam wiring and the Stripe shell shape; reviews it.
- **security:** reviews the no-charge/no-entitlement guarantee, custody of the admin email on the Customer, and fail-closed denial when the shell cannot be created.

## Context

- ADR-027a D12 (`:249-258`, accepted): *"First-invoice / subscription mint / Customer/Subscription Stripe-outbound never triggers at `/complete` — subscription revenue rides the FA lane only."* The clause stays; this ADR rules a **different act** (structural shell at plan selection), by addition.
- TKT-316z R20 (`:46`) and S14 (`:183`) carry the same "never" pin into the consuming build; the plan-confirm wiring (`server.go:1480`) leaves a fail-closed seam when the platform Stripe leg is not unlocked.
- `apps/core/internal/journey/plan_confirm_saas.go:104-109` refuses without `tenants.subscription_id`; `StripeCredentialingPort.GetOrCreateCustomer` (`credentialing_port.go:186-226`) creates a Customer with tenant-id metadata only — no email; `StripeSubscriptionPort.CreateSubscription` (`subscription_port.go:291-315`) requires a payment method and resolves a sellable Price — a charged subscription, not a structural shell. No unpaid-invoice/shell seam exists at this HEAD.
- User ruling 2026-11-20 (verbatim): *"the Customer is only the admin email and the Subscription is not activated. if it is FA-lane only then the SaaS lane wont proceed and the tenant resources wont get provisioned = tenant wont exist at all"*; then: *"amend R20: mints Customer + unactivated Subscription + first invoice (unpaid)"*.

## Decision

- **D1 — At SaaS-lane plan selection (`PATCH /v1/tenants/{slug}` carrying `plan`), Core mints three structural Stripe artefacts THROUGH THE EXISTING PORT/ADAPTER LAYER — never a direct Stripe API call in the journey service or any other domain code:** a Customer carrying only the tenant's admin email (no payment method, no shipping, no address), a Subscription in an unactivated/incomplete state anchored on the tenant row (`tenants.subscription_id` gets the minted ref), and a first Invoice in unpaid/open state. No payment is collected, no entitlement is activated, no liability is settled at this act. The port seam is the ONLY carrier: the Stripe SDK stays in `internal/payments`' adapter, and every new verb this act needs is added to a port interface and implemented behind it, not called from the caller.
- **D2 — Revenue activation remains FA-lane only.** ADR-027a D12's "revenue rides the FA lane" clause stands verbatim; this ADR rules only the structural shell needed for the SaaS lane's own-row plan confirm and provisioning to proceed.
- **D3 — Fail closed.** If the Customer, unactivated Subscription or unpaid Invoice cannot be minted, the plan confirm refuses (`plan_confirm_refused` under the frozen class) and no ledger/tenant write accompanies it. The audit row is committed before the verdict, per the pinned D8 discipline.
- **D4 — The minted refs are metadata, not authorization.** The subscription ref on the tenant row is the anchor `OrdinarySaaSPlanConfirm` corroborates; it never authorizes an FA-lane act and is never a join key to `public.tenants`.
- **D5 — Port-shape gap is named, not papered over.** At this HEAD `StripeCredentialingPort.GetOrCreateCustomer` (`credentialing_port.go:186-226`) creates a Customer with tenant-id metadata only — no email parameter — and `StripeSubscriptionPort.CreateSubscription` (`subscription_port.go:291-315`) requires a non-empty PaymentMethodRef and resolves a sellable Price: a charged subscription, not an unactivated shell. Neither existing verb can express D1 as-is. The implementation MUST extend the port surface with explicit shell verbs (email-only customer; unactivated subscription; unpaid invoice) behind the adapter — never a direct SDK call at the caller, never a loosened charged-subscription verb that pretends to be a shell. The port extension follows the repo's accepted port/authority discipline (ADR-047 family).

## Alternatives rejected

- Keep the current "never mint at SaaS lane" pin (rejected — deadlock: no anchor ⇒ no plan confirm ⇒ no provisioning ⇒ no tenant).
- Have the FA lane mint the shell (rejected — FA admission does not exist before the tenant is provisioned; the user's ruling).
- Activate a paid subscription at plan selection (rejected — revenue activation is FA-lane; D2).

## Consequences

- TKT-316z R20/S14/AC20/AC26 are superseded by addition at the same cut; their bytes stay in the record.
- New Stripe shell-mint VERBS on the existing port/adapter layer are required (no such seam at HEAD — see D5); no direct Stripe SDK call at any domain caller. The shell mint rides the existing `PlanConfirm` wiring once this ADR is accepted.
- The unpaid Invoice is a structural artefact; any paid-state transition is out of scope and rides the FA lane.

## Deferred

| # | Item | Owner | Blocks | Trigger |
|---|------|-------|--------|---------|
| 1 | Stripe shell-mint port + plan-confirm wiring | backend-dev | plan confirm / provisioning | this ADR `accepted` + TKT-316z dispatch |
| 2 | Unpaid-invoice state readback at provisioning close | backend-qa | close evidence | TKT-316z QA gate |

## References

- [ADR-027a](ADR-027a-saas-bootstrap-on-tenant-origin.md) — D12 (accepted; amended here by addition).
- [TKT-316z](../tickets/TKT-316z-saas-lane-admit-and-walk.md) — consuming build; R20/S14/AC20/AC26 superseded by addition.
- `apps/core/internal/journey/plan_confirm_saas.go:104-109` — the subscription-anchor refusal.

## Review rubric

Ungraded at cut — draft; both halves owed; no grade claimed here.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-20 | Supervisor (author) | Draft cut — review owed | By-addition amendment to accepted ADR-027a D12; no implementation authorized at this status. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-20 | D1–D4 cut at `draft` | User rulings 2026-11-20; plan-confirm deadlock measured at `plan_confirm_saas.go:104-109`; accepted parent ADR amended by addition only. | Keeping the never-mint pin (deadlock); FA-lane mint (no FA tenant pre-provision); paid activation at plan selection (FA revenue pin). |
