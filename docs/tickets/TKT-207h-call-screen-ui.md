<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Call-screen UI surface (owner placeholder, deferred past MVP loop)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** in-progress
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter), frontend-lead (amender 2026-10-16: pass-1 AC2 fix + debug-slice amendment + promotion; closer 2026-10-16: loop-debug slice close-out; reopener 2026-10-16: full-surface build reopen)
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Created:** 2026-10-14
- **Linked sessions:** `docs/sessions/2026-10-14.md`

## Goal

Own the human call-screen UI surface for live sessions — join controls, remote video rendering, device pickers, error states — driven on the [TKT-207e](TKT-207e-web-client.md) `lib/rtc` stack. This ticket is an owner placeholder: it records WHO owns the surface and WHEN it opens, so the gap [TKT-207e](TKT-207e-web-client.md) leaves (transport + crypto with no caller UI) cannot fall through the cracks. Authorized build slice (user override 2026-10-16): the loop-debug page per `## Implementation details` (AC4–AC6) — the only authorized build; the FULL mock-conformant call screen stays deferred under the original trigger (post-TKT-207g + ui-ux-design scope pass) with its scope still undesigned.

## Background / context

[TKT-207e](TKT-207e-web-client.md) builds `apps/web/src/lib/rtc/` (signaling client, Device/Transport lifecycle, Insertable Streams, ephemeral keys) with zero UI: no page, component, button, video tile, or user flow in Goal, Scope, or ACs. A repo-wide grep for `call-screen|video tile|mute control|device picker|in-call UI` over the TKT-207* and TKT-155* tickets returns zero hits — no ticket, phase, or handoff names the human surface. Parent Phase F (`TKT-207:54,170`) is lib-only to the crate level, and [TKT-207g](TKT-207g-integration-loop-close.md) closes the loop with a harness driver, not a human one. Per the user decision of 2026-10-14, the surface defers past the MVP loop with its owner recorded here rather than assumed.

Mock designs are the visual/UX source of truth (user decision 2026-10-14: follow the mocks, invent only otherwise): `docs/design/session/room.html` (+ `room-mobile.html`, `room-share.html`, `index.html`) covers the 1-1 surface — local/remote video tiles, mute, camera, chat, record, transcript, screen share, annotate/whiteboard tools, end call, settings — and `docs/design/conference/room.html` (+ `room-mobile.html`, `room-speaker.html`, `index.html`) covers the multiparty surface — gallery, speaker view, reactions, leave. Rule for the scope pass: implement what the mocks show, verbatim where feasible; invent ONLY where the mocks are silent — error/reconnect states, device pickers, permission-denied flows, and connection-quality treatment have zero mock coverage (verified by grep 2026-10-14) and are designed fresh with ui-ux-design instead of inferred.

## Prerequisites (binding: live infra is involved ONLY for the manual proof, which is NOT a box)

Manual proof of the loop-debug slice on a live venue is explicitly NOT an acceptance box: the user runs it when the venue lands, and the evidence is pasted later as a follow-up note — never a close gate. All build bars (AC4–AC6) are venue-free. If the venue is unreachable, record the exact missing path/port/credential and STOP — never improvise access, never point the page at a shared venue, never mark the note as a pass.

