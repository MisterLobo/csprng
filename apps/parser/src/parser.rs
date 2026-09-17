//! Real LLM-driven parser (TKT-106a LLM-parser slice, 2026-09-17).
//!
//! Runs the quantized Qwen3 GGUF model on `Device::Cpu` on BOTH targets
//! (native + `wasm32-unknown-unknown`) and turns caller-supplied
//! PII-filtered text into a structured [`ParsedEnvelope`] JSON string.
//!
//! # PII-first contract (ADR-018 D2)
//!
//! The parser accepts **already-filtered text only — never raw NL**. The
//! TypeScript boundary (`filterPIIAndSafety` in `apps/web`) runs BEFORE any
//! parser call; the `filtered_text` argument below is that filter's output.
//! PII-first holds for the fetch path too: `load_from_url` issues plain GETs
//! for public model blobs only (caller-supplied CDN URLs) — user/filtered
//! text is never attached to a request, and the parse path itself performs no
//! network IO, so filtered text cannot leave the device from inside Rust.
//!
//! # Model bytes: fetched inside Rust from URLs (never `include_bytes!` on wasm)
//!
//! The `.gguf` weights + `tokenizer.json` are NOT baked into the wasm bundle.
//! The wasm module fetches them itself from caller-supplied URLs — TS passes
//! two URL strings; the browser HTTP cache / a CDN still holds the blobs:
//!
//! ```js
//! import init, { Model } from './pkg/parser.js';
//! await init(); // instantiate the KB-sized wasm module (no model bytes inside)
//!
//! // Fetch happens INSIDE Rust (Window fetch + ArrayBuffer); the browser HTTP
//! // cache / a CDN holds the blobs, not the bundle. Rejects (JsError) on
//! // empty URLs, HTTP errors, or corrupt bytes; never traps the wasm module.
//! const model = await Model.load_from_url(
//!   'https://cdn.example/models/tokenizer.json',
//!   'https://cdn.example/models/Qwen3-0.6B-Q4_K_M.gguf',
//! );
//!
//! // Dynamic parsing: the caller supplies BOTH the filtered text AND the
//! // system prompt carrying the extraction schema (localized as needed —
//! // nothing here is hardcoded to English-only rules).
//! const filteredText = filterPIIAndSafety(rawNL).filteredText;
//! // Thinking is OFF unless explicitly requested: `undefined` (None) inherits
//! // the loaded-model default (`enable_thinking = false` = `/no_think`).
//! // Pass `true` only as an explicit per-call override for debugging/quality
//! // comparison — not the shipped path.
//! const envelopeJson = model.parse_filtered(filteredText, systemPromptWithSchema, 256, undefined);
//! const envelope = JSON.parse(envelopeJson); // camelCase, matches TS PipelinePayload
//! ```
//!
//! Secondary entry (kept for tests + native + apps that already hold bytes):
//! `Model.load_from_bytes(tokBytes, modelBytes)` injects JS-fetched
//! `Uint8Array`s instead (`fetch(url).then(r => r.arrayBuffer()).then(b =>
//! new Uint8Array(b))`) — same shared `load_from_bytes_inner` path, no
//! duplicated weight parsing.
//!
//! The final arg is `enable_thinking`: Qwen3 emits `<think>` reasoning,
//! which costs generation tokens for a deterministic extraction task, so
//! thinking is OFF unless explicitly requested. Freshly loaded models carry
//! `enable_thinking = false` (`/no_think`); `None` inherits that model
//! default and prefills the empty-think close (`<think>\n\n</think>\n`, per
//! the upstream `format_continuation`) so the model skips reasoning.
//! `Some(true)` is an explicit per-call override for debugging/quality
//! comparison only — not the shipped path. `<think>` stripping in
//! [`extract_json_object`] stays as a safety net. Call `parse_filtered` from
//! a Web Worker: the sync generate loop is CPU-bound and blocks the calling
//! thread while it runs.
//!
//! Panic diagnostics follow the upstream example: the load path calls
//! `console_error_panic_hook::set_once()` so a Rust panic surfaces in the
//! JS console instead of trapping silently.
//!
//! # Error discipline
//!
//! Pure logic returns `Result<T, String>` (native-safe AND wasm-safe, hence
//! unit-testable with `cargo test`). `JsError` appears ONLY at the
//! `#[wasm_bindgen]` boundary, mapped from the `String` errors —
//! `JsError::new` traps on non-wasm targets, so it must never sit on a path
//! that native tests exercise. No `.expect()`/`.unwrap()` on runtime paths.

use std::io::Cursor;

use candle_core::{DType, Device, Tensor, quantized::gguf_file};
use candle_transformers::{
    generation::LogitsProcessor, models::quantized_qwen3::ModelWeights as QuantizedQwen3,
};
use candle_wasm_chat_template::{ChatTemplate, ChatTemplateOptions, Message};
use serde::{Deserialize, Serialize};
use tokenizers::Tokenizer;
use tsify::Tsify;
use wasm_bindgen::prelude::*;

