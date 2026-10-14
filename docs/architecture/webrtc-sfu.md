# WebRTC SFU + Signaling Architecture

> **Runtime**: R (Rust) — real-time control plane.
> **Crossrefs**: `crypto-layers.md` (L1 E2EE), `operations.md` (deployment view, `clients -> R signaling -> MediaSoup SFU + coturn`), `overview.md` (system diagram), `security.md` (trust boundaries, AI carve-out), `auth.md` (OPAQUE-first, join-ticket issuance).
> **Media stack**: mediasoup-rust (SFU) + coturn (TURN). No Node.js.

## Audience

- **architect**: approves boundary and layering decisions.
- **backend-lead (Rust)**: owns the SFU + signaling implementation shape.
- **backend-dev (Rust)**: builds against mediasoup-rust, Socket.IO/axum, and signaling surfaces.
- **security**: reviews E2EE guarantees and TURN credential handling.
- **devops-deploy**: packages and deploys coturn + SFU containers.

---

## 1. Purpose

Deliver live 1-1 (and small-group) WebRTC sessions with:

- Server-side selective forwarding (SFU) so each client sends once and receives N streams.
- L1 client-side E2EE: media and confidential doc bodies leave the client encrypted, the SFU relays ciphertext, the platform never holds plaintext.
- Multi-tenant isolation: sessions are scoped to `(b1_tenant, org_id, provider_id, consumer_id, session_id)`; cross-tenant media paths are structurally impossible.
- Co-located signaling: Socket.IO runs on the same Rust runtime as the SFU so offer/answer/ICE exchange is sub-millisecond locally.
- Horizontal scaling via pipe-to-router across workers and SFU instances.

The design is architecture-level: it pins boundaries, contracts, layering, and the server-side non-guarantee. ADR-022 selects Insertable Streams for the MVP and defers SFrame migration; exact codec ladder and simulcast vs SVC remain implementation choices.

---

## 2. System context

From `overview.md` §2: **R = Rust: RT Control Plane**. The signal runtime already owns relation-graph enrichment and OPAQUE PAKE serving. This doc adds the WebRTC plane to the same runtime:

```text
clients -> R signaling -> SFU (mediasoup-rust) -> media relay (DTLS-SRTP; headers/KID visible, L1 frame content opaque)
clients -> R signaling -> coturn (TURN) for NAT traversal
```

The SFU is a media relay, not a participant. It routes RTP packets by `producer.id` → `consumer.id` mappings inside a Room. It holds no L1 content-frame key and never receives plaintext frame content; it does not transcode (only simulcast/SVC layer selection) or store media.

Temporal owns the **lifecycle** of a session (pre/setup → active → post/teardown) per `temporal-workflows.md` §1.6. The SFU owns the **media path** of an active session. These are separate concerns: Temporal signals the SFU (via gRPC or events) to create/destroy rooms; the SFU runs the real-time media plane.

---

## 3. High-level topology

```mermaid
flowchart TB
    subgraph Clients["Clients (Web WASM)"]
        C_Consumer(["Consumer browser"])
        C_Provider(["Provider browser"])
    end

    subgraph GW["Gateway (NestJS)"]
        GW_WS["Socket.IO proxy / TLS termination"]
    end

    subgraph RTC["Signal Runtime (Rust)"]
        subgraph SIG["Signaling (socketioxide / axum)"]
            WS_H["Socket.IO endpoint (polling + WebSocket upgrade)"]
        end
        subgraph SFU["SFU (mediasoup-rust)"]
            WORKER["mediasoup Worker (C++ subprocess)"]
            ROUTER["Router (per Room)"]
            TRANSPORT["WebRtcTransport per peer"]
        end
        CACHE["Valkey (room state, ephemeral)"]
    end

    subgraph TURN["TURN (coturn)"]
        TURN_SVC["coturn (shared secret auth)"]
    end

    subgraph CTL["Control plane"]
        TEMPORAL["Temporal (lifecycle saga)"]
    end

    C_Consumer -->|"Socket.IO signaling (polling → WS upgrade)"| GW_WS
    C_Provider -->|"Socket.IO signaling (polling → WS upgrade)"| GW_WS
    GW_WS -->|"forward (mTLS mesh)"| WS_H
    WS_H <-->|"createRouter / createTransport / produce / consume"| SFU
    C_Consumer -->|"DTLS-SRTP (encrypted)"| SFU
    C_Provider -->|"DTLS-SRTP (encrypted)"| SFU
    C_Consumer -->|"TURN allocate/relay"| TURN_SVC
    C_Provider -->|"TURN allocate/relay"| TURN_SC
    SFU <-->|"room lifecycle (gRPC/events)"| TEMPORAL
    SFU <-->|"room state"| CACHE
```

---

## 4. Components

### 4.1 SFU — mediasoup-rust

**mediasoup-rust** is the Rust wrapper around the mediasoup C++ SFU library. It spawns one or more C++ worker subprocesses (one per CPU core by default) and provides an async Rust API.

Key abstractions (mediasoup model):

| Abstraction                     | Responsibility                                                                               | Lifetime              |
| ------------------------------- | -------------------------------------------------------------------------------------------- | --------------------- |
| `Worker`                        | C++ subprocess hosting `Router`s. One worker ≈ one CPU core.                                 | Process-lifetime      |
| `Router`                        | Media pipeline within a worker; holds transports, producers, consumers. One Router per Room. | Room lifetime         |
| `WebRtcTransport`               | ICE/DTLS/SRTP stack for one peer. Holds ICE candidates, DTLS params, SRTP crypto suite.      | Peer session lifetime |
| `Producer`                      | Inbound media/data track from a client.                                                      | Track active          |
| `Consumer`                      | Outbound media/data track to a client. Created from a producer.                              | Track subscribed      |
| `DataProducer` / `DataConsumer` | SCTP-based data channels (used for E2EE key exchange metadata, doc bodies).                  | Channel active        |

