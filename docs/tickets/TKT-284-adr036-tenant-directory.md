<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-036 — Opt-in public tenant directory (owning design-only ticket)

- **Type:** docs
- **Priority:** P3
- **Tags:** architecture, security
- **Status:** in-progress
- **Responsible agent:** architect
- **Agents (lifecycle):** author/cutter project-manager; implementer architect (pending — the ADR body is authored); testing (n/a — design artifact); QA (pending); closer (pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`

<!-- TICKET SHAPE (user directive 2026-09-30): design-only ticket. Per TEMPLATE.md:56-60 a
  design/spec ticket needs NO subtickets — its deliverable is the ADR itself and the close bar
  is the accepted artifact. Phase/child decomposition is NOT applied here, and no build ticket
  is cut by this ticket: `docs/adr/README.md:13` makes `reviewed` insufficient and `accepted`
  the user's act alone. -->

## Goal

`docs/adr/ADR-036-tenant-directory.md` exists, has run the binding review loop at `docs/adr/README.md:9-13` to **real dated `ACCEPT` verdicts** from the reviewers its tags and its `## Audience` name — `security`, `backend-lead`, `frontend-lead` (`ADR-036:9`, `:15-21`) — is promoted to `Status: reviewed` with those verdicts in its `## Review record`, and is handed to the user for the user-only `accepted` decision. **No implementation is authorised by this ticket**: no Go, no migration, no schema, no proto, no web code.

## Background / context

`docs/adr/ADR-036-tenant-directory.md` exists, authored by `architect` and dated 2026-10-20, but carries `- **Linked ticket:** none — design-first; implementation tickets cut after acceptance` (`ADR-036:8`). It has **no owning ticket**: no session section names it, and `docs/tickets/README.md` has no row for it. The ticket-first rule in `AGENTS.md` and `docs/house-rules.md:23` requires one, and `docs/adr/README.md:3` requires "each ticket must link its ADR and record the acceptance". This ticket is that vehicle — the same shape as `TKT-229` (the ADR-030 owning ticket) and `TKT-223` (the ADR-029 owning ticket).

**Verified at cut time (2026-10-20), all read this pass:**

| Fact | Value | Evidence |
| --- | --- | --- |
| ADR path / size | `docs/adr/ADR-036-tenant-directory.md`, 25,662 bytes | `wc -c` |
| Git state | untracked (`??`) | `git status --porcelain` |
| Status | `draft` | `ADR-036:5` |
| Date | 2026-10-20 | `ADR-036:6` |
| Tags | `architecture, security` (max 3, most-specific first) | `ADR-036:7` |
| Linked ticket | `none` | `ADR-036:8` |
| Reviewers named | `security`, `backend-lead`, `frontend-lead` | `ADR-036:9` |
| Audience | architect, backend-lead, frontend-lead, security, product (PM) | `ADR-036:15-21` |
| Review record rows | **exactly one** — the author's "Draft cut submitted" | `ADR-036:147-149` |
| Reviewer verdicts | **zero** | `ADR-036:147-149` |
| Decision log rows | seven, all dated 2026-10-20 (D1–D5 plus the ADR numbering and the D3 amendment) | `ADR-036:151-161` |
| Recommendation notes | **four**, each explicitly "a recommendation, not a pinned value" | `ADR-036:37-43`, `:45-51`, `:53-59`, `:85-91` |
| Deferred items | **four**, each with an owner and a revisit trigger | `ADR-036:127-134` |

**The four un-pinned notes are the sharpest defect an implementer would inherit.** Each closes "A formal pin + security review + user sign-off is required before this value is in force": the opt-out mechanism's *existence* (`ADR-036:37-43`), the directory table's placement in the `public` schema (`:45-51`), the directory keyed by `tenant_id` (`:53-59`), and metadata being tenant-authored (`:85-91`). A later reader who takes these as decided would build a table, a key and a schema on values with no decision behind them — the class of defect `ADR-026:45`'s "never invent a construction" rule exists to prevent. **They are tracked here as un-pinned, and are not decided facts anywhere in this ticket.**

**Two other facts that shape the ticket.** First, the review loop is the next action, not the last: `docs/adr/README.md:10-12` makes `reviewed` a mechanical consequence of the named reviewers returning `ACCEPT`, and `ADR-036`'s own review record says so (`:149`). Second, the ADR's isolation claims rest on an isolation model that a parallel lane has since corrected — the tenant-visibility predicate was ruled **derived** (`membership ∧ status ∧ conditions`), not provider-chosen (`docs/sessions/2026-10-20.md:488`). ADR-036 rests on `rbac-rls.md:85-86`'s schema-per-tenant boundary (`ADR-036:25`), which is not the clause that changed; the relationship is recorded in Risks as a named check, not a defect.

## Scope

- In scope:
  - **The review loop** (`docs/adr/README.md:9-13`): submit ADR-036 to `security`, `backend-lead` and `frontend-lead` — the tags name `security` and the Audience names all three (`ADR-036:9`, `:15-21`); the author may not be its sole reviewer (`docs/adr/README.md:9`). Address **every** requested change and resubmit until each returns `ACCEPT`.
  - **The promotion to `reviewed`** with dated verdicts recorded in the ADR's `## Review record` (`docs/adr/README.md:12`).
  - **The prompt to the user** for the `accepted` decision (`docs/adr/README.md:13`).
  - **The four in-file Recommendation notes** tracked as **un-pinned**, each with its formal-pin + security-review + user-sign-off requirement named, and each with an owner recorded.
  - **The four `## Deferred` items** — moderation policy; independent provider visibility; join-flow option taxonomy; directory entry caching — recorded with owner **and** revisit trigger, per `ADR-036:129-134`.
  - **The relationship of ADR-036 to the isolation model it rests on** — `rbac-rls.md:85-86` (schema-per-tenant) and `rbac-rls.md:132` (`public` for platform tables) — stated here as a named check, so a later reader does not read the ADR against a superseded isolation clause.
- Out of scope / non-goals:
  - **Any implementation.** No Go, no migrations, no `models/`, no SQL, no proto, no web code, no venue, no infra. This ticket provisions nothing and runs nothing.
  - **Setting `accepted` on the ADR** — user-only (`docs/adr/README.md:13`; `docs/tickets/README.md:3`).
  - **Editing ADR-036's body except through the review loop's requested changes.** Its body is `architect`'s and is edited only as the loop's verdicts direct.
  - **Deciding the answers to the four `## Deferred` items** — the ADR already records owner + trigger; this ticket carries them forward, it does not answer them.
  - **The ADR-036 index row in `docs/adr/README.md`** — that file belongs to the `architect` lane in this same window. This ticket records the relationship; it does not touch the file.
  - **Any change to the four Recommendation notes' wording** — the flag text is the ADR's own; the pin is a review-loop act, not this ticket's.
  - **Any schema, key or placement decision** — the three un-pinned notes stay un-pinned.

## Implementation details

This ticket commits to the following, and nothing else is left to discretion:

- **Ticket shape**: design-only docs ticket, no subtickets — `docs/tickets/TEMPLATE.md:56-60` exempts a design/spec ticket from decomposition; its deliverable is the ADR itself and the close bar is the accepted artifact.
- **Header block, fixed order** (`docs/tickets/TEMPLATE.md:76-78`): `Type` → `Priority` → `Tags` → `Status` → `Responsible agent` → `Agents (lifecycle)` → `Created` → `Linked sessions`. `Type: docs`; `Priority: P3`; `Tags: architecture, security`; `Status: in-progress`.
- **Status vocabulary**: `in-progress`, and the index `Status` cell in `docs/tickets/README.md` mirrors it in the same commit (`docs/tickets/README.md:13`).
- **Priority band**: `P3` — "Enabling work on an accepted decision" (`docs/tickets/README.md:40`). Justified in the decision log; the honest reading is that nothing is decided yet, and the band is read against the decision it carries rather than against the ADR's own status.
- **Deliverable boundary**: the review loop, the promotion, the prompt, the un-pinned notes, the Deferred items, and the isolation relationship. Nothing else.
- **Consumed interfaces**: this ticket consumes ADR-036 (`docs/adr/ADR-036-tenant-directory.md`), the ADR review loop (`docs/adr/README.md:7-13`) and the ticket index (`docs/tickets/README.md`). **Which half is whose** — the ADR's body and its `docs/adr/README.md` index row belong to `architect`; the ticket's own file and its `docs/tickets/README.md` row belong to this ticket's owner; `docs/adr/README.md` is **not** in this ticket's scope.

## Plan

1. **Verify the preconditions** before any dispatch: ADR-036 exists at the path above with `- **Status:** draft` (`ADR-036:5`), its `## Review record` carries only the author's submission row (`:147-149`), and its tags name `security` (`:7`) while its `## Audience` names `security`, `backend-lead` and `frontend-lead` (`:15-21`).
2. **Open the review loop.** Submit ADR-036 to the three named reviewers. `security` takes the isolation review, the metadata-exposure assessment, the activity-metrics ban and the cross-tenant data-bleed analysis (`ADR-036:20`); `backend-lead` takes the directory table, the opt-in/opt-out API, the metadata schema, the join-flow configuration surface and the activity-metrics ban enforcement (`:18`); `frontend-lead` takes the directory browsing UI, the listing-settings page and the join-flow selection interface (`:19`). The author may not be its sole reviewer (`docs/adr/README.md:9`).
3. **Address every requested change and resubmit**, repeating step 2 until all three reviewers return `ACCEPT`. Partial fixes do not count as a pass (`docs/adr/README.md:11`).
4. **Promote to `reviewed`.** On `ACCEPT` from every named reviewer, set `- **Status:** reviewed` and record each verdict with its date in the ADR's `## Review record` (`docs/adr/README.md:12`). The status line is `reviewed`; it is never `accepted`.
5. **Prompt the user for the `accepted` decision.** No agent sets it (`docs/adr/README.md:13`). Build tickets are cut **after** the user accepts — not by this ticket.
6. QA gate (owner: testing + QA agents): run the ticket's scoped gates and record results in `## Audit`. This is a docs-only slice — there is no test suite and no static-analysis target, so the scoped suite is `go test`/`go vet` on **no packages this ticket changed**; the gate that applies is the doc-integrity gate: `node scripts/gate-doc-integrity.mjs --quiet` must exit `0` with `REGRESSION=0`. The full gate is the **final** gate and belongs to `devops-qa`; it is **not run by this slice** (see `## Audit`).
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-20 | **Cut a NEW owning ticket (`TKT-284`) rather than linking ADR-036 to an existing one.** `TKT-284` is the vehicle that carries ADR-036 through the review loop to `reviewed` and then to the user. | ADR-036 has no owning ticket in any form: it carries `Linked ticket: none` (`ADR-036:8`), no session section names it, and `docs/tickets/README.md` carries no row for it — so the ticket-first rule (`AGENTS.md`, `docs/house-rules.md:23`) and `docs/adr/README.md:3` ("each ticket must link its ADR and record the acceptance") are both unmet. No existing ticket could be linked instead: the two nearest precedents are themselves ADR-owning tickets (`TKT-229` owns ADR-030; `TKT-223` owns ADR-029), and both were cut new for exactly this reason. Linking ADR-036 to a ticket that exists for another purpose would put a decision gate inside someone else's close bar, and the review loop would then have no home of its own — `docs/adr/README.md:9-13` is a loop, not a field on a ticket. | (a) Link ADR-036 to `TKT-282` or `TKT-283` (rejected: both are cut this same day for the derived-visibility predicate correction and are `draft`; neither's close bar includes an ADR review, so the link would be decorative). (b) Link ADR-036 to `TKT-229` (rejected: that ticket is closed on ADR-030's loop; reopening it would append ADR-036's obligations onto a finished record). (c) Leave the ADR unlinked (rejected: `docs/adr/README.md:3` makes a ticket part of the ADR's own acceptance record, and `docs/adr/TEMPLATE.md:6` makes the link a required field; an unlinked ADR is the `ADR-012` shape — an unreviewed decision that still reads as one). |
| 2026-10-20 | **Priority `P3` — "Enabling work on an accepted decision" (`docs/tickets/README.md:40`).** | The honest reading is that **nothing is decided yet**: ADR-036 is `draft` (`ADR-036:5`) with exactly one review-record row — the author's own submission (`ADR-036:147-149`) — and zero reviewer verdicts, so this is enabling work on a **proposed** architecture rather than an accepted one. It is still P3 and not P8: this ticket is the vehicle that carries the ADR to `reviewed` and then to the user (`docs/adr/README.md:9-13`), and it is the **only** home for three things that currently have none — the review loop itself, the four un-pinned Recommendation notes (`ADR-036:37-43`, `:45-51`, `:53-59`, `:85-91`) and the four `## Deferred` items (`:127-134`). It is also not P9: the problem statement is settled — the isolation model and the discovery gap are both settled and cited in the ADR's `## Context` (`ADR-036:23-31`); only the decisions are open, which is what P3 exists to carry. `P3` is chosen over the lower bands because the ADR is the gate every directory implementation ticket must wait on, so this is work other work waits on while nothing is currently broken (`docs/tickets/README.md:40`). **Blocking breadth is not claimed here**: this slice did not measure how many open tickets are gated on ADR-036, and no number is asserted — see `## Risks / open questions`. | **P8** (long-horizon documentation — reference docs written ahead of the code they describe, not cited by any AC) — rejected: this ticket **is** the AC-bearing vehicle for the artifact; nothing is "written ahead of the code", the artifact is the decision, and the four un-pinned notes and four Deferred items are cited by this ticket's own ACs. **P6** (record correctness — bookkeeping that keeps the trail trustworthy and changes no runtime behaviour) — rejected: this ticket opens a **decision gate** (the review loop, the promotion, the user prompt) and carries forward four un-pinned values and four open items; a missing index row is P6, but a decision loop that has nowhere to run is not. **P9** (speculative / discovery — the problem statement is not settled) — rejected: the problem statement is settled in the ADR's `## Context` (`ADR-036:23-31`); what is open is the decision, not the question. |
| 2026-10-20 | **Status filed as `in-progress`, not `open` and not `draft`.** | `docs/tickets/README.md:3` defines the lifecycle: `draft` = cut, scope/ACs/owners not yet settled; `open` = scope agreed and dispatched; `in-progress` = at least one green slice landed, gates pending. This ticket's scope and ACs are settled at the cut and the ticket is dispatched to its next action, which is the review loop — so `open` would understate it and `draft` would contradict it. `in-progress` also matches the ADR's own state, which is a body that exists and a loop that has not run: the artifact is not a blank template (that is `draft`'s meaning) and the work is not waiting for a dispatch that has not happened (that is `open`'s meaning). The index `Status` cell is mirrored in the same commit (`docs/tickets/README.md:13`), and the header line is the single source of truth the index mirrors. | (a) `open` (rejected: the ticket is dispatched and its ACs are settled; `open` would read as "scope agreed, awaiting a dispatcher", and no dispatch is pending — the review loop is the next action and it is this ticket's own). (b) `draft` (rejected: `docs/tickets/README.md:3` reserves `draft` for a cut whose scope/ACs/owners are not yet settled, and this ticket settles all three at the cut; filing a settled ticket as `draft` would also trip the `draft`-ticket pre-flight expectation that the ACs are not yet runnable). (c) `qa` (rejected: nothing has landed yet, so the evidence-gated lifecycle's `qa` precondition — a green slice plus a named non-author verifier — is not met; reaching `qa` before anything lands is the jump the lifecycle forbids). |
| 2026-10-20 | **The four Recommendation notes are recorded as UN-PINNED and out of force — never as decisions.** Each is tracked with its own formal-pin + security-review + user-sign-off requirement named, and none of its value is written as a decided fact anywhere in this ticket. | Each note says so itself, verbatim: "This is a recommendation, not a pinned value. Inferring it as fact would violate the 'never invent a construction' rule (`ADR-026:45`). A formal pin + security review + user sign-off is required before this value is in force" (`ADR-036:43`, `:51`, `:59`, `:91`). Three of the four are load-bearing schema facts — the directory table's placement in `public` (`:45-51`), the directory keyed by `tenant_id` (`:53-59`) and metadata being tenant-authored (`:85-91`) — and the fourth is the opt-out mechanism's existence (`:37-43`). Recording them as decisions would be the exact "never invent a construction" failure the ADR flags, and it would let a build ticket inherit a schema, a key and a consent posture with no decision behind them. | (a) Record them as pinned decisions (rejected: the ADR's own text forbids it, and pinning a value without a formal pin + security review + user sign-off is the fabrication the note exists to prevent). (b) Record them as settled "recommendations adopted" (rejected: "adopted" is a pin in prose clothing — it would make the value enforceable without the review the note requires). (c) Omit them entirely (rejected: then the four most consequential open values in the ADR have no home anywhere, and the next implementer reads the ADR and invents them — the failure `ADR-012` is the cautionary case for). (d) Answer them here (rejected: answering another lane's ADR body is out of scope, and each answer needs the formal pin + security review + user sign-off the note names). |
| 2026-10-20 | **The four `## Deferred` items are carried forward with owner AND revisit trigger, and are not answered.** | `ADR-036:129-134` records all four with both fields: moderation policy (product (PM) + security), independent provider visibility (architect + backend-lead), join-flow option taxonomy (product (PM) + backend-lead), directory entry caching and distribution (backend-lead). `docs/adr/TEMPLATE.md:54` requires owner + trigger for anything carried forward; the ADR already supplies both, so this ticket's job is to carry them forward unchanged rather than to invent answers. The deferral discipline is the same one `TKT-223` applied to `ADR-029`'s Deferred items: name the gap, name the owner, name the trigger, and leave the answer where it belongs. | (a) Answer any of the four here (rejected: each is another discipline's decision — moderation policy is product + security, the join-flow taxonomy is product + backend-lead — and answering it here would decide a question the ADR explicitly leaves open). (b) Drop them because the ADR already records them (rejected: the ADR's Deferred table is not a ticket, and an item with no ticket is an item whose trigger nobody watches). (c) Restate the owners without the triggers (rejected: `docs/adr/TEMPLATE.md:54` requires both, and a trigger is what makes a deferral recoverable rather than a silent drop). |
| 2026-10-20 | **The doc-integrity gate is NOT run by this slice; it is recorded as the QA lane's final gate.** | The brief forbids running `node scripts/gate-doc-integrity.mjs` here, and the reason is structural rather than procedural: it is the **final** gate of the QA pipeline (`docs/house-rules.md:115-116`) and it scans `docs/sessions` + `docs/tickets` corpus-wide (`scripts/gate-doc-integrity.mjs:1947-1952`), so running it before this slice has committed would audit a corpus this commit has not yet changed. The gate is scheduled in the Plan (step 6) with its owner (`devops-qa`) and its expected exit code, and the deferral is recorded in `## Audit` rather than left implicit. | (a) Run the gate here as a "read-only" check (rejected: the brief forbids it, and the gate's own scope makes a pre-commit run measure the wrong corpus). (b) Leave the gate unmentioned (rejected: then AC7's pass bar has no owner and no place, and the final gate is silently skipped — the `TKT-217` failure the gate exists to prevent). (c) Substitute another command for the gate (rejected: the gate is the specified final gate; a substitute would be a different check wearing its name). |

## Acceptance criteria

<!-- AC STANDARD (2xx+): each AC names ONE checkable outcome and carries its own pass bar —
  the exact command and the expected output/exit code. No AC may require a manual check or
  another ticket. -->

- [ ] **AC1 — this ticket's structure conforms to the template.** Pass bar: `grep -c '^## ' docs/tickets/TKT-284-adr036-tenant-directory.md` exits `0` and prints **≥ 11**; `grep -c '^<!-- Structure: docs/tickets/TEMPLATE.md' docs/tickets/TKT-284-adr036-tenant-directory.md` prints **1**; `grep -c '^- \*\*Type:\*\* docs$' docs/tickets/TKT-284-adr036-tenant-directory.md` prints **1**; `grep -c '^- \*\*Status:\*\* in-progress$' docs/tickets/TKT-284-adr036-tenant-directory.md` prints **1**; and `grep -c '^## Files touched (TKT-284)' docs/tickets/TKT-284-adr036-tenant-directory.md` prints **1**.
- [ ] **AC2 — the ticket's own header carries the fixed field order.** Pass bar: `grep -n '^- \*\*' docs/tickets/TKT-284-adr036-tenant-directory.md | head -8` prints, in order, the lines `Type:`, `Priority:`, `Tags:`, `Status:`, `Responsible agent:`, `Agents (lifecycle):`, `Created:`, `Linked sessions:` — i.e. the eight header fields with no field out of order and none missing.
- [ ] **AC3 — the ticket is indexed and the index mirrors the header.** Pass bar: `grep -c '^| \[TKT-284\](TKT-284-adr036-tenant-directory.md)' docs/tickets/README.md` prints **1**; `grep '^| \[TKT-284\]' docs/tickets/README.md` prints a row whose last five cells are `docs`, `architecture, security`, `in-progress`, `P3` in that order.
- [ ] **AC4 — the ADR's Review record shows the reviewers its tags and Audience name, and their verdicts (or a recorded, named blocker).** Pass bar: `grep -c '^| 2026-10-20 | architect (author) | Draft cut submitted' docs/adr/ADR-036-tenant-directory.md` prints **1** (the submission row the ADR carries at cut); `grep -cE '^\| 2026-10-[0-9]{2} \| (security|backend-lead|frontend-lead) \| (ACCEPT|REQUEST-CHANGES)' docs/adr/ADR-036-tenant-directory.md` prints **≥ 1** once the loop has returned a verdict; and if no verdict can be obtained, `grep -n 'blocker\|BLOCKED' docs/tickets/TKT-284-adr036-tenant-directory.md` prints the dated, named reason recorded in this ticket's `## Audit`.
- [ ] **AC5 — the ADR's `Status` reads exactly `reviewed` after promotion and never `accepted`.** Pass bar: `grep -c '^- \*\*Status:\*\* reviewed$' docs/adr/ADR-036-tenant-directory.md` prints **1**; `grep -c '^- \*\*Status:\*\* accepted$' docs/adr/ADR-036-tenant-directory.md` prints **0**.
- [ ] **AC6 — the four Recommendation notes are still flagged un-pinned.** Pass bar: `grep -c 'recommendation, not a pinned value' docs/adr/ADR-036-tenant-directory.md` prints **4**; `grep -c 'A formal pin + security review + user sign-off is required before this value is in force' docs/adr/ADR-036-tenant-directory.md` prints **4**; and `grep -c '^| [0-9] |' docs/adr/ADR-036-tenant-directory.md` prints **4** (the four Deferred rows).
- [ ] **AC7 — the doc-integrity gate is green and this slice touched only its own paths.** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`; `git show --stat HEAD` lists no path other than `docs/tickets/TKT-284-adr036-tenant-directory.md` and `docs/tickets/README.md`; `git show --format= --name-only HEAD` prints exactly those two paths.

## AC waivers

None. Every AC above is checkable mechanically and none depends on another ticket.

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-20 | project-manager (author/cutter) | Ticket cut: `TKT-284` + the `docs/tickets/README.md` index row | Cut the owning design-only ticket for `docs/adr/ADR-036-tenant-directory.md` and appended its index row at `docs/tickets/README.md:439`. Verified this pass by reading the ADR in full: `Status: draft` (`ADR-036:5`), `Date: 2026-10-20` (`:6`), `Tags: architecture, security` (`:7`), `Linked ticket: none` (`:8`), Review record = one author row and zero reviewer verdicts (`:147-149`), seven dated decision-log rows (`:151-161`), four un-pinned Recommendation notes (`:37-43`, `:45-51`, `:53-59`, `:85-91`) and four Deferred rows (`:127-134`). **No AC box is ticked by this row** — QA and the closer own AC verdicts. |
| 2026-10-20 | project-manager (author/cutter) | Gate-ownership disclosed, not inherited | The doc-integrity gate is **not run by this slice**: it is the final gate of the QA pipeline (`docs/house-rules.md:115-116`), it scans `docs/sessions` + `docs/tickets` corpus-wide (`scripts/gate-doc-integrity.mjs:1947-1952`), and running it before this commit lands would audit a corpus the commit has not yet changed. Scheduled in the Plan (step 6), owner `devops-qa`, expected exit `0` / `REGRESSION=0`. |
| _(pending)_ | `devops-qa` (the final, read-only gate) | `node scripts/gate-doc-integrity.mjs` | pending — runs after the author evidence and before close |
| _(pending)_ | QA (owner: testing + QA agents) | Scoped gates + AC verdicts | pending |
| _(pending)_ | closer (team lead) | All ACs verified + commit SHAs | pending |

## Risks / open questions

- **Blocking breadth is NOT measured, and no number is claimed.** This slice did not sweep the corpus for open tickets whose close bar is gated on ADR-036, so the P3 decision-log row's tie-break key (1) is **unmeasured**. Anyone needing it must run the sweep themselves — `grep -rl 'ADR-036' docs/tickets docs/adr docs/architecture` is the starting point — rather than read a figure out of this ticket. The ADR's own `- **Linked ticket:** none` line (`ADR-036:8`) is consistent with "no ticket yet names it", but consistency is not a count.
- **ADR-036 rests on an isolation model whose tenant-visibility clause a parallel lane corrected on the same day.** ADR-036 cites `rbac-rls.md:85-86` for "the schema IS the tenant boundary, not a `tenant_id` column" (`ADR-036:25`), and that clause is not the one that changed — `docs/sessions/2026-10-20.md:488` records the correction as retiring a **provider-chosen visibility predicate** in favour of a **derived** one (`membership ∧ status ∧ conditions`). **This ticket records the relationship as a named check, not a defect**: the review loop should confirm ADR-036's `public`-schema directory does not read the visibility predicate it was written before. Owner: `architect`, trigger: the review loop's first round.
- **ADR-036's `## Deferred` table names `product (PM)` as an owner, and this ticket cannot reach that owner.** The moderation policy (item 1) and the join-flow taxonomy (item 3) are both owned by `product (PM)` per `ADR-036:131`, `:133`. Recording the owner is all this ticket can do; the pin is the review loop's or the user's act, not this ticket's.
- **The `architecture` tag is functional but not in the ADR index's vocabulary list.** `docs/adr/README.md:17` lists `backend, frontend, database, devops, security, crypto, research, process, docs, dx, vision, design` — no `architecture` — while `docs/adr/TEMPLATE.md:4` includes it and existing ADRs carry it (`ADR-018`, `ADR-019`, `ADR-024`, `ADR-025`, `ADR-027`). This is the same discrepancy `TKT-223` recorded against `docs/adr/README.md:17`; it is **not fixed here** because `docs/adr/README.md` belongs to `architect` in this window. **Owner: `architect`; trigger: the next edit to that file.**
- **The review loop has no pass cap for ADRs, and that is a risk if a reviewer and the author disagree.** `docs/house-rules.md:37` distinguishes the two loops: the draft-ticket pre-flight caps at 10 passes, while "ADR review instead summons whatever agents its tags name (two or more) to unanimous ACCEPT with **no pass cap stated**". Three named reviewers (`ADR-036:9`) with no cap means a single non-author disagreement can run indefinitely. Recorded, not resolved: the escalation route is the Supervisor, and this ticket does not invent a cap.
- **`frontend-lead` is named a reviewer on the ADR's own terms (`ADR-036:9`), but the tags name only `architecture`/`security`.** `docs/adr/README.md:10` routes review by tag; the ADR's header adds `backend-lead` and `frontend-lead` "because they own parts". This ticket takes the ADR's named set as the review loop's reviewers and records the discrepancy rather than silently dropping a reviewer — dropping `frontend-lead` would remove the only reviewer who owns the directory browsing UI (`ADR-036:19`).

## References

- [`docs/adr/ADR-036-tenant-directory.md`](../adr/ADR-036-tenant-directory.md) — the artifact this ticket owns (`- **Status:** draft` at `:5`; `Linked ticket: none` at `:8`)
- [`docs/adr/README.md`](../adr/README.md) — the binding review loop (`:7-13`) and the tag vocabulary (`:17`)
- [`docs/adr/TEMPLATE.md`](../adr/TEMPLATE.md) — ADR structure (`:4` tags incl. `architecture`; `:6` the required `Linked ticket:` field; `:54` Deferred owner + trigger)
- [`docs/tickets/TEMPLATE.md`](./TEMPLATE.md) — this ticket's structure source (`:56-60` design-only exemption; `:76-78` header order; `:170-186` QA + close-out; `:213-228` AC standard)
- [`docs/tickets/TKT-229-notification-subsystem-adr.md`](./TKT-229-notification-subsystem-adr.md) — the direct precedent: an ADR-owning design-only docs ticket
- [`docs/tickets/TKT-223-settlement-merchant-of-record-adr.md`](./TKT-223-settlement-merchant-of-record-adr.md) — the second precedent, with the same P3 band and the same `in-progress` status reasoning
- [`docs/tickets/README.md`](./README.md) — the ticket index (status lifecycle at `:3`; priority bands at `:35-47`; index `Priority` column at `:55`)
- [`docs/sessions/2026-10-20.md`](./sessions/2026-10-20.md) — the same-day session record of the derived-visibility correction this ticket's Risks section names

## Files touched (TKT-284)

- `docs/tickets/TKT-284-adr036-tenant-directory.md` — created; the owning design-only ticket for ADR-036. Commit: `Refs: TKT-284`.
- `docs/tickets/README.md` — appended one index row for TKT-284 (`:439`). Commit: `Refs: TKT-284`.

No code changes: this is a design artifact, and `docs/adr/ADR-036-tenant-directory.md` and `docs/adr/README.md` are **not** touched by this ticket.
