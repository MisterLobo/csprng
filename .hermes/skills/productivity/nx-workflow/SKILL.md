---
name: nx-workflow
description: 'Nx monorepo delegation, QA gates, and ticketing workflow.'
version: 1.0.0
author: Hermes Agent
license: MIT
platforms: [linux]
metadata:
  hermes:
    tags: [nx, workflow, delegation, monorepo, ticketing]
---

# Nx Monorepo Development Workflow

## Overview

This repo (`csprng`) uses Nx with a ticket-first delegation model. The Supervisor must NOT do development work directly — delegate to specialist agents per the domain ownership table.

**Core principle:** The Supervisor delegates. Specialists execute. QA gates must pass before commits.

## The Iron Rules

```text
NO DIRECT CODE CHANGES BY THE Supervisor
NO COMMITS WITHOUT QA GREEN
NO TICKET WORK WITHOUT A TICKET
```

## First action

Non-trivial tickets map to the `backend-dev` / `backend-testing` / `backend-qa` / `backend-lead` / `devops-qa` roster. The FIRST thing you do when one lands is: (1) read the ticket in `docs/tickets/`, (2) check the AGENTS.md agents roster for the right specialist, (3) dispatch it to that specialist. Do not read files, change code, or publish anything first — investigation is also delegated, not Supervisor-direct.

## Standing user preferences

- **English only.** All reasoning and all chat responses are in English — no Chinese text, in any turn.
- **Delegate, never implement.** The Supervisor owns dispatch and the QA gate; it never writes the delegated code, runs the delegated tests, or closes the ticket.
- **Ticket status flow** is always `draft → open → in-progress → qa → done/closed`; the team lead closes after QA, the Supervisor records but never sets `done`.

## Workflow Steps

### 0. FIRST — the pre-flight gate fires before ANY dispatch

Before accepting a ticket for implementation, the promotion review-loop (`references/ticket-promotion-review.md`) is the FIRST gate, and it runs before ANY dispatch — including an implementation lane. Concretely, before dispatching anyone to write a single line or run a single compile:

1. Read `docs/tickets/<ticket>.md` in full (in a delegated lane, not by the Supervisor).
2. Dispatch TWO read-only review lanes: technical + lifecycle. Both are explicitly read-only; no lane may edit a file.
3. Execute EVERY AC pass bar as written, and judge each bar against what it claims — not against what it happens to return.
4. Record the verdict (ACCEPT or HOLD) in the ticket's decision log and the session log, with numbered findings and the exact command output behind each.

