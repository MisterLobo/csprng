# ADR-022: WebRTC SFU + Signaling Architecture (mediasoup-rust, coturn, co-located WS)

- **Status:** `draft` (2026-09-21 — pending review)
- **Created:** 2026-09-21
- **Tags:** architecture, backend, security
- **References:** `docs/architecture/webrtc-sfu.md`, `docs/architecture/crypto-layers.md` (§1 L1 E2EE, §4 kid convention), `docs/architecture/auth.md` (OPAQUE-first, JWT profile), `docs/architecture/security.md` (§5 disclosure, §8 deferred), `docs/architecture/operations.md` (deployment view), `docs/architecture/temporal-workflows.md` (§1.6 live session lifecycle), `docs/architecture/tech-stacks.md` (R runtime), `proto/csprng/rtc/v1/rtc.proto`
- **Related tickets:** TKT-070 (OPAQUE full layer — auth foundation), TKT-106a (client pipeline — browser-runnable WASM), TKT-057 (signal runtime Loco boilerplate)
- **Resolves:** RTC plane architecture (previously deferred in `operations.md` §1 `clients -> R signaling -> LiveKit + coturn`, `tech-stacks.md` §RTC "ADR-001 decides MediaSoup vs LiveKit", `overview-diagram.mmd` RTC subgraph)

## Audience

- **architect**: owns SFU boundary, layering, isolation guarantees
- **backend-lead (Rust)**: owns mediasoup-rust + axum WebSocket implementation
- **security**: reviews L1 E2EE non-guarantee, TURN anti-abuse, logging discipline
- **devops-deploy**: owns k8s Deployment topology, coturn packaging

## Purpose

The platform requires live 1-1 (and small-group) WebRTC sessions with L1 client-side E2EE — media and confidential doc bodies must never appear plaintext on the server. This ADR records the RTC plane architecture: SFU selection, signaling transport, TURN handling, room isolation, the Temporal lifecycle boundary, and the proto contracts. It resolves the "SFU TBD" deferrals across `operations.md`, `tech-stacks.md`, and `overview-diagram.mmd` by choosing **mediasoup-rust + coturn** and co-locating the signaling plane on the Rust runtime.

## Decisions (with reasoning)

### D1 — SFU: mediasoup-rust (resolves "MediaSoup vs LiveKit" deferral)

**Decision:** mediasoup-rust (the Rust crate wrapping the mediasoup C++ SFU library) is the RTC media relay. No Node.js subprocess, no foreign FFI overhead — the crate compiles into the signal runtime binary.

**Reasoning:**

- **Runtime consistency.** R is the RT control plane (`overview.md` §2). mediasoup is the only production-grade SFU with a native Rust crate — Janus and Pion are C/Go, LiveKit wraps its own SFU in a higher-level SDK with a Go server. A Rust crate means the SFU shares the signal runtime's tokio scheduler, health-probe contract, and OTEL pipeline without a second process boundary.
- **Per-packet control.** mediasoup exposes simulcast layer selection, consumer pause/resume, and `pipeToRouter` / `pipeTransport` for cross-worker and cross-pod relay. LiveKit's Go server abstracts these away — achievable for 1-1, but the control is needed for future small-group and broadcast rooms without replacing the SFU.
- **E2EE-on-top.** mediasoup operates on RTP headers only — SSRC rewrite, sequence remap, payload-type passthrough. It never touches frame content. This is the structural prerequisite for L1 E2EE via client-side Insertable Streams (D4).
- **coturn integration.** mediasoup and coturn share the TURN credential mechanism (HMAC-derived shared secret, RFC 5389/6062). LiveKit has its own TURN server with a different auth model — adopting it would require a second auth path.

**Rejected:**
| Alternative | Why rejected |
|-------------|--------------|
| LiveKit (Go server) | Higher-level SDK abstracts simulcast/SVC control; requires a separate Go process in the R runtime's deployment unit; its TURN server has a divergent auth model. LiveKit is an application SDK; mediasoup is a media library the application controls. |
| Janus (C plugin architecture) | C FFI from Rust is heavier than the purpose-built mediasoup-rust crate; Janus's plugin model would require writing C for custom behavior the Rust crate exposes natively. |
| Pion (Go SFU) | Go process in the R runtime's deployment unit; no native Rust interop. |
| Jitsi (Java/Node) | Two foreign runtimes (Java videobridge, Node signaling) in the R runtime's deployment unit; contradicts the single-binary signal runtime design. |

