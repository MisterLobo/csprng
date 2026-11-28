<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207aj — Signal producer advertisement (`room:producers`) for late joiners

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, architecture
- **Status:** open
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

## Acceptance criteria

- [ ] **AC1 — Closed event shape and name. (R1, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF '"room:producers"' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::snapshot_shape_is_closed --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SHAPE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [ ] **AC2 — Authoritative operands and server-retained kind. (R2, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF 'alias_for' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::ids_only_from_registry_and_alias_for --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SOURCE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [ ] **AC3 — Sorted/deduped full snapshot on join and Produce. (R3, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::snapshot_sorted_deduped_on_join_and_produce --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_SNAPSHOT_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [ ] **AC4 — Removal tombstone clears the last snapshot. (R4, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::removal_emits_clearing_tombstone --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'ROOM_PRODUCERS_TOMBSTONE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [ ] **AC5 — Byte-frozen `room:peers` and Join ack. (R5, R8)** Pass bar: `head=0129aa1d; p=apps/signal/src/rtc/signaling/endpoint.rs; test -f "$p" && test "$(git show "$head:$p" | sed -n '483,497p' | git hash-object --stdin)" = "$(sed -n '483,497p' "$p" | git hash-object --stdin)" && test "$(git show "$head:$p" | sed -n '318,326p' | git hash-object --stdin)" = "$(sed -n '318,326p' "$p" | git hash-object --stdin)" && echo OK`.
- [ ] **AC6 — Two modes, fake refuses production, no ids in logs. (R6, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF 'refuse' "$d")" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::fake_port_refuses_production --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'PRODUCER_PORT_TWO_MODES_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [ ] **AC7 — `authorize_consume` refuses a client-guessed id. (R7, R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::client_guessed_id_refused_by_consume_gate --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'CONSUME_FINAL_GATE_OK' && test "$(printf '%s\n' "$out" | grep -cF 'test result: ok. 1 passed')" -ge 1 && echo OK`.
- [ ] **AC8 — Hermetic suite, no venue. (R8)** Pass bar: `d=apps/signal/src/rtc/producer_discovery.rs; test -f "$d" && test "$(grep -cF 'pgtest' "$d")" = 0 && test "$(grep -cF '15432' "$d")" = 0 && test "$(grep -cF '#[cfg(test)]' "$d")" -ge 1 && out=$(cargo test -p signal --lib producer_discovery::tests -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'test result: ok. 6 passed' && echo OK`.
- [ ] **AC9 — Byte-frozen `room:peers` payload shape (`RoomPeers`/`PeerAlias`). (R5, R8)** Pass bar: `set -e; h=0129aa1d6; p=apps/signal/src/rtc/signaling/peer_discovery.rs; test "$(git show "$h:$p" | sed -n '50,64p' | git hash-object --stdin)" = "$(sed -n '50,64p' "$p" | git hash-object --stdin)" && echo OK`.
**By-addition (B1):** AC9 supersedes AC5 as the operative byte guard for the `room:peers` payload; AC5 is retained as history. The `RoomPeers`/`PeerAlias` definitions at `peer_discovery.rs:50-64` are hash-compared against `0129aa1d6` (both sides hash `a53a0a502a8d5cfc59ece450f74bc48ec7f409cd` at HEAD; bar exits `OK` there).
- [ ] **AC10 — Real refusal seam present and fixture refuses production. (R6, R8)** Pass bar: `set -e; s=apps/signal/src/rtc/signaling/debug_cause.rs; d=apps/signal/src/rtc/producer_discovery.rs; test -f "$s" && test -f "$d" && test "$(sed -n '56,60p' "$s" | grep -cF 'debug_fatal_reason')" -ge 1 && test "$(sed -n '56,60p' "$s" | grep -cF 'is_production')" -ge 1 && out=$(cargo test -p signal --lib -- --exact rtc::producer_discovery::tests::fake_port_refuses_production --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'PRODUCER_PORT_TWO_MODES_OK' && printf '%s\n' "$out" | grep -Fq 'test result: ok. 1 passed' && echo OK`.
**By-addition (N3):** AC10 supersedes AC6's self-fulfilled `grep -cF 'refuse'` check; AC6 is retained as history. The real production-refusal seam is `apps/signal/src/rtc/signaling/debug_cause.rs:56-60` (`debug_fatal_reason`, refusing only on `(true, true)`); AC10 asserts that seam is present before running the `fake_port_refuses_production` fixture.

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

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | — | Pending. |
| 2026-11-28 | project-manager | Fix pass 1 — pre-flight blockers | Lifecycle lane ACCEPT; technical lane HOLD (implementation-detail grade B, B− floor cleared). Fixes filed by addition only: B1 AC9 (R5) third byte guard on `peer_discovery.rs:50-64`; B2 by-addition supersession notes closing the stale TKT-207ak mint ownership; N1 module-registration pin in `rtc/mod.rs:39-44`; N2 four appended Files-touched rows; N3 AC10 (R6) real refusal-seam bar at `debug_cause.rs:56-60`. No grade assigned — this is a pre-flight fix record, not a sign-off. Status remains `draft`; no AC ticked. |
| 2026-11-28 | project-manager | Promotion — draft → open on dual pre-flight ACCEPT | Verdict: Promotion — draft → open on dual pre-flight ACCEPT. Pass 2 of 10; both read-only lanes ACCEPT at the same HEAD `b2418c6ef402f3da459845ea5673c36f8e858a43`. Status flipped `draft → open` and the README TKT-207aj status cell mirrored in this commit; all ten AC boxes unticked. No implementation, dispatch, QA or close performed; no ADR byte changed. No grade — cutter promotion record only, not a QA or code-review row. |
| 2026-11-28 | backend-testing | Testing gate — TKT-207aj Signal advertisement | Verdict: Testing gate — TKT-207aj Signal advertisement. Verifier `backend-testing`, no grade issued by this lane, no AC ticked, `Status` unchanged (`open`). All ten AC bars verbatim `OK` / exit 0 with the six markers confirmed (`ROOM_PRODUCERS_SHAPE_OK`, `ROOM_PRODUCERS_SOURCE_OK`, `ROOM_PRODUCERS_SNAPSHOT_OK`, `ROOM_PRODUCERS_TOMBSTONE_OK`, `PRODUCER_PORT_TWO_MODES_OK`, `CONSUME_FINAL_GATE_OK`). `cargo test -p signal --lib`: 77 passed; integration suites green (rtc_authorize 8, rtc_media_plane 8, rtc_ws_event_logging 6, rtc_graceful_teardown 6, rtc_live_session_indicators 10, rtc_disconnect_presence 3, rtc_presence_bridge 9 marker bars, `harness = false`). `cargo fmt --check -p signal`, `cargo check -p signal --tests`, `cargo clippy -p signal --all-targets` all exit 0; the only findings are the two disclosed pre-existing foreign warnings (`signaling/auth.rs:167:13`, `tests/rtc_presence_bridge.rs:312-313`). Byte guards identical to baseline (`endpoint.rs:483-497`, `:318-326` vs `0129aa1d`; `peer_discovery.rs:50-64` vs `0129aa1d6`). Footer `Refs: TKT-207aj` on all five delivered paths at `ca46629f`; no new Cargo dependency; no venue. Gates: doc-integrity `REGRESSION=0` PASS; done-ac-ticked, audit-placeholder, uniqueness, index-order, session stamp order/future/format/filename all PASS. Evidence transcribed under `## Verification`; implementation commit `ca46629f5f0f867b4a0c428320010fa6aeccf2c3`. |

## Files touched (TKT-207aj)

| File | Date | Commit |
| ---- | ---- | ------ |
| apps/signal/src/rtc/producer_discovery.rs | pending | pending |
| apps/signal/src/rtc/authorize.rs | pending | pending |
| apps/signal/src/rtc/signaling/peer_discovery.rs | pending | pending |
| apps/signal/src/rtc/signaling/endpoint.rs | pending | pending |
| apps/signal/src/rtc/mod.rs | pending | pending |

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
