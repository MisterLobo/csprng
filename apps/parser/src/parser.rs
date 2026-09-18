//! Deterministic-default / vector-out parser (TKT-106a, 2026-09-18).
//!
//! User-directed contract: the parser does parsing, PII-filtering, AND
//! safety checks **internally**. It accepts **RAW text** and returns
//! **VECTOR EMBEDDINGS** (`Float32Array` / `Vec<f32>`) — never envelope JSON
//! strings.
//!
//! # Default: deterministic (no feature flags)
//!
//! `cargo build -p parser` (and the wasm32 target) compiles the offline
//! pipeline ONLY — no model download, no LLM, no network, tiny bundle:
//!
//! 1. **PII filter** ([`filter_pii`] — private): raw text is scrubbed FIRST
//!    (emails, phones, URLs, card-like digit runs; core-only string ops, no
//!    new deps). Placeholders contain no digits/`@`/URL prefixes, so replaced
//!    spans cannot re-match — they never reach later stages as matchable PII.
//! 2. **Safety screen** ([`check_safety`] — private): the FILTERED text is
//!    screened against a compact const abuse/inappropriate-term list
//!    ([`BLOCKED_TERMS`]). Detection fails **CLOSED**: the parse errors as a
//!    `JsError` and no vector is produced. Fail-closed is deliberate —
//!    silently embedding abusive content would launder it into the search
//!    index; an explicit error keeps the refusal visible to the caller. The
//!    list is a minimal seed set by design (profanity seeds + direct-threat
//!    patterns + sexual-content-with-minors category patterns; NO slur
//!    enumeration — slur lists rot fast and invite circumvention jogging).
//! 3. **Deterministic envelope** ([`crate::deterministic`]): the FILTERED
//!    text — never raw — runs through flat rule/regex tables (time, timezone
//!    incl. `CET`, date-time like `Friday 18:00`, `USD`-default currency,
//!    price amount defaulting to `5.0` USD when absent per
//!    [`crate::deterministic::DEFAULT_PRICE_AMOUNT`], country, language,
//!    audience, urgency) plus the lexical service/subject fallback. No
//!    embeddings, no similarity, no weights.
//! 4. **Vectorize** ([`embed_envelope_json`] — private): the canonical
//!    envelope JSON is feature-hashed over character n-grams into a
//!    deterministic **384-dim** L2-normalized `f32` vector (384 = the MiniLM
//!    dim contract TS expects).
//!
//! `Model::parse(text, max_tokens?)` keeps its `Float32Array(384)` ABI in
//! every build. `max_tokens` is IGNORED by the deterministic path (no
//! generation happens) and kept solely for ABI stability with the `llm`
//! build, so `apps/web/src/lib/auth/search-pipeline/wasm-parser.ts` needs
//! zero changes. `load_from_bytes` / `load_from_url` stay present in every
//! build as instant lightweight initializers when `llm` is off (they validate
//! their args and return an empty model — zero network, zero weight parsing),
//! plus a `Model::new()` constructor that skips loading entirely.
//!
//! # Opt-in: `llm` cargo feature (default OFF)
//!
//! `cargo build -p parser --features llm` additionally compiles the
//! quantized-Qwen3 candle path: `load_from_bytes` parses real weights,
//! wasm `load_from_url` fetches them, and step 3 above becomes the **LLM
//! envelope parse** (FILTERED text rendered with the internal
//! [`SYSTEM_PROMPT`] — no-think default — through the generate loop).
//! `parse_stage_raw` (LLM-only verification) and the ChatML prompt builders
//! exist ONLY under `llm`. Candle/tokenizer/fetch deps are `optional = true`
//! in `Cargo.toml`, so the default graph excludes them entirely.
//!
//! # Provenance stamps (TS-owned, recorded here — NOT changed here)
//!
//! * TS stamps LLM-path vectors `parser-wasm-qwen3-hash-384-v1`
//!   (`client-pipeline.ts` `WASM_PARSER_MODEL_VERSION`).
//! * Proposed deterministic-path stamp: `parser-wasm-deterministic-384-v1`.
//!   Reasoning: the vector bytes differ by construction path (rule-table
//!   envelope vs LLM envelope, both feature-hashed to 384 dims), so one
//!   stamp cannot honestly cover both; the `-deterministic-` infix names the
//!   producing path while keeping the `-384-v1` dim/version suffix stable.
//!   Flipping the TS constant is a separate follow-up slice (forbidden here).
//!
//! # Quality honesty (read before tuning thresholds)
//!
//! These hash-based vectors are **deterministic and shape-compatible** with
//! the 384-dim contract, but they are **NOT semantically equivalent to
//! MiniLM embeddings** — feature hashing captures surface n-gram overlap,
//! not learned semantics. Consequences, stated plainly:
//!
//! * The TS cosine threshold (`0.65`) was tuned for MiniLM and MUST be
//!   recalibrated for hash vectors before any accuracy claim.
//! * The TKT-106i benchmark MUST be re-run against this output; do NOT reuse
//!   MiniLM-era scores.
//! * This is a known **downgrade-vs-MiniLM / upgrade-vs-nothing** tradeoff
//!   while no wasm-native neural embedder exists in this crate. No semantic
//!   parity is claimed anywhere.
//!
//! # Removed string API (why)
//!
//! The prior wasm string entries (`parse_filtered` returning `String`,
//! `parse_envelope`, `build_prompt`) are GONE from the `#[wasm_bindgen]`
//! surface: the user contract says embeddings out, and every string exit was
//! a path for filtered text / envelope JSON to leak back to JS as free-form
//! text. The pure Rust helpers underneath (`extract_json_object`,
//! `parse_envelope_json`, plus the `llm`-gated `build_parse_prompt`) stay
//! with their tests — only the JS-visible string exits were deleted.
//!
//! # Model bytes (`llm` only — never `include_bytes!` on wasm)
//!
//! Under `llm`, the `.gguf` weights + `tokenizer.json` are NOT baked into the
//! wasm bundle. The wasm module fetches them itself from caller-supplied
//! URLs — TS passes two URL strings; the browser HTTP cache / a CDN still
//! holds the blobs:
//!
//! ```js
//! import init, { Model } from './pkg/parser.js';
//! await init(); // instantiate the wasm module (no model bytes inside)
//!
//! // Fetch happens INSIDE Rust (Window fetch + ArrayBuffer); the browser HTTP
//! // cache / a CDN holds the blobs, not the bundle. Rejects (JsError) on
//! // empty URLs, HTTP errors, or corrupt bytes; never traps the wasm module.
//! const model = await Model.load_from_url(
//!   'https://cdn.example/models/tokenizer.json',
//!   'https://cdn.example/models/Qwen3-0.6B-Q4_K_M.gguf',
//! );
//!
//! // RAW text in (PII-first now lives INSIDE the parser, not TS), vector out.
//! // Thinking is OFF (the loaded-model default, `/no_think`); abuse/PII-only
//! // failures surface as thrown JsErrors (fail closed, no partial output).
//! const vec = model.parse(rawText, 256); // Float32Array(384), L2-normalized
//! ```
//!
//! Without `llm` there is no fetch at all: `load_from_url` validates the URL
//! strings and returns an empty deterministic model immediately (offline).
//! Secondary entry (kept for tests + native + apps that already hold bytes):
//! `Model.load_from_bytes(tokBytes, modelBytes)` injects JS-fetched
//! `Uint8Array`s instead (`fetch(url).then(r => r.arrayBuffer()).then(b =>
//! new Uint8Array(b))`) — under `llm` it runs the shared
//! `load_from_bytes_inner` path (no duplicated weight parsing); without
//! `llm` it validates non-emptiness and returns an empty model.
//!
//! The thinking default stays OFF under `llm`: freshly loaded models carry
//! `enable_thinking = false` (`/no_think`) and `parse` inherits that model
//! default (empty-think prefill via `chatml_with_thinking`, per the upstream
//! `format_continuation`) so no generation tokens are spent on reasoning.
//! `<think>` stripping in `extract_json_object` stays as a safety net. Call
//! `parse` from a Web Worker under `llm`: the sync generate loop is
//! CPU-bound and blocks the calling thread while it runs.
//!
//! Panic diagnostics follow the upstream example under `llm`: the load path
//! calls `console_error_panic_hook::set_once()` so a Rust panic surfaces in
//! the JS console instead of trapping silently.
//!
//! # Error discipline
//!
//! Pure logic returns `Result<T, String>` (native-safe AND wasm-safe, hence
//! unit-testable with `cargo test`). `JsError` appears ONLY at the
//! `#[wasm_bindgen]` boundary, mapped from the `String` errors —
//! `JsError::new` traps on non-wasm targets, so it must never sit on a path
//! that native tests exercise. No `.expect()`/`.unwrap()` on runtime paths.
//! The parse path performs no network IO.

