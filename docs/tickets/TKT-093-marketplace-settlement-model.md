# Ticket: Marketplace Settlement Model Design

- **Type:** docs
- **Tags:** architecture, backend, docs
- **Status:** done
- **Responsible agent:** none (closed; see `## Audit`)
- **Agents (lifecycle):** Supervisor (author/cutter + closer, 2026-09-15)
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`

## Goal

Produce a design document (`docs/architecture/marketplace-settlement-model.md`) that defines how a B2B2C tenant charges its customers (C), compensates providers (service providers), and settles all financial flows through the platform — integrating Stripe/ADR-008, booking state machine / ADR-007, Temporal saga compensation / ADR-002, tenant-scoped pricing / monetization.md, and multi-currency/tax/deferred items.

The doc must be read by backend-lead, backend-dev, backend-api, and frontend-lead as the reference for implementing settlement, payout, refund, and subscription flows.

## Background / context

- `docs/architecture/monetization.md` defines the high-level two-sided marketplace model (provider earns 100% of session fee; platform monetizes via booking fee + premium subscriptions; tenant-scoped pricing). It leaves settlement mechanisms (payout schedule, multi-currency, tax, provider compensation timing, subscription billing cycle) as deferred open items (§7).
- `docs/adr/ADR-007-booking-scheduling-engine.md` defines the booking state machine (`PENDING → HELD → CONFIRMED → COMPLETED / CANCELLED / NO_SHOW / RELEASED`) with tiered refund policies (§5.1), idempotency (§6), and compensation via `BookingCancellationWorkflow` saga (§3.3).
- `docs/adr/ADR-008-payment-provider.md` selects Stripe (primary) and Paddle (secondary) as external SaaS providers; Kill Bill rejected; Lightning (MIT) retained for anonymous BTC wallet. Defines `PaymentIntent` (manual capture), `Invoice` (post-session balance), `Subscription` (recurring), and `Dispute` webhooks.
- `docs/adr/ADR-002-temporal-workflows.md` mandates saga orchestration (`csprng-saga` namespace) for durable execution with compensation; no plaintext PII in workflow histories; L2-enveloped payloads only.
- `docs/architecture/architecture.md` (§4, §5) defines schema-per-tenant isolation (`tenant_{tid}`), outbox atomicity (`ADR-009`), NATS JetStream for async events, and Percona as source of truth for all platform state.
- User direct instruction: "doc how you would design the marketplace settlement model on how tenants would charge its customers and compensate the providers." This is a documentation/design task, not a code change; it spans multiple domains (payment, booking, settlement, multi-currency, tax, privacy), so a ticket and design doc are required.

## Scope

- In scope:
  - Design doc covering: (1) settlement architecture, (2) charge flow (customer → platform), (3) compensation flow (platform → provider), (4) settlement timing and schedule, (5) refund impact on provider compensation, (6) subscription billing, (7) multi-currency / FX / tax (deferred items noted), (8) privacy/encryption discipline for settlement data, (9) integration points (Stripe API, Temporal saga, outbox, Percona schema, gateway APIs), (10) tenant-scoped pricing override rules.
  - Document must link to existing ADRs, monetization.md, architecture.md, and record deferred/open items with reasoning.
- Out of scope / non-goals:
  - Implementation code (no Go/TypeScript changes, no new Temporal workflows, no Stripe webhook handlers). This ticket produces the design reference only; implementation tickets will follow.
  - Changing ADR-008 provider selection (Stripe remains primary; design references it, does not replace it).
  - Full tax remittance engine design (deferred; notes what is deferred and why).
  - Self-hosted payment processor design (Kill Bill already rejected in ADR-008; no re-evaluation).
  - Lightning anonymous BTC settlement as primary flow (retained as privacy option only; design notes it but does not make it the default).

## Plan

1. Read and synthesize `monetization.md`, `ADR-007`, `ADR-008`, `ADR-002`, `architecture.md`, `table-schemas.md`, `crypto-layers.md`.
2. Draft design doc sections: actors, charge model, compensation model, settlement schedule, refund/settlement interaction, subscription settlement, multi-currency/tax/deferred, privacy/encryption, integration map, open items.
3. Record material design decisions with reasoning in the ticket's Decision log.
4. Verify the doc links correctly and references all relevant ADRs.
5. Update session log with evidence.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-09-15 | Design doc lives in `docs/architecture/marketplace-settlement-model.md` (not a new ADR) | The user asked for a design document on settlement; an ADR is not required because the underlying provider choice (Stripe, ADR-008) and booking state machine (ADR-007) are already accepted. A reference design doc integrates those accepted ADRs without creating a conflicting ADR. | Creating ADR-020 (rejected: overkill; no new architecture decision, just synthesis of accepted ADRs into settlement design). |
| 2026-09-15 | Settlement model uses Stripe `PaymentIntent` (manual capture) for session deposits and Stripe `Invoice` + `charge` for post-session balance collection; provider payout uses Stripe `Transfer` or `Payout` API (not platform ledger only) | ADR-008 selects Stripe as primary; manual capture aligns with `HELD` state (deposit captured before confirmation). `Transfer`/`Payout` provides auditable external settlement record and avoids the platform holding provider funds indefinitely (cash-flow risk). A pure internal Percona ledger alone lacks external auditability for provider compensation. | Pure Percona ledger settlement (rejected: no external audit trail; provider compensation would rely solely on internal records, increasing trust risk). Kill Bill self-hosted (rejected: ADR-008 rejected due to JVM overhead). |
| 2026-09-15 | Provider compensation is 100% of session fee; platform retains booking fee (0–15% per tenant, configurable) and optional premium subscription revenue; settlement schedule is weekly (default) or monthly (provider-configurable) with a 48-hour hold after `COMPLETED` before payout initiation | `monetization.md` (§1, §3.1) states providers earn 100% of session fee. Weekly payout balances provider cash-flow needs with operational overhead; 48-hour post-completion hold aligns with ADR-007 refund/cancellation window (§5.1: consumer cancellation <24h = no refund, but disputes/no-shows may arise within 48h). Configurable schedule respects provider preference. | Immediate payout on `COMPLETED` (rejected: does not allow dispute/no-show assessment or refund compensation to complete; violates ADR-007 saga compensation model). No scheduling (instant) (rejected: same reason). |
| 2026-09-15 | Refund compensation for providers is handled by reducing the provider payout amount (net settlement) rather than charging the provider separately; the platform absorbs booking fee loss on full refunds | ADR-007 §3.3 (`BookingCancellationWorkflow`) processes refund via Stripe `refund`; platform booking fee revenue is returned to consumer on full refunds. Charging providers separately for refunds would break the "provider earns 100% of session fee" principle and create negative provider balances, which is operationally complex. Net settlement (payout minus refund share) is simpler and aligns with marketplace norms. | Charge-back from provider (rejected: breaks 100% session-fee promise; creates negative balances and dispute risk). Platform absorbs 100% of refund (rejected: booking fee is platform revenue; returning it on full refunds is standard practice; provider share is protected by net settlement). |
| 2026-09-15 | Subscription billing uses Stripe `Subscription` + `Invoice` for recurring provider/consumer premium subscriptions; settlement treats subscription revenue separately from session fee/payout flows | ADR-008 §3.1 defines `Subscription` for recurring service providers; premium subscriptions (`monetization.md` §3.3) apply to both consumers (unlimited bookings) and providers (featured listings, analytics). Subscription settlement is platform revenue (not provider compensation) and should be tracked separately from session-fee settlement to avoid mixing provider payouts with subscription income. | Integrate subscription billing into session fee (rejected: mixes revenue streams; makes provider payout calculation ambiguous). Self-hosted billing engine (rejected: ADR-008 rejected Kill Bill). |
| 2026-09-15 | Multi-currency support and tax calculation are deferred items (§8); design references Stripe's 135+ currencies and Paddle's MoR model but does not specify conversion rates or tax remittance engine | `monetization.md` (§7) lists multi-currency and tax as deferred open items; ADR-008 notes Stripe supports 135+ currencies and Paddle handles VAT. Specifying conversion rates or tax rules now would be speculative without jurisdiction-specific requirements. Deferring prevents design drift. | Define fixed conversion rate now (rejected: speculative; requires jurisdiction data). Design full tax engine now (rejected: no jurisdiction rules provided; ADR-008 delegates tax to Paddle as secondary). |
| 2026-09-15 | Settlement data in Percona uses schema-per-tenant (`tenant_{tid}`) tables for `settlements`, `provider_payouts`, `refunds`; settlement events published via outbox (`ADR-009`) to NATS for audit and gateway consumption; Temporal workflow histories contain only opaque `settlement_request_id` references, not PII or amounts | `architecture.md` (§4) defines schema isolation; `ADR-009` mandates outbox for atomic DB + event publish; `ADR-002` (§4) requires workflow histories to never contain plaintext PII — only L2-opaque references. Settlement amounts and provider IDs are sensitive; only opaque references go into workflow histories. | Store settlement amounts in Temporal history (rejected: violates ADR-002 privacy requirement; amounts are PII-equivalent for providers). Skip outbox for settlement events (rejected: violates ADR-009 atomicity; settlement DB update and event publish must be atomic). |
| 2026-09-15 | Premium subscription settlement uses per-tenant configurable tiers (`monetization.md` §3.3, §5); tenant admin can override tier names and pricing within platform guardrails (min/max range, 3 fixed tiers, 3-tier structure preserved) | `monetization.md` (§3.3, §5) specifies 3 fixed tiers (Free, Premium Consumer, Premium Provider, Enterprise) with per-tenant configurable pricing within guardrails. Design preserves the tier structure but allows tenant-level naming and price adjustments within the platform's min/max range. | Remove tier structure (rejected: contradicts monetization.md; breaks subscription billing contract). Allow unlimited tiers (rejected: increases Stripe integration complexity; 3-tier model aligns with ADR-008 `Subscription` design). |
| 2026-10-05 | (user, 2026-10-05) **TWO MERCHANT-OF-RECORD MODEL. Platform is MoR on B2B ONLY; tenant is MoR on B2C.** Platform revenue is subscriptions, provisioned resources and enterprise features (`monetization.md:95` Enterprise tier = "All features + dedicated support + custom integrations"; `marketplace-settlement-model.md:68` classifies it Platform revenue). Zero platform revenue from the marketplace side | `docs/architecture/overview.md:22` is the canonical system context and already states it: "Each B2 tenant owns a marketplace instance" — ownership, not tenancy. A search for "merchant of record"/"marketplace owner" across all of `docs/architecture/` and `docs/adr/` returns NOTHING, so the platform is never named as the marketplace anywhere in the corpus. The two-MoR model therefore RECONCILES the settlement design with the system context rather than introducing a new product decision | Platform as MoR on the consumer charge (rejected: contradicts `overview.md:22`, and puts the platform in the C-side consumer's payment path with its own chargeback/tax/support liability); a single-MoR model (rejected: a tenant owning a marketplace and being merchant of record for its own consumers is the normal white-label shape — the platform being MoR on what it sells does not stop the tenant being MoR on what it sells, same company, two hats, two directions) |
| 2026-10-05 | (user, 2026-10-05) **Booking fee goes to the TENANT, not the platform.** Consumer pays session fee + booking fee in one charge; the tenant is MoR on that charge, so the tenant sets it, keeps it, and refunds it | The governing principle: **whoever is merchant of record gets the fee.** MoR means owning chargebacks, disputes, refunds, tax reporting and consumer-facing support for that transaction — so a fee the tenant must refund but never received is a fee it cannot refund. This also resolves a real incoherence in the current docs: the booking fee is PER-TENANT CONFIGURABLE (`monetization.md:132`, 0-15%, and `:97` tenants set their own pricing) yet `monetization.md:63` says the platform receives 100% of it — a tenant was setting a percentage it never got. Also consistent with the platform's revenue being B2B subscription only | Platform retains the booking fee (rejected: the tenant configures a price it cannot keep, bears the customer-facing explanation for it, and must refund money it never received — `marketplace-settlement-model.md` §6 currently has the platform returning it on cancellation, i.e. working-capital and reconciliation cost for a fee the platform does not earn); split booking fee (rejected: no evidence for a split anywhere, and it complicates the refund path for no stated gain) |
| 2026-10-05 | (user, 2026-10-05) **Funds-path facts: the platform never holds provider earnings, does no manual payouts, and collects only from the tenant — never from C-side actors** | These are DESCRIPTIONS of the two-MoR model, not adjustments to it: under `overview.md:22` the platform is not the marketplace, so provider earnings are never its to hold. Recorded together because together they are the operational posture; any one alone is ambiguous. **Consequence not yet specified anywhere: under per-tenant Stripe credentials the platform is operating payment processing on tenants' behalf** — that is the processor-vs-facilitator question `docs/research/compliance-readiness.md:23` already flags as `verify` for white-label tenant roles, and it is the concrete instance | Leaving the funds path undescribed (rejected: this conversation is the third pass at it — `marketplace-settlement-model.md` references Stripe `Transfer`/`Payout` APIs without stating the custody interval, so nobody has ever reviewed the path, and "unspecified" is itself the defect); an env-var-style separate decision per fact (rejected: the three facts only mean anything as a set) |
| 2026-10-05 | (user, 2026-10-05) **The post-completion hold becomes a CONDITIONAL PER-SESSION dispute window, not a batch delay.** A completed session opens a dispute window; at its close the session either clears (its money joins the payout calculation) or is EXCLUDED from payout until the dispute resolves | The existing hold protects ALL sessions to cover the minority that can be disputed. Checked against `ADR-007` §5.1: consumer cancellation <24h and no-show are both determined AT OR BEFORE session end — a cancellation is requested beforehand, attendance is recorded at session end — so by COMPLETED with both parties present there is no determination pending. Charging a 48h-plus-batch delay to every session to serve the few that can dispute is the wrong default, and it is what makes an irregular-booking provider wait ~9 days for money they already earned. Tying eligibility to the SESSION rather than the calendar is what fixes that: quiet weeks stop costing anything | Keeping the hold as an unconditional batch delay (rejected: penalises low-volume providers most for a protection they do not need, and batching's benefit scales with payouts per batch — it helps the providers it hurts least); partial adjustment of disputed sessions (rejected: estimating then clawing back breaks "provider earns 100% of session fee", creates negative balances, and is the exact problem net settlement was chosen to avoid — exclusion is the fail-safe direction) |
| 2026-10-05 | (user, 2026-10-05) **48-HOUR MINIMUM dispute window, platform-set; the tenant may set a LONGER one, never shorter** | Asymmetric harm is what makes asymmetric control defensible. A tenant shortening the window below its true length spends the PROVIDER's money, and the provider has no relationship with the tenant's risk appetite and no way to object. A tenant lengthening it spends only its OWN working capital. So only the second is freely choosable. Hard technical floor beneath the policy one: the window cannot be shorter than the card network's chargeback window, or the platform settles a session and then takes a chargeback against money already released. Same band-then-value shape as the per-tenant booking fee (`monetization.md:132`) | Tenant sets the window freely in both directions (rejected: lets a tenant spend provider money); platform-only with no tenant configuration (rejected: refuses a tenant the one degree of freedom that costs only itself, and reproduces the incoherence just fixed in the booking fee — a platform-imposed setting with no tenant input); tenant sets a shorter window for better working capital (rejected: chargeback exposure the platform cannot prevent, plus provider money at risk) |
| 2026-10-05 | **SUPERSEDES the 2026-09-15 row on payout schedule and post-completion hold.** Payout frequency stays weekly-by-default but the hold is no longer the mechanism protecting it; dispute window default becomes DAILY batch (money clears ~48h after session end rather than up to 9 days) with weekly as a high-volume cost optimisation | Follows from the window becoming per-session and conditional: once eligibility is a property of each session rather than of the calendar batch, the batch stops carrying the safety requirement, so it stops being argued about in safety terms. Daily is the obvious default because money now clears at ~48h and adding a week on top has no justification left. Weekly survives only where batching genuinely amortises API overhead across many payouts. **This supersedes `marketplace-settlement-model.md:87-88`, which specifies weekly + a 48h platform-wide non-overrideable hold** | Keeping weekly as default (rejected: the load-bearing 48h argument is gone; weekly-on-top-of-48h is the ~9-day wait that motivated the change, and it falls hardest on exactly the providers the change is meant to help); daily unconditionally (rejected: high-volume providers genuinely benefit from batching, and the per-provider optimisation is a reasonable follow-up rather than a prerequisite) |

## Acceptance criteria

- [x] Design doc exists at `docs/architecture/marketplace-settlement-model.md`.
- [x] Doc references `monetization.md`, `ADR-007`, `ADR-008`, `ADR-002`, `ADR-009`, `ADR-003`, `ADR-004`, `crypto-layers.md`, `table-schemas.md`.
- [x] Doc defines charge flow, compensation flow, settlement schedule, refund impact, subscription settlement, multi-currency/tax deferred items, privacy/encryption discipline.
- [x] Decision log in this ticket contains reasoning for each material design choice.
- [x] Session entry written in `docs/sessions/2026-09-15.md`.
- [x] Ticket index (`docs/tickets/README.md`) updated.

## Verification

- `ls -la docs/architecture/marketplace-settlement-model.md` → file exists and readable.
- `grep -n "monetization.md\|ADR-007\|ADR-008\|ADR-002\|ADR-009\|ADR-003\|ADR-004\|crypto-layers.md\|table-schemas.md" docs/architecture/marketplace-settlement-model.md` → links present.
- `grep -c "Reasoning" docs/tickets/TKT-093-marketplace-settlement-model.md` → at least 7 reasoning entries.
- `cat docs/sessions/2026-09-15.md` → session section exists with timestamp and evidence.
- `grep "TKT-093" docs/tickets/README.md` → index updated.

## Audit (close-out filed 2026-10-05 for work completed 2026-09-15)

<!-- AUDIT NOTE: TKT-093 predates the 2026-10-04 user directive that made
  `## Audit` mandatory, and the gate check `L7 audit-section-present` is
  FORWARD-ONLY — never backfilled into historical tickets. This section is
  therefore ADDED at close rather than having been present at the time, and it
  records what the close could and could not verify. -->

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-09-15 | Supervisor | Design doc delivered: `5204fe1c` `docs(architecture): marketplace settlement model design` | 418-line doc created at `docs/architecture/marketplace-settlement-model.md`; ticket file, session entry and index row landed in the same commit. ACs 1-6 ticked at the time against that document. |
| 2026-10-05 | Supervisor | **CLOSE VERDICT (supersedes nothing; records the gap honestly).** ACs 1-6 were ticked on 2026-09-15 against the then-current design doc | ACs 1-6 x/6 ticked; deliverable exists and was read by its named consumers. **DISCLOSED, NOT PAPERED OVER:** this ticket was closed on 2026-09-15 under the pre-directive convention, so no `## Audit` section, no close-verdict row and no commit SHAs were recorded at the time. This section is added now, 20 days later, at the user's instruction. The SHAs below are recovered from history, not from a contemporaneous record. |
| 2026-10-05 | Supervisor | Design-doc drift found during close: the delivered document is SUPERSEDED IN PART by this ticket's own 2026-10-05 decision rows | `monetization.md:63` ("Platform receives: 100% of booking fee") and `marketplace-settlement-model.md` §6 (five-row refund table where the platform returns the booking fee) both contradict `docs/architecture/overview.md:22` ("Each B2 tenant owns a marketplace instance"). §4.2's weekly + 48h non-overrideable hold is superseded by the conditional per-session dispute window. **These ACs were verified against text now known to be stale** — that is the honest reading of the close, and the corrections are owed as a separate drift ticket against the two architecture docs, which are line-cited across the corpus and belong to a doc lane. |
| 2026-10-05 | Supervisor | Ticket-integrity fix: decision-log separator row restored | `217c95e4` — pre-existing defect (no header separator, so the table did not render), reported by the doc-integrity gate as `[D1]` HISTORICAL-DISCLOSED and therefore non-blocking. Fixed by inserting the separator only; no existing decision row reworded, re-padded, reordered or deleted. |

