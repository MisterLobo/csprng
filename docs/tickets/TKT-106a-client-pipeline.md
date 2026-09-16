# Ticket: Client-side pipeline (on-device PII filter + embedder + intent classification)

- **Type:** feature
- **Tags:** frontend, security, docs
- **Status:** `in-progress` (Phase 1 started 2026-09-16; parent TKT-106 `in-progress`; ADR-018 `accepted`)
- **Responsible agent:** frontend-lead, research-lead
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **References:** `docs/architecture/search-pipeline.md` Stage 1-2, `docs/architecture/consumer-discovery.md` §1 (five-rule contract), `docs/architecture/tech-stacks.md` (web client)

## Goal

Implement the client-side pipeline on-device in `@csprng/web` (Next.js + React 19, browser/WASM runtime). The raw NL never leaves the device; PII-filtered text is produced client-side (not free-form text). On-device stages: PII/safety filter → embedder (dual-use: embedding + intent classification via similarity) → taxonomy-token extraction → quantizer → ship `{PII-filtered_text, structured_envelope, int8_vector, model_version}` to the server. Zero raw NL reaches the server (`ADR-018` D2; `search-pipeline.md:98`, `consumer-discovery.md:134`).

**Design decision:** Intent classification uses embedding similarity (cosine similarity against a reference-phrase dictionary), NOT an LLM. The same embedder that produces the search vector also classifies intent. This is the lightest, cleanest, Apache-2.0-licensed path (`@xenova/transformers` library + `all-MiniLM-L6-v2` model). Alternatives are documented for later if needs change (see Alternatives section).

## Scope

- In scope:
  - **PII/safety filter** (Stage 1): deterministic regex (emails, phones, URLs, addresses) + multilingual common-first-names list + capitalization/co-occurrence heuristics; safety filter for abuse/controlled topics/platform policy. Runs on raw NL before intent classification.
  - **Embedder + intent classification** (Stage 2): `@xenova/transformers.js` + `all-MiniLM-L6-v2` (MIT, ~23 MB wasm). Produces int8 vector for search AND classifies intent via cosine similarity against a reference-phrase dictionary. Intent envelope: `{service_type, subject, time, language, audience, urgency}` + abuse/topic validation flag.
  - **Taxonomy-token extraction**: closed-vocabulary terms extracted from the structured envelope; these are the embedding input surface.
  - **Ship**: `{structured_envelope, int8_vector, model_version}` to server. Zero text.
  - **Fallback**: embedder unavailable → degrade to lexical/token matching (taxonomy tokens only)
  - **PII filter false-positive handling**: consumer sees "we excluded: X" notice
  - **Package integration**: `@xenova/transformers.js` verified in `apps/web` dependency tree
  - **Reference phrases**: JSON dictionary of 2-3 reference phrases per intent category; cosine similarity threshold for classification confidence
- Out of scope / non-goals:
  - Server-side stages (TKT-106b through TKT-106g)
  - Voice/STT input surface (TKT-011 deferred; tokenizer string-input keeps it pluggable)
  - Vendor/model pins (deferred to ADR per TKT-105)
  - Schemas-as-final, key material, wire formats (deferred to ADR)
  - On-device LLM intent parser (deferred — see Alternatives)

## Primary approach: embedding-similarity intent classification

The embedder (`all-MiniLM-L6-v2`, 22.7M params, 384-dim, Apache-2.0) produces a vector for the PII-sanitized query. Cosine similarity against a small dictionary of reference phrases per intent category determines the intent. This is dual-use: the same vector is the semantic search input, and the similarity score is the intent classifier.

**Why this path (cleanest):**

- Apache-2.0 license (`transformers` + `MiniLM-L6-v2`) — no license risk (GREEN, cleared in registry)
- No training data needed — reference phrases only
- No LLM dependency — smallest possible client bundle
- Same model serves both search and intent — no duplicate inference
- Accuracy is measurable (cosine similarity thresholds are explicit)

**Benchmark gap:** Intent classification accuracy via embedding similarity against our taxonomy categories has NOT been measured. The pattern is proven conceptually (`lusob/embeddings-is-all-you-need`) but the specific accuracy on our intent categories is unknown. This is a known gap; a benchmark spike can validate it before production. The threshold-based approach (cosine similarity > confidence threshold) makes it measurable regardless.

## Candidate models (ranked, cleanest path first)

