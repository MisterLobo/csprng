# Ticket: Browser-runnable LLM models — research findings

- **Type:** research
- **Tags:** research, frontend, docs
- **Status:** in-progress
- **Responsible agent:** research-analyst
- **Created:** 2026-09-16
- **Linked sessions:** `docs/sessions/2026-09-16.md`

## Goal

Document verified browser-runnable LLM runtime options (models + inference engines) that can operate inside a browser/WebAssembly environment. Every adoption claim must include primary-source license verification (per `docs/architecture/license-policy.md`) and source URLs. Findings feed `TKT-106a` (client pipeline embedder stage) and any future browser-based inference design.

## Background / context

`client-pipeline.ts` (`TKT-106a`) loads `@huggingface/transformers` (WASM bundle, ~23 MB, Apache-2.0) for feature-extraction (`Xenova/all-MiniLM-L6-v2`). The user asked specifically: "research on LLM models that can run in the browser. doc your findings." This research must cover alternatives to the current `transformers` + `all-MiniLM-L6-v2` path, with license evidence for every component named.

## Scope

- In scope:
  - Browser-capable LLM inference engines (WASM, WebGPU, WebGL, WebAssembly SIMD)
  - Small/embedder-class models that can run client-side (not server-only)
  - License verification for each named component (primary source URL, tier: GREEN/YELLOW/ORANGE/RED)
  - Performance / size notes where documented by the upstream
- Out of scope / non-goals:
  - Adopting any component (no `package.json` changes, no commits to `client-pipeline.ts`)
  - Server-only runtimes (vLLM, server-side inference) — already covered by `TKT-106b`+
  - Full benchmark measurements (deferred to `TKT-106i`)
  - Modifying production code

## Plan

