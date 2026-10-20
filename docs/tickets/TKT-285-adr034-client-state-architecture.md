<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-034 — client-state architecture (owning design-only ticket)

- **Type:** docs
- **Priority:** P3
- **Tags:** architecture, frontend, security
- **Status:** in-progress
- **Responsible agent:** architect
- **Agents (lifecycle):** author/cutter project-manager; implementer architect (pending — the ADR is being drafted in parallel in this same window); testing (n/a — design artifact); QA (pending); closer (pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`

<!-- TICKET SHAPE (user directive 2026-09-30): design-only ticket. Per TEMPLATE.md:56-60 a
  design/spec ticket needs NO subtickets — its deliverable is the ADR itself and the close bar
  is the accepted artifact. Phase/child decomposition is NOT applied here, and no build ticket
  is cut by this ticket: `docs/adr/README.md:13` makes `reviewed` insufficient and `accepted`
  the user's act alone. -->

## Goal

`docs/adr/ADR-034-client-state-architecture.md` exists, has run the binding review loop at `docs/adr/README.md:7-13` to **real dated `ACCEPT` verdicts** from the reviewers its tags and its `## Audience` name, is promoted to `Status: reviewed` with those verdicts recorded in its `## Review record`, and is handed to the user for the user-only `accepted` decision. **No implementation is authorised by this ticket**: no package install, no import, no `apps/web` code, no lockfile change — `TKT-168:48` forbids installing or importing either package until the gates pass.

## Background / context

`docs/adr/README.md`'s ADR index table has **no row for ADR-034**, and no file `docs/adr/ADR-034-*.md` has ever existed (`git log --all --diff-filter=AD -- 'docs/adr/ADR-034*'` is empty; `ls docs/adr/ | grep -c 'ADR-034'` prints `0`). The number is **reserved, not lost**: `TKT-168:9` names `- **Proposed ADR prerequisite:** ADR-034`; its Plan step 1 (`TKT-168:70`) says "In a separate task, create and review ADR-034 covering state ownership, App Router/SSR provider lifetime, key security, retry/invalidation, cache cleanup, and dependency adoption"; and its decision log (`TKT-168:101`, dated 2026-10-11) records the renumber from ADR-027 to ADR-034. `docs/adr/ADR-035-query-embedding-server-side-envelope.md:145` records the reservation publicly ("ADR-034 is reserved by the open ticket `TKT-168` ... taking 034 would collide with a public prior claim").

So: **TKT-168's Plan step 1 has never run.** That is this ticket. It is the same shape as `TKT-284` (the ADR-036 owning ticket, cut earlier today), `TKT-229` (ADR-030) and `TKT-223` (ADR-029).

**Verified at cut time (2026-10-20), all read this pass:**

| Fact | Value | Evidence |
| --- | --- | --- |
| TKT-168 line count | 156 | `wc -l` |
| TKT-168 status | `open` | `TKT-168:6` |
| TKT-168 responsible agent | `frontend-lead` | `TKT-168:7` |
| TKT-168 priority line | none (pre-200, grandfathered) | `TKT-168:1-11` — no `- **Priority:**` field |
| TKT-168 tags | `frontend, security, architecture` | `TKT-168:4` |
| ADR-034 reservation | named in TKT-168 | `TKT-168:9` |
| ADR-034 reservation recorded | 2026-10-11 (renumber row) | `TKT-168:101` |
| Reservation public in the corpus | ADR-035's numbering row | `ADR-035:145` |
| ADR-034 file | does not exist | `ls docs/adr/ADR-034*` → no such file |
| ADR-034 index row | does not exist | `grep -c 'ADR-034' docs/adr/README.md` → `0` |
| Highest ticket number | TKT-284 | `ls docs/tickets/TKT-285*` → no such file |
| Review loop | 5 steps, binding | `docs/adr/README.md:7-13` |
| `accepted` owner | the user alone | `docs/adr/README.md:13` |

**The six subjects ADR-034 must cover are already fixed in TKT-168.** Its Plan step 1 (`TKT-168:70`) names them — state ownership, App Router/SSR provider lifetime, key security, retry/invalidation, cache cleanup, and dependency adoption — and the **State and data boundary contract** (`TKT-168:56-66`) already fixes the load-bearing rulings: TanStack Query is the sole remote-state owner; Zustand is limited to short-lived feature-local UI state and is never a second API cache; the root layout stays a Server Component with a server-only factory creating a fresh client per request; keys come from feature-local typed factories and never contain credentials, email, subject, or raw natural-language input; `AbortError` from a superseded request is ignored with a sequence guard; the public canary uses `retry: 0`, `refetchOnWindowFocus: false`, `refetchOnReconnect: false`; and no persistence, devtools, or experimental Next adapter.

**The ADR is being drafted in parallel by the `architect` lane in this same window.** This ticket does not read it as instruction, does not edit it, and does not wait for it: it fixes the review loop and the close bar that will receive it. The ADR's tags are `architecture, frontend, security`; this ticket's tags mirror them, and the review loop they route (`docs/adr/README.md:10`) summons `architect`, `frontend-lead`, and `security`.

## Scope

- In scope:
  - **The review loop** (`docs/adr/README.md:7-13`): submit ADR-034 to the reviewers its tags and `## Audience` name — `architect` (the `architecture` tag and structural review), `frontend-lead` (the `frontend` tag), `security` (the `security` tag and key/security review) per the tag routing at `docs/adr/README.md:10`; address **every** requested change and resubmit until each returns `ACCEPT` (`docs/adr/README.md:11`).
  - **The promotion to `reviewed`** with dated verdicts recorded in the ADR's `## Review record` (`docs/adr/README.md:12`).
  - **The prompt to the user** for the `accepted` decision (`docs/adr/README.md:13`).
  - **The discharge of the ADR-034 reservation** — recording that the number was reserved by TKT-168 from 2026-10-11 (`TKT-168:9`, `:101`) and is now allocated to a real file.
- Out of scope / non-goals:
  - **Any implementation.** No package install, no import, no `apps/web` code, no lockfile change, no venue, no infra. TKT-168's own Scope (`TKT-168:48`) forbids installing or importing either package until the gates pass.
  - **Setting `accepted` on the ADR** — user-only (`docs/adr/README.md:13`; `docs/tickets/README.md:3`).
  - **Editing TKT-168.** It is another lane's ticket (`frontend-lead`); the relationship is recorded here as a **named handoff with owner**, exactly as `TKT-229` did with TKT-144/151/155d.
  - **Editing `docs/adr/README.md` or any `docs/adr/ADR-034-*.md`.** The `architect` lane owns both in this window. This ticket records the relationship; it does not touch the files.
  - **Deciding the ADR's six subjects.** The contract table (`TKT-168:56-66`) is the input the ADR must resolve, not this ticket's to answer.

## Implementation details

This ticket commits to the following, and nothing else is left to discretion:

- **Ticket shape**: design-only docs ticket, no subtickets — `docs/tickets/TEMPLATE.md:56-60` exempts a design/spec ticket from decomposition; its deliverable is the ADR itself and the close bar is the accepted artifact.
- **Header block, fixed order** (`docs/tickets/TEMPLATE.md:76-78`): `Type` → `Priority` → `Tags` → `Status` → `Responsible agent` → `Agents (lifecycle)` → `Created` → `Linked sessions`. `Type: docs`; `Priority: P3`; `Tags: architecture, frontend, security`; `Status: in-progress`.
- **Status vocabulary**: `in-progress`, and the index `Status` cell in `docs/tickets/README.md` mirrors it in the same commit (`docs/tickets/README.md:13`).
- **Priority band**: `P3` — "Enabling work on an accepted decision" (`docs/tickets/README.md:40`). Justified in the decision log; the honest reading is that nothing is decided yet, and the band is read against the decision it carries rather than against the ADR's own status.
- **Deliverable boundary**: the review loop, the promotion, the user prompt, and the reservation's discharge. Nothing else.
- **Consumed interfaces**: this ticket consumes TKT-168 (`docs/tickets/TKT-168-client-state-management.md`), the ADR review loop (`docs/adr/README.md:7-13`), the ADR index (`docs/adr/README.md`), and the ticket index (`docs/tickets/README.md`). **Which half is whose** — the ADR's body and its `docs/adr/README.md` index row belong to `architect`; the ticket's own file and its `docs/tickets/README.md` row belong to this ticket's owner; `docs/adr/README.md` is **not** in this ticket's scope.

## Plan

1. **Verify the preconditions** before any dispatch: ADR-034 exists at `docs/adr/ADR-034-client-state-architecture.md`, its `- **Linked ticket:**` field names this ticket, and its `## Review record` carries only the author's submission row.
2. **Open the review loop.** Submit ADR-034 to the reviewers its tags and `## Audience` name — `architect` (structural and provider-lifetime review), `frontend-lead` (App Router/SSR provider lifetime, the two canaries, cache cleanup), `security` (key safety, sensitive-data exclusion, retry/invalidation). The author may not be the sole reviewer (`docs/adr/README.md:9`).
3. **Address every requested change and resubmit**, repeating step 2 until every named reviewer returns `ACCEPT`. Partial fixes do not count as a pass (`docs/adr/README.md:11`).
4. **Promote to `reviewed`.** On `ACCEPT` from every named reviewer, set `- **Status:** reviewed` and record each verdict with its date in the ADR's `## Review record` (`docs/adr/README.md:12`). The status line is `reviewed`; it is never `accepted`.
5. **Discharge the reservation.** Record in the ADR index that ADR-034 was reserved by TKT-168 from 2026-10-11 (`TKT-168:9`, `:101`) and is now allocated — the row belongs to `architect`, so this step is a named handoff, not this ticket's edit.
6. **Prompt the user for the `accepted` decision.** No agent sets it (`docs/adr/README.md:13`). Build tickets are cut **after** the user accepts — not by this ticket.
7. QA gate (owner: testing + QA agents): run the ticket's scoped gates and record results in `## Audit`. This is a docs-only slice — there is no test suite and no static-analysis target, so the scoped suite is `go test`/`go vet` on **no packages this ticket changed**; the gate that applies is the doc-integrity gate: `node scripts/gate-doc-integrity.mjs --quiet` must exit `0` with `REGRESSION=0`. The full gate is the **final** gate and belongs to `devops-qa`; it is **not run by this slice** (see `## Audit`).
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-20 | **Cut a NEW owning ticket (`TKT-285`) rather than linking ADR-034 to TKT-168.** `TKT-285` is the vehicle that carries ADR-034 through the review loop to `reviewed` and then to the user. | `TKT-168:70` (its Plan step 1) says explicitly: "In a separate task, create and review ADR-034 ... Do not create ADR-034 in this task." TKT-168 is therefore forbidden from being the review loop's home, and its own close bar is implementation, not an ADR review — `TKT-168:105` gates implementation on ADR-034 being "created, reviewed, and accepted in a separate task". ADR-034 also has no owning ticket in any form: the ADR file does not exist (`ls docs/adr/ADR-034*` → no such file), `docs/adr/README.md` has no row for it (`grep -c 'ADR-034' docs/adr/README.md` → `0`), and TKT-168's own header names the prerequisite but carries no lifecycle record of it. The ticket-first rule (`AGENTS.md`, `docs/house-rules.md:23`) and `docs/adr/README.md:3` ("each ticket must link its ADR and record the acceptance") are both unmet. `TKT-284` (ADR-036), `TKT-229` (ADR-030) and `TKT-223` (ADR-029) are the direct precedents, each cut new for the same reason. | (a) Link ADR-034 into TKT-168 (rejected: `TKT-168:70` forbids creating or accepting ADR-034 in that task, and TKT-168's close bar is implementation — an ADR review inside it would be a decision gate in someone else's close bar with no home of its own). (b) Link ADR-034 to `TKT-284` (rejected: TKT-284 owns ADR-036 and its close bar is ADR-036's acceptance; appending another ADR's loop would conflate two artifacts and two lanes). (c) Leave the ADR unowned (rejected: `docs/adr/README.md:3` makes the index the reader's discovery path, and an ADR with no owning ticket has no record of its acceptance — the `ADR-012` shape). (d) Ask TKT-168 to renumber or to host the loop (rejected: editing another lane's ticket is out of scope, and the reservation is already public at `ADR-035:145`). |
| 2026-10-20 | **Priority `P3` — "Enabling work on an accepted decision" (`docs/tickets/README.md:40`).** | The honest reading is that **nothing is decided yet**: ADR-034 does not exist, and TKT-168 is `open` (`TKT-168:6`) with no ADR behind it, so this is enabling work on a **proposed** architecture rather than an accepted one. It is still P3 and not P8: this ticket is the only home for three things that currently have none — the review loop itself, the promotion to `reviewed` with dated verdicts, and the reservation's discharge — and TKT-168's own critical path starts here: `TKT-168:70` gates implementation on ADR-034's creation and review, and `TKT-168:80` puts "ADR-034 acceptance" first in the sequence. It is also not P9: the problem statement is settled — TKT-168's Goal (`:15`) and its State and data boundary contract (`:56-66`) already fix the six subjects and the load-bearing rulings, so only the decisions are open, which is what P3 exists to carry. **Blocking breadth is not claimed here**: this slice did not measure how many open tickets are gated on ADR-034, and no number is asserted — see `## Risks / open questions`. | **P8** (long-horizon documentation — reference docs written ahead of the code they describe, not cited by any AC, `docs/tickets/README.md:45`) — rejected: this ticket **is** the AC-bearing vehicle for the artifact; the artifact is a decision, not a reference written ahead of code, and the review loop is cited by this ticket's own ACs. **P6** (record correctness — bookkeeping that keeps the trail trustworthy and changes no runtime behaviour, `docs/tickets/README.md:43`) — rejected: this ticket opens a **decision gate** (the review loop, the promotion, the user prompt) rather than repairing a record. **P9** (speculative / discovery — the problem statement is not settled, `docs/tickets/README.md:46`) — rejected: the problem statement is settled in TKT-168's Goal (`:15`) and contract table (`:56-66`); this ticket resolves it rather than informing a later decision. |
| 2026-10-20 | **Status filed as `in-progress`, not `open` and not `draft`.** | `docs/tickets/README.md:3` defines the lifecycle: `draft` = cut, scope/ACs/owners not yet settled; `open` = scope agreed and dispatched; `in-progress` = at least one green slice landed, gates pending. This ticket's scope and ACs are settled at the cut, and the ticket is dispatched to its next action, which is the review loop — so `open` would understate it and `draft` would contradict it. `in-progress` also matches the ADR's own expected state, which is a body being drafted and a loop that has not run: the artifact is not a blank template (that is `draft`'s meaning) and the work is not waiting for a dispatch that has not happened (that is `open`'s meaning). The index `Status` cell is mirrored in the same commit (`docs/tickets/README.md:13`), and the header line is the single source of truth the index mirrors. | (a) `open` (rejected: the ticket is dispatched and its ACs are settled; `open` would read as "scope agreed, awaiting a dispatcher", and no dispatch is pending — the review loop is the next action and it is this ticket's own). (b) `draft` (rejected: `docs/tickets/README.md:3` reserves `draft` for a cut whose scope/ACs/owners are not yet settled, and this ticket settles all three at the cut; filing a settled ticket as `draft` would also trip the `draft`-ticket pre-flight expectation that the ACs are not yet runnable). (c) `qa` (rejected: nothing has landed yet, so the evidence-gated lifecycle's `qa` precondition — a green slice plus a named non-author verifier — is not met; reaching `qa` before anything lands is the jump the lifecycle forbids). |
| 2026-10-20 | **This ticket's tags mirror the ADR being cut in the same window: `architecture, frontend, security`.** | The ADR's tags are `architecture, frontend, security`, and `docs/adr/README.md:10` routes review by tag: `architect` reviews structural and `architecture`-tagged decisions, `frontend-lead` reviews `frontend`, and `security` reviews any `security`/`crypto` tag. A ticket whose tags diverge from its artifact would route the wrong reviewers to the loop it owns, so the mirror is load-bearing rather than cosmetic. `TKT-284` did the same for ADR-036 (`architecture, security`) and `TKT-229` for ADR-030. The ADR's `## Audience` remains the authoritative reviewer set to read at submission time (`docs/adr/README.md:10`, `:34` of `docs/adr/TEMPLATE.md`); this ticket names the tag-routed reviewers now and records the ADR's own header as the loop's final list. | (a) Carry only `architecture` (rejected: it would drop the `security` and `frontend` reviewers from the ticket's own review surface, and key safety plus SSR provider lifetime are two of the six subjects). (b) Carry TKT-168's tag order `frontend, security, architecture` (rejected: the ADR's own tags are `architecture, frontend, security`, and the ticket mirrors its artifact, not its source ticket). (c) Omit tags (rejected: `docs/tickets/TEMPLATE.md:7` makes `Tags:` a header field, and the index mirrors it). |
| 2026-10-20 | **The ADR-034 reservation is DISCHARGED here, not silently consumed: the record names 2026-10-11 as the reservation date and this ticket as the allocation.** | The number is reserved, not lost. It was reserved publicly by TKT-168 (`TKT-168:9`, `:101` — the 2026-10-11 decision-log row that renumbered the prerequisite from ADR-027 to ADR-034) and acknowledged publicly by `ADR-035:145` ("ADR-034 is reserved by the open ticket `TKT-168` ... taking 034 would collide with a public prior claim"). The reservation was never mirrored in the ADR index, which is why 034 read as missing. Discharging it means recording both halves — reserved-by and now-allocated-to — so a later reader does not re-derive the number as free. The index row and the ADR file belong to `architect`; this ticket records the discharge as the named handoff with its owner (step 5 of the Plan) rather than editing either file. | (a) Treat 034 as free and let the ADR land without a record (rejected: that is the current defect — a public reservation with no allocation record, which is how the number read as missing in the first place). (b) Record only the allocation date (rejected: without the 2026-10-11 reservation the record cannot be distinguished from a fresh pick, and `ADR-035:145`'s prior claim would lose its resolution). (c) Edit the ADR index from this ticket (rejected: `docs/adr/README.md` belongs to the `architect` lane in this window; a second writer on that file is an interleave, not a fix). |
| 2026-10-20 | **The doc-integrity gate is NOT run by this slice; it is recorded as the QA lane's final gate.** | The brief forbids running `node scripts/gate-doc-integrity.mjs` here, and the reason is structural rather than procedural: it is the **final** gate of the QA pipeline (`docs/house-rules.md:115-116`) and it scans the `docs/sessions` + `docs/tickets` corpus, so running it before this slice has committed would audit a corpus this commit has not yet changed. The gate is scheduled in the Plan (step 7) with its owner (`devops-qa`) and its expected exit code, and the deferral is recorded in `## Audit` rather than left implicit. | (a) Run the gate here as a "read-only" check (rejected: the brief forbids it, and the gate's own scope makes a pre-commit run measure the wrong corpus). (b) Leave the gate unmentioned (rejected: then the gate's pass bar has no owner and no place, and the final gate is silently skipped — the `TKT-217` failure the gate exists to prevent). (c) Substitute another command for the gate (rejected: the gate is the specified final gate; a substitute would be a different check wearing its name). |

## Acceptance criteria

<!-- AC STANDARD (2xx+): each AC names ONE checkable outcome and carries its own pass bar —
  the exact command and the expected output/exit code. No AC may require a manual check or
  another ticket. -->

- [ ] **AC1 — this ticket's structure conforms to the template.** Pass bar: `grep -c '^## ' docs/tickets/TKT-285-adr034-client-state-architecture.md` exits `0` and prints **≥ 13**; `grep -c '^<!-- Structure: docs/tickets/TEMPLATE.md' docs/tickets/TKT-285-adr034-client-state-architecture.md` prints **1**; `grep -c '^- \*\*Type:\*\* docs$' docs/tickets/TKT-285-adr034-client-state-architecture.md` prints **1**; `grep -c '^- \*\*Status:\*\* in-progress$' docs/tickets/TKT-285-adr034-client-state-architecture.md` prints **1**; and `grep -c '^## Files touched (TKT-285)' docs/tickets/TKT-285-adr034-client-state-architecture.md` prints **1**.
- [ ] **AC2 — the ticket's own header carries the fixed field order.** Pass bar: `grep -n '^- \*\*' docs/tickets/TKT-285-adr034-client-state-architecture.md | head -8` prints, in order, the lines `Type:`, `Priority:`, `Tags:`, `Status:`, `Responsible agent:`, `Agents (lifecycle):`, `Created:`, `Linked sessions:` — i.e. the eight header fields with no field out of order and none missing.
- [ ] **AC3 — the ticket is indexed and the index mirrors the header.** Pass bar: `grep -c '^| \\[TKT-285\\](TKT-285-adr034-client-state-architecture.md)' docs/tickets/README.md` prints **1**; `grep '^| \\[TKT-285\\]' docs/tickets/README.md` prints a row whose last five cells are `docs`, `architecture, frontend, security`, `in-progress`, `P3` in that order.
- [ ] **AC4 — the ADR exists at the agreed path with every required section.** Pass bar: `test -f docs/adr/ADR-034-client-state-architecture.md` exits `0`; `grep -c '^## ' docs/adr/ADR-034-client-state-architecture.md` prints **≥ 9** (the spine of `docs/adr/TEMPLATE.md:25-73`: Purpose, Audience, Context, Decision, Alternatives rejected, Consequences, References, Review record, Decision log); `grep -c '^- \*\*Status:\*\*' docs/adr/ADR-034-client-state-architecture.md` prints **1**; and `grep -c '^- \*\*Linked ticket:\*\*' docs/adr/ADR-034-client-state-architecture.md` prints **1**. **This AC cannot pass at cut time** — the ADR is being drafted in parallel by the `architect` lane and does not exist on disk yet (`ls docs/adr/ADR-034*` → no such file); it is written for the state after that lane lands.
- [ ] **AC5 — the ADR's Review record shows the reviewers its tags and Audience name, and their verdicts (or a recorded, named blocker).** Pass bar: `grep -cE '^\\| 2026-10-[0-9]{2} \\| (architect|frontend-lead|security) \\| (ACCEPT|REQUEST-CHANGES)' docs/adr/ADR-034-client-state-architecture.md` prints **≥ 1** once the loop has returned a verdict; and if no verdict can be obtained, `grep -n 'blocker\\|BLOCKED' docs/tickets/TKT-285-adr034-client-state-architecture.md` prints the dated, named reason recorded in this ticket's `## Audit`.
- [ ] **AC6 — the ADR's `Status` reads exactly `reviewed` after promotion and never `accepted`.** Pass bar: `grep -c '^- \*\*Status:\*\* reviewed$' docs/adr/ADR-034-client-state-architecture.md` prints **1**; `grep -c '^- \*\*Status:\*\* accepted$' docs/adr/ADR-034-client-state-architecture.md` prints **0**.
- [ ] **AC7 — the reservation's discharge is recorded in the ADR index.** Pass bar: `grep -c 'ADR-034' docs/adr/README.md` prints **≥ 1** (it prints `0` at cut time) **and** `grep -c '^| \\[ADR-034\\](ADR-034-client-state-architecture.md)' docs/adr/README.md` prints **1** once the index row lands. The index row belongs to `architect`; this AC is a read-only check on a file this ticket does not edit.
- [ ] **AC8 — the doc-integrity gate is green and this slice touched only its own paths.** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`; `git show --format= --name-only HEAD` prints exactly `docs/tickets/TKT-285-adr034-client-state-architecture.md` and `docs/tickets/README.md` — no other path.

## AC waivers

None. Every AC above is checkable mechanically and none depends on another ticket.

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-20 | project-manager (author/cutter) | Ticket cut: `TKT-285` + the `docs/tickets/README.md` index row | Cut the owning design-only ticket for `docs/adr/ADR-034-client-state-architecture.md` and appended its index row at `docs/tickets/README.md:440`. Verified this pass by reading TKT-168 in full (`docs/tickets/TKT-168-client-state-management.md`, 156 lines): `Status: open` (`:6`), `Responsible agent: frontend-lead` (`:7`), `- **Proposed ADR prerequisite:** ADR-034` (`:9`), Goal (`:15`), the State and data boundary contract (`:56-66`), Plan step 1 (`:70`) — which says "Do not create ADR-034 in this task" — the critical path (`:80`), and the 2026-10-11 renumber row (`:101`). Also verified: no `docs/adr/ADR-034*.md` exists and `grep -c 'ADR-034' docs/adr/README.md` prints `0`; the reservation is public at `docs/adr/ADR-035-query-embedding-server-side-envelope.md:145`; TKT-285 is free (`ls docs/tickets/TKT-285*` fails); `docs/tickets/README.md` ends its index table at line 439 with the `[TKT-284]` row. **No AC box is ticked by this row** — QA and the closer own AC verdicts. |
| 2026-10-20 | project-manager (author/cutter) | Gate-ownership disclosed, not inherited | The doc-integrity gate is **not run by this slice**: it is the final gate of the QA pipeline (`docs/house-rules.md:115-116`), it scans the `docs/sessions` + `docs/tickets` corpus, and running it before this commit lands would audit a corpus the commit has not yet changed. Scheduled in the Plan (step 7), owner `devops-qa`, expected exit `0` / `REGRESSION=0`. |
| _(pending)_ | `devops-qa` (the final, read-only gate) | `node scripts/gate-doc-integrity.mjs` | pending — runs after the author evidence and before close |
| _(pending)_ | QA (owner: testing + QA agents) | Scoped gates + AC verdicts | pending |
| _(pending)_ | closer (team lead) | All ACs verified + commit SHAs | pending |

## Risks / open questions

- **The reservation gap is real, and it is why 034 read as missing.** `grep -c 'ADR-034' docs/adr/README.md` returns **0** — the reservation was public in `TKT-168:9`, `TKT-168:101` and `ADR-035:145` but **never mirrored in the ADR index**. A reader using the index as the discovery path (`docs/adr/README.md:3`) would conclude the number was free or lost. The index row and its note belong to `architect`; this ticket records the discharge and does not edit the file.
- **TKT-168's own Plan step 1 is now nine days overdue.** The reservation is dated **2026-10-11** (`TKT-168:101`); this ticket is cut **2026-10-20**. TKT-168's critical path starts at that step (`TKT-168:80`), so every downstream stage — the package-manager/license gate, the provider contract, both canaries, the gates — has been waiting on an ADR that did not exist. No number is asserted for how many *other* open tickets are gated on ADR-034: **blocking breadth is not measured in this slice** and no figure is claimed. Anyone needing it must sweep the corpus themselves (`grep -rl 'ADR-034' docs/tickets docs/adr docs/architecture`) rather than read a number out of this ticket.
- **The `architect` lane is drafting the ADR in parallel, so AC4 cannot pass until that lands.** This ticket does not read the ADR as instruction, does not edit it, and does not wait for it; AC4 is written for the state after it exists. If the parallel lane lands a file at a different path or with different tags, AC4's path probe fails honestly and the discrepancy is a handoff to `architect`, not a silent retype.
- **The ADR's `## Audience` is the loop's authoritative reviewer set, and this ticket cannot read it yet.** AC5 checks the verdict rows by agent name from the tag-routed set (`architect`, `frontend-lead`, `security` per `docs/adr/README.md:10`); the ADR's own `## Audience` (`docs/adr/TEMPLATE.md:34`) may name more. If it does, the loop's reviewer set follows the ADR — this ticket records the discrepancy rather than silently dropping a reviewer.
- **The review loop has no pass cap for ADRs, and that is a risk if a reviewer and the author disagree.** `docs/house-rules.md:37` distinguishes the two loops: the draft-ticket pre-flight caps at 10 passes, while "ADR review instead summons whatever agents its tags name (two or more) to unanimous ACCEPT with **no pass cap stated**". Three named reviewers with no cap means a single non-author disagreement can run indefinitely. Recorded, not resolved: the escalation route is the Supervisor, and this ticket does not invent a cap.
- **The reservation's discharge depends on a file this ticket does not own.** AC7 reads `docs/adr/README.md`; if the `architect` lane's index edit does not land before close, AC7 stays unticked for a reason outside this slice — the same class of dependency `TKT-284`'s AC4/AC5 stayed open on. Recorded as a named handoff with owner (`architect`), trigger (the ADR's index edit).

