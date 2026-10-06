# ADR-033: 1-1 media (WebRTC) keys — L1 session key, Insertable Streams frame E2EE, key-blind SFU relay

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

Give the 1-1 (and small-group) live-session media plane a single, reviewable
home for its key decisions. Today those decisions exist only as scattered
statements inside a design/spec doc (`docs/architecture/webrtc-sfu.md`), which
by the standing architecture-docs rule carries no status and authorises
nothing. This draft proposes that content unchanged — the L1 session key
established out-of-band in the pre-session Temporal workflow, Insertable
Streams frame encryption over that key, DTLS-SRTP transport with a key-blind
SFU relay, ephemeral room state, and the deferred SFrame migration stance — so
the review round can accept, amend, or refuse each item. The two items this
draft explicitly refuses to pin are named in Deferred D1–D2: the Temporal
custody shape and the exact key-derivation construction, neither of which the
source doc states.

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

- **ADR-031 owns the group ratchet**: the `session_seed` → `K_room` →
  `K_peer[X]` hierarchy with its per-epoch join/leave/tick ratchet, as carried
  from `docs/architecture/webrtc-group.md` §6.
- **This ADR owns 1-1**: the single L1 session key established out-of-band in
  the pre-session Temporal workflow with Insertable Streams frame encryption
  and no ratchet, as carried from `docs/architecture/webrtc-sfu.md`.
- **Shared L1 session-key provenance is cited by pointer in both directions
  and restated nowhere.** This ADR points at ADR-031 for the group
  construction; ADR-031 (as cut in `6e68d2c9`, untouched by this slice) is the
  counterpart pointer for the 1-1 construction. Neither ADR re-states the
  other's key schedule, salts, info strings, or epoch mechanics. A future
  reader must not copy the group ratchet into a 1-1 session, nor read this
  ADR's single-key posture as the group position.

## Decision

All sub-decisions below are **proposed in draft voice**: they restate what the
source doc specifies, and none is in force until this ADR is accepted. Open
items are marked OPEN with the owner this draft proposes.

### D1 — L1 session-key establishment via the pre-session Temporal workflow (proposed as stated in `webrtc-sfu.md:168`)

This draft proposes the establishment posture exactly as the source doc states
it: the frame-encryption key "is derived from the L1 session key (established
out-of-band during the pre-session Temporal workflow)" (`webrtc-sfu.md:168`).
The surrounding lifecycle is proposed as stated: Temporal signals the SFU (via
gRPC or events) to create/destroy rooms while the SFU runs the real-time media
plane (`webrtc-sfu.md:42`); the pre-session sequence is `CreateRoom` (Temporal
→ signal runtime), Router creation, Valkey `room_state` write, then
`room_ready` toward the client (`webrtc-sfu.md:191-195`). The client SDK wraps
the browser `RTCPeerConnection` API (`webrtc-sfu.md:165`), and SCTP data
channels are proposed to carry "**E2EE key exchange metadata** (not the keys
themselves — those are OPAQUE-derived). Key IDs, ratchet epoch numbers, etc."
(`webrtc-sfu.md:260`).

**OPEN (Deferred D1):** the Temporal custody shape for the 1-1 L1 session key
— what Temporal derives, what it holds, for how long, and how per-peer copies
are distributed — is **not stated** in the source doc. This draft proposes the
flow pointer only and decides no custody construction. Exact derivation pins
(salts, info strings, lengths) are likewise **UNPINNED** — see Deferred D2.
No pin, no value is invented here.

### D2 — Frame-level encryption via Insertable Streams under the L1 session key (proposed as stated in `webrtc-sfu.md:168`, `:299`)

This draft proposes the per-frame construction posture as stated: the client
"use[d] WebRTC Insertable Streams (`EncodedFrame`) to encrypt/decrypt frames
before they enter/leave SRTP" (`webrtc-sfu.md:168`); "frames are encrypted
before SRTP and decrypted after SRTP" (`webrtc-sfu.md:299`). The packet-path
statement is carried as proposed: "Consumer → [Encode] → [E2EE encrypt] →
[SRTP] → DTLS → UDP → SFU" with the mirror on receive
(`webrtc-sfu.md:237-240`).

**UNPINNED (Deferred D2):** the source doc states no AEAD, no KDF, no nonce/IV
construction, and no KID layout for the 1-1 frame encryption — the per-frame
detail it does give (AES-256-GCM, KID shape, IV derivation) belongs to the
group construction in `webrtc-group.md`, which this ADR must not restate per
the boundary above. Whether the 1-1 frame format reuses any of that detail is
for the review round. No pin, no value is invented here.