- **Venue (WHAT):** the repo's dev cluster with resolvable `signal.dev.csprng.example` DNS, a reachable single-replica signal pod + Ingress, and signal + coturn pods in the `csprng` namespace (per the [TKT-207g](TKT-207g-integration-loop-close.md) 2026-10-16 live-run HOLD: DNS unresolvable, no signal/coturn pods, no `/etc/hosts` entry). **HOW:** `bash infrastructure/scripts/setup-local.sh` then `tilt up`; probe `curl -k https://signal.dev.csprng.example/healthz` and `/readyz` — only on the user's explicit instruction to run services (`docs/house-rules.md` hard rule 5). **WHO:** devops-deploy (manifests in TKT-207f) + user sudo/Tilt handoff.
- **Join tickets (WHAT):** Core-issued single-use `(tenant, room, peer)`-bound JWTs for the manual join (the automated loop needs six; the manual proof needs two for one room). **HOW:** no Core issuance path exists in-tree (207g HOLD: no mint endpoint, no script, all `RTC_*` unset) — issuance is Core's work, not this ticket's; the page consumes tickets as pasted input. **WHO:** Core / unnamed issuance owner.
- **TURN (WHAT):** listening coturn with URLs for `RTC_TURN_URLS` (207g HOLD: `turnserver` proc present but zero 3478/5349 listeners, no readable config). **HOW:** venue coturn Service from TKT-207f. **WHO:** venue owner (devops-deploy).
- **Browser (WHAT):** chromium on the manual-proof runner. **HOW:** `npx playwright install chromium` (207g HOLD: `~/.cache/ms-playwright/` absent). **WHO:** user/runner.
- **nx-native crash (WHAT):** all `@csprng/web-e2e:e2e` runs abort env-wide (`TypeError` at `nx/dist/src/native/index.js:212`, reproduced on the pre-existing `example` spec — supervisor 2026-10-16 section). **WHO:** env/repo-infra lane — NOT this ticket's scope.
- **STOP LINE:** if any of the above is unreachable, record the AC as not-run with the exact missing path/port/credential and stop. The manual-proof note stays open until the user pastes evidence; it never blocks the build close.

## Scope

- In scope (when opened):
  - Call-screen UI driven on the TKT-207e stack: join/leave controls, local/remote video rendering, device selection, error and reconnect states, UX copy.
  - Mock conformance: the `docs/design/session/` + `docs/design/conference/` room mocks above are the source of truth — build what they show; the invent-only zone (error/reconnect states, device pickers, permission flows, connection quality) is designed fresh with ui-ux-design and must not contradict mocked controls.
- Out of scope / non-goals:
  - RTC transport + crypto (TKT-207e).
  - Signaling server, SFU, TURN (TKT-207b/c/f).
  - Loop close (TKT-207g).
   - Scope design itself — a design pass with ui-ux-design precedes any FULL-surface build slice (no AC here authorizes the mock-conformant surface; the loop-debug slice below is the only authorized build).

## Implementation details

_The details this ticket COMMITS TO for the loop-debug slice (user directive 2026-10-15 — written so the implementer never invents a contract decision; QA grades this section B− floor). The FULL mock-conformant call screen stays undesigned and is NOT detailed here._

- **Route + component boundary:** `apps/web/src/app/loop-debug/page.tsx` (App Router, cf. `apps/web/src/app/auth/login/page.tsx:1` — the page carries `'use client'` at the interaction boundary because every control below is interactive; no `layout.tsx`/`loading.tsx`/`error.tsx` beyond the default). Co-located spec: `apps/web/src/app/loop-debug/page.spec.tsx` (jest pattern `loop-debug`).
- **Controls (exact accessible names the spec asserts):** a signaling-URL input (`aria-label "Signaling URL"`), a ticket-paste input (`aria-label "Join ticket"`, ticket in `auth` — never in the URL), a Join button (`aria-label "Join"`), a Leave button (`aria-label "Leave"`), a local `<video>` tile (`aria-label "Local video"`, muted + playsInline) and a remote `<video>` tile (`aria-label "Remote video"`).
- **Status readout (exact label strings the spec asserts):** three labeled lines with the exact prefixes `router_id:`, `connection_state:`, `rtp_counters:` — populated from the live join (router id returned at join, transport connection state, inbound/outbound RTP counters) and cleared on leave.
- **Join flow (driven ONLY on the TKT-207e `lib/rtc` stack):** Join click reads the pasted URL + ticket as arguments → opens the signaling socket with the ticket in `auth` → loads `RtcDevice` against the router RTP capabilities supplied by the server → runs the `RtcTransport` send/recv lifecycle → opens one `EphemeralSession` (fresh `random32` key, zeroized on leave/dispose) with `protectFrame`/`unprotectFrame` on the media → attaches the local stream to the local tile and the remote stream to the remote tile → fills the three status labels → prints `LOOPDEBUG_JOIN_WIRED` (assert-then-print, never vacuous).
- **Leave flow:** Leave click closes both transports, disposes the session (key zeroized), clears both tiles' `srcObject`, clears the status labels → prints `LOOPDEBUG_LEAVE_CLEARS_TILES` (assert-then-print).
- **No hardcoded URL, no env dependency:** the signaling URL and ticket arrive ONLY as pasted input / constructor + call arguments (same stance as TKT-207e); no file under `apps/web/src/app/loop-debug/` performs a `process.env.*` lookup and no production L1 key module (`@csprng/crypto/l1` in any form) is imported, reached, or named.
- **Debug banner (exact string, fixed here):** the page renders a visible banner with the exact text `LOOP DEBUG — not the call screen (TKT-207h owns the full surface)` — the AC4 bar greps the substring `LOOP DEBUG — not the call screen`. The banner is the pointer to 207h as the full-surface owner; the debug surface sets NO UX precedent.
- **Boundary restatement (which half is whose):** TKT-207e owns transport/crypto (Device/Transport/E2EE, ephemeral keys, relay envelope); this ticket owns ONLY the debug page + spec above and consumes two opaque inputs across the boundary (signaling URL, join ticket). Server-side signaling/SFU/TURN stay TKT-207b/c/f — no server code, no proto, no gateway, no manifest change here. The `docs/design/session/` + `docs/design/conference/` mocks are NOT conformed to by this slice — invent nothing from them: no file under `apps/web/src/app/loop-debug/` imports or references `docs/design`.
- **Explicit non-goals:** no device pickers, no gallery/speaker views, no chat/record/transcript/share/annotate, no reactions, no visual polish, no mock-conformance claim anywhere in the slice.

