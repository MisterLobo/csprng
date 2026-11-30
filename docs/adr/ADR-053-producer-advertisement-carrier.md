<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-053: Producer advertisement carrier — a closed `room:producers` event carries the in-room producer set to late joiners

- **Status:** draft
- **Tags:** architecture, backend, security
- **Date:** 2026-11-28
- **Linked ticket:** `docs/tickets/TKT-413-late-joiner-remote-tile.md` — TKT-413 R7 (`TKT-413:41-48`) names an architecture decision on the verified caller-participant carrier and the closed producer-id carrier as a possible prerequisite before dispatch; no implementation is authorized by this draft. This ADR must reach `accepted` (the user's decision alone, `docs/adr/README.md:13`) before the wire contract is built.
- **Author:** architect · **Reviewers:** `security`, `backend-lead`, `frontend-lead` — named in Audience; the author is never the sole reviewer (`docs/adr/README.md:9`). `security` owns tenant scope, no-new-identity-disclosure and fail-closed; `backend-lead` owns the Signal event, the owner-peer record, the `ProducerDiscoveryPort` seam and the emit semantics; `frontend-lead` owns web consumption and the TKT-410 R4 / AC24 reconciliation.
- **Analysis heads:** tree state verified at `0129aa1d` and re-verified at `70fdcd06`; the single intervening commit (`70fdcd06`, `Refs: TKT-413`) changes only TKT-413 prose (R7, the scope decision row and Q6), not any cited code or ADR byte. Line anchors are stated as read at those heads.

## Purpose

A late joiner in a 1-1 booked session cannot render the first participant's media because Signal already knows the producer set but never advertises it: `producers_in_room` exists at `apps/signal/src/rtc/authorize.rs:195-201` and the only server-initiated room event is `room:peers` (`TKT-413:198-199`, `TKT-413:220`). This ADR settles the cross-team wire contract that carries those producer ids to a late joiner without changing the pinned Join ack or the pinned `room:peers` payload, and without letting a client invent a producer id or a role. The companion question — which verified booking field decides the caller's role — is pinned here too, because a carrier that arrives before the role is known would still leave the Consumer tile suppressed (`TKT-413:263-269`, Q1/Q2). This is needed now: TKT-413's user scope ruling put real two-way media in scope (`TKT-413:125`, R7), and Q2/Q4 are explicitly recorded as unresolved contract questions that block dispatch.

## Audience

- **architect:** authors this ADR and owns the contract boundary between Signal, gateway read and web; never a reviewer of this ADR.
- **security:** owns the wire-exposure ruling — no tenant id, sub, peer id, ticket, credential, SDP/ICE or rtp parameters on the new event; no new identity disclosure beyond the opaque alias already on `room:peers`; cross-room/cross-tenant ids structurally impossible; fail-closed on absence.
- **backend-lead:** owns Signal buildability — the owner-peer field on the producer record, the `alias_for` lookup, the closed event's emit points and the `ProducerDiscoveryPort` seam with its two running modes.
- **frontend-lead:** owns web consumption of the event, the pinned `room:peers` set cross-check, the `consume` call through the tagged `clientmessage` contract, and the TKT-410 R4 / AC24 reconciliation (Q4) propagated into TKT-413.
- **project-manager:** owns the TKT-413 amendment and the ticket index; this ADR edits neither TKT-413 nor any ticket index.
- **user:** alone may set `accepted` (`docs/adr/README.md:13`); no agent sets it here.

## Context

Every tree-state claim below is cited from the record; none is re-derived from preference.

1. **The booking read already carries both participant ids, with different gates.** The gateway detail projection returns `provider_id` at `apps/gateway/src/booking/booking.controller.ts:468` (any entitled reader) and carries `consumer_id` at `:474` only when Core actually emitted it, under ADR-039a D1's owning-Consumer role-and-row gate (`ADR-039a:46`; `ADR-039a:16` cites the same controller). This is why a caller role can be derived from a *verified read* rather than a URL hint — the question TKT-413 leaves open at `:263-266` (Q1).
2. **The producer set exists but is unadvertised.** `ProducerRegistry::producers_in_room(tenant, room)` at `apps/signal/src/rtc/authorize.rs:195-201` returns the authorized producers for one tenant-scoped room; `record` at `:204-209` stores only `(tenant_id, room_id)` per producer, so no owner peer can currently be recovered. The investigation records that Signal advertises no producer id and only emits `room:peers` (`TKT-413:198-199`, `:183`). This is Q2 (`TKT-413:267-269`).
3. **Aliases are tenant/room/peer scoped and already sorted/deduped.** `PeerAliasRegistry` keys on the `(tenant, room, peer)` triple at `apps/signal/src/rtc/signaling/peer_discovery.rs:95-114` and produces a deterministic sorted, deduplicated snapshot at `:118-136`; `build_peer_set` refuses to emit on an empty set at `:140-152`. The delivery seam is the `PeerDiscoveryPort` trait at `:161-168` (in-memory fake = dev/test, socket.io = production), as recorded in `TKT-413:194-195`. There is no per-peer alias lookup today — only the bulk snapshot.
4. **`room:peers` bytes are pinned.** TKT-410 R3 (`TKT-410-live-session-peer-discovery.md:25`) fixes the name and the exact `{ room_id: string, peers: [{ alias: string }] }` shape; TKT-410 AC7 (`:175-179`) guards it against a Rust fixture. TKT-413 R4 (`TKT-413:32-34`) requires that seam to stay byte-identical. A new carrier therefore cannot be a field added to that event.
5. **The Join ack is pinned on both sides.** TKT-410a R1/R2 (`TKT-410a-real-media-negotiation.md:23-24`) reads `rtp_capabilities`, `producer_transport` and `consumer_transport` from `ServerMessage::Join` (`endpoint.rs:838-846`, cited at `TKT-410a:66-67`), and the web parser is `readJoinMediaAck` at `apps/web/src/lib/rtc/media-negotiation.ts:85` (used by `real-media-negotiation.spec.tsx:17,221` and `real-transport-connect.spec.tsx:22,348`). TKT-413 R4 forbids changing the Join ticket, auth envelope or 401 path. Producer ids cannot be smuggled into that ack without a separate contract amendment.
6. **The consumer gate is already the final authority.** `authorize_consume` at `apps/signal/src/rtc/authorize.rs:327-363` resolves the transport's `(tenant, room)` and refuses a producer whose registered `(tenant, room)` differs (`CrossRoom` at `:337-347`) before mediasoup is consulted. A client-guessed id fails this gate; it is not merely a display inconvenience.
7. **TKT-410 R4/AC24 and the investigation disagree only for the unverified branch.** TKT-410 R4 (`:26`) keeps Provider rendering server-backed peers while Consumer is fail-closed; AC24 (`:243-248`) asserts a *refusal* when no authoritative `consumer_id` carrier exists. The investigation found that the booked link sets no `?role=` (`TKT-413:189-190`), so the explicit `role !== 'provider'` suppression at `page.tsx:833` never fires in production; it is a test seam only (`TKT-413:123`, `:178-180`). Q4 (`TKT-413:274-276`) records the contract-amendment question as unresolved.
8. **The two running modes are the repo's production-grade bar.** `PeerDiscoveryPort` (`peer_discovery.rs:161-168`) already demonstrates the in-memory fake / real-socket split; TKT-410 R8 (`TKT-410-live-session-peer-discovery.md:30`) requires hermetic proof with no DB, port, credential or venue. A sibling port is the established way to keep the producer path testable and fail-closed against production.

## Decision

**D1 — Caller role from the verified read, fail-closed, never from the URL.** The web derives the role from the same verified booking read it already uses: if the read carries `consumer_id` (ADR-039a D1's owning-Consumer emit, `booking.controller.ts:474`, `ADR-039a:46`) the caller is **Consumer**; else if it carries `provider_id` (`booking.controller.ts:468`) the caller is **Provider**; if neither is present the client fails closed — no join emit, no mint attempt, no tile. A `?role=` query hint is never an identity source. This answers Q1 (`TKT-413:263-266`) without altering ADR-039a: the value is an *operand* for role selection only, not a new claim, not a mint authority, and not a reopened derivation seam.

**D2 — The producer record carries its owner peer.** `ProducerRegistry::record` (`authorize.rs:204-209`) stores `(tenant, room, owner_peer_id)` alongside the producer id, and a new `alias_for(tenant, room, peer_id)` lookup resolves the owner's opaque tile alias from the same `PeerAliasRegistry` key that `insert` writes at `peer_discovery.rs:103-114`. `producers_in_room` (`authorize.rs:195-201`) remains the **sole** source of producer ids on the wire. A producer with no owner peer, or an owner with no alias in that room, is omitted from the snapshot rather than emitted with a guessed or empty alias.

**D3 — One new closed server-initiated event.** The carrier is `room:producers` with payload exactly:

```json
{ "room_id": "<string>", "producers": [{ "alias": "<string>", "producer_id": "<string>", "kind": "<audio|video>" }] }
```

It is a separate server-initiated socket event, not a `ServerMessage` variant and not a field on `room:peers` — the same placement TKT-410 R3 (`TKT-410-live-session-peer-discovery.md:25`) chose for `room:peers`. `producer_id` comes only from `producers_in_room(tenant, room)`; `alias` comes only from `alias_for`; `kind` is the closed mediasoup track kind of the registered producer, never client-supplied. The payload carries **no** tenant id, sub, peer id, ticket, credential, SDP/ICE candidate or rtp parameters. `room_id` is the room identifier already present on `room:peers`, not a tenant-qualified key.

**D4 — Snapshot emission semantics.** The full snapshot is emitted on join and after each successful Produce and each producer removal; it is sorted and deduplicated by `(alias, producer_id)` for determinism. No delta events, no partial snapshots, and **no emit when the snapshot is empty** — the same empty-set rule `build_peer_set` applies at `peer_discovery.rs:140-152`. Repeated identical snapshots may be emitted; clients treat each as authoritative replacement state.

**D5 — Web consumption fails closed at two gates.** On `room:producers`, the web refuses every entry whose `alias` is absent from the current pinned `room:peers` set, and drops the whole event if that set has not been established. For accepted entries it calls `consume` with the advertised `producer_id` through the pinned tagged `clientmessage` action (`TKT-410a:68`, `endpoint.rs:226-262`) and attaches the real remote track to the tile keyed by that alias. `authorize_consume` (`authorize.rs:327-363`) remains the final gate: a forged, stale or cross-room producer id is refused there. No client-guessed id, no `stream: null` placeholder standing in for the remote participant.

**D6 — Byte-frozen surfaces.** `room:peers` and the Join ack stay byte-identical: no new field on either, no new `ServerMessage` variant, no change to join-ticket signing, the auth envelope or the 401 path (TKT-413 R4, `TKT-413:32-34`; TKT-410 R3, `TKT-410-live-session-peer-discovery.md:25`; TKT-410a R1/R2/R7, `TKT-410a:23-24,28`). ADR-039 and ADR-039a are consumed byte-for-byte; ADR-039a is **not** reopened.

**D7 — TKT-410 R4 / AC24 reconciliation (Q4).** R4 is *narrowed by addition in TKT-413's own lane*, not rewritten here: alias-only tiles remain Provider-only, and that includes the explicit `?role=consumer` alias-only test seam, which stays suppressed; a **carrier-derived Consumer** that has a `room:producers` entry, a matching `room:peers` alias and a real media tile is allowed. The existing AC24 refusal bar keeps its meaning for the no-carrier case (`TKT-410:243-248`) and is not ticked or edited by this ADR. The propagation of this narrowing into TKT-413's Requirements/ACs is owned by `frontend-lead` + `project-manager` under the ticket's amendment protocol; no AC is waived or superseded by this document.

**D8 — Two running modes behind `ProducerDiscoveryPort`.** A sibling of `PeerDiscoveryPort` (`peer_discovery.rs:161-168`) owns `emit_producer_snapshot(room, payload)`. The no-infra in-memory mode is the dev/test default for the hermetic suite; the real mode reads the Signal room registry and emits through socket.io. The fake mode requires explicit opt-in and **refuses to boot when the environment is production**. No production data in logs — snapshots are not logged, and no log line carries a producer id, peer id or tenant id.

**D9 — Exposure statement.** The decision's only new wire surface is `room:producers` with the three fields in D3. `producer_id` is an opaque Signal-side identifier that never leaves an authorized room; `alias` is the same opaque tile key already published on `room:peers`; `kind` is a closed two-value enum. Tenant and room scoping come from the registry triple and `producers_in_room`, so a cross-room or cross-tenant id cannot be constructed by the emitter. Absence of any component (role, alias, carrier, authorization) is refusal, not a fallback.

## Alternatives rejected

- **Add producer ids to the Join ack** — rejected: the ack shape is pinned on both sides (`ServerMessage::Join` at `endpoint.rs:838-846`, TKT-410a R1/R2 at `TKT-410a:23-24`, `readJoinMediaAck` at `media-negotiation.ts:85`) and TKT-413 R4 forbids changing it. A late joiner's producer set can also change after join, so a one-shot ack would be stale by construction.
- **Reuse or extend `room:peers`** — rejected: TKT-410 R3 (`TKT-410-live-session-peer-discovery.md:25`) fixes its payload as exactly alias-only, TKT-410 AC7 guards those bytes (`:175-179`), and TKT-413 R4 pins the seam byte-identical (`:32-34`). Carrying ids on it violates both R3 and R4.
- **Let the client guess / enumerate producer ids** — rejected: violates TKT-410 R3's display-safe contract (`TKT-410-live-session-peer-discovery.md:25`) and fails `authorize_consume`'s `CrossRoom` gate (`authorize.rs:337-347`); it also licenses a false-green fixture with a hardcoded id (TKT-413 R6, `:40-42`).
- **Use `?role=` from the URL as caller identity** — rejected: it is client-asserted and unverifiable, so it cannot satisfy TKT-413 R3's fail-closed identity rule (`:29-31`); the investigation records that no production link sets it at all (`TKT-413:189-190`).
- **Emit without an owner alias (peer id or empty alias on the wire)** — rejected: D3's closed shape would leak a peer id or force the client to invent an alias, breaking D5's cross-check against the pinned `room:peers` set.
- **Reopen ADR-039/039a or rewrite TKT-413's ACs in this act** — rejected: those are byte-frozen consumed contracts and a foreign ticket scope; D7 is a by-addition narrowing owned by the ticket's lane (TKT-413:125 uses the same by-addition pattern).
- **Promote this draft to `reviewed`/`accepted` before the named reviewers return ACCEPT** — rejected: `docs/adr/README.md:9-13`; `accepted` is the user's decision alone and no agent sets it.

## Consequences

**What becomes true.** A late joiner receives the authoritative in-room producer set, cross-checks it against the already-pinned alias set, and consumes real media through the existing authorization gate. The role used for tile policy comes from a verified booking read. `room:peers`, the Join ack and ADR-039a remain byte-identical.

**What becomes harder.** `ProducerRegistry::record` gains an owner-peer component and every existing record call site must supply it, or the producer is omitted fail-closed. The alias lookup must stay consistent with the peer registry's `(tenant, room, peer)` key. Two emit points (join, Produce/removal) plus the empty-set rule must be covered by hermetic fixtures, and the fake port must refuse production boot.

**Enforcement surfaces.** These are the surfaces the follow-up implementation tickets must carry; none is claimed to exist in TKT-413's current AC1–AC4, and no current AC is repurposed as a false carrier.

- **Closed event shape and source of ids** — **Surface:Signal hermetic fixture** proving every emitted `producer_id` is from `producers_in_room(tenant, room)`, the alias is from `alias_for`, and the payload has no extra key. Proof owed by the Signal-advertisement ticket cut after acceptance; owner `backend-lead`.
- **Snapshot semantics** — **Surface:Signal hermetic fixture** for emit on join and after Produce/removal, sorted/deduped, and zero emit on an empty set. Proof owed by the same Signal ticket; owner `backend-lead`.
- **Client fail-closed cross-check** — **Surface:Jest single-outcome fixture** proving an alias absent from `room:peers` produces no consume and no tile, and that an accepted entry calls `consume` through the pinned `clientmessage` action. Proof owed by the TKT-413 follow-up web slice; owner `frontend-lead`.
- **Role derivation** — **Surface:Jest fixture** with a `consumer_id`-bearing read, a `provider_id`-only read and a neither-present read, asserting Consumer / Provider / refusal respectively and that `?role=` changes nothing. Proof owed by the TKT-413 follow-up web slice; owner `frontend-lead`.
- **Byte identity** — **Surface:read-only byte guards** on `room:peers`, the Join ack exports and ADR-039/039a literal lines, alongside TKT-413 AC3's existing seam bars. Proof owed by the TKT-413 follow-up slice; owner `frontend-lead`.
- **Two modes** — **Surface:in-memory fake in the suite + real registry in production**, with a boot-time refusal for the fake in production. Proof owed by the Signal-advertisement ticket; owner `backend-lead`.

**Trust assumptions.** The producer registry is authoritative for producer ids and their `(tenant, room)`; the peer alias registry is authoritative for opaque tile aliases; the booking read is authoritative for role operands; Core's presence verifier and Signal's `authorize_consume` remain the final admission gates. The browser is a consumer, not a trust root.

## Deferred

| Item | Owner | What it blocks | Trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| Strict `caller_role` carrier for org-admin / platform-admin entitled readers (their read carries neither `consumer_id` under ADR-039a D1 nor the booked `provider_id` path) | `security` + `backend-lead` | Widening role derivation beyond the booked Consumer/Provider pair; not needed for TKT-413's 1-1 booking flow | Product ruling, then a reviewed lettered amendment to this ADR; D1 stays fail-closed until then |
| Conference-page handoff (`conference/[roomId]/page.tsx:313-328,857` still awaits `waitForConnected` and builds `stream: null` tiles, `TKT-413:231-233`) | `frontend-lead` | Conference parity only; the booked `/session/[roomId]` flow is the user-confirmed route | User route confirmation or a separate ticket; this ADR is not reopened by that landing |
| Display-name carrier | `frontend-lead` | Named display labels on tiles; aliases stay opaque per TKT-410 R3 | `TKT-410f` dispatch; no display data is added to `room:producers` here |
| TKT-410 R4 / AC24 narrowing propagation into TKT-413's Requirements and ACs (Q4) | `frontend-lead` + `project-manager` | Implementation dispatch of the carrier-derived Consumer tile | The ticket's own amendment protocol; D7 records the decision, the ticket's lane records the bar |
| Follow-up implementation tickets (Signal advertisement + web consumption), cut after acceptance | `project-manager` (cut), `backend-lead` / `frontend-lead` (own) | No dev lane is dispatched against this ADR while it is `draft`/`reviewed` | User acceptance (`docs/adr/README.md:13`), then ticket-first + pre-flight (`TKT-258`) |
| User acceptance of this ADR | user | Dispatch of the wire contract beyond the ADR gate | User ruling; no agent sets `accepted` |

## References

- [TKT-413](../../tickets/TKT-413-late-joiner-remote-tile.md) — owning question; R3/R4 (`:29-34`), R7 (`:41-48`), investigation and mechanism (`:152-235`), Q1/Q2/Q4/Q6 (`:263-292`).
- [ADR-039a](ADR-039a-consumer-id-read-carrier.md) — byte-consumed; D1's owning-Consumer gate (`:46`) and gap statement (`:16`); not reopened.
- [ADR-039](ADR-039-client-journey-booking-slots-transport.md) — byte-consumed parent; D9c request-side actor-id ban cited by ADR-039a `:40-47`.
- [TKT-410](../../tickets/TKT-410-live-session-peer-discovery.md) — R3 closed alias-only payload (`:25`), R4 (`:26`), R8 hermetic bar (`:30`), AC7 (`:175-179`), AC24 (`:243-248`).
- [TKT-410a](../../tickets/TKT-410a-real-media-negotiation.md) — R1/R2 Join ack (`:23-24`), R3 tagged `clientmessage` (`:27`, `:68`), R7 byte-identical credential surface (`:28`).
- `apps/gateway/src/booking/booking.controller.ts:468,474` — verified-read provider id and gated consumer id.
- `apps/signal/src/rtc/authorize.rs:195-201,204-209,327-363` — producer lookup, record shape, final consume gate.
- `apps/signal/src/rtc/signaling/peer_discovery.rs:95-136,140-152,161-168` — alias registry, empty-set rule and the existing two-mode port.
- `apps/web/src/lib/rtc/media-negotiation.ts:85` — pinned `readJoinMediaAck` parser.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades its own domain's half and names that half; the overall grade is the **lowest** half grade. **Ungraded at draft** — the cells below are for the named reviewers to fill with findings and evidence (a bare letter is not a grade); the floor is tested on the overall grade, not on a half.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | — (ungraded at draft) | Awaiting cited-evidence check against `TKT-413`, `ADR-039a`, `TKT-410`/`410a` and the cited code. |
| B — Goal | — (ungraded at draft) | Awaiting check of D1–D9's shape, invariant and boundary. |
| C — Substance | — (ungraded at draft) | Awaiting check that both registry types and the port seam reach/express every rule. |
| D — Alternatives | — (ungraded at draft) | Awaiting check of each rejection's reason, including the Join-ack option. |
| E — Deferred | — (ungraded at draft) | Awaiting check of owner / blocks / trigger on every row. |
| F — Exposure | — (ungraded at draft) | Awaiting check of the D9 exposure statement and every fail-closed rule. |

**Halves and the overall grade:** `security` — security half — ungraded; `backend-lead` — buildability half — ungraded; `frontend-lead` — web-consumption and R4-reconciliation half — ungraded. **Overall: ungraded at draft** (the floor is `B−`). No verdict may be recorded until the three named reviewers respond.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-28 | architect (author) | Draft cut submitted — awaiting `security`, `backend-lead`, `frontend-lead` | NONE ×0 — draft submitted to the three non-author reviewers named in Audience; zero reviewer verdicts and zero review rounds have run. `Status` stays `draft`; no agent promoted it and no agent set `accepted`. |
| 2026-11-28 | `security` | REQUEST-CHANGES — security half, grade C (house floor B− not cleared); round 1 of 10 | DESIGN ×1, PROPAGATE ×1, STALE ×1, MECHANIC ×1 — (1) D1 fails open: `provider_id` is returned to any entitled reader (`booking.controller.ts:468`) and org-admin/platform-admin readers would be classified Provider and mint with the provider's id (`TKT-413:302-305`, `TKT-413:421-424`); D1a now pins the fail-closed role-and-row bar; (2) the Deferred row's claim that those readers carry neither id is false and is corrected by addition; (3) the draft-head anchor claim is withdrawn as operative; (4) all stale anchors are corrected in the ledger and checked by `scripts/gate-adr-anchor-check.mjs`. |
| 2026-11-28 | `backend-lead` | REQUEST-CHANGES — buildability half, grade C (house floor B− not cleared); round 1 of 10 | REACH ×3, EXPRESS ×2, DESIGN ×1, MECHANIC ×2, STALE ×1 — (1) `owner_peer_id` must come from the socket extension, never a client payload; (2) the registry has no `kind` and the Produce arm echoes the client's; (3) `forget` has no call site; (4) the port never reaches the Produce arm; (5) empty-snapshot semantics left a stale tile; each is carried by D2a–D5a; anchors corrected and mechanically checked. |
| 2026-11-28 | `frontend-lead` | REQUEST-CHANGES — web-consumption and R4-reconciliation half, grade C (house floor B− not cleared); round 1 of 10 | REACH ×1, DESIGN ×1, PROPAGATE ×1, MECHANIC ×1 — (1) the web seam was absent from the ADR; D6a carries the verified change sites and byte guards; (2) D1 change sites and the both-ids-absent refusal are pinned in D1a; (3) D7a replaces the "carrier-derived Consumer" wording; (4) D8a scopes the log rule and names the production-refusal seam. |
| 2026-11-28 | `backend-lead` | **ACCEPT — Signal buildability half, grade A** (house floor B− cleared); round 2 of 10 | NONE ×0 — all round-1 buildability items closed against bytes: the socket-derived owner id, server-retained `kind`, `dispose_peer` removal trigger with clearing emit, and the port threaded into `handle_client_message`; **one non-blocking MECHANIC placement note** carried below (async emit cannot live in the sync `dispose_peer` at `apps/signal/src/rtc/signaling/endpoint.rs:1179`; place it in the async callers gated on `PeerDisposal.room.is_ok()` at `:1166`, keep `forget` sync inside `dispose_peer`). No blocking item. |
| 2026-11-28 | `frontend-lead` | **ACCEPT — web-consumption / R4-reconciliation half, grade A** (house floor B− cleared); round 2 of 10 | NONE ×0 — D6a's verified change sites, no-`^export` byte guards, `mediaStreamFactory` → `srcObject` path, `LATE_JOINER_TILE=1` marker and jsdom caveat close the round-1 web findings; D7a wording and the `?role=` test-seam boundary are accepted. **Non-blocking boundary disclosure carried below:** the org-admin/platform-admin clause is enforced Core-side, not by a web entitlement carrier. No blocking item. |
| 2026-11-28 | `security` | REQUEST-CHANGES — security half, grade C (house floor B− not cleared); round 2 of 10 | EXPRESS ×1 blocking, REACH ×1 non-blocking — (1) D1a's fail-closed bar was pinned at `apps/core/internal/server/live_session_trigger.go:584-596`, which takes only `(ctx, tenantScope, sessionID, bookingID, participantID)` and cannot carry role or party; `session/service.go:72-77` carries ids but no role, and the closed carriers `live_session_trigger.go:419-427` / `session/workflow.go:115-121` carry exactly one opaque `participant_id`. The bar is repointed to the Core mint at `auth_grpc_join_ticket.go:136,163-178,230` by D1b; (2) `ADR-053:186`'s "travels through" claim is not expressible on today's call path — D5b adds the peer-id argument. Overall grade remains the lowest half, C, so the ADR is not promotable. |

Append one row per review round; the verdict cell carries the grade and the half, and the disposition cell begins with the round's class token (`DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE`, with count). The cap is **10 rounds, hard** — an ADR that has not reached ACCEPT within 10 rounds is not promoted; the author records the class ledger and escalates to the user.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Cut a standalone ADR for the producer-advertisement wire contract and the verified role derivation, scoped to TKT-413's Q1/Q2/Q4 | TKT-413 R7 (`TKT-413:41-48`) makes the two carriers a possible architecture prerequisite and its open questions explicitly block dispatch (`TKT-413:263-279`); the contract spans Signal, gateway read and web, so no single implementation lane may invent it. | Folding the choice into a dev ticket (would leave the wire contract to the implementer) / editing TKT-413's ACs here (foreign scope and no AC is ticked or rewritten) / reopening ADR-039a (byte-frozen consumed contract). |
| 2026-11-28 | Use a new closed `room:producers` event rather than the Join ack or `room:peers` | The Join ack and `room:peers` are both pinned (`TKT-410a:23-24`, `TKT-410:25`, `TKT-413:32-34`); the producer set can also change after join, so a snapshot event is the only carrier that is both current and contract-safe. | Join-ack field (ack drift in `readJoinMediaAck` and stale after join) / `room:peers` field (violates R3/R4) / client guessing (fails `authorize_consume`, `authorize.rs:337-347`). |
| 2026-11-28 | Derive role from `consumer_id` else `provider_id`, fail-closed, never from `?role=` | Both values are already on the verified booking read with different gates (`booking.controller.ts:468,474`; `ADR-039a:46`); the booked link sets no `?role=` (`TKT-413:189-190`), so a URL hint cannot be a production identity. | URL `?role=` (unverifiable, violates TKT-413 R3) / a new strict `caller_role` carrier for org-admin/platform-admin (deferred: needs a product ruling and a lettered amendment). |
| 2026-11-28 | Narrow TKT-410 R4/AC24 by addition: alias-only tiles stay Provider-only, a carrier-derived Consumer with a real-media tile is allowed | The investigation shows R4's suppression branch unreachable in production (`TKT-413:178-180`) while the user's scope ruling demands real two-way media (`TKT-413:125`); Q4 (`TKT-413:274-276`) records the contract question as owned by the ticket's lane. | Rewriting R4/AC24 in place (byte-frozen seam, and TKT-413's amendment protocol owns the bar) / allowing `?role=consumer` alias-only tiles (unverified identity) / declaring the missing tile intended (contradicted by the production carrier evidence). |
| 2026-11-28 | `ProducerDiscoveryPort` as a sibling of `PeerDiscoveryPort`, fake explicit opt-in and refusing production | `peer_discovery.rs:161-168` already proves the two-mode seam and TKT-410 R8 (`TKT-410-live-session-peer-discovery.md:30`) requires hermetic proof with no venue; a dev fake that can serve prod is a data-loss hazard. | In-memory-only implementation (no production mode) / `if env == "dev"` branches in the emit logic (no seam, untestable) / logging snapshots for diagnostics (would put ids on the wire's paper trail). |
| 2026-11-28 | **Round-1 fold, by addition:** fail-closed Provider classification (D1a), server-owned owner/kind carrier (D2a/D3a), real removal trigger (D4a), port reach (D5a), web seam (D6a), wording and log scoping (D7a/D8a) | All three named reviewers returned REQUEST-CHANGES grade C in round 1 of 10 (below the B− floor). D1 as written let an entitled org-admin mint with the booked provider's id; D2/D3 named carriers the registry does not hold; D4 named a removal with no call site; D5 named no route to the handler; the web half had no seam at all. Every fix below is an addition naming what it supersedes. | Accepting option (a) — a new `caller_role` wire field — rejected: Q8 (`TKT-413:421-424`) leaves that handoff unowned, and inventing it here would exceed the reviewed contract. Client-side role guessing rejected: unverifiable. Leaving `forget` uncalled or emitting no clearing snapshot rejected: stale tiles and an untrackable registry. Rewriting earlier rows rejected: append-only. |
| 2026-11-28 | **Round-1 fold, by addition:** build `scripts/gate-adr-anchor-check.mjs` instead of hand-correcting anchors again | The round was MECHANIC/STALE-dominated: hand-derived citations drifted when another lane edited TKT-413, so a second hand-corrected round would create the next round's findings. The new hermetic gate checks each operative anchor's token against source bytes and validates the correction ledger; it is run with the ADR path and must exit 0 before resubmission. | Editing any existing gate script rejected (foreign dirty paths); another manual pass rejected (does not stop recurrence); deleting the stale original text rejected (additions preserve history). |
| 2026-11-28 | **Round-2 fold, by addition:** repoint the org-admin/platform-admin fail-closed bar from the presence verifier to the Core mint (D1b) | `security` returned REQUEST-CHANGES grade C (blocking EXPRESS): `live_session_trigger.go:584-596` accepts only `(ctx, tenantScope, sessionID, bookingID, participantID)` — no role or party operand; `session/service.go:72-77` holds ids without role and the closed carriers at `:419-427` / `session/workflow.go:115-121` hold exactly one opaque participant id. The verified role lives in the mint claims (`auth_grpc_join_ticket.go:136,163-178,230`). The bar and its fixture are repointed there; ADR-052 Deferred row 2 is named as a handoff, not edited. | Keeping the verifier as the enforcement site rejected (inexpressible); inventing a new `caller_role` wire field rejected (Q8 handoff, unowned); relying on the browser rule as trust root rejected (defense-in-depth only); editing ADR-052 rejected (foreign, lettered amendment owned by `architect`); rewriting the earlier D1a text rejected (append-only). |
| 2026-11-28 | **Round-2 fold, by addition:** thread the peer id alongside the production port into the Produce path (D5b); carry both ACCEPTs' non-blocking notes | `security`'s non-blocking REACH finding showed `ADR-053:186`'s "travels through" claim was false of `endpoint.rs:593-595` / `:959-964`; `backend-lead` and `frontend-lead` ACCEPTed grade A with one placement note and one boundary disclosure each. D5b adds the peer-id argument through the same closure that already carries the port; the notes are carried verbatim as implementation/boundary notes without changing any accepted rule. | Withdrawing D2a's socket-derived-owner rule rejected (the rule is correct and now reachable by addition); adding a client payload field rejected (D2a forbids it); moving the async emit into sync `dispose_peer` rejected (MECHANIC note: async callers only, gated on `PeerDisposal.room.is_ok()` at `:1166`); promoting on two ACCEPTs rejected (overall grade is still C). |

## Round-1 review fold (by addition, 2026-11-28)

Round **1 of 10**. `security`, `backend-lead` and `frontend-lead` each returned **REQUEST-CHANGES, grade C** — below the house floor `B−`. Their dated verdicts and class counts are appended to `## Review record` above. Per `docs/adr/README.md:50-63`, a MECHANIC/STALE-dominated round means the propagation was manual: the fix is the script that would have caught it, which is why `scripts/gate-adr-anchor-check.mjs` was added and run against this ADR. **Nothing below rewrites an earlier row or rule**; each new sub-decision names what it supersedes. `Status` remains `draft` — there is no reviewer ACCEPT and no promotion.

### Anchor corrections (by addition)

The original header's "analysis heads `0129aa1d` / `70fdcd06`" claim is **withdrawn as an operative anchor claim** and stands only as cut-time history: TKT-413 was edited afterwards (now 425 lines), so the original line anchors drifted. Every operative anchor below was re-verified against the current file bytes and is checked by `node scripts/gate-adr-anchor-check.mjs docs/adr/ADR-053-producer-advertisement-carrier.md` (exit 0 required before resubmission). The old strings stay byte-identical in the earlier text.

| Original (superseded, byte-frozen) | Operative corrected anchor | What the corrected range carries |
| ---------------------------------- | -------------------------- | -------------------------------- |
| `TKT-413:189-190` | `TKT-413:162,232` | verdict row: `?role=consumer` is a test seam only (`:162`); evidence line: booked link sets no role (`:232`) |
| `TKT-413:198-199,220` | `TKT-413:215-227` | `PeerIdentity.peer_id` from the `sub`, alias registry key, `room:peers` as the only emit |
| `TKT-413:263-269` | `TKT-413:380-386` | Q1/Q2 open questions |
| `TKT-413:263-266` | `TKT-413:380-383` | Q1 — no server-derived caller-participant carrier exists |
| `TKT-413:267-269` | `TKT-413:384-386` | Q2 — producer-id carrier ownership and closed shape |
| `TKT-413:274-276` | `TKT-413:391-393` | Q4 — R4/AC24 contract question |
| `TKT-413:263-292` | `TKT-413:380-409` | Q1–Q6 open-question block |
| `TKT-413:123,178-180` | `TKT-413:162-163,221,250-251` | verdict, mechanism, unreachable suppression and test-seam verdict |
| `TKT-413:231-233` | `TKT-413:274-276` | conference-page residual |
| `TKT-410a:27` | `TKT-410a:25` | R3 — tagged `clientmessage` variants including `produce` |
| `endpoint.rs:312-323` | `endpoint.rs:318-326` | `ServerMessage::Join` variant and its fields |
| `endpoint.rs:226-262` | `endpoint.rs:240-265` | `ClientMessage` enum including `Produce.kind` |

### D1a — fail-closed Provider classification (supersedes D1's Provider clause; corrects the Deferred org-admin row)

**Chosen: option (b) — state the exposure and add a fail-closed bar.** `provider_id` is returned to any entitled reader (`apps/gateway/src/booking/booking.controller.ts:468`, `TKT-413:232`), so org-admin/platform-admin entitled readers **do** carry it — the earlier Deferred row's claim that they carry neither id was false and is corrected below. D1's "`provider_id` ⇒ Provider" branch is therefore superseded by this rule:

- A caller is classified Provider only when the verified read yields `consumer_id` absent **and** `provider_id` present **and** the caller's verified entitlement role is the booked Provider. No join emit and no mint attempt for an entitled org-admin or platform-admin reader even though their read contains `provider_id` (`TKT-413:302-305`, `TKT-413:421-424`).
- The fail-closed bar is enforced server-side at Core's presence verifier (`apps/core/internal/server/live_session_trigger.go:584-596`): its current `ProviderID == participantID || ConsumerID == participantID` two-operand check is narrowed by addition so the operand's party must match the verified caller role. This closes the fail-open path without changing the read shape or adding a wire field. The ADR-039a D5 paired-party residual stays owned by ADR-052 Deferred row 2; D1a narrows only the role dimension and does not pre-empt that handoff.
- **Neither id present ⇒ refusal**: no `bookingRead`, no `consumerBookingRead`, no join emit, no mint attempt, no tile (TKT-413 R3, `TKT-413:29-31`). `?role=consumer` remains a **test-seam-only hint with no identity authority** — it never supplies an id, a role decision or an admission decision; the suppression at `apps/web/src/app/session/[roomId]/page.tsx:833` stays byte-identical.
- **Reasoning:** option (a) — a new server-derived caller-participant carrier paired with `provider_id` — would invent a wire field that Q8 explicitly assigns to a separate booking/gateway handoff (`TKT-413:421-424`), and no ticket owns it. Option (b) is the smallest fail-closed rule, expressible at bytes that already exist (the verified read and Core's verifier). **New exposure stated:** any entitled reader can observe `provider_id`; bounded by the role-and-row refusal above and by ADR-039a D1's role-gated `consumer_id` (`apps/gateway/src/booking/booking.controller.ts:474`).

### D2a — owner peer identity is a socket fact, never a client field (supersedes D2's owner-alias clause)

`owner_peer_id` is `PeerIdentity.peer_id`, copied from the ticket `sub` into socket extensions at `apps/signal/src/rtc/signaling/endpoint.rs:441-446` and read from the extension at `apps/signal/src/rtc/signaling/endpoint.rs:580`; it travels through `apps/signal/src/rtc/signaling/endpoint.rs:593-595` into `handle_client_message` (`apps/signal/src/rtc/signaling/endpoint.rs:959-964`) and into `authorize_publish` (`apps/signal/src/rtc/authorize.rs:289-295`) before `record` (`apps/signal/src/rtc/authorize.rs:204-209`). `ClientMessage::Produce` carries only `transport_id`, `kind`, `rtp_parameters` (`apps/signal/src/rtc/signaling/endpoint.rs:240-265`, `:1044-1048`); **no owner id and no alias is added to any client payload**. The negative fixture required: a `produce` payload that tries to select an owner or alias is refused and cannot appear as an advertised owner — D2's `alias_for` result is derived only from the socket-authenticated peer id.

### D3a — server-retained kind (supersedes D3's `kind` clause)

`ProducerRegistry` is `HashMap<ProducerId, (String, String)>` (`apps/signal/src/rtc/authorize.rs:164-166`), `producers_in_room` returns only ids (`apps/signal/src/rtc/authorize.rs:195-201`), `PublishGrant.producer` is dropped after the ack (`apps/signal/src/rtc/signaling/endpoint.rs:1060-1064`), and the Produce ack echoes the **client-supplied** `kind` (`apps/signal/src/rtc/signaling/endpoint.rs:256`, `:1044-1048`; pinned contract `TKT-410a:25`). D3's wire `kind` therefore had no carrier. By addition:

- `record` stores a server-retained value shape `{ tenant, room, owner_peer_id, kind }` in place of the two-string tuple; `kind` is read from the registered producer's `Producer.kind()` during `authorize_publish` (`apps/signal/src/rtc/authorize.rs:289-295`, producer creation at `:298-315`), never from `ClientMessage::Produce.kind`.
- The `room:producers` wire `kind` comes only from that server-retained value. **Fail-closed:** a producer whose retained `kind` is absent is omitted from the snapshot (no id, no tile), never emitted with a client-echoed value.
- `tenant_room_of` and `authorize_consume`'s `CrossRoom` gate are adapted to the new value shape without weakening the comparison; ADR-039/039a bytes stay untouched.

### D4a — removal trigger, clearing emit and empty-set scope (supersedes D4's "no emit on empty" clause)

`rg -n forget apps/signal/src -g '*.rs'` returns **only** the definition (`apps/signal/src/rtc/authorize.rs:212-214`): zero call sites. `dispose_peer` closes transports and leaves the room (`apps/signal/src/rtc/signaling/endpoint.rs:1179-1200`) but never forgets producers. By addition:

- **Exact removal trigger:** after `state.room_lifecycle.leave(tenant_id, room_id, peer_id)` succeeds inside `dispose_peer` (`apps/signal/src/rtc/signaling/endpoint.rs:1179-1200`), for every producer whose retained `owner_peer_id` is that peer in that `(tenant, room)`, call `forget` (`apps/signal/src/rtc/authorize.rs:212-214`) and emit one updated snapshot through the port. A failed leave forgets nothing.
- **Empty-set scope:** D4's "no emit on empty" applies **only to join**, matching `build_peer_set` (`peer_discovery.rs:140-152`). On removal an explicit **clearing snapshot** `{ room_id, producers: [] }` is emitted (a tombstone, not silence).
- **Web rule:** on any `room:producers` snapshot, aliases absent from the snapshot are removed from `remoteParticipants`; the clearing snapshot therefore clears a departed tile instead of leaving `stream: null` behind.
- **Hermetic fixture:** after a peer disposes, the departed `producer_id` is absent from the next snapshot and the corresponding tile is removed; no venue, port or service start.

### D5a — port reaches the Produce arm (supersedes D8's unnamed emit path)

`handle_client_message` receives only `state`, `tenant_id`, `room_id` and `message` (`apps/signal/src/rtc/signaling/endpoint.rs:959-964`); it has no SocketRef, no port and no peer id. By addition: thread `&dyn ProducerDiscoveryPort` — a sibling of `PeerDiscoveryPort` (`apps/signal/src/rtc/signaling/peer_discovery.rs:161-168`) — into `handle_client_message` from its socket handler (`apps/signal/src/rtc/signaling/endpoint.rs:593-595`), and emit the full snapshot inside the Produce arm **after a successful publish** (never on the error branch), with the removal emit from D4a sharing the same port. Rejected alternative: emitting only in the socket closure after the ack — the closure does not hold the publish grant and cannot distinguish the success and error branches.

### D6a — web consumption seam (supersedes the absent web half of D5/D6)

The web half had zero named change sites. The verified seam is carried by addition; none of it crosses the byte-frozen `apps/web/src/app/session/[roomId]/page.tsx:726-851` block (which includes the `:833` suppression):

- **Derivation site:** `apps/web/src/app/session/[roomId]/page.tsx:1862-1866` and `:1878-1882` — derive the role from one memoized verified booking read and pass it with both `bookingRead` and `consumerBookingRead`. The read is `BookingView` at `apps/web/src/lib/booking/api.ts:170-174` and `getBooking` at `:324-329` (`consumer_id` is absent unless ADR-039a D1 emitted it; `provider_id` is present for every entitled reader). Fail-closed when neither id is present (D1a). `?role=` stays a test-seam hint with no identity authority. TKT-413 AC5 at `TKT-413:185` pins the real-track assertion.
- **Media-plane bodies, not exports:** the method bodies of `MediaPlane` (`apps/web/src/lib/rtc/media-negotiation.ts:294-309`) and `MediaPlaneOptions` (`:311-323`) may change; **no `^export ` line changes** and `apps/web/src/lib/rtc/device.ts` stays byte-identical (TKT-413 AC3 byte guards at `TKT-413:178-180` are preserved by addition, not rewritten).
- **Transport seam:** widen `MediaTransportLike` (`apps/web/src/lib/rtc/transport.ts:99-104`, unfrozen) with a `produce` event listener — mandatory, because mediasoup-client throws `no "produce" listener set into this transport` (`Transport.js:327-328`).
- **Track to tile:** `new MediaStream([consumer.track])` behind an injected `mediaStreamFactory` on `CallScreenDeps` (`apps/web/src/app/session/[roomId]/page.tsx:135-181`), attached at `apps/web/src/components/call/VideoTile.tsx:48-51` via `srcObject`. The fixture asserts the **track at `srcObject`** and prints `LATE_JOINER_TILE=1` once; jsdom has no `MediaStream` constructor, so the fake factory returns a structural stream (`apps/web/src/app/session/room-real-participants.spec.tsx:188-192`).
- **Two modes:** production uses the injected real factories and socket; the hermetic suite injects fakes through `CallScreenDeps` (`apps/web/src/app/session/[roomId]/page.tsx:135-181`). Precedent: the two-tree in-memory bus fixture at `apps/web/src/app/session/room.callscreen.spec.tsx:195-235`. No venue, port, service start or production media device.

### D7a — R4 wording (supersedes D7's "a carrier-derived Consumer")

The allowed Consumer is **a Consumer whose role came from the verified booking read (D1/D1a) and whose tile came from a verified carrier** (`room:producers` cross-checked against the pinned `room:peers` set), carrying a real media track. `room:producers` **never derives role** — it carries producer ids, aliases and server-retained kind only. The explicit `?role=consumer` alias-only test-seam tiles stay suppressed, and ADR-039/039a plus TKT-410 R3 pinned bytes are untouched; ADR-039a is not reopened.

### D8a — log scoping (supersedes D8's unscoped "no log line carries a producer id, peer id or tenant id")

The rule is scoped to the **new emit path**: `room:producers` is not logged and its payload carries no tenant id, sub, peer id, ticket, credential, SDP/ICE or rtp parameters. The existing `AuthorizationError::CrossRoom` diagnostic (`apps/signal/src/rtc/authorize.rs:91-105`) passed to `debug_cause` at `apps/signal/src/rtc/signaling/endpoint.rs:1088` is **not changed**; it remains gated by the production-refusal seam at `apps/signal/src/rtc/signaling/debug_cause.rs:56-60` (`debug_fatal_reason` refuses boot for `(true, true)`), so raw causes and stacks cannot ship in production. No new log statement is added by this decision.

### Deferred correction (by addition; supersedes the earlier org-admin/platform-admin row)

The earlier Deferred row stating that org-admin/platform-admin entitled readers "carry neither `consumer_id` under ADR-039a D1 nor the booked `provider_id` path" is **false** and is superseded by this row; its bytes stand.

| Item | Owner | What it blocks | Trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| Strict `caller_role` carrier and role-and-row mint narrowing for org-admin/platform-admin entitled readers — those readers **do** receive `provider_id` (`apps/gateway/src/booking/booking.controller.ts:468`) and lack `consumer_id`; D1a's fail-closed refusal is the interim rule | `security` + `backend-lead` (Core verifier and gateway projection) | Widening role derivation to entitled non-participants; not needed for the 1-1 booking flow | Product ruling plus a reviewed lettered amendment; ADR-039a is not reopened and no agent sets `accepted` |

### Round-1 enforcement surfaces (by addition)

- **Fail-open closure** — hermetic Core fixture: an org-admin/platform-admin caller with `provider_id` in hand is refused at `live_session_trigger.go:584-596`; a Provider and a Consumer succeed. Owner `backend-lead` + `security`, owed by the follow-up ticket.
- **Owner/kind carrier** — negative Signal fixture: a `produce` payload carrying an owner id or alias is refused; every advertised `kind` equals the registered producer's kind. Owner `backend-lead`.
- **Removal and tombstone** — Signal fixture: after `dispose_peer`, the departed id is absent from the next snapshot and the removal emits an explicit empty snapshot; web fixture: absent aliases are removed from `remoteParticipants`. Owner `backend-lead` + `frontend-lead`.
- **Web seam** — `LATE_JOINER_TILE=1` fixture asserts a real track at `srcObject`, with no `^export ` change and `device.ts` byte-identical. Owner `frontend-lead`.
- **Anchor drift** — `node scripts/gate-adr-anchor-check.mjs docs/adr/ADR-053-producer-advertisement-carrier.md` (the path is the ADR itself) exits 0 on every resubmission. Owner `architect`.

## Round-2 review fold (by addition, 2026-11-28)

Round **2 of 10**. `backend-lead` returned **ACCEPT, grade A** on the Signal buildability half and `frontend-lead` returned **ACCEPT, grade A** on the web-consumption / R4-reconciliation half, both with `NONE ×0` blocking items. `security` returned **REQUEST-CHANGES, grade C** on the security half with **EXPRESS ×1 blocking** and **REACH ×1 non-blocking**. The overall grade is the lowest half — `C` — so the `B−` floor is **still not cleared**: no promotion, no `reviewed`, no `accepted`, no implementation dispatch. Their dated verdicts and evidence summaries are appended to `## Review record`; every repair below is an addition that names what it supersedes.

### D1b — fail-closed party binding at the Core mint (supersedes D1a's verifier placement and its "expressible at bytes that already exist" claim)

**The blocking EXPRESS finding.** D1a pinned the org-admin/platform-admin bar at `apps/core/internal/server/live_session_trigger.go:584-596`, but that verifier takes only `(ctx, tenantScope, sessionID, bookingID, participantID)` — there is no role or party operand. `apps/core/internal/session/service.go:72-77` holds `ProviderID`/`ConsumerID` without a role, and the closed carriers `apps/core/internal/server/live_session_trigger.go:419-427` and `apps/core/internal/session/workflow.go:115-121` carry exactly one opaque `participant_id`. The D1a sentence at `ADR-053:180` is **withdrawn as operative** (it stands as history); its Reasoning claim that option (b) is "expressible at bytes that already exist" is **qualified**: the verified role exists only in the Core mint claims, not at the presence verifier.

**Operative pin — the exact fail-closed rule.** In `IssueSessionTicket` (`apps/core/internal/server/auth_grpc_join_ticket.go:124-149`), Core already validates the bearer and reads the verified claims, whose role set is checked as a closed set at `:163-178` (`claims.Roles` at `:166-167`); the request's `peer_id` is read at `:136` and becomes the ticket `sub` at `:230`. By addition:

- The presented `peer_id` **must be bound to the verified caller's booked party**: a caller whose verified role is Provider must present the booking row's `provider_id`; an owning Consumer (ADR-039a D1's role-and-row condition) must present the booking row's `consumer_id`.
- Mint **fails closed** when no such binding exists — no matching booking row, absent or unknown role, role/party mismatch, or an entitled org-admin/platform-admin role — using the standing denial (`grpcAuthDenied`, unchanged); no `sub` is minted at `:230`. No new claim, no new wire field, no change to join-ticket signing or the 401 envelope.
- The **enforcement fixture is repointed** from `apps/core/internal/server/live_session_trigger.go:584-596` to the Core mint at `apps/core/internal/server/auth_grpc_join_ticket.go:136,163-178,230`: an org-admin/platform-admin caller holding `provider_id` is refused, a Provider presenting `provider_id` and an owning Consumer presenting `consumer_id` succeed, and a mismatched party is refused. The presence verifier's existing byte-exact check is untouched.
- The **browser rule stays defense-in-depth only, never the trust root**: the D1a web refusal (both ids absent / test-seam-only `?role=`) remains a UI-side guard; Core's mint is the authority.
- **ADR-052 handoff (named, not edited):** this narrows the paired-party residual recorded in ADR-052 Deferred row 2, whose lettered-amendment owner is `architect`; trigger — the product/paired-party ownership ruling, after which that owner cuts the lettered amendment. ADR-052's bytes are untouched here, and no agent sets `accepted`.

### D5b — peer id reaches the Produce path (supersedes the inexpressible "travels through" claim at `ADR-053:186`)

**Chosen: add the peer-id argument (security's first option).** The socket handler closure `apps/signal/src/rtc/signaling/endpoint.rs:573-598` already reads `PeerIdentity` from extensions at `:580`; today it calls `handle_client_message(&state, tenant_id, room_id, message)` (`:593-595`), whose signature at `:959-964` has no peer id, and D5a threads only `&dyn ProducerDiscoveryPort`. By addition: pass the socket-authenticated `peer_id` from that closure into `handle_client_message` (`apps/signal/src/rtc/signaling/endpoint.rs:959-964`), forward it to `authorize_publish` (`apps/signal/src/rtc/authorize.rs:289-295`) and have `record` (`apps/signal/src/rtc/authorize.rs:204-209`) store it as the retained `owner_peer_id` for D2a/D3a. The port travels on the same call path (D5a); **no client payload field is added** (`ClientMessage::Produce` stays closed).

**Reasoning:** D2a already establishes that the owner identity is a socket fact and D5a already threads the port through this exact closure, so adding the peer id there is the smallest change that makes the `ADR-053:186` claim true. Withdrawing the sentence would lose a correct rule and force a second D2a repair. The original sentence stands as pre-fix history; D5b is the operative threading path.

### Non-blocking notes carried from the two ACCEPTs

- **`backend-lead` MECHANIC placement note (implementation note, D4a unchanged).** `apps/signal/src/rtc/signaling/endpoint.rs:1179` — `dispose_peer` — is synchronous, and D4a's emit is asynchronous. Place the async snapshot emit in `dispose_peer`'s async callers, gated on `PeerDisposal.room.is_ok()` (`apps/signal/src/rtc/signaling/endpoint.rs:1166`); keep the synchronous `forget` inside `dispose_peer`. No rule changes — this is where the already-accepted removal rule is wired.
- **`frontend-lead` boundary disclosure (D1a, accepted half).** The org-admin/platform-admin clause is enforced Core-side at the mint (D1b), not by a web entitlement carrier; the browser never infers those roles and its refusal remains defense-in-depth. This matches D6a's `?role=` test-seam-only boundary and D7a's wording.

### Deferred addition (by addition; extends the round-1 Deferred row without rewriting it)

| Item | Owner | What it blocks | Trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| ADR-052 Deferred row 2 paired-party residual, now narrowed by D1b at the Core mint | `architect` owns the lettered amendment; `security` + `backend-lead` own the ruling | A wider party-binding change than D1b (e.g. both-party entitlement); nothing in this ADR's 1-1 booking flow | Product/paired-party ownership ruling; ADR-052 is not edited in this fold and `accepted` is the user's alone |

### Round-2 enforcement surfaces (by addition)

- **Core mint party binding** — hermetic Core fixture at `auth_grpc_join_ticket.go:136,163-178,230` (repoints the round-1 `live_session_trigger.go:584-596` fixture); owner `backend-lead` + `security`.
- **Owner-identity reach** — Signal fixture: the retained `owner_peer_id` equals the socket-authenticated peer id and no client payload can select it; owner `backend-lead`.
- **Async emit placement** — the removal snapshot is emitted from the async callers only on `PeerDisposal.room.is_ok()`; owner `backend-lead`.
- **Web boundary** — `LATE_JOINER_TILE=1` fixture keeps the browser rule as defense-in-depth, with Core-side refusal proven independently; owner `frontend-lead`.
- **Anchor gate** — `node scripts/gate-adr-anchor-check.mjs docs/adr/ADR-053-producer-advertisement-carrier.md` exits 0 with zero findings on this folded text; owner `architect`.

## Superseded by ADR-022d (by addition, 2026-11-28)

**This document is SUPERSEDED by [ADR-022d-producer-advertisement-carrier](./ADR-022d-producer-advertisement-carrier.md)** under the user's ruling: `room:producers` is a verdict-level amendment to the accepted ADR-022 (WebRTC SFU signaling family), not a standalone architecture. All operative rules, review verdicts, review rounds and gates now live in ADR-022d; the index row there is the one to consult. This file is retained byte-identically as landed history — no earlier header, Decision row, Review-record row, Deferred row or enforcement surface was rewritten or deleted by this note, and prior `ADR-053` self-references in it stand as history that resolves to ADR-022d. Nothing in this note promotes either document: ADR-022d is `draft`, no reviewer ACCEPT was filed by the author, and `accepted` remains the user's decision alone (`docs/adr/README.md:13`).
