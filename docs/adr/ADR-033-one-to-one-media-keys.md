# ADR-033: 1-1 media (WebRTC) keys — L1 session key, Insertable Streams frame E2EE, key-blind SFU relay

- **Status:** accepted
- **Tags:** crypto, security, architecture
- **Date:** 2026-10-06 (revised 2026-10-08 to address security and architecture review findings)
- **Linked ticket:** `docs/tickets/TKT-224-adr026-l1-gaps-bundle.md` (tracking vehicle for this arc — not an implementation ticket; no implementation is authorised by this draft)
- **Author (DRI):** architect · **Acceptor:** user (accepted 2026-10-08 — see Acceptance record below)

<!-- ADR STRUCTURE (user directive 2026-10-02, binding on new ADRs):
  - Purpose and Audience below are required and may not be omitted or merged.
  - Review loop: to be submitted to the reviewers the tags name only on explicit
    instruction; no agent sets `accepted`.
  - Decision log is append-only.
-->

## Purpose

Give the 1-1 (and small-group) live-session media plane a single, reviewable
home for its key decisions. Today those decisions exist only as scattered
statements inside a design/spec doc (`docs/architecture/webrtc-sfu.md`), which
by the standing architecture-docs rule carries no status and authorises
nothing. This draft proposes that content with concrete constructions for the
L1 session key derivation, frame crypto, Temporal custody shape, TURN credential
lifetime, reconnection handling, small-group key sharing, key zeroization, and
SFU certificate ephemerality — so the review round can accept, amend, or refuse
each item. The boundary with ADR-031 (group media keys) is maintained: the
shared L1 session-key foundation is the same `session_seed` construction, but
this ADR proposes no group ratchet, no `K_room`, and no `K_peer[X]` hierarchy.

## Audience

- **architect:** owns this ADR's framing and the Deferred items it carries into review.
- **security:** owns the OPEN Temporal-custody item (Deferred D1) and the D4
  review of the SFU/RTC boundary as stated.
- **backend-lead (Rust):** owns the SFU/signal side of the proposed boundary —
  what the SFU must never hold and the room lifecycle it relays.
- **frontend-dev:** owns the client-side Insertable Streams transforms and key
  handling as proposed in D2.
- **devops-deploy:** owns coturn packaging and the per-session TURN credential
  posture carried by reference in D3.

## Context

The source of every claim below is `docs/architecture/webrtc-sfu.md` (652
lines; lines cited as `webrtc-sfu.md:<line>`), with the SFU zero-key scope
fixed as normative by `docs/adr/ADR-022-webrtc-sfu-signaling.md` D4. Nothing
below is verified in code; all of it is carried from the design doc for review.

- **Scope, as stated:** the design delivers "live 1-1 (and small-group) WebRTC
  sessions" (`webrtc-sfu.md:19`); the per-room peer cap is proposed
  "configurable (default 8 for small-group; 1-1 is 2)" (`webrtc-sfu.md:287`).
- **L1 session-key provenance, as stated:** "The encryption key is derived from
  the L1 session key (established out-of-band during the pre-session Temporal
  workflow)" (`webrtc-sfu.md:168`). Temporal owns the **lifecycle** of a
  session ("pre/setup → active → post/teardown", `webrtc-sfu.md:42`); the SFU
  owns the **media path** of an active session, and "[t]hese are separate
  concerns" (`webrtc-sfu.md:42`).
- **SFU relay shape, as stated:** "clients -> R signaling -> SFU
  (mediasoup-rust) -> media relay (DTLS-SRTP; headers/KID visible, L1 frame
  content opaque)" (`webrtc-sfu.md:36`); "The SFU is a media relay, not a
  participant. It routes RTP packets by `producer.id` → `consumer.id` mappings
  inside a Room. It holds no L1 content-frame key and never receives plaintext
  frame content" (`webrtc-sfu.md:40`).
- **ADR-022 D4 scope, as cited:** "ADR-022 D4 is normative for the boundary and
  migration. Temporal's trusted key-management activities explicitly hold and
  distribute L1 key material; the SFU and Gateway do not" (`webrtc-sfu.md:177`).
- **TURN credential layer, as stated:** per-session TURN credentials are
  "minted per session by the signal runtime from the room lifecycle JWT's `jti`
  and a platform TURN key (L3, SOPS/age)" (`webrtc-sfu.md:157`).

## Boundary with ADR-031 (group media keys)

This ADR and ADR-031 are siblings under the same L1 provenance and divide the
media-key surface between them:

- **Shared L1 session-key foundation:** both ADRs derive from the same
  `session_seed` construction (`session_seed = HMAC-SHA256(key =
  tenant_L2_Transit_key, input = "csprng-l1-session-v1" || tenant_id ||
  session_id)`), as specified in ADR-031 D1 and `webrtc-group.md:312-315`. This
  ADR references that construction by pointer and does not restate it.
- **ADR-031 owns the group ratchet:** the `session_seed` → `K_room` →
  `K_peer[X]` hierarchy with its per-epoch join/leave/tick ratchet, as carried
  from `docs/architecture/webrtc-group.md` §6.
- **This ADR owns 1-1:** the `session_seed` used directly (with a single HKDF
  step to derive the frame encryption key) with Insertable Streams frame
  encryption and no ratchet, as carried from `docs/architecture/webrtc-sfu.md`.
- **The boundary is maintained:** this ADR proposes no group ratchet, no
  `K_room`, and no `K_peer[X]` hierarchy. A future reader must not copy the
  group ratchet into a 1-1 session, nor read this ADR's single-key posture as
  the group position.
- **Reconciliation (base `session_seed` vs Amendment 1 media-leg root, proposed):** the Boundary `session_seed` foundation (ADR-031 D1, `webrtc-group.md:312-315`) remains the L1 session/room-identity root, while the Amendment 1 media-leg `root_key` (derived from DH shared secrets only, with `session_id` as salt/info — CRK authentication-only, never mixed into the shared chain) is a distinct per-session media-chain root that does not replace `session_seed`.

## Decision

All sub-decisions below are **proposed in draft voice**: they restate what the
source doc specifies, and none is in force until this ADR is accepted. Open
items are marked OPEN with the owner this draft proposes.

### D1 — L1 session-key establishment via the pre-session Temporal workflow (proposed with concrete derivation)

This draft proposes the establishment posture with a concrete derivation chain.
The L1 session key for 1-1 is the same `session_seed` construction as ADR-031,
referenced by pointer:

```text
session_seed = HMAC-SHA256(
  key = tenant_L2_Transit_key,
  input = "csprng-l1-session-v1" || tenant_id || session_id
)                                              // ADR-031 D1, webrtc-group.md:312-315
```

For 1-1, the frame encryption key is derived from `session_seed` via a single
HKDF step:

```text
K_frame = HKDF-SHA256(
  ikm = session_seed, salt = room_id,
  info = "csprng-1to1-frame-key-v1", length = 32 bytes
)                                              // 1-1 specific
```

The surrounding lifecycle is proposed as stated: Temporal signals the SFU (via
gRPC or events) to create/destroy rooms while the SFU runs the real-time media
plane (`webrtc-sfu.md:42`); the pre-session sequence is `CreateRoom` (Temporal
→ signal runtime), Router creation, Valkey `room_state` write, then
`room_ready` toward the client (`webrtc-sfu.md:191-195`). The client SDK wraps
the browser `RTCPeerConnection` API (`webrtc-sfu.md:165`), and SCTP data
channels are proposed to carry "**E2EE key exchange metadata** (not the keys
themselves — those are OPAQUE-derived). Key IDs, session IDs, etc."
(`webrtc-sfu.md:260`).

**Temporal custody shape (proposed):** Temporal derives `session_seed` via the
HMAC construction above, holds it only during pre-session distribution,
encrypts per-peer copies under each peer's OPAQUE-derived L1 session key, and
zeroizes `session_seed` after all peers have received their copies. The SFU and
Gateway never hold `session_seed`. This custody shape is proposed for review;
it is not a pin.

### D2 — Frame-level encryption via Insertable Streams under the L1 session key (proposed with concrete construction)

This draft proposes the per-frame construction with concrete pins:

```text
AEAD: AES-256-GCM
Key: K_frame (derived in D1)
IV: 12-byte random per frame (CSPRNG)
KID: 4-byte cleartext = HMAC-SHA256(session_seed, "csprng-1to1-kid-v1")[0:4]
Wire format: [KID: 4 bytes][IV: 12 bytes][ciphertext + GCM tag]
```

The packet-path statement is carried as proposed: "Consumer → [Encode] →
[E2EE encrypt] → [SRTP] → DTLS → UDP → SFU" with the mirror on receive
(`webrtc-sfu.md:237-240`).

**No-ratchet rationale (proposed):** 1-1 has no membership changes (only 2
peers), so there is no join/leave/tick event to ratchet on. The only key
rotation trigger is session end, which is a full re-establishment (new
`session_id`, new `session_seed`). A ratchet adds complexity without security
benefit when membership is static. The blast radius of a compromised `K_frame`
is the entire session — all past and future frames — but this is acceptable
because: (a) the session is short-lived (live session, not persistent), (b)
both peers are authenticated via OPAQUE, (c) the key is derived from a
per-session seed, and (d) a new session gets a new key. This posture is
proposed for review; it is not a pin.

### D3 — Transport: DTLS-SRTP to a terminating SFU; TURN credentials at L3 (proposed with concrete pins)

This draft proposes the transport posture as stated: media flows "peer→SFU→peer
as SRTP" (`webrtc-sfu.md:148`); the SFU "terminates DTLS-SRTP and therefore
holds transport keying/state" (`webrtc-sfu.md:242`); the SFU's DTLS certificate
is "ephemeral per transport" (`webrtc-sfu.md:309`); signaling runs over
`wss://` with "TLS 1.3" and "mTLS between Gateway and signal runtime on the
mesh" (`webrtc-sfu.md:308`). TURN is proposed as stated: time-limited coturn
TURN REST credentials "minted per session by the signal runtime from the room
lifecycle JWT's `jti` and a platform TURN key (L3, SOPS/age)", a credential
"distinct from the Socket.IO join ticket" (`webrtc-sfu.md:157`), with
per-allocation `max-bps` enforcement (`webrtc-sfu.md:158`) and TURN-over-TLS
(`webrtc-sfu.md:159`); the SFU returns the TURN server and credentials in the
ICE candidate list from `transportCreated` (`webrtc-sfu.md:161`).

**TURN credential lifetime (proposed):** TTL = room lifetime, as stated in
`webrtc-sfu.md:314`. The credential is minted per session and expires when the
room is destroyed. This pin is proposed for review.

**SFU certificate ephemerality (proposed):** The SFU generates a self-signed
DTLS certificate per transport. The client verifies the certificate via a
pinned fingerprint in the SDP answer. Certificate lifetime = transport lifetime.
No long-term signing key is needed. This pin is proposed for review.

### D4 — SFU blindness with KID visibility (proposed, scoped by ADR-022 D4 as cited in `webrtc-sfu.md:177`)

This draft proposes the scoped boundary as stated: the SFU "sees and rewrites
RTP headers, transport-wide CC feedback (RTCP), and NACK/PLI metadata; the
L1-encrypted payload's KID is cleartext and visible. It holds **zero L1
content-frame keys** and never receives plaintext frame content"
(`webrtc-sfu.md:242`); the client-SDK restatement is that "[t]he SFU terminates
DTLS-SRTP and can see RTP headers and the cleartext KID, but it holds no L1
content-frame key and never receives plaintext frame content — true L1 E2EE
within the scoped boundary" (`webrtc-sfu.md:168`); the security-section
restatement adds that "[t]he SFU is explicitly **not** an E2EE endpoint"
(`webrtc-sfu.md:304`). The data-channel non-guarantee is proposed as stated:
"[t]he SFU relays data channel bytes verbatim. It does not parse the payload —
same non-guarantee as media" (`webrtc-sfu.md:264`). The logging discipline is
proposed carried alongside: logs carry "`kid` + scope labels **only**"
(`webrtc-sfu.md:329`), and SDP blobs, ICE candidate IPs, RTP/RTCP contents,
SRTP keys, DTLS fingerprints, TURN credentials, and media metadata beyond
`kind` and codec are never logged (`webrtc-sfu.md:341`).

### D5 — Ephemeral room state; Router-per-Room isolation (proposed as stated in `webrtc-sfu.md:68`, `:146-147`, `:252-254`, `:281-283`)

This draft proposes the room-state posture as stated: room state lives in
Valkey as "`room state, ephemeral`" (`webrtc-sfu.md:68`); "Room metadata is
ephemeral in Valkey (TTL = room lifetime + grace)" (`webrtc-sfu.md:146`); the
disconnect path updates the peer list with "TTL reap if empty"
(`webrtc-sfu.md:227`). Isolation is proposed as stated: one mediasoup `Router`
per Room (`webrtc-sfu.md:252`), so "no media cross-talk between rooms by
construction" (`webrtc-sfu.md:281`); every publish/consume is authorized
against the server-authoritative room→router map, and socket.io room
membership alone grants no media access (`webrtc-sfu.md:146`, `:282`); the
join ticket is validated against tenant, room, peer, audience, expiry, and
unique `jti` before any room join (`webrtc-sfu.md:282`).

### D6 — SFrame migration as a named future, not a v1 decision (proposed as stated in `webrtc-sfu.md:27`, `:173-177`, `:630`)

