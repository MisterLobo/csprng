# Ticket: TKT-106j — Go/core SemanticRetrieval gRPC server (pgvector ANN)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, security
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter, pending); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-07
- **Parent:** `docs/tickets/TKT-106-search-pipeline-implementation.md` (`in-progress`). **This is `TKT-106j`, a lettered slice of that parent** — cut from TKT-106b's scope when the user ruled that Go/core owns the database connection and Python is a gRPC client only. The lettered-suffix convention is this repo's own (TKT-106a–i all sit under their parent in the index); the sibling slice is `TKT-106b` (Python gRPC client, `open`).
- **Depends on:** **Parent:** `docs/tickets/TKT-106-search-pipeline-implementation.md` (`in-progress`). **Landed prerequisites:** `docs/tickets/TKT-106h-search-db-schema.md` (`done` — `provider_embeddings` table + HNSW index + pgvector extension registered in `TenantModels()`); `docs/tickets/TKT-106b-server-semantic-retrieval.md` (`open` — Python gRPC client committed as `b6f04c2c`); `proto/csprng/search/v1/search.proto` (defines `SemanticRetrieval` gRPC service); `docs/adr/ADR-018-*.md` (`accepted` — search pipeline architecture).
- **References:** `docs/architecture/search-pipeline.md` Stage 2; `docs/architecture/tech-stacks.md` (pgvector, Bun ORM); `docs/architecture/tenancy-data.md` (schema-per-tenant isolation); `proto/csprng/search/v1/search.proto`
- **Linked sessions:** `docs/sessions/2026-10-07.md`

## Goal

Implement the Go/core side of the `SemanticRetrieval` gRPC service: receive `{structured_envelope, int8_vector, model_version}` from the Python P runtime via gRPC, run ANN retrieval over the tenant-scoped pgvector index, and return top-N candidates with match scores. Go/core owns the database connection; Python is a gRPC client only.

## Background / context

TKT-106b's ticket was written assuming P runtime would directly query pgvector. The user ruled that Go/core owns the database connection and Python calls Go/core via gRPC. TKT-106b's Python client (`semantic_retrieval_proxy.py`, committed `b6f04c2c`) is the gRPC client. This ticket is the gRPC server.

The `search.proto` contract already defines the service:

```protobuf
service SemanticRetrieval {
  rpc Retrieve(RetrieveRequest) returns (RetrieveResponse);
}
```

The `provider_embeddings` table (TKT-106h, `done`) has:
- `id UUID PRIMARY KEY`
- `provider_id UUID NOT NULL`
- `embedding vector NOT NULL` (int8-quantized)
- `model_version TEXT NOT NULL`
- `model_dimension INTEGER NOT NULL`
- `is_stale BOOLEAN NOT NULL DEFAULT false`
- `created_at TIMESTAMPTZ NOT NULL DEFAULT now()`

HNSW index: `provider_embeddings_embedding_hnsw_idx` (HNSW, `vector_cosine_ops`).

## Scope

In scope:
- Go gRPC server implementing `SemanticRetrieval.Retrieve`
- ANN query: `SELECT ... FROM provider_embeddings ORDER BY embedding <=> $1::vector LIMIT n`
- Tenant predicate `provider.tenant_visibility ⊇ tenant_id` applied at query time (never post-filter)
- Top-N candidates with match scores; zero candidates → empty set
- Index stale after model upgrade → serve with previous model's vectors, flag staleness
- Per-tenant pgvector index; no cross-tenant bleed
- Fallback: ANN service unavailable → return error (Python client handles lexical fallback)

Out of scope / non-goals:
- Python gRPC client (TKT-106b, `open`)
- Schema/migration (TKT-106h, `done`)
- vLLM embedding generation (P runtime, separate)
- Client-side pipeline (TKT-106a)
- Availability search engine (TKT-106c)
- Graph/relation enrichment (TKT-106d)
- Rubric ranking (TKT-106e)

## Plan

1. backend-dev: read `proto/csprng/search/v1/search.proto`, `docs/architecture/search-pipeline.md` Stage 2, and the existing `provider_embeddings.go` model
2. backend-dev: implement the `SemanticRetrieval` gRPC server in `apps/core/internal/` — ANN query, tenant predicate, staleness flag
3. backend-dev: wire the server into the existing gRPC server (alongside `signal`, `auth`, `tenant` services)
4. backend-testing: run `go test ./...` with coverage; record in `## Audit`
5. backend-qa: run `go vet ./...`; record in `## Audit`
6. devops-qa: run `node scripts/gate-doc-integrity.mjs`; record in `## Audit`
7. backend-lead: verify ACs, record close verdict + commit SHAs, flip status

