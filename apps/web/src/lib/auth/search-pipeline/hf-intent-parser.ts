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
 * service_type/subject/price-tier against `reference-phrases.json`,
 * data-driven rule/regex tables for time/timezone/date_time/currency/
 * country/language/audience/urgency plus a currency-marked numeric regex
 * for price amount. Single threshold rule (`score < threshold → null`,
 * default 0.65 mirroring the JSON). No per-language branches; language
 * detection is a flat marker table with an `en` default and `mixed` when
 * markers from several languages co-occur. Timezone `CET` is detected from
 * the code abbreviation table even though absent from the JSON seed list;
 * `dateTime` emits ISO-ish `HH:MM` plus a day anchor (full calendar
 *  resolution is server-side); `currency` defaults to `USD` at 0.5;
 *  `priceAmount` defaults to 5 (USD) at 0.5 when no currency-marked number
 *  is present per the JSON `price.decimal` schema note — explicit amounts
 *  (`$20` → 20 at 1.0) override the default, and the currency-marker
 *  requirement still keeps clocks (`6PM`) from fabricating prices (the
 *  default is schema-driven, not detected).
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

/**
 * Default price amount (USD) per `reference-phrases.json`
 * `price.decimal: "the detected price. defaults to 5 USD"` (user direction
 * 2026-09-18). Applied when no currency-marked number is present, at 0.5
 * confidence mirroring the currency/language defaults — honest (not 1.0,
 * nothing was measured) and not 0 (a default IS carried, unlike nulls).
 */
export const HF_INTENT_PARSER_DEFAULT_PRICE_AMOUNT = 5;

/** Six intent fields + full JSON coverage (abuse flag is caller-owned, never set here). */
export interface HfIntentEnvelope {
  serviceType?: string;
  subject?: string;
  time?: string;
  language?: string;
  audience?: string;
  urgency?: string;
  timezone?: string;
  dateTime?: string;
  currency?: string;
  price?: string;
  priceAmount?: number;
  country?: string;
}