**Codec support** (initial):

- Audio: Opus (mandatory-to-implement, WebRTC default).
- Video: VP8 (broad compatibility) + H.264 (hardware decode). AV1 deferred until mediasoup-rust exposes it.
- Simulcast: spatial layers for video (e.g., low / mid / high) so the SFU can forward the right layer per subscriber bandwidth.

**Why mediasoup over LiveKit / Janus / Pion**:

- Native Rust crate (`mediasoup`) matches the R runtime — no Node.js subprocess, no foreign FFI overhead.
- Per-packet control: simulcast layer selection, consumer pause/resume, pipe-to-router for horizontal scale.
- Tight integration with coturn (shared TURN credential mechanism).
- LiveKit is a higher-level SDK that wraps its own SFU; mediasoup gives the low-level control needed for a custom E2EE-on-top design.

**mediasoup-rust specifics**:

- Version: pin `mediasoup` to `=0.27.0`; crates.io currently reports `0.28.1`, so re-verify the `0.28.x` line at implementation time. The crate tracks mediasoup C++ releases closely.
- Workers are spawned via `async-await` on `WorkerSettings`. Each worker runs an event loop on a dedicated `tokio` task.
- Routers are created per room with `RtpCodecCapabilities` describing supported codecs and RTCP feedback.
- Transports are created on demand per peer via `router.create_webrtc_transport()`.

### 4.2 Signaling Server — Socket.IO

The signaling plane exchanges SDP offers/answers and ICE candidates between peers. It is **not** the media path — all bytes after the DTLS handshake flow peer→SFU→peer as SRTP. This section is a concise mirror of the normative contract in `ADR-022` D2; the ADR governs ticket issuance, auth validation, affinity, adapter behavior, and failure semantics.

**Transport and endpoint:** Socket.IO protocol v5 over Engine.IO v4, served by `socketioxide` on the signal runtime's axum HTTP stack. Engine.IO starts with HTTP long-polling and upgrades to WebSocket where available:

```text
wss://signal.<tenant>.csprng.example/socket.io/
```

No credential or identity claim is placed in any URL. Engine.IO's `EIO`, `transport`, and `sid` parameters are protocol/session metadata, not credentials; there is no `room` or `token` query parameter.

**Auth:** the client opens the namespace with `io({ auth: { ticket } })` (or the `auth`-as-function form that fetches a fresh ticket on reconnect). The ticket travels in the CONNECT packet body, never the URL; it is single-use, short-lived, and bound to `(tenant, room, peer)`. The server consumes and validates it before any room join. Reconnects fetch a fresh ticket. `Origin` is allowlisted fail-closed. The web app's long-lived session cookie stays at the app layer and is never the signaling credential.

**Framing and delivery:** SDP blobs, ICE candidates, and lifecycle state ride in JSON Socket.IO event payloads. Offer/answer and state-changing joins use ack-with-timeout and idempotent retries. Protobuf framing is an additive follow-up, not a v1 requirement.

**Room state and isolation:** socket.io rooms are a routing convenience only. The server-authoritative room→router map remains the isolation boundary; every publish/consume request is authorized against that map, and no socket.io room membership grants media access by itself. Room metadata is ephemeral in Valkey (TTL = room lifetime + grace).

**Sticky sessions:** because polling is enabled, ingress cookie affinity is mandatory (`nginx.ingress.kubernetes.io/affinity: cookie` or the chosen ingress equivalent), not IP-hash. All Engine.IO `GET`/`POST` requests for a session must reach its originating pod. A pod reschedule loses per-pod Engine.IO state; the client reconnects, obtains a fresh ticket, rejoins through the room→router map, and re-negotiates. The full HPA/drain and multi-pod behavior is normative in ADR-022 D2.

**ICE trickle and reconnect:** clients emit `ice_candidate` events as candidates are discovered; the server forwards them to the mediasoup transport. On reconnect, the client uses a fresh ticket and ack-based offer/answer convergence rather than reusing a Core JWT or restoring a raw-WS session. Peer absence is signaled with `peerClosed` events.

### 4.3 TURN Server — coturn

**coturn** is the OSS TURN/STUN server (BSD-3-Clause, OSS-friendly per license-policy.md).

- Deployed as a separate k8s Deployment with a `LoadBalancer` or `NodePort` service.
- **Authentication**: time-limited coturn TURN REST credentials (RFC 5389/6062), minted per session by the signal runtime from the room lifecycle JWT's `jti` and a platform TURN key (L3, SOPS/age). This credential is distinct from the Socket.IO join ticket; no signaling credential appears in a URL. This prevents TURN abuse (open relay) while keeping auth stateless.
- **Bandwidth enforcement**: coturn `max-bps` per allocation prevents a single peer from saturating the relay.
- **TLS/DTLS**: TURN over TLS (port 5349) and DTLS for TURN-DTLS fallback.

The SFU tells clients which TURN server to use (and with what credentials) in the ICE candidate list it returns from `transportCreated`.

### 4.4 Client SDK (TypeScript / WASM)

Lives in `apps/web/src/lib/rtc/`. Wraps the browser `RTCPeerConnection` API with:

- **OPAQUE-derived session**: the web app obtains a short-lived, single-use join ticket and passes it to Socket.IO in the `auth` handshake; the long-lived Core JWT stays in the app layer.
- **E2EE on top of SRTP**: uses WebRTC Insertable Streams (`EncodedFrame`) to encrypt/decrypt frames before they enter/leave SRTP. The encryption key is derived from the L1 session key (established out-of-band during the pre-session Temporal workflow). The SFU terminates DTLS-SRTP and can see RTP headers and the cleartext KID, but it holds no L1 content-frame key and never receives plaintext frame content — true L1 E2EE within the scoped boundary.
- **Simulcast encoding**: three spatial layers for video; SFU selects per-consumer.
- **ICE + TURN**: gathers host/srflx/relay candidates; uses server-provided TURN credentials.
- **Data channel**: SCTP data channel for non-media payloads (doc body E2EE, presence ping, consent signals).

