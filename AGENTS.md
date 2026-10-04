<!-- nx configuration start-->
<!-- Leave the start & end comments to automatically receive updates. -->

# General Guidelines for working with Nx

See [house rules](../docs/house-rules.md) for forbidden rules and operating principles.

> **Source of truth.** AGENTS.md, house-rules.md, and dos-and-donts.md are canonical. All agent behavior must follow these documents. When practice diverges, update these docs first.

- For navigating/exploring the workspace, invoke the `nx-workspace` skill first - it has patterns for querying projects, targets, and dependencies
- When running tasks (for example build, lint, test, e2e, etc.), always prefer running the task through `nx` (i.e. `nx run`, `nx run-many`, `nx affected`) instead of using the underlying tooling directly
- Prefix nx commands with the workspace's package manager (e.g., `pnpm nx build`, `npm exec nx test`) - avoids using globally installed CLI
- You have access to the Nx MCP server and its tools, use them to help the user
- For Nx plugin best practices, check `node_modules/@nx/<plugin>/PLUGIN.md`. Not all plugins have this file - proceed without it if unavailable.
- NEVER guess CLI flags - always check nx_docs or `--help` first when unsure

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

| Agent                 | Domain        | Use for                                                             |
| --------------------- | ------------- | ------------------------------------------------------------------- |
| `architect`           | Architecture  | Module boundaries, ADRs, cross-team contracts, structural decisions |
| `product`             | Product       | Canonical vocabulary, audience taxonomy, policy numbers, priority   |
| `security`            | Security      | Threat-models, auth reviews, vulnerability fixes, hardening         |
| `performance`         | Performance   | Budgets, profiling, Core Web Vitals, optimization                   |
| `ci-monitor-subagent` | CI            | Fetch CI status, self-healing fixes, monitor-ci commands            |
| `research-analyst`    | Research      | Tech evaluations, CVE triage, benchmark spikes                      |
| `research-doc`        | Research docs | Tech-radar entries, CVE advisories, practice guides                 |

### Backend agents

| Agent             | Domain          | Use for                                        |
| ----------------- | --------------- | ---------------------------------------------- |
| `backend-dev`     | Backend         | Route handlers, services, business logic in Go |
| `backend-lead`    | Backend         | Work breakdown, API contracts, review          |
| `backend-qa`      | Backend QA      | API testing, contract tests, negative cases    |
| `backend-testing` | Backend testing | Run test suites, gate on green                 |
| `backend-doc`     | Backend docs    | ADRs, API references, runbooks                 |
| `backend-auth`    | Backend auth    | Sessions, OAuth, cookies, CSRF, access control |
| `backend-api`     | Backend API     | Route handlers, validation, error envelopes    |

### Frontend agents

| Agent              | Domain           | Use for                                     |
| ------------------ | ---------------- | ------------------------------------------- |
| `frontend-dev`     | Frontend         | App Router pages, components, data fetching |
| `frontend-lead`    | Frontend         | Work breakdown, App Router patterns, review |
| `frontend-qa`      | Frontend QA      | UI tests, a11y, regression coverage         |
| `frontend-testing` | Frontend testing | Run UI/e2e suites, gate on green            |
| `frontend-doc`     | Frontend docs    | Component docs, UX flows                    |
| `frontend-nextjs`  | Next.js          | Pages, layouts, RSC, forms, caching         |
| `frontend-styling` | Frontend styling | CSS Modules, design tokens, responsive UI   |

### Database agents

| Agent                  | Domain        | Use for                                      |
| ---------------------- | ------------- | -------------------------------------------- |
| `database-lead`        | Database      | Schema strategy, migrations, data integrity  |
| `database-modeling`    | Data modeling | Entities, relations, constraints, seeds      |
| `database-performance` | Database perf | Indexing, query plans, N+1 elimination       |
| `database-qa`          | Database QA   | Constraint verification, migration integrity |
| `database-doc`         | Database docs | Schemas, dictionaries, migration runbooks    |

### DevOps agents

