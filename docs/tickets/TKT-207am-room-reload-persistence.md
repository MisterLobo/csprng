<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207am — Refresh after join keeps the user in the room: rejoin with a fresh verified ticket, never the preview

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, backend, dx
- **Status:** draft
- **Responsible agent:** frontend-dev (dispatch is a separate user ruling; this ticket is cut only)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-28); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md) — lettered child of the 207 family (`am`), cut after [TKT-207al](TKT-207al-mobile-tile-layout.md) (`al`). [TKT-207ai](TKT-207ai-late-joiner-remote-tile.md) is `open` and being implemented by another lane; this ticket neither edits nor gates that lane's files. This ticket adds the refresh-persistence half to the user's earlier in-place transition ruling ("In-place transition, no reload").

## Goal

After a user joins a live session from the preview, refreshing the browser keeps them **inside the room** and silently rejoins with a **fresh** verified join ticket — the preview/lobby never renders again, even for a first paint. A reload with no valid entitlement, an invalid marker, or a failed mint/ack fails closed to the existing actionable error surface and never renders a room or a preview stub. No ticket, token, peer id, alias, media state or participant list is reconstructed from browser storage: the marker is a room-id-scoped hint to re-run the same verified join flow, and all room state comes from the new socket's authoritative carriers. Mic/camera preferences and the display-name carrier stay truthful on the rejoin ([TKT-410f](TKT-410f-display-name-carrier.md)), and the Join ack, 401 envelope, tenant isolation and token/signing surface are byte-identical.

## Requirements

- **R1 — Refresh stays in the room, no preview flash.** Once a justified join has been attempted for a room id, a reload of that same `?preview=1` URL derives its mode from a persisted, room-id-scoped join marker; the in-call room renders directly with no lobby/preview UI at any paint. The URL's `?preview=1` is a default only when no valid marker exists. Supersedes: none.
- **R2 — Fresh verified rejoin, fail closed.** A rejoin re-runs the same verified join flow as a first join: a fresh per-attempt join ticket, the verified booking-derived authoritative peer id, and the closed authoritative peer carrier consumed from the new socket. No stale ticket, socket, alias or room state is reused. If entitlement is gone, the marker is invalid, or mint/ack fails, the page fails closed to the existing actionable error surface and renders neither room nor preview stub. Supersedes: none.
- **R3 — No fabricated state.** The persisted marker carries only room-id-scoped join intent: a strict `{ room_id, joined: true }` shape. It never holds a ticket, auth value, peer id, alias, producer id, stream, participant list or media state; no tile is fabricated from it and no stub tile renders on the rejoin path. Supersedes: none.
- **R4 — Prefs and display-name carrier truthful on rejoin.** At the rejoin the page re-reads [TKT-410f](TKT-410f-display-name-carrier.md)'s `csprng_rtc_media_prefs` and applies it to the real send tracks and local tile, and re-emits the validated, user-editable display name on the fresh `join` event. No mount-time snapshot or mount-only effect may stand in for either on the rejoin. Supersedes: none.
- **R5 — Security surface byte-identical.** The Join ack path, 401 envelope, `grpcAuthDenied`, join-ticket signing (algorithm/key/claims), tenant-room keying, and the five hash-locked security files stay byte-identical to baseline HEAD `380a3a98788f32b61d9108b0ec1a068557b5300b`. Supersedes: none.
- **R6 — No new dependency, env var or storage abstraction.** The rejoin uses existing `sessionStorage`, the existing signal connector/`join` seam, existing Jest/Nx targets, and the existing actionable error surface. No package, CLI, target, venue, port, credential or env name is added. Supersedes: none.
- **R7 — Hermetic mechanical proof.** Every proof bar is a source `grep -cF`/hash assertion or a Jest case driven by an injected fake socket and a fake `sessionStorage`, with no venue, pod, port-forward, browser-e2e or real credential. Every marker prints only after its assertions pass and is judged on its exact printed value. Supersedes: none.

## Background / context

**User clarification (2026-11-28):** after joining from the preview, a page refresh must keep the user **inside the room** (rejoining with a fresh ticket), never render the preview again. The earlier ruling was "In-place transition, no reload" — the join already transitions in place; this ticket adds only the refresh-persistence half. Recorded against `docs/sessions/2026-11-28.md`.

