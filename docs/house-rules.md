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
- Ticket priority: every ticket carries `- **Priority:** P0..P10` (P0 highest, P10 lowest) — it orders open work, never overrides ACs or the QA gate; tickets below 200 are grandfathered (no field, and absence is not P10)
- Migration policy: read `docs/architecture/migration-policy.md` before starting ticket work; Go-first (models → register → `migrate diff` → same commit), model≡SQL, never hand-written SQL
- Record decisions with reasoning in ticket Decision log — append-only: new dated rows supersede, never rewrite existing rows (same immutability as session logs)
- Team lead owns ticket close — includes commit SHAs for reference
- PM owns ticket index — maintains accuracy, statuses, sequencing
- QA gate: Dev writes code → Testing agent runs tests → QA runs `go vet` → Done if passed
- License-first: verify OSS license before adopting any tool
- Research evidence: link references for every material claim
- Never commit code that fails `go vet`
- No ticket marked done until 100% ACs met
- Commit atomically: one logical change per commit, scoped to the change
- Never commit another agent's scope
- Session end: append to `docs/sessions/YYYY-MM-DD.md` (file dated by completion date when work crosses midnight) — **immutable and append-only _iff the format is preserved_.** Write each section as work completes, stamped with the exact local system clock time at writing (never estimated, never backdated; past work is stamped now with event times in the body); timestamps ascending down the file, no gaps or duplicates; long-running or phased work logs each significant increment as its own section on completion, never one big log at the end. **Where the format is violated — a wrong or out-of-order timestamp, a duplicate stamp, a malformed section — append-only does not bind: the owner corrects it immediately**, reordering or correcting the affected entries in place while preserving their content byte-for-byte, and **appends the action to the log**, naming the file, each entry moved, and the content-preservation proof. Corrections to _content_ (as distinct from format) still go in a NEW appended section, never a rewrite. Pre-rule `(est.)` stamps stand as disclosed and are never silently corrected.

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

### Hard rules (breaking them requires user approval)

1. **No sudo** — ask user to run elevated commands via `/tmp/opencode/run-as-user.sh`
2. **No bypass QA gate** — tests must pass and `go vet` must be clean
3. **No ticket done with unchecked ACs** — 100% ACs required
4. **Never push** — all commits stay local. Premise corrected 2026-10-02: the earlier "no remote configured" was FALSE — `origin` is configured, which made the old wording ("never push _without_ a remote") read as licensing a push once one exists. The prohibition is unconditional and matches AGENTS.md.
5. **No running/stopping services or processes** — agents must not invoke any CLI tool, application, or background process without an explicit, direct instruction from the user. This includes but is not limited to: `docker`, `kubectl`, `helm`, `tilt`, `k3d`, `kind`, `minikube`, `kind`, `kind`, build tools, test runners, linters, dev servers, port-forwards, or any other long-running or one-shot process. The user must explicitly ask for an action before an agent may perform it.

---

_Last updated: 2026-09-22_
