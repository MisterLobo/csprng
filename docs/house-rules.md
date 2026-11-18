# House Rules

Core operating principles and forbidden rules for all agents.

> **Source of truth.** This document is a living canonical reference. All agents must follow these rules. When rules change, update this doc first — do not let practice diverge from this document.

## Positive Rules

### Agent conduct

- **Ensure code quality:** all code must follow best practices — linting, formatting, testing, type safety, error handling
- **Follow established patterns:** use existing code in the codebase as reference; don't invent new patterns without architectural approval
- **Argue if the task is wrong:** if a task/request violates architecture, security, or quality principles, raise it before executing — agents are expected to push back with reasoning
- **No blind execution:** never execute a task that would compromise security, quality, or architectural integrity — flag it first

### Supervisor

- Only acts when: no appropriate agent exists, explicit/direct instruction from user, or general cross-cutting tasks
- Otherwise delegates to specialized agent

### All Agents

- Ticket-first: always check `docs/tickets/` before starting work
- Ticket template reference (user directive 2026-10-14): every ticket carries an HTML comment naming `docs/tickets/TEMPLATE.md` as its structure source — standard form `<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->`; new tickets from the cut, existing tickets in the same change as their first implementation act after 2026-10-14. A ticket missing the reference is a defect the picking-up lane fixes before its first implementation commit
- Ticket priority: every ticket carries a `- **Priority:** P0..P10` (P0 highest, P10 lowest) — it orders open work, never overrides ACs or the QA gate; tickets below 200 are grandfathered (no field, and absence is not P10)
- Ticket clarity on impl details and scope (user directive 2026-10-15): a ticket fixes both its **scope boundaries** and its **implementation details**, explicitly. **Scope:** for every interface the ticket consumes, state where the boundary sits — which half is this ticket's work and which half belongs to the ticket that owns the interface. Naming a dependency is not enough: "driven against the TKT-207b primitives" without saying *which* primitives this ticket drives leaves the driver unowned — that is how the media plane went unbuilt under 16 green ACs (TKT-207c). **Impl details:** the details the ticket commits to — event names, message shapes, struct layout, protocol variants, the seam's trait boundary — are written in the ticket, not left to the implementer's discretion; a detail the ticket does not fix is a detail free to drift from the ticket's own ACs. **Graded, not merely present (user directive 2026-10-15):** QA and the review lanes grade the *quality* of a ticket's implementation details — whether they are sufficient to implement without inventing contract decisions, whether every stated boundary is true of the tree, and whether the ACs and the stated details agree. The pre-commit gate is a structural floor only (section present, non-placeholder); it never substitutes for the grading, and a structurally clean ticket with vague or wrong impl details still fails review. **Scale:** A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F — **B− is the lowest acceptable grade**; B− and above accept the ticket, and anything below B− is **rejected / request-changes** — the ticket does not pass review. **Audited (user directive 2026-10-15):** the reviewer must audit the resulting grade — the verdict carries the grade, the per-criterion findings that set it (each with the evidence behind it), and enough of the audit trail that a reader can reconstruct why the grade is what it is. A bare letter with no basis is not a grade.
- Migration policy: read `docs/architecture/migration-policy.md` before starting ticket work; Go-first (models → register → `migrate diff` → same commit), model≡SQL, never hand-written SQL
- Record decisions with reasoning in ticket Decision log — append-only: new dated rows supersede, never rewrite existing rows (same immutability as session logs)
- Team lead owns ticket close — includes commit SHAs for reference
- PM owns ticket index — maintains accuracy, statuses, sequencing
- QA gate: Dev writes code → Testing agent runs tests → QA runs `go vet` → **QA/review grades the ticket's implementation-detail quality** (not merely its structure — see the ticket-clarity bullet above) → **devops-qa runs the doc-integrity gate (read-only, final gate)** → Done only if every gate passed; see “Documentation Integrity Gate” below
- License-first: verify OSS license before adopting any tool
- Research evidence: link references for every material claim
- Never commit code that fails `go vet`
- No ticket marked done until 100% ACs met
- Review loop (what it is for): the draft-ticket promotion loop (TKT-258) executes every AC pass bar before dispatch — the AC section is the loop's executable checklist, not just the close gate. A draft whose bars cannot be run mechanically (no exact command, no expected exit/output, eyeball checks, vacuous greens) fails pre-flight and is never dispatched; checkability plus fail-closed anchoring are the promotion criteria, truth comes later at the QA gate on the built slice
- Promotion loop shape (do not confuse with ADR review): draft-ticket pre-flight is always exactly two read-only lanes per pass — composition varies by ticket tags and phase, count does not — fix → re-review until ACCEPT, max 10 passes then the ticket closes permanently with the rejection reasoning recorded; lanes return findings as text and never edit mid-pass. **Draft→open auto-promotion (user directive 2026-11-14, standing):** on all-ACCEPT at the same HEAD (both halves, or each half on its own full re-read of HEAD after any fold), the ticket flips `Status: draft → open` — the ticket file, its README index row, and any family build-slice map row carrying a status cell all change in the same commit as the flip's record, and the flip needs no dispatch instruction of its own; dispatch of the build remains the user's explicit ruling, ADR acceptance stays user-only, ACs stay unticked. ADR review instead summons whatever agents its tags name (two or more) to unanimous ACCEPT with no pass cap stated
- **Status advances with the stage, never ahead of it (standing since the first ticket template; pinned by the template `Status` field and the QA-gate workflow in AGENTS.md; restated 2026-11-18 as a reminder, not a new directive).** A ticket's `Status` always reflects the pipeline stage the slice is actually in — `draft` (cut; pre-flight not yet ACCEPT at one HEAD) → `open` (both halves ACCEPT at one HEAD; dispatch remains the user's explicit ruling) → `in-progress` (the dev lane is dispatched; the build is landing) → `qa` (build complete and committed; suites green with coverage; static analysis clean) → `done` (QA green incl. code review `grade A`/`A+`; every AC ticked with recorded evidence; `## Audit` records the verdict and SHAs). Rules: (1) the flip rides the commit that enters the stage — `Status` never lags the stage it is behind, and a flip that skips a gate is refused: no `in-progress → qa` while the suite is red, no `qa → done` while any AC is unticked or the `## Audit` verdict is absent; (2) a back-step (`qa → in-progress` when QA returns REQUESTED-CHANGES) rides the same commit that records the verdict, and the forward flip back rides the commit that records the green re-read; (3) the README index row and any family build-slice map row with a status cell flip in the same commit as every `Status` flip, including back-steps; (4) ACs stay unticked until each bar is met at close, however green `qa`/`done` reads; (5) ADR acceptance remains user-only — this rule adds no agent permission to move `reviewed → accepted`.
- Commit atomically: one logical change per commit, scoped to the change
- Never commit another agent's scope
- Session end: append to `docs/sessions/YYYY-MM-DD.md` (file dated by completion date when work crosses midnight) — **immutable and append-only _iff the format is preserved_.** Write each section as work completes, stamped with the exact local system clock time at writing (never estimated, never backdated; past work is stamped now with event times in the body); timestamps ascending down the file, no gaps or duplicates; long-running or phased work logs each significant increment as its own section on completion, never one big log at the end. **Where the format is violated — a wrong or out-of-order timestamp, a duplicate stamp, a malformed section — append-only does not bind: the owner corrects it immediately**, reordering or correcting the affected entries in place while preserving their content byte-for-byte, and **appends the action to the log**, naming the file, each entry moved, and the content-preservation proof. Corrections to _content_ (as distinct from format) still go in a NEW appended section, never a rewrite. Pre-rule `(est.)` stamps stand as disclosed and are never silently corrected. **Enforced by `scripts/gate-session-stamp-order.mjs` and `scripts/gate-session-stamp-future.mjs`** (both wired into `.husky/pre-commit`): the first asserts every `## YYYY-MM-DDTHH:MM:SS±HH:MM —` heading stamp is in non-decreasing chronological order within each session file; the second asserts no stamp is AHEAD of the local system clock (the one shape of non-exact stamp the order check cannot see — a future stamp in ascending position is "ordered"). Run them manually before appending: `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs`. **The FILENAME carries the same obligation and is enforced by `scripts/gate-session-filename.mjs`** (also wired into `.husky/pre-commit`): a session file is named with **exactly one canonical date and nothing else** — `2026-10-14.md` is valid, `2026-10-24abcd.md` is **forbidden**, because extra characters appended to the date are not permitted. The gate asserts the SHAPE, not the value: the file is dated by the day its work **completes** (above), so a past session file is appended to, not renamed.
- Test database venue: use the dedicated scratch venue (see below) — **never invent your own role, database, or port for test work.** Improvised venues collide across lanes and orphan state nobody cleans up.
- Concurrent lanes: always assume ≥1 other agent is editing, staging, and committing in the same tree; there is no "my files" in the working tree — only files in my slice and files in someone else's. A dirty tree full of foreign paths is the normal state, not an anomaly to tidy up.
- Autonomous commit: when your slice is complete and its gates are green, commit it **on your own initiative, without waiting for explicit instruction** — never hold it back "until the ticket is done". Hold a finished slice for exactly two reasons, and record the hold in your ticket: a gate is red or unrun (committing red is forbidden), or an interleave is irreconcilable (escalate it).
- Staging is by explicit pathspec only: `git add -- <paths>` with every path named, or `git add -p` for a file carrying another lane's hunks. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore .`, `git checkout -- .`, or `git reset --hard` — each one reaches into other lanes' work, and a dirty index or working tree is not yours to clean.
- Irreconcilable interleave: escalate to the Supervisor and record the conflicting paths in the ticket; never settle it with `git checkout -- <path>`, `git restore`, `git reset --hard`, or by amending a commit that is not HEAD-and-yours — each of those destroys the other lane's work.
- Protocol source of truth: `AGENTS.md` → "Concurrency and autonomous atomic commits" (the eight elements; the machine-checkable subset lands as a pre-commit gate under TKT-219b). Autonomous commit is local-only — it authorises no push and no history rewrite.

