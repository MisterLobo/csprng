<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-402 — Marketplace consumer checkout writes a consumer id into the SaaS tenant-anchor customer seam

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`

## Goal

A marketplace consumer's Stripe SetupIntent is keyed by a **consumer** anchor in a consumer-specific metadata namespace, while SaaS onboarding keeps its tenant-anchored customer seam byte-identical. No consumer id is ever written into `metadata['tenant_id']`, so a consumer checkout cannot collide with a SaaS shell customer or trip the shared platform breaker through an ambiguous-match refusal. Genuine transport, HTTP 429 and HTTP 5xx failures keep their existing retry and breaker behavior. No wire field, gRPC status, HTTP envelope, schema or configuration value changes.

A dedicated Go-level `TenantPaymentServer` owns the TOJ payment RPC handlers and is embedded by `JourneyGRPCServer`, so the tenant journey keeps working with byte-identical wire contracts while the consumer lane gets its own anchor seam. No new gRPC service name is introduced.

This is a **re-scope in place** of the ticket originally cut for classifier misclassification. The earlier scope is held as a symptom patch and its reasoning is preserved byte-for-byte in the Decision log below; this re-scope supersedes its *disposition*, not its history. The original filename slug is retained so inbound links and the index row keep resolving.

## Requirements

- **R1 — Tenant seam frozen.** `GetOrCreateCustomer`, `GetOrCreateCustomerRequest.TenantID`, `CreateShellCustomer`, the `metadata['tenant_id']` search literal and the create metadata for the tenant path stay byte-identical. SaaS onboarding and the subscription-derived customer seam are untouched. Supersedes: none.
- **R2 — Consumer-anchored seam.** The payments package exposes a separate consumer-anchored get-or-create method that searches and creates by `metadata['consumer_id']`, never by `metadata['tenant_id']`. It reuses the existing PAN guard and search-value validation, and returns the existing customer result type. Supersedes: none.
- **R3 — Consumer lane migrated.** `ConsumerPaymentServer.CreatePaymentSetupIntent` and `SavePaymentMethod` obtain the customer through the consumer-anchored seam; neither calls `GetOrCreateCustomer`. The `consumerPaymentPort` narrow interface and its test fake carry the new method. Supersedes: none.
- **R4 — No classifier or policy change.** Retry limits, backoff, breaker thresholds/cooldown, error classification and all wire responses stay byte-identical. Supersedes: none.
- **R5 — Behavior proof.** Hermetic tests prove the consumer seam writes and searches `consumer_id`, the consumer handler routes both RPCs through that seam, and the tenant contract is unchanged. Supersedes: none.
- **R6 — Non-regression.** The full existing payments test set, including the resilience suite that pins the five-failure breaker trip, stays green, and a new fixture drives the **real** `stripeAttemptClassify` (not the suite's `stubClassify`) to prove transport errors, `context.DeadlineExceeded`, HTTP 429 and HTTP 5xx still classify as `classFailureUnit`. Supersedes: none.
- **R7 — Toolchain clean.** `go build ./...` and `go vet ./...` exit 0 in `apps/core`; `gofmt -l` prints nothing for every touched Go file, with an explicit existence guard for each new file. Supersedes: none.
- **R8 — Documentation integrity and review.** `node scripts/gate-doc-integrity.mjs` exits 0, and a non-author team lead files an `## Audit` row with `grade A` or `grade A+` plus per-criterion evidence. This fix changes a payment custody-anchor contract and spans more than five production lines, so the narrow path does not apply. Supersedes: none.
- **R9 — TOJ payment lane survives.** A dedicated `TenantPaymentServer` in the Core server package owns the `CreatePaymentSetupIntent` and `SavePaymentMethod` handler bodies; `JourneyGRPCServer` embeds/delegates to it and stays the registered `TenantJourneyServiceServer`. Proto, generated stubs, full method names, `journey.Service`'s subscription-derived customer path, the interceptor set and every ops/web REST route stay byte-identical. Supersedes: none.

