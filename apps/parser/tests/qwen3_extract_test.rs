//! Qwen3-0.6B extraction quality validation (TKT-106a follow-up, 2026-09-18).
//!
//! `llm`-only (`#![cfg(feature = "llm")]` below): drives candle directly, so
//! the DEFAULT `cargo test -p parser` skips this file entirely
//! (offline/fast).
//!
//! Stripped-down copy of the upstream quant-qwen3 m.rs inference engine,
//! adapted to a native test. Uses the REAL parser.rs SYSTEM_PROMPT and
//! JSON extraction logic. No wasm-bindgen, no JS boundary.
//!
//! Run explicitly (slow — ~380MB weights, CPU inference):
//!   cargo test -p parser --features llm --test qwen3_extract_test -- --ignored --nocapture
#![cfg(feature = "llm")]

use std::io::Cursor;
use std::sync::{Mutex, OnceLock};

use candle_core::CudaDevice;
use candle_core::{DType, Device, Tensor, quantized::gguf_file};
use candle_transformers::generation::LogitsProcessor;
use candle_transformers::models::quantized_qwen3::ModelWeights as QuantizedQwen3;
use tokenizers::Tokenizer;

// Reuse the parser crate's actual types + extraction helpers
use parser::parser::{ParsedEnvelope, SYSTEM_PROMPT, extract_json_object, parse_envelope_json};

/// Native-only model bytes via include_bytes! (same paths as parser.rs).
static QWEN_GGUF_BYTES: &[u8] = include_bytes!(concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/include/Qwen3-0.6B-Q4_K_M/Qwen3-0.6B-Q4_K_M.gguf"
));
static QWEN_GGUF_TOKENIZER: &[u8] = include_bytes!(concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/include/Qwen3-0.6B-Q4_K_M/tokenizer.json"
));

/// Model — mirrors upstream quant-qwen3 m.rs.
struct Model {
    model: QuantizedQwen3,
    tokenizer: Tokenizer,
    logits_processor: LogitsProcessor,
    repeat_penalty: f32,
    repeat_last_n: usize,
    eos_token: u32,
    device: Device,
    /// Actual token IDs that are in the KV cache.
    kv_tokens: Vec<u32>,
    /// Tokens generated during the current assistant turn.
    current_gen_tokens: Vec<u32>,
    /// Accumulator for current assistant response text during generation.
    current_response: String,
}

static MODEL: OnceLock<Mutex<Model>> = OnceLock::new();

impl Model {
    /// Load the model — mirrors upstream `Model::load`.
    fn load() -> Result<Self, String> {
        let device = Device::cuda_if_available(0).unwrap_or(Device::Cpu);

        eprintln!("[qwen3-extract] Loading tokenizer...");
        let tokenizer = Tokenizer::from_bytes(QWEN_GGUF_TOKENIZER).map_err(|e| e.to_string())?;

        let eos_token = tokenizer
            .get_vocab(true)
            .get("<|endoftext|>")
            .copied()
            .or_else(|| tokenizer.get_vocab(true).get("<|im_end|>").copied())
            .unwrap_or(0);

        eprintln!(
            "[qwen3-extract] Reading GGUF weights ({} bytes)...",
            QWEN_GGUF_BYTES.len()
        );
        let mut cursor = Cursor::new(QWEN_GGUF_BYTES);
        let content = gguf_file::Content::read(&mut cursor)
            .map_err(|e| format!("Failed to read GGUF: {e}"))?;

        eprintln!("[qwen3-extract] Loading quantized Qwen3 weights...");
        let model =
            QuantizedQwen3::from_gguf(content, &mut cursor, &device).map_err(|e| e.to_string())?;

        eprintln!("[qwen3-extract] Model loaded. Starting inference.");

        Ok(Self {
            model,
            tokenizer,
            logits_processor: LogitsProcessor::new(42, None, None),
            repeat_penalty: 1.0,
            repeat_last_n: 64,
            eos_token,
            device,
            kv_tokens: Vec::new(),
            current_gen_tokens: Vec::new(),
            current_response: String::new(),
        })
    }

