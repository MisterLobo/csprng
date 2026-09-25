# Ticket: `sign_kid` revocation + anchor schema-test guard

- **Type:** feature
- **Tags:** security, backend
- **Status:** draft
- **Responsible agent:** backend-lead + security (co-owned; required by ADR-026 §6/§11)
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` §6 (`sign_kid` revocation OPEN) + §2 (anchor schema test OPEN)
- **Related:** TKT-179 (homing pass; condition C2/C4), TKT-141 (owns the anchor guard per `TKT-141:90`), TKT-183 (rotation — not an owner of revocation)

## Goal

Two OPEN items recorded by the ADR-026 revision have owners and builds: a revocation path for compromised `sign_kid` material, and the anchor schema test that ADR-025 §6 promises but no test implements.

## Background / context

ADR-026 §6 states the client-local `kid → sign_pub` pin is trust-on-first-use permanently, with no out-of-band re-validation and — as of the revision — no revocation path. ADR-017:49 already ratifies "compromised key ⇒ destroy data" for JWT signing material, so the property is house-standard; no ticket owned it. Separately, ADR-025 §6 claims the anchor (`public.users`) is guarded by a schema test that fails if it gains profile/verifier/`sub` columns; security verified **no such test exists anywhere**, and `display_name` survives because no migration ever drops it.

## Scope

- In scope:
  - `sign_kid` revocation: a client-side revoke path + what the server must learn (revocation event vs deny-listing), what a revoked kid invalidates (future `eph_pub` only vs past sessions), and the stated limit (already-collected escrow is not retroactively protected).
  - Anchor schema test: fails if `public.users` gains any column outside `{email_lookup, encrypted_email}` (+ identity keys), with a decision + Go-first migration for `display_name` (either drop it or amend ADR-025 §6's list).
- Out of scope: key rotation ceremony (TKT-183); the L1 crypto constructions themselves.

## Plan

1. Decide revocation semantics with security; define the event shape.
2. Build revocation + anchor guard with tests; Go-first for any migration.
3. Gates per repo QA workflow.

## Decision log (reasoning required)

| Date       | Decision                                                    | Reasoning                                                                                 | Alternatives rejected (and why)                                      |
| ---------- | ----------------------------------------------------------- | ----------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| 2026-09-26 | Cut from ADR-026 C2+C4 (was OPEN with required owners only) | Two OPEN items with named required owners but no ticket; OPEN-with-owner is how items die | Leave OPEN in the ADR (rejected: exactly the failure ADR-001(c) had) |

## Acceptance criteria

- [ ] `sign_kid` revocation semantics decided (scope of invalidation + server learning) with security.
- [ ] Revocation path built with negative tests (revoked kid cannot mint a valid `eph_pub`).
- [ ] Anchor schema test exists and fails on a planted profile/verifier/`sub` column.
- [ ] `display_name` dropped (Go-first migration) or ADR-025 §6 amended to admit it, with a decision row.
- [ ] `go test ./...` green, `go vet` clean.

## Verification

Not yet run (draft; no code).

## Risks / open questions

- Revocation cannot protect already-collected escrow — say so in the decision, do not imply retroactive safety.
- Anchor test may fail on day one against existing `display_name`; sequence the migration before enabling the guard.