**Version policy:** Pin mediasoup-rust crate version in `Cargo.toml`; vendor the lockfile. The crate tracks mediasoup C++ releases closely — a C++ minor bump requires a crate bump. Verify compatibility at implementation time.

## Tools, Libraries, and SDKs

The following stack is pinned for the RTC plane. All licenses are GREEN per `license-policy.md` (MIT, Apache-2.0, BSD, ISC — no copyleft, no network-clause). Versions current as of 2026-09-21; Renovate monitors for updates.

### Server-side (Rust runtime — signal binary)

| Component          | Package                          | Version                      | License                | Purpose                                                                                          | Notes                                                                      |
| ------------------ | -------------------------------- | ---------------------------- | ---------------------- | ------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------- |
| SFU core           | `mediasoup` (crate)              | 0.27.0 (Aug 2026)            | ISC (C++) / MIT (Rust) | Rust wrapper around mediasoup C++; `Worker`, `Router`, `WebRtcTransport`, `Producer`, `Consumer` | Latest stable crate. C++ lib tracks crate — verify at implementation time. |
| Async runtime      | `tokio`                          | 1.53.1 (Jul 2026)            | MIT                    | Multi-threaded async runtime; `spawn`, `sync`, `net`, `time`, `signal`                           | Already in signal `Cargo.toml`.                                            |
| HTTP framework     | `axum`                           | 0.8.9 (Apr 2026)             | MIT                    | HTTP router + WS upgrade (`axum::extract::ws`); serves WS signaling endpoint                     | Already in signal `Cargo.toml`.                                            |
| WebSocket protocol | `tokio-tungstenite`              | 0.30 (latest)                | MIT                    | RFC 6455 WS framing; `WebSocketStream`, split send/receive                                       | Transitive dep of axum. Pin for explicit control.                          |
| gRPC server        | `tonic`                          | 0.14                         | MIT                    | `Rtc` gRPC service (CreateRoom, DestroyRoom, RoomStatus, HealthCheck)                            | Already in signal `Cargo.toml`.                                            |
| gRPC codec         | `prost`                          | 0.14                         | MIT                    | Proto serialization for tonic; codegen via `tonic-prost-build`                                   | Already in signal `Cargo.toml`.                                            |
| Serialization      | `serde` + `serde_json`           | 1.0.220 / 1.0.151 (Jul 2026) | MIT / Apache-2.0       | JSON framing for WS signaling messages                                                           | Already in signal `Cargo.toml`.                                            |
| Logging            | `tracing` + `tracing-subscriber` | 0.1.x / 0.3.x                | MIT                    | Structured logging with `kid` + scope labels; `LOG_FORMAT=json`                                  | Already in signal `Cargo.toml`.                                            |
| TLS                | `rustls`                         | 0.23.38                      | MIT / Apache-2.0 / ISC | mTLS for gRPC; rustls ring provider                                                              | Already in signal `Cargo.toml`.                                            |
| mTLS service auth  | `openbao`                        | =2.1.8                       | MPL-2.0                | Read Transit assertion key (TKT-133); readonly client                                            | Already in signal `Cargo.toml`.                                            |
| HMAC (TURN creds)  | `hmac` + `sha2`                  | 0.12 / 0.10                  | MIT / Apache-2.0       | HMAC-SHA256 for per-session TURN credential derivation                                           | Already in signal `Cargo.toml`.                                            |
| Key zeroization    | `zeroize`                        | 1.x                          | MIT / Apache-2.0       | Secure memory wiping for TURN secrets, DTLS keys                                                 | Already in signal `Cargo.toml`.                                            |
| Base64 (Transit)   | `base64`                         | 0.22                         | MIT / Apache-2.0       | STANDARD engine for Transit HMAC input encoding                                                  | Already in signal `Cargo.toml`.                                            |
| NATS               | `async-nats`                     | 0.50.0                       | MIT                    | JetStream events for room lifecycle (Temporal ↔ SFU)                                            | Already in signal `Cargo.toml`.                                            |
| Resilience         | `tower-resilience`               | 0.13                         | MIT                    | Circuit breaker, bulkhead, retry for gRPC calls                                                  | Already in signal `Cargo.toml`.                                            |
| Health probes      | `tonic-health`                   | 0.14                         | MIT                    | gRPC health check on `:50051`                                                                    | Already in signal `Cargo.toml`.                                            |
| Proto lint/build   | `buf` (CLI)                      | latest                       | Apache-2.0             | `buf build && buf lint proto/` for CI breaking-change gate                                       | TKT-058 pipeline.                                                          |

