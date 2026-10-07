# Group / Multi-Party Live Sessions Architecture

> **Runtime**: R (Rust) — real-time control plane (extends `webrtc-sfu.md`).
> **Crossrefs**: `webrtc-sfu.md` (1-1 / small-group SFU + Socket.IO signaling), `docs/adr/ADR-022-webrtc-sfu-signaling.md` (normative D2/D4), `crypto-layers.md` (L1 E2EE), `temporal-workflows.md` (§1.6 live session lifecycle), `security.md` (§5 disclosure, §7 AI carve-out).
> **Media stack**: mediasoup-rust (SFU) + coturn (TURN). No Node.js.

## Audience

- **architect**: approves group session modes, scaling boundaries, E2EE group model.
- **backend-lead (Rust)**: owns multi-peer SFU topology, pipe-to-router, Active Speaker Detection.
- **security**: reviews group E2EE key exchange, consent recording for multi-party.
- **devops-deploy**: owns cross-pod relay capacity planning.

---

## 1. Purpose

Extend the 1-1 / small-group RTC plane (`webrtc-sfu.md`) to support **group / multi-party live sessions and conferences**:

- **Small-group**: 3–8 peers, full mesh media (everyone sees everyone).
- **Medium-group**: 8–50 peers, SFU selectively forwards based on Active Speaker Detection + viewport.
- **Large-group / broadcast**: 50–500+ peers, few publishers, many subscribers; simulcast layer selection critical.
- **Webinar**: 1-to-many, single publisher (presenter), audience receives only; audience can be promoted to publisher.

All modes share the same mediasoup-rust SFU core. The differences are in **topology**, **signaling fan-out**, **E2EE group model**, and **Temporal lifecycle**.

---

## 2. Session mode taxonomy

| Mode         | Peers  | Publishers                   | Subscribers per publisher | Media topology        | Use case                        |
| ------------ | ------ | ---------------------------- | ------------------------- | --------------------- | ------------------------------- |
| 1-1          | 2      | 2                            | 1                         | Full mesh (trivial)   | Tutoring, coaching, counselling |
| Small-group  | 3–8    | All                          | N-1                       | Full mesh             | Team meetings, small classes    |
| Medium-group | 8–50   | Active speakers (≤3 visible) | Up to 47                  | SFU selective forward | Workshops, large classes        |
| Large-group  | 50–500 | Few (≤5)                     | Up to 495                 | SFU one-to-many       | All-hands, town halls           |
| Webinar      | 2–1000 | 1 (presenter)                | All audience              | SFU one-to-many       | Lectures, demos                 |

The 1-1 and small-group modes are fully covered by `webrtc-sfu.md`. This doc adds the **medium-group**, **large-group**, and **webinar** modes.

---

## 3. SFU topology for multi-party

### 3.1 Single-Router rooms (≤500 peers)

For rooms up to ~500 peers, a single mediasoup `Router` handles all traffic (unchanged from `webrtc-sfu.md` §6.3). The SFU's `Consumer` fan-out scales linearly: each publisher's video is consumed by N-1 subscribers.

**Key constraint**: a single `WebRtcTransport` per peer carries all its producers/consumes. A peer publishing audio + video + data has 3 `Producer`s on one transport. Each subscriber creates a `Consumer` for each remote publisher's tracks.

**Fan-out example** (medium-group, 20 peers, 3 active speakers visible per peer):

- 3 publishers × 2 tracks (audio + video) = 6 `Producer`s
- Each of the 20 peers consumes 3 speakers × 2 tracks = 6 `Consumer`s
- Total: 20 × 6 = 120 `Consumer`s in the Router
- SFU bandwidth: 3 video streams × 2 Mbps × 20 subscribers = 120 Mbps egress

This is within a single Worker's capacity (mediasoup benchmark: ~500 peers, ~1 Gbps per Worker).

### 3.2 pipeToRouter (cross-Router, cross-Worker)

When a room exceeds one Worker's capacity (large-group), the `Router` is partitioned into **sub-Routers** via `pipeToRouter`:

```mermaid
flowchart TB
    subgraph WORKER_1["Worker 1"]
        R1["Router A (peers 1–200)"]
    end
    subgraph WORKER_2["Worker 2"]
        R2["Router B (peers 201–400)"]
    end
    subgraph WORKER_3["Worker 3"]
        R3["Router C (peers 401–600)"]
    end

    R1 <-->|"pipeToRouter: RTP relay"| R2
    R2 <-->|"pipeToRouter: RTP relay"| R3
```

**How it works**:

- Each sub-Router holds a disjoint subset of peers (sticky placement).
- A publisher in Router A has their `Producer` piped to Router B and Router C via `pipeToRouter`.
- Peers in Router B create `Consumer`s against the piped `Producer` — they see the remote peer transparently.
- Data channels are piped identically (`pipeTransport` for SCTP).

**Constraints**:

- Each peer still has one `WebRtcTransport` on their local sub-Router.
- `pipeToRouter` adds ~1-2ms latency per hop (same host) or ~5-10ms (cross-host, within region).
- Max ~500 peers per sub-Router; a room can scale to 1500+ peers across 3 Workers on 3 pods.

### 3.3 pipeTransport (cross-pod relay)

When a room exceeds one pod's Workers (rare, >1500 peers), `pipeTransport` relays individual transports across pods:

```mermaid
flowchart TB
    subgraph POD_1["Pod 1"]
        W1["Worker"]
        R1["Router A"]
    end
    subgraph POD_2["Pod 2"]
        W2["Worker"]
        R2["Router B"]
    end

    R1 <-->|"pipeTransport: per-transport relay"| R2
```

**How it works**:

- A `PipeTransport` is created in each Router, pointing to the other's IP/port.
- RTP/RTCP packets flow directly between Workers via UDP (no mediasoup client needed).
- Used only for rooms that outgrow a single pod's CPU (benchmark: ~8 cores per pod × 500 peers/core = 4000 peers theoretical max per pod).

**Constraints**:

- Cross-pod relay adds ~5-10ms latency per hop.
- Bandwidth cost: egress from Pod 1 → ingress on Pod 2 (cloud inter-node traffic).
- Sticky room placement: once a room is on a pod, it stays. No live migration.

