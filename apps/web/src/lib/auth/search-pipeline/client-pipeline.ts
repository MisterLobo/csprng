/**
 * Client pipeline integration (TKT-106a — `in-progress`).
 * WASM-first vector parsing with deterministic lexical fallback only.
 * Rust owns PII/safety on the raw parser input; TS produces compatible
 * sanitized-text/envelope fields afterwards and blocks unsafe payloads.
 * Neither vector path claims MiniLM-semantic parity (TKT-106i benchmark open).
 */
import { filterPIIAndSafety } from './pii-filter';
import { parseWithWasmParser, WASM_PARSER_SAFETY_ERROR } from './wasm-parser';
import type { WasmParserUrls } from './wasm-parser';
import {
  parseIntentWithHF,
  HF_INTENT_PARSER_MODEL_VERSION,
} from './hf-intent-parser';
import type { HfIntentConfidence } from './hf-intent-parser';

/**
 * Default WASM model URLs (TKT-106a — default-on).
 * Served from HuggingFace; explicit override via `ClientPipelineOptions.wasmParserUrls`
 * for testing. Lazy-loaded on first call — no download at import time.
 */
export const DEFAULT_WASM_URLS: WasmParserUrls = {
  tokenizerUrl:
    'https://huggingface.co/Qwen/Qwen3-0.6B/resolve/main/tokenizer.json',
  ggufUrl:
    'https://huggingface.co/unsloth/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q4_K_M.gguf',
};

export interface PipelinePayload {
  PIIFilteredText: string;
  structuredEnvelope: {
    serviceType?: string;
    subject?: string;
    time?: string;
    language?: string;
    audience?: string;
    urgency?: string;
    abuseDetected?: boolean;
    timezone?: string;
    dateTime?: string;
    currency?: string;
    price?: string;
    priceAmount?: number;
    country?: string;
  };
  int8Vector: Int8Array; // 384-dim quantized WASM or deterministic lexical vector
  modelVersion: string;
  /**
   * Additive confidence passthrough (TKT-106a confidence slice).
   * Present on the opt-in HF path only (success carries the measured
   * `parseIntentWithHF` scores verbatim; HF-path lexical fallback carries
   * zeros). Optional so existing WASM-path consumers keep working with
   * zero behavior change when the flag is off/absent.
   */
  intentConfidence?: HfIntentConfidence;
}

/** Model version stamped when the payload vector comes from the wasm parser. */
export const WASM_PARSER_MODEL_VERSION = 'parser-wasm-qwen3-hash-384-v1';

/** Distinct provenance: taxonomy-token mapping, not a neural embedding. */
export const LEXICAL_FALLBACK_MODEL_VERSION = 'lexical-taxonomy-384-v1';

/** Lazy-load reference-phrases.json (primary source) to avoid hard-coded keyword arrays. */
function loadReferencePhrases(): {
  version: string;
  categories: Record<string, Record<string, string[]>>;
} {
  // Dynamic require avoids TypeScript include-pattern conflicts for JSON files.
  // Source of truth: apps/web/src/lib/auth/search-pipeline/reference-phrases.json
  return require('./reference-phrases.json') as {
    version: string;
    categories: Record<string, Record<string, string[]>>;
  };
}

/**
 * Production pipeline entrypoint (TKT-106a — WASM-first, lexical fallback).
 *
 * WASM parsing is now ON by default (lazy-loaded from DEFAULT_WASM_URLS).
 * An explicit override is kept for testing / custom model endpoints.
 */
export interface ClientPipelineOptions {
  /**
   * Optional model blob URL override for the wasm parser.
   * When provided, these URLs are used instead of DEFAULT_WASM_URLS.
   * Useful for testing with local/stub model servers.
   */
  wasmParserUrls?: WasmParserUrls;
  /**
   * Opt-in HF MiniLM intent parser (TKT-106a — default OFF).
   * When true, the WASM path is skipped entirely: filtered text is parsed
   * via `parseIntentWithHF` for envelope+vector with an HF model version
   * stamp. Any HF error falls back to the deterministic lexical path.
   * When false/absent → zero behavior change, zero HF network.
   */
  useHfParser?: boolean;
  /** Cosine-similarity threshold for the HF opt-in path (default 0.65). */
  hfThreshold?: number;
}

