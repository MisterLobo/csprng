# DOs and DON'Ts

Quick reference for all agents. See [house-rules.md](./house-rules.md) for full rules.

> **Source of truth.** This document is a living canonical reference. All agents must follow these rules. When rules change, update this doc first.

## DOs

### Code

- ✅ Use conventional commit format: `type(scope): subject`
- ✅ Use `go vet ./...` before committing
- ✅ Use `go test ./...` with coverage before committing
- ✅ Use `air -c .air.toml` for live reload during Go dev
- ✅ Use `tmp/` directory for build artifacts (Air's `tmp_dir`)
- ✅ Use environment variables for all secrets and credentials
- ✅ Use `pgx` for Postgres connections in Go
- ✅ Use Bun ORM for Go structs and querying
- ✅ Use OpenBao for secrets management
- ✅ Use Percona for the data layer
- ✅ Use NATS for messaging
- ✅ Use Temporal for durable workflows
- ✅ Use SeaweedFS for object storage
- ✅ Use Valkey for caching
- ✅ Use gRPC for internal service communication
- ✅ Use Fiber for HTTP in Go
- ✅ Use Bun's `AutoMigrate()` in dev mode only
- ✅ Use versioned SQL migration files for production
- ✅ Follow the migration policy in `docs/architecture/migration-policy.md`
- ✅ Start every schema change as a Go Bun model struct (never raw SQL)
- ✅ Use `migrate diff` to generate SQL (never hand-write migration SQL)
- ✅ Commit model code + migration files in the same atomic commit
- ✅ Use `SELECT` with explicit column lists

### Process

- ✅ Create a ticket before starting work
- ✅ Give every ticket a `- **Priority:** P0..P10` level (P0 highest, P10 lowest) — it orders selection, never overrides ACs or the QA gate
- ✅ Record decisions with reasoning in the ticket Decision log
- ✅ Delegate to the appropriate specialized agent
- ✅ Run tests and `go vet` before committing
- ✅ Keep commits scoped (one logical change per commit)
- ✅ Assume other agents are editing, staging, and committing in the same tree at all times — there is no "my files" in the working tree
- ✅ Commit your slice on your own initiative once it is complete and green — without waiting for explicit instruction
- ✅ Hold a finished slice only when a gate is red or unrun, or an interleave is irreconcilable — and record the hold in your ticket
- ✅ Stage by explicit pathspec: `git add -- <paths>` with every path named, or `git add -p`
- ✅ Escalate an irreconcilable interleave to the Supervisor instead of reverting or amending another lane's commit
- ✅ Update ticket index when status changes
- ✅ Append session notes to `docs/sessions/YYYY-MM-DD.md`
- ✅ Verify OSS license before adopting new tools
- ✅ Include commit SHAs when closing tickets
- ✅ Separate Dev, Testing agent, and QA roles
- ✅ Code review (A floor): grade the delivered code in the QA stage — seven criteria, `A` floor, team lead, never the implementer
- ✅ Bugfix: keep the fix narrow — only the defective path — and record the exact reproduction steps (expected vs actual, where it reproduces) plus the fix (steps or snippet, `file:line`) in `## Reproduction` or `## Plan`
- ✅ Bugfix above 5 lines of production code: take the full QA code review (`A` floor); 5 lines or fewer may take the narrow path — but any size touching auth/authz, crypto, tenant isolation, schema/migrations, a PII path, concurrency/locking, resource limits, serialization/wire format or cache invalidation takes the full review (the count is added+removed, so "5" is really 2–3 lines rewritten, and it is per ticket, not per commit)
- ✅ Production-grade = **two running modes, both exercised**: a no-infra dev/test mode behind a seam (in-mem/fake adapters — what the test suite runs on) and a prod mode against real infra; the dev mode must refuse to boot when the environment is production
- ✅ Code that genuinely needs infra: deploy a **scratch** instance for iteration — sanctioned venue first (`pgtest` on 15432, never 5432), else a disposable one named in the ticket's `## Plan` — and keep the suite infra-free with a fake adapter
- ✅ Follow best practices — lint, format, test, handle errors
- ✅ Use existing code patterns as reference
- ✅ JetStream consumer lanes are uniform and consistent, wired exactly like the PROVIDER stream (`internal/server/provider_activated.go`, TKT-331q): a sibling `internal/server/<lane>.go`, registered from `RunWithDeps` beside HTTP/gRPC, reusing the already-open DB handle and the already-loaded server config, closed from the same deferred tear-down, and logged inside the `server:` family (`server: <lane> relay+consumer starting` with consumer/stream fields) so one grep finds every registration — never wired as a one-off at the top of `main()`. Money-path consumers keep a loud fail-closed posture instead of warn-and-continue where the lane pins it. (User directive 2026-11-17.)
- ✅ Argue if a task violates architecture, security, or quality principles

### Security

- ✅ Use OPAQUE for password-blind authentication
- ✅ Use passkeys for phishing-resistant auth
- ✅ Store wrapped DEKs in SeaweedFS
- ✅ Store KEKs in OpenBao Transit (non-exportable)
- ✅ Use mTLS for internal service communication
- ✅ Use TLS for all external communication
- ✅ Follow the key hierarchy: L1 (session) → L2 (tenant) → L3 (platform) → L4 (TDE)

---

## DON'Ts

### Code

- ❌ Use `sudo` — ask user instead
- ❌ Hardcode K8s service names in code defaults
- ❌ Commit secrets, API keys, or credentials
- ❌ Commit to `/tmp` or system temp directories
- ❌ Use `SELECT *`
- ❌ Commit binary artifacts (build outputs go to `tmp/` or `bin/`)
- ❌ Use `go vet` failing code
- ❌ Widen a bugfix beyond its defective path — drive-by refactors, opportunistic features, reformatting untouched lines
- ❌ Close a bugfix ticket with no reproduction steps, or with the fix described only as "fixed it"
- ❌ Earn the bugfix fast path by splitting one fix across several small commits — the 5-line count is per ticket, not per commit
- ❌ Ship a ≤5-line fix that makes the reproduction pass while the cause survives — that is a symptom patch, a `C` under `F` regardless of size
- ❌ Grade a ticket down for not building hardening infra (TLS/mTLS, rate limits, KMS-backed keys, retention, WAF) — that is infrastructure and configuration, not code
- ❌ Let a dev/test mode serve production traffic, or point iteration at the durable cluster
- ❌ Use unauthenticated endpoints
- ❌ Store plaintext secrets in logs
- ❌ Bypass the QA gate
- ❌ Mark a ticket done with unchecked ACs
- ❌ Commit code without running tests

### Process

- ❌ Don't skip the ticket-first rule (unless user says "just do it")
- ❌ Don't open a ticket without a priority level
- ❌ Don't commit another agent's scope
- ❌ Don't batch unrelated changes in one commit
- ❌ Don't use `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore .`, `git checkout -- .`, or `git reset --hard` — every one reaches into another lane's work
- ❌ Don't sit on a finished, gated slice waiting to be told to commit it
- ❌ Don't tidy a dirty tree or index that other lanes are working in
- ❌ Don't resolve an interleaved conflict by reverting, stashing, or amending a commit that is not yours
- ❌ Don't push (all commits local; a remote IS configured, so the rule is unconditional — corrected 2026-10-02)
- ❌ Don't bypass QA
- ❌ Don't close a ticket without commit SHAs
- ❌ Don't close a ticket without a recorded code-review grade of `A` or `A+`
- ❌ Don't skip commitlint validation
- ❌ Don't leave unchecked ACs on done tickets
- ❌ Don't use `/tmp` paths in committed code
- ❌ Don't blindly execute a task that violates architecture, security, or quality — flag it first

### Security

- ❌ Don't log secrets or credentials
- ❌ Don't store private keys in code
- ❌ Don't store DEKs in plaintext
- ❌ Don't use MD5 for security purposes
- ❌ Don't use SSH keys without passphrases
- ❌ Don't skip TLS in production
- ❌ Don't share credentials across environments

---

_Last updated: 2026-09-06_
