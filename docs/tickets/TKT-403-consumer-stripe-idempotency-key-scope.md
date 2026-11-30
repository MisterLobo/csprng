<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-403 — Consumer checkout reuses one Stripe idempotency key across three endpoints

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, booking
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`

## Goal

A consumer checkout's single browser-minted idempotency key is still the only key on the gRPC/HTTP wire, but Core derives **distinct, deterministic, endpoint-scoped keys** before calling Stripe. Customer creation, SetupIntent creation and save-method attachment each carry their own key, so a retry replays against the correct endpoint instead of failing with `idempotency_error`. The tenant/FA path, all wire contracts and all retry/breaker values stay byte-identical.

## Requirements

- **R1 — Wire key unchanged.** The proto, HTTP envelope, `Idempotency-Key` header and the caller-minted key value are unchanged; no new field, header or client-side key minting. Supersedes: none.
- **R2 — Endpoint-scoped derivation.** A closed helper in the consumer server package derives a key per Stripe purpose from the validated caller key (`customer`, `setup_intent`, `save_method`). Derivation is deterministic (same caller key → same derived key for a purpose), distinct across purposes, and the derived key still passes `validPaymentKey`. Supersedes: none.
- **R3 — All four call sites migrated.** Both consumer RPCs use derived keys for `EnsureConsumerCustomer`, `CreateSetupIntent` and `SavePaymentMethod`; no raw caller key is forwarded directly to any Stripe call. Supersedes: none.
- **R4 — No cross-lane change.** `payments.ConsumerCustomerPort`, `credentialing_port.go`, the tenant/FA/journey path, Stripe metadata, retry/breaker config and all statuses stay byte-identical. Supersedes: none.
- **R5 — Hermetic proof.** Tests prove distinct keys per endpoint, stability on replay, key-shape bounds, and that the raw key remains the wire value. Supersedes: none.
- **R6 — Toolchain clean.** `go build ./...`, `go vet ./...` and `gofmt -l` clean for touched paths. Supersedes: none.
- **R7 — Documentation integrity and A-floor review.** `node scripts/gate-doc-integrity.mjs` exits 0 and a non-author team lead files `grade A`/`A+` with per-criterion evidence. This fix changes idempotency keys on a payment wire and spans more than five production lines, so the narrow path does not apply. Supersedes: none.

## Background / context

TKT-307c pinned "one `saveKey` per attempt minted at intent creation" and TKT-402 threaded that key unchanged into both the consumer customer seam and SetupIntent creation. Stripe scopes idempotency keys to the endpoint on which they were first used. The same key therefore fails with `idempotency_error` (HTTP 400) when the second endpoint sees it.

The browser key is a 43-character base64url value (`apps/web/src/lib/booking/idempotency.ts:56,64`); `validPaymentKey` permits up to 200 printable ASCII characters (`apps/core/internal/server/consumer_payment_grpc.go:66-76`), so a short purpose suffix stays within both Core and Stripe limits. The caller key stays stable, preserving replay semantics for each endpoint independently.

Related: [TKT-402](TKT-402-ambiguous-customer-retry-classification.md) (`done`) delivered the consumer seam; [TKT-307c](TKT-307c-consumer-checkout-payment.md) (`done`) owns the checkout page and the single-key pin; [TKT-401](TKT-401-core-path-logging.md) (`done`) owns the `coreexit` records.

## Scope

- **In scope:**
  - One derivation helper **in `consumer_payment_grpc.go` itself** and its four call sites in that same file.
  - Hermetic tests in `apps/core/internal/server/`.
  - This ticket's decision log, verification, audit and status/index records.
- **Out of scope / non-goals:**
  - Browser/web checkout page, gateway route, proto, generated stubs, HTTP/gRPC envelope or key header.
  - `payments.ConsumerCustomerPort`, `credentialing_port.go`, tenant/FA/journey payment paths and Stripe metadata keys.
  - Retry counts, backoff, breaker thresholds, error classification or `coreexit` field shapes.
  - Schema, migrations, env vars, account refs or Stripe SDK replacement.
  - Re-keying customers already created under the old raw key (see Risks).

### Scope boundary table

| Interface consumed | This ticket's half | Owning lane / ticket half |
| --- | --- | --- |
| `req.GetIdempotencyKey()` (proto field) | Read it unchanged, validate once, use it as the derivation base | Wire contract owned by TKT-307c; byte-identical |
| `validPaymentKey` (`consumer_payment_grpc.go:66`) | Apply it to derived keys too; no change to its rules | Consumer lane owns it; unchanged |
| `s.customers.EnsureConsumerCustomer` / `s.port.CreateSetupIntent` / `s.port.SavePaymentMethod` | Pass the purpose-derived key instead of the raw key | Ports owned by TKT-402/TKT-156b; unchanged |
| Gateway/web checkout | Nothing | TKT-307c owns it; byte-identical |

## Reproduction

**Steps to reproduce**

1. In Stripe test mode, complete a consumer checkout that reaches `POST /api/v1/bookings/<id>/payment/setup-intent`. The browser sends one valid 43-character `Idempotency-Key` (placeholder `<KEY>`; the live value is deliberately not recorded here).
2. Observe Core forwarding that same `<KEY>` to `EnsureConsumerCustomer` (customer create, `/v1/customers`) at `consumer_payment_grpc.go:225` and to `CreateSetupIntent` (`/v1/setup_intents`) at `:231-234`.
3. `SavePaymentMethod` similarly forwards the same `<KEY>` to the customer seam (`:266`) and the save/attach call (`:272-275`).
4. Inspect the Stripe 400 and the `coreexit` record for `consumerpayment.CreatePaymentSetupIntent`.

**Expected:** each Stripe endpoint receives its own deterministic key derived from `<KEY>`; both legs succeed and a retry replays safely per endpoint.

**Actual:** Stripe returns HTTP 400 `idempotency_error`: "Keys for idempotent requests can only be used for the same endpoint they were first used for"; Core logs `reason_code=backend_outage`, `cause_class=stripe_unavailable`, `status=Unavailable`, and the page renders the generic payment error.

**Reproduces on:** live 2026-11-25 report at HEAD `1a5e52d1` (after TKT-402 close). Hermetic reproduction is the new fixture in AC3.

**The fix** — not landed; the implementer will add `derivedStripeKey(base, purpose string) string` in the consumer server package with closed purposes `customer`, `setup_intent`, `save_method`, validate each derived key with `validPaymentKey`, and replace the four raw-key forwards at `consumer_payment_grpc.go:225,233,266,275` with derived keys. This fixes the cause — endpoint-scoped idempotency — rather than masking the 400.

## Implementation details

- **Helper:** `derivedStripeKey(base, purpose string) string` in `apps/core/internal/server/consumer_payment_grpc.go`; closed purpose constants `consumerKeyPurposeCustomer = "customer"`, `consumerKeyPurposeSetupIntent = "setup_intent"`, `consumerKeyPurposeSaveMethod = "save_method"`; result `base + ":" + purpose`. No hashing, no encoding, no randomness, no new dependency. The `:43` browser key plus suffix is ≤ 56 chars, under `validPaymentKey`'s 200-char bound.
- **Call sites:** `CreatePaymentSetupIntent` uses the `customer` key for `EnsureConsumerCustomer` and the `setup_intent` key for `CreateSetupIntent`; `SavePaymentMethod` uses the `customer` key and the `save_method` key. The caller key itself is validated once per RPC exactly as today.
- **Replay semantics:** same caller key + same purpose always yields the same Stripe key, so a retried save intent replays on each endpoint independently. Keys minted before this fix are not reused for the derived endpoints; that transition is accepted and recorded in Risks.
- **Tests:** new `apps/core/internal/server/consumer_payment_idempotency_test.go` with top-level tests `TestConsumerPaymentUsesDistinctStripeIdempotencyKeys` and `TestDerivedStripeKeyIsStableAndBounded`. Hermetic fakes capture the keys actually passed to the customer port and to `CreateSetupIntent`/`SavePaymentMethod`; assert three distinct values, no raw key among them, stability across two calls, and `validPaymentKey` acceptance. No `t.Run`, no network, no DSN, no env var.
- **Interfaces — boundary:** this ticket owns the helper, the four call sites and the new fixture. The browser key contract, ports, tenant lanes and `coreexit` vocabulary belong to their existing owners and are not edited.

## Plan

1. Implementer (after explicit dispatch and a clean two-half pre-flight at one HEAD): add the helper and update the four call sites; add the named hermetic fixture; run local AC bars; commit under `Refs: TKT-403` with explicit pathspecs.
2. Testing agent: run the scoped server suite with coverage and paste outputs into `## Verification`.
3. QA agent: run static gates and file `## Audit` rows.
4. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage, run static analysis, and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed under `Refs: TKT-403`, QA green cited from `## Audit`; record close verdict + commit SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Cut a new standalone `bugfix` ticket at P1, status `draft` | A committed product path returns an error to a real caller on every checkout that reaches the second Stripe endpoint; P1 is the live-path correctness band. TKT-402 and TKT-307c are `done` and own different slices, so a new ticket is the ticket-first form. | Reopening TKT-402 (rejected: done ticket with its own close SHAs); no ticket (rejected: bugfix rule); changing the browser key contract (rejected: TKT-307c owns it and all clients would have to change). |
| 2026-11-25 | Derive endpoint-scoped keys inside Core instead of minting more client keys | Stripe scopes idempotency by endpoint, so the client's single logical save intent must remain one key; deriving in Core keeps that contract and makes replay independent per endpoint. The 200-char Core bound leaves ample room for a short suffix. | Three browser keys (rejected: wire change and client rollout); no idempotency on some legs (rejected: loses replay safety); random per-call keys (rejected: breaks replay entirely). |
| 2026-11-25 | Full A-floor code review regardless of diff size | This changes idempotency keys on a payment wire, an explicitly escalated class, and the production diff exceeds five lines. | Narrow ≤5-line path (rejected: risk escalation overrides line count). |
| 2026-11-25 | Do not record the live key or dashboard URL from the report | The pasted key is a credential-like request identifier and the URL is machine- and account-specific; the reproduction uses `<KEY>` and the 43-char shape only. | Copying the raw line (rejected: secret/path hygiene and no durable value needed). |
| 2026-11-25 | Draft promotion pre-flight pass 1: both halves REQUEST-CHANGES, grade **C+** (below B−). Fixes applied by addition; no earlier row rewritten. | Technical and lifecycle lanes agreed on the load-bearing defects: AC1 expected 4 occurrences while the pinned design (one definition + four call sites, all in `consumer_payment_grpc.go`) yields 5, and the `|| echo 0` guard produced `0\n0` so `test` exited 2 — RED-broken. AC2's struct-field regex missed the two positional `EnsureConsumerCustomer` forwards; R1 (wire key unchanged) was traced by no AC; the linked session had no TKT-403 section. Fixes: AC1 now greps the pinned file, expects 5, and normalizes via `awk`; AC12 pins the two positional forwards to zero; AC13 adds a `git diff --name-only` wire guard citing R1; every `three call sites`/`three raw-key forwards` phrasing was corrected to four (the three *endpoints* wording stands); this session section is appended with the verdict. | Rejecting the verdict (rejected: C+ below floor and AC1 unmeetable); leaving the helper file unstated (rejected: a green would depend on an implementer guessing placement); dropping R1 (rejected: the wire key contract is the invariant this fix must preserve). |
| 2026-11-25 | Draft promotion pre-flight pass 2 at HEAD `a5bff319e715f1d760168b45e81abff7c90db4bc`: both halves ACCEPT — technical **A−**, lifecycle **A** — and the ticket flips `draft` → `open` by the 2026-11-14 auto-promotion rule. | All 13 AC bars executed at one HEAD; AC1 control-proved (awk normalizer gives clean RED 1, one-definition-plus-four-calls gives 0); AC2+AC12 jointly cover all four raw forwards; AC13 wire guard non-vacuous; R1–R7 traced; nine gates green. Non-blocking residuals recorded by the technical lane: AC13's pathspec omits the app-local consumer proto (out of implementer scope), a max-length base key could exceed `validPaymentKey` after suffix (existing InvalidArgument envelope applies), and AC9 is partly vacuous but jointly guarded by AC8. | Dispatching without explicit user ruling (rejected: auto-promotion changes only status); keeping `draft` after both halves ACCEPT at one HEAD (rejected: standing rule). |

