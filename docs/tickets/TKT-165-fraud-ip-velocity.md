# Ticket: Authenticated-IP velocity fraud signal (Sybil follow-up)

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-api
- **Created:** 2026-09-24
- **Related:** TKT-153 (Sybil assumption recorded there), TKT-147 ADV-3 (sweep bound per-identity)
- **Linked sessions:** `docs/sessions/2026-09-24.md`

## Goal

An authenticated-IP velocity signal exists as a fraud-layer input, closing the documented Sybil gap in TKT-147/TKT-153 rate limits (L1/L2 bound per-identity, not per-human), without blocking TKT-153 acceptance.

## Background / context

TKT-153 decision item 5: L1/L2 bounds hold per-identity, not per-human — one human with many identities multiplies every bound. The agreed follow-up is an authenticated-IP velocity signal at the fraud layer, explicitly not a TKT-153 blocker. TKT-147 ADV-3's honest bound (a 1,000-provider sweep takes ≥ ~17 min under one attributable identity) assumes identity scarcity that Sybil violates; this ticket restores the attribution assumption.

## Scope

- In scope:
  - Velocity signal over (identity × source-IP) pairs on the availability query path (counters, thresholds PROPOSED-pending-fraud-input, audit emission sampled/aggregated).
  - Explicit non-blocking posture: signal feeds fraud review, never denies legitimate browsing by itself.
- Out of scope / non-goals:
  - Blocking/denying on the signal (would convert a fraud input into an availability decision — separate ruling if ever wanted).
  - General bot mitigation beyond the query path.

## Plan

1. Define the signal (dimensions, windows, thresholds PROPOSED) with fraud/product input.
2. Implement emission + aggregation; prove under ADV-3-style sweep that multi-identity hammering from one IP surfaces.

## Decision log (reasoning required)

| Date       | Decision                                                     | Reasoning                                                                                                                                      | Alternatives rejected (and why)                                            |
| ---------- | ------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| 2026-09-24 | Cut as non-blocking fraud-layer follow-up, not TKT-153 scope | Sybil resistance is a fraud concern layered over rate limits, not a query-handler correctness property — gating TKT-153 on it stalls hardening | Gate TKT-153 on Sybil-proofing (rejected: unbounded scope; perfection bar) |

## Acceptance criteria

- [ ] Sybil assumption explicitly recorded in TKT-153 decision log (builder's duty at acceptance).
- [ ] Velocity signal implemented, thresholds recorded PROPOSED-pending-input, sweep-detection proven by test.
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages; `go vet ./...` clean; code merged.

## Verification

Not yet run.

## Risks / open questions

- NAT/shared-IP false positives (campus, corporate egress) — signal must be review-routed, never auto-deny (see scope).
- IP collection itself is PII-adjacent — key hygiene per ADR-023 PII rule (hash, justify).
