<!-- nx configuration start-->
<!-- Leave the start & end comments to automatically receive updates. -->

# General Guidelines for working with Nx

See [house rules](../docs/house-rules.md) for forbidden rules and operating principles.

> **Source of truth.** AGENTS.md, house-rules.md, and dos-and-donts.md are canonical. All agent behavior must follow these documents. When practice diverges, update these docs first.

> **MUST READ BEFORE ANY WORK:** Read `docs/house-rules.md` and `docs/dos-and-donts.md` in full before starting any task. These files are not auto-loaded — the agent must read them explicitly. Failure to read them is an execution failure, not a knowledge gap.

- For navigating/exploring the workspace, invoke the `nx-workspace` skill first - it has patterns for querying projects, targets, and dependencies
- When running tasks (for example build, lint, test, e2e, etc.), always prefer running the task through `nx` (i.e. `nx run`, `nx run-many`, `nx affected`) instead of using the underlying tooling directly
- **Bun is the canonical package manager (user ruling 2026-11-17).** Prefix nx commands with `bunx`/`bun x` (e.g., `bunx nx build`, `bunx nx affected`) - never the globally installed CLI; run package tasks with `bun`/`bunx`, not `npm`/`pnpm`/`yarn`; `bun.lock` is the canonical lockfile. (Pre-existing `package-lock.json` residue is transitional; its removal is a separate sweep, not a drive-by.)
- You have access to the Nx MCP server and its tools, use them to help the user
- For Nx plugin best practices, check `node_modules/@nx/<plugin>/PLUGIN.md`. Not all plugins have this file - proceed without it if unavailable.
- NEVER guess CLI flags - always check nx_docs or `--help` first when unsure
- **Repo spelling — US English.** All prose, comments, identifiers, error strings, ticket/ADR/architectural narrative, commit messages, and JSON values use **US English**: `catalog` not `catalogue`; `color` not `colour`; `behavior` not `behaviour`; `organization` not `organisation`; `center` not `centre`; `enrol` → `enroll`; `practise` → `practice`; `licence` → `license`. Do not introduce British spellings into any new or revised byte at this HEAD or thereafter. Pre-existing bytes that already carry British spelling are retained byte-identically (they are landed evidence); a rewrite pass, if any, rides its own authorized commit, never a drive-by correction. (User ruling 2026-11-17.)

## Scaffolding & Generators

- For scaffolding tasks (creating apps, libs, project structure, setup), ALWAYS invoke the `nx-generate` skill FIRST before exploring or calling MCP tools

## When to use nx_docs

- USE for: advanced config options, unfamiliar flags, migration guides, plugin configuration, edge cases
- DON'T USE for: basic generator syntax (`nx g @nx/react:app`), standard commands, things you already know
- The `nx-generate` skill handles generator discovery internally - don't call nx_docs just to look up generator syntax

<!-- nx configuration end-->

## Test database venues — USE THESE, do not improvise

A dedicated scratch Postgres **already exists** for test work. **Do not create your own venue, role, or database for tests** — use this one, and you cannot collide with a parallel lane.

| What                      | Value                                                                             |
| ------------------------- | --------------------------------------------------------------------------------- |
| DSN                       | `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` |
| Role / database           | `csprngtest_app` / `csprngtest`                                                   |
| Env var for the RLS suite | `CSPRNG_RLS_TEST_DATABASE_URL`                                                    |
| Tilt resource             | `pgtest` (port-forward `15432`)                                                   |
| Protections               | `NOSUPERUSER` + `NOBYPASSRLS` — asserted by the RLS suite                         |