## Acceptance criteria

- [x] **AC1 — The derivation helper exists in the pinned file (R2).** Pass bar: `cd apps/core && test "$(grep -cF 'derivedStripeKey(' internal/server/consumer_payment_grpc.go 2>/dev/null | awk '{n=$1} END{print n+0}')" -eq 5` → exit 0 for one definition plus four call sites in `consumer_payment_grpc.go`. The `awk` normalizes both a zero-match count and a missing file to `0`, so the draft state is a clean RED (1), not a grep error (2).
- [x] **AC2 — Raw keys are no longer forwarded to Stripe (R3).** Pass bar: `cd apps/core && test "$(grep -cE 'IdempotencyKey:[[:space:]]+req\.GetIdempotencyKey\(\)' internal/server/consumer_payment_grpc.go)" -eq 0` → exit 0.
- [x] **AC3 — Three endpoint-scoped keys are observed (R2, R5).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/server -run '^TestConsumerPaymentUsesDistinctStripeIdempotencyKeys$' -v -count=1 2>&1 | grep -E -- '--- PASS: TestConsumerPaymentUsesDistinctStripeIdempotencyKeys \('; }` → exit 0 with one matching `--- PASS:` line.
- [x] **AC4 — Derived keys are stable and bounded (R2, R5).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/server -run '^TestDerivedStripeKeyIsStableAndBounded$' -v -count=1 2>&1 | grep -E -- '--- PASS: TestDerivedStripeKeyIsStableAndBounded \('; }` → exit 0 with one matching `--- PASS:` line.
- [x] **AC5 — The TKT-402 consumer fixtures still pass (R4).** Pass bar: `cd apps/core && { set -o pipefail; go test ./internal/server -count=1 -v -run '^(TestConsumerPaymentPassesBothAnchors|TestCriticalPath.*)$' 2>&1 | grep -cE '^--- PASS:' | awk '{exit !($1>=7)}'; }` → exit 0 with at least seven top-level `--- PASS:` lines.
- [x] **AC6 — Core builds (R6).** Pass bar: `cd apps/core && go build ./...` → exit 0.
- [x] **AC7 — Core vets clean (R6).** Pass bar: `cd apps/core && go vet ./...` → exit 0.
- [x] **AC8 — The new test file exists (R5, R6).** Pass bar: `test -f apps/core/internal/server/consumer_payment_idempotency_test.go` → exit 0.
- [x] **AC9 — Touched Go files are formatted (R6).** Pass bar: `test -z "$(gofmt -l apps/core/internal/server/consumer_payment_grpc.go apps/core/internal/server/consumer_payment_idempotency_test.go)"` → exit 0. Existence is pinned by AC8.
- [x] **AC10 — Documentation integrity is green (R7).** Pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0.
- [x] **AC12 — No raw customer-seam key forward remains (R3).** Pass bar: `cd apps/core && test "$(grep -cF 'caller.Kid, req.GetIdempotencyKey())' internal/server/consumer_payment_grpc.go 2>/dev/null | awk '{n=$1} END{print n+0}')" -eq 0` → exit 0. This closes the two positional forwards AC2's struct-field regex cannot see.
- [x] **AC13 — The wire contract is unchanged (R1).** Pass bar: `test -z "$(git diff --name-only fa3c2568..HEAD -- proto/ apps/web/src/lib/booking/idempotency.ts apps/web/src/app/bookings/ apps/gateway/src/booking/)"` → exit 0. The browser key, header and all wire artifacts stay byte-identical.
- [x] **AC11 — An A-floor review row is filed (R7).** Pass bar: `test "$(sed -n '/^## Audit/,$p' docs/tickets/TKT-403-consumer-stripe-idempotency-key-scope.md | grep -cE '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [a-z-]*-lead \|.*grade A')" -ge 1` → exit 0.