### D3 — Transport: DTLS-SRTP to a terminating SFU; TURN credentials at L3 (proposed as stated in `webrtc-sfu.md:36-40`, `:157-161`, `:306-310`)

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

## Alternatives rejected

| Rejected option | Why rejected (as the source docs state it) |
| --------------- | ------------------------------------------ |
| SFU-held or server-side E2EE (platform holds L1 content keys) | Rejected by ADR-022 D4's accepted alternatives, cited via `webrtc-sfu.md:177`: violates the L1 disclosure rule |
| DTLS-SRTP-only with no E2EE layer | Rejected (proposed): the SFU terminates DTLS-SRTP and would hold the decrypt key, so L1 E2EE would not exist (`webrtc-sfu.md:242`) |
| SFrame now instead of Insertable Streams for the MVP | Rejected (proposed): the source doc resolves Insertable Streams for the MVP and defers SFrame (`webrtc-sfu.md:27`, `:630`) |
| Treating transport packets as permanently opaque to the SFU | Rejected as incorrect in the source doc itself: the SFU terminates DTLS-SRTP and sees headers and the cleartext KID; the guarantee is no-plaintext-frame-content, not header opacity (`webrtc-sfu.md:242`, `:168`) |
| Persistent or authoritative room state outside Valkey TTL | Rejected (proposed): room metadata is ephemeral with TTL reap (`webrtc-sfu.md:146`, `:227`) |
| Reusing the group ratchet (`session_seed`/`K_room`/`K_peer`, join/leave/tick) for 1-1 | Rejected by boundary: the ratchet is ADR-031's construction; this ADR proposes no ratchet for 1-1 |

## Consequences

- If accepted as proposed, the 1-1 media plane would carry a single L1 session
  key established out-of-band in the pre-session Temporal workflow, with
  client-side Insertable Streams encryption and an SFU that relays ciphertext
  while seeing only transport metadata, RTP headers, and the cleartext KID.
- The SFU/Gateway key-blindness claim would rest on ADR-022 D4 plus this ADR's
  D4, with transport keying/state and the TURN L3 platform key explicitly out
  of the L1 set.
- Clients would own the Insertable Streams transforms; the exact frame crypto
  (AEAD, KDF, nonce/IV, KID layout) would remain unpinned until Deferred D2 is
  ruled, and no implementation could proceed on an invented pin.
- Multi-tenancy isolation would rest on the Router-per-Room map plus
  ticket/TURN scoping as proposed in D5, with room state ephemeral by TTL.

## Deferred

| Item | Owner (proposed) | What it blocks | Trigger to revisit |
| ---- | ---------------- | -------------- | ------------------ |
| **D1 — Temporal L1 custody shape for 1-1.** The source doc states out-of-band establishment (`webrtc-sfu.md:168`) and trusted hold-and-distribute only via the ADR-022 D4 citation (`webrtc-sfu.md:177`); it does not state what Temporal derives, holds, for how long, or how copies reach each peer. `security` to rule, with `architect` framing | `security` (proposed) | Acceptance of D1 — the flow cannot be authorised while its custody premise is unstated | This ADR's review round |
| **D2 — Exact 1-1 key-derivation and frame-crypto pin.** No salt, info string, length, AEAD, KDF, or nonce/IV construction is stated for 1-1 in the source doc; the group pins live in ADR-031's source and are fenced off by the boundary above | `security` with `architect` framing (proposed) | Any 1-1 media-key implementation | This ADR's review round |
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
- `docs/adr/ADR-031-media-keys.md` — sibling group construction
  (`session_seed`/`K_room`/`K_peer` + ratchet); boundary stated above, restated
  nowhere here

## Review record

No review rounds have run. The review loop is pending explicit instruction —
no reviewers summoned, no verdicts appended.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | Cut this ADR as a draft carrying `webrtc-sfu.md` faithfully for the 1-1 scope, with Temporal custody shape and the exact key-derivation pin recorded OPEN | Source doc is design/spec with no status; only an ADR can authorise the key decisions, and the source states no custody shape or derivation pin to carry — inventing either would pre-empt `security`'s ruling (Refs: TKT-224) | Restating ADR-031's group pins for 1-1 (would collapse the stated 031/033 boundary); inventing 1-1 pins (no source basis); editing the source doc instead (a design doc cannot authorise) |
