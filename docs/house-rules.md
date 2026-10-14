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
- Ticket priority: every ticket carries `- **Priority:** P0..P10` (P0 highest, P10 lowest) — it orders open work, never overrides ACs or the QA gate; tickets below 200 are grandfathered (no field, and absence is not P10)
- Migration policy: read `docs/architecture/migration-policy.md` before starting ticket work; Go-first (models → register → `migrate diff` → same commit), model≡SQL, never hand-written SQL
- Record decisions with reasoning in ticket Decision log — append-only: new dated rows supersede, never rewrite existing rows (same immutability as session logs)
- Team lead owns ticket close — includes commit SHAs for reference
- PM owns ticket index — maintains accuracy, statuses, sequencing
- QA gate: Dev writes code → Testing agent runs tests → QA runs `go vet` → **devops-qa runs the doc-integrity gate (read-only, final gate)** → Done only if every gate passed; see “Documentation Integrity Gate” below
- License-first: verify OSS license before adopting any tool
- Research evidence: link references for every material claim
- Never commit code that fails `go vet`
- No ticket marked done until 100% ACs met
- Review loop (what it is for): the draft-ticket promotion loop (TKT-258) executes every AC pass bar before dispatch — the AC section is the loop's executable checklist, not just the close gate. A draft whose bars cannot be run mechanically (no exact command, no expected exit/output, eyeball checks, vacuous greens) fails pre-flight and is never dispatched; checkability plus fail-closed anchoring are the promotion criteria, truth comes later at the QA gate on the built slice
- Promotion loop shape (do not confuse with ADR review): draft-ticket pre-flight is always exactly two read-only lanes per pass — composition varies by ticket tags and phase, count does not — fix → re-review until ACCEPT, max 10 passes then the ticket closes permanently with the rejection reasoning recorded; lanes return findings as text and never edit mid-pass. ADR review instead summons whatever agents its tags name (two or more) to unanimous ACCEPT with no pass cap stated
- Commit atomically: one logical change per commit, scoped to the change
- Never commit another agent's scope
- Session end: append to `docs/sessions/YYYY-MM-DD.md` (file dated by completion date when work crosses midnight) — **immutable and append-only _iff the format is preserved_.** Write each section as work completes, stamped with the exact local system clock time at writing (never estimated, never backdated; past work is stamped now with event times in the body); timestamps ascending down the file, no gaps or duplicates; long-running or phased work logs each significant increment as its own section on completion, never one big log at the end. **Where the format is violated — a wrong or out-of-order timestamp, a duplicate stamp, a malformed section — append-only does not bind: the owner corrects it immediately**, reordering or correcting the affected entries in place while preserving their content byte-for-byte, and **appends the action to the log**, naming the file, each entry moved, and the content-preservation proof. Corrections to _content_ (as distinct from format) still go in a NEW appended section, never a rewrite. Pre-rule `(est.)` stamps stand as disclosed and are never silently corrected. **Enforced by `scripts/gate-session-stamp-order.mjs` and `scripts/gate-session-stamp-future.mjs`** (both wired into `.husky/pre-commit`): the first asserts every `## YYYY-MM-DDTHH:MM:SS±HH:MM —` heading stamp is in non-decreasing chronological order within each session file; the second asserts no stamp is AHEAD of the local system clock (the one shape of non-exact stamp the order check cannot see — a future stamp in ascending position is "ordered"). Run them manually before appending: `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs`.
- Test database venue: use the dedicated scratch venue (see below) — **never invent your own role, database, or port for test work.** Improvised venues collide across lanes and orphan state nobody cleans up.
- Concurrent lanes: always assume ≥1 other agent is editing, staging, and committing in the same tree; there is no "my files" in the working tree — only files in my slice and files in someone else's. A dirty tree full of foreign paths is the normal state, not an anomaly to tidy up.
- Autonomous commit: when your slice is complete and its gates are green, commit it **on your own initiative, without waiting for explicit instruction** — never hold it back "until the ticket is done". Hold a finished slice for exactly two reasons, and record the hold in your ticket: a gate is red or unrun (committing red is forbidden), or an interleave is irreconcilable (escalate it).
- Staging is by explicit pathspec only: `git add -- <paths>` with every path named, or `git add -p` for a file carrying another lane's hunks. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore .`, `git checkout -- .`, or `git reset --hard` — each one reaches into other lanes' work, and a dirty index or working tree is not yours to clean.
- Irreconcilable interleave: escalate to the Supervisor and record the conflicting paths in the ticket; never settle it with `git checkout -- <path>`, `git restore`, `git reset --hard`, or by amending a commit that is not HEAD-and-yours — each of those destroys the other lane's work.
- Protocol source of truth: `AGENTS.md` → "Concurrency and autonomous atomic commits" (the eight elements; the machine-checkable subset lands as a pre-commit gate under TKT-219b). Autonomous commit is local-only — it authorises no push and no history rewrite.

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

1. **No sudo** — ask user to run elevated commands via `/tmp/opencode/run-as-user.sh`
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