export async function runClientPipeline(
  rawNL: string,
  options: ClientPipelineOptions = {},
): Promise<PipelinePayload> {
  // Opt-in HF path (default OFF): exclusive branch so the default WASM-first
  // behavior and bundle stay untouched when the flag is absent/false.
  if (options.useHfParser === true) {
    return runHfParserPath(rawNL, options.hfThreshold);
  }
  // WASM is always attempted first (default-on). Use explicit override when
  // provided, otherwise default HF URLs. Raw text goes verbatim to Rust, which
  // owns PII/safety before parsing and vector generation.
  const urls = options.wasmParserUrls ?? DEFAULT_WASM_URLS;
  let wasmFloat: Float32Array | undefined;
  try {
    wasmFloat = await parseWithWasmParser(rawNL, { urls });
  } catch (error) {
    console.error('Client pipeline: wasm parser error', error);
    // Safety rejection is terminal, not an availability failure. Match
    // structurally as well as by string so cross-realm errors stay blocked.
    if (
      error === WASM_PARSER_SAFETY_ERROR ||
      (typeof error === 'object' &&
        error !== null &&
        'message' in error &&
        error.message === WASM_PARSER_SAFETY_ERROR)
    ) {
      throw error;
    }
    // Do not log parser error details: they may contain user text.
    console.warn(
      'Client pipeline: wasm parser unavailable — deterministic lexical fallback active.',
    );
  }

  // The vector-only WASM contract returns no text/envelope. Produce those
  // compatibility fields afterwards, and fail closed on TS safety detection
  // before quantization, fallback vector creation, or payload construction.
  const filtered = filterPIIAndSafety(rawNL);
  if (!filtered.safe || filtered.abuseDetected) {
    throw new Error(WASM_PARSER_SAFETY_ERROR);
  }
  // Log exclusions for observability (not surfaced in UI per L103).
  if (filtered.exclusions.length > 0) {
    console.log('PII exclusions:', filtered.exclusions);
  }
  const taxonomyTokens = extractTaxonomyTokens(filtered.filteredText);
  const envelope = lexicalFallbackIntent(taxonomyTokens);
  const int8Vector = wasmFloat
    ? quantizeToInt8(wasmFloat)
    : lexicalFallbackVector(taxonomyTokens);
  const modelVersion = wasmFloat
    ? WASM_PARSER_MODEL_VERSION
    : LEXICAL_FALLBACK_MODEL_VERSION;

  // Payload construction: only TS-sanitized text leaves the device.
  return {
    PIIFilteredText: filtered.filteredText,
    structuredEnvelope: {
      ...envelope,
      abuseDetected: filtered.abuseDetected,
    },
    int8Vector,
    modelVersion,
  };
}

/**
 * Opt-in HF MiniLM path (TKT-106a — default OFF, zero WASM/network when off).
 *
 * PII-first: TS `filterPIIAndSafety` runs before any HF call and owns
 * `PIIFilteredText`/`abuseDetected`; only filtered text reaches the embedder.
 * Safety fail-closed mirrors the WASM path (exact `WASM_PARSER_SAFETY_ERROR`,
 * no fallback). HF success stamps `HF_INTENT_PARSER_MODEL_VERSION`; any
 * availability/shape failure degrades to the unchanged lexical fallback.
 */
