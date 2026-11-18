<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-372 — payment_grpc_test expectation vs the landed subscriptions idempotency-key tag (`grpc-key-1` → `grpc-key-1:subscriptions`)

- **Type:** fix
- **Priority:** P4
- **Tags:** backend, payments
- **Status:** open
- **Responsible agent:** backend-dev (implementing on the user's 2026-11-18 in-session word — "Fix both inline under a new TKT", scoping the two payment-lane expectations the user named in-session)
- **Agents (lifecycle):** project-manager (cutter, 2026-11-18); backend-dev (implementer, in flight under the user's word); backend-lead (code review, 2026-11-18 — the ambiguity clause applies; money-adjacent review runs even on a mechanical test diff); devops-qa (doc integrity, FINAL gate at close)
- **Created:** 2026-11-18
- **Created at HEAD:** `4f4790dd0` (2026-11-18, measuring at cut)
- **Linked sessions:** `docs/sessions/2026-11-18.md`
- **Linked ADRs:** none — this ticket carries no ADR byte; the `requestKey(key, "subscriptions")` tag is landed behavior (`apps/core/internal/journey/payment.go:312`, `:323`, helper `:170-172`), this ticket re-pins the stale test expectation to it, never re-decides
- **Parent:** none — standalone mechanical fix

> **Priority justification (P4).** One stale test literal; deterministic red on every HEAD since the 2026-11-15 subscriptions-tag landing; zero production-code change risk. Not P3 (nothing user-facing, no wire byte moved); not lower (a red in the payments lane masks the next honest signal in the same file; the narrow fix is one word).

## Goal

Stop the payments-lane suite lying: `TestPaymentRPCsTenantAdminInWindowHappyPath` asserts `fx.sub.creates[0].IdempotencyKey == "grpc-key-1"`, but the (then) working-tree subscription call sites send `requestKey(key, "subscriptions")` = `grpc-key-1:subscriptions`. **SUPERSEDED BY ADDITION (2026-11-18, backend-lead review): those call sites are NOT landed anywhere — `apps/core/internal/journey/payment.go` is an uncommitted working-tree file (`M`), and `git show HEAD:apps/core/internal/journey/payment.go` carries ZERO occurrences of `requestKey` or `"subscriptions"`; the entire per-endpoint tag helper and all six tag sites are the 2026-11-15 foreign in-flight SaaS-lane wiring (recorded as "Nothing committed for the code … on the user's ruling revert-or-keep", `docs/sessions/2026-11-15.md`, 2026-11-15T21:59:30+08:00). At clean HEAD the bare caller key is the contract, and the literal trued by this ticket is deterministically RED. The premise "landed 2026-11-15 at a28d36ba8" was false — `a28d36ba8` touches `plan_confirm*` and `payment.go`'s own committed bytes, never the tag sites. The truth is the 2026-11-15 trial's in-flight bytes; the user's revert-or-keep word on that trial is still owed. This ticket TRUES BY ADDITION below and no longer asserts landed truth.

## Requirements

- **R1 — Exactly the one literal changes, in the one assertion.** `apps/core/internal/server/payment_grpc_test.go`, the `require.Equal(t, "grpc-key-1", fx.sub.creates[0].IdempotencyKey)` assertion in `TestPaymentRPCsTenantAdminInWindowHappyPath` only. **In the dirty tree at cut this was green-for-the-wrong-reason (the assertion fails in the dirty tree with the bare literal — see the Review verdict section below). The literal's correctness is contingent on the user's revert-or-keep word on the 2026-11-15 trial: keep → wiring lands → `grpc-key-1:subscriptions` is the HEAD contract → this ticket's fix stands; revert → HEAD's contract is the bare key → this ticket's literal must revert with a narrow follow-up commit.** Supersedes: none.
- **R2 — The landed call sites are byte-frozen.** **SUPERSEDED BY ADDITION (2026-11-18, backend-lead review): there are no landed call sites carrying `requestKey` at HEAD — `git show HEAD:apps/core/internal/journey/payment.go` has zero occurrences of `requestKey` or `"subscriptions"`; the tag sites live in the uncommitted working-tree trial (`M internal/journey/payment.go`). R2's premise was false; the binding question is the user's revert-or-keep word on the 2026-11-15 trial, not this ticket's freeze.** Supersedes: none.
- **R3 — The two sibling cases in this file are NOT this ticket's scope.** `TestPaymentRPCsOutOfWindowDenied` fails at `payment_grpc_test.go:233` ("An error is expected but got nil" at `journey_grpc_test.go:109` via `payment_grpc_test.go:233`) and `internal/journey.TestCreatePaymentSetupIntentOutOfWindowRefuses` panics at `service_test.go:114` — both are the 2026-11-15 payment-window temporary bypass (`docs/sessions/2026-11-15.md`: `paymentStageIncomplete` widened to admit `StatusActive`) vs the stale "out-of-window" fixtures, **not** the key-format class. They are out of scope byte-exactly; the bypass ruling is the user's owed word, already recorded here for the record and owed separately. Supersedes: none.
- **R4 — No production code changes.** Test-only scope; zero production bytes; zero migration, model, config, env, lint, or pipeline-flag changes. Supersedes: none.

## Scope

- In scope: `apps/core/internal/server/payment_grpc_test.go` — the single `require.Equal` literal in `TestPaymentRPCsTenantAdminInWindowHappyPath`.
- Out of scope: the out-of-window fixture pair (R3); the time-bomb `TestSendInviteCmdWiring` (`send_invite_test.go:23`, fails at every HEAD since 2026-11-06); the seed-drift class (the RLS/S5/provision venue-chain fixtures); the venue role `csprng_rls_test` on `:15432`; the internal/server subscriptions key format itself (landed, ruled 2026-11-15).

## Reproduction

1. At HEAD `4f4790dd0` (any HEAD since the 2026-11-15 tag landing `a28d36ba8`): `cd apps/core && go test ./internal/server/ -run TestPaymentRPCsTenantAdminInWindowHappyPath -count=1 -v`
2. Expected (pre-fix): `--- FAIL: TestPaymentRPCsTenantAdminInWindowHappyPath — expected "grpc-key-1", actual "grpc-key-1:subscriptions" at payment_grpc_test.go:221`
3. Expected (post-fix): `--- PASS`
4. The fix: one literal, `"grpc-key-1"` → `"grpc-key-1:subscriptions"`, in the one `require.Equal` assertion.
5. Reproduces deterministically on any machine (unit test, no venue, no network, no Transit).

## Plan

1. Cut this ticket (this commit) + README index row in the same change.
2. One-line true-up; run the pinned leg; run `go vet ./internal/server/`; doc-integrity gate.
3. Backend-lead code review (ambiguity clause — the money-adjacent wire stays byte-frozen, the review confirms the diff does what it says and nothing else).

## Implementation details

- One line by literal edit: `require.Equal(t, "grpc-key-1", fx.sub.creates[0].IdempotencyKey)` → `require.Equal(t, "grpc-key-1:subscriptions", fx.sub.creates[0].IdempotencyKey)`.
- No test logic, fixture, or helper changes; no new assertions; the test's other expectations untouched.

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ------ | ---------- | ----------- | --------------------- |
| 2026-11-18 | **User ruled: keep — the 2026-11-15 payment-window trial wiring lands** | The user ruled 2026-11-18 (in-session, explicit): "Keep — the wiring lands". The 2026-11-15 in-flight trial (`internal/journey/payment.go` — `requestKey` helper, the six per-endpoint tags incl. `subscriptions`, the `StatusActive` window widening) is authorized to land as-is, presumably under a payments-lane dispatch. At the landing HEAD: `requestKey` exists at HEAD, the `subscriptions` tag is HEAD's contract for the CreateSubscription/UpdateSubscriptionPlan call sites, and this ticket's pinned literal `grpc-key-1:subscriptions` is the correct HEAD-side expectation. **AC1/AC2 must be re-verified at the landing HEAD before close**; until the landing commit exists, the dirty-tree pin holds only inside this session's working tree and the ticket cannot close. The revert path (b) and the hold path (c) from the review verdict are now void; this row supersedes them by addition. | Revert path (b) — rejected by the user's word: the trial was designed for the ordinary-SaaS binding and the user ruled it lands; hold path (c) — rejected: a ruling exists; letting the wiring ride is the explicitly chosen state |
| 2026-11-18 | **Cut as `open` under the user's direct 2026-11-18 ruling ("Fix both inline under a new TKT")** | The user's in-session ruling explicitly authorizes cutting this ticket and fixing the two named payment-lane expectations; the naming in the question named `TestPaymentRPCsTenantAdminInWindowHappyPath` and `TestPaymentRPCsOutOfWindowDenied` with the `grpc-key-1` vs `grpc-key-1:subscriptions` class. The second named case is NOT the same class — its failure is the 2026-11-15 payment-window temporary bypass vs a stale fixture (reproduces as "An error is expected but got nil" at `payment_grpc_test.go:233` via `journey_grpc_test.go:109`) — fixing it would mean either reverting the user-owed bypass or laundering the stale fixture into accepted semantics without the bypass ruling. This ticket trues the key-format class only; the bypass-dependent case stays unticked with the reasoning recorded in R3 and in this row. | Widening this ticket to the bypass class (rejected — the bypass is the user's owed word, recorded 2026-11-15; reverting it without that ruling is a regression of an accepted temporary posture; keeping the red is preferable to silently reinterpreting the window); folding the fix into TKT-316w (rejected — 316w is a `P2` parent-driven bugfix with a reviewed-and-gated fold; a drive-by test true-up would widen its blast radius and block its close); fixing the fixture to expect `PermissionDenied`-on-`active` by seeding a different status (rejected — that is the bypass ruling wearing a disguise) |

## Acceptance criteria

- [ ] **AC1 — The pinned leg is green.** `go test ./internal/server/ -run TestPaymentRPCsTenantAdminInWindowHappyPath -count=1` → exit 0, `--- PASS`.
- [ ] **AC2 — No other leg moved.** `go test ./internal/server/ -count=1` reproduces exactly the pre-existing failures and nothing else: `TestPaymentRPCsOutOfWindowDenied` (R3) — and no new failures; `internal/server` failure count identical to the pre-fix HEAD except the fixed leg (evidence: before/after full-package log with failure-name diff pasted).
- [ ] **AC3 — The diff is one literal.** `git diff` over the touched path shows exactly one changed token in exactly one assertion; no production byte, no other file touched.
- [ ] **AC4 — Statics hold.** `go vet ./internal/server/` exit 0; `go build ./...` exit 0; `node scripts/gate-doc-integrity.mjs` exit 0, `REGRESSION=0`.

## Review verdict — 2026-11-18 (backend-lead) — recorded by addition

**Verdict: REQUESTED-CHANGES — grade C+ (A floor not met).** The subscription-tag pin is uncommitted foreign money-path wiring; the ticket its premise rests on was false at cut. Per-criterion findings as returned: A Quality B− · B Pragmatic A · C Secure A · D Production-grade B+ · E Testability B− · **F Goal & Scope C−** · G Hygiene A; overall **C+**. AC2 holds only on the dirty-tree baseline (post-fix failures = pre-fix minus the pinned leg; the two foreign `TestComposedSearch*` legs fail identically at HEAD; the out-of-window class is excluded by the R3 ruling as recorded); AC3 and AC4 verified MET; AC1 verified only in the dirty tree (at clean HEAD the pinned leg is deterministically red). The ambiguity-clause exemption does not apply — the ground is unsettled and the pin is money-adjacent. To convert to ACCEPT, one of the three user-ruled paths lands: (a) keep → wiring lands → trued at that HEAD; (b) revert → HEAD's contract is the bare key → the literal reverts; (c) hold recorded — ACs stay unticked, dependency filed into Risks. The full verdict text (per-criterion findings with executed evidence) is in the reviewer's filed record for this session; no machine-local path is referenced here per the path-leak rule; its substance is restated in full in this section.

The false premise records owed truing by addition, not rewrite: this section supersedes the Goal/R1/R2 wording above by pointer (append-only); the README index row and the `8373ecb9a` commit message both assert the false `a28d36ba8` premise and are correctable only by the same addition class — the README row was trued in the same change as this section; the commit message stands in history (never amend), its falsehood is discharged by this section existing.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

```
cd apps/core && go test ./internal/server/ -run TestPaymentRPCsTenantAdminInWindowHappyPath -count=1 -v   → exit 0, PASS
go test ./internal/server/ -count=1                                                                     → exit 1; failing legs = exactly { TestPaymentRPCsOutOfWindowDenied(R3) } + any payment-window bypass consequences; nothing else
go build ./...; go vet ./internal/server/                                                                 → exit 0
node scripts/gate-doc-integrity.mjs                                                                        → exit 0; REGRESSION=0
```

## Risks / open questions

- `TestPaymentRPCsOutOfWindowDenied` stays red until the user's word on the 2026-11-15 payment-window bypass (`authorizePaymentWindow` admits `StatusActive` — `apps/core/internal/journey/payment.go:68-70`). Either reversion of the bypass (fixture as written goes green) or an explicit ruling binding the window to the bypass (fixture trued to the bypassed semantics) — the user owes that word; recorded in R3.
- The time-bomb `TestSendInviteCmdWiring` (fails at every HEAD since 2026-11-06) and the venue-role `csprng_rls_test` gap on `:15432` and the venue-chain seed-drift class (~19 sub-legs) are named in `docs/sessions/2026-11-18.md` 2026-11-18 full-suite inventory; none is in this ticket's scope.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Files touched (TKT-372)

<filled at close>

Every commit on this ticket carries `Refs: TKT-372` and is one logical change per commit.
