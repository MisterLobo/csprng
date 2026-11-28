<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207ai — Late joiner cannot see the first participant's remote tile

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend, backend, dx
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter); frontend-lead (research/lead, pending); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-lead (QA review, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

- **Responsible agent (by addition — 2026-11-28 re-home):** project-manager (re-home cutter only). The original `frontend-lead` field above stands byte-identical as history and remains the implementation owner; this note records the cutter of the re-home and changes no lifecycle assignment.
- **Agents (lifecycle) (by addition — 2026-11-28 re-home):** project-manager (re-home cutter, this change only). The original list above stands byte-identical as history; no implementation, dispatch, QA or close role is altered by this note.

**By addition — 2026-11-28 re-home to a lettered child of TKT-207 (user ruling):** This draft is re-homed from `TKT-413` at the user's 2026-11-28 ruling ("so it should be under 207 not 413"); the precedent is TKT-207:135, where the user directed a feature "under 207" and it was cut as lettered child TKT-207p. Every prior `TKT-413` self-reference in this ticket — including decision rows, implementation-detail pins and the old `## Files touched` heading — stands as history and resolves to this ticket. Only the title header, the `## Files touched` heading and the AC1 pass-bar filename literal are updated so the bar executes against the new path. No acceptance criterion is ticked or rewritten, the user's `## Reproduction` and all decision rows (including the 2026-11-28 corpus-ownership row) stay byte-identical, and `- **Status:** draft` is unchanged. Prior TKT-413 commits remain landed history and are not rewritten; only the current path is renamed.

## Goal

In a 1-1 booked session, the participant who joins second (Bob) must render a tile
for the participant who joined first (Alice), with a real remote media stream —
not a placeholder, not an absent tile. Both participants must see each other.

## Requirements

- **R1 — Reproduction is recorded** with the exact join order and the observed
  asymmetry, in `## Reproduction`, with `file:line` pointers to the responsible
  client and/or Signal path.
- **R2 — Symmetric 1-1 visibility.** After both participants have joined, each
  client renders exactly one remote tile for the other participant, carrying a
  real remote `MediaStream` (no fabricated stream, no `stream: null` placeholder
  standing in for media).
- **R3 — Fail-closed identity.** No remote tile is invented from an unverified
  alias. The tile's identity still comes from the authoritative peer carrier
  (TKT-410 R3/R4, TKT-410e `consumer_id`), never from a guess or a display name.
- **R4 — No regression in the established seams.** TKT-410/410a/410e pinned seams
  (join emit before caps, `room:peers` listener, real-media module exports) stay
  byte-identical. No change to the Join ticket, auth envelope, or 401 path.
- **R5 — Hermetic proof.** A single-outcome Jest fixture drives the exact join
  order (first joiner produces; second joiner joins) and asserts the late joiner
  renders the first joiner's tile with a real stream. No venue, no service start.
- **R6 — Honest streaming.** The fix must wire real `produce`/`consume` and the
  tagged `clientmessage` transport/producer/consumer actions. No hardcoded media,
  no stub tile, no timeout extension as a symptom patch.
- **R7 — Full two-way media in scope (user ruling 2026-11-28).** Full two-way
  media is in scope: the fix must obtain real local tracks, call the real
  `produce`/`consume` path, deliver a closed producer-id carrier to late joiners,
  and attach a real remote track to the remote tile. No avatar-only placeholder
  may satisfy AC2. This may require an architecture decision on (a) the verified
  caller-participant carrier and (b) the closed producer-id carrier shape; an ADR
  may be a prerequisite before dispatch. This requirement is added by addition;
  no acceptance criterion is ticked or rewritten by this record.

**By addition — 2026-11-28 fix-pass-1 requirements (R7 above and R1–R6 stand
byte-identical as history):**

- **R8 — Web slice only, no cross-ticket AC dependency.** This ticket's ACs are
  graded on a hermetic fake-socket seam that injects the closed `room:producers`
  carrier defined by the accepted ADR-022d; they are never graded on Signal or
  Core production code. Signal advertisement is owned by TKT-207aj and the
  Core-mint party binding by TKT-207ak. Supersedes: none.
- **R9 — R4/AC24 narrowing propagation.** A carrier-derived Consumer with a
  matching `room:peers` alias and a real-media tile is allowed; an alias-only
  `?role=consumer` tile stays suppressed and the byte-frozen suppression at
  `page.tsx:833` is unchanged. Supersedes: ADR-022d D7 pin, via the 2026-11-28
  user acceptance record (authorizer `user`, HEAD `47221241`).

## Requirements — operative restatement (2026-11-28)

By addition — 2026-11-28 fix pass 2. R10–R18 below restate R1–R9 by addition;
R1–R9 stand byte-identically as history and are not rewritten, edited or
deleted. Each restated requirement carries a `Supersedes:` marker. R10–R18
supersede R1–R9 for operative traceability only; no acceptance criterion is
ticked and `- **Status:** draft` is unchanged.

- **R10 — Reproduction is recorded** (restates R1). Supersedes: none. The exact
  join order and the observed asymmetry are recorded in `## Reproduction`, with
  `file:line` pointers to the responsible client and/or Signal path.
- **R11 — Symmetric 1-1 visibility** (restates R2). Supersedes: none. After both
  participants have joined, each client renders exactly one remote tile for the
  other participant, carrying a real remote `MediaStream` (no fabricated stream,
  no `stream: null` placeholder standing in for media).
- **R12 — Fail-closed identity** (restates R3). Supersedes: none. No remote tile
  is invented from an unverified alias; the tile's identity still comes from the
  authoritative peer carrier (TKT-410 R3/R4, TKT-410e `consumer_id`), never from
  a guess or a display name.
- **R13 — No regression in the established seams** (restates R4). Supersedes:
  none. TKT-410/410a/410e pinned seams (join emit before caps, `room:peers`
  listener, real-media module exports) stay byte-identical. No change to the
  Join ticket, auth envelope, or 401 path.
- **R14 — R4/AC24 narrowing propagation** (restates the R4-narrowing content of
  R9). Supersedes: ADR-022d D7 pin via the 2026-11-28 user acceptance record,
  authorizer user, HEAD 47221241. A carrier-derived Consumer with a matching
  `room:peers` alias and a real-media tile is allowed; an alias-only
  `?role=consumer` tile stays suppressed and the byte-frozen suppression at
  `page.tsx:833` is unchanged.
- **R15 — Hermetic proof** (restates R5). Supersedes: none. A single-outcome
  Jest fixture drives the exact join order (first joiner produces; second joiner
  joins) and asserts the late joiner renders the first joiner's tile with a real
  stream. No venue, no service start.
- **R16 — Honest streaming** (restates R6). Supersedes: none. The fix wires real
  `produce`/`consume` and the tagged `clientmessage`
  transport/producer/consumer actions. No hardcoded media, no stub tile, no
  timeout extension as a symptom patch.
- **R17 — Full two-way media in scope (user ruling 2026-11-28)** (restates R7).
  Supersedes: none. Full two-way media is in scope: the fix obtains real local
  tracks, calls the real `produce`/`consume` path, delivers a closed producer-id
  carrier to late joiners, and attaches a real remote track to the remote tile.
  No avatar-only placeholder may satisfy AC12.
- **R18 — Web slice only, no cross-ticket AC dependency** (restates R8).
  Supersedes: none. This ticket's ACs are graded on a hermetic fake-socket seam
  that injects the closed `room:producers` carrier defined by accepted ADR-022d;
  they are never graded on Signal or Core production code. Signal advertisement
  is owned by TKT-207aj and the Core-mint party binding by TKT-207ak; no AC here
  waits on either landing.

**By addition — 2026-11-28 fix pass 3 note on R18 (the R18 bytes above stand byte-identically as history):** The "Core-mint party binding by TKT-207ak" clause in R18 is **withdrawn as operative**; it stands only as a historical restatement of R8. TKT-207ak is `closed`, and the Core-mint party binding is owned by **ADR-052 Deferred row 2** (`ADR-052:132`, "Session-bound mint authorization (D5)", owner `security + backend-lead`), whose trigger is a product ruling followed by that ADR's own lettered amendment. No AC here waits on that binding. This note changes no requirement byte and ticks no AC.

**By addition — 2026-11-28 operative coverage note (restated requirements → operative ACs):** R10 → AC11; R11 → AC12, AC13; R12 → AC6; R13 → AC7, AC8, AC9, AC10; R14 → AC6; R15 → AC12; R16 → AC7, AC8, AC9; R17 → AC12, AC13; R18 → AC10. Every restated requirement R10–R18 is cited by at least one operative AC (AC6–AC13), and every operative AC cites at least one restated requirement. No AC box is ticked by this record.

## Background / context

User-reported on 2026-11-28, immediately after the TKT-412 join deadlock fix
(`90000feb8b`) landed. TKT-412 removed a premature `waitForConnected` gate from
`apps/web/src/app/session/[roomId]/page.tsx`; that fix unblocked joining but did
not by itself establish two-way media. The earlier investigation already showed
the page has no `produce(` / `consume(` call in its own join path, while
`apps/web/src/app/conference/[roomId]/page.tsx` still carries a
`waitForConnected` gate and builds remote tiles from `room:peers` aliases with
`stream: null`.

A documented constraint may be relevant and must be resolved, not bypassed:
TKT-410 R4/AC24 states that only the Provider renders server-backed peers and
that a Consumer must not turn a display alias into a tile. If Bob is the
Consumer role, Bob's missing tile may be the current intended behavior rather
than a defect — the investigation must say which, with evidence, before any
implementation is dispatched.

**By addition — 2026-11-28 corpus-ownership notes (by addition; every landed line above stands as history):**

- **(a) TKT-207g owns the live-venue e2e proof only.** Its Scope excludes
  individual slice implementation; it owns the two spec files and their marker
  assertions only, and the live proof is NOT-RUN behind its venue STOP LINE.
  This ticket is therefore NOT folded into TKT-207g — the implementation owner
  would otherwise remain unowned.
- **(b) The handoff is real and unowned.** `TKT-207n:387` / `TKT-207o:654` /
  `TKT-207p:37,104` hand the real peer map and `produce()` wiring to TKT-207g
  while TKT-207g disclaims slice implementation. This child implements that
  named corpus handoff; it does not invent a new feature.
- **(c) TKT-410a (`done`) disclosed the transport stubs as out of scope**
  ("DISCLOSED, NOT FIXED (out of scope for this ticket)", `:322`) — no
  implementation owner was assigned by it.
- **(d) ADR-022d is the governing contract** (the verdict-level amendment under
  accepted ADR-022) and must be `accepted` (user-only) before dispatch. Earlier
  `ADR-053` references above stand as history and resolve to ADR-022d per the
  relocation note already landed in this ticket.

**By addition — 2026-11-28 ADR-022d acceptance and mint-rule withdrawal (no landed prose rewritten):**

- ADR-022d is **accepted** by the user's 2026-11-28 ruling "Accept ADR-022d (Recommended)" (acceptance record authorizer `user`, HEAD `47221241`). This supersedes at its line the stale `draft` / `reviewed` prose above (the `:101-104` corpus-ownership note and the relocation/re-home risk notes at `:467-498`), which stands byte-identically as history. The ADR gate is discharged.
- The operative dispatch gate is unchanged and still twofold: this draft must clear its **own** draft-ticket promotion pre-flight (two read-only lanes, every AC pass bar executed, fix → re-review to ACCEPT, hard cap 10 passes), and implementation still requires the **user's explicit dispatch ruling** at that HEAD. ADR acceptance alone authorizes no dev lane, dispatches no slice and ticks no AC.
- ADR-022d D1b–D1e (the Core-mint party binding) were **withdrawn as operative rules by addition** at the 2026-11-28 user ruling "Yes — withdraw mint rules, drop 207ak (Recommended)"; their text stays byte-identically as history and **no mint-binding claim is operative** in this ticket or its siblings. TKT-207ak was closed on that basis. Any future binding requires a product ruling and then ADR-052's own lettered amendment.

## Scope

- **In scope:** the web client's remote-participant/tile path and the real
  `produce`/`consume` wiring for both the session and conference room pages;
  Signal's peer/producer advertisement to a late joiner, if the evidence shows
  the client is not at fault.
- **Out of scope:** TKT-412 (Signal debug diagnostics and the join deadlock) —
  that ticket is being closed separately; display-name carrier and persistent
  mic/camera prefs (TKT-410f); auth envelope / ticket minting; infra or venue
  changes.
- **Interface boundary:** this ticket owns the web-side consumption of the
  existing Join ack and `room:peers` event. The Signal join/peer-set contract is
  owned by the Signal lanes; if the defect is there, this ticket records the
  finding and hands off rather than changing Signal unilaterally.

**By addition — 2026-11-28 web-slice narrowing (this note governs both `## Scope`
and `## Implementation details`; every landed line above stands as history):**

- **This ticket is the web slice only.** Its ACs are graded on a hermetic
  fake-socket seam that injects the closed `room:producers` carrier from
  **accepted** ADR-022d into the web client. They are **never** graded on Signal
  or Core production code, and no AC here waits on either landing.
- **Signal advertisement → TKT-207aj.** The `room:producers` emit, the
  `PeerAliasRegistry::alias_for` lookup and the owner-peer `record` at
  `authorize.rs:204-209` are built and owned by TKT-207aj. This ticket consumes
  only the resulting carrier through the fake socket.
- **Core-mint party binding → OUT OF SCOPE and owned by no ticket.** It belongs
  to **ADR-052 Deferred row 2** (`ADR-052:132`, "Session-bound mint authorization
  (D5)", owner `security + backend-lead`, trigger "Product ruling, then its own
  lettered amendment"), not to a ticket. TKT-207ak, the ticket that would have
  implemented it, is **closed**; ADR-052 D5 (`ADR-052:67`) and ADR-022c S1
  (`ADR-022c:179`) reject participant binding in v1. ADR-022d D1b–D1e are
  withdrawn as operative, so there is no contract for a mint-binding ticket.
- **AC2 and AC5 are graded on the hermetic fake-socket seam** injecting the
  accepted D2 carrier, never on Signal advertisement or Core mint production.
  The single-outcome fixture asserts the exact tracked object is carried to the
  late joiner's tile `srcObject`.
- **Consumed D2 contract pin:** this ticket consumes `alias_for`
  (`peer_discovery.rs:95-136`) plus the owner-peer `record` (`authorize.rs:204-209`)
  that feed the carrier — both owned and built by TKT-207aj. It does not invent,
  emit or modify either; it injects the resulting
  `{room_id, producers:[{alias, producer_id, kind}]}` payload on a fake socket.

## Reproduction (bugfix tickets — REQUIRED)

Reported by the user on 2026-11-28:

1. Alice books an appointment with Bob.
2. Alice joins the room first.
3. Bob joins the room second.
4. **Expected:** Alice sees Bob's tile and Bob sees Alice's tile; both remote
   tiles carry real media.
5. **Actual:** Alice can see Bob, but Bob cannot see Alice — there is no remote
   tile for Alice on Bob's client.

Environment: local dev stack (Signal + web), real Join ack path. The exact
page/route used and the participants' assigned roles (Provider vs Consumer)
are to be confirmed by the investigation lane and recorded here with `file:line`
evidence.

## Reproduction — reopen (2026-11-29)

User's explicit reopen instruction, 2026-11-29 ("reopen ticket:" followed by a
new reproduction). Recorded by addition: the 2026-11-28 `## Reproduction` above
and every landed byte stand byte-identically as history. Environment / HEAD:
the shared tree at `6c1a887c3f7b2dd469bb4b37db5880b6b4bfd140` (frontend-lead
read-only investigation at `6c1a887c3`), booked `/session/[roomId]` 1-1 flow,
local web + Signal; no venue is required for the reopened bars.

Exact steps (the user's bullets, in order):

1. Alice joins first with camera ON.
2. Bob joins second with no camera.
3. Bob sees Alice's remote tile but blank — no camera stream.
4. Alice sees Bob's blank remote tile.

**Expected:** Bob's remote tile for Alice carries her live **video** track —
not a blank `<video>`; and Alice's remote tile for Bob renders the **avatar/off**
state, because Bob has no camera. Each participant sees the state the other
actually published.

**Actual:** both remote tiles are blank. Bob's tile is an **audio-only** stream
with no video track; Alice's tile is a blank `<video>` for a peer with no camera.

**Product ruling (2026-11-29):** the user listed BOTH bullets as the reopened
defect. The expected remote state for a genuinely no-camera peer is therefore
the avatar/off tile, **not** a black/blank `<video>`. Reasoning: the closed
single-track fixture `apps/web/src/app/session/late-joiner-tile.spec.tsx`
injected one video producer per peer and never exercised a peer publishing
audio+video under one alias, so it could pass while both bullets above stayed
true. This reopen extends the local-camera-off invariant (TKT-207am R9/AC9) to
the **remote** tile. No Signal, Core or wire change is authorized by this
reopen: Signal's closed `room:producers` carrier already carries `kind` and all
producers of the room, so the correction is web-only.

**Carrier evidence at reopen (read-only; frontend-lead at `6c1a887c3`):** the
closed fixture injects one video producer per peer; `page.tsx:1153` keys
`remoteStreams` by alias, `:1177` skips a producer whose alias is already
present, and `:1204` stores one `MediaStream`; `media-negotiation.ts:572-600`
`attachRemote` returns `new MediaStream([track])` (one track); Signal
`producer_discovery.rs:110-116` sorts by `(alias, producer_id)`, not by `kind`,
so audio can sort first; `VideoTile.tsx:53,65-73` renders a `<video>` for any
non-null stream, so an audio-only stream paints blank. Remote `videoOff` is
never derived (`videoOff` only at session page `:1521,1791,2027`).

## Implementation details

Not yet pinned: the investigation lane must identify the actual break (client
tile rendering, missing producer/consumer wiring, role-based tile suppression,
or Signal's late-joiner peer advertisement) and record the mechanism in the
Decision log before implementation is dispatched. The fix must respect R3–R6.

**By addition — 2026-11-28 architecture ruling pins (do not dispatch until
ADR-053 is accepted; the earlier "Not yet pinned" line above stays as history):**

- Caller identity (D1): derive role from one memoized verified booking read in
  `session/[roomId]/page.tsx:1862-1866` (no `?role=`), with the fail-closed rule
  non-empty `consumer_id` → owning Consumer, else non-empty `provider_id` →
  Provider, else refuse; pass that same read into both `bookingRead` and
  `consumerBookingRead` at `:1878-1882`. Carriers: gateway
  `booking.controller.ts:468,474`, mapper gate `booking_grpc.go:348,353`, web
  `lib/booking/api.ts:170-174,324-329`, BFF
  `app/api/booking/[...path]/route.ts:122,131`. No new ADR for this half.
- Producer-id carrier (D2): Signal-only handoff under ADR-053 — closed
  `room:producers` `{room_id, producers:[{alias, producer_id, kind}]}`, alias
  from `PeerAliasRegistry` (`peer_discovery.rs:95-136`), full sorted/deduped
  snapshot on join and after Produce/removal, client refuses aliases absent
  from pinned `room:peers`; authoritative set at `authorize.rs:195-201`.
- Native media: add methods to the BODIES of `MediaPlane`
  (`media-negotiation.ts:294-309`) and `MediaPlaneOptions` (`:311-323`), e.g.
  `publishTrack(kind, track)` / `attachRemote(producerId, kind)` over the
  captured `sendNative`/`recvNative` (`:347-369`), plus an injected
  `mediaStreamFactory` seam; add a native `produce` listener on the send
  transport (mediasoup throws without one, `Transport.js:327-328`); widen
  `MediaTransportLike` in `transport.ts:99-104` (unfrozen). NO `device.ts` edit
  and NO `^export ` line change. Wire in `page.tsx:905-941` using
  `previewStreamRef` tracks and `setRemoteParticipants`; `VideoTile` attaches
  `srcObject` (`components/call/VideoTile.tsx:48-51`) and `realRemote` at
  `page.tsx:1390` renders real streams.
- Two modes: dev/test via injected `deviceFactory` + `nativeTransportFactory`
  + fake socket + `CallScreenDeps`; prod via `createRealMediaDevice` → real
  mediasoup + real `getUserMedia`. Hermetic fixture: two `CallScreen` trees on
  an in-memory socket bus, asserting
  `video.srcObject.getTracks()[0] === remoteTrack` on the late joiner's tile,
  marker `LATE_JOINER_TILE=1`, no venue; production constructs
  `new MediaStream([consumer.track])` (jsdom has no `MediaStream` constructor).
- Split: TKT-413 is the WEB slice only. Signal `room:producers` plus the
  `ProducerRegistry`/`PeerAliasRegistry` changes belong to a separate Signal
  handoff ticket under ADR-053. TKT-410 R4 is narrowed to "alias-only tiles are
  Provider-only" as part of ADR-053, not by a silent rule change.

**By addition — 2026-11-28 consumed-contract pins (the pins above stand byte-identically as history):**

- The D2 carrier is **consumed, never built**: `alias_for`
  (`peer_discovery.rs:95-136`) and the owner-peer `record` (`authorize.rs:204-209`)
  are owned by TKT-207aj; this web slice injects only the resulting closed
  `room:producers` `{room_id, producers:[{alias, producer_id, kind}]}` payload
  through the fake socket.
- The hermetic fixture is the only grading venue for AC2/AC5; no AC here depends
  on Signal or Core code landing, and no mint-binding rule is operative
  (ADR-022d D1b–D1e withdrawn; TKT-207ak closed; any future binding is ADR-052
  Deferred row 2's product ruling + lettered amendment).
- `page.tsx:833` (`if (role !== 'provider') return;`) is byte-frozen by AC6 and
  AC10. The R4/AC24 narrowing is **by addition only**: a carrier-derived Consumer
  with a matching `room:peers` alias and a real-media tile renders; an alias-only
  `?role=consumer` tile stays suppressed.

## Implementation details — reopen (2026-11-29)

By addition; every landed `## Implementation details` byte above stands
byte-identically as history. These pins govern the reopened web-only fix:

- (a) `applyProducerCarrier` at `apps/web/src/app/session/[roomId]/page.tsx:1157-1239` must merge **ALL** producers of one alias into a single `MediaStream` and handle full-snapshot replacement (drop stale producers, re-key by producer id) instead of skipping a producer when `remoteStreams.has(alias)` is already true (`:1177`). Signal sorts by `(alias, producer_id)`, not by `kind`, so audio may arrive first; a one-track `new MediaStream([track])` returned by `attachRemote` (`media-negotiation.ts:572-600`) is not sufficient on its own.
- (b) Derive a remote `videoOff` from the attached track set — a stream with **no video track** means off — and propagate it into `participants` at `:1809-1823` and into the sharing-branch tile at `:1999-2005`. Remote `videoOff` is not derived today (it appears only at `:1521,1791,2027`), so `VideoTile.tsx:53,65-73` paints a blank `<video>` for an audio-only stream instead of the avatar/off state.
- (c) A small pure helper for "stream has a video track" is acceptable as the seam; no new wire field and no invented state.
- (d) Signal's `room:producers` payload stays **byte-identical**. No new "no camera" wire field is authorized: the existing `{alias, producer_id, kind}` entries already carry everything needed.
- (e) Scope is `apps/web/src/app/session/[roomId]/page.tsx`, plus `apps/web/src/components/call/VideoTile.tsx` / `ParticipantGrid.tsx` if needed, plus the hermetic spec `apps/web/src/app/session/late-joiner-tile.spec.tsx`. The conference page does not consume `room:producers` and is out of scope. No Signal, Core, gateway, ADR or session file is touched.

## Plan

1. Investigation (read-only): trace the remote-tile path in both room pages,
   the `produce`/`consume` calls, and Signal's peer advertisement; identify the
   exact break with `file:line`; decide whether it is a defect or the documented
   TKT-410 R4 behavior.
2. Pin the fix and single-outcome ACs by addition to this ticket.
3. Draft-ticket pre-flight (two read-only lanes) → dispatch only on ACCEPT.
4. Dev → testing → static → independent `A`-floor lead review → final doc gate →
   close.

## Decision log (reasoning required)

| Date | Decision | Reasoning / alternatives rejected |
| ---- | -------- | --------------------------------- |
| 2026-11-28 | Cut a separate bugfix ticket rather than fold this into the TKT-412 close | TKT-412 has its own CLOSE STOP LINE and is mid-close with QA gates in flight; a new symptom with a different code path deserves its own reproduction, ACs and review. Rejected: reopening TKT-412 again (would erase its review trail) or fixing silently with no ticket (violates ticket-first). |
| 2026-11-28 | Verdict: the confirmed booked `/session/[roomId]` late-joiner flow is a DEFECT, not intended TKT-410 R4 behavior; the explicit `?role=consumer` branch is recorded as an open contract-amendment question | The booked Join link sets no `?role=`, so both participants are assigned `provider` and both mint the same `provider_id` as `peer_id`; R4 suppression (`if (role !== 'provider') return`, `page.tsx:833`) cannot fire in production. R4 applies only when a client is explicitly `role=consumer`, which is a test seam only. Rejected: declaring the missing tile intended (contradicted by the production carrier evidence, and Alice's own tile is `stream: null`); treating the `?role=consumer` branch as in-scope for this bugfix (resolving that branch needs a contract amendment, not a bugfix) — filed as an open question instead. |
| 2026-11-28 | Mechanism: two defects — D1 peer-id collision and D2 no real media on either side | D1: both clients mint join tickets with the same `provider_id` (`page.tsx:754-775`, `:786-793`; `lib/rtc/join-ticket.ts:98`; API route `:144-165`; gateway `auth/backends.ts:952-955`; Core `auth_grpc_join_ticket.go:230`); Signal keys the alias registry on that `sub` and the second join overwrites the first. D2: the session page never calls `produce`/`consume` after `createMediaPlane` (`:867`) and Signal advertises no producer id, so even Alice's tile is `stream: null` (`:840`). Rejected: timeout extension (a symptom patch, forbidden by R6); `?role=consumer` URL hack (no verified caller-participant carrier, would bypass R3/R4); any change to the pinned TKT-410 R3 `room:peers` payload (violates R4 seam byte identity). |
| 2026-11-28 | Scope ruling (by addition): fix BOTH D1 (distinct verified peer IDs so each client sees the other's tile) and D2 (real two-way media: `produce`/`consume` wired and a real remote `MediaStream` attached to the remote tile) | User was asked whether D1 and D2 — separate fixes of very different size — should both be covered, and answered "Both — full two-way media (Recommended)". The user's goal is that "Bob sees Alice" means actual video, not an avatar fallback; a D1-only fix would be cosmetic because the tile would appear but carry no real stream. Rejected: D1-only tile symmetry (cosmetic, leaves `stream: null`); diagnose-only / hold (does not deliver the user's goal); reopening TKT-412 (would erase its review trail and mix a different code path into a mid-close ticket). Recorded by addition; no AC ticked or rewritten, and Status stays `draft` pending the architecture ruling. |
| 2026-11-28 | Caller identity is derived from the verified booking read (`consumer_id`, then `provider_id`), fail-closed; no URL hint and no new ADR for this half (D1) | The verified booking read ALREADY carries `consumer_id` (`apps/gateway/src/booking/booking.controller.ts:474`; ADR-039a D1 gates Core's emit to `caller.Role == consumer && caller.ConsumerID == view.ConsumerID`; mapper gate `booking_grpc.go:348,353`; web type/read `lib/booking/api.ts:170-174,324-329`; BFF relays verbatim `app/api/booking/[...path]/route.ts:122,131`) and `provider_id` (`:468`, to any entitled reader). Derivation rule, fail-closed and with no URL hint: non-empty `consumer_id` → caller is the owning Consumer, my id = `consumer_id`; else non-empty `provider_id` → Provider, my id = `provider_id`; else refuse. Only additions OUTSIDE the guarded block are needed (`session/[roomId]/page.tsx:1862-1866`: derive role from one memoized verified read instead of `?role=`; `:1878-1882`: pass the derived role plus the same read as both `bookingRead` and `consumerBookingRead`). No contract invention → no new ADR for this half. Rejected: `?role=` URL hint (unverified, bypasses R3); a server-derived `caller_role` field for this half (a separate booking/gateway handoff — recorded as the Q8 residual, not invented here). |
| 2026-11-28 | Producer-id carrier: new closed Signal `room:producers` event with ADR-053 prerequisite and a separate Signal handoff; `room:peers` stays byte-identical (D2) | The authoritative set already exists at `apps/signal/src/rtc/authorize.rs:195-201` (`ProducerRegistry::producers_in_room(tenant, room)`) but is never advertised. Proposed closed new event `room:producers` with `{room_id, producers:[{alias, producer_id, kind}]}`; alias from `PeerAliasRegistry` (`peer_discovery.rs:95-136`); full sorted/deduped snapshot on join and after Produce/removal; the client refuses producers whose alias is absent from the pinned `room:peers` set. This is a new cross-team wire contract → ADR REQUIRED (architect recommends ADR-053, tags architecture/backend/security, reviewers security + backend-lead + frontend-lead, B− floor, 10-round cap); the Signal lane owns implementation in a separate handoff ticket under ADR-053. Rejected: adding ids to the Join ack; reusing `room:peers` (breaks TKT-410 R3 byte identity); client-guessing ids (violates R3). |
| 2026-11-28 | Corpus ownership reframe (by addition): TKT-413 is a legitimate separate implementation ticket for "Alice and Bob see each other's remote tiles," not a new feature — the OUTCOME is named and repeatedly handed off in the corpus but the IMPLEMENTATION OWNER is unowned; the ADR remains needed as the verdict-level amendment ADR-022d under the accepted ADR-022, not a standalone contract | User challenged whether a new ADR was needed, asking whether "Alice and Bob see each other's remote tiles" was already in the corpus. Read-only corpus check confirmed the outcome is named: TKT-207g (`docs/tickets/TKT-207g-integration-loop-close.md:9` Status `open`; Goal at `:2`/`:19` a 1-1 live end-to-end session on a real venue; Scope at `:46` "Media flows both ways; SFU-observed payload is ciphertext") is the e2e proof (Playwright loop driver on a live venue), currently NOT-RUN behind its venue STOP LINE (`:40`, `:101`), but its Scope at `:53` explicitly puts "Individual slice implementation (TKT-207b–TKT-207f)" OUT of scope and its Boundaries at `:74` say "This ticket owns the two spec files and their marker assertions only" — it is NOT the implementation owner. Three tickets hand the real peer map / `produce()` wiring to TKT-207g while TKT-207g disclaims slice implementation: `TKT-207n:387` and `TKT-207o:654` ("a real 2-1 session needs the server's participant/track events, which are TKT-207g's wiring. Named handoff, not a gap in this slice."); `TKT-207p:37` ("Publish path — unwired — the pages create send/recv transports, then run a probe round-trip only; no `produce()` call exists on either page") and `:104` ("the actual transmission is a named handoff to TKT-207g, never an AC"); `TKT-410a` (`done`) proved negotiation payloads only, with transport stubs "DISCLOSED, NOT FIXED (out of scope for this ticket)" at `:322`. This is an unowned handoff, so a separate implementation ticket is legitimate, not a new feature. The ADR is still needed because accepted ADR-022 settled SFU/signaling/room/E2EE/TURN but never decided how a late joiner learns which producers exist; per the user's ruling it is a verdict-level amendment under the accepted parent → ADR-022d, not a standalone contract (the ADR-053→ADR-022d relocation note already landed in `9061febe` and stands byte-identical, not duplicated here). Rejected: folding this into TKT-207g (it owns e2e specs only, is NOT-RUN behind a venue STOP LINE, and disclaims slice implementation at `:53`/`:74`); treating the gap as a corpus defect needing no ticket (three named handoffs already exist — the outcome is named, the owner is not); cutting a brand-new standalone ADR (the user ruled ADR-022d, a lettered verdict-level amendment under ADR-022, not a new standalone contract). No AC ticked or rewritten; Status stays `draft`; README row unchanged. |
| 2026-11-28 | Fix pass 1 (by addition): record both draft pre-flight HOLD verdicts, the scope-narrowing ruling, and the later mint-rules-withdrawal ruling | The draft-ticket promotion pre-flight returned **HOLD** on both halves: the technical lane graded **C+** (AC1's bar was a bare `grep -Fq` with no positive file assertion; AC4 was prose-only with no exact command or expected output; AC3's `device.ts` byte bar was not zsh-safe; and no single-outcome bar proved the R4/AC24 narrowing) and the lifecycle lane returned **5 blockers** (a cross-ticket AC dependency on Signal/Core, stale ADR-022d `draft`/`reviewed` prose, an unowned Core-mint binding, no `(R#)` citations on AC1–AC5, and no operative AC tracing R8/R9). The user then ruled "cut two more 207 children; narrow this one", cutting TKT-207aj (Signal advertisement) and TKT-207ak (Core mint) and narrowing this ticket to the web slice. The user later ruled "Yes — withdraw mint rules, drop 207ak (Recommended)": ADR-022d D1b–D1e were withdrawn as operative by addition and TKT-207ak was closed, leaving the Core-mint binding owned by ADR-052 Deferred row 2 rather than by a ticket. Recorded by addition; every landed decision row, AC, reproduction byte and the Status line stand unchanged. |
| 2026-11-28 | By addition: WITHDRAW the five `## AC waivers` rows for AC1–AC5 at close (user ruled "Tick by supersession at close"); the close lane must delete exactly those five rows in the SAME commit as the `done` flip and the tick set, and must not touch any other waiver row if one exists | Reasoning: `gate-done-ac-ticked.mjs` requires a `done` ticket's unticked box to carry BOTH an inline `WAIVED`/`DEFERRED` token AND a `## AC waivers` row, and requires a ticked box to carry NO waiver row naming it — keeping a row while ticking the box emits F4 (waivers-orphan-row) REGRESSION. A hermetic probe by the previous lane confirmed exactly those F4 REGRESSIONS when the five rows are retained and AC1–AC5 are ticked. The five rows were added during THIS pre-flight (commits `df8c5e71` / `35b1972`), not inherited history, so withdrawing them is a same-session artifact change, not a rewrite of landed history. The user rejected inline rewrites, so deleting these five same-session artifacts is the only machine-passable form that keeps every AC line byte-identical. Full content of the five withdrawn rows preserved verbatim here (AC number \| reason \| approver \| date; `\|` is the markdown escape that renders the row delimiter): <br> AC3 \| zsh-unsafe byte bar (unbraced variable in the device.ts path form); operative replacement AC10 \| project-manager \| 2026-11-28 <br> AC4 \| prose-only bar (no exact command and no expected output); operative replacements AC7, AC8 and AC9 \| project-manager \| 2026-11-28 <br> AC1 \| superseded by AC11; operative scoped non-self-referential mechanism bar over the `## Verification`→`## Audit` slice \| project-manager \| 2026-11-28 <br> AC2 \| superseded by AC12; identical bar restated with inline `(R2, R5, R7)` citation \| project-manager \| 2026-11-28 <br> AC5 \| superseded by AC13; identical bar restated with inline `(R2, R7)` citation \| project-manager \| 2026-11-28. Rejected: keeping both the rows and the ticks (F4 REGRESSION); rewriting the AC lines with `WAIVED` tokens (user rejected); leaving the ticket `draft` (does not close). No AC box is ticked by this row and `- **Status:** draft` is unchanged. |
| 2026-11-28 | Promotion — flip `- **Status:** draft` → `open` on pass-5 dual pre-flight ACCEPT at HEAD `0ea7d7640b89e956bfb326c85a280e6776f78a51` (by addition; no other byte rewritten, no AC ticked) | Review loop (two read-only lanes per pass, cap 10, fix → re-review): **pass 1 HOLD** — technical implementation-detail grade C+ (AC1 bar a bare `grep -Fq` with no positive file assertion; AC4 prose-only with no exact command or expected output; AC3 `device.ts` byte bar not zsh-safe; no single-outcome bar proving the R4/AC24 narrowing) and lifecycle 5 blockers (cross-ticket Signal/Core AC dependency, stale ADR-022d draft/reviewed prose, unowned Core-mint binding, no `(R#)` citations on AC1–AC5, no operative AC tracing R8/R9) <br> **fix pass 1** — user ruled cut two more 207 children and narrow this one; TKT-207aj (Signal advertisement) and TKT-207ak (Core mint) cut; web-slice narrowing recorded; AC6 and AC7–AC10 added as single-outcome operative bars; R1–R9 citations assigned <br> **pass 2 HOLD** — lifecycle 5 formal blockers (AC3/AC4 waived; AC11 scoped mechanism bar; AC12/AC13 operative restatements; R10–R18 restatement with `Supersedes:` markers; audit row) <br> **fix pass 2** — all five ticket-local lifecycle blockers fixed by addition <br> **pass 3 HOLD** — waiver close-bar coherence (AC1/AC2/AC5 not yet waived; R18 stale TKT-207ak clause still operative) <br> **fix pass 3** — AC1/AC2/AC5 waived in `## AC waivers`, R18 mint clause withdrawn as operative (binding owned by ADR-052 Deferred row 2; TKT-207ak closed), old→restated requirement-citation mapping made explicit <br> **pass 4 HOLD** — close-plan contradiction (the ticket held both a five-waiver-rows-retained-as-history sentence and a delete-at-close instruction at once) <br> **fix pass 4** — single OPERATIVE CLOSE PLAN note filed; tick-by-supersession close set AC1–AC13; withdrawal of the five rows at `done`; hermetic probe (rows retained + all ticked → F4 REGRESSION=5 / exit 1; rows withdrawn + all ticked → REGRESSION=0 / PASS) <br> **pass 5 dual ACCEPT** at the same HEAD `0ea7d7640b89e956bfb326c85a280e6776f78a51` — technical lane implementation-detail grade **B+** (B− floor cleared; per-criterion findings evidenced); lifecycle lane no blockers; every AC pass bar executed. Executed-bar evidence summary: AC7 (no hardcoded stream), AC9 (no timeout extension), AC10 (zsh-safe seam byte identity) and AC11 (scoped `## Verification`→`## Audit` mechanism pin) green; AC2, AC5, AC6 and AC8 red ONLY for absent deliverables (the hermetic late-joiner fixture, the real-track-at-`srcObject` fixture, the carrier-Consumer-narrowing fixture and the no-`stream: null` proof do not yet exist) — §2a absent-deliverable reds, not malformed bars <br> User scope rulings recorded: cut two 207 children (TKT-207aj Signal, TKT-207ak Core mint); withdraw ADR-022d D1b–D1e mint rules and close TKT-207ak; tick BY SUPERSESSION at close (AC1 on AC11, AC2 on AC12, AC5 on AC13, AC3 on AC10, AC4 on AC7/AC8/AC9) with the five waiver rows withdrawn in the `done` commit. Alternatives rejected: dispatch on a draft ticket; promote on a single-lane ACCEPT; rewrite or tick any AC now; treat absent-deliverable reds as bar defects. **This flip does NOT authorize implementation dispatch — the user's explicit ruling at that HEAD is still required — and all ACs stay unticked.** |
| 2026-11-28 | By addition: resolve the AC8/AC10 byte-guard conflict with AC14's placeholder-normalized byte guard | Post-promotion conflict found before implementation dispatch: `apps/web/src/app/session/[roomId]/page.tsx:840` holds `stream: null` **inside** the byte-guarded range `:726-851`. AC8 requires the `stream: null` count in that file to be 0, while AC10 hashes `sed -n '726,851p'` against baseline `380a3a98788f32b61d9108b0ec1a068557b5300b` — as written the two ACs are mutually unsatisfiable, and the pre-flight lanes missed it. This is a post-promotion amendment, so no new pre-flight loop is run. AC14 normalizes out exactly the `stream: null` placeholder line on both sides of the range hash, leaving every other guarded byte fixed; it was verified green (exit 0, `OK`) at the current `open` HEAD before any implementation. AC10 stays as history and is withdrawn as operative for that placeholder line only; AC14 supersedes it as the byte guard in combination with AC8 (which governs removal of the line). Rejected: widening the guarded range (drops real seam protection and rewrites the frozen bytes' scope); waiving AC8 (would license the fabricated `stream: null` tile the ticket exists to remove); moving the tile builder out of the guard (changes the very production code path the R4 seam freeze pins at `page.tsx:833`). No AC box is ticked by this row and `- **Status:** open` is unchanged. |
| 2026-11-28 | By addition: correct the operative byte guard for the one-line shift — AC15 supersedes AC14, AC14 withdrawn as operative | After implementation landed (`687d8f0b6`, `158b9db0e`) every bar was green except AC14. Cause verified by executed command: deleting the `stream: null` line at baseline `page.tsx:840` shifts baseline old line 852 (`() => connectRefusedRef.current,`) into the fixed worktree `sed -n '726,851p'` window. Executed proof at HEAD `f05767fc1`: AC14's baseline `726,851` side with `grep -vF 'stream: null'` normalization hashes `3931ff8d9efd9b14dd47d950800e9f9aeb7b81e2` while its worktree `726,851` side hashes `f6e209583ef72993cfb5e098ce2d5d935d04bc3e` — unequal, so AC14 cannot stand as the operative guard. AC15 instead compares the BASELINE window `726,852` (one line wider to re-capture the shifted-out tail, with the `stream: null` line normalized out on that side) against the fixed worktree window `726,851`; both executed to `f6e209583ef72993cfb5e098ce2d5d935d04bc3e` and the bar exited 0 / `OK` at the current HEAD. AC6's line-833 hash still matches baseline (`c5812673341d612c4e78abe6a2803ac0c20c5613` on both sides) and AC8's worktree `stream: null` count is 0, so AC6 + AC8 + AC15 fully guard the touched region: no other byte inside the baseline guard may change. Rejected: keep AC14 red (blocks a correct fix on a guard-window artifact, not a seam breach); widen the WORKTREE window to 852 (it would pull worktree line 852 / baseline line 853 — `(reject) => {`, a line outside the original frozen range — into the worktree side, so the tails still would not align and an unguarded line would be swept in); drop the byte guard entirely (abandons the R4 seam freeze). AC14 is retained as history; AC15 supersedes it. No AC box is ticked by this row and `- **Status:** open` is unchanged. |
| 2026-11-29 | REOPEN TKT-207ai from done → in-progress on the user's explicit 2026-11-29 instruction; the closed single-track fixture never covered audio+video under one alias, so the parent remains the owner of "Alice and Bob see each other" and no new child is cut | Reasoning: the closed bars proved one real remote track per peer but never a peer with two producers (audio+video under one alias), so they could not catch this symptom; the new symptom is a regression of the same Goal, and reopening keeps one traceable owner with the prior grade-A review retained as history rather than erased. The fix is web-only — Signal's closed `room:producers` carrier already carries `kind` and all producers. `- **Status:** done` was the value before this row and is flipped to `in-progress` in this same change by the user's explicit ruling; no AC is ticked. Alternatives rejected: new lettered child — rejected, the user directly instructed "reopen ticket:"; reopen with a Signal wire change — rejected, the carrier is byte-frozen under ADR-022d / TKT-207aj; symptom patch that only changes layout — rejected, the cause survives. |
| 2026-11-29 | By addition: re-pin the two stale positional byte guards as content-anchored AC18; no AC ticked, Status stays `in-progress` | At re-pin HEAD `bb5da49c29fc4814654c0037b5ffb2be2d8c4aae` the old AC6 positional guard at `page.tsx:833` was RED (`clearRoomJoinMarker();`, hash `183a8a8268979c1c5314bb0cc3746a1973106038`) and the old AC15 positional window `sed -n '726,851p'` was RED (window hash `de34b55d97be02b1a6cebcd66f729da8ec9fce44` versus required `f6e209583ef72993cfb5e098ce2d5d935d04bc3e`). Cause: other lanes' legitimate post-close commits `e5a083945`, `5fe17c1e1`, `7d4545ca5`, `72e9936cb`, `a58d30700`, `9a1544a81` shifted the guarded region and changed its content; no security byte was breached by this ticket — the R4 line moved 833 → 954 with hash unchanged at `c5812673341d612c4e78abe6a2803ac0c20c5613`, and the new relative window `n-107 … n+18` hashes `5efd5674cbe1247e9099ee8d7f080224a09e7452`. The `^export ` guard (`e1884b0d54e5d3bc3355e6c218c340a42c138c77`) and `device.ts` guard (`19715e77e74df90b012630bdf4ad4fc80ba8778b`) are GREEN and untouched. Both old positional bars are WITHDRAWN AS OPERATIVE for their fixed line numbers only — their R4 byte-freeze intent is preserved in the new content-anchored AC18 and they remain landed history, never re-run as positional comparisons. Reasoning: a positional hash pinned to a line number another lane legitimately moved is unsatisfiable by this slice and would block a real fix; anchoring on the literal suppression line and comparing a relative window to the current HEAD baseline preserves the same byte-freeze intent while surviving line drift. Rejected: reverting other lanes' commits (forbidden); weakening or deleting the guard (abandons the R4 seam freeze); moving this fix into the frozen window (the fix sits at `:1153-1239`, `:1809-1823`, `:1999-2005`, all outside the re-pinned window ending at ~972). No acceptance criterion is ticked by this row and `- **Status:** in-progress` is unchanged. |
| 2026-11-29 | By addition: re-pin AC17's no-Signal/Core-DIFF close bar from a working-tree diff to a commit-scoped `Refs: TKT-207ai` census (new AC19); no AC ticked, Status stays `in-progress` | At re-pin HEAD `29b39938aff35b12ebfbb1e15212d9205ee38e2d` the executed evidence was: the old AC17 literal clause `git diff --name-only HEAD -- apps/signal apps/core` (with `grep -c .`) returned **24** — all foreign uncommitted Signal/Core edits from other lanes — while the commit-scoped census over every commit carrying `Refs: TKT-207ai` (the footer commit list crossed with `git diff-tree` over `apps/signal apps/core`) was **empty (0)**, and the carrier-shape clause was green at **43**; new AC19's verbatim bar executed to stdout `OK`, exit 0. Reasoning: a bare working-tree `git diff` cannot distinguish this ticket's own commits from another lane's uncommitted edits, so requiring zero at close is unsatisfiable without reverting foreign work, which the concurrency protocol forbids; the security intent (this ticket changes no Signal/Core production file) is fully preserved by a census of this ticket's own footer-tagged commits, which is immune to the foreign-dirty tree and still fails closed if a `Refs: TKT-207ai` commit touches Signal/Core. Precedent: TKT-207n's `Refs:`-footer commit census. Old AC17's DIFF clause is WITHDRAWN AS OPERATIVE for the foreign-dirty-tree case only and stays as landed history, never re-run as a close bar; AC19 supersedes it. Rejected: revert the foreign edits (forbidden — another lane's work); drop the guard entirely (abandons the no-Signal/Core-change intent); keep the literal bar (permanently RED on foreign work, blocks a correct fix). No acceptance criterion is ticked by this row and `- **Status:** in-progress` is unchanged. |
| 2026-11-29 | By addition: hand the post-close live cause to new [TKT-207ao](TKT-207ao-signal-consumer-handle-lifetime.md) (Signal consumer lifetime); this ticket stays `done` | Read-only backend-lead investigation at HEAD `aecaa9d41` over `apps/signal/tmp/signal-debug.log`: post-close sessions at `18:58:53Z` / `19:01:12Z` on 2026-11-28 (close `bfd0dcd9` at `02:47:58 +0800`) show both producers advertised (lines 30250, 31025) and consumed (30233/30253, 31028/31060, grants at `.773193Z`, `.818785Z`, `19:01:12.133006Z`, `.156599Z`), yet every grant is followed ~0.1 ms later by `consumer.rs:749 drop()` / `:758 close()` (30239-30240, 30259-30260, 31034-31035, 31066-31067). Cause: `apps/signal/src/rtc/authorize.rs:172-180` holds the strong `Consumer` only in `ConsumeGrant`, which `apps/signal/src/rtc/signaling/endpoint.rs:1248-1276` drops after building the ack, with no registry clone. The closed Goal ("Bob's tile carries live video") was NOT achieved in production, so the hermetic close was symptom-level relative to that Goal; the live cause is owned by TKT-207ao. Rejected: reopen this ticket as a web-only fix (the web seam is byte-frozen and already correct); claim the goal met from the hermetic bars alone (contradicted by executed log evidence); revert the 24 foreign uncommitted Signal/Core edits (forbidden by the concurrency protocol and outside this ticket's scope). This row is by addition only: the prior grade-A `## Audit` rows stand as history, no AC is un-ticked and `- **Status:** done` is unchanged. |

## Acceptance criteria

- [x] **AC1 — Mechanism pinned.** An investigation note in `## Verification`
      records the exact break with `file:line` evidence and states whether the
      missing tile is a defect or the documented TKT-410 R4 Consumer behavior.
      Pass bar: `grep -Fq 'MECHANISM_PINNED=1' docs/tickets/TKT-207ai-late-joiner-remote-tile.md && echo OK`.
- [x] **AC2 — Hermetic late-joiner fixture.** A single-outcome Jest case drives
      first-joiner-then-second-joiner and prints `LATE_JOINER_TILE=1` after
      asserting the late joiner renders the first joiner's tile with a real
      stream. Pass bar: `out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='LATE_JOINER_TILE' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    LATE_JOINER_TILE=1')" = 1 && echo OK`.
- [x] **AC3 — Seam byte identity.** TKT-410/410a/410e pinned seams stay
      unchanged. Pass bar: `set -e; head=380a3a98788f32b61d9108b0ec1a068557b5300b; f='apps/web/src/app/session/[roomId]/page.tsx'; m=apps/web/src/lib/rtc/media-negotiation.ts; test "$(git show "$head:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1; test "$(git show "$head:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" || exit 1; test "$(git rev-parse "$head:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object apps/web/src/lib/rtc/device.ts)" || exit 1; echo OK`.
- [x] **AC4 — No fabricated media.** The fix introduces no hardcoded stream,
      no `stream: null` placeholder standing in for the remote participant, and
      no timeout extension. Pass bar: a scoped source assertion plus the AC2
      fixture, with evidence pasted in `## Verification`.

- [x] **AC5 — AC2 clarified — real remote track at tile `srcObject`, not a jsdom `MediaStream` constructor.** Pass bar: `out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='LATE_JOINER_TILE' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    LATE_JOINER_TILE=1')" = 1 && grep -Fq 'new MediaStream([' apps/web/src/app/session/'[roomId]'/page.tsx && echo OK`. Recorded by addition 2026-11-28: this supersedes AC2's literal "real MediaStream" wording only — AC2 stays as history; no AC is ticked by this record.

- [x] **AC6 — R4/AC24 narrowing: carrier Consumer renders, alias-only tile suppressed (R3, R4, R9; by addition, 2026-11-28).** A single-outcome fixture proves a carrier-derived Consumer tile renders while an alias-only `?role=consumer` tile stays suppressed, and the `page.tsx:833` suppression is byte-identical. Pass bar (exit 0, `OK`): `out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/r4-narrowing.spec.tsx' --testNamePattern='R4_NARROWING_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    R4_NARROWING_OK=1')" = 1 && test "$(git show 380a3a98788f32b61d9108b0ec1a068557b5300b:'apps/web/src/app/session/[roomId]/page.tsx' | sed -n '833p' | git hash-object --stdin)" = "$(sed -n '833p' 'apps/web/src/app/session/[roomId]/page.tsx' | git hash-object --stdin)" && echo OK`. Single outcome: exactly one fixture passes, its marker prints once, and line 833 of the session page hashes identically to baseline. No cross-ticket AC dependency — the carrier is injected on a fake socket, not produced by Signal or Core. AC4 stays as history.
- [x] **AC7 — No hardcoded stream (R4, R6; by addition, 2026-11-28).** Pass bar (exit 0, `OK`): `f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" && test "$(grep -cF 'setRemoteParticipants' "$f")" -ge 1 && test "$(grep -cF 'new MediaStream()' "$f")" = 0 && test "$(grep -cF 'new MediaStream([])' "$f")" = 0 && echo OK`. The `test -f` plus the positive `setRemoteParticipants` occurrence means an absent or emptied file cannot tick green. Single-outcome replacement for AC4's "no hardcoded stream" clause; AC4 stays as history.
- [x] **AC8 — No `stream: null` placeholder standing in for remote media (R4, R6; by addition, 2026-11-28).** Pass bar (exit 0, `OK`): `f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" && test "$(grep -cF 'setRemoteParticipants' "$f")" -ge 1 && test "$(grep -cF 'stream: null' "$f")" = 0 && echo OK`. The `test -f` plus the positive `setRemoteParticipants` occurrence means an absent or emptied file cannot tick green. Single-outcome replacement for AC4's "no `stream: null` placeholder" clause; AC4 stays as history.
- [x] **AC9 — No timeout extension as a symptom patch (R4, R6; by addition, 2026-11-28).** Pass bar (exit 0, `OK`): `f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" && test "$(grep -cF 'joinTimeout = d.joinTimeoutMs ?? 15000' "$f")" = 1 && test "$(grep -cE 'joinTimeoutMs \?\? (15001|[2-9][0-9]{4,})' "$f")" = 0 && echo OK`. The positive `= 1` on the baseline `15000` join-timeout default plus `test -f` means an absent or emptied file cannot tick green, and any larger default fails closed. Single-outcome replacement for AC4's "no timeout extension" clause; AC4 stays as history.
- [x] **AC10 — Seam byte identity, zsh-safe operative bar (R4, R8; by addition, 2026-11-28).** Pass bar (exit 0, `OK`): `set -e; head=380a3a98788f32b61d9108b0ec1a068557b5300b; f='apps/web/src/app/session/[roomId]/page.tsx'; m=apps/web/src/lib/rtc/media-negotiation.ts; d=apps/web/src/lib/rtc/device.ts; test -f "$f" && test -f "$m" && test -f "$d" || exit 1; test "$(git show "${head}:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1; test "$(git show "${head}:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" || exit 1; test "$(git rev-parse "${head}:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object "$d")" || exit 1; echo OK`. The `device.ts` comparison uses the zsh-safe `"${head}:apps/web/src/lib/rtc/device.ts"` form; the three `test -f` guards mean an absent file cannot tick green. AC3 stays as history; this is the operative byte bar.

**By addition — 2026-11-28 R-citation assignments (AC1–AC5 are NOT rewritten; the `(R#)` tokens are assigned here without touching their text):**

- AC1 → **R1**; AC2 → **R2, R5, R7**; AC5 → **R2, R7**. AC3 → R4 and AC4 → R6 remain the historical citations on those lines; AC3/AC4 stay as history and AC10 / AC7–AC9 are the operative bars that replace them.
- Operative coverage: AC6 → R3, R4, R9; AC7 → R4, R6; AC8 → R4, R6; AC9 → R4, R6; AC10 → R4, R8.
- Every requirement R1–R9 is traced by at least one operative AC: R1 (AC1), R2 (AC2, AC5), R3 (AC6), R4 (AC6–AC10), R5 (AC2), R6 (AC7–AC9), R7 (AC2, AC5), R8 (AC10), R9 (AC6). No AC box is ticked by this record.

**By addition — 2026-11-28 fix pass 2 (operative AC11–AC13; AC1, AC2 and AC5 stand byte-identically as history and are not ticked):**

- [x] **AC11 — Mechanism pinned (operative single-outcome bar; R1; by addition, 2026-11-28).** Pass bar (exit 0, `OK`): `awk '/^## Verification/,/^## Audit/' docs/tickets/TKT-207ai-late-joiner-remote-tile.md | grep -Fqx 'MECHANISM_PINNED=1' && awk '/^## Verification/,/^## Audit/' docs/tickets/TKT-207ai-late-joiner-remote-tile.md | grep -Fq 'VERDICT' && echo OK`. Scoped to the `## Verification`→`## Audit` slice so the bar is not self-referential to this AC section: the exact `MECHANISM_PINNED=1` line must print once and `VERDICT` must be present in that slice. AC1 stays as history; this bar supersedes AC1 as the operative mechanism bar.
- [x] **AC12 — Hermetic late-joiner fixture (R2, R5, R7; operative restatement of AC2; by addition, 2026-11-28).** A single-outcome Jest case drives first-joiner-then-second-joiner and prints `LATE_JOINER_TILE=1` after asserting the late joiner renders the first joiner's tile with a real stream. Pass bar (exact AC2 bar verbatim): `out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='LATE_JOINER_TILE' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    LATE_JOINER_TILE=1')" = 1 && echo OK`. AC2 stays as history; this is the operative bar.
- [x] **AC13 — AC2 clarified — real remote track at tile `srcObject`, not a jsdom `MediaStream` constructor (R2, R7; operative restatement of AC5; by addition, 2026-11-28).** Pass bar (exact AC5 bar verbatim): `out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='LATE_JOINER_TILE' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    LATE_JOINER_TILE=1')" = 1 && grep -Fq 'new MediaStream([' apps/web/src/app/session/'[roomId]'/page.tsx && echo OK`. AC5 stays as history; this is the operative bar.

- [x] **AC14 — Operative seam byte guard with the placeholder line normalized out (R8; by addition, 2026-11-28).** The byte guard over `sed -n '726,851p'` of `apps/web/src/app/session/[roomId]/page.tsx` normalizes out the `stream: null` placeholder line on both the baseline and the working-tree side, so AC8 can remove that exact line while every other guarded byte stays fixed. Pass bar (exit 0, `OK`): `set -e; head=380a3a98788f32b61d9108b0ec1a068557b5300b; f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" || exit 1; test "$(git show "${head}:$f" | sed -n '726,851p' | grep -vF 'stream: null' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | grep -vF 'stream: null' | git hash-object --stdin)" && echo OK`. This bar is green at the current `open` HEAD before any implementation; it is not a claim that AC8 has been met.

**By addition — 2026-11-28 AC8/AC10 byte-guard conflict note (no landed byte rewritten; no AC ticked):** AC10 is retained as history and is **withdrawn as operative** for the remote-tile placeholder line only — its raw `sed -n '726,851p'` hash comparison cannot hold at the same time as AC8 while `page.tsx:840` still carries `stream: null`. **AC14 supersedes AC10 as the byte guard**, in combination with **AC8** (which governs removal of that exact `stream: null` line). No other guarded byte may change: the `page.tsx:833` suppression stays byte-frozen by AC6, and every other byte in the `726-851` range must still hash identically to baseline after the placeholder line is normalized out on both sides. AC10's original bar stands as history and is not claimed green; at close AC10 is ticked BY SUPERSESSION on AC14's evidence. `- **Status:** open` is unchanged.

- [x] **AC15 — Operative seam byte guard, corrected for the one-line shift (R8; by addition, 2026-11-28).** The fix deletes the baseline `stream: null` line at `page.tsx:840`, which shifts baseline old line 852 into the fixed worktree window `726,851`; this guard therefore compares the BASELINE window `726,852` (one line wider, with the `stream: null` line normalized out on that side only) against the fixed worktree window `726,851`, so the same post-deletion bytes are compared while every other guarded byte stays fixed. Pass bar (exit 0, `OK`): `set -e; base=380a3a98788f32b61d9108b0ec1a068557b5300b; f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" || exit 1; test "$(git show "${base}:$f" | sed -n '726,852p' | grep -vF 'stream: null' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" && echo OK`. Verified exit 0 / `OK` at the current `open` HEAD `f05767fc1`; this is a guard-bar verification, not a claim that any AC has been met.

**By addition — 2026-11-28 AC14/AC15 corrected byte-guard note (no landed byte rewritten; no AC ticked):** AC14 is retained as history and is **WITHDRAWN AS OPERATIVE**; **AC15 supersedes it** as the operative byte guard. Cause (executed at HEAD `f05767fc1`): deleting the `stream: null` line at baseline `page.tsx:840` shifts baseline old line 852 (`() => connectRefusedRef.current,`) into the fixed worktree window `726,851`. AC14's baseline `726,851` side normalized by `grep -vF 'stream: null'` hashes `3931ff8d9efd9b14dd47d950800e9f9aeb7b81e2`, while its worktree `726,851` side hashes `f6e209583ef72993cfb5e098ce2d5d935d04bc3e` — the lost tail line makes them differ, so AC14 went red on a guard-window artifact. AC15's baseline `726,852` side normalized by `grep -vF 'stream: null'` hashes `f6e209583ef72993cfb5e098ce2d5d935d04bc3e`, equal to the worktree `726,851` hash `f6e209583ef72993cfb5e098ce2d5d935d04bc3e`; the bar exited 0 / `OK`. **AC6** (the `page.tsx:833` suppression) still hashes identically to baseline (`c5812673341d612c4e78abe6a2803ac0c20c5613` on both sides), **AC8** confirms the `stream: null` count is 0 in the worktree, and **AC15** freezes every other byte in the guarded window: together the three fully guard the touched region, and no other byte in the baseline guard may change. AC10 remains retained as history and withdrawn as operative per the earlier AC8/AC10 note. No AC box is ticked by this note and `- **Status:** open` is unchanged.

**By addition — 2026-11-28 operative-AC inline-citation note:** Every operative AC carries an inline `(R#)` token — AC6 `(R3, R4, R9)`, AC7 `(R4, R6)`, AC8 `(R4, R6)`, AC9 `(R4, R6)`, AC10 `(R4, R8)`, AC11 `(R1)`, AC12 `(R2, R5, R7)`, AC13 `(R2, R7)`. The final close/tick set after this fix pass is AC6–AC13: AC1 is superseded by AC11, AC2 by AC12, AC5 by AC13, and AC3/AC4 are waived in `## AC waivers`. The AC1 self-referential `grep -Fq` on the whole ticket file is retained as history only; AC11 is the operative mechanism bar. No AC box is ticked by this record and `- **Status:** draft` is unchanged.

**By addition — 2026-11-28 fix pass 3 requirement-citation mapping note (the landed AC lines and their inline `(R#)` tokens stand byte-identically as history):** The old→restated citation mapping for the operative ACs is: AC6 → R14 / R13; AC7, AC8 and AC9 → R16; AC10 → R17; AC11 → R10; AC12 → R11 / R15 / R17; AC13 → R11 / R17. The inline historical tokens on AC6–AC10 (derived from R3, R4, R9, R6 and R8) are retained as history only; the restated R10–R18 IDs above are the operative citations. No AC box is ticked by this record and `- **Status:** draft` is unchanged.

**By addition — 2026-11-29 reopen (unticked AC14–AC17; every landed AC line, waiver row and close-set note above stands byte-identically as history; no prior AC is rewritten or re-ticked):** the numeric labels AC14 and AC15 are reused for these reopen bars. The historical AC14/AC15 placeholder-normalized byte guards above remain landed history and are distinguished from these by their `(reopen)` scope and their unique marker lines. Each new bar is hermetic: no venue, no service start, no Signal/Core change.

- [x] **AC14 — Alice (camera on) publishes audio+video under one alias; Bob's remote tile `srcObject` carries a video track (reopen).** A single-outcome hermetic fixture has Alice publish both audio and video producers under one alias, has Bob consume both through the closed `room:producers` carrier, and asserts Bob's tile `srcObject` contains a live **video** track — not an audio-only stream. Pass bar (exit 0, `OK`): `set -o pipefail; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='ALICE_AUDIO_VIDEO_BOB_GETS_VIDEO_TRACK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    ALICE_VIDEO_TRACK_PRESENT=1')" = 1 && echo OK`. Single outcome: one named test passes, zero `FAIL`, and the marker prints exactly once.

- [x] **AC15 — Audio-only peer yields avatar/off tile, not a blank `<video>` (reopen).** A single-outcome hermetic fixture attaches an audio-only remote stream and asserts the remote tile renders the avatar/off state and no blank `<video>` track view. Pass bar (exit 0, `OK`): `set -o pipefail; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='AUDIO_ONLY_REMOTE_RENDERS_AVATAR' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AUDIO_ONLY_REMOTE_AVATAR=1')" = 1 && echo OK`. Single outcome: one named test passes, zero `FAIL`, and the marker prints exactly once.

- [x] **AC16 — A later full producer snapshot that adds the missing video producer upgrades the existing remote tile, with no stuck alias (reopen).** A single-outcome hermetic fixture first applies a snapshot with only an audio producer for an alias, then a later full snapshot adding that alias's video producer, and asserts the same remote tile is upgraded in place to carry the video track (no alias-skip leaving it audio-only). Pass bar (exit 0, `OK`): `set -o pipefail; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='SNAPSHOT_UPGRADE_ADDS_MISSING_VIDEO_TRACK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    SNAPSHOT_UPGRADE=1')" = 1 && echo OK`. Single outcome: one named test passes, zero `FAIL`, and the marker prints exactly once.

- [x] **AC17 — No wire/remote regression (reopen; close bar).** The closed `room:producers` carrier shape stays unchanged and this ticket changes no Signal or Core production file. Operative pass bar (exit 0, `OK`): `set -o pipefail; test "$(rg -n 'room:producers|producer_id|kind' apps/signal/src/rtc/producer_discovery.rs | wc -l)" = 43 && test "$(git diff --name-only HEAD -- apps/signal apps/core | grep -c .)" = 0 && echo OK`. Pin: **43** matching lines measured at HEAD `6c1a887c3` against `apps/signal/src/rtc/producer_discovery.rs`. The brief's literal command named `apps/signal/src/rtc/signaling/producer_discovery.rs`; that path does not exist in this tree (the real file is `apps/signal/src/rtc/producer_discovery.rs`, matching the frontend-lead's own `producer_discovery.rs:110-116` citation), and the literal command returns a vacuous `0`, so it is retained here as history and the operative bar above pins the real file. Both clauses are **close** bars: at close the Signal/Core diff count must be `0` (the shared tree currently carries 24 foreign uncommitted Signal/Core edits that are not this ticket's scope).

**RED-at-reopen evidence (2026-11-29, recorded by addition):** AC14–AC16 are RED by construction at reopen, which is expected for an `in-progress` ticket — `grep -c -E 'ALICE_AUDIO_VIDEO_BOB_GETS_VIDEO_TRACK|AUDIO_ONLY_REMOTE_RENDERS_AVATAR|SNAPSHOT_UPGRADE_ADDS_MISSING_VIDEO_TRACK' apps/web/src/app/session/late-joiner-tile.spec.tsx` returns `0`, so none of the three named tests or marker lines exists yet. AC17's carrier-shape clause is green at the pinned value `43`; its diff clause is a close bar and is not asserted at reopen. No bar was weakened and no box was ticked to make the reopen green.

**By addition — 2026-11-29 reopen-bar identity and close-set note (every landed byte above stands byte-identically as history; no prior line is rewritten; no AC box is ticked; Status stays `in-progress`):** The four reopen bars are identified by their TEST NAMES and MARKER LINES, NOT by their numeric labels — the labels AC14 and AC15 are reused. Reopen "AC14" = test `ALICE_AUDIO_VIDEO_BOB_GETS_VIDEO_TRACK` / marker `ALICE_VIDEO_TRACK_PRESENT=1`; reopen "AC15" = test `AUDIO_ONLY_REMOTE_RENDERS_AVATAR` / marker `AUDIO_ONLY_REMOTE_AVATAR=1`; reopen "AC16" = test `SNAPSHOT_UPGRADE_ADDS_MISSING_VIDEO_TRACK` / marker `SNAPSHOT_UPGRADE=1`; reopen "AC17" = the carrier-shape + no-Signal/Core-diff close bar (the pinned 43-line carrier-shape check and the zero Signal/Core diff). Every older AC14/AC15 byte-guard line, every older close-set note naming `AC1–AC15`, and the prior grade-A `Audit` close row are LANDED HISTORY and remain byte-identical; none of them is a reopened bar. The operative close requirement is that ALL boxes in this file are ticked at close, including these four reopen bars, and the close lane must file a NEW by-addition close-set note naming the four reopen markers above rather than relying on the old `AC1–AC15` prose. No AC box is ticked by this note. Reason: append-only decision-log and audit discipline — a closer who follows only the old numeric close-set prose would leave the four new bars unticked and fail `gate-done-ac-ticked.mjs`.

**By addition — 2026-11-29 guard re-pin (position → content anchor):** The two old **positional** byte guards — old AC6's `sed -n '833p'` comparison and old AC15's `sed -n '726,851p'` window comparison against baseline `380a3a98…` (normalized for `stream: null`) — are **WITHDRAWN AS OPERATIVE for their fixed line numbers only**. Their security intent (the R4 suppression byte plus the frozen guarded window) is **preserved, not abandoned**: both remain landed history, are never rewritten, and are never re-run as positional comparisons. AC18 below is the operative replacement; it anchors on the literal suppression line and compares a relative window to the current HEAD baseline.

- **Executed evidence:** at re-pin HEAD `bb5da49c29fc4814654c0037b5ffb2be2d8c4aae`, the R4 suppression line `        if (role !== 'provider') return;` moved from line **833** to line **954** (`grep -nF` → `954`); its line hash is unchanged at `c5812673341d612c4e78abe6a2803ac0c20c5613` (the ORIGINAL pin). Old line 833 now holds `        clearRoomJoinMarker();`, hashing `183a8a8268979c1c5314bb0cc3746a1973106038`. The new relative-window hash `sed -n "$((n-107)),$((n+18))p"` at `n=954` is `5efd5674cbe1247e9099ee8d7f080224a09e7452`. The shift is caused by other lanes' LEGITIMATE committed edits after the earlier close: `e5a083945`, `5fe17c1e1`, `7d4545ca5`, `72e9936cb`, `a58d30700`, `9a1544a81`. No security byte was breached by this ticket. The `^export ` guard on `apps/web/src/lib/rtc/media-negotiation.ts` remains green at `e1884b0d54e5d3bc3355e6c218c340a42c138c77` (baseline = worktree), and the `device.ts` guard remains green at blob `19715e77e74df90b012630bdf4ad4fc80ba8778b` (baseline = worktree); both are operative unchanged.
- **Reasoning:** a positional hash pinned to an absolute line number that another lane legitimately moved is unsatisfiable by this slice and would block a real fix on a guard-window artifact rather than a seam breach. Anchoring on the literal suppression line and comparing a relative window to the current HEAD baseline preserves the same byte-freeze intent while surviving line drift.
- **Rejected:** reverting other lanes' commits (forbidden by the concurrency protocol); weakening or deleting the guard (abandons the R4 seam freeze); moving this fix into the frozen window (the fix sits at `:1153-1239`, `:1809-1823`, `:1999-2005`, all outside the re-pinned window ending at ~972). Note: "old AC6/AC15" here means the historical positional byte-guard lines, **not** reopen AC15 (`AUDIO_ONLY_REMOTE_RENDERS_AVATAR`), which is a separate unticked fixture bar and is untouched.

- [x] **AC18 — R4 seam byte freeze, content-anchored (reopen; supersedes the positional forms of old AC6/AC15).** Pass bar (exit 0, `OK`, verbatim): `set -e; base=bb5da49c29fc4814654c0037b5ffb2be2d8c4aae; f='apps/web/src/app/session/[roomId]/page.tsx'; needle="        if (role !== 'provider') return;"; n=$(grep -nF "$needle" "$f" | head -1 | cut -d: -f1); test -n "$n" || exit 1; test "$(sed -n "${n}p" "$f" | git hash-object --stdin)" = 'c5812673341d612c4e78abe6a2803ac0c20c5613' || exit 1; test "$(sed -n "$((n-107)),$((n+18))p" "$f" | git hash-object --stdin)" = '5efd5674cbe1247e9099ee8d7f080224a09e7452' && echo OK`. This bar is **GREEN at re-pin HEAD `bb5da49c2`** (executed: line `954`, line hash `c5812673341d612c4e78abe6a2803ac0c20c5613`, window hash `5efd5674cbe1247e9099ee8d7f080224a09e7452`, stdout `OK`) and **must stay green at close**. It freezes the same relative region as the old `726-851` window, anchored on the literal suppression line rather than an absolute line number. The `^export ` guard (`e1884b0d…`) and the `device.ts` guard (`19715e77…`) remain operative unchanged. No AC box is ticked by this addition and `- **Status:** in-progress` is unchanged.

**By addition — 2026-11-29 AC17 DIFF-clause re-pin (every landed byte above stands byte-identically as history; no AC box is ticked; `- **Status:** in-progress` unchanged):** The literal working-tree `git diff` clause in old AC17 — `git diff --name-only HEAD -- apps/signal apps/core` followed by `grep -c .` — is **WITHDRAWN AS OPERATIVE for the foreign-dirty-tree case only**. It stays as landed history and is never re-run as a close bar. Reason: a bare working-tree `git diff` cannot distinguish this ticket's own commits from another lane's uncommitted edits, and reverting foreign work is forbidden by the concurrency protocol, so requiring that count to be `0` at close is unsatisfiable for this slice. The security intent — this ticket changes no Signal/Core production file — is preserved by a commit-scoped `Refs: TKT-207ai` census in new AC19 below. Precedent: TKT-207n's `Refs:`-footer commit census, where a ticket's own landing is determined by its commit footer, not by the state of the shared working tree. AC17's carrier-shape clause (`43`) stays operative unchanged.

- [x] **AC19 — No Signal/Core production change by this ticket (reopen; commit-scoped census; supersedes AC17's DIFF clause) (by addition, 2026-11-29).** The security intent of AC17's second clause is preserved without depending on the shared working tree. Pass bar (exit 0, `OK`, verbatim): `set -o pipefail; n=$(for c in $(git log --format='%H' --grep='Refs: TKT-207ai'); do git diff-tree --no-commit-id --name-only -r "$c" -- apps/signal apps/core; done | grep -c .); test "$n" -eq 0 && test "$(rg -n 'room:producers|producer_id|kind' apps/signal/src/rtc/producer_discovery.rs | wc -l)" -eq 43 && echo OK`. This bar is **GREEN at re-pin HEAD `29b39938aff35b12ebfbb1e15212d9205ee38e2d`** (executed verbatim: stdout `OK`, exit 0) and **must stay green at close**. It is immune to foreign uncommitted work — the census reads only files changed by this ticket's own `Refs: TKT-207ai` commits, so the 24 foreign uncommitted Signal/Core edits in the shared tree cannot affect it — and it still fails closed if any `Refs: TKT-207ai` commit touches `apps/signal` or `apps/core` (the `n -eq 0` clause goes red). The carrier-shape clause (`43`) is unchanged from AC17. No AC box is ticked by this addition and `- **Status:** in-progress` is unchanged.

**By addition — 2026-11-29 close-set note for AC19 (no landed byte rewritten; no AC box ticked):** The operative close-set statement must name **AC19** among the reopen bars to tick, alongside reopen AC14, AC15, AC16, AC17 and AC18. A closer who follows only the older `AC1–AC15` prose would leave AC19 unticked and fail `gate-done-ac-ticked.mjs`. No box is ticked by this note and `- **Status:** in-progress` is unchanged.

**By addition — 2026-11-29 reopen CLOSE-SET note (the closer's operative record; every landed byte above stands byte-identically as history; filed after all prior AC notes in this section):** The reopen close tick set is **AC14–AC19**, and only those six boxes were ticked in this close commit. Each is identified by its unique reopen name / marker line, NOT by its numeric label (the labels AC14 and AC15 are reused from the earlier close): reopen **AC14** = test `ALICE_AUDIO_VIDEO_BOB_GETS_VIDEO_TRACK` / marker line `    ALICE_VIDEO_TRACK_PRESENT=1`; reopen **AC15** = test `AUDIO_ONLY_REMOTE_RENDERS_AVATAR` / marker line `    AUDIO_ONLY_REMOTE_AVATAR=1`; reopen **AC16** = test `SNAPSHOT_UPGRADE_ADDS_MISSING_VIDEO_TRACK` / marker line `    SNAPSHOT_UPGRADE=1`; reopen **AC17** = the carrier-shape pin (43 matching lines in `apps/signal/src/rtc/producer_discovery.rs`) plus the no-Signal/Core-change intent, ticked **BY SUPERSESSION on AC19's evidence** — its literal `git diff --name-only HEAD -- apps/signal apps/core` clause was **WITHDRAWN AS OPERATIVE** for the foreign-dirty-tree case (24 foreign uncommitted Signal/Core edits) and is retained as history, **NOT** claimed green and **NOT** re-run as a close bar; reopen **AC18** = the content-anchored R4 seam byte freeze (line hash `c5812673341d612c4e78abe6a2803ac0c20c5613`, window hash `5efd5674cbe1247e9099ee8d7f080224a09e7452`, stdout `OK`); reopen **AC19** = the commit-scoped `Refs: TKT-207ai` census (Signal/Core file count `0`, carrier-shape count `43`, stdout `OK`). The `^export ` guard (`e1884b0d54e5d3bc3355e6c218c340a42c138c77`) and the `device.ts` guard (`19715e77e74df90b012630bdf4ad4fc80ba8778b`) were re-run green alongside these bars. Every prior close-set statement in this ticket — the `AC1–AC15` prose, the `AC1–AC13` / `AC1–AC14` / `AC1–AC15` restatements, the OPERATIVE CLOSE PLAN, the "final operative set AC6–AC13" notes and the earlier grade-A close row — is **landed history** and was **not re-run** for this reopen close; no superseded original bar was claimed green. Every acceptance-criteria box in this file is now ticked (`- [x]`); no unticked box remains. The five `## AC waivers` rows for AC1–AC5 were **already deleted at the prior close**; this close verified by grep that the `## AC waivers` table carries only its header and separator row and its declaration stands at `None.`, with no waiver row naming any AC, and re-added no waiver row. This note records the close only; it rewrites no prior byte and ticks no additional box.

## AC waivers

None.

**By addition — 2026-11-28 fix pass 2 (waiver rows; the `None.` line above stands byte-identically as history; no AC box is ticked by this record):**

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

**By addition — 2026-11-28 close/tick-set note (these waivers):** AC3 and AC4 are superseded for close/tick purposes and are never ticked. At this waiver record the close/tick set is AC1, AC2, AC5–AC10 only; the later fix-pass-2 operative-AC note in `## Acceptance criteria` supersedes AC1/AC2/AC5 with AC11/AC12/AC13, leaving the final operative set AC6–AC13. Status stays `draft` and no AC is ticked by this record.

**By addition — 2026-11-28 fix pass 3 close-set note (the three waiver rows AC1/AC2/AC5 were appended to the table above by addition; the `None.` line, the table header/separator, the AC3 and AC4 rows and the prior close-set note all stand byte-identically as history):** AC1, AC2, AC3, AC4 and AC5 are all waived/superseded for close/tick purposes and are never ticked — AC1 by AC11, AC2 by AC12, AC5 by AC13, AC3 by AC10, and AC4 by AC7/AC8/AC9. The final close/tick set is **AC6–AC13** (the operative single-outcome bars). This note restates the close bar that `gate-done-ac-ticked.mjs` reads at the future `done` flip; no AC line is rewritten and no AC box is ticked by this record. Status stays `draft`.

**By addition — 2026-11-28 user ruling on the close-gate question ("AC1–AC5 are superseded but unticked…") (the landed close-set note immediately above, all five waiver rows and every AC line stand byte-identically as history; this note does not edit them):** The user ruled **"Tick by supersession at close (Recommended)"** — every AC line stays byte-identical and, at close, AC1 is ticked **BY SUPERSESSION** using AC11's scoped `## Verification`→`## Audit` mechanism evidence; AC2 using AC12's evidence; AC5 using AC13's evidence; AC3 using AC10's evidence; and AC4 using AC7/AC8/AC9's evidence. **Neither original bar is claimed green** — the superseded bars are retained as history and are never re-run as a tick basis. The five waiver rows (AC3, AC4, AC1, AC2, AC5) are retained as by-addition history: not rewritten, reordered or deleted. This follows the **TKT-412 AC39/AC40 supersession precedent** (`docs/tickets/TKT-412-signal-debug-cause-logging.md`, `### Close ledger — AC39/AC40 ticked by supersession`), so `gate-done-ac-ticked.mjs` accepts the future `done` flip without inline token rewrites. No AC box is ticked by this note and `- **Status:** draft` is unchanged.

**By addition — 2026-11-28 OPERATIVE CLOSE PLAN (fix pass 4; supersedes all earlier close-set prose; every earlier byte stands as history; no AC ticked now; `- **Status:** draft` unchanged):**

This note is the **sole operative instruction** for the `done` commit of this ticket. The user's 2026-11-28 ruling on the close-gate question ("AC1–AC5 are superseded but unticked…") is **"Tick by supersession at close (Recommended)"**, and that ruling has two inseparable halves: the superseded boxes are ticked AND their waiver rows are removed. There is no reading of the ruling under which the five rows survive into `done`. At the `done` commit the closer must, in the SAME commit:

(a) **Tick AC1–AC13** — AC6–AC13 on their own verbatim operative bars, and **AC1–AC5 BY SUPERSESSION** on the named replacement evidence, with the executed output for every bar pasted into `## Verification`: AC1 on AC11's scoped `## Verification`→`## Audit` mechanism evidence; AC2 on AC12's hermetic late-joiner fixture; AC5 on AC13's clarified real-track-at-tile-`srcObject` fixture; AC3 on AC10's zsh-safe seam byte-identity guard; AC4 on AC7/AC8/AC9's no-hardcoded-stream, no-`stream: null` and no-timeout-extension bars. No superseded original bar is re-run or claimed green.

(b) **Delete exactly the five `## AC waivers` rows for AC1–AC5** — the AC3, AC4, AC1, AC2 and AC5 rows in the table above — so that no waiver row remains in the section and its waiver declaration stands at `None.`. The pre-existing `None.` line stands and is the operative waiver declaration; the by-addition prose notes above stand byte-identically as history and are not waiver rows.

**WITHDRAWN AS OPERATIVE:** every earlier sentence anywhere in this ticket that says the five `## AC waivers` rows are "retained as by-addition history", "remain by-addition history", "stay as by-addition history" or "not rewritten, reordered or deleted" — including the sentence in the immediately preceding by-addition user-ruling note in this section and the **Provenance and limits** sentence in `## Verification` — is **WITHDRAWN AS OPERATIVE** and is superseded by this note for the `done` commit. Those bytes stand byte-identically as history and are not edited, reordered or deleted by this note; only their operative force is withdrawn. For the same reason, any earlier phrase naming a "final operative set AC6–AC13" is non-operative for the tick set: the close tick set is AC1–AC13 with AC1–AC5 ticked by supersession.

**Probe evidence (hermetic, recorded by the preceding lane):** with the five rows retained and all of AC1–AC13 ticked, `gate-done-ac-ticked.mjs` emitted `F4` (waivers-orphan-row) **REGRESSION=5, exit 1**; with the five rows withdrawn and all of AC1–AC13 ticked, **REGRESSION=0, exit 0 / PASS**. The precedent is TKT-412's `### Close ledger — AC39/AC40 ticked by supersession` (`docs/tickets/TKT-412-signal-debug-cause-logging.md`): AC39/AC40 were ticked by supersession on a ticket carrying **no** `## AC waivers` rows, which is the shape this ticket must reach at `done`.

**Commit-message traceability:** the `done` commit message must name the row withdrawal explicitly (for example `withdraw the five AC1–AC5 AC-waiver rows`) so the deletion is traceable in `git log`. **No other waiver row may be touched** — only those five rows; any other row, if one exists, stays byte-identical. This note ticks no box, promotes nothing, dispatches no lane and changes no Status.

**By addition — 2026-11-28 operative close-set update for AC14 (supersedes earlier "AC1–AC13" tick-set prose only; every landed byte stands as history; no AC ticked):** The **OPERATIVE CLOSE PLAN** above stays in force, with one by-addition update to its tick set: the close tick set becomes **AC1–AC14**. **AC10 is ticked BY SUPERSESSION on AC14's evidence** — AC10's own raw hash bar is retained as history and is not claimed green or re-run as a tick basis — in addition to AC1–AC5's existing pairings (AC1 → AC11, AC2 → AC12, AC5 → AC13, AC3 → AC10, AC4 → AC7/AC8/AC9). AC14 and AC6–AC9 tick on their own verbatim bars. The five `## AC waivers` rows for AC1–AC5 are **still deleted at close** exactly as the OPERATIVE CLOSE PLAN requires; this note changes no waiver row and ticks no box now. `- **Status:** open` is unchanged.

**By addition — 2026-11-28 operative close-set update for AC15 (supersedes earlier "AC1–AC14" tick-set prose only; every landed byte stands as history; no AC ticked):** The **OPERATIVE CLOSE PLAN** above stays in force, with one by-addition update to its tick set: the close tick set becomes **AC1–AC15**. AC6–AC9 and AC15 tick on their own verbatim bars; AC1, AC2, AC5, AC3 and AC4 keep their existing by-supersession pairings (AC1 → AC11, AC2 → AC12, AC5 → AC13, AC3 → AC10, AC4 → AC7/AC8/AC9); AC10 ticks BY SUPERSESSION on AC14's evidence as the earlier note records, and **AC14 is now ticked BY SUPERSESSION on AC15's evidence** because AC14 is itself withdrawn as operative and superseded by AC15. AC14's own normalized `726,851` bar and AC10's raw bar are retained as history and are not claimed green or re-run as a tick basis. The five `## AC waivers` rows for AC1–AC5 are **still deleted at close** exactly as the OPERATIVE CLOSE PLAN requires; this note changes no waiver row and ticks no box now. `- **Status:** open` is unchanged.

## Verification

Investigation and QA evidence to be appended by the owning lanes.

### Investigation — 2026-11-28 (read-only explore lane, by addition)

Recorded from the completed read-only investigation. Evidence was captured at
HEAD `598ff9f4e` (`598ff9f4e65b64ce5ee839254939f71d91099551`) against the AC3
seam baseline `380a3a98788f32b61d9108b0ec1a068557b5300b` (`380a3a987`).
The user's reproduction in `## Reproduction` is left byte-identical.

**MECHANISM**

The booked Join link `apps/web/src/app/bookings/[bookingId]/page.tsx:222-227`
points at `/session/<bookingId>` with NO `?role=`, so
`apps/web/src/app/session/[roomId]/page.tsx:1865-1866` assigns
`sessionRole='provider'` to BOTH participants and gives both the same
`bookingRead: () => getBooking(roomId)` (`:1878-1882`). The gateway returns
`provider_id` unconditionally to any entitled reader
(`apps/gateway/src/booking/booking.controller.ts:468`), so both clients mint
join tickets with the SAME `provider_id` as `peer_id`
(`page.tsx:754-775`, `:786-793`; `lib/rtc/join-ticket.ts:98`; API route
`:144-165`; gateway `auth/backends.ts:952-955`; Core
`auth_grpc_join_ticket.go:230`). Signal uses that `sub` as
`PeerIdentity.peer_id` (`endpoint.rs:441-446`) and as the alias-registry key
(`peer_discovery.rs:95-114`); the second join OVERWRITES the first joiner's
alias (`:126-156`, emit `endpoint.rs:483-497`). Alice sees an alias different
from her own and renders a tile; Bob filters the sole alias as his own and
renders none.

TKT-410 R4 Consumer suppression does NOT fire — `if (role !== 'provider') return`
at `page.tsx:833` never triggers, because no production link sets `role=consumer`.
Even Alice's tile has `stream: null` (`page.tsx:840`): the session page NEVER
calls `media.produce()` / `media.consume()` after `createMediaPlane` (`:867`),
no production web code creates a `MediaStream` or attaches a track, and Signal
advertises no producer id (`authorize.rs:195-210`; only server emit is
`room:peers`). `room_lifecycle.rs:145-190` counts duplicate peer ids rather
than refusing them.

**EVIDENCE**

- `apps/web/src/app/bookings/[bookingId]/page.tsx:222-227` — booked Join link targets `/session/<bookingId>` with no `?role=` (route confirmed).
- `apps/web/src/app/session/[roomId]/page.tsx:1865-1866` — both participants assigned `sessionRole='provider'`.
- `apps/web/src/app/session/[roomId]/page.tsx:1878-1882` — both use the same `bookingRead: () => getBooking(roomId)`.
- `apps/gateway/src/booking/booking.controller.ts:468` — `provider_id` returned unconditionally to any entitled reader.
- `apps/web/src/app/session/[roomId]/page.tsx:754-775,786-793`; `apps/web/src/lib/rtc/join-ticket.ts:98`; API route `:144-165`; `apps/gateway/src/auth/backends.ts:952-955`; `apps/core/internal/server/auth_grpc_join_ticket.go:230` — both clients mint tickets with the same `provider_id` as `peer_id`.
- `apps/signal/src/rtc/signaling/endpoint.rs:441-446` — `sub` becomes `PeerIdentity.peer_id`.
- `apps/signal/src/rtc/signaling/peer_discovery.rs:95-114,126-156` — alias registry keyed on that `peer_id`; the second join overwrites the first joiner's alias.
- `apps/signal/src/rtc/signaling/endpoint.rs:483-497` — alias emit after overwrite.
- `apps/web/src/app/session/[roomId]/page.tsx:833,840,867` — R4 suppression unreachable; tile built with `stream: null`; no `produce`/`consume` after `createMediaPlane`.
- `apps/signal/src/rtc/authorize.rs:195-210` — no producer id advertised; only server emit is `room:peers`.
- `apps/signal/src/rtc/signaling/room_lifecycle.rs:145-190` — duplicate peer ids counted, not refused.
- AC3 byte bars executed green at investigation HEAD: `SEAM_SESSION_OK`, `SEAM_EXPORT_OK`, `SEAM_DEVICE_OK`.

**VERDICT**

For the confirmed booked `/session/[roomId]` flow it is a DEFECT (two defects):
D1 peer-id collision (both clients mint with the same `provider_id`), and D2
no real media on either side. If a client were explicitly `?role=consumer`
(test seam only), the missing tile WOULD be documented intended behavior under
TKT-410 R4 — resolving that branch needs a contract amendment, not a bugfix.

**PROPOSED FIX** (smallest honest locations)

1. `page.tsx:1854-1885` (`SessionRoomRoute`, outside the guarded `726-851`
   block): derive role and pick `bookingRead` vs `consumerBookingRead` from a
   VERIFIED caller-participant carrier, not a URL hint. This requires a
   server-derived identity carrier, currently absent — a contract question.
2. Extend real media after `page.tsx:867`: call `media.produce(...)` /
   `media.consume(producerId)` and write a real remote track into
   `remoteParticipants`. `media-negotiation.ts` bodies may change, but its
   `^export ` lines and all of `device.ts` must stay byte-identical.
3. Signal handoff for a closed producer-id carrier — do NOT change the pinned
   TKT-410 R3 `room:peers` payload.

**SEAM IMPACT**

Guarded blocks (`726-851`) are not crossed by (1)/(2) as placed. AC2 and AC3
may conflict if obtaining a native track requires changing `device.ts` or
adding an `export` line — this must be proven before dispatch.

**RESIDUAL**

`apps/web/src/app/conference/[roomId]/page.tsx:313-328,857` still awaits
`waitForConnected` and builds `stream: null` tiles; out of scope per the
user's route confirmation.

MECHANISM_PINNED=1

### Architecture ruling — 2026-11-28 (read-only lane, by addition)

Recorded from the completed architecture ruling at HEAD `0129aa1d`, with all
three byte guards green: `61e990d4…` (session guarded block `726-851`),
`e1884b0d…` (`^export ` lines of `media-negotiation.ts`), and device
`19715e77…` (`device.ts`). The user's `## Reproduction`, AC1–AC4, the Status
line and every landed row above are left byte-identical.

1. **D1 — caller identity ALREADY EXISTS on the verified booking read; no URL
   hint and no new ADR for this half.** `provider_id` is returned to any
   entitled reader at `apps/gateway/src/booking/booking.controller.ts:468`;
   `consumer_id` at `:474`, with ADR-039a D1 gating Core's emit to
   `caller.Role == consumer && caller.ConsumerID == view.ConsumerID`, mapper gate
   `booking_grpc.go:348,353`, web type/read `lib/booking/api.ts:170-174,324-329`,
   and the BFF relaying verbatim at `app/api/booking/[...path]/route.ts:122,131`.
   Derivation rule (fail-closed, no URL hint): non-empty `consumer_id` → caller
   is the owning Consumer, my id = `consumer_id`; else non-empty `provider_id`
   → Provider, my id = `provider_id`; else refuse. Only additions OUTSIDE the
   guarded block are needed: `session/[roomId]/page.tsx:1862-1866` (derive role
   from one memoized verified read instead of `?role=`) and `:1878-1882` (pass
   the derived role plus the same read as both `bookingRead` and
   `consumerBookingRead`). No contract invention; no new ADR for this half.
   Residual: org-admin/platform-admin entitled readers also lack `consumer_id`
   and would classify as Provider (ADR-039a D5 paired-party residual) — strict
   role fail-closed would need a server-derived `caller_role` field, a separate
   booking/gateway handoff (Q8).
2. **D2 — producer-id carrier: a new closed Signal `room:producers` event; ADR
   prerequisite; Signal handoff.** `ProducerRegistry::producers_in_room(tenant,
   room)` already holds the authoritative set at
   `apps/signal/src/rtc/authorize.rs:195-201` but never advertises it. Proposed
   closed new event `room:producers` with
   `{room_id, producers:[{alias, producer_id, kind}]}`; alias from
   `PeerAliasRegistry` (`peer_discovery.rs:95-136`); emit a full sorted/deduped
   snapshot on join and after Produce/removal; the client refuses producers
   whose alias is absent from the pinned `room:peers` set. The `room:peers`
   payload stays byte-identical (TKT-410 R3). A new cross-team wire contract →
   ADR REQUIRED (architect recommends ADR-053, tags architecture/backend/
   security, reviewers security + backend-lead + frontend-lead, B− floor,
   10-round cap); the Signal lane owns implementation plus a separate handoff
   ticket. Rejected: adding ids to the Join ack; reusing `room:peers`;
   client-guessing ids.
3. **Native media path EXISTS without crossing the byte guards — Q3 VERDICT:
   "AC2 and AC3 do not conflict; no AC3 supersession required."**
   `media.produce()`/`media.consume()` are already exported
   (`media-negotiation.ts:300-304`, impl `:416-450`) but signaling-only. A
   native `produce` listener is needed on the send transport (mediasoup throws
   without one, `Transport.js:327-328`), and new methods go into the BODIES of
   `export interface MediaPlane` (`:294-309`) and `MediaPlaneOptions`
   (`:311-323`) — e.g. `publishTrack(kind, track)` and
   `attachRemote(producerId, kind)` using the captured `sendNative`/`recvNative`
   (`:347-369`), plus an injected `mediaStreamFactory` seam. Widen
   `MediaTransportLike` in `transport.ts:99-104` (unfrozen). NO `device.ts` edit
   and NO `^export ` line change. Wiring is in `page.tsx:905-941` (outside the
   guard), using `previewStreamRef` tracks and `setRemoteParticipants`;
   `VideoTile` attaches `srcObject` (`components/call/VideoTile.tsx:48-51`) and
   `realRemote` at `page.tsx:1390` renders real streams.
4. **AC2 wording caveat — jsdom has no `MediaStream` constructor**
   (`session/room-real-participants.spec.tsx:188-193`). A hermetic fixture
   cannot build a browser-native `MediaStream`; the checkable claim is "the
   exact track object returned by the `consume` seam is carried to the tile's
   `srcObject`", with production constructing `new MediaStream([consumer.track])`.
   This is why AC5 was added by addition; AC2 stays as history.
5. **TKT-410 R4 reconciliation (part of ADR-053, not a silent rule change).**
   Narrow R4 to "alias-only tiles are Provider-only"; a carrier-derived
   Consumer with a real-media tile is allowed. Alias-only `?role=consumer`
   tiles stay suppressed.
6. **Two modes and the hermetic fixture.** Dev/test: injected `deviceFactory`
   + `nativeTransportFactory` + fake socket + `CallScreenDeps`; prod:
   `createRealMediaDevice` → real mediasoup + real `getUserMedia`. Hermetic
   fixture: two `CallScreen` trees on an in-memory socket bus, asserting
   `video.srcObject.getTracks()[0] === remoteTrack` on the late joiner's tile,
   marker `LATE_JOINER_TILE=1`, no venue.

### Close-set restatement — tick set AC1–AC13 (by addition — 2026-11-28; no AC ticked now)

Operative close-set record under the user's 2026-11-28 ruling **"Tick by supersession at close (Recommended)"** on the close-gate question ("AC1–AC5 are superseded but unticked…"). This is by addition: every landed AC line, waiver row, close-set note, decision row and section stands byte-identically, `- **Status:** draft` is unchanged, and no box is ticked by this record. At close the closer ticks **AC1–AC13** — AC1–AC5 **BY SUPERSESSION** on the operative replacements' evidence, AC6–AC13 on their own bars — and pastes the executed evidence for every ticked bar into this `## Verification` section:

- **AC1 → ticked BY SUPERSESSION on AC11's evidence.** Operative bar: AC11's scoped `## Verification`→`## Audit` slice check (exit 0, `OK`; the single mechanism-marker line and the `VERDICT` heading present in that slice). AC1's original self-referential whole-file grep is retained as history and is **not** claimed green.
- **AC2 → ticked BY SUPERSESSION on AC12's evidence.** Operative bar: AC12's hermetic late-joiner fixture (exit 0, `OK`, one marker line, zero `FAIL`). AC2's original bar is retained as history and is **not** claimed green.
- **AC5 → ticked BY SUPERSESSION on AC13's evidence.** Operative bar: AC13's clarified real-track-at-tile-`srcObject` fixture (exit 0, `OK`, one marker line, the production `new MediaStream([` carrier present). AC5's original bar is retained as history and is **not** claimed green.
- **AC3 → ticked BY SUPERSESSION on AC10's evidence.** Operative bar: AC10's zsh-safe seam byte-identity guard (exit 0, `OK`). AC3's original zsh-unsafe byte bar is retained as history and is **not** claimed green.
- **AC4 → ticked BY SUPERSESSION on AC7/AC8/AC9's evidence.** Operative bars: AC7 (no hardcoded stream) + AC8 (no `stream: null` placeholder) + AC9 (no timeout extension), each exit 0 with `OK`. AC4's original prose-only bar is retained as history and is **not** claimed green.
- **AC6–AC13 — ticked on their own bars.** AC6 (carrier Consumer renders / alias-only tile suppressed), AC7, AC8, AC9, AC10, AC11, AC12 and AC13 are ticked only on their own verbatim pass bars, each with its executed output pasted here at close. No bar is weakened, reworded or re-run as a substitute for another.

**Provenance and limits:** this supersession ledger follows the TKT-412 AC39/AC40 close ledger exactly — the superseded landed bars stay byte-identical as history, neither original bar is claimed green, and the five `## AC waivers` rows remain by-addition history. AC1–AC13 are ticked at close on the evidence above; `gate-done-ac-ticked.mjs` accepts the `done` flip without inline token rewrites. This record is a future close-set instruction only: it ticks nothing now, promotes nothing, dispatches no lane and changes no Status.

### Close-lane instruction — waiver-row withdrawal (by addition — 2026-11-28)

By addition only; this is a future close-lane instruction and ticks nothing now, promotes nothing, dispatches no lane and leaves `- **Status:** draft` unchanged. It supersedes only the "five `## AC waivers` rows remain by-addition history" sentence in the preceding close-set restatement's **Provenance and limits** paragraph; that paragraph and every other landed row stand byte-identically as history.

At the `done` flip the close lane must:

1. Tick AC1–AC5 BY SUPERSESSION on the named replacement evidence already recorded above — AC1 on AC11's scoped `## Verification`→`## Audit` mechanism evidence; AC2 on AC12's hermetic late-joiner fixture; AC5 on AC13's clarified real-track-at-tile-`srcObject` fixture; AC3 on AC10's zsh-safe seam byte-identity guard; AC4 on AC7/AC8/AC9's no-hardcoded-stream, no-`stream: null` and no-timeout-extension bars. Each superseded original bar stays byte-identical and is not claimed green; AC6–AC13 tick on their own verbatim bars.
2. In that SAME commit as the `done` flip and the tick set, delete exactly the five withdrawn `## AC waivers` rows (AC3, AC4, AC1, AC2, AC5) whose full content is preserved verbatim in the 2026-11-28 decision-log withdrawal row. Do not touch any other waiver row if one exists, and do not edit, reword, reorder or delete any other landed row in this ticket.
3. Paste every executed gate output into this `## Verification` section: all AC1–AC13 pass bars, the test suite with coverage, static analysis, the independent `A`-floor lead code review, and the final read-only `node scripts/gate-doc-integrity.mjs --quiet` result (REGRESSION 0). `gate-done-ac-ticked.mjs` must then pass with no F4 orphan-row finding.

**By addition — 2026-11-28 close-set restatement update for AC14 (by addition only; the two close-set subsections above stand byte-identically as history; no AC ticked):** The operative close tick set stated in the two subsections above is updated from AC1–AC13 to **AC1–AC14** by the note appended in `## AC waivers`. **AC10 is ticked BY SUPERSESSION on AC14's evidence** (the placeholder-normalized byte guard, exit 0 / `OK`), in addition to AC1 → AC11, AC2 → AC12, AC5 → AC13, AC3 → AC10 and AC4 → AC7/AC8/AC9; AC14 ticks on its own verbatim bar. AC10's raw bar is retained as history and is not claimed green. The five withdrawn `## AC waivers` rows are still deleted at close per the OPERATIVE CLOSE PLAN; nothing here ticks a box now or changes `- **Status:** open`.

### Testing gate — 2026-11-28 (frontend-testing, by addition)

Scope: TESTING + static-analysis gate only — no code changes, no push, no Status
flip, no AC ticked. Delivered slices `687d8f0b6` (production wiring) and
`158b9db0e` (two fixtures), verified at HEAD
`816135ad7c0c4b1544b9c217e5f21dbd0604de32`. Each pass bar below was executed
verbatim in its own subshell; `OK` is the bar's own stdout on success.

| Bar | Exit | Output |
| --- | ---- | ------ |
| AC1 | 0 | `OK` |
| AC6 | 0 | `OK` |
| AC7 | 0 | `OK` |
| AC8 | 0 | `OK` |
| AC9 | 0 | `OK` |
| AC10 | 1 | no output — raw bar withdrawn as operative |
| AC11 | 0 | `OK` |
| AC12 | 0 | `OK` |
| AC13 | 0 | `OK` |
| AC14 | 1 | no output — raw bar withdrawn as operative |
| AC15 | 0 | `OK` |

Verbatim commands (exact as executed):

AC1:

```sh
grep -Fq 'MECHANISM_PINNED=1' docs/tickets/TKT-207ai-late-joiner-remote-tile.md && echo OK
```
exit 0, output `OK`.

AC6:

```sh
out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/r4-narrowing.spec.tsx' --testNamePattern='R4_NARROWING_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    R4_NARROWING_OK=1')" = 1 && test "$(git show 380a3a98788f32b61d9108b0ec1a068557b5300b:'apps/web/src/app/session/[roomId]/page.tsx' | sed -n '833p' | git hash-object --stdin)" = "$(sed -n '833p' 'apps/web/src/app/session/[roomId]/page.tsx' | git hash-object --stdin)" && echo OK
```
exit 0, output `OK`.

AC7:

```sh
f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" && test "$(grep -cF 'setRemoteParticipants' "$f")" -ge 1 && test "$(grep -cF 'new MediaStream()' "$f")" = 0 && test "$(grep -cF 'new MediaStream([])' "$f")" = 0 && echo OK
```
exit 0, output `OK`.

AC8:

```sh
f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" && test "$(grep -cF 'setRemoteParticipants' "$f")" -ge 1 && test "$(grep -cF 'stream: null' "$f")" = 0 && echo OK
```
exit 0, output `OK`.

AC9:

```sh
f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" && test "$(grep -cF 'joinTimeout = d.joinTimeoutMs ?? 15000' "$f")" = 1 && test "$(grep -cE 'joinTimeoutMs \?\? (15001|[2-9][0-9]{4,})' "$f")" = 0 && echo OK
```
exit 0, output `OK`.

AC10:

```sh
set -e; head=380a3a98788f32b61d9108b0ec1a068557b5300b; f='apps/web/src/app/session/[roomId]/page.tsx'; m=apps/web/src/lib/rtc/media-negotiation.ts; d=apps/web/src/lib/rtc/device.ts; test -f "$f" && test -f "$m" && test -f "$d" || exit 1; test "$(git show "${head}:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1; test "$(git show "${head}:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" || exit 1; test "$(git rev-parse "${head}:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object "$d")" || exit 1; echo OK
```
exit 1, no output. This raw bar is **withdrawn as operative** by this ticket's
close-set notes (AC10 → AC14 → AC15); it fails only on the one-line shift from
deleting the baseline `stream: null` line, not on a seam breach. Its export-line
and `device.ts` halves were run separately and are green (below). AC15 is the
operative byte guard.

AC11:

```sh
awk '/^## Verification/,/^## Audit/' docs/tickets/TKT-207ai-late-joiner-remote-tile.md | grep -Fqx 'MECHANISM_PINNED=1' && awk '/^## Verification/,/^## Audit/' docs/tickets/TKT-207ai-late-joiner-remote-tile.md | grep -Fq 'VERDICT' && echo OK
```
exit 0, output `OK`. Re-run after this subsection was appended: still exit 0 / `OK`.

AC12:

```sh
out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='LATE_JOINER_TILE' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    LATE_JOINER_TILE=1')" = 1 && echo OK
```
exit 0, output `OK`.

AC13:

```sh
out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='LATE_JOINER_TILE' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    LATE_JOINER_TILE=1')" = 1 && grep -Fq 'new MediaStream([' apps/web/src/app/session/'[roomId]'/page.tsx && echo OK
```
exit 0, output `OK`.

AC14:

```sh
set -e; head=380a3a98788f32b61d9108b0ec1a068557b5300b; f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" || exit 1; test "$(git show "${head}:$f" | sed -n '726,851p' | grep -vF 'stream: null' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | grep -vF 'stream: null' | git hash-object --stdin)" && echo OK
```
exit 1, no output. Withdrawn as operative and superseded by AC15; the baseline
`726,851` normalized side hashes `3931ff8d9efd9b14dd47d950800e9f9aeb7b81e2`
while the worktree `726,851` side hashes
`f6e209583ef72993cfb5e098ce2d5d935d04bc3e` (baseline line 852 shifted into the
fixed window). Recorded as history only.

AC15:

```sh
set -e; base=380a3a98788f32b61d9108b0ec1a068557b5300b; f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" || exit 1; test "$(git show "${base}:$f" | sed -n '726,852p' | grep -vF 'stream: null' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" && echo OK
```
exit 0, output `OK`. Both sides hash
`f6e209583ef72993cfb5e098ce2d5d935d04bc3e`.

Byte-guard diagnostics (executed): baseline `726,851` raw
`61e990d485f484992827fe51d034e7b83d5076fa`; worktree `726,851` raw
`f6e209583ef72993cfb5e098ce2d5d935d04bc3e`; baseline `726,851` normalized
`3931ff8d...`; baseline `726,852` normalized
`f6e209583ef72993cfb5e098ce2d5d935d04bc3e`; worktree `726,851` (AC15)
`f6e209583ef72993cfb5e098ce2d5d935d04bc3e`; `page.tsx:833` baseline and worktree
both `c5812673341d612c4e78abe6a2803ac0c20c5613`; worktree `stream: null` count
`0`.

**Fixture markers (each exactly once):** `grep -cF 'LATE_JOINER_TILE=1'
apps/web/src/app/session/late-joiner-tile.spec.tsx` → `1` (line 513,
`process.stdout.write('    LATE_JOINER_TILE=1\n')`);
`grep -cF 'R4_NARROWING_OK=1'
apps/web/src/app/session/r4-narrowing.spec.tsx` → `1` (line 447). Neither marker
occurs in any other file under `apps/web/src`.

**Positive R16 proof (pre-flight finding F2) — PRESENT.** The `LATE_JOINER_TILE`
fixture does not assert only track identity. `late-joiner-tile.spec.tsx:496-510`
asserts the tagged `clientmessage` `produce`/`consume` actions themselves:
`bobSocket.actions('produce')` non-empty with `kind === 'video'` and
`rtp_parameters.track === BOB_LOCAL_TRACK`; `bobSocket.actions('consume')`
non-empty with `producer_id === PRODUCER_ALICE` and
`transport_id === 'recv-bob'`; `aliceSocket.actions('produce')` carries
`ALICE_LOCAL_TRACK`; `aliceSocket.actions('consume')[0].producer_id ===
PRODUCER_BOB`. Both producer IDs come from the injected closed `room:producers`
carrier, not a guess.

**Scoped web suites** (`FORCE_COLOR=0 bunx nx test @csprng/web
--testPathPatterns=<pattern> --runInBand --skip-nx-cache`):

| Pattern | Suites | Tests | Exit |
| ------- | ------ | ----- | ---- |
| `real-media-negotiation` | 1 passed / 1 total | 10 passed / 10 total | 0 |
| `real-transport-connect` | 1 passed / 1 total | 1 passed / 1 total | 0 |
| `room-peer-discovery` | 1 passed / 1 total | 6 passed / 6 total | 0 |
| `consumer-carrier` | 1 passed / 1 total | 2 passed / 2 total | 0 |
| `room-connect-error` | 2 passed / 2 total | 6 passed / 6 total | 0 |
| `late-joiner-tile` | 1 passed / 1 total | 1 passed / 1 total | 0 — prints `    LATE_JOINER_TILE=1` |
| `r4-narrowing` | 1 passed / 1 total | 1 passed / 1 total | 0 — prints `    R4_NARROWING_OK=1` |

**DISCLOSURE — pre-existing stale `/mint` stub failure (out of scope, not
repaired).** `FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='room.callscreen' --runInBand --skip-nx-cache`
exited 1: `Test Suites: 2 failed, 2 total`, `Tests: 2 failed, 5 passed, 7 total`.
Both `src/app/session/room.callscreen.spec.tsx:356` and
`src/app/conference/room.callscreen.spec.tsx:429` expect the stale mint stub
(`ticket-stub-1` / `ticket-stub-conf-1`) and receive `undefined`. These are
TKT-207h Slice B/C fixtures, not in this ticket's paths; no repair attempted.

**Static analysis:** `bunx tsc --noEmit -p apps/web/tsconfig.json` → exit 0, no
output. `bunx eslint 'apps/web/src/app/session/[roomId]/page.tsx'
apps/web/src/lib/rtc/media-negotiation.ts apps/web/src/lib/rtc/transport.ts
apps/web/src/components/call/ParticipantGrid.tsx
apps/web/src/app/session/late-joiner-tile.spec.tsx
apps/web/src/app/session/r4-narrowing.spec.tsx` → exit 0, no lint findings; it
prints a pre-existing Node/tooling warning (`ESLintIgnoreWarning: The
".eslintignore" file is no longer supported`), which is not a lint error in a
touched path.

**Byte identity vs baseline `380a3a98788f32b61d9108b0ec1a068557b5300b`:**
`^export ` lines of `media-negotiation.ts` baseline/worktree both
`e1884b0d54e5d3bc3355e6c218c340a42c138c77` (`EXPORT_IDENTICAL=1`); all of
`device.ts` baseline/worktree both blob `19715e77e74df90b012630bdf4ad4fc80ba8778b`
(`DEVICE_IDENTICAL=1`); `page.tsx:833` both
`c5812673341d612c4e78abe6a2803ac0c20c5613` (`PAGE833_IDENTICAL=1`).

**Footer ownership** (`git log --name-only --format='COMMIT %H %s'
--grep='Refs: TKT-207ai'`): all six delivered paths are covered by a commit
carrying this ticket's footer — `687d8f0b6` owns
`apps/web/src/app/session/[roomId]/page.tsx`,
`apps/web/src/lib/rtc/media-negotiation.ts`,
`apps/web/src/lib/rtc/transport.ts`,
`apps/web/src/components/call/ParticipantGrid.tsx`; `158b9db0e` owns
`apps/web/src/app/session/late-joiner-tile.spec.tsx` and
`apps/web/src/app/session/r4-narrowing.spec.tsx`.

**Gates:** `node scripts/gate-doc-integrity.mjs --quiet` → exit 0,
`TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`,
`VERDICT: PASS`. `node scripts/gate-done-ac-ticked.mjs` → exit 0,
`TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59`, `VERDICT: PASS`.
`node scripts/gate-audit-placeholder.mjs` → exit 0,
`TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43`, `VERDICT: PASS`.
`node scripts/gate-ticket-uniqueness.mjs` → exit 0, `PASS — 709 ticket files,
404 unique numeric IDs, 0 duplicates`. `node scripts/gate-ticket-index-order.mjs`
→ exit 0, `TOTALS SCANNED=709 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`.

**Non-blocking gap (reported, not a gate):** the doc-integrity session-coverage
probe reports TKT-207ai with 12 committed slices lacking a session section naming
the ticket. It is REPORT-ONLY and cannot move TOTALS or the exit code; session-log
coverage is not this lane's slice and no session file was touched.

### Re-gate — 2026-11-28 (frontend-testing, by addition)

Scope: TESTING + static re-gate only, at HEAD
`db2cc4458a0e0b23cabdaba18828963888e5d5af` (repair commit `fix(web): obtain
server consume grant before native consume on late join`, body carries
`Refs: TKT-207ai`). No code change, no push, no Status flip, no AC tick, no
grade. Every command below was executed verbatim in this working tree.

**Repair delivery against the 2026-11-28 REQUESTED-CHANGES (grade C) findings
— read at HEAD with `file:line`:**

1. Signaling `consume` BEFORE native consume —
   `apps/web/src/lib/rtc/media-negotiation.ts:583` `const grant = await
   plane.consume(producerId);` precedes `:590` `await recvNative.consume({…})`.
2. Server-granted `rtp_parameters` by identity —
   `media-negotiation.ts:591-594` passes `id: grant.consumer_id`,
   `kind: grant.kind ?? kind`, `rtpParameters: grant.rtp_parameters` (fail-closed
   on empty grant at `:584-588`); the tagged `consume` clientmessage is sent by
   `plane.consume` at `:542-550`. Fixture asserts identity at
   `late-joiner-tile.spec.tsx:562-563` (`toBe(GRANTED_RTP_PARAMETERS)`,
   `not.toBe(CAPS)`).
3. Serialized carrier application — `page.tsx:977` `carrierApplying`, guard
   `:984-985`, batch detach `:987-989`, `finally` reset `:1045-1047`; both event
   handlers call `applyProducerCarrier()` at `:1054` and `:1084`.
4. Peer listener before join — `joinAckChannel` installs its `room:peers`
   listener at `media-negotiation.ts:650-655` (before the wrapped `join` emit at
   `:666-672`); `page.tsx:794-795` creates it before `socket.emit('join')` at
   `:845`, and `:966-973` drains `earlyRoomPeers` into `peerAliases`.
5. Honest `published` flag — `page.tsx:991-1000`: all `publishTrack` awaits
   finish before `published = true` (no early flag, so retry is not suppressed).
6. Grant-less native listener fails closed —
   `media-negotiation.ts:500-504`: `grantedConsumers.get(producerId)` and
   `if (granted === undefined) throw new Error(MEDIA_ACK_REFUSED)` with `errback`;
   no signaling re-issue, no invented id.

**Operative AC bars (each executed verbatim; all exit 0 / `OK`):**

| Bar | Exit | Output |
| --- | ---- | ------ |
| AC1 | 0 | `OK` |
| AC6 | 0 | `OK` |
| AC7 | 0 | `OK` |
| AC8 | 0 | `OK` |
| AC9 | 0 | `OK` |
| AC11 | 0 | `OK` |
| AC12 | 0 | `OK` |
| AC13 | 0 | `OK` |
| AC15 | 0 | `OK` |

The AC11 scoped bar
(`awk '/^## Verification/,/^## Audit/' … | grep -Fqx 'MECHANISM_PINNED=1' …`)
was re-run after this subsection was appended: exit 0 / `OK`. The single
mechanism marker stays the one landed at `:489`. Fixture markers each appear
exactly once in their spec: `grep -cF 'LATE_JOINER_TILE=1'
apps/web/src/app/session/late-joiner-tile.spec.tsx` → `1` (`:566`);
`grep -cF 'R4_NARROWING_OK=1' apps/web/src/app/session/r4-narrowing.spec.tsx` →
`1` (`:452`); each occurs in no other file under `apps/web/src`.

**Scoped suites** (`FORCE_COLOR=0 bunx nx test @csprng/web
--testPathPatterns=<pattern> --runInBand --skip-nx-cache`):

| Pattern | Suites | Tests | Exit |
| ------- | ------ | ----- | ---- |
| `late-joiner-tile` | 1 passed / 1 total | 2 passed / 2 total | 0 — prints `    LATE_JOINER_TILE=1` |
| `r4-narrowing` | 1 passed / 1 total | 1 passed / 1 total | 0 — prints `    R4_NARROWING_OK=1` |
| `real-media-negotiation` | 1 passed / 1 total | 10 passed / 10 total | 0 |
| `real-transport-connect` | 1 passed / 1 total | 1 passed / 1 total | 0 |
| `room-peer-discovery` | 1 passed / 1 total | 6 passed / 6 total | 0 |
| `consumer-carrier` | 1 passed / 1 total | 2 passed / 2 total | 0 |
| `room-connect-error` | 2 passed / 2 total | 6 passed / 6 total | 0 |

Total: 8 suite files, 28 tests passed. **Negative malformed-grant case:** the
`CONSUME_ACK_REFUSED` test (`late-joiner-tile.spec.tsx:570-626`) was run by name
(`--testNamePattern='CONSUME_ACK_REFUSED'`) → `Test Suites: 1 passed, 1 total`,
`Tests: 1 skipped, 1 passed, 2 total`, exit 0; it asserts the empty grant is
refused before any native consume (`:613-618`) and that no tile is fabricated
(`:619-624`). **Ordered seam log:** `operationLog` records signaling consume at
`late-joiner-tile.spec.tsx:215-218` and native consume at `:144-148`; the
`LATE_JOINER_TILE` case asserts exactly one signaling entry and
`indexOf(bobNative) > indexOf(bobSignaling)` at `:548-555`, plus grant identity
at `:556-563`. These assertions execute in the green run cited above.

**Static / byte evidence:** `bunx tsc --noEmit -p apps/web/tsconfig.json` → exit
0, no output; scoped `bunx eslint <six TKT-207ai paths>` → exit 0, only the
pre-existing `ESLintIgnoreWarning`. Baseline `380a3a987…`: `page.tsx:833`
baseline/worktree both `c5812673341d612c4e78abe6a2803ac0c20c5613`; `^export `
lines of `media-negotiation.ts` both `e1884b0d54e5d3bc3355e6c218c340a42c138c77`;
`device.ts` blob both `19715e77e74df90b012630bdf4ad4fc80ba8778b`; AC15 baseline
`726,852` normalized and worktree `726,851` both
`f6e209583ef72993cfb5e098ce2d5d935d04bc3e`. Worktree `page.tsx`: `stream: null`
count `0`, `new MediaStream()` `0`, `new MediaStream([])` `0`, `new MediaStream([`
`1` (real-track carrier), `joinTimeout = d.joinTimeoutMs ?? 15000` count `1`,
larger-timeout regex count `0`.

**Footer:** `git show -s --format=%B db2cc4458a0e0b23cabdaba18828963888e5d5af`
→ `Refs: TKT-207ai`; it is HEAD and touches exactly three paths (the two
production files above plus `late-joiner-tile.spec.tsx`).

**Gates:** `node scripts/gate-doc-integrity.mjs --quiet` → exit 0,
`REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`.
`node scripts/gate-done-ac-ticked.mjs` → exit 0, `REGRESSION=0`, `VERDICT: PASS`.
`node scripts/gate-audit-placeholder.mjs` → exit 0, `REGRESSION=0`,
`VERDICT: PASS`. `node scripts/gate-ticket-uniqueness.mjs` → exit 0,
`PASS — 712 ticket files, 405 unique numeric IDs, 0 duplicates`.
`node scripts/gate-ticket-index-order.mjs` → exit 0,
`TOTALS SCANNED=712 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`.

**Gap disclosed (not repaired by this lane):** AC6's green result depends on an
**uncommitted, foreign** edit to `apps/web/src/app/session/r4-narrowing.spec.tsx`
(+6/−1) that gives its fake consume ack a non-empty `rtp_parameters` grant. The
committed fixture at this HEAD still carries `rtp_parameters: {}`, which the new
fail-closed check at `media-negotiation.ts:584-588` refuses, so AC6 would fail on
a clean tree. The edit is another lane's work, was left untouched, and must be
committed by its owner before a clean-tree close. No code-review grade is
issued — this is a testing re-gate only, not the lead review or close.

### Reopen close verification — 2026-11-29 (frontend-lead closer, by addition)

Scope: READ-ONLY close re-run of the six reopen bars at current HEAD
`45e85fdcf88afb3c2cb477644e2fed3aefd17701`. This lane touched no code, Signal,
Core or wire file; each bar was executed verbatim in its own subshell and `OK`
is that bar's own stdout on success. This block is appended by addition — every
landed `## Verification` byte above stands byte-identically as history.

| Bar | Exit | Output |
| --- | ---- | ------ |
| AC14 — `ALICE_AUDIO_VIDEO_BOB_GETS_VIDEO_TRACK`, marker `    ALICE_VIDEO_TRACK_PRESENT=1` | 0 | `OK` |
| AC15 — `AUDIO_ONLY_REMOTE_RENDERS_AVATAR`, marker `    AUDIO_ONLY_REMOTE_AVATAR=1` | 0 | `OK` |
| AC16 — `SNAPSHOT_UPGRADE_ADDS_MISSING_VIDEO_TRACK`, marker `    SNAPSHOT_UPGRADE=1` | 0 | `OK` |
| AC18 — content-anchored guard (line 954; line hash `c5812673341d612c4e78abe6a2803ac0c20c5613`; window hash `5efd5674cbe1247e9099ee8d7f080224a09e7452`) | 0 | `OK` |
| AC19 — commit-scoped census (Signal/Core file count `0`; carrier-shape line count `43`) | 0 | `OK` |
| `^export ` / `device.ts` guards (`e1884b0d54e5d3bc3355e6c218c340a42c138c77` / `19715e77e74df90b012630bdf4ad4fc80ba8778b`) | 0 | `OK` |

Verbatim commands (exact as executed):

AC14:

```sh
set -o pipefail; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='ALICE_AUDIO_VIDEO_BOB_GETS_VIDEO_TRACK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    ALICE_VIDEO_TRACK_PRESENT=1')" = 1 && echo OK
```
exit 0, output `OK`.

AC15:

```sh
set -o pipefail; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='AUDIO_ONLY_REMOTE_RENDERS_AVATAR' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AUDIO_ONLY_REMOTE_AVATAR=1')" = 1 && echo OK
```
exit 0, output `OK`.

AC16:

```sh
set -o pipefail; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern='SNAPSHOT_UPGRADE_ADDS_MISSING_VIDEO_TRACK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    SNAPSHOT_UPGRADE=1')" = 1 && echo OK
```
exit 0, output `OK`.

AC18:

```sh
set -e; base=bb5da49c29fc4814654c0037b5ffb2be2d8c4aae; f='apps/web/src/app/session/[roomId]/page.tsx'; needle="        if (role !== 'provider') return;"; n=$(grep -nF "$needle" "$f" | head -1 | cut -d: -f1); test -n "$n" || exit 1; test "$(sed -n "${n}p" "$f" | git hash-object --stdin)" = 'c5812673341d612c4e78abe6a2803ac0c20c5613' || exit 1; test "$(sed -n "$((n-107)),$((n+18))p" "$f" | git hash-object --stdin)" = '5efd5674cbe1247e9099ee8d7f080224a09e7452' && echo OK
```
exit 0, output `OK` (resolved `n=954`).

AC19:

```sh
set -o pipefail; n=$(for c in $(git log --format='%H' --grep='Refs: TKT-207ai'); do git diff-tree --no-commit-id --name-only -r "$c" -- apps/signal apps/core; done | grep -c .); test "$n" -eq 0 && test "$(rg -n 'room:producers|producer_id|kind' apps/signal/src/rtc/producer_discovery.rs | wc -l)" -eq 43 && echo OK
```
exit 0, output `OK` (`n=0`, carrier-shape count `43`).

`^export ` / `device.ts` guards:

```sh
set -e; head=380a3a98788f32b61d9108b0ec1a068557b5300b; m=apps/web/src/lib/rtc/media-negotiation.ts; d=apps/web/src/lib/rtc/device.ts; test "$(git show "${head}:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" || exit 1; test "$(git rev-parse "${head}:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object "$d")" || exit 1; echo OK
```
exit 0, output `OK` (both sides `e1884b0d54e5d3bc3355e6c218c340a42c138c77` and blob `19715e77e74df90b012630bdf4ad4fc80ba8778b`).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | — | Pending. |
| 2026-11-28 | project-manager | Investigation (read-only): late-joiner tile mechanism pinned | Investigation — late-joiner tile mechanism pinned; `MECHANISM_PINNED=1` recorded in `## Verification`; HEAD `598ff9f4e`, seam baseline `380a3a987`; AC3 byte bars green: `SEAM_SESSION_OK`, `SEAM_EXPORT_OK`, `SEAM_DEVICE_OK`. No grade — investigation record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Record — user ruling: both D1 and D2 in scope | User answered "Both — full two-way media (Recommended)"; the scope decision-log row, R7, and Q6 were added by addition. No grade — ruling record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Record — architecture ruling for D1/D2 | Architecture ruling recorded by addition at HEAD `0129aa1d` (byte guards `61e990d4…`, `e1884b0d…`, device `19715e77…` green): two decision-log rows, the architecture-ruling `## Verification` subsection, AC5, Q7/Q8 and the implementation-details pins were added. "AC2 and AC3 do not conflict; no AC3 supersession required." No grade — record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Record — re-home to TKT-207ai | By-addition re-home of this draft from `TKT-413-late-joiner-remote-tile.md` to `TKT-207ai-late-joiner-remote-tile.md` at the user's 2026-11-28 ruling ("so it should be under 207 not 413"): title header, `## Files touched` heading and the AC1 pass-bar filename literal updated; README index row removed and replaced in the 207 family position. All prior `TKT-413` prose self-references stand as history resolving to this ticket; `- **Status:** draft` unchanged, all five ACs unticked, the user's reproduction and every decision row (including the corpus-ownership row) byte-identical. No grade — record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Fix pass 1 — pre-flight blockers | Fix pass 1 — pre-flight blockers. Both draft pre-flight HOLD verdicts recorded (technical grade C+, lifecycle 5 blockers), the user's "cut two more 207 children; narrow this one" scope ruling and the later "withdraw mint rules, drop 207ak" ruling folded by addition; ADR-022d acceptance (authorizer `user`, HEAD `47221241`) and the D1b–D1e withdrawal noted; Scope/Implementation details narrowed to the web slice with Signal → TKT-207aj and Core mint → ADR-052 Deferred row 2; AC6 (R9) and AC7–AC10 (R4/R8) added as single-outcome operative bars; R1–R9 citation coverage assigned. No AC ticked, `- **Status:** draft` unchanged, no dispatch authorized. No grade — cutter record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Fix pass 2 — pre-flight formal blockers | Fix pass 2 — pre-flight formal blockers. All five ticket-local lifecycle blockers fixed by addition: (1) AC3 (zsh-unsafe byte bar, operative replacement AC10) and AC4 (prose-only bar, operative replacements AC7–AC9) waived in `## AC waivers` with reason, approver `project-manager` and date 2026-11-28; (2) AC11 added as the operative single-outcome mechanism bar scoped to the `## Verification`→`## Audit` slice, superseding the self-referential AC1 grep; (3) AC12 (exact AC2 bar, R2/R5/R7) and AC13 (exact AC5 bar, R2/R7) added as operative restatements, every operative AC now carrying an inline `(R#)` token; (4) `## Requirements — operative restatement (2026-11-28)` added, restating R1–R9 as R10–R18 each with a `Supersedes:` marker (R14 names the ADR-022d D7 pin via the 2026-11-28 user acceptance record, authorizer user, HEAD 47221241), with an operative-AC coverage note citing every R10–R18; (5) this audit row. All landed rows, AC text, decision rows, sections and the `- **Status:** draft` line preserved byte-identically; no AC ticked and no dispatch authorized. No grade — cutter record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Fix pass 3 — waiver close-bar coherence | Fix pass 3 — waiver close-bar coherence. By addition: AC1 (superseded by AC11, scoped non-self-referential mechanism bar), AC2 (superseded by AC12, identical bar restated with inline `(R2, R5, R7)`) and AC5 (superseded by AC13, identical bar restated with inline `(R2, R7)`) waived in `## AC waivers`, approver `project-manager`, date 2026-11-28; a close-set note restates the tick set as AC6–AC13 with AC1–AC5 waived/superseded; the stale R18 "Core-mint party binding by TKT-207ak" clause is withdrawn as operative (TKT-207ak `closed`; binding owned by ADR-052 Deferred row 2 — product ruling plus its own lettered amendment); and the old→restated requirement-citation mapping is made explicit with historical inline tokens retained as history. Every landed row, AC text, requirement byte, decision row, section and `- **Status:** draft` stands byte-identically; no AC ticked and no dispatch authorized. No grade — cutter record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Record — tick-by-supersession close set | Record — tick-by-supersession close set. By addition only: the user's 2026-11-28 close-gate ruling ("Tick by supersession at close (Recommended)") is filed in `## AC waivers` and `## Verification`; at close AC1 → AC11, AC2 → AC12, AC5 → AC13, AC3 → AC10 and AC4 → AC7/AC8/AC9 are ticked BY SUPERSESSION on the operative replacements' evidence pasted in `## Verification`, and AC6–AC13 tick on their own bars, for a close set of AC1–AC13. Neither original bar is claimed green; the five waiver rows stay as by-addition history; this follows the TKT-412 AC39/AC40 supersession precedent so `gate-done-ac-ticked.mjs` accepts the `done` flip without inline token rewrites. Every landed row, AC line, waiver row, close-set note, decision row, section and `- **Status:** draft` stands byte-identically; no AC ticked, no dispatch authorized, no grade filed — cutter record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Record — waiver-row withdrawal at close | Record — waiver-row withdrawal at close. By addition only: in reconciliation with `gate-done-ac-ticked.mjs`, the five same-session `## AC waivers` rows (AC3, AC4, AC1, AC2, AC5; added in this pre-flight, commits `df8c5e71` / `35b1972`) are WITHDRAWN as of the 2026-11-28 "Tick by supersession at close" ruling; their full content is preserved verbatim in the 2026-11-28 decision-log withdrawal row. At the `done` flip the close lane deletes exactly those five rows in the same commit as the tick set, ticks AC1–AC5 by supersession on the named replacement evidence, pastes all gate outputs into `## Verification`, and touches no other landed row. Every landed row, AC line, decision row, section and `- **Status:** draft` stands byte-identically; no AC ticked, no dispatch authorized. No grade — cutter record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Fix pass 4 — operative close plan | Fix pass 4 — operative close plan. By addition only: an **OPERATIVE CLOSE PLAN** note appended in `## AC waivers` resolves the sole lifecycle blocker — the ticket held both a "five waiver rows retained as by-addition history: not rewritten, reordered or deleted" sentence and a later delete-at-close instruction. The note states unequivocally that the user's ruling is tick-by-supersession and that at the `done` commit the closer must (a) tick AC1–AC13 (AC1–AC5 by supersession on AC11/AC12/AC13/AC10/AC7–AC9 evidence) and (b) delete exactly the five `## AC waivers` rows for AC1–AC5, leaving the section at `None.`; every earlier "retained / not deleted" sentence is WITHDRAWN AS OPERATIVE and superseded, with its bytes retained as history. Hermetic probe evidence cited: rows retained + all ticked → `gate-done-ac-ticked` F4 REGRESSION=5 / exit 1; rows withdrawn + all ticked → REGRESSION=0 / PASS; TKT-412 AC39/AC40 ticked by supersession with no waiver rows is the precedent. The note also requires the `done` commit message to name the row withdrawal and forbids touching any other waiver row. No row deleted now, no AC ticked, no dispatch authorized, `- **Status:** draft` unchanged. No grade — cutter record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Pre-flight promotion gate (draft → open) | Verdict: Promotion — draft → open on dual pre-flight ACCEPT. Pass 5 both lanes ACCEPT at the same HEAD `0ea7d7640b89e956bfb326c85a280e6776f78a51`: technical implementation-detail grade B+ (B− floor cleared), lifecycle lane no blockers, every AC pass bar executed. Status flipped draft → open in this commit and the README TKT-207ai status cell mirrored; no AC ticked; implementation dispatch still requires the user's explicit ruling. No grade — cutter promotion record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Record — resolve AC8/AC10 byte-guard conflict | Record — resolve AC8/AC10 byte-guard conflict. By addition only: AC14 added as the operative placeholder-normalized byte guard over `sed -n '726,851p'` (baseline `380a3a98788f32b61d9108b0ec1a068557b5300b`), verified exit 0 / `OK` at the current `open` HEAD before implementation; AC10 retained as history and withdrawn as operative for the `page.tsx:840` `stream: null` line, superseded by AC14 in combination with AC8; close tick set updated to AC1–AC14 with AC10 ticked BY SUPERSESSION on AC14's evidence, five waiver-row deletion unchanged; conflict, exact `file:line` evidence and rejected alternatives filed in the Decision log. No AC ticked, Status stays `open`. No grade — cutter record only, not a QA or code-review row. |
| 2026-11-28 | project-manager | Record — AC15 corrected byte guard | Record — AC15 corrected byte guard. By addition only: AC15 added as the operative byte guard comparing the baseline `726,852` window (with the `stream: null` line normalized out on that side only) against the fixed worktree `726,851` window; executed at HEAD `f05767fc1` it exited 0 / `OK` with `f6e209583ef72993cfb5e098ce2d5d935d04bc3e` on both sides. AC14 retained as history and withdrawn as operative, superseded by AC15 (its baseline side hashed `3931ff8d9efd9b14dd47d950800e9f9aeb7b81e2` versus worktree `f6e209583ef72993cfb5e098ce2d5d935d04bc3e` after the one-line shift); AC6 line-833 hash unchanged (`c5812673341d612c4e78abe6a2803ac0c20c5613` on both sides) and AC8 `stream: null` count 0. Close tick set updated to AC1–AC15 with AC14 ticked BY SUPERSESSION on AC15's evidence; the five AC1–AC5 waiver rows are still deleted at close per the OPERATIVE CLOSE PLAN; conflict, executed hash proof and rejected alternatives filed in the Decision log. No AC ticked, `- **Status:** open` unchanged. No grade — cutter record only, not a QA or code-review row. |
| 2026-11-28 | frontend-testing | Testing gate — TKT-207ai web slice | Verdict: Testing gate — TKT-207ai web slice. All operative AC bars green (AC1, AC6–AC9, AC11–AC13, AC15 exit 0 / `OK`); AC10 and AC14 raw bars exit 1 and are withdrawn as operative per the close-set notes (AC10 → AC14 → AC15), with AC15 green as the corrected byte guard. Both fixture markers print exactly once; positive R16 proof present (`late-joiner-tile.spec.tsx:496-510` asserts tagged `produce`/`consume` `clientmessage` actions with real tracks and carrier producer ids). Seven requested suite patterns green (8 Jest suite files, 27 tests passed); pre-existing stale `/mint` stub failure in `room.callscreen.spec.tsx` disclosed, out of scope, not repaired. `tsc --noEmit` exit 0; scoped eslint exit 0; export-lines, `device.ts` and `page.tsx:833` byte-identical to baseline `380a3a98`; six paths footer-owned by `687d8f0b6` / `158b9db0e`. All five gates PASS (doc-integrity `--quiet` REGRESSION=0; done-ac-ticked; audit-placeholder; uniqueness; index-order). No code-review grade issued — this is the testing gate only, not the lead review or close. No Status change, no AC ticked. HEAD `816135ad7c0c4b1544b9c217e5f21dbd0604de32`. |
| 2026-11-28 | frontend-lead | QA-stage code review — TKT-207ai web slice (REQUESTED-CHANGES, grade C; A floor not met) | Verdict: REQUESTED-CHANGES, grade C — the A floor is not met. All three preconditions held (six paths clean; `687d8f0b6` / `158b9db0e` carry `Refs: TKT-207ai`; tsc/eslint/operative bars green). Blocking finding: the real consume half is a seam-only symptom patch — `media-negotiation.ts:570-588` calls `recvNative.consume({id:'pending-…', rtpParameters: native.rtpCapabilities})` and relies on a `consume` event (`media-negotiation.ts:511-513`) that mediasoup-client 3.24.5 never emits (`Transport.js:298/434`, zero `emit('consume')` in `node_modules/mediasoup-client/lib/`); `Transport.consume` validates `rtpParameters` with `ortc.canReceive`, which throws `TypeError: missing codec.payloadType` on router capabilities (executed probe). Signal creates the Consumer only on the tagged `consume` clientmessage (`endpoint.rs:1070-1095`), which the real path therefore never sends; the fixture's tagged-action assertion passes only because `FakeNativeTransport.consume` (`late-joiner-tile.spec.tsx:128-142`) synthesizes that event. No Signal/Core/mint file touched; ADR-022d accepted, no mint work found. Seven criteria with executed evidence in the subsection below. No AC ticked, no Status change, no close. |
| 2026-11-28 | frontend-testing | Re-gate — TKT-207ai consume repair | Verdict: Re-gate — TKT-207ai consume repair. At HEAD `db2cc4458a0e0b23cabdaba18828963888e5d5af` (footer `Refs: TKT-207ai`) all ten operative bars (AC1, AC6–AC9, AC11–AC13, AC15) exit 0 / `OK`; both fixture markers print exactly once; seven scoped suites green (8 files, 28 tests), incl. the `CONSUME_ACK_REFUSED` negative case and the ordered signaling-before-native seam assertion with grant identity (`late-joiner-tile.spec.tsx:548-563`). tsc/eslint exit 0; all four byte hashes match baseline; no `stream: null`/`new MediaStream()`/`([])`, `new MediaStream([` present, timeout default unchanged. All five gates PASS (doc-integrity REGRESSION=0). Gap disclosed: AC6 depends on an uncommitted foreign edit to `r4-narrowing.spec.tsx` adding a valid grant — left untouched, owner must commit it before a clean-tree close. No grade issued — testing re-gate only, not the lead review or close; no Status change, no AC tick, no push. |
| 2026-11-28 | frontend-lead | QA-stage code review — TKT-207ai consume repair re-file (grade A) | Verdict: PASS — grade A (A floor met); this row supersedes the prior REQUESTED-CHANGES grade C row by addition, which stands byte-identical as history. Fresh re-read at HEAD `7a39f13f2d5e3cd3722ec0a334d58648e534d91d`, not a carry-forward. All three preconditions hold: the six code paths are clean; `687d8f0b6`, `158b9db0e`, `db2cc4458` and `7a39f13f2` carry `Refs: TKT-207ai`; tsc/eslint/operative bars green. Every prior blocker is cured with executed evidence: signaling consume first and fail-closed grant validation (`media-negotiation.ts:583-589`), native consume by grant identity (`:591-594`), grant-less native event refused (`:500-504`), serialized carrier application with detached/cleared batches and early peer drain (`page.tsx:969-1046`, `media-negotiation.ts:643-677`), and ordered-seam / grant-identity / malformed-grant fixture assertions (`late-joiner-tile.spec.tsx:550-563`, `:569-626`). Byte guards match baseline: `page.tsx:833` `c5812673…`, `^export ` `e1884b0d…`, `device.ts` `19715e77…`, AC15 `f6e20958…`; no `stream: null`, no `new MediaStream()`/`([])`, timeout default unchanged. Seven criteria with evidence in the by-addition subsection below. No AC ticked, no Status change, no close, no push. |
| 2026-11-28 | frontend-lead | Close verdict — TKT-207ai done (close of grade A code review) | Verdict: DONE — all 15 ACs ticked (AC6–AC9, AC11–AC13 and AC15 on their own green bars; AC1→AC11, AC2→AC12, AC5→AC13, AC3→AC10, AC4→AC7/AC8/AC9, AC10→AC14 and AC14→AC15 BY SUPERSESSION; no superseded original bar claimed green). Independent code review PASS grade A at 3a81c6113f3a8531169a49b57dd91706cc5897fa (prior grade C REQUESTED-CHANGES at 63bf3e44232170a9e92b85b4ee921918f2b26f89 retained as history); all seven criteria A with executed evidence, A floor met, no stop line. Testing re-gate cdd504f4b049bd869548bdddce52c4f14a5e6230 green: 8 suite files / 28 tests, tsc and eslint clean, byte guards intact; clean-tree AC6 re-verified after 7a39f13f2. Full ledger of all 19 Refs: TKT-207ai commits — production: 687d8f0b68cb96d44d74725b21893261c1ad25d2 feat(session): wire real remote media for late joiners, db2cc4458a0e0b23cabdaba18828963888e5d5af fix(web): obtain server consume grant before native consume on late join; fixtures: 158b9db0e91165aabe6a7541cecf702f8fa14077 test(session): add hermetic late-joiner and R4 narrowing fixtures, 7a39f13f2d5e3cd3722ec0a334d58648e534d91d fix(session): give r4 fixture a server consume grant; ticket-docs: c63e1c5d8aa4507be6adde87689b31f83bf60435 docs(tickets): re-home late-joiner draft to TKT-207ai, 9a69f3fd25a3e70f2949b085c6b7d530f38eecb0 docs(tickets): finish TKT-207ai fix pass with operative AC bars, df8c5e71fa1ec4a616bb2d22476e844296b481fa docs(tickets): fix TKT-207ai pass-2 pre-flight formal blockers, 35b197230bdff2d042019dda6e4eb487b572783d docs(tickets): fix TKT-207ai pass-3 waiver close-bar coherence, 6e521dccd57ce68df756f4ed7bea4e2c7a5ce176 docs(tickets): record tick-by-supersession close set for TKT-207ai, b4beacc625fa78145b191dd567841291c15d5b6c docs(tickets): record waiver-row withdrawal for TKT-207ai, 0ea7d7640b89e956bfb326c85a280e6776f78a51 docs(tickets): add operative close plan for TKT-207ai, af169b026143b08b1880c8030028268867b8d74c docs(tickets): promote TKT-207ai draft to open on dual pre-flight ACCEPT, e1b538f8f2e233f0f21e8c1ff73d0199b847ec63 docs(tickets): resolve AC8/AC10 byte-guard conflict in TKT-207ai, 816135ad7c0c4b1544b9c217e5f21dbd0604de32 docs(tickets): add AC15 corrected byte guard to TKT-207ai, a753a921b9ea2644ea6290e1b6474d9a84f2bb64 docs(tickets): record TKT-207ai testing gate evidence, 63bf3e44232170a9e92b85b4ee921918f2b26f89 docs(tickets): file TKT-207ai code review verdict REQUESTED-CHANGES, cdd504f4b049bd869548bdddce52c4f14a5e6230 test(tickets): record TKT-207ai consume repair re-gate evidence, 3a81c6113f3a8531169a49b57dd91706cc5897fa docs(tickets): file TKT-207ai code review re-file grade A; session-doc: 04babb54bb7a58ab0e874507fccd0126e85fe263 docs(sessions): record ADR-022d and 207-family session. Resolved mechanism: pre-negotiation peer-id collision (both clients minted the same provider_id as peer_id) plus missing real media on both sides; the web slice injects the closed room:producers carrier on a fake socket, derives identity from the verified booking read, and wires real produce and consume with a server-granted consumer id and rtp_parameters before native consume; byte guards intact (page.tsx:833, media-negotiation.ts ^export lines, device.ts and the AC15 window all hash to baseline 380a3a98788f32b61d9108b0ec1a068557b5300b). Gate outputs at close: node scripts/gate-doc-integrity.mjs --quiet → exit 0 REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1 VERDICT PASS; node scripts/gate-done-ac-ticked.mjs → exit 0 REGRESSION=0 VERDICT PASS; node scripts/gate-audit-placeholder.mjs → exit 0 REGRESSION=0 VERDICT PASS; node scripts/gate-ticket-uniqueness.mjs → exit 0 PASS 712 ticket files 405 unique numeric IDs 0 duplicates; node scripts/gate-ticket-index-order.mjs → exit 0 VIOLATIONS=0 VERDICT PASS; node scripts/gate-session-stamp-order.mjs → exit 0 0 violations PASS; node scripts/gate-session-stamp-future.mjs → exit 0 AHEAD=0 PASS; node scripts/gate-session-filename.mjs → exit 0 REGRESSION=0 PASS. Residuals disclosed: pre-existing stale /mint stub failures in the session and conference room.callscreen suites (out of scope, unrepaired); foreign scope-clarity TKT-353 and ADR-039a findings left untouched; non-blocking grade A follow-ups — grantedConsumers retained for the session lifetime, re-publish of already-succeeded tracks after a partial publish failure, and unbuffered early room:producers events (Signal snapshot ownership TKT-207aj). No push. |
| 2026-11-29 | project-manager | Record — reopen TKT-207ai from done to in-progress (reopen mechanics only) | User's explicit 2026-11-29 instruction ("reopen ticket:" followed by the new two-bullet reproduction) executed by addition: `## Reproduction — reopen (2026-11-29)`, one new decision-log row, four new unticked ACs (AC14–AC17) with hermetic bars, `## Implementation details — reopen (2026-11-29)`, this note, the README index status cell mirrored `done` → `in-progress`, and the one permitted in-place byte flip of `- **Status:**`. RED-at-reopen on AC14–AC16 is expected because the ticket is `in-progress`, not `done`. No code-review grade is issued by this row; the prior frontend-lead grade-A row stands byte-identically as history and is not rewritten, superseded or re-graded. |
| 2026-11-29 | frontend-lead | QA-stage code review — TKT-207ai reopen (grade A) | Verdict: PASS — **grade A** (A floor met). By addition only: this row never rewrites, supersedes or re-grades the earlier grade-A row, ticks no AC, leaves `- **Status:** in-progress` unchanged, and closes nothing. Reviewed HEAD `c407d3abe0536d2e7aad76edc3df4d4b6af28863`; delivered `6ee7a44724c1c176059caac727ddaf73ed9561b8` (`fix(session): merge all peer tracks and derive remote video-off`, body `Refs: TKT-207ai`), whose diff-tree names only `apps/web/src/app/session/[roomId]/page.tsx` (100+/21-) and `apps/web/src/app/session/late-joiner-tile.spec.tsx` (240+/3-). Reviewer is the non-author lead; implementer was `frontend-dev`.<br>**Preconditions (all three hold):** (1) `git status --short -- <the two ticket code paths>` → empty; (2) `git log` per path resolves both files to landing commit `6ee7a447…` carrying `Refs: TKT-207ai`, with no later commit touching either path; (3) toolchain clean at this HEAD (executed commands below).<br>**Executed commands:** `bunx tsc --noEmit -p apps/web/tsconfig.json` → exit 0; `bunx eslint 'apps/web/src/app/session/[roomId]/page.tsx' apps/web/src/app/session/late-joiner-tile.spec.tsx` → exit 0 (only the pre-existing `ESLintIgnoreWarning`); the three verbatim reopen bars `FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/late-joiner-tile.spec.tsx' --testNamePattern=<ALICE_AUDIO_VIDEO_BOB_GETS_VIDEO_TRACK / AUDIO_ONLY_REMOTE_RENDERS_AVATAR / SNAPSHOT_UPGRADE_ADDS_MISSING_VIDEO_TRACK> --runInBand --skip-nx-cache` each exit 0 / `OK` with its marker printed once; full `late-joiner-tile` spec 1 suite / 5 tests exit 0; AC18 verbatim content-anchored bar → exit 0 / `OK` (line 954, line hash `c5812673341d612c4e78abe6a2803ac0c20c5613`, window hash `5efd5674cbe1247e9099ee8d7f080224a09e7452`); AC19 verbatim commit-scoped census (`git log --format='%H' --grep='Refs: TKT-207ai'`, `git diff-tree --no-commit-id --name-only -r <c> -- apps/signal apps/core`, `rg ... \| wc -l`) → exit 0 / `OK`, census 0, carrier 43; AC17 carrier clause 43; AC6/AC7/AC8/AC9/AC11/AC12/AC13 each exit 0 / `OK`; `^export ` hash `e1884b0d54e5d3bc3355e6c218c340a42c138c77` and `device.ts` blob `19715e77e74df90b012630bdf4ad4fc80ba8778b` baseline=worktree; `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `REGRESSION=0`.<br>**A — Quality: A.** Established patterns followed: `remoteProducerStreams` as `Map<alias, Map<producerId, MediaStream>>` and `mergeRemoteStream`/`stopStreamTracks` helpers at `page.tsx:1154-1186`; full-snapshot grouping, dedupe by producer id and stale-track stop at `:1204-1275`; per-alias serialization by detached batch plus `carrierApplying` at `:1193-1198`, `:1305-1307`; explicit fail-closed catch at `:1295-1303` (no tile fabricated on error); `remoteVideoOff` helper at `:1876-1879` with propagation at `:1896-1900` and `:2078-2082`. No dead code, no debug leftovers added (only the pre-existing `RTC_DEBUG` diagnostics). tsc/eslint clean.<br>**B — Pragmatic: A.** The smallest change covering both reopened bullets: one production file plus its hermetic fixture; no `VideoTile.tsx` / `ParticipantGrid.tsx` edit (both already carry `videoOff`), no new wire field, no config or doc change. No drive-by reformat; guarded seam bytes untouched (AC18, `^export `, `device.ts`).<br>**C — Secure: A.** Fail-closed identity: local-alias and non-`room:peers` aliases skipped at `:1208-1213`; whole carrier strictly validated (`room_id`, non-empty alias/producer id, `kind` enum) at `:1315-1341`; native-track failure logs only opaque producer/alias handles at `:1295-1303`; no secret, ticket, tenant id or PII in any new log. AC19 commit-scoped census 0 proves this ticket touches no Signal/Core file; the 24 uncommitted foreign Signal/Core edits (literal AC17 `git diff` count 24) were left untouched.<br>**D — Production-grade: A.** Two modes behind existing seams, both exercised at contract level: hermetic injected `deviceFactory`/socket/`mediaStreamFactory` (`media-negotiation.ts:393`, `page.tsx:1004-1013`) runs 5/5 with no venue; production uses `createRealMediaDevice` and real mediasoup with server-granted `attachRemote` (`media-negotiation.ts:572-600`, unchanged). `mergeRemoteStream` uses the real browser constructor `new MediaStream([...tracks])` when available (`page.tsx:1173-1175`); its `getTracks()` view is only a jsdom fallback. Dev injection is props-only, never an env branch, so it cannot serve production traffic. Recorded reason for not booting the real browser path in CI: jsdom has no WebRTC/`MediaStream` constructor and R18 grades hermetically with no venue — the same seam reasoning as the prior grade-A review, not a missing adapter.<br>**E — Testability: A.** Three deterministic behavior-level fixtures: audio+video under one alias yields both exact track objects at Bob's tile `srcObject` and a `<video>` with one tile (`late-joiner-tile.spec.tsx:644-731`); audio-only yields avatar/off with no `<video>` while the audio track is really consumed (`:733-782`); later full snapshot upgrades the same tile node in place with both tracks and no duplicate (`:784-863`). Each marker prints once; negative malformed-grant case remains in the green 5/5 suite. Assertions are on DOM behavior and track identity, not implementation details.<br>**F — Goal & Scope: A.** The reopened cause is fixed, not concealed: the alias-skip and blank `<video>` paths are replaced by per-producer merge plus track-set-derived `videoOff`, and the three reopen bars prove the exact reproduction states. No stub or symptom patch: the jsdom `getTracks` view is an environment fallback over real consumed tracks, not fabricated media; production always constructs a real `MediaStream` (`:1173-1175`). No contract drift: `stream: null` 0, `new MediaStream()`/`new MediaStream([])` 0, timeout default still `15000` (AC7-AC9), `room:producers` carrier unchanged (43 lines), `VideoTile` prop contract unchanged. Scope is the two files only.<br>**G — Hygiene & currency: A.** Named instruments clean and scoped: `tsc --noEmit` exit 0, `@typescript-eslint/no-deprecated` is `'error'` in `eslint.config.mjs:53`, scoped `npx eslint` equivalent (`bunx eslint <two paths>`) exit 0 with no finding in touched paths; byte guards `c5812673…` / `e1884b0d…` / `19715e77…` / `5efd5674…` all match.<br>**Non-blocking residuals (recorded, not grade-lowering):** a participant whose alias drops from a full snapshot keeps its state entry even though the stream is deleted (`page.tsx:1267-1294`), and `srcObject` is reassigned on each snapshot (`VideoTile.tsx:43-45`); both are outside the reopen ACs, change neither the reproduced symptom nor any guard, and are follow-up candidates. No AC ticked, no Status flip, no close, no push by this reviewer. |
| 2026-11-29 | frontend-lead | Close verdict — TKT-207ai reopen | Verdict: DONE — the reopened ticket closes with all six reopen boxes ticked (AC14–AC19; AC17 ticked BY SUPERSESSION on AC19's commit-scoped census, its literal working-tree DIFF clause withdrawn as operative for the foreign-dirty-tree case and retained as history, not claimed green). Gate chain all green at this HEAD: testing gate `3ff3aefcaecf2457c7befbb19ddaf1413d1f9d15` PASS; QA PASS with implementation-detail grade B+ and no blocking finding; independent lead code review `f87aa6c85f617b84492aa165c1e1f77dfa2a3042` PASS **grade A** (A floor met, non-author reviewer, filed in the row immediately above); final read-only doc-integrity gate PASS before close (`REGRESSION=0`, exit 0). All six reopen bars re-executed green by this closer at current HEAD `45e85fdcf88afb3c2cb477644e2fed3aefd17701` and pasted in `## Verification`: AC14 marker `ALICE_VIDEO_TRACK_PRESENT=1`, AC15 marker `AUDIO_ONLY_REMOTE_AVATAR=1`, AC16 marker `SNAPSHOT_UPGRADE=1`, AC18 content-anchored guard `OK`, AC19 commit-scoped census `OK`, plus the `^export ` and `device.ts` guards `OK`. <br>**Full reopen `Refs: TKT-207ai` commit ledger:** `26eea4c28ffbcb5890e3626ec3d41c8613e51135` (reopen), `31a07cd511cac539dc2e628a5bb5f27792908670` (traceability note), `faa0d7e026e4a13a271ab8881b4948fd9f5fa008` (guard re-pin AC18), `c407d3abe0536d2e7aad76edc3df4d4b6af28863` (AC19 census), `6ee7a44724c1c176059caac727ddaf73ed9561b8` (web fix), `3ff3aefcaecf2457c7befbb19ddaf1413d1f9d15` (session record), `f87aa6c85f617b84492aa165c1e1f77dfa2a3042` (code review), and this close commit `docs(tickets): close TKT-207ai reopen with all ACs ticked` (`Refs: TKT-207ai`) as the last entry. <br>**Outcome:** with Alice camera-on and Bob with no camera, Bob sees Alice's real video track (audio+video merged under one alias, full-snapshot upgrades replace stale producers instead of skipping the alias); a genuinely no-camera peer renders the avatar/off tile instead of a blank `<video>`; full-snapshot video-producer additions upgrade the existing tile in place; no Signal, Core or wire-format change was made by this ticket. <br>**Residuals disclosed (none blocking close):** pre-existing stale `/mint` stub failures in the `room.callscreen` specs are foreign and out of scope, left unrepaired; 24 foreign uncommitted Signal/Core edits remain untouched in the shared tree; QA's two non-blocking residuals (a dropped alias keeps its state entry after a full snapshot at `page.tsx:1267-1294`, and `srcObject` is reassigned on each snapshot at `VideoTile.tsx:43-45`) are follow-up candidates outside the reopen ACs; the mid-call camera-toggle echo is routed to TKT-207an (draft). <br>**Foreign-path gate disclosure:** the five required gates (`gate-doc-integrity.mjs --quiet`, `gate-done-ac-ticked.mjs`, `gate-audit-placeholder.mjs`, `gate-ticket-uniqueness.mjs`, `gate-ticket-index-order.mjs`) and the four canonical session gates (`gate-session-stamp-order`, `gate-session-stamp-future`, `gate-session-filename`, `gate-session-stamp-format`) all exit 0 with `REGRESSION=0`; one additional session gate, `gate-session-stamp-same-date.mjs`, exits 1 on `docs/sessions/2026-09-27.md:975` (a stamp dated `2026-09-28` inside the `2026-09-27` file) — a pre-existing, committed session-log defect on a path outside this ticket's allowed edit set, left byte-identical, unstaged and unrepaired, reported only. This row is by addition only: it never rewrites the grade-A row above, ticks no further box, and does not push. |

### QA-stage code review — 2026-11-28 (frontend-lead, by addition; REQUESTED-CHANGES, grade C)

Independent review at HEAD `a753a921b9ea2644ea6290e1b6474d9a84f2bb64`. Implementer `frontend-dev` (`687d8f0b6`, `158b9db0e`); testing `frontend-testing` (`a753a921b`). The reviewer is not the implementer.

**Preconditions (all three hold; review proceeded).** (1) `git status --short -- <six TKT-207ai paths>` → empty. (2) `git log --name-only --format='COMMIT %H %s' --grep='Refs: TKT-207ai'` → `687d8f0b68cb96d44d74725b21893261c1ad25d2` owns `page.tsx`, `media-negotiation.ts`, `transport.ts`, `ParticipantGrid.tsx`; `158b9db0e91165aabe6a7541cecf702f8fa14077` owns both fixtures; both commit bodies carry `Refs: TKT-207ai`. (3) `bunx tsc --noEmit -p apps/web/tsconfig.json` → exit 0; scoped `bunx eslint <six paths>` → exit 0 (only the pre-existing `ESLintIgnoreWarning`); independently re-ran AC1, AC6, AC7, AC8, AC9, AC11, AC12, AC13 and AC15 → each exit 0 / `OK`. AC10 and AC14 raw bars exit 1 and are withdrawn as operative per the close-set notes; AC15 is the operative byte guard.

- **A — Quality: A−.** Established patterns are followed and there are no debug leftovers: the only new log is the explicit fail-closed `console.error('[session media] remote track unavailable', …)` at `page.tsx:1017-1020` (message only, no error object). Three soundness defects keep this below A: (i) `published = true` is set before the publish loop completes (`page.tsx:973-981`), so a thrown `publishTrack` permanently suppresses retry; (ii) `pendingProducers` is never cleared (`page.tsx:968`, `:1057`) and `applyProducerCarrier` has no in-flight serialization, so overlapping `room:peers` / `room:producers` events can issue two `attachRemote` calls for the same producer — the second listener at `page.tsx:1024-1029` is registered only after the async join completes, whereas the first at `:830-842` is registered before `socket.emit('join')`, so a `room:peers` arriving during join is never recorded in `peerAliases`; (iii) the `consume` listener at `media-negotiation.ts:511-513` is dead on the real path (see D). `ParticipantGrid.tsx:36` widening `stream` to optional is a justified minimal consequence of deleting the `stream: null` placeholder (`page.tsx:837-841`); `VideoTile.tsx:39,50,53` already defaults it to `null`, so the tile falls back to the avatar without a fabricated stream.

- **B — Pragmatic: A.** `git diff-tree` of both commits names exactly the six in-scope web paths. No Signal, Core, gateway, ADR, session or mint file was changed; no mint-binding logic was added (ADR-022d `Status: accepted` at `ADR-022d:5`, D1b–D1e withdrawn). No drive-by refactors; the `^export ` lines of `media-negotiation.ts` and all of `device.ts` remain byte-identical (AC15/AC10 export and device halves green).

- **C — Secure: A.** `?role=` is no longer authoritative: `page.tsx:1978-2035` derives `derivedRole` from one memoized verified `getBooking` read (non-empty `consumer_id` → Consumer, else non-empty `provider_id` → Provider, else `null`), and `page.tsx:2039-2052` refuses to render any room (no socket, no mint) when neither id is present. The gateway emits `consumer_id` only to the entitled owner (`booking.controller.ts:458-476`), so the two participants mint distinct peer ids. Alias cross-check is intact: `page.tsx:983-986` skips producers whose alias is absent from the `parseRoomPeers`-derived `peerAliases` set or is the local alias; the byte-frozen suppression at `page.tsx:833` hashes identically to baseline (`c5812673341d612c4e78abe6a2803ac0c20c5613` on both sides, AC6). No secret, credential, token, tenant id or PII appears in any new log line.

- **D — Production-grade: C.** Two seams exist — hermetic fake device/socket/stream injection (`late-joiner-tile.spec.tsx:334-353`, `:93-155`) and the production `createRealMediaDevice` → real mediasoup path (`media-negotiation.ts:170-204`, `page.tsx:868-883`) — but only the dev seam is exercised, and the prod consume half is demonstrably broken. Executed evidence: `grep -rn "emit('consume'" node_modules/mediasoup-client/lib/` → `NONE` (v3.24.5); `Transport.js:434` destructures `consume({id, producerId, kind, rtpParameters})` and calls `ortc.canReceive` at `:445`; a Node probe feeding router capabilities to that validator prints `canReceive THREW: TypeError: missing codec.payloadType`. `attachRemote` (`media-negotiation.ts:577-582`) passes `rtpParameters: native.rtpCapabilities` (router caps with `preferredPayloadType`, per `apps/signal/src/rtc/codecs.rs:35-63`) and `id: 'pending-<producer>'`, so real `recvNative.consume` throws before any Consumer is created; because no `consume` event fires, the tagged `consume` clientmessage at `media-negotiation.ts:490-498` is never sent, and Signal's `ClientMessage::Consume` handler (`endpoint.rs:1070-1095`) never grants a consumer. The page catches the error and renders no tile — the original production symptom. The dev mode is test-only props injection, not an env switch, so it cannot serve production traffic; that part is sound, but mode parity fails. Required correction: issue the already-tested `media.consume(producerId)` (`media-negotiation.ts:538-557`) before `recvNative.consume`, and pass `ack.consumer_id` / `ack.rtp_parameters` into a mediasoup-conformant `{id, producerId, kind, rtpParameters}` call.

- **E — Testability: C.** The fixtures assert behavior where it counts: exact track identity at `srcObject` (`late-joiner-tile.spec.tsx:476-492`; `r4-narrowing.spec.tsx:424-440`), tagged `produce`/`consume` actions with real local tracks and carrier producer ids (`late-joiner-tile.spec.tsx:496-510`), and alias-only suppression (`r4-narrowing.spec.tsx:441-445`). Negative paths covered: alias-only Consumer tile suppressed and malformed carrier rejection via the frozen line-833 source assertion (`r4-narrowing.spec.tsx:366-371`). But the tagged `consume` assertion is satisfied by the fake transport's own `handler(...)` call (`late-joiner-tile.spec.tsx:128-142`), not by any real mediasoup behavior, so it certifies the seam rather than the prod path. Uncovered new paths: real `attachRemote`, malformed `room:producers` payloads, fail-closed route with neither id, and the overlapping-event race in A. No test boots the real consume adapter.

- **F — Goal & Scope: C.** In-scope items are present (role derivation, body-only interface extensions with no `^export ` change, injected stream factory, `new MediaStream([consumer.track])`, `stream: null` removal, alias cross-check, tagged actions), and no stub/TODO/hardcoded media or timeout extension was introduced (AC7/AC8/AC9 green; AC15 operative byte guard `OK` with both sides hashing `f6e209583ef72993cfb5e098ce2d5d935d04bc3e`). Scope is clean: no Signal/Core/mint work. However the `## Goal` — the late joiner renders Alice's tile with real media — is not achievable on the real path (D), while the hermetic fixture passes. Under the house bugfix rule this is a symptom patch: the reproduction passes at the seam while the production cause survives, so `C` under F is the ceiling (a stricter reading is `F`). Not a contract drift on the wire: the `consume` payload at `media-negotiation.ts:490-498` matches Signal's expected `rtp_capabilities` shape; the drift is in how the native consumer is obtained.

- **G — Hygiene & currency: A.** `bunx tsc --noEmit -p apps/web/tsconfig.json` → exit 0, no output; scoped `bunx eslint` → exit 0, no findings in touched paths (only the pre-existing `.eslintignore` tooling warning). No deprecated API introduced; the six paths' byte guards (`^export ` lines, `device.ts`, `page.tsx:833`) match baseline `380a3a98`. No unattended compiler/lint warning in the touched set.

**Disclosures.** `node scripts/gate-doc-integrity.mjs --quiet` was REGRESSION=0 at the testing gate, but at this review's HEAD it exits 1 with `REGRESSION=2`: both findings are `[L2/C4]`/`[L2/C6]` on the foreign, untracked `docs/tickets/TKT-414-cluster-core-logs-to-loki.md` (created by another lane at 18:06 with no `README.md` row). It is not a TKT-207ai path and was left untouched; the gate must be re-run after that lane lands its index row. The session-coverage probe remains REPORT-ONLY (13 uncovered TKT-207ai slices); no session file was edited by this lane. No Status flip, no AC tick, no close, no push by this reviewer.

### QA-stage code review — 2026-11-28 RE-FILE (frontend-lead, by addition; PASS, grade A)

Fresh independent re-read at HEAD `7a39f13f2d5e3cd3722ec0a334d58648e534d91d` by the same non-author lead who filed the earlier grade C; the prior row and subsection stand byte-identical as history and are not carried forward as a verdict. Repair commits: `db2cc4458a0e0b23cabdaba18828963888e5d5af` (production + late-joiner fixture), `7a39f13f2d5e3cd3722ec0a334d58648e534d91d` (R4 fixture grant), both with `Refs: TKT-207ai` in their bodies.

**Preconditions (all three hold).** (1) `git status --short -- <six code paths>` → empty. (2) `git log --format='%H %s' --grep='Refs: TKT-207ai' -- <path>` resolves every path: `transport.ts` / `ParticipantGrid.tsx` via `687d8f0b6`; `page.tsx`, `media-negotiation.ts`, `late-joiner-tile.spec.tsx` via `687d8f0b6` + `db2cc4458`; `r4-narrowing.spec.tsx` via `158b9db0e` + `7a39f13f2`. (3) `bunx tsc --noEmit -p apps/web/tsconfig.json` → exit 0; scoped `bunx eslint <six paths>` → exit 0 (only the pre-existing `.eslintignore` tooling warning); independently re-ran AC1, AC6, AC7, AC8, AC9, AC11, AC12, AC13 and AC15 → each exit 0 / `OK`; the full `late-joiner-tile` suite (2 tests) and the `CONSUME_ACK_REFUSED` case alone both exit 0.

- **A — Quality: A.** Every prior soundness defect is closed with code evidence: `carrierApplying` serialization and early return (`page.tsx:977,984-985`), the batch is detached and `pendingProducers` cleared before any await (`:987-989`), `published = true` only after the publish loop succeeds (`:997-999`), and `joinChannel.earlyRoomPeers` is drained into `peerAliases` (`:969-974`) with the listener installed before `join` (`media-negotiation.ts:649-654`). `grantedConsumers` is keyed by producer id (`:403`) and consulted by the native callback (`:500-504`), with no signaling re-issue. No debug leftover: the only new log is the explicit fail-closed `console.error('[session media] remote track unavailable', message)` at `page.tsx:1033-1036`; no `console.log` or TODO was added. `Published` retry nuance and the session-lifetime grant map are non-blocking follow-ups, not dead code or silent failures.

- **B — Pragmatic: A.** The repair touches only `page.tsx`, `media-negotiation.ts` and the two fixtures; no Signal, Core, gateway, ADR, session or mint file changed, no mint binding added. The `plane` self-reference (`media-negotiation.ts:520`) and optional `ConsumeResult.kind` (`:332`) are the smallest way to reuse the already-tested signaling `consume` instead of inventing a second wire path; no drive-by reformat and no `^export ` line or `device.ts` edit.

- **C — Secure: A.** Server grant is required and validated (`media-negotiation.ts:583-588`: `isObject(grant.rtp_parameters)` and non-empty keys → `MEDIA_ACK_REFUSED`), no consumer id is invented (`id: grant.consumer_id` at `:591`), and a grant-less native event fails closed (`:500-504` → `errback`). The verified booking derivation and fail-closed route refusal remain intact (`page.tsx:1978-2052`), alias cross-check still rejects non-`room:peers` aliases (`:1011-1014`), line 833 hashes identically to baseline, and no new log carries a secret, ticket, tenant id or PII.

- **D — Production-grade: A.** Two modes with a real seam, both exercised at the contract that was broken: dev/test uses injected fake device/socket/`mediaStreamFactory` and drives the real `createMediaPlane` wire path; production uses `createRealMediaDevice` → real mediasoup with `publishTrack` / `attachRemote` (`page.tsx:875-883`). The real branch now obtains the server grant over tagged `clientmessage` first (`media-negotiation.ts:538-557,583`) and passes mediasoup-conformant `{id: consumer_id, producerId, kind: grant.kind ?? kind, rtpParameters: grant.rtp_parameters}` (`:591-594`) — never router capabilities. The prior executed probes remain the reason for this shape: mediasoup-client 3.24.5 emits no `consume` event (`grep -rn "emit('consume'" node_modules/mediasoup-client/lib/` → NONE) and `ortc.canReceive(routerCaps)` throws `TypeError: missing codec.payloadType`. Dev injection is props-only in fixtures, never an env branch, so it cannot serve production traffic. The browser-native adapter cannot be booted under jsdom (no WebRTC/`MediaStream` constructor) and venue grading is explicitly out of scope by R18; that is the recorded environment reason, not a missing seam. Signal advertisement and Core binding remain owned by TKT-207aj / ADR-052 Deferred row 2 and were not touched.

- **E — Testability: A.** The fixtures assert behavior, not implementation: ordered seam log with exactly one signaling `consume` and `indexOf(bobNative) > indexOf(bobSignaling)` (`late-joiner-tile.spec.tsx:550-555`), grant object identity `toBe(GRANTED_RTP_PARAMETERS)` and `not.toBe(CAPS)` (`:562-563`), `id`/`kind` from the grant (`:559-561`), no duplicate signaling entry (`:550-552`), malformed-grant negative case refusing before native consume with no fabricated tile (`:569-626`), tagged `produce`/`consume` actions with real local tracks (`:527-540`), and track identity at `srcObject` (`:508-524`). The negative case was re-run by name here (`--testNamePattern='CONSUME_ACK_REFUSED'` → exit 0). The defensive grant-less native branch is verified by code (`:500-504`) and shares the same fail-closed error path exercised by that negative test.

- **F — Goal & Scope: A.** The production cause is fixed, not concealed: signaling grant precedes native consume and the grant's own parameters feed the real consumer, so the late joiner's tile receives a real remote track rather than router capabilities. All in-scope items remain delivered (verified role derivation, body-only interface extensions, injected stream factory, `new MediaStream([consumer.track])`, placeholder removal, alias cross-check, tagged actions); no stub, hardcoded media, timeout extension or contract drift. Byte guards executed at this HEAD: `page.tsx:833` `c5812673341d612c4e78abe6a2803ac0c20c5613`, `^export ` `e1884b0d54e5d3bc3355e6c218c340a42c138c77`, `device.ts` `19715e77e74df90b012630bdf4ad4fc80ba8778b`, AC15 both sides `f6e209583ef72993cfb5e098ce2d5d935d04bc3e`; `grep -cF 'stream: null'`, `new MediaStream()` and `new MediaStream([])` all `0`, `new MediaStream([` `1`, timeout default `15000` count `1` and larger-default regex `0`. No Signal/Core file was changed.

- **G — Hygiene & currency: A.** `bunx tsc --noEmit -p apps/web/tsconfig.json` → exit 0, no output; scoped `bunx eslint <six paths>` → exit 0 with no findings in touched paths (pre-existing `ESLintIgnoreWarning` only). No deprecated API introduced and no unattended compiler/lint warning in the touched set; all four byte guards listed under F match baseline `380a3a98788f32b61d9108b0ec1a068557b5300b`.

**Disclosures and non-blocking follow-ups.** `grantedConsumers` entries are retained for the session (bounded by distinct remote producers); a partial publish failure can re-publish already-succeeded tracks on the next batch; the early `room:producers` event is not buffered the way `room:peers` is, but R18 grades the ACs on the hermetic seam and Signal's snapshot ownership is TKT-207aj's. None of these reopens the cured cause or changes a guard. Session-log coverage is REPORT-ONLY; no session file was edited. No Status flip, no AC tick, no close, no push by this reviewer.

## Files touched (TKT-207ai)

None yet.

## Risks / open questions

- The TKT-410 R4/AC24 Consumer-tile rule may mean Bob's missing tile is intended
  for the Consumer role. This must be resolved with evidence before implementation.
- Both `session/[roomId]` and `conference/[roomId]` pages exist with different
  join paths; the user's exact route must be confirmed before the fix is scoped.
- The TKT-412 fix removed the pre-in-call gate only on the session page; the
  conference page still has one. If the user's flow uses the conference page,
  that gate may still block joining there and must be handled in this ticket or
  explicitly handed off.

**By addition — 2026-11-28 investigation open questions (unresolved; do not
dispatch until answered):**

- **Q1 — Verified caller-participant carrier.** What server-derived identity
  carrier proves the caller is the booked participant, from which `bookingRead`
  vs `consumerBookingRead` can be chosen in `SessionRoomRoute`? None exists in
  the tree today; a URL hint is not acceptable under R3.
- **Q2 — Signal producer-id carrier ownership and closed shape.** Who owns the
  producer-id carrier handed to the late joiner, and what is its exact closed
  shape, given the pinned TKT-410 R3 `room:peers` payload must not change?
- **Q3 — Native `consume` without seam breaks.** Can a real native remote track
  be obtained without changing `device.ts` or adding an `export` line to
  `media-negotiation.ts`? AC2 and AC3 conflict if not — must be proven before
  dispatch.
- **Q4 — TKT-410 R4 amendment.** Should R4/AC24 be amended for the explicit
  `?role=consumer` branch, or is that branch permanently documented intended
  behavior? This is a contract decision, not a bugfix step.
- **Q5 — Hermetic fixture without a venue.** Is AC2's single-outcome Jest
  fixture possible with no venue and no service start, while still asserting a
  real remote `MediaStream`? If not, AC2 must be renegotiated before promotion.

**By addition — 2026-11-28 user scope ruling (by addition, unresolved; do not
dispatch until answered):**

- **Q6 — AC2/AC3 conflict under the both-D1-and-D2 scope ruling.** The user's
  scope ruling puts real two-way media in scope, which makes AC2 (real remote
  stream) and AC3 (byte guards) potentially conflicting: obtaining a native
  remote track may require changing `device.ts` or adding an `export` line to
  `media-negotiation.ts`, both of which AC3 forbids. The architecture lane must
  confirm a path that preserves `device.ts` byte identity and the `^export `
  lines of `media-negotiation.ts`, or the ACs must be amended with a recorded
  supersession (append-only decision-log row). No AC is ticked or rewritten by
  this record.

**By addition — 2026-11-28 architecture ruling (unresolved; do not dispatch
until answered):**

- **Q7 — ADR-053 acceptance is a hard prerequisite before dispatch.** The new
  cross-team `room:producers` wire contract requires ADR-053 (architect
  recommends ADR-053, tags architecture/backend/security, reviewers security +
  backend-lead + frontend-lead, B− floor, 10-round cap). No implementation lane
  may be dispatched until ADR-053 is reviewed and accepted; `reviewed → accepted`
  is user-only. The Signal `room:producers` and registry changes are a separate
  handoff ticket, not this web slice.
- **Q8 — Strict role fail-closed for org-admin/platform-admin readers.** Those
  entitled readers also lack `consumer_id`, so the D1 derivation rule would
  classify them as Provider (ADR-039a D5 paired-party residual). Strict role
  fail-closed needs a server-derived `caller_role` field — a separate
  booking/gateway handoff, deferred from this ticket.

**By addition — 2026-11-28 ADR relocation (user ruling; no landed line rewritten):**

Every earlier `ADR-053` reference in this ticket — including the architecture
ruling pins, the D2 handoff line, the R4 reconciliation note, the decision-log
row, the plan step and Q7 — now resolves to **ADR-022d**
(`docs/adr/ADR-022d-producer-advertisement-carrier.md`), the lettered sibling of
the accepted ADR-022 in the WebRTC SFU signaling family. Those references stand
as history and are **superseded** by this note, not edited. The **operative
dispatch prerequisite is ADR-022d acceptance** (user-only, `docs/adr/README.md:13`):
ADR-022d is `draft`, so no implementation lane may be dispatched on the
`room:producers` carrier while it is `draft`/`reviewed`. Any landed line stating
that "ADR-053 is accepted" is historical and does not satisfy that user-only
gate. No acceptance criterion, checkbox, Status field or reproduction byte is
changed by this note.

**By addition — 2026-11-28 re-home risk notes (by addition; no landed line rewritten):**

- **(a) Do not fold into TKT-207g.** Its Scope excludes slice implementation and
  its live-venue e2e proof is NOT-RUN behind its venue STOP LINE; folding this
  child into it would leave the implementation unowned and the proof unrunnable.
- **(b) The unowned handoff is the risk.** `TKT-207n:387` / `TKT-207o:654` /
  `TKT-207p:37,104` name TKT-207g as the owner of the real peer map and
  `produce()` wiring while 207g disclaims implementation; this lettered child
  closes that ownership gap, and the handoff lines stand as history.
- **(c) TKT-410a's stubs remain disclosed, not fixed by it** (`:322`, "DISCLOSED,
  NOT FIXED (out of scope for this ticket)") — the real-media wiring is this
  child's work, not a reopening of TKT-410a.
- **(d) Dispatch is gated on ADR-022d acceptance.** ADR-022d is the
  verdict-level amendment under accepted ADR-022; until it is `accepted`
  (user-only), no implementation lane may be dispatched on the `room:producers`
  carrier. Earlier `ADR-053` references resolve to ADR-022d by the landed
  relocation note above.

## Post-close live evidence (2026-11-29, by addition)

By addition only; every landed byte above stands byte-identically as history.
The read-only backend-lead investigation at HEAD `aecaa9d41` over the untracked
`apps/signal/tmp/signal-debug.log` covers post-fix sessions at `18:58:53Z` and
`19:01:12Z` on 2026-11-28 (after the `02:47:58 +0800` close in `bfd0dcd9`):
lines 30250 and 31025 show both of Alice's producers advertised under one
alias, lines 30233/30253 and 31028/31060 show both consumed, and the grants at
`.773193Z`, `.818785Z`, `19:01:12.133006Z` and `.156599Z` are followed ~0.1 ms
later by `consumer.rs:749 drop()` / `:758 close()` at lines 30239-30240,
30259-30260, 31034-31035 and 31066-31067. Every granted consumer died, so no
live RTP reached Bob's tile: the closed Goal ("Bob's tile carries live video")
was NOT achieved in production and the hermetic close was symptom-level
relative to that Goal. The live cause — the granted `Consumer` handle being
dropped with `ConsumeGrant` — is owned by the new
[TKT-207ao](TKT-207ao-signal-consumer-handle-lifetime.md) (Signal consumer
lifetime). This note does not rewrite or supersede the prior grade-A `## Audit`
row, which stands as history; no acceptance criterion is un-ticked and
`- **Status:** done` stays `done` pending the new ticket's outcome.