## Background / context

User report: discover provider → pick a slot → confirm booking → `/bookings` → "Continue to payment" → "Payment details are not available right now. Please try again.", accompanied by `payments.stripe.attempt_failed … op=customer_lookup attempt=1..3 class=failure_unit` twice and `resilience.breaker.stateChange breaker=payments/platform-saas from=closed to=open`.

The first diagnosis attributed this to a classifier defect: an anonymous `errors.New` from the ambiguous-customer branch falls through to `classFailureUnit` (`stripe_adapter.go:135-138`), is retried, and is counted by the breaker. A narrow classifier ticket was cut and both promotion pre-flight halves rejected it (grades C+ and C), independently confirming the user's superseding ruling.

The cause is **the customer-anchor contract**, not the classifier. `GetOrCreateCustomerRequest.TenantID` is documented as the canonical `tenants.id` (`credentialing_port.go:43-48,78-86`) and becomes Stripe `metadata['tenant_id']` in both search (`:254-259`) and create (`:287-290`). `ConsumerPaymentServer` is the marketplace consumer handler, yet `customerAnchor` in `consumer_payment_grpc.go` returns `c.ConsumerID` and both `GetOrCreateCustomer` call sites (in `CreatePaymentSetupIntent` and `SavePaymentMethod`) pass that consumer UUID into `TenantID`. The alias is acknowledged in a call-site comment but no ADR or ticket authorizes it. Both tenant ids and consumer ids are bare UUIDs with no prefix, so the two populations share one unlabeled metadata namespace on the `platform-saas` account.

SaaS onboarding already has its own handler and customer seam: `tenant.CreatePaymentSetupIntent` → `journey.Service.CreatePaymentSetupIntent` → `canonicalCustomerRef` (`journey/payment.go:224-251`), which derives the customer from the persisted subscription and never re-searches by tenant metadata. The missing half is the consumer-anchored equivalent. The TOJ payment RPCs currently live directly on `JourneyGRPCServer`; this ticket extracts their two handlers into a dedicated `TenantPaymentServer` owned by the TOJ lane, embedded by `JourneyGRPCServer` so the registered service, full method names and all 33 existing payment behavioral tests stay byte-identical.

Related, explicitly out of scope: [TKT-401](TKT-401-core-path-logging.md) owns root-cause logging and byte-freezes behavior; [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) owns duplicate identity rows; [TKT-307c](TKT-307c-consumer-checkout-payment.md) owns the checkout page and its generic copy; [TKT-316g](TKT-316g-first-admin-payment-credentialing.md) owns the SaaS credentialing ruling; [TKT-156b](TKT-156b-stripe-adapter-live.md) owns the pinned retry/breaker behavior.

## Scope

- **In scope:**
  - A new consumer-anchored get-or-create method in `apps/core/internal/payments/`, with consumer-specific Stripe metadata.
  - The `consumerPaymentPort` narrow interface and its test fake in `apps/core/internal/server/`.
  - The two consumer handler call sites in `apps/core/internal/server/consumer_payment_grpc.go`.
  - A dedicated `TenantPaymentServer` in `apps/core/internal/server/` owning the two TOJ payment handlers, embedded by `JourneyGRPCServer` with no registration or wire change.
  - Hermetic tests in `apps/core/internal/payments/` and `apps/core/internal/server/`, plus the existing TOJ payment RPC suite as the non-regression bar.
  - This ticket's decision log, verification, audit and status/index records.
- **Out of scope / non-goals:**
  - Any change to `GetOrCreateCustomer`, `GetOrCreateCustomerRequest`, `CreateShellCustomer`, the tenant metadata literal, or the SaaS/journey customer seam.
  - Retry counts, backoff, breaker threshold/cooldown and error classification (`stripe_resilience.go`, `stripe_adapter.go`).
  - Gateway 403 envelope, web generic message, gRPC statuses, proto, generated stubs or any wire field. In particular no new gRPC service name (for example `TenantPaymentService`), no new message and no ops client migration.
  - Schema, migrations, env vars, account refs or Stripe SDK usage.
  - Repairing or deleting Stripe customers already written under the wrong metadata key (TKT-347 territory).
  - Root-cause logging (TKT-401 territory), service restarts or live-venue mutation.

