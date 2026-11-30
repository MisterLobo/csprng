<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051l — Tenant payment webhook secret seam (ADR-039 D21, fail-closed resolver)

- **Type:** feature
- **Priority:** P3
- **Tags:** crypto, backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); (implementer, pending); (testing, pending); (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) D21/D21a/D21b (payment credential seam — accepted), [ADR-008-...](ADR-008-payment-provider.md) (provider port — live per-tenant secret source; out of scope handoff), [TKT-124](TKT-124-l2-tenant-root-key.md) (TRK/key lifecycle parent)
- **References:** `apps/core/internal/booking/service.go:220-223` (`Service.verifier` — the single shared verifier), `apps/core/internal/booking/payment.go:149-163` (`HMACVerifier` holds one `[]byte`), `payment.go:169-201` (MAC binds the event time), `payment.go:216-230` + `:240` (the three 403/403/429 refusal sites), `payment.go:226` (verify call), `payment.go:294-297` (the "kid is the tenant scope … NEVER from the payload" rule)

## Goal

Replace the booking package's single shared payment-signing verifier with the tenant-scoped `PaymentVerifierResolver` seam that ADR-039 D21 commits to, so a per-tenant webhook signal is verified against **that tenant's own secret only**, fail-closed. After this ticket: the resolver is `(kid) → SignatureVerifier`; a nil resolver, a resolver miss (no per-tenant secret for the tenant), or no verifier refuses **every** signal with D10b's single 403 `PAYMENT_SIGNATURE_INVALID` and writes nothing; a valid signal under the tenant's verifier is accepted. The live per-tenant secret lookup stays the **payment-port lane's** job (ADR-008 — unbuilt), injected as the resolver implementation; this ticket owns the seam, the fail-closed wiring, the no-shared-secret guarantee, and the single-refusal collapse. Until the provider port is wired, the payment leg stays refuse-only (consistent with D21).

## Background / context

- ADR-039 D21 (accepted): the booking package gains a **tenant-scoped verifier resolver** seam — `(kid) → SignatureVerifier` — mirroring the domain's own phrase "the tenant-scoped endpoint-secret mapping" (`payment.go:294-295`); the per-tenant secret is the provider account's own webhook secret, and the resolver returns a verifier bound to **that tenant's** secret only. Fail-closed: no resolver, no secret for the tenant, or no verifier ⇒ every signal is refused and nothing mutates.
- D21a: the per-tenant secret is a **requirement** — a secret is never shared across tenants; a resolver that would have to return a platform-wide secret for a tenant **must refuse instead**; the shared-secret fallback is **forbidden** (it would void D10b's claim that "an attacker who names tenant A can produce a valid signal for A only by holding A's secret").
- D21b: the rotation rule — a secret change is accepted for a **bounded overlap window** (provider's retry window + the domain's `DefaultSignatureTolerance` of 5 minutes, `payment.go:58`), the previous secret is revoked at the end of that window, and there is no "accept the old secret forever" mode.
- Today the booking package uses ONE shared secret: `Service.verifier` is a single `SignatureVerifier` (`service.go:220-223`) and `HMACVerifier` holds one `[]byte` (`payment.go:149-163`) — which is exactly the defect D21 identifies as the reason "an attacker who names tenant A can produce a valid signal for A only by holding A's secret" is a non-sequitur today.
- The payment leg authenticates by the **provider's signature**, not a session JWT: `ApplyPaymentSignal` is deliberately **excluded** from the JWT-claims interceptor's enforced set (D9a, D10) — it carries `raw_body` + `signature` and reads the tenant from the `x-payment-tenant` routing hint the signature authenticates (D10b), never from the payload (D10a) and never from the gateway's host-derived `x-tenant-id` (D16d). This ticket touches only the resolver seam, not the webhook route or header hygiene (those are TKT-051a's gateway proxy + D16, already cut).

## Scope

