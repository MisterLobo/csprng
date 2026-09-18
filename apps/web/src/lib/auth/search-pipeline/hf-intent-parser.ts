/**
 * HF intent parser (TKT-106a frontend-dev slice, 2026-09-18).
 *
 * Opt-in MiniLM similarity + deterministic field extractors. PII-first:
 * takes already-PII-filtered text only (ADR-018 D2) — never raw NL, never
 * reaches the network except the HuggingFace model CDN on first load.
 * Safety is upstream-owned (`filterPIIAndSafety` in `client-pipeline.ts`);
 * this module performs NO safety screening and never overwrites
 * `abuseDetected` (caller owns it).
 *
 * Flat/composable design (2026-09-18 user constraint): one input embedding
 * feeds independent per-field scorers — cosine similarity for
 * service_type/subject against `reference-phrases.json`, data-driven
 * rule tables for time/language/audience/urgency. Single threshold rule
 * (`score < threshold → null`, default 0.65 mirroring the JSON). No
 * per-language branches; language detection is a flat marker table with a
 * single `?? 'en'` default.
 *
 * Bundle discipline: `@huggingface/transformers` is loaded via dynamic
 * `import()` only on this path, so the default bundle ships zero extra
 * bytes. Any load/inference failure throws to the caller fallback — this
 * module never fabricates envelopes or vectors.
 */

/**
 * Model id hosting the v4 `q8` (`_quantized`) single-file ONNX build.
 *
 * `onnx-community/all-MiniLM-L6-v2-ONNX` is the newer canonical org name but
 * that repo ships only `model(.onnx)` / `model_fp16` / `model_q4` /
 * `model_q4f16` (+ sharded `*_data` blobs) — no `onnx/model_quantized.onnx`,
 * so `pipeline('feature-extraction', id, { dtype: 'q8' })` 404s there
 * (`q8` → suffix `_quantized` per `DEFAULT_DTYPE_SUFFIX_MAPPING` in
 * `@huggingface/transformers@4.3.0`). `Xenova/all-MiniLM-L6-v2` hosts the
 * real `onnx/model_quantized.onnx` single file (~23 MB, Apache-2.0) that the
 * `q8` mapping resolves to. `dtype` stays `'q8'` (`'quantized'` is not a
 * valid v4 `DATA_TYPES` key and would silently fall back).
 */
export const HF_INTENT_PARSER_MODEL_ID = 'Xenova/all-MiniLM-L6-v2';

/** Provenance stamp for payloads whose vector+envelope come from this parser. */
export const HF_INTENT_PARSER_MODEL_VERSION = 'hf-minilm-L6-v2-384-v1';

/** Embedding dimension contract — must match MiniLM-L6-v2 (384). */
export const HF_INTENT_PARSER_EMBEDDING_DIM = 384;

/** Code default mirroring `reference-phrases.json` v1 `threshold: 0.65`. */
export const HF_INTENT_PARSER_DEFAULT_THRESHOLD = 0.65;

/** Six intent fields (abuse flag is caller-owned, never set here). */
export interface HfIntentEnvelope {
  serviceType?: string;
  subject?: string;
  time?: string;
  language?: string;
  audience?: string;
  urgency?: string;
}

/** Per-field score: matched label (or undefined) with its confidence 0..1. */
export interface HfFieldScore {
  value: string | undefined;
  confidence: number;
}

/** Per-field scores plus the top (max similarity) intent confidence. */
export interface HfIntentConfidence {
  serviceType: HfFieldScore;
  subject: HfFieldScore;
  time: HfFieldScore;
  language: HfFieldScore;
  audience: HfFieldScore;
  urgency: HfFieldScore;
  intentConfidence: number;
}

export interface HfIntentParseResult {
  envelope: HfIntentEnvelope;
  vector: Float32Array;
  confidence: HfIntentConfidence;
}

export interface HfIntentParseOptions {
  threshold?: number;
}

/** Minimal structural view of a feature-extraction callable. */
export interface HfFeatureExtractionOutput {
  data: Float32Array | number[];
  dims?: number[];
}

export type HfExtractorFn = (
  text: string,
  opts: { pooling: 'mean'; normalize: boolean },
) => Promise<HfFeatureExtractionOutput | Float32Array>;

/** Minimal structural view of the dynamically imported transformers module. */
export interface HfTransformersModule {
  pipeline: (
    task: string,
    modelId: string,
    opts?: { dtype?: string },
  ) => Promise<HfExtractorFn>;
}

function defaultImportTransformers(): Promise<HfTransformersModule> {
  return import(
    '@huggingface/transformers'
  ) as unknown as Promise<HfTransformersModule>;
}

let importer: () => Promise<HfTransformersModule> = defaultImportTransformers;

/** Singleton-per-model cache for the extractor (lazy, evicted on failure). */
const extractorCache = new Map<string, Promise<HfExtractorFn>>();