**Why Insertable Streams over SFrame**:

- Insertable Streams are browser-native (Chrome, Firefox, Safari since 2023) — no server involvement for the MVP.
- SFrame (RFC 9605) is the IETF standard for frame-level E2EE. Migration MAY add SFU-side metadata parsing, but preserves the zero-L1-content-key / no-plaintext-frame-content boundary; it is not a claim of literal RTP-header-only operation.
- ADR-022 D4 is normative for the boundary and migration. Temporal's trusted key-management activities explicitly hold and distribute L1 key material; the SFU and Gateway do not.

---

## 5. Connection flow

```mermaid
sequenceDiagram
    participant C as Client (browser)
    participant G as Gateway (NestJS)
    participant S as Signal Runtime (Socket.IO + SFU)
    participant T as Temporal
    participant V as Valkey

    Note over T,V: Pre-session (Temporal workflow)
    T->>S: CreateRoom(tenant_tuple, session_id)
    S->>S: spawn Worker (if needed), create Router
    S->>V: SET room_state {router_id, peers:[]}
    T->>C: room_ready (via booking confirm)

    Note over C,S: Socket.IO connect + ticket auth
    C->>G: Socket.IO /socket.io/ (polling, then WS upgrade)
    G->>S: CONNECT auth { ticket }
    S->>S: validate/consume ticket (tenant, room, peer, TTL, jti)
    S-->>C: {type: "joined", peer_id, router_rtp_capabilities}

    Note over C,S: Transport setup (send + recv)
    C->>S: {type: "createTransport", direction: "send"}
    S->>S: router.create_webrtc_transport()
    S-->>C: {type: "transportCreated", ice, dtls, candidates}
    C->>S: {type: "connectTransport", dtls_parameters}
    C-->>S: trickle ICE candidates
    S-->>C: trickle ICE candidates

    Note over C,S: Produce (publish)
    C->>S: {type: "produce", kind, rtp_parameters}
    S->>S: transport.produce()
    S-->>C: {type: "produced", producer_id}

    Note over C,S: Consume (subscribe to other peer)
    C->>S: {type: "consume", producer_id, rtp_capabilities}
    S->>S: transport.consume()
    S-->>C: {type: "consumed", consumer_id, rtp_parameters}

    Note over C,S: Media flows peer→SFU→peer as SRTP
    C->>S: DTLS-SRTP (encrypted frames)
    S->>C: DTLS-SRTP (relay; headers/KID visible, frame content opaque)

    Note over C,S: Disconnect
    C->>S: Socket.IO close
    S->>V: update peer list; TTL reap if empty
```

---

## 6. Media flow

### 6.1 Packet path

```text
Consumer → [Encode] → [E2EE encrypt] → [SRTP] → DTLS → UDP → SFU
SFU → [RTP header rewrite / simulcast select / SSRC remap] → [SRTP re-wrap] → DTLS → UDP → Provider
Provider → [SRTP unwrap] → [E2EE decrypt] → [Decode]
```

The SFU terminates DTLS-SRTP and therefore holds transport keying/state. It sees and rewrites RTP headers, transport-wide CC feedback (RTCP), and NACK/PLI metadata; the L1-encrypted payload's KID is cleartext and visible. It holds **zero L1 content-frame keys** and never receives plaintext frame content. This scoped boundary enables L1 E2EE: the SFU is not an E2EE endpoint, but it is not literally opaque to transport or frame metadata.

### 6.2 Simulcast

- Producer encodes 3 spatial layers (low 720@15fps, mid 1080@30fps, high 1440@30fps).
- SFU selects one layer per consumer based on:
  - Consumer's downlink bandwidth estimate (Transport-CC).
  - Consumer's `maxSpatialLayer` preference (client-driven).
- Layer switching is seamless — no keyframe request needed (the SFU just starts forwarding a different RTP stream on the same SSRC with temporal layer filtering).

### 6.3 Room = Router

One mediasoup `Router` per Room. A Router can handle ~500 concurrent peers (mediasoup benchmark), far beyond the 1-1 + small-group use case. If a tenant exceeds one Router's capacity (large webinars), the room is partitioned across Routers via `pipeToRouter` (media relayed between Routers on the same or different Workers/instances).

### 6.4 Data channels

SCTP data channels carry:

- **E2EE key exchange metadata** (not the keys themselves — those are OPAQUE-derived). Key IDs, ratchet epoch numbers, etc.
- **Confidential doc bodies** (encrypted under L2 or L1, endpoint-to-endpoint).
- **Presence / consent signals** (participant joined/left, recording consent granted/withdrawn).

The SFU relays data channel bytes verbatim. It does not parse the payload — same non-guarantee as media.

---

## 7. Multi-tenancy & isolation

### 7.1 Room identity

```text
room_id = r_{opaque_random}
session_id = s_{opaque_random}
```

Room creation is gated by the Temporal session-lifecycle workflow, which resolves the tenancy tuple `(b1_tenant, org_id, provider_id, consumer_id, session_id)` from the booking. The SFU receives the tuple as metadata; it is logged (kid-only) and used for authorization, never as a lookup key.

### 7.2 Isolation guarantees

- **Router per room**: no media cross-talk between rooms by construction. A consumer in Room A cannot receive a producer from Room B because the consume request is scoped to `router_id`.
- **Join-ticket tenant scoping**: the Socket.IO `auth.ticket` is validated against its issuer, tenant, room, peer, audience, expiry, and unique `jti` claims before the socket joins. A ticket from Tenant A cannot join a room created for Tenant B; the server-authoritative room→router map is checked for every publish/consume.
- **TURN credential scoping**: per-session TURN secret; one session's credentials cannot be reused for another.

