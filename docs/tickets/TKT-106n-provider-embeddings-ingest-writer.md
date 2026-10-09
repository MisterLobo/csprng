# Ticket: TKT-106n — provider-embeddings ingest writer (StoreEmbeddings RPC + Go writer)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer — pending)
- **Created:** 2026-10-10
- **Linked sessions:** `docs/sessions/2026-10-10.md`
- **Parent:** [TKT-106](TKT-106-search-pipeline-implementation.md) (`in-progress`) — **TKT-106n, a lettered pipeline slice** of that parent (the write side of the embedding path; letters 106a–106m are taken, `n` is next).
- **Depends on:** [TKT-106h](TKT-106h-search-db-schema.md) (`done` — `provider_embeddings` table, migration `000032`); [TKT-106l](TKT-106l-vllm-embedding-service.md) (`open`, implemented `e0d30209` — produces the `(vector, model_version)` contract this ticket persists); [ADR-019 D1](../adr/ADR-019-server-semantic-retrieval.md) (`accepted` — model pin `BAAI/bge-base-en-v1.5`, 768-dim, mean pooling).
- **References:** [`apps/core/internal/models/provider_embeddings.go`](../../apps/core/internal/models/provider_embeddings.go) (the Go model — `Embedding []int32`, `ModelVersion`, `ModelDimension`, `IsStale`); [`proto/csprng/search/v1/search.proto`](../../proto/csprng/search/v1/search.proto) (the service that gains the ingest RPC); [`apps/core/internal/server/semantic_retrieval_grpc.go`](../../apps/core/internal/server/semantic_retrieval_grpc.go) (the 106j handler this ticket's code lands beside); [TKT-106b](TKT-106b-server-semantic-retrieval.md) (service contract precedent); [ADR-018 D6](../adr/ADR-018-discovery-search-pipeline.md) (`accepted` — P runtime uses FastAPI + vLLM).

## Goal

Land the write side of the embedding pipeline that [TKT-106l](TKT-106l-vllm-embedding-service.md) handed off by name: a `StoreEmbeddings`-style ingest RPC on the search service plus the Go writer that populates `tenant_{id}.provider_embeddings`, and the embed-and-store entry point the provider registration lane will invoke. Until this lands, the semantic retrieval stage built by [TKT-106j](TKT-106j-semantic-retrieval-grpc-server.md) queries a table nothing has ever written.

## Background / context

**ID history:** cut as **TKT-253** (2026-10-10) and renumbered to **TKT-106n** the same day — the decomposition rule cuts feature slices as lettered children of their parent, and this ticket is a slice of the TKT-106 search-pipeline feature. The session log records the renumber; earlier commits' subjects keep the old ID.

Verified gap at cut time (2026-10-10), HEAD-pinned during the promotion review:

- `provider_embeddings` has **no writer anywhere in the tree** — the model struct and migration exist, no code inserts rows.
- At **HEAD**, `proto/csprng/search/v1/search.proto` declares only `Retrieve` — **no ingest RPC**. (A sibling lane's *uncommitted* hunk adds `rpc FilterByAvailability` to the same file; its stubs and handler landed in `b6887a9b` without the proto. That hunk is foreign scope — see Plan step 1's interleave protocol.)
- Python is gRPC-client-only by architecture (commit `b6f04c2c` removed `asyncpg`); it cannot write the table itself.
- [TKT-106l](TKT-106l-vllm-embedding-service.md)'s Decision-log row **SCOPE / STORAGE HANDOFF (2026-10-10)** names this handoff explicitly: 106l delivers `(vector, model_version)` at its service boundary and performs no database write.

**The contract 106l delivers (carry verbatim into the writer):** each datum's `embedding` is **768 floats**; `model_version` is the full stamp `bge-base-en-v1.5@<hf-commit-sha>`, or **`bge-base-en-v1.5@unknown`** until an operator sets `EMBEDDING_MODEL_REVISION` (the HF SHA is exposed by neither upstream endpoint, so the unresolved-revision literal is a legitimate persisted value, not a missing one). `model_dimension` is **not** in the response — the writer derives it from `len(embedding)`. Any change in the stamp must invalidate that provider's stored vectors (ADR-019's model-upgrade risk).

## Scope

- In scope:
  - `StoreEmbeddings` ingest RPC declared on the search service (`proto/csprng/search/v1/search.proto`) with a batch-capable request shape.
  - Go handler + writer landing **beside the 106j handler** in `apps/core/internal/server/` (the family home — `semantic_retrieval_grpc.go` precedent), persisting the columns `000032` already provides (`embedding`, `model_version`, `model_dimension`, `is_stale`) — **no migration is owed**.
  - Staleness semantics: a changed `model_version` invalidates the provider's prior rows.
  - The per-provider write as an **upsert in one transaction** (the table has no unique constraint on `provider_id`, so a plain insert would append duplicate rows).
  - The embed-and-store **seam** the registration lane will invoke (the exported writer entry point), tested from a named non-test Go file.
  - Tests + a NON-SKIPPABLE cross-tenant isolation negative on the sanctioned venue.
- Out of scope / non-goals:
  - Model serving, dimension policy, `/v1/embeddings` (TKT-106l, `open`).
  - Retrieval serving (TKT-106j / TKT-106b, both `done`).
  - **The provider registration journey itself** ([TKT-050](TKT-050-provider-journey-impl.md) family owns the lane — this ticket lands the seam, the journey lands the caller; owner + entry state recorded in Risks).
  - Scheduled backfill after a model upgrade (write-time invalidation only in this ticket; the backfill-trigger record is owned by parent TKT-106).
  - Observability wiring for fallback flags ([TKT-106f](TKT-106f-observability-audit.md)).

## Plan

1. backend-dev: read [TKT-106l](TKT-106l-vllm-embedding-service.md)'s SCOPE / STORAGE HANDOFF row + the 106l boundary contract above. **Proto interleave protocol:** `proto/csprng/search/v1/search.proto` carries another lane's uncommitted `FilterByAvailability` hunk — edit with `git add -p` and, immediately before committing, run `git diff --cached -- proto/csprng/search/v1/search.proto | grep -c FilterByAvailability` → must be `0`; a nonzero count means stop and escalate (irreconcilable interleave). Regenerate stubs with the sanctioned runner `make -C apps/core proto` (`buf generate --template buf.gen.yaml`; the `internal/grpc/pb/` output IS checked in per `apps/core/buf.gen.yaml`'s committed-per-directive note, so stage it with the slice).
2. backend-dev: implement the handler + writer in `apps/core/internal/server/` over `tenant_{id}.provider_embeddings` — schema-scoped `*bun.DB` via the 106j `TenantDBOpener` pattern (**not** `RunInTxWithRLS`: `provider_embeddings` has no RLS policy by design, migration `000032:26-30`), the batch insert inside one `bun.Tx` per tenant, the per-provider upsert, and version-change staleness invalidation.
3. backend-dev: land the seam + tests (the 106l HTTP boundary is stubbed in-process — no server starts, house rule 5).
4. backend-testing: run the ticket's scoped suite with coverage; record in `## Audit`.
5. backend-qa: run static analysis; record in `## Audit`.
6. devops-qa: run `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
7. backend-lead: verify ACs, record close verdict + commit SHAs, flip status.

## Prerequisites

- **Venue for the isolation bar:** the sanctioned scratch Postgres — `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, Tilt resource `pgtest`. Port **15432, never 5432**; no improvised role/database. The implementer probes first (`pg_isready -h localhost -p 15432`) **and asserts pgvector plus `CREATE SCHEMA` privilege for `csprngtest_app`** (the AC6 negative needs both; neither is guaranteed by the venue's existence). **WHO:** the implementer runs the probes; devops owns `pgtest` pod scheduling. **Stop line:** if the venue is unreachable or missing an assert after the probe, record it and stop — never substitute a private venue, never skip the negative.
- TKT-106l's `/v1/embeddings` contract (commit `e0d30209`) as the embedder boundary.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-10 | Cut TKT-253 instead of widening TKT-106l | TKT-106l's SCOPE / STORAGE HANDOFF row names this handoff, and the gap is structural: no writer exists tree-wide, no ingest RPC exists at HEAD, and Python is gRPC-client-only by architecture. Widening 106l would put a Go writer inside a ticket whose close bar is the serving surface. | Widening TKT-106l (rejected: forks its close bar across two languages and two owners); deferring to the parent (rejected: the parent's close bar is already gated on its children — an unnamed handoff is how the 10-09 enrollment-deferral misaiming happened). |
| 2026-10-10 | One `StoreEmbeddings` RPC with a batch-capable `repeated` request shape, called with a single item today | Registration/update writes one vector per provider now, but backfill after a model upgrade is inherently batch — the same call shape serves both without a second RPC. Consistent with the file's existing style (`RetrieveRequest` already carries a `repeated int32 int8_vector`). | One RPC per embedding (rejected: N round trips for backfill); a streaming RPC (rejected: overkill for the row counts involved, adds flow-control surface this ticket does not need). |
| 2026-10-10 | The writer owns write-time staleness: a changed `model_version` invalidates the provider's prior rows; scheduled backfill is out of scope | ADR-019's model-upgrade risk is about stale vectors being *served*, and write-time invalidation closes that window at the only moment the writer already touches the rows. `is_stale` exists in the schema and is already consumed by the 106j retrieve path. | Cron-style recompute in this ticket (rejected: adds a scheduling surface and a trigger policy this ticket does not own); no invalidation (rejected: leaves ADR-019's named risk open). |
| 2026-10-10 | The per-provider write is an upsert in one transaction | `000032` has no unique constraint on `provider_id` (primary key is the surrogate `id`), so a plain insert makes re-registration append a second row — unbounded growth plus duplicate ANN candidates, since the retrieve query has no dedup. | Plain insert (rejected: duplicate rows per provider, unbounded growth); add a unique constraint via migration (rejected: invokes the Go-first DDL chain for a constraint the writer can enforce transactionally, and TKT-106h owns the schema). |
| 2026-10-10 | The int8-quantized Go field stands; the writer quantizes the 768 floats at the boundary, and `migrate diff` is re-run to prove a zero DDL delta | The Go field is `Embedding []int32` and both the migration and the model document int8 quantization; 106l delivers raw floats. Quantizing at the ingest boundary keeps the stored representation and the schema owner untouched. If the implementer instead changes the field type, migration policy makes the proof mandatory: re-run `migrate diff` and show zero DDL delta. | Changing the column to `vector` of floats (rejected: schema churn on a `done` ticket's migration, and the quantized representation was a deliberate ADR-era choice); dropping precision silently with no bar (rejected: unverifiable quantization). |
| 2026-10-10 | Stub regeneration is the implementer's step, with the sanctioned runner named | `make -C apps/core proto` runs `buf generate --template buf.gen.yaml`; the `internal/grpc/pb/` output is checked in per `apps/core/buf.gen.yaml`'s committed-per-directive note (the `TKT-058` never-commit rule was reversed 2026-10-07), so regenerated stubs are slice scope and stage with the commit. | Hand-editing generated files (rejected: the codegen overwrites them); a new build target (rejected: one already exists). |
| 2026-10-10 | The 106l HTTP boundary is stubbed in-process in tests, with the stub contract recorded as a decision row | 106l's service is an HTTP client of a separately-launched `vllm serve` process; house rule 5 bars starting servers in tests, so the stub is the only honest seam — and per the 106m precedent the stub contract belongs in the Decision log, not just in Risks. | Live-endpoint tests (rejected: house rule 5); no stub, writer tested only against fixtures with no boundary contract (rejected: the seam is the ticket's whole point). |
| 2026-10-10 | The unresolved-to-resolved revision transition invalidates prior rows like any other version change | `bge-base-en-v1.5@unknown` is a legitimate value, but it carries no information about what produced it; when an operator later sets `EMBEDDING_MODEL_REVISION`, the stamp changes and prior rows must be treated as suspect under the same staleness rule — otherwise unresolved vectors are silently served as if pinned. | Treating `@unknown` as "never stale" (rejected: defeats the staleness rule exactly when it matters); refusing to persist unresolved vectors (rejected: registration would block on an operator setting nobody has promised to set). |
| 2026-10-10 | No migration is owed | `000032` already carries `embedding`, `model_version`, `model_dimension`, and `is_stale`; the Go model mirrors them. Adding columns would duplicate the schema owner ([TKT-106h](TKT-106h-search-db-schema.md), `done`). | New migration (rejected: model≡SQL chain with nothing to add). |
| 2026-10-10 | Priority P3 | Enabling work on accepted decisions (ADR-019 D1, ADR-018 D6) — the pipeline stage exists and has simply never been fed, so nothing that worked stopped working. | P2 (rejected: no committed code loses or corrupts data — the table is empty, not wrong); P4/P5 (rejected: not a hardening or venue/pipeline task). |
| 2026-10-10 | Renumbered TKT-253 → TKT-106n, superseding the ID in the cut row above | The decomposition rule ([docs/tickets/README.md](../../README.md)) cuts feature slices as lettered children of their parent; this ticket's Depends, Scope, and ACs are all 106-family work, and it was numbered 253 by default at cut time without that argument ever being made. The 2026-10-09 TKT-251 → TKT-125k/l renumber is the on-disk precedent. | Keeping TKT-253 (rejected: a fresh number for family work orphans it from the parent's subticket map and the family discoverability the letters exist for). |

## Acceptance criteria

- [ ] **AC1** — the ingest RPC is declared. Pass bar: `rg -n 'rpc StoreEmbeddings' proto/csprng/search/v1/search.proto` → exit 0, exactly one matching line.
- [ ] **AC2** — the generated stubs carry the RPC. Pass bar: `rg -c 'StoreEmbeddings' apps/core/internal/grpc/pb/csprng/search/v1/search_grpc.pb.go` → ≥ 1 (regeneration proof — the stubs are checked in, per Plan step 1).
- [ ] **AC3** — the writer persists the contract: a 768-column vector, `model_version` verbatim including the unresolved-revision stamp `bge-base-en-v1.5@unknown`, and `model_dimension` derived from the vector length. Pass bar: `go test ./internal/server/ -run TestStoreEmbeddingsPersistsContract -v -count=1` → exit 0 (cwd `apps/core`; implementer-created test).
- [ ] **AC4** — `model_version` is persisted verbatim, including `bge-base-en-v1.5@unknown`. Pass bar: `go test ./internal/server/ -run TestStoreEmbeddingsPersistsModelVersionVerbatim -v -count=1` → exit 0 (implementer-created test).
- [ ] **AC5** — a changed `model_version` invalidates the provider's prior rows, and an unresolved-to-resolved transition does too. Pass bar: `go test ./internal/server/ -run TestStoreEmbeddingsInvalidatesOnVersionChange -v -count=1` → exit 0 (implementer-created test).
- [ ] **AC6** — the write is an upsert: a re-store leaves exactly one row per provider. Pass bar: `go test ./internal/server/ -run TestStoreEmbeddingsIdempotentPerProvider -v -count=1` → exit 0 (implementer-created test).
- [ ] **AC7** — cross-tenant isolation negative, NON-SKIPPABLE, on the sanctioned venue (15432, never 5432): a row scoped to another tenant is never written or readable. The test carries its **own** fail-closed venue probe (DSN guard, `pg_isready`, pgvector + `CREATE SCHEMA` asserts) using `t.Fatal` — it must **not** reuse the in-package `pingFetchVenue` helper, which `t.Skipf`s; mirror `internal/ranking/isolation_test.go`. A missing venue calls `t.Fatal` (no `t.Skip` path exists). Pass bar: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./internal/server/ -run TestStoreEmbeddingsCrossTenantIsolation -v -count=1` → exit 0, zero cross-tenant rows (implementer-created test).
- [ ] **AC8** — the registration seam is invocable from a named non-test Go file, with stubs excluded from the count. Pass bar: `rg -l 'StoreEmbeddings' apps/core --glob '!*_test.go' --glob '!**/grpc/pb/**'` → ≥ 1 named handler file, and `go test ./internal/server/ -run TestRegistrationSeamCallsWriter -v -count=1` → exit 0 (implementer-created test).
- [ ] **AC9** — the package suite is green. Pass bar: `go test ./internal/server/ -count=1` → exit 0 (cwd `apps/core`).
- [ ] **AC10** — `go vet` is clean on the package. Pass bar: `go vet ./internal/server/` → exit 0 (zero output).
- [ ] **AC11** — no new license issues. Pass bar: `go list -m all | rg -i 'GPL|AGPL'` → exit 1 (zero hits).
- [ ] **AC12** — no migration is owed (columns already exist) and no DDL delta if the field type changes. Pass bar: `rg -c 'model_version|model_dimension|is_stale' apps/core/migrations/000032_provider_embeddings.up.sql` → ≥ 3 matches, and `git status --porcelain -- apps/core/migrations/` → empty (no new or edited migration).
- [ ] **AC13** — doc-integrity gate green. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 (REGRESSION=0).

## Verification

- Filled at implementation time with the exact commands above and their outputs.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | backend-dev | Implementation | pending |
| — | backend-testing | QA gate: `go test ./internal/server/ -count=1` + coverage (cwd `apps/core`) | pending |
| — | backend-qa | Static gate: `go vet ./internal/server/` | pending |
| — | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending |
| — | backend-lead | Close verdict + commits: `<full SHA> <subject>` | pending |

## Risks / open questions

- **Proto interleave:** `proto/csprng/search/v1/search.proto` carries another lane's uncommitted `FilterByAvailability` hunk. Plan step 1's protocol is mandatory — a swept stage would absorb foreign scope and corrupt revert (see the interleave escalation rule in `docs/house-rules.md`).
- **Registration handoff:** the caller lands in the [TKT-050](TKT-050-provider-journey-impl.md) family (currently `draft`, blocked by TKT-049). Entry state for that lane: this ticket's exported writer seam exists and its AC8 test names the invocation. Owner: the TKT-050 lane; trigger: TKT-050 opens.
- **Backfill trigger:** owned by parent [TKT-106](TKT-106-search-pipeline-implementation.md) — record the trigger when the first real model-upgrade version change lands.
- **Stub boundaries:** TKT-106l's `/v1/embeddings` is an HTTP client of a separate `vllm serve` process; the seam tests stub that upstream in-process (house rule 5).
- **`bge-base-en-v1.5@unknown` versions will exist in practice** until an operator sets `EMBEDDING_MODEL_REVISION`; AC4's verbatim bar is the guard, and the staleness rule treats the unresolved stamp as a legitimate value that still invalidates on transition.
- **Quantization precision:** int8 quantization at the boundary is the recorded choice; the measured recall impact is not benchmarked here and belongs to the retrieval owner.
- Workspace is dirty with other lanes' work; stage only owned files.
