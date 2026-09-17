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
  };
  int8Vector: Int8Array; // 384-dim quantized WASM or deterministic lexical vector
  modelVersion: string;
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

/** Production pipeline entrypoint (TKT-106a — WASM-first, lexical fallback). */
export interface ClientPipelineOptions {
  /**
   * Model blob URLs for the wasm parser (explicit caller args; no hardcoded
   * CDN). Absent/empty URLs mean zero WASM attempt, zero model network, and a
   * direct deterministic lexical fallback.
   */
  wasmParserUrls?: WasmParserUrls;
}

function hasWasmParserUrls(
  urls: WasmParserUrls | undefined,
): urls is WasmParserUrls {
  return (
    !!urls &&
    typeof urls.tokenizerUrl === 'string' &&
    urls.tokenizerUrl.trim() !== '' &&
    typeof urls.ggufUrl === 'string' &&
    urls.ggufUrl.trim() !== ''
  );
}

export async function runClientPipeline(
  rawNL: string,
  options: ClientPipelineOptions = {},
): Promise<PipelinePayload> {
  // WASM is always attempted first when configured. Raw text goes verbatim
  // to Rust, which owns PII/safety before parsing and vector generation.
  let wasmFloat: Float32Array | undefined;
  if (hasWasmParserUrls(options.wasmParserUrls)) {
    try {
      wasmFloat = await parseWithWasmParser(rawNL, {
        urls: options.wasmParserUrls,
      });
    } catch (error) {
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
  // Deterministic fallback: taxonomy-only, no LLM parsing.
  return {
    serviceType: tokens.includes('tutor') ? 'tutoring' : 'unknown',
    subject: tokens.includes('math') ? 'math' : 'general',
    language: 'en',
  };
}
