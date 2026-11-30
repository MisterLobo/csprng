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
  - Small hardening (discovery amendment 2026-11-06, deleg_8bf9ceac): a `statement_timeout` on the Stage 4 ANN query in `apps/core/internal/server/semantic_retrieval_grpc.go:153-237` (the pgvector query at `:218-227`), pinned by AC7. The query today has no internal timeout, no `statement_timeout`, and no breaker — a slow Postgres hangs it until the inbound ctx (the 321c deadline) fires, and any error aborts the whole search fail-closed (`orchestrator.go:271-273` → `pipeline_wiring.go:276-278` → gateway 502). The timeout bounds the hang server-side; the fail-closed-abort posture is unchanged (see Decision log).
  - Tests: breaker opens on persistent DB failure; pool config is applied at construction.
- Out of scope / non-goals:
  - Probes (`/readyz`) — excluded per `doc.go:15-18`; the breaker must not couple the health contract to breaker state.
  - Migration/schema changes — none; the Go-first policy is out of scope and no `apps/core/internal/models/` or `apps/core/migrations/` file is touched.
  - [TKT-321a](TKT-321a-openbao-transit-retry-breaker.md), [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md) — separate lanes.

## Implementation details

- **Seam:** `resilience.Do(ctx, breaker, retry, fn)` over the Bun call callback; the package stays pgx/Bun-neutral (`resilience/doc.go`) — the consumer supplies the DB handle inside the callback. This ticket owns the server.go wiring and pool config; `apps/core/internal/resilience` owns the primitives.
- **Pool limits (stated config, defaults recorded at implementation):** `MaxConns`, `MinConns`, `MaxConnLifetime`, `MaxConnIdleTime` on the pgxpool config, env-overridable. Exact numbers are the implementer's decision with reasoning in the decision log — the AC only requires they exist, are bounded, and are applied.
- **Degradation:** when the breaker is open, core follows the documented path (`reliable-resilient-durable.md` §1: read-only mode if Percona down) rather than failing every request with a raw DB error.
- **ANN statement_timeout (discovery amendment 2026-11-06):** `SET LOCAL statement_timeout` (or the driver's context equivalent) on the Stage 4 ANN query (`semantic_retrieval_grpc.go:218-227`), derived from the remaining inbound deadline and clamped to a stated maximum, following the established precedent in the tree (`apps/core/internal/availability/bun_store.go:540` sets `statement_timeout = '2s'`; Stage 6 enrichment bounds each AGE call at 150ms client-side via `apps/core/internal/enrich/enrich.go:61-72`). On timeout the existing fail-closed error (`UNAVAILABLE`, `semantic_retrieval_grpc.go:229-234`) is preserved — the timeout bounds the hang, it does not change the posture. The exact value is the implementer's decision with reasoning in the decision log (the AC only requires it exists, is bounded, and is tested), mirroring the pool-limit ruling above.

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
| 2026-11-06 | **Discovery amendment (deleg_8bf9ceac): Stage 4 ANN `statement_timeout` added as a small hardening AC (AC7) — chosen over the explicit-non-goal alternative.** Verified against the tree: the ANN query (`semantic_retrieval_grpc.go:218-227`) has no internal timeout, no `statement_timeout`, and no breaker; on error it returns `UNAVAILABLE` (`:229-234`), the orchestrator aborts the whole search (`orchestrator.go:271-273`), the handler returns the error (`pipeline_wiring.go:276-278`), and the gateway maps it to 502 (`backends.ts:333-338`) — fail-closed, which is correct and preserved. | A server-side `statement_timeout` is the same hardening the tree already applies elsewhere on the discovery path (Stage 5: 2s at `availability/bun_store.go:540`; Stage 6: 150ms per AGE call at `enrich.go:61-72`), so Stage 4 is the one discovery DB stage without a bound. The 321c deadline would suffice as a backstop, but it only cancels the client side — the server keeps running the unbounded pgvector query, holding the connection and pool slot. The `statement_timeout` kills the query server-side and frees the slot; the two mechanisms are complementary, not redundant. The value is left to the implementer (bounded, deadline-derived, tested) per the pool-limit precedent, rather than fixed here. | Recording an explicit non-goal that the 321c deadline suffices (REJECTED: leaves unbounded server-side work holding a pool slot on every slow-Postgres request, and leaves Stage 4 the only unbounded discovery DB stage); a breaker on the ANN query itself (REJECTED: the `percona` breaker in this ticket already covers the DB path; a second breaker on one query would double-count and complicate the open-state semantics, which must stay fail-closed-abort). |
| 2026-11-06 | **Policy note (discovery amendment): the `percona` DB breaker must wrap the pool/dial, and must NOT convert Stage 5/6 degrade-on-unavailable into hard errors.** Stage 5's schedule store degrades on `ErrStoreUnavailable` — return all candidates, flagged (`apps/core/internal/schedule/engine.go:112-120`) — and Stage 6 enrichment falls back to rubric-only on traversal failure (`apps/core/internal/enrich/enrich.go` fallback). | Those degradations are deliberate availability decisions recorded in the tree, not errors to be hardened. A breaker implemented at the wrong seam (wrapping the whole `Filter`/`Enrich` call instead of the pool/dial) would turn a flagged-but-served response into a hard failure — strictly worse than today. The breaker belongs at the pool/dial layer this ticket already names (`server.go` DB call sites, `resilience.Do` over the Bun callback); the degrade paths above it stay byte-for-byte as-is. AC7's `statement_timeout` is likewise confined to the ANN query and does not touch Stage 5/6. | Wrapping the breaker around the stage calls (REJECTED: converts degrade-on-unavailable into hard errors, regressing availability); leaving the seam unstated (REJECTED: the implementer would have to guess which half is this ticket's). |

## Acceptance criteria

- [ ] AC1: **DB call sites go through the breaker.** Pass bar: `rg -n "resilience\.Do|percona" apps/core/internal/server/server.go` → exit 0.
- [ ] AC2: **Pool limits exist and are applied.** Pass bar: `rg -n "MaxConns|MaxConnLifetime|MaxConnIdleTime" apps/core/internal/server/` → exit 0, and a test asserts the constructed pool carries the configured values.
- [ ] AC3: **Behaviour: persistent DB failure opens the breaker.** Pass bar: `go test ./internal/server/... -run 'Breaker|Pool' -count=1` → exit 0.
- [ ] AC4: **The partial-retry ruling is recorded.** Pass bar: `rg -n "bun_records|bun_repo" docs/tickets/TKT-321b-core-db-percona-breaker.md` → exit 0 in the Decision log.
- [ ] AC5: **No probe wrapped; no schema touched.** Pass bar: `rg -n "resilience\.Do" apps/core/internal/server/` shows no match in probe/health files, and `git diff --name-only` against the landing base contains no `apps/core/internal/models/` or `apps/core/migrations/` path.
- [ ] AC6: **Toolchain clean.** Pass bar: `go build ./... && go vet ./...` scoped to `apps/core` → exit 0.
- [ ] AC7: **The Stage 4 ANN query carries a server-side `statement_timeout`.** Pass bar: `rg -n "statement_timeout" apps/core/internal/server/semantic_retrieval_grpc.go` → exit 0, and `go test ./internal/server/... -run 'Retrieve|Semantic' -count=1` → exit 0, with a test asserting a slow ANN query is killed by the timeout and returns the existing fail-closed `UNAVAILABLE` (`semantic_retrieval_grpc.go:229-234`) — i.e. the timeout bounds the hang without changing the abort posture, and Stage 5/6 degrade-on-unavailable (`engine.go:112-120`, enrichment fallback) is untouched.

## Verification

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-321b)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-321b-core-db-percona-breaker.md` | The cut — Core DB / Percona breaker + pool limits | `pending` |
| `docs/tickets/TKT-321b-core-db-percona-breaker.md` | Discovery amendment 2026-11-06 (Refs: TKT-321, deleg_8bf9ceac): Stage 4 ANN `statement_timeout` hardening AC7; pool/dial-seam policy note (do not convert Stage 5/6 degrade into hard errors); Decision-log rows appended | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | project-manager (cutter) | The cut — Core DB / Percona breaker + pool limits | **No code was written and no test suite was run** — a `draft` ticket whose AC bars are RED BY DESIGN until implemented. |
| 2026-11-06 | project-manager (discovery-amendment lane) | 321b discovery amendment — Stage 4 ANN `statement_timeout` AC7 + pool/dial-seam policy note (ticket amendment only, no code) | No implementation attempted; Scope/Impl updated, AC7 added, Decision-log rows appended; gates run read-only, exit codes in session log `docs/sessions/2026-11-06.md`. |

## Risks / open questions

- **Read-only degradation** is the documented path, but wiring every request path to it is larger than this slice; this child wires the breaker and pool, and names the read-only wiring as a follow-up if it proves to be a separate lane.
- **PgBouncer sizing** (`default_pool_size=20`/tenant) constrains MaxConns; the implementer must state the relationship in the decision log.