### SFU media codecs (bundled with mediasoup C++)

| Codec         | Library   | License      | Purpose                            | Notes                                         |
| ------------- | --------- | ------------ | ---------------------------------- | --------------------------------------------- |
| Opus (audio)  | `libopus` | BSD-2-Clause | Mandatory-to-implement audio codec | Default for all WebRTC audio.                 |
| VP8 (video)   | `libvpx`  | BSD-3-Clause | Broad-compatibility video codec    | MVP video choice; simulcast-ready.            |
| H.264 (video) | OpenH264  | BSD-2-Clause | Hardware-decode video codec        | Prefer Cisco OpenH264 binary; avoid GPL x264. |

### Client-side (Web / TypeScript)

| Component          | Package                               | Version           | License          | Purpose                                        | Notes                                             |
| ------------------ | ------------------------------------- | ----------------- | ---------------- | ---------------------------------------------- | ------------------------------------------------- |
| SFU client SDK     | `mediasoup-client`                    | 3.21.0 (Jul 2026) | ISC              | `Device`, `Transport`, `Producer`, `Consumer`  | Matches server 3.x protocol.                      |
| WebRTC API         | `RTCPeerConnection`                   | browser-native    | — (W3C)          | ICE, DTLS-SRTP, SCTP data channels             | Chrome, Firefox, Safari since 2023.               |
| E2EE (MVP)         | `Insertable Streams` (`EncodedFrame`) | browser-native    | — (W3C)          | Frame encrypt/decrypt before SRTP              | No SFU awareness needed. Server opaque.           |
| E2EE (future)      | `SFrame` (RFC 9429)                   | browser-native    | — (IETF)         | Standardized frame E2EE; requires SFU metadata | Migration from Insertable Streams.                |
| Web Crypto API     | `crypto.subtle`                       | browser-native    | — (W3C)          | Key derivation (HKDF, ECDH), AES-GCM           | Used for L1 session key derivation.               |
| Build tooling      | `vite` / `webpack`                    | latest            | MIT              | Bundler for `apps/web`                         | Already in web `package.json`.                    |
| WASM E2EE (future) | `sframe` (Rust crate)                 | 1.1.0 (Jan 2026)  | MIT / Apache-2.0 | Rust SFrame impl (RFC 9605); compiles to WASM  | Feature: `ring` for Wasm32, `openssl` for native. |

### Infrastructure (containers)

| Component        | Image / Chart                                 | Version             | License                | Purpose                                  | Notes                                              |
| ---------------- | --------------------------------------------- | ------------------- | ---------------------- | ---------------------------------------- | -------------------------------------------------- |
| TURN server      | `coturn/coturn`                               | `4.18.0` / `latest` | BSD-3-Clause           | TURN/STUN relay; per-session HMAC auth   | Separate Deployment; `LoadBalancer` or `NodePort`. |
| SFU workload     | signal runtime binary                         | built from source   | —                      | mediasoup workers + axum WS + tonic gRPC | Co-located in signal pod.                          |
| Runtime base     | `debian:bookworm` / `rust:1.85-slim-bookworm` | latest              | (OS)                   | Build + runtime base image               | `rust:1.85` matches MSRV for axum 0.8.             |
| Protocol codegen | `buf` (CLI)                                   | latest              | Apache-2.0             | `buf generate` for Go + Rust + TS stubs  | TKT-058 pipeline; stubs gitignored.                |
| Renovate         | `renovate`                                    | latest              | AGPL-3.0 (self-hosted) | Monitors crate/npm/container versions    | AGPL waiver recorded for self-hosted tooling.      |

