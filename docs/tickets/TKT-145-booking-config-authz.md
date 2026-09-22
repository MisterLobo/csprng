# Ticket: Booking config authZ

- **Type:** feature
- **Tags:** backend, security, design
- **Status:** open (handoff: TKT-142 done)
- **Responsible agent:** backend-auth
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **Depends on:** TKT-142 (availability schema shape)
- **Build:** TKT-152-config-authz-enforcement (enforcement + negative tests)

## Goal

All booking configuration writes (org policies, provider settings, overrides) are gated by an
explicit writer matrix, the override `reason` field has a defined reader set and encoding, and
settings updates are protected against mass assignment — with negative tests proving it.

## Background / context

ADR-007 lets org admins and providers mutate booking config (§2.4 timeouts, §5.3 refund flags,
§8.5 policy JSONB, availability overrides) but defines no authZ: who may write what, who may read
the provider-private `reason` field (§1.3: "not exposed to consumers" — stated, unenforced), and
no guard against clients setting privileged keys through settings JSONB. Related: ADR-004 (roles),
ADR-007 A3 (transition authZ pattern to mirror).

## Scope

- In scope:
  - Writer matrix: org admin vs provider vs platform for each config surface (timeouts, refund flags, policy JSONB, blocks, overrides, settings).
  - `reason` reader set + encoding rule (who may read; stored/returned encoding; never to consumers).
  - Mass-assignment allowlist per settings object (writable keys enumerated; unknown keys rejected) (specified here; enforced in TKT-152).
  - Negative-test requirements: cross-role write, consumer read of `reason`, privileged-key injection (tests in TKT-152).
- Out of scope / non-goals:
  - Policy _values_ (TKT-103) and transition authZ itself (ADR-007 A3, enforced in engine work).

## Plan

1. Enumerate config surfaces from ADR-007 §§1, 2.4, 5.3, 7, 8.5; draft the writer matrix against ADR-004 roles.
2. Define the `reason` reader set + encoding; add response-shape tests proving consumer exclusion.
3. Specify per-object mass-assignment allowlists on settings/policy writes — enforcement in TKT-152.
4. Specify negative tests for all three classes (role, reader, injection) — tests in TKT-152.

## Decision log (reasoning required)

| Date       | Decision                                           | Reasoning                                                                        | Alternatives rejected (and why)                                                               |
| ---------- | -------------------------------------------------- | -------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft under backend-auth (not backend-lead) | This is access-control design with negative-test proof — the auth agent's domain | Generic backend ownership (rejected: authZ matrices need the auth review lens from the start) |

## Acceptance criteria

- [ ] Writer matrix covers every config surface; each cell cites the ADR-004 role.
- [ ] `reason` reader set defined; consumer-facing fixtures never contain it.
- [ ] Mass-assignment allowlist specified; unknown-key write → 4xx + denial audit (rule recorded here).
- [ ] Enforcement + negative tests (role × reader × injection) tracked in TKT-152 (no authZ code diff here).

## Verification

Not yet run.

## Risks / open questions

- ADR-004 role granularity may be coarser than the matrix needs; may push a role refinement back to ADR-004.
- Policy JSONB (§8.5) allowlist must stay in sync with TKT-103 value work — shared schema file recommended.
