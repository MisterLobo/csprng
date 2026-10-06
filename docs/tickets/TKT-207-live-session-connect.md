# Ticket: Live session connect — mediasoup SFU + socket.io signaling + coturn + client Insertable-Streams E2EE

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops, security
- **Status:** draft — **no RTC code is admitted yet.** ADR-022 is `accepted` (2026-09-25) so building is *authorized*, but ADR-022's own pre-code gates still block code admission (`ADR-022:322-328`). This ticket is now a **parent** with independently-landable children (TKT-207a–TKT-207g); the monolithic phase map is superseded by the subticket table below.
- **Responsible agent:** backend-lead (Rust — the implementation spine: SFU core, signaling, `Rtc` gRPC)
- **Co-owners:** devops-deploy (coturn manifest + digest, k8s topology, `G-SIGNAL-BASE-IMAGE` — `ADR-022:356-357`), devops-ci (the `buf` gate and the `rtc-interim-deny` job — `ADR-022:362`), security (interim-E2EE enforcement approval + `G-TURN-LIFECYCLE` revocation/rotation approval — `ADR-022:249-255,362`), research-lead (`G-RTC-LICENSE-ROWS` — `ADR-022:359`), backend-auth (`G-SIGNAL-AUTH-PROVENANCE` numeric bounds — `ADR-022:363`)
- **Created:** 2026-10-03
- **Depends:** **ADR-022 `accepted` 2026-09-25** (`docs/adr/ADR-022-webrtc-sfu-signaling.md:3`) — the sole authority this ticket builds against; TKT-171 (`docs/tickets/TKT-171-platform-doc-l1-reconciliation.md`, `draft`) — a **doc-dependency, not a blocker** (see Handoffs)
- **Governing ADR:** `docs/adr/ADR-022-webrtc-sfu-signaling.md` (D1 SFU · D2 signaling · D3 room=Router · D4 E2EE · D5 TURN · D6/D7 control plane + proto)
- **Architecture mirror:** `docs/architecture/webrtc-sfu.md` (§4.1 SFU, §4.2 signaling, §4.3 TURN, §4.4 client, §5 connection flow, §11 proto)
- **Roadmap basis:** `docs/architecture/roadmap-mvp-v1.md:120,192,245` (readiness wave + rebase `0617e75b`) — recorded "NO implementation ticket exists (cut needed)"; this ticket is that ticket
- **Linked sessions:** `docs/sessions/2026-10-03.md`

## Goal

A 1-1 live session **connects end to end and the loop closes**: Temporal creates a room over the `Rtc` gRPC service, the signal runtime brings up a mediasoup `Worker`/`Router`, a browser joins the socket.io signaling endpoint with a single-use ticket, `WebRtcTransport`s negotiate over ICE (direct, or relayed by coturn with per-session HMAC credentials), the client encrypts frames with Insertable Streams before SRTP so the SFU relays ciphertext and holds no L1 content key, media flows both ways, and teardown destroys the room and revokes the TURN credential. Every phase carries a runnable bar; nothing closes on a description of work done.

## Background / context

The RTC plane is **decided but unbuilt**. ADR-022 is `accepted` (2026-09-25) after `security: ACCEPT (unconditional)`, `research: ACCEPT`, and `architect: ABSTAIN on authored text; CONDITIONAL on cross-document drift` — that conditional was resolved by routing the drift to TKT-171 rather than holding a sound ADR (`ADR-022:18-25`). The ADR explicitly authorizes implementation on acceptance (`docs/architecture/roadmap-mvp-v1.md:223`), and the readiness wave confirmed the gap: no implementation ticket existed.

What exists today:

| Thing | State | Evidence |
| --- | --- | --- |
| ADR-022 (the decision) | `accepted` 2026-09-25 | `docs/adr/ADR-022-webrtc-sfu-signaling.md:3` |
| `rtc.proto` (`Rtc` service) | landed 2026-09-21 in `216d5e2b`, **before** the ADR authorized it — "landed-but-unreconciled" | `ADR-022:284`; `roadmap-mvp-v1.md:120` |
| `group.proto` missing import | **already repaired** — `944a5d0a` added `import "csprng/rtc/v1/rtc.proto";` at `proto/csprng/rtc/v1/group.proto:11`. `buf build` exits 0 (measured 2026-10-03). The roadmap row still describes it as a break (`roadmap-mvp-v1.md:120,192,245`) — that text is stale; correction is a named handoff, not an edit here. | `buf build` → exit 0 |
| `buf lint` (STANDARD) | **fails today** — exit **100**, 10 violations across `group.proto` + `rtc.proto` (`SERVICE_SUFFIX` on `Rtc`/`GroupRtc`; `RPC_REQUEST_RESPONSE_UNIQUE` and `RPC_REQUEST_STANDARD_NAME` on `RoomStatusRequest`/`Empty`) | measured 2026-10-03, `cd proto && buf lint` |
| `buf breaking` gate | green by hand — `cd proto && buf breaking --against '../.git#branch=main,subdir=proto'` exits 0; **but no CI job runs it** | measured 2026-10-03 |
| CI host | **does not exist in this repo** — no `.github/`, no `.gitlab-ci.yml`, no Jenkinsfile. `apps/signal`'s nx `build`/`lint`/`test` targets are all `nx:noop`. | `ls -a` → no `.github`; `apps/signal/project.json` |
| RTC source | **none** — no `apps/signal/src/rtc/`, no `apps/web/src/lib/rtc/`, no `testdata/rtc/` | `ls` probes 2026-10-03 |
| `rtc.proto` in the signal build | **not wired** — `apps/signal/build.rs:8-10` compiles only `signal.proto`, `opaque.proto`, `health.proto` (`:25-32`), with `rerun-if-changed` for those three only (`:35-37`) | `apps/signal/build.rs` |
| License registry | `MediaSoup server` and `coturn` rows exist and are cleared; `socketioxide`, `socketioxide-redis`, `socket.io-client`, `mediasoup-client`, `libopus`, `libvpx`, `OpenH264` rows are **missing** → `G-RTC-LICENSE-ROWS` open | `docs/architecture/license-policy.md:60,121` |