- **Port 15432, never 5432.** 5432 is the _durable_ cluster. Pointing an isolation test at it asserts nothing, because PostgreSQL never evaluates an RLS policy for a superuser or `BYPASSRLS` role.
- **It is disposable.** Its data is a pod-scoped `emptyDir` (`infrastructure/kustomize/infra/pgtest/pgtest.yaml:110`), so recreating the pod is the reset button and wipes everything. Never keep anything there you would miss.
- **Probe 15432 before concluding the venue is down.** A closed port normally means the pod is not scheduled, not that the venue does not exist.
- **`schema_migrations` has columns `id`, `name`, `group_id`, `migrated_at`** — there is **no** `version` column.
- **Name trap:** role `csprngtest_app` _also_ names the nx-gate venue built by `apps/core/scripts/provision-rls-venue.sh` (database `csprngtest_app`, shared cluster 5432). Same role name, different database and port — check the **port**, not the role.
- **`cmd/migrate` cannot apply the chain on this cluster** (every database reports `SQL_ASCII`; the driver refuses `client_encoding != UTF8`). Use the venue lane's own wiring. Do not "fix" cluster encoding as a side quest.
- Need a _dedicated_ database on the durable cluster? `provision-rls-venue.sh` is the sanctioned path — use it with a unique `CSPRNG_RLS_TEST_ROLE`/`CSPRNG_RLS_TEST_DATABASE`, and clean up after.

Full detail: `docs/house-rules.md` → "Test database venues".

## Supervisor

The Supervisor only tackles a task when:

1. **No appropriate agent exists** for that domain
2. **Explicit/direct instruction** from the user
3. **General tasks** that span multiple domains or are cross-cutting

Otherwise, the Supervisor **delegates** to the appropriate specialized agent.

## Available agents (all available for delegation)

### Specialist agents

| Agent                 | Domain        | Use for                                                                                                                     |
| --------------------- | ------------- | --------------------------------------------------------------------------------------------------------------------------- |
| `architect`           | Architecture  | Module boundaries, ADRs, cross-team contracts, structural decisions                                                         |
| `product`             | Product       | Product facts, vocabulary, policies, numbers; blocked product decisions                                                     |
| `security`            | Security      | Threat-models, auth reviews, vulnerability fixes, hardening                                                                 |
| `performance`         | Performance   | Budgets, profiling, Core Web Vitals, optimization                                                                           |
| `ci-monitor-subagent` | CI            | Fetch CI status, self-healing fixes, monitor-ci commands                                                                    |
| `research-analyst`    | Research      | Research spikes, benchmarks, CVE repro, evidence gathering                                                                  |
| `research-doc`        | Research docs | Tech-radar entries, CVE advisories, practice guides                                                                         |
| `ui-ux-design`        | UI/UX design  | Flows, wireframes-in-words, interaction specs; user journeys, layout, usability                                             |
| `legal`               | Legal review  | Corpus compliance certification: refund sentences, notice copy, T+90 sign-off contract, erasure-mechanism legal sufficiency |

### Backend agents

| Agent             | Domain          | Use for                                                                     |
| ----------------- | --------------- | --------------------------------------------------------------------------- |
| `backend-dev`     | Backend         | Next.js Route Handlers, Server Actions, services under apps/web/src/app/api |
| `backend-lead`    | Backend         | Work breakdown, API contracts, review                                       |
| `backend-qa`      | Backend QA      | Tests APIs with Jest, contract tests, negative cases                        |
| `backend-testing` | Backend testing | Runs backend suites, gates code-change tickets on green                     |
| `backend-doc`     | Backend docs    | ADRs, API references, runbooks                                              |
| `backend-auth`    | Backend auth    | Sessions, OAuth/OIDC, cookies, CSRF, access control                         |
| `backend-api`     | Backend API     | Route handlers, validation, error envelopes                                 |

### Frontend agents

| Agent              | Domain           | Use for                                                            |
| ------------------ | ---------------- | ------------------------------------------------------------------ |
| `frontend-dev`     | Frontend         | App Router pages, components, data fetching under apps/web/src/app |
| `frontend-lead`    | Frontend         | Work breakdown, App Router patterns, review                        |
| `frontend-qa`      | Frontend QA      | Tests UI with Jest and Playwright, incl. a11y                      |
| `frontend-testing` | Frontend testing | Runs UI/e2e suites, gates code-change tickets on green             |
| `frontend-doc`     | Frontend docs    | Component docs, UX flows                                           |
| `frontend-nextjs`  | Next.js          | Pages, layouts, RSC, forms, caching                                |
| `frontend-styling` | Frontend styling | CSS Modules, design tokens, responsive UI                          |