### 3.4 Room placement strategy

| Room size      | Placement                                                          |
| -------------- | ------------------------------------------------------------------ |
| 1–500 peers    | Single Router, single Worker (one pod)                             |
| 500–1500 peers | Multiple Routers, multiple Workers (one pod), `pipeToRouter`       |
| 1500+ peers    | Multiple Routers, multiple Workers, multiple pods, `pipeTransport` |

**Sticky placement**: A room is created on the least-loaded pod at creation time. Peers always join the room's assigned pod(s). No cross-pod room migration in v1 — if a pod fails, the room is lost (peers reconnect and the room is re-created via Temporal saga).

---

## 4. Selective forwarding for multi-party

### 4.1 Active Speaker Detection (ASD)

For medium-group and large-group, the SFU uses **Active Speaker Detection** to select which video streams to forward to each subscriber.

**mediasoup built-in**: `AudioLevelObserver` monitors audio RTP energy per `Producer`. The SFU notifies the client when a peer becomes the active speaker.

```json
// Server → Client (Socket.IO event)
{ "type": "activeSpeaker", "peer_id": "p_7q2m", "producer_id": "pr_xyz", "volume": -12 }

// Client → Server (subscribe to new speaker)
{ "type": "consume", "producer_id": "pr_xyz", "rtp_capabilities": {...} }
```

**ASD policy** (configurable per room):

- **Max visible video publishers**: 3 (default). Subscribers receive the 3 most recent active speakers.
- **Audio**: all peers' audio is mixed implicitly (each peer receives all audio streams; browser mixes).
- **Video layer**: SFU selects the right simulcast layer per subscriber (low/mid/high based on Transport-CC).

### 4.2 Viewport-based layer selection

For large-group, not all video streams are visible simultaneously. The SFU selects:

- **Visible viewport**: full resolution (simulcast high layer, 1080p@30fps).
- **Hidden / minimized**: paused consumer (SFU drops packets, saves bandwidth).
- **Thumbnail**: low resolution (simulcast low layer, 360p@15fps).

```json
// Client → Server (set visibility)
{ "type": "setConsumerVisibility", "consumer_id": "co_def", "visible": true, "layer": "high" }

// Server → Client (paused)
{ "type": "consumerPaused", "consumer_id": "co_def" }
```

### 4.3 Consumer priority

When downlink bandwidth is constrained, the SFU drops lowest-priority consumers first:

| Priority | Consumer type                       |
| -------- | ----------------------------------- |
| High     | Active speaker (visible)            |
| Medium   | Recently spoken (visible thumbnail) |
| Low      | Audio-only (no video consumer)      |

`Consumer.pause()` / `Consumer.resume()` is the SFU API for dynamic visibility switching.

---

## 5. Signaling for multi-party

### 5.1 Room event fan-out

In a group room, every peer event is fanned out to all other peers:

| Event          | Socket.IO event                                                | Fan-out scope                  |
| -------------- | -------------------------------------------------------------- | ------------------------------ |
| Peer joined    | `{ "type": "peerJoined", "peer_id", "rtp_capabilities" }`      | All existing peers             |
| Peer left      | `{ "type": "peerLeft", "peer_id" }`                            | All remaining peers            |
| Peer produced  | `{ "type": "peerProduced", "peer_id", "producer_id", "kind" }` | All other peers                |
| Peer paused    | `{ "type": "producerPaused", "producer_id" }`                  | All consumers of that producer |
| Active speaker | `{ "type": "activeSpeaker", "peer_id", "volume" }`             | All peers                      |
| Room closed    | `{ "type": "roomClosed", "reason" }`                           | All peers                      |
| Key ratchet    | `{ "type": "roomKeyRatchet", "epoch", "reason" }`              | All remaining peers            |

**Fan-out is broadcast**: the Socket.IO handler iterates all peer connections in the room and sends the event. For 500 peers, a `peerJoined` event triggers 499 outbound Socket.IO messages (one per existing peer).

**Optimization**: fan-out is async (tokio::spawn per message), not blocking. Socket.IO/Engine.IO backpressure and adapter fan-out follow ADR-022 D2.

### 5.2 New Socket.IO messages for group mode

```json
// Client → Server: request to promote to publisher (webinar → panelist)
{ "type": "promoteToPublisher", "room_id": "r_9f3k" }

// Server → Client: promotion granted
{ "type": "promotedToPublisher", "room_id": "r_9f3k" }

// Client → Server: demote to audience (panelist → audience)
{ "type": "demoteToAudience", "room_id": "r_9f3k" }

// Client → Server: raise hand
{ "type": "raiseHand" }

// Server → Client: hand raised
{ "type": "handRaised", "peer_id": "p_7q2m" }

// Client → Server: set consumer visibility (viewport optimization)
{ "type": "setConsumerVisibility", "consumer_id": "co_def", "visible": true, "layer": "high" }

// Client → Server: set max subscriptions (bandwidth limit)
{ "type": "setMaxSubscriptions", "count": 6 }

// === E2EE (group) ===

// Server → Client: room key distributed (encrypted under peer's L1 session key)
{
  "type": "roomReady",
  "room_id": "r_9f3k",
  "session_seed_enc": "base64(...)",
  "epoch": 0,
  "peers": ["p_7q2m", "p_3k8n"]
}

// Server → Client: key ratchet (forward secrecy)
{
  "type": "roomKeyRatchet",
  "room_id": "r_9f3k",
  "epoch": 42,
  "reason": "peer_joined",  // or "peer_left", "tick"
  "affected_peer_id": "p_7q2m"  // null for tick
}

// Client → Server: ratchet ACK
{
  "type": "roomKeyRatchetAck",
  "room_id": "r_9f3k",
  "epoch": 42
}
```

### 5.3 Room state (Valkey, extended)

The Valkey room state extends the 1-1 state with group metadata:

