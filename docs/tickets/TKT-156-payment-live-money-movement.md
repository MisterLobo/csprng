# Ticket: Live money movement on Stripe (parent)

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-23
- **Depends on:** `docs/adr/ADR-008-payment-provider.md` (provider decision: Stripe-only)
- **Linked sessions:** `docs/sessions/2026-09-23.md`

## Goal

Live money movement on Stripe with a safe stub-to-live path: deposits authorize/capture via `PaymentIntent` manual capture, refunds/disputes/payouts execute against Stripe testmode-then-live, and the deterministic dev-fake used during build is fully decommissioned before prod handles real funds. Done = all three phase children closed.

## Background / context

- Provider decision is settled: ADR-008 (Stripe ONLY; Paddle/Lightning/Kill Bill rejected). This group implements it.
- Settlement expectations: `docs/architecture/marketplace-settlement-model.md` (manual-capture deposit at HELD, 48h post-COMPLETED payout hold, net settlement, per-tenant schemas).
- Webhook/transition rules: ADR-007 §2.3 + 2026-09-22 audit appendix A1 (PaymentIntent events, verify-before-mutate, amount assertion), A6 + §6.2 (opaque idempotency keys, never PII).
- Stub boundary being replaced: TKT-125 Phase 0 ships the booking state machine (PENDING → HELD → CONFIRMED) with a deposit-step stub — no real funds move. This group owns everything from that stub boundary outward.
- Schema rule: any new tables (e.g. webhook event-dedup) honor `docs/architecture/migration-policy.md` Go-first chain (Bun model → register → `migrate diff` SQL → model + SQL in the same commit).

## Scope

- In scope:
  - Phase map below (a → b → c, strictly sequenced).
  - Contract-first integration: port, dev-fake, Stripe adapter, cutover.
- Out of scope / non-goals:
  - Subscription billing cycles, tax/FX rules (deferred per settlement-model §8; Stripe-dashboard-level only if trivially needed for provider onboarding).
  - Booking-state-machine changes (ADR-007/TKT-125 own the machine; this group only drives its payment edges).
  - Frontend checkout UX (separate surface work).

## Plan

