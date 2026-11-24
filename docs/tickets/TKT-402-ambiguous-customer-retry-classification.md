<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-402 — Ambiguous Stripe customer refusal is retried and counted as a breaker failure unit

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`

## Goal

A deterministic credentialing refusal — more than one Stripe customer matching the canonical `tenant_id` anchor — is classified as a permanent denial: it is returned as one named sentinel error, is never retried, and is never counted by the `payments/platform-saas` circuit breaker. Consumer checkout therefore no longer trips the shared platform breaker from a non-transient refusal, and a genuine Stripe outage still keeps its existing three-attempt retry and breaker accounting. No wire response, status, log field or configuration value changes.

## Requirements

- **R1 — Named sentinel.** The ambiguous-customer branch returns one package-level sentinel error (`ErrAmbiguousCustomer`) carrying the existing refusal prose, instead of an anonymous `errors.New`. The sentinel's error text stays byte-identical to today's message. Supersedes: none.
- **R2 — Permanent-class classification.** The production Stripe attempt classifier returns `classDeny` for that sentinel, so `DoRetry` makes exactly one attempt and the breaker's `Exclusion` neither counts nor excludes-as-success any other error class. All other classifier outcomes — in particular transport errors, `context.DeadlineExceeded`, HTTP 429 and HTTP 5xx — keep their current `classFailureUnit` behavior. Supersedes: none.
- **R3 — Toolchain clean for touched paths.** `go build ./...` and `go vet ./...` exit 0 in `apps/core`, and `gofmt -l` prints nothing for every touched Go file. Supersedes: none.
- **R4 — Documentation integrity.** `node scripts/gate-doc-integrity.mjs` exits 0 with no REGRESSION finding. Supersedes: none.
- **R5 — Full A-floor code review.** Because this fix changes retry/breaker accounting (a resource-limit and concurrency-adjacent path), the ≤5-line narrow path does not apply: a non-author team lead files an `## Audit` row with `grade A` or `grade A+` and per-criterion evidence. Supersedes: none.

## Background / context

A consumer completes discovery, picks a provider and confirms a booking, then clicks "Continue to payment" on `/bookings`. The checkout page fetches a SetupIntent and shows "Payment details are not available right now. Please try again." At the same time, logs show `payments.stripe.attempt_failed account_ref=platform-saas op=customer_lookup attempt=1..3 class=failure_unit` twice each, followed by `resilience.breaker.stateChange breaker=payments/platform-saas from=closed to=open`.

The chain is: the checkout page's untyped catch-all renders one generic message for every failed fetch (`apps/web/src/app/bookings/[bookingId]/checkout/page.tsx:268-271`); the gateway collapses every downstream error into one 403 `payment_unavailable` envelope (`apps/gateway/src/booking/booking-payment.controller.ts:100-102`); Core's `CreatePaymentSetupIntent` requires `GetOrCreateCustomer` to succeed before it can mint a SetupIntent (`apps/core/internal/server/consumer_payment_grpc.go:192-198`).

The defect sits one level lower. `GetOrCreateCustomer` returns `errors.New("payments: ambiguous customer found for tenant anchor")` when the search finds more than one matching customer (`apps/core/internal/payments/credentialing_port.go:271`). The production classifier maps **every** non-Stripe, non-cancellation error to `classFailureUnit` (`apps/core/internal/payments/stripe_adapter.go:135-138`), so this deterministic refusal is retried up to three times per logical lookup (`stripe_resilience.go:121-129`) and is counted by the breaker (`stripe_resilience.go:106-112`). Two lookups × three attempts supply six failure units, crossing the `ConsecutiveFailures >= 5` trip bar (`stripe_resilience.go:103`) and opening `payments/platform-saas`. Once open, every later checkout is refused before a wire send for the 30 s cooldown (`stripe_resilience.go:158-163`, `credentialing_port.go:275-277`).

Related, explicitly **out of scope**: [TKT-401](TKT-401-core-path-logging.md) adds root-cause logging on these paths and byte-freezes behavior; [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) owns duplicate identity rows, which may be the upstream source of duplicate Stripe customers; [TKT-307c](TKT-307c-consumer-checkout-payment.md) owns the checkout page and its generic copy.

## Scope

