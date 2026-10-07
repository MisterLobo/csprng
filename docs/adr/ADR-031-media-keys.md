# ADR-031: Group media (WebRTC) key hierarchy — session_seed → K_room → K_peer[X] with per-epoch ratchet

- **Status:** draft
- **Tags:** crypto, security, architecture
- **Date:** 2026-10-06
- **Linked ticket:** `docs/tickets/TKT-224-adr026-l1-gaps-bundle.md` (tracking vehicle for this arc — not an implementation ticket; no implementation is authorised by this draft)
- **Author (DRI):** architect · **Acceptor:** user (pending — the review loop is explicitly not run in this slice: no reviewers summoned, no verdicts)

<!-- ADR STRUCTURE (user directive 2026-10-02, binding on new ADRs):
  - Purpose and Audience below are required and may not be omitted or merged.
  - Review loop: to be submitted to the reviewers the tags name only on explicit
    instruction; no agent sets `accepted`.
  - Decision log is append-only.
-->

## Purpose

Give the group/multi-party live-session media plane a single, reviewable home for
its E2EE key construction. Today the construction exists only as §6 of a
design/spec doc (`docs/architecture/webrtc-group.md`), which by its own scope note
carries no status and authorises nothing. This draft proposes that construction
unchanged — HMAC-derived session seed, HKDF-derived room key, per-peer per-epoch
keys, Temporal-held distribution, SFU holding zero L1 content-frame keys — so the
review round can accept, amend, or refuse it, including the one ruling this draft
explicitly does **not** make: whether Temporal deriving and holding L1 key
material is acceptable.

## Audience

- **architect:** owns this ADR's framing and the Deferred rulings it carries into review.
- **security:** owns the OPEN Temporal-custody ruling (Deferred D1) and the D4 review of the SFU/RTC boundary as stated.
- **backend-lead (Rust):** owns the SFU/signal side of the proposed boundary — what the SFU must never hold and the ratchet fan-out it relays.
- **frontend-dev:** owns the client-side Insertable Streams transforms and key storage as proposed in D5.
- **devops-deploy:** owns cross-pod relay capacity as it interacts with epoch fan-out (no keying impact proposed).

## Context

The source of every claim below is `docs/architecture/webrtc-group.md` §6
(lines cited as `webrtc-group.md:<line>`), with the SFU zero-key scope fixed by
`docs/adr/ADR-022-webrtc-sfu-signaling.md` D4. Nothing below is verified in code;
all of it is carried from the design doc for review.

- **SFU boundary, as stated:** "The zero-key guarantee is **SFU-scoped**, not a
  claim that every server component is key-blind. The SFU holds **zero L1
  content-frame keys**" (`webrtc-group.md:294`); the SFU "necessarily sees RTP
  headers and the inner relayed payload (including the cleartext KID), and it
  holds DTLS-SRTP/ICE transport keying/state; the signaling control plane holds
  the TURN L3 platform key. None of those transport/platform capabilities
  decrypts L1 content frames" (`webrtc-group.md:294`).
- **Temporal position, as stated:** "Temporal is deliberately outside that
  zero-key set. Its trusted pre-session and ratchet key-management activities
  derive and hold `session_seed`, `K_room`, `K_peer`, and ratchet key material
  long enough to distribute per-peer encrypted copies. The SFU and Gateway hold
  none of those L1 content-frame keys. This is the Temporal position required by
  the group key flow below; ADR-022 D4's zero-key guarantee applies specifically
  to the SFU" (`webrtc-group.md:296`). The hierarchy-properties section repeats
  it: Temporal's activities "receive and hold `session_seed`, `K_room`,
  `K_peer`, and ratchet key material. This is explicit and is **not** covered by
  the SFU-only zero-content-key guarantee" (`webrtc-group.md:339`).
- **ADR-022 D4 scope, as accepted:** "mediasoup terminates DTLS-SRTP and relays
  RTP while seeing transport metadata, RTP headers, and the cleartext KID within
  the L1-encrypted payload; it holds no L1 content-frame key and never receives
  plaintext frame content" (`docs/adr/ADR-022-webrtc-sfu-signaling.md:49`), and
  the D4 alternatives table rejects DTLS-SRTP-only and server-side E2EE on L1
  grounds (`ADR-022:310-312`).