```
room_state (key: room:{room_id}) → {
  "room_id": "r_9f3k",
  "session_id": "s_abc123",
  "mode": "medium-group",           // small-group | medium-group | large-group | webinar
  "max_peers": 50,
  "router_id": "rt_xxx",
  "pipe_router_ids": [],            // non-empty for large-group
  "peers": {
    "p_7q2m": {
      "sub_id": "u_tenant_admin",   // from join-ticket claims
      "role": "publisher",           // publisher | audience
      "joined_at": "2026-09-21T10:00:00Z",
      "producers": ["pr_xyz"],
      "consumers": ["co_abc", "co_def"],
      "active_speaker": true
    }
  },
  "active_speakers": ["p_7q2m", "p_3k8n", "p_1a2b"],
  "e2ee_epoch": 42,                  // current group E2EE epoch
  "created_at": "2026-09-21T09:55:00Z",
  "ttl_seconds": 7200               // room lifetime + grace
}
```

---

## 6. E2EE for multi-party

### 6.1 SFU boundary and Temporal key position

The zero-key guarantee is **SFU-scoped**, not a claim that every server component is key-blind. The SFU holds **zero L1 content-frame keys**: after mandatory DTLS-SRTP termination, relayed frame content remains L1 Insertable-Streams ciphertext, so the SFU never receives plaintext frame content. It necessarily sees RTP headers and the inner relayed payload (including the cleartext KID), and it holds DTLS-SRTP/ICE transport keying/state; the signaling control plane holds the TURN L3 platform key. None of those transport/platform capabilities decrypts L1 content frames.

Temporal is deliberately outside that zero-key set. Its trusted pre-session and ratchet key-management activities derive and hold `session_seed`, `K_room`, `K_peer`, and ratchet key material long enough to distribute per-peer encrypted copies. The SFU and Gateway hold none of those L1 content-frame keys. This is the Temporal position required by the group key flow below; ADR-022 D4's zero-key guarantee applies specifically to the SFU.

### 6.2 Key hierarchy

```
L2 tenant key (OpenBao Transit, per-tenant)
  └─ L1 session seed (derived per session via the tenant-scoped HMAC boundary)
       └─ K_room (room key, per-session)
            └─ K_peer[X] (per-peer key, per-session, ratcheted per epoch)
```

**Derivation chain:**

```text
// Step 1: Temporal's trusted key-management activity obtains the L1 session seed.
// The HMAC executes inside the tenant-scoped derivation boundary; raw L2 never leaves Transit.
session_seed = HMAC-SHA256(
  key = tenant_L2_Transit_key,
  input = "csprng-l1-session-v1" || tenant_id || session_id
)

// Step 2: Temporal and each client independently derive K_room from the session seed.
// The activity holds session_seed; clients receive only their per-peer encrypted session_seed copy.
K_room = HKDF-SHA256(
  ikm = session_seed,
  salt = room_id,
  info = "csprng-room-key-v1",
  length = 32 bytes
)

// Step 3: Each peer derives their own per-peer key.
// Temporal's key-management activity derives the same keys to encrypt distribution copies.
K_peer[X] = HKDF-SHA256(
  ikm = K_room,
  salt = epoch_bytes,       // 8-byte big-endian epoch counter
  info = "csprng-peer-key-v1" || peer_id,
  length = 32 bytes
)
```

**Key hierarchy properties:**

- The raw L2 tenant key never leaves OpenBao Transit (ADR-001 non-unwrap rule); the derivation boundary returns only the L1 session seed.
- Temporal's trusted key-management activities receive and hold `session_seed`, `K_room`, `K_peer`, and ratchet key material. This is explicit and is **not** covered by the SFU-only zero-content-key guarantee.
- The session seed is **never sent to the SFU** — on Temporal's behalf, the signaling plane distributes an encrypted copy to each peer under that peer's OPAQUE-derived L1 session key.
- Each peer can derive `K_peer[X]` for any other peer (they know all `peer_id`s via Socket.IO `peerJoined` events).
- The SFU and Gateway have no path to the L2 key or any L1 content-frame key.

### 6.3 Key distribution

```
┌──────────────────────────────────────────────────────────────────┐
│ Temporal Pre-Session Key-Management Activity (per participant)   │
│                                                                  │
│  1. Obtains and holds session_seed from the tenant derivation    │
│     boundary                                                     │
│  2. For each peer X in the session:                              │
│     a. Encrypts session_seed under peer X's L1 session key       │
│        (OPAQUE-derived, per-peer, in the peer's L1 session)      │
│     b. Signaling plane sends it via Socket.IO `roomReady`:         │
│        {                                                         │
│          "type": "roomReady",                                    │
│          "room_id": "r_9f3k",                                    │
│          "session_seed_enc": "base64(...)",   // L1-encrypted    │
│          "epoch": 0,                                             │
│          "peers": ["p_7q2m", "p_3k8n"]  // existing peer IDs      │
│        }                                                         │
│  3. Peer X decrypts session_seed, derives K_room, derives        │
│     K_peer[Y] for each existing peer Y                           │
└──────────────────────────────────────────────────────────────────┘
```

**Why this is secure:**

- The `session_seed_enc` is encrypted under each peer's **individual** L1 session key (derived from their OPAQUE login). An attacker who compromises one peer's L1 key gets only their own copy of `session_seed`, not others'.
- The SFU relays the Socket.IO message but cannot decrypt `session_seed_enc` (it's encrypted under a key the SFU doesn't have).
- Temporal's key-management activity encrypts a **different ciphertext** for each peer (same plaintext, different key).

### 6.4 Frame-level encryption (Insertable Streams)

Each client uses WebRTC Insertable Streams (`RTCRtpScriptTransform` / `EncodedTransform`) to encrypt frames **before** they enter SRTP on send, and decrypt frames **after** they leave SRTP on receive.

**Sender pipeline (per frame):**

