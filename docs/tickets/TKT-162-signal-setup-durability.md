# Ticket: Durable Signal OPAQUE ServerSetup (restart-safe re-login)

- **Type:** feature
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Created:** 2026-09-23
- **Depends on:** TKT-161 (trigger + interim guidance)
- **Linked sessions:** `docs/sessions/2026-09-23.md`

## Goal

Enroll → restart Signal (and scale to >1 replica) → same-user login succeeds; OPRF seed custody is principled, shared across replicas, with a rotation story.

## Background / context

TKT-161 confirmed the trigger by reporter experiment: enroll OK → restart Signal AND Core → same-user login AUTH FAILED. Committed code mints a fresh random per-boot `ServerSetup` plus an empty records map (`apps/signal/src/auth/opaque.rs:148-156`, "Nothing here is persisted"). A restart therefore (a) wipes enrolled records and (b) rotates the setup so surviving bytes fail — existing users fail while new enrollments succeed. Core-side state is durable (OPAQUE records in `public.opaque_records`); Signal-side state is fully ephemeral.

Signal needs durable custody of ONE small secret (the OPRF seed); records stay Core-owned (A-narrow unchanged); pending-logins stay correctly ephemeral. First durable setup rotates once more — pre-existing records become unverifiable, so the upgrade plan must purge/re-kid + force re-enrollment (recorded, not silent).

## Scope

- In scope:
  - Phase 1 dev-unblock (`CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` sealed-bytes flag + `from_serialized` constructor + boot-mode log line, dev-only)
  - Phase 2 prod-grade (OpenBao KV custody + writer ceremony owned by Core/platform since Signal never writes per TKT-133 scope + fetch-once-then-hold + fail-closed boot), gated on TKT-133 policy AC + TKT-073 prod token path
  - Upgrade re-enrollment runbook (purge/re-kid setup-bound records on first durable-setup cutover)
  - ADR-017 amendment for the setup-custody edge
  - Phased plan: (d) labelled interim now → (c) dev flag → (a) OpenBao steady state, (b) Core-held sealed setup as fallback ONLY if OpenBao prod slips (explicit decision, records the blast-radius cost)
- Out of scope / non-goals:
  - Rotation-without-re-enrollment (later phase)
  - Refresh tokens (ADR-017)
  - Session lifetimes (ADR-017)

## Plan

1. backend-dev implements Phase 1 (+ Phase 2 when gates open).
2. security co-reviews custody/sealing.
3. devops-deploy owns ceremony/provisioning.
4. backend-testing + backend-qa gates (cargo test + clippy; go vet if Core touched).
5. Commit + close.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                       | Reasoning                                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                                                                                                       |
| ---------- | ---------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-23 | Phased recommendation d→c→a; (b) Core-held sealed setup as fallback ONLY if OpenBao prod slips | Dev is blocked now (every Signal restart invalidates enrollments) but prod needs principled shared custody; no single option serves both horizons, so label the interim now, unblock dev with the flag, land OpenBao as steady state                                                               | (c)-only (rejected: leaves dev blocked until OpenBao gates open); (a)-only now (rejected: gates TKT-133 policy AC + TKT-073 prod token path are not yet met); (b)-as-default (rejected: see next row) |
| 2026-09-23 | OpenBao KV over Core-held sealed setup over file/env for steady state                          | OpenBao KV forces attacker to win DB AND OpenBao; Core-held concentrates records + seed + mint keys in Core, spending the separation that justified Signal-PAKE, and needs a Transit-wrapped non-exportable KEK + ADR-017 amendment; file/env carries distribution + per-instance-divergence risks | Core-held as steady state (rejected: blast-radius concentration cost, recorded as fallback-only); file/env beyond dev (rejected: distribution + per-instance divergence)                              |

## Acceptance criteria

- [ ] enroll→restart→same-user login succeeds (service-level serialize→fresh-store→verify test).
- [ ] two instances sharing provisioned setup both verify one enrollment.
- [ ] wrong/rotated setup fails closed, generic denial (no oracle).
- [ ] seed bytes never in logs/traces/errors (grep gate).
- [ ] upgrade purges/re-kids setup-bound records with re-enrollment story.
- [ ] cargo test + clippy clean (go vet if Core touched).

## Verification

TBD.

## Risks / open questions

- Multi-instance broken at HEAD independent of restarts (single-replica guard until fix).
- First durable setup invalidates all existing enrollments once more (purge/re-enrollment must be recorded, not silent).
- Writer-ceremony owner + audit (TKT-126) open.
- KV-vs-Transit shape to confirm with security.
- Spike-local vs A-narrow reporter env unverified.
