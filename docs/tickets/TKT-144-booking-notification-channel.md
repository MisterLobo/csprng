# Ticket: Booking notification channel

- **Type:** feature
- **Tags:** backend, security, design
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **Depends on:** TKT-128 SMTP site (sanctioned sender interface pin)
- **Build:** TKT-151-notification-transport-build (sender implementation, fail-closed behavior, unlinkability tests)

## Goal

Booking lifecycle notifications (confirmations, reminders, cancellations, expiries) send through a
pinned transport with an allowlisted template set and per-tenant sender identity, fail closed on
send errors, and provably leak nothing across tenants.

## Background / context

ADR-007 §3.5 builds reminder messages as inline strings and the audit flagged a second SMTP site
beyond the noop sender (TKT-099). Unpinned transports + ad-hoc templates are a cross-tenant
leakage and spoofing surface. Related: TKT-099 (sender interface), ADR-007 §3.5, TKT-144 owns this
pinning.

## Scope

- In scope:
  - Transport pin: the one sanctioned sender implementation behind the TKT-099 interface; second SMTP site removed or routed through it.
  - Template allowlist: every booking template enumerated; no inline/custom templates at send time.
  - Per-tenant sender identity (name/address scoped to the owning tenant).
  - Fail-closed semantics: send failure → logged + retried per policy, never a silent state change (specified here; implemented in TKT-151).
  - Unlinkability requirements: no cross-tenant leakage via sender, template, or message metadata (tests in TKT-151).
- Out of scope / non-goals:
  - Reminder schedule values (TKT-103 / ADR-007 §8).
  - Real provider onboarding (copy/brand per tenant beyond sender identity).

## Plan

1. Inventory all booking send sites (grep) incl. the flagged second SMTP site; route all through the pinned sender.
2. Enumerate the template allowlist; move §3.5 inline strings into it.
3. Specify per-tenant sender resolution + fail-closed error path — implementation in TKT-151.
4. Specify unlinkability requirements (cross-tenant send attempt fails; metadata fixtures contain no foreign-tenant refs) — tests in TKT-151.

## Decision log (reasoning required)

| Date       | Decision                                 | Reasoning                                                                                                  | Alternatives rejected (and why)                                                              |
| ---------- | ---------------------------------------- | ---------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft; fail-closed over fail-open | A dropped reminder is recoverable and visible; a wrongly-sent cross-tenant notice is a disclosure incident | Fail-open with best-effort logging (rejected: silent mis-delivery is the worse failure mode) |

## Acceptance criteria

- [ ] Transport pin + template allowlist + per-tenant sender rule + fail-closed semantics specified.
- [ ] Sender implementation, fail-closed behavior, and unlinkability tests tracked in TKT-151 (no send-path code diff here).

## Verification

Not yet run.

## Risks / open questions

- Per-tenant sender deliverability (SPF/DKIM per tenant domain) is an ops burden — may need a shared-domain fallback decision.
- Retry policy interacts with Temporal reminder timers; keep the boundary explicit.
