<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-022f — Mid-call producer removal — camera state rides carrier presence/absence and one closed `close_producer` action

- **Status:** draft
- **Tags:** architecture, backend, security
- **Date:** 2026-11-29
- **Amends (by reference; body untouched):** [ADR-022d-producer-advertisement-carrier](./ADR-022d-producer-advertisement-carrier.md) — this lettered sibling changes the *producer lifecycle* behind the already-user-ratified closed `room:producers` carrier. ADR-022d's D3/D4/D6 bytes are consumed unchanged; its D5 clause "through the pinned tagged `clientmessage` action" (whose closed four-action set is `apps/signal/src/rtc/signaling/endpoint.rs:240-265`) is superseded **only at the point where a client may request removal**, by D2 below. ADR-022d is cited, never rewritten; `docs/adr/README.md:3` routes verdict-level amendments of a ratified ADR to lettered siblings.
- **Parent (byte-frozen; one pointer line added):** [ADR-022-webrtc-sfu-signaling.md](./ADR-022-webrtc-sfu-signaling.md) — the sixth sibling of ADR-022 (`a`–`e` are taken, `TKT-207an:74`); the parent text is untouched except for a single pointer line naming this file.
- **Linked ticket:** `docs/tickets/TKT-207an-midcall-camera-toggle-echo.md` — this ADR must reach the user's final status before that ticket's implementation is dispatched (`TKT-207an:26,90`; `docs/adr/README.md:13`).
- **Author:** architect · **Reviewers:** `security`, `backend-lead` — named in Audience; the author is never the sole reviewer (`docs/adr/README.md:9`). `security` owns wire exposure, owner/tenant authorization and no-PII-in-logs; `backend-lead` owns the Signal wire variant, dispatch reach, registry lookup and removal-emit semantics.
- **Read-state note:** every tree-state claim below is **cited from the record** — the verified evidence table at `TKT-207an:32-47`, the decision log at `TKT-207an:104-106`, and the ratified ADR-022d — not re-derived at this cut.

## Purpose

Both participants are in a 1-1 call; toggling the camera off on either side currently changes only the local tile, so every remote tile shows a blank/black `<video>` instead of the avatar (`TKT-207an:17`, `:36`). The cause is structural: `track.enabled` is a local bit and RTP carries no camera-off flag, so a remote consumer's track stays enabled with no frames (`TKT-207an:38`). This ADR decides the three contract points that must be fixed **before any code lands** (`TKT-207an:74`): (1) how camera state crosses the wire, (2) the exact new client action that requests removal, and (3) what the removal emit and its authorization look like. It is needed now because the change widens a deliberately closed tagged `ClientMessage` enum — a wire-format change gated behind an ADR amendment (`TKT-207an:26,45,106`).

## Audience

- **architect:** authors this ADR and owns the contract boundary between the web media plane and Signal; never a reviewer of this ADR.
- **security:** owns the exposure ruling — no new boolean on the wire, no server-side mute truth, no peer/tenant/credential in the new action, no producer id or peer id in any log line, and fail-closed owner/tenant/room authorization with refusal emitting nothing.
- **backend-lead:** owns Signal buildability — the one new `ClientMessage` variant under the existing serde tag, its dispatch reach, the by-id owner-scoped lookup, and the full-snapshot emit through the existing `ProducerDiscoveryPort`.
- **frontend-lead:** owns web consumption of the drop/re-add half and the retained native producer handle; the `room:producers` listener and tile merge are consumed byte-identically (`TKT-207an:69`; ADR-022d D5).
- **project-manager:** owns the TKT-207an index and lifecycle; this ADR edits neither tickets nor any ticket index.
- **user:** alone decides the final status (`docs/adr/README.md:13`); no agent sets it and no implementation is dispatched by this document.

## Context

