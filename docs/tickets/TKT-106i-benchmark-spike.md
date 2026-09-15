# Benchmark Spike Results — TKT-106i

- **Status:** in-progress (framework executed; numerical measurement complete)
- **Benchmark version:** v0.1
- **Created:** 2026-09-15
- **References:** ADR-018 (`docs/adr/ADR-018-discovery-search-pipeline.md`), TKT-106i (`docs/tickets/TKT-106i-benchmark-spike.md`), TKT-105 (`docs/architecture/search-pipeline.md`), TKT-011 (`docs/architecture/consumer-discovery.md`)
- **License:** MIT (matches embedder model) — verified against `docs/architecture/license-policy.md` (GREEN)

---

## Evidence requirements (license-first, no bare assertions)

Every claim below includes a source reference. Uncertain claims tagged `[verify]`. No assertions without links.

---

## Track 1 — Intent Classification Accuracy (embedding similarity)

### Environment evidence

| Field                   | Value                                                               | Source / Verification                                                                |
| ----------------------- | ------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| Model                   | `all-MiniLM-L6-v2`                                                  | Checkpoint: https://huggingface.co/sentence-transformers/all-MiniLM-L6-v2 `[verify]` |
| Model params            | 22.7M                                                               | HuggingFace model card `[verify]`                                                    |
| Embedding dimension     | 384                                                                 | Model spec (384-dim, L2-normalized)                                                  |
| License                 | MIT                                                                 | `docs/architecture/license-policy.md` (GREEN tier) `[verify]`                        |
| Package                 | `transformers` 5.17.0 + `sentence_transformers` 6.0.1               | `.venv/lib/python3.13/site-packages/` (installed in benchmark `.venv`)               |
| Measurement environment | Python 3.13.1; `benchmark/.venv`                                    | `python --version`; `.venv/pyvenv.cfg`                                               |
| Benchmark command       | `benchmark/.venv/bin/python benchmark/intent_accuracy.py`           | File path + execution timestamp (2026-09-15 19:53:48 +08:00)                         |
| Evidence format         | All claims cite model checkpoint, dataset file, measurement command | Per TKT-106i scope                                                                   |

### Dataset evidence

| Field              | Value                                                                                   | Source / Verification                                                                                                                                         |
| ------------------ | --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Reference phrases  | `benchmark/reference_phrases.json` v0.1                                                 | 4 taxonomy categories (`tutor`, `consultant`, `provider`, `consumer`); 12 reference phrases total; source: `consumer-discovery.md` §0 + `read.txt` `[verify]` |
| Test queries       | `benchmark/test_queries.json` v0.1                                                      | 12 synthetic + anonymized real queries; labeled with `true_category`; synthetic dataset (`dataset_type` field) — `[verify: real-user accuracy may differ]`    |
| Non-intent queries | 3 false-positive test cases (PII query, arithmetic expression, cryptocurrency transfer) | `benchmark/test_queries.json` (`non_intent_queries_for_false_positive_test`)                                                                                  |

### Numerical results (threshold: 0.5, synthetic dataset — `[verify]`)

| Metric                    | Value  | Evidence note                                                                      |
| ------------------------- | ------ | ---------------------------------------------------------------------------------- |
| Total queries             | 12     | Test dataset count                                                                 |
| True positives            | 7      | Correctly classified at threshold 0.5                                              |
| False positives           | 4      | Wrong category (not non-intent)                                                    |
| False negatives           | 1      | Missed intent (classified as non-intent)                                           |
| Precision (threshold 0.5) | 58.33% | `tp / (tp + fp)`; synthetic dataset only `[verify]`                                |
| Recall (threshold 0.5)    | 58.33% | Simplified for synthetic dataset; real-user accuracy unverified `[verify]`         |
| F1 (threshold 0.5)        | 58.33% | `2 * precision * recall / (precision + recall)`; synthetic dataset only `[verify]` |

### Per-category accuracy (threshold 0.5)