| Agent           | Domain        | Use for                                          |
| --------------- | ------------- | ------------------------------------------------ |
| `devops-lead`   | DevOps        | CI/CD strategy, environments, release readiness  |
| `devops-ci`     | DevOps CI     | Affected pipelines, caching, flaky-test handling |
| `devops-deploy` | DevOps deploy | Docker, K8s, Caddy, release wiring               |
| `devops-qa`     | DevOps QA     | Artifacts, smoke tests, rollback readiness       |
| `devops-doc`    | DevOps docs   | Environments, releases, incident runbooks        |

### Other agents

| Agent             | Domain        | Use for                                            |
| ----------------- | ------------- | -------------------------------------------------- |
| `project-manager` | PM            | Ticket creation, work breakdown, index maintenance |
| `research-lead`   | Research lead | Research assignments, tech evaluation, review      |
| `research-qa`     | Research QA   | Source quality, repro, severity accuracy           |

## Ticket-first workflow (all agents must follow)

- **Ticket first:** before starting work, check `docs/tickets/` for an existing ticket. If the task is a new feature, long-running, needs more research, has broad scope, or is a patch / bug fix / documentation change, a ticket MUST exist first — create one from `docs/tickets/TEMPLATE.md` (filename: `TKT-NNN-<short-slug>.md`, NNN = zero-padded ticket number, e.g. `TKT-004-crypto-layers-doc.md`) if none does.
- **Migration policy first:** before starting work on any ticket, read `docs/architecture/migration-policy.md`. If the ticket touches schema, models, or migrations, its Go-first rules are binding (Bun models → register in `PublicModels()`/`TenantModels()` → `migrate diff` SQL → model + SQL in the same commit; never hand-written SQL for dev; RLS policies in Go).
- **Ticket quality:** tickets must be detailed. The responsible agent must record every material decision in the ticket's Decision log WITH the reasoning behind it — a decision without reasoning is incomplete.
- **Ticket priority:** every ticket carries a `- **Priority:** P0..P10` level (P0 highest, P10 lowest). It orders selection among open work — it never overrides a ticket's acceptance criteria, the QA gate, or a recorded blocker. Tickets numbered below 200 predate the directive and are grandfathered: no `Priority:` line, and their absence does not mean P10.
- **Decision logs are append-only:** record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row that names what it replaces. The session-log immutability rule below applies to decision logs wherever context fits (append-only, chronological, exact dates, corrections by addition).
- **Exceptions (no ticket needed):** only when the user instructs the Supervisor directly to just do it, or the task is so trivial (single small edit, no research, no scope questions) that a ticket adds nothing.
- **Ticket index ownership:** the PM agent owns `docs/tickets/README.md` — maintains accuracy, statuses, and sequencing. The index is updated whenever a ticket opens, changes status, or closes.
- **Session end:** when a work session ends, write to `docs/sessions/` using the recording date as the filename (`YYYY-MM-DD.md`). If work crosses midnight, it is recorded under the date it completes, not the date it started. All sessions within the same day go into that SAME file — if it already exists, APPEND a new timestamped section (`## YYYY-MM-DDTHH:MM:SS±HH:MM — <session topic>`, RFC 3339 in the user's local system time, e.g. `## 2026-09-05T18:37:00+08:00 — <topic>`) instead of creating another file. Session logs are immutable and append-only: write each section as work completes, stamped with the exact local system clock time at the moment of writing — never estimated, never backdated, never reconstructed. To record past work, stamp now and state the event times in the section body. Never edit, reorder, or reword an existing section, never insert a section out of order. Corrections to the log itself (including misordered or erroneous sections) go in a NEW appended section, never in a rewrite. Long-running or phased work logs each significant increment of progress as its own section when that increment completes — never one big log at the very end. Pre-rule `(est.)` stamps stand as disclosed and are never silently corrected. Include: tickets touched, decisions made (with reasoning), verification evidence, and open follow-ups.
- **ADRs:** architecture decision records live under `docs/adr/` as `ADR-NNN-<short-topic>.md` (NNN = zero-padded, sequential, e.g. `ADR-001-e2ee-key-hierarchy.md`). Lifecycle `draft` → `reviewed` → `accepted` (user-only) or `closed`; `pending`/`in-review` are retired. **Review loop (user directive 2026-10-02):** after drafting, submit the ADR to the reviewing agents its tags name (`security` for any `security`/`crypto` tag, `architect` for structural, the team lead for its own domain; the authoring agent may not be the sole reviewer of its own ADR), address every requested change immediately and resubmit until the reviewers return ACCEPT, then promote to `reviewed` and record the dated verdicts — and only then prompt the user for final acceptance. No agent may set `accepted`. The ticket must link its ADR and record the acceptance; only `accepted` unlocks implementation tickets. Architecture docs (`docs/architecture/`) are design/spec-only: no status, no acceptance gate, and nothing binding on implementation without an ADR or ticket.
- **Commit ownership:** the agent that made a code change owns committing it — atomically (one logical change per commit) and scoped (narrowest conventional scope + ticket scope, message `<type>(<scope>): <subject>` with body `Refs: TKT-NNN`). Repo-wide/general commits with no slice owner (baseline adoptions, cross-cutting sweeps) are owned by the Supervisor. Commit only after the ticket's gates pass (QA/testing green); never commit another agent's scope, never batch unrelated units, never push.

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
4. **devops-qa** runs the documentation-integrity gate — the **final** gate, and read-only
   ```bash
   node scripts/gate-doc-integrity.mjs
   ```
   Exit `0` = no REGRESSION-class finding · `1` = at least one (blocks) · `2` = usage error (blocks).
5. **Done** only if tests pass AND `go vet` reports no issues AND the doc-integrity gate exits `0`.

- **No QA = not done.** A ticket with unchecked ACs or failing QA stays `in-progress`.
- **QA gates the commit.** Never commit code that fails `go vet`.
- **The doc-integrity gate is the last gate and it never writes.** It verifies that log history is intact and consistent (session-heading conformance, stamp ordering, decision-log table continuity and escape-aware cell counts) and that ticket lifecycle is sound (status present and in-vocabulary, index row resolves, no orphan ticket, agents-in-lifecycle field, acceptance-criteria section, decision log, priority-or-grandfathered, audit section). It reports three classes and **only REGRESSION blocks**: REGRESSION (blocks) · HISTORICAL-DISCLOSED (reported, never rewritten — including pre-rule `(est.)` session stamps, which the append-only rule protects) · PLACEHOLDER (template text, not a defect). It has no `--fix`, refuses to write anywhere under `docs/`, and must never be used to normalise history — a gate that rewrites the log is worse than no gate. Source of truth for the rule: `docs/house-rules.md` → "Documentation Integrity Gate".
- **Pipeline order is load-bearing.** dev → test → QA → **doc integrity** → close. The doc-integrity gate runs last so it audits tickets, decisions, and log sections that the earlier steps produced; running it first would audit a corpus those steps have not yet changed.
- **A green doc-integrity gate is green by construction at adoption.** Every pre-existing lifecycle defect is pinned `HISTORICAL-DISCLOSED` via `GATE_ADOPTED_FROM`, so the gate's value from adoption forward is catching **new** drift, not re-reporting what is already disclosed. Read the totals line, not just the verdict.
- **Coverage gate:** Minimum 60% for `internal/` packages. cmd packages exempt (require integration tests).
- **Role separation:** Dev writes code, testing agent runs tests. Different agents own different steps.
- **License-first:** before adopting any new tool, infra, or runtime, research its licensing first — it must be OSS-friendly or carry a recorded waiver. Source of truth: `docs/architecture/license-policy.md`.
- **Research evidence:** research findings must be written down with link references (source URLs) for every material claim — no bare assertions. Uncertain items ship tagged `verify`, never asserted.
- **Team lead owns ticket close:** the team lead must own closing tickets — verifying all ACs are met, all commits are made, and including commit SHAs for reference in the ticket. This creates a traceable link between the ticket and the code changes that resolved it.