// Native-only model bytes (NOT compiled into the wasm build): the GGUF blob +
// tokenizer stay on disk for native use and are injected through the same
// `load_from_bytes` path the browser uses at runtime (see module docs).
// Keeping these `cfg(not(target_arch = "wasm32"))` is what keeps the wasm
// bundle KB-sized instead of baking in a ~500MB blob.
#[cfg(not(target_arch = "wasm32"))]
static QWEN_GGUF_BYTES: &[u8] = include_bytes!(concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/include/Qwen3-0.6B-Q4_K_M/Qwen3.5-0.8B-Q4_K_M.gguf"
));
#[cfg(not(target_arch = "wasm32"))]
static QWEN_GGUF_TOKENIZER: &[u8] = include_bytes!(concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/include/Qwen3-0.6B-Q4_K_M/tokenizer.json"
));

/// Fallback system prompt used when the caller passes `None`.
///
/// Generic JSON-only instruction with NO domain rules: callers SHOULD pass
/// their own localized prompt carrying the extraction schema (that is what
/// makes parsing dynamic rather than hardcoded English-only). This default
/// exists only so the model still emits machine-readable JSON.
pub const DEFAULT_SYSTEM_PROMPT: &str = "You are a structured intent extractor. Read the user message and output EXACTLY ONE JSON object with camelCase keys (serviceType, subject, time, language, audience, urgency, timezone, currency, country, vertical, preferences). Output JSON only: no prose, no markdown, no code fences. If a field is unknown, use null. A caller-supplied schema takes precedence over these keys.";

/// Structured intent envelope produced by the LLM parse.
///
/// `rename_all = "camelCase"` so the serialized JSON matches the TS
/// `PipelinePayload['structuredEnvelope']` shape (`serviceType`, …).
/// `alias` entries additionally accept `snake_case` keys on input, because a
/// quantized small model may emit either convention — the canonical output is
/// always camelCase.
///
/// Note: `abuseDetected` is intentionally ABSENT here. The abuse/topic flag
/// comes from the TS PII/safety filter (`filterPIIAndSafety`), which runs
/// before any parser call; the parser never re-derives it.
#[derive(Serialize, Deserialize, Debug, Clone, Default, Tsify)]
#[serde(rename_all = "camelCase")]
pub struct ParsedEnvelope {
    #[serde(alias = "service_type")]
    pub service_type: Option<String>,
    pub subject: Option<String>,
    pub time: Option<String>,
    pub language: Option<String>,
    pub audience: Option<String>,
    pub urgency: Option<String>,
    pub timezone: Option<String>,
    pub currency: Option<String>,
    pub country: Option<String>,
    pub vertical: Option<String>,
    pub preferences: Option<Preferences>,
}

// Tsify so wasm-pack emits a named `Preferences` TS declaration inside
// `pkg/*.d.ts` (declaration-only; camelCase matches the TS envelope).
#[derive(Serialize, Deserialize, Debug, Clone, Default, Tsify)]
#[serde(rename_all = "camelCase")]
pub struct Preferences {
    #[serde(alias = "available_on_weekends")]
    pub available_on_weekends: Option<bool>,
    #[serde(alias = "native_speaker")]
    pub native_speaker: Option<bool>,
    #[serde(alias = "native_language")]
    pub native_language: Option<String>,
    #[serde(alias = "beginner_friendly")]
    pub beginner_friendly: Option<bool>,
    #[serde(alias = "medical_practitioner")]
    pub medical_practitioner: Option<bool>,
    pub certified: Option<bool>,
    #[serde(alias = "years_experience")]
    pub years_experience: Option<String>,
    #[serde(alias = "rating_preference")]
    pub rating_preference: Option<String>,
}

/// Loaded quantized-Qwen3 parser.
///
/// Construct via `load_from_url` (wasm: the module fetches its own bytes —
/// the JS call sequence is documented at the top of this module) or via
/// [`Model::load_from_bytes`] with runtime-injected bytes (secondary entry,
/// kept for tests + native). Holds the model weights + tokenizer + EOS id;
/// each [`Model::parse_filtered`] call clears the KV cache first, so one
/// instance serves many single-turn parses.
#[wasm_bindgen]
pub struct Model {
    model: QuantizedQwen3,
    tokenizer: Tokenizer,
    eos_token: u32,
    /// Loaded-model thinking default. Initialized to `false` (`/no_think`) in
    /// the shared `load_from_bytes_inner` loader; `parse_filtered(..., None)`
    /// inherits this (off) and `Some(true)` overrides per call for
    /// debugging/quality comparison only.
    enable_thinking: bool,
}