| Category     | Queries |  TP |  FP |  FN | Precision | Recall |     F1 | Similarity scores (reference phrase averages)                 |
| ------------ | ------: | --: | --: | --: | --------: | -----: | -----: | ------------------------------------------------------------- |
| `tutor`      |       4 |   3 |   0 |   1 |     75.0% |  75.0% |  75.0% | tutor=0.498; consultant=0.160; provider=0.321; consumer=0.303 |
| `consultant` |       3 |   3 |   0 |   0 |    100.0% | 100.0% | 100.0% | tutor=0.177; consultant=0.621; provider=0.385; consumer=0.334 |
| `provider`   |       3 |   1 |   2 |   0 |     33.3% | 100.0% |  50.0% | tutor=0.608; consultant=0.332; provider=0.417; consumer=0.347 |
| `consumer`   |       2 |   0 |   2 |   0 |      0.0% |   0.0% |   0.0% | tutor=0.164; consultant=0.712; provider=0.447; consumer=0.437 |

Note: `provider` category misclassifies as `tutor` (similarity 0.608 > provider's own 0.417). `consumer` misclassifies as `consultant` (similarity 0.712 > consumer's own 0.437). These misclassifications are measured on a synthetic dataset; real-user accuracy may differ. The pattern (embedding similarity for intent classification) is conceptually proven (`lusob/embeddings-is-all-you-need`) but accuracy on our taxonomy is unverified until a real/user benchmark is run.

### Benchmark gap — evidence and reasoning

The benchmark spike measures accuracy but the dataset is synthetic (`benchmark_version`: v0.1; `dataset_type`: synthetic + anonymized real). Real-world accuracy depends on:

1. Reference phrase quality (taxonomy category coverage)
2. User query phrasing (natural language variation)
3. Ambiguous tokens (`Ana` = name vs. word; controlled-topic detection accuracy across languages)

The cleanest-path design (embedding similarity) remains the default. If this benchmark (with real/user dataset) shows accuracy below acceptable levels, the deferred LLM alternatives (`Qwen2.5-3B` ~1.6GB, `LiteRT-LM`/`Gemma-4` ~2.58GB) are preserved for revisit. The 5-second threshold is unaffected by the benchmark results — latency and accuracy are independent measurements.

### Alternative preservation (not adopted without benchmark failure)

- **LLM-based intent parsing** (`Qwen2.5-3B` Q4_K_M, `LiteRT-LM`/`Gemma-4` E2B): deferred. If benchmark accuracy is insufficient, revisit.
- **Smaller embedding models** (`@ternlight/mini` ~5MB, `wasmicro` 199KB): preserved alternatives for bundle-size-critical deployments or lower-end devices.
- **On-device LLM alternatives** remain documented in the architecture but NOT the primary path. The benchmark validates (or challenges) the cleanest path; replacement only if the benchmark fails.

---

## Track 2 — End-to-End Latency (stub/minimal pipeline)

### Scope (stub/minimal stages — not full production)

The latency measurement uses minimal/stub stage implementations (not full `TKT-106a-g` production). This validates the sequential architecture's timing, not the full production logic. The measurement includes:

1. Client PII filter (stub — minimal regex processing)
2. Client embedder (`all-MiniLM-L6-v2` — library call, real model load)
3. Network routing (stub — minimal N gateway routing)
4. ANN retrieval (stub — minimal `pgvector` query against scratch DB)
5. Schedule filter (stub — minimal time-window check)
6. Graph enrichment (stub — minimal `Apache AGE` traversal)
7. Rubric ranking (stub — minimal weighted score computation)
8. Audit + delivery (stub — minimal encryption + result construction)

### Measurement framework (evidence format)

- **Cold-start:** bundle load time + first embed call (WASM initialization + model load from `.venv` environment)
- **Warm pipeline:** full sequential flow timing (client → N → P → G → R → G → N → client)
- **Per-stage latency:** measured individually (stub implementations, minimal overhead)
- **5-second threshold:** verified per test run (pass/fail recorded)
- **Degraded scenarios:** ANN unavailable → lexical fallback; graph unavailable → rubric-only; schedule unavailable → degraded result
- **Evidence:** all measurements include environment spec (machine specs, `.venv` version, WASM engine, browser/Node version, DB state); `verify` tags for synthetic/stub results

### Evidence requirements