- **Known cross-doc tension, carried not resolved:** the chat design doc notes
  that "`webrtc-group.md:463` has the Temporal workflow 'derive and **hold**
  `K_room_new` … That is a **server-held key**. Chat's R7 forbids that shape
  outright" (`docs/architecture/chat-messaging.md:814`). This ADR proposes the
  media construction only; it does not rule on chat's constraint.

## Decision

All sub-decisions below are **proposed in draft voice**: they restate what the
source doc specifies, and none is in force until this ADR is accepted. The one
item this draft refuses to propose is named in Deferred D1.

### D1 — Derivation chain (proposed as specified in `webrtc-group.md:300-334`)

This draft proposes the three-level hierarchy exactly as the source doc draws
it (`webrtc-group.md:300-305`):

```text
L2 tenant key (OpenBao Transit, per-tenant)
  └─ L1 session seed (derived per session via the tenant-scoped HMAC boundary)
       └─ K_room (room key, per-session)
            └─ K_peer[X] (per-peer key, per-session, ratcheted per epoch)
```

with the derivation steps the source doc specifies (`webrtc-group.md:309-334`):

```text
session_seed = HMAC-SHA256(
  key = tenant_L2_Transit_key,
  input = "csprng-l1-session-v1" || tenant_id || session_id
)                                              // webrtc-group.md:312-315

K_room = HKDF-SHA256(
  ikm = session_seed, salt = room_id,
  info = "csprng-room-key-v1", length = 32 bytes
)                                              // webrtc-group.md:319-324

K_peer[X] = HKDF-SHA256(
  ikm = K_room, salt = epoch_bytes,            // 8-byte big-endian epoch counter
  info = "csprng-peer-key-v1" || peer_id, length = 32 bytes
)                                              // webrtc-group.md:328-333
```

This draft further proposes the accompanying properties as stated: the raw L2
key never leaves Transit (the ADR-001 non-unwrap rule); the session seed is
never sent to the SFU; each peer can derive `K_peer[X]` for any other peer via
`peer_id`s learned from `peerJoined` events; and the SFU and Gateway have no
path to the L2 key or any L1 content-frame key (`webrtc-group.md:336-342`).

### D2 — Distribution via Temporal pre-session activity plus `roomReady` (proposed as specified in `webrtc-group.md:348-366`)

