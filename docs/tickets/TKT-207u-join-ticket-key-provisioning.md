<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207u — Wave-1 join-ticket key provisioning into signal

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); backend-dev (implementer lane, pending); devops-deploy (prod secret-store delivery, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 3); [TKT-207v](TKT-207v-auth-provenance-bounds.md) (kid-cache `jwks-max-age` bound this seeding consumes)

## Goal

Signal verifies Core-minted wave-1 join tickets with the dedicated join-ticket secret seeded into its existing kid-cache — changing the key's origin, not the verifier — with no source-controlled default and a fail-closed unset posture, so the prod verifier can accept Core-minted contents without signal ever holding the global Core JWT secret.

## Background / context

[ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) D2 sequences the key material: wave 1 provisions ONE secret — the dedicated join-ticket secret (`CSPRNG_JOIN_TICKET_SECRET`, kid `join-ticket-phase1-hs256`) — "into signal's existing kid-cache (`apps/signal/src/rtc/signaling/auth.rs:101`), so the join-ticket verifier needs no change. The kid grammar is `mint.go`'s own (`apps/core/internal/authz/mint.go:54`)." The global Core JWT secret is NOT provisioned into signal (the F21 holder set stays {Core, P}). Deferred row 3 pins the posture: the secret comes from the prod secret store, has no source-controlled default in any profile (unlike Core's global secret at `apps/core/internal/server/server.go:418`), and the service refuses to start when it is unset in a prod profile. Signal has no profile concept (`env::var` reads are only `GRPC_PORT`, `CSPRNG_DEV_ISSUER`, `SOCKETIO_PORT`, the `OPENBAO_*` family and `CSPRNG_CORE_RECORD_ENDPOINT`), and the dev mint route is currently registered unconditionally under a per-request flag read (`initialize_socketio.rs`).

## Scope

- In scope:
  - Signal startup: read `CSPRNG_JOIN_TICKET_SECRET` from env; seed it into the existing kid-cache under kid `join-ticket-phase1-hs256`; never log or echo it.
  - Fail-closed unset posture keyed on the dev flag: flag unset (non-dev composition) and secret unset/empty → refuse to start. The flag set with no secret → dev behaviour unchanged (TKT-207i's pinned "no flag → 403, no mint, no admission"; the dev overlay sets the flag).
  - Dev-route suppression: the dev mint route is registered ONLY when `CSPRNG_DEV_ISSUER=1` (needs no profile concept — D3's pinned half).
  - Prod secret-store delivery into signal's Job/Deployment (the Secret/ConfigMap plumbing that puts the env var there), via the sanctioned deployment path.
  - Rust tests: seeded kid verifies a Core-minted ticket shape; unset secret + unset flag refuses startup; route not registered with flag unset.
- Out of scope / non-goals:
  - The Core signing-side config read and the RPC itself (TKT-207t), the verifier's algorithm path (unchanged — wave 1 adds no new verifier), the global Core JWT secret's handling (Core's env, untouched), numeric bounds (TKT-207v — consumed, not set).
  - Rotation and multi-pod distribution (Deferred row 7, trigger-gated), the cross-pod `jti` cache (Deferred row 14).
- Boundary statements:
  - Signal kid-cache (`auth.rs:101`) — this ticket owns the seeding call; the cache's predicate shape (`is_kid_stale` fail-closed on unknown kid) and the verifier (`verify_signature`) are existing code, consumed unchanged.
  - Secret-store plumbing — devops-deploy owns getting `CSPRNG_JOIN_TICKET_SECRET` into signal's environment; signal owns reading it and failing closed when absent. No source-controlled default is added anywhere, in any profile.
  - The independent prod-profile marker (startup refusal with `CSPRNG_DEV_ISSUER=1` set, plus the secret-unset refusal keyed on a real prod marker) is Deferred row 16's named decision (owner: backend-lead as decider, backend-dev as implementer, devops-deploy as the composition's producer) — a future child, NOT this ticket. The route-suppression half here needs no marker and is this ticket's.
  - `jwks-max-age` — this ticket consumes TKT-207v's re-derived bound for the cache's freshness governs; it does not set the bound.

## Implementation details

- Env name pinned: `CSPRNG_JOIN_TICKET_SECRET`. Kid pinned: `join-ticket-phase1-hs256` (the `mint.go:54` kid grammar).
- Seeding seam (pinned): signal's startup reads the env var and inserts `(kid, now, secret)` into the existing `jwks_cache` (`auth.rs:101`) before the socket.io handshake path serves. The dev test key (`TEST_JWT_KEY`, `TEST_JWT_KID = test-jwks-kid-1`) keeps its current dev-only seeding; no Core-minted kid is ever seeded from a source constant.
- Unset posture (pinned): composition with `CSPRNG_DEV_ISSUER` unset AND `CSPRNG_JOIN_TICKET_SECRET` unset/empty → startup refuses (non-zero exit before serving). Composition with the flag set → dev posture unchanged (207i's gate semantics). No default value is added in any profile, in code, in env examples, or in manifests.
- Route suppression (pinned): the dev `GET /mint` route is registered only inside the `CSPRNG_DEV_ISSUER=1` branch — no unconditional registration, no per-request flag re-read as the control (the request-time 403 stays as defence in depth only).
- Holder-set guard (pinned): signal reads no `CSPRNG_JWT_SECRET` before or after this change; the F21 holder set stays {Core, P}.

## Reproduction

**Steps to reproduce**

1. `rg -n 'CSPRNG_JOIN_TICKET_SECRET' apps/signal/src` → exit 1 (no env read exists).
2. `rg -n 'join-ticket-phase1-hs256' apps/signal/src` → exit 1 (the kid is never seeded).

**Expected:** after this ticket, signal seeds the secret under the wave-1 kid at startup; the same probes find the env read and the kid.

**Actual:** today signal's kid-cache holds only the dev test key; no composition can present the wave-1 secret, so a Core-minted (TKT-207t) ticket would be refused as an unknown kid — correctly fail-closed, but with no path to prod contents.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — seeding, unset posture and route suppression as described above, with `Refs: TKT-207u` on the landing commit.

## Prerequisites + STOP LINE

- **What:** a scratch signal binary run (no live venue needed — startup composition is hermetic: env unset/set, flag unset/set).
- **How:** `cargo run -p signal` under the four env combinations; or the Rust integration tests below.
- **Who provisions:** this ticket (backend-dev); no shared venue, no cluster.
- **STOP LINE:** if the signal binary cannot run hermetically in this tree, record the exact error and stop — never point iteration at the durable cluster.

## Plan

1. Read `CSPRNG_JOIN_TICKET_SECRET` at signal startup; seed the wave-1 kid into the existing kid-cache; log nothing secret-shaped.
2. Fail-closed unset posture (flag-unset + secret-unset → refuse); gate dev-mint route registration on the flag.
3. Deployment plumbing delivering the secret from the prod secret store into signal's env (devops-deploy).
4. QA gate (owner: testing + QA agents + team lead): `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings`, `cargo fmt -p signal -- --check` (Rust gate per TKT-207's carried constraint), and the team-lead code review (seven criteria, `A` floor, grade + per-criterion findings in `## Audit`).
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207u under TKT-207: ADR-022b Deferred row 3 (join-ticket key provisioning).** | Wave 1's key-origin change is the second of the six wave-1 builds; without the seeded secret the verifier refuses Core-minted tickets as unknown-kid — the mint path has no verifier half. Lettered child per the family convention. | Fold into TKT-207t (rejected: one lane per ticket — Core RPC vs signal provisioning are different crates, different owners, different close bars) / number it 310 (rejected: the family's children are lettered) |
| 2026-11-04 | **Priority P3 and `draft` status at cut.** | Enabling work on an accepted decision that the prod path waits on (README P3). `draft` until an implementer takes it up. | P4 (rejected: this is enabling work with downstream waiters, not hardening with no exposure) |

## Acceptance criteria

- [ ] **AC1** — Env read + wave-1 kid exist in signal. Pass bar: `rg -n 'CSPRNG_JOIN_TICKET_SECRET|join-ticket-phase1-hs256' apps/signal/src` → exit 0 with matches.
- [ ] **AC2** — No source-controlled default: the env read carries no fallback value. Pass bar: `rg -n -i 'GetEnv.*JOIN_TICKET|DEFAULT.*JOIN_TICKET|csprng-dev-secret' apps/signal/src` → exit 1 (no default-shaped line names the join-ticket secret).
- [ ] **AC3** — Unsett-posture: flag unset + secret unset refuses startup. Pass bar: `cargo test -p signal --test <seeding-test>` → exit 0 and prints `UNSET_REFUSES_START` (test asserts the composition refuses).
- [ ] **AC4** — Dev posture unchanged: flag set behaves as 207i pinned. Pass bar: `cargo test -p signal` → exit 0 (the 207i-era suite stays green).
- [ ] **AC5** — Dev route registered only with the flag. Pass bar: `cargo test -p signal --test <seeding-test>` → exit 0 and prints `DEV_ROUTE_SUPPRESSED_WHEN_FLAG_UNSET`.
- [ ] **AC6** — Gate: `cargo build -p signal` + `cargo test -p signal` + `cargo clippy -p signal --all-targets -- -D warnings` + `cargo fmt -p signal -- --check` all exit 0 (foreign reds disclosed with file:line attribution per the TKT-248c precedent, never waived silently).

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'CSPRNG_JOIN_TICKET_SECRET' apps/signal/src → exit 1 (absent, as expected)
rg -n 'join-ticket-phase1-hs256' apps/signal/src → exit 1 (absent, as expected)
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |

## Files touched (TKT-207u)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207u-join-ticket-key-provisioning.md | cut (this file) | this commit |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | this commit |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | this commit |

## Risks / open questions

- **The prod-profile marker is row 16's, not this ticket's.** The unset posture here is keyed on the dev flag, which makes it vacuous in one direction (a prod composition is "non-dev" by definition when the flag is absent). The independent marker decision (backend-lead as decider) is named so this ticket does not pretend it exists.
- **Forged provenances until wave 2.** Signal holds a mint-capable secret in wave 1 — the ticket is not the audit record (TKT-207t's decision record is). Recorded in ADR-022b D2, not re-decided here.
