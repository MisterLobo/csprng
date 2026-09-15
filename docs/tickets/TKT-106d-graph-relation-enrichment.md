# Ticket: Graph/relation enrichment (tenant-scoped Apache AGE)

- **Type:** feature
- **Tags:** backend, security, docs
- **Status:** draft
- **Responsible agent:** backend-lead, backend-dev
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **References:** `docs/architecture/search-pipeline.md` Stage 4, `docs/architecture/tech-stacks.md` §Shared infra (Apache AGE), `docs/architecture/tenancy-data.md`, `TKT-049` (tenant journey)

## Goal

Implement the server-side graph/relation enrichment stage — tenant-scoped graph traversal over Apache AGE (Postgres extension, Apache-2.0). Per-candidate relation features computed from the consumer's graph data (prior bookings, session history, explicit opt-in preferences).

## Scope

- In scope:
  - Rust RT Control Plane stage: graph traversal over tenant-scoped Apache AGE named graph
  - Per-candidate relation features: prior booking count, session recency, average rating, explicit preference matches, org membership overlap
  - Tenant stamp on every edge; tenant-scoped reads on every query
  - Privacy property: search query never stored in graph DB; PII excluded from both vector store and graph store
  - Fallback: graph service unavailable → proceed without relation features (rubric-only ranking, no affinity signal)
- Out of scope / non-goals:
  - Semantic retrieval (TKT-106b)
  - Availability search engine (TKT-106c)
  - Rubric ranking (TKT-106e)
  - Graph schema design (deferred to ADR; this ticket assumes the AGE graph schema from `tenancy-data.md`)
  - Vendor/model pins (deferred to ADR per TKT-105)

## Architecture

**Runtime:** `R` (Rust RT Control Plane) — Loco 1.1.0 on Tokio + Axum 0.8 (TKT-057). Memory safety guarantees enforce tenant bleed prevention at the type level.

**Graph engine:** Apache AGE (Postgres extension, Apache-2.0) — chosen over Neo4j for zero new infra, per-tenant named graphs, openCypher queries, shared Percona instance with TDE/RLS policy.

**Query pattern:** For each availability-filtered candidate, traverse the authenticated tenant's named graph to compute relation-path features. Every edge carries a `tenant_id` stamp; every read is scoped to `tenant_id`.

## Acceptance criteria

- [ ] Apache AGE per-tenant named graph; openCypher queries with tenant stamp
- [ ] Every edge tenant-stamped; every read scoped to authenticated tenant's named graph
- [ ] Search query never stored in graph DB; PII excluded from both vector store and graph store
- [ ] Per-candidate features computed server-side; shipped only as part of final encrypted result list
- [ ] Graph service unavailable → proceed without relation features (rubric-only ranking, no affinity signal)
- [ ] Edge data missing for a candidate → zero relation score (not exclusion)
- [ ] No graph history → neutral relation score
- [ ] Rust memory safety guarantees; tenant bleed prevention verified via code review + tests
- [ ] Latency budget: <200ms
- [ ] `cargo test` + `cargo clippy` on `apps/signal` graph module; no new license issues; prettier clean
- [ ] Cross-references resolve: `search-pipeline.md` Stage 4, `tech-stacks.md` §Shared infra, `tenancy-data.md`, `TKT-049`

## Verification

- `cargo test` on `apps/signal` graph module — green
- `cargo clippy` — clean (no warnings)
- `grep` for tenant-scoped queries — every graph query carries `tenant_id` predicate
- `grep` for raw-text graph storage — zero occurrences
- `grep` for cross-tenant edge access — zero occurrences
- Prettier clean on all touched `.md` files

## Risks / open questions

- **Apache AGE maturity** — still an active project; production readiness for per-tenant named graphs should be verified under TKT-052 (RBAC+RLS)
- **Graph schema design** — deferred to ADR; this ticket assumes the schema from `tenancy-data.md`
- **Rust + Apache AGE integration** — openCypher queries from Rust via a Postgres client; the connection path (pool size, transaction isolation) needs verification
- **Tenant bleed prevention** — Rust's type system helps, but runtime enforcement (RLS policies) must be verified as a backstop
- **Workspace is dirty with other slices' work; stage only owned files.**