**Entry criteria — stated honestly:**

1. **Authorization: MET.** ADR-022 `accepted` 2026-09-25 (`ADR-022:3`); implementation may start on acceptance (`roadmap-mvp-v1.md:223`).
2. **Proto reconciled: NOT MET.** `rtc.proto` is landed-but-unreconciled against D7 (`ADR-022:284`); `buf lint` exits 100 today; `rtc.proto` is absent from `apps/signal/build.rs`. Phase A owns the repair. The `group.proto` **import** half is already done (`944a5d0a`) — the roadmap's description of it as an open break is stale.
3. **CI host: NOT MET, and this is the load-bearing unknown.** Both required jobs (`buf` gate, `rtc-interim-deny`) need a host that does not exist. Choosing the host is devops-ci's call, recorded as a handoff — this ticket does not invent a CI provider.
4. **TKT-171: open, `draft`, NOT a blocker.** It is doc-only (`crypto-layers.md`, `security.md`, `operations.md`, `tech-stacks.md`, `architecture.md`, `overview.md`, `roadmap-mvp-v1.md`, `webrtc-sfu.md:620`). Building against accepted ADR-022 does not depend on those mirrors catching up; a doc contradiction discovered mid-build is a handoff to `architect`, never a build stop.
5. **Pre-code gates: NOT MET.** `G-SIGNAL-BASE-IMAGE`, `G-RTC-LICENSE-ROWS`, `G-SIGNAL-AUTH-PROVENANCE`, `G-TURN-LIFECYCLE`, `G-INTERIM-RTC-ENFORCEMENT`, `G-COTURN-IMAGE` are all open (`ADR-022:355-363`). ADR-022:326 forbids "exact value at implementation" placeholders. Phase A/Phase F own clearing them.

## Scope

- In scope:
  - **Phase A — contracts & gates.** Re-validate `rtc.proto` against D7; reconcile `proto/buf.yaml` until `buf lint`/`build`/`breaking` are clean; wire `rtc.proto` into `apps/signal/build.rs`; land the `buf` CI gate; commit `testdata/rtc/interim-vectors.json` + `testdata/rtc/interim-env-allowlist.txt`; land the `rtc-interim-deny` CI job with its negative fixtures.
  - **Phase B — SFU core (Rust).** mediasoup `Worker` spawn with a bounded count, one `Router` per room, the **server-authoritative room→router map**, `WebRtcTransport` lifecycle with ephemeral DTLS certs, codec caps (Opus + VP8/H.264), and map-scoped authorization on every publish/consume (`webrtc-sfu.md` §4.1; ADR-022 D3).
  - **Phase C — signaling (socketioxide).** socket.io v5 endpoint on the signal runtime's axum stack; single-use join ticket in `auth` (never a URL); consumed-`jti` replay denial; fail-closed `Origin` allowlist; ack-based idempotent offer/answer; ICE trickle both directions; D2 logging discipline.
  - **Phase D — `Rtc` gRPC service (D6/D7).** `CreateRoom` / `DestroyRoom` / `RoomStatus` / `HealthCheck` registered on the existing tonic server beside `Signal` / `OpaqueAuth`; room state in Valkey with TTL = room lifetime + grace; `CreateRoom` returns `router_id` + the TURN tuple; `DestroyRoom` revokes the TURN credential, not just the map entry.
  - **Phase E — TURN + k8s (devops-deploy).** The five `G-TURN-LIFECYCLE` values recorded **before** any coturn manifest exists; exact `coturn/coturn:4.18.0-r0` + committed digest; HMAC TURN REST credentials minted from the room JWT `jti` + L3 platform key; `G-SIGNAL-BASE-IMAGE` Rust `≥1.94` bump; ingress cookie affinity; signal Deployment with parent/worker CPU + memory reservations.
  - **Phase F — client (web).** `apps/web/src/lib/rtc/` with `mediasoup-client =3.21.0` + `socket.io-client =4.8.3`; Device/Transport lifecycle; **Insertable Streams E2EE** with **ephemeral per-session keys only**; no production L1 key-module import reachable from RTC source.
  - **Phase G — loop close.** One 1-1 session connects on a real venue, media flows both ways, the SFU-observed payload is ciphertext, and teardown leaves no room, no Router, no TURN credential.
- Out of scope / non-goals:
  - **Recording** — server-side recording is forbidden by D4 (`ADR-022:335`); recording is deferred work (`ADR-022:371`). TKT-181/182/184/185/187 are the recording line.
  - **Rooms > 8 peers / multi-party** — out of MVP (`ADR-022:370`). Consequence: `group.proto` / `GroupRtc` stays **out of `apps/signal/build.rs` and out of the MVP service surface**; the 1-1 `Rtc` service is the whole control plane here.
  - **Prod hardening H1–H12** (`webrtc-sfu.md:430-446`) — replicas ≥2, HPA on `sfu_peers_connected`, PDB, resource limits, TURN quota, cert rotation, DTLS cert pinning, gRPC mTLS, OTel cardinality guard, liveness/readiness split, graceful shutdown. Not MVP blockers (`ADR-022:367`); they gate production traffic.
  - **SFrame (RFC 9605) migration** (`ADR-022:368`), **proto-framed signaling** (`ADR-022:369`), **cross-Router room migration in v1** (`ADR-022:337`), **cross-pod `pipeTransport` / multi-pod room piping** (`ADR-022:207,344`), **hosted TURN** (`ADR-022:338`).
  - **Production L1 key provenance** — out of MVP by construction; the interim-build rule is the whole of MVP (`ADR-022:232`).
  - **Choosing a CI provider** — a devops-ci decision recorded as a handoff; this ticket requires the two jobs to exist and be required, not which vendor runs them.
  - **Temporal `LiveSessionWorkflow` orchestration code** — Temporal already exists and is the caller; this ticket builds the executor it calls (`Rtc`).