1. **Phase a (TKT-156a)** — payment port + deterministic dev-fake; contract suite green against the fake; no live credentials anywhere.
2. **Phase b (TKT-156b)** — Stripe adapter live behind the port; live-testmode creds in staging; webhook endpoint + dedup table; contract suite green against BOTH implementations.
3. **Phase c (TKT-156c)** — cutover + decommission: secrets rotated in, stub deleted, prod refuses to boot without live config, first live transaction verified with rollback plan.
4. Parent closes only when 156a + 156b + 156c are all `done` (decomposition rule).

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-09-23 | Port-before-adapter, three strict phases (a→b→c) | Booking flows must be buildable/testable with zero live credentials (PCI + leak risk); the contract suite is the only artifact both implementations share, so it gates every phase transition | Direct-to-Stripe build (rejected: live keys in dev, untestable timers, no rollback story) |
| 2026-09-23 | Stripe-only inherits ADR-008; no provider abstraction for multi-provider futures | ADR-008 already rejected all alternatives; a generic multi-provider port invites speculative design | Provider-agnostic billing interface (rejected: speculative generality against a settled ADR) |
| 2026-09-23 | Cutover must be announced, monitored, reversible — never silent | First-live-funds is the highest-blast-radius event in this group; silent flips hide failures until reconciliation | Silent config flip (rejected: undetectable partial failure, no rollback trigger) |
| 2026-11-12 | User ruling (approve path branch A): revise the devfake tier — replace it with the official `stripe-mock` v0.206.0 binary (`github.com/stripe/stripe-mock`) for test fixtures; the port contract is unchanged; the adapter lane is unchanged | The fake shadowed Stripe semantics with bespoke `fake:success:` prefixes; the official simulator covers the same lifecycle against a real API shape without a bespoke substitute; subticket TKT-156d carves the substitution as a scoped ticket | Keeping the fake (rejected: hides the drift between fake fixtures and Stripe test semantics at branch to make the change surgical instead of reopening 156a's landed history) |

## Acceptance criteria

- [x] TKT-156a `done` (port + dev-fake + contract suite, no live creds).
- [x] TKT-156b `done` (Stripe adapter live-by-construction; contract suite green on both implementations) — closed 2026-11-14 at `3609b304`+`21b5be67` (the A-2 broaden; `Refs: TKT-156b`); close verdict `A`, token `grade A` (QA-stage code review `3609b304`; re-gate 2026-11-14). Staging was never the venue for testmode evidence — ruled out 2026-11-13 (native dev servers admissible); the live testmode round-trip `Deferred` (v) was deferred post-close by user ruling 2026-11-14 (the pinned authorize path does not exist at HEAD; evidence moves to the consuming deposit lane, TKT-307c). The webhook-dedup leg is TKT-316i’s (not 156b’s) and stays open there.
- [ ] TKT-156c `done` (stub decommissioned, prod boot-gated, first live transaction verified + rollback exercised or documented).
- [ ] No phase started before its predecessor's ACs were met (sequencing audit in child decision logs).

## Verification

<Ticket-group only: `git show --stat` of the draft commit; per-phase evidence lives in children.>

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | backend-lead (closer of TKT-156a) | Child TKT-156a closed at commit `929a8b2f704a37dec635912a01cd573d538fabe9` (`feat(payments): payment port + deterministic dev-fake`); parent AC1 flipped `- [ ]` → `- [x]` in the same close commit; README index row `open` → `done` mirrored | Child row 1 (TKT-156a) is `done` — close verdict `CLOSE — grade A carries` (QA-stage code review 2026-11-06, backend-lead). NOTE (append-only record, no row rewritten): this parent carries NO `## Child map` table — the phase sequencing lives in `## Plan` (a → b → c) and the close bars live in `## Acceptance criteria`; the child-map flip requested for this close is discharged by this Audit row plus the AC1 tick, not by an added Child-map table (inventing one now would retro-fit structure the ticket never had). Child TKT-156b (Stripe adapter) and TKT-156c (cutover) remain `draft`; this parent stays `draft` — it closes only when 156b and 156c are done. Caveat inherited from the child close (recorded, not waived): the child's repo-wide `go test -tags=devfake ./...` bar is foreign-lane red (`internal/server`, dirty sibling-lane test files) and was closed with that caveat on the ticket's Audit row; the child's payments package is green and untouched. TKT-156b sequencing also gated by the 2026-11-12 user ruling (TKT-156d re-framed behind 156b; stripe-mock substitution deferred) — see `docs/sessions/2026-11-12.md`. |

| 2026-11-14 | Supervisor (parent close of TKT-156b handoff) | TKT-156b (Phase b) closed at `3609b304` + `21b5be67` (the A-2 broaden amendment: construction made flavor-agnostic; the `sk_live_` refusal deleted per the user’s 2026-11-13 A-2 ruling; adapter stays fail-closed on missing/placeholder config; cut over to live capability for TKT-156c). Both halves ACCEPT (security A−, backend-lead A−) with zero blockers; QA re-gate 2026-11-14 green (82.4% coverage; repo-wide red recorded foreign-lane, never claimed); QA-stage code review `grade A` (backend-lead). | Phase b is done by the close conditions (ACs ticked, gates green, grade A). The live testmode round-trip (v) was deferred post-close by user ruling 2026-11-14 (option (a)) — no authorize-driving deposit lane exists at HEAD; TKT-307c is the named owner; evidence pastes there. The webhook/dedup and ingress legs remain with TKT-316i (`draft`); Phase c (TKT-156c) is unblocked by this close (its dispatch is still a separate user ruling); the parent remains `draft` pending 156c. Caveats inherited unchanged: contract bar green only on stub transports; the live testmode verification path remains unexecuted pending the custody wiring + consuming lane. |

## Risks / open questions

- Stripe connected-account model per provider (Transfer vs Payout) — settlement-model §12 open item 1; must be resolved inside 156b, blocks payout wiring.
- Batch settlement window + dispute-hold rule (§12 items 2, 6) — 156b scope; if unresolved, payouts ship held-by-default.
- Test-clock availability in Stripe testmode determines how much timer-travel the contract suite can assert live vs fake-only.
