<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Session-card presence indicator — render the real `room:state` count on both in-call pages

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, booking
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** TKT-207af (pins the `room:state` event name and closed `{ room_id, peer_count }` payload), TKT-207 (parent family owning the live-session surface), TKT-207n (session page real-participant rule — no fabricated peer), TKT-207o (conference page real-participant rule — no fabricated headcount). TKT-207h is adjacent, **not** a dependency: this slice edits only the two in-call page files and new specs, not 207h's loop-debug page or its `components/call/` files.
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Governing constraint:** ADR-052 D5 keeps this count display-only (no mint predicate); ADR-051 D1 keeps `tenant.sessions` out of the read path. Neither gates this slice.

## Goal

Both in-call surfaces show the **real** room headcount on the call card: "N participants in room" (or the existing "N participants" string) sourced from Signal's `room:state` event. When the event has not arrived, the card shows only the local participant — never a fabricated peer, never a role label, never a stale number presented as live.

## Requirements

- **R1 — Typed socket contract.** `SignalingSocket` carries a typed `room:state` listener with the closed `RoomStatePayload` shape `{ room_id: string, peer_count: number }`; malformed payloads and events for another room are ignored. Supersedes: none.
- **R2 — Real count on both live pages.** `session/[roomId]` and `conference/[roomId]` register the listener beside their existing connect/disconnect handlers and render the received count from `CallTopBar.participantCount` (session) or the page's existing participant-count span (conference). Supersedes: none.
- **R3 — Fail closed.** With no event, the display is the local participant only; on disconnect/teardown the received count is cleared, and a reconnect waits for a fresh event. No fabricated peer tile, no "Provider is online", no role inference, no stale-live count. Supersedes: none.
- **R4 — No out-of-scope surface.** No `/session` stub list, booking-detail card, Core/Gateway/BFF change, mint/roster schema change, or role-aware presence vocabulary. Supersedes: none.

## Background / context

The count already exists on the wire side but nothing consumes it:

- `apps/web/src/lib/rtc/transport.ts` → `SignalingSocket` is a structural interface with only a generic `on(event: string, listener: (...args: unknown[]) => void)`; there is no `room:state` event and no typed payload.
- `apps/web/src/components/call/CallTopBar.tsx` → `CallTopBarProps.participantCount?: number` already renders `{participantCount} participants` when the prop is a number. On `apps/web/src/app/session/[roomId]/page.tsx` the `<CallTopBar … />` call site does **not** pass it, so the affordance is currently unused.
- `apps/web/src/app/session/[roomId]/page.tsx` and `apps/web/src/app/conference/[roomId]/page.tsx` register only `connect_error`, `disconnect`, `connect`, `call-ended`, and (conference) `room-full` handlers; neither listens for a server-initiated presence event.
- `conference/[roomId]/page.tsx` has its own topbar with an inline `{participantCount} participants` span; it does **not** currently import `CallTopBar`. Both pages keep `remoteParticipants = []` by design: [TKT-207n](TKT-207n-live-room-real-participants.md) and [TKT-207o](TKT-207o-conference-room-real-participants.md) forbid fabricating a peer, so a presence number must never become a tile.
- The pre-join cards (`/session` stub list, booking-detail card) have no socket and no honest presence carrier; they are deliberately out of scope.
- [TKT-207af](TKT-207af-signal-room-presence-event.md) pins the producer side: event name `room:state`, payload exactly `{ room_id, peer_count }`, tenant-scoped delivery, no peer ids or roles.

"Provider is online" is rejected: Signal's peer state has no role label, so that string would either fabricate a role or require a product/security decision outside this family. The honest display is a count.

## Scope

- In scope:
  - `SignalingSocket`: a typed `room:state` listener and `RoomStatePayload` type in `apps/web/src/lib/rtc/transport.ts`.
  - `session/[roomId]` in-call page: register the listener beside the existing handlers, keep the last valid count while connected, pass it to `CallTopBar.participantCount`, clear on disconnect/teardown.
  - `conference/[roomId]` in-call page: register the same listener and render the count through that page's existing `{participantCount} participants` span, with the same clear-on-disconnect behavior.
  - Hermetic Jest specs for the typed listener and both pages, driven through the existing `deps` seam with the signaling config module mocked.
- Out of scope / non-goals:
  - `/session` stub list, booking-detail card, lobby/pre-join presence, and any other surface without a socket.
  - Any Core, Gateway, BFF, HTTP, database, schema, or proto change; any roster read.
  - Any mint, join-admission, no-show, or notification behavior — the count is display-only under ADR-052 D5.
  - "Provider is online", provider/participant roles, peer names/ids, or any role-aware presence vocabulary.
  - Changing how remote participant **tiles** are built: the tile list stays the real participant set from TKT-207n/o. A count never creates a tile.
  - The Signal producer side ([TKT-207af](TKT-207af-signal-room-presence-event.md)) and any live-venue demo.

