<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207ao — Signal granted consumer is dropped immediately, so no live media reaches remote tiles

- **Type:** fix
- **Priority:** P0
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (static, pending); backend-lead (QA/code review and closer, pending); devops-qa (doc integrity, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`
- **Parent:** TKT-207 family; related [TKT-207ai](TKT-207ai-late-joiner-remote-tile.md) (web merge, closed), [TKT-207aj](TKT-207aj-signal-producer-advertisement.md) (producer carrier), [TKT-207an](TKT-207an-midcall-camera-toggle-echo.md) (toggle echo draft).

## Goal

A granted Signal consumer stays alive on the mediasoup worker for the lifetime of that consumer, so RTP flows to the browser and a remote tile carries live media. No consumer is closed merely because the grant object went out of scope; release happens only on an explicit consumer close, peer leave/disconnect, or transport teardown.

## Requirements

- **R1 — Consumer-handle retention.** A named registry holds the strong `Consumer` from each authorized consume grant for the consumer's lifetime, with insert-at-grant and a `ConsumerRecord` shape analogous to the landed `ProducerRecord`. No code path may let the last strong consumer handle be dropped while the consumer is still authorized. Supersedes: none.
- **R2 — Lifetime release only.** A retained consumer is released only on explicit consumer close, peer leave/disconnect, or transport teardown, mirroring the producer lifecycle; no release may be triggered by scope exit of the grant object. Supersedes: none.
- **R3 — Byte-frozen contracts.** The `ServerMessage::Consume` ack construction and the `room:producers` / `room:peers` payloads stay byte-identical to HEAD `aecaa9d41`; no wire or ack field is added, removed or reordered. Supersedes: none.
- **R4 — Hermetic lifetime proof.** A deterministic Rust fixture asserts the worker consumer survives after the grant goes out of scope, plus negative cases proving release on leave and on transport teardown. The suite runs with no venue, no DSN and no service start. Supersedes: none.
- **R5 — Live-log acceptance bar.** A user-supplied post-fix capture of `apps/signal/tmp/signal-debug.log` must show at least one `WS_CLIENTMESSAGE_CONSUME` grant and zero `consumer.rs:749` / `consumer.rs:758` events until an authorized release. A missing window is reported `NOT-RUN` and blocks close; it never passes vacuously. Supersedes: none.
- **R6 — No web or wire change.** No `apps/web` / `apps/web-e2e` file, no `room:producers` shape, no ADR and no new clientmessage action is touched by this ticket. Supersedes: none.
- **R7 — Full code review.** Because this fix touches concurrency and resource lifetime, the QA-stage review is the full seven-criterion review with the `A` floor, filed by `backend-lead` as an `## Audit` row before close. Supersedes: none.

## Background / context

Reported by the user on 2026-11-29: "Bob still not see Alice live camera feed" — after [TKT-207ai](TKT-207ai-late-joiner-remote-tile.md) closed (`bfd0dcd9bb937efda4529064450943c7326ce89e`, 2026-11-29 02:47:58 +0800) with the hermetic web fix `6ee7a44724c1c176059caac727ddaf73ed9561b8`. The read-only backend-lead investigation at HEAD `aecaa9d41` (recorded here verbatim) established a NEW defect in a different component:

- `apps/signal/tmp/signal-debug.log` (untracked, still appended) covers the post-fix window: sessions at `18:58:53Z` and `19:01:12Z` on 2026-11-28, i.e. after the close. Lines `30250` and `31025` show a full snapshot with TWO producers under one owner (camera-on peer) and ONE under the other (no-cam peer) — the carrier DID advertise both.
- The log never logs `kind`; `apps/signal/src/rtc/producer_discovery.rs:104-109` sorts by `(alias, producer_id)`, not kind.
- Bob's client consumed BOTH of Alice's producers (lines `30233`/`30253`, `31028`/`31060`). Consume was GRANTED (`WS_CLIENTMESSAGE_CONSUME` at `.773193Z`, `.818785Z`, `19:01:12.133006Z`, `.156599Z`); zero `WS_CLIENTMESSAGE_CONSUME_FAILED` after `13:10:48Z`.
- But every granted consumer is destroyed about 0.1 ms later: `consumer.rs:749 drop()` / `:758 close()` at lines `30239-30240`, `30259-30260`, `31034-31035`, `31066-31067`. The investigating lane's aggregate was 20 `consumer new` / 20 granted / 20 drop / 20 close — none survives. A fresh read-only re-count at ticket-cut time over the `18:58:53Z`-onward window found 5 exact `WS_CLIENTMESSAGE_CONSUME` grants, 5 `consumer.rs:749` drops and 5 `consumer.rs:758` closes; the log is ephemeral and still appended, so the counts are a snapshot, not a pin.
- Cause: `apps/signal/src/rtc/authorize.rs:172-180` puts the strong `Consumer` in `ConsumeGrant`; `apps/signal/src/rtc/signaling/endpoint.rs:1248-1276` builds `ServerMessage::Consume` from `grant.consumer.id()` then drops the grant; no registry retains a clone (only `authorize.rs:623-650` creates it). mediasoup `consumer.rs:748-758` `impl Drop for Inner` issues `close(true)`. This mirrors the earlier producer fix `113beef90115f4dc7f3bdddd2d029e9710e41300`, which retained `Producer` in `ProducerRecord` (`authorize.rs:219-233`, `:545`).
- Hermetic fixtures cannot catch it: `apps/signal/tests/rtc_media_plane.rs:229-250` asserts only that consume is authorized/granted (`CONSUME_AUTHORIZED_SAME_ROOM`), never that the worker consumer stays open; the web fixture uses fake streams.
- Verdict: relative to TKT-207ai's Goal ("real remote MediaStream" / Bob's tile carries live video), that close was a SYMPTOM PATCH — the hermetic seam passed while the live cause survived. The web fix itself stays landed and unchallenged; this ticket owns the Signal half.