**Verified evidence at cut time (each needle re-grepped 2026-11-28):**

| Fact | Evidence |
| --- | --- |
| `?preview=1` is the sole preview/room gate today | `apps/web/src/app/session/[roomId]/page.tsx:1977` in the working tree carries `const preview = searchParams.get('preview') === '1'`; the same needle is at `:1862` at baseline HEAD `380a3a98788f32b61d9108b0ec1a068557b5300b` and current HEAD `7efac9e84eb5dbb2b943e8b59efdd2812acf747c`. The clarification's `:1968` pin names this same needle from the live tree; the line has drifted with the concurrent 207ai edit (`+172/-7` lines in the working-tree page). Bars assert the **needle**, never a line number. |
| `handleJoin` transitions to the room but does not change the URL or persist a joined marker | `apps/web/src/app/session/[roomId]/page.tsx:711` (`const handleJoin = useCallback(async () => {`), `:781` (`setPhaseBoth('joining')`), `:924` (`setPhaseBoth('in-call')`); no `navigate(...)` or storage write in that path. A reload of `?preview=1` therefore re-enters the lobby effect at `:565-570` and renders preview again. |
| The canonical entry links differ by route | `apps/web/src/app/session/page.tsx:346` — session index links to `/session/${item.id}?preview=1`; `apps/web/src/app/bookings/[bookingId]/page.tsx:223` — booked "Join live session" links to `/session/${encodeURIComponent(detail.view.id)}` with no preview query. Both must keep working. |
| No storage read exists in the room page today | `grep` for `sessionStorage`/`localStorage` in `apps/web/src/app/session/[roomId]/page.tsx` returns zero matches. [TKT-410f](TKT-410f-display-name-carrier.md) persists mic/camera booleans under one namespaced `sessionStorage` key `csprng_rtc_media_prefs` (TKT-410f:19, :31, :96) and requires the in-call room UI to re-read them on every (re)join/reconnect (TKT-410f:11, :98). |
| Ticket and socket are per-attempt, process-local state | `apps/web/src/lib/rtc/join-ticket.ts:1-8` (fresh ticket on EVERY connection attempt; consumed `jti` refuses replay), `:75-98` (`fetchJoinTicket` POSTs `cache: 'no-store'`, no retry); `apps/web/src/app/session/[roomId]/page.tsx:788-792` (`createJoinTicketAuth` in the socket `auth` callback). A reload must mint a fresh ticket and re-run the verified join, never reuse a stale one. |

**Web/TS QA constraint (207al/207ai precedent):** the web suite runs through Nx — the `@csprng/web` `test` target is `nx:run-commands` with `cwd: apps/web`, `command: jest`. Named cases are run with `FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='…' --testNamePattern='…' --runInBand --skip-nx-cache`; Jest pads its summary, Nx injects ANSI colour, and the spec marker is on stdout while the summary is on stderr — every bar captures `2>&1`, strips ANSI with `sed 's/\x1b\[[0-9;]*m//g'`, and judges the exact printed value. The full web suite is foreign-red (207al/207ai disclose the set); all bars are scoped through `--testPathPatterns`. No bar is run at cut; all ACs stay unticked until the implementation lands.

## Scope

- **In scope:**
  - `apps/web/src/app/session/[roomId]/page.tsx` — route mode derivation (persisted marker read with `?preview=1` as a default only), marker write on a justified join attempt, marker clear on explicit leave/teardown and on failure, a mount-triggered auto-join for a valid marker, and the prefs/display-name re-read at that rejoin. An `autoJoin` seam on the exported `CallScreen` keeps the lobby from rendering at first paint.
  - `apps/web/src/app/session/room-reload-persistence.spec.tsx` (NEW) — hermetic Jest cases `ROOM_RELOAD_PERSISTS` and `ROOM_RELOAD_FAILS_CLOSED`, with a fake socket, fake `sessionStorage` and fake ticket fetch.
  - `docs/tickets/README.md` — this ticket's index row only (cut-time bookkeeping).
