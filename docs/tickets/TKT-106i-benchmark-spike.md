# Ticket: Benchmark spike — embedding-similarity intent classification + end-to-end latency

- **Type:** research (benchmark spike — no implementation)
- **Tags:** research, backend, frontend, docs
- **Status:** open
- **Responsible agent:** research-lead, backend-testing, frontend-testing
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Depends on:** TKT-105 (`search-pipeline.md` design), TKT-106 (implementation framework)
- **Blocks:** TKT-106 production deployment (benchmark spike must complete before production)

## Goal

Measure the accuracy and performance of the cleanest-path design before production deployment. No implementation code — research-only, read-only evidence.

Two measurement tracks:

1. **Intent classification accuracy** — embedding similarity (`all-MiniLM-L6-v2` via `@xenova/transformers.js`) against a reference-phrase dictionary for our taxonomy categories
2. **End-to-end pipeline latency** — full pipeline from client NL input to ranked results, measuring each stage against the 5-second hard threshold

## Scope

- In scope:
  - **Track 1 — Intent classification benchmark:** Build a reference-phrase dictionary (2-3 phrases per intent category from our taxonomy); embed query + reference phrases with `all-MiniLM-L6-v2`; measure cosine similarity classification accuracy (precision, recall, F1 per category, overall); measure at different confidence thresholds (0.35, 0.5, 0.7, 0.8); record false-positive rate (non-intent queries misclassified); record false-negative rate (intent queries missed); compare against TF-IDF + Naive Bayes baseline (if reference data available); document results with reasoning, not bare assertions.
  - **Track 2 — End-to-end latency benchmark:** Measure full pipeline latency under normal conditions (no failures, normal load); measure per-stage latency (client PII filter, embedder, network: client→N→P, ANN retrieval, schedule filter, graph enrichment, rubric ranking, audit, delivery); verify 5-second threshold is met; measure under degraded conditions (ANN unavailable, graph unavailable, schedule unavailable) — verify graceful degradation preserves correctness; measure bundle load time (cold-start: first embed call after page load) vs warm start.
  - **Evidence format:** Every claim must include source link/reference (model version, dataset, measurement command, environment). Uncertain items tagged `verify`. No bare assertions.
- Out of scope / non-goals:
  - Implementation of the pipeline stages (TKT-106a-g) — this is measurement only; Track 2 uses stub/minimal stage implementations (mock P, stub G, stub R) for timing measurement, not full production logic
  - Changing the cleanest-path decision (MIT embedder + embedding-similarity) — the benchmark validates it; replacement only if benchmark fails
  - Production deployment — this spike gates production
  - Voice/STT input surface (TKT-011 deferred)
  - Ranking-side privacy mechanisms (deferred to ADR)

## Benchmark approach

**Track 1 — Intent classification (embedding similarity):**

1. Define taxonomy categories from `docs/architecture/consumer-discovery.md` §0 (actors, service types): `tutor`, `consultant`, `recruiter`, `coach`, `provider`, `consumer`, etc. — the actual taxonomy from our verticals.
2. Create reference-phrase dictionary: 2-3 reference phrases per category (e.g., `"need a math tutor"` for `tutor` + `math`; `"available Friday 6PM"` for time constraints).
3. Collect test queries (synthetic + real, anonymized): each query labeled with its true intent category.
4. Measure: embed test query + reference phrases; compute cosine similarity; classify by highest similarity > threshold; compute accuracy metrics.
5. Vary threshold: measure how accuracy changes (precision/recall trade-off).
6. Document: source links for the model (`@xenova/transformers.js` version, `all-MiniLM-L6-v2` checkpoint), dataset (test query source, reference phrase source), measurement environment (browser/Node version, CPU, WASM engine version), exact command/script used.

**Track 2 — End-to-end latency:**

1. Set up staging environment (`docs/architecture/search-pipeline.md` architecture: Next.js web client, NestJS gateway, Python AI service with vLLM, Go core, Rust signal, Percona DB with pgvector + AGE).
2. Measure cold-start: first embed call after page load (bundle load + WASM initialization).
3. Measure warm pipeline: register → type NL → receive ranked results (full flow, no failures).
4. Measure per-stage latency: client PII filter, embedder, network (N routing), ANN retrieval (P + pgvector stub — minimal pgvector query, not full production), schedule filter (G stub — minimal time-window check), graph enrichment (R stub — minimal graph traversal), rubric ranking (G stub), audit + delivery (G stub + N stub). **Note:** Track 2 uses stub/minimal stage implementations (not full TKT-106 production code) — the measurement is of the architecture's sequential timing pattern, not production logic correctness.
5. Verify 5-second threshold: record if any test exceeds 5s; document which stage caused the delay.
6. Measure degraded scenarios: ANN unavailable (lexical fallback), graph unavailable (rubric-only), schedule unavailable (degraded result).
7. Document all measurements with environment details (machine specs, WASM engine version, browser version, network conditions, DB state).