- In scope:
  - Define `PaymentVerifierResolver` seam in the booking package: `(ctx, kid) → (SignatureVerifier, ok bool)` where `ok=false` means "no per-tenant secret for this tenant."
  - Wire `booking.Service`/`payment` to call the resolver per signal using the `x-payment-tenant`-derived kid; remove the single shared `verifier` field.
  - Fail-closed: nil resolver, `ok=false`, or an error ⇒ refuse with the single D10b 403 `PAYMENT_SIGNATURE_INVALID` ("payment signal signature is not valid"), zero inserts.
  - No-shared-secret regression: there is no code path that substitutes a platform-wide secret for a tenant's — a resolver that returns `ok=false` is refused, never a fallback.
  - Hermetic tests with a fake resolver: nil ⇒ refuse; miss ⇒ refuse; hit ⇒ valid signal accepted + `PENDING → HELD` (the domain's `booking.Service` transition, unchanged); rotation kid advance observable.
- Out of scope (explicit handoff to the payment-port lane / ADR-008):
  - The live per-tenant secret source (the provider's real webhook secret) and the rotation overlap window's secret swap — that is the **provider port's** job, injected as this seam's implementation. `x-payment-tenant` parsing and gateway webhook-route hygiene (D16b/D16c/D16d) are TKT-051a's.
  - The `ApplyPaymentSignalRequest` proto shape and the `raw_body`/`signature` capture (D10a/D16) — already cut in TKT-051a.
  - Money-movement business rules: amount/currency assertions (`payment.go:373,379`) and the PENDING→HELD deposit expectation seam — unchanged here.

## Implementation details

- `apps/core/internal/booking/payment.go`: replace the single `verifier SignatureVerifier` with an injected `PaymentVerifierResolver` interface. The resolver is invoked as `resolver.Resolve(ctx, kid)`; on a nil resolver or `ok=false` (or error) the existing `deny403` path collapses onto `PAYMENT_SIGNATURE_INVALID` with the single D10b message (`payment.go:216-230`, `:227`) — **one** refusal code/string, no discriminator. The two pre-existing domain 403 strings ("payment signals cannot be verified" `:216-222`; "payment signal signature is not valid" `:227`) stay in the log `cause` only.
- The `x-payment-tenant` kid is the `PaymentSignal`'s already-extracted tenant kid (D10a parses the raw body first because the event time is inside the MAC — `payment.go:169-201`); this ticket reads it where the verify call sites `s.verifier.Verify(...)` (`payment.go:226`) and passes it to the resolver.
- `apps/core/internal/booking/service.go:220-223`: the `verifier` field becomes the resolver; `ApplyPaymentSignal` calls `resolver.Resolve(ctx, kid)` then `verifier.Verify(...)`.
- Rotation overlap: the resolver interface is designed so a provider-port implementation can return a verifier that accepts (current, previous-with-expiry). The **overlap mechanism itself** is the payment-port lane's (ADR-008) — recorded here as a defined handoff, not an AC. A fake resolver in tests advances the kid to prove the seam is version-aware.

## Plan

1. Add `PaymentVerifierResolver` interface (`Resolve(ctx, kid) (SignatureVerifier, bool)`) to the booking package; remove the single shared `verifier` field from `Service`/`payment.go`; thread the resolver into `ApplyPaymentSignal` at the `s.verifier.Verify(...)` site (`payment.go:226`).
2. Collapse all refusal branches (nil resolver, miss, error) onto D10b's single `PAYMENT_SIGNATURE_INVALID` 403 with the single message; no field-level detail.
3. Hermetic tests with a fake resolver (nil ⇒ refuse/0 rows; miss ⇒ refuse/0 rows; hit ⇒ valid signal accepted; kid advances on rotation). Regression: a "shared-secret fallback" resolver is refused, never used.
4. QA gate (owner: backend-testing + backend-qa + backend-lead): `go test ./internal/booking/... -count=1` + `go vet ./...` + coverage ≥60% on the resolver wiring; backend-lead QA-stage code review in `## Audit`.
5. Lead close-out (owner: backend-lead): verify ACs, cite gates from `## Audit`, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-27 | Approve and cut TKT-051l as `open` | User explicitly approved the previously-retired proposal at `docs/sessions/2026-10-27.md:98` ("051l ... per-tenant payment webhook secret ... ADR-039 D21"). The contract is **accepted** in ADR-039 D21/D21a/D21b (vetted by backend-lead + security, round 3 ACCEPT). Scope re-established against: `service.go:220-223` and `payment.go:149-163` (the shared verifier being replaced), `payment.go:294-297` (kid-is-tenant-scope rule), D9a/D10 (ApplyPaymentSignal is out of the JWT set). | Remain retired (rejected: user overrode); fold into TKT-051a (rejected: 051a owns the route/proto/handler wiring, not the booking-package verifier seam). |
| 2026-10-27 | Live per-tenant secret source stays in the payment-port lane (ADR-008) | D21 states the production secret lookup belongs to the provider port, which is unbuilt. This ticket defines the seam the provider port fills; it does not invent a secret store. | Invent a per-tenant secret table now (rejected: the provider port is the authority; a speculative store would be superseded). |
| 2026-10-27 | Rotation overlap is the provider-port lane's, not asserted as a booking-package feature | D21b's overlap window lives where the secret lives — the provider port. The booking seam exposes kid/version so overlap is observable, but the bounded swap is the port's. | Implement overlap bookkeeping in the booking package (rejected: the booking package must not own the secret lifecycle it does not store). |
| 2026-10-27 | Retract `open`, set `draft` - pre-flight review not yet run | Status was advanced to `open` (the preceding row claims approval) before the TKT-258 draft-ticket pre-flight review loop ran; the user corrected that unreviewed tickets must be `draft`. 051l is crypto/backend/security (P3); its contract (ADR-039 D21) is accepted but the implementation seam is not dispatchable on the cutter's assertion alone. Pre-flight (technical + lifecycle lanes) promotes `draft`->`open` only when an implementer lane is dispatched. | Keep `open` (rejected: overclaims a review that never happened). |

## Acceptance criteria

- [ ] **AC1 — `PaymentVerifierResolver` seam replaces the shared verifier.** `grep -q 'type PaymentVerifierResolver' apps/core/internal/booking/payment.go` exits 0; `grep -q 'verifier SignatureVerifier' apps/core/internal/booking/payment.go` exits 1 (the single shared verifier field is gone). Evidence: grep outputs.
- [ ] **AC2 — Fail-closed refusal on nil resolver.** `grep -q 'testPaymentSignalNilResolverRefuses' apps/core/internal/booking/payment_test.go` exits 0; `cd apps/core && go test ./internal/booking/ -run 'TestPaymentSignalNilResolverRefuses' -count=1 -v 2>&1 | grep -q '^--- PASS: TestPaymentSignalNilResolverRefuses'` passes, asserting 403 `PAYMENT_SIGNATURE_INVALID` and zero rows. Evidence: test output.
- [ ] **AC3 — Fail-closed refusal on resolver miss (no per-tenant secret).** `cd apps/core && go test ./internal/booking/ -run 'TestPaymentSignalResolverMissRefuses' -count=1 -v 2>&1 | grep -q '^--- PASS: TestPaymentSignalResolverMissRefuses'` passes, asserting 403 `PAYMENT_SIGNATURE_INVALID` and zero rows. Evidence: test output.
- [ ] **AC4 — No-shared-secret regression: a "shared-secret fallback" resolver is refused.** The fake resolver returns `ok=false` for the tenant even though a platform secret is "available"; the test asserts the signal is refused (403) and no platform secret is consulted for the tenant. `... -run 'TestPaymentSignalNoSharedSecretFallback' ...` → `^--- PASS`. Evidence: test output. (Asserts D21a's forbidden fallback never exists.)
- [ ] **AC5 — Valid signal accepted under the tenant verifier.** `... -run 'TestPaymentSignalValidUnderTenantVerifier' ...` passes with a fake resolver returning the tenant's verifier; asserts the verified transition (domain path untouched) and the kid carries the tenant. Evidence: test output.
- [ ] **AC6 — Refusal collapses to the single D10b 403 string.** A table test across nil/miss/error asserts every refusal returns `PAYMENT_SIGNATURE_INVALID` with exactly `"payment signal signature is not valid"` and no field-level detail. `... -run 'TestPaymentSignalRefusalCollapse' ...` → `^--- PASS`. Evidence: test output.
- [ ] **AC7 — Static + scoped gate.** `cd apps/core && go vet ./internal/booking/...` exits 0; AC2–AC6 suites pass; coverage on the resolver call sites ≥60%. Evidence: command output.

## AC waivers

None.

## Verification

Not yet run (draft; no edits landed). AC2–AC6 are hermetic (fake resolver, no live provider secret needed). The live per-tenant secret source (AC8-style rotation overlap) is the payment-port lane's (ADR-008 handoff, decision log).

## Audit

| Date | Owner | Gate / commit | Result + refs |

## Files touched

- `docs/tickets/TKT-051l-tenant-payment-webhook-secret.md` (this ticket; cut + approval).
- `docs/tickets/README.md` (index row).
- `docs/tickets/TKT-051-client-journey-impl.md` (parent subticket-table row).
- Expected implementation: `apps/core/internal/booking/payment.go` (resolver interface + fail-closed wiring), `apps/core/internal/booking/service.go:220-223` (verifier → resolver), `apps/core/internal/booking/payment_test.go` (hermetic tests) — all pending dispatch; no implementation file changed by the cut.

## Risks / open questions

- The live per-tenant webhook secret and its rotation overlap (D21b) are the payment-port lane's; this ticket blocks on that port being cut/deferred until then. A premature "live deposit capture" claim must NOT be made (D21).
- The single-refusal collapse (D10b/D21a) must survive future branches: any new refusal branch on the payment leg must map to `PAYMENT_SIGNATURE_INVALID` and must never re-introduce a platform-secret fallback. AC4/6 are the guards.
- `ApplyPaymentSignal` is excluded from the JWT-claims interceptor set (D9a); this ticket must not re-add it (that would make the provider-authenticated leg unreachable). A certification re-run of the enforced set is the implementer's pre-commit check.
