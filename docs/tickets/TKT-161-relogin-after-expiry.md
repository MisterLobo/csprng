# Ticket: Re-login fails for existing user after JWT expiry

- **Type:** bugfix
- **Tags:** backend, security
- **Status:** in-progress
- **Responsible agent:** backend-auth
- **Created:** 2026-09-23
- **Linked sessions:** `docs/sessions/2026-09-23.md`

## Goal

An existing user whose Core JWT expired can log in again successfully; re-login is indistinguishable from first login.

## Background / context

User-reported 2026-09-23: login OK → 1hr passes (InterimAccessTTL, `apps/core/internal/authz/mint.go:42`) → JWT expires → login again → AUTH FAILED. Control: a brand-new user logs in successfully at the same time. So the discriminator is new-vs-existing user (expiry may be incidental), not wall-clock. Parallel backend-auth slice is tracing the cause; hypotheses (not conclusions): (a) re-login presents the expired JWT somewhere it gets rejected (client/gateway middleware); (b) login-vs-enrollment branching mishandles already-existing users/records (unique-conflict or wrong-branch); (c) denylist/SeenJTI single-use state poisons the second attempt; (d) OPAQUE record/rotation state trips on second login.

## Scope

- In scope:
  - Root-cause trace of the returning-user login path
  - Fix for the re-login failure
  - Regression test (existing user logs in twice, second after expiry)
  - Decision log with evidence
- Out of scope / non-goals:
  - Session-lifetime redesign (ADR-017 owns final lifetimes)
  - Refresh-token work
  - Unrelated auth hardening

## Plan

1. backend-auth traces + reproduces (tests first).
2. Fix + regression test.
3. backend-testing full suite + coverage.
4. backend-qa vet + hygiene.
5. Commit + close.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                            | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | Alternatives rejected (and why)                                                                                                                                                                                                |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-23 | Ticket cut from user symptom; discriminator framed as new-vs-existing with expiry-incidental as alternative hypothesis                              | Control (new user succeeds) rules out global outage/clock-skew, so cause lives in per-user/per-record state on the returning path                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | Framing as pure expiry bug (rejected: new-user control contradicts wall-clock-only cause)                                                                                                                                      |
| 2026-09-23 | Root cause (mechanism, proven): gateway login-leg `credential_response` framed standard-base64 vs WASM strict base64url (`auth.controller.ts:94`)   | Live WASM probe (real @serenity-kit/opaque 1.1.0): base64url control OK; same bytes as standard base64 throws `base64 decoding failed ... Invalid symbol 47/43` — a 427-char response avoids `+/=` with p≈1e-6, so HEAD denies ~every web login client-side with the generic banner. Ruled OUT with evidence: bearer-rejection (bearer is extract-only everywhere), denylist/jti poisoning + Core time-dependence (shared-state Core repro passes). Caveat: explains a failure MECHANISM, not the reported DISCRIMINATOR (at HEAD every login breaks, so the first success must have been served by a base64url build or non-WASM client — needs reporter timestamps per attempt) | Bearer/jti/enrollment-branch causes (rejected with evidence above); session-lifetime redesign (rejected: ADR-017 owns it, and expiry is likely incidental)                                                                     |
| 2026-09-23 | Test landing split: `relogin_test.go` lands alone; gateway spec pin HELD until the framing-fix owner commits                                        | Spec asserts base64url but HEAD controller emits base64 (node-verified fail) — committing the spec alone turns the suite red. The controller line + `@Post('enroll')` surface in the worktree diff belong to uncommitted parallel work (never sweep another slice's product change). Framing-line ownership ambiguous TKT-135 vs TKT-161 — recorded, not resolved here                                                                                                                                                                                                                                                                                                            | Committing spec+controller together here (rejected: controller diff carries an enroll endpoint owned elsewhere); leaving both uncommitted (rejected: the Core regression test is self-contained, green, and worth pinning now) |
| 2026-09-23 | Residual best-fit hypothesis for the DISCRIMINATOR: Signal per-boot `ServerSetup` (needs ops correlation; persisting setup explicitly out of scope) | Committed code: `VerifierStore::new()` mints fresh random `ServerSetup` per boot with empty records map (`apps/signal/src/auth/opaque.rs:148-156`, "Nothing here is persisted" :137-142; `token.rs:83-84`). A restart (a) wipes enrolled records + (b) rotates the setup so surviving bytes fail — existing users fail, new enrollments succeed, exactly the reported discriminator. Neither landed test covers Signal; nothing rules this in or out yet                                                                                                                                                                                                                          | Closing on the alphabet mechanism alone (rejected: it contradicts the first-login-OK half without per-attempt revision data)                                                                                                   |
| 2026-09-23 | TRIGGER CONFIRMED by reporter experiment: enroll OK → restart Signal AND Core → same-user login AUTH FAILED                                         | Reporter ran the exact discriminator test. Mechanism attribution: Core-side state is durable (OPAQUE records in `public.opaque_records`, migration 000005; in-memory Denylist/SeenJTIs/BootstrapRegistry loss on restart cannot fail a fresh login — denylist loss fails open on revoked tokens, jti loss widens replay, bootstrap loss hits in-flight registrations only). Signal-side state is fully ephemeral (setup + records map, `opaque.rs:148-156`). Therefore the Signal restart is the breaking half; Core restart is incidental. Interim guidance: any Signal restart invalidates all enrollments until the durable-setup fix lands — re-enroll after restart          | Treating both restarts as joint cause (rejected: Core login path has no restart-volatile dependency for fresh logins; blurs the fix target)                                                                                    |

## Acceptance criteria

- [ ] Repro of the reported sequence exists as a failing-then-passing test.
- [ ] Existing user re-login after expiry succeeds.
- [ ] No regression: first login, new-user login green.
- [ ] Full-suite: no new failures; vet clean.
- [ ] Root cause recorded with file:line evidence.

## Verification

- WASM alphabet probe (real build): base64url control OK; standard-base64 same bytes throws (Invalid symbol 47/43, Invalid padding). Full matrix in subagent return.
- Core `TestReloginAfterExpirySucceeds` (new, `internal/authz/relogin_test.go`): PASS — login → forced past InterimAccessTTL (token1 provably expired via errExpired assert) → re-login mints → new-user control → ResolveRecord found. Shared SeenJTIs/Denylist/fake clock. `go vet ./internal/authz/` clean.
- Gateway `src/auth` jest 26/26 in-worktree (includes uncommitted controller base64url line — spec pin HELD, not committed, per decision row).
- Full `internal/authz/`: 3 failures, all Bun SQL-shape, proven identical with relogin_test.go removed — pre-existing, owned by parallel TKT-128/139 slices.

## Risks / open questions

- Reporter gave no logs/timestamps — repro may need iteration.
- OPAQUE/Signal side may be involved (Rust), widening scope.
- NEEDS FROM REPORTER (blocks trigger confirmation): timestamps of BOTH login attempts; which gateway revision served each; gateway `login.start/finish` log lines; which client (web bundle vs script); Signal restart/redeploy times in the ~1hr window (correlate against the failed attempt for the ServerSetup hypothesis).
- AC1/AC5 unmet: no failing-then-passing repro of the exact user sequence yet; mechanism recorded, trigger unconfirmed. Ticket stays open.