### Database agents

| Agent                  | Domain        | Use for                                                |
| ---------------------- | ------------- | ------------------------------------------------------ |
| `database-lead`        | Database      | Schema strategy, migrations, data integrity            |
| `database-modeling`    | Data modeling | Entities, relations, constraints, seeds                |
| `database-performance` | Database perf | Indexing, query plans, N+1 elimination                 |
| `database-qa`          | Database QA   | Constraints, migrations, seeds, integrity verification |
| `database-doc`         | Database docs | Schemas, dictionaries, migration runbooks              |

### DevOps agents

| Agent           | Domain        | Use for                                          |
| --------------- | ------------- | ------------------------------------------------ |
| `devops-lead`   | DevOps        | CI/CD strategy, environments, release readiness  |
| `devops-ci`     | DevOps CI     | Affected pipelines, caching, flaky-test handling |
| `devops-deploy` | DevOps deploy | Docker, Next.js standalone output, env promotion |
| `devops-qa`     | DevOps QA     | Artifacts, smoke tests, rollback readiness       |
| `devops-doc`    | DevOps docs   | Environments, releases, incident runbooks        |

### Other agents

| Agent             | Domain        | Use for                                                          |
| ----------------- | ------------- | ---------------------------------------------------------------- |
| `project-manager` | PM            | Scoped plans, milestones, status; ticket index and creation      |
| `research-lead`   | Research lead | Research assignments, tech radar, CVE triage, practices/patterns |
| `research-qa`     | Research QA   | Source quality, repro, severity accuracy                         |

## Ticket-first workflow (all agents must follow)