**Evidence requirements (license-first, research-evidence):**

- Every benchmark claim must cite the source (model checkpoint, dataset URL/file path, measurement command, environment spec)
- Uncertain claims tagged `verify`
- No bare assertions
- License of all measured components verified against `docs/architecture/license-policy.md`
- Results compared against the cleanest-path recommendation; alternatives documented but not adopted without benchmark failure

## Acceptance criteria

- [ ] Reference-phrase dictionary created (JSON, versioned) with 2-3 phrases per taxonomy category; source of taxonomy categories documented (cite `consumer-discovery.md` or `read.txt`)
- [ ] Benchmark measurement script (`benchmark/intent_accuracy.py` or `benchmark/end_to_end_latency.ts`) exists; runs with `python -m pytest` or `npx jest` or equivalent; does NOT modify production code
- [ ] Track 1 results: accuracy metrics (precision, recall, F1 per category, overall) measured at thresholds [0.35, 0.5, 0.7, 0.8]; false-positive rate; false-negative rate; benchmark environment documented
- [ ] Track 2 results: cold-start latency (bundle load + first embed); warm pipeline end-to-end latency (stub/minimal stages: mock P → stub G → stub R → stub audit, not full production logic — stages exist as stubs only for timing measurement); per-stage latency histogram; 5-second threshold verification (pass/fail per test run); degraded scenario results
- [ ] All claims have evidence links (source URLs, file paths, command strings); `verify` tags on uncertain items
- [ ] Benchmark results do NOT change the cleanest-path decision (embedding-similarity via MIT model) unless accuracy falls below acceptable levels (to be decided by team); alternatives documented for revisit
- [ ] `prettier --check` clean on benchmark files; `go vet` / `python -m pytest` / `npx jest` clean (benchmark tests separate from production tests)
- [ ] Session entry appended: measurement evidence, verification results, follow-ups
- [ ] Index updated (but NOT to `done` — this is a research spike, not a feature)

## Verification

- Benchmark script runs independently of production code (`benchmark/` directory, not `apps/`)
- `python -m pytest benchmark/` or `npx jest benchmark/` — green (benchmark tests only)
- `grep` for production code modifications — zero changes to `apps/web`, `apps/ai`, `apps/core`
- `grep` for unverified assertions — all claims have links; `verify` tags documented
- `docs/architecture/license-policy.md` registry verified: all benchmarked components (model versions, dataset sources) listed with license tier
- Prettier clean on benchmark files and this ticket file
- Session entry records: tickets touched, decisions (with reasoning), verification evidence (measurement results, environment details), open follow-ups

## Risks / open questions

- **Benchmark spike does NOT implement the pipeline** — it measures the cleanest path. Production deployment requires TKT-106a-g to pass gates.
- **Benchmark accuracy depends on reference phrase quality** — if the taxonomy categories or reference phrases are poorly designed, the benchmark will show low accuracy regardless of the embedding model. The benchmark measures the combined quality of (model + reference phrases), not the model alone.
- **5-second threshold** — the current per-stage budgets sum to ~1.5-2.0s. If the benchmark shows any stage exceeding its budget significantly, the 5-second threshold may be at risk. Degradation behavior (defined per stage) preserves correctness but may return lower-quality results.
- **No LLM alternative measured** — the deferred LLM alternatives (Qwen2.5-3B, LiteRT-LM/Gemma-4) are not benchmarked. A future benchmark could compare LLM-based intent classification vs embedding-similarity.
- **Workspace is dirty with other slices' work; stage only owned benchmark files.**

## Alternatives (not discarded, not adopted without benchmark failure)

- **LLM-based intent parsing** (`Qwen2.5-3B` ~1.6GB, `LiteRT-LM`/`Gemma-4` ~2.58GB): deferred. If the benchmark spike shows embedding similarity accuracy is insufficient for our taxonomy categories, revisit.
- **Smaller embedding models** (`@ternlight/mini` ~5MB, `wasmicro` 199KB): preserved as alternatives for bundle-size-critical deployments or lower-end devices.
- **No benchmark** (jump straight to production): rejected — the benchmark gap is a real risk; production without measurement is speculative.
