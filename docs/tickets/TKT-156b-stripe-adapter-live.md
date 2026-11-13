# Ticket: Stripe adapter live (testmode)

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-23
- **Depends on:** `docs/tickets/TKT-156a-payment-port-devfake.md` (port contract + suite to satisfy), `docs/adr/ADR-008-payment-provider.md` (Stripe-only decision), `docs/tickets/TKT-156-payment-live-money-movement.md` (parent sequencing)
- **Linked sessions:** `docs/sessions/2026-09-23.md`

## Goal

The port from TKT-156a is implemented against live Stripe APIs (testmode in staging): manual-capture PaymentIntents, deterministic refunds, provider payouts, dispute holds, and a signature-verified webhook endpoint with persistent event dedup — with the contract suite green against BOTH the dev-fake and this adapter.

## Background / context

- Port + contract suite exist (156a). This ticket is the second implementation of that contract, against Stripe testmode, per ADR-008 (PaymentIntent `capture_method: manual`, refund via cancellation saga, dispute webhooks).
- Settlement expectations: `docs/architecture/marketplace-settlement-model.md` (Transfer-vs-Payout open item 1, amount/currency rules, 48h hold, net settlement).
- Transition safety: ADR-007 A1 (verify → dedup on `event.id` → amount/currency assertion → transition; mismatch = no transition + alert), A6/§6.2 (opaque namespaced idempotency keys `booking:{id}:payment:{seq}`, never PII).

## Scope

- In scope:
  - Provider onboarding: Stripe connected-account setup per provider; resolves Transfer vs Payout (settlement §12 item 1) and records the choice.
  - `PaymentIntent` manual-capture wiring (authorize at PENDING, capture at HELD per A1 PI events `payment_intent.succeeded` / `payment_intent.payment_failed`).
  - Refund execution with deterministic idempotency keys (`refund:{payment_ref}:{seq}`), safe to retry through the cancellation saga.
  - Payouts via Transfer/Payout per the onboarding decision; dispute webhook (`charge.dispute.*`) holds payout for disputed transactions.
  - Live webhook endpoint: signature + timestamp-tolerance verification, persistent `event.id` dedup table, amount/currency assertion before transition, idempotent CAS (compare-and-swap on status) transitions.
  - Staging runs on live-testmode creds; dev-fake is never selected outside dev/test.
- Out of scope / non-goals:
  - Cutover, secret rotation, stub deletion (156c).
  - Subscription billing, tax/FX (deferred per settlement-model §8).
  - Real-funds transactions (156c first-live-transaction).

## Plan

1. Resolve connected-account model (Transfer vs Payout) with provider onboarding (TKT-050 interface); record decision + reasoning in this ticket's log.
2. Implement adapter: authorize/capture/refund/status + Stripe-Idempotency-Key pass-through derived from the deterministic refund/payment keys.
3. Webhook endpoint: verify signature + timestamp → dedup insert on `event.id` (unique constraint wins races) → assert amount/currency equals booking deposit → CAS status transition; mismatch/deny paths emit alerts, never transitions.
4. New `webhook_events` (or equivalent) dedup table via the Go-first chain: Bun model → register in `PublicModels()`/`TenantModels()` → `migrate diff` SQL (+ `.down.sql`) → model + SQL in the same commit.
5. Run the 156a contract suite unchanged against the adapter; add adapter-only tests (signature fixtures, timestamp-skew refusal, dispute-hold).
6. Stage with live-testmode keys; prove fake-unreachable in staging (env audit).

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-09-23 | Adapter is a second port implementation, no port changes to accommodate Stripe | Contract stability is the whole point of 156a; bending the port to the vendor re-couples callers | Port extensions "just for Stripe" (rejected: breaks fake/adapter interchangeability) |
| 2026-09-23 | Dedup is a persistent table with unique `event.id`, checked after verify, before mutate | In-memory dedup loses races across restarts/replicas; A1 orders verify-first so attackers cannot pollute the table | In-memory dedup (rejected: lost on restart, racy); dedup-before-verify (rejected: unauthenticated writes) |
| 2026-09-23 | Status transitions are CAS on expected-previous-state | Webhook redelivery + saga retries converge on the same transition; CAS makes double-delivery a no-op instead of a double-charge | Blind UPDATE (rejected: redelivered events could double-apply) |
| 2026-09-23 | Staging uses live-testmode creds, never the dev-fake | Staging must prove the real integration; fake-in-staging would green-light an untested adapter | Fake allowed in staging (rejected: false confidence at the cutover gate) |

## Acceptance criteria

- [ ] Contract suite from 156a green against the adapter WITHOUT modification (plus adapter-only webhook/dispute tests green).
- [ ] Manual-capture flow proven in testmode: authorize → `payment_intent.succeeded` → capture → HELD; failure event → no HELD.
- [ ] Webhook endpoint: bad signature / stale timestamp refused before any DB write; replayed `event.id` deduped (unique-violation path tested); amount/currency mismatch → no transition + alert.
- [ ] Refund retry-safe: same deterministic key returns the original refund, never a second one (testmode proof).
- [ ] Disputed transaction holds payout until dispute resolves (unit + testmode webhook proof or documented testmode gap with fake-covered logic).
- [ ] Transfer-vs-Payout resolved, recorded, and wired to provider onboarding.
- [ ] Staging env audit: `PAYMENTS_BACKEND=stripe`, testmode keys only, dev-fake unreachable.
- [ ] QA gate: `go test ./...` green + `go vet ./...` clean + coverage ≥60% for touched `internal/` packages.
- [ ] Migration-policy chain (dedup table): Bun model struct → registered in `PublicModels()`/`TenantModels()` → `migrate diff` SQL (NOT handwritten, WHY comment, `.down.sql` present) → model + SQL same commit → model fields ≡ SQL columns.

