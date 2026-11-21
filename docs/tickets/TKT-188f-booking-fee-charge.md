<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-188f — Apply the persisted booking fee at charge time in the booking saga (production wiring)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security, booking
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); (pending) backend-dev (implementer — saga charge composition + wiring); (pending) backend-testing (testing); (pending) security (QA static + money-path review); (pending) database-lead (QA — settlement/isolation data path); (pending) backend-lead (QA code review, `A` floor; closer)
- **Created:** 2026-11-22
- **Linked sessions:** `docs/sessions/2026-11-21.md`, `docs/sessions/2026-11-22.md`
- **Parent:** [TKT-188](TKT-188-booking-crud-saga.md) — booking family governor; this sibling owns the **charge-time application** of the booking fee, which TKT-316f explicitly defers.
- **Depends on:** [TKT-316f](TKT-316f-booking-fee-schema-and-live.md) — persists `fee_application` / `fee_kind` / `fee_value` on the tenant row and validates them, with charge-time application named out of scope at its `:20` and `:70`; [TKT-156b](TKT-156b-stripe-adapter-live.md) — the universal Stripe adapter implementing the `AuthorizeDeposit` / `CaptureDeposit` port, `done`.
- **Linked ADRs (cited, never edited by this ticket):** [ADR-008](../adr/ADR-008-payment-provider.md) — Stripe-only, `capture_method: manual`; [ADR-008a](../adr/ADR-008a-connect-adoption-tenant-marketplace.md) — Connect adoption, D2 "platform is never a conduit", D5 destination charges inside the tenant's account; [ADR-029](../adr/ADR-029-settlement-merchant-of-record.md) — D1 two MoR legs, D2 tenant keeps the booking fee, I1/I2/I4b; [ADR-012e](../adr/ADR-012e-enterprise-standard-cadence-artefacts.md) — cited by the brief; note it pins the Enterprise standard-cadence artefact enumeration, **not** a fee band. The fee band is the platform guardrail `monetization.md:132` (booking fee 0%–15%) cross-checked in ADR-029 D-7; no band figure is invented here.
- **Migration policy:** read before implementation — [migration-policy.md](../architecture/migration-policy.md). This ticket is expected to be **schema-free** (the fee columns already land under TKT-316f); any schema drift found at dispatch is a STOP-and-escalate event, not an in-flight model edit.

## Goal

When this ticket is done, the booking fee a tenant configures under TKT-316f is **actually applied at charge time** in the booking saga: the saga reads `fee_application` / `fee_kind` / `fee_value` from the persisted tenant row at charge, composes the fee-inclusive money using a product-pinned commission/surcharge math, and drives the existing `AuthorizeDeposit` / `CaptureDeposit` port so the amount the booker pays, the amount the A1 assertion expects, and the amount a refund returns are one consistent figure. Missing or malformed config refuses the charge fail-closed; the platform never books a marketplace fee as its own revenue and never becomes a funds conduit. A no-infra fake path proves all of it hermetically; live Stripe/production wiring is gated on an explicit user word and is not performed by this cut.

## Requirements