## Phase map

House rule "one ticket = one lane, one close bar" is deliberately **not** applied to this ticket; see decision-log row 1. The phase map below is the substitute: each phase names one accountable lane and one close bar, and a phase that proves to need a second close bar is **split into a `TKT-207a/b/…` child** rather than grown.

| Phase | Lane (accountable) | Content | Close bar |
| --- | --- | --- | --- |
| **A** | backend-lead (contracts) + devops-ci (jobs) | proto reconciliation, `buf` gate, `rtc-interim-deny`, interim vectors + env allowlist | AC1–AC12 green |
| **B** | backend-lead (Rust) | `Worker` / `Router` / `WebRtcTransport` / room→router map | AC13–AC18 green |
| **C** | backend-lead (Rust) | socket.io endpoint, ticket auth, `Origin`, offer/answer, ICE | AC19–AC24 green |
| **D** | backend-lead (Rust) | `Rtc` gRPC service + room state + `DestroyRoom` revocation | AC25–AC28 green |
| **E** | devops-deploy | `G-TURN-LIFECYCLE` values, coturn manifest + digest, base image, affinity, topology | AC29–AC36 green |
| **F** | backend-lead (web client, with security review) | `apps/web/src/lib/rtc/` + Insertable Streams E2EE | AC37–AC40 green |
| **G** | backend-lead (loop close) + devops-qa | 1-1 end-to-end on a live venue | AC41–AC42 green |

Phase order constrains **start**, never close, except where ADR-022 itself gates: **A gates B–F** (`ADR-022:322-328` admits no RTC code before the named gates clear), and **B gates C** (a signaling handler needs a Router to talk to), and **D gates E's revocation proof** (nothing revokes without `DestroyRoom`).

## Subticket map (supersedes the phase map above — user directive 2026-10-07)

| Child | Scope | Depends | Status |
| ----- | ----- | ------- | ------ |
| [TKT-207a](TKT-207a-precode-gates.md) | Pre-code gates (license rows, interim enforcement, auth provenance, base image, coturn image, TURN lifecycle, isolation, Renovate waiver, OpenBao provenance) | — | draft |
| [TKT-207b](TKT-207b-signal-sfu-core.md) | SFU core (mediasoup Worker/Router/Transport, room→router map) | TKT-207a | draft |
| [TKT-207c](TKT-207c-signal-socketio.md) | socket.io signaling (socketioxide, ticket auth, offer/answer, ICE) | TKT-207a, TKT-207b | draft |
| [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md) | Rtc gRPC service + TURN integration (CreateRoom/DestroyRoom, coturn credentials) | TKT-207a, TKT-207b | draft |
| [TKT-207e](TKT-207e-web-client.md) | Web client (socket.io-client, mediasoup-client, Insertable Streams E2EE) | TKT-207a, TKT-207c, TKT-207d | draft |
| [TKT-207f](TKT-207f-temporal-infrastructure.md) | Temporal + Infrastructure (Rtc gRPC client, k8s, coturn, ingress affinity) | TKT-207a, TKT-207d | draft |
| [TKT-207g](TKT-207g-integration-loop-close.md) | Integration (end-to-end signaling, multi-pod adapter, loop close) | TKT-207b, TKT-207c, TKT-207d, TKT-207e, TKT-207f | draft |

## Prerequisites

Phases E and G need **live infra this ticket provisions**. Venue is asserted before use, never assumed.

- **Phase E/G venue:** the repo's dev cluster (k3d/Docker Compose via `setup-local` + Tilt — TKT-031/033/035) with a reachable signal pod, a coturn Service, and ingress with cookie affinity.
- **How to reach it:** `bash scripts/setup-local.sh` (repo dev-infra entrypoint) then `tilt up`; probe `curl -k https://signal.dev.csprng.example/healthz` and `curl -k https://signal.dev.csprng.example/readyz`.
- **Who provisions it:** devops-deploy (this ticket, Phase E).
- **STOP LINE:** if the venue is unreachable, run every hermetic test, record the phase as **not-run** with the exact missing path/port/credential, and **stop** — never improvise access, never point a test at a shared venue, never mark the box. A phase that closes on "the cluster was down" has closed on nothing.

## Handoffs (named, with owners — never inside an AC box)