- **Out of scope / non-goals:**
  - The ticket mint plane: `apps/web/src/lib/rtc/join-ticket.ts`, `POST /api/rtc/join-ticket`, gateway/Core mint, `CSPRNG_JOIN_TICKET_SECRET`, and the 401 envelope. Consumed byte-identically; no edit.
  - The authoritative peer carrier's wire shape (TKT-410's closed `room:peers`, TKT-207ai's `room:producers` seam, [ADR-022d](../adr/ADR-022-webrtc-sfu-signaling.md)) and Signal/Core production code. Consumed, never redefined.
  - TKT-207ai's late-joiner media implementation and its spec files, TKT-207al's tile layout, TKT-207aj/207ak scopes. Another lane owns each; no edit, no gate, no close dependency.
  - ADRs, migrations, schema, durable session storage, env changes, new packages, live venue, port-forward, browser-e2e, pixel/screenshot checks.
  - Changing the canonical links at `session/page.tsx:346` or `bookings/[bookingId]/page.tsx:223`; both routes keep their current URLs.
- **Interface boundaries:**
  - **This ticket's half (web page/state):** reading, writing and clearing the marker; deriving mode from it; skipping preview and invoking the existing `handleJoin` on remount; re-reading prefs and re-emitting the validated display name at rejoin.
  - **Existing lanes' half:** ticket mint (web BFF → gateway → Core, TKT-207y/207x/207t), verified booking read / authoritative peer id (TKT-410/410e, TKT-207ai's in-flight role), and the closed peer/producer carrier (TKT-410 R3, TKT-207aj under ADR-022d). The rejoin calls those seams the same way a first join does; it does not implement, widen or byte-edit them.
  - Consumes `sessionStorage` and the validated-parse pattern of `apps/web/src/lib/provisional/api.ts:44-70` (TKT-410f:59) as a **pattern only**; the provisional token and its key are untouched.

## Implementation details

- **Marker (pinned contract decision, recorded in the Decision log).** One key `csprng_rtc_room_state` in `sessionStorage` (tab-scoped, never `localStorage`). Stored value is exactly `JSON.stringify({ room_id: <current roomId>, joined: true })` — a strict two-key shape. Read is SSR-safe (`typeof window === 'undefined'` → no marker), wrapped in `try/catch`, and accepts a marker **only** when `room_id` is string-equal to the current `params.roomId` and `joined === true` with exactly those two keys; absent, corrupt, malformed or wrong-room values are treated as no marker (fail closed to URL default). The read/write/clear lives in `apps/web/src/app/session/[roomId]/page.tsx` itself (no new helper module), so AC1/AC2's page-scoped source bars are deterministic.
- **Mode derivation (pinned).** In `SessionRoomRoute`, compute `const marker = readRoomJoinMarker(roomId)` and `const preview = searchParams.get('preview') === '1' && marker === null`. Pass `autoJoin={marker !== null}` to the exported `CallScreen` (exported at `page.tsx:487`). With `autoJoin === true`, `CallScreen` initializes `phase` to `'joining'` (never `'lobby'`) and a one-shot mount effect calls the existing `handleJoin()` — fresh socket, fresh alias via `newRoomAlias()`, fresh ticket via the existing auth callback. The existing `!preview && lobby → navigate('?preview=1')` effect at `:565-570` is skipped when `autoJoin` is true. This is what removes the preview flash.
- **Marker lifecycle (pinned).** Write the marker at the start of a justified join attempt, after room-id validity and the booking-derived role/authoritative-peer checks pass (never before them). Clear it on explicit leave/end/teardown and on every refused/failed join (`JoinError`, 401, missing entitlement, connect-refused, join timeout). A cleared marker means a later reload falls back to `?preview=1` normally.
- **Rejoin truth (pinned).** The rejoin re-runs `handleJoin` verbatim: verified booking read → authoritative peer id → `createJoinTicketAuth` mint → `join` emit → router caps → real Join ack → media plane → closed peer carrier → tiles. Tiles are built only from the fresh socket's carrier; nothing is restored from storage. At that rejoin, re-read `csprng_rtc_media_prefs` and apply to real send tracks via `track.enabled` and the local tile, and re-emit the validated display name on `join` (TKT-410f R9/R11).
- **Hermetic fixtures (pinned).** `apps/web/src/app/session/room-reload-persistence.spec.tsx` — top-level case names contain exactly `ROOM_RELOAD_PERSISTS` and `ROOM_RELOAD_FAILS_CLOSED`; markers printed exactly `    ROOM_RELOAD_PERSISTS=1` and `    ROOM_RELOAD_FAILS_CLOSED=1` (four leading spaces), once each, only after every assertion passes. The positive case mounts `CallScreen` with `preview=true`, joins, seeds `sessionStorage` with the strict marker, remounts with the marker, and asserts: no `Check your devices` heading and no `aria-label="Join form"` at any paint, two distinct ticket mints with different `jti` values, a fresh `join` emit, and a remote tile whose identity comes only from the fake socket's closed peer set. The negative case seeds an invalid/wrong-room marker or a booking read with no entitlement and asserts the actionable error banner plus no room grid and no stub tile, and that the marker is cleared. The fake socket is injected through the existing `deps.signalingConnector` seam; `fetch` is faked for `/api/rtc/join-ticket`; no venue, token, credential or `getUserMedia` is used.
- **Baseline anchor:** HEAD `380a3a98788f32b61d9108b0ec1a068557b5300b` is the byte anchor for R5. The five hash-locked files are clean against it at cut; AC5 also asserts the Join ack call sites by needle, never by a shifting line range.
- **No new dependency, CLI, target, env or venue** is introduced. Lint/typecheck for touched paths use the repo's existing `npx tsc --noEmit -p apps/web/tsconfig.json` and `npx eslint <paths>` instruments.

