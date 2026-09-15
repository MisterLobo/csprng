# Ticket: Client-side pipeline (on-device PII filter + intent parser + embedder)

- **Type:** feature
- **Tags:** frontend, security, docs
- **Status:** draft
- **Responsible agent:** frontend-lead, research-lead
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **References:** `docs/architecture/search-pipeline.md` Stage 1-2, `docs/architecture/consumer-discovery.md` §1 (five-rule contract), `docs/architecture/tech-stacks.md` (P runtime, web client)

## Goal

Implement the client-side pipeline on-device in `@csprng/web` (Next.js + React 19, browser/WASM runtime). The raw NL never leaves the device. On-device stages: PII/safety filter → intent parser → taxonomy-token extraction → embedder → quantizer → ship `{structured_envelope, int8_vector, model_version}` to the server. Zero free-form text of any kind reaches the server.

## Scope

- In scope:
  - **PII/safety filter** (Stage 1): deterministic regex (emails, phones, URLs, addresses) + multilingual common-first-names list + capitalization/co-occurrence heuristics; safety filter for abuse/controlled topics/platform policy. Runs on raw NL before intent parsing.
  - **Intent parser** (Stage 2): on-device LLM/inference transforming PII-sanitized NL into structured envelope `{service_type, subject, time, language, audience, urgency}` + abuse/topic validation flag
  - **Taxonomy-token extraction**: closed-vocabulary terms extracted from the structured envelope; these are the embedding input surface
  - **Embedder**: produces int8 vector over taxonomy tokens; quantized for transport
  - **Ship**: `{structured_envelope, int8_vector, model_version}` to server. Zero text.
  - **Fallback**: embedder unavailable → degrade to lexical/token matching (taxonomy tokens only)
  - **PII filter false-positive handling**: consumer sees "we excluded: X" notice
  - **Package integration**: `@xenova/transformers.js` or `@ternlight` package verified in `apps/web` dependency tree
- Out of scope / non-goals:
  - Server-side stages (TKT-106b through TKT-106g)
  - Voice/STT input surface (TKT-011 deferred; tokenizer string-input keeps it pluggable)
  - Vendor/model pins (deferred to ADR per TKT-105)
  - Schemas-as-final, key material, wire formats (deferred to ADR)

## Candidate models (see TKT-106 research table)

**On-device embedding:** `@ternlight/base` (MIT, ~7 MB wasm, ~5ms p50, 0.844 Spearman) recommended; `@ternlight/mini` (MIT, ~5 MB wasm, ~2.5ms p50, 0.820 Spearman) as latency-critical alternative. Ogma family excluded (CC-BY-NC-4.0 = RED under license policy).

**On-device intent parser:** Qwen2.5-3B Q4_K_M (Apache-2.0, ~1.6 GB) recommended; Gemma 4 E2B via LiteRT-LM (Apache-2.0) as alternative; on-device-intent-sdk (Apache-2.0) as no-LLM alternative.

## Acceptance criteria

- [ ] PII filter + safety filter runs on-device on raw NL before intent parsing; no text reaches the embedder or server
- [ ] Intent parser produces typed envelope `{service_type, subject, time, language, audience, urgency}` + abuse/topic validation flag
- [ ] Taxonomy-token extraction feeds the embedder; embedder operates over taxonomy tokens only (not free-form text)
- [ ] Ship payload is `{structured_envelope, int8_vector, model_version}` — zero free-form text (verified by packet inspection)
- [ ] Fallback: embedder unavailable → degrade to lexical/token matching (taxonomy tokens only)
- [ ] PII filter false-positive handling: consumer sees "we excluded: X" notice
- [ ] Latency budget: PII filter <100ms, embedder <500ms (on-device, cold-start excluded)
- [ ] Package (`@xenova/transformers.js` or `@ternlight`) verified in `apps/web` dependency tree; no new license issues
- [ ] `npx jest` + `npx playwright` tests green; `npx prettier --check` clean
- [ ] Cross-references resolve: `search-pipeline.md` Stage 1-2, `consumer-discovery.md` §1, `tech-stacks.md` (web client)

## Verification

- `npx jest` on `apps/web` search pipeline module — green
- `npx playwright` — client-side pipeline tests green (register → type NL → verify no raw text in network payload)
- `npx prettier --check` — clean
- `grep` for raw-text network payload — zero occurrences
- `grep` for vendor/model pins not in ADR — zero leaks
- Package license verified against `docs/architecture/license-policy.md` (GREEN/MIT/Apache-2.0 only)
- Packet inspection confirms `{structured_envelope, int8_vector, model_version}` only — zero free-form text

## Risks / open questions

- **On-device LLM size** — Qwen2.5-3B (~1.6GB) and Gemma-4 E2B (~2.58GB) are large for mobile; graceful degradation for low-end devices needs an ADR (TKT-105 deferred #7)
- **Intent parser quality** — on-device LLM for intent parsing is an untested construction choice; validation on our taxonomy is needed before production
- **Model selection** deferred to ADR (TKT-105 deferred #1) — this ticket uses the selected model; the embedding model and intent parser choice gate implementation
- **Bundle size** — adding an inference engine + model to the web bundle impacts page load; the `@ternlight` engine (~5-7 MB wasm) is the primary concern
- **License verification** — every candidate model's license must be verified against a primary source and recorded in the license registry before adoption (license-first policy)
- **Workspace is dirty with other slices' work; stage only owned files.**
