# Ticket: TKT-253 — provider-embeddings ingest writer (StoreEmbeddings RPC + Go writer)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer — pending)
- **Created:** 2026-10-10
- **Linked sessions:** `docs/sessions/2026-10-10.md`
- **Parent:** [TKT-106](TKT-106-search-pipeline-implementation.md) (`in-progress`).
- **Depends on:** [TKT-106h](TKT-106h-search-db-schema.md) (`done` — `provider_embeddings` table, migration `000032`); [TKT-106l](TKT-106l-vllm-embedding-service.md) (`open`, implemented `e0d30209` — produces the `(vector, model_version)` contract this ticket persists); [ADR-019 D1](../adr/ADR-019-server-semantic-retrieval.md) (`accepted` — model pin `BAAI/bge-base-en-v1.5`, 768-dim, mean pooling).
- **References:** [`apps/core/internal/models/provider_embeddings.go`](../../apps/core/internal/models/provider_embeddings.go) (the Go model — `ModelVersion`, `ModelDimension`, `IsStale`); [`proto/csprng/search/v1/search.proto`](../../proto/csprng/search/v1/search.proto) (the service that gains the ingest RPC); [TKT-106b](TKT-106b-server-semantic-retrieval.md) (service contract precedent); [ADR-018 D6](../adr/ADR-018-discovery-search-pipeline.md) (`accepted` — P runtime uses FastAPI + vLLM).

## Goal

Land the write side of the embedding pipeline that [TKT-106l](TKT-106l-vllm-embedding-service.md) handed off by name: a `StoreEmbeddings`-style ingest RPC on the search service plus the Go writer that populates `tenant_{id}.provider_embeddings`, and the provider registration/update wiring that calls it. Until this lands, the semantic retrieval stage built by [TKT-106j](TKT-106j-semantic-retrieval-grpc-server.md) queries a table nothing has ever written.

## Background / context

Verified gap at cut time (2026-10-10):

- `provider_embeddings` has **no writer anywhere in the tree** — the model struct and migration exist, no code inserts rows.
- `proto/csprng/search/v1/search.proto` declares only `Retrieve` and `FilterByAvailability` — **no ingest RPC**.
- Python is gRPC-client-only by architecture (commit `b6f04c2c` removed `asyncpg`); it cannot write the table itself.
- TKT-106l's own Decision log row (d) names this handoff explicitly: 106l delivers `(vector, model_version)` at its service boundary and performs no database write.

**The contract 106l delivers (carry verbatim into the writer):** `data[].embedding` is 768 floats; `data[].model_version` is `bge-base-en-v1.5@<hf-commit-sha>`, or the literal `unknown` until an operator sets `EMBEDDING_MODEL_REVISION` (the HF SHA is exposed by neither upstream endpoint). The writer must persist the stamp verbatim, must treat any change in it as invalidating that provider's stored vectors (ADR-019's model-upgrade risk), and must cope with `unknown`.

## Scope

- In scope:
  - `StoreEmbeddings` ingest RPC declared on the search service (`proto/csprng/search/v1/search.proto`) with a batch-capable request shape.
  - Go handler + writer persisting exactly the columns `000032` already provides (`embedding`, `model_version`, `model_dimension`, `is_stale`) — **no migration is owed**.
  - Staleness semantics: a changed `model_version` invalidates the provider's prior rows.
  - The registration/update call site that feeds the writer from the 106l boundary contract.
  - Tests + a NON-SKIPPABLE cross-tenant isolation negative on the sanctioned venue.
- Out of scope / non-goals:
  - Model serving, dimension policy, `/v1/embeddings` (TKT-106l, `open`).
  - Retrieval serving (TKT-106j / TKT-106b, both `done`).
  - The provider registration journey itself ([TKT-050](TKT-050-provider-journey-impl.md) family owns the lane; this ticket lands the embed-and-store call that journey will make).
  - Scheduled backfill after a model upgrade (write-time invalidation only in this ticket).
  - Observability wiring for fallback flags ([TKT-106f](TKT-106f-observability-audit.md)).

## Plan