1. **The user requirement and the rejected wire field.** The ruling is that camera toggles echo to remote tiles (`TKT-207an:30`); the Goal fixes that state travels "only as the presence or absence of a real video producer in the closed `room:producers` snapshot — never as a new boolean on the wire and never as fabricated media" (`TKT-207an:17`). TKT-207am already rejected "Extend `room:producers` with a mute field (rejected: new wire field, breaks the closed TKT-207aj payload and ADR-022d)" and "claim server-side mute truth (rejected: no such authoritative state exists here)" (`TKT-207am:112`, cited at `TKT-207an:21,104`).
2. **A local bit cannot cross the wire.** A remote consumer's track remains `enabled === true` with no frames, so it renders a blank `<video>` rather than an avatar; no client-only state flip changes another participant's tile (`TKT-207an:38,104`). The local `track.enabled` behavior is landed and stays green (`TKT-207an:36`, `:105`).
3. **The client contract is closed at four variants and has no removal action.** `ClientMessage` at `apps/signal/src/rtc/signaling/endpoint.rs:240-265` is serde-tagged `action`/`snake_case` with only `ConnectProducerTransport`, `ConnectConsumerTransport`, `Produce`, `Consume`; an unknown action fails deserialization, and dispatch is `handle_client_message_for_peer` at `:1087-1098` (`TKT-207an:40`). Replies are the closed `ServerMessage` set at `:312-353` (`Ack` at `:350`, `Error` at `:352`) (`TKT-207an:40`).
4. **Removal primitives exist but are unreachable from a client message.** `release_handle`, `forget` and `forget_by_owner` are at `apps/signal/src/rtc/authorize.rs:359,368,375`; the emit path `emit_producer_removal` → `on_removal_if_any` is at `endpoint.rs:1393-1422` and `producer_discovery.rs:195-206`, but today it is driven only by leave/disconnect peer disposal (`endpoint.rs:876,942`) (`TKT-207an:41`). No mid-call per-producer removal emit exists.
5. **The carrier and its two modes are already landed.** `ROOM_PRODUCERS_EVENT`, `ProducerDescriptor` and `RoomProducers` are at `producer_discovery.rs:36-59`; sort/dedup by `(alias, producer_id)` at `:110-116`; the in-memory fake with `emissions()`/`last_payload()` at `:227-263`; and `fake_port_boot` refusing production at `:91-99` (`TKT-207an:42`). ADR-022d D3 pins the exact payload and bans tenant id, sub, peer id, ticket, credential, SDP/ICE and rtp parameters; D4 pins full-snapshot replacement, sort/dedup and no emit on an empty set; D8 pins the two-mode port and the no-ids-in-logs rule.
6. **The web consumer already treats snapshots as authoritative add/drop.** `page.tsx:1154-1156,1188-1210,1315-1356` and the existing in-place add case prove that a later full snapshot can add or drop tracks without tile-merge changes (`TKT-207an:43`). What is missing is the web producer handle: `NativeTrackHandle` is only `{id, kind?, track?}`, `MediaTransportLike` has no `closeProducer`, `RtcTransport.close()` closes the whole transport, and `publishTrack` discards the handle (`TKT-207an:39`).
7. **This is a gated wire change.** Widening the closed tagged enum is a wire-format change; the amendment is authored by `architect`, reviewed to dual verdicts by `security` and `backend-lead`, then the user alone sets the final status before dispatch (`TKT-207an:26,45,74,106`; `docs/adr/README.md:9-13`).
8. **Mid-call churn requires idempotent, scoped removal.** Close/republish races with leave, reconnect and concurrent snapshots; the existing full-snapshot replacement is the only reconciliation mechanism, and a second removal of the same id must be a refusal with no emit (`TKT-207an:84,159`).

## Decision