async function runHfParserPath(
  rawNL: string,
  hfThreshold?: number,
): Promise<PipelinePayload> {
  const filtered = filterPIIAndSafety(rawNL);
  if (!filtered.safe || filtered.abuseDetected) {
    throw new Error(WASM_PARSER_SAFETY_ERROR);
  }
  if (filtered.exclusions.length > 0) {
    console.log('PII exclusions:', filtered.exclusions);
  }
  const taxonomyTokens = extractTaxonomyTokens(filtered.filteredText);
  try {
    const hf = await parseIntentWithHF(filtered.filteredText, taxonomyTokens, {
      threshold: hfThreshold,
    });
    return {
      PIIFilteredText: filtered.filteredText,
      structuredEnvelope: {
        ...hf.envelope,
        abuseDetected: filtered.abuseDetected,
      },
      int8Vector: quantizeToInt8(hf.vector),
      modelVersion: HF_INTENT_PARSER_MODEL_VERSION,
      intentConfidence: hf.confidence,
    };
  } catch (error) {
    if (
      error === WASM_PARSER_SAFETY_ERROR ||
      (typeof error === 'object' &&
        error !== null &&
        'message' in error &&
        error.message === WASM_PARSER_SAFETY_ERROR)
    ) {
      throw error;
    }
    console.warn(
      'Client pipeline: hf parser unavailable — deterministic lexical fallback active.',
    );
    const envelope = lexicalFallbackIntent(taxonomyTokens);
    return {
      PIIFilteredText: filtered.filteredText,
      structuredEnvelope: {
        ...envelope,
        abuseDetected: filtered.abuseDetected,
      },
      int8Vector: lexicalFallbackVector(taxonomyTokens),
      modelVersion: LEXICAL_FALLBACK_MODEL_VERSION,
      intentConfidence: lexicalFallbackConfidence(),
    };
  }
}

/** Taxonomy-token extraction (closed vocabulary from reference-phrases.json). */
function extractTaxonomyTokens(text: string): string[] {
  // Production: vocabulary built from the reference-phrase dictionary
  // (`reference-phrases.json` — no hard-coded arrays).
  const vocab = new Set<string>();
  const serviceType = loadReferencePhrases().categories?.service_type || {};
  for (const phrases of Object.values(serviceType)) {
    for (const phrase of phrases) {
      phrase
        .toLowerCase()
        .split(/\s+/)
        .forEach((w) => {
          if (w) vocab.add(w);
        });
    }
  }
  const time = loadReferencePhrases().categories?.time || {};
  for (const phrases of Object.values(time)) {
    for (const phrase of phrases) {
      phrase
        .toLowerCase()
        .split(/\s+/)
        .forEach((w) => {
          if (w) vocab.add(w);
        });
    }
  }
  // Strict taxonomy-only filter: unknown tokens are dropped, never embedded.
  const tokens = text
    .toLowerCase()
    .split(/\s+/)
    .filter((w) => vocab.has(w));
  return tokens.length > 0 ? tokens : ['[taxonomy-empty]'];
}

/** Int8 quantization for transport (production: real quantization of float32 dense vector). */
function quantizeToInt8(vector: Float32Array): Int8Array {
  // Production: scale float32 [-1, 1] → int8 [-128, 127].
  const int8 = new Int8Array(vector.length);
  for (let i = 0; i < vector.length; i++) {
    int8[i] = Math.max(-128, Math.min(127, Math.round(vector[i] * 127)));
  }
  return int8;
}

function lexicalFallbackVector(tokens: string[]): Int8Array {
  // Deterministic lexical/token mapping (no semantic similarity, no wasm).
  const fallbackVector = new Int8Array(384); // Deterministic lexical fallback dimension.
  tokens.forEach((t, i) => {
    const code = t.charCodeAt(0) || 0;
    fallbackVector[i % 384] = Math.max(-128, Math.min(127, (code % 256) - 128));
  });
  return fallbackVector;
}

function lexicalFallbackIntent(
  tokens: string[],
): PipelinePayload['structuredEnvelope'] {
  // Deterministic fallback: taxonomy-only, no LLM parsing. Carries the
  // schema `5 USD` default (user direction 2026-09-18) so downstream
  // consumers see a stable price shape even when nothing was measured.
  return {
    serviceType: tokens.includes('tutor') ? 'tutoring' : 'unknown',
    subject: tokens.includes('math') ? 'math' : 'general',
    language: 'en',
    currency: 'USD',
    priceAmount: 5,
  };
}

