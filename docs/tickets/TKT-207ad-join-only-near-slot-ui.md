<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Join-only near-slot UI on the booking detail page — UX gate from already-fetched slot times

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, booking
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); product (window pin, 2026-11-27; 5m production, dev always-render); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** TKT-207 (parent), TKT-155g (superseded by addition — its enabled entry is the carrier), ADR-052 (acceptance + H2); product must pin the near-slot window (non-ticket gate, stays in Prerequisites)
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Governing ADR:** [ADR-052](../adr/ADR-052-live-session-ownership.md) D6, D7, D8 — **`accepted` 2026-11-27** (user ruling); gates discharged
- **By addition (2026-11-27) — `Depends on` product clause discharged at `1bacf5eb`.** The header's `product must pin the near-slot window (non-ticket gate, stays in Prerequisites)` clause above stays byte-identical as landed cut-time text; `product` recorded the pin in the Decision log at commit `1bacf5eb` (5 minutes, production-only closed interval `[slot_start − 5min, slot_end]` in the `formatUtcSlot` UTC frame). The dependency is recorded, not live; this note ticks no AC box.

## Goal

The booking detail page's live-session affordance reads **Join** (not "Start / Join") and shows that affordance only when the booking's slot is near, using the `slot_start`/`slot_end` values the page already fetches. The visibility rule is a UX gate, not admission control: Core mint, the BFF token hop and Signal room state stay byte-identical, and no new endpoint, field or session-row read is introduced.

## Requirements

- **R1 — Join-only label.** Replace the landed `Start / Join live session` label with `Join live session` on the booking detail page; the navigation to `/session/<server-derived booking id>` stays unchanged. This supersedes [TKT-155g](TKT-155g-booking-detail-page.md)'s label **by addition**; TKT-155g is `done` and is not reopened. Supersedes: TKT-155g's "Start / Join" label, via this ticket's by-addition ruling (R1).
- **R2 — Near-slot visibility from already-fetched times.** Compute visibility from `BookingView.slot_start`/`slot_end` already present on the page; add no endpoint, no field and no backend call. Supersedes: none.
- **R3 — UX gate, not admission.** The rule lives only in the page's rendering; no Core mint predicate, no session-row read, no Signal change, and no change to the BFF join-ticket route. Supersedes: none.
- **R4 — Product-pinned window.** The near-slot window value is pinned by `product` in this ticket's Decision log before implementation; no numeric value is invented by the implementer. Supersedes: none.
- **R5 — No PII/full identifiers in the new label path.** The page continues to mask the consumer id to its first 8 characters and adds no full id to the DOM or logs. Supersedes: none.

## Background / context

ADR-052 D6 verifies that the session page gates only on `joinReady = SIGNAL_URL !== ''` and that TKT-155g's enable has no slot-time check, so a UX-only gate is true of landed code; there is no assigned host, so the affordance is **Join** only. D6 further rules that if a server-side window is ever required it belongs at Core mint time with fail-closed absence handling through D5's amendment — never in the UI, consumer, job, workflow or Signal. D7 records that start/join is Temporal-free and reads no session row; D8 pins the server-derived booking id as the room id.

Landed seams, resolved by symbol:

- `apps/web/src/app/bookings/[bookingId]/page.tsx` → the live-session `Link` (label `Start / Join live session`) and its `formatUtcSlot(detail.view.slot_start)` / `formatUtcSlot(detail.view.slot_end)` rendering. The slot values are already fetched and displayed in UTC; no new fetch is needed.
- `apps/web/src/app/bookings/[bookingId]/page.spec.tsx` → the named cases asserting the participants, the UTC slot, the enabled affordance and the masked consumer id — the specs to extend hermetically.
- `apps/web/src/app/api/rtc/join-ticket/route.ts` → the registered BFF route the link's destination uses through `/session/[roomId]`; it stays byte-identical (ADR-052 D7).
- `apps/signal/src/initializers/initialize_socketio.rs` → the room create-or-get path; ADR-052 D5 keeps mint STANDING-only and D6 forbids any server-side time predicate in the UI or Signal.

[TKT-155g](TKT-155g-booking-detail-page.md) is `done`: it replaced the disabled affordance with an enabled navigation to `/session/<booking id>` and fixed the Gateway read projection that supplies `slot_start`/`slot_end`. This ticket changes **only** the label and the local visibility rule; it does not reopen that ticket or alter its commit history.