### Boundary table

| Interface consumed | This ticket's half | Owning ticket's half |
| ------------------ | ------------------ | -------------------- |
| `room:state` event (`TKT-207af`) | Type the listener, validate `{ room_id, peer_count }`, check `room_id` against the joined room | TKT-207af owns emit points, payload shape, tenant-scoped delivery, and fail-closed server posture |
| `SignalingSocket` (`transport.ts`) | Add the typed `room:state` overload and the exported payload type/constant; keep the generic `on` intact | TKT-207e owns the transport lifecycle and RtcTransport; unchanged here |
| `CallTopBar.participantCount` (`components/call/CallTopBar.tsx`) | Pass the received count at the session call site; reuse the existing render string | TKT-207h owns the call-screen surface; no prop/CSS redesign here |
| Conference topbar count span (`conference/[roomId]/page.tsx`) | Feed the same presence state into the existing span | TKT-207o owns the real participant set the tiles render; unchanged here |
| `deps` seam on both pages | Inject a fake socket in the new specs; leave the live route untouched | TKT-207n/o own the seam's shape; no new injected mock-world fields |

## Implementation details

- **Transport contract** — in `apps/web/src/lib/rtc/transport.ts`, export `ROOM_STATE_EVENT = 'room:state'` and `RoomStatePayload { room_id: string; peer_count: number }`. Add a typed overload of `SignalingSocket.on` for the literal `'room:state'` whose listener receives `RoomStatePayload`, while leaving the existing generic `on(event: string, …)` signature working for all other events. Do not add a second socket type and do not change `emit`/`close`/`connected`.
- **Boundary validation** — at the typed listener, ignore a payload that is not an object, whose `room_id` is not a string equal to the joined room id, or whose `peer_count` is not a non-negative integer. An ignored payload changes no state; no throw and no toast. This is fail-closed against a malformed or wrong-room event.
- **Session page** — register `socket.on('room:state', …)` in the same handler block as `connect_error`/`disconnect`/`connect`/`call-ended` (the block around the existing `socketRef.current` assignment). Keep the last valid `peer_count` in page state while the socket is connected; pass it to `<CallTopBar participantCount={…} />`. With no event yet, pass no count (the prop stays `undefined`, so the topbar renders no participant string and the local tile is the only participant). On `disconnect` and on teardown, clear the state to "no count"; after a reconnect, wait for a fresh event before showing a count again.
- **Conference page** — register the same listener beside its existing `connect_error`/`disconnect`/`connect`/`call-ended`/`room-full` handlers. Render the received `peer_count` through the page's existing `{participantCount} participants` topbar span; before the first event, that span shows the local-only count (1) exactly as it does today. Clear to local-only on `disconnect`/teardown and on reconnect wait for a fresh event. The tile list and the People/filmstrip counts continue to read the real participant set — only the presence label reads the event.
- **Display string** — "N participants in room" on the session card via the existing `CallTopBar` string, or the conference page's existing "N participants" string. Never "Provider is online", never a provider label, never a name or id from the wire.
- **No fabrication** — the count never seeds `remoteParticipants`, never creates a tile, and never substitutes for a missing device stream. One participant with a `peer_count` of 2 still renders one tile until a real remote exists.
- **Specs (hermetic)** — `apps/web/src/lib/rtc/room-state.spec.ts` for the typed listener and boundary validation; `apps/web/src/app/session/room-presence.spec.tsx` and `apps/web/src/app/conference/room-presence.spec.tsx` for the two pages. Each page spec mocks `@/lib/rtc/config` (`SIGNAL_URL: 'wss://signal.stub/rtc'`) and drives the page through its `deps` seam with a fake `signalingConnector`, `deviceFactory`, and `backendLoader`; no `apps/web/.env`, no live server, no manual UI check.
- **Boundary** — consumed-interface splits are in the Scope boundary table; no contract decision is left to the implementer.

## Prerequisites