### Scope boundary table — interfaces this ticket consumes

| Interface consumed | This ticket's half | Owning lane / ticket half |
| --- | --- | --- |
| `payments.CredentialingPort` (`credentialing_port.go:42-48`) | Add a new consumer-anchored method on the concrete port; do not change the existing tenant method or widen the broad interface used by SaaS | Payments lane owns the tenant seam; its contract stays byte-identical |
| `consumerPaymentPort` (`consumer_payment_ports.go:23-36`) | Add the new method to the narrow interface and its fake | The composition root's assignment of `journeySvc.Payment` stays unchanged |
| `stripeSearchQueryValue` / `RejectPAN` (`credentialing_port.go:202-220`, `payments.go:181-189`) | Reuse both validators for the consumer value | Their implementations stay byte-identical |
| `consumer_payment_grpc.go` — `customerAnchor` plus both `GetOrCreateCustomer` call sites | Replace the tenant-seam alias with the consumer-anchored call in both RPCs | Ownership/gating (`consumerCaller`) and all response statuses stay unchanged |
| `journey/payment.go:224-251` (`canonicalCustomerRef`) | Nothing; it is the SaaS precedent, not a modified target | SaaS/journey lane owns it |
| `JourneyGRPCServer` / `TenantJourneyServiceServer` (`journey_grpc.go`, `server.go` registration) | Embed/delegate the new `TenantPaymentServer`; leave the registered object, service name and method paths byte-identical | Core journey/payment lane owns the service registration; no proto or client change |
| Gateway `paymentUnavailable()` and checkout catch-all | Nothing; both are frozen evidence of the diagnostic gap | Gateway/web lanes own any future message change |

## Reproduction

**Steps to reproduce**

1. On the affected dev venue, as a consumer with a `PENDING` booking, open `/bookings/<id>/checkout` (or call `POST /api/v1/bookings/<id>/payment/setup-intent` with the consumer bearer).
2. Inspect the Stripe customer search issued by `GetOrCreateCustomer` during `CreatePaymentSetupIntent`, and the metadata on any customer it creates.
3. Repeat for a SaaS first-admin shell mint and compare the metadata key and anchor value.

**Expected:** the consumer flow searches and creates by a consumer-specific metadata key using `caller.ConsumerID`; the SaaS flow keeps `metadata['tenant_id'] = tenants.id`. The two populations are distinguishable and cannot collide.

**Actual:** both flows query `metadata['tenant_id']`; the consumer flow supplies a consumer UUID through `customerAnchor`. When the ambiguous branch fires, the anonymous refusal is retried three times and breaker-counted, producing the `attempt=1..3` ×2 plus `closed→open` log shape. The UI renders the generic fallback for every failed fetch.

**Reproduces on:** live 2026-11-25 report; original cut commit `35a494431`; the re-scope lineage is recorded in the Decision log below. No live venue is contacted by this ticket's proof.

**The fix** — not landed; the implementer will:
1. Add `GetOrCreateConsumerCustomer` to `apps/core/internal/payments/`, searching `metadata['consumer_id']:'<consumerID>'` and creating with `{"consumer_id": consumerID}`, reusing the existing validators; leave `GetOrCreateCustomer` byte-identical.
2. Add that method to `consumerPaymentPort` and its fake.
3. Replace both `GetOrCreateCustomer` calls in `consumer_payment_grpc.go` with the new method and remove the tenant-anchor alias comment.
4. Add the hermetic fixtures named in `## Implementation details`.

This is a cause fix: it separates the two anchor namespaces instead of suppressing the breaker symptom or hiding the refusal.

## Implementation details