### 7.3 Resource enforcement

- **Per-room peer cap**: configurable (default 8 for small-group; 1-1 is 2). Rejected via a Socket.IO `roomFull` event/`connect_error`.
- **Per-peer producer cap**: default 1 audio + 1 video + 1 data. Prevents abuse.
- **Bitrate caps**: enforced at `Consumer` level (`maxBitrate`) and TURN allocation (`max-bps`).

---

## 8. Security

### 8.1 L1 E2EE — the server-side non-guarantee

The platform holds **zero plaintext media or doc bodies** during an active session. This is enforced by:

1. **Insertable Streams on the client**: frames are encrypted before SRTP and decrypted after SRTP. A future SFrame migration may add SFU-side metadata parsing without changing this content boundary.
2. **Scoped SFU boundary**: the SFU terminates DTLS-SRTP, sees RTP headers and the cleartext KID, and holds transport keying/state, but it holds zero L1 content-frame keys and never receives plaintext frame content.
3. **Explicit Temporal custody**: Temporal's trusted key-management activities derive and hold L1 key material long enough to distribute encrypted copies; the SFU and Gateway hold none. This is not a whole-platform key-blindness claim.
4. **No SFU/Gateway-side recording**: recording is an opt-in, per-artifact, client-endpoint action per `security.md` §5. The SFU and Gateway hold no L1 content-frame key; per ADR-022 D4, Temporal's trusted key-management activities may derive and hold L1 key material long enough to distribute encrypted copies.

The SFU is explicitly **not** an E2EE endpoint, and the SFrame migration preserves the zero-L1-content-key / no-plaintext-frame-content boundary rather than literal RTP-header-only operation.

### 8.2 Transport security

- **Socket.IO signaling**: the `wss://` endpoint uses TLS 1.3 and may terminate at the Gateway; mTLS between Gateway and signal runtime on the mesh. Engine.IO polling remains available behind the same trust boundary.
- **ICE/DTLS**: DTLS 1.2+ for SRTP key exchange between client and SFU (standard WebRTC). The SFU's DTLS certificate is ephemeral per transport; no long-term signing key needed.
- **TURN**: TURN-over-TLS for relay; shared-secret auth (not long-term credentials exposed to clients).

### 8.3 TURN anti-abuse

- Per-session shared-secret credential (mint limit: 1 per room join, TTL = room lifetime).
- `max-bps` per allocation.
- `total-quota` per realm.
- Rate limit TURN `allocate` at the coturn level (reject beyond N allocations per second per realm).

### 8.4 Auth on the Socket.IO surface

- A short-lived, single-use join ticket is required in the Socket.IO `auth` payload and is consumed before room join.
- The ticket's `tenant`, `room`, `peer`, `aud`, `exp`, and unique `jti` claims are checked locally against the bounded verifier cache.
- A replayed, expired, wrong-tenant/room/peer, or denied ticket produces `connect_error`; no room join or Router handle is created.
- Reconnect fetches a fresh ticket. The long-lived Core JWT remains in the web app layer, and no credential appears in any URL.
- Socket.IO events are not re-authenticated per message; the admitted socket is bound to the validated peer and room. Rolling re-issue and revocation bounds are normative in ADR-022 D2.

### 8.5 Logging discipline

Per `crypto-layers.md` §4: logs carry `kid` + scope labels **only**. In the RTC plane:

```json
{
  "kid": "rtc/r_9f3k/s_abc123",
  "event": "consumer.created",
  "room_id": "r_9f3k",
  "peer_id": "p_7q2m",
  "transport_id": "t_abc"
}
```

Never log: SDP blobs, ICE candidate IPs, RTP/RTCP contents, SRTP keys, DTLS fingerprints, TURN credentials, or any media metadata beyond `kind` (audio/video) and codec. Room IDs are opaque but loggable; session IDs are opaque and loggable.

---

## 9. Observability

### 9.1 Metrics (Prometheus, scraped by OTel collector)

| Metric                             | Type    | Labels                              |
| ---------------------------------- | ------- | ----------------------------------- |
| `sfu_rooms_active`                 | Gauge   | tenant_id (opaque), org_id (opaque) |
| `sfu_peers_connected`              | Gauge   | room_id                             |
| `sfu_transports_total`             | Counter | kind (send/recv)                    |
| `sfu_producers_total`              | Counter | kind (audio/video/data)             |
| `sfu_consumers_total`              | Counter | kind (audio/video/data), paused     |
| `sfu_bitrate_out_bytes`            | Counter | room_id, kind, layer                |
| `sfu_rtp_packets_dropped_total`    | Counter | room_id, reason (nack/pli/cc)       |
| `sfu_signaling_connections_active` | Gauge   | —                                   |
| `sfu_signaling_events_total`       | Counter | direction, type                     |
| `sfu_worker_cpu_ratio`             | Gauge   | worker_id                           |
| `sfu_ice_state_change_total`       | Counter | state (checking/connected/failed)   |

All labels use opaque IDs. No human-readable names, no PII.

### 9.2 Traces

- Socket.IO/Engine.IO session trace: spans for join, transport create, produce, consume, disconnect.
- Media relay trace: spans per room for bitrate/layer decisions.
- Correlate with Temporal session-lifecycle spans via the `session_id` baggage key.

### 9.3 Logs

Structured JSON (env filter: `LOG_FORMAT=json`). Fields: `kid`, `room_id`, `peer_id`, `event`, `error`. No SDP, no ICE IPs, no credentials.

---

## 10. Deployment topology (k8s)