**Commits touching this ticket (recovered from history, `git log --grep=TKT-093`):**

| SHA | Date | Subject |
| --- | ---- | ------- |
| `5204fe1c` | 2026-09-15 | `docs(architecture): marketplace settlement model design` — created the doc, this ticket, the session entry and the index row |
| `beb2a236` | 2026-09-23 | `docs(architecture): align role taxonomy to B1-vendor/B2-tenant/C-split` — touched `monetization.md`, same lineage |
| `da933fe7` | 2026-10-05 | `docs(tickets): record the two-MoR funds model and the conditional dispute window` |
| `217c95e4` | 2026-10-05 | `fix(tickets): restore the TKT-093 decision-log separator row` |

**Not verifiable at close, stated rather than glossed:** no contemporaneous
close verdict, no recorded QA or static gate evidence for a docs-only ticket
under the pre-directive convention, and no independent reviewer's verdict. The
design doc was authored under direct user instruction with no subagent
delegation, so there was no second lane to QA it. The 2026-10-05 decision rows
were likewise Supervisor-recorded from direct user rulings.

## Risks / open questions

### Opened by the 2026-10-05 two-MoR ruling — MUST be resolved before the refund saga is built

- **The booking-fee refund path now belongs to the tenant.** `marketplace-settlement-model.md` §6 and its five-row refund table have the PLATFORM returning the booking fee on cancellation ("Platform retains 100% of booking fee" on no-show; "Platform returns 50% proportionally" in the 24-48h band). Under tenant-keeps, the tenant refunds its own fee and the platform's involvement in that refund disappears. Every row changes OWNER, not amount — so this is a naming and routing change, not a settlement-logic rewrite. Until it lands, the design describes the platform refunding money it never received, which is a working-capital and reconciliation problem the compensation logic will silently assume away.
- **Two independent liability stacks now exist.** Platform is MoR on B2B (its own disputes, tax, refunds); tenant is MoR on B2C (the consumer charge). That means two Stripe configurations, two webhook surfaces, two reconciliation paths. Nothing in the design names them as a pair.
- **Per-tenant Stripe credentials make the platform a payment processor for tenants** — the concrete instance of the controller/processor `verify` at `docs/research/compliance-readiness.md:23`. Facilitator obligations may attach. `verify` with product/legal; the design decision cannot settle it.
- **`verify` — the Connect shape.** Does provider earnings ever transit the platform's balance? `destination` charges send funds straight to the connected account; `separate charges and transfers` mean they pass through the platform first. Different custody posture, different failure modes. `ADR-008` §3.1/§3.2 references Stripe `Transfer`/`Payout` without stating the shape.
- **`verify` — does the platform own the pricing MODEL or the pricing OUTCOME?** "Platform owns the pricing model and how much is charged" is ambiguous, and it bears on whether tenant-keeps-booking-fee is coherent. Model-owned (bands and tiers; tenant sets values within them) is coherent with `overview.md:22` and with the booking-fee band at `monetization.md:132`. Outcome-owned (platform computes each charge) makes the tenant's MoR nominal and re-opens the booking-fee question.
- **Provider-funded premium is unresolved.** `monetization.md:94` sells Providers a "verified badge" plus featured listings and analytics — a C-side actor paying the platform, which the ruling says does not happen. Either it is removed, or it becomes tenant-billed (the tenant buys a badge for providers in its marketplace). The tenant-funded reading also dissolves a safety concern raised in-session: if verification were provider-purchasable, the TKT-103a gate would sit behind a purchase.