- **CI host selection** (which provider runs `buf` + `rtc-interim-deny`; no CI config exists in this repo today) — owner **devops-ci**.
- **`G-RTC-LICENSE-ROWS`** — missing registry rows for `socketioxide`, `socketioxide-redis`, `socket.io-client`, `mediasoup-client`, `libopus`, `libvpx`, `OpenH264` — owner **research-lead** through the license flow (`ADR-022:359`). Blocks RTC code admission per `ADR-022:324`.
- **`G-SIGNAL-BASE-IMAGE`** — Dockerfile Rust `≥1.94` bump — owner **devops-deploy** (`ADR-022:356`). Phase E carries the box; the ADR names devops-deploy as the code owner.
- **`G-SIGNAL-AUTH-PROVENANCE`** — numeric JWKS max-age, revocation-propagation bound, unauthenticated-socket deadline — owner **backend-auth**, approved by **security** (`ADR-022:363`). Must be recorded **before** Phase C's auth code is admitted; the ticket records the values, backend-auth records the source.
- **TKT-171 mirror reconciliation** (`crypto-layers.md`, `security.md`, `operations.md`, `tech-stacks.md`, `architecture.md`, `overview.md`, `roadmap-mvp-v1.md`, `webrtc-sfu.md:620`) — owner **architect**. Doc-dependency; a contradiction found mid-build is routed here, not fixed here.
- **Stale roadmap rows** `roadmap-mvp-v1.md:120,192,245` (they describe the `group.proto:85` import break as open; `944a5d0a` repaired it and `buf build` exits 0) — owner **Supervisor/architect** (roadmap lane).
- **`group.proto` disposition** (`buf lint` STANDARD, and whether it enters any MVP build) — owner **architect** + backend-lead. This ticket does not decide it; AC2 does not tick until the reconciling lane records the decision and its reasoning here.
- **Prod hardening H1–H12** (`webrtc-sfu.md:430-446`) — owner **devops-deploy**; a follow-up ticket, not this one.

## Plan

1. **Phase A.** Re-validate `rtc.proto` against D7 field-by-field (opaque tenancy tuple, no PII, no credential field that would ride a URL); record the reconciliation in this ticket's decision log. Wire `rtc.proto` into `apps/signal/build.rs`. Reconcile `proto/buf.yaml` (the TKT-058 `ignore_only` precedent at `proto/buf.yaml:7-25` is the model) until `buf lint` exits 0 — **record the choice between `ignore_only` rows and a lint `ignore` path for `group.proto`, with reasoning** (see Risks Q1). Commit `testdata/rtc/interim-vectors.json` and `testdata/rtc/interim-env-allowlist.txt`. Land the two required CI jobs. security approves the interim enforcement before any RTC source exists.
2. **Phase B.** Add `mediasoup = "=0.27.0"` (re-verify the `0.28.x` line at implementation per `ADR-022:60`; a different pin must be recorded here with its evidence). `Worker` spawn behind a bounded count; `Router` per room; the room→router map as the only path to a Router handle; `WebRtcTransport` create/close with ephemeral DTLS certs; codec caps.
3. **Phase C.** Mount the socketioxide layer on the axum stack (`apps/signal/src/app.rs:48` `after_routes` is the seam). Ticket in `auth` only; consumed-`jti` cache; `Origin` fail-closed; ack-based idempotent handlers; ICE trickle. No JWT-in-query, ever (`ADR-022:333`).
4. **Phase D.** `tonic::include_proto!("csprng.rtc.v1")`; register `RtcServer` beside the existing services (`apps/signal/src/grpc.rs:105-118` `build_grpc_services` is the seam); Valkey room state with TTL; `DestroyRoom` performs the recorded TURN revocation.
5. **Phase E.** devops-deploy records the five `G-TURN-LIFECYCLE` values, then writes the manifest at the exact tag + digest, bumps the base image, sets affinity and reservations.
6. **Phase F.** `apps/web/src/lib/rtc/`; ephemeral per-session keys; Insertable Streams on send and receive; the interim allowlist governs every RTC-reachable import and env lookup.
7. **Phase G.** devops-qa runs the 1-1 loop on the live venue; backend-lead closes on the loop proof, not on N green parts.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                                                                                                                                                                    | Reasoning                                                                                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                                                                        |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-10-03 | **TKT-207** is a single phased ticket, not a parent with `TKT-207a/b/…` children — with a phase map carrying one accountable lane + one close bar per phase.                                                                                                                                                                                    | Explicit user directive of 2026-10-03: "cut the missing MVP live-session-connect implementation ticket … PHASED ACs". The unit of value here is one loop (a session connects and tears down), which cannot be split into independently-landable children without producing green parts that never connect. | (a) Split into `207a` SFU / `207b` signaling / `207c` TURN / `207d` client / `207e` loop — the AC STANDARD's default. Rejected: each child is unprovable alone (no SFU without a client, no client without a Router), so the decomposition rule's own rationale ("each independently landable and gateable") does not hold. (b) One ticket per ADR section with no phase map. Rejected: loses the sequencing. **Reopen trigger:** if any phase needs a second close bar or a second lane, split that phase into a child rather than growing the ticket. |
| 2026-10-03 | `group.proto` is **excluded from the MVP service surface** and from `apps/signal/build.rs`; the `Rtc` service is the whole control plane for this ticket.                                                                                                                                                                                                     | Multi-party rooms are out of MVP (`ADR-022:370`), and `group.proto` landed in the same pre-acceptance commit as `rtc.proto` (`216d5e2b`) and was never authorized by D7, which names `rtc.proto` alone (`ADR-022:282`). Wiring it in would put a `GroupRtc` service with no owner, no AC, and no consent flow on the signal runtime. | Wiring `GroupRtc` in "while we are here". Rejected: no AC would cover it, so it would be unowned code on a security-relevant surface, and group consent (TKT-184) is unresolved.              |
| 2026-10-03 | The **`group.proto:85` import break is already fixed**; the roadmap rows describing it as open are recorded stale, and the correction is a **handoff**, not an edit to another lane's file here.                                                                                                                    | `944a5d0a` added the import at `proto/csprng/rtc/v1/group.proto:11`, and `cd proto && buf build` exits 0 (measured 2026-10-03). ADR-022:284 and `roadmap-mvp-v1.md:120,192,245` both still describe the break. The substance is done; only the prose lags — exactly the TKT-171 pattern. | Editing `roadmap-mvp-v1.md` from this ticket. Rejected: the roadmap is the Supervisor's/architect's file, it was just rebased in `0617e75b`, and this ticket's owner-lanes do not include it. Filed as a handoff with both citations so the fix is one line for that lane. |
| 2026-10-03 | **`buf lint`'s reconciliation defaults to `ignore_only` rows for `rtc.proto`, and `group.proto` gets a recorded architect decision** (lint `ignore` path vs. fix) rather than a silent suppression.                                                                                                              | `buf lint` exits 100 today on 10 STANDARD violations. D7 pins the wire names `Rtc`, `RoomStatusRequest`, `Empty`, so `SERVICE_SUFFIX` and `RPC_REQUEST_STANDARD_NAME` **cannot** be satisfied without breaking the accepted contract — renaming is a breaking change to an accepted ADR, not a lint cleanup. `proto/buf.yaml:7-25` already carries the exact precedent (`ignore_only` per rule, with the reason in a comment). `group.proto`'s disposition is genuinely an architecture call, so this ticket names it rather than making it. | (a) Rename `Rtc` → `RtcService` etc. Rejected: breaks the accepted D7 contract and any existing client. (b) Suppress `group.proto` silently. Rejected: an unrecorded `ignore` is a hole in a gate whose whole purpose is fail-closed enforcement; ADR-022:234 forbids blanket allow/waiver switches. (c) Delete `group.proto`. Rejected: it is real multi-party design work that a future group ADR will need; deleting it destroys the record. |
| 2026-10-03 | **Rust lanes use `cargo build` / `cargo test` / `cargo clippy` / `cargo fmt`, not the Go QA gate**, and coverage is recorded `verify`-not-run unless a coverage tool is installed.                                                                                                                            | `AGENTS.md`'s QA gate is written for Go (`go test -coverprofile`, `go vet`, 60% on `internal/`). The signal runtime is Rust; there is no `internal/` package and no coverage tool in this image (`cargo-llvm-cov` and `cargo-tarpaulin` both absent as of 2026-10-03). Running Go commands against a Rust crate is not a bar, and asserting a coverage number with no tool to produce it is a fabricated AC. | (a) Force a coverage number with no tool. Rejected: an unproducible bar is worse than none. (b) Install a coverage tool inside this ticket. Rejected: a new dev tool is an adoption decision with a license check (`docs/architecture/license-policy.md`), not a ticket side-effect. Named below instead. |
| 2026-10-03 | The ratchet/KDF primitives behind the ephemeral client keys stay **open as detail**; this ticket fixes only the stance (ephemeral per-session keys, no production L1 provenance).                                                                                                                                  | The roadmap records the same position (`roadmap-mvp-v1.md:97`): "ratchet/KDF final primitives still open as detail, not stance". Fixing a primitive here would either invent a crypto design without security review or smuggle production provenance in through the interim rule's back door (`ADR-022:232`). | Picking AES-GCM-HKDF-ratchet now "to save a round trip". Rejected: it is a crypto-layers decision (`docs/architecture/crypto-layers.md`, ADR-001) owned by `security`, and TKT-181 already owns the recording-side ratchet primitives. |
| 2026-10-03 | **TKT-171 is named as a doc-dependency, never as an AC.**                                                                                                                                                                                                                     | AC STANDARD rule 3 forbids an AC satisfiable only by opening another ticket. TKT-171 is `draft`, doc-only, and about mirrors ADR-022 does not govern. Gating this build on it would deadlock a sound accepted ADR behind unrelated prose — the exact mistake ADR-022:20 already refused once. | An AC "docs reconciled (TKT-171 done)". Rejected: recursive dependency, and it would make a live-plane ticket hostage to a docs sweep. A contradiction found mid-build routes to `architect` as a handoff and does not stop the build. |