```mermaid
flowchart TB
    subgraph SIG_POD["Signal Pod (Rust)"]
        AXUM["axum HTTP (Socket.IO + health)"]
        MEDIASOUP["mediasoup Workers (N per core)"]
        GRPC["gRPC (lifecycle events)"]
    end

    subgraph TURN_POD["TURN Pod (coturn)"]
        COTURN["coturn process"]
    end

    subgraph K8S["Kubernetes"]
        SIG_SVC["signal-service: ClusterIP (mTLS mesh)"]
        TURN_SVC["turn-service: LoadBalancer / NodePort"]
        SIG_DEP["signal Deployment (replicas ≥ 2)"]
        TURN_DEP["TURN Deployment (replicas ≥ 2)"]
    end

    SIG_DEP --> SIG_POD
    TURN_DEP --> TURN_POD
    SIG_POD --> SIG_SVC
    TURN_POD --> TURN_SVC
```

**Signal runtime**:

- Deployment with `replicas ≥ 2` for HA.
- Each pod runs N mediasoup workers (1 per CPU core, configurable via `CSPRNG_MEDIASOUP_WORKERS_PER_CORE`).
- Resource requests: CPU-bound (mediasoup C++ workers are CPU-heavy). Memory: ~200 MB baseline + ~50 MB per 100 peers.
- Liveness probe: `/healthz` (HTTP, returns 200 if at least one worker is alive).
- Readiness probe: `/readyz` (returns 200 if ≥1 worker is alive AND Valkey cache reachable).
- Pod anti-affinity: spread across nodes to avoid single-node failure losing all SFU capacity.

**coturn**:

- Separate Deployment because TURN has different scaling characteristics (bandwidth-bound, not CPU-bound).
- Resource requests: network-bound. Request guaranteed bandwidth where the cloud provider supports it.
- Exposed via `LoadBalancer` (cloud) or `NodePort` (bare metal / k3d).
- In k3d dev: `NodePort` on high port range, or run as a DaemonSet on the host network for simpler dev testing.

**Horizontal scaling**:

- Pods scale on `sfu_peers_connected` (HPA custom metric) or on CPU.
- Cross-pod relay: mediasoup `pipeToRouter` + `pipeTransport` to relay media between workers on different pods. Used when a room outgrows one pod's capacity (rare for 1-1; likely only for large-group or broadcast rooms).
- Room placement: sticky — once a room is created on a pod, it stays there until teardown. No cross-pod room migration in v1.

---

### 10.5 Prod hardening checklist (deferred from MVP)

The dev topology (§10) runs single-replica signal + NodePort coturn. The following items gate prod readiness — they are **not** MVP blockers but must be landed before any production traffic touches the RTC plane.

| #   | Hardening item                                                                                                                | Why it matters                                                                                                          | Verification                                                                                                                                                     |
| --- | ----------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| H1  | **Signal replicas ≥ 2** + pod anti-affinity (`topologyKey: kubernetes.io/hostname`)                                           | Single-node failure must not drop all active sessions. Anti-affinity spreads replicas across nodes.                     | `kubectl -n csprng get pods -o wide` → signal pods on distinct nodes; delete one pod → Socket.IO clients reconnect and re-negotiate through the room→router map. |
| H2  | **HPA on `sfu_peers_connected`** (target 80% of per-pod capacity)                                                             | Peer count growth must auto-scale before the SFU drops consumers.                                                       | Scale test: ramp peers to threshold → new pod joins; ramp down → pod terminates.                                                                                 |
| H3  | **coturn replicas ≥ 2** + `LoadBalancer` (cloud) or `DaemonSet` (bare metal)                                                  | TURN is bandwidth-bound; single relay saturates and NAT traversal breaks for new peers.                                 | `kubectl -n csprng get pods -l app=turn` → ≥ 2 ready; `turnutils_uclient` against the LB returns allocations on distinct backends.                               |
| H4  | **PodDisruptionBudget** for signal (`minAvailable: 1`) and turn (`minAvailable: 1`)                                           | Voluntary disruptions (node drain, rolling update) must not drop all replicas simultaneously.                           | `kubectl -n csprng get pdb` → both PDBs exist; `kubectl drain <node>` → disruptions rejected if `minAvailable` violated.                                         |
| H5  | **Resource limits** on signal pods (CPU request = N workers × 1 core; memory = 200 MB + 50 MB/100 peers)                      | Worker CPU spikes (simulcast encode on the SFU for future features) must not starve other pods on the node.             | Load test → pod CPU stays under limit; OOM killer never fires.                                                                                                   |
| H6  | **TURN `total-quota` per realm** + `max-bps` per allocation                                                                   | Prevents a single session from saturating the relay (abuse / misbehaving client).                                       | `turnutils_uclient` with quota exceeded → `403 Allocation quota reached`.                                                                                        |
| H7  | **coturn TLS cert rotation** (cert-manager, 90-day cadence)                                                                   | Stale TURN-over-TLS certs break NAT traversal silently.                                                                 | `openssl s_client -connect turn:5349` → cert chain valid; cert-manager `CertificateReady=True`.                                                                  |
| H8  | **Signal DTLS cert pinning** (ephemeral per-transport, rotated on transport create)                                           | Long-lived DTLS certs enable fingerprint tracking across sessions.                                                      | Capture DTLS handshake → cert differs across transport creates; cert validity = transport lifetime.                                                              |
| H9  | **mTLS on all gRPC legs** (Temporal ↔ SFU, SFU ↔ Gateway if ever added)                                                     | Plaintext gRPC exposes room lifecycle metadata (room_id, peer_id, tenant_id).                                           | `tcpdump -i any port 50051` → TLS handshake visible; plaintext gRPC messages absent.                                                                             |
| H10 | **OTEL metric cardinality guard** (drop `room_id` from high-card cardinality labels; keep only opaque `tenant_id` / `org_id`) | Prometheus series explosion when rooms churn (each room is a new label value).                                          | `curl /metrics \| wc -l` stays bounded under room churn load test.                                                                                               |
| H11 | **Liveness probe → `/healthz` (worker alive), readiness → `/readyz` (worker + Valkey)**                                       | kubelet must restart a dead worker; the SFU must not receive traffic during warm-up (before Valkey cache is reachable). | Kill a worker process → pod restarts; block Valkey → `/readyz` 503, traffic drains.                                                                              |
| H12 | **Graceful shutdown** (Socket.IO/Engine.IO heartbeat → client reconnect; `DestroyRoom` on SIGTERM)                            | Rolling updates must not orphan rooms or drop active sessions mid-flight.                                               | Rolling update → sessions reconnect to surviving pods; no `room_left` without `peerClosed` event.                                                                |

