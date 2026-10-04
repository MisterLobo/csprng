# Ticket: Documentation-integrity verification gate as the final step of the QA pipeline

- **Type:** docs
- **Priority:** P6
- **Tags:** process, docs, devops
- **Status:** done (all 10 ACs met; gate green at exit 0; 2 governance conflicts escalated unresolved — see Supervisor close-out)
- **Responsible agent:** devops-qa
- **Agents (lifecycle):** project-manager (author/cutter); project-manager (implementer — ticket-lifecycle lane); devops-qa (implementer — gate lane); <testing/qa> (pending); devops-qa (QA — doc-integrity gate); <team lead> (closer)
- **Acceptor:** project-manager
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`

## Goal

A documentation-integrity verification gate runs as the **final step of the QA
pipeline** — after the code tests and the static gate, and before the team-lead
close verdict — and it **proves** three things by running, not by assertion:

1. **Log-history structure is intact and consistent** (session-log headings,
   decision-log table cell-count integrity, chronological ordering), with every
   finding classified **REGRESSION** (blocks) vs **HISTORICAL-DISCLOSED** (reports,
   never blocks, never rewritten).
2. **The ticket lifecycle is audited** — status, index row, acceptance-criteria
   section, decision log, priority-or-grandfathered, and Audit section — across
   the whole corpus.
3. **New tickets carry a list of the agents involved in the ticket's
   lifecycle**, replacing the singular `**Responsible agent:**` field.

The gate is **read-only**. A gate that edits history is worse than no gate.

## Background / context

**User directive (verbatim, 2026-10-04).** Three requirements, and this ticket
covers exactly these three — no expansion of scope:

> - add doc integrity verification by appropriate agent as final step in the QA pipeline.
> - doc must ensure log history structure is intact and consistent.
> - ticket lifecycle must be audited and new tickets must have a list of agents involved in the ticket's lifecycle

**Ticket number.** Filed as **TKT-217**, not TKT-216. TKT-216
(`TKT-216-materialized-tenant-schema-drift.md`, status `open`,
`docs/tickets/README.md:269`) was already taken at authoring time; 217 was
verified free against the directory listing, the index, and the full git history
(`git log --all --diff-filter=A -- 'docs/tickets/TKT-217*'` returns nothing).

**What already exists — do not re-derive, do not duplicate.**

- `docs/tickets/TEMPLATE.md:191` already carries
  `## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)`
  with the `| Date | Owner | Gate / commit | Result + refs |` table and three
  seeded rows (QA gate, static gate, close verdict + SHAs). Only **1 of 235**
  tickets actually has this section — it is new and forward-only.
- `docs/tickets/TEMPLATE.md:8` already has `- **Responsible agent:** <agent-name, e.g. backend-lead>`
  — **singular**. Requirement 3 changes this to plural.
- `docs/tickets/TEMPLATE.md:6` declares the status vocabulary
  `draft | open | in-progress | qa | done | closed`.
- `AGENTS.md:140` `### QA gate workflow` is the pipeline to amend: Dev writes code
  → testing agent runs tests → QA runs `go vet` → done requires both. Requirement 1
  inserts a step at the **END** of that pipeline.

**Migration policy: READ, AND IT DOES NOT APPLY.**
`docs/architecture/migration-policy.md` was read as the house rule requires. Its
scope clause (§0) binds tickets that "add new tables or modify existing schema"
and any diff touching `apps/core/internal/models/`, `apps/core/migrations/`, or
tenant-schema DDL. This ticket touches **no schema, no Bun models, no migration
files, no RLS policy** — it edits Markdown governance documents and runs a
read-only check. The Go-first chain (§1 stages 1–5) is therefore **not binding**
here and none of its stages apply. Recorded so the audit trail shows the rule was
honoured, not skipped.

### Measured compliance baseline (the audit's starting evidence)

Measured by the authoring agent on 2026-10-04 against the corpus at that moment.
**These numbers are the green/red line the gate must not regress.**

| Check | Measured | Note |
| ----- | -------- | ---- |
| Ticket files in `docs/tickets/` | **235** | `docs/tickets/TKT-*.md` |
| Index rows in `docs/tickets/README.md` | **235** | 6 cells per row, uniformly |
| Index row → missing file (broken link) | **0** | **GREEN BASELINE — must not regress** |
| Ticket file with no index row (orphan) | **0** | **GREEN BASELINE — must not regress** |
| `**Status:**` present | **235 / 235** | 0 missing |
| `**Responsible agent:**` present | **233 / 235** | missing on TKT-070, TKT-106i |
| `## Decision log` present | **223 / 235** | 12 missing |
| `## Acceptance criteria` present | **231 / 235** (tolerant) | 4 missing: TKT-105, TKT-106i, TKT-117, TKT-141 |
| `## Audit` present | **1 / 235** | only TKT-146 |
| `**Priority:**` present | **27 / 235** | see grandfathering below |
| Post-200 tickets missing `Priority:` | **0 of 23** | **grandfathering rule IS being honoured** |

**Two corrections to the figures quoted in the ticket brief** (both verified, and
both matter — the second is a false-negative trap for a naive checker):

1. **`qa` is NOT used zero times.** The index status column (column index 4,
   after an unescaped-pipe-in-title hazard) tallies: `done` 128, `draft` 48,
   `in-progress` 40, `open` 14, `closed` 2, **`qa` 2** (`README.md:156` TKT-120,
   `README.md:158` TKT-122), and **`superseded` 1** (`README.md:50` TKT-016).
   Two findings, not one: (a) `qa` is in fact used, so the "declared but unused"
   framing is wrong; (b) **`superseded` is outside the template's declared
   vocabulary** — a genuine vocabulary defect for the audit to report.
2. **Acceptance-criteria coverage is 231/235, not 228/235.** An exact-string
   `## Acceptance criteria` match yields 230/235 and **miscounts**, because four
   real headings vary: `## Acceptance Criteria` (capital C), `## Acceptance
   criteria (per phase):`, and `## Acceptance criteria (design-level — …)`.
   The lesson is a design requirement for AC6: **checks must be heading-tolerant
   (case-insensitive, prefix-match), or the gate manufactures false violations.**

### Session-log heading evidence (the AC8 / AC5 evidence base)

31 files in `docs/sessions/` — **30 dated logs + `TEMPLATE.md`**. Across the
dated logs there are **663 `## ` headings**:

| Class | Count | Disposition |
| ----- | ----- | ----------- |
| Canonical `## YYYY-MM-DDTHH:MM:SS±HH:MM — topic` | **487** | conformant |
| `(est.)`-suffixed stamps | **67** | **HISTORICAL-DISCLOSED — immutable, never correct** |
| Other non-canonical | **109** | classify per defect class (below) |

The 109 are **not one defect class** and must not be treated as one. Observed
kinds, each with a different correct disposition:

| Variant | Example | Disposition |
| ------- | ------- | ----------- |
| `(est.)` suffix | `## 2026-09-05T17:30:00+08:00 (est.) — Setup git commit lints…` | HISTORICAL-DISCLOSED — **never rewritten** |
| Date-in-parentheses, no em-dash | `## Ticket Supersession (2026-09-11T02:16:04+08:00 (est.))` | HISTORICAL-DISCLOSED |
| Wrong offset format `+0800` | `docs/sessions/2026-09-29.md:1`, `2026-09-30.md:5`, `2026-10-03.md:5,23,95,105` | report; see the AGENTS/house-rules conflict below |
| Hyphen instead of em-dash | `docs/sessions/2026-09-21.md:177` | report |
| Non-timestamp heading (`## Open items`) | `docs/sessions/2026-09-07.md:196` | report as non-session-heading, not a stamp violation |
| `docs/sessions/TEMPLATE.md:5` | the placeholder itself | **excluded — a placeholder is not a violation** |

Decision-log tables with **non-uniform pipe counts** (the blank-line-split and
unescaped-pipe defect classes the DOC-AGENT RULE warns about): **11 tickets**,
e.g. TKT-006 `[5,6]`, TKT-026 `[4,5]`, TKT-034 `[5,7]`, TKT-037 `[5,7]`,
TKT-095 `[5,7]`, TKT-109 `[5,6]`, TKT-110 `[5,9]`, TKT-137 `[5,11]`. These are
**HISTORICAL-DISCLOSED** — the DOC-AGENT RULE (`TEMPLATE.md:127-139`) makes
table-split repair the **owning lane's** job, explicitly not a guest doc agent's.

### The immutability conflict this ticket must not paper over

`AGENTS.md:136` says session logs are immutable: "Never edit, reorder, or reword
an existing section." But `docs/house-rules.md:36` carves out a **format-correction
path**: "Where the format is violated — a wrong or out-of-order timestamp, a
duplicate stamp, a malformed section — append-only does not bind: the owner
corrects it immediately, reordering or correcting the affected entries in place
while preserving their content byte-for-byte, and appends the action to the log."
Both still bar touching pre-rule `(est.)` stamps.

These two canonical documents **conflict on format corrections**. That conflict is
itself a finding: AC4 requires it reported. It is also the strongest argument for
the read-only posture — the correction path exists, it belongs to a **human
owner**, it requires an appended action-log entry, and **no automated gate may
walk it**.

## Scope

- **In scope:**
  - Amend `docs/tickets/TEMPLATE.md`: plural agents-in-lifecycle field (AC1);
    doc-integrity gate row in `## Audit` as the final gate (AC2).
  - Amend `AGENTS.md:140` `### QA gate workflow` to place the doc-integrity gate
    as the final step, naming the owning agent (AC3).
  - Amend `docs/house-rules.md` consistently with AC3 (AC4).
  - Specify the gate as **read-only** with the REGRESSION vs HISTORICAL-DISCLOSED
    classification (AC5).
  - Define and **RUN** the ticket-lifecycle audit procedure over all 235 tickets
    (AC6).
  - Define and **RUN** the log-history structure check over all 31 session files
    and all ticket decision logs (AC8).
  - **Prove the gate fires** via a deliberate, fully-reverted synthetic violation
    (AC9).
- **Out of scope / non-goals (explicit):**
  - **Backfilling `## Audit` sections into the 234 tickets that lack one.**
    Forward-only; the Audit section is new as of 2026-10-04.
  - **Backfilling agents-in-lifecycle into the 233 existing tickets.** The
    directive says "**new** tickets must have" a list; a 235-ticket backfill is a
    large unreviewed sweep that also risks **fabricating agent attributions for
    historical work**. Forward-only, see decision row 3.
  - **Normalizing historical session-log headings or `(est.)` stamps** —
    forbidden by the immutability rule (AC5).
  - **Changing any ticket `Status` value, or opening/closing any existing ticket.**
  - **Any `.rs`, Go, or application-code change.**
  - Any commit beyond the new ticket and `docs/tickets/README.md` at filing time.
- **Two lanes, one ticket.** Per the house rule "one ticket = one lane, one close
  bar", this ticket's two halves are named handoffs inside the Plan rather than
  silent parallel work: the **governance-lane** (template + `AGENTS.md` +
  `house-rules.md` amendments, AC1–AC4) and the **gate-lane** (gate spec + audit
  run + fire proof, AC5–AC9). Neither AC depends on the other's *content*; AC5–AC9
  are runnable against the corpus as it stands today.

## Plan

1. Record the ownership split (decision row 1) and confirm or challenge it
   before implementation — it is a proposal, and the implementing lanes may
   reject it with a dated row.
2. **Governance lane** — amend `docs/tickets/TEMPLATE.md`: replace/augment the
   singular `**Responsible agent:**` with a plural agents-in-lifecycle field
   (AC1), and add the doc-integrity gate row to the `## Audit` table positioned
   as the **final gate**, immediately preceding the close-verdict row (AC2).
3. **Governance lane** — amend `AGENTS.md` `### QA gate workflow` to insert the
   doc-integrity gate as the final pipeline step, naming the owning agent, and
   state the resulting order explicitly (AC3). Amend `docs/house-rules.md` to
   match, and report any residual conflict between the two canonical docs (AC4).
4. **Gate lane** — write the read-only doc-integrity check with the
   REGRESSION / HISTORICAL-DISCLOSED / PLACEHOLDER classification (AC5). It reads
   and reports; it never writes to any tracked file.
5. **Gate lane** — define and run the ticket-lifecycle audit across all 235
   tickets, heading-tolerant, reporting check → count → violations with every
   violation listed by ticket number, and re-confirming the 0-broken-link /
   0-orphan baseline (AC6). Confirm zero pre-200 tickets were modified (AC7).
6. **Gate lane** — define and run the log-history structure check across all 31
   session files plus all ticket decision logs (heading conformance, decision-log
   cell-count integrity, chronological ordering, template placeholders excluded),
   classifying every finding (AC8).
7. **Gate lane** — prove the gate fires: create a deliberate synthetic violation,
   capture the detection output quoted, then fully revert it (AC9).
8. Confirm scope discipline: `git status --porcelain` shows no `TKT-*.md` other
   than this ticket modified (AC10).