```text
Raw frame (I420/RGB)
  → [Video encoder (VP8/H.264)]
  → [EncodedVideoFrame]
  → [Insertable Streams: Encrypt]
      1. Derive per-frame AES-GCM IV:
         IV = HKDF-SHA256(K_peer[X], frame_counter, 12 bytes)
         (frame_counter is a monotonically increasing per-sender counter)
      2. Encrypt payload:
         ciphertext = AES-256-GCM(key=K_peer[X], iv=IV, data=encoded_frame_payload)
      3. Prepend 8-byte KID:
         KID = (epoch << 16) | peer_id_hash   // epoch + truncated peer_id
      4. Replace frame payload with: [KID: 8 bytes][IV prefix: 4 bytes][ciphertext + GCM tag]
  → [SRTP encrypt under DTLS-negotiated key]
  → [UDP → SFU]
```

**Receiver pipeline (per frame):**

```text
[UDP ← SFU]
  → [SRTP decrypt under DTLS-negotiated key]
  → [EncodedVideoFrame]
  → [Insertable Streams: Decrypt]
      1. Read 8-byte KID from frame header
      2. Extract epoch from KID (top 8 bytes)
      3. Derive K_peer[sender] = HKDF(K_room, epoch, sender_peer_id)
      4. Derive per-frame IV:
         IV = HKDF-SHA256(K_peer[sender], frame_counter, 12 bytes)
      5. Decrypt:
         plaintext = AES-256-GCM(key=K_peer[sender], iv=IV, data=ciphertext)
      6. Replace frame payload with plaintext
  → [Video decoder (VP8/H.264)]
  → [Render]
```

**SFU decryption boundary:**

- The SFU necessarily sees and rewrites RTP headers and terminates DTLS-SRTP; treating transport packets as permanently opaque to the SFU is incorrect.
- Inside the terminated SRTP payload, the encoded frame remains AES-GCM L1 ciphertext. The 8-byte KID is cleartext within that payload and is therefore visible to the SFU; the current relay need not parse it, but visibility is not confidentiality.
- Without any L1 content-frame key, the SFU cannot turn the L1 ciphertext into plaintext encoded-frame content. It never receives plaintext frame content.

### 6.5 Group key ratchet (forward secrecy)

When peers join or leave, the room key is **ratcheted** to prevent new peers from decrypting old frames, and departed peers from decrypting new frames.

**Ratchet mechanism:**

```text
// On peer join (ratchet forward)
K_room_new = HKDF-SHA256(
  ikm = K_room_current,
  salt = "csprng-ratchet-join-v1" || new_peer_id || epoch_bytes,
  info = "csprng-room-key-v1",
  length = 32 bytes
)
epoch_new = epoch_current + 1

// On peer leave (ratchet forward)
K_room_new = HKDF-SHA256(
  ikm = K_room_current,
  salt = "csprng-ratchet-leave-v1" || leaving_peer_id || epoch_bytes,
  info = "csprng-room-key-v1",
  length = 32 bytes
)
epoch_new = epoch_current + 1

// Periodic tick (every 5 minutes, independent of join/leave)
K_room_new = HKDF-SHA256(
  ikm = K_room_current,
  salt = "csprng-ratchet-tick-v1" || epoch_bytes,
  info = "csprng-room-key-v1",
  length = 32 bytes
)
epoch_new = epoch_current + 1
```

**Key distribution on ratchet:**

```text
SFU detects peer join/leave (Socket.IO event or Transport close)
  → SFU emits `peerJoined` / `peerLeft` event to all peers (existing fan-out)
  → Temporal workflow records the event and triggers `RatchetRoomKey`
  → Temporal's key-management activity derives and holds K_room_new
  → The signaling plane sends `roomKeyRatchet` to each peer:
    {
      "type": "roomKeyRatchet",
      "room_id": "r_9f3k",
      "epoch": 42,
      "reason": "peer_joined",  // or "peer_left", "tick"
      "affected_peer_id": "p_7q2m"  // peer who joined/left (null for tick)
    }
  → Each remaining peer:
    1. Derives K_room_new from K_room_current using the ratchet formula
    2. Discards K_room_current (zeroize)
    3. Derives new K_peer[X] for all peers at epoch 42
    4. Sends ACK: `{ "type": "roomKeyRatchetAck", "epoch": 42 }`
  → SFU waits for all ACKs (or timeout) before forwarding media at new epoch
```

**Grace period for in-flight frames:**

- On peer join: the new peer receives K_room at the **new** epoch. Old frames (encrypted at old epochs) are not decryptable by the new peer.
- For 30 seconds after a ratchet, the SFU relays both old- and new-epoch traffic without parsing the KID; clients read the cleartext KID after transport termination and accept both epochs with the epoch-appropriate key.
- After the grace period, clients reject old-epoch frames after ACKing the switch. The SFU remains unaware of frame content and KID semantics.

### 6.6 Frame counter and replay protection

Each sender maintains a **monotonically increasing frame counter** per producer (audio, video, data):

```text
// Per-sender state
sender_counters = {
  "audio": 0,    // incremented per audio frame
  "video": 0,    // incremented per video frame
  "data": 0      // incremented per data channel message
}
```

The frame counter is used:

1. As HKDF input for per-frame IV derivation (ensures unique IV per frame).
2. As replay protection: each receiver tracks the highest frame counter seen per sender and rejects frames with counter ≤ max_seen.

**No cleartext counter on the wire.** The counter is implicit: each frame's IV is derived from it, but the counter itself is not transmitted (receivers derive the expected IV from the counter they track).

### 6.7 Webinar mode E2EE

In webinar mode (1 publisher, N audience), the E2EE model is **asymmetric**:

- **Publisher** encrypts with K_peer[publisher]. All audience members derive K_peer[publisher] and decrypt.
- **Audience members** cannot produce (their `produce` requests are rejected). No per-audience keys are needed.
- **Promote to publisher**: when an audience member is promoted, the room key ratchets forward. The new publisher derives K_peer[new] and begins encrypting. Existing audience members derive K_peer[new] to decrypt.

### 6.8 Data channel E2EE

SCTP data channels carry:

- **Confidential doc bodies** (encrypted under L2 or L1, endpoint-to-endpoint).
- **Presence / consent signals** (participant joined/left, recording consent granted/withdrawn).

Data channel messages use the same per-peer key (`K_peer[X]`) as media frames:

