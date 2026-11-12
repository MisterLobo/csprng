<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316h — Stripe Connect — tenant SaaS subscriptions lane (initial integration #1)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) backend-dev (implementer); (pending) backend-testing (testing); (pending) security (QA static); (pending) backend-lead (QA code review); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) — family governor; this ticket is Slice H: the Stripe + Connect SaaS subscription build for tenant SaaS billing.
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — D12 (initial-integration row 1: Stripe + Stripe Connect — SaaS subscription billing + Connect account lane; D5/`capture_method: manual` per ADR-008; D10/D11 per-tenant secrets/RLS/webhook endpoint lifecycle); [ADR-008](../adr/ADR-008-payment-provider.md) (Stripe-only); [ADR-029](../adr/ADR-029-settlement-merchant-of-record.md) (Stripe is the ledger of record; platform revenue = B2B subscriptions); [ADR-007](../adr/ADR-007-booking-scheduling-engine.md) (manual-capture deposit flow — untouched lane).
- **Depends on:** ADR-041 (accepted), TKT-156b (Stripe adapter live pattern reference), TKT-156c (payments cutover/decommission — future family), TKT-352 (carrier), TKT-316a (billing page surface).

## Goal

Tenants can subscribe (and change plans for) themselves against the platform's SaaS offering: Stripe Connect enrolls the tenant (Standard Connect account), a Stripe `Subscription` anchors the tenant to a platform plan (`Free`/`Pro`/`Enterprise` per the tenant record's `plan` column), and the subscription lifecycle (entitlement state) is reflected back into the journey through the tenant record + the billing page — with per-tenant Transit-wrapped Stripe Connect/webhook credentials (never read raw), and every SaaS operation tenant-scoped.

## Background / context

- ADR-041 D12 row 1: Stripe + Stripe Connect — tenant SaaS billing (plan subscriptions) and provider/revenue-side payout routing. This ticket is the SaaS (subscriptions) half of that row (payout routing rides the Stripe Connect account lane added below).
- Plans today: `tenants.plan` (text, defaults `starter`/`Pro` at venue). The billing page lets a tenant flip between Free/Pro/Enterprise (“effective next cycle”; plan-only — no capture today). ADR-008's `capture_method: manual` governs booking-deposit flows — the SaaS flow does NOT inherit it (separate lane).
- This slice does NOT cut the world: Stripe payments are live only in testmode during this slice (real-money movement is TKT-156c’s cutover); the Stripe Connect account lifecycle scaffolds with `TEST_MODE=1` (or the stripe-mock binary).

## Scope

- In scope:
  - **Bun models** (`public.tenants` widen alongside `TKT-316g` — coordinate when that lands; this ticket widens `Tenant` independently only if 316g lands first — otherwise same commit as 316g; independently safe ordering required: this migration captures the steps listed here):
    - `SubscriptionID string bun:"subscription_id,nullzero,type:text"` — the Stripe Subscription id (`sub_…`), unique, nullable until the first SaaS subscribe.
    - `ConnectAccountID string bun:"connect_account_id,nullzero,type:text"` — Connect account id (`acct_…`); unique; nullable; tenant-scoped Transit cipher material per D10.
    - `LastKnownSubscriptionStatus string bun:"connect_status,nullzero,type:text"` — the last status Stripe reported (`active|past_due|canceled|incomplete|unpaid|…`); for read-only projection only; never a decision input.
  - **Migration**: Go-first chain — model → AutoMigrate dev stamp → `./cmd/migrate diff` generated `.up.sql` + `.down.sql` in the same commit; `docs/architecture/schema-erd.md` refreshed in the same commit.
  - **Transit secrets (D10 wiring, minimal funnel)**: one Transit key `csprng-saas-connect` added in the dev OpenBao; the per-tenant Connect credential (created at enrollment-time onboarding) is stored encrypted under `csprng-saas-connect::"connect_account_id:<tenant_id>"` / webhook secret (single `whsec_*`) at endpoint-creation time; **mask-only reads** — no organ path can ever pull the secret in plaintext; every call to Stripe is proxied through the core service; the webhook dedup ledger lives on the same public schema/RLS pattern as the payment ledger (tenant-bound).
  - **RPCs and paired Ops REST** per D11/ADR-041: `SaaSBillingService.EnrollConnectAccount` (bound to tenant-admin seance-session on SaaS audience class) + `SaaSBillingService.UpdateSaaSPlan(plan)` — the pair swaps the billing page’s `Free|Pro|Enterprise` projection from plain `tenants.plan` to `tenants.plan ↔ subscription.status`-kept-in-sync; Free is always allowed (free tier = no subscription; `subscription_id` empty).
  - **Entitlement**: driven by the tenant record's `plan` + `connect_status` — `past_due`/`canceled` for paid plans → read entitlement fails closed (no premium gating enforced anywhere today; this slice does NOT ship the ADR-012 enforcement; it just records it in the tenant record).
  - **Billing page wiring** — the existing billing page kicks its Free/Pro/Enterprise select present as plain client-side selection with a notice: once Connect is connected, the subscription plan flows through the live adapter; "effective next cycle" copy stays byte-identical.
  - **Unaffiliated — explicitly deferred:** entitlement middleware (ADR-012-class), auto-renewal scheduling rules, tax/FX reconciliation, the payout/Connect-onboarding helper flows (this ticket exposes Connect enrollment but NOT payout routing to providers — provider side strings deferred post-TKT-156c to keep this slice reviewable), promo codes.
