<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-027b: SaaS-lane plan selection mints a Stripe Customer, an unactivated Subscription and an unpaid first Invoice — amendment by addition to ADR-027a D12

- **Status:** reviewed
- **Tags:** architecture, backend, security
- **Date:** 2026-11-20
- **Linked ticket:** [TKT-316z](../tickets/TKT-316z-saas-lane-admit-and-walk.md) (open; this ADR must be `accepted` before the consuming mint lands)
- **Author:** architect (authoring lane) · cut by Supervisor at the 2026-11-20 user ruling · **Reviewers:** backend-lead, security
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
- **User ruling 2026-11-20 (email source, by addition):** *"FA-lane inputs email on the Stripe Elements form at payment step"*; follow-up ruling: **no email at mint**. This supersedes the *"Customer is only the admin email"* element of the ruling above and D12 below; the Customer is minted email-less and its email is supplied only at the FA payment step.

## Decision

- **D1 — At SaaS-lane plan selection (`PATCH /v1/tenants/{slug}` carrying `plan`), Core mints three structural Stripe artefacts THROUGH THE EXISTING PORT/ADAPTER LAYER — never a direct Stripe API call in the journey service or any other domain code:** a Customer carrying only the tenant's admin email (no payment method, no shipping, no address), a Subscription in an unactivated/incomplete state anchored on the tenant row (`tenants.subscription_id` gets the minted ref), and a first Invoice in unpaid/open state. No payment is collected, no entitlement is activated, no liability is settled at this act. The port seam is the ONLY carrier: the Stripe SDK stays in `internal/payments`' adapter, and every new verb this act needs is added to a port interface and implemented behind it, not called from the caller.
- **D2 — Revenue activation remains FA-lane only.** ADR-027a D12's "revenue rides the FA lane" clause stands verbatim; this ADR rules only the structural shell needed for the SaaS lane's own-row plan confirm and provisioning to proceed.
- **D3 — Fail closed.** If the Customer, unactivated Subscription or unpaid Invoice cannot be minted, the plan confirm refuses (`plan_confirm_refused` under the frozen class) and no ledger/tenant write accompanies it. The audit row is committed before the verdict, per the audit-before-verdict discipline pinned at TKT-316z F-R20-3 (`:350`).
- **D4 — The minted refs are metadata, not authorization.** The subscription ref on the tenant row is the anchor `OrdinarySaaSPlanConfirm` corroborates; it never authorizes an FA-lane act and is never a join key to `public.tenants`.
- **D5 — Port-shape gap is named, not papered over.** At this HEAD `StripeCredentialingPort.GetOrCreateCustomer` (`credentialing_port.go:186-226`) creates a Customer with tenant-id metadata only — no email parameter — and `StripeSubscriptionPort.CreateSubscription` (`subscription_port.go:291-315`) requires a non-empty PaymentMethodRef and resolves a sellable Price: a charged subscription, not an unactivated shell. Neither existing verb can express D1 as-is. The implementation MUST extend the port surface with explicit shell verbs (email-only customer; unactivated subscription; unpaid invoice) behind the adapter — never a direct SDK call at the caller, never a loosened charged-subscription verb that pretends to be a shell. The port extension follows the repo's accepted port/authority discipline (ADR-047 family).


- **D6 — Two lanes, two Stripe accounts, two shells (user ruling 2026-11-20, verbatim: "founder lane is SaaS/Platform Stripe Account" / "FA-lane is tenant own Stripe Account").** The D1 shell is minted on the **SaaS/platform ordinary Stripe account**, with the platform-leg credential — never the tenant's Connect account. The FA lane's activation objects live on the **tenant's own Stripe (Connect) account**: the ADR-041c D2.4 / U1 `flip-mint` empty Subscription shell plus its Customer, populated/activated by explicit tenant-scope user act at the FA surface. The founder shell and the FA shell are **two distinct Stripe objects on two distinct accounts**; no credential crosses, no object is "updated" from the other lane, and neither shell is a join key to the other. The founder shell exists solely to satisfy the SaaS-lane plan confirm and to let provisioning start; it confers no entitlement. FA activation authority on the tenant account stands per ADR-041 / TKT-316g/h/i, unaltered here.
- **D7 — No cross-account handoff verb is created by this ADR.** Because the accounts are distinct, "the FA lane updates the founder's Customer/Subscription" is not a lawful act — no such credential path exists and none is introduced. Any future cross-account operation needs its own ruling + ADR-041-family amendment.


