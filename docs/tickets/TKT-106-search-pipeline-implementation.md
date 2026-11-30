# Ticket: Full AI search pipeline implementation (phased, client-first)

- **Type:** feature
- **Tags:** architecture, backend, frontend, security, docs
- **Status:** `in-progress` (Phase 1 — Client pipeline, TKT-106a started 2026-09-16; ADR-018 `accepted`)
- **Responsible agent:** architect (owner), backend-auth, frontend-lead, backend-lead
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Depends on:** TKT-105 (`docs/architecture/search-pipeline.md`, design ratified `eacd3f5`), TKT-011 (`docs/architecture/consumer-discovery.md`, five-rule contract)
- **Topology resolved per:** [ADR-018a — Search enrichment placement](../adr/ADR-018a-search-enrichment-placement.md) (accepted 2026-10-09; v1 path N→P→G→N, enrichment as versioned Go module, R out of v1 request path)
- **Sub-tickets:** [TKT-106a](TKT-106a-client-pipeline.md) (client pipeline), [TKT-106b](TKT-106b-server-semantic-retrieval.md) (server semantic retrieval), [TKT-106c](TKT-106c-availability-search-engine.md) (availability search engine), [TKT-106d](TKT-106d-graph-relation-enrichment.md) (graph/relation enrichment), [TKT-106e](TKT-106e-rubric-ranking-composition.md) (rubric ranking composition), [TKT-106f](TKT-106f-observability-audit.md) (observability + audit + delivery), [TKT-106g](TKT-106g-e2e-integration.md) (end-to-end integration + live proof), [TKT-106h](TKT-106h-search-db-schema.md) (database schema), [TKT-106i](TKT-106i-benchmark-spike.md) (benchmark spike), [TKT-106j](TKT-106j-semantic-retrieval-grpc-server.md) (semantic retrieval gRPC server), [TKT-106k](TKT-106k-graph-schema-apache-age.md) (graph schema, Apache AGE), [TKT-106l](TKT-106l-vllm-embedding-service.md) (vLLM embedding service), [TKT-106m](TKT-106m-c2-search-wiring.md) (C2 search wiring), [TKT-106n](TKT-106n-provider-embeddings-ingest-writer.md) (provider embeddings ingest writer), [TKT-106o](TKT-106o-discovery-http-endpoints.md) (discovery HTTP endpoints), [TKT-106p](TKT-106p-search-pipeline-production-wiring.md) (production wiring), [TKT-106q](TKT-106q-ai-grpc-error-passthrough.md) (AI gRPC error passthrough), [TKT-106r](TKT-106r-ai-proto-gencode-runtime-align.md) (AI proto gencode runtime align), [TKT-106s](TKT-106s-grpc-jwt-claims-tenant-interceptor.md) (gRPC JWT claims tenant interceptor), [TKT-106t](TKT-106t-grpc-contract-reorder.md) (gRPC contract reorder), [TKT-106u](TKT-106u-authz-migration-verification.md) (authz migration verification), [TKT-106v](TKT-106v-deny-path-telemetry.md) (deny-path telemetry), [TKT-106w](TKT-106w-integration-test-topology-update.md) (integration test topology update), [TKT-106x](TKT-106x-adr018b-doc-syncs.md) (ADR-018b doc syncs), [TKT-106y](TKT-106y-adr018b-g-side-reorder.md) (G-side reorder), [TKT-106z](TKT-106z-adr018b-p-side-embedding-service.md) (P-side embedding service)

## Goal

Implement the full AI-powered search pipeline end to end — plain natural-language query in, ranked bookable results out — following the TKT-105 design model. The pipeline is phased starting from the client side (on-device PII filter + intent parsing + embedding), then server-side stages (semantic retrieval, availability, graph, rubric, audit). Every stage obeys the five-rule contract (TKT-011) and the strict invariant that the server holds only the structured envelope + taxonomy tokens + int8 vector — no text.

## Background / context

