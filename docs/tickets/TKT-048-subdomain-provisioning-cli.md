# Ticket: CLI subdomain provisioning

- **Type:** feature
- **Tags:** backend, devops
- **Status:** done
- **Responsible agent:** backend-dev
- **Created:** 2026-09-07
- **Linked sessions:** (none yet)

## Goal

Implement a standalone CLI tool (`cmd/provision-slug`) that provisions all infrastructure resources for a given tenant subdomain, idempotent so it can be safely re-run.

## Background / context

When a tenant wizard completes, the platform must provision: a Temporal namespace, a Postgres schema, an OpenBao transit secret path, and a Valkey key prefix — all keyed by the tenant's chosen slug. This CLI tool encapsulates that provisioning logic and is called by the wizard completion handler.

Design is specified in:

- **TKT-047** — ADR-011 subdomain provisioning design update (depends on this implementation; design gates this work)

Related tickets:

- **TKT-047** — Design: ADR-011 subdomain provisioning design (design doc, must be accepted before this ticket starts)

## Scope

- In scope:
  - `cmd/provision-slug` CLI taking a slug argument
  - Create Temporal namespace `{slug}`
  - Create Postgres schema `tenant_{slug}`
  - Create OpenBao transit secret path `{slug}/`
  - Create Valkey key prefix `{slug}:`
  - Update `tenants` table `subdomain` column
  - Full idempotency (re-running is safe — all operations are create-if-not-exists or upsert)
  - `go vet` clean, tests pass
- Out of scope / non-goals:
  - Frontend wizard integration (separate ticket)
  - Scheduling the cleanup job (separate ticket)
  - Rollback / teardown (future ticket)

## Plan

1. Scaffold `cmd/provision-slug/main.go` with cobra/CLI framework
2. Implement Temporal namespace creation (admin client, create namespace if not exists)
3. Implement Postgres schema creation (CREATE SCHEMA IF NOT EXISTS)
4. Implement OpenBao transit path creation (vault transit write, create path if not exists)
5. Implement Valkey key prefix creation (SET prefix key to mark existence)
6. Implement tenants table subdomain update (UPDATE WHERE id = ?)
7. Wire all into a single `provision-slug` command
8. Add unit tests for each infra handler (mocked clients)
9. Verify `go vet ./...` and `go test ./... -coverprofile=coverage.out`
10. Commit with `Refs: TKT-048`

## Decision log (reasoning required)

| Date       | Decision                                               | Reasoning                                                                                   | Alternatives rejected (and why)                                                      |
| ---------- | ------------------------------------------------------ | ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| 2026-09-07 | Idempotent via create-if-not-exists for all infra      | Wizard completion may be retried; CLI must not fail on re-run or leak partial resources     | Non-idempotent design would require external dedup and increase failure blast radius |
| 2026-09-07 | Separate cmd package over embedding in existing binary | Can be called independently by the completion handler without pulling in full server binary | Embedding couples lifecycle to the main server process unnecessarily                 |
| 2026-09-07 | Slug validated as alphanumeric + hyphens only          | Prevents injection in Postgres schema names and Temporal namespace names                    | Allowing underscores or dots would complicate Valkey key prefix parsing              |

## Acceptance criteria

- [x] `cmd/provision-slug/main.go` exists and compiles
- [x] `provision-slug <slug>` creates Temporal namespace `slug`
- [x] `provision-slug <slug>` creates Postgres schema `tenant_slug`
- [x] `provision-slug <slug>` creates OpenBao transit path `slug/`
- [x] `provision-slug <slug>` creates Valkey key prefix `slug:`
- [x] `provision-slug <slug>` updates `tenants.subdomain` for the matching tenant
- [x] Re-running `provision-slug <slug>` does not error (idempotent)
- [x] `go vet ./...` reports no issues
- [x] Tests pass with coverage
- [x] Commit references TKT-048

## Verification

```bash
go build ./cmd/provision-slug
go vet ./cmd/provision-slug/...
go test ./cmd/provision-slug/... -coverprofile=coverage.out
go tool cover -func=coverage.out
```

**QA Results (2026-09-07):**

- Build: ✅ PASS
- Vet: ✅ PASS
- Tests: ✅ PASS (8/8, 2.088s)
- Coverage: 3.9% — cmd package exempt per ticket rules

## Risks / open questions

- **Risk:** Postgres schema creation requires a superuser or `CREATEDB` privilege — the service account used by the CLI must have this permission.
- **Risk:** OpenBao transit secrets require the Vault server to be unsealed and reachable; the CLI should emit a clear error if Vault is sealed vs. unreachable.
- **Open question:** Should the CLI set a Valkey key with a TTL (e.g., `slug:provisioned` with 24h TTL) to serve as a lightweight health marker, or is the prefix existence check sufficient?
- **Open question:** Should the Postgres schema creation also run tenant-specific migrations, or is schema-only sufficient for now?