- **Method contract:** `GetOrCreateConsumerCustomer(ctx context.Context, consumerID, idempotencyKey string) (GetOrCreateCustomerResult, error)` on `*StripeCredentialingPort`. No new request struct, no discriminator field, no change to `GetOrCreateCustomerRequest`. The result type is reused unchanged.
- **Metadata key:** exactly `consumer_id`. Search literal `metadata['consumer_id']:'<value>'`; create metadata `map[string]string{"consumer_id": value}`. The existing `tenant_id` literal stays only in the tenant method.
- **Validation:** call `RejectPAN(consumerID, idempotencyKey)` and `stripeSearchQueryValue(consumerID)` before any Stripe call; mirror the tenant method's zero-hit/create, one-hit/return, >1-hit/refuse decision shape. The ambiguous refusal stays a deterministic error and must not acquire retry semantics by accident.
- **Narrow seam:** `consumerPaymentPort` gains the new method; the fake in `apps/core/internal/server/consumer_payment_ports.go` implements it with a recorded consumer anchor. `NewConsumerPaymentGRPCServer` composition and `server.go` registration stay byte-identical.
- **Anchors:** cite symbols rather than brittle line numbers. At the re-scope HEAD `credentialing_port.go` is clean; the two foreign hunks reported at cut were **committed by TKT-401 in `2dd7975a1`** — an import-grouping reorder and the `Expand` hunk near the end of the file. There are no debug prints and no uncommitted hunks in that file at this HEAD. Both committed hunks belong to another lane and stay byte-identical; if new foreign uncommitted hunks appear by dispatch, preserve them and stage only this ticket's hunks with `git add -p`. Never `git add` the whole file.
- **Tests (filenames pinned):** `apps/core/internal/payments/consumer_customer_test.go` with top-level tests `TestGetOrCreateConsumerCustomerUsesConsumerMetadata`, `TestGetOrCreateCustomerContractUnchanged` and `TestStripeAttemptClassifyKeepsTransportAnd429AsFailureUnits` (drives the real `stripeAttemptClassify`, never `stubClassify`); `apps/core/internal/server/consumer_payment_anchor_test.go` with `TestConsumerPaymentUsesConsumerAnchorSeam`. No `t.Run`, no network, no DSN, no env var.
- **TOJ payment server (pinned shape):** new file `apps/core/internal/server/tenant_payment_grpc.go` declaring `TenantPaymentServer` with exactly two handler methods, `CreatePaymentSetupIntent(ctx, *tenantv1.CreatePaymentSetupIntentRequest) (*tenantv1.CreatePaymentSetupIntentResponse, error)` and `SavePaymentMethod(ctx, *tenantv1.SavePaymentMethodRequest) (*tenantv1.SavePaymentMethodResponse, error)`; `JourneyGRPCServer` embeds it and its existing handlers delegate to it. The `journeySession` + tenant-assertion posture, `journey.Service` calls and `journeyGRPCError` mapping stay unchanged. No new service registration, generated stub or gateway/ops client is added; a new wire service would require its own user ruling and is explicitly not authorized here.
- **Interfaces — boundary:** this ticket owns the new consumer method, the narrow interface addition, the two consumer handler call sites and the Go-level TOJ payment owner. The broad payments port, SaaS/journey domain seam, resilience policy, proto/generated stubs, gateway and web page belong to their existing owners and are not edited.

## Plan