    /// Process prompt tokens and return the first generated token text + id.
    /// Mirrors upstream `process_prompt`.
    fn process_prompt(
        &mut self,
        tokens: &[u32],
        start_pos: usize,
    ) -> Result<(String, u32), String> {
        let input = Tensor::new(tokens, &self.device)
            .map_err(|e| e.to_string())?
            .unsqueeze(0)
            .map_err(|e| e.to_string())?;

        let mut logits = self
            .model
            .forward(&input, start_pos)
            .map_err(|e| e.to_string())?
            .squeeze(0)
            .map_err(|e| e.to_string())?
            .to_dtype(DType::F32)
            .map_err(|e| e.to_string())?;

        let all_context: Vec<u32> = self
            .kv_tokens
            .iter()
            .chain(tokens.iter())
            .copied()
            .collect();

        if self.repeat_penalty != 1.0 {
            let start_at = all_context.len().saturating_sub(self.repeat_last_n);
            logits = candle_transformers::utils::apply_repeat_penalty(
                &logits,
                self.repeat_penalty,
                &all_context[start_at..],
            )
            .map_err(|e| e.to_string())?;
        }

        let next_token = self
            .logits_processor
            .sample(&logits)
            .map_err(|e| e.to_string())?;

        let token_str = self
            .tokenizer
            .decode(&[next_token], false)
            .unwrap_or_default();

        Ok((token_str, next_token))
    }

    /// Process a single token during generation — mirrors upstream `process_generation`.
    fn process_generation(&mut self, token_to_process: u32) -> Result<String, String> {
        let input = Tensor::new(&[token_to_process], &self.device)
            .map_err(|e| e.to_string())?
            .unsqueeze(0)
            .map_err(|e| e.to_string())?;

        let pos = self.kv_tokens.len();

        let logits = self.model.forward(&input, pos).map_err(|e| e.to_string())?;

        self.kv_tokens.push(token_to_process);

        let mut logits = logits
            .squeeze(0)
            .map_err(|e| e.to_string())?
            .to_dtype(DType::F32)
            .map_err(|e| e.to_string())?;

        if self.repeat_penalty != 1.0 {
            let start_at = self.kv_tokens.len().saturating_sub(self.repeat_last_n);
            logits = candle_transformers::utils::apply_repeat_penalty(
                &logits,
                self.repeat_penalty,
                &self.kv_tokens[start_at..],
            )
            .map_err(|e| e.to_string())?;
        }

        let next_token = self
            .logits_processor
            .sample(&logits)
            .map_err(|e| e.to_string())?;

        self.current_gen_tokens.push(next_token);

        let token_str = self
            .tokenizer
            .decode(&[next_token], false)
            .unwrap_or_default();

        Ok(token_str)
    }

    /// Send a user message and generate — mirrors upstream `chat` + generation loop.
    /// Uses the REAL parser SYSTEM_PROMPT in ChatML format. Returns the full generated text.
    fn chat(&mut self, user_message: &str, max_tokens: usize) -> Result<String, String> {
        // Clear KV cache for new conversation (single-turn design, matches parser.rs)
        self.model.clear_kv_cache();
        self.kv_tokens.clear();
        self.current_gen_tokens.clear();
        self.current_response.clear();

        // Build ChatML prompt with the REAL parser SYSTEM_PROMPT, no thinking
        let prompt = format!(
            "<|im_start|>system\n{}<|im_end|>\n<|im_start|>user\n{}<|im_end|>\n<|im_start|>assistant\n",
            SYSTEM_PROMPT.trim(),
            user_message
        );

        // Tokenize full prompt
        let tokens = self
            .tokenizer
            .encode(prompt.as_str(), true)
            .map_err(|e| e.to_string())?
            .get_ids()
            .to_vec();

        eprintln!("  [prompt tokens = {}]", tokens.len());

        if tokens.is_empty() {
            return Err("prompt tokenized to zero tokens".to_string());
        }

        // Process prompt and get first generated token
        let (text, first_gen_token) = self.process_prompt(&tokens, 0)?;

        self.kv_tokens.extend_from_slice(&tokens);
        self.current_gen_tokens.push(first_gen_token);
        self.current_response.push_str(&text);

        // Generate remaining tokens — stream to stderr
        for i in 1..max_tokens {
            let last_token = *self.current_gen_tokens.last().unwrap();
            if last_token == self.eos_token {
                break;
            }
            let piece = self.process_generation(last_token)?;
            eprint!("{piece}");
            self.current_response.push_str(&piece);
            if (i + 1) % 10 == 0 {
                eprintln!("  [generated {} tokens]", i + 1);
            }
        }
        eprintln!();

        Ok(self.current_response.clone())
    }
}

fn get_model() -> std::sync::MutexGuard<'static, Model> {
    MODEL
        .get_or_init(|| Mutex::new(Model::load().expect("failed to load Qwen3 model")))
        .lock()
        .expect("model mutex poisoned")
}