### Version pinning policy

- **Rust crates:** Exact pins in `Cargo.toml` (e.g., `mediasoup = "=0.27.0"`); `Cargo.lock` committed. Renovate opens PRs on new releases; CI runs `cargo build && cargo test && cargo vet` before merge.
- **npm packages:** Exact pins in `apps/web/package.json` (e.g., `mediasoup-client = "=3.21.0"`); `bun.lockb` committed.
- **Containers:** Digest-pinned manifests in kustomize (e.g., `coturn/coturn:4.18.0-r0@sha256:...`); Renovate monitors Docker Hub tags.
- **Native codecs:** Bundled with mediasoup C++ build; version follows mediasoup crate. No separate pin needed.

### D2 — Co-located signaling: WebSocket on axum (same runtime as SFU)

**Decision:** The signaling plane (SDP offer/answer, ICE trickle) runs as a WebSocket endpoint on the signal runtime's axum HTTP stack, sharing the process with the SFU. The endpoint is `wss://signal.<tenant>.csprng.example/ws?room=<room_id>&token=<jwt>`.

**Reasoning:**

- **Sub-millisecond local exchange.** offer/answer and ICE candidates exchanged between the WS handler and the SFU's `Router` / `WebRtcTransport` are in-process `async` calls — no network hop. A separate signaling process would add 1-2ms of RPC latency per message for no isolation gain (both are in the same trust zone: mesh-internal R runtime).
- **Single binary, single deployment.** The signal runtime already serves gRPC (tonic), HTTP health probes (axum/Loco), and OPAQUE PAKE. Adding WS on axum reuses the same port, TLS termination contract, and OTEL pipeline. No second service to discover, secure, or monitor.
- **Auth reuse.** WS upgrade validates the Core JWT (OPAQUE-derived) via the same middleware the gRPC `AuthService` uses (`auth.md` §2, ADR-017 §0). No separate auth surface.

**Rejected:**
| Alternative | Why rejected |
|-------------|--------------|
| Separate signaling service (Go) | Two-process deployment for one session lifecycle; the signaling service would need its own auth, OTEL, health probes, and gRPC client to the SFU. Latency cost for no blast-radius gain (both are mesh-internal). |
| gRPC streaming for signaling | gRPC streaming works for offer/answer but complicates the browser client (grpc-web has no native streaming in all browsers). WS is universally supported and simpler for JSON-framed SDP. |

**Framing:** JSON over WS text frames. Protobuf framing is an additive follow-up (`proto/csprng/rtc/v1/signaling.proto`) if binary size matters for large SDP blobs. JSON is simpler for v1.

### D3 — Room = Router isolation (one mediasoup Router per Room)

**Decision:** Each session maps to one mediasoup `Router` inside one `Worker`. The Router holds all `WebRtcTransport`s, `Producer`s, and `Consumer`s for that session. No media crosses Router boundaries by construction.

**Reasoning:**

- **Structural isolation.** A `consume` request is scoped to a `router_id`. A consumer in Router A cannot receive a producer from Router B — the mediasoup C++ enforces this. Cross-tenant media leakage is impossible by API design, not by policy.
- **Capacity matches the use case.** A single Router handles ~500 concurrent peers (mediasoup benchmark). The 1-1 target is 2 peers; small-group is ≤8. One Router per room is far under the limit.
- **Horizontal scaling escape hatch.** If a room outgrows one Router (large webinar), `pipeToRouter` relays media between Routers on the same or different Workers. If it outgrows one Worker, `pipeTransport` relays across pods. These are additive — no room migration in v1.

**Rejected:**
| Alternative | Why rejected |
|-------------|--------------|
| One Router per tenant (all rooms share) | Cross-room media leakage possible if a `consume` references the wrong `producer_id`. Room per Router is simpler and the capacity cost is negligible (one Router ≈ MB of memory). |
| One Router per peer | A peer needs at least two transports (send + recv); a Router per peer doubles the object count and prevents `consume` between peers in the same session. |

### D4 — L1 E2EE: Insertable Streams for MVP (resolves ADR-001 deferred "E2EE construction")

