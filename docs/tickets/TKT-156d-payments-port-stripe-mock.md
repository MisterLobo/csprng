<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-156d — Payment port: retire `devfake` behind the TKT-156b adapter

- **Type:** bugfix
- **Priority:** P5
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) backend-dev (implementer); (pending) backend-testing (testing); (pending) backend-lead (QA code review); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-156](TKT-156-payment-live-money-movement.md) — replaces the dev-fake side of TKT-156a while preserving its port contract and test obligations.
- **Linked ADR:** [ADR-008](../adr/ADR-008-payment-provider.md) — Stripe-only pinning remains binding; the fake was a synthetic projection of Stripe-test mode for test fixtures. This ticket does not change the Stripe-only pin; it untangles the fake from the fixture tier.
- **Depends on:** TKT-156b (`docs/tickets/TKT-156b-stripe-adapter-live.md`) — this ticket is a post-`done` follow-through; TKT-156a is landed at grade A but stays `open` pending its close. The port interface, the PAN denial, the idempotency keys, the HMAC-SHA256 webhook crypto are kept intact; this ticket swaps the fixture backend only.
- **References:** `github.com/stripe/stripe-mock` — the official simulator maintained by Stripe; the exact mode covered by this slice is described under Implementation details below. License row pinned: MIT.

<!-- Priority note: not P0/P1; the lane is not blocking the current onboard-journey ship path. P5 by analogy with 316h/316i which replace un-completed drafts. -->

## Goal

After TKT-156b lands — and NOT before — the port's dev/test path stops carrying the bespoke `devfake` implementation and the contract suite re-points at the live adapter (or at `stripe-mock` for fixture-shape checks if the adapter lands before this ticket is picked up). The `//go:build devfake` contours vanish at that point, with the fake deleted in the same change. Until 156b is `done`, the devfake remains the in-tree port implementation and nothing in `apps/core` changes.

> **Status: draft — blocked on TKT-156b.** No AC applies until the adapter lands; this file is not a free-standing dispatchable slice.
## Background / context

- TKT-156a was landed 2026-11-06 at grade A (dev slice, `Status: open`, close pending per ADR-041). Its `devfake.go` is the working in-tree implementation of the port; `apps/core` does not yet import the package.
- TKT-156b (draft, `docs/tickets/TKT-156b-stripe-adapter-live.md`) is the live adapter lane; it owns the `PAYMENTS_BACKEND=stripe` branch and is the only runtime-electable backend once it lands.
- Promotion pre-flight 2026-11-12 returned REQUEST-CHANGES (see Decision log): the official `stripe-mock` is stateless and cannot emulate the devfake behaviour (decline/dispute/delayed-hold/dedup/mismatch refusal); the original 156d wording "replace devfake with stripe-mock as the fixtures backend" is unimplementable as cut. Under the ruling at 2026-11-12, this ticket sequences behind 156b.
- The `stripe-mock` binary (v0.206.0; MIT; `github.com/stripe/stripe-mock`) is installed and licensed row registered; its exact role lands when 156b does, and is pinned to fixture-shape assertions only — not behaviour.

## Scope

- In scope (post-156-landing only):
  - Delete `apps/core/internal/payments/devfake.go` and the `//go:build devfake` tag on `payments_test.go`.
  - Remove the `devfake` branch from `payments.go` `NewPort`; `devfake` env values refuse-to-boot the same as any unknown value.
  - Delete `-tags=devfake` references from CI/scripts/wrappers.
  - Re-wire `payments_test.go` to run the contract suite against the live adapter (or `stripe-mock` for fixture-shape assertions, whichever 156b lands with).
  - Update license-policy row: `stripe-mock` moves from planned-fixture-only to in-tree-suite-asserted (date 2026-11-12 or 156b-close date).
  - Record one closing Decision row on this ticket when it closes; the parent TKT-156's AC4 (`TKT-156d \`done\``) flips only when this ticket flips.
- Out of scope / non-goals (until 156b lands):
  - No code change at all. This ticket is parked at `Status: blocked` until 156b lands.
  - No reorder of 156b's sequence; nothing here accelerates or delays 156b.
  - No port interface change; no booking saga change; no literal `tests` flip in `payments_test.go` yet.
  - No attempt to salvage the fake's bespoke scenarios (`fake:success:` / `fake:delayed:`) — they die with the file.

## Acceptance criteria

- [ ] AC1 — Gate ordering: every AC here fires only after TKT-156b is `done` and the adapter is committed on `payments.go`'s `stripe` branch; until then every AC reads `blocked`.
- [ ] AC2 — `apps/core/internal/payments/devfake.go` is deleted. Pass bar (after 156b lands): `test ! -f apps/core/internal/payments/devfake.go` exits 0.
- [ ] AC3 — `payments.go` refusal for `devfake` (or any removed value) is exactly the `unknown backend %q` error; `grep -c "devfake" apps/core/internal/payments/payments.go` → 0.
- [ ] AC4 — No `//go:build` tag in `payments_test.go`; no `devfake`-prefix in any test file under `internal/payments`.
- [ ] AC5 — Contract suite consumes the live adapter (or `stripe-mock` if that is what 156b landed with): every test that relied on `fake:success:`/`fake:delayed:`/`fake:dispute:` is rewritten/deleted; no `fake:` substring survives in `internal/payments`.
- [ ] AC6 — `go build ./cmd/core` exits 0; no `-tags` flags required anywhere in payments paths.
- [ ] AC7 — `docs/architecture/license-policy.md` carries the `stripe-mock` MIT row with a 2026-11-12 or 156b-close date.
- [ ] AC8 — Parent `TKT-156`'s AC list flips `TKT-156d\`done\`` only at this ticket's close; direct sequencing, no skip.

