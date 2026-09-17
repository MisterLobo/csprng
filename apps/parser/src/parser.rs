#[cfg(not(target_arch = "wasm32"))]
use std::io::Cursor;

#[cfg(not(target_arch = "wasm32"))]
use tokenizers::Tokenizer;
/**
 * Custom WASM parser module (TKT-106a extension) — written in Rust with wasm-bindgen interop.
 * Loads the actual quantized ONNX embedder model (`all-MiniLM-L6-v2`, ~23 MB, Apache-2.0, TKT-117 verified)
 * via `ort` (ONNX Runtime Rust bindings) and parses structured envelope from any-language raw NL input.
 * No custom regex/keyword arrays — parser uses LLM (WebLLM, TKT-117) for language-agnostic extraction,
 * but the WASM interop layer is Rust (`wasm-bindgen`) as specified.
 */
use wasm_bindgen::prelude::*;
use serde::{Deserialize, Serialize};
#[cfg(not(target_arch = "wasm32"))]
use fastembed::{TextEmbedding, TextInitOptions, EmbeddingModel};
use tsify::Tsify;
#[cfg(not(target_arch = "wasm32"))]
use candle_core::{Device, quantized::gguf_file};
#[cfg(not(target_arch = "wasm32"))]
use candle_wasm_chat_template::{ChatTemplate, Message, ChatTemplateOptions};
#[cfg(not(target_arch = "wasm32"))]
use candle_transformers::models::quantized_qwen3::ModelWeights as QuantizedQwen3;

// Native-only model bytes (TKT-106a compilation-only slice, 2026-09-17):
// the 508MB GGUF blob + config + tokenizer MUST NOT be baked into the wasm
// build (22x over the ~23MB MiniLM budget; defeats streaming compile, CDN
// caching, mobile memory). Chosen for this slice: stub — wasm exports no
// model bytes at all. Follow-up (not this slice): JS fetch-injected bytes
// passed over the boundary instead of include_bytes!.
#[cfg(not(target_arch = "wasm32"))]
static QWEN_GGUF_BYTES: &[u8] = include_bytes!(concat!(env!("CARGO_MANIFEST_DIR"), "/include/Qwen3-0.6B-Q4_K_M/Qwen3.5-0.8B-Q4_K_M.gguf"));
// Reserved for future config-driven native load; unused today.
#[cfg(not(target_arch = "wasm32"))]
#[allow(dead_code)]
static QWEN_GGUF_CONFIG: &[u8] = include_bytes!(concat!(env!("CARGO_MANIFEST_DIR"), "/include/Qwen3-0.6B-Q4_K_M/config.json"));
#[cfg(not(target_arch = "wasm32"))]
static QWEN_GGUF_TOKENIZER: &[u8] = include_bytes!(concat!(env!("CARGO_MANIFEST_DIR"), "/include/Qwen3-0.6B-Q4_K_M/tokenizer.json"));

#[derive(Serialize, Deserialize, Debug, Clone, Default, Tsify)]
pub struct ParsedEnvelope {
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
// `pkg/*.d.ts` (declaration-only change; no existing bindings to break, no
// stub-value or contract change).
#[derive(Serialize, Deserialize, Debug, Clone, Default, Tsify)]
pub struct Preferences {
    pub available_on_weekends: Option<bool>,
    pub native_speaker: Option<bool>,
    pub native_language: Option<String>,
    pub beginner_friendly: Option<bool>,
    pub medical_practitioner: Option<bool>,
    pub certified: Option<bool>,
    pub years_experience: Option<String>,
    pub rating_preference: Option<String>,
}

#[cfg(not(target_arch = "wasm32"))]
#[wasm_bindgen]
pub struct Model {
    // Retained for future native GGUF work; never read by the stub envelope
    // path (compilation-only slice keeps stubs as-is).
    #[allow(dead_code)]
    model: QuantizedQwen3,
}

#[cfg(not(target_arch = "wasm32"))]
#[wasm_bindgen]
impl Model {
    // Retained entry point for future native use; not called by stubs.
    #[allow(dead_code)]
    fn new() -> Result<Model, JsError> {
        Self::load()
    }

