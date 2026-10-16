<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Call-screen UI surface (owner placeholder, deferred past MVP loop)

- **Type:** feature
- **Priority:** P10
- **Tags:** frontend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Created:** 2026-10-14
- **Linked sessions:** `docs/sessions/2026-10-14.md`

## Goal

Own the human call-screen UI surface for live sessions — join controls, remote video rendering, device pickers, error states — driven on the [TKT-207e](TKT-207e-web-client.md) `lib/rtc` stack. This ticket is an owner placeholder: it records WHO owns the surface and WHEN it opens, so the gap [TKT-207e](TKT-207e-web-client.md) leaves (transport + crypto with no caller UI) cannot fall through the cracks. No scope is designed here.

## Background / context

[TKT-207e](TKT-207e-web-client.md) builds `apps/web/src/lib/rtc/` (signaling client, Device/Transport lifecycle, Insertable Streams, ephemeral keys) with zero UI: no page, component, button, video tile, or user flow in Goal, Scope, or ACs. A repo-wide grep for `call-screen|video tile|mute control|device picker|in-call UI` over the TKT-207* and TKT-155* tickets returns zero hits — no ticket, phase, or handoff names the human surface. Parent Phase F (`TKT-207:54,170`) is lib-only to the crate level, and [TKT-207g](TKT-207g-integration-loop-close.md) closes the loop with a harness driver, not a human one. Per the user decision of 2026-10-14, the surface defers past the MVP loop with its owner recorded here rather than assumed.

Mock designs are the visual/UX source of truth (user decision 2026-10-14: follow the mocks, invent only otherwise): `docs/design/session/room.html` (+ `room-mobile.html`, `room-share.html`, `index.html`) covers the 1-1 surface — local/remote video tiles, mute, camera, chat, record, transcript, screen share, annotate/whiteboard tools, end call, settings — and `docs/design/conference/room.html` (+ `room-mobile.html`, `room-speaker.html`, `index.html`) covers the multiparty surface — gallery, speaker view, reactions, leave. Rule for the scope pass: implement what the mocks show, verbatim where feasible; invent ONLY where the mocks are silent — error/reconnect states, device pickers, permission-denied flows, and connection-quality treatment have zero mock coverage (verified by grep 2026-10-14) and are designed fresh with ui-ux-design instead of inferred.

## Scope

- In scope (when opened):
  - Call-screen UI driven on the TKT-207e stack: join/leave controls, local/remote video rendering, device selection, error and reconnect states, UX copy.
  - Mock conformance: the `docs/design/session/` + `docs/design/conference/` room mocks above are the source of truth — build what they show; the invent-only zone (error/reconnect states, device pickers, permission flows, connection quality) is designed fresh with ui-ux-design and must not contradict mocked controls.
- Out of scope / non-goals:
  - RTC transport + crypto (TKT-207e).
  - Signaling server, SFU, TURN (TKT-207b/c/f).
  - Loop close (TKT-207g).
  - Scope design itself — a design pass with ui-ux-design precedes any build slice (no AC here authorizes implementation).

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

## Acceptance criteria

- [ ] AC1: Ownership + trigger recorded — pass bar: `test -f docs/tickets/TKT-207h-call-screen-ui.md && grep -q "frontend-lead" docs/tickets/TKT-207h-call-screen-ui.md` → exit 0
- [ ] AC2: Parent handoff line present — pass bar: `grep -q "TKT-207h-call-screen-ui" docs/tickets/TKT-207-live-session-connect.md` → exit 0
- [ ] AC3: Mock designs adopted as source — pass bar: `grep -q "docs/design/session/room.html" docs/tickets/TKT-207h-call-screen-ui.md && grep -q "docs/design/conference/room.html" docs/tickets/TKT-207h-call-screen-ui.md` → exit 0

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
test -f docs/tickets/TKT-207h-call-screen-ui.md → exit 0 expected
grep -q "TKT-207h-call-screen-ui" docs/tickets/TKT-207-live-session-connect.md → exit 0 (re-run 2026-10-16, fail-closed: matches parent line 171 only; loose form matched lines 171+198)
node scripts/gate-doc-integrity.mjs --quiet → exit 0 expected at close
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- Scope undesigned: screens, states, copy, a11y bar all TBD with ui-ux-design at open time — owner product.
- Trigger depends on TKT-207g loop close + UX readiness; no dates asserted.
- Parent row 186's hypothetical 207h (Temporal loop proof) is unrelated scope that never fired; the number collision is documented in the Decision log, not resolved by renumbering (next family letter wins).

## Files touched (TKT-207h)

- `docs/tickets/TKT-207h-call-screen-ui.md` — ticket cut (draft, owner placeholder, P10 parked)