1. Implementer (after explicit dispatch and a clean two-half pre-flight at one HEAD): add the consumer-anchored method and the narrow-interface method, update the fake, and route both consumer RPCs through it; add the Go-level `TenantPaymentServer` and embed it in `JourneyGRPCServer`.
2. Implementer: add the three named hermetic fixtures, run the local AC bars, and commit the production + test slice under `Refs: TKT-402` with explicit pathspecs and `git add -p` for `credentialing_port.go`.
3. Testing agent: run the payments suite with coverage and paste outputs into `## Verification`.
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
| 2026-11-25 | **Re-scope in place (user ruling): the fix is a consumer-anchored customer seam, not a classifier change.** `GetOrCreateCustomerRequest.TenantID` is documented as the canonical `tenants.id` and becomes Stripe `metadata['tenant_id']`, yet the marketplace `ConsumerPaymentServer` passes `caller.ConsumerID` into it (`consumer_payment_grpc.go:177,193`). The tenant and consumer populations are both bare UUIDs in one unlabeled namespace on `platform-saas`. SaaS onboarding already has its own handler and subscription-derived seam (`journey/payment.go:224-251`); the missing half is the consumer equivalent. Both pre-flight halves rejected the classifier scope (C+ lifecycle, C technical), with the technical lane independently byte-confirming the symptom patch. The ticket number and filename are retained for link stability; all earlier rows stay byte-identical and this row supersedes their disposition only. | The user ruled the lane split directly; research confirmed the alias is acknowledged only in a call-site comment and is unauthorized by any ADR or ticket. A classifier guard would stop the breaker trip while wrong-anchor writes continue — a `C` under `F` regardless of size. Separating namespaces fixes the cause and leaves SaaS onboarding byte-identical. | Closing TKT-402 and cutting a new ticket (rejected by the user: re-scope in place); patching only the classifier (rejected: symptom patch); widening `GetOrCreateCustomer` with a second mutually exclusive field (rejected: a discriminator and `exactly one` validation become inventable contract decisions, and the tenant seam's byte-identity is weakened); changing the Stripe account topology (rejected: out of scope and owned by the port-family lane). |
| 2026-11-25 | Promotion pre-flight pass 2 at HEAD `9e74892b`: lifecycle half **ACCEPT grade A**; technical half REQUEST-CHANGES **C+** (below the B− floor). Fixes applied by addition; earlier rows remain byte-identical. | Both read-only lanes executed all 15 AC bars. Lifecycle: all pass-1 blockers cleared, R1–R8 traced, 15/15 single-outcome bars, all seven gates green. Technical: cause fix confirmed (grade A on that dimension) but held on five findings — (1) stale `consumer_payment_grpc.go:NNN` pins in Background/Scope/Reproduction (real symbols are `customerAnchor` at `:194` and two `GetOrCreateCustomer` call sites at `:214`/`:258`); (2) interleave disclosure described uncommitted debug-print hunks that do not exist — the file is clean and the two foreign hunks were committed by TKT-401 in `2dd7975a1`; (3) two false HEAD claims in Reproduction (`3fa6ea670` was not the cut; Verification had no HEAD); (4) R6's non-regression trace used `TestStripePortResilience`'s `stubClassify`, not the real classifier; (5) AC13 self-vacuous but jointly guarded by AC11/AC12. Fixes: replaced all non-append-only line pins with symbols, corrected the interleave and HEAD record, added R6 clause plus AC16 and the named real-classifier fixture. | Rejecting the technical verdict (rejected: three false byte-verifiable claims are HOLD blockers under the promotion rubric); editing the decision-log rows that carry the old pins (rejected: append-only forbids rewriting history — they stand as the reasoning true at their date); leaving AC13 unchanged (accepted: LOW, non-blocking because AC11/AC12 are hard `test -f` bars, and folding them in would create a compound box). |
| 2026-11-25 | Draft promotion pre-flight pass 3 at HEAD `a4b49b1335ed980d05978cb9f1ad12272f9e2652`: both halves ACCEPT — technical implementation-detail grade **A**, lifecycle/process grade **A+** — and the ticket flips `draft` → `open` by the 2026-11-14 auto-promotion rule. | Both read-only lanes executed all 16 AC bars at the same HEAD. Deliverable bars are RED because the fix is unlanded (correct); state bars GREEN-legitimate; AC13's self-vacuity is jointly guarded by AC11/AC12 and was accepted as LOW at pass 2. All five pass-2 technical findings are byte-verified closed; no new false pin or tree claim. Lifecycle: 10 append-only decision rows intact, R1–R8 traced, 16/16 single-outcome bars, all nine gates green, foreign TKT-353 finding not attributed. The flip rides this commit together with the README status cell; no AC is ticked and no implementation is dispatched. | Dispatching an implementation lane without an explicit user ruling (rejected: the auto-promotion rule changes only the status, not the dispatch authority); keeping `draft` after both halves ACCEPT at one HEAD (rejected: the standing rule makes the flip automatic in the same change as the flip record); ticking any AC before its bar is met (rejected: status advances with the stage, never ahead of it). |
| 2026-11-25 | **User ruling (by addition): add a dedicated `TenantPaymentServer` to TKT-402 so TOJ keeps working**, and back-step `open` → `draft` for a fresh pre-flight. | The user ruled that because TKT-402 touches the shared payments lane, the tenant-onboarding journey must still work once the change lands, either by a tenant payment RPC server with the same functions as the consumer one. Research showed no dedicated tenant payment service exists at HEAD: the two tenant RPCs live on `JourneyGRPCServer` and are backed by `journey.Service`'s subscription-derived seam. A real new gRPC service would change full method names, require core/gateway stub regeneration and an ops client migration, and would violate the ticket's byte-frozen wire pins; a Go-level `TenantPaymentServer` embedded by `JourneyGRPCServer` gives the lane its own owner while keeping proto, stubs, registration, interceptor set and all 33 payment tests byte-identical. | A new `csprng.tenant.v1.TenantPaymentService` (rejected: wire change, proto/codegen policy TKT-058, ops migration, not authorized by this ruling); moving the handlers without a dedicated owner (rejected: the user asked for a server with the consumer server's functions); cutting a separate ticket (rejected: the user chose re-scope in place); staying `open` after a scope change (rejected: both pre-flight halves must ACCEPT at one HEAD for the new scope). |

## Acceptance criteria

- [ ] **AC1 — The tenant search literal is unchanged (R1).** Pass bar: `cd apps/core && test "$(grep -cF "metadata['tenant_id']:'" internal/payments/credentialing_port.go)" -eq 1` → exit 0.
- [ ] **AC2 — A consumer metadata seam exists (R2).** Pass bar: `cd apps/core && test "$(grep -cF "metadata['consumer_id']:'" internal/payments/credentialing_port.go)" -eq 1` → exit 0.
- [ ] **AC3 — The consumer handler no longer calls the tenant seam (R3).** Pass bar: `cd apps/core && test "$(grep -cF 'GetOrCreateCustomer' internal/server/consumer_payment_grpc.go)" -eq 0` → exit 0.
- [ ] **AC4 — Both consumer RPCs route through the consumer seam (R3).** Pass bar: `cd apps/core && test "$(grep -cF 'GetOrCreateConsumerCustomer' internal/server/consumer_payment_grpc.go)" -eq 2` → exit 0.
- [ ] **AC5 — The consumer seam writes the consumer metadata key (R2, R5).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/payments -run '^TestGetOrCreateConsumerCustomerUsesConsumerMetadata$' -v -count=1 2>&1 | grep -E -- '--- PASS: TestGetOrCreateConsumerCustomerUsesConsumerMetadata \('; }` → exit 0 with one matching `--- PASS:` line.
- [ ] **AC6 — The tenant customer contract is provably unchanged (R1, R5).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/payments -run '^TestGetOrCreateCustomerContractUnchanged$' -v -count=1 2>&1 | grep -E -- '--- PASS: TestGetOrCreateCustomerContractUnchanged \('; }` → exit 0 with one matching `--- PASS:` line.
- [ ] **AC7 — The consumer handler passes the consumer anchor (R3, R5).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/server -run '^TestConsumerPaymentUsesConsumerAnchorSeam$' -v -count=1 2>&1 | grep -E -- '--- PASS: TestConsumerPaymentUsesConsumerAnchorSeam \('; }` → exit 0 with one matching `--- PASS:` line.
- [ ] **AC8 — The payments suite non-regression set is green (R4, R6).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/payments -count=1 -v -run '^(TestStripePortResilience|TestGetOrCreateCustomerAmbiguousRefuses|TestGetOrCreateConsumerCustomerUsesConsumerMetadata|TestGetOrCreateCustomerContractUnchanged)$' 2>&1 | grep -cE '^--- PASS:' | test "$(cat)" -ge 4; }` → exit 0 with at least four top-level `--- PASS:` lines, so the two new fixtures cannot be absent while the bar is green.
- [ ] **AC9 — Core builds (R7).** Pass bar: `cd apps/core && go build ./...` → exit 0.
- [ ] **AC10 — Core vets clean (R7).** Pass bar: `cd apps/core && go vet ./...` → exit 0.
- [ ] **AC11 — The payments test file exists (R5, R7).** Pass bar: `test -f apps/core/internal/payments/consumer_customer_test.go` → exit 0.
- [ ] **AC12 — The server test file exists (R5, R7).** Pass bar: `test -f apps/core/internal/server/consumer_payment_anchor_test.go` → exit 0.
- [ ] **AC13 — Touched Go files are formatted (R7).** Pass bar: `test -z "$(gofmt -l apps/core/internal/payments/credentialing_port.go apps/core/internal/payments/consumer_customer_test.go apps/core/internal/server/consumer_payment_grpc.go apps/core/internal/server/consumer_payment_ports.go apps/core/internal/server/consumer_payment_anchor_test.go apps/core/internal/server/tenant_payment_grpc.go)"` → exit 0. Existence is pinned separately by AC11/AC12/AC17.
- [ ] **AC14 — Documentation integrity is green (R8).** Pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0.
- [ ] **AC15 — An A-floor review row is filed in `## Audit` (R8).** Pass bar: `test "$(sed -n '/^## Audit/,$p' docs/tickets/TKT-402-ambiguous-customer-retry-classification.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [a-z-]*-lead \|.*grade A')" -ge 1` → exit 0. The `sed` scope keeps the grep out of the AC box's own text.
- [ ] **AC17 — The dedicated TOJ payment server file exists (R9).** Pass bar: `test -f apps/core/internal/server/tenant_payment_grpc.go` → exit 0.
- [ ] **AC18 — The TOJ server owns both payment handlers (R9).** Pass bar: `cd apps/core && test "$(grep -cE '^func \(s \*TenantPaymentServer\) (CreatePaymentSetupIntent|SavePaymentMethod)\(' internal/server/tenant_payment_grpc.go)" -eq 2` → exit 0.
- [ ] **AC19 — `JourneyGRPCServer` delegates to the TOJ server (R9).** Pass bar: `cd apps/core && test "$(grep -cF 'TenantPaymentServer' internal/server/journey_grpc.go)" -ge 1` → exit 0.
- [ ] **AC20 — TOJ payment RPC behavior is unchanged (R9).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/server -count=1 -v -run '^(TestPaymentRPCsTenantAdminInWindowHappyPath|TestPaymentRPCsOutOfWindowDenied|TestPaymentRPCsMemberRoleDenied|TestPaymentRPCsAssertionForOtherTenantDenied|TestPaymentRPCsBackendAbsentUnavailable|TestPaymentGRPCDetailProjectionWritesPresenceOnly)$' 2>&1 | grep -cE '^--- PASS:' | test "$(cat)" -ge 6; }` → exit 0 with at least six top-level `--- PASS:` lines.
- [ ] **AC21 — No wire contract changed since promotion (R9).** Pass bar: `test -z "$(git diff --name-only f1abcc64..HEAD -- proto/ apps/core/internal/grpc/pb/ apps/gateway/src/proto/)"` → exit 0.
- [ ] **AC16 — The real classifier keeps transport/429/5xx as failure units (R4, R6).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/payments -run '^TestStripeAttemptClassifyKeepsTransportAnd429AsFailureUnits$' -v -count=1 2>&1 | grep -E -- '--- PASS: TestStripeAttemptClassifyKeepsTransportAnd429AsFailureUnits \('; }` → exit 0 with one matching `--- PASS:` line. This closes the gap left by `TestStripePortResilience`'s `stubClassify`.