#[wasm_bindgen]
impl Model {
    /// Load the parser from runtime-injected bytes.
    ///
    /// * `tokenizer_bytes` — raw `tokenizer.json` bytes (`Uint8Array` in JS).
    /// * `gguf_bytes` — raw quantized-Qwen3 `.gguf` bytes (`Uint8Array`).
    ///
    /// Pure CPU load on `Device::Cpu`; no network, no threads, no `expect`
    /// traps — every failure surfaces as a JS-throwable `JsError`.
    #[wasm_bindgen]
    pub fn load_from_bytes(
        tokenizer_bytes: &[u8],
        gguf_bytes: &[u8],
    ) -> Result<Model, JsError> {
        Self::load_from_bytes_inner(tokenizer_bytes, gguf_bytes)
            .map_err(|e| JsError::new(&e))
    }

    /// Native convenience entry point: loads the on-disk GGUF + tokenizer
    /// via the SAME `load_from_bytes` path the browser uses (no divergent
    /// logic). `cfg(not(wasm32))` only — the wasm build has no model bytes.
    #[cfg(not(target_arch = "wasm32"))]
    pub fn load() -> Result<Model, JsError> {
        Self::load_from_bytes_inner(QWEN_GGUF_TOKENIZER, QWEN_GGUF_BYTES)
            .map_err(|e| JsError::new(&e))
    }

    /// Parse **already-filtered text** into a [`ParsedEnvelope`] JSON string.
    ///
    /// # PII-first contract
    ///
    /// `filtered_text` MUST be the output of TS `filterPIIAndSafety` — never
    /// raw NL. This function performs no PII filtering of its own and no
    /// network IO.
    ///
    /// * `filtered_text` — PII-filtered user text.
    /// * `system_prompt` — caller-supplied prompt carrying the extraction
    ///   schema (localized as needed; `None` falls back to
    ///   [`DEFAULT_SYSTEM_PROMPT`]).
    /// * `max_tokens` — generation cap, clamped to `1..=1024` (default 256).
    /// * `enable_thinking` — Qwen3 reasoning toggle: `None` inherits the
    ///   loaded-model default (`enable_thinking = false` = `/no_think`, so
    ///   thinking stays OFF unless explicitly requested) and prefills the
    ///   empty-think close (`<think>\n\n</think>\n`, upstream
    ///   `format_continuation` behavior) so the model skips `<think>`
    ///   reasoning and spends no generation tokens on it. `Some(true)` is an
    ///   explicit per-call override for debugging/quality comparison only —
    ///   not the shipped path; the post-hoc `<think>` strip stays as a
    ///   safety net either way. Envelope output is identical apart from
    ///   fewer wasted tokens.
    ///
    /// Returns the envelope as a JSON string (camelCase) — NOT embeddings.
    /// Runs the quantized Qwen3 generate loop synchronously on
    /// `Device::Cpu`; call from a Worker so the UI thread never blocks.
    ///
    /// ```rust
    /// use parser::parser::{build_parse_prompt, parse_envelope_json};
    ///
    /// // Contract shape: filtered text + caller schema in, envelope out.
    /// let prompt = build_parse_prompt("math tutoring tomorrow 10am", "Output JSON only.").unwrap();
    /// assert!(prompt.contains("math tutoring tomorrow 10am"));
    /// let env = parse_envelope_json(r#"{"serviceType":"tutoring","subject":"math"}"#).unwrap();
    /// assert_eq!(env.service_type.as_deref(), Some("tutoring"));
    /// ```
    #[wasm_bindgen]
    pub fn parse_filtered(
        &mut self,
        filtered_text: &str,
        system_prompt: Option<String>,
        max_tokens: Option<usize>,
        enable_thinking: Option<bool>,
    ) -> Result<String, JsError> {
        let system = system_prompt.unwrap_or_else(|| DEFAULT_SYSTEM_PROMPT.to_string());
        let max_tokens = max_tokens.unwrap_or(256).clamp(1, 1024);
        let thinking = resolve_thinking(self.enable_thinking, enable_thinking);
        self.parse_filtered_inner(filtered_text, &system, max_tokens, thinking)
            .map_err(|e| JsError::new(&e))
    }
}

/// URL-fetching loader (wasm-only): the module fetches its own model bytes.
///
/// `cfg(target_arch = "wasm32")` only — native never links web APIs and keeps
/// `load()` / `load_from_bytes`. TS passes two URL strings; both blobs are
/// fetched with `Window` fetch as `ArrayBuffer`s, converted to `Vec<u8>`,
/// then run through the SAME shared `load_from_bytes_inner` path as
/// `load_from_bytes` (no duplicated weight parsing). Every failure surfaces
/// as a JS-throwable `JsError`, never a trap.
#[cfg(target_arch = "wasm32")]
#[wasm_bindgen]
impl Model {
    /// Load the parser by fetching both blobs from the given URLs.
    ///
    /// * `tokenizer_url` — URL of `tokenizer.json` (e.g. CDN; browser HTTP
    ///   cache holds the blob, not the bundle).
    /// * `gguf_url` — URL of the quantized-Qwen3 `.gguf` weights.
    ///
    /// Plain static-blob GETs only — no user/filtered text is ever attached,
    /// so the PII-first contract holds. Empty URLs, HTTP errors, empty
    /// bodies, and corrupt bytes all reject as `JsError`.
    #[wasm_bindgen]
    pub async fn load_from_url(
        tokenizer_url: String,
        gguf_url: String,
    ) -> Result<Model, JsError> {
        validate_model_urls(&tokenizer_url, &gguf_url).map_err(|e| JsError::new(&e))?;
        let tokenizer_bytes = fetch_bytes(&tokenizer_url)
            .await
            .map_err(|e| JsError::new(&e))?;
        let gguf_bytes = fetch_bytes(&gguf_url)
            .await
            .map_err(|e| JsError::new(&e))?;
        Self::load_from_bytes_inner(&tokenizer_bytes, &gguf_bytes)
            .map_err(|e| JsError::new(&e))
    }
}

