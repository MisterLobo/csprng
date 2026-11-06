<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Core DB / Percona breaker + pool limits

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database
- **Status:** draft
- **Responsible agent:** database-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`
- **Parent ticket:** [TKT-321](TKT-321-breakers-backoffs-retries-parent.md)
- **Related:** [TKT-220](TKT-220-internal-journey-durable-venue-default.md) (venue defaults — tests for this child use the sanctioned pgtest venue per AGENTS.md, never an improvised one)

## Goal

Core's Bun/pgx database path carries a breaker on the §2 thresholds, explicit pool limits, and the existing partial retry in `authz/bun_records.go:111-116` / `bun_repo.go` is either absorbed into the composition or explicitly left and named — so a degraded Percona degrades core to its documented read-only path instead of queueing unbounded queries.

## Background / context

Architect survey: `apps/core/internal/server/server.go:1708,1781,1801` Bun/pgx call sites have no breaker and no pool limits; a partial retry exists in `authz/bun_records.go:111-116` and `bun_repo.go`. The §2 table already decides the Percona breaker (sony/gobreaker + PgBouncer, 5/10s, 30s) and the degradation path (read-only mode if Percona down).

## Scope

- In scope:
  - A breaker (name `percona`, §2 thresholds) around the DB call path in `apps/core/internal/server/server.go` (the 1708/1781/1801 sites).
  - Explicit pool limits on the pgxpool/Bun pool (max conns, min conns, max conn lifetime, max conn idle time) as stated config with defaults.
  - A ruling, recorded in the decision log, on the existing partial retry (`bun_records.go:111-116`, `bun_repo.go`): absorb into `resilience.Do` or keep and name why.
  - Tests: breaker opens on persistent DB failure; pool config is applied at construction.
- Out of scope / non-goals:
  - Probes (`/readyz`) — excluded per `doc.go:15-18`; the breaker must not couple the health contract to breaker state.
  - Migration/schema changes — none; the Go-first policy is out of scope and no `apps/core/internal/models/` or `apps/core/migrations/` file is touched.
  - [TKT-321a](TKT-321a-openbao-transit-retry-breaker.md), [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md) — separate lanes.

## Implementation details

- **Seam:** `resilience.Do(ctx, breaker, retry, fn)` over the Bun call callback; the package stays pgx/Bun-neutral (`resilience/doc.go`) — the consumer supplies the DB handle inside the callback. This ticket owns the server.go wiring and pool config; `apps/core/internal/resilience` owns the primitives.
- **Pool limits (stated config, defaults recorded at implementation):** `MaxConns`, `MinConns`, `MaxConnLifetime`, `MaxConnIdleTime` on the pgxpool config, env-overridable. Exact numbers are the implementer's decision with reasoning in the decision log — the AC only requires they exist, are bounded, and are applied.
- **Degradation:** when the breaker is open, core follows the documented path (`reliable-resilient-durable.md` §1: read-only mode if Percona down) rather than failing every request with a raw DB error.

## Plan

1. Add the `percona` breaker around the server.go DB call sites (1708/1781/1801) with §2 thresholds.
2. Add explicit, env-overridable pool limits to the pgxpool/Bun pool construction.
3. Rule on the existing partial retry in `bun_records.go:111-116` / `bun_repo.go` (absorb or keep-and-name) in the decision log.
4. Tests: persistent DB failure opens the breaker; pool limits are applied at construction.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Pool limit numbers are left to the implementer with stated defaults + reasoning, not fixed at cut time. | The right MaxConns depends on the deployment's PgBouncer `default_pool_size=20` per tenant (ADR-003, `reliable-resilient-durable.md` §2 bulkheads) and the host's connection budget — both measurable at implementation, neither measured at cut time. Fixing numbers without that measurement would invent a contract. | Fixing exact numbers in the ticket (REJECTED: invented values); no pool limits (REJECTED: the survey's finding is precisely that there are none). |
| 2026-11-06 | The partial retry in `bun_records.go:111-116` is ruled on, not silently kept or deleted. | Deleting it without a ruling risks removing retry that some path depends on; keeping it silently leaves two competing retry policies. The ruling must be explicit either way. | Silent keep (REJECTED: two retry policies, unowned); silent delete (REJECTED: unreviewed behaviour change). |

## Acceptance criteria

- [ ] AC1: **DB call sites go through the breaker.** Pass bar: `rg -n "resilience\.Do|percona" apps/core/internal/server/server.go` → exit 0.
- [ ] AC2: **Pool limits exist and are applied.** Pass bar: `rg -n "MaxConns|MaxConnLifetime|MaxConnIdleTime" apps/core/internal/server/` → exit 0, and a test asserts the constructed pool carries the configured values.
- [ ] AC3: **Behaviour: persistent DB failure opens the breaker.** Pass bar: `go test ./internal/server/... -run 'Breaker|Pool' -count=1` → exit 0.
- [ ] AC4: **The partial-retry ruling is recorded.** Pass bar: `rg -n "bun_records|bun_repo" docs/tickets/TKT-321b-core-db-percona-breaker.md` → exit 0 in the Decision log.
- [ ] AC5: **No probe wrapped; no schema touched.** Pass bar: `rg -n "resilience\.Do" apps/core/internal/server/` shows no match in probe/health files, and `git diff --name-only` against the landing base contains no `apps/core/internal/models/` or `apps/core/migrations/` path.
- [ ] AC6: **Toolchain clean.** Pass bar: `go build ./... && go vet ./...` scoped to `apps/core` → exit 0.

## Verification

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-321b)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-321b-core-db-percona-breaker.md` | The cut — Core DB / Percona breaker + pool limits | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | project-manager (cutter) | The cut — Core DB / Percona breaker + pool limits | **No code was written and no test suite was run** — a `draft` ticket whose AC bars are RED BY DESIGN until implemented. |

## Risks / open questions

- **Read-only degradation** is the documented path, but wiring every request path to it is larger than this slice; this child wires the breaker and pool, and names the read-only wiring as a follow-up if it proves to be a separate lane.
- **PgBouncer sizing** (`default_pool_size=20`/tenant) constrains MaxConns; the implementer must state the relationship in the decision log.