**Decision:** Client-side frame encryption uses WebRTC **Insertable Streams** (`RTCRtpScriptTransform` / `EncodedTransform`) — frames are encrypted before entering SRTP on send, and decrypted after leaving SRTP on receive. The SFU relays SRTP ciphertext without ever seeing plaintext.

**Reasoning:**

- **Server is fully opaque.** Insertable Streams run entirely in the client's `RTCPeerConnection` pipeline — the server receives only SRTP packets. The SFU's RTP-header-only operation (D1) is unchanged. This matches the `security.md` §5 disclosure rule and ADR-001's non-unwrap guarantee: the server holds zero L1 key material.
- **Browser-native.** Chrome, Firefox, and Safari (since 2023) support Insertable Streams. No SFU-side changes, no server awareness of frame metadata.
- **SFrame migration path.** SFrame (WebRTC-SFRE, RFC 9429) is the IETF standard for frame-level E2EE. It requires SFU awareness (the SFU needs frame metadata to forward correctly). Insertable Streams can migrate to SFrame later without changing the SFU's RTP-header-only contract — the migration is on the client, not the server.

**Rejected:**
| Alternative | Why rejected |
|-------------|--------------|
| SFrame for MVP | Requires SFU-side frame metadata parsing (contradicts the "SFU operates on RTP headers only" guarantee in D1); more complex to implement and debug for v1. |
| DTLS-SRTP-only (no E2EE) | DTLS-SRTP encrypts client↔SFU, but the SFU holds the decrypt key. The platform would see plaintext media — violates L1 E2EE and `security.md` §5. |
| Server-side E2EE (SFU holds keys) | Breaks the disclosure rule: the platform would hold decrypt keys for session content. No standing decryption right per `security.md` §5. |

**Interim-build rule (from ADR-001):** Until this section is ratified, client-side E2EE builds use ephemeral per-session keys and test-vector params. Production key derivation (OPAQUE-derived L1 session key via Temporal pre-session workflow) is forbidden until ADR-001 ratifies the key hierarchy.

**Logging discipline:** Per `crypto-layers.md` §4, logs carry `kid` + scope labels **only**. The RTC plane never logs SDP blobs, ICE candidate IPs, RTP/RTCP contents, SRTP keys, DTLS fingerprints, TURN credentials, or media metadata beyond `kind` (audio/video) and codec.

### D5 — TURN: coturn with per-session HMAC credentials

**Decision:** coturn (BSD-3-Clause) is the TURN/STUN server. Authentication uses per-session shared-secret long-term credentials (RFC 5389/6062), minted by the SFU at room creation from the room JWT's `jti` + a platform TURN key (L3, SOPS/age-sealed).

**Reasoning:**

- **Anti-abuse.** Per-session credentials (TTL = room lifetime) prevent a leaked credential from being reused across sessions. The platform TURN key is rotated on compromise (L3 ~90-day cadence per ADR-001).
- **Bandwidth enforcement.** coturn `max-bps` per allocation + `total-quota` per realm prevents a single peer from saturating the relay.
- **OSS-friendly.** BSD-3-Clause is GREEN per `license-policy.md` — no copyleft, no network clause.
- **Shared mechanism with mediasoup.** mediasoup's `WebRtcTransport` ICE server list includes the coturn URL and credentials. LiveKit's TURN server uses a different auth model — adopting coturn keeps the auth path unified.

**Rejected:**
| Alternative | Why rejected |
|-------------|--------------|
| LiveKit TURN server | Divergent auth model (would require a second credential minting path); couples TURN to the LiveKit SDK we rejected in D1. |
| Pion's turn server | Go process; no native Rust interop; less battle-tested than coturn at scale. |
| Hosted TURN (Twilio, Xirsys) | Violates self-hosted constraint (`read.txt`, `operations.md` §2); media path leaves the boundary. |

### D6 — Control plane: Temporal drives lifecycle via gRPC

**Decision:** The Temporal session-lifecycle workflow (`temporal-workflows.md` §1.6) drives room creation and destruction via the `Rtc` gRPC service (`proto/csprng/rtc/v1/rtc.proto`). The SFU exposes `CreateRoom`, `DestroyRoom`, `RoomStatus`, and `HealthCheck` RPCs. Temporal is the orchestrator; the SFU is the executor.