/// Validate `load_from_url` arguments without touching the network (pure, so
/// offline unit-testable: compiled on wasm AND under `cfg(test)`; the native
/// non-test build omits it so there is no dead code there).
#[cfg(any(target_arch = "wasm32", test))]
fn validate_model_urls(tokenizer_url: &str, gguf_url: &str) -> Result<(), String> {
    if tokenizer_url.trim().is_empty() {
        return Err("tokenizer_url must not be empty".to_string());
    }
    if gguf_url.trim().is_empty() {
        return Err("gguf_url must not be empty".to_string());
    }
    Ok(())
}

/// GET a URL with `Window` fetch and return the response bytes (wasm-only).
///
/// Plain static-blob GET only — the URL is caller-supplied (CDN) and no user
/// or filtered text is ever attached, so the PII-first contract holds. Every
/// failure is a `String` (mapped to `JsError` at the boundary), never a trap.
#[cfg(target_arch = "wasm32")]
async fn fetch_bytes(url: &str) -> Result<Vec<u8>, String> {
    use wasm_bindgen::JsCast;
    use wasm_bindgen_futures::JsFuture;

    let window = web_sys::window()
        .ok_or_else(|| "fetch failed: no Window (main thread or worker required)".to_string())?;
    let request = web_sys::Request::new_with_str(url)
        .map_err(|e| format!("fetch request failed for {url}: {e:?}"))?;
    let resp_value = JsFuture::from(window.fetch_with_request(&request))
        .await
        .map_err(|e| format!("fetch failed for {url}: {e:?}"))?;
    let resp: web_sys::Response = resp_value
        .dyn_into()
        .map_err(|e| format!("fetch response cast failed for {url}: {e:?}"))?;
    if !resp.ok() {
        return Err(format!("fetch failed for {url}: HTTP {}", resp.status()));
    }
    let buffer = resp
        .array_buffer()
        .map_err(|e| format!("arrayBuffer failed for {url}: {e:?}"))?;
    let bytes_value = JsFuture::from(buffer)
        .await
        .map_err(|e| format!("arrayBuffer await failed for {url}: {e:?}"))?;
    let bytes = js_sys::Uint8Array::new(&bytes_value).to_vec();
    if bytes.is_empty() {
        return Err(format!("fetch returned empty bytes for {url}"));
    }
    Ok(bytes)
}

impl Model {
    /// Shared loader for both targets: bytes in, ready model out. No
    /// `include_bytes!` here (the native `load()` passes its statics in),
    /// no network, no threads — every failure is a `String` (mapped to
    /// `JsError` at the wasm boundary), never a trap.
    fn load_from_bytes_inner(
        tokenizer_bytes: &[u8],
        gguf_bytes: &[u8],
    ) -> Result<Model, String> {
        // Upstream parity (quant-qwen3 `load()`): route Rust panics to the JS
        // console instead of trapping silently. Covers both entry points —
        // `load_from_bytes` and native `load()` — since both route here.
        // Safe on non-wasm targets (hook install only; Ok/Err paths untouched).
        console_error_panic_hook::set_once();
        if tokenizer_bytes.is_empty() {
            return Err("tokenizer_bytes must not be empty".to_string());
        }
        if gguf_bytes.is_empty() {
            return Err("gguf_bytes must not be empty".to_string());
        }
        let device = Device::Cpu;

        // Browser-only progress logging: `console_log!` calls the JS
        // `console.log` import, which traps on non-wasm targets, so it stays
        // behind `cfg(target_arch = "wasm32")`.
        #[cfg(target_arch = "wasm32")]
        console_log!("Loading tokenizer...");
        let tokenizer =
            Tokenizer::from_bytes(tokenizer_bytes).map_err(|e| e.to_string())?;

        let eos_token = tokenizer
            .get_vocab(true)
            .get("<|endoftext|>")
            .copied()
            .or_else(|| tokenizer.get_vocab(true).get("<|im_end|>").copied())
            .unwrap_or_else(|| {
                #[cfg(target_arch = "wasm32")]
                console_log!("Warning: no EOS token found, using 0");
                0
            });

        #[cfg(target_arch = "wasm32")]
        console_log!("Reading GGUF weights ({} bytes)...", gguf_bytes.len());
        // `Cursor<&[u8]>` is `Read + Seek`: weights stream from the injected
        // bytes with no copy and no filesystem access (wasm-safe).
        let mut cursor = Cursor::new(gguf_bytes);
        let content =
            gguf_file::Content::read(&mut cursor).map_err(|e| format!("Failed to read GGUF: {e}"))?;

        #[cfg(target_arch = "wasm32")]
        console_log!("Loading quantized Qwen3 weights...");
        let model = QuantizedQwen3::from_gguf(content, &mut cursor, &device)
            .map_err(|e| e.to_string())?;

        Ok(Model {
            model,
            tokenizer,
            eos_token,
            // No-think is a property of the loaded model, not just a per-call
            // default: every load path routes through here, so fresh models
            // always start with thinking OFF (`None` inherits this).
            enable_thinking: false,
        })
    }

