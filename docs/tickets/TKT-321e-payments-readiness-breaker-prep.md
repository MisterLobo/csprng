<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Payments readiness — idempotency + breaker prep (TKT-156b-dependent)

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`
- **Parent ticket:** [TKT-321](TKT-321-breakers-backoffs-retries-parent.md)
- **Depends on:** [TKT-156b](TKT-156b-stripe-adapter-live.md) (the Stripe adapter — this prep ticket starts only after 156b's port contract lands; it never duplicates 156b's adapter, webhook dedup, or idempotency-key work)
- **Related:** [TKT-156](TKT-156-payment-live-money-movement.md) (parent sequencing), [TKT-156a](TKT-156a-payment-port-devfake.md) (port contract + suite)

## Goal

When payments are built, the payments call path (`apps/core/internal/payments/payments.go:229-230`) is ready to carry idempotency keys end-to-end and a breaker on the §2 thresholds — specified now as a prep ticket so the adapter built by TKT-156b cannot land without them, without duplicating any of TKT-156b's work.

## Background / context

Anchor: `payments.go:229-230` (payments call site). §4 idempotency (payment idempotency: `X-Request-Id` for Kill Bill, `Idempotency-Key` for Stripe, passed from the HTTP layer through to the payment SDK) and §2 (gateway→core breaker shape) already decide the requirements; TKT-156b already builds the adapter, the webhook dedup table and deterministic keys. What no ticket carries is the breaker/readiness wrapper and the end-to-end key-pass-through proof as a gate on the adapter's landing.

## Scope

- In scope:
  - The breaker/readiness wrapper spec for the payments call path (name `payments`, §2 thresholds), to be applied when the adapter lands.
  - The end-to-end idempotency-key pass-through requirement (HTTP layer → payments.go → SDK), stated as a checkable AC against the 156b adapter's surface.
  - A readiness checklist (breaker wired, key pass-through proven, `circuit_open` shape at the caller face) that the 156b close verdict must cite.
- Out of scope / non-goals:
  - The Stripe adapter itself, webhook endpoint, dedup table, deterministic keys — [TKT-156b](TKT-156b-stripe-adapter-live.md) owns all of it; this ticket builds nothing and duplicates nothing.
  - Real-funds transactions and cutover — [TKT-156c](TKT-156c-cutover-decommission.md).
  - Any payment code change before 156b lands — this is a prep/spec ticket; the build happens in 156b's lane or as a named follow-up after it.

## Implementation details

- **This is a prep ticket:** its deliverable is the readiness spec + checklist, not code. The boundary is load-bearing — 156b owns the adapter's behaviour; this ticket owns the wrapper requirements and the proof that the HTTP-layer key reaches the SDK. A 156b close that does not cite this checklist is incomplete per AC4.
- **Breaker config (to be applied at adapter landing):** name `payments`; 5 failures/10s, 30s reset (§2). Idempotency: `Idempotency-Key` header on `PaymentIntent` create/confirm, `X-Request-Id` on Kill Bill calls (§4) — the key originates at the HTTP layer and is never regenerated downstream.

## Plan

1. Record the readiness checklist in this ticket (breaker spec, key-pass-through proof, `circuit_open` shape).
2. Hand the checklist to the TKT-156b lane as a named handoff line in the parent map (TKT-321) when 156b lands.
3. At 156b close, verify the checklist against the landed adapter and record the verdict here.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Prep/spec ticket, not a build ticket. | The adapter does not exist yet (156b is draft); building a breaker against a non-existent adapter would invent the seam. Specifying the wrapper and its proof now means 156b cannot land without it, while the build stays in one lane. | Building the wrapper now against a stub adapter (REJECTED: invented seam, and the stub will be deleted by 156b anyway); omitting payments from the family (REJECTED: the survey explicitly lists `payments.go:229-230` as needing idempotency+breaker when built). |
| 2026-11-06 | Start is gated on 156b, close is not. | Order constrains start, never close: this prep ticket's spec can be written now, but its verification AC can only be checked after 156b lands. A close conditioned on 156b's future state would hold this ticket hostage. | Gating close on 156b (REJECTED: backward gate, forbidden by the subticket execution rule). |

## Acceptance criteria

- [ ] AC1: **The readiness checklist exists and names the wrapper spec.** Pass bar: `rg -n "payments|circuit_open|Idempotency-Key" docs/tickets/TKT-321e-payments-readiness-breaker-prep.md` → exit 0.
- [ ] AC2: **The checklist is handed to the 156b lane.** Pass bar: `rg -n "TKT-321e" docs/tickets/TKT-321-breakers-backoffs-retries-parent.md` → exit 0 (parent map handoff line).
- [ ] AC3: **No payments code was built by this ticket.** Pass bar: `git diff --name-only` against the landing base contains no `apps/core/internal/payments/` path.
- [ ] AC4: **At 156b close, the checklist is verified against the landed adapter.** Pass bar: this ticket's `## Verification` carries the checklist verdict with the 156b landing SHA cited → exit 0 by inspection of the recorded verdict (the verdict row exists and names the SHA).

## Verification

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-321e)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-321e-payments-readiness-breaker-prep.md` | The cut — Payments readiness — idempotency + breaker prep (TKT-156b-dependent) | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | project-manager (cutter) | The cut — Payments readiness — idempotency + breaker prep (TKT-156b-dependent) | **No code was written and no test suite was run** — a `draft` ticket whose AC bars are RED BY DESIGN until implemented. |

## Risks / open questions

- **If 156b's adapter already carries a breaker**, the checklist verdict records that as satisfied-by-existing — the prep ticket must not force a duplicate wrapper.
- **Kill Bill vs Stripe**: §4 names both; which provider is live is 156b's decision, and the checklist must name the one that ships.