- **D8 — Supersedes D6/D7 (user correction 2026-11-20, verbatim: "youre missing the point — Founder lane mints the Customer+Subscription for tenant on the SaaS Stripe Account — then in the FA-lane payment page it's the same Customer+Subscription before changing the context to tenant Stripe Account").** It is **ONE Customer + ONE Subscription**, minted by the founder lane **on the SaaS/platform Stripe account**, carried by opaque refs on the tenant row. The FA-lane payment page operates **those same objects** while still in the SaaS-account context — it does not mint a second shell and does not switch to the tenant account for that page. The context change to the tenant's own Stripe account happens **later**, after the FA payment page has used the founder-minted objects; the shape of that later change (what migrates, what is re-created, what custody evidence) is a successor ruling and is NOT decided here. D6's "two shells / no handoff" and D7's "no cross-account operation ever" are therefore **superseded on the record** by this row: there is one pair of objects and a lane-to-lane handoff of its refs; the later context change is real but un-ruled.


- **D9 — The shell verb set and its owning ports are named (folds security F7 + backend-lead finding 1).** The shell verbs are added to the EXISTING port interfaces behind their adapters, with no direct SDK call at any domain caller: `CreateShellCustomer(adminEmail, tenantID, idempotencyKey)` on `CredentialingPort` (`credentialing_port.go:42-56`, construction `NewCredentialingPort`); `CreateUnactivatedSubscription(customerRef, planKey, idempotencyKey)` on `SubscriptionPort` (`subscription_port.go:60-81`, construction `NewSubscriptionPort`); and the unpaid-invoice verb on a newly named `InvoicePort` sibling — no invoice port exists at HEAD (backend-lead verified zero hits for `V1Invoices|InvoiceCreate|InvoiceCreateParams` in core). Construction/wiring rides `stripe_wiring.go:172-179`, `:272-278` under the existing `PlanConfirm` wiring. This widening of the port family is recorded as an ADR-047 D8-family widening under the 2026-11-20 user ruling (ADR-047:105-112 requires a named surface at a consuming lane's dispatch).
- **D10 — Shell parameterization pinned; invoice-ref persistence deferred (folds backend-lead finding 2).** The unactivated Subscription resolves the sellable Price at mint through the existing `resolveSellablePrice` (`subscription_port.go:301`), carries NO default PaymentMethod, and is created in the already-closed `SubscriptionIncomplete` status (`subscription_port.go:41`), which `ConfirmPlan` already accepts (`plan_confirm_saas.go:117-126`). The first Invoice is created open/unpaid with no payment method. Where the minted invoice ref is persisted is NOT decided here — no invoice-ref carrier exists at HEAD; it is Deferred (row 6) with owner backend-dev + backend-lead and trigger this ADR's acceptance + TKT-316z dispatch. No implementer invents a carrier.
- **D11 — Mint placement, idempotency and partial-failure replay pinned (folds backend-lead finding 3).** The shell mint runs inside `admitPlanConfirm` BEFORE the `plan_confirm_refused` verdict path (`service.go:266-285`, `:307-312`), so a mint failure returns the frozen refusal class through that exact path with the audit row committed first (`service.go:280-283`; audit-write failure → 503 at `:282`). The idempotency key namespace is the tenant row's key scoped by act (`shell-customer`, `shell-subscription`, `shell-invoice`), never a client-supplied value. On partial failure (Customer created, Subscription/Invoice fails), the mint is replay-safe by idempotency key: a replay reuses the already-created object rather than orphaning a second; any already-created Stripe object is logged by opaque ref only (no PII), and no ledger/tenant write accompanies a refused verdict.
- **D12 — SUPERSEDED by D15 (email moved to FA payment step; no email at mint); retained as record history.** The Customer's email is read ONLY from the authenticated tenant row's `Tenant.AdminEmail` (`model.go:37`), never from client input; no caller-supplied email is accepted. The email is PII: the shell verb passes it to Stripe only; the no-PII-in-logs/audit/errors discipline (`ADR-047:143`, the no-PII-in-ports discipline) applies to the new verb — audit rows, error messages and logs carry opaque identifiers only, never the email address.
- **D13 — FA-page reuse bounded; its credential unwrap un-ruled (folds security F1).** The FA-lane payment page operating the founder-minted Customer/Subscription while still in SaaS context (D8) requires an unwrap of the platform/SaaS credential. That unwrap is NOT covered by ADR-041c D5.4 (a closed tenant-account-only allowlist — "never the platform ordinary account, never an L3 key, never a SaaS-lane artifact"; `ADR-041c:120,134-135,276`). No port or site may unwrap that credential until a successor ruling plus an ADR-041-family amendment lands (Deferred rows 4 and 5). Until then D8's reuse is a contract pin only, not an implemented act; an unruled site is a highest-class defect per `ADR-041c:272,278`.
- **D14 — Ref resolution bounded to the authenticated tenant row (folds security F4).** The FA page resolves the Customer/Subscription refs ONLY from its own authenticated tenant row; no client-supplied ref is accepted, and a ref grants no credential access by itself (D4 stands).


- **D15 — Email source moved to the FA payment step (user ruling 2026-11-20; supersedes D1's "admin email" element and D12 in full).** The Customer is minted **email-less** at SaaS-lane plan selection — no admin email, no client email, no PII on the minted Customer at all. Its email is supplied **only later, by the FA user on the Stripe Elements form at the payment step**, and is attached to the **same founder-minted Customer** (D8) while still in the SaaS-account context, before the later tenant-account context change. That attach is an act on the FA payment page in SaaS context, so it rides the credential-unwrap surface D13 defers as un-ruled: **no port or site may capture or attach the email until the successor ruling + ADR-041-family amendment lands (Deferred rows 5 and 7)**. Until then this email-source pin is a contract fact only, not an implemented act. The no-PII-in-logs/audit/errors discipline (`ADR-047:143`) survives and now binds the FA-step capture: the email is passed to Stripe only; audit rows, errors and logs carry opaque identifiers only, never the address. The FA payment page resolves the target Customer ref only from its authenticated tenant row (D14 stands).
- **D16 — D9 verb set adjusted by D15.** `CreateShellCustomer` carries **no email parameter** at mint (email-less shell); the FA-step email-attach verb is not a mint verb and is named at the successor ruling, not here (Deferred row 7). All other D9 verbs and carriers stand.

## Alternatives rejected

- ~~Merging the founder (platform-account) shell with the FA (tenant-account) shell into one object (rejected — user ruling: two lanes, two Stripe accounts; no credential crosses).~~ **SUPERSEDED by D8** (user correction 2026-11-20): D8 adopts ONE Customer + ONE Subscription on the SaaS account reused by the FA payment page; the "two shells / no credential crosses" rationale no longer stands.
- Two independent shells — a founder shell on the SaaS account plus a separate FA shell on the tenant account (rejected by D8 — there is ONE Customer + ONE Subscription minted on the SaaS account and reused by the FA payment page in SaaS context).
- A subscription-only shell omitting the first invoice (rejected — the user's 2026-11-20 ruling names all three artefacts verbatim, "Customer + unactivated Subscription + first invoice (unpaid)"; the unpaid Invoice is part of the ruled shape at D1, not an implementer's option).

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
| 1 | Stripe shell-mint port verbs + plan-confirm wiring (verb set named at D9) | backend-dev | plan confirm / provisioning | this ADR `accepted` + TKT-316z dispatch |
| 2 | Unpaid-invoice state readback at provisioning close | backend-qa | close evidence | TKT-316z QA gate |
| 3 | Tenant-account side of the SAME object after the context change (FA-lane population/activation) — not a second shell | backend-dev + security | FA activation of tenant-owned Stripe objects | user ruling + ADR-041-family acceptance; never this ADR |
| 4 | Shape of the later SaaS→tenant Stripe-account context change (what migrates, what is re-created, what custody evidence) | security + backend-lead | FA payment-page context switch | successor user ruling + ADR-041-family amendment; never this ADR |
| 5 | FA-payment-page unwrap of the platform/SaaS credential to operate the founder-minted objects in SaaS context | security + backend-dev | FA payment page against founder-minted objects | successor user ruling + ADR-041-family amendment; never this ADR |
| 6 | Persistence carrier for the minted invoice ref (no such carrier at HEAD — see D10) | backend-dev + backend-lead | shell-mint wiring | this ADR `accepted` + TKT-316z dispatch |
| 7 | FA-payment-step email capture + attach verb (Stripe Elements form → founder-minted Customer in SaaS context; see D15/D16) — rides the D13 unwrap | security + backend-dev | FA payment-step email capture | successor user ruling + ADR-041-family amendment; never this ADR |

## References

- [ADR-027a](ADR-027a-saas-bootstrap-on-tenant-origin.md) — D12 (accepted; amended here by addition).
- [TKT-316z](../tickets/TKT-316z-saas-lane-admit-and-walk.md) — consuming build; R20/S14/AC20/AC26 superseded by addition.
- `apps/core/internal/journey/plan_confirm_saas.go:104-109` — the subscription-anchor refusal.

## Review rubric

R2 graded at HEAD `a1c1ca53` (post-fold). Architect verdict VOID — author self-review, user ruling 2026-11-20; only the two valid halves count. R1 history (security B / backend-lead C, REQUEST-CHANGES) is archived in the Review record below.

| Criterion | backend-lead (buildability half) | security (custody half) | The finding that sets it |
| --------- | -------------------------------- | ----------------------- | ------------------------ |
| **A — Context** | A | A− | Every tree-state reason is CITED: parent ADR-027a D12 (`:24`), TKT-316z R20/S14 (`:25`), code seams (`:26`), verbatim user ruling (`:27`); security deducted for the two MECHANIC mis-cites since fixed at promotion. |
| **B — Goal** | A | A | The decision pins shape, invariant and boundary (D1–D14); deadlock settled by addition; accepted parent byte-frozen. |
| **C — Substance** | A | A | All carrier/reachability claims verified against the tree; new shell verbs expressible behind named ports; invoice port honestly deferred (row 6); fail-closed + PII + ref scoping correct. |
| **D — Alternatives** | A | A | Stale "merge shells" struck with rationale invalidation (SUPERSEDED by D8); two-shell + subscription-only rejections added, all with reasons. |
| **E — Deferred** | A | A | Rows 1–6 each carry owner + trigger; unwrap/context-change rows explicitly deferred to successor rulings. |
| **F — Exposure** | A | A | Fail-closed throughout: refusal + audit-first + 503, no unwrap until ruled, refs from authenticated row only, email Stripe-only/no logs, no charge/entitlement. |

**Halves and overall grade:** `backend-lead — buildability half — A` · `security — custody half — A−`. **Overall: A−** (the lowest half grade; the floor is B−). Both valid halves returned ACCEPT at HEAD `a1c1ca53` with this fold discipline preserved in the file's audit trail.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-20 | Supervisor (author) | Draft cut — review owed | By-addition amendment to accepted ADR-027a D12; no implementation authorized at this status. |
| 2026-11-20 | architect | **VOID — self-review** | Architect is the authoring lane and never reviews its own work (user ruling 2026-11-20); this verdict does not count toward the loop. |
| 2026-11-20 | security | REQUEST-CHANGES (B) | 7 findings: unwrap gap, Deferred rows, email PII, ref source, stale alternative, D8-discipline ambiguity, port-family widening — folded at D9–D14 + Deferred + Alternatives. |
| 2026-11-20 | backend-lead | REQUEST-CHANGES (C, below B− floor) | 6 findings: unnamed invoice port, unpinned parameterization/persistence, mint placement/idempotency/partial failure, Deferred context-change row, email source, subscription-only alternative — folded at D9–D13 + Deferred + Alternatives. |
| 2026-11-20 | Supervisor (author) | Fold R1 landed — resubmit owed | Findings addressed by addition at this HEAD; both valid halves re-review owed here before ACCEPT. |
| 2026-11-20 | backend-lead | **ACCEPT (R2, A throughout)** | All six R1 findings ADDRESSED with file:line evidence; no new defects; D8 supersession chain + Deferred repair coherent. |
| 2026-11-20 | security | **ACCEPT (R2, A− lowest)** | Six of seven R1 findings ADDRESSED; one non-blocking MECHANIC residual (D3 mis-cite) — fixed at promotion. No fail-open/PII leak. |
| 2026-11-20 | Supervisor (author) | **Promoted draft → reviewed** | Both valid halves ACCEPT at `a1c1ca53`; two MECHANIC citation fixes applied (D3 → TKT-316z F-R20-3; D12 → ADR-047:143). User acceptance still gates implementation. |
| 2026-11-20 | Supervisor (author) | **Material change by user ruling — R3 re-review owed** | Email source moved to FA payment step (D15/D16; D1 element + D12 superseded by addition); two valid halves re-review at the new HEAD before acceptance. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-20 | D1–D4 cut at `draft` | User rulings 2026-11-20; plan-confirm deadlock measured at `plan_confirm_saas.go:104-109`; accepted parent ADR amended by addition only. | Keeping the never-mint pin (deadlock); FA-lane mint (no FA tenant pre-provision); paid activation at plan selection (FA revenue pin). |
| 2026-11-20 | **D6/D7 cut by addition — two lanes, two Stripe accounts, two shells** | User ruling 2026-11-20 verbatim: "founder lane is SaaS/Platform Stripe Account" / "FA-lane is tenant own Stripe Account"; the founder shell is platform-account only, the FA shell is tenant-account only; no cross-account update verb is created | Single merged shell across accounts (rejected — no credential path crosses); cross-account handoff in this ADR (rejected — needs ADR-041-family ruling) |
| 2026-11-20 | **D8 — supersedes D6/D7: one Customer + Subscription minted on SaaS account, used by FA payment page in SaaS context, context change to tenant account later** | User correction 2026-11-20 verbatim; D6/D7 read as two independent shells — wrong; superseded by addition, not erased | Two shells (rejected — same objects in both lanes); no handoff (rejected — FA page uses founder-minted refs) |
| 2026-11-20 | **Fold R1 — review findings folded by addition (D9–D14, Deferred 4–6, Alternatives); architect review void per user ruling** | Valid reviewers = backend-lead (C) + security (B), both REQUEST-CHANGES; architect is author and never self-reviews (user ruling 13:25); every residue carries owner+trigger | Ignoring findings (blocks loop); relying on the architect verdict (forbidden by user rule) |
| 2026-11-20 | **Fold R2 — D3 reference corrected to "parent ADR-027a D8 / TKT-316z F-R20-3"** | This ADR now has its own D8 (the supersession row); a bare "D8 discipline" was ambiguous and all reviewers flagged it | Leaving an unresolvable reference (re-review would reject) |
| 2026-11-20 | **Fold R3 — stale "merge shells" Alternative struck as superseded by D8; two-shell + subscription-only alternatives rejected** | :46 rejected exactly what D8 adopts; kept visible with strike-through and added the correct rejections rather than erasing the byte | Deleting the stale byte (erases the review trail) |
| 2026-11-20 | **R2 ACCEPT by both valid halves → promoted `reviewed`** | backend-lead ACCEPT (A throughout), security ACCEPT (A− lowest), both at HEAD `a1c1ca53`; architect verdict void per user ruling; floor B− met; final `accepted` is user-only | Keeping `draft` after dual ACCEPT (blocks the loop); self-review by architect (forbidden) |
| 2026-11-20 | **MECHANIC citation fixes: D3 → TKT-316z F-R20-3; D12 → ADR-047:143** | Verified against record: ADR-027a D8 (`ADR-027a:210`) is the `tenant_{tid}.orgs` sentinel, not audit-before-verdict; ADR-047 D6(c) (`:96`) is the no-PAN bar, no-PII discipline is at `:143`; both were reviewer-prescribed non-blocking residuals | Re-citing to ADR-027a D8 or ADR-027 D8:303 (wrong rule — sentinel / two-origin); leaving wrong cites (reviewer residual) |
| 2026-11-20 | **D15/D16 — email source moved to FA payment step (no email at mint); supersedes D1 email element + D12; D9 verb adjusted** | User ruling verbatim "FA-lane inputs email on the Stripe Elements form at payment step" + follow-up "no email at mint"; email capture rides the D13-deferred unwrap surface, so pinned as contract and deferred for implementation; PII discipline survives at the FA step | Admin email at mint (rejected — user ruling); two independent shells (rejected — D8); email input at mint (rejected — no email at mint) |