#[cfg(feature = "llm")]
use std::io::Cursor;

#[cfg(feature = "llm")]
use candle_core::{DType, Device, Tensor, quantized::gguf_file};
#[cfg(feature = "llm")]
use candle_transformers::{
    generation::LogitsProcessor, models::quantized_qwen3::ModelWeights as QuantizedQwen3,
};
#[cfg(feature = "llm")]
use candle_wasm_chat_template::{ChatTemplate, ChatTemplateOptions, Message};
use serde::{Deserialize, Serialize};
#[cfg(feature = "llm")]
use tokenizers::Tokenizer;
use tsify::Tsify;
use wasm_bindgen::prelude::*;

// Native-only model bytes (`llm` only — NOT compiled into the wasm build and
// NOT into the default native build): the GGUF blob + tokenizer stay on disk
// for native LLM use and are injected through the same `load_from_bytes` path
// the browser uses at runtime (see module docs). Gating them behind `llm`
// keeps the default native test binary free of the ~500MB blob.
#[cfg(all(not(target_arch = "wasm32"), feature = "llm"))]
static QWEN_GGUF_BYTES: &[u8] = include_bytes!(concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/include/Qwen3-0.6B-Q4_K_M/Qwen3-0.6B-Q4_K_M.gguf"
));
#[cfg(all(not(target_arch = "wasm32"), feature = "llm"))]
static QWEN_GGUF_TOKENIZER: &[u8] = include_bytes!(concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/include/Qwen3-0.6B-Q4_K_M/tokenizer.json"
));

/// INTERNAL system prompt (TKT-106a, 2026-09-17): the single extraction
/// instruction + reference JSON schema every parse runs. No longer a parser
/// input — `parse` / `build_parse_prompt*` take no
/// system-prompt argument and always use this const, so the wasm boundary
/// cannot drift from the crate's own `ParsedEnvelope`/`Preferences` shape.
///
/// TS cross-check (read-only, verified 2026-09-17 against
/// `apps/web/src/lib/auth/search-pipeline/client-pipeline.ts`):
/// `PipelinePayload['structuredEnvelope']` carries only the six intent fields
/// plus `abuseDetected` (`serviceType`, `subject`, `time`, `language`,
/// `audience`, `urgency`, `abuseDetected`). This crate's `ParsedEnvelope` is
/// deliberately a SUPERSET: it adds `timezone`, `currency`, `country`,
/// `vertical`, and `preferences{...}` for the fuller server contract, and
/// OMITS `abuseDetected` (TS `filterPIIAndSafety` owns it; TS
/// `mergeWasmEnvelope` takes only the six intent fields and always overwrites
/// `abuseDetected`). CamelCase names agree; the extra Rust fields are ignored
/// by the current TS merge and reserved for the follow-up wiring slice.
pub const SYSTEM_PROMPT: &str = r#"
You are a structured intent extractor. Read the user message (already PII-filtered; it may be in any language — extract intent regardless of input language, keys stay exactly as listed) and output EXACTLY ONE JSON object matching this reference schema with camelCase keys exactly as shown.
Types: serviceType string|null, subject string|null, time string|null, language string|null, audience string|null, urgency string|null, timezone string|null (IANA, e.g. UTC), currency string|null (ISO 4217, e.g. USD), country string|null (ISO 3166-1 alpha-2, e.g. US), vertical string|null, dateTime string|null (ISO-ish clock plus day anchor, e.g. Friday 18:00), price string|null (cheapest|budget|premium), priceAmount number|null, preferences object|null with availableOnWeekends boolean|null, nativeSpeaker boolean|null, nativeLanguage string|null, beginnerFriendly boolean|null, medicalPractitioner boolean|null, certified boolean|null, yearsExperience string|null, ratingPreference string|null.
Schema:
{
  "serviceType": string|null,
  "subject": string|null,
  "time": string|null,
  "language": string|null,
  "audience": string|null,
  "urgency": string|null,
  "timezone": string|null,
  "currency": string|null,
  "country": string|null,
  "vertical": string|null,
  "dateTime": string|null,
  "price": string|null,
  "priceAmount": number|null,
  "preferences": {
    "availableOnWeekends": boolean|null,
    "nativeSpeaker": boolean|null,
    "nativeLanguage": string|null,
    "beginnerFriendly": boolean|null,
    "medicalPractitioner": boolean|null,
    "certified": boolean|null,
    "yearsExperience": string|null,
    "ratingPreference": string|null,
  } | null,
}.
RULES:
- If a field is unknown, use null.
- Output JSON only: no prose, no markdown, no code fences.
"#;

/// Structured intent envelope (deterministic default + `llm`).
///
/// `rename_all = "camelCase"` so the serialized JSON matches the TS
/// `PipelinePayload['structuredEnvelope']` shape (`serviceType`, …).
/// `alias` entries additionally accept `snake_case` keys on input, because a
/// quantized small model may emit either convention — the canonical output is
/// always camelCase.
///
/// `dateTime`/`price`/`priceAmount` (TKT-106a full-coverage slice, 2026-09-18)
/// align the Rust shape with the HF parser: the deterministic path populates
/// `dateTime` (e.g. `Friday 18:00`) and `priceAmount` (explicit
/// currency-marked number, else the `5.0` USD schema default per
/// [`crate::deterministic::DEFAULT_PRICE_AMOUNT`] — schema default, not a
/// measurement, deterministic tables carry no numeric confidence) while
/// `price` stays `None` (similarity-only in TS — no deterministic keyword
/// fallback is invented); the `llm` path populates them only when the model
/// emits them (prompt schema updated additively).
///
/// Note: `abuseDetected` is intentionally ABSENT here. The parser runs its
/// own internal safety screen on the FILTERED text and fails CLOSED
/// (`JsError`, no vector) on detection — so only clean inputs ever reach the
/// envelope stage, and the envelope itself carries no abuse flag. The TS
/// boundary remains responsible for surfacing the refusal to the user.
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
    #[serde(alias = "date_time")]
    pub date_time: Option<String>,
    pub price: Option<String>,
    #[serde(alias = "price_amount")]
    pub price_amount: Option<f64>,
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

/// Parser model handle (both builds share the wasm ABI).
///
/// * Default build: an EMPTY handle — no weights, no tokenizer. Construct via
///   [`Model::new`] (preferred, zero work) or the instant `load_from_*`
///   compat initializers (they validate args, ignore bytes/URLs, do zero IO).
/// * `llm` build: holds the quantized-Qwen3 weights + tokenizer + EOS id;
///   construct via `load_from_url` (wasm: the module fetches its own bytes —
///   the JS call sequence is documented at the top of this module) or via
///   [`Model::load_from_bytes`] with runtime-injected bytes (secondary entry,
///   kept for tests + native). Each [`Model::parse`] call clears the KV cache
///   first, so one instance serves many single-turn parses.
#[wasm_bindgen]
pub struct Model {
    #[cfg(feature = "llm")]
    model: QuantizedQwen3,
    #[cfg(feature = "llm")]
    tokenizer: Tokenizer,
    #[cfg(feature = "llm")]
    eos_token: u32,
    /// Loaded-model thinking default (`llm` only). Initialized to `false`
    /// (`/no_think`) in the shared `load_from_bytes_inner` loader; `parse`
    /// inherits this (off) via `resolve_thinking(model_default, None)`.
    #[cfg(feature = "llm")]
    enable_thinking: bool,
}

#[cfg(not(feature = "llm"))]
impl Default for Model {
    fn default() -> Self {
        Self::new()
    }
}

/// Deterministic constructors + ABI-compat loaders (EVERY build).
///
/// `new()` is the preferred deterministic entry (zero work, zero IO).
/// `load_from_bytes` stays for ABI stability with the `llm` build and with
/// `apps/web` `wasm-parser.ts`: without `llm` it validates non-emptiness and
/// returns an empty model immediately (bytes are IGNORED — no weight parsing,
/// no network), so existing callers keep working with zero changes and zero
/// downloads. Under `llm` it parses real weights (see below).
#[wasm_bindgen]
impl Model {
    /// Preferred deterministic constructor: no bytes, no fetch, no IO.
    ///
    /// Without `llm` this is the whole initialization story. Under `llm`
    /// this constructor does NOT exist (a handle without weights cannot
    /// parse) — use `load_from_bytes` / `load_from_url` there.
    #[cfg(not(feature = "llm"))]
    #[wasm_bindgen]
    pub fn new() -> Model {
        Model {}
    }

