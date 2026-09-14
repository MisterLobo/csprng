# Ticket: Marketplace Settlement Model Design

- **Type:** docs
- **Tags:** architecture, backend, docs
- **Status:** open
- **Responsible agent:** Supervisor (direct user instruction — docs design, no subagent delegation needed)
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
| 2026-09-15 | Design doc lives in `docs/architecture/marketplace-settlement-model.md` (not a new ADR) | The user asked for a design document on settlement; an ADR is not required because the underlying provider choice (Stripe, ADR-008) and booking state machine (ADR-007) are already accepted. A reference design doc integrates those accepted ADRs without creating a conflicting ADR. | Creating ADR-020 (rejected: overkill; no new architecture decision, just synthesis of accepted ADRs into settlement design). |
| 2026-09-15 | Settlement model uses Stripe `PaymentIntent` (manual capture) for session deposits and Stripe `Invoice` + `charge` for post-session balance collection; provider payout uses Stripe `Transfer` or `Payout` API (not platform ledger only) | ADR-008 selects Stripe as primary; manual capture aligns with `HELD` state (deposit captured before confirmation). `Transfer`/`Payout` provides auditable external settlement record and avoids the platform holding provider funds indefinitely (cash-flow risk). A pure internal Percona ledger alone lacks external auditability for provider compensation. | Pure Percona ledger settlement (rejected: no external audit trail; provider compensation would rely solely on internal records, increasing trust risk). Kill Bill self-hosted (rejected: ADR-008 rejected due to JVM overhead). |
| 2026-09-15 | Provider compensation is 100% of session fee; platform retains booking fee (0–15% per tenant, configurable) and optional premium subscription revenue; settlement schedule is weekly (default) or monthly (provider-configurable) with a 48-hour hold after `COMPLETED` before payout initiation | `monetization.md` (§1, §3.1) states providers earn 100% of session fee. Weekly payout balances provider cash-flow needs with operational overhead; 48-hour post-completion hold aligns with ADR-007 refund/cancellation window (§5.1: consumer cancellation <24h = no refund, but disputes/no-shows may arise within 48h). Configurable schedule respects provider preference. | Immediate payout on `COMPLETED` (rejected: does not allow dispute/no-show assessment or refund compensation to complete; violates ADR-007 saga compensation model). No scheduling (instant) (rejected: same reason). |
| 2026-09-15 | Refund compensation for providers is handled by reducing the provider payout amount (net settlement) rather than charging the provider separately; the platform absorbs booking fee loss on full refunds | ADR-007 §3.3 (`BookingCancellationWorkflow`) processes refund via Stripe `refund`; platform booking fee revenue is returned to consumer on full refunds. Charging providers separately for refunds would break the "provider earns 100% of session fee" principle and create negative provider balances, which is operationally complex. Net settlement (payout minus refund share) is simpler and aligns with marketplace norms. | Charge-back from provider (rejected: breaks 100% session-fee promise; creates negative balances and dispute risk). Platform absorbs 100% of refund (rejected: booking fee is platform revenue; returning it on full refunds is standard practice; provider share is protected by net settlement). |
| 2026-09-15 | Subscription billing uses Stripe `Subscription` + `Invoice` for recurring provider/consumer premium subscriptions; settlement treats subscription revenue separately from session fee/payout flows | ADR-008 §3.1 defines `Subscription` for recurring service providers; premium subscriptions (`monetization.md` §3.3) apply to both consumers (unlimited bookings) and providers (featured listings, analytics). Subscription settlement is platform revenue (not provider compensation) and should be tracked separately from session-fee settlement to avoid mixing provider payouts with subscription income. | Integrate subscription billing into session fee (rejected: mixes revenue streams; makes provider payout calculation ambiguous). Self-hosted billing engine (rejected: ADR-008 rejected Kill Bill). |
| 2026-09-15 | Multi-currency support and tax calculation are deferred items (§8); design references Stripe's 135+ currencies and Paddle's MoR model but does not specify conversion rates or tax remittance engine | `monetization.md` (§7) lists multi-currency and tax as deferred open items; ADR-008 notes Stripe supports 135+ currencies and Paddle handles VAT. Specifying conversion rates or tax rules now would be speculative without jurisdiction-specific requirements. Deferring prevents design drift. | Define fixed conversion rate now (rejected: speculative; requires jurisdiction data). Design full tax engine now (rejected: no jurisdiction rules provided; ADR-008 delegates tax to Paddle as secondary). |
| 2026-09-15 | Settlement data in Percona uses schema-per-tenant (`tenant_{tid}`) tables for `settlements`, `provider_payouts`, `refunds`; settlement events published via outbox (`ADR-009`) to NATS for audit and gateway consumption; Temporal workflow histories contain only opaque `settlement_request_id` references, not PII or amounts | `architecture.md` (§4) defines schema isolation; `ADR-009` mandates outbox for atomic DB + event publish; `ADR-002` (§4) requires workflow histories to never contain plaintext PII — only L2-opaque references. Settlement amounts and provider IDs are sensitive; only opaque references go into workflow histories. | Store settlement amounts in Temporal history (rejected: violates ADR-002 privacy requirement; amounts are PII-equivalent for providers). Skip outbox for settlement events (rejected: violates ADR-009 atomicity; settlement DB update and event publish must be atomic). |
| 2026-09-15 | Premium subscription settlement uses per-tenant configurable tiers (`monetization.md` §3.3, §5); tenant admin can override tier names and pricing within platform guardrails (min/max range, 3 fixed tiers, 3-tier structure preserved) | `monetization.md` (§3.3, §5) specifies 3 fixed tiers (Free, Premium Consumer, Premium Provider, Enterprise) with per-tenant configurable pricing within guardrails. Design preserves the tier structure but allows tenant-level naming and price adjustments within the platform's min/max range. | Remove tier structure (rejected: contradicts monetization.md; breaks subscription billing contract). Allow unlimited tiers (rejected: increases Stripe integration complexity; 3-tier model aligns with ADR-008 `Subscription` design). |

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

## Risks / open questions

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