This draft proposes the distribution flow as the source doc specifies it: a
Temporal pre-session key-management activity obtains and holds the session seed,
encrypts a per-peer copy under each peer's OPAQUE-derived L1 session key, and
the signaling plane delivers it in the Socket.IO `roomReady` event carrying
`session_seed_enc`, `epoch: 0`, and the existing peer list
(`webrtc-group.md:348-366`); on reconnect/rejoin the signaling plane delivers the *current* session epoch's `session_seed_enc` (not `epoch: 0`) so reconnecting peers can derive current `K_peer`. the Temporal lifecycle restates the pre-session
key-distribution step at (`webrtc-group.md:660-664`). The source doc's stated
security basis — per-peer ciphertexts under individual L1 session keys, which
the SFU relays but cannot decrypt — is carried as the proposal's rationale
(`webrtc-group.md:368-372), not as an accepted finding.

**Custody carve-out:** D2 proposes the *flow*. Whether Temporal *holding* L1
material in order to execute it is acceptable is **OPEN** — see Deferred D1.
This draft does not decide it.

### D3 — SFU holds zero L1 content-frame keys (proposed, scoped by ADR-022 D4)

This draft proposes that the SFU and Gateway hold no L1 content-frame key at any
point in the flow — distribution, steady-state relay, or ratchet
(`webrtc-group.md:342`, restated for the ratchet at `webrtc-group.md:828`).
DTLS-SRTP/ICE transport keying and the TURN L3 platform key remain server-side
as separate, non-L1-decrypting capabilities (`webrtc-group.md:294`; `ADR-022:349`).
The proposed security-properties table is carried by reference
(`webrtc-group.md:632-642`), including its no-break-glass row: L3/L4 keys
cannot derive or decrypt L1 content, and server-side recording remains
forbidden (`webrtc-group.md:642`; `ADR-022:335`).

### D4 — Per-epoch ratchet on join, leave, and tick (proposed as specified in `webrtc-group.md:422-484`)

This draft proposes the ratchet mechanism as specified: one-way HKDF advance of
`K_room` with distinct salts for join (`"csprng-ratchet-join-v1" ||
new_peer_id || epoch_bytes`), leave (`"csprng-ratchet-leave-v1" ||
leaving_peer_id || epoch_bytes`), and a periodic tick every 5 minutes
independent of membership (`"csprng-ratchet-tick-v1" || epoch_bytes`), each
bumping the epoch (`webrtc-group.md:428-455`); the tick's stated justification
in the source doc's own summary is "**Limits exposure window**"
(`webrtc-group.md:825`). Distribution is proposed as specified — Temporal
derives and holds `K_room_new`, the signaling plane sends `roomKeyRatchet`
(`epoch`, `reason`, `affected_peer_id`), peers derive-forward, zeroize the old
key, re-derive peer keys, and ACK (`webrtc-group.md:459-478`). **Signal contract (added per review):** `roomKeyRatchetAck` is a client-side contract — peers must ACK within the 30-second dual-epoch grace; missing ACK does not eject the peer (no server-side timeout/retry defined), consistent with ADR-022 D2 reconnect/rejoin semantics (`ADR-022:182` adapter reliability noted). Adapter fan-out (`socketioxide-redis`) must broadcast `roomKeyRatchet` reliably; adapter failure semantics are deferred to ADR-022 D2 (`verify`). The dual-epoch grace is handled by clients via cleartext KID selection (no SFU parsing), preserving ADR-022 D4's zero-L1-key boundary. — with a 30-second
dual-epoch grace during which clients accept both epochs by cleartext KID
(`webrtc-group.md:480-484`). Forward secrecy (leave/tick) and backward secrecy
(join) are proposed as the carried guarantees (`webrtc-group.md:636-638`).

### D5 — Frame-level encryption via Insertable Streams (proposed as specified in `webrtc-group.md:374-420`)

This draft proposes the per-frame construction as specified: AES-256-GCM under
`K_peer[X]` with a per-frame IV derived via HKDF from a monotonic per-sender
frame counter, an 8-byte cleartext KID of `(epoch << 16) | peer_id_hash`, and
`[KID][IV prefix: 4 bytes][ciphertext + GCM tag]` on the wire for send, mirrored
on receive with epoch-appropriate key derivation (`webrtc-group.md:378-414`).
The SFU boundary nuance is carried verbatim as proposed: the KID is cleartext
and therefore visible to the SFU, but without an L1 content-frame key the SFU
cannot produce plaintext frame content (`webrtc-group.md:416-420`). Replay
protection via tracked per-sender counters, with no cleartext counter on the
wire, is proposed as specified (`webrtc-group.md:486-504`). Data channels are
proposed under the same per-peer key with random 12-byte IVs
(`webrtc-group.md:521-534`); webinar asymmetry (publisher-only keys, ratchet on
promote) is proposed as specified (`webrtc-group.md:506-512`).

### D6 — SFrame/MLS migration as a named future trigger (proposed as a trigger, not a migration)

This draft proposes carrying the source doc's migration trigger unchanged:
"when group size exceeds 50 peers, or when MLS client libraries mature
(currently experimental in browsers)" (`webrtc-group.md:554`), preserving the
zero-L1-content-key boundary across any future migration (`webrtc-group.md:537-546`).
The trigger's factual premise (library maturity) is **UNPINNED** — the chat
design doc has since verified newer library/license facts against primary
sources (`docs/architecture/chat-messaging.md:748-783`) that this draft does
not re-assert here. Whether the premise still holds is for the review round.

## Alternatives rejected

| Rejected option | Why rejected (as the source docs state it) |
| --------------- | ------------------------------------------ |
| SFU-held or server-side E2EE (platform holds L1 content keys) | Rejected by ADR-022 D4's accepted alternatives: violates the L1 disclosure rule (`ADR-022:310-312`) |
| DTLS-SRTP-only with no E2EE layer | Rejected: the SFU would hold the decrypt key and L1 E2EE would not exist (`ADR-022:311`) |
| Static room key with no ratchet | Rejected (proposed): without join/leave/tick ratchets there is no forward or backward secrecy, contradicting the carried properties table (`webrtc-group.md:636-638`) |
| SFrame/MLS now instead of Insertable Streams for the MVP | Rejected (proposed): the source doc reserves SFrame for the future trigger in D6; the MVP construction is Insertable Streams (`webrtc-group.md:538-546`) |
| Treating transport packets as permanently opaque to the SFU | Rejected as incorrect in the source doc itself: the SFU terminates DTLS-SRTP and sees headers and the cleartext KID; the guarantee is no-plaintext-frame-content, not header opacity (`webrtc-group.md:416-420`) |

## Consequences

- If accepted as proposed, the media plane's L1 trust boundary would include
  Temporal's key-management activities for the duration of distribution and
  ratchet — that inclusion is exactly what Deferred D1 asks the review to rule on.
- The SFU/Gateway key-blindness claim would rest on ADR-022 D4 plus this ADR's
  D3, with transport/platform keys explicitly out of the L1 set.
- Clients would own Insertable Streams transforms and the `E2EEState` key store
  shape proposed at (`webrtc-group.md:556-630`); the logging discipline (never
  log `K_room`/`K_peer_X`, consent payloads, or SDP/ICE) would bind
  (`webrtc-group.md:843-849`).
- Multi-party recording consent (all-party default, partial-consent exclusion,
  withdrawal handling, `GroupRecordingConsent` saga) is carried as proposed
  context (`webrtc-group.md:644-653`) but its saga is **not** decided here.

## Deferred

| Item | Owner (proposed) | What it blocks | Trigger to revisit |
| ---- | ---------------- | -------------- | ------------------ |
| **D1 — Temporal L1 custody ruling.** The source doc states derive-and-hold custody as deliberate (`webrtc-group.md:296`, `:339`); this draft carries the flow but does **not** rule the custody acceptable. `security` to rule, with `architect` framing | `security` (proposed) | Acceptance of D2/D4 — the flow cannot be authorised while its custody premise is unruled | This ADR's review round |
| SFrame/MLS migration premise (D6 trigger currency) | `architect` with `research-lead` owning the license row (per `chat-messaging.md:783`) | Any migration decision; nothing in v1 | Group size approaching 50 peers, or verified audited browser MLS libraries |
| `GroupRecordingConsent` saga design | UNPINNED (source doc names none) | Recording in multi-party sessions | A recording ticket naming an owner |

## References

- `docs/architecture/webrtc-group.md` §6 (`:290-653`) — the construction this draft carries; §10.1 (`:817-828`) tick justification; §7.1 (`:660-664`) pre-session distribution
- `docs/adr/ADR-022-webrtc-sfu-signaling.md` D4 (`:49`, `:306-312`, `:349`) — accepted SFU zero-L1-key scope this draft is bounded by
- `docs/architecture/chat-messaging.md:814` — the recorded R7-vs-Temporal-hold tension, carried as context, not decided here
- `docs/architecture/crypto-layers.md` — L1/non-unwrap backdrop (no line claims made here)

## Review record

No review rounds have run prior to 2026-10-08. The review loop was submitted 2026-10-08 (user instruction, option 1) to reviewers named by tags/Audience (`security`, `architect`, `backend-lead`, `frontend-dev`, `devops-deploy`) per `docs/house-rules.md` review-loop directive. No agent set `accepted` (user-only gate).

| Date | Reviewer (domain) | Verdict | Reasoning (summary) | Changes requested |
| ---- | ----------------- | ------- | ------------------- | ----------------- |
| 2026-10-08 | `security` (crypto, security) | ACCEPT (as draft; D1 must resolve before `accepted`) | Deferred D1 (custody) correctly blocks D2/D4; D3/D4/D5 security properties properly scoped by ADR-022 D4; cross-doc tension (`chat-messaging.md:814`) carried not resolved; draft sound | None; prerequisite: D1 ruling by `security` |
| 2026-10-08 | `architect` (architecture) | ACCEPT (draft structurally sound; status stays `draft`) | Framing, deferred D1/D6, cross-doc citations, alternatives, consequences, decision log all conformant; no `accepted` set; review record accurate | None |
| 2026-10-08 | `backend-lead` (Rust / SFU-signal) | REQUEST-CHANGES | D3 aligns with ADR-022 D4; D2/D4 structurally sound; missing: (1) ACK/retry/reconnect contracts for `roomKeyRatchet`, (2) adapter reliability (`ADR-022:182`), (3) reconnect/rejoin epoch in `roomReady` | See detailed list below |
| 2026-10-08 | `frontend-dev` (client / Insertable Streams) | REQUEST-CHANGES | `E2EEState` adequate in shape; `encode` missing null-guard/concurrency protection; `decode` fail-open (enqueues undecrypted ciphertext); replay check not visible in shown decode; `zeroizeKey` limitation unnoted; webinar/data-channel/replay protections missing | See detailed list below |
| 2026-10-08 | `devops-deploy` (deployment / relay) | ACCEPT (with clarification) | "No keying impact" accurate; D4 ratchet is signaling event, not media-relay change; only capacity effect: 30s dual-epoch signaling spike; confirm no kustomize edits intended | Non-blocking: note dual-epoch signaling-spike in Consequences; confirm no kustomize edits |

**Synthesis (Supervisor, 2026-10-08):** Status remains `draft`; `accepted` not set. Deferred D1 (custody) still OPEN — `security` must rule before ADR can be promoted. Two reviewers returned REQUEST-CHANGES: `backend-lead` (3 items: ACK/retry/reconnect contracts `ADR-031:155`; adapter reliability `ADR-031:155`; reconnect/rejoin epoch `ADR-031:122`) and `frontend-dev` (encode null-guard/concurrency `webrtc-group.md:598`; decode fail-closed/replay `webrtc-group.md:612-620`; sync/zeroization/webinar `webrtc-group.md:556-630`). These are requested fixes to `webrtc-group.md` / ADR D4/D5, not to the ADR draft itself. Once `security` rules D1 and requested changes are addressed and resubmitted, the ADR can be promoted to `reviewed` on user sign-off.

**Requested-change detail (carried into resubmission):**
- `backend-lead`: (a) Define `roomKeyRatchetAck` server-side contract (timeout, retry, peer-drop?) or state it is pure client-side; reference ADR-022 D2 reconnect/rejoin. (b) Note adapter fan-out reliability (`ADR-022:182`) for `roomKeyRatchet`. (c) Confirm `roomReady` on reconnect/rejoin carries current epoch/key material (not `epoch: 0` only). (d) Confirm dual-epoch grace is handled by clients via KID, preserving SFU zero-key.
- `frontend-dev`: (a) `encode`: null-guard for missing `peerId`; document concurrent `ratchet` behavior or synchronization. (b) `decode`: fail-closed (drop/reject unknown `senderPeerId` or undecryptable payload) rather than enqueue unmodified. (c) Make replay check (`counter ≤ max_seen`) explicit; document `expectedCounter` advance. (d) Document `CryptoKey` `extractable: false`; note JS zeroization limitation; add data-channel replay mechanism; add webinar publish-only client-side enforcement.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | Cut this ADR as a draft carrying `webrtc-group.md` §6 faithfully, with Temporal custody recorded OPEN | Source doc is design/spec with no status; only an ADR can authorise the construction, and the custody premise needs an explicit ruling before it can be authorised (Refs: TKT-224) | Deciding custody inline (would pre-empt `security`'s ruling); editing the source doc instead (a design doc cannot authorise) |
