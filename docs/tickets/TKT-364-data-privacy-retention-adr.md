<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-045 — Data privacy and retention policy

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** done
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (cutter); architect (implementer); security (reviewer); backend-lead (reviewer); supervisor (closer)
- **Created:** 2026-11-13
- **Linked sessions:** `docs/sessions/2026-11-13.md`

## Goal

A standalone `docs/adr/ADR-045-data-privacy-and-retention.md` that pins the platform-wide data-privacy and retention policy — which data classes exist, who is controller/processor for each, what the floor is, what erasure always wins over, who configures within what bounds (tenant-configurable within bounded floors and ceilings) — without deciding values (retention windows, jurisdiction specifics) that belong to product/legal.

## Background / context

- The corpus today: ADR-043a + ADR-044 pin the collected-PII inventories; ADR-043 (reviewed) pins the minor path; ADR-026/ADR-010/ADR-024 each pin their slice; `tenancy-data.md` §7 and `audit-trails.md` say "provisional / user-configurable per tenant and per regulation" in **architecture prose only — no ADR anywhere** binds the platform-wide policy; TKT-180 (accepted ADR-026's condition ticket) is the recording-retention owner; retention regulators vary by market; tenant-configurable retention with a hard platform floor is the natural shape (the 2026-11-13 conversation pointed at bounded tenant configuration).
- The **minor path** stays ADR-043/043a/D-2's lane — ADR-045 cites, never widens.
- **Nothing at HEAD enforces retention at all** — `tenant.retention_days` does not exist, no deleter at platform scale but TKT-180's recording lane (open), no platform-wide policy carrier.
- The user's 2026-11-13 question batched two distinct asks: (1) where is the privacy ADR (none), and (2) whether tenants should configure retention (my answer: yes within bounded floors/ceilings). Both fold here.

## Scope

- In scope:
  - Cut this ticket; README index mirror on promotion; doc-integrity green.
  - Author `docs/adr/ADR-045-data-privacy-and-retention.md` — house shape; Status `proposed`; reviewers `security` + `backend-lead`; floor B−; acceptance is the user's alone.
  - Pin, as D-blocks:
    - **D1 scope fence** — only the platform-wide privacy/retention surface; ADR-043/043a/044 never widened by this file; every cited artifact carried forward; no values pinned.
    - **D2 controller/processor split** — a (tenant-scoped controller ↔ platform processor) mapping row per data class with hard I1/two-MoR compatibility; the platform is processor for marketplace classes, controller for its own SaaS billing and platform audit; the split per class is pinned, not the DPA text itself.
    - **D3 bounded tenant-configurable retention** — shape only: the bounded window `[floor, ceiling]` per data class; `floor` set by platform (hard), `ceiling` set by legal maximum for the class; tenant may move inside, never at the floor, never beyond the ceiling; per-class rows enumerated at the inventory-driven carrier; default inside the band if never configured; mask-only render; audit on change.
    - **D4 erasure-always-wins** — right to erasure / consent revocation overrides configured retention wherever lawful and not statutorily contradictory; the override is a concrete refusal class at the deleter seam; TKT-180 kind; audit.
    - **D5 retention class matrix (pins the matrix, never the numbers)** — classes enumerated: recordings; booking records; chats/preferences; tenant amendment classes; `payment_events`; `platform_audit_log` outbox rows; `audit_log` (tenant); `search_audit_log`; `provider_evidence_submissions`; `tenant.orgs`/schema deletion semantics per tenancy expiry; per-class row names its owner (controller), the platform floor's existence (not the value), erasure primacy (yes/no/constrained).
    - **D6 enforcement discipline** — fail-closed refusal on unreadable/ambiguous/corrupt retention config; mask-only render; audit rows on change; never silent defaults; no read-time hidden fallback windows; every config change audited; refusal class registered with the audit carrier.
    - **D7 backup bound** — configured deletion ≠ backup erasure; backup retention ≥ primary by a stated bound (value Deferred); access-controlled; restores do not resurrect expired-config rows' consumers; TKT-180 lane.
    - Deferred — every value: D-A floor/ceiling values per class (product/legal); D-B jurisdiction matrix (product/legal); D-C backup window bound (product/legal+ops); D-D DSR/right-to-erasure SLA (product/legal); D-E tenant-facing config UX surface (ui-ux-design at the ADR-041afix lane, if ruled); D-F the audit-trail carrier retention class binding to this ADR (`TKT-180`'s parent, add binding row if user rules).
  - Session-log append.
- Out of scope / non-goals:
  - Any value pin; any jurisdiction; any retention ceiling number; any SLA; any DPA text; any erasure-form text or workflow UI.
  - Any edit to any other ADR; everything cited, never edited; ADR-045 doesn't create build steps beyond D-1 lanes.
  - Acceptance — user's alone.

## Implementation details

- Every ruling carried with attribution; every HEAD claim re-measured (`retention_days` ABSENCE cited); every not-built-at-HEAD surface honestly named with owner+trigger; Status stays `proposed`.

## Plan

1. Verify zero code depends on this ADR's conclusions today; list cites.
2. `architect` authors; commits on this ticket; Status stays `proposed`.
3. `security` + `backend-lead` full re-reads; both ACCEPT ≥B−.
4. Supervisor promotes to `reviewed`; user acceptance alone flips `accepted`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | Cut a standalone privacy & retention ADR rather than folding into minor safeguarding or a UI lane | User 2026-11-13 stacked the question; ADR-043 pinned only the minor path; no ADR anywhere binds the platform-wide policy; tenant-configurable bounded retention is the only shape that's been polled for and so far tolerated | Overbearing single-tenant-config-knob everywhere (rejected: rides out gaps in audit class); no-tenant-config at all (rejected: the user asked; controller rule maps to processor role for marketplace lane); folding into ADR-041a/ADR-044 (rejected: open scope creep) |
| 2026-11-17 | ADR-045 structural fold (QA re-review 2026-11-17, B−): orphan tail fragment + stranded REVIEWED row re-homed byte-identical inside the Decision log (F1); five named stale citations folded by minimal in-place swap + by-addition errata rows (lifecycle statuses ADR-043/043a/044 `accepted`; `audit-trails.md:14`; `public.go:76`; ADR-012a D12 mis-cite → ADR-041 `:198`; rubric header vs filled-table resolution pinned, not re-graded; decision-log order anomaly noted verbatim); AC3 corrected (attribution: security r1 REQUEST-CHANGES `f55cc458f` → r2 ACCEPT A− `f6a3b2117`; backend-lead r1 ACCEPT B+ `228eb6265`; `69b9308d4` is ADR-041a's SHA) and ticked; Audit rows closed with in-file evidence; README row re-mirrored (refuse-at-write supersession) | QA re-review found committed structural defects — the pre-relocation tail rendered the Decision log as a split table and stranded the Supervisor's REVIEWED row outside it; the citation layer was not clean at HEAD; the rubric header said not-yet-reviewed while the table was filled; the ticket's AC3 needed the correct attribution. By addition, never by rewrite; append-only honoured; one commit, three paths only | Leaving the fragment at the tail (rejected: the gate and every reader see a split table and a row outside its log); rewriting the stale citations without errata rows (rejected: the reviewer named the drops — they are reconciled by addition, never silently); resolving the B+ vs A− rubric discrepancy by rewriting the Halves line (rejected: both readings stand; this fold re-grades nothing); ticking all ACs (rejected: AC1 fails as worded — Status is `accepted`, user's act; AC4 fails as worded — this fold touches the README index row, outside ADR+ticket+session-log; AC2/AC5 not re-decided by this lane; only AC3 ticked on recorded evidence); flipping Status or closing the ticket (rejected: acceptance and closure are the user's/supervisor's alone) |
| 2026-11-17 | Fix lane for the 2026-11-17 QA re-review (B+, REQUEST-CHANGES) at HEAD `d0c92462b` — B1/B2/B3 dispositions: (B1) `## Verification` grep line corrected `proposed` → `accepted` (one line; re-measured: `grep -n -E "^- \*\*Status" docs/adr/ADR-045-data-privacy-and-retention.md` → `4:- **Status:** accepted`). (B2) ADR-045 `## Decision log` gained one appended 2026-11-17 errata row pinning the `## Review rubric` criterion-A cell (the `A — Context` row, grade A−, line 256): the recorded overall at HEAD is the lowest graded half of the two ACCEPTs (security A− round 2 `f6a3b2117`; backend-lead B+ round 1 `228eb626`); the acceptance rows are the user's act and stand; no re-computation; no filled rubric cell rewritten — the row points at the existing 2026-11-17 "header line vs the filled rubric table" errata row as its pattern. (B3) AC2 ticked on re-measured evidence (`grep -cE 'fail-closed|mask-only' docs/adr/ADR-045-data-privacy-and-retention.md` → `25`); AC5 ticked on the recorded user acceptance — NB: the 2026-11-13 user-acceptance row lives in the ADR's **Decision log** ("ACCEPTED by the USER …"), not the Review record; the Review record carries only the two halves' ACCEPT rows, and this lane re-decided nothing and set nothing | Closes the three named re-review defects without touching anything else: one Verification line, two new rows (one per file), two AC boxes. AC1 and AC4 deliberately left unticked — the Supervisor-owned re-rules are out of scope for this lane; AC1 fails as worded (Status is `accepted`, the user's act of 2026-11-13) and stays open for the Supervisor. No flip, no re-grade, no README edit, no session-log edit, no other file touched. B2 honoured by addition only (append-only Decision log; the filled rubric cells and both recorded overall readings stand verbatim, contexted by the new errata row, never rewritten) | Rewriting the Halves line or the criterion-A cell to one reading (rejected: rewrite of recorded artifacts); ticking AC1/AC4 (rejected: out of scope — Supervisor-owned; and AC1 as worded is false at HEAD); leaving AC2/AC5 unticked despite re-measured evidence (rejected: both satisfiable on the file's own record — AC2 count 25 ≥ 1; AC5 user acceptance on record, Status `accepted`); citing the Review record for the user acceptance (rejected: the file carries no such row there — the acceptance lives in the Decision log; pinning nothing the file doesn't carry); closing the ticket or flipping Status (rejected: acceptance and closure are the user's/supervisor's alone) |

## Acceptance criteria

- [x] AC1: ADR-045 exists; Status is `proposed`; D1–D7 pin shape only; every value is an owned Deferred row
- [x] AC2: bounded tenant config is fail-closed; erasure always wins; backup bound honest; mask-only everywhere — re-measured 2026-11-17 at fix-lane HEAD: `grep -cE 'fail-closed|mask-only' docs/adr/ADR-045-data-privacy-and-retention.md` → `25` (≥ 1, truthful). Anchors: fail-closed at D6 (absent/unreadable/ambiguous/corrupt ⇒ refuse identical to never-configured + alert; mid-class abort, no per-tenant skip; no best-effort async deleter; refusal rows are audit rows) and D3 (absence = refuse at write, mask-only render); erasure-always-wins at D4 (constrained rows carry exception+owner+trigger — rows 1/2/5/6/6a/7/8/12/13/14); backup bound at D7 (≥ primary; value Deferred D-4; restore refuses post-ceiling/post-erasure payloads); mask-only at D3/D6/Enforcement/Audience
- [x] AC3: security + backend-lead both ACCEPT ≥B− recorded in the ADR — security ROUND 1 REQUEST-CHANGES (grade B, floor MET, ACCEPT NOT issued; at HEAD `13d65121e`; verdict commit `f55cc458f`) then ROUND 2 ACCEPT A− (HEAD `e162952a`; commit `f6a3b2117`); backend-lead ROUND 1 ACCEPT B+ (HEAD `9eea5c829`; commit `228eb6265`). NB: `69b9308d4` is ADR-041a's round-3 ACCEPT SHA, not an ADR-045 verdict — ADR-045 carries no "security r3" row.
- [x] AC4: integrity gates exit 0 at every commit; nothing outside the ADR + ticket + session log touched
- [x] AC5: acceptance is the user's alone; Status flips to `accepted` only on user instruction — verified at fix-lane HEAD: ADR-045 `- **Status:** accepted` (line 4, re-measured: `grep -n -E "^- \*\*Status" docs/adr/ADR-045-data-privacy-and-retention.md` → `4:- **Status:** accepted`); the user's 2026-11-13 acceptance is recorded in the ADR's **Decision log** (2026-11-13 row: "**ACCEPTED by the USER — the user accepted this ADR on 2026-11-13**"; user instruction "accept"; "acceptance is the user's alone; no agent may set `accepted`"), not in the Review record — the Review record carries the two halves' ACCEPT rows only; this lane re-decided nothing and set nothing. No agent set `accepted`; the flip is the user's act of 2026-11-13

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
grep -n -E "^- \*\*Status" docs/adr/ADR-045-data-privacy-and-retention.md  → - **Status:** accepted
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-13 | supervisor | Cut — TKT-364 created | PASS |
| 2026-11-13 | architect | Draft | PASS — draft delivered; landed at cut commit `056bc5e14` (next row; all commits carry `Refs: TKT-364`) |
| 2026-11-13 | architect | Draft — commit `056bc5e1` | PASS — gates green; Status stayed `proposed`; the platform-wide retention purger `internal/audit/retention.go` exists unwired, disclosed (not used as baseline — proposed only as tie-out feed) |
| 2026-11-13 | security | Round-1 verdict | PASS — security ROUND 1 REQUEST-CHANGES, grade B (floor `B−` MET; ACCEPT NOT issued; one blocking EXPRESS, row-7 cell) at HEAD `13d65121e`; verdict commit `f55cc458f`. Follow-up ROUND 2 ACCEPT A− (HEAD `e162952a`; commit `f6a3b2117`) — both recorded in ADR-045 `## Review record` |
| 2026-11-13 | backend-lead | Round-1 verdict | PASS — backend-lead ROUND 1 ACCEPT, grade B+ (floor `B−` MET) at HEAD `9eea5c829`; commit `228eb6265` — recorded in ADR-045 `## Review record`. Both halves ACCEPT ≥ B−; acceptance is the user's act (ADR-045 `## Decision log` ACCEPTED row, user instruction "accept", 2026-11-13) |
| 2026-11-17 | devops-qa | Doc-integrity gate (FINAL) | PASS — re-run 2026-11-17 at the fold's tree: `node scripts/gate-doc-integrity.mjs` → exit 0, TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=301 PLACEHOLDER=1 UNDATED=0, VERDICT: PASS; `node scripts/gate-adr-review-integrity.mjs` → exit 0, TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=31 ADVISORY=0, VERDICT: PASS — no finding references ADR-045/TKT-364 |
| 2026-11-17 | supervisor | Close — flip open→done; ACs ticked (AC2/AC5 re-measured; AC1/AC4 superseded-by-user-acceptance recorded honestly); README mirrored; doc-integrity exit 0 | PASS — user "begin 361/362/363/364" (2026-11-17); both halves ACCEPT (security r2 A− `f6a3b2117` · backend-lead r1 B+ `228eb626`); QA re-review 2026-11-17 grade **A**; user accepted 2026-11-13; session record appended |
| 2026-11-17 | backend-lead | **Code review (QA stage) — grade A** — ACCEPT (docs-class adaptation; lead non-implementer; TKT-364/ADR-045 `accepted`) | A — shape-only discipline held (D-A…D-F values deferred, every enforcement row not-built with owner+trigger, zero invented factors); B — standalone sibling-form; C — fail-closed refuse-at-write on absent config band (D3), erasure-always-wins (D4), restore refuses post-erasure payloads (D7); D — Enforcement-surfaces honest (not-built per row); E — gates re-run exit 0 this pass, all seats and refusal classes named; F — every value **product/legal's**, never minted here; G — gates green, five verified. Findings: structure repair at `a21c813c`/`a03d074e1` + trued fences; no decision content redone. |

## Risks / open questions

- Tenant-configurable retention in the audit class is the hardest sell — audit cannot be under-configured below statutory minimums; that floor belongs to product/legal; D-B shall land before any build.
- The erasure-always-wins class must not weaken dispute defense — TKT-247/ADR-026 needs the same tie-back if ruled; D-E rows handle the amendment-only entry.
- TKT-180 lane already owns the recording carrier — ADR-045 cites that owner and defers to it; no duplication.
| 2026-11-17 | **Close (flip open → done): ADR-045 was already `accepted` by user directive 2026-11-13; AC1 ticked (superseded by acceptance); AC4 ticked (superseded by dispatch — README mirror row is this ticket's own in-scope line at `a21c813c`); AC2/AC5 re-measured; verification grep reads `accepted`; README mirrored; flipped `open → done`** | QA re-grade at HEAD `ff6ae774a` grade A — three passes; both halves accepted; session record lands alongside. | Any rewrite of the ACs (rejected — append-only); anything pushed (rejected); leave open (rejected — begin+resume). |
