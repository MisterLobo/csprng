# Ticket: Durable Signal OPAQUE ServerSetup (restart-safe re-login)

- **Type:** feature
- **Tags:** backend, security
- **Status:** in-progress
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

| Date       | Decision                                                                                                                                                                   | Reasoning                                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                                                                                                       |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-23 | Phased recommendation d→c→a; (b) Core-held sealed setup as fallback ONLY if OpenBao prod slips                                                                             | Dev is blocked now (every Signal restart invalidates enrollments) but prod needs principled shared custody; no single option serves both horizons, so label the interim now, unblock dev with the flag, land OpenBao as steady state                                                               | (c)-only (rejected: leaves dev blocked until OpenBao gates open); (a)-only now (rejected: gates TKT-133 policy AC + TKT-073 prod token path are not yet met); (b)-as-default (rejected: see next row) |
| 2026-09-23 | OpenBao KV over Core-held sealed setup over file/env for steady state                                                                                                      | OpenBao KV forces attacker to win DB AND OpenBao; Core-held concentrates records + seed + mint keys in Core, spending the separation that justified Signal-PAKE, and needs a Transit-wrapped non-exportable KEK + ADR-017 amendment; file/env carries distribution + per-instance-divergence risks | Core-held as steady state (rejected: blast-radius concentration cost, recorded as fallback-only); file/env beyond dev (rejected: distribution + per-instance divergence)                              |
| 2026-09-23 | Phase 1 envelope = raw `ServerSetup::serialize` bytes (opaque-ke 4.0.x, 128 B for this suite), no version header, no armor                                                 | Dev-only provisioning: the crate's `ServerSetup::deserialize` IS the validator (length + group checks reject truncation/garbage — covered by `setup_file_errors_fail_closed_never_fresh`); a second parser/header buys nothing at this horizon and widens the secret-adjacent surface              | Base64-armored file (rejected: extra decode step, zero dev benefit); versioned/kid envelope (rejected: deferred to the Phase 2 KV envelope where rotation actually exists)                            |
| 2026-09-23 | Unreadable/corrupt setup file fails closed (boot error via `SetupLoadError`, never silent fresh)                                                                           | Silent fresh is exactly the TKT-161 failure mode: it would invalidate every Core-held record while appearing healthy; failing closed converts a provisioning mistake into a loud boot failure instead of a silent auth outage                                                                      | Silent-fresh fallback with a warn log (rejected: the warn would scroll past while logins 401 — the outage the ticket exists to kill)                                                                  |
| 2026-09-23 | Phase 1 dev-only guardrails: env-flag only, 0600 file, mint example refuses overwrite, no OpenBao/Transit/KV, no Core/Go changes                                           | Keeps Phase 1 zero-cross-team-dep and unblocks dev now; overwrite-refusal makes rotation explicit (re-running mint must never silently rotate a live file); prod custody stays Phase 2 behind TKT-133 gates                                                                                        | Open-perms default (rejected: the file IS the OPRF seed); in-place auto-mint on first boot (rejected: hides the rotation event)                                                                       |
| 2026-09-23 | Boot seam: fallible `OpaqueAuthService::try_new` + infallible `new()` that panics on `Err` (static message, no bytes)                                                      | `build_opaque_service` → loco initializer seam is infallible, so `Result` cannot thread through in Phase 1; panic kills the gRPC task, leaving auth unavailable rather than wrong (fail-closed); `try_new` is the testable seam and Phase 2 threads `Result` through the initializer               | Changing the initializer signature in Phase 1 (rejected: cross-cuts loco boot wiring for a dev flag; recorded as Phase 2 work)                                                                        |
| 2026-09-23 | Adopting the flag (or a new file) rotates the setup once more: purge/re-kid Core-held `public.opaque_records` rows + force re-enrollment, recorded in env.example + ticket | Setup-bound records are cryptographically unverifiable under any other setup — there is no migration, only re-enrollment; recording it in two places prevents a silent cutover                                                                                                                     | Silent migration / dual-verify transition (rejected: rotation-without-re-enrollment is an explicit non-goal of this ticket)                                                                           |