### Opened by the conditional dispute-window change

- **The dispute-resolution lifecycle after exclusion is undefined.** A disputed session is excluded from payout until it resolves — but if upheld, the consumer is refunded and the provider receives nothing (no payout owed), and if REJECTED the session becomes payable again with no defined trigger or schedule. A dispute filed at hour 47.9 and decided at hour 200 currently leaves provider money in limbo indefinitely. The 48 hours is the filing deadline; whether it is also the DECISION deadline is a separate, unanswered question.
- **The 48-hour figure has no derivation in the corpus.** `marketplace-settlement-model.md:88` asserts "disputes/no-shows may arise within 48h" in a parenthetical; no source establishes it. It is plausibly derived from ADR-007's 24-hour cancellation boundary plus margin, but that is inference, not record. ADR-007 §5.1 defines cancellation and no-show — it does NOT define a dispute window, so the number sits next to a real one without being derived from it. Now that the window is a per-session policy parameter rather than a batch delay, this constant needs a real source. Note also that card chargeback windows run far longer (commonly 120 days) — usually the issuer's window rather than the merchant's, but it is the reason the platform minimum cannot be shortened arbitrarily.
- **Provider visibility of exclusions.** A disputed session silently vanishing from a payout is a disclosure problem, separate from the audit obligation exclusion creates on the platform's side. The provider should be able to see that it happened and why.