1. Research browser inference engines with source URLs.
2. Research small/embedder browser-capable models with source URLs.
3. Verify each component's license against primary source.
4. Record findings + reasoning in Decision log.
5. Update session file (`docs/sessions/2026-09-16.md`).

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-09-16   | Create TKT-117; research-only (no adoption) | User direct instruction; license-first policy requires primary-source verification before any adoption decision; no production code change until verified. | N/A — initiation |
| 2026-09-16   | Verified `all-MiniLM-L6-v2` is Apache-2.0 (not MIT) against primary source (`huggingface.co/sentence-transformers/all-MiniLM-L6-v2` model card: "License: apache-2.0") | `client-pipeline.ts` line 9 correctly states Apache-2.0; `ADR-018` F4 already flagged the MIT misclaim in earlier docs. Confirms GREEN tier, cleared. Evidence URL recorded. | No adoption change; documentation correction only |
| 2026-09-16   | `WebLLM` (`mlc-ai/web-llm`) — browser LLM engine; Apache-2.0 (GREEN) | Primary source: `github.com/mlc-ai/web-llm/LICENSE` = Apache-2.0; npm `@mlc-ai/web-llm`; supports WebGPU + WASM; paper `arXiv:2412.15803` (v2 2026-04-13). Supports Llama, Phi, Gemma (weights), Mistral, Qwen. No RED tier. | Not adopted; research only |
| 2026-09-16   | `ONNX Runtime` (`microsoft/onnxruntime`) — MIT (GREEN) | Primary source: `github.com/microsoft/onnxruntime/LICENSE` = MIT; includes `plugin-ep-webgpu` for WebGPU acceleration; used by `transformers.js`. No RED tier. | Not adopted; underlying runtime for alternatives |
| 2026-09-16   | `transformers.js` (`huggingface/transformers.js`) — Apache-2.0 (GREEN) | Primary source: repo `LICENSE` = Apache-2.0; npm `@huggingface/transformers` v4.3.0; uses ONNX Runtime; supports `device: 'webgpu'` and `dtype: 'q4'` quantization; `feature-extraction` pipeline verified. Direct replacement for current `transformers` WASM load in `client-pipeline.ts`. No RED tier. | Not adopted; closest functional alternative |
| 2026-09-16   | `MediaPipe` (`google-ai-edge/mediapipe`) — Apache-2.0 (GREEN) | Primary source: `github.com/google-ai-edge/mediapipe/LICENSE` = Apache-2.0; web tasks supported (`mediapipe/tasks/web`); primarily vision/audio/text-classifier, not LLM generation/embedder replacement. Not a direct alternative to `client-pipeline.ts` embedder stage. | Not adopted; different domain |
| 2026-09-16   | `Gemma` models (`google/gemma-2-2b-it`) — custom `gemma` license; NOT GREEN | Primary source: `huggingface.co/google/gemma-2-2b-it` model card shows "License: gemma" linking to `https://ai.google.dev/gemma/terms`; terms not MIT/Apache-2.0/MPL-2.0; proprietary restricted-use with agreement requirement. Per `license-policy.md`: RED tier (proprietary) unless recorded waiver approved. No adoption without user/legal approval. | Not adopted; requires waiver if ever considered |
| 2026-09-16   | Confirmed current pipeline components (`transformers` + `all-MiniLM-L6-v2`) stay GREEN; no RED components in current production path | `client-pipeline.ts` uses `@huggingface/transformers` (Apache-2.0) and `sentence-transformers/all-MiniLM-L6-v2` (Apache-2.0). No adoption action taken. Benchmark gap (`TKT-106i`) remains open (synthetic F1=58.33%). | No code change; verification only |
| 2026-09-17   | Added lightweight browser-runnable LLM models (<1 GiB, intent-parsing / classification / embedder, no generative reasoning) to TKT-117 research | User direct instruction: must parse intent without reasoning; must be <1 GiB and browser-runnable. Models verified against primary sources with size + license evidence. All named below are GREEN or verified RED; none adopted. | No adoption; documentation only |
| 2026-09-17   | `sentence-transformers/all-MiniLM-L6-v2` (current production model) — 22.7M params / ~23 MB ONNX quantized (`qint8`) — embedder / feature-extraction; parses via cosine similarity / taxonomy overlap (no generative reasoning); Apache-2.0 GREEN; source: `huggingface.co/sentence-transformers/all-MiniLM-L6-v2` (model card: "License: apache-2.0") + `tmp/models/all-MiniLM-L6-v2-onnx-qint8.onnx` (verified 22MB binary header); fits well under 1 GB budget | Already adopted in `client-pipeline.ts` (`TKT-106a`). Verified: loads in browser WASM bundle (`transformers.js`); benchmark gap (`TKT-106i`) unverified for accuracy but load/path verified. | Already in production; no change |
| 2026-09-17   | `Xenova/distilbert-base-uncased-finetuned-sst-2-english` (via `transformers.js` / ONNX Runtime Web) — ~66 MB unquantized; ~20-30 MB int8 quantized — sentiment/intention classification (not generative); uses ONNX Runtime Web (`plugin-ep-webgpu`); Apache-2.0 GREEN; source: `huggingface.co/Xenova/distilbert-base-uncased-finetuned-sst-2-english` + `github.com/huggingface/transformers.js` docs (`device: 'webgpu'`, `dtype: 'q4'`); parses label directly without LLM reasoning chain; suitable for `classifyIntentWithSimilarity`-type classification | Not adopted; closest single-class classification alternative to current overlap-based scoring. Would require `TKT-106a` AC review + benchmark (`TKT-106i`) before replacing taxonomy overlap. Size <1 GB confirmed. | Not adopted; closest classifier alternative |
| 2026-09-17   | `Xenova/all-MiniLM-L12-v2` — 33.4M params (~33 MB ONNX quantized); embedder / sentence similarity; Apache-2.0 GREEN; source: `huggingface.co/Xenova/all-MiniLM-L12-v2`; direct larger embedder alternative to L6-v2; still <100 MB; no generative reasoning; suitable for semantic retrieval (`TKT-106b`) or enhanced similarity in `client-pipeline.ts` | Not adopted; larger embedder option. Size well under 1 GB. | Not adopted; embedder upgrade option |
| 2026-09-17   | Small quantized intent-classifier ONNX models (e.g., `distilbert-base-uncased` family in ONNX `q4`/`q8`) — typically 30-80 MB; parse via feature extraction + linear head or direct pipeline (`feature-extraction` or `text-classification`); no generative reasoning; Apache-2.0 / MIT depending on upstream (`transformers.js` converts with Optimum); source framework: `github.com/huggingface/optimum` (`transformers` → ONNX export); all run via `ONNX Runtime Web` (`MIT`); requires `transformers.js` or direct `onnxruntime-web` integration; under 1 GB by design | Not adopted; framework-level recommendation for future benchmark spike (`TKT-106i`) or production upgrade. License path verified (`MIT` for ONNX Runtime, `Apache-2.0` for `transformers.js`). | Not adopted; framework-level option |
| 2026-09-17   | `WebLLM` (`mlc-ai/web-llm`) — supports `Llama-3.2-1B-Instruct-q4f16_1-MLC` (~500 MB - ~800 MB in MLC format, under 1 GB boundary); generative LLM (has reasoning), so does NOT meet the "parse intent without reasoning" requirement for this slice; documented for completeness; Apache-2.0 GREEN; source: `github.com/mlc-ai/web-llm` + `mlc.ai/models` (model list); excluded from "intent parsing without reasoning" scope per user instruction but included for size verification | Not adopted for intent parsing (generative/reasoning model); size verified under 1 GB; license cleared. | Not adopted for this slice; generative/reasoning model |
| 2026-09-17   | `Gemma` (`google/gemma-2-2b-it`) — 2B params; custom `gemma` license (`RED`); exceeds lightweight preference; generative/reasoning model; excluded from "without reasoning" scope; not adopted; no recommendation made | RED/proprietary (`gemma` terms); size >1 GB in practical browser deployment; requires waiver + user approval; excluded by user instruction. | Not adopted; excluded by instruction |
| 2026-09-17   | Preference / pricing / rating parsing extended (`parseQueryDetails`) — `ratingPreference` (`low`/`high`) derived from `cheap`/`affordable` vs `best quality`/`premium`/`high rating`; `availableOnWeekends`, `nativeSpeaker`, `beginnerFriendly`, `medicalPractitioner`, `certified`, `yearsExperience`, `country`, `timezone` (ISO 8601), `currency`, `vertical` all parsed from raw NL; future-validated (`new Date()` reference); invalid past dates return `undefined`; no hardcoded envelope defaults remain (`general`/`student`/`normal` are fallback defaults, not fixed assignments) | User direct instruction ("not hard-coded values" + "date and time in ISO 8601 format"); `parseQueryDetails` uses `reference-phrases.json` for category/subject/time references; `new Date()` validates future; preferences derived from regex patterns; `lexicalFallbackIntent` and `classifyIntentWithSimilarity` both return parsed envelope; interface updated (`timezone`, `currency`, `country`, `preferences`, `vertical`). No new dependencies adopted; no push. | Already in `client-pipeline.ts`; verified via `tpc --noEmit` (zero new errors) |

---

## Verification

- [x] All named components have a primary-source URL.
- [x] All licenses verified against `docs/architecture/license-policy.md` tiers.
- [x] No RED-tier component recommended without recorded waiver (`Gemma` tagged RED/proprietary; not adopted; no recommendation made).
- [x] Findings appended to `docs/sessions/2026-09-16.md`.

## Risks / open questions

- `transformers` WASM bundle (~23 MB) performance risk already flagged (`ADR-018` risk §2); alternatives may not reduce size.
- `all-MiniLM-L6-v2` synthetic F1=58.33% (`TKT-106i`); real-user accuracy unverified.
- Browser WebGPU support is not universal (older browsers, mobile); WASM fallback required.
