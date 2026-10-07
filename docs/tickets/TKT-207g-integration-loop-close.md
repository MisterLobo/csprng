# Ticket: Integration — end-to-end 1-1 loop close on a live single-replica venue

<!-- Retitled 2026-10-07 (decision-log row 2). Original title: "Integration — end-to-end signaling, multi-pod adapter, loop close". The index title cell is a project-manager handoff. -->

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: unnamed agent (`aff8e427`, its session section names no agent); author/cutter: backend-lead (2026-10-07 reconciliation); implementer: backend-dev (pending — `Rtc` e2e harness); implementer: frontend-dev (pending — `rtc-session` Playwright spec); testing: devops-qa (pending — runs the loop on the live venue, per parent Plan step 7); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207b](TKT-207b-signal-sfu-core.md), [TKT-207c](TKT-207c-signal-socketio.md), [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md), [TKT-207e](TKT-207e-web-client.md), [TKT-207f](TKT-207f-temporal-infrastructure.md)

## Goal

A 1-1 live session connects end to end on a real venue: Temporal creates a room, the signal runtime brings up a mediasoup Worker/Router, a browser joins via socket.io with a single-use ticket, WebRtcTransports negotiate over ICE (direct or relayed by coturn), the client encrypts frames with Insertable Streams, media flows both ways, and teardown destroys the room and revokes the TURN credential. The multi-pod adapter mesh is proven with a two-pod signaling test.

_Corrected 2026-10-07 (decision-log row 2):_ the room is created by **this ticket's e2e harness calling `CreateRoom`/`DestroyRoom` over the `Rtc` gRPC contract**, not by Temporal — no `LiveSessionWorkflow` exists and it is a follow-up outside TKT-207 ([parent decision-log row 10](TKT-207-live-session-connect.md#decision-log-reasoning-required)). The **multi-pod adapter mesh and reconnect-to-a-different-pod sentences no longer apply**: they are prod-hardening H1-class and withdrawn (parent row 11). The venue is the single-replica dev cluster.

## Background / context

ADR-022's acceptance criteria require a working loop (`ADR-022:322-328`). TKT-207 Phase G owns the loop close. This ticket is the integration proof that all slices work together. It depends on all other TKT-207x children closing first.