5. **Re-pin AC9 when the full-package test bar is infra-dependent on another ticket's own seams** (e.g., the audit emitter/sink in TKT-051f). Re-run the bar against the TKT's own acceptance-test subset (its own Go test files, excluding the other ticket's test files) and record the re-pin reasoning in the Decision log. The AC9 pass bar must reflect the TKT's own code path, not a sibling ticket's seam.

No dev lane is dispatched against a draft ticket that has not cleared this loop. Pre-flight gates (scope-clarity, uniqueness, session-stamp-order) must also pass before starting work.

**Implementation already landed under a draft ticket.** When a ticket is still `draft` but implementation commits already exist under its `Refs:` footer (e.g. the slice was built before promotion was run), the loop does NOT treat those commits as "deliverable absent" — it verifies them against the ACs and grades them. A bar that is red because the code is wrong is a real blocker, not a "deliverable absent" one, and the fix pass must land against the existing implementation rather than over greenfield. Record each landed commit SHA in the Audit section during the fix pass so the next loop has a baseline.

**Verification gates are delegated too.** Before you call a check green or red yourself, delegate the run. Running `go build`, `go vet`, `go test`, or any AC-pass bar yourself is a verification result that belongs to a testing/QA lane — the Supervisor does not self-audit gating state. If the Supervisor can state a build's failure by reading the ledger it does not belong to, that statement is process knowledge, not a verified gate.

**No direct write by the Supervisor.** The very first action on any non-trivial task is to determine delegation and create/point at a ticket — before any investigation file read, code edit, or build run.

### 1. Ticket-First Check

Before any work:

- Check `docs/tickets/` for existing ticket
- If new feature/long-running/bug fix → create from `docs/tickets/TEMPLATE.md`
- Filename: `TKT-NNN-<short-slug>.md`
- Update `docs/tickets/README.md` index

### 2. Delegate to Specialist

Map domain → agent:

| Domain                                        | Agent               |
| --------------------------------------------- | ------------------- |
| Backend runtimes (gateway/core/signal/ai/ops) | `backend-dev`       |
| Frontend (web, web-e2e, Next.js, React)       | `frontend-dev`      |
| Database schema/migrations                    | `database-modeling` |
| DevOps/CI/deploy                              | `devops-deploy`     |
| Architecture decisions                        | `architect`         |
| Security reviews                              | `security`          |
| Research/evaluation                           | `research-analyst`  |

Use `delegate_task` with:

- `goal`: specific, self-contained
- `context`: everything the child needs (paths, constraints, output language)
- `output_schema`: if structured output needed

### 3. QA Gate Workflow (every code-change ticket)

1. **Dev** writes code changes (delegated)
2. **Testing** runs test suite with coverage (delegated)
   - Minimum 60% for `internal/` packages
3. **QA** runs static analysis (delegated)
   - `go vet`, `prettier --check`, `eslint`
4. **The QA-stage code review is performed by the team lead** (user directive 2026-10-26) — never the implementer, never the dev agent
   - Seven criteria: **A Quality**, **B Pragmatic**, **C Secure**, **D Production-grade**, **E Testability**, **F Goal & Scope conformance**, **G Hygiene & currency**
   - **`A` is the hard floor** — `A` and `A+` pass, `A−` and below FAIL (REQUESTED-CHANGES/REJECTED) and the ticket does not close
   - **Preconditions:** nothing uncommitted in the ticket's paths; every file in scope committed under this ticket's own `Refs:` footer; the toolchain clean for the touched paths
   - Verdict → a `## Audit` row with a `-lead` owner and a `grade A`/`grade A+` token; without it `gate-doc-integrity.mjs` check `L8` reports a REGRESSION and blocks
5. **Done** only if tests pass AND static analysis clean AND the code review graded `A`/`A+` AND the doc-integrity gate exits `0`

### Ticket Status Flow

```
draft → open → in-progress → qa → done/closed
```

- **draft**: not started
- **open**: planned/scheduled, no impl yet
- **in-progress**: implementation shipped but not all ACs checked (e.g. waiting on follow-up slice)
- **qa**: all ACs checked, waiting for QA approval per the source-change gate
- **done**: QA passed (team lead closes)
- **closed**: canceled, superseded, or merged (always record why)

**Gates:**

- Do NOT mark `done` without all ACs checked and QA review passed.
- Do NOT mark `done` — team lead owns closing tickets after verifying ACs met, all commits made, and including commit SHAs for reference.
- Supervisor does NOT change ticket status directly. Team lead reports/closes tickets.

### 4. Commit Ownership

- Agent that made the change owns the commit
- One logical change per commit
- Message: `<type>(<scope>): <subject>`
- Body: `Refs: TKT-NNN`
- Never commit another agent's scope
- Commit only after QA gates pass

### 5. Session Recording

At session end, write to `docs/sessions/YYYY-MM-DD.md`:

- All sessions same day → APPEND to same file
- Format: `## YYYY-MM-DDTHH:MM:SS±HH:MM — <topic>`
- Include: tickets touched, decisions + reasoning, verification evidence, open follow-ups

**Timestamp rule:** The stamp MUST be the exact file write time — use `stat -c '%y' docs/sessions/YYYY-MM-DD.md` AFTER writing to get the precise timestamp. Do NOT estimate or use the session start time. The stamp reflects when the record was committed to disk, not when work began.

**Filename rule:** Uniform naming — always `YYYY-MM-DD.md`, never suffixed variants like `YYYY-MM-DD-web.md` or `YYYY-MM-DD-<topic>.md`. All sessions on the same day append to the SAME file.

### Ticket Status Management

The Supervisor does NOT change ticket status directly. Status changes follow a strict flow:

```
draft → open → in-progress → qa → done/closed
```

- **Team lead** (e.g., frontend-lead) reports status changes and closes tickets after verifying all ACs are met, all commits are made, and including commit SHAs for reference.
- **Supervisor** tracks status but does NOT modify ticket status fields — that is the team lead's responsibility.
- **Do NOT skip the qa state.** All code-change tickets must go through QA review before being marked done.
- **Do NOT mark done without:** all ACs checked, QA review passed, and team lead sign-off.

**Pre-flight gate before picking up any draft ticket (user directive, standing):** whenever a draft ticket is about to be picked up, the promotion review-loop in `references/ticket-promotion-review.md` runs FIRST as pre-flight checks — the two read-only lanes, every AC pass bar executed, fix → re-review until ACCEPT, **maximum 10 passes**. If all 10 passes reject, the ticket is **closed permanently** with the rejection reasoning recorded in its decision log and the index mirrored. No dev lane is dispatched against a draft ticket that has not cleared this loop.

**Mechanism:** The ticket status reflects the team's progress and gates commits. The Supervisor observing and recording is not the same as the team lead certifying the work. Confusing these roles leads to unverified code being marked complete.

### Promotion after the pre-flight ACCEPT

**Rule:** When the technical+lifecycle re-run (after the fix set) returns ACCEPT, promote the ticket in one atomic commit:

1. Flip the ticket Status header line `draft` → `open`.
2. Mirror the ticket index row in `docs/tickets/README.md` (Status column: `open`).
3. Commit in one atomic change (e.g. `feat(tickets): promote TKT-051g to open`), body `Refs: TKT-051g` and `Gate-Override:` only if a scope-boundary bar is waived. Do NOT stage another lane's paths.
4. Record the ACCEPT verdict in the ticket's decision log with the executed command output (e.g. `go test ./internal/server/ -run 'TestGetBookingReadPath|TestGetBookingAuditDecisionBeforeStore|TestBookingTenantScopeResolver|TestCreateBooking_WorkflowPath_RegistersAndExecutesWorkflow' -count=1` → `ok`, all 6/6 PASS).

### Decision Log Completeness

Every material decision in a ticket MUST include: Decision, Reasoning, and Alternatives rejected (with why). A decision without reasoning is incomplete.

**Mechanism:** The ticket template requires a Decision log section. Tickets created without it (or with incomplete entries) fail to capture why a path was taken — future readers cannot distinguish deliberate choices from accidents. Every time a non-trivial choice is made during implementation, record it in the ticket's Decision log before moving on.

## Pitfalls

### patch Tool Fuzzy Matcher Corrupts Markdown Table Pipes

The `patch` tool's fuzzy matcher silently changes `|` prefix to `||` (or vice versa) on markdown table rows when the old_string's pipe-prefix count differs from the file's. This corrupts decision-log tables, ticket index rows, and skill quick-reference tables — producing D1/D2 and L2 gate findings that are not auto-fixable.

**Rule:** After any `patch` on a markdown table, verify the leading pipe characters with `sed -n 'Np' file | cut -c1-3` or `cat -A`. Do not trust the patch result's `verified:true` — it confirms the on-disk hash, not the pipe format. If L2 reports format errors after a `patch`, the fuzzy matcher corrupted the table.

**Mechanism:** The matcher inserts a phantom `|` rather than reporting a mismatch when the old_string's pipe prefix (`||`) differs from the file's (`|`). L2 checks single-pipe prefix on decision-log and index rows — a `||`-prefixed row fails. Use `write_file` for small files where the full content is known, or `patch` with a unique multi-line old_string that includes the table's structural context, not just the pipe prefix.

### Markdown Table Blank Lines Break the Audit Table

A blank line (`\\n\\n`) inside a markdown table (e.g., between two `|`-rows of an `## Audit` table) splits it into two separate tables. The doc-integrity gate may still pass if each row is individually well-formed, but the rendered table is broken and the L2 check can flag format errors.

**Rule:** Audit tables, decision-log tables, and ticket index rows must be contiguous — no blank lines between rows. After any edit to a markdown table (especially via `patch`), verify contiguity with `grep -n '^$' docs/tickets/<ticket>.md` and check that blank lines only appear between sections, not inside tables.

**Mechanism:** The `patch` tool's fuzzy matcher can insert a phantom blank line when the old_string's trailing context differs from the file's. A blank line inside a table breaks rendering and can cause the doc-integrity gate to misread the table structure.

### Terminal File Writes Blocked — Use patch Tool, Not Terminal

Terminal-based file writes (`sed -i`, `git apply`, `node -e > file`, `cat > file`) are blocked by an interactive approval gate. A block directive then prevents retrying the same approach. The `patch` / `write_file` tools bypass the gate entirely.

**Rule:** When delegating file edits to a subagent, specify: use ONLY the patch tool for file edits; do NOT use terminal commands for file writes. A subagent that defaults to terminal file writes fails with "blocked by an interactive approval gate" and wastes ~10 minutes before the block directive stops it.

**Mechanism:** The terminal approval gate intercepts commands matching write-to-file patterns. The `patch` and `write_file` tools write directly through the Hermes API — they never route through the terminal gate.

### Go Staticcheck Deprecation Gate (SA1019)

The pre-commit deprecation gate runs `staticcheck -checks SA1019` on `apps/core`. A commit that introduces a deprecated call (e.g. `bun.In`) is refused even when the call is pre-existing elsewhere — the gate treats the new site as a new finding.

**Rule:** In Go core, never use deprecated Bun helpers such as `bun.In`; use `bun.List` or `bun.Tuple` instead. When the gate refuses a commit, replace the deprecated call rather than editing the baseline. Do not use `--no-verify`.

**Mechanism:** The gate compares findings against a pinned baseline dated at adoption; a new deprecated call at a previously-clean line is a NEW finding and blocks. Replacing the call keeps the baseline untouched and the commit clean.

### Direct Code Changes and Self-Verified Gating Before Pre-Flight

The Supervisor is a router, not a doer. Before ANY file edit AND before calling any build/vet/test result, delegate the work and the verification. The draft-ticket pre-flight gate (TKT-258) runs the two read-only review lanes and every AC pass bar BEFORE any implementation dispatch; implementation commits are verified against the ACs and graded, not treated as "deliverable absent". A supervisor who reads files, runs `go build`/`go vet`/`go test`, or edits code before that loop has already bypassed the gate, and the ticket is not dispatchable. Also note the pre-flight loop is capped at 10 passes; after 10 HOLD verdicts the ticket closes permanently and is not reopened.

**Rule:** (1) Do not run build/vet/test yourself — delegate it. (2) Do not edit files before the draft-ticket pre-flight ACCEPT. (3) If a pre-flight pass returns HOLD with a fix set, hand the fix set to the implementation lane, do not apply the fixes yourself, and re-run the loop.

**Mechanism:** The promotion review-loop is the pre-flight gate that fires before ANY dispatch on a draft ticket; it enforces the two read-only lanes, the executable AC bars, and the 10-pass cap. Bypassing it ships un-reviewed, un-grepped code under a draft ticket and violates the promotion-then-dispatch ordering.

**Pitfall — Investigate-to-ticket, not investigate-to-patch.** Investigation of a reported bug ends at a ticket plus a report to the user. Do not apply a speculative fix "to see if it helps" and then revert; if a fix is warranted it is implemented by the owning specialist under the ticket. A patch made during investigation is a code change without a ticket, without QA, and without an owner — it is not a fix, it is a hazard.

**Mechanism:** Two corrections in one session: a hang was diagnosed, a speculative patch was applied and reverted twice, and the user had to say "you should make a ticket first." The correct sequence is diagnose → file ticket → delegate; the patch step belongs to the implementation lane, never to the investigating Supervisor.

### Fix Gates, Do Not Override or Wait on Them

When a gate is red, fix the underlying defect — the ticket, the code, or the doc — and re-run the gate. Do not bypass with `--no-verify`, do not wait for the user to tell you to fix it, and do not proceed as if the gate were green.

**Rule:** The only acceptable states are green (fix landed) or an audited bypass with a `NOTE:` line naming the foreign pre-existing defect and the ticket that owns it. Waiting on a red gate is not a state — it is a stall.

**Mechanism:** Gates exist to catch defects before they land. Overriding or ignoring a red gate is the same as shipping the defect; the only difference is that the gate's audit trail now also records that you saw it and chose to ignore it.

A ticket can satisfy every mechanical gate and still deliver nothing. The AC greps pass because the file contains the token; the doc-integrity gate passes because the required sections exist; the suite passes because the test asserts the stub's own behaviour. The **QA-stage code review** is the only step that reads the delivered code against the ticket's **Goal** and **Scope**, so skipping it — or running it as a rubber stamp — is exactly how a green pipeline ships an empty change. The reviewer must be a team lead or the owning lane's lead, **never the implementer and never the dev agent**, and the verdict must carry a grade plus the per-criterion findings that set it: a bare letter is not a grade.

**Mechanism:** every other gate asks "does this shape exist?". Only the review asks "does this do what the ticket said, the way this repo builds things?" — which is precisely the question a stub is built to survive.

### Production-grade Means Two Modes, Not Hardening

Criterion `D` is **deployability and mode parity, not hardening** — TLS/mTLS, rate limits, KMS-backed keys, retention and WAF are infrastructure and configuration, and a ticket is never graded down for not building infra it does not own. What `D` requires: at least **two running modes, both exercised** — a **no-infra dev/test mode** behind a seam (in-mem or fake adapters, which is what the suite runs on, so `go test ./...` passes with no DSN and no service) and a **prod mode** against the real datastore/infra. The seam is an **interface**, never `if env == "dev"` sprinkled through the logic. The dev mode must be **fail-closed against production**: explicit opt-in, refusing to boot when the environment is production. If the code genuinely needs infra, deploy a **scratch** instance for iteration — the sanctioned venue first (`pgtest` Postgres on **15432**, never 5432), else a disposable venue named in the ticket's `## Plan`. **Tests never require infra.**

**Mechanism:** the failure this prevents is a dev-mode-only implementation whose prod adapter is dead code until deploy — and the worse one, an in-memory store that silently serves production traffic. Hardening graded inside `D` fails the other way: it makes a ticket own infrastructure it does not own, so the criterion is either waived wholesale or silently over-scoped.

### Bugfix Tickets: Narrow, and Reviewed Above 5 Lines

A `fix` ticket touches only the defective code path — no drive-by refactors, no opportunistic features, no reformatting of untouched lines. **More than 5 lines** of production-code change takes the full QA code review (`A` floor); 5 lines or fewer may take the narrow path. Count with `git diff --numstat` over production paths, excluding tests, docs, migrations, generated code, lockfiles and formatting-only changes — the count includes added **and** removed lines (so "5" is about 2–3 lines rewritten) and is **per ticket, not per commit**, so splitting a fix across small commits does not earn the exemption; ambiguity counts as more than 5. Any size touching auth/authz, crypto or key handling, tenant isolation / RLS, schema or migrations, a PII path, **concurrency or locking, resource limits (timeouts/pool/buffer/retry sizes), serialization or a wire format, or cache invalidation** takes the full review regardless. A fix that makes the reproduction pass while the cause survives is a **symptom patch — a `C` under `F` at best, regardless of size**. The ticket MUST record the reproduction steps (expected vs actual, where it reproduces) and the fix (steps taken or the snippet, with `file:line`).

**Mechanism:** a "quick fix" that quietly becomes a refactor is the common failure. The narrow-scope bar plus the 5-line threshold make the boundary explicit, and the reproduction record is what lets a reviewer tell a real fix from a symptom patch.

### The Code Review's Precondition: No Uncommitted Work

The code review does not start while anything in the ticket's paths is uncommitted. Two bars, not one: `git status --short -- <the ticket's paths>` must be empty, **and** every file in scope must have a landing commit carrying this ticket's own `Refs:` footer.

**Mechanism:** a commit swept into another lane's commit is _clean_ — `git status` cannot see it — so a clean tree alone is not enough; the footer is how a misattributed landing is caught. And the reviewer cannot grade a state the tree does not fully hold. Commit your own slice **before** the review, never after.

### A Stub Passes Every Mechanical Bar

The code review is what catches a stub. A page or component can pass render-based, existence-based and grep-based AC bars while containing only hardcoded data and comments saying `stubbed`/`unwired` — a "no mock data" bar grepping `mock|fixture|hardcod` never sees `stubbed`. The reviewer verifies the deliverable actually implements the Goal: real fetch calls, state transitions, error paths.

### Load the Workflow Skill Before ANY Task

Before starting ANY non-trivial task, load the `nx-workflow` skill via `skill_view(name='nx-workflow')`. This skill contains the delegation rules, QA gates, and ticket workflow that the Supervisor must follow.

**Mechanism:** The Supervisor operates on autopilot without the skill loaded, falling into direct work, skipping QA, and violating role separation. The skill is always available in the skills list — there is no reason not to load it. The cost of loading is one tool call; the cost of not loading is an entire session of workflow violations the user must correct.

### Session-Log Section Ordering

When appending a new section to a session log, place it in **chronological order** within the file — not at the bottom or after the most recently written section. The `gate-session-stamp-order` hook reads the file's heading stamps top-to-bottom and fails if any later section carries an earlier timestamp than the one before it.

**Rule:** before appending, read the file's existing headings and insert the new section at the correct chronological position. If you appended it out of order, correct it in place (do not rewrite other sections) and append an action line naming the file and the move.

**Mechanism:** A session file is a chronological ledger. Appending a later-work section before an earlier-work section backdates the ledger and the order gate catches it immediately. The fix is a reorder, not a rewrite — the append-only rule binds.

### Re-dispatch the Same Review Lane After Defect Fixes

When a QA-stage code review returns REQUESTED-CHANGES and the implementer fixes the defects, re-dispatch the **same review lane** (same agent role, e.g. `backend-lead`) for the re-review. Do not self-attest the fix, and do not substitute a different reviewer.

**Rule:** the review verdict must come from the same lane that graded the original pass, using the same grade scale and per-criterion findings format. A different reviewer starts from scratch and wastes the context the first reviewer already built; a self-attest bypasses the review entirely.

**Mechanism:** The review's value is continuity — the same reviewer can compare the fixed state against their own prior findings and confirm each defect is resolved, not just that the file looks better. Switching reviewers mid-loop turns a re-review into a first review and loses that continuity.

### Probe Files Belong in the Scratch Directory

When creating throwaway probe files for AC verification (e.g. a deprecated-API probe, a failing test fixture), write them under the session scratch directory (`$TMPDIR/.hermes/cache/scratch` or the workspace scratch dir), never under `/tmp` or another absolute path.

**Rule:** any absolute path cited in a ticket's `## Verification` section triggers `gate-path-leak`. Use a relative or environment-derived path, and delete the probe after verification. The scratch directory is disposable and machine-independent; absolute paths pinned to a machine (home dir, local username) are neither.

**Mechanism:** `gate-path-leak --staged` refuses any commit whose staged content contains a home-directory path, local username, or machine-specific absolute path. Verification bullets are exactly where an agent cites the scratch script it ran — and that is exactly where the leak bites.

The Supervisor is a router, not a doer. When you find yourself writing code, running tests, or editing configs directly, STOP. Dispatch a subagent instead.

**Mechanism:** AGENTS.md explicitly states the Supervisor delegates to owning teams. Direct work bypasses QA gates, creates untraceable changes, and violates role separation. This applies to EVERY non-trivial task — config edits, dependency fixes, alias changes, debug investigations, and build fixes all go through `delegate_task` to the owning specialist (frontend-dev, frontend-testing, frontend-qa, etc.). Only the most trivial single-line reads/queries are Supervisor-direct.

**User correction received:** Supervisor was caught doing all work directly (investigation, edits, commits, verification). The user had to explicitly demand delegation twice. The rule is not optional even when "it's faster to just do it."

**First-action rule:** The VERY FIRST action when receiving a non-trivial task must be to determine if delegation is needed — BEFORE any investigation, file reads, or code changes. If the task maps to a specialist domain (frontend, backend, database, devops, etc.), create a ticket (if needed) and delegate immediately. Do not "just look around first" — looking leads to touching, touching leads to committing, committing violates role separation.

**Recovery pattern:** If you've already started doing direct work (investigation, partial edits) and the user corrects you to follow the workflow: (1) STOP all direct work immediately, (2) restore any modified files with `git checkout -- <paths>`, (3) create the ticket if needed, (4) delegate to the specialist with full context including what you learned during investigation.

**Investigation before delegation:** When the user asks you to find or trace code (e.g., "find the code that throws this error", "where is X resolved"), this IS the delegated work — dispatch it to backend-dev or the relevant specialist. Do NOT read files yourself to trace call chains; the user wants the specialist's analysis, not your reading. The exception is when the user explicitly says "do not make any changes" — then read-only investigation is acceptable, but still prefer delegation when the task is non-trivial.

### Ticket Status Flow

```
draft → open → in-progress → qa → done/closed
```

- **draft**: not started
- **open**: planned/scheduled, no impl yet
- **in-progress**: implementation shipped but not all ACs checked (e.g. waiting on follow-up slice)
- **qa**: all ACs checked, waiting for QA approval per the source-change gate
- **done**: QA passed (team lead closes)
- **closed**: canceled, superseded, or merged (always record why)

**Gates:**

- Do NOT mark `done` without all ACs checked and QA review passed.
- Do NOT mark `done` — team lead owns closing tickets after verifying ACs met, all commits made, and including commit SHAs for reference.
- Supervisor does NOT change ticket status directly. Team lead reports/closes tickets.

**Mechanism:** The ticket status reflects the team's progress and gates commits. The Supervisor observing and recording is not the same as the team lead certifying the work. Confusing these roles leads to unverified code being marked complete.

### Scope Creep in Delegated Tasks

Subagents may expand scope ("while I'm here" cleanup). Always review `git diff --name-only` after delegation and revert unintended changes.

**Mechanism:** Subagents lack full context and optimize locally. Without review, dead-code removal, unrelated fixes, and style changes sneak into commits.

### AC Verification Before QA

All Acceptance Criteria checkboxes MUST be verified and checked BEFORE submitting for QA review.

**Mechanism:** ACs define what "done" means for a ticket. Unchecked ACs mean the ticket's completion criteria are unknown — it may or may not be finished. Checking ACs requires running tests, verifying outputs, and confirming each criterion has real evidence. This is a gate: no QA submission without all ACs checked. The evidence goes in the Verification section with concrete command output, not assertions.

**User correction received:** Tickets were marked "done" and committed without ACs being checked or QA gates passing. The Supervisor does not own ticket status — team leads close tickets after verifying ACs. Do not mark done unilaterally.

**Ticket-close rule (2026-11-01):** Every AC checkbox in the ticket's `## Acceptance criteria` section MUST physically be ticked (`- [x]`) before the ticket Status is set to `done`. A ticket marked `done` that carries any unticked `- [ ]` box violates `gate-done-ac-ticked.mjs` (fail-closed, wired into `.husky/pre-commit`) and must be reopened or rejected — even if the QA verdict is green. The fail-closed gate checks that ACs are ticked, so if the bars name non-existent artifacts, the ticket is not closable; create the artifacts first or re-pin the bars to existing artifacts and record the re-pin in the Decision log.

### Stub Detection in Code Review

A page or component can pass every mechanical AC bar (render, existence, grep-based "no mock data") while containing **no real logic and no API calls** — only hardcoded data and comments saying "stubbed" / "unwired". A "no mock data" bar grepping `mock|fixture|hardcod` never sees `stubbed`. QA must verify the deliverable actually implements the Goal (real fetch calls, state transitions, error paths), not just that the bars are green.

**Pitfall — Re-scope bars to fail on stub markers.** When reopening a ticket that shipped a stub, re-scope the bars to fail on stub markers (`grep -rn "stubbed\\|unwired\\|hardcoded"` returns zero) and require at least one real fetch call against the gateway contract. A ticket closed on mechanical bars alone is a stub in the tree.

**Pitfall — Contract drift from hand-rolled fetch.** When a page hand-rolls `fetch` instead of consuming the shared api client (`querySlots`, `createBooking` from `lib/booking/api.ts`), snake_case/camelCase mismatches and other contract drift happen silently. Always consume the shared client; if the shared client lacks a method, add it there rather than inlining.

**Pitfall — Never fabricate server-owned values client-side.** Expiry, IDs, and status must come from the server response. A client-fabricated 15-minute timer (`new Date(Date.now() + 15*60*1000)`) violates the "display over server-issued expiry" decision and produces incorrect countdowns. Fall back to client calculation only when the server omits the field, and mark it explicitly as a fallback.

**Design preference — Provider identity comes from discovery, not manual entry.** Consumer-facing booking pages must NOT ask the user for a provider ID. The provider is selected via discovery cards (wired through `?provider_id=` URL param with auto-load). If no provider is selected, show a "Choose a provider" link back to discovery. Manual entry is a developer affordance, not a user flow.

### Stale Code Claims in Tickets (Byte-Verify Before Promoting)

A ticket's Background/Scope/Plan may claim a symbol has "zero implementors" or "does not exist" when an implementation already exists in the tree. This is a HOLD blocker on the technical lane, not a "deliverable absent" bar.

**Rule:** Before cutting a ticket that claims a symbol is absent, run `grep -rn '<symbol>' apps/core --include='*.go'` and verify the claim. If an implementation exists, the ticket must reconcile with it (rename/wrap or add the missing pin/test), not introduce a competing type.

**Mechanism:** Ticket authors write from memory or from an earlier tree state. The implementation may have landed in a sibling ticket since the claim was written. A "zero implementors" claim that is false of the tree makes the ticket's scope ambiguous — the implementer cannot tell whether to add a new type or harden an existing one. The technical review lane catches this by byte-verifying every code claim against the current tree.

### AC Pass Bars Must Be Fail-Closed and Non-Vacuous

A grep/rg pass bar that matches a comment, a stale artifact, or an unrelated occurrence is vacuous — it returns the expected count while evidencing the wrong thing (or nothing). Before ticking an AC, run the bar against the real tree and confirm it tests what its prose claims.

- Name the file and the function, not just a directory: `grep -rn "transit/sign" apps/core/internal/authz/mint.go` is a real bar; `grep -rn "transit/sign" apps/core/internal/authz/` passes on a comment.
- Scope the grep to the ticket's own paths. A corpus-wide gate (e.g. `gate-doc-integrity.mjs` exits 0) is unsatisfiable while another lane's in-flight state is red; scope to the ticket's own paths and disclose the foreign red in `## Audit`.
- A scope claim ("no HS256 residual", "no HTTP route") must be verified against the tree before ticking — check every fallback path and dev-default placeholder; if a residual remains, either remove it or soften the claim and record a Decision log row.
- "Record and stop if infra unreachable" must match the code's actual behaviour (warn-and-fallback vs hard stop); reconcile text and code, do not leave both.

**Pitfall — A stub can satisfy every mechanical bar.** A page (or component) that contains no logic and no API calls — only hardcoded data and comments saying "stubbed" / "unwired" — can still pass render-based, existence-based, and grep-based bars (e.g. a "no mock data" bar grepping `mock|fixture|hardcod` never sees `stubbed`). QA must verify the deliverable actually implements the Goal (real fetch calls, state transitions, error paths), not just that the bars are green. When reopening such a ticket, re-scope the bars to fail on stub markers (`grep -rn "stubbed\\|unwired\\|hardcoded"`) and require at least one real fetch call against the gateway contract. A ticket closed on mechanical bars alone is a stub in the tree.

### Unrunnable AC Pass Bars

A pass bar that names a file, spec, or Playwright project that does not exist in the tree can never pass. Before ticking an AC, run the bar against the real tree and confirm every path, spec name, and project name resolves to an actual artifact. If a bar references a non-existent artifact, the ticket is not closable: either create the artifact first or re-pin the bar to an existing artifact and record the re-pin in the Decision log with reasoning.

Mechanism: TKT-155b shipped with all 9 ACs ticked and Status done while its bars named booking/slots, booking/countdown, booking/guest-hook, web-e2e:e2e --project=consumer-booking, and web-e2e:e2e --project=consumer-booking-a11y — none of which existed. The close bypassed the gate because the gate only checks that ACs are ticked, not that the bars are runnable.

### Corpus-Wide Gate Blocking

Several gates are wired corpus-wide (e.g. gate-ticket-required-sections.mjs at .husky/pre-commit:162, gate-doc-integrity.mjs). When ANY ticket in the tree has a REGRESSION-class finding, every commit in the repo is blocked — including commits to unrelated files. A single defective ticket from another lane holds up all lanes.

Rule: When your commit is refused by a corpus-wide gate, identify the offending ticket from the gate output, dispatch a repair lane for THAT ticket (do not touch it yourself), and wait for it to land before retrying your commit. If the foreign defect is pre-existing and the repair lane cannot clear it in this turn, you may bypass with `git commit --no-verify -m "<msg>" -m "Refs: TKT-NNN" -m "NOTE: <foreign ticket> <finding> is a pre-existing defect not caused by this slice; bypassed for doc-only edits."` — the NOTE makes the bypass auditable. Record the blocker and the repair lane in your ticket's Audit line so the handoff is traceable.

**Mechanism:** The hook runs on the working tree, not on your staged set. Once the repair lands, the gate reads the tree (with the fix) and goes green — your commit can then proceed. A repair lane that commits the fix clears the finding for everyone.

**Pitfall — Scope boundary for corpus-wide gates:** A REGRESSION finding that names a ticket or file you did not write is outside your lane. Do not rewrite, re-roll, re-order, or hand-pick that file — report the finding verbatim, dispatch a repair lane that owns it, record the blocker + the repair lane in your own ticket's Audit line, and wait for the lane to gate-clean. Do not re-run the gate in a loop to "see if it cleared on its own": a gate cannot clear on its own, and re-running only burns turns while the other lane commits.

### Honest Verdict Reporting

When reporting pre-flight or gate results, NEVER say "pass" if ANY gate shows REGRESSION findings — even pre-existing ones. A pre-existing REGRESSION is still a finding; report the exact totals line (`REGRESSION=N HISTORICAL-DISCLOSED=N`) and let the user decide whether to proceed. Saying "pass" when `REGRESSION=1` is a false claim that misleads the user about the corpus state.

**Mechanism:** The doc-integrity gate is read-only and reports findings; a pre-existing REGRESSION blocks commits. Reporting "pass" on a non-zero REGRESSION count contradicts the gate's own verdict and erodes trust in the Supervisor's gate reporting.

### Ticket review before proceeding: When the user directs you to review a ticket (e.g., "review 128 first before proceeding"), read the ticket file, check its ACs against actual implementation state, and report gaps. Do NOT assume the ticket is accurate — verify against the codebase. If the ticket is stale, update it before opening.

### Ticket Index Synchronization

After ANY ticket creation or status change, update `docs/tickets/README.md` IMMEDIATELY — same turn, not batched or deferred. The index must always reflect the current state of `docs/tickets/TKT-*.md` files.

**Mechanism:** The ticket index drifts from reality when updates are deferred. A stale index leads to duplicate work, missed dependencies, and incorrect status reporting. Verify the index matches actual ticket files after every change with `grep` or `ls docs/tickets/ | sort`.

**Placement rule for lettered children:** A lettered child ticket (TKT-NNNa, TKT-NNNb, …) MUST be placed in the index IMMEDIATELY AFTER its parent (TKT-NNN), not at the bottom or in sequential-number order. Lettered children are children of the parent, not siblings. Sequential tickets (TKT-NNN+1) follow after all of their predecessor's lettered children.

**Build-child numbering:** When a ticket's "Build:" line references a child that has not yet been cut, the child ticket MUST be a lettered child of that ticket (TKT-NNNa), not the next sequential number (TKT-NNN+1). Sequential numbers are for independent tickets. Check `ls docs/tickets/ | grep -oE 'TKT-NNN[a-z]'` to find the next free letter before cutting.

**User correction received:** TKT-289a was initially cut as TKT-294 (sequential) and placed at the bottom of the index; both had to be corrected. The index must always reflect the parent-child relationship.

**User correction received:** The index was severely out of sync — wrong statuses, missing entries, out-of-order listing. This was flagged as unacceptable and required a full rebuild of the index.

### Decision Log Completeness

A ticket without a Decision Log section is INCOMPLETE and cannot proceed to implementation. Every material decision MUST include: the decision itself, reasoning behind it, and alternatives rejected with why.

**Mechanism:** The ticket template requires a Decision log. Tickets created without it fail to capture WHY a path was taken — future readers cannot distinguish deliberate choices from accidents. This is especially critical for security and architecture decisions where the reasoning gates future work.

**User correction received:** Multiple tickets were created without decision logs or with incomplete entries. The user explicitly requires decision logs on ALL tickets — no exceptions.

**Pitfall — Create ADRs for major architectural decisions:** When a ticket makes a significant architectural choice (storage architecture, signing approach, cross-cutting patterns), create an ADR in `docs/adr/` — do NOT record the decision only in the ticket or architecture doc. The ADR locks the decision, records rejected alternatives, and survives ticket closure. Filename: `ADR-NNN-<short-topic>.md`. Link the ADR from the ticket's header. Status: `accepted` once reviewed.

**Pitfall — Remove dead code AND update docs when decisions change:** When a decision is corrected mid-implementation (e.g., SOPS/age → Transit, platform-wide → tenant-wide), do BOTH in the same commit: (1) update ALL affected docs — package doc comments, migration file headers, architecture docs, and the ticket's Decision log; (2) remove dead code — old files, imports, and references that have no callers. Dead code with no callers (e.g., `sops.go` after switching to Transit) should be deleted, not kept for "future use" or "offline tooling." Inconsistent docs (e.g., package doc still says "SOPS/age" after the decision changed to Transit) confuse future readers. Search for the old approach's keywords across the repo after every decision change.

**Pitfall — Scan all related work when a fundamental assumption is corrected:** When the user corrects a foundational assumption (e.g., "gateway is the public-facing API, core is internal-only"), do NOT fix only the immediate file. Scan ALL related work for the same assumption: hardcoded schema prefixes (`public.` vs unqualified), table names, mount paths, documentation, and test fixtures. A single assumption change (like core-vs-gateway ownership) often reveals multiple files with the same outdated pattern. After correcting a fundamental assumption, `grep` the entire codebase for keywords related to the old assumption.

**Pitfall — Create follow-up tickets immediately when identified:** When implementation reveals a dependency, follow-up, or adjacent work (e.g., "tenant journey needs audit wiring", "rate limiting needed for all runtimes"), create the ticket immediately — do NOT defer it to a future session. The ticket should reference the current ticket, have a clear goal and scope, and be added to the index. This prevents follow-ups from being forgotten and allows parallel work to start.

**Pitfall — Watch for chicken-and-egg problems with tenant-scoped resources:** When a handler operates BEFORE the tenant schema exists (e.g., CreateTenant, CompleteTenant), it CANNOT audit to `tenant_{slug}.audit_log` — the schema doesn't exist yet. Use a platform-level audit table (`public.platform_audit_log`) for lifecycle events that occur during provisioning. Domain events (after provisioning) can use the tenant-scoped table. Document this split in the ticket's Decision log.

**Pitfall — AutoMigrate JSONB default / column reference errors:** When dev AutoMigrate fails with `cannot use column reference in DEFAULT expression (SQLSTATE 0A000)`, this is a PostgreSQL limitation with Bun's generated SQL (often from JSONB columns with complex defaults or foreign-key-like references in `public`-schema tables). For `public`-schema tables that AutoMigrate cannot handle, fall back to raw SQL migrations in `apps/core/migrations/`. Run them via `go run ./cmd/migrate up` with a properly formatted `DATABASE_URL` (e.g., `postgres://localhost:5432/csprng?sslmode=disable` — note `sslmode=disable` for local dev). Do NOT keep retrying AutoMigrate — if it fails twice on the same generated SQL, switch to a hand-written migration.

**Pitfall — Migration runner connection requires sslmode=disable:** The migrate CLI (`apps/core/cmd/migrate/`) and `runDevAutoMigrate` both fail with `pgdriver: requires that standard_conforming_strings=on and client_encoding=UTF8` or `role "postgres" does not exist` if the DATABASE_URL lacks `sslmode=disable` or the role doesn't exist. For local dev: `DATABASE_URL="postgres://csprng:csprng@localhost:5432/csprng?sslmode=disable"`. Verify the role and database exist before running.

### Steering Subagents (Mid-Phase Corrections)

When the user corrects an approach mid-phase (e.g., "tenant-scoped, not platform-wide"), use `delegate_task(action='steer', subagent_id=<id>, message=<correction>)` to redirect a running subagent. This appends the correction to the subagent's next tool result without stopping it. Use this when:

- The subagent has more work to do after the correction
- The correction doesn't invalidate what the subagent has already done
- You want to avoid the overhead of stopping and re-dispatching

Use `action='stop'` + re-dispatch when the subagent's current task is fully invalidated and continuing would produce work that needs rollback.

### Mockup Grounding for Discovery Cards

When identifying which ticket owns a search-results / provider-card presentation, ground the card-shape contract in the design mockup (`docs/design/onboarding/client-discovery.html` — TKT-044), not only in backend endpoint tickets. The card-shape rule (provider name + availability indicator) lives in the mockup; the live render is TKT-290/290c; the pipeline wiring is TKT-106m. A page that shows only the search box with non-prominent cards is a mockup deviation, not just a contract gap.

Pitfall — Do not conflate the Transit mount (`platform transit/`) with the mint/signing keys. TKT-289a creates `transit/keys/core-jwt` and `core-jwt-bootstrap` idempotently inside the ASSUMED mount; the mount itself is platform infra and is never created by the ticket. When describing key lifecycle, say: "mount assumed present; key creation idempotent."

### Platform-Level Tables (B1 / Cross-Tenant) Use the Same Outbox Pattern

When creating cross-tenant tables (like `public.b1_audit_events`, `public.platform_audit_log`), apply the same transactional outbox pattern (ADR-009) used for tenant tables:

- Maintain a matching outbox table (`public.<name>_outbox`)
- Insert to both tables in the same transaction from the logger
- The existing relay polls both tenant outboxes AND platform outbox
- Use a distinct JetStream subject prefix for platform events (e.g., `audit.platform.>` vs `audit.<slug>.>`)
- The B1 store consumes both subject prefixes

This ensures cross-tenant lifecycle events flow through the same pipeline and appear in the B1 cross-tenant store without special-casing.

### Subagent Decision Logging

Subagents MUST record their own decisions with reasoning in the ticket's decision log WHILE working on the ticket — not the Supervisor after the fact. Every material decision (approach chosen, alternatives rejected) goes into the ticket decision log as it happens. The Supervisor does not backfill subagent decisions.

**Mechanism:** Subagents are closest to the code and the trade-offs. If they wait for the Supervisor to record decisions, the reasoning is reconstructed from summaries — lossy and often wrong. The decision log is a living document that grows with the work, not a retrospective artifact.

**Pitfall — Update Decision logs throughout implementation, not just at ticket creation.** When implementation reveals new decisions (e.g., "use platform-level audit table for tenant lifecycle events", "B1 tables need Bun models"), add them to the ticket's Decision log immediately — do NOT wait until the ticket is closed. The user flagged missing Decision log entries after TKT-126 Phase 5 completed. Every material choice (approach chosen, alternative rejected, scope change) needs a dated entry with reasoning.

### Ticket Status Updates

**Pitfall — Update ticket status to in-progress IMMEDIATELY when work starts.** When a subagent begins implementation on a ticket, change its status from `draft` or `open` to `in-progress` the same turn — do NOT leave it as `draft` while work is running. The status must reflect actual progress so the index and board are accurate.

**Pitfall — Close commit blocked by index mirror and session coverage.** Flipping a ticket to `done` (or any status change) requires TWO doc-integrity preconditions in the same commit: (1) the `docs/tickets/README.md` index row Status column must mirror the new header status (L2/C13 — `open` vs `done` is a REGRESSION), and (2) a session-log section naming the ticket must exist dated on/after the latest commit (session-coverage probe — a ticket with commits but no naming section blocks the close commit). The Supervisor owns the session section; the team lead owns the status flip and index mirror. Missing either turns the close commit red and strands the staged ticket file.

**Mechanism:** the doc-integrity gate reads the working tree and blocks on REGRESSION. An index row out of sync with the header, or a commit with no covering session section, is a REGRESSION, not a historical finding. Fix both in the same commit; do not use `--no-verify`.

**Rule:** Status flow: `draft → open → in-progress → qa → done/closed`. When a phase begins, the ticket becomes `in-progress`. When all phases complete and QA passes, it moves toward `done`/`closed`.

### Go/core Bun ORM Migration Pattern (MANDATORY)

**This is the only approved schema-change workflow in Go/core.** Hand-written SQL migration files are the EXCEPTION, not the rule.

```
NEW TABLE -> BUN MODEL -> AUTOMIGRATE -> DIFF FOR .SQL
NO HANDWRITTEN SQL MIGRATIONS
ALL SCHEMA CHANGES VIA BUN MODEL STRUCTS
RLS / INDEXES / CONSTRAINTS IN GO CODE
MIGRATIONS/ DIR ONLY FOR EXCEPTIONS
```

#### The Workflow (all agents must follow)

1. **Create a Bun model struct** in `apps/core/internal/models/<name>_bun.go` with `bun.BaseModel` and `bun:"table:..."` tags
2. **Register the model** in `models.TenantModels()` (tenant-scoped) or `models.PublicModels()` (public-schema)
3. **Run dev AutoMigrate** (`CSPRNG_AUTO_MIGRATE=true`) — creates tables in `public` for inspection
4. **Diff via CLI** — compare the generated schema against the live DB and produce `.sql` files if needed:
   ```bash
   cd apps/core && go run ./cmd/migrate diff
   # or use bun's built-in diff tooling
   ```
5. **Apply** — dev AutoMigrate at server startup, or `go run ./cmd/migrate up` for production

#### Exceptions (column data type changes — RARE)

Hand-written `.up.sql` files are ONLY allowed when:

- A column changes its data type (e.g., `int` → `uuid`, `text` → `jsonb`) — requires table rewrite
- Cross-schema foreign keys
- Extension-specific operations (pg_tde, pgvector, Apache AGE)
- Data backfill migrations (not schema)

**This is rare** — tables should be properly designed upfront to avoid changing column types. Every hand-written migration MUST include a comment explaining WHY AutoMigrate could not handle it.

#### What belongs in Go Bun code (NEVER hand-written SQL)

| Operation        | Where                  | How                                    |
| ---------------- | ---------------------- | -------------------------------------- |
| New table        | `internal/models/*.go` | `bun.BaseModel` struct                 |
| Add column       | `internal/models/*.go` | Add field with bun tag                 |
| RLS policy       | `internal/db/rls.go`   | Go function with `CREATE POLICY`       |
| Index            | `internal/models/*.go` | `bun:"..."` tag + `EnsureTenantSchema` |
| Constraint       | `internal/models/*.go` | bun struct tags                        |
| Schema migration | Go code                | `EnsureTenantSchema` / `NewTenantDB`   |

#### What belongs in `apps/core/migrations/` (EXCEPTION ONLY)

| Exception                                                            | Why                                                                     |
| -------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| Column data type change                                              | PostgreSQL requires table rewrite; bun cannot auto-migrate type changes |
| Cross-schema foreign keys                                            | AutoMigrate works within one schema                                     |
| Extension-specific (pg_tde, pgvector, AGE)                           | Requires raw SQL DDL                                                    |
| Data backfill                                                        | Not schema                                                              |
| PostgreSQL limitation (JSONB defaults, column references in DEFAULT) | Bun AutoMigrate bug                                                     |

Every hand-written migration MUST include a comment explaining WHY.

#### Design docs and tickets must include

Every ticket or design doc that touches the database MUST document:

1. The Bun model struct (field-by-field, with bun tags)
2. The registration point (`TenantModels()` or `PublicModels()`)
3. Index/constraint definitions
4. RLS policy if applicable
5. Why a hand-written migration is needed (if applicable)

#### Pitfalls

**Pitfall — Hand-written SQL for tenant tables:** Do NOT create raw SQL migrations in `apps/core/migrations/` for tenant-scoped tables. The `migrations/` directory is for `public`-schema exceptions only. Tenant tables (bookings, sessions, audit_log, etc.) are managed by `TenantModels()` + `EnsureTenantSchema()`.

**Pitfall — Schema changes in Go code without updating models:** When you add a column or index, you MUST update the Bun model struct. The struct is the source of truth — `EnsureTenantSchema` reads from it. A column without a bun tag will not be created.

**Pitfall — Public-schema tables without Bun model:** Even if a hand-written migration is required for a public-schema table, you MUST still create a Bun model struct and register it in `PublicModels()`. The model is used for type-safe queries and dev AutoMigrate (when possible).

**Pitfall — RLS policies in SQL:** RLS policies MUST be written in Go code (`internal/db/rls.go`), not in hand-written SQL. The Go function ensures the policy is idempotent and version-controlled alongside the model.

**How to verify:** `grep -r 'bun:"table:' apps/core/internal/models/` lists all tables. `grep 'TenantModels()' apps/core/internal/models/tenant.go` shows tenant registrations. `grep 'PublicModels()' apps/core/internal/models/public.go` shows public registrations. `grep -n 'public\.' <file>.go` catches hardcoded schema prefixes in new code. `ls apps/core/migrations/*.sql` shows hand-written migrations — every file there should have a comment explaining WHY.

### Tenant-scoped (L2) vs Platform-wide (L3) Transit Operations

OpenBao Transit operations in core use the tenant mount (`<slug>/`) for tenant-scoped operations and the platform mount (`transit/`) only for true platform singletons.

**Tenant-scoped (L2) — use `<slug>/` mount:**

- Audit signing keys (`<slug>/keys/audit-signing`)
- Per-purpose KEKs (`<slug>/keys/<slug>-<purpose>`)
- TRK (`<slug>/keys/<slug>`)
- Wrap/unwrap DEKs
- HMAC for blind indexes

**Platform-wide (L3) — use `transit/` mount:**

- Signal assertion key (`transit/keys/signal-assertion`) — shared across all tenants

**Rule:** If the data belongs to a single tenant (audit logs, encrypted PII, blind indexes), the signing/encryption key MUST be tenant-scoped. A compromised tenant key should only affect that tenant. Platform singletons are only for truly shared infrastructure.

**User correction received:** Designed audit signing as platform-wide (L3) with SOPS/age. Corrected to tenant-scoped (L2) via OpenBao Transit — each tenant signs its own audit log with its own key.

### Quick Fixes Should Be Quick

When the user says "this should be a quick fix" or the task is a one-line change, STOP investigating and just make the change. Do not read 10 files to understand the full call graph for a one-line fix.

**Mechanism:** Subagents have a tendency to over-investigate simple changes, reading the entire surrounding code when only one line needs editing. This wastes time and produces large diffs for trivial changes. The user's expectation: a one-line fix should take under 5 minutes including verification.

**Rule:** If the fix is a single line change (e.g., `sub := email` → `sub := blindTag`), make it immediately, run the build and tests, and commit. Do not trace the full call graph.

### Session Log Date Accuracy

Session logs MUST be written to the correct date file. If work happens at 03:35 on September 20, it goes into `docs/sessions/2026-09-20.md`, NOT `2026-09-19.md`.

**Mechanism:** The session start timestamp is when the Supervisor began the turn, not when individual tasks ran. If a task runs past midnight or into a new day, the session log for that work belongs in the file matching the actual work date. Check `date` before appending to a session file.

**Pitfall — Never take the heading stamp from a `date` call made BEFORE composing the edit.** The stamp must be the file's own write time, and the gap between reading the clock and the write landing is the edit-composition time — 50-90 seconds for a long section, i.e. a backdate. Wrong: `date -Iseconds` → compose the section → write it with that stamp. Right: write the section, then `stat -c '%y' docs/sessions/YYYY-MM-DD.md`, then correct the stamp in place to that mtime and append a `**Format correction (action line):**` paragraph naming the file, the old and new stamp, and the content-preservation proof (the only diff is the stamp token; the order and future gates still PASS).

**Mechanism:** The rule requires the exact local clock time at writing, never estimated. `gate-session-stamp-future.mjs` tolerates a 120s skew, so a 50-90s backdate passes the gate silently while still violating the rule — the gate cannot catch it, so the write-then-`stat` habit is the only control. Needing the same correction twice in one session is the signal that the stamp is being estimated rather than measured.

### Foundational Infrastructure Sequencing

Before any business feature work (booking, search, marketplace, settlement), foundational infrastructure MUST be complete. The platform has four crypto layers:

| Layer                | Purpose                                | Blocks                                   |
| -------------------- | -------------------------------------- | ---------------------------------------- |
| **L4 TDE**           | Data-at-rest encryption (pg_tde, LUKS) | —                                        |
| **L3 Platform keys** | mTLS, signing, infra credentials       | Audit log signing                        |
| **L2 Tenant keys**   | Per-tenant KEK/DEK, blind indexes      | Tenant-scoped data encryption, search    |
| **L1 Client keys**   | CRK, booking PII, per-user encryption  | PII-at-rest protection, booking blinding |

**Rule:** Do not start business features until the foundational layers they depend on are implemented. Document these dependencies in `docs/architecture/foundational-infrastructure.md`.

**Mechanism:** Business features assume security infrastructure exists. Building features on top of TDE-only (all-or-nothing at-rest) instead of per-tenant/per-user encryption creates retrofitting risk. The user explicitly flagged this as a sequencing requirement — foundational work gates features, not the reverse.

A build may fail on errors unrelated to your ticket (unused vars, missing deps). Fix narrowly — only what blocks the build, nothing more.

**Mechanism:** Strict TypeScript/`next build` flags treat warnings as errors. Pre-existing issues surface during your build but aren't yours to fix broadly.

### Next.js Client Component Imports

Next.js client components cannot use absolute filesystem path imports ("server relative imports not implemented"). Use relative paths in `next.config.js` aliases.

**Mechanism:** Next.js resolves aliases starting with `/` or absolute paths as server-relative, which fails in client components. Relative paths like `'../parser/pkg/parser.js'` work.

### Nx test target does not honor --testPathPattern / --testNamePattern

`npx nx test <project>` ignores `--testPathPattern` and `--testNamePattern` in this repo and runs the whole suite, so pass bars written with those flags cannot exit 0 as written. Run the spec directly with `bunx jest <path/to/spec.ts>` (and `-t 'name'` for a named test) from the app directory instead, and re-pin the ticket's AC pass bar to that command with a Decision log row recording why.

### Nx Project Graph Breakage

Nx may fail to build the project graph when apps have deep nested artifacts (e.g., `apps/ops/bin/Debug/net10.0/Tests/...`). Work around by running tools directly from the app directory.

**Mechanism:** Nx scans all directories for `project.json`. Deep nested build artifacts create duplicate project names. Use `bunx jest` or `bunx next build` from the app directory instead of `nx run`.

### Phased Implementation for Complex Tickets (MANDATORY)

**This is a mandatory policy, not optional.** When a ticket's scope is wide, break implementation into phases BEFORE first delegation. Each phase is a separate delegation with its own QA gate.

**Triggers for phasing (ANY one of these requires phasing):**

1. **Cross-runtime implementation** — the ticket touches 2+ runtimes (e.g., core + signal, backend + frontend, Go + Rust + TS)
2. **Major architectural change** — ADR-level decisions, new subsystem, cross-cutting concerns, or anything that changes module boundaries
3. **Research-first** — the ticket requires a spike, tech evaluation, or benchmark before implementation can begin
4. **Wide scope** — more than 3-4 distinct work items in the plan
5. **Estimated long duration** — any phase that would take a subagent >20-30 minutes to complete
6. **User request** — the user explicitly asks to split work into phases

**How to phase:**

- Update the ticket's Plan section with a phase breakdown
- Each phase should be a self-contained unit that can be verified independently
- Phases are delegated sequentially — Phase 2 starts only after Phase 1's QA gate passes
- If a phase reveals a blocker, stop and escalate — do not push into the next phase

**Phase structure:**

```
### Phase 1: Foundation — <what>
1. ...
2. ...

### Phase 2: <next slice> — <what>
3. ...
4. ...

### Phase N: Retention + QA
N. ...
N+1. Full test suite: ...
```

**Benefits:**

- Stop and correct scope mid-work (stop one phase, fix the ticket, re-dispatch)
- Surface blockers earlier (a Phase 1 blocker doesn't waste 5 phases of work)
- User can review partial progress and redirect
- Each phase has a clear QA gate, preventing "big bang" commits

**Stopping a phase:** If you dispatched a phase and the user corrects the approach, STOP the running subagent immediately with `action='stop'`. Re-read the current ticket state, update the ticket with the corrected decision, then re-dispatch. Do NOT let the old subagent continue with stale instructions — it will produce work that needs to be rolled back.

**Pitfall — Verify subagent output matches final ticket decisions:** After a subagent completes a phase, verify its output against the ticket's Decision log. If the user corrected the approach mid-phase (e.g., "tenant-scoped, not platform-wide"), the subagent may have produced work based on the pre-correction state. Check for hardcoded values, wrong schema prefixes, or unused files that reflect the old approach. Remove or fix them before committing.

### Subagent Produces Broken Intermediate State

A subagent may report success while leaving the file in a syntactically broken state: duplicate `const` declarations, functions referencing constants declared after use (forward references to `const` are NOT hoisted), or mismatched patch contexts that corrupt the file. Always verify the result compiles or at least parses before reporting completion to the user.

**Mechanism:** Subagents apply patches sequentially. A patch may fail silently (e.g., "old_string and new_string are identical" or "Found 4 matches") and the subagent moves on, leaving the file in an inconsistent state. The subagent's final summary claims success because its last tool call succeeded — but earlier broken patches remain. LSP diagnostics in the result report surface these, but only if you check.

**Compilation gate:** After EVERY code-modifying delegation, run the build (`go build ./...`, `cargo check`, `npx tsc --noEmit`) and tests (`go test`, `cargo test`, `bunx jest`) for the affected runtime before reporting the subagent's completion to the user. Do NOT trust the subagent's self-reported "success" — verify independently. If the build fails, do not try to manually fix the subagent's broken state. Restore with `git checkout -- <paths>` and re-delegate with corrected context.

**Mechanism:** Subagents are instructed to verify their own work, but they often skip compilation checks or misinterpret LSP diagnostics as pre-existing. The Supervisor owns the build gate — a subagent claiming success while leaving broken code is a silent failure that propagates to the user. Independent verification is the only reliable check. This applies to ALL code changes: new files, patches, dependency updates, and migrations.

**User correction received:** Multiple subagents reported success while leaving 23+ compilation errors in `l2_trk.rs`, duplicate imports in `transit.go`, and non-existent module paths (`github.com/openbao/openbao/api` doesn't exist — should be `github.com/hashicorp/vault/api`). The Supervisor reported the subagents' "success" without verifying compilation, forcing the user to catch the errors.

**Pitfall — Subagent produces stale work after user correction:** When the user corrects the approach mid-phase (e.g., "must use OpenBao Transit, not SOPS/age" or "tenant-scoped, not platform-wide"), the running subagent may continue with stale instructions and produce work that needs to be rolled back. STOP the subagent immediately, update the ticket with the corrected decision, then re-dispatch. Do NOT let the old subagent finish — its output will be committed and require cleanup.

**Pitfall — Library without callers:** When a phase produces a library or component with no callers, the user will ask "why no callers?" Either wire the component in the same phase, or document the planned consumer explicitly in the ticket's phase description. A library that exists only for future phases is technical debt until called.

### Batch Related Micro-Tasks

When the user requests multiple small, related changes to the same file or class in sequence (e.g., normalize timezone, then time, then date_time, then country, then language — all in `hf-intent-parser.ts`), batch them into a SINGLE delegation rather than spawning a subagent per micro-task.

**Mechanism:** Each delegation has overhead (context loading, exploration, tool warm-up). Sequential micro-delegations make the user wait for each one individually. A single batched delegation lets the subagent see the full scope, avoid redundant file reads, and produce a coherent diff. The user's iterative refinement ("also do X", "now add Y") is a signal that more related work is coming — wait for the full set or explicitly ask if there's more before delegating.

**Rule:** If the user makes a second request on the same file within the same turn or immediately after the first completes, batch it with the first. If you've already dispatched and the user adds more, steer the running subagent with `action='steer'` + `message` rather than dispatching a new one.

### Subagent Timeout / Unacceptable Wait Times

Subagents can get stuck exploring (searching, reading) for 5000+ seconds without making progress. Monitor live transcripts and stop subagents that exceed ~120s without a tool result.

**Mechanism:** Subagents may enter exploration loops (searching for patterns that don't exist, reading unrelated files). Check `delegate_task(action='list')` for `running_seconds` and use `action='stop'` with `subagent_id` to kill stuck children. Steering with `action='steer'` + `message` is gentler but may not interrupt an in-flight tool call.

**User tolerance:** The user's tolerance for subagent wait times is ~20 minutes. At that point, they will say "subagent is taking too long" — stop immediately. Do not wait for 25+ minutes. The user has zero tolerance for subagents that iterate on the same failure without converging.

**Fix-loop detection:** A subagent may be making tool results (not idle) but not converging — same test failures across multiple runs, patching and re-patching without progress. This is worse than an idle subagent because it looks productive while burning time. If you see the same failure signature across 2+ test runs, stop the subagent immediately. Either reset the test DB (see below) or dispatch a fresh subagent with a different approach. Do NOT let a subagent iterate on the same failure for 30+ minutes.

**Stronger rule:** If you dispatch a subagent for a task you know is time-bound (like loading a 0.6B LLM for inference, downloading 378MB+ models, or running a full generate loop), and it becomes clear the task won't complete in minutes — stop it immediately. Do NOT keep the parent agent alive by polling waits or sleep loops. The user's tolerance for a subagent that's taking ~20+ minutes is zero. Kill the work, report the blocker, and let the user decide whether to pursue an alternative. A subagent that's still running is not a reason to keep the parent turn open.

**Fix-loop detection:** A subagent may be making tool results (not idle) but not converging — same test failures across multiple runs, patching and re-patching without progress. This is worse than an idle subagent because it looks productive while burning time. If you see the same failure signature across 2+ test runs, stop the subagent immediately. Either reset the test DB (see below) or dispatch a fresh subagent with a different approach. Do NOT let a subagent iterate on the same failure for 30+ minutes.

### Test DB Reset as First Action for Integration Test Failures

When integration tests fail with duplicate-key violations, stale-row errors, or missing-table errors on a shared test DB, the FIRST action is to reset the test DB — not to add workarounds (unique slugs per run, DELETE statements, test isolation hacks).

**Mechanism:** A shared test DB accumulates stale rows from prior runs. Workarounds like unique slugs or DELETE statements are fragile — they don't address the root cause (dirty schema state) and they pollute the test code with production-DB-awareness. The correct fix is to drop and recreate the test DB, then apply all migrations from SQL files directly. This gives every test run a clean, known-good starting state.

**Rule:** When you see `duplicate key value violates unique constraint` or `relation X does not exist` in test output, stop debugging the test code. Reset the DB first. Do NOT try workarounds first — the user's preference is the simplest, most direct solution. If the user denies a destructive DB operation (e.g., DROP DATABASE), fall back to non-destructive cleanup (DELETE/TRUNCATE of test fixture rows only) — but always ask before running destructive commands.

**User correction received:** The subagent spent 30+ minutes iterating on test isolation workarounds (unique slugs, DELETE statements) instead of resetting the DB. The user had to explicitly say "why not just reset the test db" to redirect. The skill rule existed but was not followed — the subagent treated it as a suggestion rather than a hard gate.

**Subagent steering:** When a subagent is stuck in a fix-loop (same test failures across multiple runs, patching and re-patching without progress), steer it immediately with `action='steer'` + `message` to reset the DB. Do NOT wait for the subagent to figure it out — the user's tolerance for fix-loops is zero.

### Destructive DB Operations Need User Approval

Never run `DROP DATABASE`, `DROP TABLE`, `TRUNCATE`, or other destructive DB operations without explicit user approval. The user may have data they want to preserve, or the DB may be shared with other work.

**Mechanism:** Subagents may attempt destructive operations to "start fresh" — this is a legitimate need, but it requires user consent. The user's denial of a DROP DATABASE command is not a blocker to work — it's a signal to use non-destructive alternatives (DELETE of test fixture rows, or asking the user to reset manually).

**Rule:** Before running any destructive DB command, ask the user. If denied, use non-destructive cleanup or wait for the user to reset manually.

**User correction received:** The subagent attempted `DROP DATABASE` without asking. The user denied it. The subagent then spent 30+ minutes on workarounds instead of asking the user to reset the DB manually or using non-destructive cleanup. The rule existed but the subagent treated it as a soft suggestion.

### Batch Related Micro-Tasks

When the user requests multiple small, related changes to the same file or class in sequence (e.g., normalize timezone, then time, then date_time, then country, then language — all in `hf-intent-parser.ts`), batch them into a SINGLE delegation rather than spawning a subagent per micro-task.

**Mechanism:** Each delegation has overhead (context loading, exploration, tool warm-up). Sequential micro-delegations make the user wait for each one individually. A single batched delegation lets the subagent see the full scope, avoid redundant file reads, and produce a coherent diff. The user's iterative refinement ("also do X", "now add Y") is a signal that more related work is coming — wait for the full set or explicitly ask if there's more before delegating.

**Rule:** If the user makes a second request on the same file within the same turn or immediately after the first completes, batch it with the first. If you've already dispatched and the user adds more, steer the running subagent with `action='steer'` + `message` rather than dispatching a new one.

### Provide Exact Commands When Asked

When the user asks "what is the exact command" or "how do I run X", provide the exact command — not general guidance, not a description of the steps, not a link to documentation.

**Mechanism:** The user wants to copy-paste and run. A paragraph explaining the testing strategy is not useful when they asked for the command. Give them the command, then optionally explain what it does.

**Rule:** If the user asks for a command, lead with the command. If they ask "how do I...", give the command first, then the explanation.

**Common commands for this repo:**

- Run all Go tests: `go test ./... -count=1 -timeout=5m`
- Run scoped Go tests: `cd apps/core && go test ./internal/... -count=1 -timeout=5m`
- Build: `go build ./...`
- Vet: `go vet ./...`
- Apply migrations: `go run ./cmd/migrate up` (or via psql if DSN parsing fails)

### External Crate / SDK API Verification

Subagents frequently assume crate APIs incorrectly — wrong import paths, non-existent methods, wrong argument counts. ALWAYS verify the actual crate API before writing code that depends on it:

1. Check the crate's `lib.rs` / `mod.rs` for module structure
2. Verify struct/enum/method signatures in the source
3. Run `cargo check` / `go vet` immediately after writing the code

**Mechanism:** The `openbao` Rust crate (v2.1.8) has `Client::new(url_string)` (not `Client::new(config)`), `client.transit(mount)` returns `Transit`, and Transit methods are `async`. The Go module path is `github.com/openbao/openbao/api/v2` — the `/api` suffix (without `/v2`) is a NON-EXISTENT PATH that will fail at build time. Subagents hallucinated `TransitClient`, `from_plaintext_bytes`, `with_token`, `allow_insecure_verification` — none of which exist. The cost is 23+ compilation errors that the subagent's summary falsely reports as "success."

**CRITICAL USER PREFERENCE:** Do NOT let subagents finish their task without ensuring that the code compiles. After every code-modifying delegation, run the build (`go build ./...`, `cargo check`, `npx tsc --noEmit`) and tests for the affected runtime BEFORE reporting the subagent's completion to the user. Do NOT trust the subagent's self-reported "success" — verify independently.

**Rule:** After a subagent writes code against an external crate, spot-check the import paths and method names against the crate's actual source BEFORE reporting completion. A 30-second grep of the crate source saves an hour of debugging.

### HashiCorp Vault License Rejection

HashiCorp Vault (and its Go SDK `github.com/hashicorp/vault/api`) is rejected per license docs. Use OpenBao (`github.com/openbao/openbao/api/v2`) instead. OpenBao is the MPL-2.0 fork and is API-compatible.

**CRITICAL PATH NOTE:** The path `github.com/openbao/openbao/api` (without `/v2`) does NOT exist. Only `/api/v2` is valid. Subagents that accidentally download `hashicorp/vault/api` must have it removed via `go mod tidy` and replaced with the OpenBao fork.

**Mechanism:** HashiCorp switched to BSL-1.1 in 2024. The user requires OSS-friendly licensing — see `docs/architecture/license-policy.md`. OpenBao maintains API compatibility, so code written for Vault's SDK works unchanged with OpenBao's fork.

### Runtime Ownership: Gateway vs Core for HTTP APIs

**Gateway is the public-facing API.** REST controllers live in `apps/gateway/src/` (TypeScript/NestJS), NOT in core. Core's Fiber HTTP server is for health probes (`/readyz`, `/livez`) and internal endpoints only.

**Gateway pattern:**

- `@Controller('v1/<resource>')` prefixed with `/api` (see `main.ts` global prefix)
- Thin controllers: validation → delegate to service → return JSON
- Services call core via gRPC (proto-generated TS stubs)
- Admin-only: require org:admin or platform:admin role (same as auth middleware)
- Tenant-scoped: extract tenant from JWT (same as tenant-journey)

**Core pattern:**

- gRPC services for inter-runtime communication
- Fiber HTTP for health/readiness probes only
- Never adds public REST endpoints — those go in the gateway

**User correction received:** Designed audit REST API handlers in core's Fiber server. Corrected — gateway is the public-facing API. Core HTTP is for probing only. REST controllers (like `AuthController`, `TenantJourneyController`) live in `apps/gateway/src/`.

**Rule:** When a ticket specifies a REST API endpoint, the implementation goes in `apps/gateway/src/`, not `apps/core/internal/server/`. Core exposes gRPC services; the gateway wraps them in REST.

Core owns key lifecycle management (TRK generation, rotation, destruction, DEK wrap/unwrap). Signal is a compute runtime with read-only access to OpenBao Transit. Signal requests encryption/decryption from Core via gRPC — it does not mount Transit or manage keys directly.

**Mechanism:** Core is the tenant authority — it provisions tenants, mounts Transit, generates keys. Signal is a worker that processes data. Putting key lifecycle in Signal violates separation of concerns and creates a blast-radius problem: a compromised Signal pod could destroy tenant keys.

**Exception:** Signal may have a read-only Transit client for decrypting data it processes locally (e.g., PAKE verification). This client can decrypt and verify HMACs but cannot create, rotate, or delete keys.

### External URL Verification

Always verify external URLs (HuggingFace, CDN, API endpoints) with `curl -sI` before committing them to code. Don't assume repo paths or file names exist.

**Mechanism:** HF repo names, file paths, and model variants are non-obvious (e.g., `Xenova/Qwen3.5-0.8B-GGUF` doesn't exist, `unsloth/Qwen3.5-0.8B-GGUF` has no tokenizer.json). A 401/404 at runtime wastes a full session. Verify both tokenizer and weight URLs independently.

### Inference Engine Architecture Compatibility

When using a Rust inference engine (e.g., candle), verify the model architecture matches the engine's supported architectures. Qwen3 and Qwen3.5 have different metadata keys and layer structures.

**Mechanism:** candle-transformers 0.11.0 only supports `model_type: "qwen3"`. Qwen3.5 uses `model_type: "qwen3_5"` with different tensor names (e.g., `attn_output_gate`, linear-attention layers). Loading an unsupported arch fails with metadata lookup errors like `cannot find qwen3.attention.head_count in metadata`.

### Web Worker + wasm-pack URL Resolution

`wasm-pack --target web` output uses `import.meta.url` to resolve the `.wasm` blob. This breaks inside module workers because `import.meta.url` resolves to a blob URL, not the real file path.

**Mechanism:** Module workers run from blob URLs. `new URL('parser_bg.wasm', import.meta.url)` inside a worker produces an invalid blob URL. Fix by either (a) copying the `.wasm` to `public/` and passing an explicit absolute URL to `pkg.default()`, or (b) configuring the bundler to emit the wasm as a static asset and reference it by known URL.

### Silent Synchronous Generate Loops in WASM

When a Rust/WASM module logs model loading but produces no output, the culprit is usually a long-running synchronous loop (e.g., token-by-token generation) with zero progress logging. The load logs fire; then silence — because the loop is either still computing (minutes on wasm32 CPU) or has errored silently and been caught by a caller-side fallback.

**Mechanism:** wasm32 is single-threaded with no native threading. A synchronous `for _ in 0..max_tokens` loop runs to completion or EOS without yielding. No `console_log!` inside the loop means the UI shows nothing. If the loop throws (e.g., JSON extraction fails), a `catch` in the TS caller silently falls back — user sees a generic warning, not the underlying error.

**Fix pattern:** (1) Add `console_log!` progress every N iterations inside long-running loops. (2) Bound the loop (`max_tokens` default to 64, not 256). (3) Add stage-level logging — before/after each pipeline stage. (4) Add a timeout to the worker RPC (e.g., 30s) so the promise rejects instead of hanging forever. (5) Never let caller-side `catch` swallow errors silently — always log or surface.

### Native-First Testing for Rust→WASM Crates

When verifying a Rust crate that compiles to wasm (parser, signal, etc.), write integration tests as native Rust tests in the same crate first — not as Jest/wasm/TS integration tests. Native tests run the identical core logic without the wasm-pack + Node + worker + bundler bridge, and errors surface at model-load time rather than after silent caller-side fallbacks.

**Mechanism:** The wasm→JS→worker→caller chain adds multiple silent-failure layers: wasm module loads but the worker thread is silent; model loading logs fire but the generate loop is silent; if parse() throws, the TS caller catches and falls back to lexical with only a console.warn. A native `cargo test` runs the same `Model::load_from_bytes()` + `Model::parse()` code path directly — model architecture mismatches, missing metadata keys, and load failures surface immediately as test failures with full stack traces instead of disappearing into a lexical fallback.

```
Native test:  cargo test -p parser --test parse_integration   → fails with: cannot find qwen3.attention.head_count
Wasm+TS test: npx jest wasm-parser.integration             → silent fallback, no vector, no error
```

**Rule:** Verify core logic (model load, parse, vector output) with native Rust tests. Add TS wiring tests (stubbed pkg) for the loader/worker integration layer. Only attempt real-wasm browser tests after both pass.

### WASM Bundle Size Debug Builds

A `wasm-pack build` without `--release` produces a debug build with symbols and unoptimized code that can be 20-30x larger than the release build (e.g., 164M vs 4.5M). Always check `ls -lh pkg/parser_bg.wasm` after building and rebuild with `--release` if size matters.

**Mechanism:** Debug builds include wasm debug symbols, retains full symbol tables, and skip `wasm-opt` size passes. The `.wasm` shipped in `pkg/` may silently be a debug artifact if the build command omits `--release`.

### Client-Side Inference Architecture Tradeoffs

For privacy-focused products where raw user text (queries containing PII, medical info, location) must never leave the device, client-side inference is the correct architecture — not an artifact of earlier decisions. Sending filtered text to a server still reveals user intent (what they're searching for), which is sensitive data.

When evaluating model swaps for browser inference, the constraint chain is: (1) model architecture must match the inference engine's supported architectures, (2) model size must be tolerable for browser download + wasm instantiation (≈380MB is the practical ceiling), (3) extraction quality must be validated natively before committing to wasm.

**Engines tested:**

- Candle: supports Qwen3, Llama, Mistral, Phi (via mixformer). CPU-only in wasm. Proven extraction quality with Qwen3-0.6B.
- FlareLLM: WASM-first, WebGPU-accelerated, progressive load. Supports Llama, Qwen2, Mistral, Phi-3, Gemma 2. NOT Qwen3. Qwen2-0.5B produced garbage output (tokenizer/chat-template bug) — do not retry without upstream fix.
- Transformers.js + ONNX Runtime Web: WebGPU support. Would require full TS rewrite.

**Models tested for extraction quality:**

- Qwen3-0.6B Q4_K_M: 379MB, works, extraction quality proven
- SmolLM2-135M Q4_K_M: 100MB, fails — copies few-shot example values instead of extracting intent
- Qwen2-0.5B Q4_K_M via FlareLLM: 380MB, garbage output (engine bug, not model)

**Native-first validation pattern** (avoids wasm bridge fragility when testing new models): write a stripped-down copy of upstream m.rs in `apps/parser/tests/` that loads the model via `include_bytes!`, runs the real generate loop, and reports extraction quality. See the nx-workflow skill for the full pattern.

### NestJS CORS Ordering

Preflight OPTIONS requests must receive CORS headers before any auth middleware rejects them. `app.enableCors()` placement alone is not enough — use explicit `app.use(cors(...))` before `app.use(AuthMiddleware)` so the CORS middleware runs first. Skipping OPTIONS inside auth middleware is incorrect; the fix is ordering, not bypass.

**Mechanism:** NestJS executes middleware in registration order. A custom auth middleware that rejects OPTIONS runs before `enableCors()` can emit `Access-Control-Allow-Origin` headers. The browser blocks the preflight before it ever reaches the route handler.

### Public Route Exemption via Metadata

Public auth endpoints must be exempted from bearer-token enforcement using `@Public()` metadata (decorator + `Reflector` check), not hardcoded path arrays in middleware.

**Mechanism:** Hardcoded path arrays duplicate routing knowledge, drift when routes change, and don't compose with route guards. `SetMetadata('public', true)` on the handler plus `reflector.get('public', handler)` in middleware is the NestJS-native pattern — it stays with the route as it moves, and composes with guards.

### Armed-Mode Auth is RS256-Only

When `CSPRNG_MINT_TRANSIT=1`, `verifyBearerViaValkey` must not accept `jwtSecret` and must not include HS256 fallback logic. HS256 fallback exists only in unarmed mode (`CSPRNG_MINT_TRANSIT !== '1'`) outside the Valkey verification path.

**Mechanism:** The point of the pubkey-verification ticket is to verify JWTs against Valkey's `core:pubkey` (RS256). Requiring a shared secret inside the same function reintroduces the very trust-on-first-use pattern the ticket removes. Fail-closed means Valkey failure → 401, not "try HS256 instead."

### Foreign Ticket Defects Are Not Your Lane

When a gate or subagent surfaces a defect in another ticket's file, dispatch a repair lane to the owning agent. Do not fix it yourself, and do not let it block your commit by trying to repair it in-line.

**Mechanism:** Corpus-wide gates read the working tree, so a foreign finding blocks your commit. But repairing the foreign file yourself violates role separation and may conflict with the owner's in-flight work. The correct sequence: record the finding, dispatch repair to the owner, and either wait or commit your green slice scoped to your own paths.

### Irreconcilable Interleave: Do Not Fix From the Main Lane

When a subagent has uncommitted changes on a path and the main lane commits on the same path, the result is an irreconcilable interleave. The main lane must NOT continue editing those files directly.

**Rule:** When you detect this state:

1. Record the interleave as a blocker in the ticket's decision log (date, paths, subagent id, commit SHA).
2. Stop the subagent with `action='stop'`.
3. Do NOT touch the contested files again from the main lane.
4. Re-dispatch the owning lane (the same subagent or a fresh one) to resolve the interleave itself.
5. Update the ticket's `## Verification` with the state and evidence; commit the doc update separately.

**Mechanism:** A commit that sweeps another lane's uncommitted work is the exact hazard the concurrency protocol names. Fixing the broken intermediate state from the main lane absorbs foreign work into your commit and obscures ownership. The lane that made the change must repair it; the Supervisor's job is to record the blocker and re-dispatch, not to be the doer.

**Pitfall — Steering is not enough once a commit has landed:** If the main lane already committed on the contested path, steering the running subagent to "make the merge" puts the subagent in the position of resolving a conflict it did not create. The cleaner recovery is stop → re-dispatch with full context, including the commit SHA and the exact diff the subagent must integrate against.

## Quick Reference

| Step         | Action                        | Tool                                                  |
| ------------ | ----------------------------- | ----------------------------------------------------- |
| Ticket check | Search docs/tickets/          | `search_files`                                        |
| Delegate     | Spawn subagent                | `delegate_task`                                       |
| QA: Test     | Run test suite                | `delegate_task` → `bunx jest`                         |
| QA: Lint     | Run static analysis           | `delegate_task` → `bunx prettier/eslint`              |
| Commit       | Atomic commit                 | `delegate_task` → `git`                               |
| Session      | Record work                   | `delegate_task` → append to `docs/sessions/`          |
| Scope check  | Verify changes                | `git diff --name-only` after delegation               |
| Spike        | Validate ML model replacement | `delegate_task` → research-analyst (time-boxed, 2-3h) |

## Reference

- `references/pii-at-rest-architecture.md` — two-tier encryption model, blind index construction, RLS enforcement, runtime ownership (Core vs Signal)
- `references/audit-signing.md` — audit signing via OpenBao Transit, tenant-scoped pattern, file layout
- `references/mockup-and-transit-idempotency.md` — mockup-grounding for card presentation; Transit mount vs idempotent key creation distinction

### File-Mutation Verifier Gates: Verify What Actually Landed

This repo uses a file-mutation verifier that reports each edited file as `verified:true` or `FAILED`. When the verifier flags 2 or more file edits as FAILED:

1. **Do NOT trust the subagent's consolidated report or the verifier's path suggestion as the source of truth.** The verifier's path may be a transcription artifact (e.g., an "ORDINATE" mangled directory name in the error). The verifier's _error message_ is a signal to investigate, not a verdict.
2. **Verify the actual state** with `git status --short -- <paths>` and `git diff HEAD -- <paths>` (or `read_file` for the exact current content of each file).
3. **Only then** decide whether the patch needs re-applying, was never applied, or was already superseded.

**Rule:** A file-mutation verifier's `FAILED` status means "investigate before quitting" — not "this work failed." Check `git status` and `git diff` before re-dispatching, re-applying a patch, or declaring the subagent's result. A subagent's consolidated report contradicts the real tree only when the real tree contradicts it, and you cannot see that contradiction from the report alone.

**Mechanism:** A verifier error message quoting a mangled path (a directory name transposed, a stale symlink target) is a transcription artifact; the real failure may be a patch-context mismatch, an indentation drift, or a missing file. Trusting the verifier's path without `git status`/diff leaves the real defect hidden and may cause a correct change to be re-applied to a wrong file.

### Re-Run the Two Pre-Flight Lanes After the Fix Set Lands

When the pre-flight review returns HOLD with a numbered fix set, the fix lane implements the fixes. **Do not record ACCEPT and do not promote the ticket on faith.** Re-dispatch the same two read-only lanes (technical + lifecycle) for a re-run, execute every AC pass bar again, and only record the ACCEPT verdict and promote the ticket once green. The re-run is a distinct step in the promotion loop — it is not the same as the original pre-flight pass.

**Rule:** A HOLD verdict resets the loop; the fix set is the input. The ACCEPT verdict must come from a fresh re-run of both lanes after the fix set is applied, verified with executed commands, not from the fix lane's self-report.

Always dispatch parallel independent work:

```python
delegate_task(tasks=[
    {"goal": "...", "context": "..."},
    {"goal": "...", "context": "..."},
])
```

For QA gates, dispatch testing and linting in parallel:

```python
delegate_task(tasks=[
    {"goal": "Run test suite", "context": "cd apps/web && bunx jest path/to/spec.ts"},
    {"goal": "Run prettier check", "context": "bunx prettier --check path/to/file.ts"},
])
```