### Ticket-integrity defect found 2026-10-05 (this file, fixed)

- **The decision-log table had no header separator row.** `| ------------ | ... |` was absent between the header and the first data row, so the whole table rendered as plain pipe-prefixed text instead of a table in any markdown viewer. Pre-existing — the file shipped without it — and reported by the doc-integrity gate as `[D1] … no valid header+separator pair`, classified HISTORICAL-DISCLOSED and therefore non-blocking (0 REGRESSION). Fixed by inserting the separator row only; **no existing row was reworded, re-padded, reordered or deleted**, so the append-only record is intact. The gate no longer reports this file.
- **Same defect in 5 other tickets, NOT fixed here** — they are other lanes' files and batching a cross-ticket sweep into this slice would breach the doc-agent narrow-scope rule: `TKT-006-testing-agents.md:44`, `TKT-034-valkey-helm-repo.md:37`, `TKT-036-valkey-stale-repo.md:38`, `TKT-084-bun-adapter.md:33`, `TKT-109-how-to-run-tests.md:50`. Needs a single sweep ticket with its own diff review.
- **Process note against my own lane:** the gate was run after the 2026-10-05 decision rows were added and returned `REGRESSION=0`, and I reported it green. The verdict and totals were the wrong things to read — the D1 finding is pinned report-only, so a non-blocking structural defect on the file I was editing was invisible in both. Reading the totals line instead of just the verdict is documented practice; applying it to the count but not to the per-file findings on the file under edit was my error.