## Acceptance criteria

<!-- AC STANDARD applied per `docs/tickets/TEMPLATE.md:95-110`: (1) one checkable outcome each, no "and"; (2) every AC carries its own exact command + expected exit/output, runnable by any agent, no eyeballing; (3) no recursive ticket dependencies — TKT-171, the proto reconciliation disposition, the license rows, and the CI-host choice are named handoffs above, never boxes; (4) decomposed into phases with one accountable lane each. `rg` exit codes follow ripgrep convention: 0 = match found, 1 = no match, 2 = error. -->

### Phase A — contracts & pre-code gates (gates B–F; no RTC code is admitted before these)

- [ ] **AC1** — `buf build` is clean across the whole module, so every runtime's codegen can resolve every symbol (regression-pins the `group.proto` import repair). Pass bar: `cd proto && buf build` exits 0.
- [ ] **AC2** — `buf lint` exits 0 under STANDARD, and the reconciliation disposition is **recorded in this ticket's decision log before the box ticks** (the `ignore_only` default and the `group.proto` call, per decision-log row 4). Pass bar: `cd proto && buf lint` exits 0 — measured **exit 100 with 10 violations** on 2026-10-03 — and this ticket's decision log carries the disposition row.
- [ ] **AC3** — the breaking-change gate is green against `main`. Pass bar: `cd proto && buf breaking --against '../.git#branch=main,subdir=proto'` exits 0 (measured exit 0 on 2026-10-03).
- [ ] **AC4** — `rtc.proto` is compiled by the signal runtime's canonical build, not only by `buf`. Pass bar: `rg -F 'rtc/v1/rtc.proto' apps/signal/build.rs` exits 0 and `rg -F 'rerun-if-changed' apps/signal/build.rs | rg -F 'rtc'` exits 0; `git diff HEAD -- apps/signal/build.rs` shows `rtc.proto` added **and** `group.proto` absent.
- [ ] **AC5** — the `Rtc` tonic stubs exist and are registered on the signal runtime's gRPC server beside the existing services. Pass bar: `rg -F 'include_proto!("csprng.rtc.v1")' apps/signal/src` exits 0 and `rg -F 'RtcServer' apps/signal/src/grpc.rs` exits 0.
- [ ] **AC6** — the canonical interim vector file is committed, is the single source for both Rust and web fixtures, and contains no secret. Pass bar: `git ls-files --error-unmatch testdata/rtc/interim-vectors.json` exits 0; `python3 -m json.tool testdata/rtc/interim-vectors.json > /dev/null` exits 0; `rg -i 'BEGIN [A-Z ]*PRIVATE KEY' testdata/rtc/` exits 1 (no match).
- [ ] **AC7** — the exact-name environment allowlist is committed and contains no wildcard. Pass bar: `git ls-files --error-unmatch testdata/rtc/interim-env-allowlist.txt` exits 0 and `rg '[\*\?]' testdata/rtc/interim-env-allowlist.txt` exits 1 (no match).
- [ ] **AC8** — a repo-local, runnable interim-enforcement command exists so the gate is checkable without a CI host. Pass bar: `bash scripts/ci/rtc-interim-deny.sh` exits 0, and the same script exits non-zero when a forbidden fixture is present (demonstrate-by-revert, both results pasted into Verification).
- [ ] **AC9** — the four negative shapes fail closed, with equivalent Rust and web cases: grouped import, crate/package alias followed by `.l1`, renamed re-export, and package-root-then-`.l1`. Pass bar: `cargo test -p signal --test rtc_interim_deny -- --nocapture` exits 0 and its output names all eight cases (4 shapes × 2 languages), each showing the denial.
- [ ] **AC10** — an RTC-reachable import that cannot be resolved fails closed (no lexical prefix matching as the permitted surface). Pass bar: `cargo test -p signal --test rtc_interim_deny -- --nocapture` exits 0 and its output includes a case asserting an unresolvable import is denied; Verification pastes the same run against the lexical-prefix-only variant showing it wrongly passes.
- [ ] **AC11** — the positive RTC import allowlist is checked in, keyed to resolved identities, with no blanket allow/waiver switch. Pass bar: `git ls-files --error-unmatch testdata/rtc/interim-import-allowlist.txt` exits 0 and `rg -F 'allow-all' scripts/ci/rtc-interim-deny.sh` exits 1 (no match).
- [ ] **AC12** — `rtc-interim-deny` runs as a **required** CI job, and the `buf` gate runs as a **required** CI job. Pass bar: this ticket's Verification names the CI host selected by devops-ci, pastes its job list showing both jobs in the required set, and `rg -F 'rtc-interim-deny' <ci-config-path>` plus `rg -F 'buf lint' <ci-config-path>` both exit 0.