## Scope

- **In scope:** `apps/signal/src/rtc/authorize.rs` (named `ConsumerRecord` registry, insert at grant, release at leave/close/teardown), `apps/signal/src/rtc/signaling/endpoint.rs` (retain the grant's consumer before the ack is built and the grant dropped), registry lifecycle wiring into the existing peer/transport disposal paths, and hermetic Rust fixtures under `apps/signal/tests/`.
- **Out of scope / non-goals:** all `apps/web` and `apps/web-e2e` files; `room:producers` / `room:peers` payload shape; ADRs; new clientmessage actions; TKT-207an; TKT-207ai code; starting services, port-forwards or live infrastructure; changing the live log format or committing the log file.
- **Consumed-interface boundary:** the closed `ServerMessage::Consume` ack at `endpoint.rs:1248-1276` is consumed byte-for-byte — this ticket adds retention BEFORE the ack is built and leaves every ack line unchanged; the ack/wire contract owner is TKT-207aj / accepted ADR-022d, not this ticket. The `room:producers` snapshot built in `producer_discovery.rs` is consumed as an already-correct carrier; the carrier's sorted/deduped shape is owned by TKT-207aj and stays untouched here. The mediasoup crate (`mediasoup-0.33.1`) is a read-only dependency: no vendoring or patching; retention is this runtime's responsibility.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce** (user report plus read-only backend-lead investigation at HEAD `aecaa9d41`; the live log is `apps/signal/tmp/signal-debug.log`, untracked):

1. Alice joins first with camera ON (two producers under one alias: audio + video); Bob joins second with no camera (one producer).
2. Watch `apps/signal/tmp/signal-debug.log` from `2026-11-28T18:58:53Z` (and again from `19:01:12Z`), after TKT-207ai closed at `02:47:58 +0800`.
3. Read the full snapshot at log lines `30250` / `31025`: both producers are advertised under the camera-on owner.
4. Read the consume grants at lines `30233`/`30253` and `31028`/`31060` with the `WS_CLIENTMESSAGE_CONSUME` entries at `.773193Z`, `.818785Z`, `19:01:12.133006Z`, `.156599Z` — consume is granted, with no failure after `13:10:48Z`.
5. Read the very next lines `30239-30240`, `30259-30260`, `31034-31035`, `31066-31067`: `consumer.rs:749 drop()` then `consumer.rs:758 close()` about 0.1 ms after each grant.

**Expected:** the granted consumer remains open on the worker; RTP reaches Bob's client and his remote tile for Alice carries her live video track.

**Actual:** every granted consumer is dropped and closed immediately; no worker consumer survives, so no live media reaches the tile even though the web merge fix landed.

**Reproduces on:** live local Signal + web at HEAD `aecaa9d41` with `apps/signal/tmp/signal-debug.log`; hermetic Rust fixtures at `apps/signal/tests/rtc_media_plane.rs:229-250` do NOT reproduce it because they assert only that the grant was issued.

**The fix** (planned, not yet landed; anchors are the exact code to change): retain the strong `Consumer` from `ConsumeGrant` (`apps/signal/src/rtc/authorize.rs:172-180`) in a named registry holding `ConsumerRecord` entries, inserted where the grant is created (`authorize.rs:623-650`) and released on explicit close / peer leave / transport teardown, mirroring `ProducerRecord` retention at `authorize.rs:219-233` and `:545`. In `apps/signal/src/rtc/signaling/endpoint.rs:1248-1276`, call the retention before `ServerMessage::Consume` is built from `grant.consumer.id()` and the grant goes out of scope; leave every ack byte unchanged. This is the cause-level fix; extending timeouts, changing the carrier or changing the web tile would be a symptom patch and is out of scope.

## Implementation details

- **Retention seam:** add a named registry (working name `ConsumerRegistry`) with a `ConsumerRecord` holding the tenant/room/peer identity, producer id, consumer id and the strong `Consumer` handle, structured like the landed `ProducerRecord` (`apps/signal/src/rtc/authorize.rs:219-233`). Insert at grant creation in `authorize_lookup`/`authorize_consume` (`authorize.rs:623-650`), before the `ConsumeGrant` is returned at `:172-180`. The registry is the sole owner of the strong handle after the grant drops.
- **Release seam:** hook the existing peer-leave, disconnect and transport-disposal paths used for producer cleanup (the disposal path exercised by `apps/signal/tests/rtc_media_plane.rs:346` `TRANSPORTS_DISPOSED_ON_LEAVE` and `:432` `DISCONNECT_DISPOSAL_CLEARS_PEER_TRANSPORTS`) so every retained consumer is released there as well as on explicit consumer close. Registry keys MUST include tenant and room and the owning peer, so one peer's leave cannot release another tenant's consumer; fail closed on a key that cannot be resolved.
- **Ack boundary:** `apps/signal/src/rtc/signaling/endpoint.rs:1248-1276` keeps the exact `Ok(grant) => ServerMessage::Consume { consumer_id: grant.consumer.id(), kind: grant.consumer.kind(), rtp_parameters: grant.consumer.rtp_parameters().clone(), producer_id, },` bytes; the new retention call goes in the `Consume` arm before the `match` consumes `grant`. No `^export`-equivalent byte change on the frozen `room:producers` contract in `apps/signal/src/rtc/producer_discovery.rs` (the `RoomProducers` struct at `:54-59` and the `ROOM_PRODUCERS_EVENT` constant at `:36` stay byte-identical).
- **Hermetic fixtures:** extend `apps/signal/tests/rtc_media_plane.rs` with exactly two named tests and markers: `granted_consumer_survives_grant_drop` printing the single line `    CONSUMER_SURVIVES_GRANT_DROP=1` after proving the worker consumer is still open once the grant has gone out of scope; and `consumer_released_on_leave_and_transport_teardown` printing `    CONSUMER_RELEASED_ON_LEAVE=1` after proving both negative release paths. No venue, DSN, port-forward or service start; use the existing in-memory fake ports.
- **Live-log verification (read-only, user-run):** AC4 uses `rg`/`sed`/`awk` over `apps/signal/tmp/signal-debug.log` only. The exact pinned command is in AC4; the user supplies a fresh post-fix capture and exports `CSPRNG_207AO_LOG_SINCE=<UTC ISO timestamp>`. Agents never start Signal, the worker or a port-forward to produce this evidence. If the log window is absent, the bar prints `NOT-RUN` and exits 1 — it blocks close rather than passing vacuously.
- **Two modes:** dev/test uses the in-memory discovery/transport fakes behind the existing seams (what `cargo test --test rtc_media_plane` runs, no infra); production uses the real mediasoup worker with the same retention code path. The fake mode is selected by injection, never by an environment branch, and cannot serve production traffic.

## Prerequisites

- No agent provisions or starts infrastructure. The implementation and the hermetic bars need no venue, DSN, service binary or port-forward.
- AC4's live-log bar is USER-SUPPLIED evidence: the user (or their operator) captures `apps/signal/tmp/signal-debug.log` after the fix and exports `CSPRNG_207AO_LOG_SINCE` in `YYYY-MM-DDTHH:MM:SSZ` form. STOP LINE: if the file or the window is missing, record `NOT-RUN`, leave AC4 unticked and block close; never improvise a log by starting services or pointing at another venue.

## Plan

1. Read-only confirmation of the anchors above, then pin the registry key schema and the two release hooks before editing (contract decision first, so implementer and reviewer share one seam).
2. Implement retention in `authorize.rs` and the pre-ack call in `endpoint.rs`; add the two hermetic Rust fixtures with their exact names and markers. Keep the fix narrow: no drive-by refactor, no reformat of untouched lines.
3. Run the scoped hermetic suite (`cargo test --test rtc_media_plane`) and the negative paths; paste verbatim output into `## Verification`.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with output, run static analysis (`cargo check` / `cargo clippy` for the touched package) and **have `backend-lead` perform the full code review** — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`.
5. Live-log acceptance (owner: user): supply the fresh log window and the `CSPRNG_207AO_LOG_SINCE` value; run AC4 verbatim. A `NOT-RUN` result blocks close.
6. Devops QA: run the final read-only `node scripts/gate-doc-integrity.mjs --quiet`.
7. Lead close-out (owner: `backend-lead`): verify 100% ACs ticked (including AC4's non-`NOT-RUN` evidence), all commits landed with `Refs: TKT-207ao`, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut a NEW Signal-owned ticket rather than reopen TKT-207ai | The component and cause differ: 207ai is a closed web-only merge/snapshot fix; this defect is Signal consumer handle lifetime (`authorize.rs:172-180`, `endpoint.rs:1248-1276`, mediasoup `consumer.rs:748-758`). A new ticket preserves 207ai's grade-A audit trail and gives this P0 its own reproduction, owner, ACs and review. | Reopen 207ai as a web-only fix — rejected, the web seam is already correct and the live log proves the loss happens server-side; silently patching without a ticket — rejected, ticket-first; folding into TKT-207an — rejected, a toggle-echo draft with a different wire action and its own ADR amendment. |
| 2026-11-29 | Record that TKT-207ai's close was symptom-level relative to its Goal | The post-close log (`18:58:53Z` and `19:01:12Z` sessions, after the `02:47:58 +0800` close) shows both producers advertised and consumed but every consumer dropped within ~0.1 ms at `consumer.rs:749/758`, so "Bob's tile carries live video" was NOT achieved in production. The hermetic bars measured a fake socket, not the worker. | Claim the goal met from hermetic bars alone — rejected, contradicted by executed live-log evidence; re-grade the earlier Audit row — rejected, that row is landed history and stands. |
| 2026-11-29 | Retain the consumer lifetime like the producer retention in `113beef90`, without changing the ack or wire | `113beef90` already solved the identical drop-on-scope-exit problem for producers by retaining `Producer` in `ProducerRecord` (`authorize.rs:219-233`, `:545`). The same registry pattern is the smallest cause-level fix; the byte-frozen `ServerMessage::Consume` ack and `room:producers` shape stay intact. | Extend timeouts or retry consume — rejected, symptom patch; add a consumer/wire field — rejected, contract drift and byte-freeze breach; patch the mediasoup crate — rejected, no vendoring and the responsibility is the runtime's. |
| 2026-11-29 | Make the live-log bar user-supplied evidence, with explicit `NOT-RUN` on an absent window | No agent may start Signal, the worker or a port-forward (house-rule 5), and the log is untracked/ephemeral. A required `CSPRNG_207AO_LOG_SINCE` plus `>=1` consume count makes the bar non-vacuous; a missing capture is a real blocker, not a green. | Agent-generated log — rejected, forbidden service start and would not be independent evidence; dropping AC4 — rejected, the hermetic fixtures are exactly what failed to catch this defect. |

## Acceptance criteria

- [ ] **AC1 — Consumer registry retention is present and named (R1).** A single-outcome source bar proving the `ConsumerRecord` registry exists and the named hermetic test plus marker are committed. Pass bar (exit 0, `OK`): `set -o pipefail; a=apps/signal/src/rtc/authorize.rs; t=apps/signal/tests/rtc_media_plane.rs; test -f "$a" && test -f "$t" || exit 1; test "$(grep -cF 'struct ConsumerRecord' "$a")" -eq 1 && grep -Fq 'granted_consumer_survives_grant_drop' "$t" && test "$(grep -cFx '    CONSUMER_SURVIVES_GRANT_DROP=1' "$t")" -eq 1 && echo OK`. **RED at draft (executed): exit 1, no output; `struct ConsumerRecord` count 0 and test-name count 0.** Single outcome: one registry, one named test, one marker line.
- [ ] **AC2 — Negative release on leave/teardown is named and marked (R2).** Pass bar (exit 0, `OK`): `set -o pipefail; t=apps/signal/tests/rtc_media_plane.rs; test -f "$t" || exit 1; grep -Fq 'consumer_released_on_leave_and_transport_teardown' "$t" && test "$(grep -cFx '    CONSUMER_RELEASED_ON_LEAVE=1' "$t")" -eq 1 && echo OK`. **RED at draft (executed): exit 1, no output; marker count 0.**
- [ ] **AC3 — Consume ack and producer-carrier payload bytes unchanged (R3).** Content-anchored hashes of the `Ok(grant) => ServerMessage::Consume` block in `endpoint.rs` and the `RoomProducers` struct in `producer_discovery.rs` must equal their HEAD `aecaa9d41` values (line-number drift cannot game this bar). Pass bar (exit 0, `OK`): `set -o pipefail; base=aecaa9d41; f=apps/signal/src/rtc/signaling/endpoint.rs; g=apps/signal/src/rtc/producer_discovery.rs; test -f "$f" && test -f "$g" || exit 1; a=$(awk '/Ok\(grant\) => ServerMessage::Consume \{/{p=1} p{print} p && /^                \},$/{exit}' "$f" | git hash-object --stdin); b=$(git show "$base:$f" | awk '/Ok\(grant\) => ServerMessage::Consume \{/{p=1} p{print} p && /^                \},$/{exit}' | git hash-object --stdin); c=$(awk '/pub struct RoomProducers \{/{p=1} p{print} p && /^\}/{exit}' "$g" | git hash-object --stdin); d=$(git show "$base:$g" | awk '/pub struct RoomProducers \{/{p=1} p{print} p && /^\}/{exit}' | git hash-object --stdin); test "$a" = "$b" && test "$c" = "$d" && echo OK`. Executed at cut: `ack b85374a8ce1931d7948f94fa5720656634fa35eb` both sides, `payload a73667b100109aac1f98452bc0c5b6f2fb46bc4c` both sides, exit 0 / `OK` (green at draft because nothing has landed yet; must stay green at close).
- [ ] **AC4 — Fresh live log has no consumer drop/close after a consume grant (R5).** The user supplies the post-fix capture and exports `CSPRNG_207AO_LOG_SINCE` as `YYYY-MM-DDTHH:MM:SSZ`. Pass bar (exit 0, `OK`): `set -o pipefail; log=apps/signal/tmp/signal-debug.log; since=${CSPRNG_207AO_LOG_SINCE:-}; test -f "$log" || { echo 'NOT-RUN: log absent'; exit 1; }; test -n "$since" || { echo 'NOT-RUN: CSPRNG_207AO_LOG_SINCE unset'; exit 1; }; case "$since" in 20??-??-??T??:??:??Z) ;; *) echo 'NOT-RUN: bad timestamp form'; exit 1;; esac; w=$(awk -v s="$since" 'substr($0,1,19) >= s' "$log"); c=$(printf '%s\n' "$w" | grep -cF 'live_session_stage=WS_CLIENTMESSAGE_CONSUME'); d=$(printf '%s\n' "$w" | grep -cF 'consumer.rs:749: drop()'); k=$(printf '%s\n' "$w" | grep -cF 'consumer.rs:758: close()'); printf 'consume=%s drop=%s close=%s\n' "$c" "$d" "$k"; test "$c" -ge 1 || { echo 'NOT-RUN: window has no consume grant'; exit 1; }; test "$d" -eq 0 && test "$k" -eq 0 && echo OK`. Exact outcomes: `consume>=1` (non-vacuity), `drop=0`, `close=0`. **RED at draft (executed with `CSPRNG_207AO_LOG_SINCE=2026-11-28T18:58:53Z`): stdout `consume=5 drop=5 close=5`, exit 1 — genuine grants followed by immediate drops, not an empty window.** Capture a window ending before any authorized release (leave/teardown releases are proven by AC2's hermetic negative, not by this bar); a missing file, unset/malformed timestamp, or zero grants is `NOT-RUN` and blocks close.
- [ ] **AC5 — No web diff under this ticket's footer (R6).** Pass bar (exit 0, `OK`): `set -o pipefail; c=$(git log --format='%H' --grep='Refs: TKT-207ao' | grep -c .); test "$c" -ge 1 || exit 1; n=$(for x in $(git log --format='%H' --grep='Refs: TKT-207ao'); do git diff-tree --no-commit-id --name-only -r "$x" -- apps/web apps/web-e2e; done | grep -c .); test "$n" -eq 0 && echo OK`. Commit-scoped census is immune to the foreign-dirty tree; the `c>=1` clause prevents a vacuous pass before any landing.
- [ ] **AC6 — Hermetic Rust suite green with both markers (R4).** Pass bar (exit 0, `OK`): `set -o pipefail; out=$(cd apps/signal && env -u DATABASE_URL -u CSPRNG_207AO_LOG_SINCE -u CSPRNG_RLS_TEST_DATABASE_URL cargo test --test rtc_media_plane -- --nocapture --test-threads=1 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -Fq 'test result: ok.' && test "$(printf '%s\n' "$out" | grep -cF -- 'CONSUMER_SURVIVES_GRANT_DROP=1')" -eq 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'CONSUMER_RELEASED_ON_LEAVE=1')" -eq 1 && echo OK`. No venue, DSN, service start or port-forward; one suite, both named markers printed exactly once.
- [ ] **AC7 — Full `A`-floor code review by `backend-lead` (R7).** Pass bar (exit 0, `OK`): `set -o pipefail; awk '/^## Audit/{p=1;next}/^## /{p=0}p' docs/tickets/TKT-207ao-signal-consumer-handle-lifetime.md | grep -Eq '\| backend-lead \|.*grade A\+?' && echo OK`. The row must carry the grade, per-criterion findings with evidence, and the close SHAs; **RED at draft (executed): exit 1, no output (no Audit row yet).**