- **R1 — Charge-time config authority.** The fee inputs at charge time are exactly the TKT-316f-persisted tenant-row fields `fee_application` (`commission`|`surcharge`), `fee_kind` (`percent`|`fixed`), `fee_value` (decimal string, `^\d{1,9}(\.\d{1,2})?$`, max `999,999,999.99`, storage `numeric(11,2)`, percent `0.00`–`100.00`). They are read from the store in the tenant scope of the booking, never from a webhook body, a client request, an env default, or a second config copy. Supersedes: none.
- **R2 — Fee-bearing direction is pinned or Deferred, never invented.** The commission-vs-surcharge charge-time arithmetic and the charge trigger point are product decisions: they must be recorded as a product ruling or remain the named Deferred D-F1/D-F2 below. No implementer chooses a money-bearing direction. ADR-029 D1/D2 pins the MoR allocation (tenant is MoR on B2C and keeps the fee) but does **not** pin the charge-time formula; ADR-008a D2/D5 forbids a platform-side application fee or conduit. Supersedes: none.
- **R3 — Fail-closed on missing or malformed config.** An absent tenant fee row, an unknown application/kind, a malformed or out-of-bound `fee_value`, or a percent above 100 refuses the charge deterministically. There is no fallback to "no fee", no zero-fee default, and no clamping to a bound. Supersedes: none.
- **R4 — No new denial class.** Fee failures reuse the package's existing refusal surface (validation/unavailable/amount-mismatch as appropriate at that seam); they do not add a new public error code, status, or edge denial vocabulary. Supersedes: none.
- **R5 — Mask-only audit and logs.** Audit rows, alerts, and logs carry stable reason codes and opaque tenant/booking ids only. `fee_value`, the derived fee amount, the charge amount, currency, and any customer data are never rendered. Supersedes: none.
- **R6 — A1 assertion parity.** Because ADR-008 uses `capture_method: manual` and ADR-007 appendix A1 verifies the money before `PENDING → HELD`, the server-resolved `ExpectedDeposit` the assertion compares against must be the fee-inclusive expected amount once a surcharge applies. A mismatch still transitions nothing and still alerts; no fee path may bypass verify-before-mutate. Supersedes: none.
- **R7 — Refund parity and one-key discipline.** Every path that returns a deposit (consumer cancel out of HELD, provider reject, Timer-B expiry) refunds exactly what the booker actually paid, fee included where a surcharge applied. The refund idempotency key stays one per deposit with no reason encoded in it, so racing paths cannot double-refund. Supersedes: none.
- **R8 — Seam boundary: the port and adapter stay fee-agnostic.** This ticket consumes `PaymentPort.AuthorizeDeposit`/`CaptureDeposit` with already-composed money; it does **not** add fee fields to those request structs and does **not** add a provider-side application-fee parameter or a Stripe Product/Price artefact. Fee composition belongs to the saga side; the universal adapter's credentials-only construction (TKT-156b) stays unchanged. Supersedes: none.
- **R9 — Two running modes, both exercised.** A no-infra dev/test mode runs the fee math against the fake `PaymentPort` and a fake store with no DSN and no Stripe account, and is fail-closed against production (explicit opt-in only). A prod mode exists against the real per-tenant adapter behind the same port seam; live-money exercise is a Deferred wiring gate (D-F3), not a draft-time claim. Supersedes: none.
- **R10 — Documentation integrity at close.** The read-only doc-integrity gate is green with zero REGRESSION findings at close. Supersedes: none.

## Background / context

- TKT-316f persists the fee config on the tenant row (`fee_application`, `fee_kind`, `fee_value`) with fail-closed core validation and states plainly that "adding this widen has no effect on the charge pipeline — the fee's application at booking time is explicitly out of scope for this ticket" (`:20`, `:70`). The user ruling that cut this ticket supplies the missing half: apply it at charge time, in the booking saga.
- **Charge-time apply point (measured at HEAD, read-only).** Today there are **no production callers** of `AuthorizeDeposit` or `CaptureDeposit` anywhere in `apps/core`: the only implementations are `apps/core/internal/payments/stripe_adapter.go:237` (`AuthorizeDeposit`, `PaymentIntentCreateParams.Amount` at `:242`, `Currency` at `:243`, `CaptureMethod: "manual"` at `:244`) and `:280` (`CaptureDeposit`, `AmountToCapture` at `:295`), plus the build-tagged fake `apps/core/internal/payments/devfake.go:98`/`:144`. The port is declared at `apps/core/internal/payments/payments.go:14` with `AuthorizeRequest` at `:24-30` and `CaptureRequest` at `:41-47` — none carries a fee field. The booking saga's own `PaymentPort` (`apps/core/internal/booking/saga.go:319`) is currently **refund-only**, wired by `WithPaymentPort` at `:740-742`. The charge trigger and fee composition are therefore the new seam this ticket must build, not an edit to an existing charge call.
- **Protected seams nearby.** The verified-signal path asserts money at `apps/core/internal/booking/payment.go:337-381` (`ExpectedDeposit` at `:340`; amount mismatch at `:370`; currency mismatch at `:376`) before the only mutation (`PENDING → HELD` at `:387`). Refund settlement is centralized at `apps/core/internal/booking/settlement.go:175` (`settleRefund`), `:249` (`RefundIdempotencyKey`), `:256` (`RefundRequestFor`), with Timer-B driving it at `saga.go:453-454`.
- **Money ruling context, cited not re-derived.** ADR-029 is `accepted` (header; user 2026-11-12 `fdfe26afa`) and pins two MoR legs (D1: platform B2B, tenant B2C) and that the tenant keeps the booking fee (D2). ADR-008a is `accepted` (user 2026-11-13) and pins that the platform is never a conduit (D2), destination charges live inside the tenant's account (D5), and rejects direct charges with application fees (`:94`). The charge-time arithmetic that reconciles "commission" with ADR-008a's no-platform-application-fee posture is **not** pinned by any accepted ADR and is recorded as Deferred D-F1, not asserted here.
- **Session provenance:** 2026-11-21 session records the fee semantics reconciliation; 2026-11-22 session records TKT-316f's dispatch and the deposit-amount stub that names this charge sibling as a future home.