/** Reference-phrase embedding cache (one forward pass per phrase, then hit). */
const referenceEmbeddingCache = new Map<string, Promise<Float32Array>>();

function getOrLoadExtractor(modelId: string): Promise<HfExtractorFn> {
  if (typeof modelId !== 'string' || modelId.trim() === '') {
    throw new Error('hf-intent-parser: modelId must be a non-empty string');
  }
  const cached = extractorCache.get(modelId);
  if (cached) return cached;
  const loading = (async (): Promise<HfExtractorFn> => {
    const mod = await importer();
    return mod.pipeline('feature-extraction', modelId, { dtype: 'q8' });
  })();
  extractorCache.set(modelId, loading);
  void loading.catch(() => {
    if (extractorCache.get(modelId) === loading) extractorCache.delete(modelId);
  });
  return loading;
}

/** Lazy-load reference-phrases.json (primary source for similarity vocab). */
function loadReferencePhrases(): {
  categories: Record<string, Record<string, string[]>>;
} {
  // Dynamic require avoids TypeScript include-pattern conflicts for JSON files.
  // Source of truth: apps/web/src/lib/auth/search-pipeline/reference-phrases.json
  return require('./reference-phrases.json') as {
    categories: Record<string, Record<string, string[]>>;
  };
}

function toFloat32Array(
  output: HfFeatureExtractionOutput | Float32Array,
): Float32Array {
  if (output instanceof Float32Array) return output;
  const data =
    typeof output === 'object' && output !== null && 'data' in output
      ? (output as HfFeatureExtractionOutput).data
      : null;
  if (data instanceof Float32Array) return data;
  if (Array.isArray(data)) return new Float32Array(data);
  throw new Error(
    'hf-intent-parser: extractor must return a Float32Array or { data } (no fabrication)',
  );
}

async function embedText(
  text: string,
  extractor: HfExtractorFn,
): Promise<Float32Array> {
  const output = await extractor(text, { pooling: 'mean', normalize: true });
  const vector = toFloat32Array(output);
  if (vector.length !== HF_INTENT_PARSER_EMBEDDING_DIM) {
    throw new Error(
      `hf-intent-parser: extractor returned length ${vector.length}, expected ${HF_INTENT_PARSER_EMBEDDING_DIM}`,
    );
  }
  return vector;
}

function getCachedReferenceEmbedding(
  phrase: string,
  extractor: HfExtractorFn,
): Promise<Float32Array> {
  const cached = referenceEmbeddingCache.get(phrase);
  if (cached) return cached;
  const loading = embedText(phrase, extractor);
  referenceEmbeddingCache.set(phrase, loading);
  void loading.catch(() => {
    if (referenceEmbeddingCache.get(phrase) === loading)
      referenceEmbeddingCache.delete(phrase);
  });
  return loading;
}

/** Cosine similarity in [-1, 1]; zero-norm inputs score 0 (never NaN). */
export function cosineSimilarity(a: Float32Array, b: Float32Array): number {
  const length = Math.min(a.length, b.length);
  let dot = 0;
  let normA = 0;
  let normB = 0;
  for (let i = 0; i < length; i++) {
    dot += a[i] * b[i];
    normA += a[i] * a[i];
    normB += b[i] * b[i];
  }
  const denom = Math.sqrt(normA) * Math.sqrt(normB);
  return denom === 0 ? 0 : dot / denom;
}

/**
 * Similarity scorer for one taxonomy field: max cosine per label, flat
 * argmax across labels, single threshold rule (`< threshold → null`).
 */
async function scoreSimilarityField(
  inputVector: Float32Array,
  categoryDict: Record<string, string[]> | undefined,
  extractor: HfExtractorFn,
  threshold: number,
): Promise<HfFieldScore> {
  const entries = Object.entries(categoryDict ?? {});
  const labelScores = await Promise.all(
    entries.map(async ([label, phrases]) => {
      const phraseVectors = await Promise.all(
        phrases.map((phrase) => getCachedReferenceEmbedding(phrase, extractor)),
      );
      const best = phraseVectors.reduce(
        (max, vec) => Math.max(max, cosineSimilarity(inputVector, vec)),
        0,
      );
      return { label, best };
    }),
  );
  const top = labelScores.reduce(
    (acc, cur) => (cur.best > acc.best ? cur : acc),
    { label: '', best: 0 },
  );
  const value =
    top.best < threshold || top.label === '' ? undefined : top.label;
  return { value, confidence: top.best };
}

/** Flat rule-table entry: first matching marker wins, else undefined. */
interface DeterministicRule {
  value: string;
  markers: string[];
}

const TIME_RULES: DeterministicRule[] = [
  { value: 'morning', markers: ['morning', 'breakfast', 'early'] },
  { value: 'afternoon', markers: ['afternoon', 'midday'] },
  { value: 'evening', markers: ['evening', 'night'] },
];

