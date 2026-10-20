<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-288 — Camera preview never renders: MediaStream attached without autoplay (conference lobby + loop-debug)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend
- **Status:** draft (pre-flight review pending)
- **Responsible agent:** frontend-dev (web RTC surfaces; parent TKT-207)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-10-21); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md) (the call-screen surface; this is a focused defect slice inside that space — it does NOT change the parent's sequencing or any sibling's status)

## Goal

The browser camera preview and the loop-debug video tiles RENDER the live MediaStream: the element is configured to autoplay and playback is started explicitly when the stream is attached, so a granted camera shows a picture instead of a blank element.

## Background / context

**The reported defect (user, 2026-10-21):** the camera is connected and access is allowed, but there is no preview and nothing renders in the UI.

**Diagnosis (executed evidence, 2026-10-21 — every anchor re-grepped at cut time):**

| Fact | Evidence |
| --- | --- |
| The conference lobby preview element has `muted` + `playsInline` and **NO `autoPlay`** | `apps/web/src/app/conference/[roomId]/page.tsx:1068-1073` — `<video ref={previewVideoRef} className={styles.preview} aria-label="Camera preview" muted playsInline />` |
| The preview's stream is attached by assigning `srcObject` only | `…/conference/[roomId]/page.tsx:571-577` — after `getUserMedia` resolves: `previewVideoRef.current.srcObject = stream` |
| The loop-debug local + remote elements have **NO `autoPlay`** either | `apps/web/src/app/loop-debug/page.tsx:510-521` (local: `muted playsInline`; remote: `playsInline` only) |
| loop-debug attaches by assigning `srcObject` only | `apps/web/src/app/loop-debug/page.tsx:198-205` — `setVideoSrcObject(el, stream)` sets `el.srcObject` and nothing else |
| **No surface in the app calls `play()`** | `rg -n "autoPlay\|autoplay\|\.play\(\)" apps/web/src --glob '!*.spec.*'` → exactly ONE hit: `apps/web/src/components/call/VideoTile.tsx:72` |
| The in-call tiles are NOT affected — they already autoplay | `apps/web/src/components/call/VideoTile.tsx:66-73` — `<video … muted={variant === 'local' ? true : undefined} playsInline autoPlay />` — this is the repo's own WORKING pattern to copy |
| The camera itself is fine: permission + `getUserMedia` succeed | `…/conference/[roomId]/page.tsx:549-570` — `setPermission('granted')` on success, `setPermission('denied')` on throw; the reported symptom is "granted but blank", i.e. the TRACK is live but no frames are painted |

**Mechanism (the HTML media element contract):** assigning `srcObject` does not START playback. A `<video>` element begins painting a MediaStream only when its `autoplay` flag is set OR `play()` is invoked. With `srcObject` assigned and neither condition met, the element stays at the empty/black state — the camera light is on and the permission is granted, but the UI shows nothing. This is exactly the reported symptom, and it is the same class of failure the in-call tiles avoid by carrying `autoPlay`.

**Why this was not caught earlier:** the call-screen surface's in-call tiles (`VideoTile`) autoplay correctly, and the loop-debug tile assertions are structural (`srcObject` set / cleared — `LOOPDEBUG_JOIN_WIRED` / `LOOPDEBUG_LEAVE_CLEARS_TILES`), never visual. A jsdom test cannot paint frames, so nothing in the suite could see the missing playback start.

## Scope

- In scope:
  - `apps/web/src/app/conference/[roomId]/page.tsx`: the lobby preview element gets the autoplay configuration, and the attachment site starts playback explicitly.
  - `apps/web/src/app/loop-debug/page.tsx`: the local + remote video elements get the autoplay configuration, and `setVideoSrcObject` starts playback explicitly.
  - A NEW hermetic spec file that pins the ATTACHMENT CONTRACT on both surfaces (autoplay configured + `play()` invoked + `srcObject` assigned) — a new file, never an edit to the two callscreen specs (see Risks).