## AC waivers

None. Every AC above is a real close bar; AC4 is `NOT-RUN` (not waived) if its window is absent.

## Verification

RED-at-draft evidence, executed read-only at cut time (no service, no venue, no code touched):

```
AC1 → exit 1, no stdout; struct ConsumerRecord count 0, test-name count 0
AC2 → exit 1, no stdout; CONSUMER_RELEASED_ON_LEAVE marker count 0
AC4 → CSPRNG_207AO_LOG_SINCE=2026-11-28T18:58:53Z → stdout 'consume=5 drop=5 close=5', exit 1
AC7 → exit 1, no stdout (no ## Audit grade row yet)
AC3 → exit 0, stdout OK; ack b85374a8ce1931d7948f94fa5720656634fa35eb, payload a73667b100109aac1f98452bc0c5b6f2fb46bc4c (baseline = worktree)
```

The four RED bars are non-vacuous by construction: AC1/AC2 fail on absent named artifacts that the fix must add; AC4 fails with five real grants and five real immediate drops/closes; AC7 fails because no independent review has happened. AC3 is green at cut because the frozen bytes are unchanged today and must remain so after implementation. Later lanes paste their executed bars here at close.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

No gate rows yet — this ticket is `draft`. Rows are filed here in gate order (scoped tests → static → `backend-lead` code review with `grade A`/`A+` → final read-only doc-integrity gate → lead close verdict with commit SHAs) by their owning lanes, never by the implementer.

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Files touched (TKT-207ao)