## 11. Proto contracts

Proto file: `proto/csprng/rtc/v1/rtc.proto` — note it already exists as an unvalidated pre-acceptance artifact (committed in `216d5e2` alongside draft ADR-022, not yet reconciled against the accepted contract, and no `buf` CI gate is wired). See ADR-022 D7's status note. Follows the TKT-058 shared-proto pipeline (single source in `proto/`, per-runtime codegen, stubs gitignored).

```protobuf
syntax = "proto3";

package csprng.rtc.v1;

// RTC lifecycle events between Temporal (orchestrator) and Signal (SFU).
// Temporal drives room create/destroy; Signal confirms and reports status.

message CreateRoomRequest {
  string room_id = 1;
  string session_id = 2;
  // Tenancy tuple (opaque IDs only).
  string tenant_id = 3;
  string org_id = 4;
  string provider_id = 5;
  string consumer_id = 6;
  // Room resource limits.
  int32 max_peers = 7;       // default 8
  int32 max_bitrate_bps = 8; // per-peer cap, default 2_500_000 (2.5 Mbps)
}

message CreateRoomResponse {
  string router_id = 1;
  string turn_server = 2;    // e.g., turn:signal.csprng.example:5349
  string turn_username = 3;  // ephemeral, JWT-derived
  string turn_credential = 4; // ephemeral, HMAC-signed
  int64 turn_ttl_seconds = 5;
}

message DestroyRoomRequest {
  string room_id = 1;
}

message DestroyRoomResponse {
  bool success = 1;
  string error = 2;
}

message RoomStatusRequest {
  string room_id = 1;
}

message RoomStatusResponse {
  string room_id = 1;
  int32 peer_count = 2;
  int32 producer_count = 3;
  int32 consumer_count = 4;
  int64 uptime_seconds = 5;
}

message HealthCheckRequest {
  string service = 1;
}

message HealthCheckResponse {
  enum ServingStatus {
    SERVING_STATUS_UNSPECIFIED = 0;
    SERVING_STATUS_SERVING = 1;
    SERVING_STATUS_NOT_SERVING = 2;
  }
  ServingStatus status = 1;
}

service Rtc {
  rpc CreateRoom(CreateRoomRequest) returns (CreateRoomResponse);
  rpc DestroyRoom(DestroyRoomRequest) returns (DestroyRoomResponse);
  rpc RoomStatus(RoomStatusRequest) returns (RoomStatusResponse);
  rpc HealthCheck(HealthCheckRequest) returns (HealthCheckResponse);
}
```

The Socket.IO signaling messages (offer/answer/ICE) are **not** proto-encoded over the wire — they are JSON event payloads. The proto above is for control-plane RPCs only (Temporal ↔ SFU). If protobuf-framed signaling is desired later, an additive `proto/csprng/rtc/v1/signaling.proto` can be added without breaking the JSON path; ADR-022 D2/D7 is normative.

---

## 12. Capacity & scaling

### 12.1 Resource model (per SFU pod)

| Resource       | Baseline            | Per 100 peers | Per 500 peers |
| -------------- | ------------------- | ------------- | ------------- |
| CPU (workers)  | 0.5 core (overhead) | ~2 cores      | ~8 cores      |
| Memory         | 200 MB              | ~500 MB       | ~2 GB         |
| Network egress | —                   | ~200 Mbps     | ~1 Gbps       |

These are rough estimates. Benchmark at implementation time with mediasoup `worker->GetResourceUsage()` and real browser clients.

### 12.2 Horizontal scaling triggers

- **Room level**: one room never exceeds one Router. If a room needs >500 peers, use `pipeToRouter` across workers. If it exceeds one pod's workers, use `pipeTransport` across pods (added latency ~1-2ms per hop).
- **Cluster level**: HPA scales pods on `sfu_peers_connected` > threshold (e.g., 80% of per-pod capacity).
- **TURN scaling**: coturn scales on bandwidth, independent of SFU.

### 12.3 Backpressure

- Consumer `maxBitrate` + `priority` (low/medium/high) — SFU drops lowest-priority streams first under congestion.
- Client-side bandwidth estimation (Transport-CC) reduces encoding bitrate before the SFU drops.
- Socket.IO/Engine.IO heartbeat — if the signaling transport stalls, the client tears down and reconnects rather than letting the SFU buffer unboundedly.

---

## 13. Dependency & licensing review

### 13.1 Server-side (Rust runtime — signal binary)

