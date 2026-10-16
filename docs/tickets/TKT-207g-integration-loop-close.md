<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Integration — end-to-end 1-1 loop close on a live single-replica venue

<!-- Retitled 2026-10-07 (decision-log row 2). Original title: "Integration — end-to-end signaling, multi-pod adapter, loop close". The index title cell is a project-manager handoff. -->

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: unnamed agent (`aff8e427`, its session section names no agent); author/cutter: backend-lead (2026-10-07 reconciliation); ~~implementer: backend-dev (pending — `Rtc` e2e harness)~~ _(superseded 2026-10-16, decision-log row 6: [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D3 removes the `Rtc` contract — there is no harness to build)_; implementer: frontend-dev (pending — owns the Playwright loop driver, `rtc-session` + `rtc-session-relay` specs, driven against the TKT-207c signaling plane); testing: devops-qa (pending — runs the loop on the live venue, per parent Plan step 7); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207b](TKT-207b-signal-sfu-core.md), [TKT-207c](TKT-207c-signal-socketio.md), ~~[TKT-207d](TKT-207d-signal-rtc-grpc-turn.md)~~ _(closed 2026-10-14 by [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D3 — a closed ticket gates nothing; per parent decision-log row 19; sibling shape: TKT-207f:15)_, [TKT-207e](TKT-207e-web-client.md), [TKT-207f](TKT-207f-temporal-infrastructure.md)

## Goal

A 1-1 live session connects end to end on a real venue: ~~Temporal creates a room~~ _(superseded 2026-10-16, decision-log row 6: the room is created by first-join create-or-get on the socket.io signaling layer — [TKT-207c](TKT-207c-signal-socketio.md) AC7 per [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D1)_, the signal runtime brings up a mediasoup Worker/Router, a browser joins via socket.io with a single-use ticket, WebRtcTransports negotiate over ICE (direct or relayed by coturn), the client encrypts frames with Insertable Streams, media flows both ways, and teardown destroys the room and revokes the TURN credential. ~~The multi-pod adapter mesh is proven with a two-pod signaling test.~~ _(Withdrawn 2026-10-07, decision-log row 2 — struck here 2026-10-16 for traceability.)_

_Corrected 2026-10-07 (decision-log row 2):_ the room is created by **this ticket's e2e harness calling `CreateRoom`/`DestroyRoom` over the `Rtc` gRPC contract**, not by Temporal — no `LiveSessionWorkflow` exists and it is a follow-up outside TKT-207 ([parent decision-log row 10](TKT-207-live-session-connect.md#decision-log-reasoning-required)). The **multi-pod adapter mesh and reconnect-to-a-different-pod sentences no longer apply**: they are prod-hardening H1-class and withdrawn (parent row 11). The venue is the single-replica dev cluster.

_Superseded 2026-10-16 (decision-log row 6):_ the `Rtc` gRPC contract named above is removed from the MVP ([ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D3; [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md) closed 2026-10-14, parent decision-log row 19). No `CreateRoom`/`DestroyRoom` harness exists: the room is created by first-join create-or-get and destroyed by last-leave on the socket.io signaling layer ([TKT-207c](TKT-207c-signal-socketio.md) AC7–AC8), the mint contract lives in TKT-207c AC11, and this ticket observes the live loop only. The `LiveSessionWorkflow` follow-up stands, with its re-entry trigger in ADR-022a Deferred row 6.

## Background / context

ADR-022's acceptance criteria require a working loop (`ADR-022:322-328`). TKT-207 Phase G owns the loop close. This ticket is the integration proof that all slices work together. ~~It depends on all other TKT-207x children closing first.~~ _(Superseded 2026-10-16, decision-log row 6: gates on TKT-207b, TKT-207c, TKT-207e and TKT-207f `done` — TKT-207d is `closed` by ADR-022a D3 and TKT-207a is `done`.)_

_Added 2026-10-07:_ this ticket's `rtc-session` run is also the evidence for the parent's own end-to-end box ([TKT-207 AC50](TKT-207-live-session-connect.md#acceptance-criteria)): devops-qa produces the run here and pastes it into the parent's Verification; the parent DRI checks AC50 (TEMPLATE SUBTICKET EXECUTION rule 1).

~~**Rust QA constraint (cited from [TKT-207 decision-log row 5](TKT-207-live-session-connect.md#decision-log-reasoning-required), carried 2026-10-07):** any Rust harness code this ticket adds to the signal crate is gated by `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings` and `cargo fmt -p signal -- --check` — not the Go gate written in `AGENTS.md`. Coverage is recorded **`verify`-not-run** unless a coverage tool is installed (`cargo-llvm-cov` and `cargo-tarpaulin` were absent as of 2026-10-03); installing one is a license-first adoption decision. The doc-integrity gate (`node scripts/gate-doc-integrity.mjs`, devops-qa) stays the final gate.~~ _(Superseded 2026-10-16, decision-log row 6: this ticket adds no Rust harness code — the loop driver is Playwright/TS, so a cargo gate here would bar code owned by another lane.)_

**Playwright/TS QA constraint (2026-10-16, decision-log row 6):** any driver spec this ticket adds under `apps/web-e2e/src/` is gated by `npx nx run @csprng/web-e2e:e2e` (project `@csprng/web-e2e`, target `e2e` inferred by `@nx/playwright/plugin`, `nx.json:51`), `npx nx run @csprng/web-e2e:lint` (inferred by `@nx/eslint/plugin`, `nx.json:45`) and `npx tsc --noEmit -p apps/web-e2e/tsconfig.json` — not the Go gate and not the signal crate's cargo gate. The doc-integrity gate (`node scripts/gate-doc-integrity.mjs`, devops-qa) stays the final gate.

## Prerequisites + STOP LINE (carried from [TKT-207 Prerequisites](TKT-207-live-session-connect.md#prerequisites), 2026-10-07)

- **Venue:** the repo's dev cluster (k3d/Docker Compose via `setup-local` + Tilt) with a reachable single-replica signal pod, the coturn Service and signaling cookie affinity from [TKT-207f](TKT-207f-temporal-infrastructure.md).
- **How to reach it:** `bash scripts/setup-local.sh` then `tilt up`; probe `curl -k https://signal.dev.csprng.example/healthz` and `curl -k https://signal.dev.csprng.example/readyz` — only on the user's explicit instruction to run services (`docs/house-rules.md` hard rule 5).
- **Who provisions it:** devops-deploy (manifests in TKT-207f).
- **STOP LINE:** if the venue is unreachable, run every hermetic test, record the AC as **not-run** with the exact missing path/port/credential, and **stop** — never improvise access, never point a test at a shared venue, never mark the box. A loop that closes on "the cluster was down" has closed on nothing.

## Scope

- In scope:
  - End-to-end 1-1 session on a live venue (signal pod, coturn, ingress with affinity).
  - Media flows both ways; SFU-observed payload is ciphertext.
  - Teardown leaves no room, no Router, no TURN credential.
  - ~~_Added 2026-10-07:_ an e2e harness that calls `CreateRoom`/`DestroyRoom` over the `Rtc` gRPC contract in place of the absent Temporal caller.~~ _(Superseded 2026-10-16, decision-log row 6: no `Rtc` harness — [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D3.)_
  - _Added 2026-10-16 (decision-log row 6):_ a Playwright loop driver that joins two peers (first join create-or-gets the room), observes media both ways, and leaves both peers (last leave tears the room down) — driven entirely against the [TKT-207c](TKT-207c-signal-socketio.md) signaling plane.
  - _Added 2026-10-07 (decision-log row 5; mint provenance corrected 2026-10-16, decision-log row 6):_ live proof that the venue coturn accepts a credential minted ~~by `CreateRoom`~~ by the signaling layer at room join ([TKT-207c](TKT-207c-signal-socketio.md) AC11 per [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D2 — the hermetic mint contract; this ticket observes its live acceptance): a **relay-only** 1-1 session (`iceTransportPolicy: "relay"`). This moved here from [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md) AC6, whose bar is now hermetic, because this is the first venue that has a coturn.
  - _Withdrawn 2026-10-07 (kept struck for traceability):_ ~~Multi-pod adapter mesh: two signal pods, cross-node signaling proven.~~ ~~Reconnect behavior: pod reschedule, client reconnects, re-negotiates.~~
- Out of scope:
  - Individual slice implementation (TKT-207b–TKT-207f).
  - Production hardening H1–H12. _2026-10-07: now explicitly including the multi-pod adapter mesh and reconnect-to-a-different-pod ([TKT-207 Handoffs](TKT-207-live-session-connect.md#handoffs-named-with-owners--never-inside-an-ac-box))._
  - Large-group rooms.
  - _Added 2026-10-07:_ Temporal `LiveSessionWorkflow` (parent follow-up, backend-dev).

## Implementation details

_The details this ticket commits to (user directive 2026-10-15 — written so the implementer never invents a contract decision). Added 2026-10-16, decision-log row 6._

**Loop driver shape.** Two Playwright browser contexts (chromium project) drive the TKT-207e web client against the live venue's signaling ingress (cookie affinity from TKT-207f). Peer A joins first — first-join create-or-gets the room and its mediasoup Router (TKT-207c AC7) and returns `router_id` plus the TURN credential minted at join (TKT-207c AC9); peer B joins the same room and receives the same `router_id`. Both peers run the TKT-207e Device/Transport lifecycle (`mediasoup-client =3.21.0`, `socket.io-client =4.8.3`) with Insertable Streams E2EE on ephemeral per-session keys. Join tickets are single-use, short-TTL, `(tenant, room, peer)`-bound Core tickets in `auth` (never a URL) per TKT-207c AC2 — ticket issuance is Core's work, not this ticket's; the driver consumes tickets the venue issues. The specs live at `apps/web-e2e/src/rtc-session.spec.ts` (`--grep=rtc-session`, AC1/AC2) and `apps/web-e2e/src/rtc-session-relay.spec.ts` (`--grep=rtc-session-relay`, AC5) under `testDir: './src'` (`apps/web-e2e/playwright.config.mts:25`); neither exists at HEAD (`apps/web-e2e/src` holds 4 specs, zero `rtc` matches, measured 2026-10-16) — creating them is the implementer's work.

**Per-AC observables (each mapped to the 207c bar that proves it hermetically; this ticket observes the same property live).**

- AC1 maps to TKT-207c AC7 (second join returns the same `router_id`), AC17 (transports with ICE/DTLS params), AC19 (produce/consume authorized) and TKT-207e AC2/AC4 (E2EE applied, SFU sees ciphertext). Markers: `RTC_SESSION_TWO_PEERS_ONE_ROUTER`, `RTC_SESSION_RTP_COUNTERS_NONZERO_BOTH_PEERS`.
- AC2 maps to TKT-207c AC8 (room destroyed on last leave), AC12 (teardown revocation, not map deletion) and AC20 (transports disposed on leave). Markers: `RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER`, `RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN`, `RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER`.
- AC5 maps to TKT-207c AC9 (credential minted on join), AC10 (expiry arithmetic), AC11 (recorded algorithm) and TKT-207f AC2/AC8 (venue coturn at the recorded digest). Relay is forced with `iceTransportPolicy: "relay"`. Markers: `RTC_RELAY_PAIR_TYPE_RELAY_BOTH_PEERS`, `RTC_RELAY_RTP_COUNTERS_NONZERO_BOTH_PEERS`.

**Teardown proof (AC2).** After both peers leave, the driver re-joins with fresh tickets and asserts three things: the new join returns a *different* `router_id` (the old room and Router were destroyed); the new join's TURN credential differs from the pre-teardown one (a fresh mint for the new room — the dead room mints nothing further); and media re-converges on the new Router with no stale transport or producer state from the dead room (no orphaned Worker holds the old path open). Deliberately no server-introspection bar: the only metrics surface is a Prometheus stub (`apps/signal/src/controllers/health.rs:31`) and no admin endpoint exposes worker state, so teardown is proven behaviorally through re-join convergence — inventing an introspection endpoint here would be new contract, which belongs to TKT-207c, not this ticket.

**Relay observation (AC5).** Both peers set `iceTransportPolicy: "relay"`; the spec reads each peer's selected ICE candidate pair and asserts type `relay`, then asserts non-zero inbound and outbound RTP counters on both. A direct ICE path cannot satisfy the pair-type marker, so coturn acceptance of the signaling-minted credential is a mechanical observation needing no pod exec (see decision-log row 5).

**Boundaries (which half is whose).** This ticket owns the two spec files and their marker assertions only. TKT-207c owns the signaling contract (join/leave/`clientmessage` shapes, create-or-get, mint/revoke semantics); TKT-207e owns the client (Device/Transport/E2EE); TKT-207f owns the venue manifests (coturn image plus digest, affinity); TKT-207b owns the SFU primitives (Worker pool, room-to-router map, transport registry). No new protocol, event, or endpoint is invented here.

**Parent-AC50 evidence handoff.** devops-qa runs the AC1 bar on the live venue and pastes the full output into the parent's Verification; the parent DRI (backend-lead) checks parent AC50 against that paste (TEMPLATE SUBTICKET EXECUTION rule 1). An unreachable venue is recorded not-run with the exact missing path/port/credential per the STOP LINE — never improvised, never marked.

## Plan

1. Confirm the dev venue is reachable (STOP LINE above; user instruction required to run services).
2. ~~Write the `Rtc` e2e harness (`CreateRoom` before the session, `DestroyRoom` after).~~ _(Superseded 2026-10-16, decision-log row 6: no `Rtc` harness — [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D3.)_ Write the Playwright loop driver: join two peers against the TKT-207c signaling plane (first join create-or-gets the room), observe media both ways, leave both peers (last leave tears the room down).
3. Run a 1-1 end-to-end session; verify media flows both ways.
4. Verify SFU-observed payload is ciphertext.
5. Verify teardown leaves nothing behind.
6. ~~Run a two-pod signaling test; verify cross-node adapter mesh.~~ ~~Simulate pod reschedule; verify client reconnect + re-negotiate.~~ _(Withdrawn 2026-10-07.)_
7. QA gate: e2e suite green on the live venue; web-e2e lint/typecheck green for any driver code; doc-integrity gate last. _(Re-pointed 2026-10-16, decision-log row 6: no Rust harness code exists on this ticket.)_
8. Lead close-out; append the final handoff line to the [parent Handoff log](TKT-207-live-session-connect.md) pointing at parent AC50 and the DRI verdict, in the same commit as the last checked box.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207g child of TKT-207 | User directive 2026-10-07. Integration is the proof that all slices work together; it has its own e2e test suite and venue requirements. | Keeping integration inside TKT-207 Phase G (rejected: not independently landable; depends on all other children). |
| 2026-10-07 | **AC3 (multi-pod adapter mesh) and AC4 (reconnect to a different pod) withdrawn; the room is created by an `Rtc` e2e harness instead of Temporal; retitled.** | AC3/AC4 contradict the parent Out-of-scope (cross-pod piping, ADR-022:207,344; prod hardening H1–H12) and Risk R5 (failover not proven at MVP, H1-class); the MVP venue is single-replica (`signal.yaml` `replicas: 1`), so a two-pod or different-pod proof has no venue and would either stall this ticket forever or invite a fabricated pass (parent row 11). Temporal cannot create the room because no `LiveSessionWorkflow` exists (parent row 10); the harness exercises the same contract the future workflow will call, so the loop is still the real RTC plane end to end. | (a) Keep AC3/AC4 and widen scope. Rejected: turns an MVP connect proof into production HA. (b) Build a stub workflow so the Goal can say Temporal. Rejected: throwaway code that pre-empts the G lane's saga design. |
| 2026-10-07 | **e2e commands corrected to `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --grep=rtc-session`; STOP LINE restored on AC1 and extended to AC2.** | `apps/web-e2e` is a Playwright project (`playwright.config.mts`) whose inferred target is `e2e` (`@nx/playwright/plugin` in `nx.json`) and whose project name is `@csprng/web-e2e` (`apps/web-e2e/package.json:2`); `web-e2e:test --testPathPattern` is a Jest-style flag on a target that does not exist. The parent's old AC41 carried the STOP LINE; the decomposition dropped it. | Leave as cut. Rejected: unrunnable command, and a live AC without the STOP LINE. |
| 2026-10-07 | **Ownership filled; Rust QA constraint cited for any harness code.** | Parent rows 5 and 14; parent Plan step 7 names devops-qa as the live-loop runner. | None material. |
| 2026-10-07 | **New AC5: a relay-only `rtc-session-relay` run proves the live coturn accepts a `CreateRoom`-minted credential.** It takes over the live half of TKT-207d AC6, whose bar is now hermetic. | Security found that TKT-207a's throwaway proof container is not a venue for TKT-207d, and that live coturn first exists once TKT-207f deploys it (parent row 18, TKT-207d row 7). This ticket runs on that venue. AC1 alone does not prove TURN, because a direct ICE path can carry media without any relay. Forcing `iceTransportPolicy: "relay"` and asserting the selected pair type is `relay` makes coturn acceptance a mechanical observation, and needs no `kubectl exec` or a client binary inside the pod. The algorithm and quota status are not asserted here: they are TKT-207a's recorded values (HMAC per its `TURN-LIFECYCLE(username)` row; STUN 486 for over-quota). | (a) `turnutils_uclient` via `kubectl exec` into the coturn pod. Rejected: depends on image contents (`verify` in TKT-207a) and cluster exec rights, and proves the CLI rather than the browser path. (b) Keep the live check in TKT-207d. Rejected: circular start order with TKT-207f. |
| 2026-10-16 | **Pre-flight pass-1 re-cut: 207d struck from Depends; `Rtc`/Temporal staleness superseded; `RoomStatus` bar replaced with signaling-plane teardown observables; Rust QA re-pointed to the Playwright/TS gate; `## Implementation details` added.** | Pass-1 double HOLD (backend-qa BARS plus architect SCOPE): AC1 barred a nonexistent `rtc-session` spec; AC2 barred the removed `RoomStatus` RPC (a frozen `rtc.proto` artifact, never a served endpoint — ADR-022a D3); AC5 barred a nonexistent relay spec and attributed the mint to `CreateRoom`; nine `Rtc`/Temporal lines contradicted ADR-022a D3; Depends named closed 207d (parent row 19 drops it from wave 5); the lifecycle named a backend-dev `Rtc` harness that cannot exist; the Rust QA constraint gated in-crate harness code this ticket cannot add; and no `## Implementation details` fixed the driver shape. The re-cut supersedes the `CreateRoom`/`DestroyRoom`-harness half of the 2026-10-07 row-2 decision — with the contract removed there is nothing to stand in for — and keeps every stale line struck with a dated note, never silently rewritten, per this ticket's own AC3/AC4 precedent. The `LiveSessionWorkflow` follow-up stands, re-entering via ADR-022a Deferred row 6. | (a) Leave the bars naming specs that do not exist and an RPC that is not served. Rejected: pre-flight requires mechanically checkable bars — a bar that cannot execute is not a bar. (b) Delete the stale lines instead of striking them. Rejected: append-only traceability — rows, notes and citations reference them. (c) Add a server-introspection teardown bar. Rejected: the only metrics surface is a Prometheus stub and no admin endpoint exposes worker state, so teardown is proven behaviorally through re-join convergence. |
| 2026-10-16 | **Loop-driver architecture (implementer, frontend-dev): two specs over `src/rtc-driver/` (`protocol.ts` markers/shapes, `peer-driver.ts` page peer, `loop-harness.ts` env/bundle/contexts), real 207e lifecycle via a 207c `clientmessage` adapter, subtle-AES E2EE on the 207e layout, harness-mediated keys, tsconfig gains `types:["node"]` + 9-file closure + widened root (additive only).** | The driver must run the real 207e client in Chromium (ticket mandate); 207e emits `transport-connect` but 207c serves `clientmessage`, so the adapter translates with no invented event. E2EE uses `crypto.subtle` because the WASM web build output is gitignored and sync AES-GCM does not exist in WebCrypto — layout code stays 207e's own. The app→app import carries a justified file-level boundary disable (207e ships as app sources; moving it is closed-ticket surgery elsewhere). Connection/ticket failures skip NOT-RUN; assertion failures fail — green-or-loud, never vacuous. **Workspace tension (unresolved, escalated):** the import edge makes `nx sync:check` demand a reference to `apps/web/tsconfig.json`, but web sets `noEmit` (TS6310) — sync output and tsc green are mutually exclusive pending a supervisor/architect ruling. | (a) Duplicate 207e logic into e2e. Rejected: contract drift with no enforcement. (b) Move 207e to a lib. Rejected: closed-ticket surgery, another lane's scope. (c) Add the demanded project reference. Rejected: TS6310 breaks the tsc gate. (d) `nx sync` to force resolution. Rejected: writes the TS6310-breaking reference. |
| 2026-10-16 | **AC1 + AC5 bars gain `--skipSync` after `--skip-nx-cache`; sync-vs-`noEmit` tension closed as accepted-standing (backend-qa RE-REVIEW ACCEPT).** | `nx sync:check` demands a `references` edge to `apps/web/tsconfig.json`, but web sets `noEmit` so TS6310 forbids that edge; the workspace `typecheck` is `tsc --build`, so sync output and tsc-green are mutually exclusive on this edge. The `implicitDependencies` edge stays as true and load-bearing (the driver imports the real 207e sources). `nx sync:check` stays red on this edge by design — accepted-standing, not a gate failure — and no future lane is to "fix" it. AC2 inherits via "the same e2e run" so no text change there. Authority: backend-qa RE-REVIEW ACCEPT consumed as given; no new pre-flight needed. | (a) `nx sync` or a hand-written reference. Rejected: writes the TS6310-breaking reference and breaks the tsc gate. (b) Composite web. Rejected: closed-ticket surgery on another lane's scope. (c) Edge deletion (duplicate 207e logic or drop the import). Rejected: contract drift with no enforcement. (d) `disabledTaskSyncGenerators`. Rejected: global workspace mutation for a single-ticket edge. (e) Leaving the bar. Rejected: the bar aborts pre-task, so it is not mechanically checkable. |

## Acceptance criteria

- [ ] **AC1** — 1-1 session connects on a live venue; media flows both ways. Pass bar: the spec `apps/web-e2e/src/rtc-session.spec.ts` exists (created by the implementer — zero `rtc` matches under `apps/web-e2e/src/` at HEAD, measured 2026-10-16) and `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --skipSync --grep=rtc-session` exits 0 with its output showing the exact lines `RTC_SESSION_TWO_PEERS_ONE_ROUTER` (two peers joined against one `router_id`, asserted in-test) and `RTC_SESSION_RTP_COUNTERS_NONZERO_BOTH_PEERS` (inbound and outbound RTP counters non-zero on both peers, asserted in-test). **Per the STOP LINE**, an unreachable venue is recorded not-run with the exact missing path and this box stays unchecked. _(Command corrected 2026-10-07, decision-log row 3; spec path plus markers fixed 2026-10-16, decision-log row 6.)_
- [ ] **AC2** — Teardown leaves nothing behind. Pass bar: the same e2e run exits 0 with its output showing the exact lines `RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER` (a fresh join after both peers leave create-or-gets a *different* `router_id` — the old room and Router were destroyed, asserted in-test), `RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN` (the re-join's TURN credential is a fresh mint for the new room — the dead room mints nothing further, asserted in-test) and `RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER` (media re-converges on the new Router with no stale transport or producer state from the dead room, asserted in-test). **Per the STOP LINE**, as AC1. _(Re-cut 2026-10-16, decision-log row 6: the `RoomStatus` RPC bar is removed — that RPC exists only as a frozen `rtc.proto` artifact, never as a served endpoint ([ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D3). Teardown is observed through the signaling plane's own create-or-get and teardown behavior — [TKT-207c](TKT-207c-signal-socketio.md) AC7–AC8/AC12.)_
- [ ] **AC5** — On the live venue, coturn accepts a TURN credential minted by the signaling layer at room join ([TKT-207c](TKT-207c-signal-socketio.md) AC9/AC11 is the hermetic mint contract — this bar observes its live acceptance), so a relay-only session carries media. Pass bar: the spec `apps/web-e2e/src/rtc-session-relay.spec.ts` exists (created by the implementer — zero `rtc` matches under `apps/web-e2e/src/` at HEAD, measured 2026-10-16) and `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --skipSync --grep=rtc-session-relay` exits 0, with its output showing the exact lines `RTC_RELAY_PAIR_TYPE_RELAY_BOTH_PEERS` (selected ICE candidate pair of type `relay` on both peers with `iceTransportPolicy: "relay"`, asserted in-test) and `RTC_RELAY_RTP_COUNTERS_NONZERO_BOTH_PEERS` (non-zero inbound and outbound RTP counters on both peers, asserted in-test). **Per the STOP LINE**, an unreachable venue is recorded not-run with the exact missing path and this box stays unchecked. _(Added 2026-10-07, decision-log row 5; mint provenance corrected 2026-10-16, decision-log row 6.)_
- **AC3 (withdrawn 2026-10-07, decision-log row 2 — not a box)** — ~~Multi-pod adapter mesh: two signal pods, cross-node signaling proven. Pass bar: `cargo test -p signal --test rtc_adapter_mesh -- --nocapture` exits 0 and its output shows a socket on pod A receiving a broadcast from pod B via the adapter.~~ Now: prod-hardening follow-up (H1).
- **AC4 (withdrawn 2026-10-07 — not a box)** — ~~Reconnect behavior: pod reschedule, client reconnects, re-negotiates. Pass bar: `npx nx run web-e2e:test --testPathPattern='rtc-reconnect' --skip-nx-cache` exits 0 and its output shows the client reconnecting to a different pod and re-negotiating media.~~ Now: prod-hardening follow-up (H1/H12).

## Verification

_Implementer (frontend-dev) authoring verification, 2026-10-16 — static
gates only. No venue exists from this lane (STOP LINE): every live box
below stays unticked and every live run is recorded NOT-RUN._

**Slice:** `apps/web-e2e/src/rtc-session.spec.ts` (AC1/AC2),
`apps/web-e2e/src/rtc-session-relay.spec.ts` (AC5),
`apps/web-e2e/src/rtc-driver/{protocol,peer-driver,loop-harness}.ts`,
`apps/web-e2e/tsconfig.json` (types node + 207e closure include +
rootDir — additive only, see decision-log row 7).

**Static gates (all without venue, browsers, or services):**
- `npx tsc --noEmit -p apps/web-e2e/tsconfig.json` — zero errors in this
  slice. One foreign pre-existing error remains in
  `apps/web-e2e/src/auth/login.spec.ts:341` (TS2367, untouched — owner
  lane's scope, not fixed here).
- `npx nx run @csprng/web-e2e:lint --skip-nx-cache` — exit 0, 0 errors
  (109 warnings, all repo-norm Playwright patterns shared with sibling
  specs; conditional `test.skip` is STOP-LINE-mandated, not sloppiness).
- Enumeration: both spec files load side-effect-free and list 3 tests
  (`AC1`, `AC2`, `AC5`) across chromium/firefox/webkit projects
  (non-chromium self-skips at runtime). The nx-wrapped `--list` is
  currently blocked BEFORE task start by the workspace sync gate (see
  row 7); enumeration was proven with an uncommitted temp config
  (identical testDir/projects, no `@nx` preset, no webServer — starts
  nothing): `Total: 9 tests in 2 files`.
- Markers are `console.log` prints in-spec AFTER the matching `expect`
  (assert-then-print — never vacuous); all seven ticket markers present
  verbatim.

**Live runs NOT-RUN (AC1/AC2/AC5):** no user authorization to run
services exists (house-rule 5), the single-replica venue is not reachable
from here, and no Core ticket issuance path is wired. Missing pieces,
exactly: (1) venue reachable at `RTC_SIGNAL_URL` (207f ingress with
cookie affinity + signaling `Origin` allowlisting the e2e origin);
(2) venue coturn URLs in `RTC_TURN_URLS` (207f manifests);
(3) six Core-issued single-use `(tenant, room, peer)`-bound JWTs —
`RTC_TICKET_A/B` (room R, first join), `RTC_TICKET_A2/B2` (room R,
re-join, fresh `jti`s), `RTC_RELAY_TICKET_A/B` (relay room);
(4) Playwright chromium executable on the runner
(`npx playwright install chromium`); (5) workspace sync resolution per
row 7 (the AC bar command aborts on it). The specs encode all five as
`test.skip` NOT-RUN reasons (connection/ticket failures skip; assertion
failures fail) — the venue run can only go green-or-loud, never
vacuous. Boxes stay unticked; close-out owned downstream (devops-qa run,
backend-qa, backend-lead close).

**Venue-run risks for the runner:** (a) the driver bundle builds at run
time with the adopted webpack+babel toolchain (content-hash cached in
tmpdir) — unproven locally (build-tool execution needs user
instruction); a bundle failure fails loudly, never silently;
(b) server consumers have no resume path in 207c — media convergence
assumes unpaused-by-default consumers (verified in 207b
`authorize_consume`: default `ConsumerOptions`); a stall fails closed
with paused/muted/transport-state diagnostics; (c) dev-cluster TLS
needs the harness `--ignore-certificate-errors` (dev-venue only).

## Audit (QA result + close-out)

| Date | Owner | Gate / verdict | Evidence / refs |
| ---- | ----- | -------------- | --------------- |
| 2026-10-16 | backend-lead | Promotion verdict: Status draft-to-open on pre-flight pass-2 double ACCEPT (bars lane: promotion-ready ACCEPT; scope lane: details grade A− ≥ B− floor ACCEPT). Dispatch still gated on live venue + user service-run authorization per STOP LINE / house-rule 5 — not this ticket's defect. | Re-cut `cbaee59f` (`docs(tickets): re-cut TKT-207g loop-close for ADR-022a pre-flight pass 1`, `Refs: TKT-207g`); pass 1 double HOLD → pass 2 double ACCEPT closes the loop (max 10). |

## Risks / open questions

- Venue must be reachable; if not, record not-run with the exact missing path and stop.
- Multi-pod failover is unproven at MVP; this ticket proves it. _Superseded 2026-10-07 (decision-log row 2): this ticket no longer proves it; failover stays unproven at MVP and is H1-class (parent Risk R5)._
- The first multi-pod incident will likely be a signaling/media interaction bug (TKT-170 risk note).
