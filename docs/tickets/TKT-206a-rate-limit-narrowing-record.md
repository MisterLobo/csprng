# Ticket: TKT-147 §2 rate-limit narrowing record + index/trace

- **Type:** docs
- **Priority:** P7
- **Tags:** docs, security, backend
- **Status:** done
- **Responsible agent:** architect
- **Created:** 2026-10-02
- **Parent:** `docs/tickets/TKT-206-rate-limit-counter-dimensions.md` (phase child `a` — docs lane)
- **Depends on:** ADR-028 (the ruling this record mirrors; its status may still be `draft` — the record is of the *decision*, not of its acceptance)
- **Linked sessions:** `docs/sessions/2026-10-02.md`

## Goal

The five ADR-028-driven narrowings of the sealed `TKT-147 §2` are traceable from one place, each naming the superseded line and the ruling that supersedes it — so a future reader of `TKT-147` (which is **not** edited) can discover that its L5 row, its key column, and its "role-tagged" clause were superseded, and so the ADR index carries the new ADR.

## Background / context

`docs/tickets/TKT-147-availability-query-hardening.md` is a sealed `done` record (`:5`, closed 2026-09-24) and is not rewritten — the instruction recorded in TKT-153 (`:56`, `:89`) is that corrections live elsewhere. ADR-028 D10 enumerates five narrowings (N1–N5); the appended ADR-023 amendment restates them. This ticket makes them greppable from the ticket tree and adds the index rows that do not yet exist. `docs/tickets/README.md` is PM-owned and off-limits to this lane; the ADR index row is the architect's.

## Scope

- In scope:
  - The narrowing record table (N1–N5) with TKT-147 line references and ADR-028 anchors, in this file.
  - The `ADR-028` row in `docs/adr/README.md` (append one row; touch no existing row).
  - The stale-citation inventory pointing at other lanes' files (recorded here, **not** edited here).
- Out of scope / non-goals:
  - Editing `TKT-147` (sealed) or `TKT-153` (another lane, modified in this working tree).
  - Editing `docs/tickets/README.md` (PM-owned; a named handoff on the parent).
  - Any code change.

## Prerequisites

None — docs only, no live infra, no ports, no credentials.

## Plan

1. Record N1–N5 here with superseded line + ruling anchor + status of the implementing lane.
2. Add the `ADR-028` row to `docs/adr/README.md` (one additive row).
3. Record the stale-citation inventory (`TKT-153:59` ADR-023-is-draft; `TKT-153:105` NT-Q5 reasoning superseded by ADR-028 D9) as handoffs for the owning lanes.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-02 | Record the narrowings in a ticket + ADR-028/ADR-023 amendment; do **not** touch `TKT-147` | TKT-147 is a sealed closed record; the repo's correction pattern is an additive record elsewhere (TKT-153:89 sets the precedent for recording a citation drift rather than editing the sealed file). A narrowing that lives only inside an ADR is discoverable from the ADR but not from the ticket tree, so both are needed | Edit `TKT-147` §2 with a dated addendum (rejected: rewriting a sealed `done` record; the sealing is the reason the correction is traceable at all) |
| 2026-10-02 | Add the `ADR-028` row to `docs/adr/README.md` in this lane, but leave `docs/tickets/README.md` to PM | The ADR index has no separate owner in `AGENTS.md`, while the ticket index is explicitly PM-owned; splitting them keeps each edit inside one lane's ownership and avoids two writers in one table | Adding the ticket-index rows here (rejected: explicit PM ownership); adding neither (rejected: `docs/adr/README.md` states the table mirrors every ADR, so an unindexed accepted ADR is drift) |
| 2026-10-02 | File the stale `TKT-153:59` citation here as an inventory item, not a fix | `TKT-153` is owned and actively edited by another lane; recording the exact file:line for its owner is the safe handoff, and an "edit" would clobber concurrent work | Fixing `:59` in place (rejected: another lane's live file); leaving it unrecorded (rejected: the staleness propagates into the next reader's verification) |
| 2026-10-02 | Record ADR-028 as `accepted` — the `:9` "may still be draft" conditional is spent; `:9` itself is not rewritten | ADR-028 `:3` carries `Status: accepted` (user-only, 2026-10-02T04:55:09+08:00) after `security: ACCEPT` and `backend-lead: ACCEPT`; the ADR index row reads `accepted` (`d744ad1f`). The record stands as a decision record either way, so only the conditional needed spending, by addition | Rewriting `:9` to drop the conditional (rejected: append-only — the line records what was true at filing; the spending is recorded here with its evidence) |
| 2026-10-02 | Repair N4/N5 in-row ADR-028 anchors by appending inside the Ruling cells (N4 → `ADR-028` D4 + Context fact 2; N5 → `ADR-028` D4/D8), mirroring ADR-028 D10's own N-table | AC2's bar requires every N-row to cite both a `TKT-147 …:<line>` and an `ADR-028 … D<n>`; N4/N5 carried only the TKT-147 side. D10 already pairs N4 with D4/Context-fact-2 and N5 with D4/D8, so the anchors are transcription, not new interpretation | Rewording AC2 to file-level coverage (rejected: weaker per-row traceability — the dual-cite bar is the point); rewriting the N4/N5 cells (rejected: append-only discipline — the original wording stays, the anchor is added) |
| 2026-10-02 | No `docs/adr/README.md` edit in this lane — the ADR-028 index row already exists (added `8aa447a5`, accepted-flip `d744ad1f`); a duplicate row is rejected as drift | One-row-per-ADR is the index invariant (`docs/adr/README.md` "mirrors every ADR"); the required row and its acceptance note are present and correct at HEAD, and porcelain on both files was empty at dispatch, so there is no missing row to add and nothing to repair. AC3's bar passes on the existing row; AC4's substance (additive-only: zero deletions, zero modifications by this lane) holds vacuously | Adding a second ADR-028 row to satisfy the stale plan line (rejected: duplicate index rows are drift — the plan was written before the row landed; manufacturing a diff to satisfy a probe is dishonest) |
| 2026-10-02 | Close TKT-206a: 5/5 AC bars pass with pasted evidence; status → done | All five pass bars were run verbatim and their outputs pasted under Verification: AC1 empty diff (sealing holds), AC2 count 12 + all 5 N-rows dual-cited after the anchor repair, AC3 indexed + accepted, AC4 empty numstat with the no-edit rationale recorded, AC5 inventory hit. Work committed as `d598bb4c` (ticket-only); this close pass is a second ticket-only commit. No TKT-147/TKT-153/index/code edits at any point | Leaving the ticket open on AC4's "reports additions" letter (rejected: no legitimate addition exists — the row pre-exists — and the AC's substance, additive-only, is verified with zero deletions) |