**D1 — Camera state is carrier presence/absence only; no boolean, no server mute truth, no fabricated media.** The off state of a remote tile is the **absence of a video descriptor for that alias** in a `room:producers` snapshot; the on state is the arrival of a **real** video descriptor in a later full snapshot. No `camera_off`, `video_off`, `muted` or equivalent state field is added to any client or server message, and the closed payload stays exactly `{ room_id, producers: [{ alias, producer_id, kind }] }`, sorted and deduplicated by `(alias, producer_id)` (`TKT-207an:21`; ADR-022d D3/D4/D6). There is no server-side mute truth to publish (`TKT-207am:112`), and no fabricated track, `stream: null` placeholder or synthetic frame may stand in for the peer (`TKT-207an:23,104-105`; ADR-022d D5). The local `track.enabled` bit remains a local responsiveness concern and is not a carrier (`TKT-207an:36,105`).

**D2 — Exactly one new closed client action: `close_producer`.** Signal's `ClientMessage` gains **one** variant:

```rust
CloseProducer { producer_id: ProducerId },
```

under the **existing** `#[serde(tag = "action", rename_all = "snake_case")]` at `endpoint.rs:240-265` (`TKT-207an:75-77`). Its wire JSON is **exactly**:

```json
{"action":"close_producer","producer_id":"<opaque id>"}
```

with no `kind`, `alias`, `peer_id`, `tenant_id`, credential or any other field; an absent or unparseable `producer_id` fails deserialization before dispatch (`TKT-207an:77`). No alias-based or kind-based variant is added, and no new `ServerMessage` variant or field is introduced (`TKT-207an:22`; ADR-022d D6). This is the sole point where ADR-022d D5's four-action clause is superseded; every other byte of D5, and the whole of D3/D4/D6, stand.

**D3 — Fail-closed, owner/tenant/room-scoped removal; refusal emits nothing.** One dispatch arm is added beside `Produce`/`Consume` in `handle_client_message_for_peer` (`endpoint.rs:1087-1098`, `TKT-207an:40,78`). It refuses, with no emit and an unchanged registry, when: the validated socket peer id is absent (direct media-plane callers have no identity); the `producer_id` has no record in `state.producers`; or the record's `(tenant_id, room_id, owner_peer_id)` does not match the caller's validated tenant/room and `owner_peer_id.as_deref() == Some(peer_id)` exactly (`TKT-207an:22,78,84`). On success it calls `release_handle(&id)` (best-effort: `false` means no live worker handle was retained, not a refusal), then `forget(&id)` (must return `true` or the call is a refusal), then emits through the async path exactly as the leave/disconnect callers do (`TKT-207an:78`; `authorize.rs:359,368`, `endpoint.rs:876,942` at `TKT-207an:41`). A second removal of an already-removed id is a refusal with no emit (`TKT-207an:84,159`).

**D4 — Removal emit is a full snapshot with no empty emit (ADR-022d D4 reused).** The emit calls `on_removal_if_any` with the tenant-scoped room name from `room_name(tenant_id, room_id)` (`producer_discovery.rs:156`, cited at `TKT-207an:78`), and the snapshot is built by the **existing** `build_producer_snapshot` and sorted/deduplicated by `sort_dedup_entries` (`TKT-207an:42,78`; ADR-022d D4). Every other descriptor is byte-identical; only the removed video descriptor is absent. There are **no delta events, no partial snapshots and no emit when the snapshot is empty**; clients treat each emitted snapshot as authoritative replacement state (ADR-022d D4). No `build_producer_snapshot` or payload field is edited by this amendment (`TKT-207an:68`).

