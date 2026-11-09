<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Flutter mobile DR design mockups (design-only, child of TKT-249)

- **Type:** docs
- **Priority:** P5
- **Tags:** docs, design, frontend
- **Status:** draft
- **Responsible agent:** ui-ux-design
- **Agents (lifecycle):** author/cutter: project-manager (cut 2026-11-10); implementer: ui-ux-design (artifacts landed 976687ff, pending adoption verification); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`
- **Parent:** [TKT-249](TKT-249-native-dr-clients.md)

## Goal

The landed Flutter mobile Double-Ratchet (DR) HTML mockups in `docs/design/mobile-dr/` (overview + six screens) are owned by a dedicated design ticket with runnable acceptance criteria traceable to [TKT-249c](TKT-249c-flutter-frb-mobile-client.md) AC1–AC4, so the design slice can be verified and closed without editing TKT-249c's build scope, and TKT-249c's build work is cleanly separated from this ticket's design work.

## Background / context

- [TKT-249](TKT-249-native-dr-clients.md) is the parent umbrella for the native DR family (249a core, 249b Tauri, 249c Flutter+FRB). Its subticket map names 249a/249b/249c only; the mobile design mockups have no ticket of their own.
- [TKT-249c](TKT-249c-flutter-frb-mobile-client.md) carries no UI acceptance criteria — its Scope covers scaffold, FRB bindings, codegen, ARM verification and interop, and its `## Acceptance criteria` are AC1–AC4 on the build only. The design lane recorded this gap in its 2026-11-10 Decision-log rows on TKT-249c, which flagged that the mockups cannot close against it.
- The design lane landed the artifacts at commit `976687ff` (`docs(design): flutter mobile dr mockups for tkt-249c`, `Refs: TKT-249c`): seven files under [docs/design/mobile-dr/](../design/mobile-dr/overview.html) — `overview.html` plus `splash-signin.html`, `chat-list.html`, `chat-1to1.html`, `session-setup.html`, `call.html`, `states.html`. Verified present this pass (`ls docs/design/mobile-dr/`).
- `overview.html` carries a `## Traceability — TKT-249c ACs` section, user journeys (wireframes-in-words), layout & usability notes, decisions recorded, and open questions — the traceability surface this ticket's ACs check mechanically.
- This is a design-only ticket: per TEMPLATE.md it needs no subtickets; its deliverable is the accepted artifact set in `docs/design/mobile-dr/`, not children closed. No production code changes.

## Scope

- In scope:
  - Own the landed artifacts in [docs/design/mobile-dr/](../design/mobile-dr/overview.html): `overview.html` plus `splash-signin.html`, `chat-list.html`, `chat-1to1.html`, `session-setup.html`, `call.html`, `states.html`.
  - Traceability between the mockups and [TKT-249c](TKT-249c-flutter-frb-mobile-client.md) AC1–AC4, recorded in `overview.html` and checked by this ticket's ACs.
  - This ticket file and its index row in [docs/tickets/README.md](README.md).
- Out of scope / non-goals:
  - No production code, no Flutter/Dart, no crates/dr API change, and no edit to [TKT-249c](TKT-249c-flutter-frb-mobile-client.md) — its Decision-log rows are not edited here, and its AC1–AC4 stay its build close bar.
  - No build work: FRB bindings, ARM verification, and the mobile↔web interop run stay with TKT-249c.
- Scope boundary vs consumed interfaces: this ticket consumes the TKT-249c AC1–AC4 contract and the TKT-249a `crates/dr` API surface (both owned elsewhere). This ticket's half: describe, in mockups + overview traceability, which screens and states the mobile DR client presents and how each maps onto TKT-249c AC1–AC4. The build tickets' half: the FRB bindings, the ARM build, and the vector-suite interop proof — none of which this ticket fixes, changes, or verifies beyond the traceability check. Any UI need that would change a TKT-249c AC or a `crates/dr` API shape is recorded as a handoff to TKT-249c, never settled here.

## Implementation details

- File naming and set (landed at 976687ff, verified present): `docs/design/mobile-dr/overview.html` (screen spec + traceability) and one file per screen — `splash-signin.html`, `chat-list.html`, `chat-1to1.html`, `session-setup.html`, `call.html`, `states.html` (7 files total).
- Precedent style: the four verified mockup families (`sessions/mobile`, `session/room-mobile`, `front-door-mobile`, `provider-join-mobile`) — 390–430px single column, system fonts, no external assets, wireframes-in-words + interaction specs + layout/usability notes per screen.
- Traceability surface: `overview.html` section `Traceability — TKT-249c ACs` maps each screen to TKT-249c AC1–AC4; `AC1`–`AC4` tokens appear in `overview.html` (11 matches verified this pass).
- Chat DR status is shown generically (epoch/verified/rekeying/failed); ADR-033 Amendment 1 media-leg parameters are not copied onto chat, and verification is pinned per-session `sign_pub` TOFU with the fingerprint format left TBD by [TKT-249a](TKT-249a-native-dr-core.md) — as recorded in TKT-249c's 2026-11-10 Decision-log rows, which this ticket does not edit.