## Scope

- In scope
  - **Fee composition at charge time** in `apps/core/internal/booking/` (new saga-side charge/composition step): read the persisted tenant config in the booking's tenant scope, derive the fee-inclusive money under the product-pinned rule, and hold that decision in one place.
  - **Charge wiring**: drive the existing `PaymentPort.AuthorizeDeposit` / `CaptureDeposit` from the booking saga at the product-pinned trigger, under ADR-008's manual-capture two-phase model; the fake port is the default test/prod-wiring seam.
  - **A1 parity** at `apps/core/internal/booking/payment.go:337-381`: the server-resolved expected deposit reflects the fee-inclusive charge so verify-before-mutate stays true.
  - **Refund parity** through `apps/core/internal/booking/settlement.go:175`/`:249`/`:256` and the saga's refund callers, preserving one key per deposit.
  - **Fail-closed config handling, mask-only audit, no new denial class** at every new seam.
  - **Tests**: hermetic fee-math, config-failure, A1-parity, refund-parity, audit-mask and seam-boundary specs on the fake adapters; scoped build/static/hygiene gates.
- Out of scope / non-goals
  - **No config schema change**: no new column, model, migration, or ERD edit — TKT-316f owns `fee_application` / `fee_kind` / `fee_value` and their validation.
  - **No Stripe Product/Price artefact for the fee**: no `V1Products`/`V1Prices` calls, no fee as a separate line item; the fee composes into the single deposit charge under the product-pinned rule.
  - **No settlement-model change**: no edit to ADR-029, ADR-008/008a, ADR-012e, `marketplace-settlement-model.md`, `monetization.md`, or payout/dispute/eligibility mechanics.
  - **No new provider-side fee parameter** and no change to the universal adapter's credentials-only construction (TKT-156b) or its request struct fields.
  - **No live money, no production wiring, no push** at draft; the ACs exercise fakes only.
  - **No fee-band enforcement change**: `monetization.md:132`'s 0%–15% guardrail is noted as product's, not re-pinned or newly enforced here.
- Boundary statements for consumed interfaces
  - TKT-316f owns the **config shape, persistence and validation**; this ticket owns only the **charge-time read and money composition** from those already-validated fields — it neither rewrites nor re-validates the config contract, but it must still refuse fail-closed if the stored value is missing or malformed at read time (R3).
  - TKT-156b owns the **universal adapter and port signatures**; this ticket consumes `AuthorizeDeposit`/`CaptureDeposit` unchanged with composed money and does not touch `apps/core/internal/payments/**` request structs or adapter parameters.
  - ADR-007/A1 owns **verify-before-mutate**; this ticket keeps its ordering intact and only aligns the expected amount (R6).
  - ADR-029/ADR-008a own **MoR allocation and the no-conduit posture**; this ticket implements inside those bounds and does not re-litigate them.

## Implementation details