**Reasoning:**

- **Separation of concerns.** Temporal owns the durable, fault-tolerant lifecycle (pre-session setup → active → post-session teardown, with compensation on failure). The SFU owns the real-time media path. Temporal's saga model handles "room creation failed → retry / compensate" without the SFU needing to understand saga semantics.
- **Existing pattern.** The `TenantJourney` gRPC service (`proto/csprng/tenant/v1/tenant.proto`) already uses this pattern: Temporal orchestrates, Core executes. The `Rtc` service mirrors it.
- **Proto contract.** The `Rtc` service is the only proto-encoded surface in the RTC plane. WS signaling is JSON (D2). This keeps the real-time path simple while the control plane gets typed contracts.

**Rejected:**
| Alternative | Why rejected |
|-------------|--------------|
| SFU self-manages room lifecycle | The SFU would need to understand Temporal saga semantics (compensation, retry, history). Couples the real-time media path to the durable workflow engine. |
| Direct HTTP from Temporal to SFU | No typed contract; breaks the TKT-058 shared-proto pipeline. gRPC is the mesh-internal standard (`ADR-005`). |

### D7 — Proto contracts: `proto/csprng/rtc/v1/rtc.proto`

**Decision:** The RTC control plane is defined by `proto/csprng/rtc/v1/rtc.proto` — `Rtc` service with `CreateRoom`, `DestroyRoom`, `RoomStatus`, `HealthCheck`. WS signaling is JSON (D2) and is **not** proto-encoded. A future `proto/csprng/rtc/v1/signaling.proto` can be added without breaking the JSON path.

**Reasoning:**

- **Single source of truth.** The proto is the contract between Temporal and the SFU. Buf lint + breaking-change CI gating applies.
- **WS stays JSON.** SDP blobs and ICE candidates are human-readable and debuggable in JSON. Protobuf framing is an optimization, not a requirement. Keeping WS JSON avoids coupling the real-time path to proto codegen.
- **Follows TKT-058.** Single source in `proto/`, per-runtime codegen (Go stubs for Temporal, Rust stubs for SFU), stubs gitignored.

**Rejected:**
| Alternative | Why rejected |
|-------------|--------------|
| Proto-framed WS | Couples the real-time path to proto codegen; SDP blobs are less debuggable in binary. |
| Single proto for both control and signaling | Mixes two trust zones (control-plane RPC vs. real-time media signaling) in one file. Separation is cleaner. |

## Alternatives Rejected (summary)

| Alternative                     | Decision | Why rejected                                                                                |
| ------------------------------- | -------- | ------------------------------------------------------------------------------------------- |
| LiveKit (Go server)             | D1       | Higher-level SDK; abstracts simulcast/SVC control; separate Go process; divergent TURN auth |
| Janus (C)                       | D1       | C FFI heavier than mediasoup-rust crate; requires C for custom behavior                     |
| Pion (Go)                       | D1       | Go process in R runtime's deployment unit; no native Rust interop                           |
| Jitsi (Java/Node)               | D1       | Two foreign runtimes; contradicts single-binary signal runtime                              |
| Separate signaling service (Go) | D2       | Two-process deployment; latency cost for no blast-radius gain                               |
| gRPC streaming for signaling    | D2       | grpc-web has no native streaming in all browsers; WS is universal                           |
| One Router per tenant           | D3       | Cross-room media leakage possible; room per Router is simpler                               |
| SFrame for MVP E2EE             | D4       | Requires SFU-side frame metadata parsing; contradicts RTP-header-only guarantee             |
| DTLS-SRTP-only (no E2EE)        | D4       | SFU holds decrypt key; violates L1 E2EE                                                     |
| Server-side E2EE                | D4       | Platform holds decrypt keys; violates disclosure rule                                       |
| LiveKit TURN server             | D5       | Divergent auth model; couples to rejected LiveKit SDK                                       |
| SFU self-manages lifecycle      | D6       | Couples real-time media path to saga semantics                                              |
| Direct HTTP from Temporal       | D6       | No typed contract; breaks TKT-058 shared-proto pipeline                                     |
| Proto-framed WS                 | D7       | Couples real-time path to codegen; less debuggable                                          |