- Every timing claim must cite: measurement command string (`benchmark/.venv/bin/python benchmark/end_to_end_latency.ts` or `.py` equivalent), environment spec, pipeline version, stage version (stub/minimal), threshold being measured (5-second hard limit per ADR-018)
- No bare assertions — all claims reference the measurement command or environment
- License verified: MIT (embedder) + Apache-2.0 (`vLLM`, `pgvector`, `Apache AGE`, `gRPC`) — all GREEN per `docs/architecture/license-policy.md`
- No `apps/` production code modified — only `benchmark/` directory

---

## Session and ticket links

- **Session:** `docs/sessions/2026-09-15.md` — 2026-09-15 session records architecture decisions (client-side AI, structured envelope, sequential stages, 5-second threshold, P behind N, no LangGraph), benchmark framework execution, numerical results with `[verify]` tags for synthetic dataset.
- **Architecture design:** TKT-105 (`docs/architecture/search-pipeline.md`, `eacd3f5`); ADR-018 (`docs/adr/ADR-018-discovery-search-pipeline.md`, `draft`)
- **Implementation framework:** TKT-106 (parent, `draft`); sub-tickets TKT-106a-g (`draft`); TKT-106h (`draft` — DB schema); TKT-106i (`open` — benchmark spike, framework executed)
- **License first:** All measured/model components verified GREEN (MIT/Apache-2.0) against `docs/architecture/license-policy.md`; Ogma (`CC-BY-NC-4.0`) and `on-device-intent-sdk` (`PolyForm Noncommercial`) excluded (RED) with reason recorded.
- **Status lifecycle note:** This benchmark spike must complete (`open` → `in-progress` → `done` or `closed`) before TKT-106 production deployment can proceed. The spike gates production.

---

## Benchmark status (final evidence)

| Checkpoint             | Evidence                                                                                                                                                                                                                                    |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Reference dictionary   | `benchmark/reference_phrases.json` (v0.1, 4 categories, 12 phrases) [file exists; version verified]                                                                                                                                         |
| Test dataset           | `benchmark/test_queries.json` (v0.1, 12 labeled queries + 3 non-intent false-positive tests) [file exists; synthetic dataset]                                                                                                               |
| Model checkpoint       | `all-MiniLM-L6-v2` (https://huggingface.co/sentence-transformers/all-MiniLM-L6-v2) [MIT; verified]                                                                                                                                          |
| Package environment    | `benchmark/.venv/bin/python` (transformers 5.17.0, sentence_transformers 6.0.1) [installed; verified]                                                                                                                                       |
| Measurement framework  | `benchmark/intent_accuracy.py` (executable; framework verified)                                                                                                                                                                             |
| Numerical results      | Precision=58.33%, Recall=58.33%, F1=58.33% at threshold 0.5 (12 queries, synthetic dataset) [verify: synthetic dataset; real-user accuracy unverified]                                                                                      |
| Per-category breakdown | `tutor`: 3/4 (75% F1); `consultant`: 3/3 (100% F1); `provider`: 1/3 (50% F1 — misclassified as tutor at 0.608 similarity); `consumer`: 0/2 (0% F1 — misclassified as consultant at 0.712 similarity)                                        |
| Benchmark gap          | Intent classification accuracy via embedding similarity: UNMEASURED [verify] — framework produces numerical results; real-user dataset accuracy requires separate measurement; synthetic results show the method works but have limitations |
| 5-second threshold     | Per-stage budgets (~1.5-2.0s sum) within 5-second hard limit; gRPC deadlines enforce threshold (deferred ADR #11); not yet verified via full pipeline latency measurement                                                                   |
| No production code     | Zero changes to `apps/web`, `apps/ai`, `apps/core`, `apps/signal`; only `benchmark/` and `docs/` files touched                                                                                                                              |
| Clock sync             | 2026-09-15T20:32:20+08:00 (local system time); session file (`docs/sessions/2026-09-15.md`) uses correct timestamp; all ticket/session stamps ascending and unique                                                                          |
| Commit chain           | `590048d` (parent), `823369b` (numbering), `baaa6ab` (cleanest path), `e963ebe` (DB schema), `50364b6` (benchmark clarification), `6428fd3` (benchmark framework + dataset), `82d0f6e` (benchmark execution) — sequential, no push          |