- **In scope:**
  - The ambiguous-customer refusal branch in `apps/core/internal/payments/credentialing_port.go:271` and the named sentinel it returns.
  - The classifier branch in `apps/core/internal/payments/stripe_adapter.go:118-139` that recognizes the sentinel.
  - Hermetic regression tests proving the sentinel is permanent-class, is attempted once, and does not open the breaker.
  - The `## Decision log`, `## Verification`, `## Audit` and status/index updates that this ticket's lifecycle requires.
- **Out of scope / non-goals:**
  - Retry limits, backoff values, breaker threshold/cooldown, or any other value in `stripe_resilience.go`.
  - Gateway 403 envelope, web generic message, gRPC status or any wire field.
  - Stripe wiring, account refs, SDK usage, or the customer search query itself.
  - Investigating or fixing why duplicate Stripe customers exist (TKT-347 territory).
  - Root-cause logging (TKT-401 territory), schema, migrations, proto, generated stubs, env vars, service restarts or live-venue mutation.

### Scope boundary table — interfaces this ticket consumes

| Interface consumed | This ticket's half | Owning lane / ticket half |
| --- | --- | --- |
| `stripeAttemptClassify` (`stripe_adapter.go:118`) | Add one `errors.Is` guard for the sentinel before the generic fallback | The classifier's other branches and all other error types stay byte-identical |
| `classifyFunc` / `classDeny` / `classFailureUnit` (`stripe_resilience.go:29-45`) | Consume the existing enum; no constant added or changed | Resilience package owns the enum and the policy config; unchanged |
| `resilience.DoRetry` / `resilience.BreakerDo` (`stripe_resilience.go:145,152`) | Rely on their existing permanent-error and exclusion behavior; no edit | Resilience package owns both primitives; unchanged |
| `GetOrCreateCustomer` (`credentialing_port.go:245-301`) | Replace the anonymous error at the ambiguous branch with the sentinel | The search, create and idempotency logic in that function stays byte-identical |
| Gateway `paymentUnavailable()` (`booking-payment.controller.ts:45-54`) | Nothing; it is frozen evidence of the diagnostic gap | Gateway lane owns any future error pass-through (possibly under TKT-401) |
| Checkout page catch-all (`checkout/page.tsx:268-271`) | Nothing; the UI copy is unchanged | TKT-307c / a future web lane owns any message refinement |

## Reproduction

**Steps to reproduce**

1. Make `StripeCredentialingPort.GetOrCreateCustomer` receive a customer search response with more than one match for the derived `tenant_id` anchor (the branch at `credentialing_port.go:263-272`), or run the hermetic fixture that drives that branch.
2. Observe the error value returned and the calls made to `p.policy.do` (`stripe_resilience.go:143-175`) and to the breaker's `Exclusion` (`:106-112`).
3. Repeat twice, then inspect `payments.stripe.attempt_failed` and `resilience.breaker.stateChange` output.

**Expected:** one attempt per logical lookup, `class=deny` (no `attempt_failed` line), breaker state stays `closed`, and the caller receives a stable sentinel error that `errors.Is` can identify.

**Actual:** the anonymous `errors.New` is classified `classFailureUnit`, so each lookup logs `attempt_failed` at attempts 1, 2 and 3, the breaker counts up to five consecutive failures and emits `stateChange ... from=closed to=open`, and subsequent lookups are refused with `ErrCircuitOpen`.