The design is ratified in `docs/architecture/search-pipeline.md` (TKT-105, committed `eacd3f5`). The key architectural decision from the design thread is that **intent parsing + embedding happen entirely on-device** (client-side AI), and the server receives only `{structured_envelope, int8_vector, model_version}` — no free-form text of any kind. This satisfies TKT-011 Rule 3 ("server holds only structured envelope + taxonomy tokens") and makes PII-free-by-construction the only possible state.

The client runtime is `@csprng/web` (Next.js + React 19). The server runtime `P` (Python 3.12 + FastAPI) owns AI inference via vLLM (Apache-2.0, already cleared in the license registry). The `G` runtime (Go) owns business logic. The `R` runtime (Rust) owns the graph/relation plane. pgvector (PostgreSQL Licence) and Apache AGE (Apache-2.0) are the vector and graph extensions.

## Hard rule: end-to-end latency threshold

The search pipeline MUST complete within **5 seconds** end-to-end. This is a hard UX threshold — beyond 5 seconds, the experience degrades. The current per-stage budgets (~1.5-2.0s sum) are well within this threshold, but the threshold must be enforced, not just targeted.

**Enforcement mechanism: gRPC deadlines.** All inter-runtime communication (N → P, P → G, etc.; freed G→R→G budget banked per ADR-018a D1b, enrichment inside G) uses gRPC with explicit deadlines. Each stage's gRPC deadline is set to its per-stage budget. If a stage exceeds its deadline, the deadline triggers the stage's fallback behavior — no timeout ambiguity, no unbounded waiting. The 5-second threshold is enforced at the protocol level, not just documented as a budget.