## Implementation details

Exact post-156b deterministic sequence.

1. Substrate: confirm `apps/core/internal/payments/payments.go`'s `stripe` branch is merged and live under 156b. If it is not merged, stop — the sequencing claim in this ticket's Goal/Background/Scope is false and the AC1 block applies.
2. Commit the substitution in isolation (one logical change): delete `payments/devfake.go`; remove the `//go:build devfake` tag on `payments_test.go`; re-wire every test that relied on the fake to the `stripe` (or `stripe-mock` for fixture-shape) branch; remove the `newDevFakeBackend` var; delete the `devfake` selection branch; delete `-tags=devfake` from any CI/YAML wrappers.
3. Verify the adapter's test surface (the contract suite) stays green on the new backend; `tests` that were fake-specific drop out without replacement (no substitute needed — the behavioural assertions now consume the real adapter through the contract gate).
4. Update `docs/architecture/license-policy.md` with the `stripe-mock` row (if applicable).

## Plan

1. Ticket sits `Status: blocked` until TKT-156b flips to `done`; the moment it does this ticket unblocks and the AC bars become live.
2. Pre-flight on the substitution lands as the delta-review of 156b's close-out (not a fresh pre-flight — the substitution inherits 156b's review).
3. Dispatch `backend-dev` on close-review-clean; one commit `fix(payments): replace devfake with the adapter lane (Refs: TKT-156d)`; verify gates; flip done; parent TKT-156 AC flips.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Swap `devfake.go` for the official `stripe-mock` binary | The fake shadowed Stripe semantics (`fake:success:` prefixes) instead of sharing them; the behavioral drift between devfake tests and real Stripe behavior would be rediscovered at `TKT-156b` cutover — which is the wrong place for that. Stripe maintains the mock officially; our fake was building a divergence deliberately. | Keeping devfake and diverging-accepted (rejected: hides the drift; cutover risk), writing a new fake (same category), recording HTTP fixtures (rejected: opaque fixtures rot whenever Stripe bumps fixtures; mock stays honest by tracking the real API). |
| 2026-11-12 | Deletion > feature-flagged retirement | Deleting `devfake.go` and the `devfake` branch together makes any `PAYMENTS_BACKEND=devfake` a hard unknown-value boot failure — stricter than today, and directly prevents a forgotten `devfake` env surviving deploys. | Feature flag `PAYMENTS_DEVFAKE=true` (rejected: leaves a live toggle for an already-unsupported branch; a forgotten env in prod would silently re-enable fake eligibility). |
| 2026-11-12 | Port interface unchanged | The contract suite gates the adapter (`156b`); changing the port shape now re-freezes `156b`'s shape against the fake, which has been burned before with every scope extension. | Adding optional ops now (rejected: unused surface paid for by every implementation). |
| 2026-11-12 | Loopback port pinned at `24211` (not `12111`) | Avoids socket collisions with any other service already on `12111`, including `stripe-mock` invoked by CI if any; the address is documented in a test comment so future lanes don't silently collide. | Using 12111 (rejected: drives accidental collisions with dev defaults from the broader Stripe ecosystem). |
| 2026-11-12 | Package license reference added to license-policy.md | `stripe-mock` v0.206.0 MIT row is added to the registry so the adoption remains visible to anyone reviewing license policy; this is a required step under `docs/architecture/license-policy.md`'s registry maintenance rule per adoption of any new component/module. | Omitting the row (rejected: the house license-first rule would flag the absence at pre-flight). |

## Files touched

`apps/core/internal/payments/{payments.go, devfake.go (deleted), payments_test.go}`, `docs/architecture/license-policy.md` (append MIT row), optionally CI/YAML wrapper files if they reference `-tags=devfake`, `docs/sessions/2026-11-12.md` (this lane's section).

## Verification

To be filled per the ACs after TKT-156b lands — until then this section stays intentionally empty by design; the substitution does not escape here before 156b is `done`.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Replaces the 156a-pinned scope under user ruling 2026-11-12 (branch A). |
| 2026-11-12 | Pre-flight (security lane) | REQUEST-CHANGES | PASS-WITH-FINDINGS → REJECTED at floor D | — | stripe-mock is fundamentally stateless (vendor README verbatim); devfake behaviour is not reproducible on it; the live `stripe` selection returns "not implemented until TKT-156b" at payments.go:229-230; licence-row plan violated the registry maintenance rule. User ruling same day reframes the ticket to sequence behind 156b. |