1. backend-dev: read [TKT-106l](TKT-106l-vllm-embedding-service.md) Decision log row (d) + the 106l boundary contract above; declare `StoreEmbeddings` in `proto/csprng/search/v1/search.proto` and regenerate stubs with the repo's own tooling.
2. backend-dev: implement the Go handler + writer over `tenant_{id}.provider_embeddings` (columns already exist — no migration), including version-change staleness invalidation.
3. backend-dev: wire the registration/update call site; land tests.
4. backend-testing: run the ticket's scoped suite with coverage; record in `## Audit`.
5. backend-qa: run static analysis (`go vet`); record in `## Audit`.
6. devops-qa: run `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
7. backend-lead: verify ACs, record close verdict + commit SHAs, flip status.

## Prerequisites

- **Venue for the isolation bar:** the sanctioned scratch Postgres — `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, Tilt resource `pgtest`. Port **15432, never 5432**; probe first (`pg_isready -h localhost -p 15432`); no improvised role/database. **Stop line:** if the venue is unreachable after the probe, record it and stop — never substitute a private venue.
- TKT-106l's `/v1/embeddings` contract (commit `e0d30209`) as the embedder boundary.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-10 | Cut TKT-253 instead of widening TKT-106l | TKT-106l's own Decision log row (d) names this handoff, and the gap is structural: no writer exists tree-wide, no ingest RPC exists, and Python is gRPC-client-only by architecture. Widening 106l would put a Go writer inside a ticket whose close bar is the serving surface. | Widening TKT-106l (rejected: forks its close bar across two languages and two owners); deferring to the parent (rejected: the parent's close bar is already gated on its children — an unnamed handoff is how the 10-09 enrollment-deferral misaiming happened). |
| 2026-10-10 | One `StoreEmbeddings` RPC with a batch-capable `repeated` request shape, called with a single item today | Registration/update writes one vector per provider now, but backfill after a model upgrade is inherently batch — the same call shape serves both without a second RPC. | One RPC per embedding (rejected: N round trips for backfill); a streaming RPC (rejected: overkill for the row counts involved, adds flow-control surface this ticket does not need). |
| 2026-10-10 | The writer owns write-time staleness: a changed `model_version` invalidates the provider's prior rows; scheduled backfill is out of scope | ADR-019's model-upgrade risk is about stale vectors being *served*, and write-time invalidation closes that window at the only moment the writer already touches the rows. A recompute schedule is a separate concern with its own trigger policy. | Cron-style recompute in this ticket (rejected: adds a scheduling surface and a trigger policy this ticket does not own); no invalidation (rejected: leaves ADR-019's named risk open). |
| 2026-10-10 | No migration is owed | `000032` already carries `embedding`, `model_version`, `model_dimension`, and `is_stale`; the Go model mirrors them. Adding columns would duplicate the schema owner ([TKT-106h](TKT-106h-search-db-schema.md), `done`). | New migration (rejected: model≡SQL chain with nothing to add). |
| 2026-10-10 | Priority P3 | Enabling work on accepted decisions (ADR-019 D1, ADR-018 D6) — the pipeline stage exists and has simply never been fed, so nothing that worked stopped working. | P2 (rejected: no committed code loses or corrupts data — the table is empty, not wrong); P4/P5 (rejected: not a hardening or venue/pipeline task). |

## Acceptance criteria

- [ ] **AC1** — the ingest RPC is declared. Pass bar: `rg -n 'rpc StoreEmbeddings' proto/csprng/search/v1/search.proto` → exit 0, exactly one matching line.
- [ ] **AC2** — the writer persists the full contract (`embedding` 768-dim, `model_version`, `model_dimension`). Pass bar: `go test ./apps/core/internal/search/... -run TestStoreEmbeddingsPersistsContract -v -count=1` → exit 0 (cwd `apps/core`).
- [ ] **AC3** — `model_version` is persisted verbatim, including the literal `unknown`. Pass bar: `go test ./apps/core/internal/search/... -run TestStoreEmbeddingsPersistsModelVersionVerbatim -v -count=1` → exit 0.
- [ ] **AC4** — a changed `model_version` invalidates the provider's prior rows. Pass bar: `go test ./apps/core/internal/search/... -run TestStoreEmbeddingsInvalidatesOnVersionChange -v -count=1` → exit 0.
- [ ] **AC5** — no migration is owed (columns already exist). Pass bar: `rg -c 'model_version|model_dimension|is_stale' apps/core/migrations/000032_provider_embeddings.up.sql` → ≥ 3 matches.
- [ ] **AC6** — cross-tenant isolation negative, NON-SKIPPABLE, on the sanctioned venue (15432, never 5432): a row scoped to another tenant is never written or readable; a missing venue calls `t.Fail` (no `t.Skip` path exists). Pass bar: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./apps/core/internal/search/... -run TestStoreEmbeddingsCrossTenantIsolation -v -count=1` → exit 0, zero cross-tenant rows.
- [ ] **AC7** — the registration/update call site feeds the writer from the 106l contract. Pass bar: `rg -n 'StoreEmbeddings' apps/core --glob '!*_test.go'` → ≥ 2 hits (handler + call site), and `go test ./apps/core/internal/search/... -run TestRegistrationWiringCallsWriter -v -count=1` → exit 0.
- [ ] **AC8** — toolchain green. Pass bar: `go test ./apps/core/internal/search/... -count=1` → exit 0, and `go vet ./apps/core/internal/search/...` → exit 0 (zero output).
- [ ] **AC9** — no new license issues. Pass bar: `go list -m all | rg -i 'GPL|AGPL'` → exit 1 (zero hits).
- [ ] **AC10** — doc-integrity gate green. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 (REGRESSION=0).

## Verification

- Filled at implementation time with the exact commands above and their outputs.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | backend-dev | Implementation | pending |
| — | backend-testing | QA gate: `go test ./apps/core/internal/search/... -count=1` + coverage | pending |
| — | backend-qa | Static gate: `go vet ./apps/core/internal/search/...` | pending |
| — | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending |
| — | backend-lead | Close verdict + commits: `<full SHA> <subject>` | pending |

## Risks / open questions

- **Stub boundaries:** TKT-106l's `/v1/embeddings` is an HTTP client of a separate `vllm serve` process; the wiring must stub that upstream in tests (no server start — house rule 5).
- **`unknown` model versions will exist in practice** until an operator sets `EMBEDDING_MODEL_REVISION`; AC3's verbatim bar is the guard, and the staleness rule must treat `unknown` as a legitimate value, not a missing one.
- **Backfill** after a real model upgrade is deliberately out of scope; record the trigger when the first version change lands.
- **The registration lane itself** ([TKT-050](TKT-050-provider-onboarding-journey.md) family) is still `draft`-side; this ticket lands the store call, the journey lands the caller.
- Workspace is dirty with other lanes' work; stage only owned files.