## Verification

Each row is filled with executed command and observed output at the stage named.

| AC | Runner | Stage | Command / output |
| -- | ------ | ----- | ---------------- |
| AC1, AC2, AC12, AC13 | backend-dev | build | exit 0 each — helper count 5 (1 definition + 4 calls), raw struct forwards 0, positional customer forwards 0, wire diff empty (commit `9aeff123`) |
| AC3–AC5 | backend-testing | test | exit 0 each — AC3/AC4 one pinned `--- PASS:` line; AC5 seven top-level PASS lines; consumer family 4/4 PASS; full-package total 70.1% ≥60%, `derivedStripeKey` 100%, changed call sites hit; hermetic, no DSN/env |
| AC6–AC9 | backend-qa | static | exit 0 — `go build ./...`, `go vet ./...`, SA1019 zero hits, `gofmt -l` silent on all three committed paths; `test -f` new fixture file |
| AC10 | devops-qa | doc integrity | PASS — `node scripts/gate-doc-integrity.mjs --quiet` exit 0 at HEAD `66179df5`; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1; VERDICT PASS |
| AC11 | backend-lead | code review | PASS — grade A code-review row filed in `## Audit` by backend-lead on 2026-11-25 at commit `66179df5` (independent team lead, not the implementer) |

## Audit

