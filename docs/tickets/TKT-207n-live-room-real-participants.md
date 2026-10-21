<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207n — Live room pages fabricate media and phantom participants: the tile surface must render the REAL participant set

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend
- **Status:** draft (pre-flight review pending)
- **Responsible agent:** frontend-dev (web RTC surfaces; parent TKT-207)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-10-21); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md) — this ticket is a lettered child of the 207 family (`n`), cut under the user's direction 2026-10-21. The call-screen SURFACE OWNER remains [TKT-207h](TKT-207h-call-screen-ui.md) (`in-progress`, owner frontend-lead); this slice does not change that page's behaviour contract, its status readout, or its markers.

## Goal

The live room pages render the REAL participant set: exactly one tile per participant who is actually connected, carrying the real media (the local participant carries the real camera stream), and no fabricated frame and no phantom participant. A one-participant session shows ONE tile that owns the stage.

## Background / context

**The reported defect (user, 2026-10-21):** the session shows 1 participant but already has 2 video frames, and the layout is broken.

**Diagnosis (executed evidence, 2026-10-21 — every anchor re-grepped at cut time):**

| Fact | Evidence |
| --- | --- |
| The session page FABRICATES BOTH streams on join | `apps/web/src/app/session/[roomId]/page.tsx:750-753` — `const local = makeMediaStream(); const remote = makeMediaStream(); setLocalStream(local); setRemoteStream(remote);` |
| The factory is a mock: an EMPTY `MediaStream` (no tracks) or `{}` | `…/session/[roomId]/page.tsx:318-326` — `new MediaStream()` / `return {} as MediaStream` |
| The REAL camera is DISCARDED at join | the lobby holds the real `getUserMedia` stream (`…/session/[roomId]/page.tsx:527-533` → `previewStream`), but the in-call local tile is fed the mock instead |
| The remote participant is a hard-coded fixture | `…/session/[roomId]/page.tsx:112-130` — `remoteName: 'Alice Chen'` (fallback `'Guest'`) |
| The in-call grid always renders exactly TWO tiles | `…/session/[roomId]/page.tsx:1377-1415` — one remote `<li>` + one local `<li>`, unconditionally |
| The layout is a fixed two-pane composition | the inline `ROOM_CSS` at `…/session/[roomId]/page.tsx:183-193` — `.cs-tiles { display:flex; gap:16px }`, `.cs-tile-remote { flex:1 }`, `.cs-tile-local { width:280px }` (and the ≤768px rule absolutely positions both) — so with one real participant the stage is a phantom and the local tile is squeezed into a 280px PiP |
| The conference page has the SAME class of defect | `…/conference/[roomId]/page.tsx:346` (mock factory), `:841-844` — `const local = pendingLocalStreamRef.current ?? makeMediaStream();` and `remotes[p.id] = makeMediaStream();` for EVERY entry of the hard-coded `PARTICIPANTS` list (`:142-149` — Sarah Chen, John Davis, Maria Kim, Alex Lee, Priya Patel, Tom Wilson) |
| …and six phantom tiles | `…/conference/[roomId]/page.tsx:1254`, `:1267`, `:1278-1283` (the `PARTICIPANTS` map), `:1298` — each with an empty mock stream |
| The mock world is what the specs assert, through the `deps` seam | `apps/web/src/app/conference/room.callscreen.spec.tsx:298-299` (`remoteTile('Sarah Chen').srcObject` not null; same for John Davis) and `apps/web/src/app/session/room.callscreen.spec.tsx:266` (`getByLabelText('Alice Chen video')`); the pages take `deps?: CallScreenDeps` / `deps?: ConferenceRoomDeps` (`session:449`, `conference:376`) |

