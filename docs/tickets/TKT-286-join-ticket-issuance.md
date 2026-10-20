<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-286 — Join-session unauthorized — join-ticket issuance plane (parent)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security, frontend
- **Status:** draft
- **Responsible agent:** supervisor (dispatch pointer for NEXT action: children 286a/286c dispatch first)
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer 286a, pending); frontend-dev (implementer 286b, pending); backend-dev (implementer 286c, pending); devops-deploy (implementer 286d, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`

## Goal

A logged-in user who opens a session page (`/session/[roomId]` or `/conference/[roomId]`) and joins the live session succeeds: the client obtains a Core-minted, `(tenant, room, peer)`-bound, single-use join ticket automatically (no paste step required by the primary flow), the signal runtime verifies it against a provisioned production key under the ADR-022 local-verification posture, and the generic `connect_error: "unauthorized"` never fires for this legitimate flow — including after a socket reconnect.

## Background / context

**User report (2026-10-20):** "user logs in, mints ticket, tries to join session but gets unauthorized error."

**Diagnosis (explore lane sweep, 2026-10-20, read-only; verified at HEAD):** the "unauthorized" string is the signal connect-middleware's generic denial (`apps/signal/src/rtc/signaling/endpoint.rs:167-174`, fired at `:397` missing/malformed `auth`, `:399-405` every validator refusal). The legitimate flow cannot succeed at HEAD for five stacked reasons:

1. **No mint path exists.** No Core or gateway endpoint mints the `(tenant, room, peer)`-bound HS256 join ticket (`rg 'JoinTicket|IssueTicket|join_ticket' apps/core apps/gateway` → zero). The three web surfaces are paste-only (`apps/web/src/app/conference/[roomId]/page.tsx:395,1030,1096`; `apps/web/src/app/session/[roomId]/page.tsx:457,995-1009`; `apps/web/src/app/loop-debug/page.tsx:219,473-483`). The only minters in the tree are signal's dev-only `GET /mint` (`apps/signal/src/initializers/initialize_socketio.rs:11-48`, gated on `CSPRNG_DEV_ISSUER=1`) and `apps/signal/src/bin/issue_dev_ticket.rs` (its own header comment: "the Core issuance path … does not exist yet"). A user pasting the only credential they hold post-login — the Core JWT — is refused as `StaleKid`/signature-failure. Same defect class as TKT-113 (wrong credential category presented where a different one is expected).
2. **No production key provisioning.** `TicketValidator` accepts only HS256 against its JWKS cache (`apps/signal/src/rtc/signaling/auth.rs:166-172`, cache at `:101`, `verify_signature` `:261-283`, `is_kid_stale` `:320-330` with fail-closed `unwrap_or(true)`). The cache is populated only by `seed_test_jwks` under the dev gate (hermetic test material); there is no JWKS fetch/refresh implementation in the runtime.
3. **Dev posture unarmable by manifests.** `CSPRNG_DEV_ISSUER` is set nowhere (`infrastructure/kustomize/base/signal.yaml` carries only `PORT`; not in `Tiltfile`, `apps/signal/env.example`, or any `dev.sh`), and `SOCKETIO_PORT` 33001 is exposed by nothing (Service exposes 8080; Tilt forwards 8081; no Ingress for 33001).
4. **Reconnect replays the consumed `jti`.** `socket.io-client` keeps a frozen `auth` payload across auto-reconnects; `jti` is single-use and atomically consumed at first success (`auth.rs:211,221-231`), so any reconnect after a successful join refuses with the same "unauthorized".
5. **Dev mint `jti` collision.** `/mint` builds `jti = dev-{unix-seconds}` (`initialize_socketio.rs:42`): two mints in the same second share a `jti`, so the second ticket is refused as a replay.

**Ownership state at cut:** [TKT-207g](TKT-207g-integration-loop-close.md) (open) records the exact mint gap as the NOT-RUN cause of its live loop and its Implementation details pin *"ticket issuance is Core's work, not this ticket's"* (`TKT-207g-integration-loop-close.md:62,101,193`); [TKT-207c](TKT-207c-signal-socketio.md) (done) carries "prod JWKS refresh wiring" only as an owner-named follow-up (`TKT-207c-signal-socketio.md:124`). The build work itself is unowned — this ticket family owns it.

**Governing contracts consumed (read, never restated):** [ADR-022:145-151](../adr/ADR-022-webrtc-sfu-signaling.md#L145) (join tickets single-use, short-TTL, `(tenant, room, peer)`-bound, in `auth` never a URL; verify locally, authorize at mint via cached Core JWKS), [TKT-207a](TKT-207a-precode-gates.md) provenance rows (jwks-max-age 3600 s, revocation-propagation 60 s, unauth-socket-deadline 5 s) and [the runbook](../runbooks/turn-lifecycle.md) mint arithmetic.

## Scope

- In scope (parent):
  - The join-ticket issuance plane end to end: Core mint RPC + gateway route (286a), client auto-obtain + reconnect re-auth (286b), signal consume-side key provisioning + dev-mint uniqueness (286c), dev venue exposure of the signaling plane (286d).
  - The composed proof that the fixed flow joins on the dev venue (parent-owned composed AC, executed on the existing [TKT-207g](TKT-207g-integration-loop-close.md) Playwright lane).
- Out of scope / non-goals:
  - The [TKT-207g](TKT-207g-integration-loop-close.md) media-plane/relay ACs themselves — this family unblocks them; it does not absorb them.
  - TURN minting/room lifecycle changes ([TKT-207c](TKT-207c-signal-socketio.md) owns those; only the *next* failure (`SignalingConfig::default()` empty `turn_secret` → join ack `Error { error: "empty secret" }` at `apps/signal/src/rtc/signaling/turn_mint.rs:89-91`) is named in Risks as a known follow-up, with the env wiring going to 286d).
  - Origin allowlist wiring (dead code at HEAD — [TKT-207c](TKT-207c-signal-socketio.md) known item), deny-list propagation from Core, and any asymmetric-key redesign of the validator alg set (see Decision log).
  - Production (non-dev) venue rollout beyond the shared `CSPRNG_ROOM_TICKET_SECRET` env contract.
- Boundary statements (which half is whose):
  - The signal **validator** (`TicketValidator`, its checks and its JWKS cache) is [TKT-207c](TKT-207c-signal-socketio.md)'s landed interface — 286c only *feeds* it (boot provisioning via a config provider and freshness re-stamp through the existing `cache_kid`/`is_kid_stale` seams). No validator check semantics are modified.
  - The gateway's gRPC dial pattern and error mapping are [TKT-059](TKT-059-gateway-http-grpc-server.md)/[TKT-081](TKT-081-journey-transport.md) landed interfaces — 286a consumes them (grpc module + `backends.ts` thin-client pattern) and adds no new transport shape.
  - The web transport connector (`apps/web/src/lib/rtc/transport.ts:67-79`) is [TKT-207e](TKT-207e-web-client.md)'s landed interface — 286b changes only *what the `auth` option carries* (option-object → per-attempt fetch function), not the io() wiring shape.
  - The [TKT-207g](TKT-207g-integration-loop-close.md) Playwright execution lane owns running the composed specs; this parent's composed AC is checked against that lane's pasted evidence (SUBTICKET EXECUTION rule 1 — the parent DRI never plays and referees).

## Implementation details

- **Ticket contract (minted by Core):** a 3-segment HS256 JWT, header `{"alg":"HS256","typ":"JWT","kid":"room-ticket-v1"}`, claims exactly `{sub: <peer id>, aud: <room id>, tenant: <tenant id>, jti: <unique per mint>, iat: <unix secs>, exp: <unix secs>}` with `exp − iat` = TTL. Default TTL 3600 s (aligned with `InterimAccessTTL`, `apps/core/internal/authz/mint.go:42`), overridable by config; no grace period on `exp` (signal's validator, `auth.rs:199-202`, applies none).
- **Key provisioning contract:** the signing key is a symmetric secret shared out-of-band — `CSPRNG_ROOM_TICKET_SECRET` env, read by Core (sign side) and signal (verify side) from deployment env (k8s Secret in dev manifests, 286d). Binding to the validator's cache uses the existing `cache_kid("room-ticket-v1", secret, now)` seam. This mirrors the existing `CSPRNG_SIGNAL_HMAC_SECRET` precedent (Core↔Signal shared HMAC secret over deployment env, [TKT-070](TKT-070-OPAUTH-full-layer.md) 2026-09-12 row).
- **Core RPC:** new method on the existing `csprng.auth.v1.AuthService` (`proto/csprng/auth/v1/auth.proto`): `IssueSessionTicket(IssueSessionTicketRequest) returns (IssueSessionTicketResponse)`; request carries `room_id` only — `sub` and `tenant` are taken strictly from the validated Core JWT claims (the request carries no identity fields; TKT-106y's "callers don't choose identity" direction). Response: `{ ticket: string, ttl_seconds: int32 }`. Mint implementation lives in a new `apps/core/internal/authz/room_ticket.go` beside `mint.go`/`signal_envelope.go` (same `HmacSha256` signing pattern as `mint.go`); deny when the secret env is unset (fail-closed `UNAVAILABLE`-family, generic message, no oracle).
- **Gateway route:** `POST /api/v1/sessions/:roomId/join-ticket` in a new `apps/gateway/src/sessions/` module (controller + service + `backends.ts` Core dial), protected by the gateway's existing core-JWT auth path. Response body: `{ ticket, room_id, ttl_seconds }`. Errors map by the existing `mapError` translation (identity absence → 401; Core down → 502/503 generics; no new codes).
- **Client behavior (286b):** connector `auth` option becomes a function that fetches a fresh ticket from the join-ticket route on EVERY connection attempt (`socket.io-client`'s `auth` callback form) — a reconnect therefore presents a never-consumed `jti`. `/conference/[roomId]` and `/session/[roomId]` fetch the ticket on Join click and no longer gate Join on a pasted value; a manual paste override stays available on the dev-only `/loop-debug` page only.
- **Signal provisioning (286c):** at boot, signal reads `CSPRNG_ROOM_TICKET_SECRET` (when set) and provisions the `room-ticket-v1` cache entry via a small config-provider seam; the provider re-stamps the entry's fetch time before the JWKS max-age window (3600 s, TKT-207a) lapses so a long-lived process never refuses a fresh, correctly-signed ticket solely on staleness. Dev `/mint` switches `jti` from `dev-{unix-seconds}` to a UUID so same-second mints cannot collide. The dev gate `CSPRNG_DEV_ISSUER=1` semantics are unchanged and the gate stays OFF outside the dev overlay (286d).
- **Manifest exposure (286d):** dev overlay exposes the signal socket.io plane (Service port 33001 named `socketio`, Tilt port-forward, `NEXT_PUBLIC_SIGNAL_URL` guidance), sets `CSPRNG_DEV_ISSUER=1` and the shared `CSPRNG_ROOM_TICKET_SECRET` (one k8s Secret injected into both core and signal deployments) in the dev overlay only, and documents all three envs in `apps/signal/env.example`.

## Plan

1. Dispatch wave 1 (parallel): 286a (Core+gateway mint) and 286c (signal provisioning) — neither gates the other; both consume only the pinned contract above.
2. Dispatch 286d (devops exposure) once 286c lands its env names (parallel with 286b).
3. Dispatch 286b (client wiring) after 286a's route exists (it consumes the route contract as pinned).
4. Close children in letter order as their own gates go green; handoff lines appended to this parent map per rule 4.
5. Parent composed AC: the [TKT-207g](TKT-207g-integration-loop-close.md) Playwright lane runs the `rtc-session` described flow on the dev venue once issuance exists; executor pastes output in [TKT-207g](TKT-207g-integration-loop-close.md), parent DRI checks the box against that paste. **STOP LINE** — if the dev venue is unreachable, record not-run with the exact missing path/port/credential; the box stays unchecked.
6. QA gate (owner: testing + QA agents): run each child's scoped suite with coverage and `go vet ./...` (Go slices) / cargo fmt+clippy+test (Rust slice) / tsc+eslint+jest (web+gateway slices); record results in the child `## Audit` rows and a parent roll-up here.
7. Lead close-out (owner: backend-lead): verify 100% ACs ticked across the family, all commit SHAs recorded in the map, QA + doc-integrity green cited; record the close verdict + SHAs and flip `Status` in the same commit.

## Subticket map

| Child | Scope lane | Status | Landing commit SHAs |
| ----- | ---------- | ------ | -------------------- |
| [TKT-286a](TKT-286a-core-session-ticket-mint.md) | Core `IssueSessionTicket` RPC + gateway join-ticket route | draft | — |
| [TKT-286b](TKT-286b-web-join-ticket-wiring.md) | Web auto-ticket obtain + reconnect re-auth | draft | — |
| [TKT-286c](TKT-286c-signal-room-ticket-provisioning.md) | Signal config key provisioning + dev-mint jti uniqueness | draft | — |
| [TKT-286d](TKT-286d-dev-venue-signaling-exposure.md) | Dev venue exposure + shared secret wiring + env docs | draft | — |

## Acceptance criteria

- [ ] **AC1** — All four children are `done` (or `closed` with a recorded ruling) and their landing SHAs are in the map above. Pass bar: `rg -c '^\| \[TKT-286[abcd]\]' docs/tickets/TKT-286-join-ticket-issuance.md` exits 0 and each map Status cell reads `done`.
- [ ] **AC2** — Parent-owned composed proof: on the dev venue, a logged-in user joining an RTC session connects and completes auth without a manual paste and without `connect_error: "unauthorized"` on the happy path or after a reconnect. Pass bar: the [TKT-207g](TKT-207g-integration-loop-close.md) Playwright lane's pasted `rtc-session` run output in [TKT-207g](TKT-207g-integration-loop-close.md)'s Verification shows the join handshake succeeding with auth; agent-verifiable by running `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --grep=rtc-session` there (executor: [TKT-207g](TKT-207g-integration-loop-close.md)'s testing lane — parent DRI checks this box against the paste). STOP LINE: unreachable venue → record not-run with the exact missing path/port/credential.
- [ ] **AC3** — Index mirrored: the five `TKT-286` rows in `docs/tickets/README.md` carry statuses matching the files. Pass bar: `node scripts/gate-doc-integrity.mjs` exits 0 with no new REGRESSION.
- [ ] **AC4** — The primary flow no longer requires a paste: `rg -n 'Paste the Core-issued join ticket|Paste the invite ticket' apps/web/src/app/conference apps/web/src/app/session` exits 1 (placeholder gone from the primary pages; the override survives only on `/loop-debug`).

## AC waivers

## Verification

## Files touched (TKT-286)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-286-join-ticket-issuance.md | ticket cut (this file) | TBD |
| docs/tickets/TKT-286a-core-session-ticket-mint.md | child cut | TBD |
| docs/tickets/TKT-286b-web-join-ticket-wiring.md | child cut | TBD |
| docs/tickets/TKT-286c-signal-room-ticket-provisioning.md | child cut | TBD |
| docs/tickets/TKT-286d-dev-venue-signaling-exposure.md | child cut | TBD |
| docs/tickets/README.md | index rows for the family | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | Cut this family as parent + 4 lettered children (286a Core mint, 286b web wiring, 286c signal provisioning, 286d dev-venue exposure) rather than one ticket | The fix spans four lanes (Go core/nest gateway, Next web, Rust signal, k8s/tilt manifests) and four close bars; the decomposition rule requires scoped children (one lane, one close bar each). Letters encode order: a+c are independent wave 1, then d, then b (consumes a's route). | One fat ticket (rejected: four lanes in one file = four close bars in one Audit, exactly the shape TKT-207c's family precedent avoids) / folding into TKT-207g (rejected: its own Implementation details pin "ticket issuance is Core's work, not this ticket's") / reopening TKT-207c (rejected: done; its ACs are green and none of them covers issuance) |
| 2026-10-20 | Interim key transport = symmetric `CSPRNG_ROOM_TICKET_SECRET` shared via deployment env (`room-ticket-v1`), NOT an asymmetric keypair | The landed validator accepts only HS256 and verifies HMAC against a cached secret string (`auth.rs:166-172,277-278`) — no asymmetric code path exists anywhere in the signal lane. The envelope pattern is already proven between the same two processes by `CSPRNG_SIGNAL_HMAC_SECRET`. Changing the validator's alg set is new contract that belongs to an ADR-level ruling, not a bugfix ticket. | Publish symmetric keys over a public JWKS endpoint (rejected: leaks the shared secret to anyone who can fetch it; "JWKS" language in ADR-022:147/module-subsystem.md:207 is satisfied in the interim by the internal key-provisioning seam, and the ADR's own trigger says Core-minted contents replace test vectors "before production traffic" — provenance gate, not key-transport mandate) / Ed25519 validator extension (rejected: new alg contract + new crypto in the fail-closed path under a P1 bugfix; needs its own security review loop) |
| 2026-10-20 | Identity strictly from the validated Core JWT (request carries only `room_id`) | Same rule [TKT-106y](TKT-106y-adr018b-g-side-reorder.md) enforces upstream (the caller never chooses identity); a request-carried tenant/peer would be a forgeable second authority beside the JWT and duplicate the denial surface. | Request-carried `tenant`/`peer` fields (rejected: client-asserted identity; tenant comes from the JWT tenant claim verified by the gateway's auth middleware) |
| 2026-10-20 | Fix reconnect replay client-side (fresh ticket per connection attempt via the `auth` callback form) rather than relaxing signal's single-use rule | Single-use `jti` is a pinned security property (ADR-022:145; TKT-207c AC2) — relaxing it to make reconnects work trades a real control for convenience. `socket.io-client`'s `auth` option accepts a function invoked on every connection attempt, so the fix is client-shaped by design of the client library. | Server-side jti reuse window (rejected: weakens the replay control) / disabling auto-reconnect (rejected: availability regression, the control stands) |
| 2026-10-20 | Leave the foreign uncommitted `initialize_socketio.rs` re-seed hunks to their owner; 286c coordinates rather than commits them | Concurrent-lanes protocol: never stage another lane's work. 286c edits the same file and must land its hunks by explicit pathspec after confirming with the owning lane (recorded in the child's decision log). | Committing the foreign hunks with 286c's (rejected: commit-ownership rule) |

## Risks / open questions

- **Foreign uncommitted work in the blast radius:** the worktree carries uncommitted re-seed hunks in `apps/signal/src/initializers/initialize_socketio.rs` (dev-JWKS staleness fix, user-directed per the diff comment). 286c must not commit them; if they are entangled in the lines 286c touches, escalate per the interleave rule instead of resolving by revert.
- **Known next failure after auth:** `SignalingConfig::default()` has an empty `turn_secret` (`apps/signal/src/rtc/signaling/mod.rs:104`) — once auth passes, join acks fail with `Error { error: "empty secret" }` (`turn_mint.rs:89-91`). 286d wires `CSPRNG_TURN_SECRET` alongside the room-ticket secret so the composed AC doesn't trade an auth failure for a mint failure; the TURN contract values stay read from [TKT-207a](TKT-207a-precode-gates.md) rows.
- **Live-venue dependency:** the composed AC needs the dev venue (STOP LINE applies). Tilt was up as another lane's `infra-only` process per TKT-207g's 2026-10-16 row — verify current state before scheduling the run.