## Scope

- In scope:
  - The label change to `Join live session` on the booking detail page and its spec.
  - A local visibility predicate over the already-fetched `slot_start`/`slot_end`, with the product-pinned window recorded in the Decision log.
  - Hermetic Jest cases for the label, near-slot visibility, the no-admission-change boundary and the masked-id rule.
  - The product window decision row and the by-addition supersession of TKT-155g's label.
- Out of scope / non-goals:
  - Any Core mint predicate, session-row read, Signal change, BFF route change or new endpoint — ADR-052 D6/D7.
  - Changing the room id (server-derived booking id) or adding a server-issued id — ADR-052 D8.
  - Participant binding / mint enforcement / ADR-022b amendment — ADR-052 D5 STANDING-only, no amendment owed.
  - Reopening TKT-155g or editing its landed commits — it stays `done`; this supersedes the label by addition.
  - The outbox/consumer/job/workflow chain — [TKT-207aa](TKT-207aa-tenant-session-outbox-carrier.md), [TKT-207ab](TKT-207ab-live-session-trigger-consumer.md), [TKT-207ac](TKT-207ac-booking-session-reconciliation.md).
  - Migration-policy edits — [TKT-207ae](TKT-207ae-migration-policy-carrier-truth.md) (H5).

### Boundary table

| Interface consumed | This ticket's half | Owning ticket's half |
| ------------------ | ------------------ | -------------------- |
| Gateway read body (`slot_start`, `slot_end`, `id`, `provider_id`) | Read the two slot fields locally for the visibility predicate; no new field | TKT-155g owns the read projection; unchanged here |
| `/session/[roomId]` destination + registered BFF join-ticket route | Keep the link target byte-identical; change label/visibility only | TKT-207t/x/y own the mint + BFF; unchanged here |
| TKT-155g label (`Start / Join live session`) | Supersede the label by addition in this ticket; leave TKT-155g `done` | TKT-155g's landed commits stay byte-identical |
| Product near-slot window | Record the pinned value in this ticket's Decision log; implement it locally | `product` owns the number; no implementer invention |

## Implementation details

- **Label** — the affordance's accessible name becomes `Join live session`; no `Start` wording remains on that control. The link target stays `encodeURIComponent(detail.view.id)` → `/session/<booking id>`.
- **Visibility predicate** — a page-local function of `detail.view.slot_start`, `detail.view.slot_end` and a product-pinned window constant (recorded in the Decision log). When the predicate is false, the affordance is not shown; the slot text itself continues to render as today. The window is expressed in the same UTC frame as `formatUtcSlot`; no time-zone guess and no client clock dependency beyond what the page already uses for rendering.
- **No admission semantics** — the predicate is rendering-only: it does not disable or gate a mint call, does not read `tenant.sessions`, and does not appear in Core, Gateway, Signal or the BFF route. A client that bypasses the UI still follows the unchanged STANDING mint path (ADR-052 D5).
- **Product pin first** — implementation does not start until `product` records the window value in this ticket's Decision log; STOP LINE in Prerequisites applies.
- **Masking** — the consumer-id first-8-character mask from TKT-155g stays byte-identical; no new full identifier enters the DOM or logs.
- **Boundary** — consumed-interface splits are in the Scope boundary table; no contract decision is left to the implementer.
- **By addition (2026-11-27) — exported seam pinned; this corrects the earlier `Visibility predicate` bullet's "no client clock dependency" claim.** The page module MUST export `joinWindowVisible(slotStart, slotEnd, nowUtc, isProduction)` — that exact name and four-argument signature — from `apps/web/src/app/bookings/[bookingId]/page.tsx`, as the single seam the hermetic specs drive. `nowUtc` is an **injected** parameter, never a module-internal `Date.now()` read: under `NODE_ENV=test` the spec calls the exported predicate with an explicit `nowUtc` and `isProduction=true`, exercising the production branch directly. Visibility is true only when `nowUtc` lies in the **closed** interval `[slot_start − 5min, slot_end]`, computed in UTC in the same frame as `formatUtcSlot`, with both endpoints inclusive. The earlier claim of no client clock dependency is therefore false as written: there IS a client clock input, but it is injected and deterministic, never implicitly read inside the predicate. The original bullet stays byte-identical.
- **By addition (2026-11-27) — seam boundary stays page-local.** The export exists only so the spec can call the predicate directly; it adds no shared-lib export, no API/route symbol and no new dependency. The link target and the first-8-character consumer-id mask stay byte-identical (Scope boundary table).

