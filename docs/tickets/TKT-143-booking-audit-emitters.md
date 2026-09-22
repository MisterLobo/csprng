# Ticket: Booking-lifecycle audit emitters

- **Type:** feature
- **Tags:** backend, security, design
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **Depends on:** TKT-126 Phase 2 (signing interface contract pin)
- **Build:** TKT-150-audit-emitter-wiring (wiring to TKT-126 sink, tests)

## Goal

Every ADR-007 §2.3 transition — plus every denied transition attempt — emits a signed audit event
with a correct actor mapping, so the booking lifecycle is fully reconstructible from the audit log.

## Background / context

The ADR-007 audit found lifecycle audit emission unowned in TKT-126 (which builds the trail
infrastructure, not per-domain emitters), and appendix A3 now requires denial audits for failed
authZ checks. Actor identity must use the tenant-local `sub` only. Related: TKT-126 (L2 signing),
ADR-007 A3, TKT-143 owns this matrix.

## Scope

- In scope:
  - Per-transition emitter matrix (one row per §2.3 transition + denial case): event name, triggering actor, required preconditions reference (A3).
  - Actor mapping: authenticated caller → audit actor id (tenant-local opaque ref, never global-sub join).
  - L2 signing via TKT-126; metadata allowlist (what may ride the event, PII-excluded).
  - `tid` rule: opaque `tid` in events, never tenant slug; no PII patterns.
  - Build execution (emitter wiring, denial-emit path, tests) lives in TKT-150.
- Out of scope / non-goals:
  - TKT-126 signing infrastructure itself (dependency, not duplicated here).
  - Notification side-effects (TKT-144).

## Plan

1. Build the per-transition matrix against ADR-007 §2.3 (+ terminal states = no-emit rows, stated explicitly).
2. Define actor mapping + metadata allowlist; get security review on the allowlist.
3. Specify emitter wiring contract behind the TKT-126 signing interface (stub until TKT-126 lands) — implementation in TKT-150.
4. Specify denial-emit path on every A3 authZ rejection — implementation in TKT-150.

## Decision log (reasoning required)

| Date       | Decision                                                       | Reasoning                                                                                                 | Alternatives rejected (and why)                                                                           |
| ---------- | -------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft; signing delegated to TKT-126, emitters live here | Splits domain knowledge (booking transitions) from mechanism (signing) along the existing ticket boundary | Folding emitters into TKT-126 (rejected: TKT-126 is domain-agnostic infra; booking matrix would bloat it) |

## Acceptance criteria

- [ ] Matrix covers all §2.3 rows + denial case; terminal-state rows explicitly marked no-emit.
- [ ] Actor mapping uses tenant-local `sub` only; no global-sub FK/join in emitter spec.
- [ ] Metadata allowlist reviewed; event fixtures contain no PII and use opaque `tid`.
- [ ] Wiring + contract test tracked in TKT-150 (no emitter code diff here).

## Verification

Not yet run.

## Risks / open questions

- TKT-126 interface churn could force emitter rework; pin the contract early.
- Denial-emit volume under scraping attacks (rate-limit interplay with TKT-147).
