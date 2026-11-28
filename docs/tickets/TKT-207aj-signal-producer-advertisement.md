<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207aj — Signal producer advertisement (`room:producers`) for late joiners

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, architecture
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-lead (lead/review, pending); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (static/QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Signal advertises the authoritative in-room producer set to a late joiner through
one closed server-initiated `room:producers` event, with an opaque tile alias,
server-retained track kind and a deterministic full snapshot. The pinned
`room:peers` payload and Join ack stay byte-identical, and the whole path is
provable by hermetic Rust fixtures on an in-memory fake port with no venue,
service start or credential.

## Requirements

- **R1 — Closed carrier.** The only new wire surface is a server-initiated
  event named `room:producers` whose payload is exactly
  `{room_id, producers:[{alias, producer_id, kind}]}` with `kind` in the closed
  two-value set `audio`/`video`. No extra key, no tenant id, sub, peer id,
  ticket, credential, SDP/ICE candidate or rtp parameter is ever emitted.
  Supersedes: none (implements accepted [ADR-022d](../adr/ADR-022d-producer-advertisement-carrier.md) D3, which is consumed byte-for-byte).
- **R2 — Authoritative operands.** Every emitted `producer_id` comes only from
  `producers_in_room(tenant, room)`; every `alias` comes only from the new
  `alias_for(tenant, room, peer_id)` lookup on the owner peer recorded at
  Produce time; `kind` is server-retained, never echoed from a client payload.
  A producer with no owner peer, or an owner with no alias in that room, is
  omitted rather than emitted with a guessed or empty alias. Supersedes: none.
- **R3 — Full deterministic snapshot.** Each emit carries the complete set,
  sorted and deduplicated by `(alias, producer_id)`. The snapshot is emitted on
  join and after each successful Produce; no delta event and no partial
  snapshot. Supersedes: none.
- **R4 — Tombstone on removal.** A producer removal emits a clearing snapshot;
  when the last producer leaves the room the emit carries an empty
  `producers` array so the client can drop the stale tile. This is the explicit
  empty-set tombstone accepted with ADR-022d and narrows that ADR's general
  "no emit on an empty snapshot" rule for the removal path only.
  Supersedes: [ADR-022d](../adr/ADR-022d-producer-advertisement-carrier.md) D4 empty-set rule, via the 2026-11-28 user acceptance record (authorizer `user`, HEAD `47221241`).
- **R5 — Byte-frozen surfaces.** The `room:peers` emit and the Join ack stay
  byte-identical: no new field on either, no new `ServerMessage` variant, no
  change to join-ticket signing, the auth envelope or the 401 path.
  Supersedes: none.
- **R6 — Two modes behind a port.** A `ProducerDiscoveryPort` sibling of
  `PeerDiscoveryPort` owns `emit_producer_snapshot(room, payload)`. The
  in-memory fake is the dev/test default behind explicit opt-in and refuses to
  boot when the environment is production; the real mode emits through
  socket.io. No snapshot, producer id, peer id or tenant id is written to any
  log line. Supersedes: none.
- **R7 — Final authorization gate unchanged.** `authorize_consume` remains the
  final admission authority; a forged, stale or cross-room producer id is
  refused there. No client-supplied id is accepted as authoritative by the
  emitter. Supersedes: none.
- **R8 — Hermetic proof.** Every acceptance bar runs without a database, port,
  credential, service start or venue; absent source files and absent tests make
  the bar fail, never pass. Supersedes: none.

**By addition (2026-11-28) — first-joiner publish deadlock requirements (user
ruling "why a new ticket??? this is supposed to be fixed by aj"; the fix belongs
in this ticket, not a new TKT-207an — no 207an ticket exists or was created):**

- **R9 — Publish on Join ack, carrier-independent.** The web half publishes the
  local verified tracks exactly once after a successful Join ack, on a path that
  does not require any `room:peers` or `room:producers` carrier event. A first
  joiner with an empty carrier must produce, or a second joiner has nothing to
  consume. Supersedes: none.
- **R10 — Publish once; no stub and no timeout extension.** Overlapping carrier
  events must not produce a local track twice; an idempotent in-flight guard
  makes the publish-once helper safe under re-entry. No fabricated stream, no
  placeholder tile and no extension of the existing join timeout may satisfy
  this requirement. Supersedes: none.
- **R11 — Byte guards inherited unchanged from TKT-207ai.** The `page.tsx:833`
  R4/AC24 suppression, the AC15 normalized guard (baseline `726,852` with the
  `stream: null` line normalized out versus worktree `726,851`), the `^export `
  lines of `apps/web/src/lib/rtc/media-negotiation.ts` and every byte of
  `apps/web/src/lib/rtc/device.ts` stay identical to baseline
  `380a3a98788f32b61d9108b0ec1a068557b5300b`. Supersedes: none.

## Background / context

Accepted [ADR-022d](../adr/ADR-022d-producer-advertisement-carrier.md) D2–D9
settles the wire contract; its 2026-11-28 acceptance record names the Signal
advertisement half as a follow-up implementation ticket cut after acceptance.
Parent: [TKT-207](TKT-207-live-session-connect.md). The late-joiner symptom,
reproduction and investigation are recorded in
[TKT-207ai](TKT-207ai-late-joiner-remote-tile.md), which the user's 2026-11-28
ruling narrowed to the web slice only. This ticket owns the Signal half that
207ai explicitly hands off: `ProducerRegistry::producers_in_room` already holds
the authoritative ids (`apps/signal/src/rtc/authorize.rs:195-201`) but is never
advertised, and `room:peers` (`apps/signal/src/rtc/signaling/endpoint.rs:483-497`)
is the only server-initiated room event today. The Core-mint half of the same
ADR is owned by [TKT-207ak](TKT-207ak-core-mint-party-binding.md); neither
sibling's ACs gate this ticket's close.

**By-addition ownership correction (2026-11-28):** the clause above naming
[TKT-207ak](TKT-207ak-core-mint-party-binding.md) as owner of the Core-mint half
is superseded. The 2026-11-28 user ruling withdrew ADR-022d's mint rules as
operative (commit `8e6958011`), and TKT-207ak is `closed` as superseded; no mint
work is in this ticket's scope. This ticket owns only the Signal advertisement
half. The landed clause stays byte-identical as history.

## Scope

- **In scope:**
  - Signal `ProducerRegistry` owner-peer record and server-retained kind,
    `PeerAliasRegistry::alias_for`, the `ProducerDiscoveryPort` sibling, the
    closed `room:producers` event, its join/Produce emit and removal tombstone,
    and the hermetic Rust fixtures that prove each rule.
- **Out of scope / non-goals:**
  - Web consumption, `consume` wiring and tile rendering (owned by TKT-207ai).
  - Core mint, booking-read port threading and subject→party resolution (owned
    by TKT-207ak).
  - **By-addition scope correction (2026-11-28):** the "Core mint ... (owned by TKT-207ak)" bullet above is superseded — the mint half was withdrawn by the 2026-11-28 user ruling, TKT-207ak is `closed` as superseded, and no mint work is in this ticket's scope; this ticket owns only the Signal advertisement half.
  - Any change to `room:peers`, the Join ack, join-ticket signing, the auth
    envelope, the 401 path, `authorize_consume`, or ADR-039/039a.
  - Live-venue e2e proof (TKT-207g), conference-page parity and display names.
- **Interface boundary:** this ticket owns the emitting half of `room:producers`
  and the two registry changes that feed it. TKT-207ai owns the consuming half
  (cross-check against the pinned `room:peers` set and `consume` call) against a
  fake socket that injects the carrier this ticket defines; no AC here depends
  on that ticket's code landing.

**By-addition scope ownership correction (2026-11-28):** the landed clauses above
that name web consumption as TKT-207ai's slice stay byte-identical as history but
are superseded as operative scope for the first-joiner publish defect. The user
ruled that this defect is "supposed to be fixed by aj", so this ticket now owns
**two halves**: (1) the original Signal carrier half (the `room:producers`
emitter, registries and port already cut above), and (2) the **WEB publish
trigger** — publishing local verified tracks once after the Join ack, independent
of any carrier event, with the carrier listeners reduced to consuming remote
producers only. The consuming/tile-rendering work already delivered in TKT-207ai
is not reopened; only the web publish-trigger path is added here. The earlier
"out of scope / non-goals" bullet naming TKT-207ai as owner of web consumption
is withdrawn as operative for that publish trigger only. No Core mint binding,
subject→party resolution, booking-read port or ADR-022d mint rule is in scope —
that half was withdrawn by the 2026-11-28 user ruling and TKT-207ak is closed.

## Reproduction

Not applicable — this is a feature ticket cutting a new wire contract, not a
defect reproduction. The defect reproduction that motivates it is recorded in
TKT-207ai `## Reproduction`; the negative case this ticket must prevent is a
client-guessed producer id, asserted by AC7.

## Implementation details

- `apps/signal/src/rtc/authorize.rs:204-209`: extend `record` to retain the
  socket-derived owner peer id and the server-known mediasoup kind; the owner
  id comes from the socket extension, never a client payload. `forget` is
  called from the peer-disposal path (`apps/signal/src/rtc/signaling/endpoint.rs`
  disposal callers, gated on `PeerDisposal.room.is_ok()`), while the async
  clearing emit lives in those async callers, not inside the sync disposal
  function.
- `apps/signal/src/rtc/signaling/peer_discovery.rs:95-136`: add
  `alias_for(tenant, room, peer_id)` on the same `(tenant, room, peer)` key that
  `insert` writes; reuse the existing sorted/deduped snapshot logic at
  `:118-136`. The new port is a sibling of `PeerDiscoveryPort` at `:161-168` and
  owns `emit_producer_snapshot(room, payload)`.
- `apps/signal/src/rtc/producer_discovery.rs` (new) owns the closed payload
  struct and snapshot builder. Source of ids is `producers_in_room`
  (`authorize.rs:195-201`); alias source is `alias_for`; no other path may
  contribute a producer. The final gate stays `authorize_consume`
  (`authorize.rs:327-363`).
- Byte guards: `room:peers` emit at `endpoint.rs:483-497` and `ServerMessage::Join`
  at `endpoint.rs:318-326` are frozen; the older `:838-846` anchor in landed ADR
  prose is historical and is not operative.
- Test seam: `apps/signal/src/rtc/producer_discovery.rs` carries
  `#[cfg(test)] mod tests` with exactly the six functions named in the ACs
  below, each printing its marker line. The fake port is constructed in the
  fixture; production boot with the fake is a fatal refusal before the listener
  starts. No DB, port, credential or service start is used by the suite.
- Consumed interface boundary: the accepted ADR's `alias_for` + owner-peer
  `record` contract is owned and built by this ticket; TKT-207ai consumes only
  the resulting `room:producers` carrier through a fake socket. No contract
  decision is left to the implementer.
- **By-addition module registration (N1):** declare the sibling module in
  `apps/signal/src/rtc/mod.rs:39-44` as `pub mod producer_discovery;` alongside
  `pub mod authorize;` … `pub mod worker;`. At HEAD that declaration is absent;
  without it the AC1–AC8 test path `rtc::producer_discovery::tests::*` cannot
  resolve, so every fixture-based AC fails closed until the module is registered.

**By-addition implementation-details pin (2026-11-28, web publish trigger):**

- Define a publish-once helper `publishLocalTracksOnce` in
  `apps/web/src/app/session/[roomId]/page.tsx` and invoke it (`void
  publishLocalTracksOnce()`) inside the `joined` async block immediately after
  the successful Join ack (`awaitJoinAck` at `:858`) and before the
  `room:producers` listener is installed (`:1056`). The helper carries an
  idempotent in-flight/`published` guard so overlapping carrier events cannot
  publish the same local track twice (R10); it publishes only tracks obtained
  from the real preview stream, never a fabricated stream.
- After this change the `room:peers` and `room:producers` listeners
  (`:1054`, `:1084`) only feed remote producers into the carrier drain — the
  local `media.publishTrack` loop is no longer gated on
  `pendingProducers.length > 0` at `:979-1000`. A first joiner with an empty
  carrier therefore produces anyway.
- Every web edit lands **outside** the byte-guarded range `page.tsx:726-851`:
  line 833, the AC15 normalized guard, the `^export ` lines of
  `media-negotiation.ts` and all of `device.ts` stay byte-identical (R11). No
  edit to `apps/web/src/lib/rtc/device.ts` and no edit to any `^export ` line
  of `apps/web/src/lib/rtc/media-negotiation.ts`; the `joinAckChannel` buffering
  at `media-negotiation.ts:643-677` is consumed as-is, not changed.

## Plan

1. Verify the cited source bytes at the current HEAD and record the six
   fixture names before editing.
2. Add the owner-peer/kind record fields, `alias_for`, the port and the closed
   snapshot builder; wire join/Produce emit and the removal tombstone through
   the port.
3. Add the six hermetic Rust fixtures; run every AC bar verbatim and paste
   outputs into `## Verification`.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped
   suite with coverage (`go test ./... -coverprofile=coverage.out`,
   `go tool cover -func=coverage.out`), run static analysis
   (`go vet ./...`), and **have the team lead perform the code review** —
   seven criteria, `A` floor, grade + per-criterion findings recorded in
   `## Audit`. (For this Rust slice the scoped equivalents are
   `cargo test -p signal` and `cargo clippy -p signal`; the gate sequence is
   unchanged.)
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict +
   commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Cut the Signal half as its own lettered child of TKT-207 instead of landing it inside TKT-207ai | The user ruled "cut two more 207 children; narrow this one": TKT-207ai is the web slice only, and the Signal advertisement and Core mint are separate lanes with separate close bars. One ticket, one lane, one close bar; no AC of this ticket waits on either sibling. | Widening TKT-207ai would recreate the unowned cross-team handoff and make its web ACs depend on two foreign codebases; a plain numeric ticket would break the 207 family numbering. |
| 2026-11-28 | Use a closed new server-initiated `room:producers` event, not a Join-ack field or a `room:peers` field | Both existing surfaces are byte-frozen (TKT-410 R3, TKT-410a R1/R2, accepted ADR-022d D6), and a late joiner's producer set can change after join, so a one-shot ack would be stale by construction. | Join-ack field (parser drift and stale after join), `room:peers` field (violates the byte guards), client enumeration (fails `authorize_consume`). |
| 2026-11-28 | Emit an explicit empty `producers` array on removal-to-empty despite the ADR's general no-empty-emit rule | The accepted ADR's acceptance record names the "explicit empty-set tombstone" as part of the accepted scope; without it a client that already received a snapshot keeps a stale tile after the last producer leaves. R4 records the narrow supersession with an owner and reason. | Silent no-emit (stale tile), a delta removal event (new wire shape and ordering hazards), reusing `room:peers` (byte drift). |
| 2026-11-28 | Thread the emit through a `ProducerDiscoveryPort` sibling with an in-memory fake | `PeerDiscoveryPort` already proves the two-mode seam (`peer_discovery.rs:161-168`) and TKT-410 R8 requires hermetic proof with no venue. A fake that could serve production is a data-loss hazard, so opt-in and production refusal are part of R6. | In-memory-only implementation (no production mode), `if env == "dev"` in emit logic (no seam), logging snapshots (ids on the paper trail). |
| 2026-11-28 | Pin six named fixtures with marker lines instead of prose-only ACs | Draft pre-flight executes every AC bar mechanically; a bar with no exact command, no exit code or no positive file/test assertion is not checkable and is never dispatched. | Eyeball checks, venue-dependent tests, a single compound fixture that cannot isolate a failed rule. |
| 2026-11-28 | Fix pass 1 for the TKT-258 pre-flight HOLD: add AC9, AC10, the mint-ownership supersession notes, the module-registration pin and four Files-touched rows, all by addition | Lifecycle lane ACCEPTed; technical lane HOLDed with implementation-detail grade B (B− floor cleared) on two blockers and three non-blocking fixes. B1: AC5 hashed only `endpoint.rs:483-497`/`:318-326` while R5 freezes the `room:peers` payload whose `RoomPeers`/`PeerAlias` definitions live at `peer_discovery.rs:50-64` — AC9 adds that exact third hash comparison, superseding AC5 as the operative peer-payload guard with AC5 kept as history. B2: Background/Scope still named `closed` TKT-207ak as mint owner though the 2026-11-28 user ruling withdrew ADR-022d's mint rules as operative (`8e6958011`) — by-addition notes supersede those clauses; no mint work is in scope. N1: the AC1–AC8 path `rtc::producer_discovery::tests::*` cannot resolve without `pub mod producer_discovery;` in `rtc/mod.rs:39-44` — pinned. N2: the four other files this ticket edits are now listed. N3: AC6's `grep -cF 'refuse'` was self-fulfilled inside the file it checks — AC10 asserts the real `debug_cause.rs:56-60` seam plus the production-refusal fixture. Every fix is additive; no landed row, AC, decision row, section or Status line was rewritten. | Rewriting AC5/AC6 or the Background/Scope clauses (forbidden by addition-only, destroys landed history); promoting or dispatching the draft on an unfixed HOLD (pre-flight gate); widening scope to the withdrawn Core-mint half (TKT-207ak is closed; contract withdrawn); leaving the test-path module undeclared or the refusal seam self-asserted (bars would close green on absent seams); editing the README index (Status stays `draft`). |
| 2026-11-28 | **Promotion — draft → open on dual pass-2 pre-flight ACCEPT (PM cutter only; no implementation, dispatch, QA, close or push).** Verdicts at HEAD `b2418c6ef402f3da459845ea5673c36f8e858a43`: technical `backend-lead` ACCEPT, implementation-detail grade **A** (B− floor cleared); lifecycle lane ACCEPT with zero blockers, pass **2 of 10** (no letter issued by that lane, and none invented here). Pass 1: lifecycle ACCEPT, technical HOLD on B1 (operative `room:peers` payload byte guard missing — `peer_discovery.rs:50-64` `RoomPeers`/`PeerAlias` definitions were not hash-pinned) and B2 (Background/Scope still named `closed` TKT-207ak as Core-mint owner after the 2026-11-28 withdrawal), plus N1 (undeclared `pub mod producer_discovery;` at `rtc/mod.rs:39-44`), N2 (four unlisted files touched) and N3 (AC6's self-fulfilled `grep -cF 'refuse'` instead of the real `debug_cause.rs:56-60` seam). The additive fix landed at `b2418c6ef` (AC9 third byte guard, by-addition mint-ownership supersessions, N1 module-registration pin, N2 files-touched rows, AC10 real-refusal bar). Pass 2 re-read that HEAD: both read-only lanes ACCEPT. Executed evidence: AC5 and AC9 are GREEN verbatim (`OK` — `endpoint.rs:483-497` and `:318-326` hashes unchanged from `0129aa1d`; `peer_discovery.rs:50-64` hashes `a53a0a502a8d5cfc59ece450f74bc48ec7f409cd` on both sides against `0129aa1d6`); AC1–AC4, AC6–AC8 and AC10 are RED solely because `apps/signal/src/rtc/producer_discovery.rs` does not exist at this draft HEAD, which §2a of the promotion protocol expressly permits (every bar executable, none vacuous, only the deliverable absent) and does not make the ticket unpromotable. No ADR mint rule is operative: the 2026-11-28 user ruling withdrew ADR-022d D1b–D1e at `8e6958011`, TKT-207ak is `closed` as superseded, and no mint carrier or ADR acceptance gates this ticket. `Status: draft → open` and the README TKT-207aj status cell mirror in this same commit; all ten AC boxes stay unticked. **The flip does NOT authorize dispatch** — the build lane requires the user's explicit ruling; QA, the independent A-floor lead code review and close remain separate stages, and ADR acceptance stays user-only. | Two read-only lanes ACCEPT at one HEAD is the standing draft→open auto-promotion condition. Pass-1 blockers were folded by addition and never rewritten; each AC bar has an exact command, an expected outcome and fail-closed behavior on absent deliverables, so the §2a reds are expected pre-implementation, not promotion defects. The technical grade is a document grade above its floor; the lifecycle lane reported blockers rather than a letter. Promotion changes lifecycle state only — no build, no QA, no AC ticked, no dispatch, no ADR byte touched. | Promoting on the pass-1 HOLD rejected (both halves had to ACCEPT at one HEAD). Treating §2a absent-deliverable reds as blockers rejected: it would conflate "work not done" with "ticket not promotable". Dispatching an implementer, ticking any AC, claiming QA green or closing rejected — each requires its own ruling and gates. Editing ADR-022d or reopening the withdrawn mint half rejected — no ADR mint rule is operative and ADR acceptance is user-only. Rewriting landed rows or any README cell other than this ticket's status cell rejected — append-only and another lane's scope. Staging foreign paths rejected — never commit another lane's work. |
| 2026-11-28 | Amend THIS ticket to own the first-joiner publish deadlock rather than cut a new TKT-207an (no 207an exists and none was created) | USER RULING: "why a new ticket??? this is supposed to be fixed by aj". VERIFIED MECHANISM: `apps/web/src/app/session/[roomId]/page.tsx:969-977` drains `joinChannel.earlyRoomPeers` into `peerAliases` but never calls `applyProducerCarrier()`; the only `applyProducerCarrier()` call sites are `:1054` (`room:peers`) and `:1084` (`room:producers`); `:979-1000` publishes local tracks ONLY inside that helper and the loop returns when `pendingProducers.length === 0`. Signal emits `room:peers` during join BEFORE the Join ack (`apps/signal/src/rtc/signaling/endpoint.rs:591-625`), so the page's post-ack listener misses it and `joinAckChannel` only buffers it (`apps/web/src/lib/rtc/media-negotiation.ts:643-677`); Signal's `room:producers` join emit is skipped on an empty set (`apps/signal/src/rtc/producer_discovery.rs:165-175`), so the first joiner gets no carrier at all → it never publishes → the second joiner has nothing to consume. DISCLOSURE: the three `room:producers socket emit refused` records in the log are disconnect-time (closing socket), not the cause; full-log census shows `WS_CLIENTMESSAGE` count 0 — no real media has been published yet. Reasoning: one ticket, one lane, one close bar; the Signal carrier half is already landed here under `Refs: TKT-207aj`, so the web publish fix must land under the same footer and be re-reviewed together with it. | Emit an empty `room:producers` carrier from Signal on join (breaks the pinned no-empty-emit rule at `producer_discovery.rs:165-175` and R4's tombstone-only exception); publish from preview before Join (no verified Join ack, wrong room/session state, and it re-opens TKT-207ai's no-fabricated-stream pin); reopen TKT-207ai (already done — would re-litigate landed web bytes and cross its own close bar); cut a new TKT-207an (user explicitly rejected — no such ticket exists, none created). |
| 2026-11-28 | Consolidate the two page-level `room:peers` listeners into one ("Consolidate now in 207aj") and supersede AC14's page byte-guard halves with AC15 | USER RULING: "Consolidate now in 207aj". Consolidation commit `7d4545ca53c5c5033df7622a439fd6e0d776cef7` ("refactor(session): consolidate room:peers listeners into one", footer `Refs: TKT-207aj`) necessarily changes the page bytes: AC14's two page guards (old `page.tsx:833` hash beginning `c5812673` and normalized `726,851` hash beginning `f6e20958`) are now RED, while the `NO_DOUBLE_PUBLISH` fixture and the `^export ` / `device.ts` guards remain GREEN. The R4 suppression moved from `page.tsx:833` to `page.tsx:848` but is verbatim (`if (role !== 'provider') return;`); a single listener now serves both roles (alias feed for all; streamless alias-only tile Provider-only). Debug logs are intentionally retained per user ruling. AC15 pins the consolidated shape against the consolidation commit so the operative page byte guard matches the landed bytes. | Keep two listeners (rejected by the user's consolidation ruling); delete the R4 gate (would drop the Provider-only streamless-tile rule); edit the guarded bytes without supersession (would leave AC14's page halves falsely operative against changed bytes); delete the debug logs (rejected — user ruling retains them). |
| 2026-11-28 | Keep the seven `rtc-diag` browser diagnostics but make them production-silent, and pin AC16 as the final operative page byte guard against `72e9936cb50afc076bee65ce92dad82eeff0813b` | USER RULING "keep but prod-silent": the diagnostics are useful during local debugging, so removing them outright was rejected; shipping them unconditionally to a production console is noise with no diagnostic value there. Commit `72e9936cb50afc076bee65ce92dad82eeff0813b` (`fix(web): make rtc-diag diagnostics production-silent`, footer `Refs: TKT-207aj`) added a module-level `RTC_DEBUG = process.env.NODE_ENV !== 'production'` guard around all seven diagnostics in `apps/web/src/app/session/[roomId]/page.tsx`; Next.js inlines `NODE_ENV` at build time, so a production build folds the guard to false and drops the guarded blocks with their literal strings. PRODUCTION-BUILD EVIDENCE: a production build proved zero `rtc-diag` strings in executable JS. The guard-only change shifted page bytes — AC15's `726,851` window hash changed from `2864a9b43caa57a66d3f23a3e31e83e3130d1bf3` to `f9003aec2b410677f48ebb549f22309c720d268b`, and the single listener moved from line 837 to line 845 with its line hash unchanged (`8682e495843cab1e49f03b054f94ebf93a3c1df5`) — so AC15 is withdrawn as operative and AC16 supersedes it. | Remove the logs entirely (rejected by the user — they are wanted for local diagnosis); leave the diagnostics unconditional (rejected — ships console noise in production, with the literal strings present in executable JS); rewrite AC15 in place to the new hash (rejected — by addition only, AC15 is retained byte-identically as history); let the shifted bytes pass with no operative guard (rejected — would leave no final page byte guard and allow silent drift). |
| 2026-11-28 | By-addition close supersession ledger — AC15 superseded by AC16; AC14's withdrawn page-guard halves (recorded by the closer, by addition to the decision log) | The close ticks 16 of 16 boxes on operative evidence only. (1) AC15 (the page byte guard pinned to consolidation commit `7d4545ca53c5c5033df7622a439fd6e0d776cef7`) is WITHDRAWN AS OPERATIVE by AC16 (pinned to `72e9936cb50afc076bee65ce92dad82eeff0813b`). AC15's box is ticked BY SUPERSESSION on AC16's own green bar, whose `726,851` window hash `f9003aec2b410677f48ebb549f22309c720d268b` and single-listener line `845` hash `8682e495843cab1e49f03b054f94ebf93a3c1df5` both match at the close HEAD. AC15's own bar is RED at close: its pinned window hash `2864a9b43caa57a66d3f23a3e31e83e3130d1bf3` and line `837` no longer describe the production-silent bytes. No claim is made that AC15 passed at close. (2) AC14's two page byte-guard halves — the `page.tsx:833` hash beginning `c5812673` and the normalized `726,851` hash beginning `f6e20958` — were WITHDRAWN AS OPERATIVE at the `7d4545ca` consolidation and are RED at close; they are retained byte-identically as history only. AC14's box is ticked solely on its surviving `NO_DOUBLE_PUBLISH` fixture half and its `^export `/`device.ts` guard halves, which were green at the independent final testing gate `a1a0940b`. No false green is claimed for any withdrawn bar. | Ticking AC15 on its own RED bar (false evidence); claiming the withdrawn AC14 page halves green (false evidence); rewriting AC15 or AC14 in place (by-addition only — destroys landed history); leaving AC16 unticked despite its own green bar (incomplete AC census). |

## Acceptance criteria

- [x] **AC1 — Closed event shape and name. (R1, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF '"room:producers"' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::snapshot_shape_is_closed --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SHAPE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [x] **AC2 — Authoritative operands and server-retained kind. (R2, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF 'alias_for' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::ids_only_from_registry_and_alias_for --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SOURCE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [x] **AC3 — Sorted/deduped full snapshot on join and Produce. (R3, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::snapshot_sorted_deduped_on_join_and_produce --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SNAPSHOT_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [x] **AC4 — Removal tombstone clears the last snapshot. (R4, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::removal_emits_clearing_tombstone --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_TOMBSTONE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [x] **AC5 — Byte-frozen `room:peers` and Join ack. (R5, R8)** Pass bar: `head=0129aa1d; p=apps/signal/src/rtc/signaling/endpoint.rs; test -f "$p" && test "$(git show "$head:$p" | sed -n '483,497p' | git hash-object --stdin)" = "$(sed -n '483,497p' "$p" | git hash-object --stdin)" && test "$(git show "$head:$p" | sed -n '318,326p' | git hash-object --stdin)" = "$(sed -n '318,326p' "$p" | git hash-object --stdin)" && echo OK`.
- [x] **AC6 — Two modes, fake refuses production, no ids in logs. (R6, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF 'refuse' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::fake_port_refuses_production --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'PRODUCER_PORT_TWO_MODES_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [x] **AC7 — `authorize_consume` refuses a client-guessed id. (R7, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::client_guessed_id_refused_by_consume_gate --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'CONSUME_FINAL_GATE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [x] **AC8 — Hermetic suite, no venue. (R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF 'pgtest' "$d")" = 0 && test "$(grep -cF '15432' "$d")" = 0 && test "$(grep -cF '#[cfg(test)]' "$d")" -ge 1 && out=$(cargo test -p signal --lib producer_discovery::tests -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'test result: ok. 6 passed' && echo OK`.
- [x] **AC9 — Byte-frozen `room:peers` payload shape (`RoomPeers`/`PeerAlias`). (R5, R8)** Pass bar: `set -e; h=0129aa1d6; p=apps/signal/src/rtc/signaling/peer_discovery.rs; test "$(git show "$h:$p" | sed -n '50,64p' | git hash-object --stdin)" = "$(sed -n '50,64p' "$p" | git hash-object --stdin)" && echo OK`.
**By-addition (B1):** AC9 supersedes AC5 as the operative byte guard for the `room:peers` payload; AC5 is retained as history. The `RoomPeers`/`PeerAlias` definitions at `peer_discovery.rs:50-64` are hash-compared against `0129aa1d6` (both sides hash `a53a0a502a8d5cfc59ece450f74bc48ec7f409cd` at HEAD; bar exits `OK` there).
- [x] **AC10 — Real refusal seam present and fixture refuses production. (R6, R8)** Pass bar: `set -e; s=apps/signal/src/rtc/signaling/debug_cause.rs; d=apps/signal/src/rtc/producer_discovery.rs; test -f "$s" && test -f "$d" && test "$(sed -n '56,60p' "$s" | grep -cF 'debug_fatal_reason')" -ge 1 && test "$(sed -n '56,60p' "$s" | grep -cF 'is_production')" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::fake_port_refuses_production --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'PRODUCER_PORT_TWO_MODES_OK' && printf '%s\n' "$out" | grep -Fq 'test result: ok. 1 passed' && echo OK`.
**By-addition (N3):** AC10 supersedes AC6's self-fulfilled `grep -cF 'refuse'` check; AC6 is retained as history. The real production-refusal seam is `apps/signal/src/rtc/signaling/debug_cause.rs:56-60` (`debug_fatal_reason`, refusing only on `(true, true)`); AC10 asserts that seam is present before running the `fake_port_refuses_production` fixture.

**By addition (2026-11-28) — web publish-trigger acceptance bars AC11–AC14 (all boxes unticked by this amendment; `Status` stays `open`):**

- [x] **AC11 — Publish call exists outside `applyProducerCarrier` (R9; by addition, 2026-11-28).** Single outcome: a source bar proving `media.publishTrack` is reachable on a path outside `applyProducerCarrier`, with the publish-once helper invoked after the Join ack await and before the `room:producers` listener is installed. Pass bar (exit 0, `OK`): `set -e; f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" || exit 1; test "$(grep -cF 'media.publishTrack' "$f")" -ge 2 || exit 1; p=$(grep -nF 'void publishLocalTracksOnce()' "$f" | head -1 | cut -d: -f1); a=$(grep -nF 'awaitJoinAck(' "$f" | head -1 | cut -d: -f1); l=$(grep -nF "socket.on('room:producers'" "$f" | head -1 | cut -d: -f1); test -n "$p" && test -n "$a" && test -n "$l" && test "$p" -gt "$a" && test "$p" -lt "$l" && echo OK`. Fail-closed today: the current count is 1. Supersedes: none.
- [x] **AC12 — First joiner produces with an empty carrier, no self consume (R9; by addition, 2026-11-28).** Single outcome: one hermetic Jest case named `FIRST_JOINER_PUBLISH` in `apps/web/src/app/session/first-joiner-publish.spec.tsx` drives a single first joiner with an empty `room:producers` carrier and asserts tagged `clientmessage` produce actions carrying the real local tracks, with zero `consume` actions targeting the local peer; it prints `FIRST_JOINER_PUBLISH=1` exactly once. Pass bar (exit 0, `OK`): `set -e; s=apps/web/src/app/session/first-joiner-publish.spec.tsx; test -f "$s" || exit 1; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/first-joiner-publish.spec.tsx' --testNamePattern='FIRST_JOINER_PUBLISH' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    FIRST_JOINER_PUBLISH=1')" = 1 && echo OK`. Supersedes: none.
- [x] **AC13 — Two peers, both directions, exact remote track identities (R9; by addition, 2026-11-28).** Single outcome: one hermetic Jest case named `TWO_PEER_BOTH_DIRECTIONS` in the same spec — Alice publishes with no carrier at all (proving the carrier-independent path), Bob consumes the injected carrier, and both tiles carry the exact remote track identities at `srcObject`; it prints `TWO_PEER_BOTH_DIRECTIONS=1` exactly once. Pass bar (exit 0, `OK`): `set -e; s=apps/web/src/app/session/first-joiner-publish.spec.tsx; test -f "$s" || exit 1; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/first-joiner-publish.spec.tsx' --testNamePattern='TWO_PEER_BOTH_DIRECTIONS' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    TWO_PEER_BOTH_DIRECTIONS=1')" = 1 && echo OK`. Supersedes: none.
- [x] **AC14 — No double publish under overlapping carrier events, with inherited byte guards (R10, R11; by addition, 2026-11-28).** Single outcome: one hermetic Jest case named `NO_DOUBLE_PUBLISH` in the same spec fires overlapping `room:peers`/`room:producers` carrier events and asserts exactly one produce per local track, prints `NO_DOUBLE_PUBLISH=1` exactly once, and the four TKT-207ai byte guards still hash to baseline `380a3a98788f32b61d9108b0ec1a068557b5300b`. Pass bar (exit 0, `OK`): `set -e; s=apps/web/src/app/session/first-joiner-publish.spec.tsx; f='apps/web/src/app/session/[roomId]/page.tsx'; m=apps/web/src/lib/rtc/media-negotiation.ts; d=apps/web/src/lib/rtc/device.ts; base=380a3a98788f32b61d9108b0ec1a068557b5300b; test -f "$s" && test -f "$f" && test -f "$m" && test -f "$d" || exit 1; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/first-joiner-publish.spec.tsx' --testNamePattern='NO_DOUBLE_PUBLISH' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    NO_DOUBLE_PUBLISH=1')" = 1 && test "$(git show "${base}:$f" | sed -n '833p' | git hash-object --stdin)" = "$(sed -n '833p' "$f" | git hash-object --stdin)" && test "$(git show "${base}:$f" | sed -n '726,852p' | grep -vF 'stream: null' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" && test "$(git show "${base}:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" && test "$(git rev-parse "${base}:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object "$d")" && echo OK`. The four guards reproduce TKT-207ai's operative `page.tsx:833` hash, AC15 normalized guard, `^export ` hash and full `device.ts` hash; they are green at the amendment HEAD and fail if any guarded byte moves. Supersedes: none.

**By addition (2026-11-28) — AC15, operative page byte guard after listener consolidation:**

- [x] **AC15 — Operative page byte guard after listener consolidation (R11; by addition, 2026-11-28).** Single outcome: in `apps/web/src/app/session/[roomId]/page.tsx`, the normalized byte region `726,851` and the single `room:peers` listener line `837` hash identically to consolidation commit `7d4545ca53c5c5033df7622a439fd6e0d776cef7`. Pass bar (exit 0, `OK`): `set -e; b=7d4545ca53c5c5033df7622a439fd6e0d776cef7; f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" || exit 1; test "$(git show "${b}:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1; test "$(git show "${b}:$f" | sed -n '837p' | git hash-object --stdin)" = "$(sed -n '837p' "$f" | git hash-object --stdin)" || exit 1; echo OK`. Verified at HEAD `7d4545ca53c5c5033df7622a439fd6e0d776cef7`: exit 0 with `OK`; region `726,851` hashes `2864a9b43caa57a66d3f23a3e31e83e3130d1bf3` on both sides; line `837` (`socket.on(ROOM_PEERS_EVENT, ...)`) hashes `8682e495843cab1e49f03b054f94ebf93a3c1df5` on both sides. Supersedes: AC14's two page byte-guard halves (see the by-addition note immediately below).

**By-addition AC14 page byte-guard supersession (2026-11-28):** AC14's two page byte-guard halves — the `page.tsx:833` hash and the normalized `726,851` hash — are WITHDRAWN AS OPERATIVE and superseded by AC15. AC14's `NO_DOUBLE_PUBLISH` fixture half and its `^export ` / `device.ts` guard halves remain operative. AC14 is retained byte-identically as history. The consolidation necessarily changed the page bytes: the two withdrawn halves (old `page.tsx:833` hash beginning `c5812673` and normalized `726,851` hash beginning `f6e20958`) are now RED at the consolidated HEAD, while the surviving fixture and `^export `/`device.ts` guards remain GREEN. The R4 suppression moved from `page.tsx:833` to `page.tsx:848` but is verbatim (`if (role !== 'provider') return;`), and a single listener now serves both roles: the alias feed for all roles and the streamless alias-only tile for the Provider only. Debug logs are intentionally retained per user ruling.

**By-addition operative close/tick set (2026-11-28):** AC1–AC13 close on their own bars; AC14 closes on its surviving `NO_DOUBLE_PUBLISH` fixture half and its `^export `/`device.ts` guard halves; AC15 closes on its own bar. Any later supersession accounting should treat AC15 as the operative page byte guard. No AC box is ticked by this amendment and `- **Status:** open` is unchanged.

**By addition (2026-11-28) — AC16, final operative page byte guard after production-silent diagnostics:**

- [x] **AC16 — Final operative page byte guard after production-silent diagnostics (R11; by addition, 2026-11-28).** Single outcome: in `apps/web/src/app/session/[roomId]/page.tsx`, the normalized byte region `726,851` and the single `room:peers` listener line `845` hash identically to the production-silent diagnostics commit `72e9936cb50afc076bee65ce92dad82eeff0813b`. Pass bar (exit 0, `OK`): `set -e; b=72e9936cb50afc076bee65ce92dad82eeff0813b; f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" || exit 1; test "$(git show "${b}:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1; test "$(git show "${b}:$f" | sed -n '845p' | git hash-object --stdin)" = "$(sed -n '845p' "$f" | git hash-object --stdin)" || exit 1; echo OK`. Verified at HEAD `72e9936cb50afc076bee65ce92dad82eeff0813b`: exit 0 with `OK`; region `726,851` hashes `f9003aec2b410677f48ebb549f22309c720d268b` on both sides; line `845` (`socket.on(ROOM_PEERS_EVENT, ...)`) hashes `8682e495843cab1e49f03b054f94ebf93a3c1df5` on both sides. Supersedes: AC15's operative page byte guard (AC15 retained byte-identically as history).

**By-addition AC15 supersession note (2026-11-28):** AC15 is retained byte-identically as history but is WITHDRAWN AS OPERATIVE; AC16 supersedes it. Commit `72e9936cb50afc076bee65ce92dad82eeff0813b` made the seven `rtc-diag` diagnostics production-silent behind a module-level `RTC_DEBUG` guard. That guard-only change shifted the page bytes: the `726,851` window hash moved from `2864a9b43caa57a66d3f23a3e31e83e3130d1bf3` to `f9003aec2b410677f48ebb549f22309c720d268b`, and the single listener moved from line 837 to line 845 with its line hash unchanged (`8682e495843cab1e49f03b054f94ebf93a3c1df5`). It did NOT alter the single listener, the R4 suppression, the carrier logic or any functional behavior — only the seven diagnostics are now gated, and a production build proved zero `rtc-diag` strings in executable JS.

**By-addition operative close/tick set (2026-11-28, supersedes the preceding set):** AC1–AC13 close on their own bars; AC14 closes on its surviving `NO_DOUBLE_PUBLISH` fixture half and its `^export `/`device.ts` guard halves; AC16 closes on its own bar as the operative page byte guard (AC15 withdrawn as operative, retained as history). No AC box is ticked by this amendment and `- **Status:** open` is unchanged.

## AC waivers

None.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

- AC1–AC8 verbatim bars — outputs pasted here at close with exit 0 and `OK`.
- `cargo test -p signal --lib producer_discovery::tests -- --nocapture` → exit 0, six named fixtures green.
- `cargo clippy -p signal` → exit 0, no findings in the touched module.

### Testing + static gate evidence — 2026-11-28 (verifier: backend-testing)

Every bar below was executed at HEAD
`ca46629f5f0f867b4a0c428320010fa6aeccf2c3` (implementation commit, footer
`Refs: TKT-207aj`). Each AC bar ran verbatim in its own subshell; `EXIT=` is the
observed `$?`. No code changed, no venue used, no push.

| Date | Check | Verbatim evidence (exact observed output) | Exit |
| ---- | ----- | ------------------------------------------ | ---- |
| 2026-11-28 | AC1 closed event shape and name | `OK`; `EXIT=0`; marker `ROOM_PRODUCERS_SHAPE_OK`; `test result: ok. 1 passed` | 0 |
| 2026-11-28 | AC2 authoritative operands | `OK`; `EXIT=0`; marker `ROOM_PRODUCERS_SOURCE_OK`; `test result: ok. 1 passed` | 0 |
| 2026-11-28 | AC3 sorted/deduped snapshot | `OK`; `EXIT=0`; marker `ROOM_PRODUCERS_SNAPSHOT_OK`; `test result: ok. 1 passed` | 0 |
| 2026-11-28 | AC4 removal tombstone | `OK`; `EXIT=0`; marker `ROOM_PRODUCERS_TOMBSTONE_OK`; `test result: ok. 1 passed` | 0 |
| 2026-11-28 | AC5 byte-frozen peers/ack | `OK`; `EXIT=0`; `endpoint.rs:483-497` hash `21980f72013e9a44a9c9a2c748141c74f3edda5e` and `:318-326` hash `83a280b6e30c1e2e5a8821881d45b1d0ed5f02dd`, identical on both sides vs `0129aa1d` | 0 |
| 2026-11-28 | AC6 two modes / production refusal | `OK`; `EXIT=0`; marker `PRODUCER_PORT_TWO_MODES_OK`; `test result: ok. 1 passed` | 0 |
| 2026-11-28 | AC7 consume final gate | `OK`; `EXIT=0`; marker `CONSUME_FINAL_GATE_OK`; `test result: ok. 1 passed` | 0 |
| 2026-11-28 | AC8 hermetic suite / no venue | `OK`; `EXIT=0`; `test result: ok. 6 passed`; `pgtest` count 0, `15432` count 0, `#[cfg(test)]` count at least 1 | 0 |
| 2026-11-28 | AC9 byte-frozen peers payload | `OK`; `EXIT=0`; `peer_discovery.rs:50-64` hash `a53a0a502a8d5cfc59ece450f74bc48ec7f409cd` on both sides vs `0129aa1d6` | 0 |
| 2026-11-28 | AC10 real refusal seam | `OK`; `EXIT=0`; `debug_cause.rs:56-60` carries `debug_fatal_reason` and `is_production`; marker `PRODUCER_PORT_TWO_MODES_OK`; `test result: ok. 1 passed` | 0 |
| 2026-11-28 | `cargo test -p signal --lib` | `test result: ok. 77 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 16.55s` | 0 |
| 2026-11-28 | `cargo test -p signal --test rtc_authorize` | `test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.25s` | 0 |
| 2026-11-28 | `cargo test -p signal --test rtc_media_plane` | `test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.07s` | 0 |
| 2026-11-28 | `cargo test -p signal --test rtc_ws_event_logging` | `test result: ok. 6 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.32s` | 0 |
| 2026-11-28 | `cargo test -p signal --test rtc_graceful_teardown` | `test result: ok. 6 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 1.09s` | 0 |
| 2026-11-28 | `cargo test -p signal --test rtc_live_session_indicators` | `test result: ok. 10 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.34s` | 0 |
| 2026-11-28 | `cargo test -p signal --test rtc_disconnect_presence` | `test result: ok. 3 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.04s` | 0 |
| 2026-11-28 | `cargo test -p signal --test rtc_presence_bridge` | `harness = false` assertion binary: 9 marker bars printed (`PRESENCE_EMIT_JOIN_LEAVE`, `PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED`, `PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE`, `USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_IN_ANY_VENUE`, `USE_JETSTREAM_STORE_DEFAULT_TRUE_SELECTS_LIVE_IN_ANY_VENUE`, `USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT`, `USE_JETSTREAM_STORE_DEFAULT_INVALID_REFUSES`, `ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE`, `INVALID_FLAG_STILL_REFUSES`); exit 0 | 0 |
| 2026-11-28 | `cargo fmt --check -p signal` | no output (clean) | 0 |
| 2026-11-28 | `cargo check -p signal --tests` | `Finished \`dev\` profile [unoptimized + debuginfo] target(s) in 1.13s` | 0 |
| 2026-11-28 | `cargo clippy -p signal --all-targets` | `Finished \`dev\` profile [unoptimized + debuginfo] target(s) in 27.95s`; only the two pre-existing foreign warnings disclosed below | 0 |
| 2026-11-28 | `node scripts/gate-doc-integrity.mjs --quiet` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; `VERDICT: PASS` | 0 |
| 2026-11-28 | done-ac-ticked / audit-placeholder / ticket-uniqueness / ticket-index-order | `REGRESSION=0` on both pinned-finding gates; `0 duplicates`; `VIOLATIONS=0`; all four `VERDICT: PASS` | 0 |
| 2026-11-28 | session stamp order / future / format / filename | `0 violation(s)`; `AHEAD=0`; `REGRESSION=0`; every session filename canonical; all four `VERDICT: PASS` | 0 |

Verbatim AC bar commands and observed output (each `EXIT=` line is the captured
`$?` of the subshell that ran the bar):

```
AC1: d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF '"room:producers"' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::snapshot_shape_is_closed --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SHAPE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK
=> OK
=> EXIT=0
AC2: ... --exact rtc::producer_discovery::tests::ids_only_from_registry_and_alias_for ... -> OK / EXIT=0 (ROOM_PRODUCERS_SOURCE_OK)
AC3: ... --exact rtc::producer_discovery::tests::snapshot_sorted_deduped_on_join_and_produce ... -> OK / EXIT=0 (ROOM_PRODUCERS_SNAPSHOT_OK)
AC4: ... --exact rtc::producer_discovery::tests::removal_emits_clearing_tombstone ... -> OK / EXIT=0 (ROOM_PRODUCERS_TOMBSTONE_OK)
AC5: head=0129aa1d; p=apps/signal/src/rtc/signaling/endpoint.rs; sed -n '483,497p' and '318,326p' hashed on both sides -> OK / EXIT=0
AC6: ... --exact rtc::producer_discovery::tests::fake_port_refuses_production ... -> OK / EXIT=0 (PRODUCER_PORT_TWO_MODES_OK)
AC7: ... --exact rtc::producer_discovery::tests::client_guessed_id_refused_by_consume_gate ... -> OK / EXIT=0 (CONSUME_FINAL_GATE_OK)
AC8: ... cargo test -p signal --lib producer_discovery::tests -- --nocapture ... -> OK / EXIT=0 (test result: ok. 6 passed)
AC9: set -e; h=0129aa1d6; p=apps/signal/src/rtc/signaling/peer_discovery.rs; sed -n '50,64p' hashed on both sides -> OK / EXIT=0
AC10: set -e; s=apps/signal/src/rtc/signaling/debug_cause.rs; sed -n '56,60p' asserts debug_fatal_reason and is_production, then fake_port_refuses_production -> OK / EXIT=0
```

Disclosures (pre-existing, foreign, NOT repaired — both outside the five touched
paths of this ticket):

- `apps/signal/src/rtc/signaling/auth.rs:167:13` — clippy warning "using
  `contains()` instead of `iter().any()` is more efficient" (reported once for
  the lib and once as a lib-test duplicate). This is `signaling/auth.rs`, not
  this ticket's `rtc/authorize.rs`.
- `apps/signal/tests/rtc_presence_bridge.rs:312:5` and `:313:5` — clippy warning
  "doc list item without indentation" (TKT-207ah's `harness = false` suite).

- `node scripts/gate-session-stamp-same-date.mjs` (an extra, non-canonical gate)
  reports 1 violation: `docs/sessions/2026-09-27.md:975` carries a `2026-09-28`
  stamp in a 09-27 file. This is the same finding doc-integrity classifies
  `HISTORICAL-DISCLOSED` under S3; no session file was touched by this run. The
  canonical order / future / format / filename stamp gates all PASS.

Footer ownership: all five delivered paths land at `ca46629f` with footer
`Refs: TKT-207aj` (verified with `git log -1 --format='%h %s | %b' ca46629f --
<path>`). The implementation commit changes no Cargo manifest or lockfile, and
`producer_discovery.rs` contains zero `pgtest` / `15432` / `5432` / DSN strings.
All six markers are present exactly once each in `producer_discovery.rs`.

### Final independent testing gate — 2026-11-28 (verifier: frontend-testing)

Executed at HEAD `c339f5f80f5ba4a27c2fe071e7b91facca451eca` (ticket amendment
adding AC16); code HEADs `113beef90` (Signal stale-producer prune), `7d4545ca5`
(single `room:peers` listener), `72e9936cb` (production-silent `rtc-diag`).
Verifier `frontend-testing`, independent of the implementer. Read-only gate: no
code changed, no AC ticked, `- **Status:** open` unchanged, no code-review grade
issued, no push. Every bar ran verbatim in its own subshell from the repo root;
`EXIT=` is the captured `$?`.

Operative AC bars — verbatim command, exact output and exit:

```
AC1: d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF '"room:producers"' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::snapshot_shape_is_closed --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SHAPE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK
=> OK / EXIT=0
AC2: d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF 'alias_for' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::ids_only_from_registry_and_alias_for --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SOURCE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK
=> OK / EXIT=0
AC3: d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::snapshot_sorted_deduped_on_join_and_produce --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SNAPSHOT_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK
=> OK / EXIT=0
AC4: d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::removal_emits_clearing_tombstone --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_TOMBSTONE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK
=> OK / EXIT=0
AC5: head=0129aa1d; p=apps/signal/src/rtc/signaling/endpoint.rs; test -f "$p" && test "$(git show "$head:$p" | sed -n '483,497p' | git hash-object --stdin)" = "$(sed -n '483,497p' "$p" | git hash-object --stdin)" && test "$(git show "$head:$p" | sed -n '318,326p' | git hash-object --stdin)" = "$(sed -n '318,326p' "$p" | git hash-object --stdin)" && echo OK
=> OK / EXIT=0
AC6: d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF 'refuse' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::fake_port_refuses_production --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'PRODUCER_PORT_TWO_MODES_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK
=> OK / EXIT=0
AC7: d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::client_guessed_id_refused_by_consume_gate --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'CONSUME_FINAL_GATE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK
=> OK / EXIT=0
AC8: d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF 'pgtest' "$d")" = 0 && test "$(grep -cF '15432' "$d")" = 0 && test "$(grep -cF '#[cfg(test)]' "$d")" -ge 1 && out=$(cargo test -p signal --lib producer_discovery::tests -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'test result: ok. 6 passed' && echo OK
=> OK / EXIT=0
AC9: set -e; h=0129aa1d6; p=apps/signal/src/rtc/signaling/peer_discovery.rs; test "$(git show "$h:$p" | sed -n '50,64p' | git hash-object --stdin)" = "$(sed -n '50,64p' "$p" | git hash-object --stdin)" && echo OK
=> OK / EXIT=0
AC10: set -e; s=apps/signal/src/rtc/signaling/debug_cause.rs; d=apps/signal/src/rtc/producer_discovery.rs; test -f "$s" && test -f "$d" && test "$(sed -n '56,60p' "$s" | grep -cF 'debug_fatal_reason')" -ge 1 && test "$(sed -n '56,60p' "$s" | grep -cF 'is_production')" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::fake_port_refuses_production --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'PRODUCER_PORT_TWO_MODES_OK' && printf '%s\n' "$out" | grep -Fq 'test result: ok. 1 passed' && echo OK
=> OK / EXIT=0
AC11: set -e; f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" || exit 1; test "$(grep -cF 'media.publishTrack' "$f")" -ge 2 || exit 1; p=$(grep -nF 'void publishLocalTracksOnce()' "$f" | head -1 | cut -d: -f1); a=$(grep -nF 'awaitJoinAck(' "$f" | head -1 | cut -d: -f1); l=$(grep -nF "socket.on('room:producers'" "$f" | head -1 | cut -d: -f1); test -n "$p" && test -n "$a" && test -n "$l" && test "$p" -gt "$a" && test "$p" -lt "$l" && echo OK
=> OK / EXIT=0
AC12: set -e; s=apps/web/src/app/session/first-joiner-publish.spec.tsx; test -f "$s" || exit 1; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/first-joiner-publish.spec.tsx' --testNamePattern='FIRST_JOINER_PUBLISH' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    FIRST_JOINER_PUBLISH=1')" = 1 && echo OK
=> OK / EXIT=0
AC13: set -e; s=apps/web/src/app/session/first-joiner-publish.spec.tsx; test -f "$s" || exit 1; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/first-joiner-publish.spec.tsx' --testNamePattern='TWO_PEER_BOTH_DIRECTIONS' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    TWO_PEER_BOTH_DIRECTIONS=1')" = 1 && echo OK
=> OK / EXIT=0
AC14 (surviving halves only): set -e; s=apps/web/src/app/session/first-joiner-publish.spec.tsx; f='apps/web/src/app/session/[roomId]/page.tsx'; m=apps/web/src/lib/rtc/media-negotiation.ts; d=apps/web/src/lib/rtc/device.ts; base=380a3a98788f32b61d9108b0ec1a068557b5300b; test -f "$s" && test -f "$f" && test -f "$m" && test -f "$d" || exit 1; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/first-joiner-publish.spec.tsx' --testNamePattern='NO_DOUBLE_PUBLISH' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    NO_DOUBLE_PUBLISH=1')" = 1 && test "$(git show "${base}:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" && test "$(git rev-parse "${base}:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object "$d")" && echo OK
=> OK / EXIT=0
AC16: set -e; b=72e9936cb50afc076bee65ce92dad82eeff0813b; f='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$f" || exit 1; test "$(git show "${b}:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1; test "$(git show "${b}:$f" | sed -n '845p' | git hash-object --stdin)" = "$(sed -n '845p' "$f" | git hash-object --stdin)" || exit 1; echo OK
=> OK / EXIT=0
```

AC14 scope note: only the surviving halves ran as operative — the
`NO_DOUBLE_PUBLISH` Jest fixture plus the `^export `/`device.ts` guards. The two
page byte-guard halves withdrawn by the 2026-11-28 consolidation note were NOT
run as operative; AC16 is the single operative page byte guard (AC15 is
withdrawn as operative, retained byte-identically as history).

Fixture-marker census — `grep -c` over `apps/signal`/`apps/web` source and tests
prints exactly `1` for every literal below; each was also emitted exactly once
by its fixture run:

- Signal lib fixtures (`cargo test -p signal --lib producer_discovery::tests -- --nocapture` → exit 0, `test result: ok. 6 passed`): `ROOM_PRODUCERS_SHAPE_OK` (`producer_discovery.rs:341`), `ROOM_PRODUCERS_SOURCE_OK` (`:406`), `ROOM_PRODUCERS_SNAPSHOT_OK` (`:471`), `ROOM_PRODUCERS_TOMBSTONE_OK` (`:511`), `PRODUCER_PORT_TWO_MODES_OK` (`:531`), `CONSUME_FINAL_GATE_OK` (`:574`).
- Signal fix fixtures: `STALE_PRODUCER_REFUSED_AND_PRUNED=1` (`src/rtc/tests/rtc_authorize.rs:477`; `--test rtc_authorize -- --exact a_stale_producer_is_refused_and_pruned --nocapture` → 1 passed) and `REFUSED_LEAVE_PRODUCERS_FORGOTTEN=1` (`tests/rtc_disconnect_presence.rs:176`; exact test → 1 passed).
- Web fixtures: `FIRST_JOINER_PUBLISH=1` (`:503`), `TWO_PEER_BOTH_DIRECTIONS=1` (`:567`), `NO_DOUBLE_PUBLISH=1` (`:612`), `CONSUMER_CARRIER_TILE=1` (`:672`) in `first-joiner-publish.spec.tsx` (bare scoped run → `Test Suites: 1 passed, 1 total` / `Tests: 4 passed, 4 total`); `LATE_JOINER_TILE=1` (`late-joiner-tile.spec.tsx:566`, 2/2 passed); `R4_NARROWING_OK=1` (`r4-narrowing.spec.tsx:458`, 1/1 passed).

Static gate — clean, with the two known foreign findings disclosed:

- `cargo fmt --check -p signal` → exit 0, empty output.
- `cargo check -p signal --tests` → exit 0, `Finished \`dev\` profile [unoptimized + debuginfo] target(s) in 0.77s`.
- `cargo clippy -p signal --all-targets` → exit 0; only `apps/signal/src/rtc/signaling/auth.rs:167:13` (`manual_contains`, lib + lib-test duplicate) and `apps/signal/tests/rtc_presence_bridge.rs:312-313` (`doc_lazy_continuation`, 2) — both pre-existing and outside this ticket's paths.
- `bunx tsc --noEmit -p apps/web/tsconfig.json` → exit 0, empty output.
- `bunx eslint 'apps/web/src/app/session/[roomId]/page.tsx' 'apps/web/src/app/session/first-joiner-publish.spec.tsx'` → exit 0; only the tooling notice `ESLintIgnoreWarning: The ".eslintignore" file is no longer supported...`, no lint finding in either path.

Live evidence (read-only inspection; no service started): `apps/signal/tmp/signal-debug.log` carries three exact `live_session_stage=WS_CLIENTMESSAGE_CONSUME` lines at `2026-11-28T13:45:28.954243Z`, `2026-11-28T13:45:38.669708Z` and `2026-11-28T13:45:38.700533Z` (plus a later one at `14:05:28.865674Z`). Zero `WS_CLIENTMESSAGE_CONSUME_FAILED` after the fix commit `113beef90` (2026-11-28T13:39:54Z): 26 such failures total, the last at `13:10:48.481420Z`, all before the fix. Residual post-fix `_FAILED` lines are only `LIVE_SESSION_PEERS_EMIT_FAILED` / `LIVE_SESSION_PRODUCERS_EMIT_FAILED` (disconnect-time emit diagnostics), not consume refusals — reported, not repaired. Production bundle: zero `rtc-diag` occurrences across the 321 executable JS files under `apps/web/.next/server` and `apps/web/.next/static`; the only 14 hits are under `apps/web/.next/dev/` (dev-build chunks), consistent with the production-build evidence recorded in this ticket's Decision log.

Gates (all read-only, all exit 0): `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1`, `VERDICT: PASS`; `gate-done-ac-ticked` → `REGRESSION=0` PASS; `gate-audit-placeholder` → `REGRESSION=0` PASS; `gate-ticket-uniqueness` → `713 ticket files, 405 unique numeric IDs, 0 duplicates` PASS; `gate-ticket-index-order` → `VIOLATIONS=0` PASS; `gate-session-stamp-order` → `0 violation(s)` PASS; `gate-session-stamp-future` → `AHEAD=0` PASS; `gate-session-stamp-format` → `REGRESSION=0` PASS; `gate-session-filename` → `REGRESSION=0` PASS.

Pre-existing foreign reds disclosed, NOT repaired (both outside this ticket's paths):

- `cargo test -p signal --test rtc_interim_deny` → exit 101, `scan_scope_covers_adr_roots` FAILED at `apps/signal/tests/rtc_interim_deny.rs:307:5` ("scanner must exit 0 on clean repo"; scanner output `RESULT: 10 finding(s) — DENIED`); 18 passed / 1 failed.
- `FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='room.callscreen' --runInBand --skip-nx-cache` → exit 1, 2 suites failed on `expect(minted.ticket).toBe(STUB_TICKET)` (conference spec `:429`, session spec `:356` — stale `/mint` stub); 2 failed / 5 passed.
- Non-canonical `node scripts/gate-session-stamp-same-date.mjs` → exit 1, 1 historical violation (`docs/sessions/2026-09-27.md:975` carries a 09-28 stamp) — the same finding doc-integrity classifies HISTORICAL-DISCLOSED under S3; no session file touched by this gate.

Footer ownership: `git log --format='%h %s | %b' -- <path>` shows the delivered paths landing with `Refs: TKT-207aj` (`producer_discovery.rs`: `113beef90`, `ca46629f5`; `page.tsx`: `72e9936cb`, `7d4545ca5`, `9c230fd38`; `first-joiner-publish.spec.tsx`: `1ec4f1ab4`, `2cd3689b0`). This gate staged no code, Cargo manifest or lockfile.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | — | Pending. |
| 2026-11-28 | project-manager | Fix pass 1 — pre-flight blockers | Lifecycle lane ACCEPT; technical lane HOLD (implementation-detail grade B, B− floor cleared). Fixes filed by addition only: B1 AC9 (R5) third byte guard on `peer_discovery.rs:50-64`; B2 by-addition supersession notes closing the stale TKT-207ak mint ownership; N1 module-registration pin in `rtc/mod.rs:39-44`; N2 four appended Files-touched rows; N3 AC10 (R6) real refusal-seam bar at `debug_cause.rs:56-60`. No grade assigned — this is a pre-flight fix record, not a sign-off. Status remains `draft`; no AC ticked. |
| 2026-11-28 | project-manager | Promotion — draft → open on dual pre-flight ACCEPT | Verdict: Promotion — draft → open on dual pre-flight ACCEPT. Pass 2 of 10; both read-only lanes ACCEPT at the same HEAD `b2418c6ef402f3da459845ea5673c36f8e858a43`. Status flipped `draft → open` and the README TKT-207aj status cell mirrored in this commit; all ten AC boxes unticked. No implementation, dispatch, QA or close performed; no ADR byte changed. No grade — cutter promotion record only, not a QA or code-review row. |
| 2026-11-28 | backend-testing | Testing gate — TKT-207aj Signal advertisement | Verdict: Testing gate — TKT-207aj Signal advertisement. Verifier `backend-testing`, no grade issued by this lane, no AC ticked, `Status` unchanged (`open`). All ten AC bars verbatim `OK` / exit 0 with the six markers confirmed (`ROOM_PRODUCERS_SHAPE_OK`, `ROOM_PRODUCERS_SOURCE_OK`, `ROOM_PRODUCERS_SNAPSHOT_OK`, `ROOM_PRODUCERS_TOMBSTONE_OK`, `PRODUCER_PORT_TWO_MODES_OK`, `CONSUME_FINAL_GATE_OK`). `cargo test -p signal --lib`: 77 passed; integration suites green (rtc_authorize 8, rtc_media_plane 8, rtc_ws_event_logging 6, rtc_graceful_teardown 6, rtc_live_session_indicators 10, rtc_disconnect_presence 3, rtc_presence_bridge 9 marker bars, `harness = false`). `cargo fmt --check -p signal`, `cargo check -p signal --tests`, `cargo clippy -p signal --all-targets` all exit 0; the only findings are the two disclosed pre-existing foreign warnings (`signaling/auth.rs:167:13`, `tests/rtc_presence_bridge.rs:312-313`). Byte guards identical to baseline (`endpoint.rs:483-497`, `:318-326` vs `0129aa1d`; `peer_discovery.rs:50-64` vs `0129aa1d6`). Footer `Refs: TKT-207aj` on all five delivered paths at `ca46629f`; no new Cargo dependency; no venue. Gates: doc-integrity `REGRESSION=0` PASS; done-ac-ticked, audit-placeholder, uniqueness, index-order, session stamp order/future/format/filename all PASS. Evidence transcribed under `## Verification`; implementation commit `ca46629f5f0f867b4a0c428320010fa6aeccf2c3`. |
| 2026-11-28 | backend-lead | QA-stage code review — TKT-207aj Signal advertisement | Verdict: QA-stage code review — TKT-207aj Signal advertisement. **grade A** (house scale; A floor cleared). Reviewer `backend-lead`, non-author team lead — independent of implementer `backend-dev` at `ca46629f`. All three preconditions verified: (1) `git status --short --` the five Signal paths is empty; (2) all five land at `ca46629f` with footer `Refs: TKT-207aj`; (3) toolchain clean — `cargo fmt --check -p signal` exit 0, `cargo check -p signal --tests` exit 0, `cargo clippy -p signal --all-targets` exit 0 with only the two disclosed foreign findings. All ten AC bars re-executed verbatim by this reviewer at HEAD `49819485`: AC1–AC10 each `OK` / exit 0 (byte hashes `endpoint.rs:483-497`=`21980f72013e9a44a9c9a2c748141c74f3edda5e`, `:318-326`=`83a280b6e30c1e2e5a8821881d45b1d0ed5f02dd`, `peer_discovery.rs:50-64`=`a53a0a502a8d5cfc59ece450f74bc48ec7f409cd`). Seven criteria all A or better; findings with `file:line` evidence in the by-addition subsection below. No AC ticked, `Status` unchanged (`open`), no close, no push. |
| 2026-11-28 | project-manager | Amend — include first-joiner publish fix | Verdict: Amend — include first-joiner publish fix. Verifier `project-manager`, PM cutter only — no implementation, dispatch, QA, close or push. No grade issued by this row (it is an amendment record, not a code-review verdict). This ticket now owns the WEB publish trigger in addition to the landed Signal carrier half; AC11–AC14 added by addition; `- **Status:** open` unchanged and no AC box ticked. |
| 2026-11-28 | project-manager | Record — supersede page byte guard after listener consolidation | Verdict: Record — supersede page byte guard after listener consolidation. Verifier `project-manager`, PM cutter only — no implementation, dispatch, QA, close or push. No grade issued by this row (it is a record, not a code-review verdict). AC15 added by addition as the operative page byte guard against consolidation commit `7d4545ca53c5c5033df7622a439fd6e0d776cef7`; AC14's two page byte-guard halves withdrawn as operative and retained byte-identically as history. AC15 bar executed verbatim: exit 0, `OK`; region `726,851` hash `2864a9b43caa57a66d3f23a3e31e83e3130d1bf3` on both sides, line `837` hash `8682e495843cab1e49f03b054f94ebf93a3c1df5` on both sides. No AC ticked; `- **Status:** open` unchanged. |
| 2026-11-28 | project-manager | Record — final byte guard after prod-silent diagnostics | Verdict: Record — final byte guard after prod-silent diagnostics. Verifier `project-manager`, PM cutter only — no implementation, dispatch, QA, close or push. No grade issued by this row (it is a record, not a code-review verdict). AC16 added by addition as the final operative page byte guard against commit `72e9936cb50afc076bee65ce92dad82eeff0813b`; AC15 retained byte-identically as history and withdrawn as operative. AC16 bar executed verbatim: exit 0, `OK`; region `726,851` hash `f9003aec2b410677f48ebb549f22309c720d268b` on both sides, line `845` hash `8682e495843cab1e49f03b054f94ebf93a3c1df5` on both sides. No AC box ticked; `- **Status:** open` unchanged. |
| 2026-11-28 | frontend-testing | Final testing gate — TKT-207aj at HEAD `c339f5f80` | Verdict: Final testing gate — TKT-207aj. Verifier `frontend-testing`, independent read-only lane; no code-review grade issued by this row, no AC ticked, `- **Status:** open` unchanged, no push. All 16 operative bars green verbatim (`OK` / exit 0): AC1–AC13 on their own bars, AC14 surviving `NO_DOUBLE_PUBLISH` + `^export `/`device.ts` halves (withdrawn page halves not run as operative), AC16 as the single operative page byte guard. All 14 fixture markers count exactly 1 in source and were emitted once at runtime. Static clean: `cargo fmt --check -p signal`, `cargo check -p signal --tests`, scoped clippy (only the two disclosed foreign findings), `bunx tsc --noEmit -p apps/web/tsconfig.json`, scoped eslint on the two touched web paths. Live log: three `WS_CLIENTMESSAGE_CONSUME` at 13:45:28/38Z and zero `WS_CLIENTMESSAGE_CONSUME_FAILED` after fix `113beef90`; prod `.next/server` + `.next/static` JS has zero `rtc-diag`. Gates: doc-integrity `--quiet` `REGRESSION=0` PASS; done-ac-ticked, audit-placeholder, uniqueness, index-order, session stamp order/future/format/filename all PASS. Two pre-existing foreign reds disclosed, not repaired (`rtc_interim_deny` `scan_scope_covers_adr_roots`; `room.callscreen.spec.tsx` stale `/mint` stub). Evidence transcribed under `## Verification`. |
| 2026-11-28 | frontend-lead | Close verdict — Code review grade A (non-author reviewer); 22-commit ledger; final gates at close HEAD | Verdict: close. `Status: done`; 16 of 16 AC boxes ticked — AC1–AC13 on their own bars, AC14 on its surviving `NO_DOUBLE_PUBLISH` fixture half plus `^export `/`device.ts` guard halves, AC15 ticked BY SUPERSESSION on AC16's evidence, AC16 on its own bar (by-addition supersession ledger above; no false green claimed for withdrawn bars). Reviewer `frontend-lead`, non-author team lead, independent of the implementers: grade A on all seven criteria at code HEADs `113beef90115f4dc7f3bdddd2d029e9710e41300` (Signal root-cause fix), `7d4545ca53c5c5033df7622a439fd6e0d776cef7` (single role-aware listener consolidation), `72e9936cb50afc076bee65ce92dad82eeff0813b` (prod-silent diagnostics guard), plus the earlier halves — the `backend-lead` grade A Signal-half row at `49819485671efd1596a90a8641f3d45343f26623` and the web publish-trigger half (`2cd3689b00fdea371325be17483cc1bf05a417dd`, `9c230fd389898e10fff677427a0a1a9c5fd8a090`, `1ec4f1ab46802186344c2e0943959dd24795b9d1`). Full 22-commit `Refs: TKT-207aj` ledger (21 pre-close from `git log --format='%H %s' --grep='Refs: TKT-207aj'`, plus this close commit as the 22nd): Signal 3 — `ca46629f5f0f867b4a0c428320010fa6aeccf2c3`, `09cfda1438c46f2acc07fdbc96346d7b5e054356`, `113beef90115f4dc7f3bdddd2d029e9710e41300`; web 10 — `2cd3689b00fdea371325be17483cc1bf05a417dd`, `aca66f726710efc3991ff601b3ca4625fc36f3b3`, `257b7ad4e277c0416688e65943baba9998adb233`, `9a42bf0ddc117df3153f40bb4c81c510b85a6aab`, `e5a083945e88e2a840b642d7c0b2867edebfc540`, `5fe17c1e148ecf4e0edd60719a76ee8465dc6f11`, `9c230fd389898e10fff677427a0a1a9c5fd8a090`, `1ec4f1ab46802186344c2e0943959dd24795b9d1`, `7d4545ca53c5c5033df7622a439fd6e0d776cef7`, `72e9936cb50afc076bee65ce92dad82eeff0813b`; tickets/docs 8 — `98fa2c8a97d0c50bbf5ca212590baca078189299`, `b2418c6ef402f3da459845ea5673c36f8e858a43`, `428bec84313f3c04c750a7519f7618ba506c8409`, `49819485671efd1596a90a8641f3d45343f26623`, `9618ba33bde451b8a16059d9cc4e4b3ba82be739`, `556683b18cff33b6667b7ccfb0e1714e7dfcc533`, `c339f5f80f5ba4a27c2fe071e7b91facca451eca`, `a1a0940b1bd4069ea94882dd711b191f6143fe15`. Root cause resolved: mediasoup 0.33.1 closes a worker Producer when its last strong handle is dropped, so the Produce handler dropped the only handle and left `ProducerRegistry` ids desynced from the Router (`WS_CLIENTMESSAGE_CONSUME_FAILED`); fix `113beef90` retains the handle in `ProducerRecord`, adds a live-on-Router precheck (`is_live_on_router`), refuses with typed `AuthorizationError::StaleProducer` / `ConsumeError::ProducerNotFound` plus prune, and performs unconditional cleanup on every disposal including refused leave. First-joiner publish deadlock (publish gated on a carrier Signal skips for an empty set, while `room:peers` arrives before the Join ack) resolved by `publishLocalTracksOnce` on the ack path with carrier listeners remote-only: the first joiner now publishes and the second joiner has something to consume. Consumer tile path: one role-aware `room:peers` listener feeds the alias cross-check for all roles (D7a Consumer path), the R4 suppression `if (role !== 'provider') return;` keeps alias-only tiles Provider-only, and the Consumer renders a real remote tile through the closed carrier (fixture `CONSUMER_CARRIER_TILE`). Gates: independent final testing gate `a1a0940b` green — AC1–AC13, AC14 surviving halves and AC16 all `OK` / exit 0, 14 fixture markers exact, static clean (`cargo fmt --check -p signal`, `cargo check -p signal --tests`, scoped clippy, `bunx tsc --noEmit -p apps/web/tsconfig.json`, scoped eslint); closer re-verified read-only AC5/AC9/AC16 byte guards, AC11 ordering, marker census, live log and prod bundle. `gate-doc-integrity.mjs --quiet` `REGRESSION=0` / `VERDICT: PASS`; done-ac-ticked / audit-placeholder / ticket-uniqueness (713 files, 405 IDs, 0 duplicates) / ticket-index-order (`VIOLATIONS=0`) / session stamp order (`0 violation(s)`) / future (`AHEAD=0`) / format (`REGRESSION=0`) / filename (`REGRESSION=0`) all PASS. Live evidence: three `WS_CLIENTMESSAGE_CONSUME` successes at `2026-11-28T13:45:28.954243Z`, `2026-11-28T13:45:38.669708Z`, `2026-11-28T13:45:38.700533Z` after fix `113beef90`, zero new `WS_CLIENTMESSAGE_CONSUME_FAILED` (26 total, last `2026-11-28T13:10:48.481420Z` pre-fix); Alice sees Bob's real remote tile in the two-peer fixture. Prod-silence: zero `rtc-diag` across 322 executable JS files under `.next/server` and `.next/static`, literals only in dev chunks plus 7 non-executable source-map strings. Residuals disclosed, not repaired: pre-existing foreign `rtc_interim_deny` scope red (`rtc_interim_deny.rs:307`), stale `/mint` stub in `room.callscreen.spec.tsx`, foreign TKT-353 scope-clarity F4 (no `## Implementation details`), non-executable source-map strings, and ADR-039a still `reviewed` not user-`accepted` (separate governance lane). No push. |

### By-addition — QA-stage code review findings (2026-11-28, backend-lead, grade A)

- **A — Quality: A.** The new shapes and emit helpers follow the repo's own sibling pattern — `ProducerDiscoveryPort`/`InMemoryProducerDiscovery` (`producer_discovery.rs:104`, `:212`) mirror `PeerDiscoveryPort`/`InMemoryPeerDiscovery` (`peer_discovery.rs:173`, `:261`); typed `ProducerDiscoveryError` with `Display`/`Error`, `ProducerRecord` (`authorize.rs:198`) and `ProducerKind` (`:167`) are explicit, not loose tuples. Error paths are handled at every emit site (e.g. `endpoint.rs:540-544`, `:612-623`, `:864-875`, `:936-951` — refusal logged as a class token and swallowed). No production debug leftovers: the only six `println!` calls are AC marker lines inside `#[cfg(test)] mod tests` (`producer_discovery.rs:246-556`). `cargo fmt --check -p signal`, `cargo check -p signal --tests`, scoped clippy all exit 0 with no warning in a touched path. Non-blocking observation: `ProducerKind::as_str` (`authorize.rs:~180`) is a documented public accessor not currently called internally; harmless public API, not dead code in a lib crate.
- **B — Pragmatic: A.** The diff is five signal files, 922 insertions / 34 deletions, with no Cargo manifest or lockfile change. No mint or web scope creep: every `mint` hit in the five paths is a pre-existing TURN-mint line (`endpoint.rs:65,83,163,557,987`), and the diff adds no subject→party or booking-read binding. Old call signatures are preserved as thin wrappers — `handle_client_message` (`endpoint.rs:1073-1077`) and `authorize_publish` (`authorize.rs:~405`) — so no foreign caller drifts; emits are threaded through four existing lifecycle points rather than new event machinery. No drive-by reformatting of untouched lines (byte guards at `endpoint.rs:483-497`, `:318-326` and `peer_discovery.rs:50-64` still hash to their baselines).
- **C — Secure: A.** Closed carrier: `RoomProducers` and `ProducerDescriptor` carry `#[serde(deny_unknown_fields)]` (`producer_discovery.rs:40`, `:52`), and `snapshot_shape_is_closed` (`:271-322`) asserts exactly `{room_id, producers:[{alias,producer_id,kind}]}`, `kind` ∈ {audio,video}, with `tenant_id/sub/peer_id/ticket/credential/sdp/rtp_parameters` absent and unknown fields rejected on deserialize. Operands are server-side only: ids from `producers_in_room` (`authorize.rs:259`), aliases from `alias_for` (`peer_discovery.rs:142`), both tenant/room-keyed; owner-less, alias-less, cross-tenant and cross-room producers are omitted (`producer_discovery.rs:325-388`). Final gate intact: `authorize_consume` calls `producer_authorized_for` (`authorize.rs:495`), and the real mediasoup path is independently covered by the `rtc_authorize` integration target (`a_cross_room_consume_is_rejected`, `a_consume_of_an_unknown_producer_is_rejected`). Fake fails closed: `fake_port_boot` (`producer_discovery.rs:90`) returns `ProductionRefused` when `is_production` and `OptInRequired` without opt-in, and the fake is never composed in production (only `SocketProducerDiscovery` is wired). No snapshot, producer id, peer id or tenant value reaches a log line (`endpoint.rs:503-544`).
- **D — Production-grade: A.** Two running modes behind one trait seam (`ProducerDiscoveryPort`, `producer_discovery.rs:104`): the no-infra `InMemoryProducerDiscovery` (`:212`) is what all six hermetic fixtures run; the real socket.io adapter `SocketProducerDiscovery` (`endpoint.rs:505`) is wired at join (`:612`), Produce (`:1204`), leave (`:864`) and disconnect (`:936`). The dev mode is fail-closed against production twice over — it is never constructed by the production composer, and `fake_port_boot` (`:90`) refuses production boot / missing opt-in, sharing the `debug_fatal_reason` startup seam (`main.rs:43`, `debug_cause.rs:59`). Resilient and observable: emit refusals are logged with closed class tokens and never break a join/Produce/leave ack; configuration rides the existing `DEBUG`/`LOCO_ENV` inputs; deployable as committed (check/clippy/test green), with no venue, DSN or service start required by the suite (AC8). Reasoning stated explicitly: this is a library-level delivery seam, so hardening such as TLS/mTLS, rate limits and KMS is infrastructure outside this criterion; no production concern is left unaddressed in code.
- **E — Testability: A.** Six named, deterministic fixtures — `snapshot_shape_is_closed` (`:271`), `ids_only_from_registry_and_alias_for` (`:325`), `snapshot_sorted_deduped_on_join_and_produce` (`:390`), `removal_emits_clearing_tombstone` (`:455`), `fake_port_refuses_production` (`:495`), `client_guessed_id_refused_by_consume_gate` (`:515`) — assert behaviour (closed shape, registry/alias-only ids with omissions, sort/dedup and byte-identical join/Produce snapshots, empty tombstone after last removal, the four-way boot-refusal matrix, guessed/cross-room/cross-tenant id refusal), not implementation detail. Negative paths are covered and no venue is involved. This reviewer re-ran all ten AC bars verbatim at HEAD `49819485` — each `OK` / exit 0, AC8 `test result: ok. 6 passed` — and the real consume gate is additionally exercised by the `rtc_authorize` integration target (8 passed in the testing gate).
- **F — Goal & Scope: A.** Every in-scope item is delivered: registry owner peer + retained kind (`authorize.rs:198`, `:273`), forget-on-leave via `forget_by_owner` (`:300`, called from `dispose_peer` at `endpoint.rs:1353`), `alias_for` (`peer_discovery.rs:142`), the port + fail-closed fake, join/Produce emits, the removal tombstone, and the closed `room:producers` carrier with its module declaration (`mod.rs:41`). No stub or `unwired`/`TODO` marker. Byte-frozen surfaces unchanged: AC5 and AC9 hashes equal their baselines and no new `ServerMessage` variant was added (the only `ServerMessage::Produce` in the diff is the existing construction at `endpoint.rs:1204`). No contract drift from ADR-022d and no mint binding: ADR-022d's mint rules were withdrawn, and the diff adds no subject→party or booking-read code. No out-of-scope file touched.
- **G — Hygiene & currency: A.** `cargo fmt --check -p signal` exit 0; `cargo check -p signal --tests` exit 0 with no compiler warning; scoped `cargo clippy -p signal --all-targets` exit 0 with only the two pre-existing foreign findings, disclosed and deliberately not repaired because both are outside the five touched paths — `signaling/auth.rs:167:13` (`manual_contains`) and `tests/rtc_presence_bridge.rs:312-313` (`doc_lazy_continuation`). No deprecated API and no unattended warning in a touched path.

**By-addition supersession of the grade A review row (2026-11-28):** the
`backend-lead` grade A Audit row and its seven-criteria findings subsection
immediately above are retained byte-identically as landed review history. That
review graded **only the Signal half** at HEAD `49819485`, re-running AC1–AC10;
it explicitly did not review the web publish trigger that this amendment adds.
It is therefore **superseded as the operative code review** for this ticket: the
final re-review must cover **BOTH halves** — the Signal carrier already landed
at `ca46629f`, and the web publish fix landed under this ticket's own
`Refs: TKT-207aj` footer — after the web fix lands. That re-review must be
performed by a team lead who is not the implementer, on a clean tree, with all
fourteen AC bars green and a fresh `grade A`/`A+` Audit row filed by a `-lead`
owner before any `done` flip. Nothing in this note rewrites, withdraws or
re-litigates the landed grade A row; it only narrows its scope to the Signal
half and names what replaces it.

## Files touched (TKT-207aj)

| File | Date | Commit |
| ---- | ---- | ------ |
| apps/signal/src/rtc/producer_discovery.rs | pending | pending |
| apps/signal/src/rtc/authorize.rs | pending | pending |
| apps/signal/src/rtc/signaling/peer_discovery.rs | pending | pending |
| apps/signal/src/rtc/signaling/endpoint.rs | pending | pending |
| apps/signal/src/rtc/mod.rs | pending | pending |
| apps/web/src/app/session/[roomId]/page.tsx | pending | pending |
| apps/web/src/app/session/first-joiner-publish.spec.tsx | pending | pending |

**By-addition files-touched note (2026-11-28):** the two web rows above are added
under this ticket's footer — every web path must land with `Refs: TKT-207aj`,
never under TKT-207ai or a new 207an. `apps/web/src/lib/rtc/media-negotiation.ts`
and `apps/web/src/lib/rtc/device.ts` are deliberately listed nowhere: the former
is consumed as-is (its `^export ` lines are byte-guarded by R11/AC14) and the
latter is byte-frozen and untouched.

## Risks / open questions

- The fake port must refuse production boot before the listener starts; if it is
  ever reachable in a production build the two-mode bar R6 is void.
- `forget` is called from the async disposal callers, not the sync disposal body;
  a future refactor that moves the emit into the sync path will break the
  tombstone ordering.
- R4 carries the only supersession in this ticket: the empty-set tombstone is
  the accepted narrowing of ADR-022d D4 and must not be silently widened to
  emit on every empty snapshot.
- No AC here depends on TKT-207ai or TKT-207ak landing; dispatch of a web or
  Core lane is a separate user ruling.