- Out of scope:
  - Live (real money) Connect enrollment; webhooks delivery (→ TKT-316i); Connect webhooks beyond the enrollment/verification round-trip; the payout lane (TKT-156 family); `stripe-mock`-vs-live-testflag matrix beyond unit/test.

## Implementation details

1. New RPC on `TenantJourneyService`: `EnrollConnectAccount(EnrollConnectAccountRequest) returns (EnrollConnectAccountResponse)`; `EnrollConnectAccountRequest { string slug = 1; }`, `EnrollConnectAccountResponse { string connect_account_id = 1; }` — additive.
2. Wire-anchor REST paths on ops: `POST /v1/tenants/{slug}/billing/connect-onboard`; `POST /v1/tenants/{slug}/billing/create-subscription`; `POST /v1/tenants/{slug}/billing/update-subscription-plan`.
3. Transit wrap: one `csprng-saas-connect` OpenBao transit key; the per-tenant Connect credential lives under path `csprng-saas-connect-<tenant_id>` wrapped as data — this ticket adds the key namespace + per-tenant path; Transit MAKE/READ/DELETE stays ops-owned here.
4. `models.Tenant` Bun widening (additive): `SubscriptionID *string bun:"subscription_id,nullzero,type:text"`, `ConnectAccountID *string bun:"connect_account_id,nullzero,type:text"`, `ConnectStatus *string bun:"connect_status,nullzero,type:text"`.
5. Webhook ingress path: `POST /api/v1/webhooks/stripe/evt/<event_uuid>` — additive; not implemented in this ticket; this ticket only ensures events-land compatibility by touching `t.Webhook...` no fields.
6. Entitlement derivation (NOT enforcement): `connect_status ∈ {'active'|'past_due'|'canceled'|'incomplete'|'unpaid'}` projection only; ADR-012 stays proposed.
7. Billing-page wiring hooks remain identical in shape to /settings/tenant's — read-only display of `connect_status` mask-only onto the billing page.
8. Test fixtures: `STRIPE_TEST_MODE=1` everywhere; `stripe-mock -http-port=...` ok.
9. Honest defaults: `subscription_id` empty — `connect_status` `''`; no fake subscription created on enroll; enroll returns `connect_account_id` only.

## Acceptance criteria (pins for implementers)

- [ ] AC1 — Migration lands with the models (per Go-first chain); `.down.sql` rolls back cleanly on a scratch venue.
- [ ] AC2 — `go build ./cmd/core` exits 0; `go vet ./internal/...` exits 0; `buf generate` green.
- [ ] AC3 — SaaS subscription round-trip test suite green on a scratch venue: enroll → subscribe → plan change → status read projection; past_due → tenant record persisted; canceled → next-read projection reflects it; mask-only `connect_account_id`, suite asserts no raw id ever serializes in `getTenant` payload.
- [ ] AC4 — Admin client widen (`tenant-journey/api.ts`): `getTenant` projects `subscription_id` & `connect_status` as **`subscription_present: bool`** only (never raw); jest suite green; `npx tsc --noEmit` exits 0.
- [ ] AC5 — Venue evidence filed on this ticket's `## Verification`: Playwright pass against testmode (or stripe-mock determinism): enroll → subscribe Pro → settings flip to Enterprise → read-back asserts plan flip persisted; network log shows zero secrets in any response body.
- [ ] AC6 — Doc-integrity gate exits 0.

## Plan

1. Cut `draft`; pre-flight (security + backend-lead lanes; fix→ACCEPT; cap 10).
2. Schema + mock migration; contract regen; svc impl; ops impl; admin wiring; gates; venue replay; QA review (backend-lead, A-floor); close; Index + parent map SHA rows.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | SaaS sub lifecycle pins to the tenant record — `subscription_id` + `connect_status` nullable; sync driven by webhooks (TKT-316i feeds this ticket's consumer seam) | Subscriptions are asynchronous by nature — a write to Stripe today materializes state in the tenant record only on webhook receipt or poll; the record is the checkpoint read; sync drift tolerated because the entitlement read faces `tenants`, not Stripe. | Poll synchronously on every `getTenant` (rejected: defeats the async lifecycle and payout lane); stored in the wizard store (rejected: ADR-041 pins entitlement reads against the tenant record invariant — the carrier stays acyclic). |
| 2026-11-12 | Free tier = empty subscription, no Stripe processed — Free never triggers Connect enrollment | Free is the SaaS $0 baseline; no Stripe customer/subscription needed until the tenant flips to a paid plan; Commercial-gold-plating nothing. | Free-tier Stripe subscription synced for uniformity (rejected: creates N live subscription objects for N free tenants; violates ADR-008 minimal blast-radius). |
| 2026-11-12 | Entitlement NOT enforced anywhere in this slice — only recorded | ADR-012 (Premium Feature Gating) is `proposed`; no ADR accepted baseline for entitlement gating; this slice records status and stops there. | Enforcement here (rejected: no accepted ADR binds it; per house rules, implementation follows acceptance). |

## Files touched (plan)

`apps/core/internal/models/public.go` (widen Tenant), `apps/core/internal/journey/service.go` + contracts_draft.go (+ tests), `proto/csprng/tenant/v1/tenant.proto`, `apps/core/migrations/*.sql`, `docs/architecture/schema-erd.md` (refresh), `apps/ops/TenantJourney/*.cs` (the SaaS pair), `apps/admin/src/lib/tenant-journey/api.ts`, `apps/admin/src/app/tenant-onboard/billing/page.tsx` (wiring hook; no re-render of fields), `docs/tickets/*`, `docs/sessions/2026-11-12.md`

## Verification

To be filled per AC5.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | D12 row 1; blocked until pre-flight clears. |