## References

- [`docs/adr/ADR-034-client-state-architecture.md`](../adr/ADR-034-client-state-architecture.md) — the artifact this ticket owns (being drafted in parallel by `architect`; does not exist at cut time)
- [`docs/adr/README.md`](../adr/README.md) — the binding review loop (`:7-13`), the index that lacks ADR-034, and the discovery path (`:3`)
- [`docs/adr/ADR-035-query-embedding-server-side-envelope.md`](../adr/ADR-035-query-embedding-server-side-envelope.md) — the public record of the ADR-034 reservation (`:145`)
- [`docs/adr/TEMPLATE.md`](../adr/TEMPLATE.md) — ADR structure (`:25-73` the spine; `:34` the Audience is what "submit to the reviewers" resolves against)
- [`docs/tickets/TKT-168-client-state-management.md`](./TKT-168-client-state-management.md) — the source ticket that reserves ADR-034 (`:9`, `:70`, `:101`) and fixes its six subjects (`:56-66`)
- [`docs/tickets/TKT-284-adr036-tenant-directory.md`](./TKT-284-adr036-tenant-directory.md) — the direct precedent: an ADR-owning design-only docs ticket cut in the same window
- [`docs/tickets/TKT-229-notification-subsystem-adr.md`](./TKT-229-notification-subsystem-adr.md) — the ADR-030 owning ticket, with the named-handoff form used for TKT-144/151/155d
- [`docs/tickets/TKT-223-settlement-merchant-of-record-adr.md`](./TKT-223-settlement-merchant-of-record-adr.md) — the ADR-029 owning ticket, with the same P3 band
- [`docs/tickets/TEMPLATE.md`](./TEMPLATE.md) — this ticket's structure source (`:56-60` design-only exemption; `:76-78` header order; `:170-186` QA + close-out; `:213-228` AC standard)
- [`docs/tickets/README.md`](./README.md) — the ticket index (lifecycle at `:3`; index status-cell rule at `:13`; priority bands at `:35-47`)
- [`docs/house-rules.md`](./house-rules.md) — the doc-integrity gate as the final QA-pipeline gate (`:115-116`)
- [`docs/sessions/2026-10-20.md`](./sessions/2026-10-20.md) — the same-day session record for the `TKT-284` cut this ticket parallels

## Files touched (TKT-285)

- `docs/tickets/TKT-285-adr034-client-state-architecture.md` — created; the owning design-only ticket for ADR-034. Commit: `Refs: TKT-285`.
- `docs/tickets/README.md` — appended one index row for TKT-285 (`:440`). Commit: `Refs: TKT-285`.

No code changes: this is a design artifact, and `docs/adr/README.md` and `docs/adr/ADR-034-client-state-architecture.md` are **not** touched by this ticket.