- **Ticket first:** before starting work, check `docs/tickets/` for an existing ticket. If the task is a new feature, long-running, needs more research, has broad scope, or is a patch / bug fix / documentation change, a ticket MUST exist first — create one from `docs/tickets/TEMPLATE.md` (filename: `TKT-NNN-<short-slug>.md`, NNN = zero-padded ticket number, e.g. `TKT-004-crypto-layers-doc.md`) if none does.
- **Ticket template reference (user directive 2026-10-14):** every ticket file carries an HTML comment pointing at `docs/tickets/TEMPLATE.md` as its structure source, so any landing agent finds the format rules without hunting. New tickets carry it from the cut; existing tickets picked up for implementation from 2026-10-14 onward gain it in the same change as the first implementation act (added before that change commits). Standard form: `<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->`
- **Migration policy first:** before starting work on any ticket, read `docs/architecture/migration-policy.md`. If the ticket touches schema, models, or migrations, its Go-first rules are binding (Bun models → register in `PublicModels()`/`TenantModels()` → `migrate diff` SQL → model + SQL in the same commit; never hand-written SQL for dev; RLS policies in Go).
- **Ticket quality:** tickets must be detailed. The responsible agent must record every material decision in the ticket's Decision log WITH the reasoning behind it — a decision without reasoning is incomplete.
- **Ticket priority:** every ticket carries a `- **Priority:** P0..P10` level (P0 highest, P10 lowest). It orders selection among open work — it never overrides a ticket's acceptance criteria, the QA gate, or a recorded blocker. Tickets numbered below 200 predate the directive and are grandfathered: no `Priority:` line, and their absence does not mean P10.
- **Decision logs are append-only:** record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row that names what it replaces. The session-log immutability rule below applies to decision logs wherever context fits (append-only, chronological, exact dates, corrections by addition).
- **Exceptions (no ticket needed):** only when the user instructs the Supervisor directly to just do it, or the task is so trivial (single small edit, no research, no scope questions) that a ticket adds nothing.
- **Ticket index ownership:** the PM agent owns `docs/tickets/README.md` — maintains accuracy, statuses, and sequencing. The index is updated whenever a ticket opens, changes status, or closes. **Ticket number uniqueness is enforced by `scripts/gate-ticket-uniqueness.mjs`** (wired into `.husky/pre-commit`): asserts every `TKT-NNN` numeric ID maps to exactly one non-lettered file. Lettered subtickets (`TKT-125a`, `TKT-125b`, …) are excluded — they are children of a parent and share its numeric ID by design.
- **Session end:** when a work session ends, write to `docs/sessions/` using the recording date as the filename (`YYYY-MM-DD.md`). If work crosses midnight, it is recorded under the date it completes, not the date it started. All sessions within the same day go into that SAME file — if it already exists, APPEND a new timestamped section (`## YYYY-MM-DDTHH:MM:SS±HH:MM — <session topic>`, RFC 3339 in the user's local system time, e.g. `## 2026-09-05T18:37:00+08:00 — <topic>`) instead of creating another file. Session logs are immutable and append-only: write each section as work completes, stamped with the exact local system clock time at the moment of writing — never estimated, never backdated, never reconstructed. To record past work, stamp now and state the event times in the section body. Never edit, reorder, or reword an existing section, never insert a section out of order. Corrections to the log itself (including misordered or erroneous sections) go in a NEW appended section, never in a rewrite. Long-running or phased work logs each significant increment of progress as its own section when that increment completes — never one big log at the very end. Pre-rule `(est.)` stamps stand as disclosed and are never silently corrected. Include: tickets touched, decisions made (with reasoning), verification evidence, and open follow-ups. **FORMAT vs CONTENT (user ruling 2026-10-05, TKT-221): where the format of an existing log entry is violated — a wrong or out-of-order timestamp, a duplicate stamp, a malformed section — `docs/house-rules.md:36` governs and this paragraph yields: the owner corrects it immediately IN PLACE, preserving its content byte-for-byte, and appends an action line naming the file, each entry moved, and the content-preservation proof. Corrections to CONTENT remain as stated above: a new appended section, never a rewrite.** **COVERAGE (user ruling 2026-10-05, TKT-222): the Supervisor owns session-log COVERAGE — who logs what. Every delegation brief names the session section the slice owes, and a slice that closes with no section is an INCOMPLETE DELEGATION, not a lane omission. Each agent still writes its own section; the Supervisor supplies a missing one only as the recorded exception it is. The doc-integrity gate owns session FORMAT and ORDERING (S1-S3) and probes coverage (reports, never blocks on historical commits).** **Session stamp ordering and future-sanity are enforced by `scripts/gate-session-stamp-order.mjs` and `scripts/gate-session-stamp-future.mjs`** (both wired into `.husky/pre-commit`): the first asserts every `## YYYY-MM-DDTHH:MM:SS±HH:MM —` heading stamp is in non-decreasing chronological order within each session file; the second asserts no stamp is AHEAD of the local system clock (the one shape of non-exact stamp the order check cannot see — a future stamp in ascending position is "ordered"). Run them manually before appending: `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs`. **The FILENAME is enforced by `scripts/gate-session-filename.mjs`** (also wired into `.husky/pre-commit`): a session file is named with **exactly one canonical date and nothing else** — `2026-10-14.md` is valid, `2026-10-24abcd.md` is **forbidden** (extra characters appended to the date are not permitted). The gate asserts the SHAPE, not the value: the file is dated by the day its work completes, so a past session file is appended to, not renamed.
- **ADRs:** architecture decision records live under `docs/adr/` as `ADR-NNN-<short-topic>.md` (NNN = zero-padded, sequential, e.g. `ADR-001-e2ee-key-hierarchy.md`). Lifecycle `draft` → `reviewed` → `accepted` (user-only) or `closed`; `pending`/`in-review` are retired. **Review loop (user directive 2026-10-02):** after drafting, submit the ADR to the reviewing agents its tags name (`security` for any `security`/`crypto` tag, `architect` for structural, the team lead for its own domain; the authoring agent may not be the sole reviewer of its own ADR), address every requested change immediately and resubmit until the reviewers return ACCEPT, then promote to `reviewed` and record the dated verdicts — and only then prompt the user for final acceptance. No agent may set `accepted`. **ADR authorship (user directive 2026-11-20, standing, prospective):** ADR authoring — cutting drafts, folding review findings, recording verdicts, and by-addition amendments — belongs to the `architect` lane, which is the ADR's author and is never a reviewer of its own ADR. The Supervisor does not author ADRs; it delegates authoring to the architect and owns only orchestration (dispatch, verdict routing, and the user-acceptance prompt). Past ADRs authored before this ruling stand as landed history. The ticket must link its ADR and record the acceptance; only `accepted` unlocks implementation tickets. **Review rubric (user directive 2026-10-22):** the ADR review has a PASS BAR, not just a stopping rule — `docs/adr/README.md` → _The review rubric and the round cap_. Six criteria: **A Context** (is each tree-state reason **CITED from the record** — a ticket, an ADR, a migration — rather than re-derived?), **B Goal**, **C Substance** (each rule correct, **reachable** (a carrier exists) and **expressible** (a seam can carry it)), **D Alternatives**, **E Deferred**, **F Exposure** (fail-closed); the ticket rubric's `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F` scale with **`B−` as the floor** (a bare letter with no per-criterion findings is not a grade). **THE ROUND CAP IS 10 AND IT IS HARD**: an ADR that has not reached ACCEPT within 10 rounds does **not** get another round and is **not** promoted — the author records the class ledger and escalates to the user. **Every round files its findings under a class** — `DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE` — so a long loop is **DIAGNOSED** rather than endured; a round dominated by `PROPAGATE`/`MECHANIC`/`STALE` means the propagation is MANUAL, and the fix is the script that would have caught it (build it, run it, then resubmit) — not another round. The rubric's **mechanical** half is enforced by `scripts/gate-adr-review-integrity.mjs` (every bar's carrier resolves, every bound ticket's acceptance bars are real, every in-loop ADR is graded and ledged); the **graded** half is a review verdict, never a gate finding.
  Architecture docs (`docs/architecture/`) are design/spec-only: no status, no acceptance gate, and nothing binding on implementation without an ADR or ticket.
- **Commit ownership:** the agent that made a code change owns committing it — atomically (one logical change per commit) and scoped (narrowest conventional scope + ticket scope, message `<type>(<scope>): <subject>` with body `Refs: TKT-NNN`). Repo-wide/general commits with no slice owner (baseline adoptions, cross-cutting sweeps) are owned by the Supervisor. Commit only after that slice's gates pass (QA/testing green) — and commit then, on your own initiative, without waiting to be asked (see [Concurrency and autonomous atomic commits](#concurrency-and-autonomous-atomic-commits-all-agents-must-follow)); never commit another agent's scope, never batch unrelated units, never push.
- **Draft-ticket pre-flight (user directive 2026-10-11, standing):** before any draft ticket is picked up (promoted, dispatched, or implementation started), the promotion review-loop runs FIRST as pre-flight checks — the two read-only lanes, every AC pass bar executed, fix → re-review until ACCEPT, **maximum 10 passes**. If all 10 passes reject, the ticket is **closed permanently** with the rejection reasoning recorded in its decision log and the index mirrored. No dev lane is dispatched against a draft ticket that has not cleared this loop, and a draft ticket whose ACs are not mechanically checkable is not dispatched at all until they are. The full procedure lives in the Hermes skill tree (`.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md`); the 36 `.opencode/agents/*.md` briefs carry the short clause marked `rule:draft-ticket-preflight` pointing here (ticket `TKT-258`).
- **Draft→open auto-promotion (user directive 2026-11-14, standing):** when the pre-flight returns ACCEPT on **both** halves at the same HEAD, the ticket flips `Status: draft → open` in the same change as the flip record — no separate dispatch instruction is required for the flip itself; the README index row (and any family build-slice map row with a status cell) flips with it in the same commit. What this does NOT change: the flip does **not** authorise the implementation lane — dispatch remains the user's explicit ruling at that HEAD; ADR `reviewed → accepted` remains user-only and untouched; ACs stay unticked; the flip does not substitute for the re-read after any later fold (both halves re-read at the new HEAD or the flip does not hold).

### QA gate workflow (all agents must follow)

Every code-change ticket follows this sequence before marking done:

1. **Dev** writes code changes
2. **Testing agent** runs test suite with coverage
   ```bash
   go test ./... -coverprofile=coverage.out
   go tool cover -func=coverage.out   # review coverage
   ```
3. **QA** runs static analysis
   ```bash
   go vet ./...
   ```
4. **Team lead performs the QA-stage code review (user directive 2026-10-26)** — never the implementer, never the dev agent
   The delivered code is graded on **seven criteria** — A Quality, B Pragmatic, C Secure, D Production-grade, E Testability, F Goal & Scope conformance, G Hygiene & currency. **`A` is the minimum pass bar**: `A` and `A+` pass, `A−` and below **FAIL** (REQUESTED-CHANGES or REJECTED) and the ticket does not close. The verdict carries the grade, the per-criterion findings that set it (each with its executed evidence — `file:line`, command output), and the reasoning. The review does not start while anything in the ticket's paths is uncommitted, or any file in scope is committed without this ticket's own `Refs:` footer, or the toolchain is dirty for the touched paths. Full protocol: `docs/house-rules.md` → "QA-stage code review".
5. **devops-qa** runs the documentation-integrity gate — the **final** gate, and read-only
   ```bash
   node scripts/gate-doc-integrity.mjs
   ```
   Exit `0` = no REGRESSION-class finding · `1` = at least one (blocks) · `2` = usage error (blocks).
6. **Done** only if tests pass AND `go vet` reports no issues AND the code review graded `A`/`A+` AND the doc-integrity gate exits `0`.

- **QA/review also grades the ticket's implementation-detail quality** (user directive 2026-10-15): whether the ticket's `## Implementation details` are sufficient to implement without inventing contract decisions, whether its stated scope boundaries are true of the tree, and whether the ACs and the stated details agree. The pre-commit `gate-ticket-scope-clarity.mjs` is a structural floor only (section present, non-placeholder) — it never substitutes for the grading. **Scale:** A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F; **B− is the lowest acceptable grade** — B− and above accept the ticket, anything below B− is **rejected / request-changes**. The reviewer must audit the resulting grade: the verdict carries the grade plus the per-criterion findings and evidence that set it — a bare letter with no basis is not a grade.
- **No QA = not done.** A ticket with unchecked ACs or failing QA stays `in-progress`.
- **QA gates the commit.** Never commit code that fails `go vet`.
- **The doc-integrity gate is the last gate and it never writes.** It verifies that log history is intact and consistent (session-heading conformance, stamp ordering, decision-log table continuity and escape-aware cell counts) and that ticket lifecycle is sound (status present and in-vocabulary, index row resolves, no orphan ticket, agents-in-lifecycle field, acceptance-criteria section, decision log, priority-or-grandfathered, audit section). It reports three classes and **only REGRESSION blocks**: REGRESSION (blocks) · HISTORICAL-DISCLOSED (reported, never rewritten — including pre-rule `(est.)` session stamps, which the append-only rule protects) · PLACEHOLDER (template text, not a defect). It has no `--fix`, refuses to write anywhere under `docs/`, and must never be used to normalise history — a gate that rewrites the log is worse than no gate. Source of truth for the rule: `docs/house-rules.md` → "Documentation Integrity Gate".
- **Pipeline order is load-bearing.** dev → test → QA → **code review** → **doc integrity** → close. The code review sits after the static checks (the reviewer grades code that already builds) and before the doc-integrity gate, so the gate's `L8` check reads an `## Audit` row the review has filed; the doc-integrity gate runs last so it audits tickets, decisions, and log sections that the earlier steps produced.
- **A `done` ticket carries the code-review grade.** A `## Audit` row with a `-lead` owner and a `grade A`/`grade A+` token is required for closure; `scripts/gate-doc-integrity.mjs` check `L8` reports a REGRESSION without it and blocks. `done` tickets created before 2026-10-26 are grandfathered and reported as an aggregate count.
- **Bugfix tickets are narrow, and above 5 lines they are reviewed** (user directive 2026-10-26). A `fix` ticket touches only the defective code path — no drive-by refactors, no opportunistic features, no reformatting of untouched lines. A fix whose production-code change is **5 lines or fewer** may close on the narrow path (tests + static + doc-integrity) without the QA-stage code review; **more than 5 lines** takes the full review (`A` floor, team lead, `## Audit`, `L8`). Count with `git diff --numstat` over production paths, excluding tests, docs, migrations, generated code, lockfiles and formatting-only changes — the count includes added **and** removed lines (so "5" is about 2–3 lines rewritten) and is counted **per ticket, not per commit**, so splitting a fix across small commits does not earn the exemption; ambiguity counts as more than 5. **Any size** touching auth/authz, crypto or key handling, tenant isolation / RLS, schema or migrations, a PII path, concurrency or locking, resource limits (timeouts/pool/buffer/retry sizes), serialization or a wire format, or cache invalidation takes the full review regardless. A fix that makes the reproduction pass while the cause survives is a **symptom patch — a `C` under `F` at best, regardless of size**. The ticket MUST record the exact reproduction steps (expected vs actual, and where it reproduces) and the fix (steps taken or the snippet, with `file:line`) in `## Reproduction` or `## Plan`.
- **A green doc-integrity gate is green by construction at adoption.** Every pre-existing lifecycle defect is pinned `HISTORICAL-DISCLOSED` via `GATE_ADOPTED_FROM`, so the gate's value from adoption forward is catching **new** drift, not re-reporting what is already disclosed. Read the totals line, not just the verdict.
- **Coverage gate:** Minimum 60% for `internal/` packages. cmd packages exempt (require integration tests).
- **Role separation:** Dev writes code, testing agent runs tests. Different agents own different steps.
- **License-first:** before adopting any new tool, infra, or runtime, research its licensing first — it must be OSS-friendly or carry a recorded waiver. Source of truth: `docs/architecture/license-policy.md`.
- **Research evidence:** research findings must be written down with link references (source URLs) for every material claim — no bare assertions. Uncertain items ship tagged `verify`, never asserted.
- **Team lead owns ticket close:** the team lead must own closing tickets — verifying all ACs are met, all commits are made, and including commit SHAs for reference in the ticket. This creates a traceable link between the ticket and the code changes that resolved it.

## Concurrency and autonomous atomic commits (all agents must follow)

This repository has **one shared working tree, one shared index, and one shared set of ticket files**, and several lanes use them at the same time. The rules below are the protocol every agent follows in that tree. They extend the "Commit ownership" bullet above; they do not replace it, and nothing here relaxes the `### QA gate workflow` section.

- **Assume concurrency at all times.** Always assume at least one other lane is editing, staging, and committing in this tree. There is no such thing as "my files" in the working tree — there are only files in _my slice_ and files in _someone else's slice_. A dirty tree full of paths you did not create is the normal state, not an anomaly to tidy up.
- **Uncommitted work is the hazard.** Another lane's uncommitted work is what gets destroyed, misattributed, or absorbed into a commit that does not belong to it; your own uncommitted work is what an interleaved edit or a revert destroys. This is why the duty below is not a style preference.
- **Commit on your own initiative, without waiting for explicit instruction.** When your slice is complete and its gates are green, commit it. Do not wait to be asked, and do not hold a finished slice back "until the ticket is done". Exactly two conditions justify holding a complete, green slice, and both must be written into your ticket:
  1. **Blocked on a gate** — the slice is complete but a gate is red or unrun. Committing red is forbidden.
  2. **Blocked on an irreconcilable interleave** — another lane's change is entangled in the same lines and cannot be separated. Escalate it, per the interleave bullet below.
     Outside those two conditions the duty is absolute: a complete, gated slice sitting uncommitted in a shared tree is a defect you own.
- **Stage by explicit pathspec, never by blanket add.** These commands are forbidden here because every one of them reaches into other lanes' work: `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore .`, `git checkout -- .`, `git reset --hard`. Path-scoped `git add -- <paths>`, with every path named explicitly, and `git add -p` for a file that also carries another lane's hunks are the correct tools and stay legal.
- **Autonomous is not gate-free.** This duty overrides nothing in the QA-gate sequence: tests with coverage, `go vet`, and the doc-integrity gate apply exactly as before, and `Status`, `## Audit`, the ticket index, and ticket close stay with their owners. **Committing early is permitted; committing red is not.**
- **One logical change per commit.** Message `<type>(<scope>): <subject>` with body `Refs: TKT-NNN`, scope as narrow as the change allows (commitlint enforces the format).
- **Never another lane's scope**, even when a foreign change looks "obviously part of my change". Leave it in the working tree, do not stage it, and record it in your ticket so its owner can commit it.
- **An irreconcilable interleave is escalated, not resolved by reverting.** If another lane's edit is entangled in the same lines, stop, record the paths and the conflict in your ticket, and hand it to the Supervisor. Never settle it with `git checkout -- <path>`, `git restore`, `git reset --hard`, or by amending a commit that is not HEAD-and-yours — each of those destroys the other lane's work.
- **The override is scoped to committing locally, in this repository.** Harness guidance says to commit only when explicitly requested; in this repo an agent commits its own slice without waiting for explicit instruction, and this section is that override. It is exactly that much and nothing more: `git push` stays forbidden (`docs/house-rules.md` hard rule 4), and amending or rebasing a commit that is not HEAD-and-yours stays forbidden. Nothing here authorises `git push`, `--force`, `--no-verify`, staging another lane's paths, or rewriting history.

**Enforcement.** The subset of this protocol a machine can judge — a `Refs:` footer on the commit message, single-scope-root staging, refusal of a swept index, an explicit `Gate-Override:` waiver, and reporting the dirty tree to the committing lane — is specified as a commit-time gate under **TKT-219b** (`scripts/gate-atomic-commit.mjs`, wired into `.husky/pre-commit` and `.husky/commit-msg`), which is **landed**. It is a floor under this prose, never a licence to skip it.

`commit-msg` — the only phase that receives the commit message — is the fail-closed enforcer: it refuses a commit with no `Refs: TKT-NNN` footer, a staged set spanning more than one scope root, and a staged set that swept every tracked modification in the tree while unrelated untracked paths exist. A genuinely cross-cutting commit waives all three with a `Gate-Override: <reason>` line in the body; the reason is required and the whole line is greppable (`git log --grep=Gate-Override`), so a lane that reaches for it habitually is visible without new tooling. `pre-commit` runs the same gate with `--advisory`: it has no message, so it cannot judge whether a waiver applies, and therefore PRINTS every finding without refusing — early feedback, not the last word. The only escape that leaves no record is `git commit --no-verify`, which skips every hook including commitlint; nothing here prevents it and nothing should claim otherwise.

Two things the gate does **not** judge, so the prose above stands for them: it refuses a _swept index_ (`git add -A` / `git add .` / `git commit -a`) but **cannot detect `git stash` or `git restore` at all**, because neither touches the index. And it does not judge "assume concurrency" or "this is my slice" — there is no ticket-to-file map in this repo, so any heuristic would guess, and a gate that guesses wrong teaches agents to reach for the waiver.