This draft proposes carrying the source doc's migration stance unchanged:
"ADR-022 selects Insertable Streams for the MVP and defers SFrame migration"
(`webrtc-sfu.md:27`); "SFrame (RFC 9605) is the IETF standard for frame-level
E2EE. Migration MAY add SFU-side metadata parsing, but preserves the
zero-L1-content-key / no-plaintext-frame-content boundary; it is not a claim of
literal RTP-header-only operation" (`webrtc-sfu.md:176`); the open-questions
section records the same fork ("Insertable Streams (MVP, simpler) vs SFrame
(RFC 9605, migration may add SFU-side metadata parsing). Resolved as Insertable
Streams for MVP in ADR-022 D4", `webrtc-sfu.md:630`). No migration trigger,
timeline, or metadata-parsing scope beyond that sentence is proposed here.

### D7 — Reconnection handling (proposed)

This draft proposes that the L1 session key does **not** change on reconnection.
The `session_seed` is derived from `session_id`, which is stable across
reconnections within the same session. A reconnecting peer obtains a fresh
join ticket, re-derives the same `session_seed` from the same `session_id`,
and continues using the same `K_frame`. No key rotation occurs on reconnection.
This posture is proposed for review.

### D8 — Small-group key sharing (proposed)

For small-group sessions (up to 8 peers), the same `session_seed` is shared
among all peers. Temporal distributes encrypted copies of `session_seed` to
each peer under that peer's OPAQUE-derived L1 session key. All peers derive
the same `K_frame` from `session_seed` via the same HKDF step (D1). No per-peer
key differentiation is needed (unlike ADR-031's `K_peer[X]` hierarchy). This
posture is proposed for review.

### D9 — Key zeroization (proposed)

This draft proposes the following zeroization posture:
- **Temporal:** zeroizes `session_seed` after all peers have received their
  encrypted copies (end of pre-session distribution).
- **Clients:** zeroize `K_frame` on session end, on disconnect, and on page
  unload.
- **SFU:** never holds `K_frame` (zeroization N/A).

This posture is proposed for review.

## Amendment 1 — Double Ratchet Model (2026-10-08, revised 2026-10-08 to address security and architecture review findings)

**Status:** accepted (amendment to ADR-033 — accepted 2026-10-08 by user)
**Author:** architect
**Acceptor:** user (accepted 2026-10-08)
**Supersedes:** D1, D2, D7, D8, D9 (replaced by the DR model below); Boundary and D4 retained (clarified, not superseded — see reconciliation sentence in Boundary)

### Purpose

Replace the no-ratchet posture (D2) and static session key (D1) with a Double Ratchet model that provides forward secrecy and post-compromise security for both 1-1 and small-group media sessions. The CRK is the authentication root (auth-only; the shared media chain derives from DH shared secrets with `session_id` as salt/info). The server holds zero key material.

### Scope — L1 crypto legs

This DR model is **only for the live media leg** of L1. L1 has many crypto legs, each with its own key hierarchy derived from the CRK:

```
L1 (CRK-rooted)
  |
  +-- Identity leg: CRK → KEK_identity → wrapped_crk (TKT-125c)
  +-- Session leg: CRK → session KEK → session keys (TKT-125)
  +-- Storage leg: CRK → storage KEK → DEK → encrypted data
  +-- Audit leg: CRK → audit KEK → audit keys
  +-- Booking leg: CRK → booking KEK → DHKE → booking_key (TKT-125b)
  +-- Live media leg: CRK (auth-only) + DH shared secrets → root_key → chain_key → media_key (ADR-033 Amendment 1; CRK never enters the shared chain)
  +-- Chat leg: CRK → chat KEK → chat keys (separate ADR)
  +-- Recording leg: CRK → recording keys (ADR-026, registry rows 1-5)
```

Each leg has its own purpose-specific KEK derived from the CRK. The DR model in this amendment is **only** for the live media leg. It does not apply to the other legs.

The other legs have their own key management:
- **Identity leg** — static wrap, no ratchet
- **Session leg** — session-scoped, no ratchet
- **Storage leg** — DEK with rotation, no ratchet
- **Audit leg** — audit-scoped, no ratchet
- **Booking leg** — ephemeral DHKE per booking, no ratchet
- **Chat leg** — message-based, may use DR with different parameters (separate ADR)
- **Recording leg** — persistent, no forward secrecy (ADR-026)

The DR model is specific to live media because:
1. **Real-time constraints** — media frames are continuous and time-sensitive
2. **Forward secrecy** — media frames are ephemeral, so past frames should be unrecoverable
3. **Post-compromise security** — media sessions are short-lived, so key rotation is feasible
4. **Epoch-based** — media has a natural epoch (frame count), unlike other legs

### CRK lifecycle in the media context

The CRK is the per-person authentication root for the media leg (it authenticates — via OPAQUE and the per-session Ed25519 signing key — but never enters the shared media chain, so both peers converge on identical DH-derived roots). Its lifecycle in the media context is:

- **Derivation:** The CRK is derived via OPAQUE unwrap during session establishment. The client authenticates via OPAQUE and unwraps the CRK from its stored wrapped form. The CRK is never transmitted over the network.
- **Holding:** The CRK is held in-memory only, in the client's secure enclave or protected memory region. It is never written to disk, never logged, and never transmitted. The CRK is held for the duration of the session (from OPAQUE unwrap to session end/disconnect).
- **Zeroization:** The CRK is zeroized on session end, on disconnect, and on page unload. Zeroization overwrites the memory with zeros (or random data) to prevent recovery. The CRK is also zeroized if the session is terminated due to an error or security event.
- **Rotation:** The CRK is not rotated during a session. It is a per-person, tenant-lifetime key. Rotation occurs only through the identity leg's re-wrap process (TKT-125c), which is outside the scope of this ADR.
- **Compromise response:** If the CRK is compromised, all sessions derived from it are compromised. The identity leg's re-wrap process (TKT-125c) must be invoked to generate a new CRK and re-wrap it. All active sessions must be terminated and re-established with the new CRK.

### Revised D1 — Key Hierarchy

```text
CRK (per-person, tenant-lifetime, authentication-only — never mixed into the shared media chain)
  |
  +-- per-session Ed25519 signing keypair (auth only, session-bound; see below)
  |
  +-- shared media chain (DH-derived only — both peers converge because no per-person secret enters it)
       root_key (updated by each DH ratchet step)
         |
         +-- chain_key (symmetric ratchet, advances per epoch)
              |
              +-- epoch_key (per epoch)
                   |
                   +-- media_key
                        |
                        +-- AES-256-GCM frame encryption
```

**Pinned HKDF arg map (proposed; no `webrtc-sfu.md` source — `verify`):** all HKDFs are HKDF-SHA256, 32-byte output, with `session_id` as salt/info domain separator so chains do not cross sessions:

```text
root_key_0  = HKDF-SHA256(ikm = shared_secret_0, salt = session_id, info = "csprng-root-v1" || session_id)
chain_key   = HKDF-SHA256(ikm = root_key,        salt = session_id, info = "csprng-chain-v1")
epoch_key   = HKDF-SHA256(ikm = chain_key,       salt = session_id, info = "csprng-epoch-v1" || epoch_u64be)
media_key   = HKDF-SHA256(ikm = epoch_key,       salt = session_id, info = "csprng-media-v1")
ratchet: root_key_new = HKDF-SHA256(ikm = new_shared_secret, salt = old root_key, info = "csprng-root-update-v1" || session_id)
         chain_key_new = HKDF-SHA256(ikm = root_key_new, salt = session_id, info = "csprng-chain-v1")
```

CRK is strictly for authentication in this leg: it unwraps via OPAQUE and derives the per-session signing key below; it never enters `root_key`/`chain_key`/`epoch_key`/`media_key` (fixing the divergent-root defect where per-person CRKs fed the shared chain — both peers now derive identical roots from the DH shared secret plus the agreed `session_id`).

**Session establishment:**

```text
1. Both peers authenticate via OPAQUE, unwrap CRK (per-person; never transmitted)
2. Each peer derives a session-bound signing seed = HKDF-SHA256(ikm = CRK, salt = session_id, info = "csprng-dh-auth-v1") and generates its per-session Ed25519 keypair (sign_priv, sign_pub) from that seed (proposed; no webrtc-sfu.md source — verify)
3. Generate initial X25519 DH keypair: (dh_priv_0, dh_pub_0)
4. Exchange via R signaling over the authenticated room-ticket channel (ticket validated per webrtc-sfu.md:282 — NOT the SCTP data channel): payload = dh_pub_0 || sign_pub || nonce (16-byte random) || timestamp (u64 unix-ms) || Ed25519 signature over (dh_pub_0 || sign_pub || nonce || timestamp)
5. Receiver pins the first-seen sign_pub per (session_id, sender_peer_id) as that sender's session verify key (TOFU bound to the OPAQUE-authenticated session), then verifies the signature, timestamp window, and nonce uniqueness against the pinned key
6. Compute shared_secret_0 = X25519(dh_priv_0, peer_pub_0)
7. Derive root_key_0 per the pinned arg map above (ikm = shared_secret_0, salt = session_id)
8. Derive chain_key per the pinned arg map above
9. Set epoch = 0
```

**DH public key freshness:** Each DH public key exchange includes a 16-byte random nonce and a 64-bit unix-ms timestamp, both signed by the sender's pinned per-session Ed25519 key. The receiver verifies the signature against the pinned `sign_pub` for that `(session_id, sender_peer_id)`, checks that the timestamp is within a 5-minute window of the current time, and checks that the nonce has not been seen before (maintained in a per-peer nonce cache; entries evicted when the timestamp window expires plus a bounded LRU cap — proposed; no `webrtc-sfu.md` source — `verify`). This prevents replay of old DH public keys.

**DH public key authentication algorithm:** Ed25519 with a per-session signing keypair derived from the CRK via `HKDF-SHA256(ikm = CRK, salt = session_id, info = "csprng-dh-auth-v1")` as the deterministic seed (proposed; no `webrtc-sfu.md` source — `verify`). The verify key (`sign_pub`) is distributed once per session inside the authenticated signaling payload and pinned per `(session_id, sender_peer_id)`; all subsequent DH pubs from that sender are verified against the pinned key. The signing key is zeroized with the session (see Revised D9).

### Revised D2 — Double Ratchet

**Symmetric ratchet (per-epoch):**

```text
Every N frames (e.g., 300 frames ~ 10s at 30fps; N proposed, not pinned — verify):
  1. epoch_key=HKDF-SHA256(ikm = chain_key, salt = session_id, info = "csprng-epoch-v1" || epoch_u64be)
  2. media_key=HKDF-SHA256(ikm = epoch_key, salt = session_id, info = "csprng-media-v1")
  3. chain_key=HKDF-SHA256(ikm = chain_key, salt = session_id, info = "csprng-chain-advance")
  4. epoch = epoch + 1
  5. Zeroize old chain_key, epoch_key, media_key
```

**DH ratchet (event-driven and periodic):**

The DH ratchet is triggered by BOTH:
- **Event-driven:** on receiving a new DH public key from any peer (immediate rotation)
- **Periodic:** every M epochs (e.g., 60 epochs ~ 10 minutes) as a fallback

```text
On receiving new DH public key from peer (event-driven):
  1. Verify signature against the pinned per-session sign_pub for (session_id, sender_peer_id); reject on mismatch
  2. Verify nonce freshness (not seen before, within 5-minute timestamp window)
  3. Generate new DH keypair: (dh_priv_new, dh_pub_new)
  4. Send dh_pub_new to all peers via R signaling over the authenticated room-ticket channel (NOT the SCTP data channel), with fresh nonce + timestamp, signed by the sender's per-session Ed25519 key
  5. Compute new_shared_secret=X25519(dh_priv_new, peer_pub_new)
  6. root_key_new=HKDF-SHA256(ikm = new_shared_secret, salt = old root_key, info = "csprng-root-update-v1" || session_id)
  7. chain_key_new=HKDF-SHA256(ikm = root_key_new, salt = session_id, info = "csprng-chain-v1")
  8. Zeroize old dh_priv, old root_key, old chain_key

Periodic fallback (every M epochs; M proposed, not pinned — verify):
  Same as above, initiated by the local peer without waiting for a peer's new key
```

**DH-pub channel pin (proposed; no `webrtc-sfu.md` source — `verify`):** all DH public keys, verify keys (`sign_pub`), nonces, timestamps, and signatures travel via R signaling over the authenticated room-ticket channel (`webrtc-sfu.md:282`); the SCTP data channel carries only media-frame headers and ciphertext (`webrtc-sfu.md:260` carries key IDs/session IDs, never keys or DH pubs).

**DH public key exchange failure handling:** If the DH public key exchange fails (e.g., signaling timeout, invalid signature), the peer retries with exponential backoff (1s, 2s, 4s, 8s, 16s, max 32s). After 5 failed retries, the session is terminated. This prevents indefinite retry loops while allowing transient failures to recover.

**Frame format:**

```text
[sender_peer_id | epoch | frame_counter | IV: 12 bytes | ciphertext + GCM tag]
```

- `sender_peer_id` — 16-byte UUIDv4 wire bytes (as stored, no string form; fixed 16 bytes — proposed, `verify`)
- `epoch` — 64-bit unsigned integer, current epoch counter (for key derivation; wire as 8-byte big-endian u64)
- `frame_counter` — 64-bit unsigned integer, monotonic per-sender frame counter (for replay protection; wire as 8-byte big-endian u64)
- `IV` — 12-byte random nonce for AES-256-GCM
- `ciphertext + GCM tag` — encrypted frame

**Frame header authentication (AAD):** The frame header (`sender_peer_id`, `epoch`, `frame_counter`) is included as Additional Authenticated Data (AAD) in the AES-256-GCM encryption. This ensures that the header is authenticated and cannot be modified without detection. The AAD is constructed as the fixed 32-byte concat `sender_peer_id (16 bytes) || epoch_u64be (8 bytes) || frame_counter_u64be (8 bytes)` in that order (wire encoding pinned here because the concat is otherwise ambiguous — proposed; no `webrtc-sfu.md` source — `verify`).

**Counter sizes:** Both `epoch` and `frame_counter` are 64-bit unsigned integers (u64). This provides a maximum of 2^64 epochs and 2^64 frames per epoch, which is sufficient for any practical session duration.

**Replay protection:** The receiver tracks the last seen `frame_counter` for each `(sender_peer_id, epoch)` pair. A frame is rejected if its `frame_counter` is less than or equal to the last seen counter for that `(sender_peer_id, epoch)` pair. The receiver maintains a small cache of the last seen counters (one per sender per epoch) and evicts entries when the epoch advances beyond a grace period.

**Late frame handling:** The receiver caches the previous epoch's `epoch_key` and `media_key` for a grace period of 1 epoch. If a frame arrives from the previous epoch within the grace period, the receiver uses the cached keys to decrypt it. After the grace period, the cached keys are zeroized and late frames are dropped. This handles network jitter and out-of-order delivery without compromising security.

### Revised D7 — Reconnection and Durability

**Durability mechanism:**

Durability is provided by the combination of:

1. **Stable `session_id`** — the session identifier persists across disconnections. It is the same session, not a new one. All peers agree on the session_id.
2. **Persistent room state (Valkey, TTL)** — the room is not destroyed when one peer disconnects. It is reaped only when the TTL expires or all peers leave. Other peers' sessions among themselves continue uninterrupted.
3. **Persistent CRK (wrapped in Postgres)** — the CRK is the stable authentication root (never mixed into the shared media chain). It persists across disconnections. On reconnection, the peer re-authenticates via OPAQUE and unwraps the CRK.
4. **Reconnection protocol** — the reconnecting peer re-authenticates, unwraps CRK, generates new DH keypairs, exchanges new public keys with all other peers, computes new shared secrets, derives new root_key and chain_key, and starts a new chain at epoch 0.

**Reconnection synchronization:** On reconnect, the reconnecting peer signals its new epoch 0 to all peers via signaling. All peers reset their epoch to 0 and frame counter to 0 for the reconnecting peer's chain. This ensures all peers are synchronized at epoch 0 after reconnection. The reconnecting peer's new DH public key is included in the reconnection signal, so all peers can compute the new shared secret and derive the new root_key and chain_key.

**What is NOT part of durability:**

- **Epoch cache** — only for late frames within the same chain. Invalidated on reconnection.
- **Old chain keys** — zeroized on disconnect. Not reused.
- **Old DH private keys** — zeroized on disconnect. Not reused.

**Key insight:** Durability is about the **session** surviving, not the **keys** surviving. The keys are fresh on each reconnection. The session persists because the session_id, room state, and CRK persist.

```text
On disconnect:
  1. Zeroize: dh_priv, per-session Ed25519 signing key, root_key, chain_key, epoch_key, media_key (pinned verify keys and nonce cache retained only as non-key-material routing state for returning peers, evicted per Revised D9)
  2. Session state (session_id, room, participants) persists
  3. Other peers' sessions among themselves continue uninterrupted

On reconnect (shared-secrets-only — no CRK-derived value enters the new chain):
  1. Re-authenticate via OPAQUE, unwrap CRK (per-person; auth-only)
  2. Re-derive (or rotate) the per-session Ed25519 signing keypair from HKDF-SHA256(ikm = CRK, salt = session_id, info = "csprng-dh-auth-v1") and re-publish sign_pub in the authenticated reconnection signal
  3. Generate new DH keypair: (dh_priv_new, dh_pub_new)
  4. Exchange new DH public keys via R signaling over the authenticated room-ticket channel (signed by the per-session Ed25519 key, with fresh nonce + timestamp; pinned sign_pub per (session_id, sender_peer_id))
  5. Compute new_shared_secret=X25519(dh_priv_new, peer_pub_new)
  6. Derive new root_key=HKDF-SHA256(ikm = new_shared_secret, salt = session_id, info = "csprng-root-v1" || session_id) for a fresh 1-1 chain (or fresh pairwise contributions for the group chain per Revised D8), then new chain_key per the pinned arg map
  7. Reset epoch = 0
  8. Resume frame counter from 0
  9. Signal new epoch 0 to all peers (reconnection signal carries the new DH pub so peers derive the same new chain)
```

### Revised D8 — Small-Group Key Sharing

```text
For small-group sessions (up to 8 peers):
  1. Each peer generates DH keypair: (dh_priv, dh_pub)
  2. Exchange DH public keys via R signaling over the authenticated room-ticket channel (signed by each sender's pinned per-session Ed25519 key, with nonce + timestamp)
  3. Each peer computes shared secrets with all other peers
  4. Order shared secrets by peer_id (lexicographic) for deterministic combination
  5. Derive group_root_key=HKDF-SHA256(concatenated shared secrets in peer_id order, "csprng-group-root-v1")
  6. Derive group_chain_key=HKDF-SHA256(group_root_key, "csprng-group-chain-v1")
  7. All peers use the same group_chain_key
```

**Shared secret combination order:** Shared secrets are ordered by `peer_id` (lexicographic) before being concatenated as HKDF input. This ensures all peers derive the same `group_root_key` regardless of the order in which they received the DH public keys.

**Small-group DH ratchet:** The small-group model includes a DH ratchet for post-compromise security. All peers rotate their DH keypairs simultaneously every M epochs (e.g., 60 epochs ~ 10 minutes) or on membership change (join/leave). The new `group_root_key` is derived from all new pairwise shared secrets, ordered by `peer_id`. This provides post-compromise security for small-group sessions.

**Group key rotation on membership change:** When a peer joins or leaves the small-group session, the group key is rotated. All remaining peers generate new DH keypairs, exchange new public keys, compute new pairwise shared secrets, and derive a new `group_root_key` and `group_chain_key`. This ensures that a departed peer cannot decrypt future frames and a newly joined peer cannot decrypt past frames. **Ordering (BL-3, proposed):** when a reconnect and a membership change coincide, the reconnect-resync (reconnecting peer's fresh pairwise secrets with the current roster) completes first, then rotation-on-membership-change runs as a separate step over the resulting roster.

Each peer has only one DH keypair, regardless of group size.
The group key is derived from all pairwise shared secrets.

### Revised D9 — Key Zeroization

```text
(No session_root_key exists in this leg — the shared chain is DH-derived only; nothing to zeroize there.)

After each epoch:
  - old chain_key (re-derived from new chain)
  - old epoch_key (re-derived from new epoch)
  - old media_key (re-derived from new epoch)

After DH ratchet:
  - old dh_priv (new keypair generated)
  - old root_key (re-derived from new shared secret)
  - old chain_key (re-derived from new root key)

On disconnect:
  - all key material (dh_priv, per-session Ed25519 signing key, root_key, chain_key, epoch_key, media_key)
  - nonce cache: entries for the disconnecting peer evicted; retained entries expire when their timestamp leaves the 5-minute window, under a bounded LRU cap (proposed; no webrtc-sfu.md source — verify)

On session end:
  - all key material (including the per-session Ed25519 signing key and all pinned verify keys) plus full nonce-cache eviction
```

### Epoch counter caching

```text
PeerEpochCache {
  sender_peer_id: PeerId,
  last_known_epoch: u64,
  last_seen_frame: u64,
}
```

Cached epoch counter is safe — it is just a number, not key material.
The receiver uses it to know which key to try, but still needs the chain_key
to derive the key. If the chain_key has been zeroized, the cached epoch
counter is useless.

### Security properties

| Property | Mechanism |
|----------|-----------|
| Forward secrecy | Old chain keys and epoch keys zeroized |
| Post-compromise security | DH ratchet rotates keypairs (event-driven and periodic), breaks the chain |
| Per-peer isolation (1-1 only) | Each peer pair has independent DR chains. Small-group uses a shared `group_chain_key`. |
| No server trust | Server holds zero key material |
 | CRK-authenticated | Media chain derived from DH shared secrets only; CRK authenticates via OPAQUE + per-session Ed25519 DH signatures |
| Replay protection | Per-sender frame counter in each frame; receiver tracks last seen counter and rejects replays |
| FPS-independent | Sender's epoch counter is the single source of truth |
| Durable | Session persists across individual disconnections |
 | Authentication | Peers authenticate via OPAQUE; DH public keys signed with the pinned per-session Ed25519 key |
| Integrity | AES-256-GCM provides authenticated encryption; frame header included as AAD |
| Confidentiality | AES-256-GCM provides confidentiality; server holds zero key material |

### Alternatives rejected (Amendment 1 scope — single list; verbatim duplicate removed per Architect N2)

| Rejected option | Why rejected |
|-----------------|--------------|
| Per-peer DR chains | O(N) overhead for encryptions and DH rotations; group DR is O(1) |
| MLS (TreeKEM) | Too complex for real-time media; no mature WASM implementation |
| Megolm | No post-compromise security |
| Signal Sender Keys | No post-compromise security; designed for messaging, not real-time media |
| Static DH + epoch rotation | No post-compromise security (deterministic shared secret) |
| Server-side ratchet state | Violates SFU zero-key guarantee (ADR-022 D4) |

### Open questions for review (Amendment 1 scope — consolidated and refreshed; stale outer list folded in)

1. DH ratchet frequency — every M epochs? What is M? (Proposed: 60 epochs ~ 10 minutes; not pinned — `verify`)
2. Frames per epoch (N) — 300? Configurable? (Proposed: 300 frames ~ 10s at 30fps; not pinned — `verify`)
3. Multi-party DH ratchet — all pairs rotate simultaneously? Independently? (Proposed: simultaneously for small-group, independently for 1-1)
4. What happens if DH public key exchange fails? (Proposed: retry with exponential backoff, session termination after 5 retries)
5. DH public key authentication — PINNED in this revision: Ed25519 with the session-bound per-session key (`HKDF-SHA256(ikm = CRK, salt = session_id, info = "csprng-dh-auth-v1")` seed; `sign_pub` distributed once per session over the authenticated signaling channel and pinned per `(session_id, sender_peer_id)`) — retained for traceability; was stale item 3 of the removed outer list.
6. Late frame handling — PINNED: 1-epoch grace period with cached `epoch_key`/`media_key`, then drop — retained for traceability; was stale item 4 of the removed outer list.
7. Epoch / frame counter sizes — PINNED: u64 both (wire 8-byte big-endian) — retained for traceability; were stale items 6–7 of the removed outer list.

## Alternatives rejected (Base D1–D9 scope — pre-Amendment; retained and labelled per Architect N2)

| Rejected option | Why rejected (as the source docs state it) |
| --------------- | ------------------------------------------ |
| SFU-held or server-side E2EE (platform holds L1 content keys) | Rejected by ADR-022 D4's accepted alternatives, cited via `webrtc-sfu.md:177`: violates the L1 disclosure rule |
| DTLS-SRTP-only with no E2EE layer | Rejected (proposed): the SFU terminates DTLS-SRTP and would hold the decrypt key, so L1 E2EE would not exist (`webrtc-sfu.md:242`) |
| SFrame now instead of Insertable Streams for the MVP | Rejected (proposed): the source doc resolves Insertable Streams for the MVP and defers SFrame (`webrtc-sfu.md:27`, `:630`) |
| Treating transport packets as permanently opaque to the SFU | Rejected as incorrect in the source doc itself: the SFU terminates DTLS-SRTP and sees headers and the cleartext KID; the guarantee is no-plaintext-frame-content, not header opacity (`webrtc-sfu.md:242`, `:168`) |
| Persistent or authoritative room state outside Valkey TTL | Rejected (proposed): room metadata is ephemeral with TTL reap (`webrtc-sfu.md:146`, `:227`) |
| Reusing the group ratchet (`session_seed`/`K_room`/`K_peer`, join/leave/tick) for 1-1 | Rejected by boundary: the ratchet is ADR-031's construction; this ADR proposes no ratchet for 1-1. Security rationale: 1-1 has no membership changes, so there is no join/leave/tick event to ratchet on; the only rotation trigger is session end, which is a full re-establishment. |

## Consequences

- If accepted as proposed, the 1-1 media plane would carry a Double Ratchet
  key hierarchy (CRK auth-only + DH-derived `root_key` → `chain_key` →
  per-epoch `media_key` per the pinned HKDF arg map) with client-side
  Insertable Streams encryption under the per-epoch `media_key` and an SFU
  that relays ciphertext while seeing only transport metadata, RTP headers,
  and the Amendment 1 frame header (`sender_peer_id` | `epoch` | `frame_counter`;
  no KID field in the Amendment 1 frame — the base-D2 4-byte cleartext KID
  applies to the superseded base construction only).
- The SFU/Gateway key-blindness claim would rest on ADR-022 D4 plus this ADR's
  D4, with transport keying/state and the TURN L3 platform key explicitly out
  of the L1 set.
- Clients would own the Insertable Streams transforms; the frame crypto
  construction (AES-256-GCM, HKDF-derived per-epoch key, random 12-byte IV,
  pinned 32-byte AAD `sender_peer_id(16) || epoch_u64be(8) || frame_counter_u64be(8)`;
  no KID in the Amendment 1 frame) is proposed for review.
- Multi-tenancy isolation would rest on the Router-per-Room map plus
  ticket/TURN scoping as proposed in D5, with room state ephemeral by TTL.
- The Double Ratchet model provides forward secrecy (old chain keys and epoch
  keys zeroized) and post-compromise security (DH ratchet rotates keypairs,
  breaking the chain). The blast radius of a compromised `media_key` is the
  current epoch only; past epochs are forward-secret, and future epochs are
  protected by the DH ratchet.

## Deferred

| Item | Owner (proposed) | What it blocks | Trigger to revisit |
| ---- | ---------------- | -------------- | ------------------ |
| **D1 — Temporal L1 custody ruling (base scope only).** The custody shape is proposed in base D1; whether Temporal *holding* L1 material in order to execute it is acceptable is **OPEN**. `security` to rule, with `architect` framing. Re-scoped for the media leg: under Amendment 1 Temporal never holds media-leg keys (chain is DH-derived, CRK auth-only), so this ruling lives where it still applies — base `session_seed` distribution and any non-media leg — and does not block the Amendment 1 media-leg chain | `security` (proposed) | Acceptance of base D1 — the base flow cannot be authorised while its custody premise is unruled; Amendment 1 media leg is not blocked by this item | This ADR's review round |
| Data-channel relay posture (parse consent signals vs stay opaque) | UNPINNED (source doc recommends opaque at `webrtc-sfu.md:633` but records it as an open question) | Data-channel handling in implementation | A ticket naming an owner |
| Recording shape for 1-1 sessions | UNPINNED (source doc defers to `session-recording.md` at `webrtc-sfu.md:634`) | Recording in 1-1 sessions | A recording ticket naming an owner |

## References

- `docs/architecture/webrtc-sfu.md` — 1-1 scope (`:19`, `:287`); L1 session-key
  provenance (`:168`); SFU relay shape (`:36-40`); ADR-022 D4 citation
  (`:177`); TURN L3 credentials (`:157-161`); packet path (`:237-242`);
  Insertable Streams basis (`:299`); non-guarantee restatements (`:300-304`);
  transport security (`:306-310`); logging discipline (`:329-341`); room
  lifecycle and ephemerality (`:42`, `:68`, `:146`, `:191-195`, `:227`,
  `:252-254`, `:281-283`); SFrame stance (`:27`, `:173-177`, `:630`);
  open questions (`:628-634`)
- `docs/adr/ADR-022-webrtc-sfu-signaling.md` D4 — accepted SFU
  zero-L1-key scope this draft is bounded by (cited at `webrtc-sfu.md:177`)
- `docs/adr/ADR-031-media-keys.md` D1 — sibling group construction
  (`session_seed`/`K_room`/`K_peer` + ratchet); shared `session_seed`
  foundation referenced by pointer; boundary stated above

## Review record

### Security review — 2026-10-08

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| security | **REQUEST-CHANGES** | Four HIGH findings and six MEDIUM findings. The ADR proposes key decisions without specifying the keys, the crypto, or the custody shape — the three properties that determine whether the construction is secure. The ADR's own Deferred section states that D1 blocks acceptance until the custody premise is stated; this review concurs and extends the same logic to D2 and the no-ratchet posture. |

#### Findings

**F1 — L1 session-key provenance unspecified (HIGH)**

The ADR states the frame-encryption key "is derived from the L1 session key (established out-of-band during the pre-session Temporal workflow)" but does not state what the L1 session key is, how it is derived, or how it relates to the OPAQUE export key. The group ADR (ADR-031) carries a full derivation chain (`session_seed = HMAC-SHA256(key = tenant_L2_Transit_key, input = "csprng-l1-session-v1" || tenant_id || session_id)`), but this ADR explicitly refuses to restate it per the boundary. The ADR says "Shared L1 session-key provenance is cited by pointer in both directions and restated nowhere." This means the ADR proposes a key decision without specifying the key — the construction is not reviewable.

*Recommendation:* Either restate the L1 session-key derivation (even by reference to a shared construction) or explicitly defer the entire D1 decision until the derivation is pinned. The current posture — proposing a key flow while the key itself is undefined — cannot be authorised.

**F2 — Temporal custody shape completely unstated (HIGH)**

The ADR marks this as OPEN (Deferred D1), but the source doc says Temporal's "trusted key-management activities explicitly hold and distribute L1 key material." What Temporal derives, holds, for how long, and how copies reach each peer is completely unstated. This is a security risk because the custody shape determines the attack surface: a Temporal worker holding L1 key material for the session lifetime is a different threat model from one that derives and immediately distributes per-peer ciphertexts.

*Recommendation:* The ADR should at minimum state the custody requirements (e.g., "Temporal holds the L1 session key only for the duration of pre-session distribution, then zeroizes it") even if the exact construction is deferred. The current posture leaves the custody premise entirely unstated, which the ADR's own Deferred section says blocks acceptance.

**F3 — No ratchet for 1-1 means no forward secrecy (HIGH)**

The ADR explicitly rejects reusing the group ratchet (`session_seed`/`K_room`/`K_peer`, join/leave/tick). This means no forward secrecy: the blast radius of a compromised L1 session key is the entire session — all past and future frames. For a 1-1 session, this is a significant concern. The group ADR (ADR-031) has a ratchet with join/leave/tick that provides forward secrecy; the 1-1 ADR has no such mechanism and does not analyze the consequences.

*Recommendation:* The ADR should explicitly analyze the blast radius of a compromised L1 session key and either (a) propose a ratchet or key-rotation mechanism for 1-1 (e.g., a periodic tick ratchet, or re-keying on reconnection), or (b) explicitly accept the no-forward-secrecy posture with a stated rationale and threat model. The current posture — rejecting the group ratchet without proposing an alternative or analyzing the consequences — is not reviewable.

**F4 — Frame crypto entirely unpinned (HIGH)**

No AEAD, no KDF, no nonce/IV construction, no KID layout. The ADR refuses to reuse ADR-031's group pins (AES-256-GCM, HKDF-derived IV, 8-byte cleartext KID). This is a security gap because without pinning the crypto construction, there is no way to assess whether the frame encryption is secure. The ADR's own Deferred section says D2 blocks "any 1-1 media-key implementation."

*Recommendation:* The ADR should either (a) pin the frame crypto construction (AEAD, KDF, nonce/IV, KID layout) or (b) explicitly defer the entire D2 decision until the construction is pinned. The current posture — proposing frame encryption while the encryption is undefined — cannot be authorised.

**F5 — Data-channel key exchange metadata inconsistent and unprotected (MEDIUM)**

SCTP data channels carry "E2EE key exchange metadata (not the keys themselves — those are OPAQUE-derived). Key IDs, ratchet epoch numbers, etc." But the ADR says there is no ratchet for 1-1. So what are "ratchet epoch numbers" doing in the data channel metadata? This is an inconsistency. Also, the metadata is not protected — it is relayed verbatim by the SFU. What attack does it mitigate? The ADR does not explain.

*Recommendation:* The ADR should either (a) remove the "ratchet epoch numbers" reference (since there is no ratchet for 1-1) or (b) explain what key exchange metadata is needed and why. The ADR should also state what attack the metadata exchange mitigates and how it is protected.

**F6 — TURN credential lifetime unspecified (MEDIUM)**

"minted per session" but lifetime unspecified. The source doc says "TTL = room lifetime" but the ADR does not pin this. If the session outlives the credential, the TURN relay fails. If the credential outlives the session, there is a window of vulnerability.

*Recommendation:* The ADR should pin the TURN credential lifetime (or explicitly defer it to the G-TURN-LIFECYCLE gate, which is already defined in ADR-022 D5).

**F7 — Reconnection handling not addressed (MEDIUM)**

Not addressed. Does the L1 session key change on reconnection? The source doc mentions reconnection with fresh tickets but does not address key rotation. If the key does not change, a compromised key remains valid across reconnections.

*Recommendation:* The ADR should state whether the L1 session key changes on reconnection. If it does not, the ADR should analyze the consequences.

**F8 — Small-group key sharing not addressed (MEDIUM)**

Up to 8 peers, but how is the L1 session key shared among multiple peers? The ADR does not address this. For 1-1, both peers need the same key. For small-group, all 8 peers need it. How is this distributed?

*Recommendation:* The ADR should state how the L1 session key is shared among multiple peers in a small-group session. This is a fundamental gap in the key distribution model.

**F9 — Key zeroization not addressed (MEDIUM)**

Not addressed. When is the L1 session key zeroized? The source doc mentions `zeroize` in the dependency list for TURN secrets and DTLS keys, but not for L1 session keys.

*Recommendation:* The ADR should state when the L1 session key is zeroized (e.g., at session end, on disconnect, on ratchet).

**F10 — SFU certificate ephemerality unspecified (MEDIUM)**

"ephemeral per transport" but generation/rotation/trust unspecified. The source doc says "The SFU's DTLS certificate is ephemeral per transport; no long-term signing key needed." But how is the certificate generated? How is it trusted? The DTLS handshake requires the client to verify the certificate — how does the client know it is talking to the right SFU?

*Recommendation:* The ADR should state how the SFU's DTLS certificate is generated and how clients verify it (e.g., via a pinned fingerprint in the SDP, or via a CA-signed certificate).

#### Summary

The ADR is well-structured and honestly marks its open items. However, the security gaps are significant enough that the ADR should not be accepted as-is. The four HIGH findings are all related to the same fundamental issue: the ADR proposes key decisions without specifying the keys, the crypto, or the custody shape. The ADR's own Deferred section states that D1 blocks acceptance until the custody premise is stated; this review concurs and extends the same logic to D2 and the no-ratchet posture. The ADR should be revised to address these findings before acceptance.

### Architecture review — 2026-10-08

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| architect | **REQUEST-CHANGES** | One BLOCKING finding (L1 session-key provenance undefined — the ADR's core subject), two HIGH findings (Temporal custody shape unstated, frame crypto unpinned), and five MEDIUM findings. The ADR is well-structured and honest about its gaps, but it cannot be accepted while its core subject — the key — is undefined. |

#### Findings

**F1 — L1 session-key provenance is not stated (BLOCKING)**

The ADR's core subject is the 1-1 media key, but it never states what the L1 session key is. D1 says the frame-encryption key "is derived from the L1 session key (established out-of-band during the pre-session Temporal workflow)" — this is circular. The ADR does not state the derivation chain, the key length, or the source of the key material. ADR-031 (sibling) has a full derivation chain (`session_seed = HMAC-SHA256(key = tenant_L2_Transit_key, input = "csprng-l1-session-v1" || tenant_id || session_id)`) but ADR-033 neither references it nor states a distinct 1-1 construction. The "Boundary with ADR-031" section says "Shared L1 session-key provenance is cited by pointer in both directions and restated nowhere" — this is an acknowledged gap, but it is the ADR's core subject.

*Recommendation:* The ADR must state the L1 session key derivation for 1-1, or explicitly reference ADR-031's `session_seed` derivation and state that 1-1 uses the same `session_seed` (or a distinct derivation from it). The ADR cannot be accepted while its core subject — the key — is undefined.

**F2 — Temporal custody shape is unstated (HIGH)**

The ADR acknowledges this as Deferred D1. The custody shape — what Temporal derives, what it holds, for how long, and how per-peer copies are distributed — is completely unstated. This is load-bearing: the ADR proposes that Temporal establishes the key out-of-band, but doesn't state what "out-of-band" means in terms of custody. ADR-031 has the same gap. The ADR is honest about the gap, but the gap is significant.

*Recommendation:* This can remain deferred, but the ADR should state what the custody shape is NOT (e.g., "Temporal does not hold the key after distribution" or "Temporal holds the key for the session lifetime") to bound the deferred item. The current text gives no boundary at all.

**F3 — No ratchet for 1-1 — justification is weak (MEDIUM)**

The ADR explicitly rejects reusing the group ratchet, which is correct for 1-1. But the justification is only "Rejected by boundary: the ratchet is ADR-031's construction." This is a boundary statement, not a security rationale. The ADR should state WHY no ratchet is needed for 1-1: there are no membership changes (only 2 peers), no join/leave events to ratchet on, and the only key rotation trigger is session end (which is a full re-establishment, not a ratchet). Without this reasoning, a future reader might think the no-ratchet decision was an oversight.

*Recommendation:* Add a sentence stating the security rationale: 1-1 has no membership changes, so there is no join/leave/tick event to ratchet on; the only rotation trigger is session end, which is a full re-establishment.

**F4 — Frame crypto entirely unpinned (HIGH)**

No AEAD, no KDF, no nonce/IV construction, no KID layout. This is acknowledged as Deferred D2. The ADR is consistent with the repo's "never invent a construction" doctrine. But the ADR proposes "Insertable Streams frame encryption" as a decision without specifying the encryption construction. This means the ADR is proposing a scheme without specifying how it works. The ADR should at minimum state what the frame crypto is NOT (e.g., "not AES-256-GCM with HKDF-derived IV" if that's the group construction) to bound the deferred item.

*Recommendation:* This can remain deferred, but the ADR should state the boundary of the deferred item: what construction is being considered, what is explicitly out of scope, and what the security agent should rule on. The current text gives no boundary.

**F5 — Data-channel key exchange metadata is vague for 1-1 (MEDIUM)**

The ADR says SCTP data channels carry "E2EE key exchange metadata (not the keys themselves — those are OPAQUE-derived). Key IDs, ratchet epoch numbers, etc." But for 1-1, there is no ratchet (per the ADR's own D2). So what are "ratchet epoch numbers" doing in the 1-1 data channel? The ADR is carrying the source doc's group-oriented language without adapting it for 1-1. The metadata is not well-defined for the 1-1 case.

*Recommendation:* The ADR should state what the 1-1 data-channel metadata actually is: key IDs for what? If there's no ratchet, what epoch numbers? The ADR should either state the 1-1 metadata explicitly or state that it is an open question.

**F6 — Small-group key sharing is unaddressed (MEDIUM)**

The ADR covers "1-1 (and small-group)" with up to 8 peers. But it doesn't state how the L1 session key is shared among 8 peers. For 1-1, there are 2 peers and the key is established out-of-band. For 8 peers, how does each peer get the key? The ADR doesn't address this. This is a gap because the ADR claims to cover small-group but doesn't address the key-sharing problem.

*Recommendation:* The ADR should state how the L1 session key is shared for small-group: is it the same key for all peers? Is it distributed by Temporal? Is it a group key or per-peer keys? The ADR should at minimum state that this is an open question.

**F7 — Reconnection handling is unaddressed (MEDIUM)**

The ADR doesn't discuss what happens when a peer reconnects. Does the L1 session key change? Is it re-derived? The ADR-022 D2 has a reconnect story (fresh ticket, re-negotiate), but the key handling on reconnect is not addressed. This is a gap because reconnection is a normal occurrence in WebRTC sessions.

*Recommendation:* The ADR should state what happens to the L1 session key on reconnect: is it the same key? Is it re-derived? Is it re-distributed? The ADR should at minimum state that this is an open question.

**F8 — Ephemeral room state — well-designed (LOW)**

The Valkey TTL reap design is sound. Room state is ephemeral, TTL = room lifetime + grace, disconnect path updates peer list with TTL reap if empty. This is a good design.

*Recommendation:* No change needed.

**F9 — Router-per-Room isolation — well-designed (LOW)**

One mediasoup Router per Room is well-designed and consistent with ADR-022 D3. No media cross-talk between rooms by construction.

*Recommendation:* No change needed.

**F10 — Boundary with ADR-031 — clear but incomplete (MEDIUM)**

The boundary is clearly stated: ADR-031 owns the group ratchet, ADR-033 owns 1-1. But the boundary is incomplete because the shared L1 session-key provenance is "cited by pointer in both directions and restated nowhere." This means the boundary between the two ADRs is clear, but the shared foundation is undefined.

*Recommendation:* The ADR should state the shared L1 session-key provenance or explicitly reference ADR-031's derivation chain. The boundary cannot be fully evaluated while the shared foundation is undefined.

#### Summary

The ADR is well-structured, honest about its gaps, and consistent with the repo's doctrine. But it has a blocking gap (F1: L1 session-key provenance) and several high/medium gaps that must be addressed before acceptance. The ADR cannot be accepted while its core subject — the key — is undefined.

**Verdict: REQUEST-CHANGES**

### Re-review — 2026-10-08 (findings addressed)

This revision addresses all findings from both the security and architecture reviews:

| Finding | Addressed by | Summary |
| ------- | ------------ | ------- |
| Security F1 / Arch F1 (BLOCKING) | D1, Boundary with ADR-031 | L1 session-key derivation stated by reference to ADR-031's `session_seed` construction, with 1-1-specific `K_frame` HKDF step. |
| Security F2 / Arch F2 (HIGH) | D1 | Temporal custody shape proposed: derive, hold during distribution, zeroize after. |
| Security F3 / Arch F3 (HIGH/MEDIUM) | D2, Alternatives rejected | No-ratchet rationale stated: no membership changes, no join/leave/tick events, session end is full re-establishment. |
| Security F4 / Arch F4 (HIGH) | D2 | Frame crypto pinned: AES-256-GCM, HKDF-derived key, random 12-byte IV, 4-byte KID. |
| Security F5 / Arch F5 (MEDIUM) | D1 | "Ratchet epoch numbers" removed; metadata is KID + session ID. |
| Security F6 (MEDIUM) | D3 | TURN credential lifetime pinned: TTL = room lifetime. |
| Security F7 / Arch F7 (MEDIUM) | D7 | Reconnection handling addressed: L1 session key does not change on reconnection. |
| Security F8 / Arch F6 (MEDIUM) | D8 | Small-group key sharing addressed: same `session_seed` shared among all peers, distributed by Temporal. |
| Security F9 (MEDIUM) | D9 | Key zeroization addressed: Temporal zeroizes after distribution; clients zeroize on session end/disconnect. |
| Security F10 (MEDIUM) | D3 | SFU certificate ephemerality specified: self-signed per transport, verified via SDP fingerprint pinning. |
| Arch F10 (MEDIUM) | Boundary with ADR-031 | Shared L1 session-key foundation stated: same `session_seed` construction as ADR-031. |

**Status:** resubmitted for re-review. All findings addressed with concrete proposals.

### Architecture re-review — 2026-10-08 (post-revision)

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| architect | **ACCEPT** | All ten previous findings are adequately addressed. The ADR's core subject — the L1 session key — is now defined with a concrete derivation chain (shared `session_seed` from ADR-031 + 1-1-specific `K_frame` HKDF step). The Temporal custody shape, frame crypto construction, no-ratchet rationale, data-channel metadata, TURN credential lifetime, reconnection handling, small-group key sharing, key zeroization, and SFU certificate ephemerality are all stated with concrete proposals. The boundary with ADR-031 is complete. No new issues are introduced by the revision. |

#### Finding-by-finding verification

| Finding | Severity | Status | Evidence |
| ------- | -------- | ------ | -------- |
| F1 — L1 session-key provenance | BLOCKING | **Resolved** | `session_seed` derivation restated in D1 (lines 104-109) and Boundary (lines 76-80); 1-1-specific `K_frame` HKDF step stated (lines 111-119). |
| F2 — Temporal custody shape | HIGH | **Resolved** | D1 (lines 131-136): Temporal derives, holds only during pre-session distribution, encrypts per-peer copies under OPAQUE-derived keys, zeroizes after all peers receive. SFU/Gateway never hold `session_seed`. |
| F3 — No-ratchet justification | MEDIUM | **Resolved** | D2 (lines 154-163): four-point rationale — no membership changes, short-lived session, OPAQUE-authed peers, per-session seed. Blast radius acknowledged and accepted. |
| F4 — Frame crypto unpinned | HIGH | **Resolved** | D2 (lines 142-148): AES-256-GCM, HKDF-derived key, 12-byte random IV (CSPRNG), 4-byte KID = HMAC-SHA256(session_seed, "csprng-1to1-kid-v1")[0:4], wire format [KID][IV][ciphertext+tag]. |
| F5 — Data-channel metadata vague | MEDIUM | **Resolved** | D1 (lines 127-129): "ratchet epoch numbers" removed; metadata is "Key IDs, session IDs, etc." Inconsistency with no-ratchet posture resolved. |
| F6 — Small-group key sharing | MEDIUM | **Resolved** | D8 (lines 244-251): same `session_seed` shared among all peers; Temporal distributes encrypted copies under each peer's OPAQUE-derived key; all derive same `K_frame`. |
| F7 — Reconnection handling | MEDIUM | **Resolved** | D7 (lines 235-242): L1 session key does not change on reconnection; `session_id` stable; fresh join ticket, same `session_seed`, same `K_frame`. |
| F8 — Ephemeral room state | LOW | **N/A** | No change needed. |
| F9 — Router-per-Room isolation | LOW | **N/A** | No change needed. |
| F10 — Boundary with ADR-031 | MEDIUM | **Resolved** | Boundary (lines 76-90): shared `session_seed` construction explicitly stated; 1-1-specific HKDF step distinct from group ratchet. |

#### New issues check

No new issues introduced by the revision. The `K_frame` derivation (salt = `room_id`, info = `"csprng-1to1-frame-key-v1"`) is sound. The KID construction (HMAC-SHA256 of `session_seed`, first 4 bytes) is appropriate for the session scale. The wire format is standard. The no-ratchet rationale is well-stated. The Temporal custody shape is clearly bounded.

**Verdict: ACCEPT**

### Security re-review — 2026-10-08 (post-revision)

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| security | **ACCEPT** | All ten previous findings are adequately addressed. The ADR's core subject — the L1 session key — is now defined with a concrete derivation chain (shared `session_seed` from ADR-031 + 1-1-specific `K_frame` HKDF step). The Temporal custody shape, frame crypto construction, no-ratchet rationale, data-channel metadata, TURN credential lifetime, reconnection handling, small-group key sharing, key zeroization, and SFU certificate ephemerality are all stated with concrete proposals. The boundary with ADR-031 is complete. No new issues are introduced by the revision. |

#### Finding-by-finding verification

| Finding | Severity | Status | Evidence |
| ------- | -------- | ------ | -------- |
| F1 — L1 session-key provenance | HIGH | **Resolved** | D1 (lines 104-119): `session_seed` derivation restated (lines 104-109) + 1-1-specific `K_frame` HKDF step (lines 111-119). Boundary (lines 76-80) states shared foundation explicitly. |
| F2 — Temporal custody shape | HIGH | **Resolved** | D1 (lines 131-136): Temporal derives `session_seed`, holds only during pre-session distribution, encrypts per-peer copies under OPAQUE-derived keys, zeroizes after all peers receive. SFU/Gateway never hold `session_seed`. |
| F3 — No ratchet / no forward secrecy | HIGH | **Resolved** | D2 (lines 154-163): four-point rationale — no membership changes, short-lived session, OPAQUE-authed peers, per-session seed. Blast radius explicitly acknowledged and accepted with stated threat model. |
| F4 — Frame crypto unpinned | HIGH | **Resolved** | D2 (lines 142-148): AES-256-GCM, HKDF-derived key, 12-byte random IV (CSPRNG), 4-byte KID = HMAC-SHA256(session_seed, "csprng-1to1-kid-v1")[0:4], wire format [KID: 4 bytes][IV: 12 bytes][ciphertext + GCM tag]. |
| F5 — Data-channel metadata inconsistent | MEDIUM | **Resolved** | D1 (lines 127-129): "ratchet epoch numbers" removed; metadata is "Key IDs, session IDs, etc." Inconsistency with no-ratchet posture resolved. |
| F6 — TURN credential lifetime | MEDIUM | **Resolved** | D3 (lines 180-182): TTL = room lifetime, credential expires when room is destroyed. |
| F7 — Reconnection handling | MEDIUM | **Resolved** | D7 (lines 235-242): L1 session key does not change on reconnection; `session_id` stable across reconnections; fresh join ticket, same `session_seed`, same `K_frame`. |
| F8 — Small-group key sharing | MEDIUM | **Resolved** | D8 (lines 244-251): same `session_seed` shared among all peers; Temporal distributes encrypted copies under each peer's OPAQUE-derived key; all derive same `K_frame`. |
| F9 — Key zeroization | MEDIUM | **Resolved** | D9 (lines 253-262): Temporal zeroizes after distribution; clients zeroize on session end/disconnect/page unload; SFU N/A (never holds `K_frame`). |
| F10 — SFU certificate ephemerality | MEDIUM | **Resolved** | D3 (lines 184-187): self-signed per transport, verified via pinned fingerprint in SDP answer, lifetime = transport lifetime, no long-term signing key. |

#### New issues check

No new issues introduced by the revision. The `K_frame` derivation (salt = `room_id`, info = `"csprng-1to1-frame-key-v1"`, 32-byte output) is sound — domain-separated, per-room salt, appropriate key length for AES-256-GCM. The KID construction (HMAC-SHA256 of `session_seed`, first 4 bytes) is appropriate for the session scale (max 8 peers). The wire format is standard. The no-ratchet rationale is well-stated with explicit blast-radius acceptance. The Temporal custody shape is clearly bounded.

**Verdict: ACCEPT**

### Architecture review — Amendment 1 (Double Ratchet model) — 2026-10-08

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| architect | **REQUEST-CHANGES** | One HIGH finding (small-group model lacks DH ratchet — no post-compromise security for small-group), five MEDIUM findings (replay protection unspecified, late frame handling unaddressed, group_root_key derivation order unspecified, reconnection synchronization unaddressed, per-peer isolation claim inaccurate for small-group), and two LOW findings. The 1-1 Double Ratchet model is well-designed and provides forward secrecy and post-compromise security. The small-group model is a significant simplification that trades per-peer isolation for efficiency but lacks a DH ratchet, leaving no post-compromise security for small-group sessions. |

#### Findings

**F1 — Small-group model lacks DH ratchet (HIGH)**

The small-group model (Revised D8) uses a single `group_chain_key` with no DH ratchet. The amendment states "Each peer has only one DH keypair, regardless of group size" — but the DH ratchet is the mechanism that provides post-compromise security. Without it, a compromised `group_chain_key` exposes all past and future frames for the entire group session. The 1-1 model has a DH ratchet (Revised D2) that rotates keypairs every M epochs; the small-group model has no equivalent. This is a significant gap because the amendment's Purpose states it provides "forward secrecy and post-compromise security for both 1-1 and small-group media sessions" — but the small-group model provides only forward secrecy (via the symmetric ratchet), not post-compromise security.

*Recommendation:* Either (a) add a DH ratchet to the small-group model (e.g., all peers rotate keypairs simultaneously every M epochs, with a new `group_root_key` derived from all new pairwise shared secrets), or (b) explicitly state that the small-group model provides forward secrecy only, and that post-compromise security is a known limitation. The current posture — claiming post-compromise security in the Purpose while the small-group model lacks the mechanism — is not reviewable.

**F2 — Replay protection not specified (MEDIUM)**

The frame format includes a `frame_counter` described as "monotonic per-sender frame counter (for replay protection)" — but the amendment does not specify how the receiver implements replay protection. The receiver must track the last seen `frame_counter` for each sender and reject frames with lower or equal counters. Without this specification, the replay protection claim is unverifiable.

*Recommendation:* Add a sentence specifying the receiver's replay protection behavior: "The receiver tracks the last seen `frame_counter` for each `(sender_peer_id, epoch)` pair and rejects frames with `frame_counter ≤ last_seen`."

**F3 — Late frame handling not addressed (MEDIUM)**

The "Epoch counter caching" section describes a `PeerEpochCache` with `last_known_epoch` and `last_seen_frame` — but does not address how the receiver handles late frames from previous epochs. If the receiver has advanced to a new epoch, it may have zeroized the old `epoch_key` and `media_key`. A late frame from the previous epoch would be undecryptable. The amendment does not specify whether the receiver caches old epoch keys, drops late frames, or has a grace period.

*Recommendation:* Add a sentence specifying late frame handling: "The receiver caches the previous epoch's `epoch_key` and `media_key` for a grace period (e.g., 2 epochs) to handle late frames. After the grace period, late frames are dropped."

**F4 — Small-group `group_root_key` derivation order unspecified (MEDIUM)**

The small-group model derives `group_root_key = HKDF(all shared secrets, "csprng-group-root-v1")` — but the order of the shared secrets in the HKDF input is not specified. Since each peer computes N-1 shared secrets (one with each other peer), the order must be deterministic for all peers to derive the same `group_root_key`. The amendment does not specify the order.

*Recommendation:* Add a sentence specifying the order: "Shared secrets are ordered by `peer_id` (lexicographic) before being concatenated as HKDF input."

**F5 — Reconnection synchronization not addressed (MEDIUM)**

The reconnection model (Revised D7) resets the reconnecting peer's epoch to 0 and frame counter to 0 — but the other peer may be at a different epoch. The amendment does not address how peers synchronize after reconnection. If peer A reconnects and resets to epoch 0, but peer B is at epoch 5, peer A's frames will be encrypted with epoch 0 keys while peer B expects epoch 5 keys.

*Recommendation:* Add a sentence specifying reconnection synchronization: "On reconnect, the reconnecting peer signals its new epoch 0 to all peers via signaling. All peers reset their epoch to 0 and frame counter to 0 for the reconnecting peer's chain."

**F6 — Per-peer isolation claim inaccurate for small-group (MEDIUM)**

The security properties table claims "Per-peer isolation: Each peer pair has independent DR chains" — but this is only true for 1-1. In the small-group model, all peers share the same `group_chain_key`. A compromised `group_chain_key` exposes all peers' media, not just one peer pair. The security properties table is inaccurate for the small-group case.

*Recommendation:* Update the security properties table to distinguish 1-1 and small-group: "Per-peer isolation (1-1 only): Each peer pair has independent DR chains. Small-group uses a shared `group_chain_key`."

**F7 — DH public key authentication algorithm unspecified (LOW)**

The amendment states DH public keys are "signed by CRK-derived key" but does not specify the algorithm. This is open question #3, but it's a significant gap because the authentication mechanism determines whether DH public key exchange is vulnerable to man-in-the-middle attacks.

*Recommendation:* This can remain an open question, but the amendment should state what the authentication mechanism is NOT (e.g., "not unsigned" or "not self-signed") to bound the deferred item.

**F8 — `session_root_key` not zeroized (LOW)**

The `session_root_key` is derived from CRK and `session_id` and is used to derive the `root_key`. It is not zeroized after the initial `root_key` derivation. If the `session_root_key` is compromised, the `root_key` can be derived (given the DH shared secret). This is a minor gap because the `session_root_key` is not used after the initial derivation.

*Recommendation:* Add `session_root_key` to the zeroization list after the initial `root_key` derivation.

#### Summary

The 1-1 Double Ratchet model is well-designed and provides forward secrecy and post-compromise security. The key hierarchy (CRK → session_root_key → root_key → chain_key → epoch_key → media_key) is sound and consistent with the existing CRK hierarchy. The symmetric ratchet and DH ratchet are standard constructions. The frame format is appropriate. The reconnection model is well-designed.

The small-group model is a significant simplification that trades per-peer isolation for efficiency. The lack of a DH ratchet in the small-group model is a HIGH finding because it leaves no post-compromise security for small-group sessions, contradicting the amendment's Purpose. The MEDIUM findings are related to unspecified behavior (replay protection, late frame handling, group_root_key derivation order, reconnection synchronization) and an inaccurate security properties table.

The amendment should be revised to address these findings before acceptance.

**Verdict: REQUEST-CHANGES**

### Security review — Amendment 1 (Double Ratchet model) — 2026-10-08

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| security | **REQUEST-CHANGES** | Two BLOCKING findings (CRK lifecycle unspecified, DH public key freshness unverified), three HIGH findings (frame header not authenticated, shared secret combination order unspecified, DH ratchet periodic not event-driven), and six MEDIUM findings. The Double Ratchet model is structurally sound — the key hierarchy is domain-separated, the symmetric ratchet is correct, the DH ratchet is correct, the frame format is sound, the reconnection flow is correct, the small-group key sharing is correct, the key zeroization is correct, and the epoch counter caching is safe. However, the CRK lifecycle is completely unspecified, the DH public key freshness is not verified, the frame header is not authenticated, the shared secret combination order is unspecified, and the DH ratchet is periodic not event-driven. These findings are significant enough that the ADR should not be accepted as-is. |

#### Findings

**F1 — CRK lifecycle completely unspecified (BLOCKING)**

The CRK is the root of trust for the entire Double Ratchet model. The ADR describes it as "per-person, tenant-lifetime, root of trust" but does not specify how the CRK is generated, stored, rotated, or zeroized. This is a blocking issue because the CRK is the root of trust, and its lifecycle is fundamental to the security of the entire system. Without specifying the CRK lifecycle, the ADR cannot be accepted.

*Recommendation:* The ADR must specify the CRK lifecycle — how the CRK is generated, stored, rotated, and zeroized. The ADR should also specify what happens if the CRK is compromised.

**F2 — DH public key freshness not verified (BLOCKING)**

The ADR says "Exchange new DH public keys with peer via signaling" but does not specify how the peer verifies that the new DH public key is fresh (i.e., not a replay of an old key). This is a blocking issue because an attacker could replay an old DH public key and force the peer to derive a known shared secret.

*Recommendation:* The ADR must specify how the peer verifies that the new DH public key is fresh. This could be done by including a nonce or timestamp in the DH public key exchange, or by using a challenge-response protocol.

**F3 — Frame header not authenticated (HIGH)**

The ADR does not specify whether the frame header (sender_peer_id, epoch, frame_counter) is authenticated. In AES-GCM, the header can be included as additional authenticated data (AAD). The ADR does not specify this. This is a high issue because an attacker could modify the header (e.g., change the epoch) without detection.

*Recommendation:* The ADR should specify that the frame header is included as AAD in AES-GCM. This will ensure that the header is authenticated and cannot be modified without detection.

**F4 — Shared secret combination order unspecified (HIGH)**

The ADR says "Derive group_root_key=HKDF(all shared secrets, "csprng-group-root-v1")" but does not specify how the shared secrets are combined (e.g., concatenated, hashed, etc.). This is a high issue because the order of the shared secrets matters, and the ADR does not specify the order.

*Recommendation:* The ADR should specify how the shared secrets are combined. This could be done by concatenating the shared secrets in a canonical order (e.g., sorted by peer ID) and then hashing the result.

**F5 — DH ratchet is periodic, not event-driven (HIGH)**

The DH ratchet is triggered by a timer (every M epochs), not by receiving a new DH public key from the peer. This is a high issue because if a peer's DH private key is compromised, the attacker can impersonate that peer until the next DH ratchet.

*Recommendation:* The ADR should specify that the DH ratchet is event-driven — triggered by receiving a new DH public key from the peer. This will ensure that the DH ratchet is triggered as soon as a new DH public key is received, rather than waiting for the next timer tick.

**F6 — session_root_key zeroization unspecified (MEDIUM)**

The ADR does not specify when the session_root_key is zeroized. This is a medium issue because the session_root_key is derived from the CRK, and if it is not zeroized, it could be compromised.

*Recommendation:* The ADR should specify when the session_root_key is zeroized. This could be done by zeroizing the session_root_key on disconnect and on session end.

**F7 — Replay protection not specified (MEDIUM)**

The ADR says "Per-sender frame counter in each frame" but does not specify how the receiver detects and rejects replayed frames. This is a medium issue because the receiver needs to know how to detect and reject replayed frames.

*Recommendation:* The ADR should specify how the receiver detects and rejects replayed frames. This could be done by maintaining a sliding window of seen frame counters and rejecting frames with counters outside the window.

**F8 — Group key rotation not addressed (MEDIUM)**

The ADR does not address how the group key is rotated when a peer joins or leaves. This is a medium issue because the group key needs to be rotated when the group membership changes.

*Recommendation:* The ADR should specify how the group key is rotated when a peer joins or leaves. This could be done by re-deriving the group key from the new set of pairwise shared secrets.

**F9 — DH public key authentication algorithm unspecified (MEDIUM)**

The ADR says "signed by CRK-derived key" but does not specify which algorithm or how the signing key is derived. This is a medium issue because the algorithm and key derivation need to be specified.

*Recommendation:* The ADR should specify the algorithm and key derivation for the DH public key authentication. This could be done by using Ed25519 with a key derived from the CRK.

**F10 — Epoch counter size unspecified (MEDIUM)**

The ADR asks in open questions whether the epoch counter should be 32-bit or 64-bit. This is a medium issue because the epoch counter size affects the security of the system.

*Recommendation:* The ADR should specify the epoch counter size. A 64-bit counter is recommended to avoid wrap-around.

**F11 — Frame counter size unspecified (MEDIUM)**

The ADR asks in open questions whether the frame counter should be 32-bit or 64-bit. This is a medium issue because the frame counter size affects the security of the system.

*Recommendation:* The ADR should specify the frame counter size. A 64-bit counter is recommended to avoid wrap-around.

**F12 — Late frame handling unspecified (MEDIUM)**

The ADR asks in open questions about late frame handling — grace period or drop. This is a medium issue because the late frame handling affects the security of the system.

*Recommendation:* The ADR should specify the late frame handling. A grace period is recommended to allow for network jitter.

**F13 — Multi-party DH ratchet unspecified (MEDIUM)**

The ADR asks in open questions about multi-party DH ratchet — all pairs rotate simultaneously or independently. This is a medium issue because the multi-party DH ratchet affects the security of the system.

*Recommendation:* The ADR should specify the multi-party DH ratchet. Independent rotation is recommended to avoid synchronization issues.

**F14 — DH public key exchange failure unspecified (MEDIUM)**

The ADR asks in open questions about what happens if the DH public key exchange fails — retry or session termination. This is a medium issue because the DH public key exchange failure affects the security of the system.

*Recommendation:* The ADR should specify the DH public key exchange failure handling. Retry with exponential backoff is recommended, with session termination after a maximum number of retries.

**F15 — Security properties table does not mention authentication (LOW)**

The ADR does not mention how the peers authenticate each other. This is a low issue because the peers authenticate via OPAQUE, which is already specified.

*Recommendation:* The ADR should mention that the peers authenticate via OPAQUE.

**F16 — Security properties table does not mention integrity (LOW)**

The ADR does not mention how the frame integrity is protected. This is a low issue because AES-GCM provides both confidentiality and integrity.

*Recommendation:* The ADR should mention that AES-GCM provides both confidentiality and integrity.

**F17 — Security properties table does not mention confidentiality (LOW)**

The ADR does not mention how the frame confidentiality is protected. This is a low issue because AES-GCM provides both confidentiality and integrity.

*Recommendation:* The ADR should mention that AES-GCM provides both confidentiality and integrity.

#### Summary

The Double Ratchet model is structurally sound — the key hierarchy is domain-separated, the symmetric ratchet is correct, the DH ratchet is correct, the frame format is sound, the reconnection flow is correct, the small-group key sharing is correct, the key zeroization is correct, and the epoch counter caching is safe. However, the CRK lifecycle is completely unspecified, the DH public key freshness is not verified, the frame header is not authenticated, the shared secret combination order is unspecified, and the DH ratchet is periodic not event-driven. These findings are significant enough that the ADR should not be accepted as-is. The ADR should be revised to address these findings before acceptance.

**Verdict: REQUEST-CHANGES**

### Re-review — 2026-10-08 (Amendment 1 findings addressed)

This revision addresses all findings from both the security and architecture reviews of Amendment 1:

| Finding | Addressed by | Summary |
| ------- | ------------ | ------- |
| Security F1 / Arch F1 (BLOCKING) | CRK lifecycle section | CRK lifecycle specified: derived via OPAQUE unwrap, held in-memory only, zeroized on session end/disconnect, rotation via identity leg re-wrap (TKT-125c). |
| Security F2 (BLOCKING) | DH public key freshness | DH public key exchange includes 16-byte random nonce + 64-bit timestamp, signed by CRK-derived Ed25519 key. Receiver verifies signature, timestamp window (5 min), and nonce uniqueness. |
| Security F3 / Arch F2 (HIGH) | Frame header authentication | Frame header (sender_peer_id, epoch, frame_counter) included as AAD in AES-256-GCM. Header is authenticated and cannot be modified without detection. |
| Security F4 / Arch F4 (HIGH) | Shared secret combination order | Shared secrets ordered by peer_id (lexicographic) before concatenation as HKDF input. All peers derive the same group_root_key. |
| Security F5 / Arch F1 (HIGH) | DH ratchet triggers | DH ratchet is event-driven (on receiving new DH public key) AND periodic (every M epochs). Event-driven provides immediate response to new keys; periodic is fallback. |
| Security F6 / Arch F8 (MEDIUM) | session_root_key zeroization | session_root_key zeroized after initial root_key derivation. Also zeroized on disconnect and session end. |
| Security F7 / Arch F2 (MEDIUM) | Replay protection | Receiver tracks last seen frame_counter per (sender_peer_id, epoch) pair. Rejects frames with frame_counter ≤ last_seen. |
| Security F8 / Arch F1 (MEDIUM) | Group key rotation | Small-group model includes DH ratchet (all peers rotate simultaneously every M epochs or on membership change). Group key rotated on join/leave. |
| Security F9 / Arch F7 (MEDIUM) | DH auth algorithm | Ed25519 with key derived from CRK via HKDF-SHA256(CRK, "csprng-dh-auth-v1"). Per-session signing key. |
| Security F10 (MEDIUM) | Counter sizes | Epoch counter: 64-bit unsigned integer (u64). |
| Security F11 (MEDIUM) | Counter sizes | Frame counter: 64-bit unsigned integer (u64). |
| Security F12 / Arch F3 (MEDIUM) | Late frame handling | Receiver caches previous epoch's epoch_key and media_key for grace period of 1 epoch. Late frames within grace period are decrypted; after grace period, dropped. |
| Security F13 (MEDIUM) | Multi-party DH ratchet | Simultaneous rotation for small-group (all peers rotate together). Independent rotation for 1-1. |
| Security F14 (MEDIUM) | DH public key exchange failure | Retry with exponential backoff (1s, 2s, 4s, 8s, 16s, max 32s). Session termination after 5 failed retries. |
| Security F15 (LOW) | Security properties table | Authentication: peers authenticate via OPAQUE; DH public keys signed with CRK-derived Ed25519 key. |
| Security F16 (LOW) | Security properties table | Integrity: AES-256-GCM provides authenticated encryption; frame header included as AAD. |
| Security F17 (LOW) | Security properties table | Confidentiality: AES-256-GCM provides confidentiality; server holds zero key material. |
| Arch F5 (MEDIUM) | Reconnection synchronization | On reconnect, reconnecting peer signals new epoch 0 to all peers. All peers reset epoch to 0 and frame counter to 0 for reconnecting peer's chain. |
| Arch F6 (MEDIUM) | Security properties table | Per-peer isolation claim corrected: "Per-peer isolation (1-1 only): Each peer pair has independent DR chains. Small-group uses a shared group_chain_key." |

**Status:** resubmitted for re-review. All findings addressed with concrete proposals.

### Architecture re-review — Amendment 1 (Double Ratchet model) — 2026-10-08 (post-revision)

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| architect | **ACCEPT** | All eight previous findings are adequately addressed. The small-group model now includes a DH ratchet for post-compromise security. Replay protection, late frame handling, group_root_key derivation order, reconnection synchronization, and per-peer isolation claim are all specified. The DH public key authentication algorithm and session_root_key zeroization are also specified. No new issues are introduced by the revision. |

#### Finding-by-finding verification

| Finding | Severity | Status | Evidence |
| ------- | -------- | ------ | -------- |
| F1 — Small-group model lacks DH ratchet | HIGH | **Resolved** | Revised D8 (lines 466-468): Small-group DH ratchet specified — all peers rotate keypairs simultaneously every M epochs or on membership change. Group key rotated on join/leave. |
| F2 — Replay protection not specified | MEDIUM | **Resolved** | Revised D2 (line 407): Receiver tracks last seen frame_counter per (sender_peer_id, epoch) pair. Rejects frames with frame_counter ≤ last_seen. |
| F3 — Late frame handling not addressed | MEDIUM | **Resolved** | Revised D2 (line 409): Receiver caches previous epoch's epoch_key and media_key for grace period of 1 epoch. Late frames within grace period are decrypted; after grace period, dropped. |
| F4 — group_root_key derivation order unspecified | MEDIUM | **Resolved** | Revised D8 (lines 458-459, 464): Shared secrets ordered by peer_id (lexicographic) before concatenation as HKDF input. |
| F5 — Reconnection synchronization not addressed | MEDIUM | **Resolved** | Revised D7 (line 422): On reconnect, reconnecting peer signals new epoch 0 to all peers. All peers reset epoch to 0 and frame counter to 0 for reconnecting peer's chain. |
| F6 — Per-peer isolation claim inaccurate for small-group | MEDIUM | **Resolved** | Security properties table (line 517): "Per-peer isolation (1-1 only): Each peer pair has independent DR chains. Small-group uses a shared group_chain_key." |
| F7 — DH public key authentication algorithm unspecified | LOW | **Resolved** | Revised D1 (line 353): Ed25519 with key derived from CRK via HKDF-SHA256(CRK, "csprng-dh-auth-v1"). Per-session signing key. |
| F8 — session_root_key not zeroized | LOW | **Resolved** | Revised D1 (line 346): "Zeroize session_root_key (no longer needed after root_key derivation)." Revised D9 (lines 476-477): session_root_key zeroized after initial root_key derivation. |

#### New issues check

No new issues introduced by the revision. The CRK lifecycle section (lines 311-317) is comprehensive — derivation, holding, zeroization, rotation, and compromise response are all specified. The DH public key freshness (line 351) is well-specified — 16-byte random nonce, 64-bit timestamp, 5-minute window, per-peer nonce cache. The frame header authentication (line 403) is correct — AAD includes sender_peer_id, epoch, frame_counter. The shared secret combination order (lines 458-459, 464) is correct — lexicographic by peer_id. The DH ratchet (lines 370-372) is both event-driven and periodic. The session_root_key zeroization (lines 346, 476-477) is correct. The replay protection (line 407) is correct. The group key rotation (lines 466-468) is correct. The DH auth algorithm (line 353) is correct. The counter sizes (lines 405-406) are correct — 64-bit unsigned integers. The late frame handling (line 409) is correct — 1 epoch grace period. The multi-party DH ratchet (line 466) is correct — simultaneous rotation for small-group. The DH public key exchange failure (line 389) is correct — exponential backoff, session termination after 5 retries. The security properties table (lines 513-525) is comprehensive. The reconnection synchronization (line 422) is correct. The per-peer isolation claim (line 517) is correct.

**Verdict: ACCEPT**

### Security re-review — Amendment 1 (Double Ratchet model) — 2026-10-08 (post-revision)

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| security | **ACCEPT** | All twelve previous findings are adequately addressed. The CRK lifecycle is fully specified (derivation via OPAQUE unwrap, in-memory holding, zeroization on session end/disconnect/page unload, rotation via identity leg re-wrap, compromise response). DH public key freshness is verified via 16-byte nonce + 64-bit timestamp with signature verification, timestamp window, and nonce uniqueness check. Frame header is authenticated via AAD in AES-256-GCM. Shared secret combination order is specified (lexicographic by peer_id). DH ratchet is both event-driven and periodic. session_root_key is zeroized after initial root_key derivation. Replay protection tracks last seen frame_counter per (sender_peer_id, epoch) pair. Group key rotation on join/leave is specified. DH auth algorithm is Ed25519 with CRK-derived key. Counter sizes are 64-bit. Late frame handling uses 1-epoch grace period. Security properties table includes authentication, integrity, and confidentiality. One new LOW finding (Consequences section inconsistency) is documentation-only and does not affect the security or architectural soundness of the proposal. |

#### Finding-by-finding verification

| Finding | Severity | Status | Evidence |
| ------- | -------- | ------ | -------- |
| F1 — CRK lifecycle completely unspecified | BLOCKING | **Resolved** | "CRK lifecycle in the media context" section (lines 309-317): derivation via OPAQUE unwrap, in-memory only in secure enclave/protected memory, zeroized on session end/disconnect/page unload/error, rotation via identity leg re-wrap (TKT-125c), compromise response terminates all sessions. |
| F2 — DH public key freshness not verified | BLOCKING | **Resolved** | "DH public key freshness" section (line 351): 16-byte random nonce + 64-bit timestamp, signed by CRK-derived Ed25519 key. Receiver verifies signature, timestamp within 5-minute window, nonce not seen before (per-peer nonce cache). |
| F3 — Frame header not authenticated (AAD) | HIGH | **Resolved** | "Frame header authentication (AAD)" section (line 403): frame header (sender_peer_id, epoch, frame_counter) included as AAD in AES-256-GCM. AAD = sender_peer_id \|\| epoch \|\| frame_counter (fixed-width fields, concatenated in that order). |
| F4 — Shared secret combination order unspecified | HIGH | **Resolved** | "Shared secret combination order" section (line 464): shared secrets ordered by peer_id (lexicographic) before concatenation as HKDF input. All peers derive same group_root_key regardless of receipt order. |
| F5 — DH ratchet periodic not event-driven | HIGH | **Resolved** | "DH ratchet (event-driven and periodic)" section (lines 368-387): event-driven on receiving new DH public key (immediate rotation), periodic every M epochs (fallback). Both triggers specified with concrete steps. |
| F6 — session_root_key zeroization | MEDIUM | **Resolved** | Session establishment step 7 (line 346): "Zeroize session_root_key (no longer needed after root_key derivation)." Also in zeroization section (line 477) and disconnect list (line 490). |
| F7 — Replay protection | MEDIUM | **Resolved** | "Replay protection" section (line 407): receiver tracks last seen frame_counter per (sender_peer_id, epoch) pair. Rejects frames with frame_counter ≤ last_seen. Evicts entries when epoch advances beyond grace period. |
| F8 — Group key rotation | MEDIUM | **Resolved** | "Group key rotation on membership change" section (line 468): on join/leave, all remaining peers generate new DH keypairs, exchange, compute new shared secrets, derive new group_root_key and group_chain_key. Departed peer cannot decrypt future; newly joined cannot decrypt past. |
| F9 — DH auth algorithm | MEDIUM | **Resolved** | "DH public key authentication algorithm" section (line 353): Ed25519 with key derived from CRK via HKDF-SHA256(CRK, "csprng-dh-auth-v1"). Per-session signing key, zeroized with session. |
| F10 — Counter sizes | MEDIUM | **Resolved** | Frame format section (line 405): epoch = 64-bit unsigned integer (u64), frame_counter = 64-bit unsigned integer (u64). |
| F11 — Late frame handling | MEDIUM | **Resolved** | "Late frame handling" section (line 409): receiver caches previous epoch's epoch_key and media_key for grace period of 1 epoch. Late frames within grace period decrypted; after grace period, dropped. |
| F12 — Security properties table missing authentication/integrity/confidentiality | LOW | **Resolved** | Security properties table (lines 513-525): Authentication (OPAQUE + Ed25519-signed DH keys), Integrity (AES-256-GCM + AAD), Confidentiality (AES-256-GCM + zero server key material). |

#### New issues check

**F13 — Consequences section inconsistent with Amendment 1 (LOW)**

The Consequences section (lines 578-595) still states: "The no-ratchet posture means no forward secrecy for 1-1 sessions; the blast radius of a compromised `K_frame` is the entire session." This is directly contradicted by Amendment 1's Double Ratchet model, which provides forward secrecy and post-compromise security. The Consequences section was not updated when Amendment 1 superseded D1, D2, D7, D8, D9.

*Recommendation:* Update the Consequences section to reflect Amendment 1, or add a new Consequences section for Amendment 1. This is a documentation consistency issue only — it does not affect the security or architectural soundness of the proposal.

No other new issues found. All crypto constructions are sound, domain-separated, and consistent with the existing CRK hierarchy. The key hierarchy (CRK → session_root_key → root_key → chain_key → epoch_key → media_key) is correct. The symmetric ratchet and DH ratchet are standard constructions. The frame format is appropriate. The reconnection flow is correct. The small-group key sharing is correct. The key zeroization is correct. The epoch counter caching is safe.

**Verdict: ACCEPT**

### Security re-review — Amendment 1 fix revision (shared-secrets-only chain) — 2026-10-08

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| security | **ACCEPT** | The BLOCKING divergent-root defect is fixed: CRK is auth-only and the shared 1-1 chain is DH-derived only, so both peers converge; DH-auth is verifiable via session-bound pinned Ed25519 keys; HKDF map, freshness, tables, reconnect, Consequences/D1/D9 LOWs all verify as claimed. Three LOW follow-ups + accepted residuals; no new HIGH/MEDIUM/BLOCKING. |

#### Fix verification (claim → evidence)

| Author claim | Status | Evidence |
| ------------ | ------ | -------- |
| Hierarchy CRK-auth-only, DH-only chain | Confirmed | ADR-033:323-328, :350, :274, :288, :311-312 |
| Pinned HKDF arg map (32B, salts, infos, ratchet salt=old root) | Confirmed (`verify` honestly flagged) | ADR-033:339, :342-347, :378, :350 |
| Establishment: CRK-derived Ed25519 seed, sign_pub in first payload, TOFU pin per (session_id, sender_peer_id) | Confirmed (`verify` on seed) | ADR-033:356, :358-362, :363 |
| Freshness (pinned-key verify, 5-min, nonce cache window+LRU) | Confirmed (`verify` on LRU cap) | ADR-033:366, :391-392 |
| Auth algorithm + DH-ratchet via ticket channel + channel pin | Confirmed (`verify` on algorithm, M, channel pin) | ADR-033:368, :390-398, :400-401, :404, :406 |
| Reconnect shared-secrets-only; durability CRK-auth-root | Confirmed (R1 ambiguity noted) | ADR-033:450-464, :434-437, :439, :444-445 |
| Small-group kept shared-secrets-only | Confirmed unchanged-in-derivation | ADR-033:470-480, :482, :484 |
| Tables CRK-authenticated; auth-only corrections | Confirmed | ADR-033:535, :539-541, :274, :288, :311-312 |
| LOWs: Consequences KID; Deferred D1 re-scope; D9 signing key + nonce eviction, session_root_key removed | Confirmed | ADR-033:577-591 (:581-584, :589-591), :604, :492-510 (:492, :504-509) |
| `verify` items honestly flagged (HKDF-32B, LRU, N, M) | Confirmed | ADR-033:339, :356, :366, :375, :400, :404, :414, :420, :506, :556-557 |

#### Convergence trace (Alice/Bob)

Establishment: same `shared_secret_0` (X25519) + same `session_id` → same `root_key_0`/`chain_key`, no per-person input. DH ratchet: shared `old root_key` + same `new_shared_secret` → same `root_key_new` (salt=old root_key) + `chain_key_new`. Reconnect: common `new_shared_secret` → same fresh `root_key` (salt=session_id), epoch/counter 0, resync signal.

#### Residuals and new findings (all LOW, non-blocking)

- TOFU residual (accepted, LOW): first-exchange active signaling MITM pre-pin can substitute `sign_pub`+`dh_pub` for the session lifetime; requires defeating the ticket-validated channel. No OOB fingerprint in draft. Future: OOB `sign_pub` confirmation and/or signed root-key confirmation hash.
- R1 (LOW): reconnect "(or rotate)" vs pin-reject — pin deterministic re-derivation only; rotation needs a new `session_id`.
- R2 (LOW): concurrent DH-ratchet initiation has no tie-break — pin winner/ordering rule (`verify`).
- R3 (LOW): group HKDF map informal vs pinned 1-1 map — future parity pin (`verify`).
- Residual (LOW): no key-confirmation for `session_id` agreement — mismatch is DoS, not compromise; future signed fingerprint (`verify`).

**Verdict: ACCEPT**

### Architecture re-review — Amendment 1 fresh-review fixes — 2026-10-08 (post-revision)

| Reviewer | Verdict | Basis |
| -------- | ------- | ----- |
| architect | **ACCEPT** | All claimed fixes from the 2026-10-08 fresh review (MEDIUM N1 boundary reconciliation, MEDIUM N2 dedupe, LOWs Consequences/Deferred-D1/D9/DH-channel, backend BL-2 AAD wire pin, BL-3 ordering) verified present at the cited lines and structurally coherent from the architecture lens. No new blocking or medium issues. Crypto soundness is security's lane; implementability per backend-lead standing ACCEPT. |

#### Finding-by-finding verification

| Finding | Severity | Status | Evidence |
| ------- | -------- | ------ | -------- |
| N1 — Boundary `session_seed` vs Amendment CRK root unreconciled; supersede list silent | MEDIUM | **Resolved** | Reconciliation sentence at `:91` (`session_seed` = L1 session/room-identity root; Amendment 1 `root_key` = distinct DH-derived media-chain root, CRK auth-only); supersede line at `:270` explicitly retains Boundary/D4. Coherent with hierarchy `:323` and pinned HKDF map `:339-350`. |
| N2 — Duplicate Alternatives + stale outer open-questions | MEDIUM | **Resolved** | Single Amendment-1-scope Alternatives list `:543-552` + consolidated open questions `:554-562` (4 live proposed-not-pinned + 3 PINNED-for-traceability) + labelled base-scope Alternatives `:564-573`. Tables disjoint; stale outer list removed. |
| N3–N6 LOWs + BL-2/BL-3 pins | LOW | **Resolved** | Consequences Amendment-frame/no-KID `:582-584`, `:590-591`; Deferred D1 re-scoped `:604`; Revised D9 `:492-510`; DH-pub channel pin `:404`; BL-2 AAD wire pin `:414-420`; BL-3 resync-then-rotate `:484`. |
| Append-only / status discipline | — | **Held (with count correction)** | Decision log rows byte-identical to parent except the two appended rows; prior review sections spot-checked byte-stable by content. All `verify`-tagged items flagged, not asserted. |

#### New issues check

No new blocking or medium issues. Non-blocking notes: (1) `:91` "does not replace `session_seed`" reads strictly as room-identity scope — future polish could state the media-source replacement explicitly; (2) decision-log claim corrected (two rows added in `d5a11607`, discipline itself held); (3) L1-legs diagram (`:281-288`) could gain a `session_seed` room-identity footnote — optional.

**Verdict: ACCEPT**

### Review-loop synthesis — fix revision accepted — 2026-10-08 (Supervisor)

Two lanes (`security`, `architect`) re-reviewed the fix revision (`d5a11607`) research-only against the 2026-10-08 fresh findings. Overall loop verdict: **ACCEPT** (2 of 2 required reviewers; no BLOCKING/HIGH/MEDIUM open; LOW follow-ups R1–R3 + accepted residuals carried as future work, not re-review blocks). Backend-lead ACCEPT (implementability) stands — the frame format is unchanged. `Status` promoted `draft` → `reviewed` on these dated verdicts. `accepted` remains user-only: prompting the user for final acceptance is the next and only remaining gate; no implementation is authorised by this or any draft state (TKT-224 design-only vehicle).

### Acceptance — 2026-10-08 (user)

| Acceptor | Verdict | Scope |
| -------- | ------- | ----- |
| user | **ACCEPTED** | Amendment 1 (Double Ratchet model for the 1-1/small-group live-media leg) and ADR-033 as a whole. Operative: Amendment 1 (supersedes D1, D2, D7, D8, D9) plus base D3, D4, D5, D6 as reviewed. Historical: superseded base sections and all prior REQUEST-CHANGES rounds. |

Basis: dual dated ACCEPTs on the fix revision (`d5a11607`) — `security` (convergence traced, HKDF map, freshness, tables verified) and `architect` (boundary, dedupe, consistency verified) — plus backend-lead standing ACCEPT (implementability, frame unchanged). This flip records the user's explicit acceptance of 2026-10-08; no agent set it.

Effect: the construction is authorised. No implementation is authorised by this act alone — building it requires tickets cut against accepted ADR-033 (none exist yet). The TKT-207 family remains interim-scoped under accepted ADR-022 and is not rendered stale by this acceptance.

Explicitly NOT decided here (carried as open follow-ups): (1) migration posture — interim-first 207 shipment with a later DR-migration ticket vs re-cutting 207e to DR now; (2) ADR-031 reverse pointer to the Amendment 1 media-leg root (ADR-031 owner lane); (3) LOW follow-ups R1 (reconnect rotate-vs-pin), R2 (ratchet tie-break), R3 (group-HKDF parity) and the TOFU/session_id-confirmation residuals — future `verify` pins at implementation.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | Cut this ADR as a draft carrying `webrtc-sfu.md` faithfully for the 1-1 scope, with Temporal custody shape and the exact key-derivation pin recorded OPEN | Source doc is design/spec with no status; only an ADR can authorise the key decisions, and the source states no custody shape or derivation pin to carry — inventing either would pre-empt `security`'s ruling (Refs: TKT-224) | Restating ADR-031's group pins for 1-1 (would collapse the stated 031/033 boundary); inventing 1-1 pins (no source basis); editing the source doc instead (a design doc cannot authorise) |
| 2026-10-08 | Revised to address all security and architecture review findings: L1 session-key derivation stated by reference to ADR-031's `session_seed` with 1-1-specific `K_frame` HKDF step; Temporal custody shape proposed; no-ratchet rationale stated; frame crypto pinned (AES-256-GCM, random IV, 4-byte KID); data-channel metadata clarified; TURN credential lifetime pinned; reconnection handling addressed; small-group key sharing addressed; key zeroization addressed; SFU certificate ephemerality specified; shared foundation with ADR-031 stated | Both reviews returned REQUEST-CHANGES with a BLOCKING finding on L1 session-key provenance. The revision provides concrete proposals for each deferred item so the review can assess them. The boundary with ADR-031 is maintained: shared `session_seed` foundation, but no group ratchet, no `K_room`, no `K_peer[X]` (Refs: TKT-224) | Deferring D1/D2 entirely (would leave the ADR's core subject undefined); copying ADR-031's group construction verbatim (would collapse the boundary); inventing new crypto primitives (no source basis) |
| 2026-10-08 | Revised Amendment 1 to address all security and architecture review findings: CRK lifecycle specified (OPAQUE unwrap, in-memory, zeroized on session end); DH public key freshness via nonce+timestamp; frame header authenticated via AAD; shared secret combination order specified (sorted by peer_id); DH ratchet event-driven + periodic; session_root_key zeroization after root_key derivation; replay protection via per-sender frame counter tracking; small-group DH ratchet for post-compromise security; DH auth algorithm specified (Ed25519 with CRK-derived key); counter sizes specified (64-bit); late frame handling via 1-epoch grace period; reconnection synchronization via epoch 0 signal; per-peer isolation claim corrected for small-group; security properties table updated with authentication/integrity/confidentiality | Both reviews returned REQUEST-CHANGES with BLOCKING findings on CRK lifecycle and DH public key freshness. The revision provides concrete proposals for each finding so the review can assess them. The boundary with ADR-031 is maintained: no group ratchet, no K_room, no K_peer[X] hierarchy. The DR model is only for the live media leg of L1. (Refs: TKT-224) |
| 2026-10-08 | Revised Amendment 1 per the fresh 2026-10-08 review (security N1 BLOCKING; architect N1+N2 MEDIUM; backend BL-2/BL-3; LOWs): (a) shared-secrets-only 1-1 chain with pinned HKDF arg map, CRK auth-only, session-bound Ed25519 verify-key pinning, establishment + reconnect flows updated, small-group derivation kept as-is; (b) Boundary reconciliation sentence + Boundary/D4 disposition in the supersede line; (c) Alternatives/Open-questions deduplicated to single labelled lists with the stale outer items folded in as pinned; (d) sender_peer_id AAD wire encoding pinned (16-byte UUID + 8-byte big-endian u64s); group reconnect-resync vs rotation ordering pinned; (e) Consequences KID sentences fixed to the Amendment frame, Deferred D1 re-scoped to base scope, per-session signing key + nonce-cache eviction added to Revised D9, DH-pub channel pinned to authenticated signaling. No ADR-031 reverse pointer added (another lane owns ADR-031). Status stays draft; no implementation authorised | (a) Per-person CRKs fed the shared chain so peers derived divergent roots and could not communicate, and DH-auth signatures had no distributed verify key — shared-secrets-only with session_id salt/info converges on all peers and pinned per-(session_id, peer_id) verify keys make signatures verifiable; small-group was already shared-secrets-only so changing it would add risk for no gain. (b) Readers could not tell whether session_seed or the media-leg root was foundational and the supersede line was silent on Boundary/D4 — one reconciliation sentence plus an explicit retained-not-superseded disposition removes the ambiguity without moving the boundary. (c) The verbatim-duplicate Alternatives table plus the stale 8-item outer questions were unreviewable — a single labelled Amendment list plus a labelled base list, with answered outer items marked PINNED, restores a reviewable question set. (d) The AAD concat was ambiguous on the wire so implementations could diverge and fail authentication — the 16+8+8 big-endian pin makes AAD reproducible; concurrent reconnect and membership change raced on roster — reconnect-first-then-rotate gives a deterministic order. (e) Consequences still described a KID the Amendment frame does not carry; Deferred D1 as written blocked a media leg that holds no Temporal keys; D9 omitted the only long-lived auth secret and the nonce cache — each fix closes its gap while keeping the Temporal-custody ruling where it still applies (base distribution, non-media legs). (Refs: TKT-224) | Keeping per-person CRK in the chain (peers diverge — the reported defect); unsigned/TOFU-without-binding DH pubs (MITM/replay); moving the Boundary or D4 into the supersede (would misstate scope); inventing new primitives or session_seed replacement (no source basis); adding the ADR-031 reverse pointer from this lane (another lane owns ADR-031) |