## Plan

1. Read [TKT-410f](TKT-410f-display-name-carrier.md)'s prefs seam and the current `handleJoin`/`SessionRoomRoute` flow; keep the marker seam inside `page.tsx` and do not touch 207ai's in-flight media hunks.
2. Land the marker read/write/clear, mode derivation and `autoJoin` seam in `apps/web/src/app/session/[roomId]/page.tsx`, then the rejoin prefs/display-name re-read, in one logical commit with `Refs: TKT-207am`.
3. Add `apps/web/src/app/session/room-reload-persistence.spec.tsx` with the two pinned cases and markers; run every AC bar verbatim and paste outputs into `## Verification`.
4. QA gate (owner: frontend-testing + frontend-qa + frontend-lead): run the scoped named-case suites, `npx tsc --noEmit -p apps/web/tsconfig.json`, scoped `npx eslint`, and have the team lead perform the QA-stage code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`; then run the read-only doc-integrity gate.
5. Lead close-out (owner: frontend-lead): verify 100% of ACs ticked, all commits landed with `Refs: TKT-207am`, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` to `done` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Cut the refresh-persistence half as lettered child `TKT-207am` (feature, P1) after `TKT-207al` | The user's in-place join transition is already ruled ("In-place transition, no reload"); the new clarification is the reload half. A separate lettered child keeps one lane and one close bar and leaves 207ai's in-flight implementation untouched. | Numeric ticket (rejected: breaks 207-family letter sequencing), folding into 207ai or 207al (rejected: both are foreign scopes, one `open` and being implemented), editing the parent (rejected: parent is a phase map, not a build slice) |
| 2026-11-28 | Persist a room-id-scoped joined marker and make `?preview=1` a default only when no valid marker exists | `handleJoin` (`page.tsx:711`) transitions phase in memory and leaves the URL at `?preview=1`, so a reload re-enters the preview effect at `:565-570` — the reported defect. A marker keyed by room id makes the mode survive a reload without changing the canonical URLs used by the session index (`session/page.tsx:346`) and the booked Join link (`bookings/[bookingId]/page.tsx:223`). | Keep `?preview=1` in the URL and rely on it (rejected: it is the defect — a reload renders preview again), persist only a boolean and skip the entitlement re-check (rejected: an entitlement revoked between visits would rejoin fail-open), navigate to a separate room route (rejected: breaks the user's in-place ruling and both canonical links), reuse the old ticket (rejected: per-attempt and consumed `jti`; replay is refused and the socket is process-local) |
| 2026-11-28 | Pin one namespaced storage contract: `csprng_rtc_room_state` in `sessionStorage` with strict `{ room_id, joined: true }`, read/written/cleared in the page file | One key with a strict two-field shape keeps the persisted surface minimal and mechanically assertable; the room-id field prevents cross-room bleed, and the page-local seam makes AC1/AC2's source bars deterministic. `sessionStorage` matches [TKT-410f](TKT-410f-display-name-carrier.md)'s tab-scoped key and its `try/catch` validated-parse pattern (`apps/web/src/lib/provisional/api.ts:44-70`). | `csprng_rtc_media_prefs` reused (rejected: different contract/shape and two booleans only), `localStorage` (rejected: wider and longer-lived than the tab-scoped precedent), storing ticket/auth/peers/media in the marker (rejected: stale-ticket reuse plus fabricated state), a new helper module (rejected: unpinned seam; AC1 targets the page), no room-id field (rejected: cross-room bleed) |
| 2026-11-28 | Rejoin by re-running the verified join, fail closed on any refusal, with hermetic proof only | A reload must mint a fresh ticket through the existing auth callback and consume the authoritative carrier from the new socket; reconstructing room state from storage would fake entitlement and participants. The proof runs on a fake socket and fake storage so it is deterministic on a clean machine. | Restoring prior room state from storage (rejected: fabricated participants/media, violates R3), a live browser-e2e or venue proof (rejected: no venue in this ticket and not mechanically scoped), a whole-suite Jest run (rejected: foreign-red), hashing a fixed `page.tsx` line range (rejected: 207ai's concurrent edit shifts line numbers) |

## Acceptance criteria

- [ ] **AC1 — `?preview=1` is no longer the sole mode gate: the persisted-marker read exists in the page. (R1)** Pass bar: `d='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$d" && test "$(grep -cF 'csprng_rtc_room_state' "$d")" -ge 1 && echo OK` → exit 0 and `OK` (pre-work: RED — zero matches at cut). Supersedes: none.
- [ ] **AC2 — No stale ticket, auth value or fabricated room state is stored in the marker. (R3)** Pass bar: `d='apps/web/src/app/session/[roomId]/page.tsx'; test -f "$d" && lines=$(grep -F 'csprng_rtc_room_state' "$d" | grep -F 'sessionStorage') && test -n "$lines" && test "$(printf '%s\n' "$lines" | grep -cEi 'ticket|peer|alias|producer|stream|auth')" -eq 0 && echo OK` → exit 0 and `OK` (pre-work: RED — no storage line at cut). Supersedes: none.
- [ ] **AC3 — A remount with a valid marker stays in the room, mints a fresh ticket and re-establishes the authoritative peer set. (R1, R2, R3, R4, R7)** Pass bar: `f=apps/web/src/app/session/room-reload-persistence.spec.tsx; test -f "$f" || exit 1; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-reload-persistence\.spec' --testNamePattern='ROOM_RELOAD_PERSISTS' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; clean=$(printf '%s\n' "$out" | sed 's/\x1b\[[0-9;]*m//g'); printf '%s\n' "$clean" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$clean" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$clean" | grep -cF -- 'FAIL')" -eq 0 && test "$(printf '%s\n' "$clean" | grep -cFx -- '    ROOM_RELOAD_PERSISTS=1')" -eq 1 && echo OK` → exit 0 and `OK` (pre-work: RED — spec file absent). Supersedes: none.
- [ ] **AC4 — An invalid marker or missing entitlement fails closed with an actionable error and no room or preview stub. (R2, R4, R7)** Pass bar: `f=apps/web/src/app/session/room-reload-persistence.spec.tsx; test -f "$f" || exit 1; out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-reload-persistence\.spec' --testNamePattern='ROOM_RELOAD_FAILS_CLOSED' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }; clean=$(printf '%s\n' "$out" | sed 's/\x1b\[[0-9;]*m//g'); printf '%s\n' "$clean" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$clean" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$clean" | grep -cF -- 'FAIL')" -eq 0 && test "$(printf '%s\n' "$clean" | grep -cFx -- '    ROOM_RELOAD_FAILS_CLOSED=1')" -eq 1 && echo OK` → exit 0 and `OK` (pre-work: RED — spec file absent). Supersedes: none.
- [ ] **AC5 — Join ack, 401 envelope, tenant-room key and signing/security files are byte-identical to baseline. (R5, R6)** NO-REGRESSION GUARD (green at cut; must stay green). Pass bar: `set -e; head=380a3a98788f32b61d9108b0ec1a068557b5300b; for f in apps/web/src/app/api/rtc/join-ticket/route.ts apps/gateway/src/auth/auth.service.ts apps/core/internal/server/auth_grpc.go apps/core/internal/server/auth_grpc_join_ticket.go apps/signal/src/rtc/room_map.rs; do test "$(git hash-object "$f")" = "$(git rev-parse "$head:$f")" || exit 1; done; p='apps/web/src/app/session/[roomId]/page.tsx'; m=apps/web/src/lib/rtc/media-negotiation.ts; test "$(grep -cF 'const ack = await awaitJoinAck(' "$p")" -ge 1 && test "$(grep -cF 'export async function awaitJoinAck(' "$m")" -ge 1 && echo OK` → exit 0 and `OK`. Supersedes: none.

## AC waivers

None.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1 verbatim bar                         → exit 0 + OK (marker read present in the page)
AC2 verbatim bar                         → exit 0 + OK (no ticket/auth/peer/media in the marker)
AC3 verbatim bar                         → exit 0 + OK (ROOM_RELOAD_PERSISTS=1 printed once)
AC4 verbatim bar                         → exit 0 + OK (ROOM_RELOAD_FAILS_CLOSED=1 printed once)
AC5 verbatim bar                         → exit 0 + OK (security/ack bytes unchanged)
npx tsc --noEmit -p apps/web/tsconfig.json, npx eslint <touched paths> --max-warnings=0
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION 0
```

No bar is run at cut; all five boxes stay unticked until the implementation lands and each printed value matches its pin.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-28 | project-manager | Cut: draft ticket + README index row | Pending implementation; no AC ticked, no dispatch |
| — | frontend-testing | QA gate: scoped `ROOM_RELOAD_PERSISTS` / `ROOM_RELOAD_FAILS_CLOSED` suites | Pending: exit 0 + printed values |
| — | frontend-qa | Static gate: `npx tsc --noEmit` + scoped `npx eslint` | Pending: exit 0, no findings |
| — | frontend-lead | **Code review (QA stage) — grade <A\|A+>** | Pending: per-criterion findings with evidence |
| — | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | Pending: exit 0, REGRESSION 0 |
| — | frontend-lead | Close verdict + commit SHAs | Pending: ACs 5/5 ticked, Status → done |

## Files touched (TKT-207am)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-207am-room-reload-persistence.md | 2026-11-28 | pending |
| docs/tickets/README.md | 2026-11-28 | pending — this ticket's index row only |
| apps/web/src/app/session/[roomId]/page.tsx | pending | pending — marker seam, mode derivation, auto-join |
| apps/web/src/app/session/room-reload-persistence.spec.tsx | pending | pending — hermetic cases (new) |

## Risks / open questions

- **Concurrent edit in `page.tsx`.** TKT-207ai is being implemented by another lane in the same file; this ticket's bars assert needles, not line numbers, and no AC waits on 207ai landing. An irreconcilable interleave is escalated to the Supervisor, never resolved by reverting another lane's work.
- **First paint must be the room.** A marker-driven `autoJoin` must initialize the phase outside `'lobby'`; otherwise the reload renders the lobby for one frame before the join effect runs and R1 fails even though the fixture eventually sees a room.
- **Marker is a hint, not state.** Any implementer tempted to cache peers, a ticket or media state in storage defeats R2/R3; AC2 is the scoped source guard and the negative Jest case is the behavioral guard.
- **Entitlement can change between visits.** The marker never bypasses the verified booking read and mint; a revoked entitlement must clear the marker and show the actionable error (AC4).
- **Full web suite is foreign-red** (207al/207ai disclose the set). All bars are scoped through `--testPathPatterns` / `--testNamePattern`.
- **Not dispatched.** Promotion pre-flight (two read-only lanes, every bar executed, ACCEPT, max 10 passes) is a gate that runs before dispatch; a `draft → open` flip and the implementation dispatch remain separate user rulings. No push.