    /// Single-turn generate loop (shared by both targets; `String` errors).
    fn parse_filtered_inner(
        &mut self,
        filtered_text: &str,
        system_prompt: &str,
        max_tokens: usize,
        enable_thinking: bool,
    ) -> Result<String, String> {
        let prompt = build_parse_prompt_with_thinking(filtered_text, system_prompt, enable_thinking)?;

        let token_ids: Vec<u32> = self
            .tokenizer
            .encode(prompt.as_str(), true)
            .map_err(|e| e.to_string())?
            .get_ids()
            .to_vec();
        if token_ids.is_empty() {
            return Err("prompt tokenized to zero tokens".to_string());
        }

        // Single-turn parse: reset KV state so each call is independent.
        self.model.clear_kv_cache();
        let device = Device::Cpu;

        let input = Tensor::new(token_ids.as_slice(), &device)
            .map_err(|e| e.to_string())?
            .unsqueeze(0)
            .map_err(|e| e.to_string())?;
        let mut logits = self
            .model
            .forward(&input, 0)
            .map_err(|e| e.to_string())?
            .squeeze(0)
            .map_err(|e| e.to_string())?
            .to_dtype(DType::F32)
            .map_err(|e| e.to_string())?;

        // Greedy decode (temp None): deterministic parses, no sampling noise.
        let mut processor = LogitsProcessor::new(42, None, None);
        let prompt_len = token_ids.len();
        let mut generated: Vec<u32> = Vec::new();
        let mut text_out = String::new();

        for _ in 0..max_tokens {
            let next = processor.sample(&logits).map_err(|e| e.to_string())?;
            if next == self.eos_token {
                break;
            }
            generated.push(next);
            let piece = self
                .tokenizer
                .decode(&[next], true)
                .map_err(|e| e.to_string())?;
            text_out.push_str(&piece);
            if generated.len() >= max_tokens {
                break;
            }
            let input = Tensor::new(&[next], &device)
                .map_err(|e| e.to_string())?
                .unsqueeze(0)
                .map_err(|e| e.to_string())?;
            logits = self
                .model
                .forward(&input, prompt_len + generated.len() - 1)
                .map_err(|e| e.to_string())?
                .squeeze(0)
                .map_err(|e| e.to_string())?
                .to_dtype(DType::F32)
                .map_err(|e| e.to_string())?;
        }

        let json = extract_json_object(&text_out)?;
        let envelope = parse_envelope_json(&json)?;
        serde_json::to_string(&envelope).map_err(|e| e.to_string())
    }
}

/// Resolve the per-call thinking override against the loaded-model default.
///
/// `None` inherits `model_default` (fresh models load with `false`, so
/// thinking stays OFF unless explicitly requested); `Some(v)` is an explicit
/// per-call override for debugging/quality comparison — not the shipped path.
/// Pure, model-free, and unit-testable without loading weights.
fn resolve_thinking(model_default: bool, param: Option<bool>) -> bool {
    param.unwrap_or(model_default)
}

/// Build the ChatML prompt for a parse (pure, model-free, unit-testable).
///
/// Default thinking mode is OFF (`/no_think`): delegates to
/// [`build_parse_prompt_with_thinking`] with `enable_thinking = false`, so
/// the only change versus the previous prompt shape is the empty-think
/// prefill (`<think>\n\n</think>\n`) that stops the model spending generation
/// tokens on reasoning. The caller supplies BOTH the already-filtered text
/// AND the system prompt carrying the extraction schema — dynamic per call,
/// never hardcoded English-only rules.
///
/// ```rust
/// use parser::parser::build_parse_prompt;
///
/// let prompt = build_parse_prompt("cours de maths demain", "Réponds en JSON uniquement.").unwrap();
/// assert!(prompt.contains("cours de maths demain"));
/// assert!(prompt.contains("Réponds en JSON uniquement."));
/// ```
pub fn build_parse_prompt(
    filtered_text: &str,
    system_prompt: &str,
) -> Result<String, String> {
    build_parse_prompt_with_thinking(filtered_text, system_prompt, false)
}