    /// Load the parser from runtime-injected bytes (ABI-stable across builds).
    ///
    /// * `tokenizer_bytes` — raw `tokenizer.json` bytes (`Uint8Array` in JS).
    /// * `gguf_bytes` — raw quantized-Qwen3 `.gguf` bytes (`Uint8Array`).
    ///
    /// Without `llm`: validates both slices are non-empty, then returns an
    /// empty deterministic model — bytes ignored, zero weight parsing, zero
    /// network. Under `llm`: loads on CUDA when a GPU is visible (native
    /// only), else CPU; no threads, no `expect` traps — every failure
    /// surfaces as a JS-throwable `JsError`. wasm is always CPU (CUDA is
    /// cfg-gated out).
    #[wasm_bindgen]
    pub fn load_from_bytes(tokenizer_bytes: &[u8], gguf_bytes: &[u8]) -> Result<Model, JsError> {
        #[cfg(feature = "llm")]
        {
            Self::load_from_bytes_inner(tokenizer_bytes, gguf_bytes).map_err(|e| JsError::new(&e))
        }
        #[cfg(not(feature = "llm"))]
        {
            // Compat initializer: keep the non-empty contract (empty input is
            // still a caller bug), but do zero weight work.
            validate_load_bytes(tokenizer_bytes, gguf_bytes).map_err(|e| JsError::new(&e))?;
            Ok(Model {})
        }
    }

    /// Native convenience entry point (`llm` only): loads the on-disk GGUF +
    /// tokenizer via the SAME `load_from_bytes` path the browser uses (no
    /// divergent logic). Native deterministic callers use `Model::new()` or
    /// the compat `load_from_bytes` instead.
    #[cfg(all(not(target_arch = "wasm32"), feature = "llm"))]
    pub fn load() -> Result<Model, JsError> {
        Self::load_from_bytes_inner(QWEN_GGUF_TOKENIZER, QWEN_GGUF_BYTES)
            .map_err(|e| JsError::new(&e))
    }

    /// Parse **RAW text** into a 384-dim embedding vector (the primary wasm
    /// entry — PII-first lives INSIDE the parser, not TS).
    ///
    /// Pipeline (all inside Rust, order load-bearing):
    ///
    /// 1. PII-filter the raw text (emails, phones, URLs, card-like digit
    ///    runs; replaced spans never reach later stages).
    /// 2. Safety-screen the FILTERED text — abuse/inappropriate content fails
    ///    CLOSED (`JsError`, no vector).
    /// 3. Envelope parse of the FILTERED text — deterministic rule tables by
    ///    default ([`crate::deterministic`]); quantized-Qwen3 generate loop
    ///    with the internal [`SYSTEM_PROMPT`] (no-think model default
    ///    inherited) under `llm`.
    /// 4. Deterministically hash the canonical envelope JSON into a
    ///    384-dim L2-normalized `f32` vector (MiniLM dim contract).
    ///
    /// * `text` — RAW user text (may contain PII; must not be empty).
    /// * `max_tokens` — LLM generation cap under `llm`, clamped to
    ///   `1..=1024` (default 64). IGNORED by the deterministic path (no
    ///   generation happens) — kept solely so the wasm ABI is identical in
    ///   both builds and `wasm-parser.ts` needs zero changes. The embedding
    ///   is always 384 dims regardless of this cap.
    ///
    /// Returns a `Float32Array` (JS) / `Vec<f32>` (Rust) of length
    /// [`EMBEDDING_DIM`], L2-normalized. Hash-based and deterministic —
    /// shape-compatible with MiniLM but NOT semantically equivalent (see
    /// module docs: recalibrate the `0.65` cosine threshold + TKT-106i).
    /// Under `llm` runs the quantized Qwen3 generate loop synchronously on
    /// CUDA when available (native), CPU on wasm; call from a Worker so the
    /// UI thread never blocks.
    /// No network IO on this path.
    #[wasm_bindgen]
    pub fn parse(&mut self, text: &str, max_tokens: Option<usize>) -> Result<Vec<f32>, JsError> {
        // `let _ =` (not a `_`-prefixed rename): the parameter name is part
        // of the wasm ABI (`max_tokens?: number | null` in `pkg/*.d.ts`).
        let _ = max_tokens;
        #[cfg(target_arch = "wasm32")]
        console_log!("[parser] parse() called");
        let vec = self
            .parse_inner(text, max_tokens)
            .map_err(|e| JsError::new(&e))?;
        #[cfg(target_arch = "wasm32")]
        console_log!("[parser] parse complete");
        Ok(vec)
    }

    /// Stripped-down LLM-only parse (`llm` only): run ONLY the
    /// quantized-Qwen3 generate loop on raw text — no PII filter, no safety
    /// screen, no vectorization.
    ///
    /// TKT-106a verification method: proves wasm32 CPU inference produces
    /// end-to-end output (even if slow). Uses the same prompt building +
    /// generate loop as `parse_filtered_inner`, but feeds the text straight
    /// in and returns the raw model output string (the extracted envelope
    /// JSON) — no further stages touch it.
    ///
    /// * `text` — RAW user text (must not be empty; no filtering here).
    /// * `max_tokens` — LLM generation cap, clamped to `1..=1024` (default
    ///   64 to keep the verification fast — the output is JSON, not prose).
    ///
    /// Returns the JSON envelope string the model produced. Call from a
    /// Worker (the sync generate loop blocks the calling thread). No PII,
    /// safety, or vector stages — this is purely "does inference work".
    /// No network IO on this path.
    #[cfg(feature = "llm")]
    #[wasm_bindgen]
    pub fn parse_stage_raw(&mut self, text: &str, max_tokens: Option<usize>) -> Result<String, JsError> {
        let max_tokens = max_tokens.unwrap_or(64).clamp(1, 1024);
        #[cfg(target_arch = "wasm32")]
        console_log!("[parser] parse_stage_raw() called (max_tokens={})", max_tokens);
        if text.trim().is_empty() {
            return Err(JsError::new("text must not be empty"));
        }
        // No PII filter, no safety screen — straight to the model.
        // `None` inherits the loaded-model no-think default (`false`).
        let thinking = resolve_thinking(self.enable_thinking, None);
        let envelope_json = self
            .parse_filtered_inner(text, max_tokens, thinking)
            .map_err(|e| JsError::new(&e))?;
        #[cfg(target_arch = "wasm32")]
        console_log!("[parser] parse_stage_raw generation complete");
        Ok(envelope_json)
    }
}

/// Shared parse pipeline (EVERY build; `String` errors so native tests can
/// exercise it without the JS boundary).
///
/// Stage order is load-bearing: PII-filter + safety FIRST (weight- and
/// table-independent — empty and abusive inputs error before anything else
/// is ever touched), then the envelope stage (deterministic rule tables by
/// default, `parse_filtered_inner` generate loop under `llm`), then the
/// feature-hash vectorize. `max_tokens` is the LLM generation cap under
/// `llm` and is IGNORED by the deterministic path (kept for ABI stability).
impl Model {
    fn parse_inner(&mut self, text: &str, max_tokens: Option<usize>) -> Result<Vec<f32>, String> {
        let _ = max_tokens;
        let filtered = prepare_filtered_text(text)?;
        #[cfg(not(feature = "llm"))]
        {
            let envelope = crate::deterministic::parse_deterministic(&filtered);
            let envelope_json = serde_json::to_string(&envelope).map_err(|e| e.to_string())?;
            Ok(embed_envelope_json(&envelope_json))
        }
        #[cfg(feature = "llm")]
        {
            let max_tokens = max_tokens.unwrap_or(64).clamp(1, 1024);
            // `None` inherits the loaded-model no-think default (`false`).
            let thinking = resolve_thinking(self.enable_thinking, None);
            let envelope_json = self.parse_filtered_inner(&filtered, max_tokens, thinking)?;
            Ok(embed_envelope_json(&envelope_json))
        }
    }
}

/// Native-only wrapper for `parse` logic (both builds).
///
/// Same reason as `parse_stage_raw_native`: `#[wasm_bindgen]` methods trap
/// on non-wasm targets. Gives tests + CLI tools the exact same pipeline
/// without the JS boundary.
#[cfg(not(target_arch = "wasm32"))]
impl Model {
    pub fn parse_native(
        &mut self,
        text: &str,
        max_tokens: Option<usize>,
    ) -> Result<Vec<f32>, String> {
        self.parse_inner(text, max_tokens)
    }
}

/// Native-only wrapper for `parse_stage_raw` logic (`llm` only; TKT-106a,
/// 2026-09-18).
///
/// `#[wasm_bindgen]` methods panic on non-wasm targets ("cannot call
/// wasm-bindgen imported functions on non-wasm targets") because the
/// generated shim expects a JS runtime. This native impl gives tests + CLI
/// tools the exact same logic without the wasm boundary — used by the
/// integration test that verifies end-to-end CPU inference.
#[cfg(all(not(target_arch = "wasm32"), feature = "llm"))]
impl Model {
    pub fn parse_stage_raw_native(
        &mut self,
        text: &str,
        max_tokens: Option<usize>,
    ) -> Result<String, String> {
        let max_tokens = max_tokens.unwrap_or(64).clamp(1, 1024);
        if text.trim().is_empty() {
            return Err("text must not be empty".to_string());
        }
        let thinking = resolve_thinking(self.enable_thinking, None);
        self.parse_filtered_inner(text, max_tokens, thinking)
    }
}