_Added 2026-10-07:_ this ticket's `rtc-session` run is also the evidence for the parent's own end-to-end box ([TKT-207 AC50](TKT-207-live-session-connect.md#acceptance-criteria)): devops-qa produces the run here and pastes it into the parent's Verification; the parent DRI checks AC50 (TEMPLATE SUBTICKET EXECUTION rule 1).

**Rust QA constraint (cited from [TKT-207 decision-log row 5](TKT-207-live-session-connect.md#decision-log-reasoning-required), carried 2026-10-07):** any Rust harness code this ticket adds to the signal crate is gated by `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings` and `cargo fmt -p signal -- --check` — not the Go gate written in `AGENTS.md`. Coverage is recorded **`verify`-not-run** unless a coverage tool is installed (`cargo-llvm-cov` and `cargo-tarpaulin` were absent as of 2026-10-03); installing one is a license-first adoption decision. The doc-integrity gate (`node scripts/gate-doc-integrity.mjs`, devops-qa) stays the final gate.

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
  - _Added 2026-10-07:_ an e2e harness that calls `CreateRoom`/`DestroyRoom` over the `Rtc` gRPC contract in place of the absent Temporal caller.
  - _Added 2026-10-07 (decision-log row 5):_ live proof that the venue coturn accepts a credential minted by `CreateRoom`: a **relay-only** 1-1 session (`iceTransportPolicy: "relay"`). This moved here from [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md) AC6, whose bar is now hermetic, because this is the first venue that has a coturn.
  - _Withdrawn 2026-10-07 (kept struck for traceability):_ ~~Multi-pod adapter mesh: two signal pods, cross-node signaling proven.~~ ~~Reconnect behavior: pod reschedule, client reconnects, re-negotiates.~~
- Out of scope:
  - Individual slice implementation (TKT-207b–TKT-207f).
  - Production hardening H1–H12. _2026-10-07: now explicitly including the multi-pod adapter mesh and reconnect-to-a-different-pod ([TKT-207 Handoffs](TKT-207-live-session-connect.md#handoffs-named-with-owners--never-inside-an-ac-box))._
  - Large-group rooms.
  - _Added 2026-10-07:_ Temporal `LiveSessionWorkflow` (parent follow-up, backend-dev).

## Plan

1. Confirm the dev venue is reachable (STOP LINE above; user instruction required to run services).
2. Write the `Rtc` e2e harness (`CreateRoom` before the session, `DestroyRoom` after).
3. Run a 1-1 end-to-end session; verify media flows both ways.
4. Verify SFU-observed payload is ciphertext.
5. Verify teardown leaves nothing behind.
6. ~~Run a two-pod signaling test; verify cross-node adapter mesh.~~ ~~Simulate pod reschedule; verify client reconnect + re-negotiate.~~ _(Withdrawn 2026-10-07.)_
7. QA gate: e2e suite green on the live venue; Rust QA constraint for any harness code; doc-integrity gate last.
8. Lead close-out; append the final handoff line to the [parent Handoff log](TKT-207-live-session-connect.md) pointing at parent AC50 and the DRI verdict, in the same commit as the last checked box.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207g child of TKT-207 | User directive 2026-10-07. Integration is the proof that all slices work together; it has its own e2e test suite and venue requirements. | Keeping integration inside TKT-207 Phase G (rejected: not independently landable; depends on all other children). |
| 2026-10-07 | **AC3 (multi-pod adapter mesh) and AC4 (reconnect to a different pod) withdrawn; the room is created by an `Rtc` e2e harness instead of Temporal; retitled.** | AC3/AC4 contradict the parent Out-of-scope (cross-pod piping, ADR-022:207,344; prod hardening H1–H12) and Risk R5 (failover not proven at MVP, H1-class); the MVP venue is single-replica (`signal.yaml` `replicas: 1`), so a two-pod or different-pod proof has no venue and would either stall this ticket forever or invite a fabricated pass (parent row 11). Temporal cannot create the room because no `LiveSessionWorkflow` exists (parent row 10); the harness exercises the same contract the future workflow will call, so the loop is still the real RTC plane end to end. | (a) Keep AC3/AC4 and widen scope. Rejected: turns an MVP connect proof into production HA. (b) Build a stub workflow so the Goal can say Temporal. Rejected: throwaway code that pre-empts the G lane's saga design. |
| 2026-10-07 | **e2e commands corrected to `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --grep=rtc-session`; STOP LINE restored on AC1 and extended to AC2.** | `apps/web-e2e` is a Playwright project (`playwright.config.mts`) whose inferred target is `e2e` (`@nx/playwright/plugin` in `nx.json`) and whose project name is `@csprng/web-e2e` (`apps/web-e2e/package.json:2`); `web-e2e:test --testPathPattern` is a Jest-style flag on a target that does not exist. The parent's old AC41 carried the STOP LINE; the decomposition dropped it. | Leave as cut. Rejected: unrunnable command, and a live AC without the STOP LINE. |
| 2026-10-07 | **Ownership filled; Rust QA constraint cited for any harness code.** | Parent rows 5 and 14; parent Plan step 7 names devops-qa as the live-loop runner. | None material. |
| 2026-10-07 | **New AC5: a relay-only `rtc-session-relay` run proves the live coturn accepts a `CreateRoom`-minted credential.** It takes over the live half of TKT-207d AC6, whose bar is now hermetic. | Security found that TKT-207a's throwaway proof container is not a venue for TKT-207d, and that live coturn first exists once TKT-207f deploys it (parent row 18, TKT-207d row 7). This ticket runs on that venue. AC1 alone does not prove TURN, because a direct ICE path can carry media without any relay. Forcing `iceTransportPolicy: "relay"` and asserting the selected pair type is `relay` makes coturn acceptance a mechanical observation, and needs no `kubectl exec` or a client binary inside the pod. The algorithm and quota status are not asserted here: they are TKT-207a's recorded values (HMAC per its `TURN-LIFECYCLE(username)` row; STUN 486 for over-quota). | (a) `turnutils_uclient` via `kubectl exec` into the coturn pod. Rejected: depends on image contents (`verify` in TKT-207a) and cluster exec rights, and proves the CLI rather than the browser path. (b) Keep the live check in TKT-207d. Rejected: circular start order with TKT-207f. |

## Acceptance criteria

- [ ] **AC1** — 1-1 session connects on a live venue; media flows both ways. Pass bar: `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --grep=rtc-session` exits 0 and its output shows two peers connected to one `router_id` with inbound and outbound RTP counters non-zero on both. **Per the STOP LINE**, an unreachable venue is recorded not-run with the exact missing path and this box stays unchecked. _(Command corrected 2026-10-07, decision-log row 3.)_
- [ ] **AC2** — Teardown leaves nothing behind. Pass bar: the same e2e run exits 0 and its output shows zero rooms in `RoomStatus` for the destroyed room, the TURN credential rejected, and no orphaned `Worker`. **Per the STOP LINE**, as AC1.
- [ ] **AC5** — On the live venue, coturn accepts a TURN credential minted by `CreateRoom`, so a relay-only session carries media. Pass bar: `npx nx run @csprng/web-e2e:e2e --skip-nx-cache --grep=rtc-session-relay` exits 0, and its output shows the selected ICE candidate pair of type `relay` on both peers, with non-zero inbound and outbound RTP counters on both. **Per the STOP LINE**, an unreachable venue is recorded not-run with the exact missing path and this box stays unchecked. _(Added 2026-10-07, decision-log row 5.)_
- **AC3 (withdrawn 2026-10-07, decision-log row 2 — not a box)** — ~~Multi-pod adapter mesh: two signal pods, cross-node signaling proven. Pass bar: `cargo test -p signal --test rtc_adapter_mesh -- --nocapture` exits 0 and its output shows a socket on pod A receiving a broadcast from pod B via the adapter.~~ Now: prod-hardening follow-up (H1).
- **AC4 (withdrawn 2026-10-07 — not a box)** — ~~Reconnect behavior: pod reschedule, client reconnects, re-negotiates. Pass bar: `npx nx run web-e2e:test --testPathPattern='rtc-reconnect' --skip-nx-cache` exits 0 and its output shows the client reconnecting to a different pod and re-negotiating media.~~ Now: prod-hardening follow-up (H1/H12).

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- Venue must be reachable; if not, record not-run with the exact missing path and stop.
- Multi-pod failover is unproven at MVP; this ticket proves it. _Superseded 2026-10-07 (decision-log row 2): this ticket no longer proves it; failover stays unproven at MVP and is H1-class (parent Risk R5)._
- The first multi-pod incident will likely be a signaling/media interaction bug (TKT-170 risk note).