1. **Apply point (authorize side).** `apps/core/internal/payments/stripe_adapter.go:237` `(*StripePort).AuthorizeDeposit`; the money on the wire is `PaymentIntentCreateParams.Amount` at `:242`, `Currency` at `:243`, `CaptureMethod: "manual"` at `:244`. This ticket supplies the already-composed fee-inclusive `AuthorizeRequest.AmountMinor` (`apps/core/internal/payments/payments.go:24-30`) from the saga; it adds no provider fee parameter at `:242`-`:244`.
2. **Apply point (capture side).** `apps/core/internal/payments/stripe_adapter.go:280` `(*StripePort).CaptureDeposit`; `AmountToCapture` at `:295` must equal the authorized fee-inclusive amount. The saga drives this call at the product-pinned trigger (D-F2), never from a client-supplied amount.
3. **Composition seam.** New saga-side code in `apps/core/internal/booking/` reads the tenant config through the existing `Store` seam in the booking's `kid` scope (the same discipline as `payment.go:294-297`, where tenant scope comes from the edge, never the payload). One function owns commission/surcharge × percent/fixed arithmetic on integer minor units with explicit rounding pinned by the product ruling (D-F1); no Go float crosses the money boundary.
4. **Port boundary.** `PaymentPort` at `payments.go:14`; `AuthorizeRequest` at `:24-30`; `CaptureRequest` at `:41-47`. This ticket **does not** add a `Fee*` field to either struct — the port stays fee-agnostic and the adapter stays universal per TKT-156b. Boundary proof bar: no `fee_application`/`fee_kind`/`fee_value` token in `apps/core/internal/payments/**` outside tests.
5. **A1 parity seam.** `apps/core/internal/booking/payment.go:340` `s.store.ExpectedDeposit(...)` must return the fee-inclusive expectation; the mismatch branches at `:370-381` and the transition at `:387` stay exactly ordered (alert + row-F audit before refusal, transition only after every check). No bypass path is added.
6. **Refund mirror seam.** `apps/core/internal/booking/settlement.go:175` `settleRefund`, `:249` `RefundIdempotencyKey` (`booking:{booking_id}:payment:deposit-refund`), `:256` `RefundRequestFor`, and the saga callers at `saga.go:453-454` must refund the fee-inclusive paid amount under the same single key. `resolveDeposit` at `settlement.go:211` stays fail-closed on unknown/zero expectations.
7. **Protected seams / fail-closed.** ADR-008a D2/D5 (no platform conduit, no application fee, destination charges in the tenant account); ADR-029 D1/D2/I1/I2 (tenant MoR B2C, tenant keeps and refunds the fee, no platform marketplace revenue); ADR-008 `capture_method: manual`; ADR-007 appendix A1 (verify before mutate); `monetization.md:132` fee band noted, not re-pinned.
8. **Config reference (TKT-316f).** Field names and semantics at TKT-316f `:37`; canonical bound `999,999,999.99` / `numeric(11,2)` / `^\d{1,9}(\.\d{1,2})?$` at its `:24` and `:50`; percent `0.00`–`100.00` at `:24`. No new bound or wire form is introduced.

## Prerequisites

- **Scratch Postgres (config read / store seam verification):** DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (role/db `csprngtest_app`/`csprngtest` on port **15432**, never 5432; Tilt resource `pgtest`). Reach method: read-only probe `pg_isready -h localhost -p 15432`, then `cd apps/core && DATABASE_URL=<DSN> go run ./cmd/migrate status`. Owner: the venue/devops lane; this ticket does not provision it. **STOP line:** if 15432 is closed, record the failed probe verbatim in `## Verification` and STOP — no 5432 fallback, no private role/database, no improvised access.
- **Scratch Stripe testmode credentials (prod-mode seam only):** per-tenant testmode account credentials as used by TKT-156b's two-variant contract suite, supplied by the venue/DevOps lane via environment variables only; never live keys, never committed. **STOP line:** if testmode credentials are absent, record the missing environment path and STOP the prod-mode exercise — the hermetic fake path still satisfies every AC, and no live account is improvised.
- **No-infra default:** every AC runs against the fake `PaymentPort` (`apps/core/internal/payments/devfake.go:98`/`:144`) and the in-memory booking store with no DSN and no Stripe account; the fake must refuse to boot under a production environment marker.
- **Hard STOP on wire/prod:** no live Stripe call, no production wiring, no Stripe Product/Price creation, and no push are authorized by this cut. Live-money wiring is Deferred D-F3 and requires the user's explicit dispatch word after scratch-mode green.

## Plan