### Phase B — SFU core (Rust)

- [ ] **AC13** — the SFU crate is pinned and the signal runtime builds. Pass bar: `cargo build -p signal` exits 0 and `rg -F 'mediasoup = "=0.27.0"' apps/signal/Cargo.toml` exits 0 — **or**, if the `0.28.x` line was chosen per `ADR-022:60`, this ticket's decision log carries the re-verification evidence and `rg -F 'mediasoup = "=' apps/signal/Cargo.toml` exits 0.
- [ ] **AC14** — static analysis and formatting are clean. Pass bar: `cargo clippy -p signal --all-targets -- -D warnings` exits 0 and `cargo fmt -p signal -- --check` exits 0.
- [ ] **AC15** — `Worker`s spawn under a bounded count and the bound is enforced. Pass bar: `cargo test -p signal --test rtc_worker -- --nocapture` exits 0 and its output shows the configured count spawned and an over-cap request refused.
- [ ] **AC16** — one `Router` per room, and a client-supplied `router_id` with no room→router map entry yields no Router handle. Pass bar: `cargo test -p signal --test rtc_room_map -- --nocapture` exits 0 and its output shows the unmapped-id request refused with no Router returned.
- [ ] **AC17** — `WebRtcTransport`s carry ephemeral DTLS certs that differ across transport creates. Pass bar: `cargo test -p signal --test rtc_transport -- --nocapture` exits 0 and its output shows two transport creates producing different DTLS fingerprints.
- [ ] **AC18** — every publish/consume is authorized against the room→router map; socket.io room membership alone grants nothing. Pass bar: `cargo test -p signal --test rtc_authorize -- --nocapture` exits 0 and its output shows a cross-room consume rejected.

### Phase C — signaling (socketioxide)

- [ ] **AC19** — the socket.io endpoint answers protocol v5 on the signal runtime's axum stack. Pass bar: `cargo test -p signal --test rtc_signaling_endpoint -- --nocapture` exits 0 and its output shows an Engine.IO polling handshake upgrading to WebSocket.
- [ ] **AC20** — the join ticket travels in `auth` only; no credential appears in any URL. Pass bar: `cargo test -p signal --test rtc_signaling_auth -- --nocapture` exits 0 and its output shows an `auth`-carried ticket accepted; `rg -n '(token|ticket)=%' apps/signal/src/rtc/` exits 1 (no query-string construction).
- [ ] **AC21** — a ticket is single-use and a replayed `jti` is refused. Pass bar: `cargo test -p signal --test rtc_ticket_replay -- --nocapture` exits 0 and its output shows the second use of the same `jti` refused with `connect_error` and no room join.
- [ ] **AC22** — the `Origin` allowlist fails closed. Pass bar: `cargo test -p signal --test rtc_origin -- --nocapture` exits 0 and its output shows both a missing `Origin` and a non-allowlisted `Origin` dropped.
- [ ] **AC23** — offer/answer converges by ack-with-timeout and every signaling handler is idempotent (re-offer replaces, re-join is create-or-get). Pass bar: `cargo test -p signal --test rtc_offer_answer -- --nocapture` exits 0 and its output shows a duplicated offer replacing rather than duplicating, and a duplicated join returning the same `router_id`.
- [ ] **AC24** — ICE candidates trickle in both directions, and no forbidden field is logged. Pass bar: `cargo test -p signal --test rtc_ice_trickle -- --nocapture` exits 0 and its captured log sink contains no SDP blob, no candidate IP, no `ice_ufrag`/password, no DTLS fingerprint, and no TURN credential.