| Component          | Package                          | Version                      | License                | Purpose                                                                                          | Notes                                                                                                                                                                                                                           |
| ------------------ | -------------------------------- | ---------------------------- | ---------------------- | ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| SFU core           | `mediasoup` (crate)              | `=0.27.0` (pin)              | ISC                    | Rust wrapper around mediasoup C++; `Worker`, `Router`, `WebRtcTransport`, `Producer`, `Consumer` | Pinned `=0.27.0`; crates.io metadata/README reports ISC (`https://crates.io/api/v1/crates/mediasoup/0.27.0`); current is `0.28.1`; re-verify the `0.28.x` line at implementation (`https://crates.io/api/v1/crates/mediasoup`). |
| Async runtime      | `tokio`                          | 1.53.1 (Jul 2026)            | MIT                    | Multi-threaded async runtime; `spawn`, `sync`, `net`, `time`, `signal`                           | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| HTTP framework     | `axum`                           | 0.8.9 (Apr 2026)             | MIT                    | HTTP router; serves the Socket.IO endpoint via `socketioxide`                                    | Already in signal `Cargo.toml`; Socket.IO uses polling and WebSocket upgrade.                                                                                                                                                   |
| WebSocket protocol | `tokio-tungstenite`              | 0.30 (latest)                | MIT                    | RFC 6455 WS framing; `WebSocketStream`, split send/receive                                       | Transitive dep of axum. Pin for explicit control.                                                                                                                                                                               |
| gRPC server        | `tonic`                          | 0.14                         | MIT                    | `Rtc` gRPC service (CreateRoom, DestroyRoom, RoomStatus, HealthCheck)                            | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| gRPC codec         | `prost`                          | 0.14                         | MIT                    | Proto serialization for tonic; codegen via `tonic-prost-build`                                   | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| Serialization      | `serde` + `serde_json`           | 1.0.220 / 1.0.151 (Jul 2026) | MIT / Apache-2.0       | JSON event payloads for Socket.IO signaling                                                      | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| Logging            | `tracing` + `tracing-subscriber` | 0.1.x / 0.3.x                | MIT                    | Structured logging with `kid` + scope labels; `LOG_FORMAT=json`                                  | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| TLS                | `rustls`                         | 0.23.38                      | MIT / Apache-2.0 / ISC | mTLS for gRPC; rustls ring provider                                                              | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| mTLS service auth  | `openbao`                        | =2.1.8                       | MIT OR Apache-2.0      | Read Transit assertion key (TKT-133); readonly client                                            | Already in signal `Cargo.toml`; manifest license is `MIT OR Apache-2.0`.                                                                                                                                                        |
| HMAC (TURN creds)  | `hmac` + `sha2`                  | 0.12 / 0.10                  | MIT / Apache-2.0       | HMAC-SHA256 for per-session TURN credential derivation                                           | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| Key zeroization    | `zeroize`                        | 1.x                          | MIT / Apache-2.0       | Secure memory wiping for TURN secrets, DTLS keys                                                 | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| Base64 (Transit)   | `base64`                         | 0.22                         | MIT / Apache-2.0       | STANDARD engine for Transit HMAC input encoding                                                  | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| NATS               | `async-nats`                     | 0.50.0                       | MIT                    | JetStream-backed room lifecycle (production); port/adapter seam in `apps/signal/src/rtc/signaling/` (in-process default, JetStream deferred — TKT-207c decision-log row 8) | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| Resilience         | `tower-resilience`               | 0.13                         | MIT                    | Circuit breaker, bulkhead, retry for gRPC calls                                                  | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| Health probes      | `tonic-health`                   | 0.14                         | MIT                    | gRPC health check on `:50051`                                                                    | Already in signal `Cargo.toml`.                                                                                                                                                                                                 |
| Proto lint/build   | `buf` (CLI)                      | latest                       | Apache-2.0             | `buf build && buf lint proto/` for CI breaking-change gate                                       | TKT-058 pipeline.                                                                                                                                                                                                               |

### 13.2 SFU media codecs (bundled with mediasoup C++)

| Codec         | Library   | License      | Purpose                            | Notes                                         |
| ------------- | --------- | ------------ | ---------------------------------- | --------------------------------------------- |
| Opus (audio)  | `libopus` | BSD-2-Clause | Mandatory-to-implement audio codec | Default for all WebRTC audio.                 |
| VP8 (video)   | `libvpx`  | BSD-3-Clause | Broad-compatibility video codec    | MVP video choice; simulcast-ready.            |
| H.264 (video) | OpenH264  | BSD-2-Clause | Hardware-decode video codec        | Prefer Cisco OpenH264 binary; avoid GPL x264. |

### 13.3 Client-side (Web / TypeScript)

| Component          | Package                               | Version           | License          | Purpose                                                                                                                                        | Notes                                                            |
| ------------------ | ------------------------------------- | ----------------- | ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| SFU client SDK     | `mediasoup-client`                    | 3.21.0 (Jul 2026) | ISC              | `Device`, `Transport`, `Producer`, `Consumer`                                                                                                  | Matches server 3.x protocol.                                     |
| WebRTC API         | `RTCPeerConnection`                   | browser-native    | — (W3C)          | ICE, DTLS-SRTP, SCTP data channels                                                                                                             | Chrome, Firefox, Safari since 2023.                              |
| E2EE (MVP)         | `Insertable Streams` (`EncodedFrame`) | browser-native    | — (W3C)          | Frame encrypt/decrypt before SRTP                                                                                                              | No SFU metadata awareness for MVP; frame content remains opaque. |
| E2EE (future)      | `SFrame` (RFC 9605)                   | browser-native    | — (IETF)         | Standardized frame E2EE; migration may add SFU metadata parsing while preserving the zero-L1-content-key / no-plaintext-frame-content boundary | Migration from Insertable Streams; ADR-022 D4 is normative.      |
| Web Crypto API     | `crypto.subtle`                       | browser-native    | — (W3C)          | Key derivation (HKDF, ECDH), AES-GCM                                                                                                           | Used for L1 session key derivation.                              |
| Build tooling      | `vite` / `webpack`                    | latest            | MIT              | Bundler for `apps/web`                                                                                                                         | Already in web `package.json`.                                   |
| WASM E2EE (future) | `sframe` (Rust crate)                 | 1.1.0 (Jan 2026)  | MIT / Apache-2.0 | Rust SFrame impl (RFC 9605); compiles to WASM                                                                                                  | Feature: `ring` for Wasm32, `openssl` for native.                |