1. Ground the product-pinned commission/surcharge math and charge trigger (D-F1/D-F2) at dispatch; if either is still unpinned, STOP and escalate to product rather than choosing a direction.
2. Implement the saga-side fee composition and charge wiring against the unchanged `PaymentPort` seam; keep the port and adapter fee-agnostic (R1/R2/R3/R8).
3. Align the A1 expected deposit so the fee-inclusive charge still verifies before `PENDING → HELD` (R6), with no new denial class and mask-only audit (R4/R5).
4. Mirror the fee-inclusive amount into every refund path under the single per-deposit key (R7).
5. Add the hermetic specs (fee math, config failures, A1 parity, refund parity, audit mask, seam boundary) and run the scoped build/static/hygiene gates (R9); record verbatim evidence in `## Verification`.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`cd apps/core && go test ./internal/booking/... ./internal/payments/... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), static analysis (`cd apps/core && go vet ./...` and `go tool staticcheck -checks SA1019 ./internal/booking/... ./internal/payments/...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. Security + database-lead co-sign the money-path and isolation checks.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed with landing SHAs listed in `## Audit`, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete. Dated rows are append-only; a later row supersedes by addition, never by rewrite.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | Cut TKT-188f as a new TKT-188 sibling under the user ruling "188 sibling for real booking fee charge + prod wiring", scoped by the follow-up answer "Apply fee at charge time in the booking saga" | The user named the 188 family as the home and the saga as the apply point; a verbatim ruling is the authority for the cut, not an inference from the config ticket. | A new top-level ticket (rejected: breaks the family archaeology the sibling form preserves); a 316f expansion (rejected: see the next row). |
| 2026-11-22 | New sibling, not an expansion of the just-dispatched TKT-316f | TKT-316f explicitly defers charge-time application at its `:20` and `:70` to keep the schema/contract slice under one review fence, and it is already dispatched; the booking charge path is the TKT-188 family's load-bearing money engine. One lane, one close bar. | Folding the charge into 316f (rejected: reopens a dispatched ticket, couples a schema slice to the deposit saga, review-unbounded); editing 316f's Scope by addition (rejected: still widens another lane's dispatched slice). |
| 2026-11-22 | Apply at charge time, not config time or payout time | The user's follow-up answer pins "at charge time in the booking saga"; config time is TKT-316f's own non-goal and payout/dispute timing belongs to the ADR-029 settlement lifecycle (D4c/D-2), a different decision. | Config-time application (rejected: that is exactly 316f's delivered half); payout-time deduction (rejected: different money leg and an accepted-ADR-owned lifecycle). |
| 2026-11-22 | No fee-bearing math or charge-trigger ruling invented; both are named Deferred D-F1 and D-F2 with owner and trigger | ADR-029 D1/D2 pins MoR allocation and fee ownership but not the charge-time formula; ADR-008a D2/D5 forbids a platform application fee, which sits in tension with the 316f "commission = Connect app-fee class" wording; product must reconcile them. A Deferred row is the honest instrument. | Asserting commission means a platform-side application fee (rejected: contradicts ADR-008a D2/D5); guessing a surcharge formula or trigger (rejected: money bearing without a product ruling). |
| 2026-11-22 | Next free sibling letter is f, verified before writing | TKT-188a/b/c/d/e all exist; `node scripts/gate-ticket-uniqueness.mjs` returned PASS with 640 ticket files, 373 unique numeric IDs, 0 duplicates before this file was written. | Picking g or a number (rejected: skips the verified next-free letter). |
| 2026-11-22 | Draft at cut: no AC ticks, no source code, no ADR text, no implementation dispatch, no prod wiring | Pre-flight promotion (TKT-258) must run first, two read-only lanes over every AC bar, fix and re-review until ACCEPT, max 10 passes; the TKT-316f precedent then auto-promotes on dual ACCEPT at one HEAD, but dispatch remains the user's explicit word. ACs stay unticked until each bar is met at close. | Ticking ACs or dispatching at cut (rejected: skips the pre-flight gate and the user's dispatch authority); editing cited ADRs (rejected: they are cited, never edited, by this ticket). |

## Acceptance criteria

- [ ] **AC1 — Scoped build and static/hygiene gates (R9, R8).** Pass bar: with cwd `apps/core`, `go build ./internal/booking/... ./internal/payments/...` exits 0; `go vet ./internal/booking/... ./internal/payments/...` exits 0; `go tool staticcheck -checks SA1019 ./internal/booking/... ./internal/payments/...` exits 0. No root-level bare `go build ./cmd/core` substitute.
- [ ] **AC2 — Fee read from persisted config at charge, fail-closed (R1, R3).** Pass bar: `cd apps/core && go test ./internal/booking -list '^TestChargeFee_ConfigAuthority$'` prints exactly one line `TestChargeFee_ConfigAuthority` (guard `grep -c '^TestChargeFee_ConfigAuthority$'` = 1), then `-run '^TestChargeFee_ConfigAuthority$' -count=1 -v` exits 0 with subtests for commission/percent, surcharge/fixed, missing config row → refusal, unknown application → refusal, malformed `fee_value` → refusal, and percent > 100 → refusal, all against the in-memory store with no DSN.
- [ ] **AC3 — Fee-bearing direction is one authority and the port stays fee-agnostic (R2, R8).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestChargeFee_MathAuthority$' -count=1 -v` exits 0 asserting the derived minor-unit amounts match the product-pinned table recorded in this ticket's Decision log entry for D-F1, and `git grep -nE 'fee_application|fee_kind|fee_value' -- 'apps/core/internal/payments/*.go' | grep -v '_test.go'` emits zero lines (exit 1). If D-F1 is still unpinned this bar is RED by construction and the lane STOPs.
- [ ] **AC4 — A1 amount assertion parity (R6).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestChargeFee_A1AssertionParity$' -count=1 -v` exits 0, proving the fee-inclusive `ExpectedDeposit` matches the verified signal so `PENDING → HELD` still occurs exactly once, and a mismatched fee-adjusted amount transitions nothing and raises the existing alert.
- [ ] **AC5 — Refund parity under one per-deposit key (R7).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestChargeFee_RefundMirrorsCharge$' -count=1 -v` exits 0, proving each of consumer cancel out of HELD, provider reject, and Timer-B expiry refunds the fee-inclusive paid amount with `booking:{booking_id}:payment:deposit-refund`, and two racing paths produce one refund receipt.
- [ ] **AC6 — No new denial class and mask-only audit (R4, R5).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestChargeFee_DenialAndAuditMask$' -count=1 -v` exits 0, asserting every fee-refusal reuses an existing status/code in the package's closed set and that no audit row, alert, or log line contains `fee_value`, a fee amount, a charge amount, a currency, or customer data (only stable reason codes and opaque ids).
- [ ] **AC7 — Two modes, both exercised, dev fail-closed (R9).** Pass bar: `cd apps/core && go test ./internal/booking/... ./internal/payments/... -run '^TestChargeFee_' -count=1` exits 0 with no DSN and no Stripe account; a named test asserts the fake charge path refuses to boot under a production environment marker; the prod adapter variant is constructed in a test against a testmode account fixture, with the live-money run recorded as Deferred D-F3 rather than claimed here.
- [ ] **AC8 — Charge wiring is present and the adapter shape is unchanged (R8).** Pass bar: let `S` be the non-empty set of landing SHAs filed in `## Audit`; at draft `S` is empty so this bar is RED by construction. With `S` filed, `git grep -nE 'AuthorizeDeposit|CaptureDeposit' -- 'apps/core/internal/booking/*.go'` names the new saga-side call site (non-zero line count), and `git diff --name-only <oldest-S>^..<newest-S> -- apps/core/internal/payments` emits zero lines for the request structs and adapter param sites (no fee field, no application-fee parameter).
- [ ] **AC9 — Scope fence over filed landing commits (R8).** Pass bar: with `S` as in AC8, `git diff --name-only <oldest-S>^..<newest-S> -- apps/core/internal/models apps/core/migrations docs/architecture/marketplace-settlement-model.md docs/adr/ADR-008-payment-provider.md docs/adr/ADR-008a-connect-adoption-tenant-marketplace.md docs/adr/ADR-029-settlement-merchant-of-record.md docs/adr/ADR-012e-enterprise-standard-cadence-artefacts.md docs/architecture/monetization.md` emits zero lines, and `git grep -nE 'V1Products|V1Prices|ProductCreate|PriceCreate' -- <changed Go paths>` emits zero lines. Any hit fails the bar.
- [ ] **AC10 — Documentation integrity gate (R10).** Pass bar: at repo root, `node scripts/gate-doc-integrity.mjs` exits 0 and reports `REGRESSION=0`.

## Verification

Filled by the implementer and testing lane at QA; at draft this section is a scaffold, not a green claim. Required artifacts, named explicitly:

```
AC1     — cd apps/core build / vet / staticcheck output with cwd recorded as apps/core
AC2     — go test -list guard (count 1) + six-case -v output (config authority + fail-closed)
AC3     — product-pinned math table assertion + zero-hit git grep over payments structs
AC4     — A1 parity -v output: one transition on match, zero on mismatch, alert fired
AC5     — refund parity -v output: three paths, fee-inclusive amount, one per-deposit key
AC6     — denial-class + audit-mask -v output with no money or customer token in records
AC7     — hermetic '^TestChargeFee_' run with no DSN + fake production boot refusal + testmode fixture construction
AC8     — SHA set from ## Audit + saga call-site grep + zero-line payments diff
AC9     — SHA set from ## Audit + zero-line schema/settlement/ADR diff + zero Product/Price hits
AC10    — node scripts/gate-doc-integrity.mjs exit 0, REGRESSION=0
```

No evidence is claimed at draft. The live Stripe round-trip is a Deferred D-F3 artifact, not an AC box.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-22 | project-manager | Cut (draft) | Ticket-document cut only: new TKT-188f ticket, README index row, session append. No source code, no AC tick, no ADR edit, no dispatch, no prod wiring, no push. Pre-flight promotion (TKT-258) owed before this ticket can be promoted; no code-review grade filed because no code shipped. |

## Files touched (TKT-188f)

Placeholder rows — the landing lane fills each `Commit` cell with the short SHA of the commit carrying `Refs: TKT-188f` (append-only; supersede by addition if scope changes).

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-188f-booking-fee-charge.md` (new) | 2026-11-22 | (pending) |
| `docs/tickets/README.md` (index row) | 2026-11-22 | (pending) |
| `docs/sessions/2026-11-22.md` (session append) | 2026-11-22 | (pending) |
| `apps/core/internal/booking/` (saga composition + charge wiring, files named at dispatch) | (at landing) | (pending) |
| `apps/core/internal/booking/payment.go` (A1 expected amount) | (at landing) | (pending) |
| `apps/core/internal/booking/settlement.go` (refund parity) | (at landing) | (pending) |
| `apps/core/internal/booking/` new fee specs (names at dispatch) | (at landing) | (pending) |

## Risks / open questions

- **Deferred D-F1 — commission/surcharge charge-time math (owner: product; trigger: product ruling before dispatch).** ADR-029 D1/D2 pins MoR allocation but not the charge-time formula; ADR-008a D2/D5 forbids a platform application fee while TKT-316f describes commission as the "Connect app-fee class". The exact money-bearing arithmetic, rounding on integer minor units, and which party bears each mode must be ruled by product. No implementer may choose; AC3 stays RED until pinned.
- **Deferred D-F2 — charge trigger point (owner: product + backend-lead; trigger: product ruling before dispatch).** ADR-008's `capture_method: manual` gives two phases but does not pin which booking transition creates the PaymentIntent. Until ruled, no charge call site is chosen.
- **Deferred D-F3 — live Stripe / production wiring (owner: backend-lead + user; trigger: explicit user dispatch word after scratch-mode green).** No live money, prod wiring, or push at draft. STOP on any live-account surface; the hermetic fake path is the only draft-time proof.
- **A1 parity regression risk (owner: backend-lead).** If the fee-inclusive expected deposit is not wired through `payment.go:340`, the verified signal mismatches and every paid booking strands in PENDING. Mitigation: AC4; escalation trigger: any amount-mismatch alert on a fee-configured tenant.
- **Refund under/over-pay risk (owner: backend-lead + database-lead).** A surcharge charged to the booker but not refunded violates ADR-029 D2 (tenant refunds what it keeps). Mitigation: AC5 with the single per-deposit key; escalation trigger: any refund amount differing from the charged amount, or a second refund receipt for one deposit.
- **Config-read fail-open risk (owner: backend-lead).** A missing or malformed config silently charging "no fee" would make a tenant-configured fee unenforceable. Mitigation: R3 + AC2; escalation trigger: any charge on a tenant with unreadable `fee_*` fields.
- **Shared-tree interleave.** Many foreign uncommitted hunks exist at cut; none was read into, staged from, reverted by, or adapted to this slice. The cut stages only its three named paths by explicit pathspec. If a foreign edit is entangled in the same lines at dispatch, record the paths and escalate to the Supervisor; never revert another lane's work.
