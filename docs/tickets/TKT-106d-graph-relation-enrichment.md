# Ticket: Graph/relation enrichment (tenant-scoped Apache AGE)

- **Type:** feature
- **Tags:** backend, security, docs
- **Status:** open
- **Responsible agent:** backend-lead
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** [TKT-106](./TKT-106-search-pipeline-implementation.md) (full search pipeline implementation, in-progress)
- **Depends on:** parent [TKT-106](./TKT-106-search-pipeline-implementation.md) (in-progress) + [TKT-106k](./TKT-106k-graph-schema-apache-age.md) (done — AGE schema, 6 vertex + 8 edge labels, internal/graph) + [TKT-106h](./TKT-106h-search-db-schema.md) (done)
- **References:** [search-pipeline.md Stage 4](../architecture/search-pipeline.md), [tech-stacks.md §Shared infra](../architecture/tech-stacks.md), [tenancy-data.md](../architecture/tenancy-data.md), [TKT-049](./TKT-049-tenant-journey-impl.md), plus [TKT-106k](./TKT-106k-graph-schema-apache-age.md) and [TKT-106h](./TKT-106h-search-db-schema.md)

## Goal

Implement the server-side graph/relation enrichment stage — tenant-scoped graph traversal over Apache AGE (Postgres extension, Apache-2.0). Per-candidate relation features computed from the consumer's graph data (prior bookings, session history, explicit opt-in preferences).

## Scope

- In scope:
  - Go graph-enrichment gRPC server: traversal orchestration over the tenant-scoped Apache AGE named graph, consuming the `internal/graph` labels and query helpers landed by TKT-106k
  - R (Rust RT Control Plane, `signal` crate) as gRPC client to the Go server — no direct R-to-Postgres openCypher path
  - Per-candidate relation features: prior booking count, session recency, average rating, explicit preference matches, org membership overlap
  - Tenant stamp on every edge; tenant-scoped reads on every query
  - Privacy property: search query never stored in graph DB; PII excluded from both vector store and graph store
  - Fallback: graph service unavailable → proceed without relation features (rubric-only ranking, no affinity signal)
- Out of scope / non-goals:
  - Semantic retrieval (TKT-106b)
  - Availability search engine (TKT-106c)
  - Rubric ranking (TKT-106e)
  - Graph schema (owned by TKT-106k, done — consumes internal/graph labels/helpers; this ticket adds traversal orchestration + fallback only, no new query implementations)
  - Vendor/model pins (deferred to ADR per TKT-105)

## Plan

