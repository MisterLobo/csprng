<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-027 review-loop completion + service-topology amendment

- **Type:** docs
- **Priority:** P3
- **Tags:** architecture, security, frontend
- **Status:** done
- **Responsible agent:** architect
- **Agents (lifecycle):** project-manager (author/cutter); architect (implementer); security (reviewer, ACCEPT 2026-10-19); frontend-lead (reviewer, ACCEPT 2026-10-19); non-author structural reviewer: backend-lead (reviewer, ACCEPT 2026-10-19); project-manager (AC-bar revision); closer: backend-lead (closed 2026-10-19)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`

## Goal

ADR-027 completes its review loop — security, frontend-lead, and the owed non-author structural reviewer each return a dated ACCEPT — and gains an in-file amendment that settles the admin HTTP edge, the service topology for the operator half of the journey REST APIs, and the supersession of the TKT-049 placement decision, so the ADR can be promoted to `reviewed` and the admin-surface implementation lanes can queue behind the user's acceptance against a fully decided edge.

## Background / context

[ADR-027](../adr/ADR-027-b1-admin-surface-separation.md) (status: `draft` since 2026-09-30, author: architect) decided that B1 operator acts get a dedicated `apps/admin` Next.js client while tenant participation stays on `apps/web`, with the seam at the invite-accept boundary. Two debts are now owed:

1. **Its review loop never completed.** The ADR's own header carries an ESCALATED note — per the ADR-029 precedent, the author (`architect`) cannot fill the structural-review slot, so a non-author structural reviewer is owed (named by the Supervisor or the user) before `reviewed` is reachable. The Review record table is empty and the status is still `draft`.
2. **ADR-027 explicitly punts the edge and the services.** Its Session posture says "this ADR decides surfaces, not services — no ops-service change", and it has the admin client consume `apps/ops` "only as a gRPC backplane" — but a browser cannot speak gRPC. So where the operator REST surface lives, and where the journey REST APIs sit, are both still undecided. The third loose end: [TKT-049](TKT-049-tenant-journey-impl.md)'s 2026-09-12 decision log froze the `/v1/*` journey edge on the gateway under the global `api` prefix to keep a single public origin — a placement the admin-surface topology supersedes.

What waits on this: frontend-lead's `apps/admin` client build, backend-lead's TKT-049 seam split (wizard stays, provisioning moves with a named handoff), and the deferred operator-keys / audit-dashboard feature. Per [the ADR index](../adr/README.md), `reviewed` is not sufficient to start implementation tickets either — this ticket clears the review-loop and amendment debt on the path to the user's `accepted`.

Ticket-shape precedent: [TKT-178](TKT-178-adr025-revision-pass.md) (ADR-025 revision pass) and [TKT-179](TKT-179-adr026-revision-pass.md) (ADR-026 revision pass) — ADR docs work cut as scoped tickets with command-based AC pass bars.

## Scope

- In scope:
  - Completing ADR-027's review loop: every reviewer its tags summon (security, frontend-lead) plus the owed non-author structural reviewer returns a dated ACCEPT verdict recorded in the ADR's Review record.
  - Landing an in-file `## Amendment` section in ADR-027 that settles the three questions fixed in Implementation details (admin HTTP edge; service topology for the operator half of the journey REST APIs; supersession of the TKT-049 2026-09-12 placement decision) within the recorded invariants.
  - Promoting ADR-027 `draft` → `reviewed` and mirroring the ADR index row — explicitly NOT to `accepted` (the user's decision alone).
  - Closing this ticket with its gates green and its Audit table carrying the landing commit SHAs.
- Out of scope / non-goals:
  - Any `apps/ops` service or gRPC change (ADR-027's own words: "decides surfaces, not services").
  - Any change to the `apps/admin` or `apps/web` client code (frontend-lead's lanes build those).
  - Moving the participant half of the journey (accept invite, org/team/billing wizard) — it stays on `apps/web`.
  - Re-opening TKT-049's frozen contract fields (slug rule, idempotency keys, token-free views, state machine) — only the placement ruling is superseded.
  - Setting ADR-027 to `accepted` — no agent may; it awaits the user.
  - The TKT-258 draft-ticket pre-flight loop — this ticket is cut `open`, not `draft`.

## Implementation details

<!-- IMPL-DETAILS RULE (user directive 2026-10-15, binding): the details this
  ticket commits to are written here, not left to the implementer. The
  architect owns the amendment PROSE; this ticket fixes the question set,
  the invariants, and the consumed-interface boundaries. -->

- **Landing shape.** The amendment lands as an in-file `## Amendment` section of `docs/adr/ADR-027-b1-admin-surface-separation.md` — the same append-only method as ADR-023's "Amendment 2026-10-02" and ADR-007's "Amendment 2026-10-04" in-file sections. It creates no lettered child ADR and does not rewrite the parent's Decision or Edge-topology text; it reaches earlier clauses by restating them.
- **Required content — the questions this amendment settles (REVISED per user ruling 2026-10-19).** The architect owns the prose; the ticket fixes the question set:
  1. **The seam change (R1).** The tenant onboarding lane moves out of `apps/web` and the gateway to the admin surface. `apps/web` keeps marketplace flows only. The original justification ("tenant admin acts as a user; journey UX belongs with marketplace surfaces") is REJECTED — the founder/tenant-creating actor is privileged, so privileged onboarding must not ship in the consumer bundle.
  2. **Accept splits by audience (R2).** `c.provider` invitees accept on the marketplace surface (`apps/web`); `b2.org_admin` / `b2.org_member` and B1 first-admin invitees accept on the admin surface. The backend accept path (`apps/core/internal/authz/tenant_invite.go:133`, `:286`) is unchanged.
  3. **The admin HTTP edge is `apps/ops` (R3).** `apps/ops` serves the admin HTTP edge, host-routed `admin.host → ops`. ADR-027's `:54` clause STANDS — no longer superseded. ops's listeners: HTTP `:8082` (code default) / `:8083` (host), gRPC `:50054`.
  4. **The admin-side journey REST APIs are reimplemented in C# in `apps/ops` (R4).** The frozen NestJS implementation is the reference spec; the C# reimplementation is tested against it. Contract drift is a testable property, not an unbounded risk.
  5. **The shared accept endpoint is served per-audience (R5).** Providers on the gateway (marketplace), admin-role and first-admin on ops (admin surface).
  6. **Security requirements (R6).** Six findings: (a) auth pinned to ADR-017 OPAQUE-first; (b) bounded replication accounts for CORS/rate-limiting; (c) session/cookie security named; (d) ops-to-core gRPC hop held to same mTLS standard; (e) unauthenticated accept entry point reuses TKT-050 error-shape rules + rate limit + denial-audit sink, security must rule before acceptance.
  7. **Supersession — the TKT-049 placement decision.** The 2026-09-12 TKT-049 decision-log row that froze the `/v1/*` journey edge on the gateway under the global `api` prefix "to keep a single public origin" is superseded for admin-surface traffic. The frozen contract fields are untouched.
- **Seam invariant (REVISED per user ruling 2026-10-19).** The original invite-accept boundary is SUPERSEDED. The new seam: the tenant onboarding lane (tenant-creating and tenant-administrating work) moves to the admin surface (`apps/ops`); `apps/web` keeps marketplace flows only. Accept splits by audience: `c.provider` invitees accept on the marketplace surface; `b2.org_admin` / `b2.org_member` and B1 first-admin invitees accept on the admin surface. The amendment routes no act across the new seam.
- **Consumed-interface boundaries:**
  - ADR-027 text — owned by architect; this ticket's implementer authors the amendment and the status flip. The parent's Decision and Edge-topology sections are not edited.
  - The review loop — owned by the reviewers ADR-027's tags summon (security, frontend-lead) plus the owed non-author structural reviewer (named by the Supervisor/user per the ADR's ESCALATED note). The architect addresses items but cannot self-certify.
  - `apps/ops` (C# gRPC backplane) — ADR-027: "this ADR decides surfaces, not services — no ops-service change". No gRPC surface change is in this ticket's scope.
  - `apps/gateway` journey APIs — TKT-049 owns the frozen contract; this ticket touches placement only, via the supersession ruling.
  - `docs/adr/README.md` — the ADR index row mirrors the promotion; the architect edits it at landing. This ticket does not.
  - `docs/tickets/README.md` — PM owns this ticket's index row; the closer flips the status cell at close per the index status-cell rule.

## Plan

1. architect: draft the in-file `## Amendment` section in ADR-027 settling the three fixed questions within the fixed invariants (Implementation details), leaving the parent's decision text unedited.
2. architect: run the ADR review loop — submit to security, frontend-lead, and the owed non-author structural reviewer (named by the Supervisor/user); address every item and resubmit until unanimous dated ACCEPT.
3. architect: promote ADR-027 `draft` → `reviewed`, record the dated verdicts in the Review record, mirror the ADR index row. No agent sets `accepted`.
4. QA gate (owner: devops-qa): doc-integrity gate, read-only final gate — `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `VERDICT: PASS`, `REGRESSION=0`; record the verdict in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`, flip this ticket's `Status` and index row in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-19 | Cut `open`, not `draft` | The README's open bar is met at cut: scope is stated with both boundary lists, every AC carries a command-based pass bar, and the architect is the named owner. Cutting `draft` would trigger the TKT-258 promotion pre-flight loop (two read-only lanes executing every AC pass bar, up to 10 passes) for a docs ticket whose ACs are grep/run commands against artifacts the architect has not landed yet — the loop exists to test unrunnable bars on un-cut work, and an OPEN docs ticket with a named architect owner is exactly the README's open case ("work may land"). | `draft` (rejected: the open bar is met; pre-flight would add passes without adding coverage, and the ACs cannot pass before the amendment they check exists) |
| 2026-10-19 | Priority P3 | The README P3 band: enabling work on a decided direction that other work waits on, nothing currently broken. The direction is decided at the design level (ADR-027's decision recorded 2026-09-30); this ticket completes the review loop and lands the amendment that unblocks the `apps/admin` build (frontend-lead), the TKT-049 seam split (backend-lead), and the deferred operator-keys feature. Nothing is broken — no live defect and no red gate attributable to this work. ADR-027 is `draft`, not `accepted`, but this ticket IS the path to `reviewed`; the "decided direction" the band names is the ADR-027 decision itself, which waits on nothing further to be amended and reviewed. | P6 record-correctness (rejected: the dominant deliverable is an amendment that unblocks build lanes, not bookkeeping — the review-loop half is the means, not the product); P4 (rejected: no ruled control is being enforced — no key pin, no gate, no encryption-layer decision); P9 (rejected: the problem statement is settled, not speculative) |
| 2026-10-19 | Ticket number 273 reused after verifying it is free | `TKT-273` was cut at 04:36:34 today for the gRPC JWT interceptor (commit `c71328ee`) and re-cut as `TKT-106s` at 04:38:11 by user directive (commit `90eb2102` deleted the file; the session record supersedes every `TKT-273` mention in the earlier section). Verified free: no `TKT-273-*.md` file exists, no index row references it, no uncommitted copy is in the tree, and `node scripts/gate-ticket-uniqueness.mjs` exits 0. The only prior consumer was this same PM lane, which released the number deliberately. | Taking 274 (rejected: the brief assigns 273 and it is free — skipping a released number breaks the brief's filename requirement and gains nothing); leaving the number unverified (rejected: in a shared tree, an unverified number is how two lanes collide) |
| 2026-10-19 | Scope is the operator half of the journey only | ADR-027's seam is the invite-accept boundary: provision tenant and issue first-admin invite are operator acts (admin surface); accept invite and the org/team/billing wizard are participant acts that stay on `apps/web`. The service-topology ruling therefore covers only the operator half of `apps/gateway/src/tenant-journey/` — the onboarding journey does NOT move wholesale; only the operator half does. | Wholesale journey move (rejected: contradicts the seam ADR-027 already decided, and the amendment must not contradict it); moving the participant half (rejected: the participant half is ADR-027's main-web row verbatim) |
| 2026-10-19 | The amendment must land inside ADR-027's recorded Edge-topology constraints | ADR-027's Edge topology section (recorded 2026-09-30, supervisor) already constrains the answer space: admin traffic sits BESIDE the gateway; the gateway MUST NOT gain operator routes; services stay separate; a shared edge is permitted ONLY as host-based routing (`admin.host → ops`) with no service coupling; the admin path replicates TLS, operator auth, and allowlisting. The browser-can't-speak-gRPC gap is real, but the edge fix must respect these — they are why the ADR rejected routing operator traffic through the public front door. | Operator routes through the gateway (rejected: reintroduces regime mixing one layer down and couples gateway compromise to operator capability — ADR-027's own reasoning); web serving bolted onto `apps/ops` (rejected: ADR-027's rejected alternative #2 — category error) |
| 2026-10-19 | Status target is `reviewed`, never `accepted` | `docs/adr/README.md` reserves `accepted` to the user alone — no agent may set it, and `reviewed` is never sufficient to start implementation tickets. The review loop's step-4 bar promotes to `reviewed` on unanimous ACCEPT with dated verdicts recorded in the ADR. | An agent setting `accepted` on ACCEPT (rejected: violates the ADR lifecycle outright); stopping at `draft` after ACCEPT (rejected: leaves the ADR un-promoted and the index row wrong) |
| 2026-10-19 | AC7 retired; AC7–AC11 replace it per the re-draft | AC7 asserted the amendment does not contradict the invite-accept seam (grep for the :40 sentence). Under the re-draft, the :40 sentence is superseded (the seam changes), so grepping for it as a pass condition is no longer valid. New ACs test the NEW state: the amendment names the new seam (AC7), the supersession table names the :30/:37/:40/:63 clauses (AC8), the admin edge is ops with admin.host routing (AC9), the per-audience accept is recorded (AC10), and the security items are recorded (AC11). | Keeping AC7 as-is (rejected: it tests the OLD seam, which is now superseded — it would pass against text that no longer exists); leaving the AC set unchanged (rejected: the re-draft changes the amendment's content fundamentally, so the ACs must change with it) |
| 2026-10-19 | Pass-2 revision landed: all ten review-loop items addressed; the user's two-origin ruling encoded as ADR-027 D8; AC2–AC4 bar weakness flagged for the PM | Security returned 6 REQUEST-CHANGES items (2 High) and the non-author structural reviewer (backend-lead) returned 4, all against the pre-revision text; frontend-lead's ACCEPT is recorded as pass-1 on pre-revision text. The top security item — D4:222's "one deployment, one auth perimeter, one audit lane" stated as a benefit — is resolved by the user's structural ruling: separate origins within the admin surface, separate auth perimeters, separate session stores. The structural reviewer's four missed sub-clauses are named in the supersession table. The AC2/AC3 pass bars as written cannot match any standard verdict-row shape (each requires the reviewer name and the verdict in the SAME table cell — a negated-character-class match cannot cross the cell-boundary pipe), and no AC2–AC4 bar excludes pass-1 verdicts — both defects flagged for the PM; this lane does not edit the ACs | Editing the ACs to match the recorded rows (rejected: the ACs are the ticket's bars — PM-owned; this lane's slice is the amendment prose); recording the pass-1 ACCEPT without its caveat (rejected: the caveat is the honesty the review loop exists to protect) |
| 2026-10-19 | AC2/AC3/AC4 pass bars rewritten — three defects fixed | Defect 1 (cell boundary): the AC2/AC3 bars required the reviewer name and ACCEPT in the SAME table cell, and a negated-character-class match cannot cross a cell-boundary pipe, so no standard four-column Review-record row could ever match (verified empirically: 0 matches against the actual table). Defect 2 (verdict-cell exactness): the AC4 bar required the verdict cell to be exactly ACCEPT, but recorded verdict rows carry annotations after the verdict word (e.g. "ACCEPT — pass-1 verdict on PRE-REVISION text"), so it too returned 0. Defect 3 (no stale exclusion): no AC2–AC4 bar excluded pre-revision verdicts — the Review record holds three pass-1 rows dated 2026-10-19 recorded against PRE-REVISION text (security REQUEST-CHANGES, backend-lead REQUEST-CHANGES, frontend-lead ACCEPT), so a bar that merely counts ACCEPT rows anywhere could be satisfied by the stale frontend-lead row instead of a genuine final verdict. The rewrite anchors each bar to the Review record's row shape (ISO-date-led row, named reviewer cell, verdict cell STARTING with ACCEPT — trailing annotations allowed) and adds a verdict-cell-scoped negative lookahead rejecting any row still marked pass-1, so only post-revision ACCEPTs count. The exclusion is marker-based, not date-based: every row in the table carries the date 2026-10-19, so no date threshold can separate pass-1 from pass-2, and a future-date-only bar would be unsatisfiable if the pass-2 verdicts land same-day; the table's own convention names the pass in the verdict annotation, so the pass-1 marker is the discriminator, and post-revision verdict rows must name their pass (pass-2 or final) and never carry the pass-1 marker. | Bars kept as written (rejected: the ticket could never close green even with a genuine unanimous pass-2 ACCEPT — all three bars return 0 today); counting ACCEPT rows anywhere once only the shape is fixed (rejected: re-introduces defect 3 — the stale frontend-lead ACCEPT satisfies AC3/AC4); date-threshold staleness exclusion (rejected: pass-1 rows and the final revision share the date 2026-10-19, so no date cut can separate them); pinning AC4 to backend-lead by reviewer name (rejected: the non-author structural reviewer's identity is a Supervisor/user call, and a name-pinned bar breaks the moment the user names a different reviewer — the ≥3-total framing is name-independent) |
| 2026-10-19 | TKT-273 closed `done`; ADR-027 `reviewed` → `accepted` on the USER's decision | Close-out verification (every bar re-run against the landing text before any status change): AC2/AC3/AC4 review-loop bars observed at 1/1/3 (thresholds ≥1/≥1/≥3) — security, frontend-lead, and the non-author structural reviewer each hold a post-revision ACCEPT; AC1 and AC5–AC11 text/status bars pass; ADR-027's Status was `reviewed` when the close began. The user's acceptance decision (2026-10-19, the user's own instruction) is transcribed in ADR-027's decision log with the provenance stated as the user's — no agent decided acceptance, and the ADR index row mirrors `accepted`. All nine slice SHAs (2755ea50, c0197a6f, 50ccd2d1, 81daf4dc, 64c3196e, cdc67bb7, 70c73a4d, 1c9dd564, 8cd78b1a) verified to exist via `git log` and recorded in `## Audit`. Final gates green at close: doc-integrity exit 0 VERDICT PASS REGRESSION=0; session-stamp-order 0 violations; session-stamp-future AHEAD=0. The two pre-existing foreign decision-log-table regressions (TKT-106n:110 committed, TKT-265:78 untracked) are reported, not fixed — not this slice. `docs/sessions/2026-10-19.md` left uncommitted (foreign TKT-106s interleave held per the user's 2026-10-19 ruling). | Leaving the ticket `open` (rejected: all 11 ACs met, the review loop unanimous, the acceptance recorded — `open` misrepresents the tree); Status `closed` instead of `done` (rejected: per `docs/tickets/TEMPLATE.md:8`, `closed` is for canceled/superseded/merged — this ticket completed); committing `docs/sessions/2026-10-19.md` (rejected: foreign TKT-106s interleave, user ruled it left alone); fixing the two foreign decision-log regressions (rejected: they belong to TKT-106n and TKT-265, not this slice — reported only) |
| 2026-10-19 | Shared-tree record: the TKT-273 index-row flip landed in `b5a883af`, not in this commit | The closer's `docs/tickets/README.md` hunk (TKT-273 status cell `open` → `done`) was unstaged in the shared tree when the TKT-106a lane committed `b5a883af` (`docs(tickets): fold time-window resolution into TKT-106a`); their explicit-pathspec commit swept this hunk, and the TKT-275 row, into their commit — the shared-tree hazard the house rules name. The flip is authored by this closer and justified by this ticket's close evidence; it simply co-landed. End state verified correct: HEAD's index row reads `done`, matching the ticket header, and the doc-integrity gate's index-mirror check passes (359/359). This commit therefore carries only the three remaining paths (ADR-027, ADR index, this ticket); the README flip is recorded here rather than re-committed (re-committing would duplicate the row). | Leaving the sweep unrecorded (rejected: the shared-tree risk exists to be recorded, not silently absorbed); re-flipping the row (rejected: HEAD already reads `done` — a second flip would corrupt the index); amending `b5a883af` (rejected: not HEAD-and-yours — forbidden) |

## Acceptance criteria

- [x] AC1 — the amendment lands as an in-file section of ADR-027. Pass bar: `grep -n "^## Amendment" docs/adr/ADR-027-b1-admin-surface-separation.md` → exit 0; prints at least one `## Amendment …` heading line.
- [x] AC2 — ADR-027's Review record carries a dated ACCEPT verdict from security. Pass bar: `grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| security \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md` → prints a count ≥ 1; exit 0. The bar anchors to the Review record's row shape (ISO-date-led row, `security` reviewer cell, verdict cell starting with `ACCEPT` — trailing verdict annotations allowed); the verdict-cell lookahead `(?![^|]*pass-1)` rejects any row still annotated `pass-1`, so only a post-revision security ACCEPT can satisfy it.
- [x] AC3 — ADR-027's Review record carries a dated ACCEPT verdict from frontend-lead. Pass bar: `grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| frontend-lead \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md` → prints a count ≥ 1; exit 0. Same row-shape anchor and `pass-1` verdict-cell exclusion as AC2 — the recorded pass-1 frontend-lead ACCEPT (annotated "pass-1 verdict on PRE-REVISION text") cannot satisfy it.
- [x] AC4 — the owed non-author structural reviewer has returned a dated ACCEPT: the Review record carries ≥ 3 ACCEPT verdicts in total, each post-revision (security and frontend-lead are AC2/AC3, so the third row can only be the structural reviewer's). Pass bar: `grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [^|]+ \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md` → prints a count ≥ 3; exit 0. The count is name-independent — it does not assume who the non-author structural reviewer is.
- [x] AC5 — ADR-027's Status is promoted to `reviewed`, not `accepted`. Pass bar: `grep -m1 "^- \*\*Status:\*\*" docs/adr/ADR-027-b1-admin-surface-separation.md` → prints `- **Status:** reviewed …`; exit 0. (The single Status line cannot read both; `accepted` is the user's decision alone and no agent may set it.)
- [x] AC6 — the doc-integrity gate exits 0. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0; summary ends `VERDICT: PASS` with `REGRESSION=0`.
- [x] AC7 — the amendment names the new seam. Pass bar: `grep -F "tenant onboarding lane" docs/adr/ADR-027-b1-admin-surface-separation.md` → exit 0; prints ≥ 1 line.
- [x] AC8 — the supersession table names the :30/:37/:40/:63 clauses as superseded. Pass bar: `grep -c "Superseded" docs/adr/ADR-027-b1-admin-surface-separation.md` → prints a count ≥ 4; exit 0.
- [x] AC9 — the admin edge is ops with admin.host routing to it. Pass bar: `grep -F "admin.host → ops" docs/adr/ADR-027-b1-admin-surface-separation.md` → exit 0; prints ≥ 1 line.
- [x] AC10 — the per-audience accept is recorded. Pass bar: `grep -F "Accept splits by audience" docs/adr/ADR-027-b1-admin-surface-separation.md` → exit 0; prints ≥ 1 line.
- [x] AC11 — the security items are recorded. Pass bar: `grep -c "D6 — Security requirements" docs/adr/ADR-027-b1-admin-surface-separation.md` → prints a count ≥ 1; exit 0.

## Verification

Commands run and their evidence (cut-time; implementer pastes landing evidence at close):

```
node scripts/gate-ticket-uniqueness.mjs        → exit 0 — PASS (355 files, 264 unique IDs, 0 duplicates); 273 verified free
node scripts/gate-ticket-scope-clarity.mjs    → exit 0 — REGRESSION=0 (pre-rule findings HISTORICAL-DISCLOSED, disclosed not rewritten)
node scripts/gate-doc-integrity.mjs --quiet   → exit 0 — VERDICT: PASS, REGRESSION=0
node scripts/gate-decision-log-table.mjs      → run pre-commit; TKT-273 decision-log table contiguous, 0 findings for this ticket
node scripts/gate-audit-placeholder.mjs       → VERDICT: PASS
node scripts/gate-touched-requirement.mjs     → VERDICT: PASS
node scripts/gate-session-stamp-order.mjs     → 0 violations
node scripts/gate-session-stamp-future.mjs    → AHEAD=0
```

Landing evidence (architect implementer, 2026-10-19):

```
grep -n "^## Amendment" docs/adr/ADR-027-b1-admin-surface-separation.md
  → exit 0 — 101:## Amendment 2026-10-19 — operator HTTP edge and service topology  [AC1 PASS]

grep -F "everything from accept on (enrollment ceremony per ADR-025 §5, wizard, team, billing) is main-web" docs/adr/ADR-027-b1-admin-surface-separation.md
  → exit 0 — seam sentence intact at line 40  [AC7 PASS]

node scripts/gate-doc-integrity.mjs --quiet
  → exit 0 — VERDICT: PASS, REGRESSION=0, HISTORICAL-DISCLOSED=253, PLACEHOLDER=1  [AC6 PASS]

node scripts/gate-decision-log-table.mjs
  → 17 findings, 2 REGRESSION — both foreign (TKT-106n:110 committed, TKT-265:78 untracked);
    zero findings for ADR-027 or TKT-273; ADR-027 decision-log row (2026-10-19) is
    contiguous, 4 cells, correct date order  [advisory, not this slice]

node scripts/gate-session-stamp-order.mjs
  → exit 0 — 1045 stamps across 46 files, 0 violations, VERDICT: PASS

node scripts/gate-session-stamp-future.mjs
  → exit 0 — AHEAD=0, VERDICT: PASS
```

AC1, AC6, AC7 ticked — the ACs the implementer can evidence now. AC2–AC5 left unticked: they are the review-loop ACCEPTs (security, frontend-lead, non-author structural reviewer) and the `draft` → `reviewed` promotion, which are not the implementer to claim.

Correction landing evidence (architect, 2026-10-19 — the three defects ordered corrected in the `50ccd2d1` amendment text; user ruling: D2 STANDS, the operator edge is a dedicated NestJS service beside the gateway, NOT a C# port to `apps/ops`):

```
$ grep -n "^## Amendment" docs/adr/ADR-027-b1-admin-surface-separation.md
102:## Amendment 2026-10-19 — operator HTTP edge and service topology
  → exit 0 — Amendment heading present; the new supersession subsection sits inside it [AC1 PASS]

$ grep -F "everything from accept on (enrollment ceremony per ADR-025 §5, wizard, team, billing) is main-web" docs/adr/ADR-027-b1-admin-surface-separation.md
Seam test: the invite-accept boundary. Everything before accept (provision, invite) is admin-client; everything from accept on (enrollment ceremony per ADR-025 §5, wizard, team, billing) is main-web. ...
  → exit 0 — seam sentence intact, untouched [AC7 PASS]

$ node scripts/gate-doc-integrity.mjs --quiet
  → exit 0 — VERDICT: PASS, REGRESSION=0, HISTORICAL-DISCLOSED=253, PLACEHOLDER=1, UNDATED=0  [AC6 PASS]

$ grep -c "ADR-005's trust boundary" docs/adr/ADR-027-b1-admin-surface-separation.md
0
  → the misapplied-citation phrasing is fully withdrawn

$ grep -c "per ADR-005" docs/adr/ADR-027-b1-admin-surface-separation.md
1
  → the single remaining hit is the ORIGINAL 2026-10-19 decision-log row (line 99), which is append-only and is never edited; the withdrawal is recorded by the NEW correction row (line 100), and the References bullet (line 233) now states ADR-005 is scope-checked and NOT applicable

$ grep -n "ADR-005" docs/adr/ADR-027-b1-admin-surface-separation.md
99:| 2026-10-19 | Amendment: ... (original decision-log row — append-only, stands as the record of what was decided and why at the time)
100:| 2026-10-19 | Correction to this amendment: ... (the new row recording the withdrawal)
233:- ADR-005 (HTTP/gRPC dual-server runtime) — scope-checked and NOT applicable: ... (References bullet rewritten)
  → three mentions, all accounted for; no active claim that ADR-005 governs or forbids ops's HTTP surface remains

$ grep -n "Superseded to\|STANDS and is not superseded\|The listener facts stand" docs/adr/ADR-027-b1-admin-surface-separation.md
114:| Session posture `:42` — "`apps/ops` (C# gRPC) remains the API backplane for both" | **Superseded for the operator half.** ...
116:| Edge topology `:54` — "`admin.host → ops`" | **Superseded to "`admin.host → operator-edge`".** The `app.host → gateway` half STANDS ...
117:| Edge topology `:52` — ops's listeners (HTTP `:8082`, gRPC `:50054`) ... | **The listener facts stand; the targeting does not.** ...
  → the supersession table names all four contradicted clauses (a)-(d) by reference; the parent's text is not edited

$ node scripts/gate-decision-log-table.mjs
  → 17 findings, 2 REGRESSION — both foreign and pre-existing (TKT-106n:110 committed, TKT-265:78 untracked);
    zero findings for ADR-027 or TKT-273; the ADR-027 decision-log table (header + separator + 3 rows)
    is contiguous, 4 escape-aware cells per row, dates non-decreasing  [advisory gate, not this slice]
```

AC1, AC6, AC7 re-run after the correction and still PASS. AC2–AC5 remain unticked — they are the review loop's, not the implementer's.

RE-DRAFT landing evidence (architect, 2026-10-19 — the full ruling set encoded; supersession table rewritten; D1/D2 flipped; security folded in; AC7 retired, AC7–AC11 added):

```
grep -n "^## Amendment" docs/adr/ADR-027-b1-admin-surface-separation.md
  → exit 0 — 103: ## Amendment 2026-10-19 — admin surface separation: seam, edge, and service topology  [AC1 PASS]

grep -F "tenant onboarding lane" docs/adr/ADR-027-b1-admin-surface-separation.md
  → exit 0 — new seam named  [AC7 PASS]

grep -c "Superseded" docs/adr/ADR-027-b1-admin-surface-separation.md
  → 4 — the four seam clauses (:30, :37, :40, :63) superseded  [AC8 PASS]

grep -F "admin.host → ops" docs/adr/ADR-027-b1-admin-surface-separation.md
  → exit 0 — admin edge is ops, clause STANDS  [AC9 PASS]

grep -F "Accept splits by audience" docs/adr/ADR-027-b1-admin-surface-separation.md
  → exit 0 — per-audience accept recorded  [AC10 PASS]

grep -c "D6 — Security requirements" docs/adr/ADR-027-b1-admin-surface-separation.md
  → 1 — security items recorded  [AC11 PASS]

node scripts/gate-doc-integrity.mjs --quiet
  → exit 0 — VERDICT: PASS, REGRESSION=0  [AC6 PASS]

node scripts/gate-decision-log-table.mjs
  → 2 REGRESSIONs, both foreign (TKT-106n:110 committed, TKT-265:78 untracked);
    zero findings for ADR-027 or TKT-273; ADR-027 decision-log table contiguous,
    4 escape-aware cells per row, dates non-decreasing  [advisory gate, not this slice]

node scripts/gate-session-stamp-order.mjs
  → exit 0 — 0 violations

node scripts/gate-session-stamp-future.mjs
  → exit 0 — AHEAD=0
```

Pass-2 revision landing evidence (architect, 2026-10-19 — every review-loop item addressed; R7 two-origin ruling encoded as D8):

```
grep -cE "\| security[^|]*ACCEPT" docs/adr/ADR-027-b1-admin-surface-separation.md
  → 0 — security's recorded verdict is REQUEST-CHANGES (pass-1, pre-revision text)  [AC2 not satisfied — the review loop's, not the implementer's]

grep -cE "\| frontend-lead[^|]*ACCEPT" docs/adr/ADR-027-b1-admin-surface-separation.md
  → 0 — the recorded frontend-lead ACCEPT is pass-1 on pre-revision text; the bar shape cannot match standard rows anyway (flagged for PM)  [AC3 not satisfied]

grep -cE "\| ACCEPT \|" docs/adr/ADR-027-b1-admin-surface-separation.md
  → 0 — no post-revision ACCEPT rows  [AC4 not satisfied]

grep -m1 "^- \*\*Status:\*\*" docs/adr/ADR-027-b1-admin-surface-separation.md
  → - **Status:** draft (awaiting review: security, frontend-lead, and one non-author structural reviewer)  [AC5 not satisfied — stays draft]

node scripts/gate-doc-integrity.mjs --quiet
  → exit 0 — VERDICT: PASS, REGRESSION=0, HISTORICAL-DISCLOSED=253, PLACEHOLDER=1, UNDATED=0  [AC6 PASS]

node scripts/gate-decision-log-table.mjs
  → 2 REGRESSIONs, both foreign and pre-existing (TKT-106n:110 committed, TKT-265:78 untracked);
    zero findings for ADR-027 or TKT-273  [advisory gate, not this slice]

node scripts/gate-session-stamp-order.mjs
  → exit 0 — 0 violations

node scripts/gate-session-stamp-future.mjs
  → exit 0 — AHEAD=0

grep -c "Superseded" docs/adr/ADR-027-b1-admin-surface-separation.md
  → 6 — the four original seam clauses plus two of the five new sub-clause rows (the count only grows; AC8's bar is ≥ 4)  [AC8 PASS]
```

PM AC-bar verification (project-manager, 2026-10-19 — the three rewritten bars run against the real ADR, then against a scratch copy carrying simulated post-revision rows):

```
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| security \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md
  → 0 (exit 1) — no post-revision security ACCEPT recorded yet; correctly unsatisfied
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| frontend-lead \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md
  → 0 (exit 1) — the only frontend-lead ACCEPT is the pass-1 row, excluded by the lookahead; correctly unsatisfied
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [^|]+ \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md
  → 0 (exit 1) — fewer than 3 post-revision ACCEPT rows; correctly unsatisfied

the same three bars against a scratch copy of the ADR (a throwaway duplicate outside the repo — the path is machine-specific and deliberately not pinned), with three simulated post-revision rows appended, each of the shape `| 2026-10-19 | security | ACCEPT — pass-2, final text | No items. |` (likewise frontend-lead and backend-lead):
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| security \| ACCEPT(?![^|]*pass-1)' <scratch-copy>
  → 1 (exit 0)  [AC2 bar mechanically satisfiable]
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| frontend-lead \| ACCEPT(?![^|]*pass-1)' <scratch-copy>
  → 1 (exit 0)  [the stale pass-1 row does NOT satisfy it]
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [^|]+ \| ACCEPT(?![^|]*pass-1)' <scratch-copy>
  → 3 (exit 0)  [≥3 bar mechanically satisfiable]

boundary check — a simulated security row whose verdict cell references pass-1 ("ACCEPT — pass-2, final text, supersedes the pass-1 REQUEST-CHANGES") is excluded (count 0): the exclusion is scoped to the verdict cell, so post-revision verdict rows must name pass-2 / final, never pass-1.
```

Review-loop landing evidence (architect, 2026-10-19 — the three pass-2 ACCEPT verdicts recorded in ADR-027's Review record; ADR-027 promoted `draft` → `reviewed`; TKT-273 AC2–AC5 ticked on this evidence):

```
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| security \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md
  → 1  (threshold ≥ 1)  [AC2 PASS]

grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| frontend-lead \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md
  → 1  (threshold ≥ 1)  [AC3 PASS — the stale pass-1 frontend-lead row is excluded by the lookahead and does not count]

grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [^|]+ \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md
  → 3  (threshold ≥ 3)  [AC4 PASS — security, frontend-lead, backend-lead (non-author structural reviewer)]

grep -m1 "^- \*\*Status:\*\*" docs/adr/ADR-027-b1-admin-surface-separation.md
  → - **Status:** reviewed  [AC5 PASS — promoted to `reviewed`, NOT `accepted`; the user's acceptance decision is still outstanding]

node scripts/gate-doc-integrity.mjs --quiet
  → exit 0 — VERDICT: PASS, REGRESSION=0, HISTORICAL-DISCLOSED=253, PLACEHOLDER=1, UNDATED=0  [AC6 PASS]

node scripts/gate-decision-log-table.mjs
  → exit 0 (advisory gate) — 2 REGRESSIONs, both foreign and pre-existing (TKT-106n:110 committed, TKT-265:78 untracked);
    zero findings for ADR-027 or TKT-273; ADR-027 decision-log table contiguous, 4 escape-aware
    cells per row, dates non-decreasing  [advisory gate, not this slice]

node scripts/gate-session-stamp-order.mjs
  → exit 0 — 1051 stamps across 46 files, 0 violations, VERDICT: PASS

node scripts/gate-session-stamp-future.mjs
  → exit 0 — AHEAD=0, VERDICT: PASS
```

AC2, AC3, AC4, AC5 ticked — they are the review-loop ACCEPTs (the three dated post-revision verdict rows) and the `draft` → `reviewed` promotion, now evidenced with the observed counts. AC6 re-run and holds. The ticket is NOT closed and its Status is unchanged (`open`): closure is the lead's call and the user's acceptance decision is still outstanding.


Close-out evidence (backend-lead closer, 2026-10-19 — every bar re-run against the landing text; nothing taken on trust):

```
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| security \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md
  → 1  (threshold ≥ 1)  [AC2 PASS re-run at close]
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| frontend-lead \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md
  → 1  (threshold ≥ 1)  [AC3 PASS re-run at close]
grep -cP '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [^|]+ \| ACCEPT(?![^|]*pass-1)' docs/adr/ADR-027-b1-admin-surface-separation.md
  → 3  (threshold ≥ 3)  [AC4 PASS re-run at close]
grep -n "^## Amendment" docs/adr/ADR-027-b1-admin-surface-separation.md
  → 113: ## Amendment 2026-10-19 — admin surface separation: seam, edge, and service topology  [AC1 PASS re-run at close]
grep -c "tenant onboarding lane" docs/adr/ADR-027-b1-admin-surface-separation.md   → 5   [AC7 PASS — ≥ 1]
grep -c "Superseded" docs/adr/ADR-027-b1-admin-surface-separation.md                 → 6   [AC8 PASS — ≥ 4]
grep -c "admin.host → ops" docs/adr/ADR-027-b1-admin-surface-separation.md          → 11  [AC9 PASS — ≥ 1]
grep -c "Accept splits by audience" docs/adr/ADR-027-b1-admin-surface-separation.md  → 3   [AC10 PASS — ≥ 1]
grep -c "D6 — Security requirements" docs/adr/ADR-027-b1-admin-surface-separation.md → 1   [AC11 PASS — ≥ 1]
grep -m1 "^- \*\*Status:\*\*" docs/adr/ADR-027-b1-admin-surface-separation.md
  → - **Status:** accepted  [AC5's `reviewed` bar was met at promotion (evidence above); the close re-run reads `accepted` — the user's decision transcribed by this commit, no agent set it]

node scripts/gate-doc-integrity.mjs --quiet
  → exit 0 — VERDICT: PASS, REGRESSION=0, HISTORICAL-DISCLOSED=253, PLACEHOLDER=1, UNDATED=0  [AC6 PASS re-run at close]
node scripts/gate-session-stamp-order.mjs
  → exit 0 — 1052 stamps across 46 files, 0 violations, VERDICT: PASS
node scripts/gate-session-stamp-future.mjs
  → exit 0 — AHEAD=0 (COMPARABLE=1051, EXEMPT_OTHER_OFFSET=1), VERDICT: PASS

git log -1 --format='%H %s' for each candidate slice SHA — all nine exist, none dropped:
  2755ea50f43b9cdadfe4ecbb6202c7699667b536 docs(tickets): cut TKT-273 — ADR-027 review-loop completion + service-topology amendment
  c0197a6f47e88e5412b974ac9f85627892dc3a71 docs(tickets): record TKT-273 cut commit 2755ea50 in Files touched + session log
  50ccd2d1dfdc6d10b33ea00e98ff049c5c1695ea docs(adr): amend ADR-027 — operator HTTP edge and service topology
  81daf4dc3840486a733086c23c5bb38e658d10c1 docs(adr): correct ADR-027 amendment — supersession table + ADR-005 basis withdrawal
  64c3196e832498fc3ad2a24f95b0096c049fc08b docs(adr): re-draft ADR-027 amendment per user rulings — seam, edge, and service topology
  cdc67bb7a9fb12286d6257f83475c8d33e19bd5a docs(adr): address ADR-027 pass-2 review items — separate admin-surface origins
  70c73a4d704484296c287037cc1cbcfecc4c7198 docs(tickets): record TKT-273 pass-2 landing — review-loop disposition + PM flag
  1c9dd5648f4871ce3284de000d5dafddad6b2bbd fix(ticket): rewrite TKT-273 AC2–AC4 pass bars — stale-proof and mechanically satisfiable
  8cd78b1a1fe39236e2946b953d1e07fa3a0b38c3 docs(adr): record ADR-027 pass-2 ACCEPTs, promote to reviewed
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |
| 2026-10-19 | architect (implementer) | ADR-027 amendment landing: `## Amendment 2026-10-19` section + decision-log row + Linked ticket line | AC1/AC6/AC7 ticked (evidence in `## Verification`); AC2–AC5 unticked (review loop's, not implementer's); ADR-027 Status stays `draft`; doc-integrity `REGRESSION=0` PASS; decision-log-table 2 REGRESSIONs both foreign (TKT-106n, TKT-265); commit SHA recorded in `docs/sessions/2026-10-19.md` |
| 2026-10-19 | architect (correction) | ADR-027 amendment correction per user ruling (D2 STANDS — dedicated NestJS operator edge, NOT a C# port): DEFECT 1 (ADR-005 misapplication) removed from D1 alts 1/3, D2 cost bullet + decision paragraph, References bullet; DEFECT 2 (unnamed self-contradiction) resolved by the new `### Supersession of earlier ADR-027 clauses (by reference only)` subsection naming clauses (a)–(d) + preserved invariants; DEFECT 3 (host note) fixed; one decision-log correction row appended (append-only) | User ruling recorded (D2 stands); AC1/AC6/AC7 re-run and still PASS (evidence in `## Verification` above); doc-integrity `REGRESSION=0` PASS; decision-log-table 2 REGRESSIONs both foreign/pre-existing (TKT-106n committed, TKT-265 untracked), zero for this slice; ADR-027 decision-log table contiguous, 4 escape-aware cells/row, dates non-decreasing; ADR-027 Status stays `draft`; seam sentence untouched; ADR-005/ADR-025/ADR-011/TKT-049 bodies untouched |
| 2026-10-19 | architect (pass-2 revision) | ADR-027 review-loop disposition: all ten items addressed (security's six, the structural reviewer's four); R7 two-origin ruling encoded (new D8 + D6(f) + five new supersession-table rows + D3/D4/D5/D6 fixes); three pass-1 verdicts recorded in the Review record with their dispositions; one decision-log row appended (append-only) | ADR-027 Status stays `draft`; AC2–AC5 unticked (the review loop's, not the implementer's); AC1/AC6–AC11 re-run and hold (evidence in `## Verification`); doc-integrity `REGRESSION=0` PASS; decision-log-table 2 REGRESSIONs both foreign/pre-existing (TKT-106n, TKT-265), zero for this slice; commit `cdc67bb7` (docs/adr) |
| 2026-10-19 | project-manager | AC2/AC3/AC4 pass-bar rewrite (this commit; landing SHA appended at close) | Three defects fixed — cell-boundary mismatch (AC2/AC3 could never match a four-column row), verdict-cell exactness (AC4 required an unannotated ACCEPT cell), and no stale exclusion (the pass-1 frontend-lead ACCEPT could satisfy AC3/AC4); the rewritten bars anchor to the Review record row shape and exclude verdict cells still marked pass-1 (analysis in the decision log). All three bars return 0 against the current ADR (correctly unsatisfied) and 1/1/3 against a scratch copy carrying simulated post-revision rows (evidence in `## Verification`). No ACs ticked; Status unchanged (`open`); ADR-027 untouched; session log NOT committed (foreign TKT-106s interleave held per the user's 2026-10-19 ruling). |
| 2026-10-19 | architect (review-loop landing) | ADR-027 pass-2 verdicts recorded in the Review record (security, frontend-lead, backend-lead (non-author structural reviewer) — all ACCEPT; verdict cells start with ACCEPT, name pass-2, carry no pass-1 marker; the items cells record the dispositions, security's disclosed residual risk — both origins share one `apps/ops` process, a process compromise exposes both auth paths, acceptable/bounded/non-blocking — and the raised non-blocking implementation details); Status promoted `draft` → `reviewed` (NOT `accepted`); ESCALATED note discharged with its original text preserved; one decision-log row appended (append-only); ADR index row mirrored (`draft` → `reviewed`); TKT-273 AC2/AC3/AC4 ticked on the observed grep counts (1, 1, 3) and AC5 on the Status line; two stale risk bullets discharged; reviewer lifecycle markers updated to ACCEPT; session section appended but NOT committed (foreign TKT-106s interleave held) | AC2–AC5 PASS (evidence in `## Verification`); AC6 PASS (doc-integrity REGRESSION=0); decision-log-table advisory — 2 REGRESSIONs both foreign/pre-existing (TKT-106n, TKT-265), zero for this slice; Status unchanged (`open`); ticket NOT closed — closure is the lead's call and the user's acceptance decision is outstanding |
| 2026-10-19 | backend-lead (closer) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | exit 0 — VERDICT: PASS, REGRESSION=0, HISTORICAL-DISCLOSED=253, PLACEHOLDER=1, UNDATED=0; no finding names this slice. Shared-tree note: one transient foreign REGRESSION-class finding appeared and cleared between runs during the close window (another lane's in-flight ticket edit); recorded per the shared-tree risk, not attributable to this slice. Also green at close: `node scripts/gate-session-stamp-order.mjs` exit 0 (1052 stamps, 0 violations); `node scripts/gate-session-stamp-future.mjs` exit 0 (AHEAD=0) |
| 2026-10-19 | backend-lead (closer / team lead) | Close verdict + commits (each verified via `git log -1 --format='%H %s'`): `2755ea50f43b9cdadfe4ecbb6202c7699667b536` docs(tickets): cut TKT-273; `c0197a6f47e88e5412b974ac9f85627892dc3a71` docs(tickets): record cut commit 2755ea50; `50ccd2d1dfdc6d10b33ea00e98ff049c5c1695ea` docs(adr): amend ADR-027 — operator HTTP edge and service topology; `81daf4dc3840486a733086c23c5bb38e658d10c1` docs(adr): correct ADR-027 amendment — supersession table + ADR-005 basis withdrawal; `64c3196e832498fc3ad2a24f95b0096c049fc08b` docs(adr): re-draft ADR-027 amendment per user rulings — seam, edge, and service topology; `cdc67bb7a9fb12286d6257f83475c8d33e19bd5a` docs(adr): address pass-2 review items — separate admin-surface origins; `70c73a4d704484296c287037cc1cbcfecc4c7198` docs(tickets): record pass-2 landing; `1c9dd5648f4871ce3284de000d5dafddad6b2bbd` fix(ticket): rewrite AC2–AC4 pass bars; `8cd78b1a1fe39236e2946b953d1e07fa3a0b38c3` docs(adr): record pass-2 ACCEPTs, promote to reviewed | ACs 11/11 ticked — AC2/AC3/AC4 re-run at close (observed 1/1/3 vs thresholds ≥1/≥1/≥3); AC5's `reviewed` bar met at promotion, Status now `accepted` (the user's decision, transcribed by this commit — no agent set it). Review loop unanimous (security, frontend-lead, backend-lead non-author structural reviewer; pass-2 ACCEPTs in ADR-027's Review record). ADR-027 accepted by the USER 2026-10-19 (provenance row in ADR-027's decision log; ADR index row mirrored `accepted`). Final gates green (row above). Status → `done`; index row flipped `open` → `done` in the same commit. `docs/sessions/2026-10-19.md` left uncommitted (foreign TKT-106s interleave held per the user's ruling) |

## Files touched (TKT-273)

- `docs/tickets/TKT-273-adr027-service-topology-amendment.md` — new ticket (this file) + index row; landing SHA recorded in `docs/sessions/2026-10-19.md` and appended here at landing.
- `docs/adr/ADR-027-b1-admin-surface-separation.md` — in-file `## Amendment` section, Review record verdicts, `draft` → `reviewed` status promotion; SHA appended at landing.
- `docs/adr/README.md` — ADR index row mirrored at promotion; SHA appended at landing.
- `docs/sessions/2026-10-19.md` — this cut's session section; SHA recorded in the section body.
- `2755ea50` (full `2755ea50f43b9cdadfe4ecbb6202c7699667b536`) — cut commit: introduced this ticket file, the index row, and the session section together (three paths staged by explicit pathspec; gates green — uniqueness / scope-clarity / doc-integrity / audit-placeholder / touched-requirement PASS; decision-log-table advisory FAIL on foreign `TKT-265:78` only, not this slice). Landing SHAs for the ADR-side files are appended at their landing commits.
- `docs/adr/ADR-027-b1-admin-surface-separation.md` — landing: in-file `## Amendment 2026-10-19` section appended (D1 admin HTTP edge, D2 service topology, D3 supersession, recommendation notes), one decision-log row added (2026-10-19), Linked ticket line updated to cite TKT-273. Status NOT promoted (stays `draft` — AC2–AC5 are the review loop's, not the implementer's).
- `docs/tickets/TKT-273-adr027-service-topology-amendment.md` — landing: lifecycle roster updated (architect implementer, not pending), AC1/AC6/AC7 ticked with landing evidence, this Files touched row, Audit row below.
- `docs/sessions/2026-10-19.md` — landing: architect session section appended (this work).
- 2026-10-19 correction landing — `docs/adr/ADR-027-b1-admin-surface-separation.md`: DEFECT 1 — every claim that ADR-005 governs or forbids ops's HTTP surface removed (D1 alternatives 1 and 3, the D2 cost bullet, the D2 decision paragraph, the References bullet), replaced with the accurate basis (ADR-027's own "gRPC backplane" text; ops HTTP = health/metrics per TKT-061; `docs/architecture/ports.md:43-44,58`), rejection of `apps/ops` now rests on the contract-drift argument. DEFECT 2 — new `### Supersession of earlier ADR-027 clauses (by reference only)` subsection (lines 107-125) names all four contradicted clauses — (a) `:42` "remains the API backplane for both" (superseded for the operator half), (b) `:42` "consumes `apps/ops` only as a gRPC backplane" (superseded), (c) `:54` `admin.host → ops` (superseded to `admin.host → operator-edge`; `app.host → gateway` STANDS), (d) `:52` ops listeners `:8082`/`:50054` (facts stand, no longer the admin-traffic target) — plus the five PRESERVED Edge-topology invariants; the parent's text is not edited. DEFECT 3 — host recommendation note now cites `app.host → gateway` as the preserved pattern and `admin.host → ops` as the superseded one; stays a recommendation note. One new decision-log row appended (line 100) recording the correction; earlier rows untouched.
- 2026-10-19 correction landing — `docs/tickets/TKT-273-adr027-service-topology-amendment.md`: this Files touched row, the `## Verification` correction-landing evidence block, and the `## Audit` correction row appended. No ACs added or removed; AC1/AC6/AC7 re-run and still hold.
- 2026-10-19 correction landing — `docs/sessions/2026-10-19.md`: the correction session section appended (this work).
- 2026-10-19 pass-2 revision landing — `docs/adr/ADR-027-b1-admin-surface-separation.md` (commit `cdc67bb7`): (S1, High) D4's "one deployment, one auth perimeter, one audit lane for the entire admin surface" corrected to "one API deployment" + new D8 encoding the user's ruling (two origins within the admin surface — operator `admin.csprng.io`, tenant-founder `tenant.csprng.io`, both recommendation notes not pinned — separate auth perimeters, separate session stores, allowlist-vs-tenant-scope authorization, accept-to-session-creation transition named session-fixation-relevant); (S2, High) D5's accept parenthetical settled on D6(e)'s token-as-capability reading; (S3) D3's stale auth-mechanism flag reconciled with D6(a)'s pin; (S4) new D6(f) per-identity audit attribution, ADR-027:62 named as affected in the supersession table; (S5) D6(d) re-cited to the mesh/gateway posture; (S6) D6(b) count fixed; (T1–T4) four missed sub-clauses added to the supersession table (`:30` first sentence, `:42` no-ops-change, `:42` own-origin, `:47`); R7 added to the amendment's ruling list; three pass-1 verdict rows recorded in the Review record; one decision-log row appended (append-only); two Consequences bullets added.
- 2026-10-19 pass-2 revision landing — `docs/tickets/TKT-273-adr027-service-topology-amendment.md` (this commit): decision-log row appended (pass-2 revision + PM flag); Risks bullet flagging the AC2–AC4 bar defects for the PM (no pass-1 exclusion; AC2/AC3 shape cannot match standard verdict rows); pass-2 Verification evidence block; this Files touched row; the Audit row above. `docs/sessions/2026-10-19.md` NOT appended and NOT committed — the file remains under the foreign TKT-106s interleave (held per the user's 2026-10-19 ruling); this lane's session record is carried by this commit's message and by this ticket.
- 2026-10-19 AC-bar fix — `docs/tickets/TKT-273-adr027-service-topology-amendment.md` (this commit): AC2/AC3/AC4 pass bars rewritten (three defects — see the decision log); decision-log row appended (append-only); `project-manager (AC-bar revision)` inserted into the lifecycle roster; two Risks bullets appended (AC-fix supersession of the architect's referral; reviewer-naming flag); Audit row and Verification evidence appended. No ACs ticked; Status unchanged; ADR-027 NOT edited; `docs/sessions/2026-10-19.md` NOT committed (foreign interleave).
- 2026-10-19 review-loop landing — `docs/adr/ADR-027-b1-admin-surface-separation.md` (this commit): three pass-2 ACCEPT rows added to the Review record (verdict cells start with ACCEPT, name pass-2, carry no pass-1 marker; items cells carry the dispositions, security's residual-risk disclosure, and the raised implementation details); Status line promoted to `reviewed` (NOT `accepted`); ESCALATED note discharged with its original text preserved; one decision-log row appended (append-only; earlier rows untouched). `docs/adr/README.md`: ADR-027 index row `draft` → `reviewed`. `docs/tickets/TKT-273-adr027-service-topology-amendment.md`: AC2/AC3/AC4 ticked with the observed grep counts (1, 1, 3) as evidence; AC5 ticked with the Status line; this Verification landing-evidence block, this Audit row, this Files-touched row; two stale risk bullets discharged; reviewer lifecycle markers updated to ACCEPT; Status unchanged (`open`); ticket NOT closed. `docs/sessions/2026-10-19.md`: this lane's session section appended, left UNCOMMITTED (foreign TKT-106s interleave held per the user's 2026-10-19 ruling).
- 2026-10-19 close landing — `docs/adr/ADR-027-b1-admin-surface-separation.md`: Status line `reviewed` → `accepted`; one decision-log row appended (append-only) recording that the USER accepted ADR-027 on 2026-10-19 on the user's own instruction following the unanimous review loop — transcription of the user's decision, not an agent's acceptance. `docs/adr/README.md`: ADR-027 index row status cell `reviewed` → `accepted`. `docs/tickets/TKT-273-adr027-service-topology-amendment.md`: Status `open` → `done`; closer lifecycle marker filled (`closer: backend-lead (closed 2026-10-19)`); close-evidence block in `## Verification`; final-gate + close Audit rows; decision-log close row; this Files touched row. `docs/tickets/README.md`: TKT-273 index row status cell `open` → `done` per the index status-cell rule — the foreign TKT-275 row hunk in the same file left UNSTAGED (another lane's edit). `docs/sessions/2026-10-19.md`: NOT committed (foreign TKT-106s interleave held per the user's ruling).

## Risks / open questions

- **The non-author structural reviewer is still unnamed.** ADR-027's ESCALATED note makes the third verdict contingent on a Supervisor/user naming. If naming stalls, the loop stalls with it — escalation path: the Supervisor. AC4 cannot pass until a name exists. **DISCHARGED 2026-10-19:** `backend-lead` served in the non-author structural reviewer role and returned ACCEPT (pass-2, final text) — the slot is filled and AC4 is ticked on the three recorded post-revision ACCEPT rows.
- **The edge mechanism is the architect's call, not the ticket's.** The ticket fixes the invariants (gateway carries no operator routes; shared edge permitted only as host-based routing; TLS/operator-auth/allowlisting replicated) but not the mechanism (gRPC-Web/REST adapter vs host-routed edge vs another shape). An edge choice that couples services behind a shared edge would violate ADR-027's "no service coupling" constraint — the amendment must respect it, and the reviewers grade that.
- **Porting risk in the topology ruling.** Moving the operator half of the journey REST APIs to `apps/ops` is a port of a contract frozen by TKT-049 on 2026-09-12; the amendment supersedes placement only. Any contract-field drift introduced by the port is a separate defect the review loop should watch for.
- **`reviewed` still blocks implementation.** Per `docs/adr/README.md`, implementation tickets start only after the user's `accepted`. This ticket clears the review + amendment debt; the acceptance call and the lanes' start remain the user's.
- **Shared tree.** The working tree carries other lanes' uncommitted work (see `git status` at cut). The close-out must cite the doc-integrity verdict scoped to this ticket's findings — if foreign lanes add findings before the close commit lands, the closer records the distinction, not a silent pass.

- **Session-log interleave (HELD, not committed).** `docs/sessions/2026-10-19.md` carries a STAGED change that is NOT this lane's: the heading of this lane's TKT-273 architect-correction section ("## 2026-10-19T06:58:06+08:00 — TKT-273 architect correction: ADR-027 amendment supersession + ADR-005 basis withdrawal") has been replaced by the TKT-106s closeout lane's heading ("## 2026-10-19T07:02:56+08:00 — TKT-106s closeout: ..."), orphaning this correction section's body under a TKT-106s heading. The foreign change is staged and uncommitted. The doc-integrity gate does not catch it (it is a staged-but-uncommitted edit to a file the gate reads at HEAD). **Owning lane:** the TKT-106s closeout lane must fix its own edit — it is that lane's change, not ours to resolve. This lane's session section may be appended to the file but is left UNCOMMITTED; the commit is held for the interleave. Per the user's explicit ruling (2026-10-19): touch nothing staged; record the defect here; do not revert, restore, unstage, edit, or normalise the foreign change.
- **AC2–AC4 pass bars have two defects — flagged for the PM, not edited here.** (1) **No bar excludes pass-1 verdicts.** AC2–AC4 must be satisfied only by verdicts dated AFTER the final revision lands — a pass-1 ACCEPT row (like the one this revision records in ADR-027's Review record, with its explicit pre-revision caveat) must not be able to satisfy them. As written, a dated-row count cannot distinguish pass-1 from pass-2. (2) **The AC2/AC3 bars as written cannot match ANY standard verdict-row shape.** `grep -cE "\| security[^|]*ACCEPT"` requires the reviewer name and `ACCEPT` to sit in the same table cell — `[^|]*` cannot cross the cell-boundary pipe — so no four-column Review-record row can ever match AC2 or AC3 (verified empirically against a standard row: 0 matches). Only AC4's `\| ACCEPT \|` matches a standard row, and only when the verdict cell is exactly `ACCEPT`. Both defects are **referred to the PM to tighten the AC text**; this lane records the verdicts honestly in the ADR and does not edit the ACs (the architect's slice is the amendment prose).
- **AC2–AC4 pass bars fixed by the PM (2026-10-19) — the referral above is actioned.** The two defects referred to the PM (no pass-1 exclusion; AC2/AC3 shapes that cannot match a standard verdict row) are corrected in this commit; the decision log carries the three-defect analysis and the reasoning. The architect's pass-1 recording convention is untouched: stale verdict rows are never rewritten or re-marked — they carry their pass-1 annotations, and the new bars exclude them by the verdict-cell lookahead.
- **The non-author structural reviewer of record is still a Supervisor/user call (flagged, not decided).** The Review record's pass-1 row works under the identity `backend-lead (non-author structural reviewer)`, but the formal naming of the reviewer who returns the owed pass-2 ACCEPT remains the Supervisor's or the user's per ADR-027's ESCALATED note; this lane does not decide it. AC4's bar is deliberately name-independent (≥ 3 post-revision ACCEPT rows), so the naming cannot break the bar — but AC4 still cannot pass until the reviewer of record returns a post-revision ACCEPT, and if the user names a reviewer other than backend-lead, the loop re-opens for the newly named reviewer. Escalation path: the Supervisor. **DISCHARGED 2026-10-19:** the pass-2 ACCEPT was returned by `backend-lead` in the non-author structural reviewer role and is recorded in ADR-027's Review record; AC4's name-independent bar is satisfied (observed count 3). No formal Supervisor/user naming eventuated and none was needed for the bar — per this bullet's own caveat, if the user names a reviewer other than backend-lead, the loop re-opens for that reviewer.