## Verification

Each row is filled with the executed command and its observed output at the stage named. No row is filled from intent alone.

| AC | Runner | Stage | Command / output |
| -- | ------ | ----- | ---------------- |
| AC1–AC4 | backend-dev | build | pending — paste grep exit codes and counts |
| AC5–AC8, AC16, AC20 | backend-testing | test | pending — paste `go test -v` `--- PASS:` lines and the suite summary |
| AC17–AC19, AC21 | backend-dev | build | pending — paste `test -f`, grep counts and the diff guard |
| AC9–AC13 | backend-qa | static | pending — paste `go build`, `go vet`, `test -f`, `gofmt -l` outputs |
| AC14 | devops-qa | doc integrity | pending — paste gate totals line and exit code |
| AC15 | backend-lead | code review | pending — paste the `## Audit` row and per-criterion evidence |

## Audit

| Date | Verifier | Verdict / grade | Evidence |
| ---- | -------- | --------------- | -------- |
| — | — | — | — |

## Files touched (TKT-402)

| Path | Intended change | Landing commit |
| ---- | --------------- | -------------- |
| `apps/core/internal/payments/credentialing_port.go` | Add the consumer-anchored method; preserve both foreign hunks verbatim | pending |
| `apps/core/internal/server/consumer_payment_grpc.go` | Replace two tenant-seam calls and the alias comment | pending |
| `apps/core/internal/server/consumer_payment_ports.go` | Add the method to the narrow interface and its fake | pending |
| `apps/core/internal/payments/consumer_customer_test.go` | New hermetic consumer-metadata and tenant-contract fixtures | pending |
| `apps/core/internal/server/consumer_payment_anchor_test.go` | New hermetic handler-routing fixture | pending |
| `apps/core/internal/server/tenant_payment_grpc.go` | New dedicated TOJ payment server owning the two handlers | pending |
| `apps/core/internal/server/journey_grpc.go` | Embed/delegate to the new server; wire and registration unchanged | pending |
| `docs/tickets/TKT-402-ambiguous-customer-retry-classification.md` | Re-scope record (this change) | pending |
| `docs/tickets/README.md` | Index description mirror | pending (project-manager lane) |

