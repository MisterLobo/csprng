# ADR-019 — Server-Side Semantic Retrieval (pgvector ANN, embedding model, index construction)

- **Status:** accepted
- **Created:** 2026-09-18
- **Tags:** architecture, backend, security
- **References:** `docs/architecture/search-pipeline.md` Stage 2, `docs/architecture/tech-stacks.md` (P runtime, vLLM, pgvector), `docs/architecture/tenancy-data.md`, `docs/tickets/TKT-106b-server-semantic-retrieval.md`, `docs/adr/ADR-018-discovery-search-pipeline.md`
- **Related tickets:** TKT-106b (server-side semantic retrieval), TKT-106a (client pipeline, in-progress)
- **Replaces deferred:** TKT-105 deferred #1 (embedding model selection), TKT-105 deferred #2 (vector index construction)

## Purpose

This ADR resolves the two deferred decisions that block TKT-106b (server-side semantic retrieval): (1) which embedding model the P runtime serves via vLLM for provider-side content, and (2) how the pgvector index is constructed for per-tenant ANN retrieval. It also clarifies the embedding-space relationship between client-side (TKT-106a) and server-side (TKT-106b) vectors, given the client currently ships hash-based vectors pending the oxionnx integration.

## Decisions (with reasoning)

_(To be filled after research review — draft structure below)_

### D1 — Embedding model selection (server-side, resolves TKT-105 deferred #1)

| #   | Model                                 | Params | Size    | MTEB  | vLLM arch       | License            |
| --- | ------------------------------------- | ------ | ------- | ----- | --------------- | ------------------ |
| 1   | `BAAI/bge-base-en-v1.5`               | 440M   | ~1.2 GB | 56.09 | BertModel       | Apache-2.0 ✓ GREEN |
| 2   | `intfloat/multilingual-e5-base`       | 560M   | ~2.2 GB | 58.59 | XLMRobertaModel | MIT ✓ GREEN        |
| 3   | `Qwen/Qwen3-Embedding-0.6B`           | 600M   | ~2.4 GB | —     | Qwen3Model      | Apache-2.0 ✓ GREEN |
| 4   | `Snowflake/snowflake-arctic-embed-xs` | —      | —       | —     | —               | Apache-2.0 ✓ GREEN |

**Recommendation:** `BAAI/bge-base-en-v1.5` (Apache-2.0, MTEB 56.09, BertModel architecture with native vLLM support, ~1.2 GB fits comfortably in a single GPU alongside vLLM).

_Reasoning:_ bge-base-en-v1.5 is the strongest Apache-2.0 option with a proven vLLM BertModel implementation. It uses mean pooling (sentence-level embedding), 768-dim output — the standard for semantic retrieval. The model is widely used in production RAG pipelines. The Apache-2.0 license is already cleared in the license registry. Alternative multilingual-e5-base is MIT (also cleared) but heavier and XLM-R architecture; Qwen3-Embedding-0.6B is newer with less vLLM deployment track record; snowflake-arctic-embed-xs is untested at this scale.

_Alternatives rejected:_ google/embeddinggemma-300m (requires Google ToU acceptance — legal risk); Ogma family (CC-BY-NC-4.0 = RED); intfloat/multilingual-e5-base (heavier, multilingual not yet needed); Qwen3-Embedding-0.6B (newer, less production deployment evidence).

### D2 — Vector index construction (resolves TKT-105 deferred #2)

**Recommendation:** Per-tenant pgvector HNSW index with default parameters `m = 16`, `ef_construction = 64`, `ef_search = 40`. Index maintained inside the Percona schema-per-tenant (already established by ADR-003).

_Reasoning:_ Per-tenant isolation is required by the data architecture (ADR-003 + tenancy-data.md). Schema-per-tenant already partitions all tenant data; the vector index follows the same boundary. HNSW is pgvector's ANN method — it provides sub-linear recall without the memory overhead of IVF. The parameters are conservative defaults (m=16 connections, ef_construction=64 for index build, ef_search=40 for query-time recall) and can be tuned per-tenant after measurement.