## Acceptance criteria

- [ ] enroll→restart→same-user login succeeds (service-level serialize→fresh-store→verify test).
- [ ] two instances sharing provisioned setup both verify one enrollment.
- [ ] wrong/rotated setup fails closed, generic denial (no oracle).
- [ ] seed bytes never in logs/traces/errors (grep gate).
- [ ] upgrade purges/re-kids setup-bound records with re-enrollment story.
- [ ] cargo test + clippy clean (go vet if Core touched).

## Verification

Phase 1 (backend-dev, 2026-09-23 — AC boxes left for the closer; believed met: AC1, AC2, AC3, AC4-partial cargo-side, AC6 cargo-side. AC5 upgrade runbook + AC4/AC6 final sign-off belong to the closer with security/devops):

- `cargo test -p signal --lib -- auth::opaque` → 13/13 pass (7 pre-existing + 6 new Phase 1: `setup_serialize_fresh_store_verifies_core_shaped_record` [AC1], `two_stores_from_same_file_agree` [AC2], `rotated_setup_fails_closed_generically` [AC3], `setup_file_errors_fail_closed_never_fresh`, `setup_material_absent_from_errors_and_modes` [AC4-partial], `setup_env_flag_boot_discipline`).
- `cargo test -p signal --test openbao_readonly_scope` → 3/3 pass.
- `cargo clippy -p signal --all-targets -- -D warnings` → clean (one documented `#[allow(clippy::ok_expect)]` on the test module: `VerifierStore` is deliberately not `Debug`, so `.ok().expect()` is the only available shape).
- `cargo build -p signal --bins --example mint_opaque_setup` → ok; example exercised: mints 128 B file at 0600, refuses overwrite (exit 2), prints path only.
- Full `cargo test -p signal --lib` → 47 pass + 2 fail in `auth::service::tests` (`registration_login_round_trip…`, `replayed_finish_rejected_generically`). PROVEN PRE-EXISTING, not Phase 1: with only the working tree's in-progress TKT-138 `for_tests` issuer hunk temporarily neutralized (issuer-seeding call → `Some(generate())`, file restored byte-identical after), the same tree scores 49/49 including all Phase 1 tests. Root cause of the 2 failures: the TKT-138 issuer-seeding call returns `None` with no OpenBao in this environment, so `ensure_issuer` denies — TKT-138's area, untouched by this slice. No commit made (gates first).
- Secret-hygiene grep gate (`rg` over `apps/signal/src` + `examples`): setup-material producers/consumers are `export_setup` (example write-path + tests only), `from_serialized`/`load_from_file`/`from_env_or_fresh` (opaque.rs + `try_new` only); every log/panic/error string carries mode/path/static text only — no bytes. `VerifierStore` has no `Debug` impl by design.

Files changed (uncommitted): `apps/signal/src/auth/opaque.rs` (+`OPAQUE_SETUP_FILE_ENV`, `SetupMode`, `SetupLoadError`, `export_setup`/`from_serialized`/`load_from_file`/`from_env_or_fresh` + boot log line, 6 tests), `apps/signal/src/auth/service.rs` (`try_new`/`new` fail-closed split), `apps/signal/examples/mint_opaque_setup.rs` (new, dev mint tool), `apps/signal/env.example` (flag docs + rotation warning).

## Risks / open questions

- Multi-instance broken at HEAD independent of restarts (single-replica guard until fix).
- First durable setup invalidates all existing enrollments once more (purge/re-enrollment must be recorded, not silent).
- Writer-ceremony owner + audit (TKT-126) open.
- KV-vs-Transit shape to confirm with security.
- Spike-local vs A-narrow reporter env unverified.