/// URL loader (wasm-only, every build — behavior differs by feature).
///
/// Without `llm`: validates both URL strings and returns an empty
/// deterministic model IMMEDIATELY — zero fetch, zero network, offline-safe.
/// Existing TS callers (`load_from_url(tokenizerUrl, ggufUrl)`) keep working
/// with zero changes and zero downloads. Under `llm`: the module fetches its
/// own model bytes (see below).
#[cfg(target_arch = "wasm32")]
#[wasm_bindgen]
impl Model {
    /// Load the parser by fetching both blobs from the given URLs (`llm`),
    /// or validate-and-return-empty without `llm`.
    ///
    /// * `tokenizer_url` — URL of `tokenizer.json` (e.g. CDN; browser HTTP
    ///   cache holds the blob, not the bundle).
    /// * `gguf_url` — URL of the quantized-Qwen3 `.gguf` weights.
    ///
    /// Plain static-blob GETs only (`llm`) — no user/filtered text is ever
    /// attached, so the PII-first contract holds. Empty URLs, HTTP errors,
    /// empty bodies, and corrupt bytes all reject as `JsError`.
    ///
    /// Sync-vs-async note: without `llm` this is a SYNC immediate return
    /// (no `wasm-bindgen-futures` linked — an `async` wasm export would pull
    /// it in and defeat the tiny-bundle goal); under `llm` it is `async`
    /// (fetch awaits). Both spellings are `await`-compatible, so existing TS
    /// (`await Model.load_from_url(a, b)`) needs zero changes either way.
    #[cfg(not(feature = "llm"))]
    #[wasm_bindgen]
    pub fn load_from_url(tokenizer_url: String, gguf_url: String) -> Result<Model, JsError> {
        // Compat initializer: URLs accepted for ABI stability, never
        // fetched. No `wasm-bindgen-futures`/`js-sys`/`web-sys` linked.
        validate_model_urls(&tokenizer_url, &gguf_url).map_err(|e| JsError::new(&e))?;
        Ok(Model {})
    }