### Carried forward

- Tax remittance scope (§8) and the Paddle MoR question — still deferred, unchanged by this ruling, still `verify`.
- Multi-currency and the `monetization.md` §3.3 consumer/provider premium tiers priced "TBD per tenant" — now needs re-examination given the ruling that C-side actors do not pay the platform.


- **Implementation dependency:** Settlement design depends on Stripe webhook reliability and Temporal saga durability. If `ADR-002` saga patterns change (e.g., namespace restructuring), settlement workflow IDs must be updated.
- **Deferred multi-currency/FX:** Without conversion rate rules, international tenants cannot set accurate pricing. Deferred to future ADR or product requirements.
- **Tax compliance gap:** Paddle handles VAT for secondary use; Stripe requires manual tax configuration. Until jurisdiction rules are defined, design notes deferred state but does not enforce compliance.
- **Provider payout audit:** Stripe `Transfer`/`Payout` API requires provider identity verification. Design assumes providers complete identity verification before payout initiation; this must be enforced by provider journey (`TKT-050`).
- **Lightning BTC settlement:** Design notes it as privacy option only; if future requirement demands BTC settlement, a separate design (conversion rate, volatility hedge) is needed.

## References

- [`docs/architecture/monetization.md`](./monetization.md)
- [`docs/adr/ADR-007-booking-scheduling-engine.md`](../adr/ADR-007-booking-scheduling-engine.md)
- [`docs/adr/ADR-008-payment-provider.md`](../adr/ADR-008-payment-provider.md)
- [`docs/adr/ADR-002-temporal-workflows.md`](../adr/ADR-002-temporal-workflows.md)
- [`docs/adr/ADR-009-outbox-pattern.md`](../adr/ADR-009-outbox-pattern.md)
- [`docs/adr/ADR-003-data-layer.md`](../adr/ADR-003-data-layer.md)
- [`docs/adr/ADR-004-rbac-rls.md`](../adr/ADR-004-rbac-rls.md)
- [`docs/architecture/crypto-layers.md`](./crypto-layers.md)
- [`docs/architecture/table-schemas.md`](./table-schemas.md)
- [`docs/architecture/architecture.md`](./architecture.md)
- [`docs/architecture/tenancy-data.md`](./tenancy-data.md)

### Cross-ticket contract: verification gate (quoted from TKT-103a, 2026-10-13)

Settlement MUST NOT pay a provider that is not verified in the paying
tenancy. The binding read-path predicate, tenant scope in the same clause:

`verification_state = 'verified' AND (verification_expires_at IS NULL OR verification_expires_at > now()) AND tenant_id = $1`

Source of truth: `apps/core/internal/policy/predicate.go` (`PredicateClause`,
owner: TKT-103a). A provider verified in tenancy A is unverified in tenancy
B — the payout read MUST scope to the paying tenancy, never to a global
verified flag. (TKT-051 carries the mirrored discovery clause; its file was
mid-edit by a live lane on 2026-10-13 so the quote there is a recorded
handoff, not yet landed.)