const LANGUAGE_RULES: DeterministicRule[] = [
  { value: 'es', markers: ['hola', 'gracias', 'por favor', 'qué'] },
  { value: 'fr', markers: ['bonjour', 'merci', 'quoi'] },
  { value: 'de', markers: ['hallo', 'danke', 'bitte'] },
];

const AUDIENCE_RULES: DeterministicRule[] = [
  { value: 'kids', markers: ['kid', 'kids', 'child', 'children'] },
  { value: 'beginners', markers: ['beginner', 'beginners', 'starter'] },
  { value: 'adults', markers: ['adult', 'adults'] },
  {
    value: 'professionals',
    markers: ['professional', 'professionals', 'certified', 'expert'],
  },
];

const URGENCY_RULES: DeterministicRule[] = [
  {
    value: 'urgent',
    markers: ['urgent', 'asap', 'immediately', 'emergency'],
  },
  { value: 'soon', markers: ['soon', 'quickly', 'today', 'tomorrow'] },
  { value: 'flexible', markers: ['flexible', 'whenever', 'weekend'] },
];

/**
 * Single-pass rule-table scan (flat, language-agnostic): data-driven loop,
 * no per-language branches. Returns the matched value or undefined.
 */
export function extractByRules(
  haystack: string,
  rules: DeterministicRule[],
): string | undefined {
  const lower = haystack.toLowerCase();
  for (const rule of rules) {
    for (const marker of rule.markers) {
      if (lower.includes(marker)) return rule.value;
    }
  }
  return undefined;
}

/** Deterministic extractor set composed as a flat list (no branching). */
const DETERMINISTIC_FIELDS = [
  { field: 'time' as const, rules: TIME_RULES },
  { field: 'audience' as const, rules: AUDIENCE_RULES },
  { field: 'urgency' as const, rules: URGENCY_RULES },
];

/**
 * Parse already-PII-filtered text into an intent envelope + 384-dim vector.
 *
 * @param filteredText PII-filtered text only (never raw NL — ADR-018 D2).
 * @param taxonomyTokens Closed-vocabulary tokens (extra haystack signal).
 * @throws on empty input, load failure, inference failure, or shape mismatch.
 *   Safety rejections are upstream-owned and never produced here.
 */
export async function parseIntentWithHF(
  filteredText: string,
  taxonomyTokens: string[],
  opts: HfIntentParseOptions = {},
): Promise<HfIntentParseResult> {
  if (typeof filteredText !== 'string' || filteredText.trim() === '') {
    throw new Error(
      'hf-intent-parser: filteredText must be non-empty PII-filtered text ' +
        '(run filterPIIAndSafety first — never pass raw NL)',
    );
  }
  const threshold =
    typeof opts.threshold === 'number'
      ? opts.threshold
      : HF_INTENT_PARSER_DEFAULT_THRESHOLD;

  const extractor = await getOrLoadExtractor(HF_INTENT_PARSER_MODEL_ID);
  const vector = await embedText(filteredText, extractor);

  const haystack = [filteredText, ...(taxonomyTokens ?? [])].join(' ');
  const categories = loadReferencePhrases().categories ?? {};

  const [serviceType, subject] = await Promise.all([
    scoreSimilarityField(
      vector,
      categories['service_type'],
      extractor,
      threshold,
    ),
    scoreSimilarityField(vector, categories['subject'], extractor, threshold),
  ]);

  const deterministic: Record<string, HfFieldScore> = {};
  for (const { field, rules } of DETERMINISTIC_FIELDS) {
    const value = extractByRules(haystack, rules);
    deterministic[field] = {
      value,
      confidence: value === undefined ? 0 : 1,
    };
  }

  const languageMatch = extractByRules(haystack, LANGUAGE_RULES);
  const language: HfFieldScore = {
    value: languageMatch ?? 'en',
    confidence: languageMatch === undefined ? 0.5 : 1,
  };

  const envelope: HfIntentEnvelope = {
    serviceType: serviceType.value,
    subject: subject.value,
    time: deterministic['time']?.value,
    language: language.value,
    audience: deterministic['audience']?.value,
    urgency: deterministic['urgency']?.value,
  };

  const confidence: HfIntentConfidence = {
    serviceType,
    subject,
    time: deterministic['time'] ?? { value: undefined, confidence: 0 },
    language,
    audience: deterministic['audience'] ?? {
      value: undefined,
      confidence: 0,
    },
    urgency: deterministic['urgency'] ?? {
      value: undefined,
      confidence: 0,
    },
    intentConfidence: Math.max(serviceType.confidence, subject.confidence),
  };

  return { envelope, vector, confidence };
}

/** Test-only: inject a stub transformers importer (no network, no download). */
export function __setHfIntentParserImporterForTests(
  fn: (() => Promise<HfTransformersModule>) | null,
): void {
  importer = fn ?? defaultImportTransformers;
}

/** Test-only: clear extractor + reference-embedding caches between cases. */
export function __resetHfIntentParserCacheForTests(): void {
  extractorCache.clear();
  referenceEmbeddingCache.clear();
}