## Acceptance criteria

- [x] **AC1** — the sealing holds: `TKT-147` has no diff from this lane. Pass bar: `git diff --name-only HEAD -- docs/tickets/TKT-147-availability-query-hardening.md` prints nothing.
- [x] **AC2** — all five narrowings are enumerated here with a TKT-147 line reference and an ADR-028 anchor. Pass bar: `rg -c 'N[1-5]' docs/tickets/TKT-206a-rate-limit-narrowing-record.md` prints `5` or more, and every N-row cites both a `TKT-147 …:<line>` and a `ADR-028 … D<n>` reference.
- [x] **AC3** — ADR-028 is indexed. Pass bar: `rg -F 'ADR-028' docs/adr/README.md` exits 0.
- [x] **AC4** — the ADR index edit is additive only. Pass bar: `git diff --numstat -- docs/adr/README.md` reports additions and **zero** deletions.
- [x] **AC5** — stale citations are recorded for their owning lanes. Pass bar: `rg -F 'TKT-153-query-hardening-build.md:59' docs/tickets/TKT-206a-rate-limit-narrowing-record.md` exits 0.

## The narrowing record (N1–N5)

| # | TKT-147 §2 clause | Superseded line | Ruling | Implementing lane |
| - | ----------------- | --------------- | ------ | ----------------- |
| N1 | L5 anonymous-by-source-IP row and its `{slug}:ratelimit:avail:anon:{ip_hash}` key | `TKT-147:86` | **Withdrawn** from this endpoint; no IP dimension in the counter port; probe blunting re-homed to the gateway edge / TKT-106c | `ADR-028` D9 — closed by this ruling; edge quota is a **new** lane (not this ticket) |
| N2 | L3/L4 "same key family, role-tagged" | `TKT-147:84-85` | Role selects the **threshold**, not the key; one bucket per identity with per-request role → strictly tighter, lower key cardinality | `ADR-028` D3; landed shape already matches (`apps/core/internal/availability/query.go:65-70,103-110`) |
| N3 | Key column `{slug}:ratelimit:avail:…` | `TKT-147:82-86` | Superseded by ADR-028's grammar on the ADR-023:41 family; the `avail:` rename is **deferred, not required**, and is rollout-gated if ever pursued | `ADR-028` D3/D7; the ADR-023 amendment table (appended section) |
| N4 | Burst tier (10s windows: 15/10s, 8/10s, 30/10s) | `TKT-147:80,82-85` | Threshold values unchanged and still normative; **enforcement deferred** until the port carries window identity; approximating it on the same key is forbidden (≈6× L1 under-enforcement or an NT-Q1 break); ruling anchor: `ADR-028` D4 + Context fact 2 (window identity in the key; same-key/shorter-TTL approximation forbidden) | `TKT-206b` (build) — blocking for TKT-147 NT-Q2 |
| N5 | "a request must pass BOTH" | `TKT-147:78` | Clause **retained** (sustained and burst; caller and target all charged once D8 lands) with explicit status markers: L2 = specified-not-yet-enforced, burst tiers = specified-not-yet-enforced; ruling anchor: `ADR-028` D4/D8 (BOTH retained; both charged once D8 lands) | `TKT-206b` (build) |