| Date | Verifier | Verdict / grade | Evidence |
| ---- | -------- | --------------- | -------- |
| 2026-11-25 | backend-testing | Testing gate — scoped suites with coverage | PASS — AC3/AC4 one pinned `--- PASS:` line each; AC5 seven top-level PASS lines; consumer family 4/4; full-package 70.1% (floor 60%), `derivedStripeKey` 100%, `CreatePaymentSetupIntent` 79.3%, `SavePaymentMethod` 67.7%; four unrelated full-suite failures disclosed, not attributed. |
| 2026-11-25 | backend-qa | Static gate — build, vet, staticcheck, gofmt, added-line audit | PASS — build/vet 0; SA1019 0 hits; gofmt silent on all three committed Go files; no secret, raw id in logs, deprecated API or dead code; no proto/gateway/web/credentialing/journey/retry config edit. Disclosed: Files touched table listed 2 Go paths but the commit has 3 (the TKT-402 anchor fixture was updated to the derived keys) — corrected in this close record. |
| 2026-11-25 | backend-lead | Code review — seven criteria, A floor (independent team lead, not the implementer) | **PASS — grade A** — Preconditions: ticket-path `git status --short` empty; all 3 impl files in `9aeff123` with `Refs: TKT-403`; `go build ./...` 0, `go vet ./...` 0, `gofmt -l` silent, `go tool staticcheck -checks SA1019 ./internal/server/...` 0. A Quality: closed purpose constants + `derivedStripeKey` at `consumer_payment_grpc.go:79-93`, result `base + ":" + purpose`; validation at :231-243/:284-296 reuses the existing InvalidArgument envelope; grep count 5 (1 def + 4 calls), no dead code. B Pragmatic: commit touches exactly 3 in-scope paths; no dependency, proto, gateway, web, credentialing, journey or retry change. C Secure: 0 raw struct forwards and 0 positional customer forwards; raw key read only at :231/:235/:284/:288; no key in any `logCoreExit`/zap call; no live key or dashboard URL in code, tests, ticket or session (`<KEY>` placeholder only); negative test proves no Stripe call after a derived-key refusal (`consumer_payment_idempotency_test.go:113-142`). D Production-grade: two-mode interface seam intact (`consumer_payment_ports.go:30-88`) — fake exercised hermetically, live `StripeCredentialingPort` pinned at :38 receiving the same derived keys via the interface, fake opt-in and refused in production (:73-88); skipping a live Stripe boot is deliberate and recorded in `## Risks` — the change is pure deterministic string derivation with no live-only behavior. E Testability: two new top-level hermetic tests assert three distinct keys across four forwards, wire key unchanged, replay stability, ≤200 bound and the InvalidArgument negative path; executed `-count=1` → 3/3 `--- PASS`, `ok 0.016s`. F Goal & Scope: R1-R6 and AC1-AC9/AC12/AC13 verified; wire diff empty; anchor update is the legitimate derived `:customer` assertion; no stub or contract drift; ticket implementation details (:75-82) match the tree and agree with the ACs. G Hygiene: build/vet/staticcheck/gofmt clean on touched paths; no new dependency or deprecated API. |
| 2026-11-25 | backend-lead | Close — done, 13/13 ACs ticked, grade A review at 66179df5 | PASS — implementation `9aeff1232d0af8458396ccbb51cd8e9c976aa239`; QA evidence `d5b2388327eb07267ce91a5449f7b3ca20d2efda`; code review `66179df5268c0d555d0b6ac18a65e011222de1fa`; final doc-integrity PASS (exit 0, REGRESSION=0); done-ac-ticked PASS; audit-placeholder PASS. Open follow-ups: persisted customer ref ticket; TKT-347 mis-keyed cleanup; transition note that pre-fix Stripe keys are not reused for derived endpoints. |