_Alternatives rejected:_ IVF (requires training data per tenant, unpredictable cold-start); flat index (exact but O(n) — does not scale); partitioned shared index (cross-tenant bleed risk violates tenancy-data.md).

### D3 — Client-server embedding space relationship

**Recommendation:** The client-side (TKT-106a) and server-side (TKT-106b) embedding models are independent at the query path. The server embeds provider-side content (service descriptions, provider profiles) at registration/update time using D1's model, producing 768-dim float32 vectors stored in pgvector. The client sends its int8_vector (384-dim, from whatever client model — currently hash, planned oxionnx/MiniLM) for query. The P runtime re-embeds the client's query using D1's model (768-dim), then performs ANN against the stored provider vectors. The client's int8_vector is transported for the search index payload but the server-side ANN query uses the freshly-computed 768-dim embedding.

_Reasoning:_ The client vector (384-dim hash or MiniLM) and server vector (768-dim bge-base) are in different dimensional spaces and cannot be directly compared. The server must compute its own query embedding for ANN. The client vector can still be stored as metadata (it captures client-side intent classification), but it is not the ANN query vector. This also means TKT-106b can proceed independently of TKT-106a's vector quality — the server embedding model is self-contained.

_Alternatives rejected:_ Requiring client and server to use the same model (rejected: client bundle size and wasm constraints make server-grade bge-base infeasible on-device); accepting client vector as ANN query (rejected: dimensional mismatch between 384-dim hash and 768-dim bge-base makes cross-space cosine meaningless).

## Deferred constructions (not decided in this ADR)

| #   | Deferred construction                                                    | Rationale                                                           |
| --- | ------------------------------------------------------------------------ | ------------------------------------------------------------------- |
| 1   | Re-ranker choice (EST and rubric axis weight composition)                | TKT-105 deferred #3; pure Go logic, weight values are configuration |
| 2   | Ranking-side privacy mechanisms (score-band shuffling, calibrated noise) | TKT-105 deferred #5                                                 |
| 3   | Multilingual taxonomy build                                              | TKT-105 deferred #4                                                 |
| 4   | Embedding model distribution (ONNX/WASM/native)                          | TKT-105 deferred #6                                                 |
| 5   | Cache key strategy and eviction                                          | TKT-105 deferred #10                                                |
| 6   | gRPC deadline enforcement details                                        | ADR-018 deferred #11                                                |
| 7   | ANN parameter tuning (m, ef_construction, ef_search per-tenant)          | Measurement-dependent; decide after baseline benchmark              |

## Risks / open questions

- **GPU memory** — vLLM + bge-base (~1.2 GB) plus the P runtime must fit in the deployment GPU. If the P runtime shares GPU with other services, memory budgeting is required.
- **Model upgrade vector re-index** — upgrading the embedding model invalidates all stored vectors (different output space). The index must be rebuilt for all tenants. Staleness flagging is required during re-index.
- **pgvector HNSW memory** — per-tenant HNSW index consumes ~768-dim × 4 bytes × m × 2 × row_count. At 10k provider vectors per tenant, this is ~2 GB per tenant worst-case; monitoring needed.
- **vLLM embedding throughput** — provider-side embedding at registration time is offline (not latency-critical), but batch updates during model upgrade need throughput measurement.

## Acceptance criteria

- [ ] ADR reviewed by architect + backend-lead + research-lead
- [ ] D1 model selection endorsed (or amended)
- [ ] D2 index construction endorsed
- [ ] D3 client-server embedding relationship endorsed
- [ ] TKT-106b ticket status updated to `open` with ADR link recorded

Supersession pointer (trail only, no reasoning change): **D3** is superseded by [ADR-035](./ADR-035-query-embedding-server-side-envelope.md) (draft, 2026-10-17) — `P` embeds the structured envelope + taxonomy tokens, not the query text. D1 and D2 remain in force; D1 carries a params/pooling factual correction recorded in ADR-035.