### Phase D — `Rtc` gRPC service (D6/D7)

- [ ] **AC25** — all four RPCs are served. Pass bar: `cargo test -p signal --test rtc_grpc -- --nocapture` exits 0 and its output shows `CreateRoom`, `DestroyRoom`, `RoomStatus`, and `HealthCheck` each returning a response.
- [ ] **AC26** — `CreateRoom` returns a `router_id` and the TURN tuple, and the response carries no PII beyond opaque ids. Pass bar: `cargo test -p signal --test rtc_grpc -- --nocapture` exits 0 and its output shows a populated `router_id`/`turn_username`/`turn_credential`/`turn_ttl_seconds` plus a negative assertion that no consumer email or display name appears in the serialized response.
- [ ] **AC27** — room state is written to Valkey with TTL = room lifetime + grace. Pass bar: `CSPRNG_LIVE_VALKEY=1 VALKEY_TLS_CA=infrastructure/certs/dev-ca.crt cargo test -p signal --test rtc_room_state --features livevalkey -- --nocapture` exits 0 and its output shows a positive TTL; **per the STOP LINE**, if the venue is unreachable the hermetic run is pasted instead and this AC records not-run with the exact missing path.
- [ ] **AC28** — `DestroyRoom` performs the recorded TURN revocation, not merely a map deletion. Pass bar: `cargo test -p signal --test rtc_destroy_room -- --nocapture` exits 0 and its output shows a post-`DestroyRoom` TURN credential rejected, with the revocation path named in the assertion.

### Phase E — TURN + k8s (devops-deploy)

- [ ] **AC29** — `G-TURN-LIFECYCLE` value 1 recorded: numeric maximum credential TTL including clock-skew allowance and its relationship to room destruction. Pass bar: this ticket's decision log carries the number and the skew allowance; no coturn manifest exists yet at the moment of recording (`rg -F 'coturn' infrastructure/kustomize/` exits 1).
- [ ] **AC30** — `G-TURN-LIFECYCLE` value 2 recorded: the `DestroyRoom` revocation mechanism and its completion bound, explicitly including the coturn-side effect. Pass bar: this ticket's decision log names the mechanism, the bound in seconds, and the coturn-side effect; `rg -F 'deleting the map entry alone' docs/adr/ADR-022-webrtc-sfu-signaling.md` exits 0 is **not** satisfied by this AC — the decision log row, not a doc grep, is the bar.
- [ ] **AC31** — `G-TURN-LIFECYCLE` value 3 recorded: exact username grammar and `jti` binding, with proof the HMAC output is accepted by coturn `use-auth-secret` with a matching `static-auth-secret`/realm. Pass bar: this ticket's Verification carries the `turnutils_uclient` run against the dev coturn showing a successful allocation with the minted username, plus the failing run with a wrong secret.
- [ ] **AC32** — `G-TURN-LIFECYCLE` value 4 recorded: dual-active rotation with no authentication gap. Pass bar: this ticket's Verification carries a rotation run showing a credential minted under the old secret still valid until its maximum TTL, and a credential minted under the old secret after cutover refused.
- [ ] **AC33** — `G-TURN-LIFECYCLE` value 5 recorded: numeric `max-bps` and `total-quota` with tested enforcement and a named rollback/revocation runbook. Pass bar: `turnutils_uclient` against the dev coturn with the quota exceeded returns `403 Allocation quota reached`, and this ticket's Verification names the runbook path.
- [ ] **AC34** — the coturn manifest pins the exact image tag and a committed digest. Pass bar: `rg -F 'coturn/coturn:4.18.0-r0' infrastructure/kustomize/` exits 0, `rg -F '@sha256:' infrastructure/kustomize/base/turn.yaml` exits 0 (digest recorded beside the tag), and `rg -F ':latest' infrastructure/kustomize/base/turn.yaml` exits 1 (no match).
- [ ] **AC35** — the signal runtime image is on a Rust `≥1.94` Alpine base. Pass bar: `rg 'rust:1\.(9[4-9]|[1-9][0-9])' infrastructure/dockerfiles/signal.Dockerfile` exits 0 and `rg -F 'rust:1.81' infrastructure/dockerfiles/signal.Dockerfile` exits 1 (no match).
- [ ] **AC36** — the signaling Service has cookie affinity and the Deployment carries parent/worker CPU + memory reservations. Pass bar: `rg -F 'affinity: cookie' infrastructure/` exits 0, and `rg -F 'resources' infrastructure/kustomize/base/signal.yaml` exits 0 with the worker reservation visibly distinct from the parent share.

### Phase F — client (web)

- [ ] **AC37** — the RTC client exists at the specified path with pinned dependencies. Pass bar: `test -d apps/web/src/lib/rtc` exits 0, `rg -F '"mediasoup-client": "=3.21.0"' apps/web/package.json` exits 0, `rg -F '"socket.io-client": "=4.8.3"' apps/web/package.json` exits 0.
- [ ] **AC38** — frames are encrypted before SRTP on send and decrypted after SRTP on receive. Pass bar: `npx nx run web:test --testPathPattern='rtc.*e2ee' --skip-nx-cache` exits 0 and its output shows the transform applied on the outbound frame and the inverse on the inbound frame.
- [ ] **AC39** — client keys are ephemeral per session, and no production L1 key module is reachable from RTC web source. Pass bar: `npx nx run web:test --testPathPattern='rtc.*interim' --skip-nx-cache` exits 0 and `rg -F '@csprng/crypto/l1' apps/web/src/lib/rtc/` exits 1 (no match).
- [ ] **AC40** — the SFU relays ciphertext and holds no L1 content key. Pass bar: `npx nx run web:test --testPathPattern='rtc.*sfu-observer' --skip-nx-cache` exits 0 and its output shows the SFU-observed payload body is ciphertext while the cleartext `kid` header remains readable, matching the D4 boundary.