**Reproduces on:** live 2026-11-25 report at HEAD `3fa6ea670` (tree carries concurrent lanes' uncommitted work; the relevant production lines are clean). Deterministic hermetic reproduction is the new test named in AC3/AC4.

**The fix** — not landed at cut; the implementer will:
1. Declare `var ErrAmbiguousCustomer = errors.New("payments: ambiguous customer found for tenant anchor")` in `apps/core/internal/payments/credentialing_port.go` near `GetOrCreateCustomer`.
2. Change `credentialing_port.go:271` from the anonymous `errors.New(...)` to `return ErrAmbiguousCustomer` (one line rewritten).
3. Add, in `stripeAttemptClassify` (`apps/core/internal/payments/stripe_adapter.go`, immediately before the generic `return classFailureUnit, 0, false`), a guard `if errors.Is(err, ErrAmbiguousCustomer) { return classDeny, 0, false }` with a short comment naming why a deterministic refusal is not a transport failure.
4. Add hermetic regression tests with no Stripe credentials, no DSN and no service.

This is a cause fix, not a symptom patch: it removes the misclassification that converts the refusal into retries and breaker failures. It does not suppress the UI message or change any response.

## Implementation details

- **Sentinel identity:** `ErrAmbiguousCustomer`, package `payments`, declared with `errors.New`; message exactly `payments: ambiguous customer found for tenant anchor`; no wrapping, no new error type, no sentinel in another package.
- **Classifier placement:** the `errors.Is` guard goes after the `context.Canceled` branch and before the final generic fallback in `stripeAttemptClassify`, so no `*stripe.Error` or cancellation outcome changes.
- **Retry semantics:** returning `classDeny` makes both `Retryable` (`stripe_resilience.go:126-129`) and `Exclusion` (`:106-112`) reject the error; `DoRetry` returns after the first attempt, and gobreaker records neither a success nor a failure.
- **Tests:** a new hermetic test file under `apps/core/internal/payments/` with exactly two named top-level tests — `TestStripeAttemptClassifyDeniesAmbiguousCustomer` (asserts `classDeny` from the real `stripeAttemptClassify`) and `TestAmbiguousCustomerNotRetriedOrBreakerCounted` (drives `newStripeCallPolicy("tkt402", time.Second, stripeAttemptClassify)` through `do()` with a function returning the sentinel; asserts one function invocation per call and breaker still closed after at least five calls). No `t.Run`, no network, no env var, no venue.
- **Interleave discipline:** `credentialing_port.go` carries uncommitted changes from another lane near `:423-430`, unrelated to this fix. The implementer must leave those hunks untouched and stage only this ticket's hunks with `git add -p`; committing the whole file would sweep another lane's work.
- **Interfaces — boundary:** this ticket owns the sentinel and the one classifier guard; the resilience primitives, the retry/breaker configuration, the Stripe SDK, the gateway envelope and the web page belong to their existing owners and are not edited.

## Plan

1. Cutter: file this ticket and append the index row, then stop before dispatch (the Supervisor runs the two-lane draft pre-flight).
2. Implementer (after explicit dispatch and pre-flight ACCEPT): add the sentinel and the classifier guard, add the two hermetic tests, run the local AC bars, and commit the production + test slice under `Refs: TKT-402` with explicit pathspecs.
3. Testing agent: run the payments package suite with coverage and paste outputs into `## Verification`.
4. QA agent: run static gates and file `## Audit` rows; the non-author `backend-lead` performs the A-floor code review with per-criterion evidence.
5. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage, run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed under `Refs: TKT-402`, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Cut a new standalone `bugfix` ticket at P2, status `draft` | The defect is an unsound retry/breaker classification rule in landed code (README P2 band: "an unsound idempotency/retry rule"). No money moves incorrectly, no data is lost, and the path fails closed, so P1/P0 are too high; priority only orders selection. No existing ticket covers this failure mode: TKT-401 byte-freezes behavior, TKT-347 owns duplicate rows, TKT-307c owns the UI copy. | Folding into TKT-401 (rejected: that ticket explicitly forbids behavior changes and is still in draft pre-flight); folding into TKT-347 (rejected: different defect and close bar, and the duplicate-row cause is unproven); no ticket (rejected: repo ticket-first rule for bugfixes). |
| 2026-11-25 | Fix the classifier, not the UI message or the gateway envelope | The UI string is a deliberate generic fallback for every failed fetch and the gateway envelope is deliberately generic to avoid leaking provider prose. Changing either hides the failure without stopping the breaker trip — a symptom patch. | Replacing the UI copy with the Stripe error (rejected: leaks provider prose and PII risk); widening the gateway allowlist (rejected: wire contract change, out of scope). |
| 2026-11-25 | Introduce a named sentinel and classify it as `classDeny`, rather than making all non-Stripe errors permanent | `context.DeadlineExceeded` and plain transport errors legitimately arrive as non-`*stripe.Error` values and are documented as failure units (`stripe_adapter.go:135-138`). Blanket-denying them would stop retrying real outages and break TKT-156b's pinned retry behavior. A sentinel narrows the change to exactly the deterministic refusal. | Classify all plain `errors.New` as deny (rejected: disables transport retries and changes TKT-156b behavior); match on error text (rejected: brittle and unenforceable); special-case the call site outside the policy (rejected: would bypass the policy's single-outcome contract). |
| 2026-11-25 | Full A-floor code review regardless of diff size | The fix changes retry counts and breaker accounting, which the house rules escalate to full review at any size (resource limits / concurrency-adjacent). | Narrow ≤5-line path (rejected: risk escalation overrides the line-count exemption). |
| 2026-11-25 | Keep all tests hermetic and add no infra prerequisite | The classifier, retry loop and breaker are pure in-memory logic; a fake `fn` and the real policy are sufficient. No DSN, credential, service or venue is needed, so no `## Prerequisites` section is required. | Live Stripe sandbox fixture (rejected: credential and network dependency for a pure classification defect). |
| 2026-11-25 | Draft promotion pre-flight pass 1 (lifecycle half): REQUEST-CHANGES, grade **C+** (house floor B−); status stays `draft`, no dispatch | The `project-manager` read-only lane executed all ten AC bars and all five structural gates at HEAD `35a494431`. Gates pass (`doc-integrity` 0, `ticket-uniqueness` 0, `required-sections` 0, `index-order` 0, `scope-clarity --staged` 0). Blockers: (F1) the two mandatory template sections `## Files touched (TKT-402)` and `## Risks / open questions` are absent, and `gate-ticket-required-sections.mjs` does not cover them; (F2) AC10 joins a mechanical grep with an unencoded "row appears inside `## Audit`" eyeball condition, violating one-outcome/no-manual-check; (F3) AC8's `gofmt -l` bar can pass when the planned new test file is absent (`gofmt -l` writes to stderr and the `test -z` still exits 0; measured). F4 (session section not yet naming TKT-402) is expected at cut and is the Supervisor's discharge. The foreign `TKT-353` scope-clarity REGRESSION is explicitly not attributed here. | Rejecting the verdict (rejected: C+ is below the B− floor and the two missing sections are mandatory from cut, not addable later); fixing the foreign TKT-353 finding in this slice (rejected: another lane's scope); dispatching before both pre-flight halves ACCEPT at one HEAD (rejected: draft pre-flight is a hard gate). |
| 2026-11-25 | **Superseding user ruling (by addition): the classifier fix as cut is HELD and is not the correct fix.** SaaS onboarding needs its own handler for its lane; `ConsumerPaymentServer` is the marketplace consumer handler, not SaaS. `GetOrCreateCustomer` is a SaaS/tenant-onboarding seam whose `TenantID` field becomes Stripe `metadata['tenant_id']`, yet `CreatePaymentSetupIntent` supplies `customerAnchor(caller)` — a *consumer* id — into that field. The anchor contract violation, not the retry classification, is the cause of the ambiguous match. A classifier-only change would stop the breaker trip while leaving the cause alive — a `C` under criterion `F` (symptom patch) regardless of size, so it must not be dispatched. | The user ruled the lane split directly after the first diagnosis. Adopting the narrower fix would make the reproduction pass while the wrong identity key keeps writing into the SaaS metadata contract; the house rules explicitly grade that as a symptom patch. The decision-log rows above are retained byte-identically as the reasoning that was true at cut; this row supersedes their *disposition*, not their text. | Dispatching TKT-402 as written (rejected: symptom patch and user supersession); patching only the classifier plus the pre-flight mechanical fixes (rejected: same cause survives); folding the SaaS handler into `ConsumerPaymentServer` (rejected: the user ruled they are separate lanes with separate handlers). This ticket stays `draft`, ACs unticked, pending a re-scope that names both lane halves and their owners. |
| 2026-11-25 | Draft promotion pre-flight pass 1 (technical half): REQUEST-CHANGES, grade **C** (house floor B−); status stays `draft`, no dispatch | The `backend-lead` read-only lane executed all ten AC bars at HEAD `35a494431` and re-ran AC9/AC10 at the later HEADs. AC1–AC5, AC10 RED with the deliverable absent (correct); AC6/AC7/AC9 GREEN state bars (legitimate); AC8 GREEN-VACUOUS (`gofmt -l` exits 2 on the absent named file but `test -z "$(…)"` discards that status). Blockers: (1) decisive — the cut fix is a symptom patch, capping `F` at `C`, byte-verified at `consumer_payment_grpc.go:177,193` and `credentialing_port.go:256,290`; (2) the interleave disclosure names only one of two foreign hunks — debug prints at `:263-267` were undisclosed — and `:271` anchors are true at HEAD but false in the worktree where the error sits at `:275`; (3) AC8 is vacuous and the test filename appears nowhere outside that AC; (4) R2's non-regression half (transport/429/5xx stay `classFailureUnit`) has no AC; (5) AC10 is compound with an eyeball clause. Both halves now agree the ticket cannot be promoted as cut. | Rejecting the verdict (rejected: C is below the floor and finding 1 independently confirms the user's supersession); repairing only the mechanical bars (rejected: the symptom-patch blocker survives); re-anchoring brittle `:NNN` pins into the worktree (rejected: they would drift again — remove or re-verify at the re-scope HEAD). No implementation dispatches. |