| File | Date | Commit |
| ---- | ---- | ------ |
| `apps/signal/src/rtc/authorize.rs` | pending | pending |
| `apps/signal/src/rtc/signaling/endpoint.rs` | pending | pending |
| `apps/signal/tests/rtc_media_plane.rs` | pending | pending |
| `docs/tickets/TKT-207ao-signal-consumer-handle-lifetime.md` | 2026-11-29 | cut commit (filled by closer) |
| `docs/tickets/TKT-207ai-late-joiner-remote-tile.md` | 2026-11-29 | cut commit (filled by closer) |
| `docs/tickets/README.md` | 2026-11-29 | cut commit (filled by closer) |

## Risks / open questions

- **Lifetime leak:** if a release hook is missed, retained consumers accumulate on the worker after leave/disconnect. Mitigated by R2's negative fixture and the explicit disposal-path census; escalation trigger: any consumer count that fails to fall after a leave in the hermetic test.
- **Cross-tenant isolation:** a registry keyed only by producer id could release another tenant's consumer. Mitigated by tenant+room+owner-peer keys and fail-closed unresolved keys; owner `backend-lead` at review.
- **Worker backlog:** retained strong handles keep worker resources alive; bounded by the number of authorized consumers and released on teardown. Escalation if the hermetic suite shows handles surviving teardown.
- **Live log is untracked/ephemeral:** it can be rotated, truncated or deleted; a missing window is `NOT-RUN` and blocks close, never a vacuous green. The user owns capture; no agent starts services to manufacture evidence.
- **Open question:** whether the existing explicit-consumer-close path already exists as a distinct clientmessage action or must be folded into leave/teardown for v1. The implementer must resolve this before editing and record the choice in a dated decision-log row; no new clientmessage action is authorized by this ticket.
