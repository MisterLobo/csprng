//! Integration test (TKT-106a): loads a REAL Qwen3-0.6B-Q4_K_M model and
//! verifies Model::parse() produces a 384-dim L2-normalized Vec<f32>.
//!
//! `llm`-only (`#![cfg(feature = "llm")]` below): needs real weights +
//! candle, so the DEFAULT `cargo test -p parser` skips this file entirely
//! (offline/fast). Run explicitly under the feature (slow — ~380MB weights,
//! CPU inference):
//!   cargo test -p parser --features llm --test parse_integration -- --nocapture
//!
//! Model files (gitignored) must exist at:
//!   include/Qwen3-0.6B-Q4_K_M/Qwen3-0.6B-Q4_K_M.gguf
//!   include/Qwen3-0.6B-Q4_K_M/tokenizer.json
//!
//! Run explicitly (slow — ~380MB weights, CPU inference):
//!   cargo test -p parser --features llm --test parse_integration -- --ignored --nocapture
#![cfg(feature = "llm")]

use parser::parser::Model;
use std::sync::{Mutex, OnceLock};

const GGUF_PATH: &str = "include/Qwen3-0.6B-Q4_K_M/Qwen3-0.6B-Q4_K_M.gguf";
const TOKENIZER_PATH: &str = "include/Qwen3-0.6B-Q4_K_M/tokenizer.json";

/// Shared model instance — load once, reuse across all tests to avoid
/// paying 380MB weight load + inference setup multiple times.
static MODEL: OnceLock<Mutex<Model>> = OnceLock::new();

fn get_model() -> std::sync::MutexGuard<'static, Model> {
    MODEL
        .get_or_init(|| {
            let gguf_bytes = std::fs::read(GGUF_PATH)
                .unwrap_or_else(|e| panic!("read GGUF at {GGUF_PATH}: {e}"));
            let tokenizer_bytes = std::fs::read(TOKENIZER_PATH)
                .unwrap_or_else(|e| panic!("read tokenizer at {TOKENIZER_PATH}: {e}"));
            let m = Model::load_from_bytes(&tokenizer_bytes, &gguf_bytes)
                .expect("load_from_bytes must succeed with real Qwen3-0.6B model");
            Mutex::new(m)
        })
        .lock()
        .expect("model mutex poisoned")
}

/// Slow: loads a real Qwen3-0.6B model. Skip by default, run with
/// `cargo test -p parser --features llm --test parse_integration -- --ignored --nocapture`.
#[test]
#[ignore = "slow — loads real Qwen3-0.6B model"]
fn parse_produces_384_dim_embedding() {
    let mut model = get_model();
    let vec = model.parse("math tutoring tomorrow", Some(16))
        .expect("parse() must succeed on safe input");
    assert_eq!(vec.len(), 384, "expected 384-dim, got {}", vec.len());
}

#[test]
#[ignore = "slow — loads real Qwen3-0.6B model"]
fn parse_output_is_l2_normalized() {
    let mut model = get_model();
    let vec = model.parse("math tutoring tomorrow", Some(16))
        .expect("parse() must succeed on safe input");
    let l2_sq: f32 = vec.iter().map(|&v| v * v).sum();
    let l2 = l2_sq.sqrt();
    assert!(
        (l2 - 1.0).abs() < 1e-4,
        "L2 norm expected ~1.0, got {l2}"
    );
}

#[test]
#[ignore = "slow — loads real Qwen3-0.6B model"]
fn parse_is_deterministic_on_safe_input() {
    let mut model = get_model();
    let v1 = model.parse("math tutoring tomorrow", Some(16))
        .expect("first parse must succeed");
    let v2 = model.parse("math tutoring tomorrow", Some(16))
        .expect("second parse must succeed");
    assert_eq!(v1, v2, "same input must produce identical embedding");
}

/// TKT-106a: verify parse_stage_raw (LLM-only, no PII/safety/vector) produces
/// output. This is the minimal end-to-end inference check: raw text in, JSON
/// envelope out, nothing else touched.
///
/// Uses `parse_stage_raw_native` — the `#[wasm_bindgen]` shim panics on
/// non-wasm targets, so this native wrapper exercises the exact same
/// `parse_filtered_inner` logic without the JS boundary.
#[test]
#[ignore = "slow — loads real Qwen3-0.6B model"]
fn parse_stage_raw_produces_json_output() {
    let mut model = get_model();
    let result = model
        .parse_stage_raw_native("math tutoring tomorrow at 10am", Some(64))
        .expect("parse_stage_raw_native must succeed on safe input");
    assert!(
        !result.is_empty(),
        "parse_stage_raw must produce non-empty output"
    );
    // The output should be valid JSON (the envelope).
    let parsed: serde_json::Value = serde_json::from_str(&result)
        .unwrap_or_else(|e| panic!("output must be valid JSON, got error: {e}\nRaw output: {result}"));
    assert!(
        parsed.is_object(),
        "output must be a JSON object, got: {parsed}"
    );
    println!("[parse_stage_raw] output: {result}");
}