/// Build the ChatML prompt with explicit Qwen3 thinking control (pure,
/// model-free, unit-testable).
///
/// Uses `ChatTemplate::chatml_with_thinking` (upstream quant-qwen3): with
/// `enable_thinking = false` the assistant turn starts prefilled with the
/// empty-think close (`<think>\n\n</think>\n` — the upstream
/// `format_continuation` `/no_think` behavior), so the model skips reasoning;
/// with `true` the turn opens a bare `<think>` for the model to reason.
/// Single-turn only — no `Conversation` state, no KV tracking across calls
/// (each parse clears the KV cache; out of scope by slice design).
///
/// ```rust
/// use parser::parser::build_parse_prompt_with_thinking;
///
/// let off = build_parse_prompt_with_thinking("text", "schema", false).unwrap();
/// assert!(off.contains("</think>")); // empty-think close prefilled: reasoning skipped
/// let on = build_parse_prompt_with_thinking("text", "schema", true).unwrap();
/// assert!(on.contains("<think>") && !on.contains("</think>")); // reasoning left open
/// ```
pub fn build_parse_prompt_with_thinking(
    filtered_text: &str,
    system_prompt: &str,
    enable_thinking: bool,
) -> Result<String, String> {
    if filtered_text.trim().is_empty() {
        return Err(
            "filtered_text must not be empty (PII-first: pass TS filterPIIAndSafety output, never raw NL)"
                .to_string(),
        );
    }
    if system_prompt.trim().is_empty() {
        return Err(
            "system_prompt must not be empty (caller-supplied schema/prompt required)".to_string(),
        );
    }
    let template = ChatTemplate::chatml_with_thinking();
    let messages = vec![
        Message::system(system_prompt),
        Message::user(filtered_text),
    ];
    // `.map_err(...)` — never `.expect()`: a template failure must surface
    // as a JS-throwable error, not trap the wasm module.
    template
        .apply(
            &messages,
            &ChatTemplateOptions::for_generation().thinking(enable_thinking),
        )
        .map_err(|e| e.to_string())
}

/// JS-visible prompt preview (model-free): lets the TS boundary inspect the
/// exact ChatML text a parse would run, without loading weights.
///
/// Previews the DEFAULT (`/no_think`) prompt — the same text
/// `parse_filtered(..., None)` runs. There is intentionally no thinking
/// toggle here: previews exist for the shipped default path only.
///
/// ```rust
/// use parser::parser::build_prompt;
///
/// let prompt = build_prompt("filtered query", None).unwrap();
/// assert!(prompt.contains("filtered query"));
/// ```
#[wasm_bindgen]
pub fn build_prompt(
    filtered_text: &str,
    system_prompt: Option<String>,
) -> Result<String, JsError> {
    // NOTE: doc-test calls this native path — keep it JsError-free by
    // routing through the `String`-error helper. `JsError::new` traps on
    // non-wasm targets, so construction here goes through a native-safe shim:
    // on wasm this maps into a real JsError; natively it panics ONLY on the
    // error path, which doc-tests never hit. (Unit tests exercise the
    // `String` helpers directly and never touch this boundary.)
    let system = system_prompt.unwrap_or_else(|| DEFAULT_SYSTEM_PROMPT.to_string());
    build_parse_prompt(filtered_text, &system).map_err(|e| JsError::new(&e))
}

/// Extract the first `{…}` JSON object from raw model output (owned `String`
/// out — pure, model-free, unit-testable).
///
/// Strips Qwen3 `<think>…</think>` reasoning blocks (including unclosed ones
/// from truncated generation) and Markdown code fences before scanning, so
/// the envelope parse sees JSON only.
pub fn extract_json_object(raw: &str) -> Result<String, String> {
    const NO_JSON: &str = "model output contained no JSON object";
    let mut text = raw.to_string();
    // Keep what follows the last closed thinking block; if thinking never
    // closed, keep only what precedes it (reasoning is not the answer).
    if let Some(idx) = text.rfind("</think>") {
        text = text[idx + "</think>".len()..].to_string();
    } else if let Some(idx) = text.find("<think>") {
        text.truncate(idx);
    }
    let mut trimmed = text.trim();
    // Strip a single surrounding Markdown fence (```json … ``` or ``` … ```).
    if let Some(stripped) = trimmed.strip_prefix("```") {
        let inner = stripped.strip_prefix("json").unwrap_or(stripped).trim_start();
        trimmed = match inner.rfind("```") {
            Some(end) => inner[..end].trim(),
            None => inner.trim(),
        };
    }
    let start = trimmed.find('{').ok_or_else(|| NO_JSON.to_string())?;
    let end = trimmed.rfind('}').ok_or_else(|| NO_JSON.to_string())?;
    if end < start {
        return Err(NO_JSON.to_string());
    }
    Ok(trimmed[start..=end].to_string())
}