- Out of scope / non-goals:
  - The in-call tiles (`apps/web/src/components/call/VideoTile.tsx`) — already correct; this ticket must not change them.
  - The device pickers, the join/signaling flow, the mint plane, anything under `apps/signal/**`.
  - A REAL-BROWSER pixel proof — see Risks (the e2e project has no camera/permission harness today; the live proof belongs to [TKT-207g](TKT-207g-integration-loop-close.md)'s venue loop).
  - Any change to the media CONSTRAINTS (`{ audio: true, video: true }`) or to the permission-probe flow (`I2/I3` in [TKT-207h](TKT-207h-call-screen-ui.md)).
- Boundary statements:
  - Consumes the browser media-element contract only. This ticket owns HOW a stream is attached and started; it does not own WHAT is captured, nor the SFU/publish path.
  - `apps/web/src/app/conference/room.callscreen.spec.tsx` and `apps/web/src/app/session/room.callscreen.spec.tsx` are consumed-by, never edited-by: [TKT-207j](TKT-207j-web-join-ticket-wiring.md) (CLOSED) pins their suite/test counts in its AC2(b) bar (`Test Suites: 4 passed, 4 total` / `Tests: +11 passed, 11 total`) — an edit there would invalidate a closed ticket's close bar. This ticket's tests live in NEW files.
  - The loop-debug page is owned by [TKT-207h](TKT-207h-call-screen-ui.md) (`in-progress`, owner frontend-lead). This ticket touches two JSX attributes + one helper there; it does not change that page's behaviour contract, its status readout, or its markers.

## Implementation details

- **Autoplay configuration (pinned):** add the `autoPlay` attribute to the three elements that carry a MediaStream and do not already have it: the conference lobby preview (`conference/[roomId]/page.tsx:1068-1073`), the loop-debug local element (`:510-516`), the loop-debug remote element (`:517-521`). The `muted` / `playsInline` companions stay as they are (muted+playsInline are what make an autoplaying MediaStream admissible under the browser autoplay policy). Do NOT add `autoPlay` to any element that does not carry a stream.
- **Explicit playback start (pinned):** at each existing `srcObject` assignment site, start playback in the same statement sequence: assign `srcObject`, then invoke `play()` and swallow a rejection (a rejected `play()` must not surface as an unhandled rejection — a rejected promise from autoplay policy is not a defect). The conference site is `conference/[roomId]/page.tsx:571-577`; the loop-debug site is the `setVideoSrcObject` helper (`:198-205`), which is the single attach point for both loop-debug elements — the helper is where the call belongs, so BOTH loop-debug elements are fixed by one change.
- **No new module (pinned):** the fix is per-surface — one JSX attribute plus one call at the existing attach site. Do NOT introduce a shared `attachStream()` helper module: it would add a new file whose home becomes an unpinned contract decision for a three-line fix.
- **No behavioural change elsewhere (pinned):** the permission probe's success/failure branches, the `permission` state values, the device pickers, the in-call `VideoTile`, and the loop-debug markers (`LOOPDEBUG_JOIN_WIRED`, `LOOPDEBUG_LEAVE_CLEARS_TILES`) are untouched. The preview must still clear on leave/teardown exactly as it does today.
- **Test seam (pinned):** jsdom does not implement `HTMLMediaElement.play` (it logs "Not implemented" and returns undefined) and cannot paint frames — so the hermetic bar proves the ATTACHMENT CONTRACT, not pixels: stub `play` (e.g. `jest.spyOn(HTMLMediaElement.prototype, 'play')`) and assert it is CALLED, assert the element's `autoplay` IDL property is `true`, and assert `srcObject` is the attached stream. A spec that asserts only "srcObject is set" is NOT sufficient — it is green today against the broken code.

## Plan

1. Conference lobby preview: autoplay attribute + explicit `play()` at the attach site; new spec file pinning the contract.
2. Loop-debug: autoplay attributes on both elements + `play()` inside `setVideoSrcObject`; new spec file pinning the contract.
3. Gates (Plan step 4) + lead close-out with SHAs (Plan step 5).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-21 | **Cut as a focused bugfix slice inside TKT-207's call-screen space, with the diagnosis recorded as executed evidence rather than a described symptom** | The user reported a live symptom ("camera connected and allowed, no preview, nothing renders"). The mechanism was identifiable from the tree in one pass: three MediaStream elements lack the autoplay configuration, and no surface calls `play()`. A ticket that names the three sites, the browser contract, and the repo's own working pattern (`VideoTile.tsx:66-73`) needs no further design work from the implementer. | Fold into TKT-207h (rejected: 207h is `in-progress` with an undesigned full-surface scope and its own ACs; a separate focused slice keeps the defect's close bar small and its evidence legible) / treat as a `go vet`-class lint fix (rejected: this is a browser-behaviour defect, invisible to static analysis — it needs a behavioural test) |
| 2026-10-21 | **Fix = autoplay attribute + an explicit `play()` with a swallowed rejection** | The autoplay attribute is the repo's proven pattern (`VideoTile.tsx:72`) and is what the browser's autoplay policy is evaluated against; the explicit `play()` covers the browsers that do not begin painting on `srcObject` assignment alone, and it is the only thing a jsdom test can observe (so the fix is testable hermetically). | Autoplay attribute only (rejected: leaves the jsdom-observable seam empty — the suite could not distinguish fixed from broken, which is the shape of defect this repo's pre-flight bans) / `play()` only, no attribute (rejected: Safari/iOS evaluate the autoplay policy against the element's autoplay flag + `playsInline`; the attribute is the portable half) / a shared `attachStream()` helper (rejected: a new module's home and API become unpinned contract decisions for a three-line fix) |
| 2026-10-21 | **The hermetic bar proves the ATTACHMENT CONTRACT, and the pixel proof is a named residual, not a claim** | jsdom cannot paint frames, and `apps/web-e2e` has no camera/permission harness (no `permissions` / fake-device configuration) — so a real-browser assertion is not available at this scope. The ticket therefore claims exactly what it can prove (autoplay configured, `play()` invoked, `srcObject` assigned) and records the visual proof as a follow-up for the venue loop (TKT-207g). | Claim the UI now renders (rejected: unverifiable at this scope — a green bar that claims more than it proves is the vacuous-green shape) / cut a Playwright fake-device spec now (rejected as unmeetable: the e2e project has no camera harness, and building one is a separate slice with its own permission/naming decisions) |

## Acceptance criteria

- **AC1** — Conference lobby preview: the preview element is configured to autoplay and its attachment starts playback. Pass bar: `rg -n 'autoPlay' 'apps/web/src/app/conference/[roomId]/page.tsx'` exits 0, AND the new spec `apps/web/src/app/conference/preview.spec.tsx` passes. The spec must assert all THREE of: the element's `autoplay` IDL property is `true`; `play()` was CALLED (stubbed); `srcObject` is the attached stream. A spec that asserts only `srcObject` is NOT sufficient.
- **AC2** — Loop-debug tiles: both elements are configured to autoplay and the shared attach helper starts playback. Pass bar: `rg -n 'autoPlay' apps/web/src/app/loop-debug/page.tsx` exits 0 AND the new spec `apps/web/src/app/loop-debug/video-autoplay.spec.tsx` passes with the same three assertions (autoplay configured, `play()` called, `srcObject` assigned) for the local element.
- **AC3** — The bars are RED pre-work and the new specs exist in NEW files. Pass bar: `test -f apps/web/src/app/conference/preview.spec.tsx && test -f apps/web/src/app/loop-debug/video-autoplay.spec.tsx` exits 0 (RED at HEAD: both files absent) AND `rg -c 'autoPlay' 'apps/web/src/app/conference/[roomId]/page.tsx' apps/web/src/app/loop-debug/page.tsx` prints `0` for BOTH files (RED at HEAD: no autoplay on any of the three elements) — i.e. the surface is provably unfixed before the change.
- **AC4** — No collateral change: the in-call tile keeps its working autoplay configuration, and the two callscreen specs (pinned by the CLOSED TKT-207j) are byte-untouched. Pass bar: `rg -n 'autoPlay' apps/web/src/components/call/VideoTile.tsx` exits 0 AND `git diff --quiet -- apps/web/src/app/conference/room.callscreen.spec.tsx apps/web/src/app/session/room.callscreen.spec.tsx` exits 0.
- **AC5** — Gates: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/conference/preview|src/app/loop-debug/video-autoplay'` exits 0 with `Tests: +N passed, N total` (N = the number of tests the two new specs contain) and zero skipped; `npx tsc --noEmit -p apps/web/tsconfig.json 2>&1 | grep -c 'error TS'` prints `3` (the FOREIGN `booking.spec.tsx` matcher defect) and the same output piped through `grep 'error TS' | grep -v 'booking\.spec\.tsx' | wc -l` prints `0`; `cd apps/web && npx eslint <the changed paths> --max-warnings=0` exits 0; `bash scripts/ci/rtc-interim-deny.sh` exits 0 (no-regression guard).

## AC waivers

## Verification

## Files touched (TKT-288)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-288-camera-preview-autoplay.md | cut 2026-10-21 (this file) | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **The pixel proof is a residual, not a claim.** The hermetic bars prove the attachment contract; that the browser PAINTS the stream is only provable with a real camera. `apps/web-e2e` has no camera/permission harness today (no `permissions` / fake-device configuration), and the live proof belongs to [TKT-207g](TKT-207g-integration-loop-close.md)'s venue loop. A Playwright fake-device spec (`--use-fake-device-for-media-stream` + camera permission) is the named upgrade for this proof — a separate slice with its own naming/permission decisions.
- **The two callscreen specs are load-bearing for a CLOSED ticket.** [TKT-207j](TKT-207j-web-join-ticket-wiring.md) (closed 2026-10-21) pins `Test Suites: 4 passed, 4 total` / `Tests: +11 passed, 11 total` in its AC2(b) bar, and those counts include the two callscreen specs — so this ticket's tests go in NEW files, and any edit to those specs would invalidate a closed ticket's close bar.
- **TKT-207h owns the loop-debug page** (`in-progress`, owner frontend-lead). This ticket's two attribute additions + one helper change must not collide with that lane's in-flight edits — check `git status` for the file before editing; if it is dirty with another lane's work, stage only this ticket's hunks (`git add -p`) or escalate.
- **jsdom's `play()` is not implemented** — the specs MUST stub it (a spy on `HTMLMediaElement.prototype.play`) or they will log "Not implemented" noise and assert nothing.
- **A rejected `play()` promise must be swallowed** — an unhandled rejection in the browser console is a defect, and the autoplay policy can reject a `play()` on a not-yet-visible element.
- **The `muted` companion matters:** the conference preview and the loop-debug LOCAL element are muted (autoplay-admissible); the loop-debug REMOTE element is not muted and is not part of an autoplay-policy-exempt path in every browser — its `play()` may be rejected until a user gesture, which the Join click provides. The ticket claims the ATTACHMENT contract for all three; whether the remote tile paints before the first gesture is browser-dependent and is not claimed here.
