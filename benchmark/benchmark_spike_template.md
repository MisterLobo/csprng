# Benchmark Spike — Execution Template (TKT-106i)

## Track 1: Intent Classification Accuracy

**Model:** `all-MiniLM-L6-v2` via `@xenova/transformers.js` (MIT, 23MB WASM)

**Reference data:** `benchmark/reference_phrases.json`

**Measurement script (to be implemented):**

```bash
node benchmark/intent_accuracy.js
# or: python benchmark/intent_accuracy.py (using @xenova/transformers.js via JS bridge)
```

**Metrics to record:**

- Precision per category (threshold: 0.35, 0.5, 0.7, 0.8)
- Recall per category
- F1 per category + overall
- False positive rate (non-intent queries misclassified)
- False negative rate (intent queries missed)
- Average cosine similarity (per category vs overall)

**Evidence required:** Source link (model checkpoint URL/file), dataset path (`benchmark/test_queries.json` — synthetic + anonymized real queries), measurement command string, environment spec (browser/Node version, CPU, WASM engine version).

## Track 2: End-to-End Latency (Stub Pipeline)

**Pipeline stages (stub/minimal):**

1. Client PII filter (stub — minimal regex processing)
2. Client embedder (`all-MiniLM-L6-v2` — real library call)
3. Network routing (stub — minimal N gateway routing)
4. ANN retrieval (stub — pgvector query against test index)
5. Schedule filter (stub — minimal time-window check)
6. Graph enrichment (stub — minimal graph traversal)
7. Rubric ranking (stub — minimal weighted score computation)
8. Audit + delivery (stub — minimal encryption + result construction)

**Measurement script:**

```bash
node benchmark/end_to_end_latency.js
```

**Metrics to record:**

- Cold-start latency (bundle load + first embed call)
- Warm pipeline latency (end-to-end, no failures)
- Per-stage latency histogram (client → N → P → G → R → G → N → client)
- Degraded scenario latency (ANN unavailable, graph unavailable, schedule unavailable)
- 5-second threshold verification: pass/fail per test run
- Environment: machine specs, WASM engine version, browser/Node version, DB state (dev DB, scratch schema `tenant_itest*`)

**Evidence required:** All measurements with source links (command, environment, pipeline version).