### Phase G — loop close

- [ ] **AC41** — a 1-1 session connects on a live venue and media flows both ways. Pass bar: `npx nx run web-e2e:test --testPathPattern='rtc-session' --skip-nx-cache` exits 0 and its output shows two peers connected to one `router_id` with inbound and outbound RTP counters non-zero on both; **per the STOP LINE**, an unreachable venue is recorded not-run with the exact missing path and this AC stays unchecked.
- [ ] **AC42** — teardown leaves nothing behind. Pass bar: the same e2e run exits 0 and its output shows zero rooms in `RoomStatus` for the destroyed room, the TURN credential rejected, and no orphaned `Worker` — asserted after `DestroyRoom`, not inferred.

## Verification

Commands run while cutting this ticket (2026-10-03), recorded so the entry-criteria claims above are evidence, not assertion:

| Command | Exit | Output summary |
| --- | --- | --- |
| `cd proto && buf build` | 0 | clean — the `group.proto` import repair holds |
| `cd proto && buf lint` | **100** | 10 STANDARD violations: `SERVICE_SUFFIX` ×2 (`Rtc`, `GroupRtc`), `RPC_REQUEST_RESPONSE_UNIQUE` ×5, `RPC_REQUEST_STANDARD_NAME` ×5 |
| `cd proto && buf breaking --against '../.git#branch=main,subdir=proto'` | 0 | no breaking change vs `main` |
| `ls -a` (CI probe) | 2 | no `.github/`, no `.gitlab-ci.yml`, no Jenkinsfile — **no CI host exists**; `apps/signal/project.json`'s `build`/`lint`/`test` are `nx:noop` |
| `ls apps/signal/src/rtc`, `ls apps/web/src/lib/rtc`, `ls testdata/rtc` | 2 (all three) | no RTC source, no client, no interim vectors |
| `rg -F 'rtc/v1/rtc.proto' apps/signal/build.rs` | 1 | `build.rs:8-10` compiles only signal/opaque/health (`:25-32`, `rerun-if-changed` at `:35-37`) — `rtc.proto` not wired (AC4) |
| `which cargo-llvm-cov cargo-tarpaulin` | 1 | no coverage tool in this image — coverage stays `verify` (decision-log row 5) |
| `cargo --version` / `cargo clippy --version` | 0 | cargo 1.94.0, clippy 0.1.94, rustfmt 1.8.0 |

`buf lint`'s 10 violations are quoted in AC2's pass bar so the box has a starting measurement to beat.

## Risks / open questions

- **Q1 (architect + backend-lead, blocks AC2).** `buf lint`'s `SERVICE_SUFFIX`/`RPC_REQUEST_STANDARD_NAME` failures on `rtc.proto` cannot be fixed without renaming wire symbols D7 pins, so suppression or exclusion is the only non-breaking route. **Recommendation:** `ignore_only` rows for `rtc.proto` only (following the `proto/buf.yaml:7-25` precedent, with the reason in a comment), and a separate, explicitly recorded `ignore` path for `group.proto` until a group ADR accepts it. Alternative: rename + amend D7 (breaking, rejected — decision-log row 4).
- **R1 — no CI host exists.** Both required jobs need one, and no repo convention exists to follow. This is the single most likely thing to stall Phase A's close. Owner devops-ci; named handoff, not an AC on this ticket's lanes.
- **R2 — `mediasoup` pulls a C++ toolchain into a Rust image that is currently `rust:1.81-alpine`.** The build may fail on native deps before AC35's bump is allowed to land (`ADR-022:356` says no ADR-022 image rollout before that code-owner gate). Sequencing: AC35 before AC13's build is claimed green, or record the failure and its cause honestly.
- **R3 — MSRV floor vs base image.** socketioxide 0.18.7 declares MSRV 1.94.0 while the Dockerfile is on 1.81 (`ADR-022:185`). Local toolchain is 1.94.0, so local builds pass while the image would not — an image-only failure that CI catches late.
- **R4 — interim vectors are a security boundary, not a fixture.** If `testdata/rtc/interim-vectors.json` ever carries a real key, the interim rule is void and the E2EE claim is false. `security` approves the enforcement (AC8–AC12) **before** any RTC source exists.
- **R5 — cross-pod signaling is unproven at MVP.** D2's cookie affinity + adapter mesh assume multi-pod; MVP is single-replica dev (`webrtc-sfu.md:428`). AC36 pins affinity so the manifest is correct, but the failover behaviour itself is **not** proven here — it is an H1-class item.
- **R6 — the roadmap's stale `group.proto` rows** (`roadmap-mvp-v1.md:120,192,245`) will keep misleading readiness waves until the roadmap lane corrects them. Named handoff; the correction is one line for that lane and the evidence is in decision-log row 3.
- **R7 — `buf breaking` needs the right invocation.** `buf breaking --against '.git#branch=main'` from inside `proto/` fails (`.git` is not there); the working form is `cd proto && buf breaking --against '../.git#branch=main,subdir=proto'`. AC3 pins the working form so CI does not inherit the broken one.
- **Open (needs a user/product call, not an agent call):** whether MVP live sessions ship behind the tenant-subdomain ingress (ADR-022's `signal.<tenant>.…` endpoint) or a single shared host in dev. The ticket assumes the ADR's shape; a dev-only single-host variant is acceptable **only** if recorded here with the production posture preserved.