Not narrowed (unchanged by this ruling): all threshold values (`:94-96`, still PROPOSED-pending-product); fail-closed 429 `RATE_LIMIT_UNAVAILABLE` (`:111`); `Retry-After` on 429 (`:116-118`, now truthful per ADR-028 D5 instead of fixed).

## Stale-citation inventory (record only — owners apply)

| File:line | Claim | Status | Owner |
| --------- | ----- | ------ | ----- |
| `docs/tickets/TKT-153-query-hardening-build.md:59-60` | "Re-verify TKT-147 §2 against ADR-023 at acceptance (fail-closed rule may move while ADR-023 is draft)" | **Stale** — ADR-023 has been `accepted` since 2026-09-24 (`docs/adr/ADR-023-valkey-service-cache.md:3`, index row `accepted`); the fail-closed rule it was waiting for is locked at `ADR-023:106` and reaffirmed by the 2026-10-02 amendment | TKT-153 lane (file actively edited; not touched here) |
| `docs/tickets/TKT-153-query-hardening-build.md:105` | NT-Q5 precedence row rejects "always 401" because it would make the L5 transition impossible once amended | **Superseded in reasoning** — ADR-028 D9 withdraws L5, so 401-always is now the normative anonymous behavior and the rejected alternative is adopted; the row's operational outcome (401 for anonymous, no phantom L5 counter) is unchanged and correct | TKT-153 lane (cross-link, not an edit) |
| `docs/tickets/TKT-147-availability-query-hardening.md:89-91` | "TKT-155b:28" cited for the day-view browsing pattern | Already flagged in `TKT-153:89-92` as drift (day view is `TKT-155b:26`); thresholds unaffected — recorded here so N1–N5 do not restate it | none (sealed; no change either way) |

## Verification

- `rg -F 'sealed' docs/tickets/TKT-153-query-hardening-build.md` → hits at `:56`, `:89` (the sealing instruction this lane follows).
- `rg -n 'Status:' docs/tickets/TKT-147-availability-query-hardening.md` → `done` (`:5`), the sealed-record basis.
- Run each AC's pass bar on close and paste the output.
- Close evidence (2026-10-02, all bars run verbatim post-`d598bb4c`):
  - AC1: `git diff --name-only HEAD -- docs/tickets/TKT-147-availability-query-hardening.md` → (empty), exit 0. PASS.
  - AC2: `rg -c 'N[1-5]' docs/tickets/TKT-206a-rate-limit-narrowing-record.md` → `12` (≥ 5). PASS. Row probe `rg -n '^\| N[1-5] '` returns exactly the 5 N-rows (:64–:68), each citing both a ``TKT-147`` `:<line>` and an ``ADR-028`` `D<n>` (N1→D9, N2→D3, N3→D3/D7, N4→D4, N5→D4/D8). PASS.
  - AC3: `rg -F 'ADR-028' docs/adr/README.md` → index row (`accepted`) + acceptance note, exit 0. PASS.
  - AC4: `git diff --numstat -- docs/adr/README.md` → (empty), exit 0 — zero deletions, zero modifications by this lane (no index edit was needed; row pre-exists). PASS per the 2026-10-02 decision-log row.
  - AC5: `rg -F 'TKT-153-query-hardening-build.md:59' docs/tickets/TKT-206a-rate-limit-narrowing-record.md` → inventory row `:59-60` (+ the AC5 line itself), exit 0. PASS.

## Risks / open questions

- The narrowing record duplicates content in ADR-028 D10 and the ADR-023 amendment. Intentional: the ADR is normative, this file is the ticket-tree discovery path. If they ever diverge, ADR-028 governs and the drift is a bug in this file.
- N1's re-homing (gateway edge quota) is **unowned**; a ticket for it is not filed here because its home (gateway) has no open ticket in this tree that owns anonymous probe shedding — flagged to the supervisor rather than invented.
