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

Append one row per review round; the verdict cell carries the grade and the half, and the disposition cell begins with the round's class token (`DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE`, with count). The cap is **10 rounds, hard** — an ADR that has not reached ACCEPT within 10 rounds is not promoted; the author records the class ledger and escalates to the user.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Cut a standalone ADR for the producer-advertisement wire contract and the verified role derivation, scoped to TKT-413's Q1/Q2/Q4 | TKT-413 R7 (`TKT-413:41-48`) makes the two carriers a possible architecture prerequisite and its open questions explicitly block dispatch (`TKT-413:263-279`); the contract spans Signal, gateway read and web, so no single implementation lane may invent it. | Folding the choice into a dev ticket (would leave the wire contract to the implementer) / editing TKT-413's ACs here (foreign scope and no AC is ticked or rewritten) / reopening ADR-039a (byte-frozen consumed contract). |
| 2026-11-28 | Use a new closed `room:producers` event rather than the Join ack or `room:peers` | The Join ack and `room:peers` are both pinned (`TKT-410a:23-24`, `TKT-410:25`, `TKT-413:32-34`); the producer set can also change after join, so a snapshot event is the only carrier that is both current and contract-safe. | Join-ack field (ack drift in `readJoinMediaAck` and stale after join) / `room:peers` field (violates R3/R4) / client guessing (fails `authorize_consume`, `authorize.rs:337-347`). |
| 2026-11-28 | Derive role from `consumer_id` else `provider_id`, fail-closed, never from `?role=` | Both values are already on the verified booking read with different gates (`booking.controller.ts:468,474`; `ADR-039a:46`); the booked link sets no `?role=` (`TKT-413:189-190`), so a URL hint cannot be a production identity. | URL `?role=` (unverifiable, violates TKT-413 R3) / a new strict `caller_role` carrier for org-admin/platform-admin (deferred: needs a product ruling and a lettered amendment). |
| 2026-11-28 | Narrow TKT-410 R4/AC24 by addition: alias-only tiles stay Provider-only, a carrier-derived Consumer with a real-media tile is allowed | The investigation shows R4's suppression branch unreachable in production (`TKT-413:178-180`) while the user's scope ruling demands real two-way media (`TKT-413:125`); Q4 (`TKT-413:274-276`) records the contract question as owned by the ticket's lane. | Rewriting R4/AC24 in place (byte-frozen seam, and TKT-413's amendment protocol owns the bar) / allowing `?role=consumer` alias-only tiles (unverified identity) / declaring the missing tile intended (contradicted by the production carrier evidence). |
| 2026-11-28 | `ProducerDiscoveryPort` as a sibling of `PeerDiscoveryPort`, fake explicit opt-in and refusing production | `peer_discovery.rs:161-168` already proves the two-mode seam and TKT-410 R8 (`TKT-410-live-session-peer-discovery.md:30`) requires hermetic proof with no venue; a dev fake that can serve prod is a data-loss hazard. | In-memory-only implementation (no production mode) / `if env == "dev"` branches in the emit logic (no seam, untestable) / logging snapshots for diagnostics (would put ids on the wire's paper trail). |