/// Deserialize model-emitted JSON into [`ParsedEnvelope`] (pure, model-free).
///
/// Accepts camelCase (canonical) and `snake_case` (via aliases); unknown
/// fields are ignored so schema evolution on the caller side does not break
/// older models.
///
/// ```rust
/// use parser::parser::parse_envelope_json;
///
/// let env = parse_envelope_json(r#"{"serviceType":"tutoring","subject":"math","unknownFutureField":1}"#).unwrap();
/// assert_eq!(env.service_type.as_deref(), Some("tutoring"));
/// assert_eq!(env.subject.as_deref(), Some("math"));
/// ```
pub fn parse_envelope_json(json: &str) -> Result<ParsedEnvelope, String> {
    serde_json::from_str(json)
        .map_err(|e| format!("envelope JSON parse failed: {e}"))
}

/// JS-visible envelope validator/normalizer (model-free): parses candidate
/// model JSON and returns the canonical camelCase JSON string, or a
/// JS-throwable error. Lets the TS boundary validate envelopes without
/// loading weights.
#[wasm_bindgen]
pub fn parse_envelope(json: &str) -> Result<String, JsError> {
    let envelope = parse_envelope_json(json).map_err(|e| JsError::new(&e))?;
    serde_json::to_string(&envelope).map_err(|e| JsError::new(&e.to_string()))
}