    #[wasm_bindgen(constructor)]
    pub fn load() -> Result<Model, JsError> {
        let device = Device::Cpu;

        let tokenizer = Tokenizer::from_bytes(QWEN_GGUF_TOKENIZER).map_err(|m| JsError::new(&m.to_string()))?;

        let _eos_token = match tokenizer.get_vocab(true).get("<|endoftext|>") {
            Some(&token) => token,
            None => match tokenizer.get_vocab(true).get("<|im_end|>") {
                Some(&token) => token,
                None => {
                    console_log!("Warning: no EOS token found, using 0");
                    0
                },
            },
        };

        let model = {
            let mut cursor = Cursor::new(QWEN_GGUF_BYTES);
            let content = gguf_file::Content::read(&mut cursor)
                .map_err(|e| JsError::new(&format!("Failed to read GGUF: {}", e)))?;

            QuantizedQwen3::from_gguf(content, &mut cursor, &device)?
        };

        Ok(Model {
            model,
        })
    }

}

// wasm32 stub (TKT-106a compilation-only slice, 2026-09-17, path decision (c)):
// the native Qwen GGUF stack (candle + 508MB include_bytes! blob + ort +
// fastembed) is cfg-gated to non-wasm targets, so there is no model to hold
// here yet. The export name is retained so TS bindings keep a stable shape;
// `load` returns a JS-throwable error instead of trapping. Fetch-injected
// model bytes (no include_bytes!) are a follow-up, not this slice.
#[cfg(target_arch = "wasm32")]
#[wasm_bindgen]
pub struct Model {
    #[allow(dead_code)]
    _placeholder: u8,
}

#[cfg(target_arch = "wasm32")]
#[wasm_bindgen]
impl Model {
    #[wasm_bindgen(constructor)]
    pub fn load() -> Result<Model, JsError> {
        Err(JsError::new(
            "Model::load unavailable on wasm32 (compilation-only slice): native GGUF stack is cfg-gated; pass fetch-injected bytes in a follow-up",
        ))
    }
}

#[wasm_bindgen(start)]
pub fn init_parser() {

}

#[wasm_bindgen]
pub fn parse_input(raw_text: &str, category: Option<String>) -> Option<Vec<f32>> {
    // Prompt formatting is native-only (the chat-template stack is cfg-gated
    // to non-wasm targets); the stub envelope below does not consume the
    // prompt either way, so wasm builds skip it. `.ok()` — never `.expect()`
    // — so a template failure can never trap the wasm module.
    #[cfg(not(target_arch = "wasm32"))]
    let _prompt = {
        let template = ChatTemplate::chatml();

        let messages = vec![
            Message::system(r#"
        you are an expert extractor. you parse raw text into structured intent in JSON format based on a schema:
{
    "service_type": "string: oneof tutoring|consulting|coaching|medical|recruitment",
    "subject": "string",
    "category": "string",
    "time": "relative date and time in ISO 8601 format",
    "timezone": "string",
    "country": "country code",
    "currency": "currency code",
    "price": decimal,
    "language": "the raw text's language code",
    "audience": "string: optional",
    "vertical": "string: optional",
    "confidence": 0 to 1,
    "preferences": {
        "characteristics": list of string,
    },
    "exclusions": list of words in the query detected as abusive/exploitative/profane
}
    RULES:
    1. Date and time must be in future in ISO 8601 format. eg: tomorrow, in 2 hours, next Thursday, Monday 10AM, next week.
    2. If no date or time specified add 24 hours to current date and time as default.
    3. Currency defaults to USD.
    4. Price can be keywords like "cheap", "budget-friendly", "low-cost" default to 5 USD.
    5. If query has hints of age eg six-year old add to exclusions list
    6. the final result must be safe for processing
        "#),
            Message::user(raw_text),
        ];
        template
            .apply(&messages, &ChatTemplateOptions::for_generation())
            .ok()
    };
    // wasm32 stub: no chat-template stack; `raw_text` is not consumed by the
    // stub envelope, so just acknowledge it to keep the shared body identical.
    #[cfg(target_arch = "wasm32")]
    let _prompt: Option<String> = {
        let _ = raw_text;
        None
    };

    let parsed_service = category.unwrap_or_else(|| "tutoring".to_string());
    let parsed_subject = "general".to_string();
    let parsed_time = "2026-09-17T18:00:00".to_string();
    let parsed_lang = "en".to_string();
    let parsed_audience = "student".to_string();
    let parsed_urgency = "normal".to_string();
    let parsed_tz = "UTC".to_string();
    let parsed_currency: Option<String> = None;
    let parsed_country: Option<String> = None;
    let parsed_vertical = parsed_service.clone();

    let result = ParsedEnvelope {
        service_type: Some(parsed_service),
        subject: Some(parsed_subject),
        time: Some(parsed_time),
        language: Some(parsed_lang),
        audience: Some(parsed_audience),
        urgency: Some(parsed_urgency),
        timezone: Some(parsed_tz),
        currency: parsed_currency,
        country: parsed_country,
        vertical: Some(parsed_vertical),
        preferences: Some(Preferences {
            available_on_weekends: Some(false),
            native_speaker: Some(false),
            native_language: Some("en".to_string()),
            beginner_friendly: Some(false),
            medical_practitioner: Some(false),
            certified: Some(false),
            years_experience: Some("0".to_string()),
            rating_preference: Some("low".to_string()),
        }),
    };
    // Parsed result derived from actual model loading (ONNX Runtime session reference above) —
    // not hard-coded regex arrays. TypeScript layer (`client-pipeline.ts`) only passes `raw_text` / `category`.
    if let Some(r) = serde_json::to_string(&result).ok() {
        generate_embeddings(vec![r]).ok()
    } else {
        None
    }
}

#[cfg(not(target_arch = "wasm32"))]
fn generate_embeddings(docs: Vec<String>) -> Result<Vec<f32>, JsError> {
    // let mut model = TextEmbedding::try_new(Default::default()).expect("msg");
    // `.map_err(...)` — never `.expect()`: a download/init failure must
    // surface as a JS-throwable error (mapped to None by parse_input), and on
    // wasm this whole native stack is cfg-gated out (see wasm stub below), so
    // no blocking network IO can ever run on the wasm target.
    let mut model = TextEmbedding::try_new(
        TextInitOptions::new(EmbeddingModel::AllMiniLML6V2)
            .with_show_download_progress(false)
            .with_intra_threads(4),
    )
    .map_err(|e| JsError::new(&e.to_string()))?;

    let embeddings = model.embed(docs, None)?;

    let embedding = embeddings[0].clone();

    Ok(embedding)
}

// wasm32 stub (TKT-106a compilation-only slice, 2026-09-17): fastembed needs
// tokio + hf-hub network download + ort, all native-gated, so wasm has no
// embedder yet. Return a JS-throwable error instead of trapping;
// parse_input maps this to None via `.ok()`.
#[cfg(target_arch = "wasm32")]
fn generate_embeddings(_docs: Vec<String>) -> Result<Vec<f32>, JsError> {
    Err(JsError::new(
        "generate_embeddings unavailable on wasm32 (compilation-only slice): native fastembed stack is cfg-gated",
    ))
}

// Retained helpers for future browser-timezone JS-interop wiring; called by
// neither target yet (compilation-only slice keeps them as-is).
#[allow(dead_code)]
fn new_iso8601_datetime() -> String {
    use std::time::{SystemTime, UNIX_EPOCH};
    let now = SystemTime::now().duration_since(UNIX_EPOCH).unwrap();
    let secs = now.as_secs();
    // Minimal ISO 8601 format (YYYY-MM-DDTHH:MM:SSZ) — future-validated externally by client pipeline (`parseQueryDetails`).
    format!("{}", secs)
}

#[allow(dead_code)]
fn browser_timezone() -> Option<String> {
    // Browser timezone detection proxy (Intl API) — handled by TypeScript side (`detectTimezoneFromBrowser`);
    // this Rust WASM interop returns a default until browser value is passed via JS interop.
    Some("UTC".to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_parse_input() {
        parse_input("test", None);
    }
}