**On-device embedding + intent classification:**
| # | Model | Size | Quality | Latency | License | Verdict |
|---|-------|------|---------|---------|---------|---------|
| 1 | `@xenova/transformers` + all-MiniLM-L6-v2 | 23 MB wasm | 0.5609 MTEB, 78.90 STS | ~5-10ms | Apache-2.0 ✓ GREEN | **PRIMARY** — dual-use (search + intent), no training needed |
| 2 | `@ternlight/base` | ~7 MB wasm | 0.844 Spearman, NDCG@10=0.465 | ~5ms p50 | MIT ✓ GREEN | **Alternative** — smaller, faster, but no built-in intent classification |
| 3 | `@ternlight/mini` | ~5 MB wasm | 0.820 Spearman, NDCG@10=0.45 | ~2.5ms p50 | MIT ✓ GREEN | **Alternative** — latency-critical option |
| 4 | `wasmicro` + BERT-base | 199 KB bundle | BERT-base parity | CPU-only | Apache-2.0 ✓ GREEN | **Alternative** — ultra-small, limited model family |

**Excluded (license):**

- Ogma family (micro/mini/small/base/large) — CC-BY-NC-4.0 = RED under license policy
- `on-device-intent-sdk` (DryNRusk) — PolyForm Noncommercial 1.0.0 = RED under license policy
- Emlet — license ambiguous (HF shows NOASSERTION); requires primary-source verification

**Deferred alternatives (if needs change):**

- On-device LLM for intent parsing (Qwen2.5-3B Q4_K_M, Apache-2.0, ~1.6 GB) — if intent classification requires deeper semantic understanding beyond embedding similarity
- LiteRT-LM + Gemma 4 E2B (Apache-2.0, ~2.58 GB) — if on-device generative intent parsing is needed
- These are documented as fallbacks, NOT the primary path

## Acceptance criteria

- [ ] PII filter + safety filter runs on-device on raw NL before intent classification; no text reaches the embedder or server
- [ ] Embedder produces int8 vector via `@xenova/transformers.js` + all-MiniLM-L6-v2; intent classification via cosine similarity against reference-phrase dictionary
- [ ] Intent envelope produced: `{service_type, subject, time, language, audience, urgency}` + abuse/topic validation flag
- [ ] Taxonomy-token extraction feeds the embedder; embedder operates over taxonomy tokens only (not free-form text)
- [ ] Ship payload is `{PII-filtered_text, structured_envelope, int8_vector, model_version}` — zero raw NL (`ADR-018` D2; `search-pipeline.md:98`, `consumer-discovery.md:134`)
- [ ] Fallback: embedder unavailable → degrade to lexical/token matching (taxonomy tokens only)
- [ ] PII filter false-positive handling: consumer sees "we excluded: X" notice
- [ ] Reference phrases dictionary (JSON) present in `apps/web`; cosine similarity threshold configurable
- [ ] Latency budget: PII filter <100ms, embedder <500ms (on-device, cold-start excluded)
- [ ] `@xenova/transformers` verified in `apps/web` dependency tree; no new license issues (Apache-2.0, cleared)
- [ ] `npx jest` + `npx playwright` tests green; `npx prettier --check` clean
- [ ] Cross-references resolve: `search-pipeline.md` Stage 1-2, `consumer-discovery.md` §1, `tech-stacks.md` (web client)
- [ ] Benchmark gap: synthetic F1=58.33% measured (`106i` v0.1); real-user accuracy unverified (`106i`); production requires verified accuracy gate

## Verification

- `npx jest` on `apps/web` search pipeline module — green
- `npx playwright` — client-side pipeline tests green (register → type NL → verify no raw text in network payload)
- `npx prettier --check` — clean
- `grep` for raw-text network payload — zero occurrences
- `grep` for vendor/model pins not in ADR — zero leaks
- Package license verified against `docs/architecture/license-policy.md` (GREEN/MIT/Apache-2.0 only)
- Packet inspection confirms `{structured_envelope, int8_vector, model_version}` only — zero free-form text
- Reference phrases dictionary present and loadable
- Intent classification confidence scores measurable (cosine similarity output verified)

## Risks / open questions

- **Benchmark gap** — intent classification accuracy via embedding similarity on our taxonomy is UNMEASURED. A benchmark spike is recommended before production. The threshold-based approach makes this measurable.
- **Reference phrase quality** — classification accuracy depends on reference phrase coverage and quality. Needs product review of the intent category dictionary.
- **Bundle size** — `@xenova/transformers.js` + all-MiniLM-L6-v2 adds ~23 MB WASM to the web bundle. This is the primary concern for page load performance.
- **On-device LLM alternatives deferred** — if intent classification requires deeper semantic understanding, the LLM-based alternatives (Qwen2.5-3B, LiteRT-LM/Gemma-4) are documented as fallbacks but NOT the primary path. Revisit if the benchmark spike shows embedding similarity is insufficient.
- **Model selection** deferred to ADR (TKT-105 deferred #1) — this ticket uses the selected model
- **License verification** — every candidate model's license must be verified against a primary source and recorded in the license registry before adoption (license-first policy)
- **Workspace is dirty with other slices' work; stage only owned files.**