## Verification

<`go test ./...`, `go vet ./...`, coverage output; contract-suite runs against both backends; testmode dashboard refs for PI/refund/dispute events; `migrate status` showing the dedup migration applied + rollback dry-run.>

## Risks / open questions

- Settlement §12 items 2 (batch window) and 6 (dispute rule detail) may force payout-hold-by-default if product does not rule in time.
- Stripe testmode gaps (test-clock coverage of 48h holds, dispute simulation fidelity) — gaps documented, logic covered against the fake.
- Webhook endpoint needs rate-limiting/authZ review with security before staging exposure.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-13 | security (pre-flight re-review, draft-dispatch gate) | FULL re-read of the whole ticket at HEAD `7ea5020d2`; linked artifacts re-read: ADR-008 (accepted), ADR-008a (accepted by the user 2026-11-13, `bc4ebd3a`), ADR-029 (accepted by the user 2026-11-12, `fdfe26afa`; Revision 9), ADR-041 (accepted) + D11/D11.8/D12, ADR-039 round-5 D16 (`:292`), ADR-041a/041b (reviewed / proposed — not accepted), ADR-012a (accepted), ADR-007 A1, ADR-026 §8, marketplace-settlement-model §8/§12/§12.1, TKT-156a (done), TKT-156 parent, TKT-316i/316h, TKT-321e; `cmd/migrate` carries no `diff` subcommand at HEAD (up/down/fresh/status/one/up-to only) | **REQUEST-CHANGES — NOT dispatchable.** Per-criterion (house scale, floor B−): **A Context C−** (claims cite the 2026-09-23 tree; ADR-008a/ADR-029-rev9/ADR-039-D16/ADR-041 absent; settlement-model §12 item 1 cited as open though ADR-008a pinned it closed for the adopted shape; TKT-050 cited as the provider-onboarding interface — done, no Stripe interface) · **B Goal C−** (one goal decidable in the abstract, but it packages three capabilities unbuildable/unauthorized at HEAD: platform-side provider payouts, platform-side dispute-hold, and a platform webhook ingress that ADR-039 D16 assigns to TKT-316i as the ONLY Stripe ingress; "contract suite green against both" is the one coherent half) · **C Substance D+** (ACs carry no commands/exit bars/expected outputs, unlike the TKT-156a worked example; AC6 instructs re-deciding a question ADR-008a resolved (tenant-owned Standard, destination charges in the tenant's account, zero platform Transfer lane); AC5 is unimplementable on any authorized platform lane at HEAD — dispute exclusion is the tenant-side settlement lifecycle (ADR-029 I5/D4c) and `charge.dispute.*` events ride the tenant lane with no ingress until TKT-316i lands; AC9 demands `migrate diff` output, which does not exist at HEAD — the 000029 precedent is hand-transcribed SQL + WHY comment + `.down.sql` — and omits the migration-policy §1 schema-erd.md refresh) · **D Alternatives D+** (bakes superseded alternatives in as live questions: Transfer-vs-Payout still open; provider-onboarding wiring per TKT-050 (violates ADR-008a D1/D2/D7 — tenant journey owns onboarding, custom Connect UI is a future ticket); platform-side webhook amount/currency transition (duplicates TKT-316i's ingress and contradicts the ADR-008a D3 VerdictOnly custody ceiling platform-side); dedup table owned here vs TKT-316i/ADR-041 D11 public-schema pin — ownership never partitioned) · **E Deferred D+** (Risks/open questions name three items; none carries owner+trigger in Deferred-row form; settlement §12.1 item 2/6 have owners in ADR-029 (product/D-4, backend-lead/D-2) but the ticket re-poses them ownerless; "held-by-default if product does not rule in time" implicitly decides with no owner; no rate-limit/authZ review gate as an AC before staging exposure) · **F Exposure D+** (fail-closed elements exist — PAYMENTS_BACKEND=stripe selection fail-closes (156a), deny-by-default webhook AC, testmode-only keys — but the lane as written would build conduit infrastructure ADR-008a D2 forbids (platform Transfer lane for marketplace funds; platform-side provider-payout wiring) and staging exposure of an unauthenticated webhook ingress without the named security review; ADR-030/ADR-026 are not implicated). **Overall D+ — floor B− NOT met. `Status` stays `draft`; the ticket is NOT dispatched; no AC is checked.** Findings for the re-cut (not a fix applied here): re-scope against the accepted pins (SaaS/platform-lane adapter + `whsec_*` custody re-cut per ADR-008a D7/D5/D2/D3; webhook carrier = TKT-316i ingress, dedup ownership partition recorded; AC6 retired as decided; marketplace dispute/payout flow explicitly out of this lane, owned by the tenant-side settlement lifecycle); pin `## Implementation details` at the TKT-156a rigor level (port signatures, `whsec_*` custody, Transit, migration chain as hand-transcribed-with-WHY + `schema-erd.md` refresh); mechanical AC bars with exact commands; Deferred rows with owner+trigger; `<!-- Structure: docs/tickets/TEMPLATE.md -->` comment owed at first implementation act. One sentence: **dispatchable after re-cut against the accepted 2026-11-13 pins — not dispatchable now.** |