#[test]
#[ignore = "slow — loads real Qwen3-0.6B model for extraction quality validation"]
fn qwen3_extract_quality_test() {
    eprintln!("════════════════════════════════════════════════════════════");
    eprintln!("  Qwen3-0.6B Extraction Quality Validation");
    eprintln!("════════════════════════════════════════════════════════════");

    let mut model = get_model();

    let inputs = [
        "I need math tutoring for my 10th grader this Saturday morning",
        "Looking for a Spanish language tutor, native speaker preferred, weekends",
        "Urgent: need a medical practitioner for a quick consultation today",
    ];

    for (idx, input) in inputs.iter().enumerate() {
        eprintln!("═══════ Input {}: {input} ═══════", idx + 1);

        let start = std::time::Instant::now();
        let raw = model.chat(input, 256).expect("chat failed");
        let elapsed = start.elapsed();

        let raw_trimmed = raw.trim().to_string();

        println!("--- Input {} ---", idx + 1);
        println!("  raw output (first 200 chars): {:.200}", raw_trimmed);
        println!("  elapsed: {:?}", elapsed);

        let json_result = extract_json_object(&raw_trimmed);

        match json_result {
            Ok(json) => match parse_envelope_json(&json) {
                Ok(env) => {
                    println!("  extracted envelope: OK");
                    let canonical = serde_json::to_string(&env).unwrap();
                    println!("  canonical JSON: {canonical}");

                    let mut correct = 0;
                    let mut wrong = 0;
                    let mut fields_checked = 0;

                    let checks: Vec<(&str, &Option<String>, &str)> = vec![
                        (
                            "serviceType",
                            &env.service_type,
                            match idx {
                                0 => "tutoring",
                                1 => "tutoring",
                                2 => "medical",
                                _ => "",
                            },
                        ),
                        (
                            "subject",
                            &env.subject,
                            match idx {
                                0 => "math",
                                1 => "Spanish",
                                2 => "",
                                _ => "",
                            },
                        ),
                        (
                            "time",
                            &env.time,
                            match idx {
                                0 => "Saturday morning",
                                1 => "weekends",
                                2 => "today",
                                _ => "",
                            },
                        ),
                        (
                            "language",
                            &env.language,
                            match idx {
                                0 => "",
                                1 => "Spanish",
                                2 => "",
                                _ => "",
                            },
                        ),
                        (
                            "audience",
                            &env.audience,
                            match idx {
                                0 => "10th grader",
                                1 => "",
                                2 => "",
                                _ => "",
                            },
                        ),
                        (
                            "urgency",
                            &env.urgency,
                            match idx {
                                0 => "",
                                1 => "",
                                2 => "urgent",
                                _ => "",
                            },
                        ),
                    ];

                    for (name, got, expected) in &checks {
                        fields_checked += 1;
                        if expected.is_empty() {
                            println!("    {name}: {got:?} (no expected value)");
                        } else if got.as_deref() == Some(expected) {
                            correct += 1;
                            println!("    {name}: {got:?} ✓");
                        } else {
                            wrong += 1;
                            println!("    {name}: {got:?} ✗ (expected: {expected})");
                        }
                    }

                    if let Some(prefs) = &env.preferences {
                        println!("  preferences present: true");
                        if prefs.native_speaker == Some(true) && idx == 1 {
                            correct += 1;
                            println!("    nativeSpeaker: true ✓");
                        } else if idx == 1 {
                            wrong += 1;
                            println!("    nativeSpeaker: {:?} ✗", prefs.native_speaker);
                        }
                        if prefs.available_on_weekends == Some(true) && (idx == 0 || idx == 1) {
                            correct += 1;
                            println!("    availableOnWeekends: true ✓");
                        } else if idx == 0 || idx == 1 {
                            wrong += 1;
                            println!(
                                "    availableOnWeekends: {:?} ✗",
                                prefs.available_on_weekends
                            );
                        }
                        if prefs.medical_practitioner == Some(true) && idx == 2 {
                            correct += 1;
                            println!("    medicalPractitioner: true ✓");
                        } else if idx == 2 {
                            wrong += 1;
                            println!(
                                "    medicalPractitioner: {:?} ✗",
                                prefs.medical_practitioner
                            );
                        }
                        fields_checked += 3;
                    } else {
                        println!("  preferences present: null");
                        fields_checked += 1;
                    }

                    println!(
                        "  semantic accuracy: {}/{} fields correct",
                        correct, fields_checked
                    );
                }
                Err(e) => {
                    println!("  envelope parse FAILED: {e}");
                }
            },
            Err(e) => {
                println!("  JSON extraction FAILED: {e}");
            }
        }
        println!();
    }

    eprintln!("════════════════════════════════════════════════════════════");
    eprintln!("  QWEN3-0.6B EXTRACTION TEST COMPLETE");
    eprintln!("════════════════════════════════════════════════════════════");
    eprintln!("[System prompt: {} chars]", SYSTEM_PROMPT.len());
    eprintln!("[enable_thinking: false]");
    eprintln!("[max_tokens: 64]");
}
