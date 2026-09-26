//! Deterministic-first parser crate (TKT-106a, 2026-09-18).
//!
//! Default build (no features) is the **offline deterministic pipeline**:
//! PII-filter → safety fail-closed → rule-table envelope
//! ([`deterministic`]) → 384-dim feature-hash vector. No model download, no
//! LLM, no network, tiny wasm bundle. `Model::parse(text, max_tokens?)` keeps
//! its `Float32Array(384)` ABI in every build so the TS caller needs zero
//! changes; `load_from_*` stay as instant lightweight initializers when the
//! `llm` feature is off (they validate their args and return an empty model).
//!
//! Cargo features:
//!
//! * _(default)_ — deterministic only. Zero model/tokenizer/fetch deps.
//! * `llm` — additionally compiles the quantized-Qwen3 candle path
//!   (`load_from_bytes` parses real weights, wasm `load_from_url` fetches
//!   them, `parse` runs the generate loop). Opt-in: builds with
//!   `cargo build -p parser --features llm`.
//! * `cuda` — implies `llm` plus `candle-core/cuda` (native only; wasm is
//!   always CPU). Requires a CUDA toolkit.
//! * `parser` — all pre-existing parser code ([`deterministic`] +
//!   [`parser`]). ON by default (`default = ["parser"]`), so default builds
//!   are byte-identical in behavior to before; OFF in the crypto-only build
//!   (`--no-default-features --features crypto`).
//! * `crypto` — L1 client crypto for TKT-125 Phases 1–4 ([`crypto`]):
//!   CSPRNG random-32B, stored-key X25519 (keygen/DH), HKDF-SHA256 → 32B,
//!   AES-256-GCM seal/open. Compiles WITHOUT any parser code (see the
//!   exclusion proof in TKT-125).
//!
//! MiniLM-cosine honesty: the deterministic rule tables cover every TS field
//! with a flat regex/table extractor (time, timezone incl. `CET`, date-time
//! like `Friday 18:00`, `USD`-default currency, price amount, country,
//! language, audience, urgency) plus the lexical service/subject fallback.
//! `service_type`/`subject`/`price`-tier **similarity** stays TS-only —
//! MiniLM needs an ONNX runtime unavailable to Rust wasm — until a
//! wasm-native neural embedder exists. Hash vectors are deterministic and
//! shape-compatible (384-dim, L2-normalized) but NOT MiniLM-semantic: the TS
//! `0.65` cosine threshold and the TKT-106i benchmark must be recalibrated,
//! never reused.

#[cfg(any(feature = "parser", feature = "crypto"))]
use wasm_bindgen::prelude::*;

#[wasm_bindgen]
extern "C" {
    #[wasm_bindgen(js_namespace = console)]
    pub fn log(s: &str);
}

#[macro_export]
macro_rules! console_log {
    ($($t:tt)*) => ($crate::log(&format_args!($($t)*).to_string()))
}

#[cfg(feature = "parser")]
pub mod deterministic;
#[cfg(feature = "parser")]
pub mod parser;
/// L1 client crypto (TKT-125, `crypto` feature only). See the module docs for
/// the ring-vs-x25519-dalek split and the TKT-181 pins.
#[cfg(feature = "crypto")]
pub mod crypto;