- **TKT-207af event contract** must be pinned as written here: event name `room:state`, payload exactly `{ room_id, peer_count }`. This cut depends on that contract; it does not re-derive or amend it. The web work may be authored against a fake matching that contract, but the page ACs do not require the Signal slice to be `done` (AC STANDARD rule 3: no AC satisfiable only by another ticket's work).
- **No live infra** — all bars are Jest, grep, and static gates; no port, DSN, or venue. STOP LINE: if the web toolchain cannot run, record the exact missing command/path and stop; never point a spec at a live signal URL.
- **Not a dispatch authorization:** all ACs stay unticked at cut. Draft pre-flight and dispatch remain separate, later decisions.

## Plan

1. Add `ROOM_STATE_EVENT`, `RoomStatePayload`, and the typed `on('room:state', …)` overload in `apps/web/src/lib/rtc/transport.ts`, with boundary validation.
2. Wire the listener, count state, and clear-on-disconnect into `session/[roomId]/page.tsx` and `conference/[roomId]/page.tsx`; add the three hermetic specs through their `deps` seams.
3. QA gate (owner: testing + QA agents + team lead): run the scoped Jest suites and the static gates (`npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns=…`, scoped `npx eslint`, `npx tsc --noEmit -p apps/web/tsconfig.json`, `bash scripts/ci/rtc-interim-deny.sh`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. Typecheck is judged on its printed value with the known foreign `booking.spec.tsx` baseline excluded from this slice's paths.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut under TKT-207 as `207ag`, `draft`, feature P2, tags `frontend, booking`, depending on 207af's contract | The presence card is part of the live-session surface the family owns; P2 matches the Signal producer slice so the pair can be reviewed together. Double-letter suffixes are accepted by `gate-ticket-uniqueness.mjs`. | Standalone ticket — rejected: the family map and close bar are where room-surface work is tracked; `open` at cut — rejected: pre-flight has not run and dispatch is the user's ruling. |
| 2026-11-27 | Render a count, and explicitly reject "Provider is online" | Signal has no role on any peer state; a provider label would fabricate a role or need a separate product/security decision. The honest display is the real count from `RoomLifecyclePort::peer_count`. | Role field on the wire — rejected: no authoritative carrier, and it widens TKT-207af's closed payload; inferring from join order — rejected: first-joiner as provider was removed in TKT-207w. |
| 2026-11-27 | Reject a Core/BFF read path for presence | Core deliberately has no live roster (ADR-022b / ADR-052 D5), and ADR-051 D1 gives the workflow ownership of `tenant.sessions`. A web read path would add a new surface and tempt a roster semantic into a display-only count. | Core/GRPC presence RPC — rejected: new surface and no authoritative roster behind it; polling `tenant.sessions` — rejected: it is a lifecycle table, not a live roster, and polling would present stale data as live. |
| 2026-11-27 | Session uses `CallTopBar.participantCount`; conference uses its existing count span | The two surfaces are materially different: session already renders `CallTopBar` but omits the prop, while conference has its own topbar and does not import the component. Pinning both tracks avoids leaving a contract decision to the implementer. | Forcing `CallTopBar` into the conference page — rejected: a component redesign outside this slice; leaving the conference count untouched — rejected: the user asked for both in-call surfaces. |
| 2026-11-27 | Fail closed to local-only; clear on disconnect/teardown; require a fresh event after reconnect | A count is a point-in-time observation. Without a clear rule, a stale number would be presented as live after the socket drops. The tile list stays the real participant set so a count can never fabricate a peer. | Showing the last count across reconnect — rejected: stale-as-live; seeding remote participants from the count — rejected: TKT-207n/o forbid fabricated peers; a synthetic provider tile — rejected: no role exists. |
| 2026-11-27 | Exclude pre-join cards, booking detail, mint/roster, and all Core/Gateway changes | Those surfaces have no socket and no honest count carrier; any of those changes would widen a display-only slice into an admission or data-contract change under ADR-052 D5. | Adding a presence label to the booking card — rejected: no live socket there, so it would be fabricated; gating Join on `peer_count` — rejected: supersedes STANDING-only admission without an amendment. |
| 2026-11-27 | Hermetic specs via the existing `deps` seam with the config module mocked | Both pages already have injectable sockets and a mocked-config precedent; a spec that depends on `apps/web/.env` or a live signal would be machine-dependent and could silently no-op the Join click. | Manual UI verification — rejected: AC STANDARD rule 2 forbids an eyeball bar; live e2e — rejected: no venue needed for a display contract. |
| 2026-11-27 | Add the `**Depends on:**` header in the 404-family form and cite TKT-207h as adjacent, not a dependency | TKT-207af pins the event contract this consumer renders; TKT-207 owns the surface family; TKT-207n/o own the no-fabricated-peer rules the display must preserve. TKT-207h owns the loop-debug page and `components/call/` files; this slice edits neither (it only passes a prop at the session call site), so naming 207h as a blocker would be untruthful. | Listing TKT-207h as a dependency — rejected: no 207h-owned file is touched; omitting the header — rejected: consumed contracts and no-fabrication constraints would be invisible to a header-level planner. |

## Acceptance criteria

- [ ] **AC1 — `SignalingSocket` has a typed `room:state` listener with a validated payload (R1).** Pass bar: `set -o pipefail; npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/rtc/room-state' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -q 'ROOM_STATE_TYPED' && echo OK` → exit 0, output `OK` (the marker is printed only by the spec that drives a typed listener and asserts a wrong-room/malformed payload is ignored).
- [ ] **AC2 — The session in-call page renders the received count and clears it on disconnect (R2, R3).** Pass bar: `set -o pipefail; npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/session/room-presence' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -q 'SESSION_PRESENCE_FROM_EVENT' && echo OK` → exit 0, output `OK` (the spec asserts no count before the event, the count after it, and local-only after `disconnect`).
- [ ] **AC3 — The conference in-call page renders the received count and clears it on disconnect (R2, R3).** Pass bar: `set -o pipefail; npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/conference/room-presence' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -q 'CONF_PRESENCE_FROM_EVENT' && echo OK` → exit 0, output `OK`.
- [ ] **AC4 — No fabricated-presence vocabulary appears on either in-call page (R3).** Pass bar: `test -s 'apps/web/src/app/session/[roomId]/page.tsx' && test -s 'apps/web/src/app/conference/[roomId]/page.tsx' && ! rg -q 'Provider is online|participantCount\s*=\s*[1-9][0-9]*' 'apps/web/src/app/session/[roomId]/page.tsx' 'apps/web/src/app/conference/[roomId]/page.tsx' && echo OK` → exit 0, output `OK` (the two `test -s` guards prevent a vacuous green on missing files).
- [ ] **AC5 — No pre-join, booking-detail, Core, Gateway, or proto surface landed under this footer (R4).** Pass bar: `test -n "$(git log --format='%H' --grep='Refs: TKT-207ag')" && git log --format='%H' --grep='Refs: TKT-207ag' | xargs -I{} git diff --name-only {}^! -- apps/web/src/app/session/page.tsx apps/web/src/app/booking apps/core apps/gateway proto | wc -l | grep -qx '0' && echo OK` → exit 0, output `OK`.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Cut-time baseline probes (repo root, 2026-11-27):

```
rg -n 'participantCount' apps/web/src/components/call/CallTopBar.tsx → prop declared at :18 and rendered at :60-63
sed -n '1203,1213p' 'apps/web/src/app/session/[roomId]/page.tsx' → CallTopBar call site passes no participantCount
rg -n 'room:state' apps/web/src/lib/rtc/transport.ts → no match (no typed presence event today)
sed -n '724,730p' 'apps/web/src/app/conference/[roomId]/page.tsx' → only connect_error/disconnect/call-ended/room-full handlers
```

Implementation pastes the five AC bars and the static gates here; QA rows are filed under `## Audit`.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | project-manager | Cut: ticket authored, Status draft, P2 | AC1–AC5 written with exact command pass bars; 7 decision rows seeded; consumes TKT-207af's pinned contract |

## Files touched (TKT-207ag)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-207ag-session-card-presence-indicator.md` | 2026-11-27 | (pending) |
| `apps/web/src/lib/rtc/transport.ts` | (pending) | (pending) |
| `apps/web/src/app/session/[roomId]/page.tsx` | (pending) | (pending) |
| `apps/web/src/app/conference/[roomId]/page.tsx` | (pending) | (pending) |
| `apps/web/src/lib/rtc/room-state.spec.ts` | (pending) | (pending) |
| `apps/web/src/app/session/room-presence.spec.tsx` | (pending) | (pending) |
| `apps/web/src/app/conference/room-presence.spec.tsx` | (pending) | (pending) |
| `docs/tickets/README.md` (index row) | 2026-11-27 | (pending) |
| `docs/tickets/TKT-207-live-session-connect.md` (parent map) | 2026-11-27 | (pending) |

## Risks / open questions

- **Consumer correctness is the whole slice.** The count must never become a tile or a role claim; if a future feature needs provider identity, it needs an authoritative role source and its own decision, not a UI inference.
- **Freshness.** The event has no sequence number; clearing on disconnect and waiting for a fresh event after reconnect is the pinned defense against showing a stale count as live.
- **Two topbars.** Session and conference render counts differently; the ticket pins both tracks so the implementer does not invent a shared component redesign.
- **Draft stage.** No pre-flight, promotion, or dispatch happens in this cut; the Signal contract is pinned by TKT-207af and the ACs are runnable against fakes.
