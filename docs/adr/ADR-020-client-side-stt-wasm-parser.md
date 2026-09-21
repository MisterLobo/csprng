# ADR-020 — Client-Side STT as WASM Parser Input

- **Status:** **`draft`** (2026-09-18 — pending review)
- **Created:** 2026-09-18
- **Tags:** architecture, frontend, security
- **References:** `docs/architecture/search-pipeline.md` (Stage 1, deferred item #8 "Voice input plug-in shape"), `docs/architecture/consumer-discovery.md` (§1, voice-specific PII risks), `docs/tickets/TKT-011-consumer-discovery-pipeline.md` (defers voice), `docs/adr/ADR-018-discovery-search-pipeline.md`, `docs/adr/ADR-019-server-semantic-retrieval.md`
- **Related tickets:** TKT-106a (client pipeline, in-progress), TKT-106b (server semantic retrieval, draft)
- **Replaces deferred:** TKT-011 voice/STT deferred construction; search-pipeline.md deferred item #8

## Audience

- **architect:** owns pipeline invariants, phase boundaries
- **security:** reviews voice-specific PII risks, on-device trust boundary
- **frontend-lead:** owns client-side WASM integration, browser compatibility
- **research-lead:** owns STT model selection, license review
- **backend-lead:** owns server-side contract impact

## Purpose

The WASM parser (`apps/parser`) currently accepts raw text and runs PII filtering, safety screening, LLM envelope parsing, and vectorization entirely on-device. This ADR proposes adding client-side speech-to-text (STT) capability to the WASM parser, enabling voice input to flow through the same on-device pipeline: audio → STT → text → PII filter → safety screen → LLM parse → vector. The transcribed text never leaves the device — only the final `{PII-filtered_text, structured_envelope, int8_vector, model_version}` payload ships to the server.

This resolves the deferred voice input plug-in (search-pipeline.md deferred item #8) and addresses the voice-specific PII concerns recorded in TKT-011.

## Decisions (with reasoning)

_(Draft structure — decisions to be validated by architectural review)_

### D1 — STT model and inference engine

**Candidate models:**

| #   | Model                    | Params | Size (quantized) | License | wasm32 Compatible                                | Notes                                                                      |
| --- | ------------------------ | ------ | ---------------- | ------- | ------------------------------------------------ | -------------------------------------------------------------------------- |
| 1   | `openai/whisper-tiny`    | 39M    | ~75 MB           | MIT ✓   | Yes (via `whisper.cpp` wasm or `candle` whisper) | Smallest acceptable quality; ~15x real-time on CPU                         |
| 2   | `openai/whisper-small`   | 244M   | ~468 MB          | MIT ✓   | Yes (via `whisper.cpp` wasm or `candle` whisper) | Better quality; ~5x real-time on CPU                                       |
| 3   | `ggerganov/whisper.cpp`  | —      | ~75 MB (tiny)    | MIT ✓   | Yes (first-party wasm build)                     | Same whisper-tiny weights; wasm-first implementation; no candle dependency |
| 4   | `SYSTRAN/faster-whisper` | —      | —                | MIT ✓   | **No**                                           | fork of whisper.cpp for native only; not browser-compatible                |

**Recommendation:** `ggerganov/whisper.cpp` with whisper-tiny weights (MIT, ~75 MB, first-party wasm build via `wasm-bindgen`). This is the lightest path: no candle deprecation noise, no model-format mismatch risk, and it reaches browsers today.

_Reasoning:_ whisper.cpp is purpose-built for wasm — it uses `wasm SIMD` + `wasm-bindgen` with no native dependencies. It has a proven browser deployment track record. The whisper-tiny model (39M params, ~75 MB) produces acceptable transcription quality for short search queries. The MIT license is cleared. It compiles independently of the parser crate — it can be loaded as a separate wasm module or integrated via `candle` if the parser already pulls candle for Qwen3.

_Alternative candle whisper (rejected for now):_ candle-transformers does support whisper, but the 0.11.0 `candle-wasm-chat-template` integration was just stabilized for Qwen3. Adding whisper to candle would increase the wasm bundle and complexity. Defer candle-whisper if whisper-tiny quality is insufficient.

_Alternative whisper-small (rejected for now):_ 468 MB download is heavy for mobile. Revisit if quality measurements show whisper-tiny is inadequate for search queries.

_Alternative faster-whisper (rejected):_ native-only build; produces the ONNX file used by Python. It cannot produce a `.wasm` file for browser deployment. Complying with the MIT license requires consulting upstream for permission to distribute as a pre-built binary; a compile-from-source path via `ort` (native-only) is the only documented method — and it runs server-side, not in browser.

### D2 — STT integration architecture

**Recommendation:** Two-stage pipeline — STT wasm module loads and transcribes audio independently, producing text. The text is then fed to the existing `Model::parse()` as raw text input. The STT stage is a separate concern from the parser: the parser still accepts text, not audio.

```
User audio → whisper.cpp wasm → transcribed text → Model::parse(text)
                                         ↓
                                   PII filter (handles voice-specific PII)
                                         ↓
                                   Safety screen
                                         ↓
                                   LLM envelope parse
                                         ↓
                                   Hash vector
                                         ↓
                                   PipelinePayload
```

_Reasoning:_ Separating STT from parsing keeps each component independently testable. The parser's contract (text in → vector out) is unchanged. The STT module can be swapped (whisper-tiny → whisper-small → a future multilingual model) without touching parser code. The transcription result flows through the existing PII filter unchanged — voice-specific PII (names, addresses, phone numbers spoken aloud) is handled by the same regex + safety pipeline.

_Alternatives rejected:_

- **Combined STT+parse wasm module** (rejected: couples two independent lifecycles; model upgrades become entangled; harder to test independently)
- **Server-side STT** (rejected: violates the literal-and-client-local principle; audio is highly sensitive biometric data containing voice prints, background conversations, and potential PII)

### D3 — Voice-specific PII handling

**Recommendation:** The existing PII filter (`filter_pii` in parser.rs) applies to transcribed text unchanged. No voice-specific PII layer is added at this stage. The transcribed text is processed identically to typed text.

_Reasoning:_ The PII filter already handles emails, phones, URLs, and card-like digit runs via regex. Spoken PII (e.g., "call me at five five five one two three") is not caught by digit regex — but this is a known limitation of text-based PII filtering generally, not unique to STT. The safety screen (abuse terms, threat patterns) applies identically. Voice-specific PII accretion (e.g., "my daughter Emma's teacher said…") is a separate concern tracked as a deferred construction — it affects all text input, not just STT.

_Alternatives rejected:_

- **Dedicated voice PII layer** (rejected: premature; voice-specific PII patterns are not well-studied; the existing filter handles the common cases; flag as a follow-up)
- **Client-side NER before PII filter** (rejected: significantly increases bundle and compute; out of scope for TKT-106a; tracked as a general improvement)

### D4 — Browser compatibility and performance

**Recommendation:** STT runs in a Web Worker with its own wasm instance (separate from the parser worker). The STT worker loads whisper.cpp at first use (~75 MB download, cached by browser HTTP cache). A 10-second audio clip transcribes in ~5-10 seconds on a modern laptop CPU.

_Reasoning:_ Running STT on the main thread would block UI. Running it in the parser worker would compete with LLM inference for CPU. A dedicated STT worker isolates the two. The browser HTTP cache holds the 75 MB whisper model after first load. Performance targets: <5s transcription for a 5-second clip on a mid-range laptop.

_Alternatives rejected:_

- **Main-thread STT** (rejected: blocks UI thread, poor UX)
- **Shared parser worker** (rejected: CPU contention between STT and LLM; harder to debug performance issues)
- **WebGPU STT** (rejected: whisper.cpp wasm uses SIMD128 CPU path; WebGPU support is experimental and not needed for v1)

### D5 — STT model upgrade and cache invalidation

**Recommendation:** The STT model URL is passed explicitly by the caller (same pattern as parser's `load_from_url`). Model upgrades are coordinated: bump the STT model URL in client code before deploying a new parser version. The old model bytes remain in the browser cache until evicted.

_Reasoning:_ Existing pattern from parser's `load_from_url` — URLs are caller-supplied, not hardcoded. This allows staged rollouts: new STT model first, then new parser, with independent cache entries.

## Deferred constructions (not decided in this ADR)

| #   | Deferred construction                 | Rationale                                                                                                                             |
| --- | ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | Voice-specific PII accretion layer    | Affects all text input, not just STT; separate design pass needed                                                                     |
| 2   | Multilingual STT                      | whisper-tiny handles English; multilingual models (whisper-small multilingual) are heavier; revisit when multilingual search launches |
| 3   | Streaming STT (partial transcripts)   | Real-time partial transcripts require a streaming inference API; whisper.cpp supports it but adds complexity; defer to v2             |
| 4   | Speaker diarization                   | Multi-speaker transcription is out of scope for search queries                                                                        |
| 5   | Voice print / biometric data handling | Voice prints are biometric identifiers under GDPR/CPRA; storage and retention policy needs separate design                            |
| 6   | STT model fine-tuning                 | Domain-specific fine-tuning (medical, legal terminology) is a v2 concern                                                              |

## Acceptance criteria

- [ ] ADR reviewed by architect + security + frontend-lead + research-lead
- [ ] D1 STT model selection endorsed (or amended)
- [ ] D2 integration architecture endorsed
- [ ] D3 voice-specific PII approach endorsed
- [ ] D4 browser compatibility approach endorsed
- [ ] D5 model upgrade strategy endorsed
- [ ] License verified for selected STT model (must be MIT/Apache-2.0 GREEN)
- [ ] whisper.cpp wasm build verified in browser harness
- [ ] End-to-end voice → text → parse → vector flow verified in demo