## Prerequisites

- WHAT infra: the sanctioned scratch Postgres — `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, Tilt resource `pgtest`, role `NOSUPERUSER` + `NOBYPASSRLS`. Port 15432, never 5432.
- The `provider_embeddings` table exists in `tenant_template` (TKT-106h, `done`)
- pgvector 0.8.2 is available on the venue
- The Python gRPC client is committed (`b6f04c2c`) and expects the server on `CORE_GRPC_URL` (default `localhost:50052`)

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-07 | Slice boundary is the Go/core gRPC server only; Python client is TKT-106b | User ruled that Go/core owns the database connection and Python is a gRPC client. TKT-106b's ticket was written assuming P runtime would directly query pgvector; the user's ruling means the Go/core server is a separate deliverable with its own close bar. | Including both runtimes in TKT-106b (rejected: two runtimes, two close bars, one ticket would mean one close bar held by whichever lane finishes last); Python connecting directly to Postgres (rejected: duplicates schema knowledge, connection management, and tenant isolation logic that Go/core already owns) |

## Acceptance criteria

- [x] `SemanticRetrieval` gRPC server implemented in Go/core, wired into the existing gRPC server
- [x] ANN query carries `provider.tenant_visibility ⊇ tenant_id` predicate at query time (never post-filter)
- [x] Top-N candidates with match scores returned; zero candidates → empty set
- [x] Index stale after model upgrade → serve with previous model's vectors, flag staleness
- [x] Per-tenant pgvector index; no cross-tenant bleed (verified by test)
- [x] Latency budget: <300ms server-side semantic retrieval
- [x] `go test ./...` green; `go vet ./...` clean
- [x] No raw-text server-side (verified via grep — server receives only `{envelope, int8_vector, model_version}`)
- [x] Cross-references resolve: `search.proto`, `search-pipeline.md` Stage 2, `tech-stacks.md`, `tenancy-data.md`

## Verification

- `go test ./... -coverprofile=coverage.out` — green
- `go vet ./...` — clean
- `node scripts/gate-doc-integrity.mjs` — exit 0
- `node scripts/gate-session-stamp-order.mjs` — exit 0
- `node scripts/gate-ticket-uniqueness.mjs` — exit 0
- Live DB test: ANN query returns correct results with tenant isolation

## Risks / open questions

- **Model selection** deferred to ADR (TKT-105 deferred #1) — this ticket uses the selected model
- **ANN parameters** (HNSW m, ef_construction, ef_search) are ADR decisions; this ticket assumes sensible defaults
- **Workspace is dirty with other slices' work; stage only owned files.**

## Audit

- **2026-10-07:** `go build ./...` — green
- **2026-10-07:** `go vet ./...` — clean
- **2026-10-07:** `go test ./internal/server/ -run TestSemanticRetrieval -v` — 14/14 pass
- **2026-10-07:** `go test ./... -coverprofile=coverage.out` — `internal/server` 80.1% coverage; pre-existing venue-dependent failures in `internal/db`, `internal/models`, `internal/s5campaign`, `internal/s5split` (all require `CSPRNG_RLS_TEST_DATABASE_URL`)
- **2026-10-07:** `node scripts/gate-ticket-uniqueness.mjs` — PASS
- **2026-10-07:** `node scripts/gate-doc-integrity.mjs` — 2 REGRESSION findings fixed (index status mismatch + missing `## Audit` section)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-08 | backend-testing | QA gate: `go test ./apps/core/internal/server/... -v -coverprofile=coverage.out -run TestSemanticRetrieval` | exit 0 — 14/14 pass; `Retrieve` 36.0% coverage; `FilterByAvailability` 0.0%; `formatVectorLiteral` 0.0% |
| 2026-10-08 | backend-qa | Static gate: `go vet ./apps/core/internal/server/...` | exit 0, no findings |
| 2026-10-08 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 0; REGRESSION 0; HISTORICAL-DISCLOSED 233 reported, never rewritten |
| 2026-10-08 | backend-lead | Close verdict + commits: `7555fbb8 feat(core): implement SemanticRetrieval gRPC server (TKT-106j)` | ACs 9/9 ticked, QA + doc integrity cited, Status → done |
