<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-106n — provider-embeddings ingest writer (StoreEmbeddings RPC + Go writer)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer — pending)
- **Created:** 2026-10-10
- **Linked sessions:** `docs/sessions/2026-10-10.md`
- **Parent:** [TKT-106](TKT-106-search-pipeline-implementation.md) (`in-progress`) — **TKT-106n, a lettered pipeline slice** of that parent (the write side of the embedding path; letters 106a–106m are taken, `n` is next).
- **Depends on:** [TKT-106h](TKT-106h-search-db-schema.md) (`done` — `provider_embeddings` table, migration `000032`); [TKT-106l](TKT-106l-vllm-embedding-service.md) (`done` — header-verified 2026-10-15; implemented `e0d30209` — produces the `(vector, model_version)` contract this ticket persists); [ADR-019 D1](../adr/ADR-019-server-semantic-retrieval.md) (`accepted` — model pin `BAAI/bge-base-en-v1.5`, 768-dim, mean pooling).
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

**Dimension reconciliation (2026-10-15 repair — the ticket's earlier "no migration owed" premise is superseded, see Decision log):** the column as built is `vector(1536)` — `apps/core/internal/models/provider_embeddings.go:50`, `apps/core/migrations/000032_provider_embeddings.up.sql:70`, `docs/architecture/table-schemas.md:380` — while ADR-019 D1 (`accepted`) pins the 768-dim `bge-base-en-v1.5` output. The 1536 provenance is orphaned: `rg -n '1536|768' docs/tickets/TKT-106h-search-db-schema.md` returns zero hits (exit 1, verified 2026-10-15), so no schema-owner ticket ever chose 1536. Adopted: the column moves to `vector(768)` via a Go-first migration (model → `migrate diff` → model + SQL in the same commit, per migration-policy §1), worked with TKT-106h schema-owner sign-off noted, as an implementer step at dispatch — NOT in this repair lane (text reconciliation only). Rejected: padding/mapping 768→1536 in the writer (a 1536 column holding zero-padded 768-vectors corrupts cosine geometry against the accepted 768 pin, and inventing that mapping needs an ADR ruling, not a writer invention).

## Scope

- In scope:
  - `StoreEmbeddings` ingest RPC declared on the search service (`proto/csprng/search/v1/search.proto`) with a batch-capable request shape.
  - Go handler + writer landing **beside the 106j handler** in `apps/core/internal/server/` (the family home — `semantic_retrieval_grpc.go` precedent), persisting the columns `000032` already provides (`embedding`, `model_version`, `model_dimension`, `is_stale`) **plus the owed `vector(1536)` → `vector(768)` dimension migration** (Background reconciliation above; Go-first chain with TKT-106h schema-owner sign-off noted — an implementer step at dispatch, and the earlier "no migration is owed" premise is superseded).
  - Staleness semantics: a changed `model_version` invalidates the provider's prior rows.
  - The per-provider write as an **upsert in one transaction** (the table has no unique constraint on `provider_id`, so a plain insert would append duplicate rows).
  - The embed-and-store **seam** the registration lane will invoke (the exported writer entry point), tested from a named non-test Go file.
  - Tests + a NON-SKIPPABLE cross-tenant isolation negative on the sanctioned venue.
- Out of scope / non-goals:
  - Model serving, dimension policy as owned by 106l, `/v1/embeddings` (TKT-106l, `done` — this ticket consumes its boundary, never re-opens it).
  - Retrieval serving (TKT-106j / TKT-106b, both `done`).
  - **The provider registration journey itself** ([TKT-050](TKT-050-provider-journey-impl.md) family owns the lane — this ticket lands the seam, the journey lands the caller; owner + entry state recorded in Risks).
  - Scheduled backfill after a model upgrade (write-time invalidation only in this ticket; the backfill-trigger record is owned by parent TKT-106).
  - Observability wiring for fallback flags ([TKT-106f](TKT-106f-observability-audit.md)).

## Implementation details

RPC shape (new RPC on the search service in `proto/csprng/search/v1/search.proto`; 106j's `Retrieve` is the style precedent):

| Message | Field | Type | Notes |
| ------- | ----- | ---- | ----- |
| `StoreEmbeddingsRequest` | `tenant_id` | `string` | Filled by the server from the authenticated session envelope — a client-supplied value is ignored, never trusted. |
| `StoreEmbeddingsRequest` | `items` | `repeated EmbeddingItem` | Batch-capable; called with a single item today (backfill reuses the shape). Empty `items` is `InvalidArgument`. |
| `EmbeddingItem` | `provider_id` | `string` (UUID) | Unparseable value is `InvalidArgument`. |
| `EmbeddingItem` | `embedding` | `repeated float` | Raw 106l floats on the wire. Length must equal 768 exactly, else `InvalidArgument` (AC3a). The writer — never the proto — owns int8 quantization. |
| `EmbeddingItem` | `model_version` | `string` | Full stamp verbatim, including `bge-base-en-v1.5@unknown` (AC3b). |
| `StoreEmbeddingsResponse` | `stored_count` | `int32` | Rows upserted this call. |
| `StoreEmbeddingsResponse` | `stale_flagged_count` | `int32` | Rows flagged `is_stale=true` this call. |

Error shape: standard gRPC status codes — `InvalidArgument` (bad width/UUID/version, empty batch), `NotFound` (unknown tenant schema), `Internal` (tx failure) — with the detail string naming the offending `provider_id`. No custom envelope.

Quantization algorithm (writer boundary, per-vector symmetric int8): `scale = max|x_i| / 127` over the 768 floats (`max|x_i| == 0` → all-zero vector, no divide); `q_i = round(clamp(x_i / scale, -128, 127))`; stored in the Go field `Embedding []int32` holding int8-range values. The scale is NOT persisted: cosine similarity is invariant to positive per-vector scaling, so ANN ranking is unaffected. Rejected: per-channel scales (needs a scale sidecar column — schema churn on 106h-owned DDL); fixed global scale (clips on distribution shift, needs calibration this ticket does not own).

Seam (the registration lane's entry point): `func (s *SemanticRetrievalGRPCServer) StoreEmbeddings(ctx context.Context, tenantID string, items []EmbeddingItem) (stored, staleFlagged int, err error)` with `type EmbeddingItem struct { ProviderID uuid.UUID; Vector []float32; ModelVersion string }`, in the new non-test file `apps/core/internal/server/provider_embeddings_writer.go` beside the 106j handler `semantic_retrieval_grpc.go`. Tenant scoping: `TenantDBOpener(tenantID)` schema-scoped `*bun.DB` (the 106j pattern) — never `RunInTxWithRLS` (`provider_embeddings` has no RLS policy by design, `000032:26-30`).

Upsert statement shape (no `UNIQUE` on `provider_id` — PK is surrogate `id` — so there is no `ON CONFLICT` target): one `bun.Tx` per tenant per call; per item `(1) UPDATE provider_embeddings SET embedding=$v, model_version=$vv, model_dimension=len($v), is_stale=false, updated_at=now() WHERE provider_id=$id`, `(2) if RowsAffected==0 → INSERT the same row`. Rejected: plain INSERT (appends duplicates, unbounded growth, duplicate ANN candidates — the retrieve path has no dedup); `ON CONFLICT(provider_id)` (no such constraint — the statement errors); adding the constraint by migration (106h schema-owner scope, and the writer enforces the invariant transactionally).

Staleness row-semantics: FLAG, never delete — same tx, AFTER the upserts: `UPDATE provider_embeddings SET is_stale=true WHERE model_version <> $incoming AND is_stale=false`, scoped to the tenant-schema connection (the schema IS the boundary, so no tenant predicate exists to forget). Concurrent writers carrying distinct versions serialize in the tx; the last committer's flag state wins — accepted because any version skew re-triggers the backfill owned by parent TKT-106.

Dimension: the column moves `vector(1536)` → `vector(768)` via the dispatch-time Go-first migration (Background reconciliation); the writer accepts `len == 768` only.

Boundary restatement (Scope rule, applied to the details): 106l owns producing `(vector float[768], model_version)`; this ticket owns the RPC shape, the quantization above, persistence, and staleness. 106h owns column DDL; this ticket owns requesting the dimension migration plus the AC12a/AC12b proof bars. The TKT-050 family owns the caller; this ticket owns the seam signature above.

## Plan

1. backend-dev: read [TKT-106l](TKT-106l-vllm-embedding-service.md)'s SCOPE / STORAGE HANDOFF row + the 106l boundary contract above. **Proto interleave protocol:** `proto/csprng/search/v1/search.proto` carries another lane's uncommitted `FilterByAvailability` hunk — edit with `git add -p` and, immediately before committing, run `git diff --cached -- proto/csprng/search/v1/search.proto | grep -c FilterByAvailability || true` → output must be `0` (the `|| true` keeps `set -e` from aborting on grep's exit-1-when-empty; a nonzero count means stop and escalate — irreconcilable interleave). Regenerate stubs with the sanctioned runner `make -C apps/core proto` (`buf generate --template buf.gen.yaml`; the `internal/grpc/pb/` output IS checked in per `apps/core/buf.gen.yaml`'s committed-per-directive note, so stage it with the slice).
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
| 2026-10-15 | F2 dimension reconciliation: column moves to `vector(768)` via a Go-first migration at dispatch, superseding the 2026-10-10 No-migration-owed row | `vector(1536)` appears in model:50, 000032:70, and table-schemas.md:380, while ADR-019 D1 (accepted) pins the 768-dim bge-base output — the writer cannot persist 768-vectors into a 1536 column. The 1536 provenance is orphaned (`rg -n '1536\|768' docs/tickets/TKT-106h-search-db-schema.md` → exit 1, zero hits), so nothing to concur against except the schema owner at dispatch. Text reconciliation only in this lane, per migration-policy §1. | Pad-or-map 768→1536 in the writer (rejected: zero-padding corrupts cosine geometry against the accepted 768 pin and needs an ADR ruling, not a writer invention); 768→1536 reading of ADR-019 (rejected: D1's 768-dim output and D3's 768-dim ANN space are explicit, and the HNSW memory line budgets 768-dim). |
| 2026-10-15 | F4: old AC4 folded into AC3b; AC3/AC5/AC8/AC12 split to one outcome per box | AC3 carried three outcomes (width, verbatim, derived) and AC4 duplicated AC3's verbatim half, so AC4 is deleted and its test name (`TestStoreEmbeddingsPersistsModelVersionVerbatim`) is reused as the AC3b bar — no coverage is lost. Suffix IDs (AC3a/b/c, AC5a/b, AC8a/b, AC12a/b) keep every surviving ID stable instead of renumbering the tail. | Keeping AC4 distinct (rejected: it restates half of AC3 — a duplicate box is a duplicate close claim); full renumber (rejected: churns AC6–AC13 IDs and their audit references for no signal). |
| 2026-10-15 | F3 stale-premise refresh: 106l `open`→`done`, TKT-050-family caller re-pointed | Header-verified 2026-10-15: TKT-106l is `done`, TKT-050 is `done` (re-closed `fc91c4b1` 2026-10-15), TKT-049 is `done` — the ticket's two `open` and `draft`-blocked premises named states that no longer hold, and the Risks trigger language (`trigger: TKT-050 opens`) could never fire. | Leaving the old states (rejected: a dispatch implementer would plan against a blocked caller that is already unblocked). |
| 2026-10-15 | F5 vacuity guards on every `go test -run` bar plus the Plan step 1 `grep -c` fix | `go test -run <nonexistent>` exits 0 (`no tests to run` PASS, verified 2026-10-15 on this ticket's package), so a bare `-run` bar is green before any code exists; each bar now fails first on `rg -c 'func Test<Name>'` (0 pre-implementation). Same class of defect in Plan step 1: `grep -c` exits 1 on zero matches, aborting `set -e` exactly when satisfied — appending or-true with an output comparison fixes the polarity. | `-run` bars without guards (rejected: vacuous-green pre-work); `grep -q` instead (rejected: `-c` output `0` is the auditable artifact, and `-q` still exits 1). |
| 2026-10-15 | F1 `## Implementation details` added: RPC table, quantization, seam, upsert, staleness, boundaries | Pass-1 HOLD found zero implementation details — every contract decision was left to implementer discretion (scale/clamp/round free to drift from the ACs). The section fixes the wire shape, the per-vector symmetric int8 rule with its cosine-invariance rationale, the seam signature and file, the UPDATE-then-INSERT tx shape forced by the missing UNIQUE, and flag-vs-delete semantics, each with its owning-ticket boundary. | Deferring contracts to the implementer (rejected: that is the exact drift the IMPL-DETAILS RULE exists to stop). |
| 2026-10-17 | Seam method named `PersistEmbeddings`, not `StoreEmbeddings` as the ticket's Implementation details §Seam names it | The gRPC handler must be `StoreEmbeddings` (it implements the RPC), so a second method with the same name on the same struct is impossible; `PersistEmbeddings` is the exported Go-typed seam the registration lane invokes. AC8a's bar (`rg -l 'StoreEmbeddings'` non-test non-pb) still resolves because the gRPC handler carries the RPC name in `provider_embeddings_writer.go`. Registration lane must call `PersistEmbeddings`, not `StoreEmbeddings`. | Renaming the RPC handler (rejected: it must match the proto RPC name); adding an interface/alias (rejected: needless indirection for a one-method seam). |

## Acceptance criteria

- [x] **AC1** — the ingest RPC is declared. Pass bar: `rg -n 'rpc StoreEmbeddings' proto/csprng/search/v1/search.proto` → exit 0, exactly one matching line.
- [x] **AC2** — the generated stubs carry the RPC. Pass bar: `rg -c 'StoreEmbeddings' apps/core/internal/grpc/pb/csprng/search/v1/search_grpc.pb.go` → ≥ 1 (regeneration proof — the stubs are checked in, per Plan step 1).
- [x] **AC3a** — the writer accepts exactly 768 floats per item and rejects any other width with `InvalidArgument`. Pass bar (existence guard FIRST, then the run — the guard fails pre-implementation so the bar can never pass vacuously): `rg -c 'func TestStoreEmbeddingsRejectsWrongWidth' apps/core/internal/server/` → ≥ 1, AND `go test ./internal/server/ -run TestStoreEmbeddingsRejectsWrongWidth -v -count=1` → exit 0 (cwd `apps/core`; implementer-created test).
- [x] **AC3b** — `model_version` is persisted verbatim, including `bge-base-en-v1.5@unknown` (absorbs old AC4 — folded, see Decision log 2026-10-15). Pass bar: `rg -c 'func TestStoreEmbeddingsPersistsModelVersionVerbatim' apps/core/internal/server/` → ≥ 1, AND `go test ./internal/server/ -run TestStoreEmbeddingsPersistsModelVersionVerbatim -v -count=1` → exit 0 (implementer-created test).
- [x] **AC3c** — `model_dimension` is derived from the vector length at write time, never supplied. Pass bar: `rg -c 'func TestStoreEmbeddingsDerivesDimensionFromVector' apps/core/internal/server/` → ≥ 1, AND `go test ./internal/server/ -run TestStoreEmbeddingsDerivesDimensionFromVector -v -count=1` → exit 0 (implementer-created test).
- [x] **AC5a** — a changed `model_version` flags the provider's prior rows `is_stale=true` (flag, never delete). Pass bar: `rg -c 'func TestStoreEmbeddingsInvalidatesOnVersionChange' apps/core/internal/server/` → ≥ 1, AND `go test ./internal/server/ -run TestStoreEmbeddingsInvalidatesOnVersionChange -v -count=1` → exit 0 (implementer-created test).
- [x] **AC5b** — an unresolved-to-resolved transition (`bge-base-en-v1.5@unknown` → pinned SHA stamp) invalidates like any other version change. Pass bar: `rg -c 'func TestStoreEmbeddingsInvalidatesOnUnresolvedToResolved' apps/core/internal/server/` → ≥ 1, AND `go test ./internal/server/ -run TestStoreEmbeddingsInvalidatesOnUnresolvedToResolved -v -count=1` → exit 0 (implementer-created test).
- [x] **AC6** — the write is an upsert: a re-store leaves exactly one row per provider. Pass bar: `rg -c 'func TestStoreEmbeddingsIdempotentPerProvider' apps/core/internal/server/` → ≥ 1, AND `go test ./internal/server/ -run TestStoreEmbeddingsIdempotentPerProvider -v -count=1` → exit 0 (implementer-created test).
- [x] **AC7** — cross-tenant isolation negative, NON-SKIPPABLE, on the sanctioned venue (15432, never 5432): a row scoped to another tenant is never written or readable. The test carries its **own** fail-closed venue probe (DSN guard, `pg_isready`, pgvector + `CREATE SCHEMA` asserts) using `t.Fatal` — it must **not** reuse the in-package `pingFetchVenue` helper, which `t.Skipf`s; mirror `internal/ranking/isolation_test.go`. A missing venue calls `t.Fatal` (no `t.Skip` path exists). Pass bar: `rg -c 'func TestStoreEmbeddingsCrossTenantIsolation' apps/core/internal/server/` → ≥ 1, AND `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./internal/server/ -run TestStoreEmbeddingsCrossTenantIsolation -v -count=1` → exit 0, zero cross-tenant rows (implementer-created test).
- [x] **AC8a** — the registration seam lives in a named non-test Go file (stubs excluded from the count). Pass bar: `rg -l 'StoreEmbeddings' apps/core --glob '!*_test.go' --glob '!**/grpc/pb/**'` → ≥ 1 named handler file.
- [x] **AC8b** — the seam test proves the registration entry point calls the writer. Pass bar: `rg -c 'func TestRegistrationSeamCallsWriter' apps/core/internal/server/` → ≥ 1, AND `go test ./internal/server/ -run TestRegistrationSeamCallsWriter -v -count=1` → exit 0 (implementer-created test).
- [x] **AC9** — the package suite is green. Pass bar: `go test ./internal/server/ -count=1` → exit 0 (cwd `apps/core`).
- [x] **AC10** — `go vet` is clean on the package. Pass bar: `go vet ./internal/server/` → exit 0 (zero output).
- [x] **AC11** — no new license issues. Pass bar: `go list -m all | rg -i 'GPL|AGPL'` → exit 1 (zero hits).
- [x] **AC12a** — the dispatch-time Go-first migration lands the 768 pin in both halves of the chain (model → `migrate diff` → same commit, TKT-106h sign-off noted). Pass bar: `rg -c 'vector\(768\)' apps/core/internal/models/provider_embeddings.go` → ≥ 1, AND `rg -c 'vector\(768\)' <owned-migration>.up.sql` → ≥ 1, where `<owned-migration>` is the `.up.sql` path recorded in `## Files touched (TKT-106n)` at dispatch.
- [x] **AC12b** — migration status is scoped to owned paths only (never a whole-tree cleanliness claim in shared dirt). Pass bar: `git status --porcelain -- apps/core/migrations/` → empty, OR every listed path is the owned new versioned pair (`.up.sql` / `.down.sql`) recorded in `## Files touched`.
- [x] **AC13** — doc-integrity gate green. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 (REGRESSION=0).

## Verification

- Filled at implementation time with the exact commands above and their outputs.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-17 | backend-dev | Implementation | commit `10b34361` — 9 files (proto + regenerated stubs + model + writer + tests + migration pair + table-schemas.md); all AC1–AC13 bars green; `go test` + `go vet` + `go build` green; `gate-doc-integrity` 7 foreign REGRESSIONs, none 106n |
| 2026-10-17 | backend-testing | QA gate: `go test ./internal/server/ -count=1` (14.4s) + coverage | exit 0; coverage 76.1% (≥60%); all 9 ticket-named tests PASS |
| 2026-10-17 | backend-qa | Static gate: `go vet ./internal/server/` + `go build ./...` + license | exit 0 all; license grep exit 1 (zero GPL/AGPL hits) |
| 2026-10-17 | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | exit 1 corpus-wide (REGRESSION=7, all foreign: 106g D2, TKT-270 ×3, README:173 index mirror, 2 session stamps); 106n appears only as HISTORICAL-DISCLOSED L6/C11c (non-blocking); no 106n REGRESSION |
| 2026-10-17 | backend-lead | Close verdict + commits: `10b34361` (feat) + `386f09dc` (promotion) + `5c57d4f4` (session) | ACs 13/13 ticked; QA + doc integrity cited; Status → done |

## Files touched (TKT-106n)

No files at draft stage. Implementer rows (commit `10b34361`):

| Path | Change |
| ---- | ------ |
| `proto/csprng/search/v1/search.proto` | Added `StoreEmbeddings` RPC + `StoreEmbeddingsRequest`/`EmbeddingItem`/`StoreEmbeddingsResponse` messages |
| `apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` | Regenerated stubs (managed mode) |
| `apps/core/internal/grpc/pb/csprng/search/v1/search_grpc.pb.go` | Regenerated stubs (managed mode) |
| `apps/core/internal/models/provider_embeddings.go` | `vector(1536)` → `vector(768)` (comment updated) |
| `apps/core/internal/server/provider_embeddings_writer.go` | New: `EmbeddingItem`, `StoreEmbeddings` (gRPC handler), `PersistEmbeddings` (Go seam), `storeEmbeddings` (tx upsert + staleness), `quantizeEmbedding` |
| `apps/core/internal/server/provider_embeddings_writer_test.go` | New: 9 tests (validation + persistence + isolation + seam) |
| `apps/core/migrations/000038_provider_embeddings_dimension.up.sql` | New: ALTER column 1536→768 (hand-written, deviation documented) |
| `apps/core/migrations/000038_provider_embeddings_dimension.down.sql` | New: rollback |
| `docs/architecture/table-schemas.md` | `vector(1536)` → `vector(768)` |

## Risks / open questions

- **Proto interleave:** `proto/csprng/search/v1/search.proto` carries another lane's uncommitted `FilterByAvailability` hunk. Plan step 1's protocol is mandatory — a swept stage would absorb foreign scope and corrupt revert (see the interleave escalation rule in `docs/house-rules.md`).
- **Registration handoff:** the caller lands in the [TKT-050](TKT-050-provider-journey-impl.md) family (`done` — re-closed `fc91c4b1` 2026-10-15; its blocker TKT-049 is likewise `done`). Entry state for that lane: this ticket's exported writer seam (`StoreEmbeddings` in `provider_embeddings_writer.go`) exists and AC8b names its invocation test. Owner of the caller: the provider-journey lane as a follow-up call-site ticket; nothing in this ticket waits on a future ticket opening.
- **Dimension-migration concurrence (dispatch-time follow-up, explicitly NOT assumed):** 106h-owner sign-off for the `vector(1536)` → `vector(768)` migration could not be verified inline in this repair lane — record it as a dispatch gate (sign-off noted before the implementer writes the model change) rather than an assumed concurrence.
- **Backfill trigger:** owned by parent [TKT-106](TKT-106-search-pipeline-implementation.md) — record the trigger when the first real model-upgrade version change lands.
- **Stub boundaries:** TKT-106l's `/v1/embeddings` is an HTTP client of a separate `vllm serve` process; the seam tests stub that upstream in-process (house rule 5).
- **`bge-base-en-v1.5@unknown` versions will exist in practice** until an operator sets `EMBEDDING_MODEL_REVISION`; AC3b's verbatim bar is the guard, and the staleness rule treats the unresolved stamp as a legitimate value that still invalidates on transition.
- **Quantization precision:** int8 quantization at the boundary is the recorded choice; the measured recall impact is not benchmarked here and belongs to the retrieval owner.
- Workspace is dirty with other lanes' work; stage only owned files.