## Risks / open questions

- **Duplicate Stripe customers already written under the wrong key.** Consumer UUIDs were written into `metadata['tenant_id']`; after the seam split, the same consumer will be searched under `consumer_id` and a new customer may be created. Repair or dedup of the mis-keyed rows belongs to TKT-347 and is out of this ticket's scope. Record this as a known transition consequence at close.
- **Shared platform account.** Both lanes still use `payments/platform-saas`; the split separates metadata namespaces, not Stripe accounts. A platform-account outage still affects both lanes, with unchanged retry and breaker behavior by design.
- **Interleave.** The two foreign hunks once present in `credentialing_port.go` were committed by TKT-401 in `2dd7975a1` (import grouping plus `Expand`); the file is clean at the re-scope HEAD. Preserve both committed hunks byte-identically; if a new foreign uncommitted hunk appears before dispatch, stage only this ticket's hunks with `git add -p`. Re-verify every byte citation at the implementation HEAD before using it in evidence.
- **Pre-flight must be re-run.** Both halves returned REQUEST-CHANGES (C+ and C) against the classifier-scoped text. After this re-scope, the full two-lane promotion loop must be executed again at one HEAD; no implementation may be dispatched before both halves ACCEPT.
- **No live venue or service authorization.** All proof is hermetic; no DSN, credential, port-forward, Tilt/K8s context or service restart is used or implied.
- **TOJ wire symmetry.** "Dedicated" means a Go-level owner, not a new gRPC service. A real `TenantPaymentService` would change full method names, require core/gateway stub regeneration and an ops client migration, and would need a separate user ruling plus ADR/proto review; it is explicitly out of scope here.