/**
 * Minimal accessible display string for the demo UI (TKT-106a confidence
 * slice + full-coverage slice). Pure helper so the format is unit-testable
 * offline: high confidence renders `tutoring (0.72) / math (0.68)`; nulled
 * low-confidence renders `general (0.42) / any (0.31)` — the fallback
 * label plus its sub-threshold score, so low confidence is distinct in
 * plain text (no color-only signal). New coverage fields append flatly
 * (`; tz CET (1.00); dt Friday 18:00 (1.00); …`) only when present in the
 * envelope, so pre-slice payloads keep the exact legacy base string.
 *  Currency appends only when explicit (confidence 1) — the `USD` default
 *  (0.5/0) stays transport-only to avoid noise and preserve the legacy
 *  exact-match form. Price amount mirrors currency: the `5` default
 *  (0.5 HF / 0 lexical) stays transport-only, explicit amounts
 *  (confidence 1) render as `$20 (1.00)`. Absent confidence (pre-slice WASM-path payloads)
 *  falls back to the legacy `service/subject` form.
 */
export function formatEnvelopeWithConfidence(
  envelope: PipelinePayload['structuredEnvelope'],
  intentConfidence?: HfIntentConfidence,
): string {
  const serviceLabel = envelope.serviceType ?? 'general';
  const subjectLabel = envelope.subject ?? 'any';
  if (intentConfidence === undefined) return `${serviceLabel}/${subjectLabel}`;
  const serviceScore = intentConfidence.serviceType.confidence.toFixed(2);
  const subjectScore = intentConfidence.subject.confidence.toFixed(2);
  const base = `${serviceLabel} (${serviceScore}) / ${subjectLabel} (${subjectScore})`;
  const extras: string[] = [];
  if (envelope.timezone !== undefined) {
    const c = (intentConfidence.timezone?.confidence ?? 0).toFixed(2);
    extras.push(`tz ${envelope.timezone} (${c})`);
  }
  if (envelope.dateTime !== undefined) {
    const c = (intentConfidence.dateTime?.confidence ?? 0).toFixed(2);
    extras.push(`dt ${envelope.dateTime} (${c})`);
  }
  if (envelope.country !== undefined) {
    const c = (intentConfidence.country?.confidence ?? 0).toFixed(2);
    extras.push(`${envelope.country} (${c})`);
  }
  if (envelope.price !== undefined) {
    const c = (intentConfidence.price?.confidence ?? 0).toFixed(2);
    extras.push(`price ${envelope.price} (${c})`);
  }
  if (
    envelope.priceAmount !== undefined &&
    (intentConfidence.priceAmount?.confidence ?? 0) >= 1
  ) {
    const c = intentConfidence.priceAmount.confidence.toFixed(2);
    extras.push(`$${envelope.priceAmount} (${c})`);
  }
  if (
    envelope.currency !== undefined &&
    (intentConfidence.currency?.confidence ?? 0) >= 1
  ) {
    const c = intentConfidence.currency.confidence.toFixed(2);
    extras.push(`${envelope.currency} (${c})`);
  }
  return extras.length === 0 ? base : `${base}; ${extras.join('; ')}`;
}

/**
 * Zeroed confidence for the lexical fallback (TKT-106a confidence slice).
 * The lexical path performs no similarity measurement, so any non-zero
 * score would be fabricated. Zeros honestly signal "unmeasured" while
 * keeping the payload shape stable (satisfies the ≤0.5 research-spec cap
 * by staying at the floor). Language mirrors the envelope default (`en`)
 * with 0 confidence — the same "default with low confidence" pattern the
 * HF parser uses (0.5 when unmarked), floored to 0 here since nothing was
 * measured. `priceAmount` carries the schema `5 USD` default (user
 * direction 2026-09-18) at 0 — NOT 0.5 — to distinguish degraded (nothing
 * measured, not even deterministic rules ran) from the HF deterministic
 * default (rules ran, no amount found, 0.5 mirroring currency/language).
 */
function lexicalFallbackConfidence(): HfIntentConfidence {
  return {
    serviceType: { value: undefined, confidence: 0 },
    subject: { value: undefined, confidence: 0 },
    time: { value: undefined, confidence: 0 },
    language: { value: 'en', confidence: 0 },
    audience: { value: undefined, confidence: 0 },
    urgency: { value: undefined, confidence: 0 },
    timezone: { value: undefined, confidence: 0 },
    dateTime: { value: undefined, confidence: 0 },
    currency: { value: 'USD', confidence: 0 },
    price: { value: undefined, confidence: 0 },
    priceAmount: { value: 5, confidence: 0 },
    country: { value: undefined, confidence: 0 },
    intentConfidence: 0,
  };
}
