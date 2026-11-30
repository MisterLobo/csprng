# Ticket: Ticket priority levels (P0–P10) + 200-and-up backfill

- **Type:** patch
- **Priority:** P7
- **Tags:** process, docs
- **Status:** done — all 7 ACs ticked with pasted command output; `1f7bb280` carries the rule docs, the 15-file 200+ sweep, this ticket, and the index (band table + `Priority` column + 16 cells). Close verified by the team lead on the committed tree; this close is a follow-up commit recorded after the fact.
- **Responsible agent:** general (backfill sweep runner — mechanical cross-lane header insert, no lane judgement required; cross-lane sweep precedent: TKT-203)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-10-03); general (implementer); closer (team lead)
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`
- **Authority:** user directive 2026-10-03 — "new rule: tickets must have indication of priority level with P0 being highest to P10 lowest. backfill down to 200 and up only". This is a process/docs change, so ticket-first applies: no "user said just do it" exception is claimed (AGENTS.md ticket-first workflow) — a ticket exists (this file). Read as: (a) every ticket carries a priority on a P0..P10 scale, P0 highest / P10 lowest; (b) backfill into 200 and above only; 001–199 are grandfathered and MUST NOT gain the field.

## Goal

Every ticket numbered 200 and above carries exactly one `- **Priority:** P<N>` header line on a
P0..P10 scale (P0 highest, P10 lowest), the field and its rule are stated in `docs/tickets/TEMPLATE.md`
and in the three canonical rule docs, and pre-200 tickets are left byte-untouched and explicitly
grandfathered — so selection among open work is ordered by a recorded level instead of by file order.

## Background / context

- **The corpus carries zero priorities today.** Before this ticket existed,
  `grep -c -- '\*\*Priority' docs/tickets/*.md | grep -v ':0$' | wc -l` → `0` across all 223
  pre-existing ticket files (224 with this one); at creation the only file with a `Priority` line is
  this one. The header block in `docs/tickets/TEMPLATE.md` carried Type / Tags / Status / Responsible
  agent / Created / Linked sessions and no ordering field at all, so "what do I work on next" was
  answered by `ls` order.
- **The corpus already spends the bare tokens `P0`/`P1` on two other senses** (evidence in
  Verification): (i) provider-journey step codes — `docs/design/glossary.md:62`
  (`Journey step codes (\`T1\`, \`P0\`, \`P1\`, \`C1–C3\`, \`T1–T4\`)`),
  `docs/design/front-door/README.md:21` (`P0 · branch select (TKT-050)`), carried in
  TKT-096:17 (`P0–P3 provider, C1–C4 client`) and TKT-097:59 (the T/P/C scheme originates in
  TKT-044); (ii) ADR invariant severity — TKT-070:129/:215 `P0 invariant (auth.md §2)`. A new priority
  field reusing those tokens therefore needs an explicit "the header is the only place the token means
  ticket priority" note, or readers will collide the senses.
- **200+ is where live work is.** 200–208d are the current wave (HEAD-red bugfixes, rate-limit
  dimensions, session-connect, PII rows). 001–199 are closed or long-settled records whose headers are
  cited by other tickets' decision logs (e.g. TKT-205 names TKT-147/TKT-153/TKT-142 line numbers;
  TKT-203 swept all 212 pre-existing files for table integrity). Backfilling them is churn with no
  triage value — see Decision log row 2.
- **TKT-203 is the structural precedent**: a process-rule change (per-team doc-agent ownership of
  ticket integrity) that landed as `Type: patch`, tags `docs, process`, `Status: in-progress`, with
  the corpus sweep as the body. This ticket mirrors that shape.

## Scope

- In scope:
  - `docs/tickets/TEMPLATE.md` — the new field + one binding directive comment (PM; landed at
    creation, see Plan step 1).
  - `AGENTS.md`, `docs/house-rules.md`, `docs/dos-and-donts.md` — one statement of the rule each
    (PM; landed at creation, Plan step 2).
  - The 15 existing `docs/tickets/TKT-2*.md` files (TKT-200 … TKT-208d) — insert exactly one
    `- **Priority:** P<N>` line directly after each file's `- **Type:**` line (`general`, Plan step 3).
  - This ticket's own header (lands with the file).
- Out of scope / non-goals:
  - Any `TKT-0*.md` / `TKT-1*.md` edit — pre-200 is grandfathered; those files must not gain the field.
  - `docs/tickets/README.md` — owned by the PM/index lane, which owns both the TKT-209 index row and
    the P0–P10 band table. **No AC here gates on the index** (AC STANDARD rule 3: an AC must never be
    satisfiable only by another lane's file).
  - Renumbering, reordering, or restyling any existing header line; touching Status / Type / Tags /
    ACs / decision logs of swept tickets (insert-only, one line per file).
  - Duplicating the band table into `TEMPLATE.md` (referenced, never copied).
  - Code, CI, schemas, migrations.

## Plan

1. (Landed in-tree, uncommitted — PM) `docs/tickets/TEMPLATE.md`: insert
   `- **Priority:** <P0 | P1 | … | P10>` directly after `- **Type:**`, so the header reads
   Type → Priority → Tags → Status; add the binding directive comment (scale direction, REQUIRED
   from this directive forward, band table pointer to `docs/tickets/README.md`, and the
   `P0`/`P1`-token disambiguation). Additive only — no existing line renumbered or restructured.
2. (Landed in-tree, uncommitted — PM) one concise statement of the rule in each canonical doc:
   `AGENTS.md` (bullet inside "Ticket-first workflow"), `docs/house-rules.md` (one line, Positive
   Rules → All Agents), `docs/dos-and-donts.md` (one ✅ and one ❌ under Process).
3. (Landed in-tree, uncommitted — `general`) Backfill sweep across `docs/tickets/TKT-2*.md`:
   - Read each file's status token with
     `grep -m1 -oE '^- \*\*Status:\*\* [a-z-]+' <file>` (the `[a-z-]+` matters — status lines carry
     long parentheticals, and `in-progress` truncates to `in` under `[a-z]+`).
   - Take N from the per-ticket assessment the `product` lane recorded in the superseding decision
     row (`product` owns priority; values read from each ticket's own Goal/Background/Scope/ACs plus
     committed-tree state at HEAD `4ded83ec`). The status read above is kept only as the census it
     already produced — it does **not** key the value; row 6's status-token default is SUPERSEDED and
is not applied. Landed distribution over the 15 swept files, re-derived by command:
      **1 × P1, 6 × P3, 3 × P4, 2 × P5, 3 × P7** — which supersedes two earlier figures for the same
      files: row 6's default (`6 × P3, 4 × P6, 5 × P10`), and the `5 × P3 … 4 × P7` summary this step
      first carried, which was a miscount of these same files (corrected by its own decision row).
   - Insert `- **Priority:** P<N>` as the line immediately after `- **Type:**`, matching the template
     order. Nothing else in the file changes — no formatting pass, no decision-row authoring in
     another lane's ticket (TEMPLATE DOC-AGENT RULE: additive-only, narrow scope, no formatters over
     ticket files).
4. (Verification run 2026-10-03 — AC1–AC7 all PASS with commands + real output pasted under each AC,
   and the run is re-recorded at the end of `## Verification`) Outstanding: close per the team-lead
   rule with commit SHAs.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                                                                                                      |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-10-03 | Scale is **P0..P10, lower number = higher priority, P0 highest / P10 lowest** (user directive, verbatim). Band shape (rationale only — the binding table is published by the index lane in `docs/tickets/README.md`): P0–P2 critical/blocking-or-defect, P3–P5 normal planned, P6–P8 low/deferrable, P9–P10 no action owed. | The directive fixes the direction and the 11 levels. Eleven is the resolution at which this corpus actually triages: ~230 tickets with 6 live statuses, so 11 levels let every open ticket be ordered without ties being the norm, while triage still operates on 4 coarse bands — an agent can hold "which band" in its head and a board can render "which band" without ceremony. | **Fewer (P0–P3 / P0–P4):** collapses "this wave" vs "next wave" vs "someday" into one or two buckets; every planning conversation re-argues the bucket instead of picking a ticket — the ordering work the rule exists to remove comes back. **More (P0–P20+):** more levels than the team's real triage resolution; invites false precision ("P14 vs P15" debates) and turns the header into a number nobody can defend. **Ascending scale (P10 highest):** rejected — the directive says P0 is highest, and lower-is-hotter matches incident convention; no second scale ships. |
| 2026-10-03 | **Backfill boundary = 200 and up only.** The 15 files TKT-200 … TKT-208d plus every future ticket get the field; TKT-001 … TKT-199 do not. | 200+ is the live wave (HEAD-red bugfixes, rate-limit dimensions, session-connect, PII rows) — the only tickets where priority changes a selection decision. Pre-200 is closed or long-settled, and those headers are cited as evidence by other tickets (TKT-205 → TKT-147/TKT-153/TKT-142 line numbers; TKT-203 swept all 212 pre-existing files for table integrity). Rewriting 200+ settled headers is churn against append-only records with zero triage value, and the corpus-wide dirty tree (~111 unrelated modifications) makes a 200-file sweep a merge-conflict surface for no benefit. "Up only" also keeps the sweep one bounded, mechanical, re-runnable pass instead of a corpus migration. | **Backfill everything (001–208d):** ~215 extra header edits, no selection value, high conflict risk against settled records. **Backfill only the currently-open tickets:** leaves the rule unenforceable as stated ("every ticket must have a priority") and makes the next open ticket a judgement call about whether its number counts. **Number boundary at 209 (this ticket) instead of 200:** the directive says 200; 200 is where the current wave starts. |
| 2026-10-03 | **Grandfathering wording for pre-200 stated so absence ≠ lowest priority.** The rule text says pre-200 tickets are *grandfathered* — the field was never required of them — and explicitly that a missing `Priority:` on a pre-200 ticket means "out of scope for this rule", NOT "P10 / lowest". | Absence-is-lowest is the default inference a reader makes from a missing ordering field, and it would silently demote 199 settled records into "deferred forever" in every future triage. Stating the exception as its own positive sentence keeps the index honest without inventing values for records whose urgency was never recorded (and never will be reconstructable). | **Leaving the grandfather rule implicit:** readers infer P10 — rejected, it manufactures a false ranking. **Writing "P10" into the 199 pre-200 headers to make absence-impossible:** rejected by row 2 (churn) and dishonest (they were never lowest — they were closed). **A separate "n/a" marker:** rejected — a second token the sweep and every future agent must then interpret. |
| 2026-10-03 | `Type:` = **`patch`**. | The template enum is `feature / bugfix / patch / docs / research`; `process` is not in it, so the closest allowed value must carry it. The deliverable is a rule change plus a mechanical header insert into existing files — no new runtime behavior, no new subsystem, nothing designed or investigated. `docs` undersells it (this also changes the ticket *schema*, not only prose); `patch` is exactly "small fix to an existing structure" and is the precedent set by the closest sibling, TKT-203 (process rule + corpus sweep → `patch`). | **`docs`:** prose-only reading, but the ticket header contract itself changes. **`feature`/`research`/`bugfix`:** none apply — nothing is built, investigated, or defective. **Adding `process` to the enum:** rejected — the template's type enum is the taxonomy's own contract, owned with the index (`docs/tickets/README.md`); this ticket does not widen it unilaterally, and the tags (`process, docs`) already carry the area. |
| 2026-10-03 | This ticket's own `Priority:` = **P3**. | Every ticket now needs the field, so this one carries its own. It is user-mandated and unblocks selection discipline across the whole corpus, so it belongs above the normal band — but it blocks no code deliverable, no live defect, and no other ticket's AC; a P0–P2 value would overstate it and spend the incident band on process hygiene. P3 = top of the normal band: scheduled next, ahead of the P6 drafts. | **P0/P1:** reserved for blocking-or-defect work (band above). **P2:** "highest normal band" would be defensible, but P3 leaves the top band free for the next process rule the user marks urgent and still lands this ahead of every P6 draft. **P6:** would file a user-mandated rule as deferrable. |
| 2026-10-03 | **Responsible agent = `general`**, with a mechanical status-token → value default for the sweep; any lane may later supersede its own ticket's value with a new dated decision row (never a rewrite). | The sweep edits 15 headers across every lane's ticket — no lane owns the others' files, and per-team doc-agent ownership (TKT-203) makes each team own only its own. A per-ticket urgency judgement in 15 foreign tickets would need 15 owners; instead the sweep keys on each file's own status token, so the value is derivable, reproducible, and re-runnable, and a wrong value is corrected by the owning lane in its own file (append-only supersede) rather than by a cross-lane rewrite. | **Each lane sweeps its own tickets:** cleanest ownership, but 15 handoffs for a one-line insert each and no single verification pass. **`general` assigning values by judgement with decision rows appended to foreign tickets:** rejected — the sweep agent would be authoring decision history in lanes it does not own (TEMPLATE DOC-AGENT RULE, narrow scope). **Leaving values blank for the owning lane to fill:** rejected — blanks fail the rule the ticket exists to land. |
| 2026-10-03 | **Band table lives in `docs/tickets/README.md`** (index lane), not in `TEMPLATE.md`; the template carries a one-line pointer. | The index is the corpus-wide table (`docs/tickets/README.md:7-231` already mirrors every ticket's Type/Tags/Status) and the PM owns it, so the band definitions belong there with the index row; TEMPLATE is the per-ticket form and would otherwise carry a second copy that drifts. | **Band table duplicated in both:** two sources of truth for the same bands — the drift failure mode this repo already records for ticket structure (TKT-150/TKT-203). **Bands only in TEMPLATE:** readers triaging from the index would have to open the template to learn the scale. |
| 2026-10-03 | `TEMPLATE.md` carries the **`P0`/`P1` disambiguation comment**: this header field is the ONLY place the bare token means ticket priority; the provider-journey step codes (TKT-096/TKT-097, `docs/design/glossary.md:62`) and the ADR invariant severity (`auth.md §2` via TKT-070) keep their own meaning. | The corpus already uses the tokens for two non-priority senses (evidence in Verification). Without the disambiguation, "P0" in a ticket body is ambiguous — an agent triaging could read a journey-step code or an invariant severity as a priority and mis-order work. One-directional wording (header = priority; every other occurrence = not a priority) is checkable and needs no renumbering of the other two vocabularies. | **Renumbering the journey steps (P0–P3 → J0–J3) or the invariant severity:** rejected — both are reviewed, cross-linked artifacts (TKT-097:59 records a deliberate KEEP of the `P0` step code; `docs/design/front-door/README.md:21` and the glossary are user-visible design docs). **No comment, field only:** rejected — leaves the collision live. **Requiring `- **Priority:**` everywhere it appears:** rejected — verbose and no clearer than a stated rule. |
| 2026-10-03 | **SUPERSEDES Decision log row 6** (same date, "Responsible agent = `general`, with a mechanical status-token → value default for the sweep"). The 15 sweep values are an **evidence-based per-ticket assessment by the `product` agent** — the lane that owns priority — read from each ticket's own Goal / Background / Scope / ACs / decision-log tail plus the committed-tree state at HEAD `4ded83ec`. Row 6's `Status:`-token default is **superseded and is NOT used**; the status read survives only as the census it already produced (Verification). Priority orders by what is still at risk per ticket, not by the ticket's status token. **This row also corrects the distribution line in Plan step 3:** the landed values over the 15 swept files are 1 × P1, 5 × P3, 3 × P4, 2 × P5, 4 × P7 (plus this ticket's own P3) — zero P0 / P2 / P6 / P8 / P9 / P10 — replacing the `6 × P3, 4 × P6, 5 × P10` the default predicted, so Plan and this log never disagree silently. Row 6 itself stands unedited as the append-only record of what was believed when it was written. | Status is not urgency, and on this corpus the default is wrong in **both directions**. *Downward:* it would file `done` TKT-205 at P10 even though TKT-205's product-ratified L1–L5 numbers are live in `apps/core/internal/availability/ports.go` while still labelled PROPOSED, and it would file `done` TKT-206b at P10 even though TKT-206b still carries open residuals R5/R6. *Upward:* it would put TKT-201 at P3 (its `open` token maps to the live band) when its committed contract test pins `POST /api/v1/auth/enroll` at HEAD while the committed controller declares no such route — a red committed suite with no CI job to catch it, the one ticket on this corpus that is genuinely P1. Child/parent coherence also cannot fall out of a status default, because a child must not outrank its parent (TKT-206b lands at P5 under parent TKT-206's P5; TKT-208b/208c land at P3 under parent TKT-208's P3) — a property only per-ticket reasoning can establish. Sourcing the values from the lane that owns priority also keeps the sweep agent copying rather than judging. | **Keep row 6's default and let each owning lane correct its own ticket later:** rejected — it publishes a wrong ordering across the entire live wave before any lane gets around to correcting it, and the sweep is precisely the moment the value is cheap to get right, since the insert costs the same either way. **Each lane sweeps and levels its own tickets:** rejected — 15 handoffs for a one-line insert, no single verification pass (AC1/AC7 need one), and the values would still need a shared scale to be comparable across lanes. **The sweep agent inventing its own values:** rejected — that is the same ownership objection that motivated row 6; the numbers come from the lane that owns priority, and naming that source here is what stops the reasoning being reinvented per file. |
| 2026-10-03 | **This ticket's own `Priority:` = `P7`, superseding the same-day row above that set it to `P3` by name.** The header line now reads `- **Priority:** P7`. | A band-consistency audit against the published canonical table found the `P3` justification inconsistent with it. Canonical P3 is *enabling work on an accepted decision* — "the repo has decided and this ticket builds it while other work waits" — and nothing waits on a ticket-format change: no ticket's close bar and no ticket's AC is gated on this one, so the "while other work waits" half of the definition is false on this corpus. Canonical P7 is "corpus-wide or docs reconciliation whose value is preventing future confusion rather than fixing a present error", which is the literal fit: the `Priority:` field did not exist at all, triage was answered by `ls` order, and this sweep's entire value is preventing that confusion from recurring rather than repairing something presently broken. The earlier `P3` was argued against the coarse placeholder shape ("P0–P2 critical/blocking-or-defect, P3–P5 normal planned, P6–P8 low/deferrable, P9–P10 no action owed"), which the canonical table replaces and which had no way to say "a docs sweep that nothing waits on". The work also changes no runtime behaviour, which on the canonical table is P6/P7 territory. | **`P3`:** rejected — the level requires other work to be waiting, none is, and claiming it would put a docs sweep above the P1 live-path defect (TKT-201) and above the P4 hardening work, which is the mis-ordering the rule exists to prevent. **`P6`:** rejected — canonical P6 is *record correctness*, repairing a specific wrong record (a wrong status, a broken decision-log row, a missing index row, a missing commit SHA, an unrun gate probe an AC points at); this ticket creates the remedy for a *missing field*, which is not a wrong record and leaves nothing incorrect to repair. **`P0`–`P2`:** rejected — it blocks no code deliverable and no live defect, so spending the incident band on process hygiene would be exactly the mis-ordering the canonical table was written to prevent. |
| 2026-10-03 | **SUPERSEDES Decision log row 1's band shape** ("P0–P2 critical/blocking-or-defect, P3–P5 normal planned, P6–P8 low/deferrable, P9–P10 no action owed"). **`docs/tickets/README.md` (source: `product`, 2026-10-03) is the single canonical scale**, and every level in every file is read against that table — never against row 1. Row 1's own parenthetical already deferred to it ("rationale only — the binding table is published by the index lane in `docs/tickets/README.md`"), so this row discharges that deferral rather than reversing a decision. Canonical facts restated here because this is the ticket that introduced the rule: **the scale is `P0`..`P10` on one axis; LOWER number = HIGHER priority; P0 highest, P10 lowest**; a ticket's level is the bare `P<0–10>` token on its `- **Priority:**` header line. | Row 1's four coarse bands were reasoned into before the table existed, and the published table does not match that shape level-for-level, so a reader who levels a ticket from row 1 lands in the wrong band. The mapping is not arithmetic: canonical P5 is *build, CI, and venue enablement* and canonical P6 is *record correctness*, which cannot both be slices of a single "normal planned" band, and canonical P7 is reconciliation-and-hygiene while row 1 files P7 under "low/deferrable" alongside P8 long-horizon docs. The scale also acquired governance the coarse shape never carried — a deterministic tie-break rule, an explicit statement of what priority does and does NOT govern (including that a `done` ticket keeps its close-time level and a level change is a new dated row, never a silent retype), the `P0`/`P1` token-disambiguation list, and the grandfathering rule that a missing level means out-of-scope rather than P10 — all published in the same README section. Row 1 is left unedited as the append-only record of the placeholder that was justified at the time it was written. | **Rewriting row 1 to match the canonical table:** rejected — decision logs are append-only; a superseded row is corrected by a new dated row, never by editing or deleting the row it replaces. **Keeping row 1's shape as a documented shorthand ("roughly, P3–P5 is normal"):** rejected — it is not roughly true under the canonical table (P5 and P6 sit in different bands from P3, and P6 is record correctness rather than planned work), so a shorthand that mis-bands two levels is worse than none. **Copying the canonical table into `TEMPLATE.md` as well:** rejected — two sources of truth for one scale is the drift failure mode this corpus already records for ticket structure (TKT-150/TKT-203); TEMPLATE keeps its one-line pointer. |
| 2026-10-03 | **The index handoff named in Risks has LANDED** (was: "Band table lands in another lane's file", owner PM). The PM/index lane published in `docs/tickets/README.md`: the canonical 11-band priority table; the tie-break rule; the governance rules (what priority does and does NOT govern); the `P0`/`P1` token-disambiguation list; the pre-200 grandfathering rule; the `Priority` index column with `—` for pre-200 rows; the 16 priority cells for TKT-200 … TKT-209; and this ticket's own index row. **The index table is now the display authority for the scale**, while a ticket's `- **Priority:**` header line remains the single source of truth for that ticket's own level (the index column mirrors it, per the column's own legend). | The index is where a reader goes to answer "what should I work on next", so a scale published only in `TEMPLATE.md` is invisible exactly where selection happens; putting it in the index is what makes the ordering usable without opening 200+ files. Recording the landing as its own dated row closes the open handoff in Risks additively, and it enumerates what landed so a later reader can distinguish "the index lane has not run yet" from "the index lane ran and this is what it produced" — the two look identical from the ticket file alone. It also fixes the precedence question the Risks bullet left open: where the README table's bands and this ticket's rows ever disagree, the README table is the display authority and this log is corrected by a new dated row, never a rewrite. | **`—` rather than an empty cell for the pre-200 rows:** an empty cell is indistinguishable from an unfinished sweep — it reads as "a value belongs here and nobody filled it in", which would invite a future agent to sweep the grandfathered range and breach the boundary fixed in Decision log row 2. An explicit `—`, defined in the column's own legend as pre-200 grandfathered and explicitly NOT P10, separates "no level, by rule" from "level not yet assigned". **Padding the 16 new `Priority` cells to the column width, matching the pre-200 rows' hand-padding:** rejected — markdown renders both identically, the 199 grandfathered rows are `—` (one character) so re-padding them would rewrite 199 settled records to no information gain, and re-flowing the table at sweep close would mean writing into another lane's file. **Landing the band table from the sweep lane instead of waiting for the index lane:** rejected — the index owns the table, and a second copy would drift (same reasoning as the superseded row-1 band shape above). |
| 2026-10-03 | **Correction (additive): the aggregate distribution line in Plan step 3 and in the superseding row above is miscounted.** Re-derived by command from the 15 swept files' own header lines, the true distribution is **1 × P1, 6 × P3, 3 × P4, 2 × P5, 3 × P7** — the P3 set is TKT-202, TKT-205, TKT-207, TKT-208, TKT-208b, TKT-208c and the P7 set is TKT-203, TKT-206a, TKT-208d — not the `1 × P1, 5 × P3, 3 × P4, 2 × P5, 4 × P7` those two places state. **The 15 per-file values themselves are correct and are superseded by nothing**; only the aggregate summary was wrong. Plan step 3's counts are corrected in place in the same pass (the Plan is a living section, not a decision record); the decision-log row above is left unedited per append-only, and the command that re-derives the counts is in Verification. | An aggregate that disagrees with the files it summarizes is the exact failure mode this ticket exists to prevent: a reader asking "is this ticket P3 or P7?" and checking Plan step 3 would get a different answer from the one the header line gives. The error is one ticket in the wrong summary bucket (six P3, not five; three P7, not four) and it is summary-level only — every one of the 15 header lines matches the authoritative per-file assessment and no P3/P7 boundary between them changes. It is corrected by re-deriving the counts with a command rather than by counting by eye, so the number is checkable by anyone who doubts it, and the correction is recorded rather than applied silently. | **Correcting the aggregate in the Plan with no decision row:** rejected — that is precisely the silent disagreement the superseding row above forbids; the wrong figure would disappear with no trace of what it was or why it changed. **Re-levelling a header line so the aggregate comes out right:** rejected — the per-file values are authoritative; tuning data to match a summary inverts the entire purpose of the row that established them, and would move a real ticket's level to make a sentence true. **Deleting the wrong aggregate from both places:** rejected — deletion is forbidden in an append-only decision log, and in the Plan it would erase the fact that a correction happened. |
| 2026-10-03 | **CLOSE — team-lead close (PM/index lane).** AC1 through AC7 ticked, each with its own command and pasted output, so the status flips `in-progress` → `done`. **Commit SHA recorded: `1f7bb280` (`docs(tickets): add p0-p10 priority levels, backfill tickets 200+`) — that is the commit carrying BOTH the sweep and the rule docs**: 21 files = `AGENTS.md`, `docs/dos-and-donts.md`, `docs/house-rules.md`, `docs/tickets/README.md` (canonical band table + `Priority` column + 16 cells + this ticket's row), `docs/tickets/TEMPLATE.md` (the field + the binding directive comment), this ticket, and the 15 swept headers TKT-200 … TKT-208d at exactly one inserted line each. **The close itself is a follow-up commit, recorded after the fact**: the status flip, this row, the two Risks outcome lines and the index cell change land in a LATER commit than `1f7bb280`, so the SHA above is the work and this row is the paperwork about the work — stated plainly so the trail never implies the close was inside the commit it cites. Close gate re-verified on the committed tree, not on report: SHA exists with the expected 21-file set; `grep -c '^- \[x\]'` → 7 and `grep -c '^- \[ \]'` → 0; the grandfathering proof `grep -rn -- '\*\*Priority:\*\*' docs/tickets/TKT-[01]*.md` → no output, exit 1; this file's own Priority-line count → 1; index↔header agreement 16/16 with 0 mismatches; index-table cell count uniform at 6 across all 226 rows. **Not closed here:** the two Risks bullets annotated `Resolved` are closed as risks, not deleted as text; the standing governance items (tie-break rule, `done`-keeps-its-level, level-change-by-new-row) are published rules that outlive this ticket, not deliverables of it; the `P0`/`P1` prose ambiguity stays Accepted (TKT-097:59 records a deliberate KEEP of the journey-step codes); and any future sweep keyed on `Status:` tokens inherits the mis-ranking risk the superseded row 6 documents. | The team-lead close rule requires commit SHAs in the ticket for traceability, and requires that they be verified rather than taken on report — so the SHA is cited with the file set it actually carries, and the four gate commands are pasted under `### Close verification` rather than asserted. Two-SHA honesty matters here: this ticket's own file was created, swept into, and closed across different moments, so a reader must be able to tell which commit did the work (`1f7bb280`) from the one that recorded the close (later, uncited-by-design because it does not exist yet). Recording the sweep and the rule docs under a single SHA is also the stronger claim: it proves the index column and the header sweep landed together, so no commit in the history leaves the corpus with headers levelled and no index, or an index promising levels the headers lack. | **Closing on the ACs' own pasted output without re-running the gate:** rejected — the ACs were ticked by the sweep lane before this close, and a close that only reads a sibling lane's evidence is a close on report, which the team-lead rule forbids. **Amending `1f7bb280` to fold the close in:** rejected — rewriting published history to make the paperwork look tidy, and `git add`/`commit --amend` on a commit other lanes have already read is not this lane's call. **A second SHA for the close, written as a placeholder:** rejected — a recorded SHA must resolve; the close commit does not exist yet, so the row states the relationship plainly instead of inventing an identifier. **Rewriting the earlier rows to fold the supersessions into one narrative:** rejected — append-only; the superseded rows (1 and 6, plus the `P3` own-level row) stand as the record of what was believed when written. |

## Acceptance criteria

<!-- AC STANDARD (2xx+; user directive 2026-09-30): each AC names ONE checkable outcome, carries
  its own exact command + expected output, and never depends on another ticket's file landing. -->

- [x] **AC1 — every `TKT-2*.md` ticket (200 and up) carries exactly one well-formed `Priority:` line.**
      Run from the repo root:

      ```bash
      for f in docs/tickets/TKT-2*.md; do n=$(grep -cE '^- \*\*Priority:\*\* P([0-9]|10)$' "$f"); [ "$n" = 1 ] || echo "FAIL $f ($n)"; done; echo "sweep checked $(ls docs/tickets/TKT-2*.md | wc -l) files"
      ```

      Expected: **zero `FAIL` lines** and one summary line `sweep checked 16 files` (the 15 pre-existing
      at 200–208d plus this ticket). A `FAIL … (0)` line means a missing field; `(2)` means a duplicate.

      Evidence — run 2026-10-03 from the repo root, post-sweep. **PASS** (zero `FAIL`, summary matches):

      ```text
      $ for f in docs/tickets/TKT-2*.md; do n=$(grep -cE '^- \*\*Priority:\*\* P([0-9]|10)$' "$f"); [ "$n" = 1 ] || echo "FAIL $f ($n)"; done; echo "sweep checked $(ls docs/tickets/TKT-2*.md | wc -l) files"
      sweep checked 16 files
      ```

- [x] **AC2 — every lettered child in the 200 range carries the field too.**
      Run from the repo root:

      ```bash
      grep -lE '^- \*\*Priority:\*\* P([0-9]|10)$' docs/tickets/TKT-2???-*.md
      ```

      Expected: exactly six paths — `TKT-206a-rate-limit-narrowing-record.md`,
      `TKT-206b-counter-dimension-port-build.md`, `TKT-208a-pii-row-linkage-ruling.md`,
      `TKT-208b-party-row-linkage-schema.md`, `TKT-208c-party-row-enrollment-writer.md`,
      `TKT-208d-party-row-docs-reconciliation.md` (fewer than six paths = a lettered child was missed by a
      `TKT-2[0-9][0-9].md`-style glob; more than six = a file outside the 200 range matched, re-run and
      read the paths before closing).

      Evidence — run 2026-10-03 from the repo root, post-sweep. **PASS** (exactly the six children):

      ```text
      $ grep -lE '^- \*\*Priority:\*\* P([0-9]|10)$' docs/tickets/TKT-2???-*.md
      docs/tickets/TKT-206a-rate-limit-narrowing-record.md
      docs/tickets/TKT-206b-counter-dimension-port-build.md
      docs/tickets/TKT-208a-pii-row-linkage-ruling.md
      docs/tickets/TKT-208b-party-row-linkage-schema.md
      docs/tickets/TKT-208c-party-row-enrollment-writer.md
      docs/tickets/TKT-208d-party-row-docs-reconciliation.md
      ```

- [x] **AC3 — no ticket numbered below 200 gained a `Priority:` line.**
      Run from the repo root:

      ```bash
      grep -rn -- '\*\*Priority:\*\*' docs/tickets/TKT-[01]*.md
      ```

      Expected: **no output** (exit status 1). Any printed `file:line` is a grandfathering violation and
      must be reverted by the lane that wrote it.

      Evidence — run 2026-10-03 from the repo root, post-sweep. **PASS** (no output, exit status 1 —
      the shell reports the status on the following line, which is the only thing printed):

      ```text
      $ grep -rn -- '\*\*Priority:\*\*' docs/tickets/TKT-[01]*.md; echo "exit=$?"
      exit=1
      ```

- [x] **AC4 — `docs/tickets/TEMPLATE.md` carries the field in header order Type → Priority → Tags → Status.**
      Run from the repo root:

      ```bash
      sed -n '3,6p' docs/tickets/TEMPLATE.md
      ```

      Expected, verbatim:

      ```
      - **Type:** feature | bugfix | patch | docs | research
      - **Priority:** <P0 | P1 | … | P10>
      - **Tags:** <area tags, max 3 — see taxonomy in `docs/tickets/README.md`>
      - **Status:** draft | open | in-progress | qa | done | closed
      ```

      Evidence — run 2026-10-03 from the repo root. **PASS** (byte-identical to the expectation above):

      ```text
      $ sed -n '3,6p' docs/tickets/TEMPLATE.md
      - **Type:** feature | bugfix | patch | docs | research
      - **Priority:** <P0 | P1 | … | P10>
      - **Tags:** <area tags, max 3 — see taxonomy in `docs/tickets/README.md`>
      - **Status:** draft | open | in-progress | qa | done | closed
      ```

- [x] **AC5 — each of the three canonical rule docs states the rule.**
      Run from the repo root:

      ```bash
      grep -ncE 'P0.*P10|P10.*P0' AGENTS.md docs/house-rules.md docs/dos-and-donts.md
      ```

      Expected: three lines, each with a count of at least 1 — `AGENTS.md:1`, `docs/house-rules.md:1`,
      `docs/dos-and-donts.md:1`. A `0` means that file's rule statement is missing or lost its scale
      tokens in an edit.

      Evidence — run 2026-10-03 from the repo root. **PASS** (three lines, each count 1):

      ```text
      $ grep -ncE 'P0.*P10|P10.*P0' AGENTS.md docs/house-rules.md docs/dos-and-donts.md
      AGENTS.md:1
      docs/house-rules.md:1
      docs/dos-and-donts.md:1
      ```

- [x] **AC6 — this ticket carries its own `Priority:` line (the rule applies to itself).**
      Run from the repo root:

      ```bash
      grep -cE '^- \*\*Priority:\*\* P([0-9]|10)$' docs/tickets/TKT-209-ticket-priority-level.md
      ```

      Expected: `1`.

      Evidence — run 2026-10-03 from the repo root, **after** this ticket's own level was re-levelled
      `P3` → `P7` by decision row. **PASS** (still `1`; the level changed, the field did not):

      ```text
      $ grep -cE '^- \*\*Priority:\*\* P([0-9]|10)$' docs/tickets/TKT-209-ticket-priority-level.md
      1
      ```

      Open cross-lane follow-up from the same run: this ticket's `docs/tickets/README.md` index cell
      still reads `P3` and is a one-cell mismatch against this header until the index lane corrects it
      (recorded in the post-sweep sub-record at the end of `## Verification`; no AC here gates on the
      index, per AC STANDARD rule 3).

- [x] **AC7 — the sweep is insert-only: one line added, nothing removed or rewritten, per swept file.**
      Run from the repo root **before the sweep is committed** (after it is committed, use
      `git show --numstat HEAD` and expect the same shape):

      ```bash
      git diff --numstat -- docs/tickets/TKT-2*.md
      ```

      Expected: 15 lines, every one of the form `1<TAB>0<TAB>docs/tickets/TKT-2…md` — one added, zero
      removed. Any `n 0` with `n > 1`, any nonzero deletion count, or any file missing from the list
      means the sweep touched more than one line per file.

      Evidence — run 2026-10-03 from the repo root, working tree, pre-commit. **PASS** (15 lines, every
      one `1<TAB>0<TAB>`; TKT-209 is untracked so it does not appear, which is expected):

      ```text
      $ git diff --numstat -- docs/tickets/TKT-2*.md
      1	0	docs/tickets/TKT-200-gateway-grpc-code-preservation-red.md
      1	0	docs/tickets/TKT-201-gateway-enroll-route-missing-at-head.md
      1	0	docs/tickets/TKT-202-blindindex-miss-after-enroll.md
      1	0	docs/tickets/TKT-203-ticket-integrity-sweep.md
      1	0	docs/tickets/TKT-204-crk-wrap-purpose-token.md
      1	0	docs/tickets/TKT-205-rate-limit-threshold-decision.md
      1	0	docs/tickets/TKT-206-rate-limit-counter-dimensions.md
      1	0	docs/tickets/TKT-206a-rate-limit-narrowing-record.md
      1	0	docs/tickets/TKT-206b-counter-dimension-port-build.md
      1	0	docs/tickets/TKT-207-live-session-connect.md
      1	0	docs/tickets/TKT-208-consumer-provider-pii-rows.md
      1	0	docs/tickets/TKT-208a-pii-row-linkage-ruling.md
      1	0	docs/tickets/TKT-208b-party-row-linkage-schema.md
      1	0	docs/tickets/TKT-208c-party-row-enrollment-writer.md
      1	0	docs/tickets/TKT-208d-party-row-docs-reconciliation.md
      ```

      Witness durability: the block above is a **working-tree** diff, so it stops being evidence once
      the sweep is committed. The permanent witness is the commit's own numstat — after the commit
      lands, re-read it with

      ```bash
      git show --numstat HEAD -- docs/tickets/TKT-2*.md
      ```

      and expect the same 15-line, `1<TAB>0<TAB>` shape. Anything else means the commit carried more
      than the insert per file. (Run by the Supervisor at commit time; no git write command was run to
      produce this tick.)

## Verification

Pre-sweep baseline, run from the repo root on 2026-10-03 **before this ticket file existed** (hence
15 files, not the 16 AC1 expects at close; the sweep had not run, so AC1/AC2 FAIL — that is the point of
the baseline):

```
$ for f in docs/tickets/TKT-2*.md; do n=$(grep -cE '^- \*\*Priority:\*\* P([0-9]|10)$' "$f"); [ "$n" = 1 ] || echo "FAIL $f ($n)"; done; echo "sweep checked $(ls docs/tickets/TKT-2*.md | wc -l) files"
FAIL docs/tickets/TKT-200-gateway-grpc-code-preservation-red.md (0)
FAIL docs/tickets/TKT-201-gateway-enroll-route-missing-at-head.md (0)
FAIL docs/tickets/TKT-202-blindindex-miss-after-enroll.md (0)
FAIL docs/tickets/TKT-203-ticket-integrity-sweep.md (0)
FAIL docs/tickets/TKT-204-crk-wrap-purpose-token.md (0)
FAIL docs/tickets/TKT-205-rate-limit-threshold-decision.md (0)
FAIL docs/tickets/TKT-206a-rate-limit-narrowing-record.md (0)
FAIL docs/tickets/TKT-206b-counter-dimension-port-build.md (0)
FAIL docs/tickets/TKT-206-rate-limit-counter-dimensions.md (0)
FAIL docs/tickets/TKT-207-live-session-connect.md (0)
FAIL docs/tickets/TKT-208a-pii-row-linkage-ruling.md (0)
FAIL docs/tickets/TKT-208b-party-row-linkage-schema.md (0)
FAIL docs/tickets/TKT-208-consumer-provider-pii-rows.md (0)
FAIL docs/tickets/TKT-208c-party-row-enrollment-writer.md (0)
FAIL docs/tickets/TKT-208d-party-row-docs-reconciliation.md (0)
sweep checked 15 files

$ grep -lE '^- \*\*Priority:\*\* P([0-9]|10)$' docs/tickets/TKT-2???-*.md | wc -l   # AC2
0

$ grep -rn -- '\*\*Priority:\*\*' docs/tickets/TKT-[01]*.md                          # AC3
(no output, exit status 1)

$ grep -c -- '\*\*Priority' docs/tickets/*.md | grep -v ':0$'                        # corpus-wide, pre-creation
0
```

(The last command ran before this file existed: 0 of the 223 then-present ticket files carried the
field. Re-run after the four doc edits above it reports two files —
`docs/tickets/TEMPLATE.md:2` (the field line plus the comment naming it) and
`docs/tickets/TKT-209-ticket-priority-level.md:7` (this file's header line plus its prose mentions) —
and no other file in the corpus has a `Priority` line until the sweep lands.)

`P0`/`P1` sense evidence (grounds the TEMPLATE disambiguation and Decision log row 8):

```
$ rg -n -o 'Journey step codes \(`T1`, `P0`, `P1`, `C1–C3`, `T1–T4`\)' docs/design/glossary.md
62:Journey step codes (`T1`, `P0`, `P1`, `C1–C3`, `T1–T4`)

$ rg -n -o 'P0 · branch select \(TKT-050\)' docs/design/front-door/README.md
21:P0 · branch select (TKT-050)

$ rg -n -o 'P0–P3 provider, C1–C4 client' docs/tickets/TKT-096-front-door-mockups.md
17:P0–P3 provider, C1–C4 client

$ rg -n -o 'journey step codes \(`T1`, `P0`, `P1`, `C1–C3`, `T1–T4`\)' docs/tickets/TKT-097-front-door-plain-language.md
59:journey step codes (`T1`, `P0`, `P1`, `C1–C3`, `T1–T4`)

$ rg -n -o 'P0 invariant \(auth\.md §2[^)]*\)|auth\.md §2 P0[^|;]*|auth\.md §2`? \(P0\)' docs/tickets/TKT-070-OPAUTH-full-layer.md | head -5
122:auth.md §2 P0
129:P0 invariant (auth.md §2)
215:P0 invariant (auth.md §2, privacy-ux §3)
251:auth.md §2` (P0)
289:auth.md §2 (P0)
```

Status-token distribution driving the sweep default (Decision log row 6), over the 15 pre-existing
files as they stood before this ticket was created:

```
$ for f in docs/tickets/TKT-2*.md; do grep -m1 -oE '^- \*\*Status:\*\* [a-z-]+' "$f"; done | sort | uniq -c
      5 - **Status:** done
      4 - **Status:** draft
      4 - **Status:** in-progress
      2 - **Status:** open
```

→ 6 live (`in-progress` + `open`) → P3, 4 `draft` → P6, 5 `done` → P10. Re-run after this file exists
it reports `5 - **Status:** in-progress` over 16 files — the extra one is TKT-209 itself (P3 by its own
decision row).

**Read the two blocks above as a pre-sweep status CENSUS only.** The `→ P3 / → P6 / → P10` arrows
describe the mapping Decision log row 6 proposed, and row 6 is **SUPERSEDED** — those arrows were not
applied to any file. The values actually written came from the `product` lane's evidence-based
per-ticket assessment (the superseding decision row); the census is retained as the record of what the
status tokens were, not as the justification for what was written.

Pre-commit formatter note: `docs/tickets/` is prettier-ignored by design (TKT-203, `d1117fc`), so the
sweep must not run any formatter over ticket files; `AGENTS.md`, `docs/house-rules.md`, and
`docs/dos-and-donts.md` are NOT ignored and a hook `prettier --write` will run over them — write clean
markdown and let the hook reflow, never hand-pad to fake alignment.

### Post-sweep verification run — 2026-10-03 (appended after the sweep landed)

Run from the repo root after the 15 inserts, after this ticket's own level was re-levelled `P3` → `P7`
by decision row, and after the index lane landed. AC1–AC7 all PASS; the commands and their verbatim
output are pasted under each AC above. Three results that are not ACs are recorded here.

**1. Value distribution over the 15 swept files — re-derived, not copied.** TKT-209 excluded (its own
level is set separately, and it was P3 at the moment the first sweep closed):

```
$ for f in docs/tickets/TKT-2*.md; do [ "$f" = "docs/tickets/TKT-209-ticket-priority-level.md" ] && continue; grep -m1 -oE '^- \*\*Priority:\*\* P([0-9]|10)$' "$f" | grep -oE 'P[0-9]+$'; done | sort | uniq -c | sort -k2
      1 P1
      6 P3
      3 P4
      2 P5
      3 P7
```

**1 × P1, 6 × P3, 3 × P4, 2 × P5, 3 × P7** — 15 files, and zero P0 / P2 / P6 / P8 / P9 / P10. This is
**not** the `1 × P1, 5 × P3, 3 × P4, 2 × P5, 4 × P7` aggregate that Plan step 3 and the superseding
decision row carried: that summary was a miscount (six P3, not five; three P7, not four) and is
corrected by its own decision row. The 15 per-file values are unaffected and are superseded by nothing.
The P3 set is TKT-202, TKT-205, TKT-207, TKT-208, TKT-208b, TKT-208c; the P7 set is TKT-203, TKT-206a,
TKT-208d.

**2. Header-vs-index fidelity cross-check — 15 of 16 agree, 1 mismatch, reported not fixed.** Each swept
file's `- **Priority:**` value against the `Priority` cell of its `docs/tickets/README.md` index row:

```
$ for f in docs/tickets/TKT-2*.md; do b=$(basename "$f"); hdr=$(grep -m1 -E '^- \*\*Priority:\*\* P([0-9]|10)$' "$f" | grep -oE 'P[0-9]+$'); idx=$(grep -F "($b)" docs/tickets/README.md | awk -F'|' '{gsub(/[ \t]/,"",$(NF-1)); print $(NF-1)}'); if [ "$hdr" = "$idx" ]; then ok=$((ok+1)); else bad=$((bad+1)); echo "MISMATCH $b header=$hdr index=$idx"; fi; done; echo "agree=$ok mismatch=$bad total=$((ok+bad))"
MISMATCH TKT-209-ticket-priority-level.md header=P7 index=P3
agree=15 mismatch=1 total=16
```

**The single mismatch is this ticket's own index cell and it is expected**: the header moved to `P7` on
this run while the index cell still reads `P3` from the index lane's earlier publication. Before this
run the cross-check was 16/16, so no swept file disagrees with the index. `docs/tickets/README.md` is
owned by the PM/index lane and is deliberately NOT edited here — the one-cell correction is that lane's
to make. **Open cross-lane follow-up:** until it lands, the index understates this ticket's urgency
relative to its own header, and the README's stated precedence (header line = source of truth, index
column mirrors it) is what makes that a display defect rather than a data conflict.

**3. Decision-log table integrity after four appended rows.** Checked region-anchored (between the
`## Decision log` heading and `## Acceptance criteria`) rather than by absolute line numbers, so the
commands stay reproducible after any later append:

```
$ awk -F'|' '/^## Decision log/{d=1;next} /^## Acceptance/{d=0} d&&/^\|/{c[NF-2]++;n++} END{print n" table lines; histogram:"; for(k in c) print "  "k" cells x "c[k]" lines"}' docs/tickets/TKT-209-ticket-priority-level.md
15 table lines; histogram:
  4 cells x 15 lines

$ awk '/^## Decision log/{d=1;next} /^## Acceptance/{d=0} d&&NF>0&&!/^\|/{print "STRAY at "NR": "$0}' docs/tickets/TKT-209-ticket-priority-level.md
(no STRAY printed = region holds only the table)

$ awk '/^## Decision log/{d=1;next} /^## Acceptance/{d=0} d&&/^\|/{if(prev&&NR!=prev+1) print "GAP between "prev" and "NR; prev=NR; c++} END{print "table lines="c}' docs/tickets/TKT-209-ticket-priority-level.md
table lines=15

$ awk '/^## Decision log/{d=1;next} /^## Acceptance/{d=0} d&&NF==0{print "  blank at line "NR}' docs/tickets/TKT-209-ticket-priority-level.md
  blank at line 95
  blank at line 111

$ awk '/^## Decision log/{d=1;next} /^## Acceptance/{d=0} d&&/^\| 2026-/{c++} END{print c" dated decision rows"}' docs/tickets/TKT-209-ticket-priority-level.md
13 dated decision rows
```

Verdict: **intact.** 15 table lines = column header + separator + **13** dated decision rows; the cell-count
histogram is a single bucket (`4 cells × 15 lines`), so no appended row broke the column count; no
`STRAY` line means nothing but the table sits inside the region; no `GAP` means the table is
contiguous, and the only two blank lines (95 and 111) fall immediately before the first and
immediately after the last table line — **outside** the table, so the table is not split. Appended by
this run, all dated 2026-10-03 and none editing an earlier row: supersedes row 6 (status-token
default) → own level `P7` → supersedes row 1's band shape → index-lane landing →
distribution-miscount correction.

**4. Scope of this run.** Only `docs/tickets/TKT-209-ticket-priority-level.md` was written. No other
ticket file, no `docs/tickets/README.md`, no `AGENTS.md` / `docs/house-rules.md` /
`docs/dos-and-donts.md` / `docs/tickets/TEMPLATE.md`, no formatter over `docs/tickets/`, and no git
write command. The 15 swept files carry exactly the single insert each (AC7) and their values are the
`product` lane's, transcribed verbatim.

### Close verification — 2026-10-03 (team-lead owner-close, PM/index lane)

Close is on report-free evidence: every command below was run by the closing lane against the
committed tree after `1f7bb280` landed, not read off the sweep lane's AC boxes. Four gate checks, then
the two index checks this lane owns.

**1. The recorded SHA exists and carries the expected file set.**

```
$ git show --stat --format='%H %s' 1f7bb280 | head -30
1f7bb28035d611a8ed893ee7abad077a07c17e24 docs(tickets): add p0-p10 priority levels, backfill tickets 200+

 AGENTS.md                                          |   1 +
 docs/dos-and-donts.md                              |   2 +
 docs/house-rules.md                                |   1 +
 docs/tickets/README.md                             | 477 ++++++++++----------
 docs/tickets/TEMPLATE.md                           |  33 ++
 .../TKT-200-gateway-grpc-code-preservation-red.md  |   1 +
 .../TKT-201-gateway-enroll-route-missing-at-head.md |   1 +
 .../TKT-202-blindindex-miss-after-enroll.md        |   1 +
 docs/tickets/TKT-203-ticket-integrity-sweep.md     |   1 +
 .../TKT-204-crk-wrap-purpose-token.md              |   1 +
 .../TKT-205-rate-limit-threshold-decision.md       |   1 +
 .../TKT-206-rate-limit-counter-dimensions.md       |   1 +
 .../TKT-206a-rate-limit-narrowing-record.md        |   1 +
 .../TKT-206b-counter-dimension-port-build.md       |   1 +
 docs/tickets/TKT-207-live-session-connect.md       |   1 +
 docs/tickets/TKT-208-consumer-provider-pii-rows.md |   1 +
 .../TKT-208a-pii-row-linkage-ruling.md            |   1 +
 .../TKT-208b-party-row-linkage-schema.md          |   1 +
 .../TKT-208c-party-row-enrollment-writer.md        |   1 +
 .../TKT-208d-party-row-docs-reconciliation.md     |   1 +
 docs/tickets/TKT-209-ticket-priority-level.md      | 489 +++++++++++++++++++++
 21 files changed, 793 insertions(+), 225 deletions(-)
```

21 files: the 3 canonical rule docs, the template, the index, this ticket, and the 15 swept headers at
one inserted line each. **The sweep and the rule docs are in the same commit** — no point in the history
has headers levelled without the index, or an index promising levels the headers lack.

**2. No ticket is done with unchecked ACs.**

```
$ grep -c '^- \[x\]' docs/tickets/TKT-209-ticket-priority-level.md
7
$ grep -c '^- \[ \]' docs/tickets/TKT-209-ticket-priority-level.md
0
```

**3. Grandfathering holds — no pre-200 ticket gained the field.**

```
$ grep -rn -- '\*\*Priority:\*\*' docs/tickets/TKT-[01]*.md; echo "exit=$?"
exit=1
```

No output, exit 1: zero `Priority` lines across TKT-001 … TKT-199. Absence stays out-of-scope, not P10.

**4. This ticket carries exactly one Priority line (the rule applied to itself).**

```
$ grep -cE '^- \*\*Priority:\*\* P([0-9]|10)$' docs/tickets/TKT-209-ticket-priority-level.md
1
```

**5. Index column agrees with every header — the index mirrors, the header decides.**

```
ticket    index  header  agree
TKT-200   P4     P4      OK
TKT-201   P1     P1      OK
TKT-202   P3     P3      OK
TKT-203   P7     P7      OK
TKT-204   P4     P4      OK
TKT-205   P3     P3      OK
TKT-206   P5     P5      OK
TKT-206a  P7     P7      OK
TKT-206b  P5     P5      OK
TKT-207   P3     P3      OK
TKT-208   P3     P3      OK
TKT-208a  P4     P4      OK
TKT-208b  P3     P3      OK
TKT-208c  P3     P3      OK
TKT-208d  P7     P7      OK
TKT-209   P7     P7      OK

mismatches: 0
```

**6. The index Status cell was flipped with the ticket, and the table is still uniform.**

```
$ awk -F'|' '/^\| Ticket /{inT=1} inT && /^\|/{print NF-2} inT && !/^\|/ && NF{exit}' docs/tickets/README.md | sort | uniq -c
    226 6
```

One distinct cell count (6) across all 226 index rows: header + separator + 224 data rows. The TKT-209
row reads `… | process, docs | done | P7 |` — the single cell changed in this close, with the Priority
cell untouched at `P7` and still matching the header.

**Scope of this close.** Two files written: this ticket and `docs/tickets/README.md`. No session log, no
other ticket, no `AGENTS.md` / `docs/house-rules.md` / `docs/dos-and-donts.md` /
`docs/tickets/TEMPLATE.md`, no formatter over `docs/tickets/`, no `git add` / `commit` / `stash` /
`checkout` / `restore` / `clean`, and no push. The ~90 unrelated working-tree modifications from other
lanes were left untouched. The Supervisor owns the close commit.

## Risks / open questions

- **Band table lands in another lane's file.** `docs/tickets/README.md` (PM/index lane) owns the P0–P10
  band table and the TKT-209 index row. If its bands differ from the band shape recorded here, the
  index table is the display authority and this ticket's Decision log is corrected by a NEW dated row —
  never a rewrite (append-only). No AC in this ticket gates on the index. Owner: PM.
  **Resolved — 2026-10-03 (PM/index lane, same change `1f7bb280` as the sweep):** the band table landed in `docs/tickets/README.md` in this ticket's own change, so there is no other lane's file and no drift window. What landed: the canonical 11-band table (source `product`), the deterministic tie-break rule, the governance rules (what priority does and does NOT govern, including `done` keeps its close-time level and a level change is a new dated row), the `P0`/`P1` token-disambiguation list, and the pre-200 grandfathering rule. The divergence clause above stayed unused — the published bands did **not** differ from this log's readings, because the superseded row 1's coarse shape was already discharged by a dated row naming the README table as canonical, so the index landed against the canonical scale and not against the placeholder. Precedence is now settled rather than open: the README table is the display authority for the scale; this log is corrected by a new dated row, never a rewrite. The bullet's original text stays as the record of what the risk was at the time it was written.
- **A status-keyed default can mis-rank a genuinely urgent ticket.** TKT-207 is `draft` (→ P6 by the
  default) while the 2026-10-03 roadmap rebase makes session-connect MVP step 2.5 — the expected first
  supersede, recorded by the owning lane in its own file. The imprecision is accepted: the rule's job
  is a shared ordering, not a roadmap ranking.
  **Outcome — the expected supersede did not happen, and the default it would have corrected never
  governed a value:** the `product` lane's evidence-based assessment *replaced* the status-token default
  rather than running alongside it (Decision log row superseded by the 2026-10-03 product-lane row), so
  TKT-207 landed at **P3** from its own evidence — roadmap rank, phase gates, and blocked downstream
  lanes — instead of the P6 the `draft` token would have produced. No lane needed to file a supersede,
  and the mis-ranking this bullet warned about never reached a file. The reasoning above is kept
  because the risk is not hypothetical for the next corpus: any future sweep that keys on status tokens
  re-opens it, and the tie-break/governance rules now published in `docs/tickets/README.md` are the
  durable answer.
- **`P0` remains ambiguous in prose.** The disambiguation is one-directional (header = priority, every
  other occurrence = not a priority), so a reader who meets `P0` in a body sentence still has to know
  which vocabulary they are in. Accepted: renaming the journey-step or invariant-severity tokens would
  break reviewed, cross-linked artifacts (TKT-097:59 records a deliberate KEEP).
- **Index rows for 2xx tickets will show no priority until the index lane sweeps them.** Readers working
  from the index alone see ordering only after that lane lands; this ticket's ACs cover the ticket files
  only. Handoff: PM, at sweep close.
  **Resolved — 2026-10-03 (PM/index lane, same change `1f7bb280` as the sweep):** the index `Priority` column landed in this ticket's own change, carrying all 16 level cells (TKT-200 … TKT-209) and an explicit `—` for the 208 pre-200 rows, defined in the column's own legend as grandfathered and explicitly NOT P10. So a reader working from the index alone can order the live wave today; the gap this bullet warned about existed only between the sweep and the index pass and never shipped. Verified rather than asserted: a header-vs-index cross-check over all 16 levelled tickets returns 16/16 agreement with 0 mismatches (each ticket's `- **Priority:**` header line is the single source of truth; the column mirrors it), and the index table's cell count is uniform at 6 across all 226 rows. The AC-scope asymmetry the bullet noted is unchanged and intentional: AC1–AC7 cover the ticket files, and the index column is the index lane's own bar, discharged by that lane. Original text kept as the record of the risk as written.
- **Grandfathered pre-200 tickets have no value to sort by.** Mitigation is wording, not data: the rule
  text states absence means out-of-scope, not P10 (Decision log row 3).
