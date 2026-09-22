# Ticket: Config authZ enforcement

- **Type:** feature
- **Tags:** backend, security
- **Status:** open (handoff: TKT-145 done)
- **Responsible agent:** backend-auth
- **Created:** 2026-09-22
- **Depends on:** TKT-145 (design: writer matrix + reason readers + allowlist, which needs TKT-142)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

Booking config writes enforce the TKT-145 writer matrix, `reason` reader set, and mass-assignment allowlists, proven by negative tests.

## Background / context

TKT-145 (design-only) specifies the writer matrix, `reason` reader set + encoding, and per-object allowlists. This ticket enforces them on settings/policy writes. Related: ADR-004 (roles), ADR-007 A3.

## Scope

- In scope:
  - Writer-matrix enforcement on each config surface (timeouts, refund flags, policy JSONB, blocks, overrides, settings).
  - `reason` reader enforcement + response-shape proof of consumer exclusion.
  - Mass-assignment allowlist enforcement (unknown keys → 4xx + denial audit).
  - Negative tests (role × reader × injection).
- Out of scope / non-goals:
  - Policy _values_ (TKT-103) and transition authZ itself.

## Plan

1. Enforce writer matrix + `reason` reader set on config handlers.
2. Enforce per-object mass-assignment allowlists.
3. Cover with negative tests for all three classes.

## Decision log (reasoning required)

| Date       | Decision                               | Reasoning                                                                          | Alternatives rejected (and why)                                        |
| ---------- | -------------------------------------- | ---------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-145 design | Enforcement + negative proof belongs behind the matrix spec, owned by backend-auth | Generic backend ownership (rejected: authZ needs the auth review lens) |

## Acceptance criteria

- [ ] Mass-assignment allowlist enforced; unknown-key write → 4xx + denial audit.
- [ ] Negative tests (role × reader × injection) pass.
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [ ] `go vet ./...` reports no issues; code merged.

## Verification

Not yet run.

## Risks / open questions

- ADR-004 role granularity may force a role refinement back to ADR-004.
- Policy JSONB allowlist must stay in sync with TKT-103 value work.