### 13.4 Infrastructure (containers)

| Component        | Image / Chart                                                 | Version                                      | License                | Purpose                                    | Notes                                                                                                                                                                                                            |
| ---------------- | ------------------------------------------------------------- | -------------------------------------------- | ---------------------- | ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| TURN server      | `coturn/coturn:4.18.0-r0`                                     | `4.18.0-r0`                                  | BSD-3-Clause           | TURN/STUN relay; per-session HMAC auth     | Separate Deployment; `LoadBalancer` or `NodePort`; digest is recorded by `G-COTURN-IMAGE`.                                                                                                                       |
| SFU workload     | signal runtime binary                                         | built from source                            | —                      | mediasoup workers + Socket.IO + tonic gRPC | Co-located in signal pod.                                                                                                                                                                                        |
| Runtime base     | `rust:1.81-alpine` (current builder); `alpine:3.20` (runtime) | `1.81-alpine` current; `≥1.94` Alpine target | (OS)                   | Build + runtime base image                 | Truth: `infrastructure/dockerfiles/signal.Dockerfile:2,20,28`. axum 0.8.9 MSRV is 1.80; ADR-022 `socketioxide` sets the `≥1.94` toolchain floor. `G-SIGNAL-BASE-IMAGE` (devops-deploy) owns the Dockerfile bump. |
| Protocol codegen | `buf` (CLI)                                                   | latest                                       | Apache-2.0             | `buf generate` for Go + Rust + TS stubs    | TKT-058 pipeline; stubs gitignored.                                                                                                                                                                              |
| Renovate         | `renovate`                                                    | latest                                       | AGPL-3.0 (self-hosted) | Monitors crate/npm/container versions      | **Waiver pending.** Registry status is `waiver-needed`; no approval is recorded.                                                                                                                                 |

### 13.5 Version pinning policy

- **Rust crates:** Exact pins in `Cargo.toml` (e.g., `mediasoup = "=0.27.0"`); `Cargo.lock` committed. Renovate opens PRs on new releases; CI runs `cargo build && cargo test && cargo vet` before merge.
- **npm packages:** Exact pins in `apps/web/package.json` (e.g., `mediasoup-client = "=3.21.0"`); `bun.lockb` committed.
- **Containers:** Digest-pinned manifests in kustomize (e.g., `coturn/coturn:4.18.0-r0@sha256:...`); Renovate monitors Docker Hub tags.
- **Native codecs:** Bundled with mediasoup C++ build; version follows mediasoup crate. No separate pin needed.

---

## 14. Risks & mitigations

| Risk                                           | Mitigation                                                                                                                                                            |
| ---------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| mediasoup-rust version drift with C++ releases | Pin crate version in `Cargo.toml`; vendor the lockfile; CI builds against pinned version.                                                                             |
| Insertable Streams browser support             | Detect support at runtime; degrade gracefully (SRTP-only without E2EE) only if the client can't support it — and flag the session as non-E2EE in the audit trail.     |
| TURN credential leak                           | Per-session HMAC-derived secret, TTL = room lifetime; rotate platform TURN key (L3) on compromise.                                                                    |
| SFU worker crash                               | Supervisor spawns new worker; existing rooms are lost, but Socket.IO clients reconnect with a fresh ticket and re-create transports (Valkey TTL holds room metadata). |
| Cross-pod relay latency                        | Keep rooms single-pod until proven otherwise; `pipeToRouter` is the escape hatch.                                                                                     |
| DTLS/SRTP fingerprinting for tracking          | Ephemeral DTLS cert per transport; no long-term identity in the cert.                                                                                                 |

---

## 15. Open questions (for ADR-001 / follow-up)

1. **E2EE construction**: Insertable Streams (MVP, simpler) vs SFrame (RFC 9605, migration may add SFU-side metadata parsing). Resolved as Insertable Streams for MVP in ADR-022 D4; the SFrame migration preserves the zero-L1-content-key / no-plaintext-frame-content boundary, not literal RTP-header-only operation.
2. **Simulcast vs SVC**: VP8 simulcast is well-supported; VP9/AV1 SVC is more efficient but less client support. Pick per-codec in implementation.
3. **Data channel relay**: should the SFU parse data channel frames for consent signals, or stay opaque? Recommend opaque (consistency with media) and let the client layer parse.
4. **Recording**: client-side capture (endpoint records decrypted frames, encrypts under per-recording DEK, uploads ciphertext to SeaweedFS). Architecture documented in `session-recording.md`. The SFU cannot record — it has no L1 content-frame key, although it sees RTP headers and the cleartext KID inside the terminated DTLS-SRTP payload.
5. **Large-group rooms (>8 peers)**: out of MVP scope. Architecture supports it via `pipeToRouter`, but UX, billing, and recording consent need separate design.

---

## 16. Doc map

| Doc                          | Owns                                                                          |
| ---------------------------- | ----------------------------------------------------------------------------- |
| This file (`webrtc-sfu.md`)  | SFU + signaling architecture, Socket.IO contracts, proto, deployment.         |
| `crypto-layers.md` §1        | L1 E2EE guarantee and non-unwrap rule.                                        |
| `auth.md`                    | OPAQUE-first auth and ticket issuance; no signaling credential in URLs.       |
| `security.md`                | Trust boundaries and disclosure rule.                                         |
| `temporal-workflows.md` §1.6 | Pre/post-session lifecycle (room create/destroy trigger).                     |
| `operations.md` §2           | Runtime deployment view (`clients -> R signaling -> MediaSoup SFU + coturn`). |
| `tech-stacks.md`             | Recommended stacks; update to include mediasoup-rust + coturn.                |

---

_Last updated: 2026-09-25 (TKT-170 final acceptance-review corrections: Socket.IO/ticket-auth mirror, D4 scope, and dependency facts)_