```text
// Sender
plaintext = JSON.stringify({ type: "consent", granted: true, artifact: "recording" })
ciphertext = AES-256-GCM(key=K_peer[sender], iv=random_12_bytes, data=plaintext)
send([KID: 8 bytes][iv: 12 bytes][ciphertext])

// Receiver
read KID → derive K_peer[sender]
plaintext = AES-256-GCM(key=K_peer[sender], iv=iv, data=ciphertext)
```

The SFU relays data channel bytes verbatim (SCTP passthrough). It does not parse the payload.

### 6.9 SFrame migration (future)

SFrame (RFC 9605) is the IETF standard for group E2EE. The Insertable Streams design can migrate to SFrame; that migration MAY add SFU-side metadata parsing, but preserves the zero-L1-content-key / no-plaintext-frame-content boundary, not literal RTP-header-only operation:

```text
Insertable Streams (MVP):    SFrame (future):
[KID: 8 bytes]              [KID: variable][CTR: variable][ciphertext]
[IV prefix: 4 bytes]        (IV derived from CTR)
[ciphertext + GCM tag]
                             SFU MAY parse KID + CTR (cleartext) for routing
```

**Why SFrame is better for groups:**

- The SFU can read the KID to identify the decryption context (no per-peer key derivation needed by SFU — but SFU still doesn't hold keys).
- Group key management uses **MLS (Message Layer Security, RFC 9420)** — a tree-based group key agreement that's more efficient than broadcast ratchets for large groups.
- Standardized interop with other SFrame endpoints.

**Migration trigger:** when group size exceeds 50 peers, or when MLS client libraries mature (currently experimental in browsers).

### 6.10 E2EE key storage (client)

```typescript
// apps/web/src/lib/rtc/e2ee.ts

interface E2EEState {
  roomId: string;
  epoch: number;
  roomKey: CryptoKey; // AES-GCM 256-bit; created with { extractable: false } — no raw byte export.
  peerKeys: Map<string, CryptoKey>; // peer_id → K_peer[X]; same non-extractable rule.
  senderCounters: Map<string, number>; // producer_id → next frame counter (monotonic)
  receiverCounters: Map<string, number>; // sender_peer_id → max_seen counter (replay boundary)
  keyRatchetInProgress: boolean;
}

// Note (security/front-end contract): true zeroization of `CryptoKey` material in userland JS is not achievable; `zeroizeKey()` drops the reference (garbage-collection eligible). The runtime does not guarantee memory wipe. Webinar publish-only enforcement and data-channel replay (random 12-byte IV, no per-message counter shown) must be handled at the application layer; data-channel replay protection is UNPINNED and deferred to the webinar/data-channel feature owner.

class GroupE2EE {
  private state: E2EEState;

  // Called on roomReady Socket.IO event
  async initialize(sessionSeed: Uint8Array, roomId: string, peerIds: string[]): Promise<void> {
    this.state.roomKey = await deriveRoomKey(sessionSeed, roomId);
    this.state.epoch = 0;
    for (const peerId of peerIds) {
      this.state.peerKeys.set(peerId, await derivePeerKey(this.state.roomKey, peerId, 0));
    }
  }

  // Called on roomKeyRatchet Socket.IO event
  async ratchet(newEpoch: number, reason: string, affectedPeerId?: string): Promise<void> {
    this.state.keyRatchetInProgress = true;
    const newRoomKey = await deriveRatchetedRoomKey(this.state.roomKey, newEpoch, reason, affectedPeerId);
    await zeroizeKey(this.state.roomKey);
    this.state.roomKey = newRoomKey;
    this.state.epoch = newEpoch;
    // Re-derive all peer keys at new epoch
    for (const [peerId, _] of this.state.peerKeys) {
      this.state.peerKeys.set(peerId, await derivePeerKey(newRoomKey, peerId, newEpoch));
    }
    this.state.keyRatchetInProgress = false;
  }

  // Insertable Streams sender transform
  async encode(encodedFrame: RTCEncodedVideoFrame, controller: TransformStreamDefaultController): Promise<void> {
    const peerId = getMyPeerId();
    if (!peerId) { throw new Error('encode: no peerId'); }
    const key = this.state.peerKeys.get(peerId);
    if (!key) { throw new Error('encode: no peer key for ' + peerId); }
    // Concurrent ratchet guard: if keyRatchetInProgress, the peerKeys map may be in transition.
    // Design rule: callers must wait for `ratchet()` to resolve before encoding, or synchronise via a serialization lock.
    const counter = this.incCounter(getMyProducerId());
    const iv = await deriveFrameIV(key, counter);
    const plaintext = new Uint8Array(encodedFrame.data);
    const ciphertext = await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, plaintext);
    const kid = makeKID(this.state.epoch, peerId);
    const output = concatBytes(kid, iv.subarray(0, 4), ciphertext);
    encodedFrame.data = output.buffer;
    controller.enqueue(encodedFrame);
  }

  // Insertable Streams receiver transform
  async decode(encodedFrame: RTCEncodedVideoFrame, controller: TransformStreamDefaultController): Promise<void> {
    const data = new Uint8Array(encodedFrame.data);
    const kid = data.subarray(0, 8);
    const epoch = extractEpoch(kid);
    const senderPeerId = extractPeerId(kid);
    const key = this.state.peerKeys.get(senderPeerId);
    // Fail-closed: if the sender's key is missing (unknown/left peer, or epoch mismatch during grace), drop rather than enqueue unmodified.
    if (!key) {
      // Replay/drop: do NOT enqueue undecrypted ciphertext. Return/reject.
      return; // frame dropped; receiver handles missing epoch via dual-epoch grace rules.
    } // decryption key available
    const ivPrefix = data.subarray(8, 12);
    const ciphertext = data.subarray(12);
    // Replay check: expectedCounter(senderPeerId) must exceed the last seen counter for that sender; counter ≤ max_seen is rejected.
    const iv = await deriveFrameIV(key, this.expectedCounter(senderPeerId), ivPrefix);
    const plaintext = await crypto.subtle.decrypt({ name: 'AES-GCM', iv }, key, ciphertext);
    encodedFrame.data = plaintext;
    controller.enqueue(encodedFrame);
  }
}
```

### 6.11 Security properties (group E2EE)

| Property                      | Guarantee                                                                                                                                                                                                                                                                                                                                                               |
| ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Confidentiality**           | Media and data channels use per-peer AES-256-GCM keys derived from `K_room`. Temporal's key-management activity derives and holds that key, but neither the SFU nor Gateway holds an L1 content-frame key; after DTLS-SRTP termination the SFU sees the cleartext KID and L1 ciphertext, never plaintext frame content.                                                 |
| **Forward secrecy**           | On peer leave or 5-minute tick, the room key ratchets forward. Old key material is zeroized. Frames encrypted with old keys become undecryptable.                                                                                                                                                                                                                       |
| **Backward secrecy**          | On peer join, the room key ratchets forward. The new peer receives the new key but cannot derive the old key (ratchet is one-way via HKDF).                                                                                                                                                                                                                             |
| **Integrity**                 | AES-256-GCM provides authenticated encryption. Tampered frames fail GCM verification and are dropped.                                                                                                                                                                                                                                                                   |
| **Replay protection**         | Per-frame counter tracked per sender. Frames with counter ≤ max_seen are rejected.                                                                                                                                                                                                                                                                                      |
| **No SFU content-key access** | The SFU and Gateway hold zero L1 content-frame keys. Temporal's trusted key-management activities do derive and hold `session_seed`, `K_room`, `K_peer`, and ratchet keys; ADR-022 D4's zero-key guarantee is SFU-scoped, not a Temporal claim. SFU DTLS-SRTP/ICE transport keying and the TURN L3 platform key are separate capabilities and do not decrypt L1 frames. |
| **No break-glass**            | L3/L4 platform keys cannot derive or decrypt L1 content. Temporal's L1 custody is restricted to the defined key-management/distribution activities, is not a general break-glass right, and server-side recording remains forbidden.                                                                                                                                    |

### 6.12 Recording consent (multi-party)

The 1-1 recording rule (`security.md` §5: per-artifact client-endpoint consent) extends to groups:

- **All-party consent**: recording starts only when **all** peers have granted consent (no peer can be recorded without their explicit per-artifact consent).
- **Partial consent**: if any peer declines, the recording is either (a) not started, or (b) started with the declining peer's media excluded (their `Producer` is not forwarded to the recording `Consumer`).
- **Consent withdrawal**: a peer can withdraw consent mid-recording → their media is excluded from that point forward. Previously recorded segments remain (immutable audit log).

**Temporal workflow** (new): `GroupRecordingConsent` saga — collects consent from all peers, starts recording on unanimous consent, handles mid-session withdrawal.

---

## 7. Temporal lifecycle (group session)

The 1-1 session lifecycle (`temporal-workflows.md` §1.6) extends to groups:

### 7.1 Pre-session

1. `CreateGroupRoom` — Temporal creates the room (Router, sub-Routers if needed) via `Rtc.CreateRoom`.
2. **Key distribution** — Temporal's trusted pre-session key-management activity derives and holds `K_room` / `K_peer_X`; the signaling plane sends each peer its encrypted `session_seed` copy in the Socket.IO `roomReady` event, under that peer's L1 session key.
3. **TURN credential mint** — per-session HMAC credentials for all peers (single set, since all peers are in the same room).

### 7.2 Active session

1. Peer join → Temporal records `peerJoined` event → ratchet forward if needed.
2. Peer leave → Temporal records `peerLeft` event → ratchet forward immediately.
3. **ASD-driven quality** — SFU notifies Temporal of active speaker changes → Temporal can trigger recording segment markers.
4. **Promote / demote** — webinar mode: Temporal orchestrates role change (audience → publisher) via `Rtc.SetPeerRole`.

### 7.3 Post-session

1. `DestroyGroupRoom` — Temporal destroys the room and sub-Routers via `Rtc.DestroyRoom`.
2. **Recording consent** — Temporal prompts all peers for recording consent (per-artifact).
3. **Audit trail** — Temporal emits `GroupSessionEnded` event with peer list, duration, recording artifacts.

### 7.4 No-show handling

For group sessions, no-show is per-peer (not per-room):

- If the **organizer** (first publisher) is a no-show → the session is cancelled after a grace period (default 10 min) → refund saga for all participants.
- If a **participant** is a no-show → the session continues; the participant's booking is marked `no-show` after grace.

---

## 8. Proto contracts (group extension)

New proto file: `proto/csprng/rtc/v1/group.proto`. Extends `Rtc` service with group-specific RPCs.

```protobuf
syntax = "proto3";

package csprng.rtc.v1;

// Group session RPCs (Temporal ↔ SFU).

message CreateGroupRoomRequest {
  string room_id = 1;
  string session_id = 2;
  string tenant_id = 3;
  string org_id = 4;
  // Session mode.
  RoomMode mode = 5;          // SMALL_GROUP | MEDIUM_GROUP | LARGE_GROUP | WEBINAR
  int32 max_peers = 6;        // default 50 for medium-group, 500 for large-group
  int32 max_bitrate_bps = 7;  // per-peer cap, default 2_500_000
  int32 max_visible_video_publishers = 8;  // default 3 (ASD)
}

enum RoomMode {
  ROOM_MODE_UNSPECIFIED = 0;
  ROOM_MODE_SMALL_GROUP = 1;    // 3-8 peers, full mesh
  ROOM_MODE_MEDIUM_GROUP = 2;   // 8-50 peers, ASD-driven
  ROOM_MODE_LARGE_GROUP = 3;    // 50-500 peers, ASD + pipeToRouter
  ROOM_MODE_WEBINAR = 4;        // 1 publisher, many audience
}

message CreateGroupRoomResponse {
  string router_id = 1;
  repeated string sub_router_ids = 2;   // for large-group
  string turn_server = 3;
  string turn_username = 4;
  string turn_credential = 5;
  int64 turn_ttl_seconds = 6;
}

message SetPeerRoleRequest {
  string room_id = 1;
  string peer_id = 2;
  PeerRole role = 3;  // PUBLISHER | AUDIENCE
}

enum PeerRole {
  PEER_ROLE_UNSPECIFIED = 0;
  PEER_ROLE_PUBLISHER = 1;
  PEER_ROLE_AUDIENCE = 2;
}

message SetPeerRoleResponse {
  bool success = 1;
}

message RaiseHandRequest {
  string room_id = 1;
  string peer_id = 2;
}

message LowerHandRequest {
  string room_id = 1;
  string peer_id = 2;
}

message GroupRoomStatusResponse {
  string room_id = 1;
  RoomMode mode = 2;
  int32 peer_count = 3;
  int32 publisher_count = 4;
  int32 audience_count = 5;
  repeated string active_speaker_ids = 6;
  int32 sub_router_count = 7;
}

message DestroyGroupRoomRequest {
  string room_id = 1;
}

message Empty {}

service GroupRtc {
  rpc CreateGroupRoom(CreateGroupRoomRequest) returns (CreateGroupRoomResponse);
  rpc DestroyGroupRoom(DestroyGroupRoomRequest) returns (Empty);
  rpc SetPeerRole(SetPeerRoleRequest) returns (SetPeerRoleResponse);
  rpc RaiseHand(RaiseHandRequest) returns (Empty);
  rpc LowerHand(LowerHandRequest) returns (Empty);
  rpc GroupRoomStatus(RoomStatusRequest) returns (GroupRoomStatusResponse);
}
```

---

## 9. Capacity & scaling (multi-party)

### 9.1 Resource model (per SFU pod, group mode)

| Resource         | 1-1 / small-group | Medium-group (20 peers)  | Large-group (100 peers)   | Large-group (500 peers)  |
| ---------------- | ----------------- | ------------------------ | ------------------------- | ------------------------ |
| CPU (workers)    | 0.5 core          | 2 cores                  | 5 cores                   | 8 cores                  |
| Memory           | 200 MB            | 500 MB                   | 1.5 GB                    | 2 GB                     |
| Network egress   | 4 Mbps            | 120 Mbps                 | 300 Mbps                  | 1 Gbps                   |
| Consumers / peer | 1                 | 6 (3 visible × 2 tracks) | 10 (5 visible × 2 tracks) | 6 (3 visible × 2 tracks) |
| Total consumers  | 2                 | 120                      | 1000                      | 3000                     |

### 9.2 Bandwidth estimation (per subscriber)

| Simulcast layer | Video bitrate | Audio bitrate | Total / stream |
| --------------- | ------------- | ------------- | -------------- |
| Low (thumbnail) | 150 kbps      | 32 kbps       | 182 kbps       |
| Mid (standard)  | 500 kbps      | 32 kbps       | 532 kbps       |
| High (full)     | 2 Mbps        | 32 kbps       | 2.032 Mbps     |

**Subscriber downlink budget** (typical consumer on home Wi-Fi):

- 3 visible speakers × 532 kbps (mid) + 17 audio-only × 32 kbps = **2.14 Mbps**
- Well within a 10 Mbps downlink. The SFU's Transport-CC feedback triggers layer reduction if bandwidth drops.

### 9.3 Cross-pod relay cost

For large-group with `pipeTransport`:

- Each video stream is relayed once per remote pod (not once per remote peer).
- 3 publishers × 2 tracks × 2 remote pods × 2 Mbps = **24 Mbps cross-pod** (vs. 300 Mbps if relayed per-peer).
- Cross-pod relay is the efficiency gain of `pipeTransport` over naive fan-out.

---

## 10. Security (group-specific)

### 10.1 Group E2EE — forward secrecy

| Event      | Key action                                                                                                                                                    |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Peer join  | Ratchet forward: `K_room' = HKDF(K_room, "join" \| peer_id \| epoch)`. New peer gets `K_peer_new`. Old peers keep old key for 30s grace (decrypt old frames). |
| Peer leave | Ratchet forward: `K_room' = HKDF(K_room, "leave" \| peer_id \| epoch)`. Leaving peer cannot derive `K_room'`.                                                 |
| Periodic   | Ratchet forward every 5 minutes: `K_room' = HKDF(K_room, "tick" \| epoch)`. Limits exposure window.                                                           |
| Room close | Destroy all keys (`zeroize`).                                                                                                                                 |

**Key distribution**: Temporal's trusted key-management activity derives and holds `K_room`; the signaling plane distributes each peer's encrypted `session_seed` copy, from which that peer independently derives `K_room`. The SFU and Gateway never receive `K_room` or its descendants.

### 10.2 Webinar mode — audience isolation

- Audience peers cannot produce media (their `produce` requests are rejected by the SFU).
- Audience peers receive media but cannot see each other (no `peerJoined` / `peerLeft` fan-out to other audience members — only to the presenter).
- Promote-to-publisher requires: (a) presenter approval (via `SetPeerRole`), (b) audience peer's explicit consent, (c) peer's client supports publishing (camera/mic permissions).

### 10.3 Consent for recording (group)

- **All-party consent required** (default). Recording starts only when all peers grant consent.
- **Partial consent mode** (configurable per tenant): recording starts with consenting peers' media; non-consenting peers are excluded from the recording `Consumer`.
- **Consent withdrawal**: peer can withdraw consent → their `Producer` is disconnected from the recording `Consumer` → their media is excluded from that point forward.
- **Audit trail**: Temporal emits `RecordingConsentGranted` / `RecordingConsentWithdrawn` events per peer per artifact.

### 10.4 Logging discipline (group)

Extended from 1-1:

- Log `peer_id` and `producer_id` for group events (opaque, loggable).
- Log `room_id` and `mode` for room lifecycle events.
- **Never log**: group key material (`K_room`, `K_peer_X`), consent payloads (only event type), SDP/ICE (same as 1-1).

---

## 11. Observability (group metrics)

New metrics (extending `webrtc-sfu.md` §9.1):

| Metric                             | Type      | Labels                             | Purpose                       |
| ---------------------------------- | --------- | ---------------------------------- | ----------------------------- |
| `sfu_group_room_mode`              | Gauge     | mode (small/medium/large/webinar)  | Room mode distribution        |
| `sfu_active_speaker_changes_total` | Counter   | room_id                            | ASD event rate                |
| `sfu_consumers_per_peer`           | Histogram | room_id                            | Consumer fan-out distribution |
| `sfu_visible_video_publishers`     | Gauge     | room_id                            | ASD-driven visibility         |
| `sfu_cross_pipe_bytes_total`       | Counter   | source_pod, dest_pod               | Cross-pod relay bandwidth     |
| `sfu_peer_role_changes_total`      | Counter   | room_id, role (publisher/audience) | Webinar promote/demote rate   |
| `sfu_recording_consent_pending`    | Gauge     | room_id                            | Peers awaiting consent        |
| `sfu_recording_consent_granted`    | Counter   | room_id                            | Consent granted events        |

---

## 12. Client SDK (group)

### 12.1 Room modes (client-side)

```typescript
// apps/web/src/lib/rtc/group.ts

enum RoomMode {
  SmallGroup = 'small-group',
  MediumGroup = 'medium-group',
  LargeGroup = 'large-group',
  Webinar = 'webinar',
}

interface GroupRoomOptions {
  roomId: string;
  mode: RoomMode;
  maxVisibleVideoPublishers: number; // default 3
  onPeerJoined: (peer: Peer) => void;
  onPeerLeft: (peerId: string) => void;
  onActiveSpeakerChanged: (speakers: Peer[]) => void;
  onPromotedToPublisher: () => void;
  onDemotedToAudience: () => void;
  onHandRaised: (peerId: string) => void;
  onRecordingConsentRequired: () => Promise<boolean>;
}

class GroupRoom {
  async join(options: GroupRoomOptions): Promise<void>;
  async leave(): Promise<void>;
  async publish(stream: MediaStream): Promise<Producer[]>;
  async unpublish(): Promise<void>;
  async setConsumerVisibility(consumerId: string, visible: boolean, layer: 'low' | 'mid' | 'high'): Promise<void>;
  async raiseHand(): Promise<void>;
  async lowerHand(): Promise<void>;
  async grantRecordingConsent(artifact: string): Promise<void>;
  async withdrawRecordingConsent(artifact: string): Promise<void>;
  async promoteToPublisher(peerId: string): Promise<void>; // presenter only
  async demoteToAudience(peerId: string): Promise<void>; // presenter only
}
```

### 12.2 E2EE group (client-side)

```typescript
// Derive per-peer key from room key
async function derivePeerKey(roomKey: CryptoKey, peerId: string): Promise<CryptoKey> {
  const keyMaterial = await crypto.subtle.exportKey('raw', roomKey);
  const info = new TextEncoder().encode(`peer:${peerId}`);
  return crypto.subtle.importKey('raw', await crypto.subtle.deriveBits({ name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array(0), info }, keyMaterial, 256), 'AES-GCM', false, ['encrypt', 'decrypt']);
}

// Insertable Streams transform (per-peer encryption)
class GroupE2EETransform {
  constructor(private peerKeys: Map<string, CryptoKey>) {}

  async encode(encodedFrame: RTCEncodedVideoFrame, controller: TransformStreamDefaultController) {
    const peerId = new TextDecoder().decode(encodedFrame.getMetadata().participantId);
    const key = this.peerKeys.get(peerId);
    // Encrypt frame payload with peer's key
    // ... (Insertable Streams API)
  }

  async decode(encodedFrame: RTCEncodedVideoFrame, controller: TransformStreamDefaultController) {
    const peerId = new TextDecoder().decode(encodedFrame.getMetadata().participantId);
    const key = this.peerKeys.get(peerId);
    // Decrypt frame payload with peer's key
    // ...
  }
}
```

---

## 13. Deployment topology (group)

Same topology as 1-1 (`webrtc-sfu.md` §10) with these additions:

### 13.1 Cross-pod relay (large-group)

```mermaid
flowchart TB
    subgraph POD_1["Pod 1 (signal + SFU)"]
        R1["Router A (peers 1–200)"]
        PT1["PipeTransport → Pod 2"]
    end
    subgraph POD_2["Pod 2 (signal + SFU)"]
        R2["Router B (peers 201–400)"]
        PT2["PipeTransport → Pod 1"]
    end

    R1 <-->|pipeTransport| R2
```

### 13.2 Room placement (group-aware)

| Room size      | Pod selection                                                                       |
| -------------- | ----------------------------------------------------------------------------------- |
| 1–500 peers    | Least-loaded pod (HPA triggers new pod if all pods > 80% capacity)                  |
| 500–1500 peers | Single pod, multiple Workers (pipeToRouter)                                         |
| 1500+ peers    | Multiple pods (pipeTransport), placed on adjacent nodes (minimize cross-AZ traffic) |

### 13.3 Webinar mode — audience CDN (future)

For webinar with >500 audience members, the SFU fan-out can saturate pod egress. Future optimization:

- **RTMP relay**: SFU produces an RTMP stream to a self-hosted MediaSoup → RTMP gateway.
- **HLS/DASH**: Audience subscribes via HLS (not WebRTC) — trades latency (~5s) for infinite scale.
- **Out of scope for v1**: webinar limited to 500 audience members via SFU fan-out.

---

## 14. Doc map

| Doc                           | Owns                                                                                                     |
| ----------------------------- | -------------------------------------------------------------------------------------------------------- |
| This file (`webrtc-group.md`) | Group / multi-party session modes, pipe-to-router topology, group E2EE, Temporal group lifecycle, proto. |
| `webrtc-sfu.md`               | 1-1 / small-group SFU + Socket.IO signaling, proto, deployment (shared foundation).                      |
| `crypto-layers.md` §1         | L1 E2EE guarantee and non-unwrap rule.                                                                   |
| `temporal-workflows.md` §1.6  | Pre/post-session lifecycle (extended for groups).                                                        |
| `security.md`                 | Trust boundaries and disclosure rule.                                                                    |
| `operations.md` §2            | Runtime deployment view.                                                                                 |

---

_Last updated: 2026-09-25 (TKT-170 final acceptance-review corrections: SFrame RFC and Socket.IO/D4 mirror alignment)_
