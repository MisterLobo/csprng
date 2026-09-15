# Benchmark Spike — Execution Results (TKT-106i)

- **Status:** open → in-progress (executing, not done — research-only)
- **Started:** 2026-09-15
- **Responsible agent:** research-lead
- **Dependency:** TKT-106 framework (`search-pipeline.md`); does NOT depend on TKT-106a-g production
- **Blocks:** TKT-106 production deployment

## Track 1 — Intent Classification Accuracy (embedding similarity)

**Reference data:** `benchmark/reference_phrases.json` (version `v0.1`; 4 taxonomy categories with 2-3 reference phrases each; source: `consumer-discovery.md` §0 + `read.txt` actor/service definitions)

**Measurement framework:** `benchmark/intent_accuracy.py` (Python script using `transformers` Python package or `@xenova/transformers.js` via Node bridge — the cleanest path uses `all-MiniLM-L6-v2` model, MIT license, version pinned to checkpoint from HuggingFace)

**Execution status:**

- [x] Reference-phrase dictionary created and versioned (`benchmark/reference_phrases.json`)
- [ ] Model installation verified (`npm install @xenova/transformers.js` or Python `transformers` package with `sentence-transformers/all-MiniLM-L6-v2`)
- [ ] Benchmark script exists (`benchmark/intent_accuracy.py` or `.ts` — executable, not template)
- [ ] Intent accuracy measured at thresholds [0.35, 0.5, 0.7, 0.8]
- [ ] Evidence links present (model version, dataset, measurement command, environment spec)
- [ ] Results documented with reasoning (not bare assertions)
- [ ] `verify` tags on uncertain claims

**Note:** Full execution requires the embedder package to be installed. The benchmark framework (dictionary + script template) exists; the measurement can proceed once the package is available. The architecture design does not change based on benchmark results — the cleanest path remains the default; alternatives are preserved.

## Track 2 — End-to-End Latency (stub/minimal pipeline)

**Pipeline:** Client (stub PII filter) → Client embedder (library call) → Network stub (N routing stub) → Server ANN stub (`pgvector` query against scratch DB) → Schedule stub (minimal time-window check) → Graph stub (minimal traversal) → Rubric stub (minimal scoring) → Audit stub → Delivery

**Execution status:**

- [ ] Stub pipeline stages defined (minimal/stub versions of all 8 stages)
- [ ] Cold-start latency measured (bundle load + first embed call)
- [ ] Warm pipeline latency measured (end-to-end, no failures)
- [ ] Per-stage latency histogram recorded
- [ ] 5-second threshold verification: pass/fail per test run
- [ ] Degraded scenario latency measured (ANN unavailable → lexical fallback; graph unavailable → rubric-only; schedule unavailable → degraded result)
- [ ] Evidence links present (environment spec, DB state, WASM engine version, command strings)
- [ ] No `apps/` production code modified (benchmark only touches `benchmark/`)

## Evidence requirements

Every claim must include:

- Source link (model checkpoint URL/file, dataset URL/file, command string)
- Environment spec (machine specs, browser/Node version, WASM engine version, DB state)
- `verify` tag for uncertain claims
- No bare assertions

## Alternatives (preserved, not adopted without benchmark failure)

- **LLM-based intent parsing** (`Qwen2.5-3B` ~1.6GB, `LiteRT-LM`/`Gemma-4` ~2.58GB): deferred. Revisit if benchmark accuracy is insufficient.
- **Smaller embedding models** (`@ternlight/mini` ~5MB, `wasmicro` 199KB): preserved alternatives for bundle-size-critical deployments.
- **No benchmark** (jump to production): rejected — production without measurement is speculative.