9. QA gate (owner: testing + QA agents): run the gate's own test suite plus the
   check twice — once on the clean tree (expect green) and once with the AC9
   synthetic violation present (expect red) — with coverage
   (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`)
   where the gate has a Go suite, and static analysis (`go vet ./...`) for any Go
   code the gate adds; record results in `## Audit`.
10. Doc-integrity gate (owner: `devops-qa`): run the read-only documentation
    integrity check as the **final gate of the QA pipeline**, immediately before
    close-out and after the test + static gates; record its verdict in `## Audit`.
11. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed,
    QA green and doc-integrity green both cited from `## Audit`; record the close
    verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-04 | **Ownership split: `devops-qa` owns the gate mechanism; `project-manager` owns the ticket-lifecycle content rules; `AGENTS.md`/`house-rules.md` amendments are a cross-cutting governance sweep owned by the Supervisor.** | The directive says "by appropriate agent" without naming one, so the split is a reasoned proposal, not a given. `devops-qa` owns the gate because it is a mechanical pass/fail check that must return green/red like a release gate, and `devops-qa` already demonstrated exactly this skill on TKT-214/TKT-215 — built a check, ran it, and proved it fires rather than asserting it. `project-manager` owns the lifecycle content rules (the plural agents field, and what "lifecycle audited" means) because PM already owns ticket creation, ticket structure, and `docs/tickets/README.md`. The two governance docs are cross-cutting; per `AGENTS.md` the Supervisor owns repo-wide/cross-cutting sweeps. **This is a proposal the implementing lanes may challenge** with a dated superseding row. | (a) A single `devops-qa` owner for everything — rejected: it would put ticket-structure semantics (plural agents, lifecycle vocabulary) inside a DevOps QA lane that does not own the ticket corpus; the DOC-AGENT RULE already shows content-vs-structure ownership conflicts. (b) `project-manager` owns everything — rejected: PM does not own release-gate mechanics, and a mechanical red/green check is not a PM artifact. (c) Naming no owner — rejected: the directive requires an "appropriate agent"; an unowned gate does not run. |
| 2026-10-04 | **The gate is READ-ONLY by default, and every finding is classified REGRESSION (blocks) vs HISTORICAL-DISCLOSED (reports, never blocks, never rewrites).** | A gate that edits history is worse than no gate: it would violate `AGENTS.md:136` ("Never edit, reorder, or reword an existing section") and the `(est.)` carve-out in both canonical docs. Measured justification: of 663 session headings, **67 are `(est.)`-disclosed and 109 are other non-canonical** — a naive "normalize all session headings" gate would rewrite 176 headings, 67 of them explicitly protected. Read-only also keeps the gate safe to run on a dirty tree and makes AC9 (fire-proof) cheap: create a violation, observe red, revert, observe green. | (a) Auto-fix mode with a `--fix` flag — rejected: it would let a routine QA run mutate the historical record, and the house-rule format-correction path is reserved for a human **owner** who must append an action-log entry. (b) Block on everything — rejected: 176 pre-existing heading defects would make the gate permanently red and therefore ignored. A gate that is always red is not a gate. (c) Silently ignore non-canonical headings — rejected: that is the "log history is intact and consistent" requirement unmet; they must be reported, just not blocked on. |
| 2026-10-04 | **Forward-only: no backfill of `## Audit` sections or agents-in-lifecycle into the 234 / 233 existing tickets.** | The directive says "**new** tickets must have" a list — the obligation is forward-looking by its own wording. The `## Audit` section itself is new as of 2026-10-04 and only 1 of 235 tickets has it, so backfilling 234 would be a corpus-wide unreviewed sweep. Worse, backfilling agents-in-lifecycle means **asserting which agents touched historical tickets** — for work already closed, that attribution is not recoverable from the record, and inventing it would fabricate audit evidence, the exact opposite of this ticket's goal. | (a) Backfill both — rejected: unreviewable sweep plus fabricated attribution. (b) Backfill `## Audit` only (mechanical, no attribution risk) — rejected: still 234 files, and it would put a QA verdict row on historical tickets that no agent actually ran; a false audit record is worse than a missing one. (c) Backfill with "unknown" placeholders — rejected: an "unknown" agent list is indistinguishable from a real one at read time and degrades the field's meaning. |
| 2026-10-04 | **The priority-grandfathering rule is respected: the 208 pre-200 tickets legitimately lacking `Priority:` are NOT modified and NOT reported as violations.** | `AGENTS.md:132` and `TEMPLATE.md:51-55` grandfather tickets numbered below 200. Verified: of the **23 post-200 tickets, 0 are missing `Priority:`** — the rule is being honoured in practice, so a naive "Priority missing" check would produce **208 false violations** and bury the real signal. Recording this explicitly prevents the audit from "fixing" 208 legitimately-exempt tickets, which would violate the forward-only decision above. | (a) Treat missing `Priority:` as a violation — rejected: 208 false positives against a rule the corpus already satisfies. (b) Backfill `Priority:` on all 208 — rejected: forbidden by the grandfathering rule and would re-level closed tickets. (c) Report the 208 as an informational count with no violation status — **ACCEPTED as the reporting shape**, and folded into AC6/AC7. |
| 2026-10-04 | **`- **Priority:** P4`, as directed — recorded together with a flagged conflict against the canonical band table.** | Set to P4 on the user's explicit instruction. **Conflict, stated rather than silently resolved:** the canonical band table (`docs/tickets/README.md:17`) defines P4 as *"Live security/crypto hardening with no current exposure — a ruled control, key pin, structural gate, or encryption-layer decision that exists and is unenforced."* This ticket is not security/crypto hardening; by the table's own text the matching bands are **P6** (*"Record correctness — bookkeeping that keeps the ticket/doc/audit trail trustworthy and changes no runtime behaviour"*) or **P7** (*"Reconciliation and hygiene sweeps"*). Per `README.md`, priority "orders selection among open work… never overrides a ticket's acceptance criteria, the QA gate, or a recorded dependency", so this is a **vocabulary inconsistency, not a correctness risk** — nothing about the work changes. Escalated to the user/`product` owner (who owns the band table, source 2026-10-03) for ratification; if re-levelled, the change is a new dated row naming the old level, with the header line following in the same commit — never a silent retype. | (a) Silently writing P6 because it "fits better" — rejected: the PM does not re-level a ticket on the user's explicit instruction; a silent substitution is exactly the practice divergence `README.md:5` forbids. (b) Writing P4 with no mention of the conflict — rejected: the reasoning column would be false, and this ticket exists to catch exactly that class of unreported inconsistency. (c) Omitting `Priority:` as pre-200 style — rejected: this ticket is 217, post-200, so the field is mandatory. |
| 2026-10-04 | **AC4 requires the `AGENTS.md` vs `house-rules.md` conflict to be REPORTED, not silently reconciled; the gate may not walk the house-rule format-correction path.** | `AGENTS.md:136` (immutable, never edit/reorder/reword) and `docs/house-rules.md:36` (owner may correct **format** in place, content preserved byte-for-byte, plus an appended action-log entry) give conflicting instructions for a malformed heading such as the `+0800` offset form. Neither bars touching pre-rule `(est.)` stamps, so that protection is absolute. The gate cannot resolve this — it is a governance question for the user. Resolving it silently inside a QA check would hide a real contradiction between two source-of-truth documents. | (a) Declare `AGENTS.md` wins — rejected: neither doc claims precedence over the other, and picking a winner is the user's call, not the gate's. (b) Declare `house-rules.md:36` wins — rejected: same objection. (c) Have the gate auto-apply the format-correction path — rejected: that path requires an **owner's** appended action-log entry; an automated rewriter cannot author that disclosure, and mutating history is the failure mode this ticket exists to prevent. |
| 2026-10-04 | **Audit checks must be heading-tolerant (case-insensitive, prefix-match), not exact-string.** | Measured: an exact `## Acceptance criteria` match yields 230/235 and **miscounts**, because real headings vary (`Acceptance Criteria` capital C, `Acceptance criteria (per phase):`, `Acceptance criteria (design-level — …)`). Tolerant matching yields the true 231/235 with 4 genuinely-missing tickets (TKT-105, TKT-106i, TKT-117, TKT-141). The same hazard applies to the index status column, where a literal pipe inside a title shifts the columns. A brittle checker manufactures false violations, and a gate with false violations gets switched off. | (a) Exact-string checks — rejected: demonstrably miscount (230 vs 231) on the corpus as it stands. (b) Fuzzy/LLM matching — rejected: a gate must be deterministic and reproducible; fuzzy matching makes a red result un-debatable. (c) Tolerate but report both raw and tolerant counts — **ACCEPTED**, so a reviewer can see what tolerance hid. |
| 2026-10-04 | **`superseded` is reported as an out-of-vocabulary status, not normalized.** | `docs/tickets/README.md:50` (TKT-016) uses `superseded`, which is **not** in `TEMPLATE.md:6`'s declared vocabulary `draft \| open \| in-progress \| qa \| done \| closed`. Separately, `qa` **is** used twice (`README.md:156` TKT-120, `:158` TKT-122), contradicting the "declared but never used" framing — so `qa` needs no vocabulary work, while `superseded` does. Either resolution (extend the vocabulary, or re-map TKT-016 to `closed` per its own "superseded by another ticket" sense) is a **user/`product` call** on the canonical vocabulary; the audit reports and does not touch it. | (a) Add `superseded` to the template vocabulary — rejected: out of scope (the directive names no vocabulary change) and `closed` already covers "superseded by another ticket" per `README.md:4`. (b) Re-map TKT-016 to `closed` — rejected: **changing a ticket `Status` value is explicitly out of scope** for this ticket. (c) Ignore it — rejected: it is precisely the kind of vocabulary drift an integrity gate exists to surface. |
| 2026-10-04 | **`- **Priority:** P6` — re-levelled from `P4`. SUPERSEDES the `P4` row above**, which reserved exactly this mechanism ("if re-levelled, the change is a new dated row naming the old level, with the header line following in the same commit — never a silent retype"). The mixed P5 and P7 aspects are **acknowledged, not averaged away**. | Measured against the canonical band table (`docs/tickets/README.md:11-23`): **P4** is "Live security/crypto hardening with no current exposure — a ruled control, key pin, structural gate, or encryption-layer decision". This ticket rules no control, pins no key, and decides no encryption layer, so P4's own text does not describe the work. **P6** is "Record correctness — bookkeeping that keeps the ticket/doc/audit trail trustworthy (a wrong status, a broken decision-log row, a missing index row, a missing commit SHA, an unrun gate probe an AC points at)" — and the AC6 run below found precisely that class: one out-of-vocabulary status (TKT-016 `superseded`), 11 missing decision logs, 4 missing AC sections. Two components do not fit P6 alone: the **gate mechanism** is P5 ("pipelines, test-runner/`vet`/coverage gates") and the **235-ticket sweep** is P7 ("preventing future confusion rather than fixing a present error"). P6 is recorded as the **dominant** purpose and the one that governs selection; P5 and P7 are named here so the record does not imply the ticket is purely P6. Per `README.md:27` this row plus the header line, in the same commit, is the whole mechanism. | (a) Leave `P4` — rejected: a band whose own text misdescribes the work is the same record-correctness defect this ticket exists to catch; keeping it would make the index assert something false. (b) Silently retype `P6` with no row — rejected: forbidden by `README.md:27` and by the `P4` row's own reservation; a silent retype is the practice divergence `README.md:5` forbids. (c) Delete the `P4` row — rejected: decision logs are append-only; that row is the disclosure that the conflict was noticed at all. (d) Split into a P5 and a P7 ticket — rejected: the Background's three requirements are one gate in one pipeline, and splitting separates AC2's Audit row from AC6's audit run with no shared close bar. (e) Re-level to `P5` because the gate is the deliverable — rejected: the gate does not exist yet, so nothing is blocked on it; what is wrong **today** is the record. |
| 2026-10-04 | **The singular `**Responsible agent:**` field is KEPT-AND-SUPERSEDED, not removed, and REDEFINED to one non-overlapping meaning: the agent accountable for the ticket's NEXT action (the dispatch pointer). `**Agents (lifecycle):**` becomes the single source of truth for attribution.** | Measured, not assumed: the singular field carries **7 live references outside the ticket corpus** — six `.opencode/agents/*-doc.md` definitions (`backend-doc.md:17`, `database-doc.md:17`, `devops-doc.md:16`, `frontend-doc.md:16`, `research-doc.md:17`, and the same pattern in the sixth) each select ticket ownership by this field NAME ("Own structural integrity of devops-owned tickets (`docs/tickets/`, Responsible agent `devops-*`)"), plus `benchmark/benchmark_spike_template.md:5`. Deleting the field would orphan that tooling and silently redefine "devops-owned" for every doc agent. Keeping it as an equal-status second owner field would be worse: two fields competing for "who owns this" is how fabricated attribution begins. The split that removes the overlap is that **one field answers a dispatch question (who acts next) and one answers a record question (who already acted)** — different questions that a single field can only ever answer one of. That the old field was asked to be both is exactly why it is unreliable today: TKT-217 itself names `devops-qa` while `project-manager` authored it. | (a) Remove the singular field — rejected: the 7 references above break, and existing tickets lose their only ownership selector. (b) Keep both fields with overlapping meaning — rejected: two owners is not a supersession, it is an ambiguity. (c) Fold "current owner" into the plural field — rejected: re-creates the overlap inside the new field and destroys its append-only contract (a roster that must be edited in place to track dispatch is not a roster). (d) Keep the singular field unchanged and merely add the plural — rejected: the singular field would still claim to be the attribution record, so 233 tickets would read as having a complete one when they have none. |
| 2026-10-04 | **AC2's gate command is left as the literal placeholder `<doc-integrity command>`. No command string is invented in `TEMPLATE.md`.** | The gate script does not exist yet; it is owned by the `devops-qa` lane (decision row 1). Writing a plausible command into the template would create a second competing claim about how the gate is invoked, and risk naming a path or flag the shipped gate does not have — the exact failure AC2's read-only design guards against. The template is copied into every future ticket, so a wrong command propagates into 100% of new tickets' `## Audit` sections and then becomes the de-facto contract the gate is measured against, inverting the real dependency. The placeholder is self-describing: an unfilled `<…>` in an Audit cell is visibly un-run, which is the true state of a new ticket. | (a) Invent `bash scripts/doc-integrity-check.sh` — rejected: the path is unverified, script location is already an open question in Risks, and a template must not decide it. (b) Write prose instead of a command ("run the doc-integrity gate") — rejected: the AUDIT RULE this row sits under requires "the exact command"; prose cannot satisfy its own rule. (c) Block AC2 until the `devops-qa` lane ships the script — rejected: AC2's deliverable is the row and its POSITION; the command is the other lane's AC, and blocking serialises two lanes decision row 1 deliberately ran in parallel. |
| 2026-10-04 | **The lifecycle audit ships BASELINE-PINNED: a finding already in a pinned baseline is HISTORICAL-DISCLOSED (reported, never blocks, never rewritten); only a DEVIATION from the baseline is a REGRESSION and blocks. Handover split: my script covers checks C1-C16; the gate script owns the log-history checks and the wiring and must CONSUME C1-C16, not reimplement them.** | Measured: the corpus carries **16 blocking-class findings today** (1 out-of-vocabulary status, 11 missing decision logs, 4 missing AC sections). A gate that blocks on all 16 is red on its first run and red forever, and decision row 2's own reasoning rejects that outcome ("a gate that is always red is not a gate"). Baseline-pinning satisfies both halves of row 2 at once: every finding is still REPORTED, while only NEW breakage blocks. Verified both ways on the clean tree — report mode: 16 blocking-class findings, exit 0; `--gate` mode: 0 REGRESSION, exit 0; after injecting three synthetic defects into a throwaway copy: 6 REGRESSION findings, exit 1. The handover split exists so there is ONE implementation: stable check IDs `C1`-`C16` let the gate script call these checks, and re-deriving them in a second language is how two parsers of one corpus drift into disagreeing. | (a) Block on all findings — rejected: permanently-red gate, per above. (b) Block on nothing, report only — rejected: a gate that cannot go red is not a gate; AC9 fails by construction. (c) Fix the 16 pre-existing findings in this ticket — rejected: the non-goals forbid changing ticket content, and backfilling attributions fabricates audit evidence. (d) Let each lane ship its own parser — rejected: two parsers of one corpus will disagree, and the drift is invisible and unactionable. |
| 2026-10-04 | **The gate ships as ONE entry point, `scripts/gate-doc-integrity.mjs`, and the PM lane's `C1`-`C16` lifecycle checks are CONSUMED through its `DELEGATED_CHECKS` seam rather than reimplemented in a second parser.** | Decision row 18 already commits the PM lane to stable check IDs `C1`-`C16` and states the gate "must CONSUME C1-C16, not reimplement them". Two parsers of one corpus drift, and a drift between a green and a red answer is unactionable because nobody can say which is right. The seam already exists in the shipped file: `DELEGATED_CHECKS` names L1-L7 with owner and AC, `addFinding` carries the class, and `main()` owns the single exit code. Verified at 12:40 local that `scripts/` holds exactly one gate script, so the merge is still available rather than already forked. | (a) A separate `scripts/ticket-lifecycle-audit.mjs` - rejected: two commands, two exit codes, two baselines, and a pipeline step can only call one. (b) PM's script as the entry point and this one as a library - rejected: an equivalent split, and it puts the read-only corpus-wide log-history findings behind a lifecycle entry point whose baseline semantics PM has not adopted. (c) One script with both families but no baseline reconciliation - rejected: the two lanes use different baseline mechanisms (row 18 pins finding fingerprints; this lane freezes by date), and shipping both unreconciled would let the same defect be blocking in one family and advisory in the other with no stated reason. |
| 2026-10-04 | **RECONCILIATION with row 18: this lane ADOPTS PM's fingerprint-pinning as the stronger baseline mechanism and keeps the date-freeze only where a fingerprint cannot be formed. The divergence is recorded, not hidden.** | Row 18's pin - a finding present in a pinned baseline is HISTORICAL-DISCLOSED, only a deviation blocks - is strictly stronger than a date cutoff, because a fingerprint does not care WHEN a defect was written, so a defect inserted into an old file is still caught. The date freeze cannot do that: it classifies by the stamp the author typed. Measured consequence of the weaker mechanism: a heading deliberately backdated before the freeze would be under-classified. Accepted for now because the realistic failure mode is a fresh stamp, which classifies correctly, and because fingerprint pinning needs a second checked-in artefact this lane's file-ownership constraint forbids creating. The upgrade path is already demonstrated by row 18. | (a) Fingerprint-pin the log-history checks now - rejected: it requires a second checked-in file this lane may not create; recorded as an explicit follow-up rather than smuggled in. (b) Drop the date freeze in favour of PM's pin - rejected: the log-history checks are not yet in PM's script, so the pin has nothing to pin, and an unpinned check blocks on 210 baseline findings. (c) Leave the divergence unrecorded - rejected: this ticket exists to surface exactly this class of unreported inconsistency; two lanes quietly applying different baseline rules is the precise failure both lanes were created to prevent. |
| 2026-10-04 | **`GATE_ADOPTED_FROM = '2026-10-05'` - the baseline freeze is a named constant in the script, and its value may change only by a new dated row in this log.** | 210 findings exist today: 175 heading, 6 stamp-vs-file-date, 12 table-continuity, 11 cell-count, 6 decision-row order. Any rule that blocks on all of them is red on its first run and red forever, which row 2's own reasoning rejects as the failure to avoid. A named date makes the freeze auditable - a reviewer can see exactly which day the baseline was taken - and the one change that would hide a real regression, a silently retuned constant, is visible as an edit to a commented line in a gate file. | (a) Block on all findings - rejected: a permanently red gate, which row 2 rejects and which operationally gets ignored. (b) A checked-in baseline JSON of fingerprints - rejected as strictly better per the reconciliation row above, but forbidden here by the file-ownership constraint; proposed to PM as the upgrade instead of created unilaterally. (c) Deciding by file count or by git HEAD - rejected: the working tree is the corpus a gate actually gates, and this tree is dirty by design - 66 paths under `docs/` were already changed by other lanes before this lane touched anything. |
| 2026-10-04 | **D2 counts UNESCAPED pipes, consuming two-character escapes as units: an escaped pipe is ONE cell; a double-backslash followed by a pipe is an escaped backslash plus a REAL cell delimiter.** | This is the exact false positive the Supervisor hit during TKT-214. Measured on the live corpus: **49 rows have escape-aware != naive cell counts**, and on 40 or more of them the escape is already correct, so a naive character count raises a false violation on every one. Consuming the double-backslash as a unit is what makes the reverse case detectable: `docs/tickets/TKT-095-certgen-idempotent.md:51` contains that sequence, so the cell genuinely IS split, and the gate reports it as 6 cells against a 4-cell header. The AC9 fixture carries both a correctly-escaped control row and a raw-pipe defect row; the control produces zero findings while the defect is caught, so the two are demonstrably not blanket-flagged. | (a) A naive character count - rejected: 40+ false violations, and the first one a reviewer hits destroys trust in the whole gate. (b) Counting only the leading and trailing delimiters - rejected: does not detect the double-backslash case at all. (c) Regex-stripping escaped pipes before counting - rejected: measured to mis-handle the double-backslash case, treating a real delimiter as escaped and MISSING the defect on TKT-095:51. |
| 2026-10-04 | **The in-repo fire-proof was run on this ticket file - the only ticket file this lane owns - and the session-heading class was proven on a hermetic `--root` fixture, because `docs/sessions/2026-10-04.md` was being appended to by a parallel lane 29 seconds before the run.** | AC9 asks for a create-then-revert proof with `git status --porcelain` clean. Doing that against a live session file risks truncating another lane's work, which is a far worse failure than a weaker proof: `docs/sessions/2026-10-04.md` had mtime `12:35:24` against a clock reading `12:35:53`, so a defect written there could not be attributed to this lane. The fixture is not a shortcut but the only attribution-safe option, and `--root` earns a permanent place in the gate for that reason. The in-repo half was still run for real: both decision-log defect classes were injected into THIS file inside the decision-log section, detected at the exact line, classified REGRESSION with exit 1, then removed with byte-identity proven by sha256 before and after. | (a) Append a synthetic heading to `docs/sessions/2026-10-04.md` - rejected: concurrent-writer collision; a byte-level revert there could destroy another lane's session record, which is the one harm this ticket exists to prevent. (b) A throwaway git worktree - rejected: HEAD holds only 204 of the 236 ticket files, so a worktree sees a corpus the gate is not meant to gate and every count would be wrong. (c) Quote only pre-existing violations for all three classes - rejected: that proves detection but never classification, and would never show the gate going red. |
| 2026-10-04 | **Cross-validated against an independently written second implementation: 211 findings, zero divergence.** | A gate that reports 211 findings is trustworthy only if the parser is. A second implementation, written in a different language from the spec rather than transliterated from the first, agreed on all 211 `(check, class, file, line)` tuples, with 0 findings unique to either side. This is also what caught two real bugs the corpus alone did not surface: `--root` resolved module-level constants and therefore still scanned the repository, and the first row of a blank-line-split continuation was skipped by the cell-count check. Both were fixed and the agreement re-verified after the fixes. | (a) Trusting the first implementation because its headline totals matched the Supervisor's baseline - rejected: a matching total is equally consistent with compensating errors; tuple-level agreement is not. (b) Asserting equivalence without running it - rejected: this ticket's premise is that documentation-integrity claims are demonstrated by running, not asserted. (c) Hand-written unit tests as the primary evidence - rejected as primary, not as worthless: the fixture IS a reproducible corpus, whereas a test asserts the author's idea of a defect rather than a measured one. |
| 2026-10-04 | **The `AGENTS.md:136` vs `house-rules.md:36` conflict is printed verbatim by the gate on every run, takes no side, and 103 headings are reported as sitting on that fault line.** | Row 6 and AC4 both require the conflict reported rather than reconciled. Measured: **103 of the 175** non-canonical headings are the `+0800` offset form, which is exactly the shape the two rules disagree about, so the conflict is the majority case rather than a hypothetical. Printing both quotations on every run means the conflict cannot be forgotten by a reviewer who reads only gate output. Those 103 classify HISTORICAL-DISCLOSED and receive no proposed correction, because the correction path belongs to a human owner who must append an action-log entry that an automated tool cannot author. | (a) Printing the conflict only when a matching finding exists - rejected: it is a standing governance fact and must be visible BEFORE someone acts on a finding, not after. (b) Normalising the `+0800` forms - rejected: forbidden outright by `AGENTS.md:136` and unauthorised by `house-rules.md:36`; choosing between them is the user's ruling, not a QA check's. (c) Leaving the conflict to prose in this ticket and out of the script - rejected: the gate's output is what a reviewer actually reads, and a conflict documented only in a ticket is invisible to anyone running the gate. |
| 2026-10-04 | **A finding with no in-row date anchor classifies `UNDATED`, is reported under its own heading, and does NOT block.** | Classification needs a date to compare against the freeze. Measured today: **0 UNDATED findings across 236 tickets**, so this branch is unexercised on the current corpus and its behaviour is a judgement call, not a measurement - which is exactly why it is written down. Defaulting UNDATED to REGRESSION is safe in the abstract but pins the gate red on any table whose rows carry no date, and date-less rows are a real shape here rather than a hypothetical: `docs/tickets/TKT-074-local-iac-stack.md` uses documented per-decision subsections instead of a table. Defaulting to HISTORICAL-DISCLOSED is permissive, so the cost of being wrong is a finding a human reads, not a red gate that gets switched off. | (a) UNDATED blocks - rejected: an unexercised branch must not be able to pin the gate red on its first run. (b) UNDATED silently ignored - rejected: silence is how the 208 grandfathered `Priority:` findings would have stayed invisible; a distinct class with its own report heading is the honest shape. (c) Inferring the date from file mtime - rejected: mtime is not provenance, and every file in this corpus was rewritten by unrelated lanes. |
| 2026-10-04 | **The gate ships as Node ESM at the repo-root `scripts/`, matching `scripts/gate-pristine.sh` and the `.opencode/skills/monitor-ci/scripts/*.mjs` precedent, with zero runtime dependencies.** | `scripts/` is the established home for repo-root gate tooling and the brief named it as the convention. Node is already a repo runtime (nx, `apps/gateway`, both lockfiles), so the gate adds no toolchain and raises no licence question under `docs/architecture/license-policy.md`. Bash was rejected because escape-aware pipe counting and RFC-3339 offset normalisation are precisely where shell string handling yields silently wrong answers, and a quietly wrong gate is worse than no gate. | (a) Bash in `scripts/` - rejected: the two-character escape scan and the `+08:00` versus `+0800` normalisation are not expressible in shell without error-prone substring arithmetic, and the measured 49-row escape divergence is exactly that class of bug. (b) An nx target - rejected: nx targets build, test and lint a project; this gate inspects no project and has no dependency graph, so the wrapper would be a target with no inputs. (c) Python, as `benchmark/` already uses - rejected: no repo convention for a Python gate, and `apps/ai` is the only Python surface. (d) A `--fix` flag - rejected by row 2 and by the ticket's own Risks section, and deliberately not implemented. |
| 2026-10-04 | **The `house-rules.md` amendment edits row `:29` in place and appends the new section after `:98`, because 21 line-number citations into that file would otherwise rot.** | Measured citations into `docs/house-rules.md` by line number: `:1` x2, `:25` x3, `:27` x2, `:28` x2, `:35` x5, `:36` x5, `:70` x2, `:76` x6, `:98` x1. Inserting the gate section anywhere before `:98` shifts every citation below it, and the conflict at the centre of this ticket is cited as `house-rules.md:36` from `AGENTS.md`, from this ticket's Background and from its Risks. Editing row `:29`'s TEXT adds no lines, so the pipeline order is stated at the gate row itself without moving anything. Verified after the edit: all nine cited line numbers are byte-identical to the pre-edit file. `docs/house-rules.md` is NOT prettier-ignored (only `docs/tickets/`, `docs/sessions/`, `docs/adr/` and `docs/architecture/` are), so the two new tables are hand-padded to uniform cell counts to survive lint-staged's `prettier --write`. | (a) Inserting the section beside `:29` where it reads better - rejected: it moves `:36`, `:70`, `:76` and `:98` and silently rots 14 citations, including the one this whole ticket turns on. (b) Also editing `AGENTS.md` so the citations could be refreshed - rejected: `AGENTS.md` is AC3, owned by the Supervisor, and outside this lane's file scope. (c) Also rewriting the Forbidden Rules row 'Never bypass QA' - rejected: that table is not prettier-canonical today, so editing it guarantees a whole-table reflow at commit time; the prohibition is stated in the new section's Prohibitions sub-heading instead, which leaves the table byte-stable. |
| 2026-10-04 | **The two lanes are MERGED: `L1`-`L7` are implemented in `scripts/gate-doc-integrity.mjs` under this file's own `addFinding` / classification / exit-code machinery, and `DELEGATED_CHECKS` is now EMPTY. This closes the seam recorded in Verification §6.** | Decision row 18 already committed the PM lane to stable ids `C1`-`C16` and stated the gate "must CONSUME C1-C16, not reimplement them"; this lane's own row named `DELEGATED_CHECKS` as that handoff point. Two parsers of one corpus drift, and a drift between a green and a red answer is unactionable because nobody can say which is right. The `Cnn` ids are carried in the output — every lifecycle finding prints as `[L4/C9c]` and every summary row name ends `(C4 C5 C6 C13 C15 C16)` — so the PM lane's audit table reconciles against the gate's line-for-line with no translation key. | (a) A second script under `scripts/` - rejected: two commands, two exit codes, two baselines, and a pipeline step can only call one. (b) Shell out to PM's Python audit - rejected: it adds a language runtime to a zero-dependency Node gate, makes the gate depend on a `/tmp` path that will vanish, and re-creates exactly the two-parser drift the seam existed to prevent. (c) Leave `DELEGATED_CHECKS` populated after implementing the checks - rejected: it asserts an ownership split that no longer exists and invites a second implementation of work already shipped. |
| 2026-10-04 | **`L1`-`L7` classify against a FINGERPRINT PIN (`LIFECYCLE_BASELINE`, 16 entries measured 2026-10-04), not against the date freeze, and a pin is VOID for any ticket whose `- **Created:**` is on/after `GATE_ADOPTED_FROM`.** | A lifecycle finding usually has no date row to anchor on — "TKT-105 has no acceptance-criteria section" carries no stamp — so `classifyByDate` has nothing to compare and defaulting such findings to `UNDATED` would pin the gate red on its first run. The pin is strictly stronger than a date freeze because it does not care WHEN a defect was written, so a defect an old ticket acquires after adoption is still caught, which the date freeze cannot do. The `Created` guard is what stops the pin becoming a loophole: a pinned key can never suppress a violation on a ticket created inside the gated window, which is precisely the new-ticket case the directive is about. This adopts PM's row-18 mechanism and closes the reconciliation row's "needs a second checked-in artefact" blocker, because the pin now lives inside the gate file this lane owns. Measured limit, recorded not hidden: the pin is keyed by ticket NUMBER, so two files colliding on one number are both suppressed by the one entry — replayed against the historical `TKT-106b` corpus in Verification. | (a) Date-freeze `L1`-`L7` on the ticket's `Created:` - rejected: correct for a field every ticket should always have carried, but it cannot express "this specific gap was already present at adoption", and it under-classifies a defect added to an old ticket afterwards. (b) Pin with no `Created` guard - rejected: a post-gate ticket could inherit an exemption by reusing a pinned number, which is the loophole a gate must not have. (c) A separate checked-in baseline JSON - still the better long-term shape, but outside this lane's file scope; the in-file pin is the same mechanism without the second artefact. |
| 2026-10-04 | **Two lifecycle classes are REPORTED but NEVER block. `C11c` (a pre-200 ticket carrying a `Priority:` line) is `report-only` at any date; the directive-era fields — `**Agents (lifecycle):**` (C8), `## Audit` (C12) and the retained `**Responsible agent:**` (C7) — are `forward-only`: absent on a PRE-gate ticket is baseline, absent on a POST-gate ticket blocks.** | `C11c` is a contradiction between a rule and the corpus whose only remedy is a human ruling ON the rule: AC7 forbids modifying those tickets and the grandfathering rule forbids re-levelling them, so blocking would hold the gate red until someone does the one thing this ticket forbids the agent from doing. It was 4/212 at PM's measurement and grew to 7/215 during this merge, because another lane cut `TKT-174a/b/c` at 13:03 — that growth is the evidence that the class must not block. For the directive-era fields the obligation is forward-only by its own wording ("**new** tickets must have"), so absence across 239 tickets is the expected state and 239 identical findings would bury the one that matters; they are reported as coverage COUNTS and only a post-gate omission is a finding. `C7` keeps its per-ticket finding because the field predates the directive and only 2 tickets lack it. | (a) Pin all 235 "lifecycle list absent" instances - rejected: 235 identical pin keys is unreadable, rots on every rename, and still needs the date guard to be correct. (b) One finding per ticket for every missing directive-era field - rejected: 233 extra HISTORICAL-DISCLOSED lines on a run whose value is being readable at a glance; PM's own C8/C12 reporting shape was a count. (c) Block on `C11c` - rejected: permanently red until a user re-levels history, the exact failure decision row 2 exists to prevent. |
| 2026-10-04 | **An absent `docs/tickets/README.md` is a REGRESSION (`L2/C0`), not a skip. And when two files collide on one ticket number, the index-mirror assertions are SKIPPED for that number while `C16` reports the collision once per colliding file.** | A deleted index makes link resolution, orphan detection, both mirrors and the cell-count check unverifiable; reporting "0 broken links" from an absent index is a green produced by not looking, which is the worst failure mode a gate has. The gate already exits 2 on an unreadable corpus for exactly this reason and `L2/C0` is its index-shaped equivalent. On the duplicate: one index row cannot mirror two files, so comparing both against the same row manufactures a phantom mismatch on whichever disagrees — a false violation generated by a real defect, reported twice. The collision is still reported on every colliding file, because which files collide is the actionable half. | (a) Skip the index checks when the index is absent - rejected: `--root` on a sessions-only corpus would then report a clean L2, a pass the gate did not earn. (b) Mirror both files against the single row - rejected: guaranteed false violation on one of them, and a gate with false violations gets switched off (row 7). (c) Report the collision once per NUMBER - rejected: hides which files collide, which is the part a maintainer acts on. |
| 2026-10-04 | **The D2 note's hardcoded "49 false violations" is replaced by a count MEASURED during the run (`d2.naiveWouldBeWrong`); it reads 31 on the corpus of this run.** | A corpus statistic written into a gate's own output is a claim the gate keeps making after it stops being true. The 49 was measured by the prior lane on a 236-ticket corpus; this run counts 31 decision-log pipe rows where an escape-aware count differs from a naive one. The escape-aware COUNTING is untouched and the AC9 fixture still carries a correctly escaped control row that produces no finding — only the number in the prose became measured rather than remembered. | (a) Leave 49 - rejected: it is false today and nobody would notice, which is worse than the original shortcut. (b) Drop the sentence - rejected: the sentence is the disclosure that the escape-aware rule is load-bearing. (c) Revert the counting to naive so 49 stays true - rejected: the 49 is exactly what the escape-aware scan exists to prevent; that scan is the check this ticket exists to keep. |
| 2026-10-04 | **`addFinding` gained an optional `group` argument defaulting to `check`, and `readLines` is memoised. Measured, not asserted: all 211 `S1/S2/S3/D1/D2/D3` findings on the pinned snapshot are byte-identical before and after the merge, and every `S`/`D` summary row matches.** | The summary table needs ONE row per check while a lifecycle finding must carry BOTH ids on its finding line, so a lifecycle finding's `group` is the `L` id and its printed `check` is `L/C`. `group` defaults to `check`, so the six pre-existing checks count exactly as before — a claim worth making only if it is measured, hence a tuple-level diff of all 211 findings against the prior lane's own captured run of the PRE-merge script on the same snapshot (`/tmp/opencode/docint/ac8-run1.txt`): 0 divergence. The `readLines` memo is a purity fix, not a speed one: every check now provably sees the same bytes for a path within one run, so a parallel lane rewriting `docs/sessions/2026-10-04.md` mid-scan cannot make two checks disagree about one corpus. | (a) A parallel `addGroupedFinding` - rejected: two entry points into one finding list is a seam that later produces a finding added through the wrong one. (b) Re-read every file per check - rejected: the corpus is a dirty working tree under concurrent writers, and identical bytes per run is a correctness property rather than a preference. (c) Assert "no existing check changed" without measuring - rejected: this ticket's own premise is that integrity claims are demonstrated by running, not asserted. |
| 2026-10-04 | **A ticket file whose name carries no parseable `TKT-NNN` number is REPORTED (`L2/C4`), not skipped and not a crash: `inventoryTickets` continues past it and the file is still scanned by `D1`/`D2`/`D3`. Ticket names are read with `basename()`, not a string slice.** | Found by testing the merge rather than by reading it: a file named `TKT-legacy.md` matches the list the `D` checks enumerate (`/^TKT-.*\.md$/`) but not the ticket-name contract (`/^TKT-\d+[a-z]?-.+\.md$/`), so the first version of `inventoryTickets` threw on `null[1]` and the gate died with `error: Cannot read properties of null (reading '1')` and exit 2. Exit 2 is the wrong answer twice over: it reports an unreadable corpus when the corpus read fine, and it leaves a reviewer nothing to act on. Skipping the file silently is the opposite failure — a green produced by not looking at a file that is in the corpus. `basename()` over `abs.lastIndexOf('/')` because the slice is a separator assumption that happens to hold on this platform and nowhere else. | (a) Let it throw and exit 2 - rejected: an opaque crash on one stray filename trains people to disable the gate. (b) Skip the file silently - rejected: a false pass; the file is in the corpus and `D1`/`D2`/`D3` scan it regardless. (c) Tighten the `D` checks' own file filter to the strict regex so the two agree - rejected: that changes which files the pre-existing checks scan, and this merge may not alter an existing check. |

<!-- DOC-AGENT RULE (user directive 2026-09-30, binding):
  A team doc agent touching another lane's ticket own is a GUEST in that
  file. It MUST ensure the owning agent's ticket structure is not broken:
  (1) verify decision-log table integrity BEFORE and AFTER every edit —
  contiguous pipe-prefixed rows, uniform cell counts, no blank-line
  splits, no reflowed/reworded/reordered rows; (2) additive-only — file
  the requested record, never repair, reformat, or "clean up" existing
  rows (table-split repairs belong to the owning lane); (3) narrow scope
  — only the requested change, one ticket per edit, never batch across
  tickets; (4) never run formatters over ticket files (prettierignored
  per d1117fc — a reflowed table is a broken table). A doc edit that
  breaks the table is worse than no edit: revert it and report.
-->

## Acceptance criteria

<!-- AC STANDARD (2xx+; user directive 2026-09-30, binding on new tickets):
  1. Direct to the point: each AC names ONE checkable outcome, no compound
     conditions. If an AC needs "and", split it.
  2. Runnable + agent-verifiable: every AC carries its own pass bar — the
     exact command (or probe) and the expected output/exit code — so any
     agent can run it and paste the result. No AC may require a manual
     check by the user, an eyeball test, or "confirm in the UI by hand".
  3. No recursive ticket dependencies: an AC must never be satisfiable only
     by opening another ticket. Cross-ticket coordination goes in Scope/
     Risks as a named handoff with an owner, never inside an AC box.
     (Pre-2xx tickets with chained ACs are grandfathered, not rewritten.)
  4. Decomposition: a big feature ticket MUST be broken into scoped
     dependent tickets first (parent keeps goal + map; children carry
     simple runnable ACs per rules 1–3), each independently landable and
     gateable. One ticket = one lane, one close bar.
-->

- [x] **AC1** — `docs/tickets/TEMPLATE.md` carries an agents-in-lifecycle field replacing or augmenting the singular `**Responsible agent:**`, whose text specifies that it lists **EVERY** agent that touched the ticket's lifecycle (author, implementer, QA, closer) and names the owning roles. **Pass bar:** the field's text is quoted verbatim into `## Verification`, the quote states plural semantics explicitly, and the singular field is either removed or explicitly superseded in the same edit — with the superseded-by note quoted.

- [x] **AC2** — `docs/tickets/TEMPLATE.md`'s `## Audit` section gains a documentation-integrity gate row positioned as the **FINAL** gate of the QA pipeline. **Pass bar:** the new row's full text is quoted verbatim into `## Verification`, and its position relative to the existing QA-gate / static-gate / close-verdict rows is stated explicitly (expected: last gate row, immediately preceding the close-verdict row).

- [x] **AC3** — `AGENTS.md`'s `### QA gate workflow` is amended to place the doc-integrity gate as the final pipeline step, naming the owning agent. **Pass bar:** the amended section is quoted verbatim into `## Verification`, and the resulting step ORDER is stated explicitly as dev → test → QA → **doc integrity** → close.

- [x] **AC4** — `docs/house-rules.md` is amended consistently with AC3 (its QA-related rows are at `:29` and `:84`; the brief cited `:27`/`:84`, so the implementing lane quotes the live line numbers it actually edits). **Pass bar:** the added or changed row is quoted verbatim, and any conflict between `AGENTS.md` and `house-rules.md` is reported — including the known `AGENTS.md:136` vs `house-rules.md:36` format-correction conflict named in Background.

- [x] **AC5** — The gate is specified as **read-only**, with the REGRESSION vs HISTORICAL-DISCLOSED classification and an explicit prohibition on rewriting `(est.)` sections. **Pass bar:** the rule text is quoted verbatim into `## Verification`, and the three-way boundary is stated as a table with one row each for **what BLOCKS** (REGRESSION), **what is REPORTED but never blocks and never rewrites** (HISTORICAL-DISCLOSED), and **what is a PLACEHOLDER and therefore not a violation** (`docs/sessions/TEMPLATE.md:5`).

- [x] **AC6** — A ticket-lifecycle audit procedure is defined and **RUN** across all 235 tickets, checking: status present and in-vocabulary; index row exists and resolves to a real file; agents-in-lifecycle present; AC section present; decision log present; priority present-or-grandfathered; Audit section present. **Pass bar:** a table of check → count → violations, every violation listed by ticket number, the 0-broken-link / 0-orphan baseline explicitly re-confirmed as still green, and the raw-vs-tolerant count pair reported per the decision-log row on heading tolerance.

- [x] **AC7** — The grandfathering rule is honoured and **208 legitimately priority-exempt pre-200 tickets are NOT modified**. **Pass bar:** `git status --porcelain docs/tickets/` shows zero modification to any pre-200 `TKT-*.md`, and the audit output reports the 208 as informational (count only, zero violations).

- [x] **AC8** — A log-history structure check is defined and **RUN** across all 31 session files (30 dated + `TEMPLATE.md`) and all ticket decision logs, covering: session heading format conformance; decision-log table cell-count integrity (blank-line-split and unescaped-pipe defect classes); chronological ordering of appended sections; template placeholders excluded. **Pass bar:** per-check counts, every violation cited by `file:line`, and each violation classified REGRESSION or HISTORICAL-DISCLOSED — with the 67 `(est.)` headings and the 11 non-uniform decision-log tables all landing in HISTORICAL-DISCLOSED.

- [x] **AC9** — The gate is proven to **fire**, not merely defined. **Pass bar:** either (a) a synthetic violation is created, the detection output is quoted, and `git status --porcelain` shows it fully reverted afterward, or (b) an existing real violation is quoted as detection evidence. **A specification with no demonstrated detection FAILS this AC** — this AC is not satisfied by the gate existing, only by the gate being observed to catch something.

- [x] **AC10** — **Scope discipline:** the audit reports violations but fixes **no** ticket content except the template and the two governance docs. **Pass bar:** `git status --porcelain` output pasted into `## Verification` showing no `TKT-*.md` file other than this ticket was modified.

## Verification

<Commands run and their evidence — to be filled by the implementing lanes.>

**Authoring-lane evidence (ticket creation only, 2026-10-04).** The PM authored this
ticket and the index row, and deliberately ran **no** audit and wrote **no** gate —
those are the two implementing lanes (decision row 1). Measured while filing:

```
$ ls docs/tickets/TKT-*.md | wc -l                          # 235
$ grep -cE '^\| \[TKT-[0-9]+' docs/tickets/README.md         # 235  (index rows)
$ git log --all --oneline --diff-filter=A -- 'docs/tickets/TKT-217*'
                                                             # (empty) -> 217 was free
```

Index↔file consistency re-confirmed by a parser over all 235 rows: **0** index rows
pointing at a missing file, **0** ticket files orphaned from the index, all 235 rows
carrying exactly 6 cells.

### Ticket-lifecycle lane evidence (AC1, AC2, AC6, AC7, AC10 — PM lane, 2026-10-04)

**Working-tree caveat, read this before comparing any count.** The tree was **already
dirty** when this lane started: `git status --porcelain docs/tickets/` showed 39
entries, of which 6 were modifications/deletions by other lanes (TKT-040, TKT-106b
deleted, TKT-106h, TKT-125, TKT-139, README) and 31 were **untracked** `TKT-*.md`
files. At `HEAD` only **204** ticket files are tracked; 31 more exist untracked. So
"235 tickets" is a **working-tree** figure, and a doc-integrity gate run on a dirty
tree will see files git does not track. Snapshot taken before any edit:
`/tmp/opencode/217-baseline-git-status.txt` (39 lines).

#### AC1 — agents-in-lifecycle field

Exact new field text (`docs/tickets/TEMPLATE.md:9`), verbatim:

```
- **Agents (lifecycle):** <author/cutter>; <implementer(s)>; <testing>; <QA>; <closer>
```

Its contract is the `<!-- AGENTS-IN-LIFECYCLE (user directive 2026-10-04, binding on
new tickets): … -->` block immediately below it in `TEMPLATE.md`, which specifies:
it is a LIST not a single owner; the five roles in lifecycle order; `;` separation;
multiple implementers are multiple entries; a role that never happened is **omitted**
and an agent that has not run yet is written `(pending)`; APPEND-ONLY (a role is added
in the same commit as the work, the field grows left-to-right, never reorder or
delete an entry that already happened, supersede by appending); and FORWARD-ONLY
(no backfill, absence does not mean "no agent was involved").

Header order comment `TEMPLATE.md:43-44` updated in the same edit to
`… → Responsible agent → Agents (lifecycle) → Created → Linked sessions.` — leaving
it stale would have created a self-contradiction inside the one file whose job is
not to.

**Pre-change baseline (AC1): 234/236 carry the singular field; 2 do not —
`TKT-070` and `TKT-106i`** (check C7). No ticket carries the new lifecycle list yet
(0/236, check C8) — expected, the field did not exist.

Disposition of the singular field: **KEPT-AND-SUPERSEDED** (decision row 10), on
measured evidence — 7 live non-corpus references: six `.opencode/agents/*-doc.md`
definitions select ownership by the field NAME (`backend-doc.md:17`,
`database-doc.md:17`, `devops-doc.md:16`, `frontend-doc.md:16`, `research-doc.md:17`),
plus `benchmark/benchmark_spike_template.md:5`.

```
$ grep -rn 'Responsible agent' --include='*.md' . | grep -v '^./docs/tickets/TKT-'
./benchmark/benchmark_spike_template.md:5:- **Responsible agent:** research-lead
./docs/tickets/TEMPLATE.md:8:  (the field itself)
./docs/tickets/TEMPLATE.md:43: (the header-order comment)
./.opencode/agents/devops-doc.md:16: … (docs/tickets/, Responsible agent `devops-*`) …
./.opencode/agents/research-doc.md:17: … (docs/tickets/, Responsible agent `research-*`) …
./.opencode/agents/backend-doc.md:17: … (docs/tickets/, Responsible agent `backend-*`) …
./.opencode/agents/frontend-doc.md:16: … (docs/tickets/, Responsible agent `frontend-*`) …
./.opencode/agents/database-doc.md:17: … (docs/tickets/, Responsible agent `database-*`) …
```

#### AC2 — doc-integrity gate row in `## Audit`

Exact new row text, verbatim from `docs/tickets/TEMPLATE.md:248`:

```
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
```

Resulting row order (4 columns, verified uniform — 4 unescaped pipes on every row,
no blank-line split, `<…>` placeholders contain no literal pipes):

| # | Row | Owner | Class |
| - | --- | ----- | ----- |
| 1 | `Date \| Owner \| Gate / commit \| Result + refs` | — | header |
| 2 | `---- \| ----- \| ------------- \| -------------` | — | separator |
| 3 | `QA gate: \`<command>\`` | `<testing/qa agent>` | gate |
| 4 | `Static gate: \`go vet ./...\`` | `<qa agent>` | gate |
| 5 | **`Doc-integrity gate (FINAL gate, read-only): \`<doc-integrity command>\``** | **`<devops-qa agent>`** | **gate — NEW** |
| 6 | `Close verdict + commits: \`<full SHA> <subject>\`` | `<team lead>` | close |

The new row is the **last gate row and sits immediately above the close-verdict
row**, as AC2 requires. `<doc-integrity command>` is a deliberate placeholder, not an
omission — the gate script is the `devops-qa` lane's AC and does not exist yet;
inventing a path here would make the template the authority on a command the other
lane owns (decision row 11). **Handover dependency, named not blocking:** the
`## Audit` row is final once `devops-qa` returns the chosen command string; nothing
else in AC2 depends on it.

The `AUDIT RULE` comment block gained three lines stating row ORDER = gate order
(test → static → doc integrity → close), that the doc-integrity gate is READ-ONLY
and never edits, and that findings are classed REGRESSION (blocks) vs
HISTORICAL-DISCLOSED (reported, never blocked, never rewritten). Detail owned by
the other lane (the three-way boundary table, the `(est.)` prohibition, the
placeholder carve-out) is **not** duplicated here.

Only **2 of 236** tickets have an `## Audit` section — `TKT-146` (pre-existing) and
`TKT-217` itself — so this template change binds **new tickets only**. That is
precisely why decision row 3's forward-only decision matters: there is nothing to
backfill into.

#### AC6 + AC7 — ticket-lifecycle audit, run over the whole corpus

Re-runnable procedure. Script: `/tmp/opencode/tkt217_lifecycle_audit.py` (read-only;
wrote nothing — proven by byte-identical `git status --porcelain` before/after, see
AC10). Run from the repo root. Two modes: default = report everything, exit 0;
`--gate` = exit 1 only on a REGRESSION (deviation from the pinned baseline).

```
$ python3 /tmp/opencode/tkt217_lifecycle_audit.py          # report mode
$ python3 /tmp/opencode/tkt217_lifecycle_audit.py --gate   # gate mode
```

Checks carry **stable IDs `C1`-`C16`** so the gate-lane script can consume them
rather than reimplement them.

> **SUPERSEDED 2026-10-04.** That throwaway script lived in `/tmp` and no longer exists;
> its checks now live in `scripts/gate-doc-integrity.mjs` as `L1`-`L7` under the `Cnn`
> ids, so the re-runnable procedure is `node scripts/gate-doc-integrity.mjs` and the
> table below reconciles against the gate's own output. The script is retained only as
> cross-validation evidence for the port (0 tuple divergence, same corpus).

| Check | What it asserts | Count | Violations | Disposition |
| ----- | --------------- | ----- | ---------- | ----------- |
| C1 | ticket files enumerated | 236 | — | inventory |
| C2 | `**Status:**` present | 236/236 | — | REGRESSION |
| C3 | status value in vocabulary | 235/236 | `TKT-016=superseded` | REGRESSION — report, never normalize |
| C4 | index row exists | 236/236 | — | REGRESSION |
| C5 | index row resolves to a real file | 236/236 | — | **GREEN BASELINE: 0 broken** |
| C6 | ticket file not orphaned from index | 236/236 | — | **GREEN BASELINE: 0 orphans** |
| C7 | singular `**Responsible agent:**` present | 234/236 | `TKT-070`, `TKT-106i` | HISTORICAL-DISCLOSED |
| C8 | agents-in-lifecycle list (NEW field) | 0/236 | all 236 | informational — new field |
| C9a | AC section, tier-1 exact (anchored EOL) | 228/236 | 8 | raw count |
| C9b | AC section, tier-2 substring prefix | 229/236 | 7 | raw count |
| C9c | AC section, tier-3 tolerant (case/prefix/`#`) | 232/236 | `TKT-105`, `TKT-106i`, `TKT-117`, `TKT-141` | REGRESSION — authoritative |
| C10 | `## Decision log` present | 225/236 | 11 tickets | REGRESSION |
| C11a | `**Priority:**` on every post-200 ticket | 24/24 | — | REGRESSION — 0 expected |
| C11b | pre-200 grandfathered, no Priority | 208/212 | — | informational, never modified |
| C11c | pre-200 tickets that DO carry Priority | 4/212 | `TKT-188a`, `TKT-188b`, `TKT-188c`, `TKT-188d` | HISTORICAL-DISCLOSED |
| C12 | `## Audit` section present | 2/236 | `TKT-146`, `TKT-217` | informational, forward-only |
| C13 | index status column mirrors file status | 236/236 | — | REGRESSION |
| C14 | index Priority column mirrors header line | 24/24 | — | REGRESSION |
| C15 | index rows carry exactly 6 cells | 236/236 | — | REGRESSION |
| C16 | ticket number unique across files | 236/236 | — | REGRESSION |

**Violations by ticket number.**

- **C3 — status outside the declared vocabulary (1):** `TKT-016` = `superseded`.
  Not in `TEMPLATE.md:6`'s vocabulary. **Reported, not normalized** (decision row 8);
  changing a status value is out of scope. Both the ticket file and the index
  (`README.md:50`) agree, so this is a vocabulary gap, not an index drift.
- **C9c — missing `## Acceptance criteria` section (4):** `TKT-105`, `TKT-106i`,
  `TKT-117`, `TKT-141`.
- **C10 — missing `## Decision log` (11):** `TKT-023`, `TKT-024`, `TKT-025`,
  `TKT-106`, `TKT-106b`, `TKT-106c`, `TKT-106d`, `TKT-106e`, `TKT-106f`,
  `TKT-106g`, `TKT-106i`.
- **C7 — singular `Responsible agent:` absent (2):** `TKT-070`, `TKT-106i`.
- **C11c — pre-200 tickets carrying a `Priority:` line against the MUST-NOT rule (4):**
  `TKT-188a`, `TKT-188b`, `TKT-188c`, `TKT-188d`.

**Raw-vs-tolerant pair (decision row 7), with the ladder made explicit.** The AC
brief quoted "231/235 tolerant, 4 missing" — **reproduced exactly** (232/236 here,
+1 = TKT-217 itself). It also quoted an exact-match count of 230/235; the measured
ladder is **228 / 229 / 232**, so that figure is **not reproducible** and is
corrected here rather than repeated. All three tiers:

- tier-1, `^##\s+Acceptance criteria$` anchored at EOL → **228/236**, missing 8:
  the 4 genuinely-missing **plus** `TKT-070` (`### Acceptance criteria (per phase):`
  — level 3), `TKT-073` (`## Acceptance Criteria` — capital C), `TKT-127`
  (`## Acceptance criteria (design-level — …)` — trailing qualifier).
- tier-2, `^##\s+Acceptance criteria` substring → **229/236**, missing 7: tier-1's 8
  minus `TKT-127`.
- tier-3, `^#{2,4}\s+acceptance criteria` case-insensitive → **232/236**, missing the
  true 4. **Authoritative.**

**Re-confirmed green baselines (AC6): `C5` broken index links = 0, `C6` orphaned
ticket files = 0**, plus `C16` duplicate ticket numbers = 0. Index rows parsed 236,
all 6 cells each. Status tally across the index: `done` 128, `draft` 48,
`in-progress` 40, `open` 15, `closed` 2, `qa` 2, `superseded` 1.

**Corrections to the brief's figures, measured not inherited.** (a) `qa` **is** used
— twice, `README.md:156` (TKT-120) and `:158` (TKT-122); the earlier "zero" claim was
wrong. (b) `superseded` is the real vocabulary defect (C3). (c) `## Decision log` is
**225/236, i.e. 11 missing — not the 12 quoted**. Cause identified, not guessed: at
`HEAD` the missing set is 12 and includes **both** `TKT-106b-availability-search-engine.md`
(deleted in the working tree by another lane) and `TKT-106b-server-semantic-retrieval.md`.
The corpus therefore carried a **duplicate ticket number** (`106b` on two files) that
one index row could not resolve; the working-tree deletion resolves it, and C16 now
reads 0. (d) The tolerant AC count reproduces; the quoted exact count does not (see
ladder above). (e) New, not previously flagged: **4 pre-200 tickets carry a
`Priority:` line** (C11c), which the `TEMPLATE.md` PRIORITY block says they MUST NOT
have. Reported, not fixed (AC7 forbids modification).

**AC7 — grandfathering honoured.** All **208** pre-200 tickets lacking `Priority:`
are reported as an informational count (C11b) with **zero violations**, and **none
was modified** — see the AC10 porcelain proof. C11a independently confirms **0 of 24**
post-200 tickets are missing `Priority:`.

**Gate-mode behaviour — why the gate is not born red (decision row 12).** 16 findings
sit in blocking-class checks today. Pinned as the HISTORICAL-DISCLOSED baseline, so
they report but never block; only a **deviation** blocks:

```
$ python3 /tmp/opencode/tkt217_lifecycle_audit.py --gate
| Class | Count | Detail |
| REGRESSION (blocks) | 0 | — |
| HISTORICAL-DISCLOSED (reports, never blocks, never rewritten) | 16 | 16 findings match the pinned baseline |
| HEALED (baseline entry no longer observed) | 0 | — |
GATE MODE (--gate): 0 REGRESSION finding(s); 16 HISTORICAL-DISCLOSED reported.
EXIT=0
```

**Detection proven, not asserted (handover evidence for the gate lane's AC9).** Three
synthetic defects were injected into a **throwaway copy** of `docs/tickets/` under
`/tmp` — the real working tree was never touched — then the copy was deleted:

```
injected: broken link, out-of-vocab status, orphan file
| C3 | status value in vocabulary | 234/236 | TKT-016=superseded, TKT-215=fin-rocks | REGRESSION (report; never normalize) |
| C5 | index row resolves to a real file | 234/235 | TKT-215-DOES-NOT-EXIST.md | REGRESSION — green baseline is 0 broken |
| C6 | ticket file is not orphaned from the index | 234/236 | TKT-214, TKT-215 | REGRESSION — green baseline is 0 orphans |
| REGRESSION (blocks) | 6 | C13:TKT-215: file=fin-rocks index=done, C3:TKT-215=fin-rocks, C4:TKT-214, C5:TKT-215-DOES-NOT-EXIST.md, C6:TKT-214, C6:TKT-215 |
GATE MODE (--gate): 6 REGRESSION finding(s); 16 HISTORICAL-DISCLOSED reported.
EXIT_AFTER=1
```

Both green baselines (C5 broken link, C6 orphan) fired, plus the vocabulary check
and the index/file status mirror. This is evidence for the gate lane's AC9; it does
**not** discharge AC9, which is about the shipped gate script.

#### AC10 — scope discipline

The audit wrote nothing, proven by diffing the porcelain against the pre-edit
snapshot:

```
$ diff /tmp/opencode/217-baseline-git-status.txt /tmp/opencode/217-after-audit-git-status.txt
IDENTICAL to pre-audit baseline — audit wrote nothing
```

This lane edited exactly three files: `docs/tickets/TEMPLATE.md` (AC1, AC2),
`docs/tickets/TKT-217-doc-integrity-qa-gate.md` (this file), and
`docs/tickets/README.md` (this ticket's own index row: `Priority` cell `P4`→`P6`,
required by C14, plus the row was already appended at filing). **Zero** pre-200
tickets touched. `AGENTS.md`, `docs/house-rules.md`, and every other `TKT-*.md` are
untouched by this lane — `AGENTS.md` (AC3) is the Supervisor's. The final porcelain
and the full command log are in the session record.

### Doc-integrity gate lane evidence (AC4, AC5, AC8, AC9 — `devops-qa` lane, 2026-10-04)

**Deliverable:** `scripts/gate-doc-integrity.mjs` — Node ESM, zero runtime dependencies, read-only.

#### 1. Command and exit-code contract

```bash
node scripts/gate-doc-integrity.mjs            # full run
node scripts/gate-doc-integrity.mjs --quiet    # summary table + verdict only
node scripts/gate-doc-integrity.mjs --root DIR # scan DIR/docs/{sessions,tickets} (hermetic)
node scripts/gate-doc-integrity.mjs --report OUT.md   # also write the report
```

| Exit | Meaning | Blocks the pipeline? |
| ---- | ------- | -------------------- |
| `0` | No REGRESSION-class finding. HISTORICAL-DISCLOSED findings may exist and are listed. | no |
| `1` | At least one REGRESSION-class finding. | **YES** |
| `2` | Usage error, or an unreadable corpus. | **YES** (a gate that cannot run is not a pass) |

The gate's **only** write is its own report via `--report`, and that path is
**refused** for any destination resolving under `docs/`:

```console
$ node scripts/gate-doc-integrity.mjs --report docs/x.txt --quiet
error: refusing to write inside docs/ — this gate is read-only and its report is the only thing it may ever produce
EXIT=2
```

There is no `--fix` flag and no in-place repair code path.

#### 2. The three-way boundary (AC5), and the `house-rules.md` row added (AC4)

`docs/house-rules.md:29` was edited **in place** (text only, no line added or
removed) so the pipeline order is stated at the gate row itself:

```diff
- - QA gate: Dev writes code → Testing agent runs tests → QA runs `go vet` → Done if passed
+ - QA gate: Dev writes code → Testing agent runs tests → QA runs `go vet` → **devops-qa runs the doc-integrity gate (read-only, final gate)** → Done only if every gate passed; see “Documentation Integrity Gate” below
```

A new `## Documentation Integrity Gate` section was appended at
`docs/house-rules.md:103`, naming `devops-qa` as owner, after `:98` so that no
line-number citation rots. It carries the read-only rule, the exit contract, the
three-way boundary, the standing conflict, the lane split, and the prohibitions.
The verbatim boundary table added there:

| Class                | Blocks?          | Rewrites? | What lands here                                                                                                                                                                                                                                                   |
| -------------------- | ---------------- | --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| REGRESSION           | YES, exit 1      | never     | Decision-log table split by a blank line; malformed row (cell count != its own header); pipe block with no valid header+separator pair; session section out of chronological order; duplicate stamp; stamp date != file date. Dated on/after the baseline freeze. |
| HISTORICAL-DISCLOSED | no, reported     | never     | Pre-rule `(est.)` stamps; pre-existing non-canonical heading forms (the `+0800` offset, hyphen for em-dash, date-only); out-of-vocabulary status values; pre-200 tickets with no `Priority:`; structure defects dated before the freeze.                          |
| PLACEHOLDER          | no, not a defect | n/a       | A template file's own placeholder lines, e.g. `docs/sessions/TEMPLATE.md:5`.                                                                                                                                                                                      |

**Citation-preservation proof.** 21 line-number citations into
`docs/house-rules.md` exist (`:1` x2, `:25` x3, `:27` x2, `:28` x2, `:35` x5,
`:36` x5, `:70` x2, `:76` x6, `:98` x1). All nine cited line numbers verified
byte-identical after the amendment:

```console
$ for n in 1 25 27 28 29 35 36 70 76 98; do ... compare pre/post ...; done
  :1  UNCHANGED  # House Rules
  :25  UNCHANGED  - Migration policy: read `docs/architecture/migration-polic
  :27  UNCHANGED  - Team lead owns ticket close — includes commit SHAs for h
  :28  UNCHANGED  - PM owns ticket index — maintains accuracy, statuses, seq
  :29  TEXT-EDITED (in place; line number preserved)
  :35  UNCHANGED  - Never commit another agent's scope
  :36  UNCHANGED  - Session end: append to `docs/sessions/YYYY-MM-DD.md` (fi
  :70  UNCHANGED
  :76  UNCHANGED  | **Never commit secrets, credentials, API keys, or tokens
  :98  UNCHANGED  5. **No running/stopping services or processes** — agents
```

#### 3. AC8 — log-history structure check, defined and RUN

Scope: **31 session files** (30 dated + `TEMPLATE.md`) and **236 ticket files**,
of which 225 carry a `## Decision log` section.

```console
$ node scripts/gate-doc-integrity.mjs --root /tmp/opencode/docint/snap
Documentation-integrity gate — READ-ONLY (never writes docs/)
corpus root: /tmp/opencode/docint/snap  (--root fixture mode)  |  gate in force from: 2026-10-05  |  sessions: 31 files  |  tickets: 236 files

Per-check summary
  check  name                           scope              scanned  REGRESSION  HIST-DISCL  PLACEHLD  UNDATED  blocks
  -----  -----------------------------  -----------------  -------  ----------  ----------  --------  -------  ------
  S1     session-heading-conformance    31 files           665      0           175         1         0        no
  S2     session-stamp-ordering         625 ordered pairs  655      0           0           0         0        no
  S3     session-stamp-vs-file-date     files: 30 dated    6        0           6           0         0        no
  D1     decision-log-table-continuity  236 tickets        225      0           12          0         0        no
  D2     decision-log-row-cell-count    escape-aware `\|`  2308     0           11          0         0        no
  D3     decision-log-row-order         236 tickets        6        0           6           0         0        no
  note: S1: 489 of 665 session headings are canonical `## YYYY-MM-DDTHH:MM:SS±HH:MM — topic`; the rest are classified below.
  note: D1: 11 ticket file(s) carry no `## Decision log` section — that is check L5 (PM lane), out of scope here.
  note: D1: 219 decision-log tables parsed across 225 tickets.
  note: D2 counts UNESCAPED pipes only: a correctly escaped `\|` is one cell, so a naive count would raise 49 false violations on this corpus.

TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=210  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
EXIT=0
```

**The corpus is a moving target.** `docs/sessions/2026-10-04.md` was appended to
by a parallel lane at `12:35:24` local against a clock reading `12:35:53`, and
`HEAD` moved `319616d9` → `9ecbd785` during this session. Live runs therefore
drift by 1-2 findings per append. The run quoted above is pinned to a snapshot
taken at `2026-10-04T12:38:50+08:00` at `HEAD=9ecbd785`, corpus fingerprint
`sha256(per-file hashes of docs/sessions + docs/tickets) =
cff64412224627aa0bc858b71d267adee78a906c0ff85a18e9345ca536961e1f`, and is
re-runnable to the byte:

```console
$ node scripts/gate-doc-integrity.mjs --root /tmp/opencode/docint/snap > run1.txt 2>&1; echo "EXIT1=$?"
$ node scripts/gate-doc-integrity.mjs --root /tmp/opencode/docint/snap > run2.txt 2>&1; echo "EXIT2=$?"
EXIT1=0
EXIT2=0
$ diff run1.txt run2.txt && echo IDENTICAL
IDENTICAL
```

**Per-check counts, and every violation by `file:line` with its class.** All 210
are HISTORICAL-DISCLOSED; **0** are REGRESSION; **1** is PLACEHOLDER; **0** UNDATED.

*S1 — session-heading conformance (665 headings scanned, 489 conforming):*

| Sub-class | Count | Class |
| --------- | ----- | ----- |
| Canonical `## YYYY-MM-DDTHH:MM:SS±HH:MM — topic` | 489 | conforming |
| Pre-rule `(est.)` disclosed stamp — **the 67 the pass bar pins** | 67 | HISTORICAL-DISCLOSED |
| Non-canonical offset `+0800` (no colon) | 103 | HISTORICAL-DISCLOSED |
| Wrong separator (hyphen for em-dash) | 1 | HISTORICAL-DISCLOSED |
| No stamp at all — structural heading or date-only form | 4 | HISTORICAL-DISCLOSED |
| Template placeholder line | 1 | PLACEHOLDER |

The 67 `(est.)` headings land HISTORICAL-DISCLOSED as the pass bar requires, and
the gate proposes no correction for any of them. The 1 PLACEHOLDER is
`docs/sessions/TEMPLATE.md:5` — the placeholder itself, excluded. The remaining
108 non-canonical headings are listed individually by the gate; the
`+0800` form spans `docs/sessions/2026-09-29.md:1,29,64,86,109,285,331,365,384`,
`2026-09-30.md:5,64,98,123,138,154,240,253,267,275,286,439,524,537,546,560,788,811,823,833,841,853,859,867,878,901,923,946,956,968,1002,1030,1358,1384,1413,1419`,
`2026-10-01.md:5,25,45,65,77,92,107,119,134,140,152`, `2026-10-02.md:5,17,31,49,71,83,99,116,137,170,180,196,214,234,249,266,281,293,308,320,332,344,359,374,386,398,410,427`,
`2026-10-03.md:5,23,95,105,115,125,135,188,204,220,237,245,260,273,286,296,308,323,341`; the separator defect is
`docs/sessions/2026-09-21.md:177`; the 4 stamp-less headings are
`docs/sessions/2026-09-07.md:196`, `2026-09-14.md:224,243,272`.

*S2 — session-stamp ordering (655 stamps, 625 ordered pairs):* **0 findings.**
No duplicate stamps and no out-of-order section anywhere in the corpus, so this
check is a clean green baseline and any future violation blocks.

*S3 — stamp date vs file date (6 findings, all HISTORICAL-DISCLOSED):*
`2026-09-19.md:356`, `2026-09-27.md:975`, `2026-09-28.md:345,385,422,438` — each
a post-midnight section filed under the day it started (the pre-rule shape).

*D1 — decision-log table continuity (225 sections, 219 tables; 12 findings, all HISTORICAL-DISCLOSED):*

| Ticket | Line | Defect |
| ------ | ---- | ------ |
| TKT-006-testing-agents.md | 44 | separator row has 5 cells vs a 4-cell header |
| TKT-026-bun-migration-runner.md | 66 | separator row has 4 cells vs a 3-cell header |
| TKT-034-valkey-helm-repo.md | 37 | separator row has 6 cells vs a 4-cell header |
| TKT-036-valkey-stale-repo.md | 38 | separator row has 6 cells vs a 4-cell header |
| TKT-074-local-iac-stack.md | 37 | documented per-decision subsection shape, no table (format variant) |
| TKT-084-bun-adapter.md | 33 | no separator row at all |
| TKT-093-marketplace-settlement-model.md | 47 | no separator row at all |
| TKT-109-how-to-run-tests.md | 50 | separator row has 5 cells vs a 4-cell header |
| TKT-194-rls-tenant-isolation-red.md | 252 | **table split by a blank line** |
| TKT-203-ticket-integrity-sweep.md | 42 | **table split by a blank line** |
| TKT-206b-counter-dimension-port-build.md | 150 | **table split by a blank line** |
| TKT-213-bookings-slot-exclusion-constraint.md | 251 | **table split by a blank line** |

Four blank-line splits, seven malformed separators, one documented variant.
`docs/tickets/TKT-217`'s Background measured 11 non-uniform tables; the count is
now 16 defect sites because the corpus grew by one ticket and because D1
additionally detects the missing/mismatched-separator class that a cell-count
check alone cannot see. All land HISTORICAL-DISCLOSED, and the DOC-AGENT RULE
keeps the repair with each owning lane.

*D2 — escape-aware cell-count integrity (2308 rows scanned, 11 findings, all HISTORICAL-DISCLOSED):*
`TKT-006:56` 5v4, `TKT-026:87` 4v3, `TKT-034:42` 6v4, `TKT-036:43` 6v4,
`TKT-073:79` 3v4, `TKT-095:51` 6v4, `TKT-109:55` 5v4, `TKT-110:54` 8v4,
`TKT-137:50` 10v4, `TKT-153:133` 5v4, `TKT-192:194` 3v4 — all
`docs/tickets/…`, full paths in the gate output. Both required defect classes are
represented: unescaped literal pipes (the `n > header` cases) and short rows (the
`n < header` cases). **The false positive the TKT-214 lesson warned about does not
occur**: 49 rows carry a correctly escaped pipe where a naive count would disagree,
and none of them is reported.

*D3 — decision-row ordering (6 findings, all HISTORICAL-DISCLOSED):*
`TKT-004:53` a `2026-09-05` row after a `2026-09-21` row; `TKT-045:67` a
`2026-07-07` row after a `2026-09-07` row (a date typo the gate reports without
guessing); `TKT-070:116` and `:171`; `TKT-126:206`; `TKT-128:202`.

**Independent cross-validation.** A second implementation, written independently
in Python from the specification rather than transliterated from the Node gate,
was run over the same pinned snapshot and its findings diffed tuple-by-tuple:

```console
gate findings: 211  python findings: 211
ONLY IN GATE: 0
ONLY IN PYTHON: 0
```

#### 4. AC9 — proof the gate FIRES

Both AC9 routes were used.

**(a) In-repo synthetic violation, detected, then fully reverted.** Two rows were
injected into this ticket's decision-log section inside its table — one after a
blank line (the split class), one carrying a raw literal pipe (the unescaped-pipe
class). Dated `2026-10-04` they were classified HISTORICAL-DISCLOSED (baseline);
re-dated to `2026-10-05`, the first gated day, the same two rows block:

```console
$ node scripts/gate-doc-integrity.mjs; echo "EXIT=$?"
Per-check summary
  check  name                           scope              scanned  REGRESSION  HIST-DISCL  PLACEHLD  UNDATED  blocks
  -----  -----------------------------  -----------------  -------  ----------  ----------  --------  -------  ------
  D1     decision-log-table-continuity  236 tickets        225      1           12          0         0        YES
  D2     decision-log-row-cell-count    escape-aware `\|`  2310     1           11          0         0        YES
...
REGRESSION findings — BLOCK (exit 1) — 2
  [D1] docs/tickets/TKT-217-doc-integrity-qa-gate.md:249 — decision-log table split by a blank line — rendered markdown shows two tables; a table must be contiguous
  [D2] docs/tickets/TKT-217-doc-integrity-qa-gate.md:251 — malformed row: 5 cells vs 4 in the header (header at :234) — unescaped literal `|` in a cell, or a short row

HISTORICAL-DISCLOSED findings — reported, never rewritten — 210
TOTALS  REGRESSION=2  HISTORICAL-DISCLOSED=210  PLACEHOLDER=1  UNDATED=0
VERDICT: FAIL — 2 REGRESSION-class finding(s).
EXIT=1
```

Revert evidence — byte-identity plus an unchanged `git status` over `docs/`:

```console
$ sha256sum docs/tickets/TKT-217-doc-integrity-qa-gate.md    # AFTER revert
c6e6072c699765c7663b6450b0c6c7a882d6896ea00c765ec2a91eaae2264d93  docs/tickets/TKT-217-doc-integrity-qa-gate.md
$ wc -c < docs/tickets/TKT-217-doc-integrity-qa-gate.md
58602                                    # identical to the pre-probe value
$ diff gitstatus-before.txt gitstatus-after.txt && echo IDENTICAL
IDENTICAL — no tracked or untracked path under docs/ changed
$ node scripts/gate-doc-integrity.mjs --quiet | tail -2
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=210  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
```

The ticket is untracked, so `git status --porcelain` shows `??` before and after
and cannot evidence content; the sha256 and byte-count identity above is the
operative proof for this file.

**(b) Existing real violations, quoted as detection evidence.** The S1/S2/S3/D1/D2/D3
lists in section 3 are all real pre-existing findings, each cited by `file:line`
and each classified individually rather than blanket-flagged.

**Session-heading class, proven on a hermetic fixture.** A session file cannot be
synthesised in-repo without racing the parallel lanes writing
`docs/sessions/2026-10-04.md`, so the heading class was proven against a fixture
via the gate's `--root` mode. The fixture carries all three required defect
classes **plus** negative controls (a conforming heading, two correctly-escaped
pipe rows, and a wholly conformant ticket):

```console
$ node scripts/gate-doc-integrity.mjs --root /tmp/opencode/docint/fixture; echo "EXIT=$?"
Per-check summary
  check  name                           scope              scanned  REGRESSION  HIST-DISCL  PLACEHLD  UNDATED  blocks
  -----  -----------------------------  -----------------  -------  ----------  ----------  --------  -------  ------
  S1     session-heading-conformance    2 files            8        1           1           1         0        YES
  S2     session-stamp-ordering         6 ordered pairs    7        2           0           0         0        YES
  S3     session-stamp-vs-file-date     files: 1 dated     1        1           0           0         0        YES
  D1     decision-log-table-continuity  2 tickets          2        1           0           0         0        YES
  D2     decision-log-row-cell-count    escape-aware `\|`  7        2           0           0         0        YES
  D3     decision-log-row-order         2 tickets          1        1           0           0         0        YES

REGRESSION findings — BLOCK (exit 1) — 8
  [D1] docs/tickets/TKT-900-synthetic-a.md:13 — decision-log table split by a blank line …
  [D2] docs/tickets/TKT-900-synthetic-a.md:15 — malformed row: 5 cells vs 4 in the header …
  [D2] docs/tickets/TKT-900-synthetic-a.md:16 — malformed row: 2 cells vs 4 in the header …
  [D3] docs/tickets/TKT-900-synthetic-a.md:14 — decision row dated 2026-10-04 follows a row dated 2026-10-06 …
  [S1] docs/sessions/2026-10-06.md:5 — non-canonical UTC offset `+0800` (missing colon; AGENTS.md requires ±HH:MM)
  [S2] docs/sessions/2026-10-06.md:13 — duplicate stamp `2026-10-06T09:20:00+08:00` (first seen at line 11) …
  [S2] docs/sessions/2026-10-06.md:9 — out-of-order stamp `2026-10-06T09:02:00+08:00` follows `2026-10-06T09:07:00+08:00` (line 7) …
  [S3] docs/sessions/2026-10-07T10:00:00 — stamp date 2026-10-07 differs from file date 2026-10-06 …

HISTORICAL-DISCLOSED findings — reported, never rewritten — 1
  [S1] docs/sessions/2026-10-06.md:7 — pre-rule `(est.)` disclosed stamp — immutable, never corrected

PLACEHOLDER — not a violation — 1
  [S1] docs/sessions/TEMPLATE.md:3 — template placeholder line, not a violation: YYYY-MM-DDTHH:MM:SS±HH:MM — <session topic>

TOTALS  REGRESSION=8  HISTORICAL-DISCLOSED=1  PLACEHOLDER=1  UNDATED=0
VERDICT: FAIL — 8 REGRESSION-class finding(s).
EXIT=1
```

The three required classes are each detected **and** each classified correctly,
not blanket-flagged: the `+0800` heading is REGRESSION while the `(est.)` heading
beside it is HISTORICAL-DISCLOSED and the template line is PLACEHOLDER; the split
table and the unescaped-pipe row are REGRESSION while the two rows carrying
correctly escaped pipes produce **zero** findings. The fixture lives entirely
outside the repository, so `git status` is untouched by construction.

#### 5. The conflict, quoted and NOT resolved (AC4)

`AGENTS.md:136`:

> "Never edit, reorder, or reword an existing section … Corrections to the log
> itself (including misordered or erroneous sections) go in a NEW appended
> section, **never in a rewrite**."

`docs/house-rules.md:36`:

> "**Where the format is violated** — a wrong or out-of-order timestamp, a
> duplicate stamp, a malformed section — **append-only does not bind: the owner
> corrects it immediately**, reordering or correcting the affected entries in
> place while preserving their content byte-for-byte, and **appends the action to
> the log** …"

Both quotations are printed by the gate on every run under a
`STANDING GOVERNANCE CONFLICT — reported, NOT resolved` heading. The gate picks
no side, harmonises nothing, and edits neither document's rule. **103 of the 175**
non-canonical headings are the `+0800` form, so the conflict is the majority case,
and those 103 are reported with no correction proposed. A user ruling is required
before anyone acts on them.

#### 6. Lane split — one script, not two

> **SUPERSEDED 2026-10-04 — see `### Ticket-lifecycle merge evidence` below.**
> The merge proposal in this section was executed: `L1`-`L7` are implemented in this same
> file under the same machinery and `DELEGATED_CHECKS` is empty, so there is now ONE gate
> command. Everything below is kept as the record of what was true when this lane ran;
> it is annotated, not rewritten.

One entry point: `scripts/gate-doc-integrity.mjs`.

- **Implemented here (log-history structure):** `S1` heading conformance, `S2`
  stamp ordering, `S3` stamp vs file date, `D1` table continuity, `D2` escape-aware
  cell count, `D3` decision-row order.
- **Expected from the PM lane (ticket lifecycle, AC6/AC7), landing in this same
  file under the same `addFinding` / class / exit-code machinery — named in
  `DELEGATED_CHECKS`, deliberately NOT implemented here so the two lanes cannot
  duplicate logic:** `L1` status present and in vocabulary, `L2` index row resolves
  and no orphan ticket, `L3` agents-in-lifecycle present, `L4` acceptance-criteria
  section present (heading-tolerant), `L5` decision-log section present, `L6`
  priority present-or-grandfathered, `L7` `## Audit` section present.

PM's decision row 18 already commits to check IDs `C1`-`C16` and states the gate
"must CONSUME C1-C16, not reimplemented". **Merge proposal:** PM lands its checks
as an exported module under `scripts/` that `gate-doc-integrity.mjs` imports and
runs, so there is one command, one exit code, one baseline and one report. If PM
prefers a single physical file, the `addFinding`/`CLASSES`/`main` seam is already
there to append into. **If the lanes cannot merge, the split above is the
explicit fallback and is non-overlapping by construction.**

#### 7. Not run, and why

- `prettier --check` / `eslint` on the new script — **not run.** `house-rules.md`
  hard rule 5 bars an agent from invoking linters without a direct instruction, and
  none was given. Consequence to note at commit time: `.lintstagedrc.mjs` runs
  `eslint --fix` then `prettier --write` on staged `*.mjs`, so the script will be
  reformatted on commit. `docs/house-rules.md` is likewise prettier-covered and its
  pre-existing Forbidden-Rules table is **not** prettier-canonical, so that table
  will reflow at commit regardless — which is why this lane did not touch it.
- `nx` targets, `go vet`, `go test` — not applicable; the gate adds no Go and no
  project, which is why it is a script rather than an nx target.

#### 8. Follow-ups this lane could not complete

- `scripts/README.md` does not yet list the new gate; adding the line was outside
  this lane's file-ownership scope.
- Fingerprint-pinning the log-history checks (reconciliation row above) needs a
  second checked-in baseline artefact; proposed to PM rather than created here.
- Fingerprint-pinning the **lifecycle** checks needed that second artefact and does not
  any more: the pin lives in the gate file itself. The log-history checks are still on
  the date freeze, and that remains a recorded divergence rather than a silent one.
- The PM lane's `C1`-`C16` merge is still open. **CLOSED 2026-10-04 — merged; see
  `### Ticket-lifecycle merge evidence`.**

### Ticket-lifecycle merge evidence (AC6, AC7, AC9, AC10 — `devops-qa`, 2026-10-04)

**One command, both families.** `L1`-`L7` now live in `scripts/gate-doc-integrity.mjs`,
under the same `addFinding` / classification / exit-code machinery as `S1 S2 S3 D1 D2 D3`.
`DELEGATED_CHECKS` is **empty** and the gate prints `Delegated checks: NONE`. Nothing is
delegated, nothing was shelled out to, and no artefact outside this repository is a
runtime dependency: PM's `/tmp/opencode/tkt217_lifecycle_audit.py` was read, ported, and
is referenced here only as cross-validation evidence.

| `L` id | name (as declared) | `C` ids | What it asserts | Blocks? |
| ------ | ------------------ | ------- | --------------- | ------- |
| `L1` | ticket-status-present-and-in-vocabulary | `C2` `C3` | every ticket carries `- **Status:**`, and its first token is inside the `TEMPLATE.md:6` vocabulary. Out-of-vocabulary is REPORTED, NEVER NORMALISED | yes, unless pinned |
| `L2` | index-row-resolves-and-no-orphan-ticket | `C4` `C5` `C6` `C13` `C15` `C16` | every ticket has an index row; every row resolves to a real file; no ticket is orphaned; the index status and the index cell count agree with the file; ticket numbers are unique; the index itself exists | yes, always |
| `L3` | agents-in-lifecycle-field-present | `C7` `C8` | the retained dispatch-pointer `- **Responsible agent:**` and the directive-era `- **Agents (lifecycle):**` list | `C7` forward-only; `C8` post-gate only |
| `L4` | acceptance-criteria-section-present (heading-tolerant) | `C9a` `C9b` `C9c` | a ticket has an acceptance-criteria section under the TOLERANT matcher; tiers 1 and 2 reported raw so the tolerance stays visible | yes, unless pinned |
| `L5` | decision-log-section-present | `C10` | a ticket carries a `## Decision log` section — the gap `D1` cannot see, because `D1` only reports on tables that exist | yes, unless pinned |
| `L6` | priority-present-or-grandfathered-pre-200 | `C11a` `C11b` `C11c` `C14` | every post-200 ticket carries a level; pre-200 tickets are grandfathered and NEVER modified; the index `Priority` cell mirrors the header line | `C11a` `C14` yes; `C11c` never |
| `L7` | audit-section-present-forward-only | `C12` | `## Audit` coverage, reported as a count for pre-gate tickets | post-gate only |

Ids are carried in the output so the tables reconcile: a finding prints `[L4/C9c]` and a
summary row reads `L2  index-row-resolves-and-no-orphan-ticket (C4 C5 C6 C13 C15 C16)`.

**`DELEGATED_CHECKS`: what I did with it.** Emptied, and the stale comment claiming the PM
lane "lands its checks in this same file" is gone. The array is KEPT as an empty seam with a
rule attached: an entry may only be added with a `reason` saying why the assertion cannot
live in this file, plus `owner` and `ac`. A named-but-absent check is how two parsers of one
corpus drift; an empty named list cannot.

#### Does the port reproduce PM's numbers? — yes, on the same corpus

Both implementations were run over the **pinned snapshot** (`/tmp/opencode/docint/snap`,
`HEAD=9ecbd785`, 236 tickets), so the corpus is identical and any difference is the port's.

| Check | PM (Python, 236) | This port (Node, 236) | Verdict |
| ----- | ---------------- | --------------------- | ------- |
| `C2` status present | 236/236 | 236/236 | match |
| `C3` status in vocabulary | 235/236, `TKT-016=superseded` | 235/236, `TKT-016=superseded` | match |
| `C4` index row exists | 236/236 | 236/236 | match |
| `C5` index row resolves | 236/236, 0 broken | 236/236, 0 broken | match |
| `C6` no orphan | 236/236, 0 orphans | 236/236, 0 orphans | match |
| `C7` singular agent field | 234/236, `TKT-070` `TKT-106i` | 234/236, same two | match |
| `C8` lifecycle list | 1/236 | 1/236 | match (see shape note) |
| `C9a/b/c` AC ladder | 228 / 229 / 232 | 228 / 229 / 232 | match, all three tiers |
| `C10` decision log | 225/236, 11 tickets | 225/236, same 11 | match |
| `C11a` post-200 priority | 24/24 | 24/24 | match |
| `C11b` grandfathered | 208/212 | 208/212 | match |
| `C11c` pre-200 with priority | 4/212, `TKT-188a`-`d` | 4/212, same four | match |
| `C12` `## Audit` | 2/236, `TKT-146` `TKT-217` | 2/236, same two | match (see shape note) |
| `C13` index mirrors status | 236/236 | 236/236 | match |
| `C14` index mirrors priority | 24/24 over post-200 | **28/28 over every carrier** | match, denominator differs |
| `C15` index 6 cells | 236/236 | 236/236 | match |
| `C16` unique numbers | 236/236 | 236/236 | match |

Tuple-level diff of the five finding-producing checks (`C3` `C7` `C9c` `C10` `C11c`),
ticket-number level: **0 divergence, 0 findings unique to either side.**

**Every divergence, with its cause.**

1. `C14` denominator — **28 carriers vs PM's 24 post-200.** Cause: my assertion is "the
   index `Priority` cell mirrors the header line", so it is checked on every ticket that
   carries a line, including the four pre-200 tickets that carry one against the rule.
   Both are green (`24/24` inside PM's population, `28/28` inside mine); the superset is
   reported because a check that quietly skips the contradiction it is meant to see is
   worse than a different denominator.
2. `C8` and `C12` reporting SHAPE — **coverage count vs one finding per ticket.** Cause:
   the obligation is forward-only by its own wording, so on a 236-ticket corpus `C8` is
   absent on 235 and `C12` on 234. PM reported those as counts and a rolled-up list; this
   port reports the same measurement as a count in the notes and emits a finding only for a
   POST-gate omission. The measured holder counts are identical (1/236 and 2/236 on the
   snapshot). 235 identical findings would bury the finding that matters, and a gate whose
   report nobody reads is a gate nobody runs.
3. `C11c` classification — **report-only, not pin-only.** Cause: PM's disposition column
   said HISTORICAL-DISCLOSED while PM's `--gate` mechanism only honoured a pin, so a NEW
   pre-200 ticket with a `Priority:` line would have blocked under PM's script. Resolved in
   favour of the disposition, for the reason in the decision log: AC7 forbids the only
   remedy. Measured consequence — the corpus grew by `TKT-174a/b/c` during this merge and
   the class went 4 → 7 without turning the gate red.

**Where the live corpus has moved since PM measured it (not port errors).** `HEAD` moved
`9ecbd785` → `b1dc181d` during this session; another lane committed `TKT-174` plus
`TKT-174a/b/c` at `13:03` and appended to `docs/sessions/2026-10-04.md`. Live run, 239
tickets: `C2` 239/239 · `C3` 238/239 (`TKT-016` unchanged) · `C4`/`C5`/`C6` 239/239, still
**0 broken links and 0 orphans** · `C7` 237/239 (`TKT-070`, `TKT-106i`) · `C8` 4/239
holders (`TKT-217` + the three new `TKT-174x`) · `C9a/b/c` **231 / 232 / 235** · `C10`
228/239 (same 11 tickets) · `C11a` 24/24 · `C11b` 208/215 · `C11c` **7/215**
(`TKT-174a/b/c` + `TKT-188a/b/c/d`) · `C12` 6/239 holders · `C13` 239/239 · `C14` 31/31 ·
`C15` 239/239 · `C16` 239 unique, **0 duplicates**. Every delta is "+N tickets" or the new
`TKT-174x` children; not one is a change in a verdict. The gate also proved itself here: an
intermediate run during the `13:03` write window caught `C4`/`C6` on the three new tickets
before the other lane added their index rows, and went red on its own.

#### AC9 re-proof — the gate still fires after the merge

Adding seven checks is exactly the change that silently breaks a gate, so both routes were
re-run, plus a third in-repo route on this ticket.

**(a) Synthetic violations of an `L` check AND of the pre-existing `S`/`D` checks → exit 1.**
Hermetic fixture (`--root`, outside the repository, so no lane's file is touched). It
carries 19 injected defects across `S1` `S2` `D1` `D2` `L1` `L2` `L3` `L4` `L5` `L6` `L7`,
and four negative controls that must produce nothing.

```console
$ node scripts/gate-doc-integrity.mjs --root /tmp/opencode/217-merge/fixture-red; echo "EXIT=$?"
  check  name                                                            scope                scanned  REGRESSION  HIST-DISCL  PLACEHLD  UNDATED  blocks
  -----  --------------------------------------------------------------  -------------------  -------  ----------  ----------  --------  -------  ------
  S1     session-heading-conformance                                     2 files              5        1           1           1         0        YES
  S2     session-stamp-ordering                                          3 ordered pairs      4        1           0           0         0        YES
  D1     decision-log-table-continuity                                   9 tickets            7        1           0           0         0        YES
  D2     decision-log-row-cell-count                                     escape-aware `\|`    9        1           0           0         0        YES
  L1     ticket-status-present-and-in-vocabulary (C2 C3)                 9 ticket headers     9        2           0           0         0        YES
  L2     index-row-resolves-and-no-orphan-ticket (C4 C5 C6 C13 C15 C16)  8 index rows         17       7           0           0         0        YES
  L3     agents-in-lifecycle-field-present (C7 C8)                       9 ticket headers     9        2           0           0         0        YES
  L4     acceptance-criteria-section-present (C9a C9b C9c)               9 tickets, tolerant  9        1           0           0         0        YES
  L5     decision-log-section-present (C10)                              9 tickets            9        1           1           0         0        YES
  L6     priority-present-or-grandfathered (C11a C11b C11c C14)          7 post-200 / 2 pre-  9        1           0           0         0        YES
  L7     audit-section-present (C12)                                     9 tickets            9        1           0           0         0        YES

REGRESSION findings — BLOCK (exit 1) — 19
  [D1] docs/tickets/TKT-901-d-violations.md:25 — decision-log table split by a blank line …
  [D2] docs/tickets/TKT-901-d-violations.md:26 — malformed row: 5 cells vs 4 in the header (header at :21) …
  [S1] docs/sessions/2026-10-06.md:5 — non-canonical UTC offset `+0800` (missing colon; AGENTS.md requires ±HH:MM)
  [S2] docs/sessions/2026-10-06.md:7 — out-of-order stamp `2026-10-06T09:05:00+08:00` follows `2026-10-06T09:07:00+08:00` (line 5) …
  [L1/C2] docs/tickets/TKT-900-l-violations.md:3 — no `- **Status:**` header field — every ticket carries one
  [L1/C3] docs/tickets/TKT-016-superseded-vocab.md:4 — status `superseded` is outside the vocabulary declared at TEMPLATE.md:6 …
  [L2/C4] docs/tickets/TKT-906-orphan.md:1 — ticket file has no row in docs/tickets/README.md …
  [L2/C5] docs/tickets/README.md:14 — index row `TKT-905` points at `TKT-905-does-not-exist.md`, which does not exist …
  [L2/C6] docs/tickets/TKT-904-second-child.md:1 — ticket file is orphaned …
  [L2/C6] docs/tickets/TKT-906-orphan.md:1 — ticket file is orphaned …
  [L2/C13] docs/tickets/README.md:12 — index status `open` does not mirror the ticket header `done`
  [L2/C16] docs/tickets/TKT-904-first-child.md:1 — ticket number `TKT-904` is used by 2 files …
  [L2/C16] docs/tickets/TKT-904-second-child.md:1 — ticket number `TKT-904` is used by 2 files …
  [L3/C7] docs/tickets/TKT-900-l-violations.md:3 — no `- **Responsible agent:**` field …
  [L3/C8] docs/tickets/TKT-900-l-violations.md:3 — no `- **Agents (lifecycle):**` list on a ticket created inside the gated window …
  [L4/C9c] docs/tickets/TKT-900-l-violations.md:3 — no acceptance-criteria section under the TOLERANT matcher …
  [L5/C10] docs/tickets/TKT-900-l-violations.md:3 — no `## Decision log` section …
  [L6/C11a] docs/tickets/TKT-900-l-violations.md:3 — no `- **Priority:**` field on a ticket numbered TKT-900 …
  [L7/C12] docs/tickets/TKT-900-l-violations.md:3 — no `## Audit` section on a ticket created inside the gated window …

HISTORICAL-DISCLOSED findings — reported, never rewritten — 2
  [L5/C10] docs/tickets/TKT-023-pinned-gap.md:3 — no `## Decision log` section …   <- PINNED, pre-gate
  [S1] docs/sessions/2026-10-06.md:9 — pre-rule `(est.)` disclosed stamp — immutable, never corrected

PLACEHOLDER — not a violation — 1
  [S1] docs/sessions/TEMPLATE.md:3 — template placeholder line, not a violation: YYYY-MM-DDTHH:MM:SS±HH:MM — <session topic>

TOTALS  REGRESSION=19  HISTORICAL-DISCLOSED=2  PLACEHOLDER=1  UNDATED=0
VERDICT: FAIL — 19 REGRESSION-class finding(s).
EXIT=1
```

Four things that fixture proves which a totals match cannot:

- **Escape-awareness survived.** The decision-log table carries a row with a correctly
  escaped `\|` (naive count 5, escape-aware 4) and a row with a raw literal pipe (5 vs a
  4-cell header). `D2` reports **only** `:26`. A naive counter would have flagged the
  control row too.
- **Classification is not blanket.** The `+0800` heading is REGRESSION while the `(est.)`
  heading beside it is HISTORICAL-DISCLOSED and the template line is PLACEHOLDER.
- **The pin's `Created` guard works, on the same violation.** `TKT-016 = superseded` is a
  pinned key. In this fixture the ticket is dated `2026-10-06`, inside the gated window, so
  the pin does **not** apply and the finding **blocks**. In route (b) the identical
  violation on a `2026-09-11` ticket is HISTORICAL-DISCLOSED. Same key, same check, one
  date apart — the only difference is the guard.
- **The duplicate-number case neither crashes nor double-counts.** Two files share
  `TKT-904` with one index row: `C16` fires once per colliding file (which is the
  actionable half), and the mirror assertions for that number are SKIPPED rather than
  reporting a phantom mismatch. The second file is separately and correctly an orphan.

**(b) Clean corpus → exit 0.** Same shape, every defect fixed.

```console
$ node scripts/gate-doc-integrity.mjs --root /tmp/opencode/217-merge/fixture-clean; echo "EXIT=$?"
REGRESSION findings — BLOCK (exit 1) — 0
  (none)
HISTORICAL-DISCLOSED findings — reported, never rewritten — 3
  [L1/C3] docs/tickets/TKT-016-superseded-vocab.md:4 — status `superseded` is outside the vocabulary … (pin + pre-gate)
  [L5/C10] docs/tickets/TKT-023-pinned-gap.md:3 — no `## Decision log` section … (pin + pre-gate)
  [S1] docs/sessions/2026-10-06.md:7 — pre-rule `(est.)` disclosed stamp — immutable, never corrected
PLACEHOLDER — not a violation — 1
  [S1] docs/sessions/TEMPLATE.md:3 — template placeholder line, not a violation …
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=3  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
EXIT=0
```

**(c) In-repo, against the live corpus, on this ticket — detected, then byte-reverted.**
Two defects were injected into this file inside its own decision-log table: a post-gate row
after a blank line (the `D1` split class) and a row with a raw literal pipe (the `D2`
class); plus the `**Status:**` label broken, so `L1/C2` fires on a real ticket in a real
index. `TKT-217` is the only ticket file this lane owns, so the probe is attributable.

```console
$ node scripts/gate-doc-integrity.mjs; echo "EXIT=$?"
REGRESSION findings — BLOCK (exit 1) — 3
  [D1] docs/tickets/TKT-217-doc-integrity-qa-gate.md:260 — decision-log table split by a blank line …
  [D2] docs/tickets/TKT-217-doc-integrity-qa-gate.md:260 — malformed row: 5 cells vs 4 in the header (header at :234) …
  [L1/C2] docs/tickets/TKT-217-doc-integrity-qa-gate.md:3 — no `- **Status:**` header field — every ticket carries one
TOTALS  REGRESSION=3  HISTORICAL-DISCLOSED=235  PLACEHOLDER=1  UNDATED=0
VERDICT: FAIL — 3 REGRESSION-class finding(s).
EXIT=1

$ cp /tmp/opencode/217-merge/tkt217.BACKUP.md docs/tickets/TKT-217-doc-integrity-qa-gate.md
$ sha256sum docs/tickets/TKT-217-doc-integrity-qa-gate.md      # BEFORE the probe
26c025604ceaea0a59932b592c0946ddb1db1b0e74e1d1f5c2a12ef111872eca
$ sha256sum docs/tickets/TKT-217-doc-integrity-qa-gate.md      # AFTER the revert
26c025604ceaea0a59932b592c0946ddb1db1b0e74e1d1f5c2a12ef111872eca
$ cmp -s /tmp/opencode/217-merge/tkt217.BACKUP.md docs/tickets/TKT-217-doc-integrity-qa-gate.md && echo BYTE-IDENTICAL
BYTE-IDENTICAL
$ wc -c < docs/tickets/TKT-217-doc-integrity-qa-gate.md       # 98142 == the pre-probe value
$ node scripts/gate-doc-integrity.mjs --quiet | tail -2
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=235  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
```

The ticket is untracked, so `git status` shows `??` before and after and cannot evidence
content; the sha256 and byte-count identity above is the operative proof for this file.

**Read-only preserved across every route.** `git status --porcelain docs/` is byte-identical
(`c9ee9afa70cd5d202fdb6060b7dd9c4e`, 67 lines) and a content manifest over every
`docs/sessions/*.md` + `docs/tickets/*.md` file is byte-identical
(`2789a80c2958e44ae980e71f8ddb70124e9784184bbef6a1f3bb2e0a624d9db4`), before and after all
three routes including the in-repo probe. **The content manifest is the load-bearing proof
here, not the porcelain:** `HEAD` moved `9ecbd785` → `b1dc181d` and another lane committed
four new tickets during this session, so a porcelain-only proof would have been reporting
"nothing changed" about a corpus that grew by four files. Porcelain stayed constant because
those files went from nonexistent to committed-and-clean, not because nothing moved.
That manifest value necessarily moved AFTER those three routes — this lane then wrote this
ticket (the deliverable), and another lane committed `docs/sessions/2026-10-04.md` at
`HEAD=daabe369` — so quoting a second absolute hash here would only be stale the moment this
line was written. The claim that matters is EQUALITY, and it was re-measured after both
writes: the manifest is byte-identical across three further invocations (live `--quiet` exit
0, a full live run, and the red fixture at exit 1). The gate itself writes nothing under `docs/`.

```console
$ node scripts/gate-doc-integrity.mjs --report docs/x.txt --quiet;          echo "EXIT=$?"
error: refusing to write inside docs/ — this gate is read-only and its report is the only thing it may ever produce
EXIT=2
$ node scripts/gate-doc-integrity.mjs --report docs/sessions/x.md --quiet;  echo "EXIT=$?"
error: refusing to write inside docs/ — this gate is read-only and its report is the only thing it may ever produce
EXIT=2
$ node scripts/gate-doc-integrity.mjs --report "$PWD/docs/../docs/y.md" --quiet; echo "EXIT=$?"
error: refusing to write inside docs/ — this gate is read-only and its report is the only thing it may ever produce
EXIT=2
$ ls docs/x.txt docs/sessions/x.md docs/y.md
ls: cannot access 'docs/x.txt': No such file or directory      (and likewise for the other two)
$ node scripts/gate-doc-integrity.mjs --report /tmp/opencode/217-merge/report.md --quiet | tail -1
report written: /tmp/opencode/217-merge/report.md     # the only write path, and it works
```

`--root` hermetic mode, `--help`, and the usage-error exits are unchanged
(`--bogus` → 2, `--root <dir-without-docs/sessions>` → 2).

**Determinism, and no existing check weakened.** Two consecutive runs are byte-identical.
And against the prior lane's own captured run of the **pre-merge** script on the same pinned
snapshot, every one of the 211 `S1/S2/S3/D1/D2/D3` findings — check, class, file, line and
message — is unchanged, with every `S`/`D` summary row matching:

```console
$ grep -E '^  \[(S1|S2|S3|D1|D2|D3)\]' /tmp/opencode/docint/ac8-run1.txt | sort > sd-before.txt
$ node scripts/gate-doc-integrity.mjs --root /tmp/opencode/docint/snap | grep -E '^  \[(S1|S2|S3|D1|D2|D3)\]' | sort > sd-after.txt
$ wc -l < sd-before.txt; wc -l < sd-after.txt
211
211
$ diff sd-before.txt sd-after.txt && echo IDENTICAL
IDENTICAL
$ node scripts/gate-doc-integrity.mjs --quiet > det1.txt; node scripts/gate-doc-integrity.mjs > det2.txt
$ diff det1.txt det2.txt && echo IDENTICAL
IDENTICAL
```

The pinned snapshot also reproduces this ticket's own quoted AC8 run to the digit — `S1` 665
scanned / 489 canonical / 175 HISTORICAL-DISCLOSED / 1 PLACEHOLDER, `S2` 625 ordered pairs,
`S3` 6, `D1` 225 sections / 219 tables / 12 findings, `D2` 2308 rows / 11 findings, `D3` 6 —
and the merged total is `232` rather than `210` because `L1`-`L7` contribute exactly the 22
lifecycle findings (`1 + 2 + 4 + 11 + 4`).

#### Honest statement about what adoption bought

**Today's gate is green by construction, and that is the correct outcome for adoption — but
it means the gate's entire value from here is catching NEW drift.** Every lifecycle defect
present when this gate was adopted is in `LIFECYCLE_BASELINE`, so it reports as
HISTORICAL-DISCLOSED and never blocks: `TKT-016`'s `superseded` status, the four missing
acceptance-criteria sections, the eleven missing decision logs, the two missing
`Responsible agent` fields, and the seven pre-200 tickets carrying a level. The gate prints
this in a note on every run rather than leaving it to be inferred. What it is actually
watching for, and what fired during this very session, is: a ticket filed without its index
row, an index row that points at nothing, a new ticket missing a field the template
mandates, and a defect added to an old ticket after adoption.

Two limits recorded rather than hidden: the pin is keyed by ticket NUMBER, so two files
colliding on one number share one pin entry (replayed on the historical `TKT-106b` corpus,
where one `L5/C10:TKT-106b` pin suppresses both files); and a pin is only as good as its
amendments, so editing `LIFECYCLE_BASELINE` requires a dated decision-log row — the same
rule that governs `GATE_ADOPTED_FROM`.

#### Historical duplicate-`TKT-106b` corpus, replayed

PM reported a duplicate ticket number at `HEAD` (both `TKT-106b-availability-search-engine.md`
and `TKT-106b-server-semantic-retrieval.md`, one index row, hence 12 missing decision logs at
`HEAD` vs 11 in the worktree). Reconstructed from git and run, without touching the working
tree or fixing anything:

```console
$ git show 9ecbd785:docs/tickets/TKT-106b-availability-search-engine.md > <copy>/docs/tickets/
$ node scripts/gate-doc-integrity.mjs --root <copy> | grep -E '\[L2/C16\]|\[L2/C6\] docs/tickets/TKT-106b'
  note: L2 GREEN BASELINES …: broken index links 0 · orphaned ticket files 1 · duplicate ticket numbers 1 · index rows with 236/236 at exactly 6 escape-aware cells.
  [L2/C16] …TKT-106b-availability-search-engine.md:1 — ticket number `TKT-106b` is used by 2 files (…) — one index row cannot resolve two files, and the index-mirror assertions are skipped for this number rather than reported twice
  [L2/C16] …TKT-106b-server-semantic-retrieval.md:1 — ticket number `TKT-106b` is used by 2 files (…) …
  [L2/C6]  …TKT-106b-availability-search-engine.md:1 — ticket file is orphaned …
TOTALS  REGRESSION=3  HISTORICAL-DISCLOSED=233  PLACEHOLDER=1  UNDATED=0
VERDICT: FAIL — 3 REGRESSION-class finding(s).
```

No crash, no double-counted mirror, and both files' decision-log gaps suppressed by the one
pinned key. **Nothing was deleted or "fixed" to make this pass** — the deletion that
resolves the live duplicate belongs to the lane that made it, and this gate neither made it
nor depends on it.

#### AC10 — scope discipline for this lane

This lane changed exactly two files: `scripts/gate-doc-integrity.mjs` (the merge) and this
ticket. `AGENTS.md`, `docs/house-rules.md`, `docs/tickets/TEMPLATE.md`,
`docs/tickets/README.md`, `docs/sessions/*` and every other `TKT-*.md` are untouched — the
pre-existing 67-line `git status --porcelain docs/` is unchanged throughout, and the
content manifest proves it byte-for-byte. Nothing is committed: the tree carries another
lane's work. No pre-200 ticket was modified, so AC7 holds — the 208 grandfathered tickets
are reported as a count and never touched.


## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

<!-- AUDIT RULE:
  - QA result MUST be logged here, not only in `## Verification`.
    Each gate row names the owner agent, the exact command, the exit
    code / output summary, and the date.
  - Every landing commit for this ticket MUST be listed here with its
    full SHA (`git log --format='%H %s'`) and one-line scope note.
    No SHA, no traceability; no traceability, no close.
  - The team-lead close verdict is a dated row citing the QA rows +
    the commit SHAs it closes on. Status flips to `done` only in the
    same commit that files this verdict.
-->

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| 2026-10-04 | `devops-qa` | **Doc-integrity gate (FINAL gate, per AC2/AC5/AC3): read-only check `node scripts/gate-doc-integrity.mjs`** | exit 0 on the pinned snapshot (`HEAD=9ecbd785`, 12:38:50+08:00, fingerprint `cff6441…`); REGRESSION 0; HISTORICAL-DISCLOSED 210 reported and never rewritten; PLACEHOLDER 1 (`docs/sessions/TEMPLATE.md:5`); UNDATED 0. AC9 fire-proof: 2 REGRESSION detected in-repo at `TKT-217:249` and `:251` then byte-reverted (sha256 identical), and 8 REGRESSION on a hermetic `--root` fixture. Cross-validated against an independent second implementation: 211 findings, 0 divergence. |
| 2026-10-04 | `devops-qa` | **Doc-integrity gate, SECOND run after the L1-L7 merge (same command, one gate): `node scripts/gate-doc-integrity.mjs`** | exit 0 on the live 239-ticket corpus (`HEAD=b1dc181d`); REGRESSION 0; HISTORICAL-DISCLOSED 235 (210 log-history + 22 lifecycle + 3 new pre-200 `Priority:` disclosures as `TKT-174a/b/c` landed); PLACEHOLDER 1; UNDATED 0. Merge evidence: `L1`-`L7` implemented in the same file, `DELEGATED_CHECKS` empty; PM's Python numbers reproduced on the pinned snapshot with 0 tuple divergence (2 shape/denominator divergences recorded); 211/211 pre-existing `S`/`D` findings byte-identical before and after the merge. AC9 re-proof: 19 REGRESSION on a hermetic fixture (an `L` check and `S1`/`S2`/`D1`/`D2` together) exit 1, 0 on a clean fixture exit 0, and 3 REGRESSION injected in-repo here then byte-reverted (sha256 identical). Read-only: `docs/` porcelain and a per-file content manifest both unchanged; `--report` into `docs/` still refused with exit 2. |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc-integrity cited, Status → done> |

## Risks / open questions

- **`AGENTS.md:136` vs `house-rules.md:36` conflict on format corrections** is
  unresolved and is the gate's largest design risk. `AGENTS.md` says never edit an
  existing section; `house-rules.md` says the owner may correct *format* in place
  with an appended action-log entry. The `+0800` heading form sits exactly on this
  fault line. **Needs a user ruling** (decision row 6); until then the gate reports
  and never writes.
- **The `P4` band conflict** needs `product`/user ratification against
  `README.md:17`; the matching bands read P6/P7 (decision row 5). Priority never
  overrides the ACs, so nothing is blocked either way.
- **`superseded` (TKT-016) is outside the declared status vocabulary.** Extending
  the vocabulary vs mapping TKT-016 to `closed` is a user/`product` call; this
  ticket reports it and changes nothing (decision row 8, out-of-scope status rule).
- **Risk: the gate becomes a permanently-red gate.** 176 non-canonical session
  headings exist today. If REGRESSION classification is too broad, every run is red
  and the gate gets ignored — the failure mode the read-only + HISTORICAL-DISCLOSED
  split exists to prevent. AC8's pass bar therefore pins the 67 `(est.)` headings
  and 11 decision-log tables into HISTORICAL-DISCLOSED.
- **Risk: a future "helpful" `--fix` flag.** If a later ticket adds one, it
  re-opens the mutation hazard. Any such proposal must be a separate ticket with
  its own user approval, never a flag added here.
- **Open question for the gate lane:** does the check ship as a script under
  `apps/`/`scripts/`, an nx target, or an ad-hoc probe? `docs/tickets/` is
  prettier-ignored (`.prettierignore:22`), so lint-staged's `prettier --write` is a
  no-op there — the gate must never rely on a formatter over ticket files, and a
  reflowed decision-log table is a broken table.
- **Ownership split is a proposal** (decision row 1). `devops-qa` and
  `project-manager` may challenge it with a dated superseding row before
  implementation; the split does not block starting the governance lane, which is
  lane-neutral.
- **OPEN HANDOFF — the `<doc-integrity command>` placeholder is the one unfinished
  seam in the ticket-lifecycle lane's work.** `TEMPLATE.md`'s new `## Audit` row and
  this ticket's own row both carry a placeholder, not a command, because the gate
  script belongs to the `devops-qa` lane and does not exist yet. **Owner:
  `devops-qa`. Unblock path:** return the chosen command string; both placeholders
  are then a two-line substitution and AC2's row is final. **Trigger to escalate:**
  if the gate lane has not fixed the command by the time AC5/AC8 are being closed,
  the `## Audit` section of every ticket created in the interim ships an unrunnable
  gate row. Not blocking this lane — inventing a command here would make the
  template the authority on another lane's artefact (decision row 11).
- **The corpus is 236 files but only 204 are tracked at `HEAD`.** 31 `TKT-*.md`
  files are untracked and one (`TKT-106b-availability-search-engine.md`) is deleted
  in the working tree. A gate that runs `git`-tracked state and a gate that runs
  working-tree state will report different corpora, and the "235 tickets" figure in
  this ticket's Background is a working-tree figure. **Owner: gate lane.** Decide
  which one the gate reads and say so in the spec; the safe default is working-tree
  with the tracked/untracked delta reported, because that is what a reader sees.
- **New finding: 4 pre-200 tickets carry a `Priority:` line** (`TKT-188a`–`TKT-188d`)
  that `TEMPLATE.md`'s PRIORITY block says they MUST NOT have (C11c). Reported as
  HISTORICAL-DISCLOSED; fixing it would re-level historical records and AC7 forbids
  it. Flagged here so the record is not silently lost, and because it is a genuine
  contradiction between the rule and the corpus that only a user ruling can settle.

- **The two lanes have not merged yet, so two gate implementations can still
  coexist.** This lane shipped `scripts/gate-doc-integrity.mjs` with the
  `DELEGATED_CHECKS` seam; the PM lane's row 18 describes `C1`-`C16` but no second
  script is in `scripts/` as of 12:40 local. If PM lands its own entry point there
  will be two commands, two exit codes and two baselines. **Merge proposal and the
  non-overlapping fallback split are in Verification §6.** Owner: both lanes.
- **The two lanes use different baseline mechanisms and this is a known, recorded
  divergence.** PM pins finding fingerprints (row 18); this lane freezes by date
  (`GATE_ADOPTED_FROM`). A date freeze classifies by the stamp the author typed, so
  a deliberately backdated heading is under-classified; a fingerprint does not care
  when it was written. Accepted for the log-history checks only because those
  checks are not yet in PM's script, so a pin has nothing to pin. Fingerprint-pinning
  them needs a second checked-in artefact this lane's file scope forbids. See the
  reconciliation decision row.
- **The gate's counts drift while other lanes are writing.** `docs/sessions/2026-10-04.md`
  gained a section at `12:35:24` during this lane's run and `HEAD` moved twice, so
  two runs a few minutes apart differ by 1-2 findings. AC8 evidence is therefore
  pinned to a fingerprinted snapshot and re-runnable to the byte. A CI job running
  this gate concurrently with doc-writing lanes should pin a commit, not the working
  tree.
- **`scripts/gate-doc-integrity.mjs` will be reformatted by the pre-commit hook.**
  `.lintstagedrc.mjs` runs `eslint --fix` then `prettier --write` on staged `*.mjs`,
  and no lint/format run was authorised for this lane (house-rules.md hard rule 5).
  Harmless for a script, but it means the first commit will show a formatting-only
  diff, and `prettier` must not be allowed to reach `docs/` — the prettier-ignore
  entries for `docs/tickets/` and `docs/sessions/` are what make that safe.
- **`docs/house-rules.md` is prettier-covered and its Forbidden-Rules table is not
  prettier-canonical today**, so a commit touching that file reflows the table and
  moves the lines its `:76` citations depend on. Pre-existing, not introduced here,
  and deliberately not "fixed" by this lane because a reflow is a rewrite of a
  canonical record.

- **SUPERSEDES "The two lanes have not merged yet" and "The two lanes use different
  baseline mechanisms" above: the merge is DONE and the divergence is closed.** `L1`-`L7`
  are implemented in `scripts/gate-doc-integrity.mjs`; `DELEGATED_CHECKS` is empty; there is
  one command, one exit code and one report. The baseline-mechanism divergence is resolved
  in favour of the fingerprint pin for the lifecycle family, with the log-history family
  still on the date freeze — the two now differ **by design and by recorded row**, not by
  accident, and the pin's `Created` guard is what keeps the stronger mechanism from
  becoming a loophole. Owner: closed by `devops-qa`, 2026-10-04.

- **The pin is only as trustworthy as its amendments.** `LIFECYCLE_BASELINE` is 16 entries
  in a source file, so anyone can quiet the gate by adding a key to it. That is the same
  hazard as retuning `GATE_ADOPTED_FROM` and is governed by the same rule: an amendment
  requires a dated decision-log row naming what it pins and why. The gate reports its pin
  size and its unobserved (HEALED) entries on every run, so a pin that has quietly stopped
  matching the corpus is visible in the output rather than silent. Owner: `devops-qa`.

- **The pin's granularity is the ticket NUMBER, so colliding files share one entry.** Two
  files claiming `TKT-106b` are both suppressed by `L5/C10:TKT-106b`, and healing one of
  them would not be visible as a HEALED entry. Measured on the reconstructed historical
  corpus, not assumed. Keying on `TKT-number + file name` would close this and is the
  obvious next refinement; not done here because it would make the pin unreadable and the
  duplicate-number case is already reported loudly by `L2/C16`. Owner: `devops-qa`.

- **Read-only must be proven by CONTENT, not by `git status`.** During this session `HEAD`
  moved `9ecbd785` → `b1dc181d` and another lane committed four new tickets while the gate
  ran, with `git status --porcelain docs/` byte-identical before and after. Porcelain
  records tracked-ness, not bytes, so it cannot see a committed change. Any future AC9 proof
  on a live tree should take a per-file content manifest across the run, as this one does.

- **The `<doc-integrity command>` placeholder handoff is now UNBLOCKED IN VALUE, still open
  in file.** The command is `node scripts/gate-doc-integrity.mjs` and has been since the
  first lane run. `TEMPLATE.md`'s `## Audit` row still carries the literal placeholder
  because that file is outside this lane's edit scope. **Owner: the lane holding
  `TEMPLATE.md`.** Unblock path: a two-line substitution in `TEMPLATE.md` and in this
  ticket's own first Audit row.

## Supervisor close-out (2026-10-04)

### What was verified by re-execution, not by relay

I ran `node scripts/gate-doc-integrity.mjs` myself at each stage rather than accepting either lane's summary:

| Stage | TOTALS | Verdict | `docs/` porcelain |
| --- | --- | --- | --- |
| After lane B (S/D only) | `REGRESSION=0 HIST=210 PLACEHOLDER=1` | PASS, exit 0 | `c9ee9afa…` before **and** after |
| After the L1–L7 merge (13 checks) | `REGRESSION=0 HIST=235 PLACEHOLDER=1` | PASS, exit 0 | `c9ee9afa…` unchanged |
| After the AC3/AC4 governance edits | `REGRESSION=0 HIST=235 PLACEHOLDER=1` | PASS, exit 0 | unchanged |

Read-only is confirmed by fingerprint, not asserted: the same `md5` of `git status --porcelain docs/` before and after every run, plus the lane's per-file content manifest (which matters because `HEAD` moved twice and other lanes added tickets mid-run — porcelain alone would have reported "unchanged" about a corpus that grew). The `--report docs/…` refusal was re-checked and holds with no file created.

### AC3 (Supervisor-owned) — the pipeline amendment landed as specified

`AGENTS.md` `### QA gate workflow` now reads, in order: **1** Dev → **2** Testing agent → **3** QA (`go vet`) → **4** **devops-qa runs the documentation-integrity gate — the final gate, and read-only** → **5** Done only if every gate passed. Two supporting bullets were added: the three-class classification with the explicit prohibition on using the gate to normalise history, and a note that **pipeline order is load-bearing** (the gate runs last so it audits tickets, decisions, and log sections the earlier steps produced).

I also corrected `docs/house-rules.md`'s "Lane split" subsection, which the merge had made **factually false** — it still said `L1`–`L7` were "named in the script's `DELEGATED_CHECKS` constant but not implemented there" and that "the PM lane lands its checks in that same file". That is a governance document asserting an implementation state that no longer exists, and it is exactly the kind of stale-claim drift this ticket exists to catch. It now states all thirteen checks live in one file, records why the delegation seam existed, and requires `reason` + `owner` + `ac` for any future entry. The 21 pinned line-number citations into that file were re-verified byte-identical after the edit.

### Two items I deliberately did NOT resolve — both need the user

**1. `AGENTS.md:136` and `docs/house-rules.md:36` contradict each other, and the gate prints the contradiction on every run.** `AGENTS.md`: "Never edit, reorder, or reword an existing section … go in a NEW appended section, **never in a rewrite**." `house-rules.md:36`: "immutable and append-only **_iff the format is preserved_** … Where the format is violated — a wrong or out-of-order timestamp, a duplicate stamp, a malformed section — **append-only does not bind: the owner corrects it immediately**, reordering or correcting the affected entries in place while preserving their content byte-for-byte, and appends the action to the log."

These are both canonical. They give opposite instructions for the same input. **103 of the 175 non-canonical headings are the `+0800` offset form**, so the majority case sits exactly on that fault line — this is not a hypothetical edge. The gate takes no side: it reports, classifies them HISTORICAL-DISCLOSED, and never writes. **I am not ruling on this.** Choosing a side silently would either license in-place edits that `AGENTS.md` forbids, or make ~103 headings permanently un-fixable. That is a governance decision for the user.

**2. The grandfathering rule and the corpus now contradict each other, and the contradiction is growing.** `AGENTS.md` states tickets numbered below 200 predate the priority directive and are grandfathered. Yet **7 pre-200 tickets now carry a `Priority:` line** — `TKT-188a/b/c/d` plus `TKT-174a/b/c`, the latter appearing mid-session when another lane landed them. The count went 4 → 7 during this ticket's execution. The gate reports these as HISTORICAL-DISCLOSED and **never blocks**, because AC7 forbids the only remedy (editing the tickets) and Decision-log row 4 protects them. So a rule that is actively being violated in practice is being enforced nowhere. Either the rule needs narrowing to "as at adoption", or pre-200 tickets that later gain a level need their level recorded as a deliberate exception. PM or the user should settle which — until then this number only grows.

### Honest characterisation of what was built

The gate is **green by construction today**: `GATE_ADOPTED_FROM = 2026-10-05` plus a 16-key `LIFECYCLE_BASELINE` pins every pre-existing defect, so adoption was possible on a dirty corpus and the 235 historical findings report without blocking. That is the correct trade for adoption, and the gate says so on every run — but it means the value of all thirteen checks from here is catching **new** drift, not re-reporting what is already disclosed. Read the totals line, not just `VERDICT: PASS`.

**Not done, and named rather than buried:** no committed test would catch a future weakening of the gate script itself (the firing-proofs live in this ticket, not in CI); `prettier --check`/`eslint` were not run on the new script (house-rules hard rule 5 bars invoking linters without direct instruction), so lint-staged will reformat it on first commit; and there is still **no CI anywhere in the repo**, so this gate — like `nx run signal:lint` — is only as enforced as a human remembering to run it. From TKT-214: the `nx:noop`/CI chain remains the load-bearing gap.