**D5 — Reply shape and log discipline.** Success replies with the existing `ServerMessage::Ack`; refusal replies with the existing `ServerMessage::Error { error }` (`endpoint.rs:350,352`, cited at `TKT-207an:40`). The error text is a **class name only** — `producer-removal-refused` — never an id, peer, tenant, room, credential or payload (`TKT-207an:22,77`; ADR-022d D8's no-ids-in-logs rule). No log line on either path carries the producer id (`TKT-207an:22,41`).

**D6 — Exposure statement.** The only new wire surface is the **client→server** action of D2; the server→client surface is unchanged (`room:producers` bytes stay as ADR-022d D3, `room:peers` and the Join ack stay byte-frozen as D6). `producer_id` is an opaque Signal-side identifier that the client may only echo from a snapshot it was authorized to receive; ownership is checked server-side against the registry triple, so a cross-tenant, cross-room or non-owner id cannot remove another peer's producer. Absence of identity, a record, a match or a successful `forget` is refusal, not a fallback (`TKT-207an:22,78`; ADR-022d D9).

## Alternatives rejected

- **Add a `camera_off` / `video_off` / `muted` boolean to `room:producers` or any message** — rejected: it breaks the closed payload and ADR-022d D3/D6, and TKT-207am already rejected the mute field as a new wire field (`TKT-207am:112`, `TKT-207an:21,104`).
- **Publish server-side mute truth** — rejected: no authoritative mute state exists in Signal; claiming one would be fabricated server state (`TKT-207am:112`, `TKT-207an:104`).
- **Flip only the local `track.enabled` bit and declare echo done** — rejected: the bit cannot cross the wire and is exactly the reported defect (`TKT-207an:38,105`).
- **Call `RtcTransport.close()` to stop video** — rejected: it closes the whole transport, killing audio and every other producer on it; web has no per-producer close today (`TKT-207an:39,23`).
- **Fabricate a track, use `stream: null` or synthesize a placeholder frame** — rejected: fabricated media and a blank tile; fails R1/R3 and ADR-022d D5 (`TKT-207an:23,105`).
- **Emit a delta/partial snapshot, or emit on an empty snapshot** — rejected: ADR-022d D4 pins authoritative full-snapshot replacement and the empty-set rule; a delta would leave stale tiles and an empty emit would clear a live room (`TKT-207an:42,68`).
- **Add a new `ServerMessage` variant or a new field to `Ack`/`Error`** — rejected: the reply set is closed at `endpoint.rs:312-353`; reuse of `Ack`/`Error` is pinned (`TKT-207an:22,40`; ADR-022d D6).
- **Edit ADR-022d or ADR-022 bodies in place** — rejected: both are byte-frozen at their final status; verdict-level amendments go to lettered siblings by reference only (`docs/adr/README.md:3`; `TKT-207an:106`).

## Consequences

**What becomes true.** A camera-off toggle emits one closed action that removes a real producer in Signal and causes exactly one authoritative full snapshot with that video descriptor absent; every remote tile for that alias switches to the existing avatar, and a republish restores the tile from a later snapshot. Owner-only, tenant/room-scoped authorization and the empty-set rule are enforced server-side. `room:producers`, `room:peers` and the Join ack are byte-identical.

**What becomes harder.** Signal must thread one more variant through a deliberately closed enum and add a by-id lookup that checks all three registry components; the web must retain a native producer handle and add a per-producer close distinct from transport close. Idempotency (second removal refused, no emit) and the close/republish race with leave/reconnect must be covered by hermetic fixtures. Two running modes remain mandatory: the in-memory `ProducerDiscovery` fake in the suite and the real port in production, with the fake refusing production boot (`TKT-207an:42,84,85`).

**Enforcement surfaces** (all proven by TKT-207an's hermetic ACs; none is claimed to exist at this draft):

- **Closed action shape and reply discipline** — Surface:Signal hermetic fixture proving the exact wire JSON and `Ack`/`Error` with the class-name-only error; `TKT-207an` AC2.
- **Owner/tenant/room authz and no-emit refusals** — Surface:Signal hermetic fixture for unknown id, cross-tenant, cross-room, non-owner, missing peer id and double removal, each with `Error`, no emit and unchanged registry; `TKT-207an` AC2.
- **Full-snapshot removal emit** — Surface:Signal fixture proving one emitted snapshot with only the video descriptor absent, all others byte-identical and sorted/deduped, and no emit on an empty set; `TKT-207an` AC2.
- **Toggle emits and republishes** — Surface:web named fixture proving the close action's exact payload, the local `enabled` flip, the real republish and no transport-wide close; `TKT-207an` AC3.
- **Same-tile avatar → video → avatar** — Surface:web named fixture on the same tile across full-snapshot drop and re-add, with no blank `<video>`; `TKT-207an` AC4.
- **Byte identity and hermetic-only** — Surface:read-only content-anchored guards on the three frozen regions plus the closed payload shape, and fake-adapter assertions with no venue; `TKT-207an` AC5/AC6/AC7.

**Trust assumptions.** The producer registry is authoritative for producer ids and their `(tenant, room, owner)` triple; the validated socket peer id is the only identity source; the closed `room:producers` snapshot is the only state channel; ADR-022d's `authorize_consume` remains the final consume gate. The browser is a consumer and action-emitter, not a trust root.

## Deferred

| Item | Owner | What it blocks | Trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| Persisted camera/mic preferences (`csprng_rtc_media_prefs`) | `frontend-lead` (TKT-410f) | Storing a toggle choice across sessions; not needed for a live mid-call emit | TKT-410f dispatch; no preference is added to the wire here (`TKT-207an:64`; ADR-022d Deferred) |
| Rejoin-early producer carrier | `security` + `backend-lead` (TKT-207ap) | Advertising producers before the verified join completes | TKT-207ap ruling; this amendment only changes removal mid-call (`TKT-207an:13`) |
| Signal consumer-handle lifetime | `backend-lead` (TKT-207ao) | Consumer-side handle cleanup beyond the producer close/republish path | TKT-207ao dispatch; a producer close is not a consumer close (`TKT-207an:13`) |
| Web-fixture proof limit (the web case cannot prove the authoritative registry changed) | `frontend-lead` + `backend-lead` | End-to-end claim from a browser-only fixture; the Signal fixture is the server half | Both named fixtures run green together; the limitation is recorded at `TKT-207an:84` |
| User's final status on this ADR | user | Implementation dispatch of the wire change | User ruling (`docs/adr/README.md:13`); no agent sets it |
| Signal + web implementation slices | `backend-lead` / `frontend-lead` (own), `project-manager` (cut) | No dev lane is dispatched while this ADR is `draft` | Final user status, then ticket-first + TKT-258 pre-flight (`TKT-207an:91`) |

## References

- [TKT-207an](../../tickets/TKT-207an-midcall-camera-toggle-echo.md) — owning ticket: Goal (`:17`), R1/R2/R3 (`:21-23`), pinned ADR points (`:74`), wire/dispatch/emit pins (`:75-78`), decision reasoning (`:104-106`), risks (`:158-159`).
- [TKT-207am](../../tickets/TKT-207am-room-reload-persistence.md) — R8/R9/R10 local toggles; the mute-field and server-mute-truth rejection at `:112`.
- [ADR-022d](ADR-022d-producer-advertisement-carrier.md) — byte-consumed carrier: D3 closed payload, D4 snapshot semantics, D5 web consume/final gate, D6 byte-frozen surfaces, D8 two modes and log rule, D9 exposure; D5 superseded only at the client-removal point.
- [ADR-022](ADR-022-webrtc-sfu-signaling.md) — parent SFU/signaling contract, byte-frozen except the single pointer line.
- `apps/signal/src/rtc/signaling/endpoint.rs:240-265,312-353,876,942,1087-1098,1393-1422` — closed `ClientMessage`/`ServerMessage`, client dispatch and removal-emit callers (as pinned at `TKT-207an:40-41`).
- `apps/signal/src/rtc/authorize.rs:195-201,327-363,359,368,375` — producer registry, final consume gate and release/forget primitives (as pinned at `TKT-207an:41` and ADR-022d).
- `apps/signal/src/rtc/producer_discovery.rs:36-59,91-99,110-116,156,195-206,227-263` — closed carrier, sort/dedup, two-mode port and removal emit (as pinned at `TKT-207an:42,78`).

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade. **Ungraded at draft** — the cells below are reserved for the named reviewers to fill with findings and evidence (a bare letter is not a grade); the floor is tested on the overall grade, never on a half.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | — (ungraded at draft) | Awaiting cited-evidence check against `TKT-207an`, `TKT-207am` and ADR-022d's D3/D4/D5/D6/D8/D9. |
| B — Goal | — (ungraded at draft) | Awaiting check of D1–D6's shape, invariant and boundary (the three pinned contract points at `TKT-207an:74`). |
| C — Substance | — (ungraded at draft) | Awaiting check that the closed `ClientMessage` enum, `handle_client_message_for_peer` and `ProducerDiscoveryPort` reach and express every rule. |
| D — Alternatives | — (ungraded at draft) | Awaiting check of each rejection's reason, including boolean, server mute truth and transport-wide close. |
| E — Deferred | — (ungraded at draft) | Awaiting check of owner / blocks / trigger on every row. |
| F — Exposure | — (ungraded at draft) | Awaiting check of D6 and every fail-closed rule (peer id required, exact triple match, refusal emits nothing, no ids in errors or logs). |

**Halves and the overall grade:** `security` — security half — ungraded; `backend-lead` — Signal buildability half — ungraded. **Overall: ungraded at draft** (the floor is `B−`). No verdict may be recorded until the two named reviewers respond.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-29 | architect (author) | Draft cut submitted — awaiting `security` and `backend-lead` | NONE ×0 — draft submitted to the two non-author reviewers named in Audience (`TKT-207an:74`); zero reviewer verdicts and zero review rounds have run. `Status` stays `draft`; no agent promoted it and no agent set the user-only final status. |
| 2026-11-29 | `security` | **REQUEST-CHANGES — security half, grade C (house floor B− not cleared); round 1 of 10** | DESIGN ×2, STALE ×2, EXPRESS ×1, REACH ×1 — (1) D4 and Context:33,58,71 restate ADR-022d D4's "no emit when the snapshot is empty" as operative, but ADR-022d:246-252 (D4a, user-accepted at :432) superseded that clause to join-only and mandates an explicit empty tombstone on removal; `on_removal_if_any` (producer_discovery.rs:212-225) emits unconditionally for any non-empty removal set, so the suppression rule has no seam (TKT-207an:78 pins reuse) and no carrier, and would leave the stale tile the Goal requires to clear — fix by citing D4a and deleting the empty-suppression clause/rejection reason. (2) D5:60 revives unscoped ADR-022d D8 instead of operative D8a (ADR-022d:273-275); the reused emit logs `alias:producer_id` under debug at endpoint.rs:529-541 (production refuses debug at debug_cause.rs:59-65) — scope the log rule to the new arm, as D8a does. (3) Binding user ruling 2026-11-29: camera-off must show the avatar in EVERY other participant's tile, never a blank/black `<video>`. The ADR states that OUTCOME only as prose in Consequences:77 and Enforcement:87, not as an operative Decision rule, and cites none of its carriers: the `role="img"` fallback at `VideoTile.tsx:75-80`, the `showVideo` gate at `:53,65-73`, or the web `remoteVideoOff` derivation and propagation at `page.tsx:1876-1879,1896-1900` with the drop path at `:1250-1265`. Add an explicit outcome rule with those citations; the seam exists (dropping a descriptor stops its tracks and makes `remoteVideoOff` true), so this is a missing pin, not an unreachable outcome. (4) Binding user ruling 2026-11-29: "turning off is local + broadcast". The ADR pins only the broadcast half in D2/D3; the local half is mentioned in Context:30, D1:40 and surface:86 but never pinned as one dual action: same toggle keeps `track.enabled` flip and `effectiveVideoOff` local avatar intact (`TKT-207am:31` R8 and `:32` R9, `page.tsx:1860`; `TKT-207an:23,105`) AND emits `close_producer`; camera-on restores both local bit and a real republished producer; neither half replaces the other. Add that rule with the R8/R9 citations. Sound half: peer id is socket-derived (endpoint.rs:657-678) and `None` on direct calls (:1081), exact triple via `tenant_room_of`/`production_of` (authorize.rs:269-286), `within(room)` tenant-scoped emit (endpoint.rs:544-550), class-name-only error and no new unauthenticated action. Per-criterion grades: A Context B; B Goal B; C Substance C; D Alternatives B; E Deferred A; F Exposure B. Overall C (lowest half), below the B− floor. Status stays `draft`; no promotion and no user status set. |
| 2026-11-29 | `backend-lead` | Awaiting half verdict — Signal buildability half (ungraded at draft) | NONE ×0 — row reserved for `backend-lead` to file its grade and per-criterion findings on the wire variant, dispatch reach, registry lookup and emit semantics; no verdict is prefilled by the author. |

Append one row per review round; the verdict cell carries the grade and the half, and the disposition cell begins with the round's class token (`DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE`, with count). The cap is **10 rounds, hard** — an ADR that has not reached dual verdicts at or above the floor within 10 rounds is not promoted; the author records the class ledger and escalates to the user.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut a sixth lettered sibling under ADR-022, amending ADR-022d by reference, for the three mid-call removal contract points | `TKT-207an:74` pins the amendment and its three decisions before code; the change widens a closed tagged enum (`TKT-207an:40,45`), so a wire-format ruling must precede dispatch (`TKT-207an:26,106`). ADR-022d is byte-frozen at its final status; only its client-removal clause is superseded. | Editing ADR-022d or ADR-022 in place (rejected: byte-frozen ratified bodies); a plain architecture doc (rejected: binds nothing without an ADR or ticket); letting the implementer choose (rejected: wire contract drift) |
| 2026-11-29 | Camera state = presence/absence of a real video producer; no boolean and no server mute truth | `TKT-207an:21,104` and `TKT-207am:112`: `track.enabled` is local and RTP has no flag (`TKT-207an:38`), a mute field breaks the closed carrier (ADR-022d D3/D6), and no authoritative mute state exists. | Wire boolean (breaks closed payload); server mute truth (fabricated state); local-only flip (the reported defect); fabricated media (blank tile) |
| 2026-11-29 | One closed `close_producer` action with an opaque id only; reply with existing `Ack`/`Error`, class-name-only error | `TKT-207an:22,75-77,40`: the enum is closed at four variants and an unknown action fails deserialization; a single id-only variant is the smallest widening and leaves no room for peer/tenant/kind fields. A new `ServerMessage` variant is excluded by ADR-022d D6. | Kind/alias/peer/tenant fields (leak identity, no carrier need); multiple per-action variants (widens the closed set); new reply variant (breaks closed `ServerMessage`) |
| 2026-11-29 | Removal emit = full snapshot, sorted/deduped, no empty emit; refuse with no emit unless peer id and exact `(tenant_id, room_id, owner_peer_id)` match | ADR-022d D4 already defines authoritative full-snapshot replacement; `TKT-207an:22,41,78,84` requires owner-only scoped removal with idempotent refusals and reuse of `release_handle`/`forget`/`on_removal_if_any`, not a new payload or a new port. | Delta or partial emit (stale tiles); empty emit (clears a live room); client-supplied owner (client-satisfiable, fails closed only if server-derived) |
| 2026-11-29 | Keep this ADR at `draft` with no pre-filled verdicts; add exactly one pointer line to the parent | `docs/adr/README.md:9-13`: the author is never the sole reviewer, and the final status is the user's alone. `TKT-207an:74` fixes the review-record form and the single-pointer-line boundary. | Pre-filling verdicts (author cannot review its own ADR); setting the final status early (user-only); rewriting the parent body (byte-frozen) |
