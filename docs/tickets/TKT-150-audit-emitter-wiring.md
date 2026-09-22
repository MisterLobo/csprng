# Ticket: Audit emitter wiring

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-22
- **Depends on:** TKT-143 (design: emitter matrix + allowlist), TKT-126 Phase 2 (signing interface)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

Every ADR-007 §2.3 transition plus every denied attempt emits a signed audit event through the TKT-126 sink with tenant-local actor mapping, proven by contract and emitter tests.

## Background / context

TKT-143 (design-only) specifies the per-transition matrix, actor mapping, metadata allowlist, and denial-emit contract. This ticket wires the emitters behind the TKT-126 signing interface. Related: TKT-126, ADR-007 A3.

## Scope

- In scope:
  - Emitter wiring behind the TKT-126 signing interface (stub until TKT-126 lands, with contract test).
  - Denial-emit path on every A3 authZ rejection.
  - Emitter + contract tests (no-PII fixtures, opaque `tid`).
- Out of scope / non-goals:
  - TKT-126 signing infrastructure itself.
  - Notification side-effects (TKT-144/151).

## Plan

1. Wire emitters per the TKT-143 matrix against the TKT-126 interface.
2. Add the denial-emit path on authZ rejections.
3. Cover with contract + emitter tests.

## Decision log (reasoning required)

| Date       | Decision                               | Reasoning                                                          | Alternatives rejected (and why)                                       |
| ---------- | -------------------------------------- | ------------------------------------------------------------------ | --------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-143 design | Wiring is gated on the TKT-126 Ph2 contract; design must pin first | Wiring inside design ticket (rejected: interface churn forces rework) |

## Acceptance criteria

- [ ] Emitters wired for all §2.3 rows + denial case; terminal no-emit rows hold.
- [ ] Contract test against TKT-126 signing interface passes (stub or real).
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [ ] `go vet ./...` reports no issues; code merged.

## Verification

Not yet run.

## Risks / open questions

- TKT-126 interface churn could force emitter rework; pin the contract early.
- Denial-emit volume under scraping attacks (rate-limit interplay with TKT-153).