## Acceptance criteria

- [ ] **AC1 — The ambiguous refusal is a named sentinel (R1).** Pass bar: `test "$(grep -cE '^var ErrAmbiguousCustomer[[:space:]]*=[[:space:]]*errors\.New\("payments: ambiguous customer found for tenant anchor"\)' apps/core/internal/payments/credentialing_port.go)" -eq 1` → exit 0.
- [ ] **AC2 — The ambiguous branch returns that sentinel (R1).** Pass bar: `test "$(grep -cF 'return ErrAmbiguousCustomer' apps/core/internal/payments/credentialing_port.go)" -eq 1` → exit 0.
- [ ] **AC3 — The real classifier denies the sentinel (R2).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/payments -run '^TestStripeAttemptClassifyDeniesAmbiguousCustomer$' -v -count=1 2>&1 | grep -E -- '--- PASS: TestStripeAttemptClassifyDeniesAmbiguousCustomer \('; }` → exit 0 with one matching `--- PASS:` line.
- [ ] **AC4 — The sentinel is attempted once and never counted by the breaker (R2).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/payments -run '^TestAmbiguousCustomerNotRetriedOrBreakerCounted$' -v -count=1 2>&1 | grep -E -- '--- PASS: TestAmbiguousCustomerNotRetriedOrBreakerCounted \('; }` → exit 0 with one matching `--- PASS:` line.
- [ ] **AC5 — The existing ambiguity test asserts sentinel identity (R1).** Pass bar: `test "$(grep -cF 'errors.Is(err, ErrAmbiguousCustomer)' apps/core/internal/payments/credentialing_port_test.go)" -eq 1` → exit 0.
- [ ] **AC6 — The payments package builds (R3).** Pass bar: `cd apps/core && go build ./...` → exit 0.
- [ ] **AC7 — The payments package vets clean (R3).** Pass bar: `cd apps/core && go vet ./...` → exit 0.
- [ ] **AC8 — Touched Go files are formatted (R3).** Pass bar: `test -z "$(gofmt -l apps/core/internal/payments/credentialing_port.go apps/core/internal/payments/stripe_adapter.go apps/core/internal/payments/stripe_ambiguous_customer_test.go)"` → exit 0.
- [ ] **AC9 — Documentation integrity is green (R4).** Pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0.
- [ ] **AC10 — A-floor review is filed (R5).** Pass bar: `test "$(grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [a-z-]*-lead \| .*grade A\+?' docs/tickets/TKT-402-ambiguous-customer-retry-classification.md)" -ge 1` → exit 0, and the matching row appears inside the `## Audit` table.

## Verification

Each row is filled with the executed command and its observed output at the stage named. No row is filled from intent alone.

| AC | Runner | Stage | Command / output |
| -- | ------ | ----- | ---------------- |
| AC1–AC2 | backend-dev | build | pending — paste grep exit codes and matching lines |
| AC3–AC5 | backend-testing | test | pending — paste `go test -v` `--- PASS:` lines with positive guards |
| AC6–AC8 | backend-qa | static | pending — paste `go build`, `go vet`, `gofmt -l` outputs |
| AC9 | devops-qa | doc integrity | pending — paste gate totals line and exit code |
| AC10 | backend-lead | code review | pending — paste `## Audit` row and grade evidence |

## Audit

| Date | Verifier | Verdict / grade | Evidence |
| ---- | -------- | --------------- | -------- |
| — | — | — | — |