## Prerequisites

- **ADR-052 acceptance** (user-only; `reviewed`, on HOLD) and **H2** (TKT-207z AC re-pointing + two-lane pre-flight at one HEAD).
- **By addition (2026-11-27) — ADR-052 HOLD discharged; the original bullet above stays as landed history.** The user ruled 2026-11-27 that ADR-052 is `accepted` (verbatim: "ok accept ADR then begin 207ae/aa/ab/z in sequence"); the architect recorded it at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record), and this ticket's header now reads `accepted`. This discharges the ADR-acceptance gate only; **H2** remains a separate gate and dispatch remains the user's explicit ruling. This bullet supplements the original by addition — the original `reviewed`/HOLD text is not rewritten or removed, because it is landed cut-time history.
- **Product pin** — the near-slot window value must be recorded by `product` in this ticket's Decision log before implementation. **STOP LINE:** until that row exists, the lane records the missing decision and stops; it does not guess a number or ship a placeholder constant. This is a named dependency, never an AC (AC STANDARD rule 3).
- **No live venue** — all four ACs are hermetic Jest runs plus one scoped git probe. If manual visual iteration is wanted, use the existing dev stack; STOP LINE: if unreachable, rely on the hermetic specs and record the not-run visual check, never mark it as passed.
- **By addition (2026-11-27) — product pin discharged.** `product` pinned the near-slot window in the Decision log: 5 minutes (unit minutes, UTC frame of `formatUtcSlot`) as the pre-start lead time, so in production Join renders only when now is in the closed interval from `slot_start − 5min` to `slot_end`; in non-production the button always renders via `process.env.NODE_ENV === 'production'`. The original Product pin STOP LINE bullet above stays byte-identical as landed cut-time history — this note records its discharge, it does not rewrite or remove it. ADR-052 Deferred 3 (server-side time window / mint predicate, product + security) remains open: this pin is client-side UX only. No AC box is ticked by this note, and dispatch remains the user's explicit ruling.

- **By addition (2026-11-27) — "all four ACs" is stale; the close bar now reads AC1–AC13.** The `No live venue` bullet above stays byte-identical as landed cut-time text; it named four bars before AC6/AC7 existed and before this fix set added AC8–AC13. Every bar is still a hermetic Jest run plus scoped git probes — no live venue is introduced by this fix set. AC2 is waived, not ticked.

## Plan