## Plan

1. Cut this ticket from `docs/tickets/TEMPLATE.md`; verify the next free numeric ticket number by scanning `docs/tickets/` (done: max is 340, TKT-341 free, 2026-11-10).
2. Verify the landed artifacts in `docs/design/mobile-dr/` exist and that the overview traceability section names TKT-249c AC1–AC4 (done at cut; results in `## Verification` only at close).
3. Add the index row to `docs/tickets/README.md` mirroring this ticket's Type/Tags/Status/Priority.
4. Commit atomically with explicit pathspec, `Refs: TKT-341`; never push.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped checks (AC grep/existence bars) plus the doc-integrity gate (`node scripts/gate-doc-integrity.mjs`), and **have the team lead perform the code review** — for this design-only ticket the review grades the ticket's implementation-detail quality (house scale, B− floor); grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut a dedicated design ticket (TKT-341) rather than appending UI ACs to [TKT-249c](TKT-249c-flutter-frb-mobile-client.md) | TKT-249c's Scope and AC1–AC4 are build-only (scaffold/FRB/codegen/ARM/interop) and the design lane's 2026-11-10 rows on TKT-249c flag the mockups cannot close against it; one ticket per lane / one close bar means the design slice needs its own ticket with its own runnable ACs, and TKT-249c's rows stay frozen (append-only) | Editing TKT-249c to add UI ACs (rejected: rewrites another ticket's close bar and its Decision-log history); leaving the mockups untracked (rejected: the ticket-first rule requires an owning ticket for landed artifacts) |
| 2026-11-10 | Fresh numeric number TKT-341 as a top-level design ticket, parented to [TKT-249](TKT-249-native-dr-clients.md) | The mockups are a design-phase slice of the 249 family, and lettered children are bound to the parent's existing lettered set (249a/249b/249c); a new top-level ticket keeps the design close bar separate from 249c's build bar while the Parent field preserves the family link. Scan at cut: max numeric ticket is 340, so 341 is free and the uniqueness gate is satisfied | A new lettered child TKT-249d (rejected: it would read as a fourth build lane alongside 249a/249b/249c and would inherit 249c's build close bar, which is exactly the conflation this cut separates) |
| 2026-11-10 | Type `docs`, Priority P5, Status `draft` per the design lane's suggestion | Type `docs` because the deliverable is documentation (HTML mockups), not code; P5 matches the README band for build/CI/venue-adjacent enablement work only in spirit — recorded here as the suggested band for a design artifact with no product-behaviour change and nothing broken, so it orders below the live product lanes; `draft` because no dispatch or adoption verification beyond this cut has happened and the pre-flight loop has not run. Priority orders selection only and never overrides ACs or gates | Higher bands (rejected: nothing broken, nothing exposed, no live deployment); `open` (rejected: the design lane has landed artifacts but no adoption verification has run, so the evidence-gated lifecycle has not reached a dispatched state) |
| 2026-11-10 | Irreconcilable interleave recorded and escalated: commit `cb56eba40b9682216a9f846af6153e6996dac0e6` (`docs(tkt-331d): team-lead code review grade A, Status done`, `Refs: TKT-331d`, 2026-11-10T02:20:21+08:00) swept this ticket's file, its `docs/tickets/README.md` index row, and this cut's session section into the TKT-331d close-out commit while they sat staged in the shared index | The sweep is content-faithful — the ticket file at HEAD is byte-identical to the cut (zero diff), the index row is present, and the session section landed — but the landing commit carries the wrong ticket's footer (`Refs: TKT-331d`), misattributing the slice. Under the concurrency protocol this is escalated to the Supervisor, not settled here: `cb56eba40` is HEAD and not this lane's, so amending or reverting it would destroy the TKT-331d close-out. Recorded here so the misattribution is traceable; this ticket's own `Refs: TKT-341` commit SHAs start from the correction commit below | Reverting `cb56eba40` (rejected: destroys another lane's close-out, forbidden by the interleave rule); amending it (rejected: not HEAD-and-yours); leaving the misattribution unrecorded (rejected: violates the decision-log append-only record duty) |

## Acceptance criteria

- [ ] **AC1** — This ticket's structure follows the template. Pass bar: `grep -c '^<!-- Structure: docs/tickets/TEMPLATE.md' docs/tickets/TKT-341-flutter-mobile-dr-design.md` prints `1`, and `grep -c '^- \*\*Type:\*\* docs$' docs/tickets/TKT-341-flutter-mobile-dr-design.md` prints `1`.
- [ ] **AC2** — Header order is Type → Priority → Tags → Status → Responsible agent → Agents (lifecycle) → Created → Linked sessions, with Priority P5 and Status draft. Pass bar: `grep -n '^- \*\*' docs/tickets/TKT-341-flutter-mobile-dr-design.md | head -8` prints the eight fields in that order, and `grep -c '^- \*\*Priority:\*\* P5$' docs/tickets/TKT-341-flutter-mobile-dr-design.md` prints `1`.
- [ ] **AC3** — All seven mockup files exist. Pass bar: `ls docs/design/mobile-dr/overview.html docs/design/mobile-dr/splash-signin.html docs/design/mobile-dr/chat-list.html docs/design/mobile-dr/chat-1to1.html docs/design/mobile-dr/session-setup.html docs/design/mobile-dr/call.html docs/design/mobile-dr/states.html | wc -l` prints `7`.
- [ ] **AC4** — Traceability to TKT-249c AC1–AC4 is present in the overview. Pass bar: `grep -c 'TKT-249c' docs/design/mobile-dr/overview.html` prints a count `>= 1`, and `grep -c 'AC4' docs/design/mobile-dr/overview.html` prints a count `>= 1`.
- [ ] **AC5** — The design commit touched no production code. Pass bar: `git show --name-only --format= 976687ff | grep -c '^apps/' || true` prints `0`.
- [ ] **AC6** — This ticket is indexed exactly once. Pass bar: `grep -c 'TKT-341' docs/tickets/README.md` prints `1`, and `grep '^| \[TKT-341\]' docs/tickets/README.md` prints the row whose cells are `docs`, `docs, design, frontend`, `draft`, `P5` in that order.
- [ ] **AC7** — Ticket-number uniqueness is clean. Pass bar: `node scripts/gate-ticket-uniqueness.mjs` exits `0`.
- [ ] **AC8** — Doc-integrity gate is green. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0` (HISTORICAL-DISCLOSED counts are reported, never rewritten).

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `TKT-341` + `docs/tickets/README.md` index row | Cut from `docs/tickets/TEMPLATE.md`; verified at cut: house-rules, dos-and-donts, TEMPLATE, README, TKT-249c, TKT-249 read in full; `docs/design/mobile-dr/` holds 7 files (overview + 6 screens); TKT-341 free (max numeric ticket 340). **No AC box is ticked by this row** — QA and the closer own AC verdicts |
| pending | testing + QA agents | QA gate: scoped AC bars + doc-integrity gate | pending |
| pending | team lead | Code review (QA stage) — implementation-detail quality, B− floor | pending |
| pending | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending — runs after author evidence and before close |
| pending | team lead | Close verdict + commits | pending — verify AC1–AC8 ticked, QA + doc integrity cited, Status to done |

## Risks / open questions

- **Adoption verification is still owed.** The mockups landed under `Refs: TKT-249c`; this ticket now owns them, but no non-author verification of the overview traceability has run yet — the team's next action is an adoption check against AC1–AC8 before any `open` flip.
- **Fingerprint format is TBD by TKT-249a.** The chat-1to1 mock shows `sign_pub` TOFU verification with the fingerprint display format explicitly not pinned; if TKT-249a later pins a format, a mockup update will be a new dated decision row, not an edit here.
- **Session-log section is owed** in `docs/sessions/2026-11-10.md` (stamp with the exact local clock at writing); the file already carries another lane's uncommitted hunks, so this ticket's section must be appended by targeted editing and left uncommitted if the interleave is irreconcilable at commit time.

## Files touched (TKT-341)

- `docs/tickets/TKT-341-flutter-mobile-dr-design.md` — this ticket (created).
- `docs/tickets/README.md` — one index row for TKT-341.
- `docs/design/mobile-dr/overview.html` — landed at 976687ff; owned by this ticket from cut (not modified by the cut commit).
- `docs/design/mobile-dr/splash-signin.html` — landed at 976687ff; owned by this ticket from cut (not modified by the cut commit).
- `docs/design/mobile-dr/chat-list.html` — landed at 976687ff; owned by this ticket from cut (not modified by the cut commit).
- `docs/design/mobile-dr/chat-1to1.html` — landed at 976687ff; owned by this ticket from cut (not modified by the cut commit).
- `docs/design/mobile-dr/session-setup.html` — landed at 976687ff; owned by this ticket from cut (not modified by the cut commit).
- `docs/design/mobile-dr/call.html` — landed at 976687ff; owned by this ticket from cut (not modified by the cut commit).
- `docs/design/mobile-dr/states.html` — landed at 976687ff; owned by this ticket from cut (not modified by the cut commit).
