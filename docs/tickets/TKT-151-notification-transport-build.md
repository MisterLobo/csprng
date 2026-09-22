# Ticket: Notification transport build

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-22
- **Depends on:** TKT-144 (design: transport pin + template allowlist), TKT-128 SMTP site (sender interface pin)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

Booking notifications send through the single pinned sender with the TKT-144 template allowlist and per-tenant sender identity, fail closed on send errors, and pass unlinkability tests.

## Background / context

TKT-144 (design-only) specifies the transport pin, template allowlist, per-tenant sender rule, and fail-closed semantics. This ticket implements the sender path and proves cross-tenant safety. Related: TKT-099 (sender interface), ADR-007 §3.5.

## Scope

- In scope:
  - Pinned sender implementation behind the TKT-099 interface; second SMTP site removed or routed through it.
  - Template allowlist enforcement at send time (unknown template → refuse).
  - Per-tenant sender resolution + fail-closed error path.
  - Unlinkability tests (cross-tenant send fails; no foreign-tenant refs).
- Out of scope / non-goals:
  - Reminder schedule values (TKT-103 / ADR-007 §8).
  - Real provider onboarding beyond sender identity.

## Plan

1. Route all booking send sites through the pinned sender; remove the second SMTP site.
2. Implement allowlist enforcement + per-tenant sender + fail-closed path.
3. Cover with unlinkability tests.

## Decision log (reasoning required)

| Date       | Decision                               | Reasoning                                                                               | Alternatives rejected (and why)                                                 |
| ---------- | -------------------------------------- | --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-144 design | Fail-closed sender + unlinkability proof needs code + tests gated on the allowlist spec | Fail-open best-effort send (rejected: silent mis-delivery is the worse failure) |

## Acceptance criteria

- [ ] Exactly one send path; grep shows no second SMTP site for booking mail.
- [ ] Unknown template refused; per-tenant sender verified; cross-tenant send fails closed.
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [ ] `go vet ./...` reports no issues; code merged.

## Verification

Not yet run.

## Risks / open questions

- Per-tenant sender deliverability (SPF/DKIM) may need a shared-domain fallback decision.
- Retry policy interacts with Temporal reminder timers; keep the boundary explicit.