## Plan

1. Scope design (owner: frontend-lead with ui-ux-design): screens, states, copy, accessibility bar.
2. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`npx nx run @csprng/web:test`), static analysis (`npx nx run @csprng/web:lint`); record results in `## Audit`.
3. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-14 | Cut TKT-207h as the owner placeholder for the call-screen UI surface (deferred, P10 parked) | TKT-207e is lib-only with no UI anywhere in Goal/Scope/ACs and no other ticket, phase, or handoff names the human surface (zero-hit grep over TKT-207* + TKT-155*); an ownerless deferral is how surfaces fall through cracks. Parked (not open) because scope is undesigned and the MVP loop closes on a harness; trigger is post-207g with a ui-ux-design pass first. Numbered 207h as the next family letter; parent row 186's hypothetical 207h (Temporal-originated loop proof, backend-dev) never fired and is an unrelated scope — this ticket does not claim it. | Silent deferral with no owner (rejected: untraceable gap, rediscovered as a launch blocker); folding UI scope into TKT-207e (rejected: 207e is promoted open on lib-only bars; widening it now re-opens settled pre-flight); scoping out of MVP by user ruling without a ticket (rejected: leaves no trigger to revisit). |
| 2026-10-14 | Mock designs adopted as source; invent only where silent (user decision) | `docs/design/session/room*.html` covers the 1-1 surface and `docs/design/conference/room*.html` the multiparty surface (tiles, controls, chat, record, transcript, share, annotate, gallery, speaker, reactions) — implementing from them removes a design cycle and keeps the surface consistent with already-reviewed UX. Grep-verified 2026-10-14 that error/reconnect states, device pickers, permission flows, and connection quality have zero mock coverage, so those are the bounded invent zone with ui-ux-design — inventing mocked controls instead would fork the UX. | Design-from-scratch at open time (rejected: discards reviewed mocks, slower, inconsistent); mocks-as-inspiration-only with no conformance rule (rejected: unenforceable, drifts on first implementation). |
| 2026-10-16 | Consume pre-flight pass 1 and tighten AC2, STAY-DRAFT | BARS lane returned HOLD with one fix: AC2's loose grep also matched the stale parent row-198 hypothetical alongside the real handoff at parent line 171, so the bar was not fail-closed; tightened to the full slug which matches only line 171 (verified: loose matches lines 171+198, tight matches 171 only, tightened re-run exit 0). SCOPE lane returned STAY-DRAFT with no parked-state fixes: parent linkage correct (handoff L169-171 only, no map row or AC), mocks 8/8 present, collision documented both sides. Self-referential AC1/AC3 bars accepted while parked per the lanes, on the condition they must not survive to open. Disposition stays draft: re-entry trigger unfired (TKT-207g open and venue-blocked per the 2026-10-16 live-run HOLD, plus scope undesigned pending the ui-ux-design pass). Re-entry trigger restated: 207g done plus ui-ux-design scope pass, then re-run pre-flight. | Promoting now (rejected: unfired trigger plus undesigned scope invites premature dispatch); leaving the loose bar (rejected: passes on the stale hypothetical row even if the real handoff is removed). |
| 2026-10-16 | Build the narrowed loop-debug slice INSIDE this ticket on direct user override ("just build it" — no new ticket); Priority P10 → P3; FULL mock-conformant call screen stays deferred under the original trigger | The user overrode the parked deferral with an explicit build order, which is the authority for amending a placeholder into a build ticket. The narrowed debug slice is the right scope now because the automated loop (TKT-207g) is venue-blocked per the 2026-10-16 live-run HOLD (DNS/signal+coturn absent, no issuance path, chromium absent, nx-native crash) and a drivable human surface unblocks manual validation while the venue lands; every build bar is venue-free (stubbed 207e signaling, no live infra) and RED at HEAD (files absent), so fail-closed pre-flight still holds. P3 matches the 207 family band (207e/207g) because this slice unblocks loop validation; the ticket-index mirror (still P10) is owed at promotion, which pass-2 owns. The debug surface sets NO UX precedent and carries NO mock-conformance claim (banner + no-`docs/design` bar), so the FULL surface stays deferred under the original trigger (207g done + ui-ux-design scope pass) with its scope still undesigned. AC1–AC3 stay UNCHANGED as the placeholder record in this amendment — boxes unticked, Status stays draft — because the pass-1 condition (self-referential bars must not survive to open unchanged) can only be discharged by re-cutting or absorbing them at promotion, which pass-2 owns; this amendment adds the checkable build boxes (AC4–AC6) alongside, and promotion re-cuts the set. | New child ticket (rejected: the user forbade it — build inside THIS ticket); full-surface build now (rejected: undesigned scope, contradicts the deferral's purpose); leaving parked (rejected: contradicts the direct user instruction to build). |
| 2026-10-16 | Promote TKT-207h draft → open on pass-2 double HOLD, clearing residuals R1–R7 in this one promotion commit. R1 choice: ABSORB AC1+AC3 into record (AC2 survives as-is). R2: index P10/draft → P3/open. R3: Goal names the authorized loop-debug slice, FULL surface still deferred. R4: parent L171 reworded to P3 debug-slice build. R5: agents lifecycle gains frontend-lead (amender/promoter). R6: manual-proof paste home named as this ticket's Verification, owner implementer-pastes/frontend-lead-verifies. R7: AC4–AC6 RED-at-HEAD re-run recorded in Verification. Status flipped, no boxes ticked. | Self-greps of this file pass by existing so they cannot fail closed (pass-1 must-not-survive-to-open condition); absorption keeps the record where Goal/Scope/Background/Prerequisites already state it, while AC6's docs/design rg preserves AC3's only enforceable slice half and AC2's cross-file grep is already fail-closed (matches parent L171 only). No UX precedent is set: banner + no-docs/design bars carry over unchanged. | Waiver rows in AC waivers (rejected: needs an approver + date this promotion lane does not hold); re-cutting AC1/AC3 into new implementation bars (rejected: would invent scope the still-undesigned FULL surface cannot anchor); leaving parent L171 parked-P10 (rejected: contradicts AC2's handoff, which would point at a line denying the build); leaving the index P10/draft (rejected: the amendment's mirror is owed at promotion, and dispatch reads the index). |
| 2026-10-16 | Close TKT-207h as done on the loop-debug slice; tick all six boxes at close; close under foreign-red doc-integrity with disclosure | All six AC conditions are satisfied and evidenced: AC1/AC3 record absorbed at promotion R1 and verified present in Goal/Scope/Background/Prerequisites; AC2 grep exit 0 re-verified by the closer (parent L171 only); AC4–AC6 implementer GREEN at `b9b06ec9` plus frontend-testing zero-delta GREEN plus frontend-qa ACCEPT A-minus. Ticks on all six follow hard rule 3 and the ticket Plan item 3 (every box ticked at done) — a tick records verification, and the record/handoff text is untouched with no re-cut. The exit-1 gate stops nothing because every REGRESSION is foreign and pre-existing with zero naming 207h (207c/207e/207f foreign-red precedent); holding an evidenced slice for foreign dirt is the stall the precedent exists to prevent. Micro-gaps and the not-run manual proof ride as named follow-ups with owners; the FULL surface stays deferred under the original trigger. | HOLD for a green gate (rejected: the 4 REGRESSIONs are foreign and pre-existing, and the gate cannot go green from this lane); leave AC1–AC3 unticked (rejected: hard rule 3 and Plan item 3 require every box ticked at done — a tick is not a re-cut); build the FULL surface now (rejected: undesigned scope, trigger unfired). |
| 2026-10-16 | Reopen TKT-207h done → in-progress on direct user instruction — FULL mock-conformant call screen to be built INSIDE this ticket; debug slice 6/6 stands as landed history (boxes untouched) | The debug slice closed as designed, but the ticket title promises the call screen and none exists — the user just enforced the title promise, which is the authority for reopening. The full-surface build is authorized now on that direct instruction; the debug slice remains the manual-testing vehicle. SCOPE PASS (ui-ux-design, running in parallel) must land before any full-surface build slice, because the FULL surface scope is still undesigned (ticket Scope line 45) and building ahead of it would repeat the invented-scope failure this ticket exists to prevent. | New ticket (rejected: the user forbade it twice — build inside THIS ticket); leaving closed (rejected: contradicts the title promise the user just enforced). |

## Acceptance criteria

- [x] AC1 (record, no pass bar): Ownership + trigger recorded — see Goal, Scope, and the 2026-10-16 promotion Decision-log row; absorbed at promotion because a self-grep of this file passes by existing and cannot fail closed (pass-1 condition).
- [x] AC2: Parent handoff line present — pass bar: `grep -q "TKT-207h-call-screen-ui" docs/tickets/TKT-207-live-session-connect.md` → exit 0
- [x] AC3 (record, no pass bar): Mock designs adopted as source for the FULL surface — see Background; absorbed at promotion (self-grep cannot fail closed); the only enforceable slice half — no mock-conformance claim inside `apps/web/src/app/loop-debug/` — stays barred by AC6's `rg -F 'docs/design' apps/web/src/app/loop-debug/` exits 1.
- [x] AC4: Loop-debug page exists with the debug banner — pass bar: `test -f apps/web/src/app/loop-debug/page.tsx && grep -Fq "LOOP DEBUG — not the call screen" apps/web/src/app/loop-debug/page.tsx` → exit 0 (RED at HEAD: file absent; venue-free)
- [x] AC5: Loop-debug specs green on stubbed 207e signaling, no venue — pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='loop-debug'` exits 0 and its output contains the exact literals `LOOPDEBUG_JOIN_WIRED` (join wires Device/Transport/E2EE, renders both tiles + status labels, asserted in-test) and `LOOPDEBUG_LEAVE_CLEARS_TILES` (leave clears both tiles + status, asserted in-test) (RED at HEAD: no tests found; venue-free)
- [x] AC6: Loop-debug slice lint-clean with no L1 reach and no mock-conformance claim — pass bar: `npx eslint apps/web/src/app/loop-debug/page.tsx apps/web/src/app/loop-debug/page.spec.tsx` exits 0 and `rg -F '@csprng/crypto/l1' apps/web/src/app/loop-debug/` exits 1 and `rg -F 'docs/design' apps/web/src/app/loop-debug/` exits 1 (RED at HEAD: files absent; venue-free)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1/AC3: record, no pass bar (absorbed at 2026-10-16 promotion; see Decision log).
grep -q "TKT-207h-call-screen-ui" docs/tickets/TKT-207-live-session-connect.md → exit 0 (re-run 2026-10-16 post-promotion, fail-closed: matches parent line 171 only)
AC4 RED at HEAD (2026-10-16): `test -f apps/web/src/app/loop-debug/page.tsx` → exit 1 (file absent; venue-free)
AC5 RED at HEAD (2026-10-16): `test -f apps/web/src/app/loop-debug/page.spec.tsx` → exit 1 (file absent; venue-free, stubbed 207e signaling)
AC6 RED at HEAD (2026-10-16): loop-debug dir absent → both `rg` bars RED (exit 2, no-such-dir); page/spec files absent so the eslint bar has no inputs (RED); venue-free
Manual-proof paste home: `## Verification` of this ticket; owner: implementer pastes, frontend-lead verifies at close; stays open, never a close gate.
AC4 GREEN (2026-10-16, implementer): `test -f apps/web/src/app/loop-debug/page.tsx && grep -Fq "LOOP DEBUG — not the call screen" apps/web/src/app/loop-debug/page.tsx` → exit 0 (banner exact string present; venue-free)
AC5 GREEN (2026-10-16, implementer, venue-free, stubbed 207e signaling): `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='loop-debug'` → exit 0 (1 suite, 4 tests passed); output contains `LOOPDEBUG_JOIN_WIRED` (join wires Device/Transport/E2EE, both tiles + status labels, asserted in-test) and `LOOPDEBUG_LEAVE_CLEARS_TILES` (leave clears both tiles + status, asserted in-test) — printed AND asserted, fail-closed
AC6 GREEN (2026-10-16, implementer): `npx eslint apps/web/src/app/loop-debug/page.tsx apps/web/src/app/loop-debug/page.spec.tsx` → exit 0; `rg -F '@csprng/crypto/l1' apps/web/src/app/loop-debug/` → exit 1; `rg -F 'docs/design' apps/web/src/app/loop-debug/` → exit 1 (venue-free)
AC2 re-verify (2026-10-16, closer, venue-free): `grep -q "TKT-207h-call-screen-ui" docs/tickets/TKT-207-live-session-connect.md` → exit 0 (matches parent line 171 only)
AC4 re-verify (2026-10-16, closer, venue-free): `grep -Fq "LOOP DEBUG — not the call screen" apps/web/src/app/loop-debug/page.tsx` → exit 0 (banner exact string present)
Manual proof (2026-10-16, closer): NOT RUN — venue absent per `## Prerequisites` STOP LINE (no resolvable signal DNS, no signal/coturn pods, no issuance path, chromium absent); stays open as a pasted follow-up note, never a close gate
doc-integrity at close (2026-10-16, closer): `node scripts/gate-doc-integrity.mjs --quiet` → exit 1, REGRESSION=4 all foreign (106g:97, README:173, S1 +0800 @2026-10-16.md:99, S3 2026-10-15:158), zero naming 207h — close under foreign-red precedent with disclosure
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-16 | frontend-lead | Close verdict; impl `b9b06ec9`; close commit resolves via `git log --grep='close TKT-207h as done'` | **AC1–AC6 6/6 met**: AC1/AC3 record absorbed at promotion R1, verified present; AC2 grep exit 0 re-verified (parent L171 only); AC4–AC6 implementer GREEN (4/4) + frontend-testing zero-delta GREEN + frontend-qa ACCEPT A-minus + doc-integrity exit 1 with REGRESSION=4 all foreign, zero naming 207h. Boxes ticked, **Status → done**, index :327 → done, parent Handoff appended. Residuals: 2 fail-visible micro-gaps (QA, non-blocking) + manual live proof NOT RUN (venue absent) as named follow-ups; FULL surface deferred. |

## Risks / open questions

- Scope undesigned: screens, states, copy, a11y bar all TBD with ui-ux-design at open time — owner product.
- Trigger depends on TKT-207g loop close + UX readiness; no dates asserted.
- Parent row 186's hypothetical 207h (Temporal loop proof) is unrelated scope that never fired; the number collision is documented in the Decision log, not resolved by renumbering (next family letter wins).

## Files touched (TKT-207h)

- `docs/tickets/TKT-207h-call-screen-ui.md` — ticket cut (draft, owner placeholder, P10 parked); 2026-10-16 user-override amendment (Priority P10 → P3, `## Implementation details` + AC4–AC6 + `## Prerequisites` added, decision-log row appended; Status stays draft, boxes unticked — pass-2 owns promotion) — landing commit SHA recorded in `docs/sessions/2026-10-16.md` (`TKT-207h override amendment` section)
- `apps/web/src/app/loop-debug/page.tsx` — EXPECTED (not yet created): loop-debug page per `## Implementation details`; implementer owns creation
- `apps/web/src/app/loop-debug/page.spec.tsx` — EXPECTED (not yet created): loop-debug spec per `## Implementation details`; implementer owns creation