## Consequences

### What the signal runtime may build now (under the interim-build rule)

- mediasoup-rust worker spawning, Router creation, `WebRtcTransport` lifecycle — with test-vector codec caps and ephemeral DTLS certs.
- axum WS endpoint with Core JWT validation on upgrade — with test-vector room IDs and JSON framing.
- coturn integration with per-session HMAC credentials — with test-vector TURN secrets.
- `Rtc` gRPC service implementation (CreateRoom / DestroyRoom / RoomStatus / HealthCheck) — with test-vector tenancy tuples.
- Client-side Insertable Streams E2EE — with ephemeral per-session keys (not OPAQUE-derived until ADR-001 ratifies the L1 key hierarchy).

### What is forbidden

- Production L1 key material before ADR-001 ratifies the key hierarchy.
- SFU-side frame parsing or SRTP decrypt (breaks D1, D4).
- Server-side recording (breaks D4, `security.md` §5).
- Proto-framed WS in v1 (D7 — additive follow-up only).
- Cross-Router room migration in v1 (D3 — `pipeToRouter` is the escape hatch, not a migration path).
- Hosted TURN (D5 — self-hosted constraint).

### Deployment impact

- Signal runtime `Cargo.toml` gains `mediasoup` (and its C++ build deps), `axum` WS already present.
- k8s Deployment gains mediasoup worker CPU requests (CPU-bound, ~1 core per worker).
- New coturn Deployment + `LoadBalancer` / `NodePort` service.
- New `Rtc` gRPC service registered on the signal runtime's tonic server (alongside `Signal`, `OpaqueAuth`, `Auth` services).

## Deferred

- **Prod hardening checklist** (H1–H12 in `webrtc-sfu.md` §10.5): replicas ≥ 2, HPA, PodDisruptionBudget, resource limits, TURN quota, cert rotation, mTLS, OTEL cardinality, graceful shutdown. Not MVP blockers — must land before production traffic.
- **SFrame migration** (D4 follow-up): when SFU-side frame metadata awareness is needed for large-group or broadcast rooms, migrate from Insertable Streams to SFrame without changing the SFU's RTP-header-only contract.
- **Proto-framed WS** (D7 follow-up): if SDP blob size matters, add `proto/csprng/rtc/v1/signaling.proto` without breaking the JSON path.
- **Large-group rooms (>8 peers)**: out of MVP scope. Architecture supports via `pipeToRouter` / `pipeTransport`, but UX, billing, and recording consent need separate design.
- **Recording**: client-side only (endpoint records, discloses via L2 envelope). Server-side recording is forbidden by D4. The consent flow is an ADR-001 / consent-flow question.
- **Simulcast vs SVC**: VP8 simulcast is well-supported for MVP; VP9/AV1 SVC is more efficient but less client support. Pick per-codec in implementation.

## References

- `docs/architecture/webrtc-sfu.md` (1-1 / small-group SFU + signaling — shared foundation)
- `docs/architecture/webrtc-group.md` (group / multi-party: pipe-to-router, ASD, group E2EE, webinar mode)
- `docs/architecture/crypto-layers.md` (L1 E2EE, kid convention, self-hosted OSS mapping)
- `docs/architecture/auth.md` (OPAQUE-first, JWT profile)
- `docs/architecture/security.md` (disclosure rule, AI carve-out)
- `docs/architecture/operations.md` (deployment view, runtime table)
- `docs/architecture/temporal-workflows.md` (§1.6 live session lifecycle)
- `docs/architecture/tech-stacks.md` (R runtime, RTC section)
- `docs/adr/ADR-001-e2ee-key-hierarchy.md` (L1-L4 hierarchy, non-unwrap rule)
- `docs/adr/ADR-005-http-grpc-dual-server.md` (HTTP+gRPC dual-server pattern)
- `docs/adr/ADR-017-auth-constructions.md` (OPAQUE, JWT profile, verifier-store)
- `proto/csprng/rtc/v1/rtc.proto` (Rtc service contract)
- TKT-070 (OPAQUE full layer — auth foundation)
- TKT-057 (signal runtime Loco boilerplate)

---

_Last updated: 2026-09-21_