1. Obtain the product window pin and record it in the Decision log (with reasoning); add the by-addition supersession row for TKT-155g's label.
2. Change the label and add the local near-slot visibility predicate; extend `page.spec.tsx` hermetically.
3. QA gate (owner: testing + QA agents + team lead): run the scoped Jest suite with coverage, run the TS static gates (`npx tsc --noEmit`, scoped `npx eslint`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

- **By addition (2026-11-27) — Plan step 1 is discharged at `1bacf5eb`; step 4's bar set is AC1–AC13, not four.** Step 1's "Obtain the product window pin and record it in the Decision log (with reasoning)" above stays byte-identical as landed cut-time text: `product` recorded the pin at commit `1bacf5eb` (5-minute production window, Decision log) and the TKT-155g by-addition supersession row is already seeded. Close-out follows the split-bar set in Acceptance criteria, with AC2 waived by `## AC waivers`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut under TKT-207 as `207ad`, `draft` | The live-session surface is the 207 family; double-letter suffixes are within `gate-ticket-uniqueness.mjs`'s five-letter bound and used by `TKT-316aa`. | Standalone 407 family — rejected by user ruling. |
| 2026-11-27 | Supersede TKT-155g's "Start / Join" label BY ADDITION; do not reopen TKT-155g | ADR-052 D6: there is no assigned host, so the affordance is Join only. TKT-155g is `done` and its landed commits stay byte-identical; the new label is a forward-only change. | Reopening TKT-155g — rejected: it is done and the change is a new UX decision; keeping "Start" — rejected: no start role exists. |
| 2026-11-27 | Near-slot visibility is UX-only from already-fetched `slot_start`/`slot_end` | ADR-052 D6: the page already fetches both fields; a client-side gate is bypassable and therefore cannot be admission control. No new endpoint or field is needed. | Server-side window in UI/consumer/job/workflow/Signal — rejected: D5/D6 own any admission predicate; new endpoint — rejected: data already present. |
| 2026-11-27 | Window value owned by `product`, recorded before implementation | ADR-052 Deferred 3 assigns a server-side window to product + security; inventing a number here repeats the "exact value at implementation" defect (ADR-022:326). | Implementer picks a constant — rejected: unpinned contract decision; no gate at all — rejected: contradicts the requested near-slot behavior. |
| 2026-11-27 | No Core mint / BFF / Signal / session-row change | ADR-052 D7: media is Temporal-free and `IssueSessionTicket` reads no session row; D5 keeps mint STANDING-only with no amendment owed. | Adding a mint-time check — rejected: D5's amendment owns it; reading a session row on the web path — rejected: violates D7. |
| 2026-11-27 | By addition: ADR-052 is `accepted` (user ruling 2026-11-27); this ticket's header was stale at `reviewed`/HOLD at cut | The user accepted ADR-052 with the verbatim message "ok accept ADR then begin 207ae/aa/ab/z in sequence"; the architect recorded it at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record). TKT-207ae recorded the same discharge first at `ddcc8c66`; this row follows that precedent for the remaining family children. A reviewer reading the stale `reviewed`/HOLD gate state would return a STALE pre-flight finding and block promotion, so the header clause and a by-addition Prerequisites note are corrected now while the original cut-time text and all prior rows stay byte-identical. Status stays `draft`; no AC is ticked and this cutter lane runs no pre-flight, promotion or dispatch. | Rewrite the stale header/bullet in place — rejected: append-only discipline, and a rewrite destroys the landed cut-time text the pre-flight lanes grade; ignore the stale line — rejected: a reviewer would read a false gate state, the 207ae pass-1 STALE blocker; promote before pre-flight — rejected: promotion needs both read-only lanes ACCEPT at one HEAD, and dispatch remains the user's explicit ruling. |
| 2026-11-27 | By addition: the `## Risks` line saying ADR-052 is on user HOLD is discharged; the original line stays byte-identical | The user accepted ADR-052 on 2026-11-27 with the verbatim message "ok accept ADR then begin 207ae/aa/ab/z in sequence". The architect recorded it in the ADR and index at `03b62a9a`/`70d7e7bb`; the ADR is `accepted` and its H2 gates are discharged in sibling tickets. The header already carries this; the Risks line was missed at cut. No AC, status or prior row changed. | Leaving the false risk line (rejected: a pre-flight reader would see a discharged gate as live); rewriting it in place (rejected: append-only decision discipline). |
| 2026-11-27 | By addition: in dev-only the Join button is always rendered, via the existing web production discriminator | The user ruled verbatim "in dev-only the join button is always rendered". Use the established web production discriminator `process.env.NODE_ENV === 'production'` (already used in `apps/web/src/lib/booking/checkout.ts:323` and `apps/web/src/app/loop-debug/page.tsx:229`): apply the near-slot gate only in production and render the control unconditionally in non-production. Do NOT reuse `NEXT_PUBLIC_CSPRNG_DEV_PAYMENT` (`apps/web/src/app/bookings/page.tsx:145`) — it is payment-specific, not a web-mode discriminator. Because `NODE_ENV=test` also takes the always-render branch, AC2's hermetic test cannot prove the production predicate; AC7 exercises the page-local predicate directly with the production branch active. | Reuse the dev-payment flag — rejected: payment-specific and not the environment discriminator; a new env name — rejected: duplicates an established discriminator with no new capability; gating in dev — rejected: the user's verbatim ruling is always-render outside production. |
| 2026-11-27 | By addition: `product` pins the near-slot window at 5 minutes (production only) | `product` pins **5 minutes** (unit minutes, in the UTC frame of `formatUtcSlot`) as the pre-start lead time before `slot_start`; in production render Join only when now is in the closed interval from `slot_start − 5min` to `slot_end`. Reasoning: the user's "eg 5m before" was illustrative, ADR-052 D6 says ~5m and ADR-052 Deferred row 3 leaves the server-side window open, `product` owns the number, and 5 minutes is the single convergent magnitude. This is CLIENT-SIDE UX ONLY — ADR-052 Deferred 3 (server-side window / mint predicate, product + security) is NOT discharged by this pin. The literal phrase `near-slot window` is retained here so AC4's grep stays satisfied. | Record this as user-pinned — rejected: the user said "eg" (illustrative) and `product` owns the number; leave it `verify` — rejected: AC4 requires a recorded pin before implementation; invent 10 or 15 minutes — rejected: unsupported magnitude; a symmetric window around `slot_end` — rejected: no product basis and it widens the UX past the slot; a client-clock-only guess — rejected: the frame is the slot UTC frame already used by the page. |
| 2026-11-27 | By addition: exported seam pinned — `joinWindowVisible(slotStart, slotEnd, nowUtc, isProduction)`; product pins the production near-slot window for the UX visibility gate at 5 minutes, with injected `nowUtc` and the closed interval `[slot_start − 5min, slot_end]` in UTC | The technical pass-1 lane graded C+ partly because AC7 named no exported symbol and no clock seam, and the "no client clock dependency" claim in Implementation details was false. The implementer exports the exact four-argument predicate from `apps/web/src/app/bookings/[bookingId]/page.tsx`; the spec injects `nowUtc` so `NODE_ENV=test` drives the `isProduction=true` branch deterministically. The phrase `product pins the production near-slot window for the UX visibility gate at 5 minutes` is stated verbatim here so AC13's decision-row-scoped grep cannot be satisfied by a stray mention elsewhere in the ticket. | Invent the seam without pinning the window — rejected: an implementer-chosen interval repeats the unpinned-contract defect; leave AC7 symbol-less — rejected: no carrier for a hermetic production-branch test; rewrite the "no client clock dependency" line in place — rejected: append-only decision discipline. |
| 2026-11-27 | By addition: PASS-1 fix set landed by the PM cutter — AC2 waiver row, disjoint-filter AC8, pinned seam, split single-outcome bars AC9–AC12, stale-word corrections, decision-row AC13; status stays `draft`, no promotion/dispatch/pre-flight, no AC ticked | Both pass-1 review lanes returned HOLD (technical frontend-lead C+, lifecycle frontend-qa C+). Every fix is appended, never rewritten: AC2 stays byte-identical and unticked but is waived at close because its `-t 'near-slot visibility'` substring also matches AC7's test name; AC8 verifies AC7's exact name with a disjoint positive `numPassedTests===1` guard; AC9–AC12 split the compound originals into single-outcome bars with distinct test names; AC13 checks the product-pin decision row specifically because AC4's generic `near-slot window` grep is self-attesting. | Rewrite AC2/AC4 or the stale lines in place — rejected: append-only discipline and the lanes grade landed cut-time text byte-for-byte; promote with AC2 unticked — rejected: an unticked live box at close is a hard-rule violation and the waiver row is the only by-addition resolution; leave the colliding filters — rejected: AC2 and AC7 would select the same test, so neither bar is independent; invent a seam without pinning — rejected: unpinned contract decision; run pre-flight or dispatch in this lane — rejected: PM cutter scope only. |

## Acceptance criteria

- [ ] **AC1 — Affordance reads Join only (R1).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'Join-only affordance' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (exactly 1 named test passing; asserts accessible name `Join live session` and no `Start` wording).
- [ ] **AC2 — Near-slot visibility uses the fetched slot fields (R2).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'near-slot visibility' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (exactly 1 named test passing: in-window shows the link, out-of-window hides it, both from mocked `slot_start`/`slot_end`).
- [ ] **AC3 — No admission-control change (R3).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'no admission control change' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (exactly 1 named test passing: link target unchanged, no mint/fetch/session call added).
- [ ] **AC4 — Product window pin is recorded before implementation (R4).** Pass bar: `test -s docs/tickets/TKT-207ad-join-only-near-slot-ui.md && grep -Fq 'near-slot window' docs/tickets/TKT-207ad-join-only-near-slot-ui.md && echo OK` → exit 0, output `OK` (`test -s` guards against a vacuous green on a missing file; the Decision log names the product-owned window).
- [ ] **AC5 — Masked consumer id is preserved (R5).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'masked consumer id' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (exactly 1 named test passing: first-8-char mask present, no full id in DOM).
- [ ] **AC6 — Dev always-renders the Join affordance (R2).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'Join affordance dev always rendered' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (exactly 1 named test passing: with `NODE_ENV !== 'production'` the control renders outside the near-slot window; positive `numPassedTests` guard, path single-quoted so zsh cannot glob `[bookingId]`).
- [ ] **AC7 — Production near-slot predicate with the pinned 5m window (R2, R4).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'near-slot visibility 5m production' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (exactly 1 named test passing: with the production branch active, a direct test of the exported page-local predicate asserts in-window shows the link and out-window hides it at the pinned 5-minute lead time; positive `numPassedTests` guard, path single-quoted so zsh cannot glob `[bookingId]`).

By addition (2026-11-27): AC2 is **SUPERSEDED** at the close bar by AC7 (TKT-155g tick rule: a superseded entry stays as landed and is neither rewritten nor re-ticked). AC2's text stays byte-identical and unticked; the dev/production close bar reads AC6 and AC7, not AC2's combined predicate probe.

- [ ] **AC8 — Disjoint production-predicate bar (supplements AC7 by addition; AC7 remains the operative close bar).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'near-slot visibility 5m production' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (exactly 1 named test passing: the AC7 production predicate with the pinned 5-minute lead time). This bar verifies AC7's exact test name exists and passes and is disjoint from AC2's retired `-t 'near-slot visibility'` substring filter. AC7 stays the operative close bar; AC2's bar is retired by the waiver below, and AC2's text stays byte-identical and unticked.
- [ ] **AC9 — Join-only label has no Start wording (supplements AC1 by addition; AC1 stays byte-identical).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'Join-only label no Start wording' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (single outcome: exactly 1 named test passing, asserting accessible name `Join live session` and no `Start` wording on the control).
- [ ] **AC10 — Out-of-window production hides the link (supplements AC7 by addition; AC7 stays byte-identical).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'production out-of-window hides link' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (single outcome: exactly 1 named test passing, driving exported `joinWindowVisible` with injected `nowUtc` and `isProduction=true` just outside `[slot_start − 5min, slot_end]` and asserting the link is absent).
- [ ] **AC11 — No mint/fetch/session call added (supplements AC3 by addition; AC3 stays byte-identical).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'no admission control fetch added' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (single outcome: exactly 1 named test passing, asserting no new mint/fetch/session-row call and the unchanged link target).
- [ ] **AC12 — No full consumer id in DOM (supplements AC5 by addition; AC5 stays byte-identical).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'no full consumer id in DOM' --silent --json | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const j=JSON.parse(s.slice(i));process.exit(j.numPassedTests===1?0:1)'` → exit 0 (single outcome: exactly 1 named test passing, asserting the first-8-character mask and no full consumer id in the DOM).
- [ ] **AC13 — Product window pin is in the decision row, not a stray mention (supplements AC4 by addition; AC4 stays byte-identical).** Pass bar: `test -s docs/tickets/TKT-207ad-join-only-near-slot-ui.md && grep -Fq 'product pins the production near-slot window for the UX visibility gate at 5 minutes' docs/tickets/TKT-207ad-join-only-near-slot-ui.md && echo OK` → exit 0, output `OK` (`test -s` guards against a vacuous green on a missing file; the literal phrase is anchored to the Decision log row added by this fix set, so AC4's generic `near-slot window` grep can no longer pass on a non-decision mention).

By addition (2026-11-27): AC9 supplements AC1, AC10 supplements AC7, AC11 supplements AC3, AC12 supplements AC5, AC13 supplements AC4 and AC8 supplements AC7; each original stays byte-identical and unticked at this draft stage. No original AC text, box, decision row or section was rewritten or deleted by this fix set.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |
| AC2 | Superseded by AC7 (production predicate with pinned 5m); bar filter also collides with AC7 | frontend-lead (at close) | 2026-11-27 |

## Verification

Cut-time baseline probes (repo root, 2026-11-27):

```
grep -n 'Start / Join live session' 'apps/web/src/app/bookings/[bookingId]/page.tsx' → hit (label to supersede)
grep -n 'slot_start\|slot_end' 'apps/web/src/app/bookings/[bookingId]/page.tsx' → hit (already fetched/rendered)
grep -n 'Start / Join live session' docs/tickets/TKT-155g-booking-detail-page.md → hit (done ticket, not reopened)
ls docs/tickets/TKT-207ad* → exit 1 (new file, not yet cut)
```

Implementation runs the five AC bars above and pastes their outputs here; QA rows are filed under `## Audit`.

- **By addition (2026-11-27) — "five AC bars" is stale; the close bar now reads AC1–AC13.** The sentence above stays byte-identical as landed cut-time text; it was written before AC6/AC7 existed and before this fix set added AC8–AC13. AC2 is waived, not ticked; AC7 remains the operative production close bar alongside AC8's disjoint filter.
- **PASS-1 fix-set RED-at-HEAD evidence (executed 2026-11-27 at HEAD `1bacf5eb5`, repo root).** Each command is the exact bar now written in its AC; the guard reads Jest's `--json` stream and exits 1 unless exactly one named test passes. All five new deliverable bars fail closed before implementation:
  - AC8 / AC7 filter `near-slot visibility 5m production` → `{"numPassedTests":0}`, exit **1** (the spec holds 7 tests; none match this filter yet).
  - AC9 filter `Join-only label no Start wording` → `{"numPassedTests":0}`, exit **1**.
  - AC10 filter `production out-of-window hides link` → `{"numPassedTests":0}`, exit **1**.
  - AC11 filter `no admission control fetch added` → `{"numPassedTests":0}`, exit **1**.
  - AC12 filter `no full consumer id in DOM` → `{"numPassedTests":0}`, exit **1**.
- **PASS-1 fix-set GREEN state/waiver evidence (executed 2026-11-27 after this by-addition edit, read-only probes).**
  - AC13 bar `test -s <ticket> && grep -Fq 'product pins the production near-slot window for the UX visibility gate at 5 minutes' <ticket> && echo OK` → `OK`, exit **0**; the phrase resolves to the new Decision log row, not a stray mention.
  - Waiver row `grep -Fq '| AC2 | Superseded by AC7 (production predicate with pinned 5m); bar filter also collides with AC7 | frontend-lead (at close) | 2026-11-27 |' <ticket>` → exit **0**.
  - Seam carrier `grep -Fq 'joinWindowVisible(slotStart, slotEnd, nowUtc, isProduction)' <ticket>` → exit **0**.
  - Fix-set decision row `grep -Fq 'PASS-1 fix set landed by the PM cutter' <ticket>` → exit **0**.
  - Append-only proof `git diff -- <ticket> | grep '^-' | grep -v '^---'` → no output; `git diff --numstat` → **19 insertions, 0 deletions**. Every original AC box, AC text, decision row and section is byte-identical; AC2 is not ticked.
  - Point-in-time disclosure (by addition): the `19 insertions, 0 deletions` figure above was measured after the AC/waiver/decision/stale-word additions and BEFORE this Verification block was appended — it is a snapshot, not the final commit stat. The load-bearing result, **zero deletions**, is unchanged.
  - AC boxes present: `grep -c '^- \[ \] \*\*AC' <ticket>` → **13**.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | project-manager | Cut: ticket authored, Status draft, P3 | AC1–AC5 written with command pass bars; 5 decision rows seeded; product window pin is a named prerequisite |

## Files touched (TKT-207ad)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-207ad-join-only-near-slot-ui.md` | 2026-11-27 | (pending) |
| `docs/tickets/README.md` (index row) | 2026-11-27 | (pending) |
| `apps/web/src/app/bookings/[bookingId]/page.tsx` (implementation) | (pending) | (pending) |
| `apps/web/src/app/bookings/[bookingId]/page.spec.tsx` (implementation) | (pending) | (pending) |

## Risks / open questions

- **Product window is blocking.** Without the pin the ticket cannot be implemented; the STOP LINE is deliberate, not a delay tactic.
- **UX gate is bypassable by design.** A client can reach `/session/<id>` directly; that is correct under ADR-052 D6/D7 because admission stays at Core mint. Do not "fix" this by adding a server-side check in the UI slice.
- **TKT-155g is done.** The label change is by addition; any edit to that ticket's landed commits is out of scope and would break append-only history.
- **ADR-052 is on user HOLD** — dispatch remains the user's explicit ruling after acceptance and H2; the product pin alone does not authorize implementation.
- **By addition (2026-11-27) — ADR-052 Deferred 3 remains open; the production window is UX-only.** The 5-minute production window pinned in the Decision log is a client-side rendering rule over already-fetched slot times. It does NOT discharge ADR-052 Deferred row 3 (server-side time window for Join, product + security, any mint-time time predicate); that item stays open until product + security rule on a mint-time predicate through D5's amendment. The HOLD line above was discharged earlier and stays byte-identical as landed history.
