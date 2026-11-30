# Ticket: b1 grant CLI in cmd/admin

- **Type:** feature
- **Tags:** backend, security
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md`
- **Linked tickets:** TKT-018 (cmd split — admin CLI home), TKT-052 (RBAC matrix — `b1.platform_admin` never product-issuable)
- **Linked ADRs:** JIT (none — operator tooling, no architecture change)

## Goal

`admin b1 grant` subcommand: operator with DB access creates the users row (by email, idempotent) and the `b1_admins` grant, enforcing the root policy in code so the first-admin bootstrap can never be repeated by accident.

## Background / context

Advisory 2026-09-13 established: first b1 row is a manual SQL insert with `granted_by = NULL`; every later grant must record its granter. A CLI removes the hand-SQL (typo-prone UUID handling) and encodes the guardrails. `cmd/admin` (cobra) already hosts `tenant`, `db`, `key` groups — this extends the pattern. Requested directly by user ("can we add b1 admin via CLI").

## Scope

- In scope:
  - `admin b1 grant --email <email> [--user-id <uuid>] [--granted-by <uuid>] [--display-name <name>]` (DB-direct via `DATABASE_URL`, same idiom as the migrate CLI)
  - Upsert `public.users` on email UNIQUE (returns existing id on re-run — idempotent, never duplicates)
  - Insert `b1_admins`: active re-grant → no-op success; revoked row → re-grant clears `revoked_at` with new granter (record both, tested)
  - Root guard: `granted_by` NULL accepted ONLY when the table holds zero rows; otherwise `--granted-by` required and must reference an active (non-revoked) admin — second root impossible via this tool
  - Never exposed over HTTP/gRPC; never product-callable (step-2 allowlist unchanged)
  - Tests following `admin_test.go` idiom; docs in `--help` text
- Out of scope / non-goals:
  - Revoke subcommand (follow-up; revocation today is a direct `UPDATE revoked_at` by design)
  - Keycloak/OIDC population path (Phase 2); email delivery; push to remote

## Plan

1. Backend slice: implement + test (one dev slice, `apps/core/cmd/admin/**` + query helper placement per repo idiom)
2. Testing + QA gates (`go test`, `go vet`, coverage)
3. Supervisor: verify live against a scratch DB if feasible (else hermetic tests only — record), atomic `feat(core)` commit, close out

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-13 | TKT-082 opened; CLI encodes root policy | Hand-SQL bootstrap works once but doesn't scale to grant #2+ and can't enforce the single-root rule; CLI makes the policy executable | Raw-SQL runbook only (rejected: UUID typos, no guardrails, second root by accident) / product-surface grant endpoint (rejected: violates never-product-issuable freeze) |

### D2 — b1DB seam instead of raw *pgx.Conn in grant logic (2026-09-13, backend-dev)

**Decision:** `grantB1Admin` takes a minimal `b1DB` interface (`QueryRow`/`Exec`, satisfied directly by `*pgx.Conn`); the cobra handler dials via the existing `config.GetEnv("DATABASE_URL", …)` + `pgx.Connect` idiom and passes the live conn.
**Reasoning:** the ticket demands hermetic tests with no live infra, and no pgx mock library exists in `apps/core/go.mod`. A two-method interface keeps production SQL untouched while tests inject an in-memory fake dispatching on the shared query constants (exact-match, not string-sniffing). The handler keeps the repo's `Run` + `os.Exit` shape.
**Alternatives rejected:** `pgxmock`/`sqlmock` dependency (rejected: new dep for one slice; license + surface review not worth it) / live-DB tests (rejected: ticket explicitly forbids requiring infra in tests).

### D3 — new-user id via COALESCE(gen_random_uuid()) server-side (2026-09-13, backend-dev)

**Decision:** the users insert is `VALUES (COALESCE($1::uuid, gen_random_uuid()), …) RETURNING id::text`; `--user-id` binds `$1` (nil when omitted) and PG casts — malformed UUIDs fail loudly from the cast even before client validation.
**Reasoning:** one statement covers both "operator supplied id" and "mint me one", and the id stays DB-authoritative next to the `DEFAULT gen_random_uuid()` column default. Client-side `uuid.Parse` normalization still runs first for canonical comparison (conflict + self-grant checks) and early loud errors.
**Alternatives rejected:** two insert statements (rejected: branch duplication) / client-side `uuid.New()` (rejected: splits id authority between CLI and DB default).

### D4 — root guard counts ALL rows, revoked included (2026-09-13, backend-dev)

**Decision:** the NULL-granter gate is `SELECT COUNT(*) FROM public.b1_admins` with zero as the only accept case.
**Reasoning:** the ticket states NULL is accepted "ONLY when the table holds zero rows" — a table holding only revoked rows is not empty, and allowing a second NULL there would resurrect the root-bootstrap path the CLI exists to close. Revived grants must name a live granter so the audit trail stays attributable.
**Alternatives rejected:** counting only active rows (rejected: contradicts the ticket's zero-rows wording and re-opens second-root-after-revoke).

### D5 — display_name ignored when the user already exists (2026-09-13, backend-dev)

**Decision:** on email hit the existing row id is returned as-is; `--display-name` affects only the insert path.
**Reasoning:** re-runs must be idempotent no-ops for the user row (AC: "re-run idempotent"); silently rewriting display_name on a grant re-run would make the tool non-idempotent and surprising. A display-name update belongs in a dedicated user-update slice, not a grant tool.
**Alternatives rejected:** upsert display_name on re-run (rejected: breaks idempotency reading of the AC).

### D6 — no explicit transaction around user-upsert + grant (2026-09-13, backend-dev)

**Decision:** sequential statements, no `BEGIN/COMMIT`; recorded as a known race (concurrent double-bootstrap could insert two NULL-granter rows).
**Reasoning:** operator tool with a human in the loop — concurrent invocation is outside the threat model, and every existing admin handler in `admin.go` uses the same single-statement idiom. A tx would also need commit/rollback plumbed through the `b1DB` seam, complicating the hermetic fake for no operational gain. Mitigation is procedural (one operator runs bootstrap), plus the `b1_admins(users)` PK still prevents duplicate grants for the same user.
**Alternatives rejected:** wrapping in pgx.Tx (rejected: seam + fake complexity for a race that requires two operators racing bootstrap).

### D7 — independent backend-testing re-gate: PASS (2026-09-13, backend-testing)

**Decision:** GATE PASS on the hermetic suite only; no live-DB work repeated (supervisor's separate scratch-Postgres verification of all 7 flows stands as the live evidence).
**Reasoning:** `go test ./cmd/admin/... -count=1` → ok, 14/14 PASS (incl. 11 b1 grant specs: root, second-root refusal, unknown/revoked granter refusal, self-grant refusal, idempotent re-grant, revoked-revive, conflict/validation/help/connect-failure); `go vet ./cmd/admin/...` → clean (exit 0); coverage `grantB1Admin` 87.3% (≥87% claim holds), package total 40.5% — shortfall sits entirely in pre-existing live-DB handlers (`runAdminKeyList/TenantCreate/TenantRm/DBStats/DBCheckpoint`, `main`, `runAdminB1Grant` dial wrapper at 0%) which need live infra by design. `cmd/` packages are exempt from the 60% `internal/` gate per house rules, so the 40.5% total does not block; nothing failed, so no blocker recorded.
**Alternatives rejected:** repeating live-DB verification (rejected: explicitly out of scope — supervisor already covered it) / waiving on summary without logs (rejected: gate discipline requires command output as evidence).

## Acceptance criteria

- [x] `admin b1 grant` creates user + grant; re-run idempotent; revoked re-grant revives with new granter
- [x] Second NULL-granter refused when rows exist; unknown/revoked `--granted-by` refused
- [x] `go test` + `go vet` green; coverage ≥60% touched packages; one atomic commit `Refs: TKT-082`; not pushed

## Verification

- Hermetic re-gate: 14/14 pass; vet clean; `grantB1Admin` 87.3% (cmd-package exemption recorded for the 40.5% package total on pre-existing live-DB handlers)
- Live scratch-Postgres run (supervisor): root create, re-grant guard, second-root refusal, unknown-granter refusal, grant-with-granter create, self-grant refusal, revoke + revive — 7/7 against real pgx type mapping; scratch DB dropped after
- Pre-existing blockers noted, not caused: `migrate up` fails on fresh scratch DBs (`standard_conforming_strings`/`client_encoding` settings + 000001 syntax) — needs its own ticket if scratch provisioning matters
- Commit: `195b292` `feat(core): b1 grant subcommand in admin CLI` (3 files, +626). Not pushed.

## Risks / open questions

- DB connection idiom must match existing admin subcommands (slice reads `admin.go` first — no parallel connection pattern)
- Operator DB access assumed (same trust as migrate CLI)