/** Per-field score: matched label (or undefined) with its confidence 0..1. */
export interface HfFieldScore {
  value: string | number | undefined;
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
  timezone: HfFieldScore;
  dateTime: HfFieldScore;
  currency: HfFieldScore;
  price: HfFieldScore;
  priceAmount: HfFieldScore;
  country: HfFieldScore;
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

/** Flat regex-table entry: single-pass scan, no per-value branches. */
export interface RegexRule {
  value: string;
  patterns: RegExp[];
}

/**
 * Time markers aligned to `reference-phrases.json` v1 exactly
 * (morning: morning/am/early; afternoon: afternoon/pm/late; evening:
 * evening/night/late evening). Prior `TIME_RULES` drift (`breakfast`,
 * `midday`) removed. Word-boundary regexes so short `am`/`pm` never match
 * inside `exams`. Order is evening-before-afternoon so `late evening` wins
 * over bare `late`. Clock hour (when present) takes precedence via
 * `TIME_HOUR_RANGES` so `6PM` → evening (18h), not afternoon.
 */
const TIME_MARKER_RULES: RegexRule[] = [
  { value: 'morning', patterns: [/\bmorning\b/i, /\bearly\b/i, /\bam\b/i] },
  {
    value: 'evening',
    patterns: [/\bevening\b/i, /\bnight\b/i, /late\s+evening/i],
  },
  {
    value: 'afternoon',
    patterns: [/\bafternoon\b/i, /\bpm\b/i, /\blate\b/i],
  },
];

/** Hour-of-day → time label (flat, data-driven; night 0-4 maps to evening). */
const TIME_HOUR_RANGES: Array<{ value: string; min: number; max: number }> = [
  { value: 'morning', min: 5, max: 11 },
  { value: 'afternoon', min: 12, max: 17 },
  { value: 'evening', min: 18, max: 23 },
  { value: 'evening', min: 0, max: 4 },
];

/** Clock with am/pm (matches `6PM`, `6 PM`, `10:30 am`). */
const CLOCK_REGEX = /(\d{1,2})(?::(\d{2}))?\s*(am|pm)\b/i;

/**
 * Language markers aligned to JSON `en/es/fr` (mixed `["en","es","fr"]`).
 * JSON carries no markers (only code examples), so this code table is the
 * marker source; prior `de` row removed as out-of-JSON drift. `en` is the
 * default (no markers needed); `mixed` is returned when markers from more
 * than one language co-occur (single loop + set-size check, no per-language
 * branches).
 */
const LANGUAGE_RULES: DeterministicRule[] = [
  { value: 'es', markers: ['hola', 'gracias', 'por favor', 'qué'] },
  { value: 'fr', markers: ['bonjour', 'merci', 'quoi'] },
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

interface EarliestMatch {
  value: string;
  index: number;
  match: string;
}

/**
 * Earliest regex-table scan (flat, data-driven): returns the leftmost match
 * across all patterns; ties break by table order (first row wins). No
 * per-value branches — a single loop tracks the minimum index.
 */
export function findEarliestRegexMatch(
  haystack: string,
  rules: RegexRule[],
): EarliestMatch | undefined {
  let best: EarliestMatch | undefined;
  for (const rule of rules) {
    for (const pattern of rule.patterns) {
      pattern.lastIndex = 0;
      const m = pattern.exec(haystack);
      if (m?.index === undefined) continue;
      if (
        best === undefined ||
        m.index < best.index ||
        (m.index === best.index && m[0].length > best.match.length)
      ) {
        best = { value: rule.value, index: m.index, match: m[0] };
      }
    }
  }
  return best;
}

/** Value-only wrapper over `findEarliestRegexMatch`. */
export function extractByRegexRules(
  haystack: string,
  rules: RegexRule[],
): string | undefined {
  return findEarliestRegexMatch(haystack, rules)?.value;
}

function parseClock(
  haystack: string,
): { hour24: number; minute: number; text: string } | undefined {
  CLOCK_REGEX.lastIndex = 0;
  const m = CLOCK_REGEX.exec(haystack);
  if (!m) return undefined;
  const hour12 = parseInt(m[1] ?? '', 10);
  if (Number.isNaN(hour12) || hour12 < 1 || hour12 > 12) return undefined;
  const minute = m[2] !== undefined ? parseInt(m[2], 10) : 0;
  if (Number.isNaN(minute) || minute < 0 || minute > 59) return undefined;
  const ampm = (m[3] ?? '').toLowerCase();
  const hour24 = ampm === 'pm' ? (hour12 % 12) + 12 : hour12 % 12;
  const text = `${String(hour24).padStart(2, '0')}:${String(minute).padStart(2, '0')}`;
  return { hour24, minute, text };
}

/**
 * Time label: clock hour wins (flat range table) so `6PM` → evening;
 * otherwise the JSON-aligned marker table (evening-before-afternoon so
 * `late evening` beats bare `late`).
 */
export function extractTime(haystack: string): string | undefined {
  const clock = parseClock(haystack);
  if (clock) {
    for (const range of TIME_HOUR_RANGES) {
      if (clock.hour24 >= range.min && clock.hour24 <= range.max)
        return range.value;
    }
  }
  return findEarliestRegexMatch(haystack, TIME_MARKER_RULES)?.value;
}

/**
 * Timezone: earliest win across abbreviations, `Region/City`, and `UTC±N`.
 * Abbreviations return their canonical upper form; `Region/City` returns the
 * matched text verbatim; offsets return uppercased spaceless form.
 */
export function extractTimezone(haystack: string): string | undefined {
  const abbrev = findEarliestRegexMatch(haystack, TIMEZONE_ABBREVIATIONS);
  REGION_CITY_REGEX.lastIndex = 0;
  const regionExec = REGION_CITY_REGEX.exec(haystack);
  const region: EarliestMatch | undefined =
    regionExec?.index !== undefined
      ? { value: regionExec[0], index: regionExec.index, match: regionExec[0] }
      : undefined;
  UTC_OFFSET_REGEX.lastIndex = 0;
  const offsetExec = UTC_OFFSET_REGEX.exec(haystack);
  const offset: EarliestMatch | undefined =
    offsetExec?.index !== undefined
      ? {
          value: offsetExec[0].toUpperCase().replace(/\s+/g, ''),
          index: offsetExec.index,
          match: offsetExec[0],
        }
      : undefined;
  let best: EarliestMatch | undefined;
  for (const candidate of [abbrev, region, offset]) {
    if (candidate === undefined) continue;
    if (
      best === undefined ||
      candidate.index < best.index ||
      (candidate.index === best.index &&
        candidate.match.length > best.match.length)
    ) {
      best = candidate;
    }
  }
  return best?.value;
}

/**
 * Date-time: ISO-ish `HH:MM` time plus day anchor (`Friday 18:00`,
 * `today 16:00`), time-only (`18:00`), or day-only (`tomorrow`).
 * Format limits (documented): no calendar (YYYY-MM-DD) resolution and no
 * timezone application client-side — the server resolves the anchor to ISO
 * 8601 using the request date plus the detected `timezone`.
 */
export function extractDateTime(haystack: string): string | undefined {
  const clock = parseClock(haystack);
  const timeText = clock?.text;
  const weekday = findEarliestRegexMatch(haystack, WEEKDAY_RULES);
  const relative = findEarliestRegexMatch(haystack, RELATIVE_DAY_RULES);
  let day: EarliestMatch | undefined;
  for (const candidate of [weekday, relative]) {
    if (candidate === undefined) continue;
    if (
      day === undefined ||
      candidate.index < day.index ||
      (candidate.index === day.index &&
        candidate.match.length > day.match.length)
    ) {
      day = candidate;
    }
  }
  if (timeText && day) return `${day.value} ${timeText}`;
  if (timeText) return timeText;
  if (day) return day.value;
  return undefined;
}

/** Explicit currency code, or undefined when absent (caller defaults to USD). */
export function extractCurrencyCode(haystack: string): string | undefined {
  return findEarliestRegexMatch(haystack, CURRENCY_RULES)?.value;
}

/** Country code (`US`/`CA`/`MX` seed), or undefined when absent. */
export function extractCountry(haystack: string): string | undefined {
  return findEarliestRegexMatch(haystack, COUNTRY_RULES)?.value;
}

/**
 * Query language: `en` default, explicit `es`/`fr`, `mixed` when markers
 * from more than one language co-occur. Single loop + set-size check — no
 * per-language branches.
 */
export function extractLanguage(haystack: string): string {
  const lower = haystack.toLowerCase();
  const hits = new Set<string>();
  for (const rule of LANGUAGE_RULES) {
    for (const marker of rule.markers) {
      if (lower.includes(marker)) {
        hits.add(rule.value);
        break;
      }
    }
  }
  if (hits.size === 0) return 'en';
  if (hits.size === 1) return [...hits][0] as string;
  return 'mixed';
}

/**
 * Price amount: first currency-marked number, or undefined. The currency
 * marker requirement keeps clock times (`6PM`) from fabricating prices.
 */
export function extractPriceAmount(haystack: string): number | undefined {
  PRICE_AMOUNT_REGEX.lastIndex = 0;
  const m = PRICE_AMOUNT_REGEX.exec(haystack);
  if (!m) return undefined;
  const raw = m[1] ?? m[2];
  if (raw === undefined) return undefined;
  const n = parseFloat(raw);
  return Number.isFinite(n) ? n : undefined;
}

/**
 * Price-tier similarity dict from JSON `price` (array-valued entries only —
 * the `decimal` string entry is skipped, not scored). Data-driven so JSON
 * stays the source with zero hardcoded tier lists.
 */
function buildPriceDict(
  categories: Record<string, Record<string, string[]>>,
): Record<string, string[]> | undefined {
  const raw = categories['price'] as unknown as Record<string, unknown>;
  if (!raw || typeof raw !== 'object') return undefined;
  const dict: Record<string, string[]> = {};
  for (const [label, phrases] of Object.entries(raw)) {
    if (
      Array.isArray(phrases) &&
      phrases.length > 0 &&
      phrases.every((p) => typeof p === 'string')
    ) {
      dict[label] = phrases as string[];
    }
  }
  return Object.keys(dict).length > 0 ? dict : undefined;
}

/** Deterministic extractor set composed as a flat list (no branching). */
const DETERMINISTIC_FIELDS = [
  { field: 'audience' as const, rules: AUDIENCE_RULES },
  { field: 'urgency' as const, rules: URGENCY_RULES },
];

/**
 * Timezone abbreviations (flat table, extensible by adding rows — no code
 * branches). JSON `timezone: ["EST","Asia/Manila","PDT"]` is the seed, NOT a
 * closed set: `CET` (+ common US/EU abbreviations) is included so `CET` is
 * detected even though absent from the JSON. Case-insensitive word-boundary
 * regexes so `est` in `best`/`test` never matches.
 */
const TIMEZONE_ABBREVIATIONS: RegexRule[] = [
  { value: 'EST', patterns: [/\bEST\b/i] },
  { value: 'EDT', patterns: [/\bEDT\b/i] },
  { value: 'CST', patterns: [/\bCST\b/i] },
  { value: 'CDT', patterns: [/\bCDT\b/i] },
  { value: 'MST', patterns: [/\bMST\b/i] },
  { value: 'MDT', patterns: [/\bMDT\b/i] },
  { value: 'PST', patterns: [/\bPST\b/i] },
  { value: 'PDT', patterns: [/\bPDT\b/i] },
  { value: 'CET', patterns: [/\bCET\b/i] },
  { value: 'CEST', patterns: [/\bCEST\b/i] },
  { value: 'GMT', patterns: [/\bGMT\b/i] },
  { value: 'UTC', patterns: [/\bUTC\b/i] },
  { value: 'BST', patterns: [/\bBST\b/i] },
];

/** `Region/City` (e.g. Asia/Manila) — one generic pattern, no per-region rows. */
const REGION_CITY_REGEX = /[A-Z][a-z]+[A-Za-z]*\/[A-Za-z_]+/;

/** `UTC±N` / `GMT±N(:MM)` offsets (e.g. UTC+8, GMT-5, UTC+01:00). */
const UTC_OFFSET_REGEX = /(?:UTC|GMT)\s*[+-]\s*\d{1,2}(?::?\d{2})?/i;

/**
 * Currency markers (flat table, extensible by adding rows). Default is USD
 * per JSON `currency: { string: ["default to USD"] }` — absent input yields
 * `USD` at 0.5 confidence (same default-with-low-confidence pattern as
 * language `en`), explicit markers yield 1.0.
 */
const CURRENCY_RULES: RegexRule[] = [
  { value: 'USD', patterns: [/\bUSD\b/i, /\$/, /\bdollars?\b/i] },
  { value: 'EUR', patterns: [/\bEUR\b/i, /€/, /\beuros?\b/i] },
  { value: 'GBP', patterns: [/\bGBP\b/i, /£/, /\bpounds?\b/i] },
  { value: 'PHP', patterns: [/\bPHP\b/i, /₱/, /\bpesos?\b/i] },
  { value: 'CAD', patterns: [/\bCAD\b/i] },
  { value: 'MXN', patterns: [/\bMXN\b/i] },
  { value: 'JPY', patterns: [/\bJPY\b/i, /¥/] },
];

/**
 * Country codes (flat table seeded from JSON `country code (e.g. US, CA,
 * MX)` — extensible by adding rows, no branching). Two-letter codes match
 * case-sensitive uppercase with word boundaries so the English pronoun `us`
 * never maps to `US`; full names match case-insensitively.
 */
const COUNTRY_RULES: RegexRule[] = [
  { value: 'US', patterns: [/\bUSA\b/i, /\bUS\b/, /united\s+states/i] },
  { value: 'CA', patterns: [/\bCanada\b/i, /\bCA\b/] },
  { value: 'MX', patterns: [/\bMexico\b/i, /\bMX\b/] },
];

/** Weekday anchors (canonical full names). */
const WEEKDAY_RULES: RegexRule[] = [
  { value: 'Monday', patterns: [/\bmonday\b/i, /\bmon\b/i] },
  { value: 'Tuesday', patterns: [/\btuesday\b/i, /\btue\b/i, /\btues\b/i] },
  { value: 'Wednesday', patterns: [/\bwednesday\b/i, /\bwed\b/i] },
  { value: 'Thursday', patterns: [/\bthursday\b/i, /\bthu\b/i, /\bthur\b/i] },
  { value: 'Friday', patterns: [/\bfriday\b/i, /\bfri\b/i] },
  { value: 'Saturday', patterns: [/\bsaturday\b/i, /\bsat\b/i] },
  { value: 'Sunday', patterns: [/\bsunday\b/i, /\bsun\b/i] },
];

/** Relative-day anchors from JSON `date_time.examples`. */
const RELATIVE_DAY_RULES: RegexRule[] = [
  { value: 'today', patterns: [/\btoday\b/i] },
  { value: 'tomorrow', patterns: [/\btomorrow\b/i] },
  { value: 'weekend', patterns: [/\bweekend\b/i] },
  { value: 'next week', patterns: [/next\s+week/i] },
];

/**
 * Price amount: requires an explicit currency marker so clock times (`6PM`)
 * and bare counts never fabricate a price. Matches `$20`, `$20.50`,
 * `20 USD`, `20 dollars`.
 */
const PRICE_AMOUNT_REGEX =
  /(?:\$\s*(\d+(?:\.\d{1,2})?)|\b(\d+(?:\.\d{1,2})?)\s*(USD|dollars?|euros?|€|£|₱|pesos?|pounds?)\b)/i;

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

  const priceDict = buildPriceDict(categories);
  const [serviceType, subject, priceTier] = await Promise.all([
    scoreSimilarityField(
      vector,
      categories['service_type'],
      extractor,
      threshold,
    ),
    scoreSimilarityField(vector, categories['subject'], extractor, threshold),
    scoreSimilarityField(vector, priceDict, extractor, threshold),
  ]);

  const deterministic: Record<string, HfFieldScore> = {};
  for (const { field, rules } of DETERMINISTIC_FIELDS) {
    const value = extractByRules(haystack, rules);
    deterministic[field] = {
      value,
      confidence: value === undefined ? 0 : 1,
    };
  }

  const timeValue = extractTime(haystack);
  const time: HfFieldScore = {
    value: timeValue,
    confidence: timeValue === undefined ? 0 : 1,
  };

  const languageValue = extractLanguage(haystack);
  const language: HfFieldScore = {
    value: languageValue,
    confidence: languageValue === 'en' ? 0.5 : 1,
  };

  const timezoneValue = extractTimezone(haystack);
  const timezone: HfFieldScore = {
    value: timezoneValue,
    confidence: timezoneValue === undefined ? 0 : 1,
  };

  const dateTimeValue = extractDateTime(haystack);
  const dateTime: HfFieldScore = {
    value: dateTimeValue,
    confidence: dateTimeValue === undefined ? 0 : 1,
  };

  const currencyExplicit = extractCurrencyCode(haystack);
  const currency: HfFieldScore = {
    value: currencyExplicit ?? 'USD',
    confidence: currencyExplicit === undefined ? 0.5 : 1,
  };

  const countryValue = extractCountry(haystack);
  const country: HfFieldScore = {
    value: countryValue,
    confidence: countryValue === undefined ? 0 : 1,
  };

  const priceAmountExplicit = extractPriceAmount(haystack);
  const priceAmount: HfFieldScore = {
    value: priceAmountExplicit ?? HF_INTENT_PARSER_DEFAULT_PRICE_AMOUNT,
    confidence: priceAmountExplicit === undefined ? 0.5 : 1,
  };

  const envelope: HfIntentEnvelope = {
    serviceType: serviceType.value as string | undefined,
    subject: subject.value as string | undefined,
    time: time.value as string | undefined,
    language: language.value as string | undefined,
    audience: deterministic['audience']?.value as string | undefined,
    urgency: deterministic['urgency']?.value as string | undefined,
    timezone: timezone.value as string | undefined,
    dateTime: dateTime.value as string | undefined,
    currency: currency.value as string | undefined,
    price: priceTier.value as string | undefined,
    priceAmount: priceAmount.value as number | undefined,
    country: country.value as string | undefined,
  };

  const confidence: HfIntentConfidence = {
    serviceType,
    subject,
    time,
    language,
    audience: deterministic['audience'] ?? {
      value: undefined,
      confidence: 0,
    },
    urgency: deterministic['urgency'] ?? {
      value: undefined,
      confidence: 0,
    },
    timezone,
    dateTime,
    currency,
    price: priceTier,
    priceAmount,
    country,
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