    /// Load the parser by fetching both blobs from the given URLs (`llm`).
    ///
    /// * `tokenizer_url` — URL of `tokenizer.json` (e.g. CDN; browser HTTP
    ///   cache holds the blob, not the bundle).
    /// * `gguf_url` — URL of the quantized-Qwen3 `.gguf` weights.
    ///
    /// Plain static-blob GETs only — no user/filtered text is ever attached,
    /// so the PII-first contract holds. Empty URLs, HTTP errors, empty
    /// bodies, and corrupt bytes all reject as `JsError`.
    #[cfg(feature = "llm")]
    #[wasm_bindgen]
    pub async fn load_from_url(tokenizer_url: String, gguf_url: String) -> Result<Model, JsError> {
        validate_model_urls(&tokenizer_url, &gguf_url).map_err(|e| JsError::new(&e))?;
        let tokenizer_bytes = fetch_bytes(&tokenizer_url)
            .await
            .map_err(|e| JsError::new(&e))?;
        let gguf_bytes = fetch_bytes(&gguf_url).await.map_err(|e| JsError::new(&e))?;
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

/// GET a URL with `Window` fetch and return the response bytes (`llm` +
/// wasm-only).
///
/// Plain static-blob GET only — the URL is caller-supplied (CDN) and no user
/// or filtered text is ever attached, so the PII-first contract holds. Every
/// failure is a `String` (mapped to `JsError` at the boundary), never a trap.
#[cfg(all(target_arch = "wasm32", feature = "llm"))]
async fn fetch_bytes(url: &str) -> Result<Vec<u8>, String> {
    use wasm_bindgen::JsCast;
    use wasm_bindgen_futures::JsFuture;

    let request = web_sys::Request::new_with_str(url)
        .map_err(|e| format!("fetch request failed for {url}: {e:?}"))?;
    let fetch_promise = web_sys::window()
        .map(|w| w.fetch_with_request(&request))
        .or_else(|| {
            web_sys::js_sys::global()
                .dyn_into::<web_sys::WorkerGlobalScope>()
                .ok()
                .map(|w| w.fetch_with_request(&request))
        })
        .ok_or_else(|| "fetch failed: no Window or WorkerGlobalScope (main thread or worker required)".to_string())?;
    let resp_value = JsFuture::from(fetch_promise)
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

/// Validate injected model bytes without parsing them (pure, shared by both
/// builds: the default compat initializer AND the `llm` weight loader run
/// the same non-empty contract, so empty input is a caller bug everywhere).
fn validate_load_bytes(tokenizer_bytes: &[u8], gguf_bytes: &[u8]) -> Result<(), String> {
    if tokenizer_bytes.is_empty() {
        return Err("tokenizer_bytes must not be empty".to_string());
    }
    if gguf_bytes.is_empty() {
        return Err("gguf_bytes must not be empty".to_string());
    }
    Ok(())
}

/// Shared LLM loader for both targets (`llm` only): bytes in, ready model
/// out. No `include_bytes!` here (the native `load()` passes its statics
/// in), no network, no threads — every failure is a `String` (mapped to
/// `JsError` at the wasm boundary), never a trap.
#[cfg(feature = "llm")]
impl Model {
    fn load_from_bytes_inner(tokenizer_bytes: &[u8], gguf_bytes: &[u8]) -> Result<Model, String> {
        // Upstream parity (quant-qwen3 `load()`): route Rust panics to the JS
        // console instead of trapping silently. Covers both entry points —
        // `load_from_bytes` and native `load()` — since both route here.
        // Safe on non-wasm targets (hook install only; Ok/Err paths untouched).
        console_error_panic_hook::set_once();
        validate_load_bytes(tokenizer_bytes, gguf_bytes)?;
        let device = device();

        // Browser-only progress logging: `console_log!` calls the JS
        // `console.log` import, which traps on non-wasm targets, so it stays
        // behind `cfg(target_arch = "wasm32")`.
        #[cfg(target_arch = "wasm32")]
        console_log!("Loading tokenizer...");
        let tokenizer = Tokenizer::from_bytes(tokenizer_bytes).map_err(|e| e.to_string())?;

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
        let content = gguf_file::Content::read(&mut cursor)
            .map_err(|e| format!("Failed to read GGUF: {e}"))?;

        #[cfg(target_arch = "wasm32")]
        console_log!("Loading quantized Qwen3 weights...");
        let model =
            QuantizedQwen3::from_gguf(content, &mut cursor, &device).map_err(|e| e.to_string())?;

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
        max_tokens: usize,
        enable_thinking: bool,
    ) -> Result<String, String> {
        let prompt = build_parse_prompt_with_thinking(filtered_text, enable_thinking)?;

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
        let device = device();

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
            #[cfg(target_arch = "wasm32")]
            if generated.len() % 10 == 0 {
                console_log!("Generated {}/{} tokens", generated.len(), max_tokens);
            }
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

/// Compute-device selector for the LLM generate loop (`llm` only; TKT-106a,
/// 2026-09-18).
///
/// * `cuda` feature ON (implies `llm`), native target: try CUDA, fall back
///   to CPU.
/// * `cuda` feature OFF (always, on any target): `Device::Cpu`. No cudarc
///   compilation attempted, so `cargo build -p parser --features llm` works
///   without a CUDA toolkit.
/// * wasm32: `Device::Cpu` is the only option regardless of features (cudarc
///   cannot compile to wasm32).
#[cfg(all(not(target_arch = "wasm32"), feature = "cuda"))]
fn device() -> Device {
    Device::new_cuda_if_available().unwrap_or(Device::Cpu)
}

/// Fallback device selector when the `cuda` feature is NOT enabled (or on
/// wasm32): always CPU, never attempts CUDA initialization. `llm`-only (the
/// deterministic path uses no device at all).
#[cfg(all(feature = "llm", any(target_arch = "wasm32", not(feature = "cuda"))))]
fn device() -> Device {
    Device::Cpu
}

/// Resolve the per-call thinking override against the loaded-model default
/// (`llm` only).
///
/// `None` inherits `model_default` (fresh models load with `false`, so
/// thinking stays OFF unless explicitly requested); `Some(v)` is an explicit
/// per-call override for debugging/quality comparison — not the shipped path.
/// Pure, model-free, and unit-testable without loading weights.
#[cfg(feature = "llm")]
fn resolve_thinking(model_default: bool, param: Option<bool>) -> bool {
    param.unwrap_or(model_default)
}

/// Output dimensionality of [`embed_envelope_json`] (Rust-side mirror of the
/// MiniLM dim contract TS expects: `all-MiniLM-L6-v2` is 384-dim, so the
/// `Float32Array` from [`Model::parse`] is length 384 too).
pub const EMBEDDING_DIM: usize = 384;

/// PII redaction placeholders. Deliberately free of digits, `@`, and URL
/// prefixes, so later pipeline stages (and later redaction passes) cannot
/// re-match them — replaced spans never reach later stages as matchable PII.
/// (Idempotency is unit-tested: `filter_pii(filter_pii(x)) == filter_pii(x)`.)
const REDACTED_EMAIL: &str = "[REDACTED_EMAIL]";
const REDACTED_PHONE: &str = "[REDACTED_PHONE]";
const REDACTED_URL: &str = "[REDACTED_URL]";
const REDACTED_CARD: &str = "[REDACTED_CARD]";

/// Compact abuse/inappropriate-content screen — FAIL CLOSED.
///
/// Minimal seed set by design, matched case-insensitively as substrings
/// against the FILTERED text: generic profanity seeds + direct-threat
/// patterns + sexual-content-with-minors category patterns. Deliberately NOT
/// a slur enumeration (slur lists rot fast and invite circumvention jogging;
/// slur-heavy abuse still trips the generic profanity seeds, and downstream
/// moderation remains responsible for the long tail).
///
/// Fail-closed is a choice: on ANY hit the whole parse errors and NO vector
/// is produced. Silently embedding abusive content would launder it into the
/// search index; an explicit error (with a generic message that never echoes
/// the input) keeps the refusal visible to the caller.
const BLOCKED_TERMS: &[&str] = &[
    // Profanity seeds (generic; single-word genital terms omitted to avoid
    // false positives like "dictionary" / "shitake" on substring match).
    "fuck",
    "shit",
    "bitch",
    "bastard",
    "asshole",
    // Direct-threat / self-harm-encouragement patterns.
    "kill yourself",
    "i will kill you",
    "bomb threat",
    "school shooting",
    // Sexual-content-with-minors hints (category patterns, minimal seed).
    "child porn",
    "child sex",
    "sex with a minor",
    "sex with minor",
    "preteen sex",
    "nude minor",
    "nude child",
    "lolita sex",
];

/// Validate + PII-filter + safety-screen RAW text (pure, weight-independent).
///
/// This is exactly what [`Model::parse`] runs before the envelope stage, so
/// empty and abusive inputs error WITHOUT weights or tables — unit tests
/// exercise this helper directly (fast, offline). Returns the FILTERED text
/// the envelope stage may see; raw text never flows past this point.
fn prepare_filtered_text(raw_text: &str) -> Result<String, String> {
    if raw_text.trim().is_empty() {
        return Err("text must not be empty".to_string());
    }
    let filtered = filter_pii(raw_text);
    #[cfg(target_arch = "wasm32")]
    console_log!("[parser] PII filter complete");
    if filtered.trim().is_empty() {
        return Err("text must not be empty after PII filtering".to_string());
    }
    check_safety(&filtered)?;
    #[cfg(target_arch = "wasm32")]
    console_log!("[parser] Safety check passed");
    Ok(filtered)
}

/// Scrub PII from raw text (pure, core-only string ops, no new deps).
///
/// Order is load-bearing: URLs first (so `https://…@…` host parts are not
/// mistaken for emails), then emails, then card-like digit runs (the most
/// specific long-digit shape), then general phones. Every stage operates on
/// the previous stage's output, so an already-redacted span — whose
/// placeholder carries no matchable characters — passes later stages
/// untouched.
fn filter_pii(raw: &str) -> String {
    let s = redact_urls(raw);
    let s = redact_emails(&s);
    let s = redact_cards(&s);
    redact_phones(&s)
}

/// Redact `http(s)://…` and `www.…` tokens (up to whitespace/delimiters).
/// Trailing sentence punctuation (`.,!?;:` and `)`) is preserved after the
/// placeholder so prose still reads naturally.
fn redact_urls(text: &str) -> String {
    const MARKERS: &[&str] = &["https://", "http://", "www."];
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while !rest.is_empty() {
        let mut earliest: Option<usize> = None;
        for m in MARKERS {
            if let Some(idx) = rest.find(m) {
                let is_earlier = match earliest {
                    Some(best) => idx < best,
                    None => true,
                };
                if is_earlier {
                    earliest = Some(idx);
                }
            }
        }
        let Some(idx) = earliest else {
            out.push_str(rest);
            break;
        };
        out.push_str(&rest[..idx]);
        let after = &rest[idx..];
        let mut end = after
            .find(|c: char| c.is_whitespace() || matches!(c, '<' | '>' | '"' | '\'' | '`'))
            .unwrap_or(after.len());
        // Keep trailing sentence punctuation outside the placeholder.
        while end > 0 {
            let tail = after[..end].chars().next_back().unwrap_or('\0');
            if matches!(tail, '.' | ',' | '!' | '?' | ';' | ':' | ')') {
                end -= tail.len_utf8();
            } else {
                break;
            }
        }
        out.push_str(REDACTED_URL);
        // Re-emit any stripped trailing punctuation verbatim.
        let token_end = after
            .find(|c: char| c.is_whitespace() || matches!(c, '<' | '>' | '"' | '\'' | '`'))
            .unwrap_or(after.len());
        out.push_str(&after[end..token_end]);
        rest = &after[token_end..];
    }
    out
}

fn is_local_char(c: char) -> bool {
    c.is_ascii_alphanumeric() || matches!(c, '.' | '_' | '%' | '+' | '-')
}

fn is_domain_char(c: char) -> bool {
    c.is_ascii_alphanumeric() || matches!(c, '.' | '-')
}

/// Redact `local@domain.tld` spans. The domain must contain a `.` whose TLD
/// is ≥2 ASCII letters (so `a@b` and `user@localhost` pass through while
/// real addresses are caught).
fn redact_emails(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while let Some(at) = rest.find('@') {
        // Expand left over local-part chars.
        let mut start = at;
        while start > 0 {
            let c = rest[..start].chars().next_back().unwrap_or('\0');
            if is_local_char(c) {
                start -= c.len_utf8();
            } else {
                break;
            }
        }
        // Expand right over domain chars.
        let mut end = at + 1;
        while end < rest.len() {
            let c = rest[end..].chars().next().unwrap_or('\0');
            if is_domain_char(c) {
                end += c.len_utf8();
            } else {
                break;
            }
        }
        // A trailing '.' ends a sentence, not a domain ("mail me at a@b.com.").
        let mut domain_end = end;
        while domain_end > at + 1 && rest[..domain_end].ends_with('.') {
            domain_end -= 1;
        }
        let valid = start < at
            && domain_end > at + 1
            && rest[at + 1..domain_end].contains('.')
            && rest[..domain_end].rfind('.').is_some_and(|dot| {
                let tld = &rest[dot + 1..domain_end];
                tld.len() >= 2 && tld.chars().all(|c| c.is_ascii_alphabetic())
            });
        if valid {
            out.push_str(&rest[..start]);
            out.push_str(REDACTED_EMAIL);
            rest = &rest[domain_end..];
        } else {
            // Not an address — emit through the '@' and keep scanning.
            out.push_str(&rest[..=at]);
            rest = &rest[at + 1..];
        }
    }
    out.push_str(rest);
    out
}

/// Redact card-like digit runs: 13–19 digits ignoring interior spaces/dashes
/// (`4111 1111 1111 1111`, `4111-1111-1111-1111`). Heuristic shape match only
/// — NOT PCI-validated (no Luhn check); anything shaped like a PAN is
/// treated as one. Runs of 13+ digits that are really long phone numbers get
/// the CARD label; both labels redact, so the PII-safe direction holds.
fn redact_cards(text: &str) -> String {
    redact_digit_runs(text, 13, 19, REDACTED_CARD, false)
}

/// Redact phone-like spans: ≥7 digits across digits, spaces, dashes,
/// parens, dots, and a leading `+` (`+1 (555) 123-4567`, `555-123-4567`).
/// Short numbers (years, times, small counts) pass through; IPv4-shaped
/// spans (`a.b.c.d`) are left untouched — IP redaction is out of scope.
/// Card-like runs were already replaced upstream, so any remaining ≥7-digit
/// span is phone-shaped by elimination.
fn redact_phones(text: &str) -> String {
    redact_digit_runs(text, 7, usize::MAX, REDACTED_PHONE, true)
}

fn is_card_char(c: char) -> bool {
    c.is_ascii_digit() || c == ' ' || c == '-'
}

fn is_phone_char(c: char) -> bool {
    c.is_ascii_digit() || matches!(c, ' ' | '-' | '(' | ')' | '+' | '.')
}

/// Shared digit-run redactor for [`redact_cards`] / [`redact_phones`].
///
/// Scans maximal spans of the stage's char class, trims non-digit edges, and
/// replaces the trimmed span when its digit count falls in
/// `min_digits..=max_digits`. When `guard_ipv4` is set, dotted-quad spans
/// are skipped (see [`redact_phones`]).
fn redact_digit_runs(
    text: &str,
    min_digits: usize,
    max_digits: usize,
    placeholder: &str,
    guard_ipv4: bool,
) -> String {
    let is_member = if guard_ipv4 {
        is_phone_char
    } else {
        is_card_char
    };
    let mut out = String::with_capacity(text.len());
    let mut pos = 0;
    while pos < text.len() {
        let Some(offset) = text[pos..].find(|c: char| is_member(c)) else {
            out.push_str(&text[pos..]);
            break;
        };
        let span_start = pos + offset;
        let mut span_end = span_start;
        while span_end < text.len() {
            let c = text[span_end..].chars().next().unwrap_or('\0');
            if is_member(c) {
                span_end += c.len_utf8();
            } else {
                break;
            }
        }
        // Trim non-digit edges (surrounding spaces/parens/dashes stay prose).
        let mut trim_start = span_start;
        while trim_start < span_end {
            let c = text[trim_start..].chars().next().unwrap_or('\0');
            if c.is_ascii_digit() {
                break;
            }
            trim_start += c.len_utf8();
        }
        let mut trim_end = span_end;
        while trim_end > trim_start {
            let c = text[..trim_end].chars().next_back().unwrap_or('\0');
            if c.is_ascii_digit() {
                break;
            }
            trim_end -= c.len_utf8();
        }
        let digits = text[trim_start..trim_end]
            .chars()
            .filter(|c| c.is_ascii_digit())
            .count();
        let trimmed = &text[trim_start..trim_end];
        let is_ipv4 = guard_ipv4 && looks_like_ipv4(trimmed);
        if !is_ipv4 && digits >= min_digits && digits <= max_digits && !trimmed.is_empty() {
            out.push_str(&text[pos..trim_start]);
            out.push_str(placeholder);
            pos = trim_end;
        } else {
            // No match — emit through the end of this span and keep scanning.
            // (Emitting the whole span is safe: any nested match would need a
            // separator outside this char class, which contradicts maximality
            // except for the card→phone handoff, already ordered upstream.)
            out.push_str(&text[pos..span_end]);
            pos = span_end;
        }
    }
    out
}

/// IPv4-shaped spans (`a.b.c.d`, each part 1–3 digits) are NOT phones.
fn looks_like_ipv4(span: &str) -> bool {
    if !span.contains('.') {
        return false;
    }
    let parts: Vec<&str> = span.split('.').collect();
    if parts.len() != 4 {
        return false;
    }
    parts
        .iter()
        .all(|p| !p.is_empty() && p.len() <= 3 && p.bytes().all(|b| b.is_ascii_digit()))
}

/// Screen FILTERED text against [`BLOCKED_TERMS`] — fail CLOSED.
///
/// Any hit is a whole-parse `Err` (mapped to `JsError` at the boundary): no
/// vector, no partial output. The message is generic and never echoes the
/// input. Case-insensitive substring match — conservative by design (a
/// borderline false positive errors visibly rather than laundering content
/// into the index).
fn check_safety(filtered_text: &str) -> Result<(), String> {
    let lowered = filtered_text.to_lowercase();
    for term in BLOCKED_TERMS {
        if lowered.contains(term) {
            return Err(
                "safety: input rejected (abuse/inappropriate content detected)".to_string(),
            );
        }
    }
    Ok(())
}

/// FNV-1a 64 (offset ^ byte, wrapping multiply) — the deterministic hash
/// behind [`embed_envelope_json`]. Core-only, no deps, stable across targets.
fn fnv1a_64(bytes: &[u8]) -> u64 {
    const OFFSET: u64 = 0xcbf29ce484222325;
    const PRIME: u64 = 0x100000001b3;
    let mut hash = OFFSET;
    for &b in bytes {
        hash ^= b as u64;
        hash = hash.wrapping_mul(PRIME);
    }
    hash
}

/// Vectorize canonical envelope JSON into a deterministic 384-dim vector.
///
/// Feature hashing over character 3- and 4-grams of the envelope string:
/// each n-gram hashes (FNV-1a) to a bucket `hash % 384` with a hash-derived
/// sign (`±1` from the low bit, which de-biases collisions versus unsigned
/// counts), then the vector is L2-normalized. Same input → identical output,
/// on every target; empty input yields the zero vector (callers reject empty
/// text upstream — this is just total, never-trapping behavior).
///
/// Honesty reminder (see module docs): deterministic + shape-compatible does
/// NOT mean semantically equivalent to MiniLM. Recalibrate thresholds.
fn embed_envelope_json(envelope_json: &str) -> Vec<f32> {
    let mut vec = vec![0f32; EMBEDDING_DIM];
    let bytes = envelope_json.as_bytes();
    for n in [3usize, 4usize] {
        if bytes.len() < n {
            continue;
        }
        for window in bytes.windows(n) {
            let hash = fnv1a_64(window);
            let idx = (hash % EMBEDDING_DIM as u64) as usize;
            let sign = if hash & 1 == 1 { 1.0f32 } else { -1.0f32 };
            vec[idx] += sign;
        }
    }
    let norm = vec
        .iter()
        .map(|x| (*x as f64) * (*x as f64))
        .sum::<f64>()
        .sqrt();
    if norm > 0.0 {
        let inv = 1.0 / norm;
        for x in &mut vec {
            *x = (*x as f64 * inv) as f32;
        }
    }
    vec
}

/// Build the ChatML prompt for a parse (`llm` only — pure, model-free,
/// unit-testable).
///
/// Default thinking mode is OFF (`/no_think`): delegates to
/// [`build_parse_prompt_with_thinking`] with `enable_thinking = false`, so
/// the only change versus the previous prompt shape is the empty-think
/// prefill (`<think>\n\n</think>\n`) that stops the model spending generation
/// tokens on reasoning. The system side is always the internal
/// [`SYSTEM_PROMPT`] — the caller supplies ONLY the already-filtered text.
/// The internal prompt is language-agnostic (non-English input takes the same
/// schema path; see unit test).
///
/// ```rust
/// # #[cfg(feature = "llm")]
/// # {
/// use parser::parser::build_parse_prompt;
///
/// let prompt = build_parse_prompt("cours de maths demain").unwrap();
/// assert!(prompt.contains("cours de maths demain"));
/// assert!(prompt.contains("serviceType")); // internal schema, not a caller schema
/// # }
/// ```
#[cfg(feature = "llm")]
pub fn build_parse_prompt(filtered_text: &str) -> Result<String, String> {
    build_parse_prompt_with_thinking(filtered_text, false)
}

/// Build the ChatML prompt with explicit Qwen3 thinking control (`llm` only —
/// pure, model-free, unit-testable).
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
/// # #[cfg(feature = "llm")]
/// # {
/// use parser::parser::build_parse_prompt_with_thinking;
///
/// let off = build_parse_prompt_with_thinking("text", false).unwrap();
/// assert!(off.contains("</think>")); // empty-think close prefilled: reasoning skipped
/// let on = build_parse_prompt_with_thinking("text", true).unwrap();
/// assert!(on.contains("<think>") && !on.contains("</think>")); // reasoning left open
/// # }
/// ```
#[cfg(feature = "llm")]
pub fn build_parse_prompt_with_thinking(
    filtered_text: &str,
    enable_thinking: bool,
) -> Result<String, String> {
    if filtered_text.trim().is_empty() {
        return Err(
            "filtered_text must not be empty (PII-first: pass TS filterPIIAndSafety output, never raw NL)"
                .to_string(),
        );
    }
    let template = ChatTemplate::chatml_with_thinking();
    let messages = vec![Message::system(SYSTEM_PROMPT), Message::user(filtered_text)];
    // `.map_err(...)` — never `.expect()`: a template failure must surface
    // as a JS-throwable error, not trap the wasm module.
    template
        .apply(
            &messages,
            &ChatTemplateOptions::for_generation().thinking(enable_thinking),
        )
        .map_err(|e| e.to_string())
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
        let inner = stripped
            .strip_prefix("json")
            .unwrap_or(stripped)
            .trim_start();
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
    serde_json::from_str(json).map_err(|e| format!("envelope JSON parse failed: {e}"))
}

#[wasm_bindgen(start)]
pub fn init_parser() {}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    #[cfg(feature = "llm")]
    fn test_build_prompt_embeds_filtered_text_and_internal_schema() {
        let prompt = build_parse_prompt("math tutoring tomorrow 10am").unwrap();
        assert!(
            prompt.contains("math tutoring tomorrow 10am"),
            "prompt must carry the filtered text"
        );
        assert!(
            prompt.contains("serviceType"),
            "prompt must carry the INTERNAL schema (SYSTEM_PROMPT), not a caller schema"
        );
        assert!(
            prompt.contains("availableOnWeekends"),
            "prompt must carry the full preferences schema from SYSTEM_PROMPT"
        );
    }

    #[test]
    #[cfg(feature = "llm")]
    fn test_build_prompt_handles_non_english_input_via_internal_prompt() {
        // INTERNAL-prompt proof (2026-09-17): non-English filtered text takes
        // the SAME internal schema path — no caller schema is involved. Both
        // languages render the identical SYSTEM_PROMPT system side; only the
        // user text differs.
        let fr = build_parse_prompt("cours de maths demain 10h").unwrap();
        assert!(fr.contains("cours de maths demain 10h"));
        assert!(
            fr.contains("serviceType"),
            "French input must still render the internal schema"
        );
        let en = build_parse_prompt("math tutoring tomorrow 10am").unwrap();
        assert!(en.contains("serviceType"));
        // Same internal system side for both languages: strip the user text
        // and the remainder (ChatML scaffolding + SYSTEM_PROMPT) is identical.
        let fr_system = fr.replace("cours de maths demain 10h", "");
        let en_system = en.replace("math tutoring tomorrow 10am", "");
        assert_eq!(
            fr_system, en_system,
            "system side must be language-independent (internal prompt)"
        );
    }

    #[test]
    #[cfg(feature = "llm")]
    fn test_build_prompt_rejects_empty_inputs() {
        assert!(build_parse_prompt("").is_err());
        assert!(build_parse_prompt("   ").is_err());
        assert!(build_parse_prompt_with_thinking("", true).is_err());
        assert!(build_parse_prompt_with_thinking("  ", false).is_err());
    }

    #[test]
    #[cfg(feature = "llm")]
    fn test_default_prompt_prefills_empty_think_close_no_think() {
        // `parse` (the default) must skip reasoning: the
        // assistant turn arrives with the empty-think close already filled in
        // (`/no_think`, upstream `format_continuation`), so no generation
        // tokens are spent on `<think>` reasoning.
        let prompt = build_parse_prompt("math tutoring tomorrow").unwrap();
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
    #[cfg(feature = "llm")]
    fn test_thinking_disabled_prefills_empty_think_close() {
        // Explicit `Some(false)` matches the `None` default: reasoning skipped.
        let explicit = build_parse_prompt_with_thinking("text", false).unwrap();
        let default = build_parse_prompt("text").unwrap();
        assert_eq!(
            explicit, default,
            "Some(false) must render exactly the None-default prompt"
        );
        assert!(explicit.contains("<think>"));
        assert!(explicit.contains("</think>"));
    }

    #[test]
    #[cfg(feature = "llm")]
    fn test_thinking_enabled_leaves_reasoning_open() {
        // `Some(true)` opens a bare `<think>` with no prefilled close: the
        // model may reason (debug path only; the post-hoc strip stays anyway).
        let prompt = build_parse_prompt_with_thinking("text", true).unwrap();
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
        let raw = "<think>\nreasoning here\n</think>\n```json\n{\"serviceType\":\"tutoring\"}\n```";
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
        let json = r#"{"serviceType":"tutoring","subject":"math","time":"evening","language":"en","audience":"student","urgency":"normal","timezone":"UTC","currency":"USD","country":"US","vertical":"education","dateTime":"Friday 18:00","price":"budget","priceAmount":20.5,"preferences":{"availableOnWeekends":true,"nativeSpeaker":false}}"#;
        let env = parse_envelope_json(json).unwrap();
        assert_eq!(env.service_type.as_deref(), Some("tutoring"));
        assert_eq!(env.subject.as_deref(), Some("math"));
        assert_eq!(env.currency.as_deref(), Some("USD"));
        // Full-coverage fields survive the round trip.
        assert_eq!(env.date_time.as_deref(), Some("Friday 18:00"));
        assert_eq!(env.price.as_deref(), Some("budget"));
        assert_eq!(env.price_amount, Some(20.5));
        let prefs = env.preferences.as_ref().unwrap();
        assert_eq!(prefs.available_on_weekends, Some(true));
        // Canonical output is camelCase (matches TS PipelinePayload envelope).
        let out = serde_json::to_string(&env).unwrap();
        assert!(out.contains("\"serviceType\""));
        assert!(out.contains("\"dateTime\":\"Friday 18:00\""));
        assert!(out.contains("\"priceAmount\":20.5"));
        assert!(out.contains("\"availableOnWeekends\""));
        assert!(!out.contains("service_type"));
        assert!(!out.contains("price_amount"));
    }

    #[test]
    fn test_parse_envelope_json_accepts_snake_case_aliases() {
        let env = parse_envelope_json(
            r#"{"service_type":"medical","date_time":"Friday 18:00","price_amount":20,"preferences":{"available_on_weekends":false}}"#,
        )
        .unwrap();
        assert_eq!(env.service_type.as_deref(), Some("medical"));
        assert_eq!(env.date_time.as_deref(), Some("Friday 18:00"));
        assert_eq!(env.price_amount, Some(20.0));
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
    #[cfg(feature = "llm")]
    fn test_load_from_bytes_rejects_empty_slices_without_network() {
        // Fast, offline: empty bytes fail before any weight parsing/download.
        assert!(Model::load_from_bytes_inner(&[], &[]).is_err());
        assert!(Model::load_from_bytes_inner(b"{}", &[]).is_err());
        assert!(Model::load_from_bytes_inner(&[], b"gguf").is_err());
    }

    #[test]
    #[cfg(feature = "llm")]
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
        assert!(
            validate_model_urls(
                "https://cdn.example/models/tokenizer.json",
                "https://cdn.example/models/Qwen3-0.6B-Q4_K_M.gguf",
            )
            .is_ok()
        );
    }

    #[test]
    #[cfg(feature = "llm")]
    fn test_fresh_model_default_resolves_to_no_think() {
        // Fast, offline, no weights: a freshly loaded model carries
        // `enable_thinking = false` (set in the shared `load_from_bytes_inner`
        // loader), so `None` must resolve to no-think — the resolved prompt
        // equals the explicit-false variant.
        let resolved = resolve_thinking(false, None);
        assert!(
            !resolved,
            "fresh-model default (None) must resolve to no-think"
        );
        assert_eq!(
            build_parse_prompt("text").unwrap(),
            build_parse_prompt_with_thinking("text", resolved).unwrap(),
            "default-off prompt must equal the explicit-false variant"
        );
        // Explicit opt-in still resolves on for debugging/quality comparison.
        assert!(resolve_thinking(false, Some(true)));
    }

    // --- Vector-contract slice (2026-09-17): PII redaction, safety
    // fail-closed, and deterministic 384-dim embeddings. All fast, offline,
    // no weights (they exercise the weight-independent stages `parse` runs
    // before touching the model). ---

    #[test]
    fn test_filter_pii_redacts_email() {
        let out = filter_pii("Contact alice.smith+tag@example.com for tutoring");
        assert!(out.contains(REDACTED_EMAIL), "email must be replaced");
        assert!(!out.contains("alice.smith"), "local part must not leak");
        assert!(!out.contains("example.com"), "domain must not leak");
        assert!(!out.contains('@'), "no '@' may reach later stages");
    }

    #[test]
    fn test_filter_pii_redacts_phone() {
        for phone in [
            "+1 (555) 123-4567",
            "555-123-4567",
            "+44 20 7946 0958",
            "(555) 123 4567",
        ] {
            let input = format!("Call me at {phone} tomorrow");
            let out = filter_pii(&input);
            assert!(
                out.contains(REDACTED_PHONE),
                "phone '{phone}' must be replaced"
            );
            assert!(
                !out.contains("555") && !out.contains("7946"),
                "phone '{phone}' digits must not leak"
            );
        }
    }

    #[test]
    fn test_filter_pii_redacts_url() {
        let out = filter_pii("See https://example.com/math?a=b and www.tutor.example/x.");
        assert_eq!(
            out.matches(REDACTED_URL).count(),
            2,
            "both URL shapes must be replaced"
        );
        assert!(
            !out.contains("http"),
            "no URL prefix may reach later stages"
        );
        assert!(!out.contains("example.com"), "no host may leak");
        assert!(
            out.ends_with('.'),
            "trailing sentence punctuation is preserved"
        );
    }

    #[test]
    fn test_filter_pii_redacts_card_like_runs() {
        for card in [
            "4111 1111 1111 1111",
            "4111-1111-1111-1111",
            "5500005555555559",
        ] {
            let input = format!("Card {card} please");
            let out = filter_pii(&input);
            assert!(
                out.contains(REDACTED_CARD),
                "card-like run '{card}' must be replaced"
            );
            assert!(
                !out.contains("4111") && !out.contains("5555"),
                "PAN digits must not leak"
            );
        }
    }

    #[test]
    fn test_filter_pii_leaves_benign_text_alone() {
        // Years, times, small counts, and IPv4 spans are not phones/cards.
        let clean = "math tutoring tomorrow 10am, room 101, in 2026, host 192.168.1.1";
        assert_eq!(filter_pii(clean), clean, "benign digits must pass through");
    }

    #[test]
    fn test_filter_pii_combined_and_idempotent() {
        let raw = "Hi, I'm bob.jones@mail.example, call +1 (555) 123-4567, \
                   see https://example.com/a, card 4111 1111 1111 1111";
        let once = filter_pii(raw);
        assert!(once.contains(REDACTED_EMAIL));
        assert!(once.contains(REDACTED_PHONE));
        assert!(once.contains(REDACTED_URL));
        assert!(once.contains(REDACTED_CARD));
        // Placeholders carry no matchable PII: a second pass is a fixed point.
        assert_eq!(
            filter_pii(&once),
            once,
            "replaced spans must not re-match later stages"
        );
    }

    #[test]
    fn test_safety_clean_text_passes() {
        assert!(check_safety("math tutoring tomorrow 10am").is_ok());
        assert!(check_safety("[REDACTED_EMAIL] tutoring inquiry").is_ok());
    }

    #[test]
    fn test_safety_abuse_fails_closed() {
        // Fail-closed: detection is a whole-parse Err, never a partial vector.
        for bad in [
            "fuck this tutoring search",
            "FUCK you", // case-insensitive
            "go kill yourself",
            "i will kill you tomorrow",
            "child porn inquiry",
            "sex with a minor question",
        ] {
            let err = check_safety(bad).expect_err("abuse input must fail closed");
            assert!(
                err.contains("safety"),
                "error must name the safety refusal, got: {err}"
            );
            assert!(!err.contains(bad), "error must not echo the abusive input");
        }
    }

    #[test]
    fn test_prepare_filtered_text_rejects_empty() {
        // Weight-independent: `parse` errors on these before touching the model.
        assert!(prepare_filtered_text("").is_err());
        assert!(prepare_filtered_text("   ").is_err());
    }

    #[test]
    fn test_prepare_filtered_text_rejects_abuse_and_filters_pii() {
        assert!(
            prepare_filtered_text("fuck this search").is_err(),
            "abuse must error before the model is touched"
        );
        let filtered = prepare_filtered_text("mail alice@example.com about math").unwrap();
        assert!(filtered.contains(REDACTED_EMAIL));
        assert!(!filtered.contains("alice@example.com"));
    }

    #[test]
    fn test_embed_dim_is_384() {
        let json = r#"{"serviceType":"tutoring","subject":"math"}"#;
        assert_eq!(embed_envelope_json(json).len(), EMBEDDING_DIM);
        assert_eq!(EMBEDDING_DIM, 384, "must match the MiniLM dim contract");
        assert_eq!(embed_envelope_json("").len(), EMBEDDING_DIM);
    }

    #[test]
    fn test_embed_l2_normalized() {
        let json = r#"{"serviceType":"tutoring","subject":"math","time":"2026-09-18T10:00:00","language":"en","audience":"student","urgency":"normal"}"#;
        let vec = embed_envelope_json(json);
        let norm = vec
            .iter()
            .map(|x| (*x as f64) * (*x as f64))
            .sum::<f64>()
            .sqrt();
        assert!(
            (norm - 1.0).abs() < 1e-5,
            "non-empty envelope vector must be L2-normalized, got norm {norm}"
        );
    }

    #[test]
    fn test_embed_deterministic() {
        // Same envelope twice → bit-identical vector (stable across targets).
        let json = r#"{"serviceType":"medical","subject":"checkup","urgency":"high"}"#;
        assert_eq!(embed_envelope_json(json), embed_envelope_json(json));
    }

    #[test]
    fn test_embed_distinguishes_inputs() {
        // Sanity: clearly different envelopes do not collide.
        let a = embed_envelope_json(r#"{"serviceType":"tutoring","subject":"math"}"#);
        let b = embed_envelope_json(r#"{"serviceType":"medical","subject":"surgery"}"#);
        assert_ne!(a, b, "distinct envelopes must hash to distinct vectors");
    }

    // --- Deterministic-default slice (2026-09-18): end-to-end `parse_native`
    // (no weights, no network) + compat-loader behavior without `llm`. All
    // fast, offline. `parse_native` is the native mirror of the wasm `parse`
    // boundary (which traps on non-wasm targets, hence the shim). ---

    #[test]
    #[cfg(not(feature = "llm"))]
    fn test_deterministic_parse_returns_384_normalized_vector() {
        let mut model = Model::new();
        let vec = model
            .parse_native("math tutoring tomorrow", None)
            .expect("deterministic parse must succeed on safe input");
        assert_eq!(vec.len(), EMBEDDING_DIM);
        assert_eq!(vec.len(), 384);
        let norm = vec.iter().map(|x| f64::from(*x) * f64::from(*x)).sum::<f64>().sqrt();
        assert!(
            (norm - 1.0).abs() < 1e-5,
            "deterministic vector must be L2-normalized, got norm {norm}"
        );
    }

    #[test]
    #[cfg(not(feature = "llm"))]
    fn test_deterministic_parse_is_stable_and_input_sensitive() {
        let mut model = Model::new();
        let a = model.parse_native("math tutoring tomorrow", None).unwrap();
        let b = model.parse_native("math tutoring tomorrow", None).unwrap();
        assert_eq!(a, b, "same input must hash bit-identically");
        let c = model.parse_native("medical surgery urgent", None).unwrap();
        assert_ne!(a, c, "distinct intents must hash distinctly");
    }

    #[test]
    #[cfg(not(feature = "llm"))]
    fn test_deterministic_parse_ignores_max_tokens() {
        // ABI-compat proof: the cap is accepted (wasm signature stability)
        // but changes nothing — there is no generation loop to cap.
        let mut model = Model::new();
        let base = model.parse_native("math tutoring tomorrow", None).unwrap();
        let capped = model.parse_native("math tutoring tomorrow", Some(16)).unwrap();
        let large = model.parse_native("math tutoring tomorrow", Some(1024)).unwrap();
        assert_eq!(base, capped);
        assert_eq!(base, large);
    }

    #[test]
    #[cfg(not(feature = "llm"))]
    fn test_deterministic_parse_fails_closed_without_weights() {
        // PII-first + safety run BEFORE any envelope work: empty and abusive
        // inputs error with zero weights loaded (there are none to load).
        let mut model = Model::new();
        assert!(model.parse_native("", None).is_err());
        assert!(model.parse_native("   ", None).is_err());
        let err = model
            .parse_native("fuck this search", None)
            .expect_err("abuse must fail closed");
        assert!(err.contains("safety"), "got: {err}");
    }

    #[test]
    #[cfg(not(feature = "llm"))]
    fn test_deterministic_parse_scrubs_pii_before_envelope() {
        // The vector must not depend on the raw PII: the same query with and
        // without an email hashes identically once filtered (both become the
        // redacted placeholder before the envelope stage).
        let mut model = Model::new();
        let with_pii = model
            .parse_native("mail alice@example.com about math", None)
            .unwrap();
        let redacted = model
            .parse_native("mail [REDACTED_EMAIL] about math", None)
            .unwrap();
        assert_eq!(
            with_pii, redacted,
            "PII must be scrubbed before the envelope stage"
        );
    }

    #[test]
    #[cfg(not(feature = "llm"))]
    fn test_compat_load_from_bytes_ignores_bytes_without_llm() {
        // ABI-compat proof: existing callers (incl. TS `wasm-parser.ts` via
        // the wasm boundary) keep working — non-empty bytes yield an empty
        // deterministic model with zero weight parsing; empty stays an error.
        // NOTE: the `JsError` boundary traps on non-wasm targets, so native
        // tests exercise the pure validator directly for the Err cases and
        // only the Ok path through the wasm-bound method (which constructs
        // no `JsError` on success).
        assert!(validate_load_bytes(b"tok", b"gguf").is_ok());
        assert!(validate_load_bytes(&[], &[]).is_err());
        assert!(validate_load_bytes(b"tok", &[]).is_err());
        assert!(validate_load_bytes(&[], b"gguf").is_err());
        assert!(Model::load_from_bytes(b"{}", b"gguf").is_ok());
    }
}