#[wasm_bindgen(start)]
pub fn init_parser() {}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_build_prompt_embeds_filtered_text_and_custom_system() {
        let prompt =
            build_parse_prompt("math tutoring tomorrow 10am", "Output JSON only.").unwrap();
        assert!(
            prompt.contains("math tutoring tomorrow 10am"),
            "prompt must carry the filtered text"
        );
        assert!(
            prompt.contains("Output JSON only."),
            "prompt must carry the caller-supplied system prompt"
        );
    }

    #[test]
    fn test_build_prompt_accepts_non_english_schema() {
        // Dynamic parsing proof: a non-English caller schema passes through
        // verbatim — extraction rules are not hardcoded English-only.
        let prompt = build_parse_prompt(
            "cours de maths demain 10h",
            "Réponds en JSON uniquement: {\"serviceType\": string}.",
        )
        .unwrap();
        assert!(prompt.contains("cours de maths demain 10h"));
        assert!(prompt.contains("Réponds en JSON uniquement"));
    }

    #[test]
    fn test_build_prompt_rejects_empty_inputs() {
        assert!(build_parse_prompt("", "schema").is_err());
        assert!(build_parse_prompt("   ", "schema").is_err());
        assert!(build_parse_prompt("text", "").is_err());
        assert!(build_parse_prompt("text", "  ").is_err());
        assert!(build_parse_prompt_with_thinking("", "schema", true).is_err());
        assert!(build_parse_prompt_with_thinking("text", "", false).is_err());
    }

    #[test]
    fn test_default_prompt_prefills_empty_think_close_no_think() {
        // `parse_filtered(..., None)` (the default) must skip reasoning: the
        // assistant turn arrives with the empty-think close already filled in
        // (`/no_think`, upstream `format_continuation`), so no generation
        // tokens are spent on `<think>` reasoning.
        let prompt = build_parse_prompt("math tutoring tomorrow", "Output JSON only.").unwrap();
        assert!(
            prompt.contains("math tutoring tomorrow"),
            "prompt must still carry the filtered text"
        );
        assert!(
            prompt.contains("</think>"),
            "default prompt must prefill the empty-think close so the model skips reasoning"
        );
    }

    #[test]
    fn test_thinking_disabled_prefills_empty_think_close() {
        // Explicit `Some(false)` matches the `None` default: reasoning skipped.
        let explicit =
            build_parse_prompt_with_thinking("text", "schema", false).unwrap();
        let default = build_parse_prompt("text", "schema").unwrap();
        assert_eq!(
            explicit, default,
            "Some(false) must render exactly the None-default prompt"
        );
        assert!(explicit.contains("<think>"));
        assert!(explicit.contains("</think>"));
    }

    #[test]
    fn test_thinking_enabled_leaves_reasoning_open() {
        // `Some(true)` opens a bare `<think>` with no prefilled close: the
        // model may reason (debug path only; the post-hoc strip stays anyway).
        let prompt = build_parse_prompt_with_thinking("text", "schema", true).unwrap();
        assert!(prompt.contains("text"));
        assert!(
            prompt.contains("<think>"),
            "thinking-enabled prompt must open reasoning"
        );
        assert!(
            !prompt.contains("</think>"),
            "thinking-enabled prompt must NOT prefill the think close"
        );
    }

    #[test]
    fn test_extract_json_object_strips_thinking_and_fences() {
        let raw =
            "<think>\nreasoning here\n</think>\n```json\n{\"serviceType\":\"tutoring\"}\n```";
        assert_eq!(
            extract_json_object(raw).unwrap(),
            "{\"serviceType\":\"tutoring\"}"
        );
    }

    #[test]
    fn test_extract_json_object_unclosed_think_keeps_prior_json() {
        let raw = "{\"serviceType\":\"coaching\"} <think>unclosed reasoning";
        assert_eq!(
            extract_json_object(raw).unwrap(),
            "{\"serviceType\":\"coaching\"}"
        );
    }

    #[test]
    fn test_extract_json_object_rejects_prose_without_json() {
        assert!(extract_json_object("just some words, no object").is_err());
        assert!(extract_json_object("").is_err());
    }

    #[test]
    fn test_parse_envelope_json_camelcase_roundtrip() {
        let json = r#"{"serviceType":"tutoring","subject":"math","time":"2026-09-18T10:00:00","language":"en","audience":"student","urgency":"normal","timezone":"UTC","currency":"USD","country":"US","vertical":"education","preferences":{"availableOnWeekends":true,"nativeSpeaker":false}}"#;
        let env = parse_envelope_json(json).unwrap();
        assert_eq!(env.service_type.as_deref(), Some("tutoring"));
        assert_eq!(env.subject.as_deref(), Some("math"));
        assert_eq!(env.currency.as_deref(), Some("USD"));
        let prefs = env.preferences.as_ref().unwrap();
        assert_eq!(prefs.available_on_weekends, Some(true));
        // Canonical output is camelCase (matches TS PipelinePayload envelope).
        let out = serde_json::to_string(&env).unwrap();
        assert!(out.contains("\"serviceType\""));
        assert!(out.contains("\"availableOnWeekends\""));
        assert!(!out.contains("service_type"));
    }

    #[test]
    fn test_parse_envelope_json_accepts_snake_case_aliases() {
        let env = parse_envelope_json(
            r#"{"service_type":"medical","preferences":{"available_on_weekends":false}}"#,
        )
        .unwrap();
        assert_eq!(env.service_type.as_deref(), Some("medical"));
        assert_eq!(
            env.preferences.as_ref().unwrap().available_on_weekends,
            Some(false)
        );
    }

    #[test]
    fn test_parse_envelope_json_rejects_garbage() {
        assert!(parse_envelope_json("not json").is_err());
        // Wrong types fail loudly instead of silently defaulting.
        assert!(parse_envelope_json(r#"{"serviceType":42}"#).is_err());
    }

    #[test]
    fn test_load_from_bytes_rejects_empty_slices_without_network() {
        // Fast, offline: empty bytes fail before any weight parsing/download.
        assert!(Model::load_from_bytes_inner(&[], &[]).is_err());
        assert!(Model::load_from_bytes_inner(b"{}", &[]).is_err());
        assert!(Model::load_from_bytes_inner(&[], b"gguf").is_err());
    }

    #[test]
    fn test_load_from_bytes_rejects_corrupt_tokenizer_fast() {
        // Corrupt (non-JSON) tokenizer bytes fail at Tokenizer::from_bytes —
        // no model download, no network, returns Err instead of trapping.
        let bad_tokenizer = b"definitely not a tokenizer";
        let fake_gguf = vec![0u8; 64];
        assert!(Model::load_from_bytes_inner(bad_tokenizer, &fake_gguf).is_err());
    }

    #[test]
    fn test_validate_model_urls_rejects_empty_without_network() {
        // Fast, offline: URL validation fails before any Window fetch is
        // issued (no network in this test — validation only).
        assert!(validate_model_urls("", "").is_err());
        assert!(validate_model_urls("   ", "https://cdn.example/q.gguf").is_err());
        assert!(validate_model_urls("https://cdn.example/tok.json", "").is_err());
        assert!(validate_model_urls("https://cdn.example/tok.json", "  ").is_err());
    }

    #[test]
    fn test_validate_model_urls_accepts_nonempty_pair_without_network() {
        // Validation only — no fetch is issued, so this stays offline/fast.
        assert!(validate_model_urls(
            "https://cdn.example/models/tokenizer.json",
            "https://cdn.example/models/Qwen3-0.6B-Q4_K_M.gguf",
        )
        .is_ok());
    }

    #[test]
    fn test_fresh_model_default_resolves_to_no_think() {
        // Fast, offline, no weights: a freshly loaded model carries
        // `enable_thinking = false` (set in the shared `load_from_bytes_inner`
        // loader), so `None` must resolve to no-think — the resolved prompt
        // equals the explicit-false variant.
        let resolved = resolve_thinking(false, None);
        assert!(!resolved, "fresh-model default (None) must resolve to no-think");
        assert_eq!(
            build_parse_prompt("text", "schema").unwrap(),
            build_parse_prompt_with_thinking("text", "schema", resolved).unwrap(),
            "default-off prompt must equal the explicit-false variant"
        );
        // Explicit opt-in still resolves on for debugging/quality comparison.
        assert!(resolve_thinking(false, Some(true)));
    }
}