**Why gRPC deadlines:** The architecture already uses gRPC (proto/protobuf, tonic in Rust, grpcio-tools in Python, Grpc.Net.Client in .NET). gRPC deadlines are a native, zero-addition mechanism for time-boxing inter-runtime calls. This is an ADR question (`ADR-018` #11, deferred) — the specific deadline values and fallback triggers need to be decided.

**N → P boundary is maintained.** N (NestJS gateway) handles auth, tenant identity extraction, and routing. P sits behind N — no direct client-to-P communication. The edge placement question (P at the edge for search) is deferred — the current architecture (P behind N) is sufficient given the 1.5-2.0s budgets are well within 5s. P at the edge would only help if the 5s threshold were tighter, which it is not.

## Phases

Implementation is phased, client-first:

| Phase                                                        | Scope                                                                                                             | Owner                         | Depends on                          |
| ------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------- | ----------------------------- | ----------------------------------- |
| **Phase 1 — Client pipeline**                                | PII/safety filter, intent parser, taxonomy-token extraction, embedder, quantizer — all on-device in `@csprng/web` | frontend-lead + research-lead | TKT-105 design; model selection ADR |
| **Phase 2 — Server envelope ingestion + semantic retrieval** | Server receives `{envelope, vector, model_version}`, runs ANN over pgvector tenant-scoped index                   | backend-lead + backend-dev    | Phase 1; pgvector schema            |
| **Phase 3 — Availability search engine**                     | Slot matching against tenant-scoped schedule data; time-window filtering; new query surface                       | backend-lead + backend-dev    | Phase 2; schedule data model        |
| **Phase 4 — Graph/relation enrichment**                      | In-process versioned Go module per ADR-018a (enrichment inside G); Apache AGE tenant-scoped graph traversal; per-candidate relation features | backend-lead + database-lead  | Phase 3; AGE graph schema           |
| **Phase 5 — Rubric ranking composition**                     | Pure Go rubric engine; EST + rubric + settlement-signal composition; cold-start handling                          | backend-lead + backend-dev    | Phase 4; rubric config schema       |
| **Phase 6 — Database schema**                                | Per-tenant pgvector index + availability schema; references to AGE graph + settlement schemas                     | backend-lead + database-lead  | Phase 3-4; TKT-105 deferred #2      |
| **Phase 7 — Observability + audit + delivery**               | Privacy-preserving logging, tenant-scoped metrics, encrypted result delivery                                      | backend-lead + devops         | Phase 5; OTel infra                 |
| **Phase 8 — End-to-end integration + live proof**            | Full pipeline test; register→search→rank→book flow; live user-run                                                 | all                           | Phases 1–7                          |

## Phase 1 — Client pipeline (TKT-106a)

### Scope

On-device pipeline in `@csprng/web` (Next.js + React 19, browser/WASM runtime):

1. **PII/safety filter** — deterministic regex (emails, phones, URLs, addresses) + multilingual common-first-names list + capitalization/co-occurrence heuristics; safety filter for abuse/controlled topics/platform policy. Runs on raw NL before intent classification.
2. **Embedder + intent classification** — `@xenova/transformers.js` + `all-MiniLM-L6-v2` (MIT, ~23 MB wasm). Dual-use: produces int8 vector for search AND classifies intent via cosine similarity against a reference-phrase dictionary. Intent envelope: `{service_type, subject, time, language, audience, urgency}` + abuse/topic validation flag.
3. **Taxonomy-token extraction** — closed-vocabulary terms extracted from the structured envelope; these are the embedding input surface.
4. **Embedder** — produces int8 vector over taxonomy tokens; quantized for transport.
5. **Ship** — `{structured_envelope, int8_vector, model_version}` to server. Zero text.

**Design decision:** Intent classification uses embedding similarity (cosine similarity against a reference-phrase dictionary), NOT an LLM. The same embedder that produces the search vector also classifies intent. This is the lightest, cleanest, MIT-licensed path. On-device LLM intent parsing is deferred as an alternative (see Alternatives section).

### Candidate models (cleanest path first, alternatives preserved)

**On-device embedding + intent classification (primary):**
| Model | Size | Quality | Latency | License | Verdict |
|-------|------|---------|---------|---------|---------|
| `@xenova/transformers` + all-MiniLM-L6-v2 | 23 MB wasm | 0.5609 MTEB, 78.90 STS | ~5-10ms | Apache-2.0 ✓ GREEN | **PRIMARY** — dual-use (search + intent via embedding similarity), no training needed |
| `@ternlight/base` | ~7 MB wasm | 0.844 Spearman, NDCG@10=0.465 | ~5ms p50 | MIT ✓ GREEN | **Alternative** — smaller/faster, but no built-in intent classification |
| `@ternlight/mini` | ~5 MB wasm | 0.820 Spearman, NDCG@10=0.45 | ~2.5ms p50 | MIT ✓ GREEN | **Alternative** — latency-critical option |
| `wasmicro` + BERT-base | 199 KB bundle | BERT-base parity | CPU-only | Apache-2.0 ✓ GREEN | **Alternative** — ultra-small, limited model family |

**On-device intent parser (LLM) — DEFERRED alternatives, NOT the primary path:**
| Model | Size | Latency | License | Notes |
|-------|------|---------|---------|-------|
| Qwen2.5-3B (Q4_K_M) | ~1.6 GB | ~0.2-0.7s | Apache-2.0 ✓ GREEN | Deferred fallback — if embedding similarity proves insufficient |
| Gemma 4 (E2B) via LiteRT-LM | ~2.58 GB (607MB phys.) | ~52-76 tok/s | Apache-2.0 ✓ GREEN | Deferred fallback — Google-backed, WebGPU |

**Excluded (license):**

- Ogma family (micro/mini/small/base/large) — CC-BY-NC-4.0 = RED under license policy
- `on-device-intent-sdk` (DryNRusk) — PolyForm Noncommercial 1.0.0 = RED under license policy
- Emlet — license ambiguous; requires primary-source verification

**Recommendation:** `@xenova/transformers` + all-MiniLM-L6-v2 for embedding + intent classification (Apache-2.0, dual-use, no training needed). Intent classification via embedding similarity against a reference-phrase dictionary — the lightest, cleanest path. Benchmark gap flagged: synthetic F1=58.33% measured (TKT-106i); real-user accuracy unverified; benchmark spike (`106i`) recommended before production. On-device LLM alternatives deferred.

### Acceptance criteria

- [ ] PII filter + safety filter runs on-device on raw NL before intent classification; no text reaches the embedder or server
- [ ] Embedder (`@xenova/transformers.js` + all-MiniLM-L6-v2) produces int8 vector AND classifies intent via cosine similarity against reference-phrase dictionary
- [ ] Intent envelope produced: `{service_type, subject, time, language, audience, urgency}` + abuse/topic validation flag
- [ ] Taxonomy-token extraction feeds the embedder; embedder operates over taxonomy tokens only (not free-form text)
- [ ] Ship payload is `{PII-filtered_text, structured_envelope, int8_vector, model_version}` — zero raw NL (never unfiltered text)
- [ ] Fallback: embedder unavailable → degrade to lexical/token matching (taxonomy tokens only)
- [ ] PII filter false-positive handling: consumer sees "we excluded: X" notice
- [ ] Reference-phrase dictionary (JSON) present; cosine similarity threshold configurable
- [ ] Latency budget: PII filter <100ms, embedder <500ms (on-device, cold-start excluded)
- [ ] `@xenova/transformers` verified in `apps/web` dependency tree; no new license issues (Apache-2.0, cleared)
- [ ] `npx jest` / `npx playwright` as applicable; prettier clean
- [ ] **Benchmark gap:** synthetic F1=58.33% measured (`106i` v0.1); real-user accuracy unverified (`106i`); production requires verified accuracy gate

## Phase 2 — Server envelope ingestion + semantic retrieval (TKT-106b)

### Scope

Server-side `P` runtime (Python 3.12 + FastAPI + vLLM) receives `{PII-filtered_text, int8_vector, structured_envelope, model_version}` and runs ANN retrieval over tenant-scoped pgvector index.

- **Inputs:** `PII-filtered_text` + `int8_vector` + `structured_envelope` + `model_version` + `tenant_id` (from verified session)
- **Outputs:** Top-N candidate set (provider IDs + match scores), pre-filtered by `provider.tenant_visibility ⊇ tenant_id`
- **AI function:** Vector similarity search over provider embeddings (service descriptions authored by providers). The server receives the PII-filtered text (`:consumer-discovery.md:134`; `search-pipeline.md:98,111`) — never raw NL — plus the int8 vector and structured envelope derived from it server-side (Stage 3).
- **Trust zone:** Server — tenant-scoped. All reads carry the tenant predicate at query time.

**Candidate models (server-side, vLLM):**
| Model | Params | Size | MTEB | vLLM arch | License | Notes |
|-------|--------|------|------|-----------|---------|-------|
| `BAAI/bge-base-en-v1.5` | 440M | ~1.2 GB | 56.09 | BertModel | Apache-2.0 ✓ GREEN | Established, vLLM native |
| `intfloat/e5-small` | 33M | ~130 MB | 51.85 | BertModel | MIT ✓ GREEN | Small, fast |
| `Qwen/Qwen3-Embedding-0.6B` | 600M | ~2.4 GB | — | Qwen3Model | Apache-2.0 ✓ GREEN | vLLM native, Matryoshka |
| `google/embeddinggemma-300m` | 300M | ~1.2 GB | — | Gemma3TextModel | Apache-2.0 ✓ GREEN | vLLM native |
| `intfloat/multilingual-e5-base` | 560M | ~2.2 GB | 58.59 | XLMRobertaModel | MIT ✓ GREEN | Multilingual |

### Acceptance criteria

- [ ] Inter-runtime gRPC calls carry explicit deadlines matching per-stage budgets; deadline exceeded → stage's fallback behavior triggers automatically
- [ ] `vllm serve` with the selected embedding model; OpenAI-compatible embedding API
- [ ] Tenant-scoped ANN query: `provider.tenant_visibility ⊇ tenant_id` applied at query time, never post-filter
- [ ] Server receives `{PII-filtered_text, int8_vector, structured_envelope, model_version}` — never raw NL (verified per `ADR-018` D2; `search-pipeline.md:98`, `consumer-discovery.md:134`); PII-filtered text used for ANN retrieval and intent parsing.
- [ ] Top-N candidates with match scores; zero candidates → proceed to Stage 5 with empty set
- [ ] ANN service unavailable → fall back to lexical/token matching on taxonomy tokens (not on text)
- [ ] Index stale after model upgrade → serve with previous model's vectors, flag staleness
- [ ] pgvector index per-tenant; no cross-tenant bleed
- [ ] Latency budget: <300ms server-side semantic retrieval

## Phase 3 — Availability search engine (TKT-106c)

### Scope

New server-side stage (Go runtime) — slot matching against tenant-scoped schedule data. This is the "availability search engine": given a candidate set + time window from the envelope, return providers with matching available slots.

- **Inputs:** Candidate set from Stage 2 + `time: {day, time, tz}` from envelope
- **Outputs:** Availability-filtered candidate set
- **AI function:** Pure logic — slot overlap matching. No AI/ML/inference model.
- **Trust zone:** Server — tenant-scoped. Slot data in tenant schema; availability indexed on `(provider_id, time_range)`.

**References:**

- `marketplace-settlement-model.md` §6 (refund tiers, completion rates) — settlement-aware signals feed availability/rubric
- `TKT-049` (tenant journey impl) — schedule data model
- `TKT-052` (RBAC+RLS enforcement) — tenant-scoped access
- `docs/architecture/tenancy-data.md` — tenancy key and tenant schema isolation

### Acceptance criteria

- [ ] Slot matching: every candidate with a slot overlapping the requested time window returned
- [ ] Tenant predicate on slot data; no cross-tenant slot visibility
- [ ] No matching slots → return empty result or widen window with consumer notice
- [ ] Schedule data unavailable → proceed with all Stage 2 candidates (degraded, flagged)
- [ ] Tenant predicate missing → reject (data-breach class incident)
- [ ] Latency budget: <150ms
- [ ] Index on `(provider_id, time_range)` verified
- [ ] `go test` + `go vet` on touched packages; no new license issues

## Phase 4 — Graph/relation enrichment (TKT-106d)

### Scope

Server-side stage (in-process versioned Go module per ADR-018a; enrichment inside G, R out of v1 request path) — tenant-scoped graph traversal over Apache AGE (Postgres extension, Apache-2.0). Per-candidate relation features computed from the consumer's graph data.

- **Inputs:** Availability-filtered candidate set + consumer graph data (prior bookings, session history, explicit opt-in preferences)
- **Outputs:** Enriched candidate set with per-candidate relation features
- **AI function:** Graph traversal over structured relationship data. Features: prior booking count, session recency, average rating, explicit preference matches, org membership overlap.
- **Trust zone:** Server — tenant-scoped graph. Every edge is tenant-stamped; every read scoped to the authenticated tenant's named graph.
- **Critical privacy property:** The search query (raw or filtered) is never stored in or used as input to the graph DB. Detected PII is excluded from both the vector store and the graph store.

**References:**

- `docs/architecture/tech-stacks.md` §Shared infra — Apache AGE chosen over Neo4j (zero new infra, Apache-2.0, per-tenant named graphs, openCypher)
- `docs/architecture/tenancy-data.md` — schema-per-tenant isolation
- `TKT-049` — tenant journey relations

### Acceptance criteria

- [ ] Apache AGE per-tenant named graph; openCypher queries with tenant stamp
- [ ] Every edge tenant-stamped; every read scoped to authenticated tenant's named graph
- [ ] Search query never stored in graph DB; PII excluded from both stores
- [ ] Per-candidate features computed server-side; shipped only as part of final encrypted result list
- [ ] Graph service unavailable → proceed without relation features (rubric-only ranking, no affinity signal)
- [ ] Edge data missing for a candidate → zero relation score (not exclusion)
- [ ] No graph history → neutral relation score
- [ ] Rust memory safety guarantees; tenant bleed prevention verified
- [ ] Latency budget: <200ms

## Phase 5 — Rubric ranking composition (TKT-106e)

### Scope

Server-side stage (Go runtime) — pure Go rubric engine. Final rank composed from four layers: EST (explicit signals), core rubric (weighted axes), settlement-aware signals, diversity + tenant policy.

- **Inputs:** Enriched candidate set + rubric config (versioned, tenant-overridable) + EST scores + settlement-aware signals
- **Outputs:** Final ranked result list (provider IDs, rank positions, per-axis score breakdowns)
- **AI function:** Rubric scoring — weighted axis scores. Pure logic — no AI, no ML, no inference model.
- **Trust zone:** Server — tenant-scoped. Rubric overrides keyed on `tenant_id`; never default-applied across tenants.

**Ranking composition:** `EST_score → rubric_weighted_axes → diversity_re_rank → tenant_policy_filter → final_rank`

**Settlement-aware signals** (linked, not redesigned — TKT-093): provider completion rate, refund history, dispute status feed trust and compliance axes (`marketplace-settlement-model.md` §6, §7).

### Acceptance criteria

- [ ] Rubric scoring is pure Go logic — no AI/ML/inference model
- [ ] Rubric weights versioned, tenant-overridable, logged
- [ ] Rubric version used at ranking time recorded in audit log
- [ ] Four-layer composition: EST → rubric → diversity → tenant policy → final rank
- [ ] Settlement-aware signals (completion rate, refund history, dispute status) feed trust + compliance axes
- [ ] Cold-start handling: provider with no embeddings/history/reviews gets explicit cold-start path (flagged, not silently degraded)
- [ ] Rubric config unavailable → default weights, flag, log fallback
- [ ] Rubric engine error → fall back to Stage 4 semantic ordering with consumer notice
- [ ] Tenant override applied; cross-tenant override prevented
- [ ] Latency budget: <100ms

## Phase 6 — Observability + audit + delivery (TKT-106f)

### Scope

Privacy-preserving observability, audit hooks, and encrypted result delivery.

- **Per-stage logging:** stage name, tenant_id, envelope_hash, candidate_count_in/out, rubric_version, stage duration. Never logged: raw NL query, PII-filtered text, key bytes, wrapped DEKs, plaintext PII.
- **Metrics:** bucketed by `tenant_id`; sampling preserves tenant distribution. Per-stage latency histograms, candidate set size trajectories, fallback invocation counts, filter false-positive rates. Metric cardinality constrained by `tenant_id` bucketing (query-hash-only metrics leak query content).
- **Audit hooks:** stage-boundary records (envelope_hash, stage_name, candidates_in_out, rubric_version, EST_score_components, final_ranked_ids).
- **Result delivery:** G produces final ranked list → N (NestJS gateway) routing boundary → encrypted under consumer session key → client. Metadata (candidate count, rank positions) tenant-scoped before encryption.

### Acceptance criteria

- [ ] OTel spans carry `kid` + scope labels only across all runtime boundaries (N → P → G; enrichment inside G per ADR-018a, R out of v1 request path)
- [ ] No raw NL query, PII, key bytes in logs/metrics/traces/spans
- [ ] Metrics bucketed by `tenant_id`; no `query_hash`-only keys
- [ ] Audit records complete; failed audit write does not block result (best-effort for delivery, mandatory for compliance)
- [ ] Result encrypted under consumer session key before passing through gateway boundary
- [ ] No session keys on NATS; service traffic uses mTLS
- [ ] Retention per tenant config and regulation

## Phase 7 — End-to-end integration + live proof (TKT-106g)

### Scope

Full pipeline integration test and live user-run proof. Register a consumer → search NL → ranked results → book provider. Verify the complete flow from client-side intent parsing through server-side ranking, with tenant scoping verified at every stage.

### Acceptance criteria

- [ ] Full pipeline NL → ranked results → booking works end-to-end
- [ ] Tenant scoping verified at every stage (no cross-tenant bleed)
- [ ] Zero text reaches the server (verified by packet inspection or logging)
- [ ] Register→search→rank→book flow complete
- [ ] Live user-run proof recorded
- [ ] All ACs from Phases 1-6 checked
- [ ] `go test`, `npx jest`, `npx playwright`, `go vet`, prettier all green

## Research: candidate models (2026-09-15, read-only, ranked by size/quality/perf)

### On-device embedding (WASM/browser) — primary + alternatives

| #   | Model                                        | Size          | Quality                       | Latency    | License            | Verdict                                                                               |
| --- | -------------------------------------------- | ------------- | ----------------------------- | ---------- | ------------------ | ------------------------------------------------------------------------------------- |
| 1   | `@xenova/transformers.js` + all-MiniLM-L6-v2 | 23 MB wasm    | 0.5609 MTEB, 78.90 STS        | ~5-10ms    | MIT ✓ GREEN        | **PRIMARY** — dual-use (search + intent via embedding similarity), no training needed |
| 2   | `@ternlight/base`                            | ~7 MB wasm    | 0.844 Spearman, NDCG@10=0.465 | ~5ms p50   | MIT ✓ GREEN        | **Alternative** — quality tier, Rust→WASM SIMD, no built-in intent classification     |
| 3   | `@ternlight/mini`                            | ~5 MB wasm    | 0.820 Spearman, NDCG@10=0.45  | ~2.5ms p50 | MIT ✓ GREEN        | **Alternative** — latency-critical, 2× faster                                         |
| 4   | `wasmicro` + BERT-base                       | 199 KB bundle | BERT-base parity              | CPU-only   | Apache-2.0 ✓ GREEN | **Alternative** — ultra-small, limited model family                                   |

**Excluded (license):** Ogma family (CC-BY-NC-4.0 = RED), Emlet (license ambiguous).

**Benchmark gap:** Intent classification accuracy via embedding similarity on our taxonomy is UNMEASURED. The pattern is proven conceptually (`lusob/embeddings-is-all-you-need`) but the specific accuracy on our intent categories is unknown. A benchmark spike is recommended before production. The threshold-based approach (cosine similarity > confidence threshold) makes this measurable regardless.

### On-device intent parser (LLM) — DEFERRED alternatives

| #   | Model                       | Size                   | Latency             | License            | Verdict                                                             |
| --- | --------------------------- | ---------------------- | ------------------- | ------------------ | ------------------------------------------------------------------- |
| 1   | Qwen2.5-3B (Q4_K_M)         | ~1.6 GB                | ~0.2-0.7s           | Apache-2.0 ✓ GREEN | **Deferred** — fallback if embedding similarity proves insufficient |
| 2   | Gemma 4 (E2B) via LiteRT-LM | ~2.58 GB (607MB phys.) | ~52-76 tok/s WebGPU | Apache-2.0 ✓ GREEN | **Deferred** — if on-device generative intent parsing is needed     |

**Excluded (license):** `on-device-intent-sdk` (DryNRusk, PolyForm Noncommercial 1.0.0 = RED).

### Server-side embedding (vLLM/P runtime)

| #   | Model                                 | Params | Size    | MTEB  | License            | Verdict                                      |
| --- | ------------------------------------- | ------ | ------- | ----- | ------------------ | -------------------------------------------- |
| 1   | `BAAI/bge-base-en-v1.5`               | 440M   | ~1.2 GB | 56.09 | Apache-2.0 ✓ GREEN | **Recommended** — established, vLLM native   |
| 2   | `intfloat/multilingual-e5-base`       | 560M   | ~2.2 GB | 58.59 | MIT ✓ GREEN        | **Recommended** — multilingual, high quality |
| 3   | `Qwen/Qwen3-Embedding-0.6B`           | 600M   | ~2.4 GB | —     | Apache-2.0 ✓ GREEN | vLLM native, Matryoshka support              |
| 4   | `google/embeddinggemma-300m`          | 300M   | ~1.2 GB | —     | Apache-2.0 ✓ GREEN | Smallest server option                       |
| 5   | `Snowflake/snowflake-arctic-embed-xs` | ~85M   | ~350 MB | ~49   | Apache-2.0 ✓ GREEN | Ultra-small server option                    |

### On-device inference runtimes

| #   | Runtime                         | Target                     | License            | Verdict                                                  |
| --- | ------------------------------- | -------------------------- | ------------------ | -------------------------------------------------------- |
| 1   | `@ternlight` engine (Rust→WASM) | Browser, Node, Edge, Bun   | MIT ✓ GREEN        | **Recommended** — SIMD-accelerated, universal JS runtime |
| 2   | `@xenova/transformers.js`       | Browser, Node              | MIT ✓ GREEN        | Established alternative                                  |
| 3   | LiteRT-LM (Google AI Edge)      | Android, iOS, Web (WebGPU) | Apache-2.0 ✓ GREEN | Alternative for mobile-native                            |
| 4   | ONNX Runtime Web                | Browser, Node              | MIT ✓ GREEN        | General-purpose, WebGPU support                          |
| 5   | `tract-onnx` (pure Rust)        | WASM, iOS, Android         | Apache-2.0 ✓ GREEN | Alternative for Rust-core SDK                            |

### Key license notes

- **Ogma models are RED** (CC-BY-NC-4.0 non-commercial). License policy requires waiver or replacement with Apache-2.0/MIT teacher (e.g., BGE or E5 base). Documented as open risk in the ADR.
- **Emlet's license is ambiguous** — "Emlet License v1.0 based on Apache 2.0" but HuggingFace shows NOASSERTION. Requires primary-source verification before adoption.
- **vLLM** is Apache-2.0 (GREEN, already in the license registry) and is the recommended inference server for the `P` runtime.
- **pgvector** and **Apache AGE** are both GREEN (PostgreSQL Licence / Apache-2.0).
- All recommended candidates are GREEN under the repo license policy.

## Deferred to ADR (construction choices, not decided here)

| #   | Deferred construction                                                                                       | Suggested ADR                         |
| --- | ----------------------------------------------------------------------------------------------------------- | ------------------------------------- |
| 1   | **Model selection** (embedding model, intent parser, abuse classifier)                                      | Discovery ADR (suggested ADR-004)     |
| 2   | **Vector index construction** (per-tenant index vs partitioned shared, ANN parameters, re-indexing cadence) | Discovery ADR (suggested ADR-004)     |
| 3   | **Re-ranker choice** (EST/rubric weight composition algorithm)                                              | Discovery ADR or dedicated search ADR |
| 4   | **Multilingual taxonomy build**                                                                             | Discovery ADR (suggested ADR-004)     |
| 5   | **Ranking-side privacy mechanisms**                                                                         | Dedicated privacy ADR                 |
| 6   | **Embedding model distribution and quantization scheme**                                                    | Discovery ADR (suggested ADR-004)     |
| 7   | **On-device compute distribution and graceful degradation**                                                 | Discovery ADR (suggested ADR-004)     |
| 8   | **Voice input plug-in shape**                                                                               | Discovery ADR (suggested ADR-004)     |
| 9   | **Audit log retention enforcement**                                                                         | Audit ADR                             |
| 10  | **Cache key strategy and eviction**                                                                         | Caching ADR                           |
| 11  | **gRPC deadline enforcement of the 5-second threshold**                                                     | Infrastructure ADR                    |
| 12  | **Benchmark spike — embedding similarity intent accuracy + end-to-end latency**                             | Research spike (TKT-106i)             |

## Risks / open questions

- **Ogma family license (RED)** — if the team wants to use Ogma models, a waiver ticket + legal approval is required, or replace with Apache-2.0 teacher.
- **Emlet license ambiguity** — needs primary-source verification before consideration.
- **On-device LLM size** — Qwen2.5-3B (~1.6GB) and Gemma-4 E2B (~2.58GB) are large for mobile. Graceful degradation for low-end devices needs an ADR (deferred #7).
- **Intent parser quality** — on-device LLM for intent parsing is an untested construction choice; the decomposed-approach research (Google, EMNLP 2025) shows small models CAN match larger ones, but validation on our taxonomy is needed.
- **Overlap management with `consumer-discovery.md`** — link-not-restate discipline must be enforced in review.
- **Workspace is dirty with other slices' work; stage only owned files.**