**Mechanism:** these pages were built as MOCK-CONFORMANT surfaces (TKT-207h's S3/S4 scope, against `docs/design/conference/room.html`). The mock world — the seeded participant names AND the fake streams — was baked INTO the live pages instead of being INJECTED through the `deps` seam the specs already use. A real 1-1 session therefore renders the mock world: two tiles, both carrying empty mock streams, on a two-pane layout composed for a remote peer that is not there. The two frames are not "the camera shown twice" — they are a fabricated remote and a fabricated local, with the real camera dropped at join.

**Why nothing caught it:** the specs assert the mock world (which is what the pages produce), and jsdom cannot paint frames or distinguish an empty `MediaStream` from a live one. A mock-conformance surface and a live surface look identical to the current suite.

## Scope

- In scope:
  - The mock world becomes INJECTABLE through the existing deps seams (`CallScreenDeps`, `ConferenceRoomDeps`): the participant list and the per-participant stream source are supplied by the caller, and the two existing callscreen specs inject the mock world they already assert.
  - The LIVE path (no injected participants) renders the REAL participant set only: the local participant carrying the REAL device stream, plus one tile per REAL remote stream.
  - No fabricated stream in the live path: the mock factory leaves both room pages; when there is no real device stream the local tile renders the avatar/off state, never a mock frame.
  - The tile surface composes from the REAL participant count: one participant → that participant owns the stage (no 280px PiP beside a phantom stage); two or more → the existing composition.
  - A pure, testable grid: `apps/web/src/components/call/ParticipantGrid.tsx` (the existing tile family's home, next to `VideoTile.tsx`) rendering one tile per participant via the existing `VideoTile`, with the count-aware layout.
- Out of scope / non-goals:
  - The mock-conformance surface (the loop-debug page and its spec) KEEPS its mocks — that surface is a mock by design.
  - The mock CHAT seeds (`SEED_MESSAGES` at `conference:159`) and the seeded chat participants — a separate mock-conformance debt; the reported defect is about video frames. Named follow-up.
  - The REAL peer map (who is in the room): the server's participant/track events are [TKT-207g](TKT-207g-integration-loop-close.md)'s wiring. This ticket's contract is "render the streams you are given; never fabricate" — the peer-map handoff is named, not built here.
  - [TKT-207m](TKT-207m-camera-preview-autoplay.md)'s playback contract (the autoplay / explicit-`play()` surface on the conference lobby preview and the loop-debug tiles) — 207n runs AFTER 207m and must not undo it.
  - The mint plane, the signaling flow, the device pickers, the in-call transport/session lifecycle, anything under `apps/signal/**`.
- Boundary statements:
  - Consumes the `VideoTile` contract UNCHANGED (name / variant / stream / videoOff / muted / speaking / isHost / quality) — 207n does not modify `VideoTile.tsx`.
  - Consumes the two pages' existing `deps` seams, EXTENDED additively (a new optional field; no existing field changes meaning).
  - Consumes the REAL device stream the pages already obtain in the lobby (`session`'s `previewStream`; `conference`'s `pendingLocalStreamRef`) — 207n carries it forward, it does not re-acquire it.
  - The two callscreen specs' CONTENT may change (their mock world moves into the deps injection); their TEST COUNT must NOT (TKT-207j's CLOSED AC2(b) bar is a COUNT bar: `Test Suites: 4 passed, 4 total` / `Tests: +11 passed, 11 total`). TKT-207m's AC4(b)/(b2) are amended in the same cut commit accordingly — the count witness stays binding.

## Implementation details

- **Grid component (pinned):** `apps/web/src/components/call/ParticipantGrid.tsx`.
  - Props: `participants: ParticipantTile[]` where `ParticipantTile = { id: string; name: string; stream: MediaStream | null; isLocal?: boolean; speaking?: boolean; muted?: boolean; isHost?: boolean; quality?: 'good' | 'poor' | null; videoOff?: boolean }`.
  - Renders a container carrying `aria-label="Participants"` AND `data-participant-count={participants.length}` (the machine-checkable count hook the bars and specs use), and exactly one `VideoTile` per participant, in the given order (the local participant may be placed last, as today).
  - Layout: exactly ONE participant → that participant occupies the full stage (no fixed-width PiP, no empty stage beside it); two or more → the existing composition (one full-stage participant + the rest as fixed-width tiles). The count-aware rule is a single documented branch in the component, not per-page CSS.
  - A participant with `stream === null` renders the `VideoTile` avatar fallback — never a `<video>` element (a null-stream participant is NOT a video frame).
- **Real participants (pinned):** each page computes its participant list as: the injected list when one is supplied (the mock surface), ELSE the real one — the local participant (`id: 'local'`, the page's display name, `stream` = the REAL device stream or `null`, `isLocal: true`, `muted`, `videoOff`) plus one entry per REAL remote stream that exists. There is no other source of participants and no other source of streams.
- **No fabrication (pinned):** `makeMediaStream` (and any equivalent) leaves both room pages. The mock factory may live in the mock surface (the loop-debug page keeps its own) or in a mock-only test helper — it must not be reachable from the live pages.
- **The session page (pinned):** capture the lobby's real device stream (it already holds `previewStream`) and carry it into the in-call local participant; the remote participant exists only when a REAL remote stream exists (today: none ⇒ exactly one participant ⇒ one tile on the stage). The hard-coded `remoteName: 'Alice Chen'` fixture leaves the live path (the mock surface supplies the name through deps).
- **The conference page (pinned):** the `PARTICIPANTS` const leaves the live path; the local participant uses the real device stream (`pendingLocalStreamRef.current`), and when there is none the tile renders the avatar/off state — never `?? makeMediaStream()`. Remote tiles exist only for real remote streams.
- **Test seam (pinned):** the new grid spec and the new page-level specs import the production code (`ParticipantGrid`, the two pages) — no test-local re-implementation of the grid or of the participant computation. jsdom limits (2026-10-21, measured): no `MediaStream`, no `navigator.mediaDevices`, no `srcObject` IDL property, and `HTMLMediaElement.play` is not implemented (returns undefined) — so the specs must fabricate a plain-object stream, stub `getUserMedia` and stub `play` to return a RESOLVED PROMISE, and attach by property assignment.

## Plan

1. Grid component + its spec; the count-aware layout.
2. The two pages: injected-or-real participants, no fabrication, the real device stream carried forward; the two callscreen specs inject the mock world they already assert (COUNT preserved).
3. The new page-level specs (live path: one participant ⇒ one tile; injected mock world ⇒ the mock tiles).
4. QA gate (testing + QA agents; the canonical web gates below).
5. Lead close-out (verify ACs ticked, commits landed, QA green; record the verdict + SHAs; flip Status in the same commit).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-21 | **The mock world moves INTO the deps seam; the live path renders only real participants** — not "keep the mocks but hide them", and not "delete the mock surface" | The specs already drive the pages through `deps`; the pages' own mock fixtures are the reason a real session shows a fabricated peer. Making the mock world INJECTED keeps the mock-conformance surface (loop-debug + the callscreen specs) intact while the live path becomes honest — and it is the only shape that leaves the two pinned callscreen specs' ASSERTIONS valid without changing their test count. Deleting the mock surface would break TKT-207h's mock-conformance intent and the closed TKT-207j count bar. | Keep the mocks and let the venue supply the real set later (rejected: the fabricated frame and the phantom participant are what the user sees now) / delete the mock-conformance surface entirely (rejected: it is a deliberate surface, owned by TKT-207h, and the closed TKT-207j bar runs against it) / render the mock tiles only in dev (rejected: a flag-gated fake is still a lie in the dev venue the user is looking at) |
| 2026-10-21 | **A pure `ParticipantGrid` component is introduced, and the count-aware layout lives in it** | The defect has two halves — the wrong DATA (phantom participants) and the wrong COMPOSITION (a two-pane layout for one participant). Fixing only the data would leave the lone participant as a 280px PiP beside an empty stage. A pure component takes the participant list and owns the count→layout rule, so the rule is testable without a browser and both pages share it. | Fix the layout inline in each page's CSS (rejected: two copies of the same rule, and neither is testable against a participant COUNT) / fix the layout in the existing `VideoTile` (rejected: a tile does not know how many tiles there are) / leave the layout alone (rejected: "the layout is broken" is half the reported defect) |
| 2026-10-21 | **The real device stream is carried forward from the lobby; a missing device stream renders the avatar/off state, never a mock frame** | The pages already obtain the real camera in the lobby (`session`'s `previewStream`, `conference`'s `pendingLocalStreamRef`) and then DROP it at join in favour of a fabricated stream. Carrying it forward is the smallest change that makes the local tile truthful. An empty `MediaStream` is not a camera: rendering it as a video element is precisely the "2 video frames" the user reported. | Re-acquire the device stream at join (rejected: a second `getUserMedia` prompt, and the browser may present a different device than the one the user picked) / keep the mock as a visual placeholder (rejected: a placeholder that looks like a live feed is the defect) |

## Acceptance criteria

- [ ] **AC1** — No fabricated stream in the live room pages. Pass bar: `! rg -q 'makeMediaStream' 'apps/web/src/app/session/[roomId]/page.tsx' 'apps/web/src/app/conference/[roomId]/page.tsx'` exits 0 (RED pre-work: the pattern matches — 3 hits in the session page, 3 in the conference page), AND `! rg -q 'new MediaStream\(' 'apps/web/src/app/session/[roomId]/page.tsx' 'apps/web/src/app/conference/[roomId]/page.tsx'` exits 0 (RED pre-work: `new MediaStream()` at `session:320` and `conference:346`).
- [ ] **AC2** — No phantom participant names in the live pages. Pass bar: `! rg -q 'Alice Chen|Sarah Chen|John Davis|Maria Kim|Alex Lee|Priya Patel|Tom Wilson' 'apps/web/src/app/session/[roomId]/page.tsx' 'apps/web/src/app/conference/[roomId]/page.tsx'` exits 0 (RED pre-work: `'Alice Chen'` at `session:120`; the six names at `conference:143-148`).
- [ ] **AC3** — The grid contract: a NEW spec `apps/web/src/components/call/participant-grid.spec.tsx` asserts (i) ONE participant ⇒ exactly one tile and `data-participant-count="1"`; (ii) TWO participants ⇒ two tiles and `data-participant-count="2"`; (iii) a participant with `stream === null` renders NO `<video>` element. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/components/call/participant-grid'` exits 0 and `… 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -cE 'Tests: +3 passed, 3 total'` prints `1` (RED pre-work: the file does not exist ⇒ the run exits 1, "No tests found"). The spec MUST import the production `ParticipantGrid` (no test-local re-implementation). The spec's file name MUST NOT match TKT-207j's pinned pattern (`src/lib/rtc/join-ticket|src/app/session/room.callscreen|src/app/conference/room.callscreen`) — verify.
- [ ] **AC4** — The live pages feed the grid the REAL participants. Two NEW specs: `apps/web/src/app/session/room-real-participants.spec.tsx` and `apps/web/src/app/conference/room-real-participants.spec.tsx`, each rendering its page with a deps object that injects NO participants, and asserting that after the join the tile container carries `data-participant-count="1"` with exactly one tile, and that the local tile's stream is the DEVICE stream (or `null` — never a fabricated one). Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/session/room-real-participants|src/app/conference/room-real-participants'` exits 0 and `… 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -cE 'Tests: +2 passed, 2 total'` prints `1` (RED pre-work: both files absent ⇒ exit 1). Neither file name may match TKT-207j's pinned pattern — verify.
- [ ] **AC5** — Gates and the cross-checks. (a) the scoped eslint over the changed paths exits 0; (b) `npx tsc --noEmit -p apps/web/tsconfig.json 2>&1 | grep -c 'error TS'` prints `3` and `… | grep 'error TS' | grep -v 'booking\.spec\.tsx' | wc -l` prints `0` — both NO-REGRESSION GUARDs, discriminating (3 vs 0), and the `3` is the FOREIGN `booking.spec.tsx` matcher defect (re-measure; the tree carries a foreign uncommitted `apps/web/package.json` change that can move it); (c) `bash scripts/ci/rtc-interim-deny.sh` exits 0 — NO-REGRESSION GUARD; (d) **TKT-207j's CLOSED count bar still holds**: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/rtc/join-ticket|src/app/session/room.callscreen|src/app/conference/room.callscreen' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -cE 'Test Suites: +4 passed, 4 total'` prints `1` and the same run's `grep -cE 'Tests: +11 passed, 11 total'` prints `1` — NO-REGRESSION GUARD; (e) **TKT-207m's open bars still hold**: its AC3's scoped run prints `Test Suites: +2 passed, 2 total` = 1 and `Tests: +4 passed, 4 total` = 1 — NO-REGRESSION GUARD.

## AC waivers

## Verification

## Files touched (TKT-207n)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207n-live-room-real-participants.md | cut 2026-10-21 (this file) | TBD |
| apps/web/src/components/call/ParticipantGrid.tsx | new — the pure, count-aware tile grid | TBD (filled at close) |
| apps/web/src/components/call/participant-grid.spec.tsx | new — the grid contract spec | TBD (filled at close) |
| apps/web/src/app/session/[roomId]/page.tsx | the mock world leaves the live path; the real device stream is carried forward | TBD (filled at close) |
| apps/web/src/app/conference/[roomId]/page.tsx | the mock world leaves the live path; the seeded participants go | TBD (filled at close) |
| apps/web/src/app/session/room.callscreen.spec.tsx | the mock world moves into the deps injection (TEST COUNT UNCHANGED) | TBD (filled at close) |
| apps/web/src/app/conference/room.callscreen.spec.tsx | the mock world moves into the deps injection (TEST COUNT UNCHANGED) | TBD (filled at close) |
| apps/web/src/app/session/room-real-participants.spec.tsx | new — the live path renders the real participant set | TBD (filled at close) |
| apps/web/src/app/conference/room-real-participants.spec.tsx | new — the live path renders the real participant set | TBD (filled at close) |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **The two callscreen specs' CONTENT may change; their TEST COUNT must not.** TKT-207j is CLOSED and its AC2(b) bar is a COUNT bar (`Test Suites: 4 passed, 4 total` / `Tests: +11 passed, 11 total`) — moving the mock world into the deps injection keeps their assertions valid without adding or removing a test. TKT-207m's AC4(b) (a pinned-base diff over those two files) is AMENDED by the cut commit in the same change set, with the count witness (AC4(b2)) left binding; the amendment is recorded in TKT-207m's decision log.
- **TKT-207m owns the conference page in this round.** 207m's slice touches `apps/web/src/app/conference/[roomId]/page.tsx` (the lobby preview's autoplay/playback contract). 207n runs AFTER 207m closes and must not undo it — 207n's AC5(e) is the cross-check that 207m's bars still print their pinned values.
- **The REAL peer map is not built here.** With no real remote stream, the pages will show exactly ONE participant (the local one) — that is the correct live behaviour today, but a real 2-1 session needs the server's participant/track events, which are [TKT-207g](TKT-207g-integration-loop-close.md)'s wiring. Named handoff, not a gap in this slice.
- **The mock CHAT seeds and the seeded chat participants stay** (`conference:159 SEED_MESSAGES`) — a separate mock-conformance debt; the reported defect is about video frames. Named follow-up.
- **jsdom cannot paint frames and cannot tell an empty `MediaStream` from a live one** — so the bars prove the DATA and the COMPOSITION (participant count, no fabrication, no `<video>` for a null stream), not pixels. The pixel proof remains a residual (TKT-207m's Risks records the e2e fake-device follow-up); the same harness can assert the tile COUNT in a real browser later.
- **A participant with a null stream must render the avatar fallback** — `VideoTile` already does this (`showVideo = !videoOff && stream !== null`); 207n must not defeat it by passing a non-null placeholder.