## Files touched (TKT-403)

| Path | Intended change | Landing commit |
| ---- | --------------- | -------------- |
| `apps/core/internal/server/consumer_payment_grpc.go` | Add derivation helper and replace four raw-key forwards | `9aeff123` |
| `apps/core/internal/server/consumer_payment_idempotency_test.go` | New hermetic endpoint-key fixtures | `9aeff123` |
| `apps/core/internal/server/consumer_payment_anchor_test.go` | Update TKT-402 anchor fixture to expect derived `:customer` keys | `9aeff123` |
| `docs/tickets/TKT-403-consumer-stripe-idempotency-key-scope.md` | Ticket cut | pending |
| `docs/tickets/README.md` | Index row | pending |

## Risks / open questions

- **Transition:** Stripe keys used before this fix are not the derived keys; an in-flight checkout at deploy time may need a fresh attempt. Accepted; no client rollout required.
- **Endpoint coverage:** three Stripe endpoints are in scope (customer create, setup-intent create, save/attach). If a future consumer RPC adds a Stripe call, it must derive its own purpose key — recorded for the owning lane.
- **No live venue:** all proof is hermetic; no Stripe credential, DSN, port-forward or service restart is used or implied.
- **Tenant path frozen:** no change to credentialing port, journey/FA RPCs, ops/gateway/web or generated stubs.