### QA-stage code review (user directive 2026-10-26)

> **QA-stage code review (user directive 2026-10-26).** Every code-change ticket's QA stage includes a **code review** of the delivered code, graded on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`.
>
> - **Who performs it.** The **team lead** (`backend-lead` / `frontend-lead` / `database-lead` / `devops-lead`) or the owning lane's lead. **Never the implementer, and never the dev agent that wrote the change.** Independence is the point — the author is never the acceptor.
> - **Preconditions — the review does not start until all three hold.** They are not graded; a failure is REQUESTED-CHANGES with the precondition named and **no grade is issued** (a grade would imply the code was reviewed).
>   1. **Nothing uncommitted.** `git status --short -- <the ticket's paths>` is empty. Uncommitted work cannot be graded — the reviewer cannot see the delivered state — and it is the exact hazard the concurrency protocol names: another lane's commit can sweep it, or a revert can destroy it. The implementer commits its own slice **before** the review, never after.
>   2. **Committed under the ticket's own footer.** Every file in the ticket's scope has a landing commit carrying this ticket's `Refs: TKT-NNN`. A swept commit is *clean* — `git status` cannot see it — so a clean tree alone is not enough: the footer is how a misattributed landing is caught.
>   3. **The toolchain was run and is clean for the touched paths** (instruments below). A review that grades code whose build was never run is grading an intention.
> - **What it grades** — seven criteria (the rubric's bar table lives with it):
>   - **A — Quality** — follows the repo's established patterns; lint/format/type-clean; explicit error handling; no dead code, no invented patterns, no debug leftovers.
>   - **B — Pragmatic** — the smallest change that meets the Goal; no over-engineering, no speculative generality, no drive-by refactors, no scope creep.
>   - **C — Secure** — fail-closed defaults; no secrets or credentials in code; no authz or tenant-isolation bypass; no PII in logs; least privilege; safe constructs.
>   - **D — Production-grade** — **deployability and mode parity, NOT hardening.** Hardening (TLS, mTLS, rate limits, KMS-backed keys, retention, WAF) is **infrastructure and configuration** and is explicitly **not** required by this criterion — a ticket is never graded down for not building infra it does not own. What IS required: **at least two running modes, both exercised** — a **no-infra dev/test mode** (in-memory or fake adapters behind a seam, which is what the test suite runs on, so `go test ./...` passes on a clean machine with no DSN and no service) and a **prod mode** against the real datastore/infra. The seam is an **interface**, never an `if env == "dev"` sprinkled through the logic. **The dev mode must be fail-closed against production**: explicit opt-in, refusing to boot when the environment is production — an in-memory store that silently serves prod traffic is a data-loss incident, not a convenience. Plus: observable, resilient (timeouts, retries, graceful degradation), configurable via env, no hardcoded env-specific values, deployable as committed. **If the code is deliberately NOT production-grade, the reviewer MUST state the reasoning** (spike, prototype, disabled-by-default flag).
>   - **D, continued — if the implementation genuinely requires infra, deploy a SCRATCH version of it for iteration.** Never point iteration at the durable cluster. Order of preference: (1) the **sanctioned scratch venue** if one exists (e.g. the `pgtest` Postgres on port **15432** — never 5432); (2) a **disposable venue scoped to the ticket**, named in its `## Plan` (name, port, how to reset); (3) `provision-rls-venue.sh` with a unique role/database on the shared cluster, cleaned up after. **Tests never require infra** — a fake adapter covers them, so "it needs infra" never means "the suite cannot run here"; the scratch deployment is for manual iteration only.
>   - **E — Testability** — behaviour is testable: seams exist, tests are deterministic, negative paths covered, assertions on behaviour not implementation, coverage for new logic.
>   - **F — Goal & Scope conformance** — the delivered code meets the ticket's `## Goal` and its `## Scope`: every in-scope item delivered; no out-of-scope work; **no stub** (hardcoded data, no real logic or API call, `unwired`/`TODO` markers); no contract drift from the established client/module.
>   - **G — Hygiene & currency** — no deprecated API in the touched paths; no unattended compiler/analyzer warnings; no lint errors — **scoped to the touched packages**, so a pre-existing warning in untouched code is a recorded follow-up, not this ticket's finding. A deliberate exception MUST carry a recorded reason **and a named removal trigger**; a reason with no trigger is not enough. Instruments: Go — `go build ./...` + `go vet ./...` + `staticcheck -checks SA1019 ./...` (`go vet` does **not** detect deprecated identifiers); TS (gateway/web) — `npx tsc --noEmit` + `npx eslint <paths>`; Rust — `cargo check` / `cargo clippy`.
> - **The floor.** **`A` is the minimum pass bar.** `A` and `A+` pass; `A−` and below **FAIL** — the verdict is REQUESTED-CHANGES or REJECTED and the ticket does not close. This is deliberately stricter than the `B−` floor of the ticket-clarity review and the ADR review rubric, which grade documents, not shipped code; those floors are unchanged.
> - **The verdict is audited.** A bare letter is not a grade: the reviewer records the grade, the per-criterion findings that set it (each with its executed evidence — `file:line`, command output), and the reasoning.
> - **Hard gate for closure.** A `done` ticket MUST carry a `## Audit` row recording the code-review grade `A` or `A+`, filed by a `-lead` owner. The team-lead close verdict cites that row. No row, no close. Enforced mechanically by [gate-doc-integrity.mjs](../scripts/gate-doc-integrity.mjs) (`L8`): a `done` ticket created on or after **2026-10-26** whose `## Audit` carries no code-review row with a `-lead` owner and a `grade A`/`grade A+` token is a **REGRESSION** finding and blocks. `done` tickets created before that date are grandfathered — reported as an aggregate count, never edited, never re-litigated.
> - **Where it sits.** test → static → **code review** → doc integrity (final, read-only) → close. The doc-integrity gate remains the FINAL gate.

#### The rubric's bars — what the reviewer must SEE to set each grade

| Criterion | **A** | **B** | **C** | **F** |
| --- | --- | --- | --- | --- |
| **A — Quality** | every file follows the repo's own patterns (verified against a sibling file), lint/format/type-clean, error paths explicit, no dead code | one file departs from the established pattern with no recorded reason | several files invent patterns, or dead code / debug leftovers are committed | the change does not build, or lint/type errors are committed |
| **B — Pragmatic** | the smallest change that meets the Goal; no drive-by refactors, no speculative generality, no out-of-scope files | one drive-by edit or one speculative abstraction | multiple out-of-scope edits, or an abstraction no caller needs | the diff rewrites unrelated code, or implements a second solution to the same problem |
| **C — Secure** | fail-closed defaults, no secrets or credentials in code, no authz or tenant-isolation bypass, no PII in logs, least privilege | one control relies on a caller's discipline rather than the code's own default | a secret is configurable but defaults to a hardcoded value, or an authz path is unverified | a credential in code, an isolation bypass, or PII in a log |
| **D — Production-grade** | **two running modes, both exercised** — a no-infra dev/test mode behind a seam (what the suite runs on) and a prod mode against real infra; dev mode fail-closed against production; observable, resilient, env-configurable, deployable as committed | both modes exist but the prod path was never booted, **or** one production concern unaddressed with no recorded reason | dev/test mode only — the prod adapter is unexercised — **or** several production concerns unaddressed, **or** the reasoning for a deliberately non-production state is absent | **no seam at all** (infra hardcoded into the logic), **or** the dev mode can serve production traffic, **or** committed code that cannot run outside the author's machine with no stated reasoning |
| **E — Testability** | behaviour is testable — seams exist, tests deterministic, negative paths covered, assertions on behaviour; coverage for new logic | one new path untested, or a test asserts implementation detail | several new paths untested, or tests are non-deterministic | no tests for new logic, or tests cannot run |
| **F — Goal & Scope conformance** | every in-scope item delivered and verified; no out-of-scope work; no stub; no contract drift | one in-scope item delivered but unverified, or one out-of-scope file touched | a stub (hardcoded data / no real logic / `unwired`/`TODO`) or contract drift from the established client | the delivered code does not meet the ticket's `## Goal` |
| **G — Hygiene & currency** | no deprecated API in the touched paths; zero unattended compiler/analyzer warnings and zero lint errors for the touched packages — both Go (`go tool staticcheck -checks SA1019 ./...`) and TS (`@typescript-eslint/no-deprecated`) are mechanical, fail-closed gates, gate-enforced, not reviewer eyeballs; every deliberate exception carries a recorded reason **and a named removal trigger** | one deliberate exception recorded with a reason but **no removal trigger** | one unattended compiler warning or lint error in the touched paths | a deprecated API in new code with no recorded reason, or a touched package that fails to build/lint |

**A reviewer that cannot set a grade with the evidence at hand says so and names what it would need** — it does not guess a letter, and it does not withhold a grade to keep a ticket moving.

**The hygiene instruments, by runtime — named, because an unnamed instrument makes the criterion an eyeball check:**

| Runtime | Build / compiler | Deprecation | Lint |
| --- | --- | --- | --- |
| Go (`apps/core`, `apps/signal`, …) | `go build ./...` + `go vet ./...` — Go has no compiler-warning tier; `vet` is the analyzer | `go tool staticcheck -checks SA1019 ./...` (wired fail-closed via `scripts/gate-go-deprecated.sh` in `.husky/pre-commit`; `go vet` does NOT detect deprecated identifiers) | `gofmt -l` for formatting; `go tool staticcheck` for the rest |
| TS (`apps/gateway`, `apps/web`) | `npx tsc --noEmit` | `@typescript-eslint/no-deprecated` — enabled as `'error'` in root `eslint.config.mjs` with `projectService: true` | `npx eslint <paths>` / `nx run <project>:lint` |
| Rust (`apps/parser`, …) | `cargo check` | `cargo check` emits `#[deprecated]` warnings natively | `cargo clippy` |

**Scoping is load-bearing:** every instrument is run against the ticket's touched packages, never corpus-wide. A pre-existing warning in a file this ticket did not touch is not this ticket's finding — record it as a follow-up. (This is the corpus-wide-gate lesson applied to review: a bar that fails on someone else's drift is unsatisfiable.)

### Bugfix tickets — narrow, reviewed above 5 lines, reproducible from the ticket

A `fix`-type ticket carries three extra requirements (user directive 2026-10-26).

**The fix is scoped and narrow.** It touches only the defective code path — no drive-by refactors, no opportunistic features, no reformatting of untouched lines, no "while I'm here" cleanup. Criterion **B — Pragmatic** of the code review is where this is graded, and a fix that widens beyond its path is a REQUESTED-CHANGES finding even when the defect is genuinely fixed.

**More than 5 lines of code → the full code review.** A bugfix whose production-code change is **5 lines or fewer** may close on the narrow path (tests + static analysis + the doc-integrity gate) **without** the QA-stage code review. **More than 5 lines takes the full review** — the `A` floor, the team-lead reviewer, the `## Audit` row, and `L8`. The count is `git diff --numstat` over the ticket's production paths, **excluding** tests, docs, migrations, generated code, lockfiles and formatting-only changes. Two things about the number itself: it counts **added *and* removed** lines, so "5 lines" is really about **2–3 lines rewritten** — conservative on purpose, not a loophole to read the other way; and it is counted **per ticket, not per commit**, so splitting one fix across several small commits does not earn the exemption. When the count is ambiguous it is treated as **more than 5** — fail-closed, because the cheap error is a review that was not needed and the expensive one is a defect that shipped unreviewed.

**Risk escalates regardless of size.** A fix of **any** size that touches any of the following takes the **full** code review:

- authentication or authorization
- crypto or key handling
- tenant isolation / RLS
- a schema or migration
- a PII path
- **concurrency or locking** — goroutine/thread lifetime, lock ordering, atomics, channels
- **resource limits** — timeouts, pool sizes, buffer sizes, retry counts, batch sizes
- **serialization or a wire format** — JSON/DB column shape, proto, cache keys
- **cache invalidation** — TTL, key derivation, staleness windows

Five lines inside an authz check — or a one-line lock-order swap, or a `<=` → `<` in a retry bound — is not a small change. The line count is a cheap mechanical proxy for **effort**, never for **blast radius**.

**Cause, not symptom.** A fix that makes the reproduction pass while leaving the cause in place is a **`C` under criterion `F` at best, regardless of size** — the narrow path is for small *correct* fixes, not small *concealing* ones. The reproduction record is what makes this checkable: if the fix's stated mechanism does not explain why the reproduction now passes, it is a symptom patch, not a fix.

**The ticket records reproduction and fix.** A bugfix ticket MUST carry both, in a dedicated `## Reproduction` section or its `## Plan`:

- **Reproduction** — the exact steps that trigger the bug, the expected result, the actual result, and the environment/commit where it reproduces. "It doesn't work" is not a reproduction; a reproduction another engineer can follow without asking a question is.
- **The fix** — the steps taken, or the code snippet that constitutes the fix, with `file:line`. This is what makes the 5-line threshold auditable, and what lets a later reader see the defect and its correction in one place.

### Test database venues

A dedicated scratch Postgres **already exists** for test work. Creating a private venue is not a neutral convenience: it collides with parallel lanes, leaves residue nobody tracks, and — for an isolation test — can silently assert nothing.

| What                      | Value                                                                             |
| ------------------------- | --------------------------------------------------------------------------------- |
| DSN                       | `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` |
| Role / database           | `csprngtest_app` / `csprngtest`                                                   |
| Env var for the RLS suite | `CSPRNG_RLS_TEST_DATABASE_URL`                                                    |
| Tilt resource             | `pgtest` (port-forward `15432`)                                                   |
| Protections               | `NOSUPERUSER` + `NOBYPASSRLS`, asserted by the RLS suite                          |

- **Port 15432, never 5432.** 5432 is the _durable_ cluster. An isolation test pointed there asserts nothing: PostgreSQL never evaluates an RLS policy for a superuser or `BYPASSRLS` role. A silent 15432→5432 fallback is the specific failure the port split exists to prevent (`Tiltfile:52-54`).
- **It is disposable by design.** Its data is a pod-scoped `emptyDir` (`infrastructure/kustomize/infra/pgtest/pgtest.yaml:110`), so recreating the pod is the reset button and wipes everything. Never store anything there you would miss.
- **Probe 15432 before concluding the venue is down.** A closed port normally means the `pgtest` pod is not scheduled — not that the venue does not exist. `pgtest` stands alone by design and nothing may depend on it (`Tiltfile:57-59`), so it can be absent while everything else is healthy.
- **`schema_migrations` columns are `id`, `name`, `group_id`, `migrated_at`.** There is no `version` column; a query that assumes one fails outright rather than degrading.
- **Name trap — check the port, not the role.** Role `csprngtest_app` _also_ names the nx-gate venue built by `apps/core/scripts/provision-rls-venue.sh` (database `csprngtest_app`, shared cluster 5432). Same role name, different database and port.
- **`cmd/migrate` applies the chain on this cluster (corrected 2026-10-06, TKT-233).** Every database still reports `SQL_ASCII`, and pgdriver refuses any connection reporting `client_encoding != UTF8` — that refusal is real and it is why the CLI used to be unusable here. TKT-233 (`9ff2241`) moved `cmd/migrate` off pgdriver onto the **pgx** stdlib driver, which has no such gate, so `status`, `up`, `down`, `one`, `up-to`, and `fresh` all work against a `SQL_ASCII` venue (verified applying all 30 migrations on the `csprngtest` venue at 15432). **Use the sanctioned CLI.** `client_encoding=UTF8` must stay in `config.LoadConfig`'s default DSN: pgx does not default the session to UTF8, so the DSN param is what buys a UTF8 client session. Still not permitted: do not attempt to fix cluster encoding as a side quest.
- **Needing a dedicated database on the durable cluster** (a destructive chain run, a migration rehearsal) is a legitimate reason to provision a second venue — but `provision-rls-venue.sh` is the sanctioned path: unique `CSPRNG_RLS_TEST_ROLE` + `CSPRNG_RLS_TEST_DATABASE`, and clean up when finished.

### Team Leads

- Own ticket close: verify all ACs met, all commits made, include commit SHAs

### Team Doc Agent

- Commits include commit SHA in docs for traceability

---

## Forbidden Rules

### Never do these

| Forbidden                                                                | Reason                                                                 |
| ------------------------------------------------------------------------ | ---------------------------------------------------------------------- |
| **Never run `sudo`, `su`, or any command requiring elevated privileges** | Security risk; ask user instead                                        |
| **Never commit secrets, credentials, API keys, or tokens**               | Exposes systems; use env vars or secret manager                        |
| **Never commit `/tmp` paths or system temp files**                       | Machine-specific; use project working directory                        |
| **Never hardcode K8s service names in code defaults**                    | Should be env vars / ConfigMaps                                        |
| **Never commit code that fails `go vet`**                                | QA gates the commit                                                    |
| **Never mark a ticket done until all ACs are checked**                   | Hard rule: 100% ACs required                                           |
| **Never commit another agent's scope**                                   | Commit ownership is atomic per agent                                   |
| **Never batch unrelated changes in one commit**                          | One logical change per commit                                          |
| **Never push**                                                           | All commits local; a remote IS configured (`origin`) — see hard rule 4 |
| **Never bypass QA**                                                      | No QA = not done                                                       |
| **Never commit without running tests**                                   | Tests must pass before commit                                          |
| **Never skip commitlint validation**                                     | Commit messages must follow conventional commits format                |
| **Never leave secrets in logs**                                          | Secrets must not appear in log output                                  |
| **Never use `SELECT *`**                                                 | Always specify columns explicitly                                      |
| **Never hardcode credentials in code**                                   | Use environment variables or config                                    |
| **Never commit binary artifacts**                                        | Build outputs go to `tmp/` or `bin/` (gitignored)                      |
| **Never `git add -A`, `git stash`, `git restore .`, `git reset --hard`** | Each reaches into other lanes' work; stage by explicit pathspec        |

### Hard rules (breaking them requires user approval)

1. **No sudo** — ask user to run elevated commands via `<scratch>/run-as-user.sh`
2. **No bypass QA gate** — tests must pass and `go vet` must be clean
3. **No ticket done with unchecked ACs** — 100% ACs required
4. **Never push** — all commits stay local. Premise corrected 2026-10-02: the earlier "no remote configured" was FALSE — `origin` is configured, which made the old wording ("never push _without_ a remote") read as licensing a push once one exists. The prohibition is unconditional and matches AGENTS.md.
5. **No running/stopping services or processes** — agents must not invoke any CLI tool, application, or background process without an explicit, direct instruction from the user. This includes but is not limited to: `docker`, `kubectl`, `helm`, `tilt`, `k3d`, `kind`, `minikube`, `kind`, `kind`, build tools, test runners, linters, dev servers, port-forwards, or any other long-running or one-shot process. The user must explicitly ask for an action before an agent may perform it.


---

## Documentation Integrity Gate

**Owner: `devops-qa`.** The FINAL gate of the QA pipeline — after the code tests and
the static gate, before the team-lead close verdict. This is the `AGENTS.md`
`### QA gate workflow` step that TKT-217 added; this section is the same rule
restated for this document.

### The gate is READ-ONLY

```bash
node scripts/gate-doc-integrity.mjs            # exit 0 = pass, 1 = REGRESSION, 2 = usage error
node scripts/gate-doc-integrity.mjs --quiet    # summary + verdict only
node scripts/gate-doc-integrity.mjs --root DIR # scan DIR/docs/{sessions,tickets} (hermetic)
```

**It never writes to `docs/`.** It has no `--fix` flag, no in-place repair path, and
no code path that opens any file for writing. Its only write is its own report,
via `--report <path>`, which is **refused** for any path resolving under `docs/`.
This is not stylistic: an automated rewriter cannot author the action-log entry
that `house-rules.md:36` requires of a format correction, so a gate that
"helpfully" fixed headings would fabricate an owner's disclosure.

### Exit-code contract

| Exit | Meaning |
| ---- | ------- |
| `0` | No REGRESSION-class finding. HISTORICAL-DISCLOSED findings may exist and are listed. |
| `1` | At least one REGRESSION-class finding. Blocks the pipeline. |
| `2` | Usage error, or an unreadable corpus. |

### The three-way boundary

Every finding is classified exactly one of these three ways. Nothing is left
unclassified, and nothing is ever rewritten.

| Class                | Blocks?          | Rewrites? | What lands here                                                                                                                                                                                                                                                   |
| -------------------- | ---------------- | --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| REGRESSION           | YES, exit 1      | never     | Decision-log table split by a blank line; malformed row (cell count != its own header); pipe block with no valid header+separator pair; session section out of chronological order; duplicate stamp; stamp date != file date. Dated on/after the baseline freeze. |
| HISTORICAL-DISCLOSED | no, reported     | never     | Pre-rule `(est.)` stamps; pre-existing non-canonical heading forms (the `+0800` offset, hyphen for em-dash, date-only); out-of-vocabulary status values; pre-200 tickets with no `Priority:`; structure defects dated before the freeze.                          |
| PLACEHOLDER          | no, not a defect | n/a       | A template file's own placeholder lines, e.g. `docs/sessions/TEMPLATE.md:5`.                                                                                                                                                                                      |

### Standing governance conflict — REPORTED, NOT RESOLVED

`AGENTS.md` and this document are **both canonical** and they give **opposite
instructions** for a session-log format defect. The gate reports this on every
run and **takes no side**; picking a winner is the user's ruling, not a QA
check's.

| Canonical source         | Instruction for a session-log FORMAT defect                                                                                                                                                                                              |
| ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `AGENTS.md:136`          | "Never edit, reorder, or reword an existing section ... Corrections to the log itself ... go in a NEW appended section, **never in a rewrite**."                                                                                         |
| `docs/house-rules.md:36` | "Where the format is violated ... append-only does not bind: the owner corrects it immediately, reordering or correcting the affected entries in place while preserving their content byte-for-byte, and appends the action to the log." |

Consequences, stated rather than papered over:

- The gate classifies pre-existing non-canonical heading forms as
  HISTORICAL-DISCLOSED and leaves them alone. It never walks the
  `house-rules.md:36` correction path and never applies the `AGENTS.md:136`
  append-only path.
- Whoever owns the correction of the `+0800` heading forms must first get a
  ruling on which rule governs. Until then the forms stay as they are, reported.
- Pre-rule `(est.)` stamps are outside this conflict entirely: both documents
  bar touching them, so the gate treats them as immutable and says so.

### Lane split — one script, no duplicated logic

`scripts/gate-doc-integrity.mjs` is the **single** gate command and implements all
thirteen checks. The **log-history structure** checks are `S1` heading
conformance, `S2` stamp ordering, `S3` stamp vs file date, `D1` table continuity,
`D2` escape-aware cell count, `D3` decision-row order. The **ticket-lifecycle**
checks are `L1` status present + in-vocabulary, `L2` index resolution and
orphan/duplicate/column mirroring, `L3` agents-in-lifecycle field, `L4`
acceptance-criteria section (tolerant heading matcher), `L5` decision-log
presence, `L6` priority-or-grandfathered, `L7` Audit section. `L1`-`L7` were
originally owned by `project-manager` and were deliberately left unimplemented
behind a `DELEGATED_CHECKS` seam while the two lanes ran in parallel, so the two
could not drift into two copies of the same logic; the seam is now **empty**
because the checks have been merged into this one file under the same finding and
exit-code machinery. Adding a `DELEGATED_CHECKS` entry requires a `reason`, an
`owner`, and an `ac`.

### Prohibitions

- **Never bypass the doc-integrity gate** — it is a QA gate on the same footing
  as the test and static gates. A red doc-integrity gate blocks close-out exactly
  as a red `go vet` does.
- **Never add a `--fix` flag** to this gate. Any proposal to make it rewrite
  documentation is a separate ticket with its own user approval, because it
  re-opens the mutation hazard this gate exists to prevent.

_Last updated: 2026-10-04_