1. backend-dev: implement the Go graph-enrichment gRPC server over the `internal/graph/queries.go` helpers (`QueryPriorBookings`, `QuerySessionStats`, `QueryPreferenceMatches`, `QueryOrgOverlap`, `QueryFlagCount`) — traversal orchestration only, no new query implementations
2. backend-dev: wire R (`signal` crate) as a gRPC client to the Go server; remove any direct R-to-Postgres openCypher path
3. backend-dev: enforce tenant scoping end to end — per-tenant named graph resolution plus `tenant_id` predicate on every read
4. backend-dev: implement the fallback — graph unavailable or gRPC deadline exceeded → rubric-only ranking with the fallback flag set, no affinity signal
5. backend-dev with backend-testing: add unit, fault-injection, cross-tenant isolation-negative, and latency bench coverage for the stage
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite
   with coverage (`go test ./... -coverprofile=coverage.out`,
   `go tool cover -func=coverage.out`) and static analysis
   (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict +
   commit SHAs in `## Audit` and flip `Status` in the same commit.

## Architecture

**Runtime:** Go graph-enrichment gRPC server consuming `internal/graph/queries.go` helpers (`QueryPriorBookings`, `QuerySessionStats`, `QueryPreferenceMatches`, `QueryOrgOverlap`, `QueryFlagCount`); R (Rust RT Control Plane, `signal` crate) as gRPC client. Memory safety guarantees enforce tenant bleed prevention at the type level.

**Graph engine:** Apache AGE (Postgres extension, Apache-2.0) — chosen over Neo4j for zero new infra, per-tenant named graphs, openCypher queries, shared Percona instance with TDE/RLS policy.

**Query pattern:** For each availability-filtered candidate, traverse the authenticated tenant's named graph to compute relation-path features. Every edge carries a `tenant_id` stamp; every read is scoped to `tenant_id`.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Go owns the AGE connection; R is a gRPC client to a Go graph-enrichment server (supervisor ruling, adopts the 106j pattern) | Go/core already owns the DB connection, the schema knowledge, and the tenant-isolation logic via the existing `internal/graph` package landed by TKT-106k (same duplication argument as [TKT-106j](./TKT-106j-semantic-retrieval-grpc-server.md)); consistent with 106k as-built (`internal/graph` plus provisioner wiring) | Direct R-to-Postgres openCypher (rejected: duplicates schema knowledge, connection management, and tenant-isolation logic; bypasses the DB owner) |
| 2026-10-09 | Apache AGE over Neo4j for the relation store | Zero new infra (Postgres extension on the shared Percona instance), per-tenant named graphs, openCypher queries, Apache-2.0 license already cleared | Neo4j (rejected: new infrastructure to operate alongside Percona for the same relation data) |
| 2026-10-09 | Depend on TKT-106k for the graph schema; this ticket consumes, never reimplements | The schema is settled in 106k (6 vertex plus 8 edge labels, tenant stamp, query helpers, provisioner wiring); redefining labels or queries here would fork the schema from its owner | Redefining schema or query helpers in this ticket (rejected: forks the schema from its owning ticket and risks drift) |

## Acceptance criteria

- [ ] Named-graph traversal served by the Go graph-enrichment gRPC server with R as client — pass: `rg -l "QueryPriorBookings" apps/core/internal/server/ apps/core/internal/graph/ → exit 0 with at least one server-side wiring hit and zero openCypher strings under apps/signal/src/`
- [ ] Every edge tenant-stamped and every read scoped to the authenticated tenant — pass: `rg "tenant_id" apps/core/internal/graph/queries.go --count-matches → exit 0 with count of at least 10 (every vertex and edge predicate carries tenant_id)`
- [ ] Search query never stored in the graph DB and PII excluded from the graph store — pass: `rg -i "query_text|raw_query|search_query|email|phone" apps/core/internal/graph/ → exit 1 (zero hits)`
- [ ] Per-candidate features computed server-side and shipped only as part of the final encrypted result list — pass: `rg -ic "plaintext.*result|unencrypted.*result" apps/signal/src/ → exit 1 (zero hits, no plaintext result path)`
- [ ] Graph service unavailable → rubric-only ranking with the fallback flag set — pass: `cargo test -p signal graph::unavailable_falls_back_to_rubric_only → exit 0 (fallback path taken plus flag asserted)`
- [ ] Edge data missing for a candidate → zero relation score, candidate kept — pass: `cargo test -p signal graph::missing_edge_scores_zero → exit 0`
- [ ] No graph history → neutral relation score — pass: `cargo test -p signal graph::no_history_scores_neutral → exit 0`
- [ ] Cross-tenant isolation negative case: a read scoped to another tenant returns zero rows — pass (live DB, runs when AGE is present per [TKT-106k](./TKT-106k-graph-schema-apache-age.md); static precondition `rg "tenant_id" apps/core/internal/graph/queries.go → exit 0` always runs): `go test ./apps/core/internal/graph/ -run TestCrossTenantIsolation -v → exit 0 with zero rows returned`
- [ ] Latency p95 under 200ms for up to 20 candidates; gRPC deadline exceeded → fallback — pass on venue local pgtest 15432 when AGE is present else CI pg via harness `cargo bench -p signal --bench graph` (implementer adds the bench): `cargo bench -p signal --bench graph → p95 below 200ms for 20 candidates; cargo test -p signal graph::deadline_exceeded_falls_back → exit 0`
- [ ] Toolchain green with no new license issues — pass: `cargo test -p signal graph:: → exit 0; cargo clippy -p signal --all-targets → zero warnings; cargo tree -p signal --prefix none piped to rg -i "GPL|AGPL" → exit 1 (zero hits, GREEN)`

## Verification

- `rg -l "QueryPriorBookings" apps/core/internal/server/ apps/core/internal/graph/` → exit 0, server-side wiring hit present; zero openCypher strings under `apps/signal/src/`
- `rg "tenant_id" apps/core/internal/graph/queries.go --count-matches` → exit 0, count of at least 10
- `rg -i "query_text|raw_query|search_query|email|phone" apps/core/internal/graph/` → exit 1 (zero hits)
- `rg -ic "plaintext.*result|unencrypted.*result" apps/signal/src/` → exit 1 (zero hits)
- `cargo test -p signal graph::` → exit 0
- `cargo clippy -p signal --all-targets` → zero warnings
- `cargo tree -p signal --prefix none` piped to `rg -i "GPL|AGPL"` → exit 1 (zero hits, GREEN)
- `cargo bench -p signal --bench graph` → p95 below 200ms for 20 candidates (venue: local pgtest 15432 when AGE present, else CI pg)
- `go test ./apps/core/internal/graph/ -run TestCrossTenantIsolation -v` → exit 0, zero rows (runs when AGE present; skipped with reason when absent)
- `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 (ticket-corpus check, read-only)

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <pending> | <testing agent> | QA gate: `cargo test -p signal graph::` + `go test ./apps/core/internal/graph/...` | <pending> |
| <pending> | <qa agent> | Static gate: `cargo clippy -p signal --all-targets` | <pending> |
| <pending> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <pending> |
| <pending> | <team lead> | Close verdict + commits | <pending> |

## Risks / open questions

- **Apache AGE maturity** — still an active project; production readiness for per-tenant named graphs verified under [TKT-052](./TKT-052-rbac-rls-implementation.md) (RBAC+RLS) as backstop. Residual: the sanctioned scratch venue has no AGE installed, so this ticket proves traversal with static grep plus a live-DB test that runs when AGE is present (same best-effort posture as 106k).
- **Tenant isolation is app-enforced, not PG RLS** — isolation rests on the per-tenant named graph plus the `tenant_id` predicate on every read per [rbac-rls.md](../architecture/rbac-rls.md) (named graphs; Graph DB RLS deferred as resolved-by-named-graphs); there is no PG RLS on AGE objects. Defense in depth (structural named-graph separation plus predicate) follows the 106k schema posture.
- **Graph naming inconsistency** — [rbac-rls.md](../architecture/rbac-rls.md) spells the named-graph convention `kid_{tenant_id}` while [TKT-106k](./TKT-106k-graph-schema-apache-age.md) implements `tenant_{tenant_id}`. Recorded as a follow-up to reconcile; not resolved in this ticket.
- **Rust + Apache AGE integration** — R never touches Postgres directly in this design (gRPC client only), so the connection path (pool size, transaction isolation) lives in the Go server and is verified with its tests.
- **Workspace is dirty with other slices' work; stage only owned files.**
