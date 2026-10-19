/**
 * Client pipeline integration (TKT-106a / TKT-106p step 5).
 * ADR-035 Option G: envelope-only payload — no text, no vector.
 * Stages 1-2 run on-device: PII/safety filter → intent classification.
 * The server embeds the envelope into 768-dim; the client ships only
 * {envelope, model_version}. The client WASM embedder and deterministic
 * hash vector are retired (ADR-035 D4).
 */
import { filterPIIAndSafety } from './pii-filter';
import {
  parseIntentWithHF,
  extractDateTime,
  resolveTimeZoneId,
  resolveTimeWindow,
  HF_INTENT_PARSER_MODEL_VERSION,
} from './hf-intent-parser';
import type {
  HfIntentConfidence,
  ResolvedTimeWindow,
} from './hf-intent-parser';
import { WASM_PARSER_SAFETY_ERROR } from './wasm-parser';

/**
 * Where a client envelope field goes (TKT-106a field-disposition slice).
 *
 * - `search` — the gateway mapper reads it (`apps/gateway/src/discovery/dto.ts`
 *   `toSearchRequest`); these fields shape the search and MUST reach the wire.
 * - `display-only` — product/display state with no wire home in the proto
 *   `StructuredEnvelope`; shown in the UI, never silently mapped.
 *
 * This table is the ONLY place the split is declared, and it is total over
 * `PipelinePayload['structuredEnvelope']` — a field with no row is a compile
 * error, and an emitted field with no row fails the disposition tests. The
 * defect this guards against is real: the envelope declared 13 fields, the
 * gateway read 5 and dropped the rest WITHOUT failing, which is exactly how
 * `time`/`timezone`/`dateTime` were lost and why the time-window defect
 * shipped.
 */
export type EnvelopeFieldDisposition = 'search' | 'display-only';

export const ENVELOPE_FIELD_DISPOSITIONS: Record<
  keyof PipelinePayload['structuredEnvelope'],
  EnvelopeFieldDisposition
> = {
  // Search: consumed by the gateway mapper (TKT-275 consumes the window pair).
  audience: 'search',
  language: 'search',
  serviceType: 'search',
  subject: 'search',
  timeWindow: 'search',
  timeZone: 'search',
  urgency: 'search',
  // Display-only: no proto field, no gateway read.
  abuseDetected: 'display-only',
  country: 'display-only',
  currency: 'display-only',
  dateTime: 'display-only',
  price: 'display-only',
  priceAmount: 'display-only',
  time: 'display-only',
  timezone: 'display-only',
};

export interface PipelinePayload {
  structuredEnvelope: {
    serviceType?: string;
    subject?: string;
    time?: string;
    language?: string;
    audience?: string;
    urgency?: string;
    abuseDetected?: boolean;
    /** Text-detected zone (`CET`, `Asia/Manila`) — NOT the resolution zone. */
    timezone?: string;
    dateTime?: string;
    currency?: string;
    price?: string;
    priceAmount?: number;
    country?: string;
    /**
     * Zone the window was resolved in — the client device's zone
     * (TKT-106a time-window slice), or `UTC` when absent/invalid. Distinct
     * from `timezone`, which is whatever zone the QUERY mentioned.
     */
    timeZone?: string;
    /**
     * Concrete, offset-qualified date range for the raw `dateTime` anchor
     * (TKT-106a time-window slice). Absent when the query expressed no day
     * anchor, so the gateway applies its own labelled default window.
     */
    timeWindow?: ResolvedTimeWindow;
  };
  modelVersion: string;
  /**
   * Additive confidence passthrough (TKT-106a confidence slice).
   * Present on the opt-in HF path only (success carries the measured
   * `parseIntentWithHF` scores verbatim; HF-path lexical fallback carries
   * zeros). Optional so existing consumers keep working with zero
   * behavior change when the flag is off/absent.
   */
  intentConfidence?: HfIntentConfidence;
}

/**
 * Lexical intent classification model version (ADR-035 Option G —
 * no embedder; taxonomy-token mapping only).
 */
export const LEXICAL_FALLBACK_MODEL_VERSION = 'lexical-taxonomy-v1';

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
 * Production pipeline entrypoint (TKT-106a / TKT-106p step 5).
 * ADR-035 Option G: the client ships only {envelope, model_version}.
 * Stage 1 (PII/safety filter) and Stage 2 (intent classification) run
 * on-device. No free-form text and no client vector cross the edge.
 */
export interface ClientPipelineOptions {
  /**
   * Opt-in HF MiniLM intent parser (TKT-106a — default OFF).
   * When true, filtered text is parsed via `parseIntentWithHF` for
   * envelope+confidence. The vector is discarded (ADR-035 Option G).
   * When false/absent → lexical intent classification.
   */
  useHfParser?: boolean;
  /** Cosine-similarity threshold for the HF opt-in path (default 0.65). */
  hfThreshold?: number;
  /**
   * IANA zone the time-window anchor is resolved in — the client DEVICE's
   * zone (user ruling 2026-10-19). Defaults to the ambient device zone;
   * invalid or absent falls back to `UTC` inside `resolveTimeZoneId`.
   * Injectable so the resolution is deterministic in tests.
   */
  timeZone?: string;
  /**
   * Injectable clock for time-window resolution. Defaults to the ambient
   * clock HERE (the caller), never inside the resolver — the resolver never
   * reads a clock of its own.
   */
  now?: Date;
}

/** Device zone for resolution; injectable via `ClientPipelineOptions.timeZone`. */
function deviceTimeZone(timeZone?: string): string {
  if (timeZone !== undefined) return resolveTimeZoneId(timeZone);
  try {
    return resolveTimeZoneId(Intl.DateTimeFormat().resolvedOptions().timeZone);
  } catch {
    return 'UTC';
  }
}

/**
 * Attach the resolved time window to a payload (TKT-106a time-window slice).
 *
 * Applied to EVERY return path (HF success, HF lexical fallback, plain
 * lexical) so the window is populated identically no matter which parser
 * produced the envelope — one mechanism, no per-path drift. The anchor is the
 * parser's raw `dateTime` when it has one (HF path), else the same
 * `extractDateTime` vocabulary applied to the filtered text (lexical path).
 * `dateTime` itself is never touched: it is also the UI display string.
 */
function withResolvedTimeWindow(
  payload: PipelinePayload,
  filteredText: string,
  timeZone: string,
  now: Date,
): PipelinePayload {
  const envelope = payload.structuredEnvelope;
  const anchor = envelope.dateTime ?? extractDateTime(filteredText);
  const timeWindow = resolveTimeWindow(anchor, timeZone, now);
  return {
    ...payload,
    structuredEnvelope: {
      ...envelope,
      timeZone,
      ...(timeWindow === undefined ? {} : { timeWindow }),
    },
  };
}

export async function runClientPipeline(
  rawNL: string,
  options: ClientPipelineOptions = {},
): Promise<PipelinePayload> {
  // Stage 1: PII/safety filter (on-device, load-bearing per ADR-035).
  const filtered = filterPIIAndSafety(rawNL);
  if (!filtered.safe || filtered.abuseDetected) {
    throw new Error(WASM_PARSER_SAFETY_ERROR);
  }

  // Stage 2: intent classification (on-device).
  const taxonomyTokens = extractTaxonomyTokens(filtered.filteredText);

  // Time-window resolution (client-side, device zone — additive; see
  // `withResolvedTimeWindow`). The clock is read HERE, never in the resolver.
  const timeZone = deviceTimeZone(options.timeZone);
  const now = options.now ?? new Date();

  if (options.useHfParser === true) {
    return withResolvedTimeWindow(
      await runHfParserPath(
        filtered.filteredText,
        taxonomyTokens,
        options.hfThreshold,
      ),
      filtered.filteredText,
      timeZone,
      now,
    );
  }

  // Default: lexical intent classification (no embedder needed).
  const envelope = lexicalFallbackIntent(taxonomyTokens);
  return withResolvedTimeWindow(
    {
      structuredEnvelope: {
        ...envelope,
        abuseDetected: filtered.abuseDetected,
      },
      modelVersion: LEXICAL_FALLBACK_MODEL_VERSION,
    },
    filtered.filteredText,
    timeZone,
    now,
  );
}

/**
 * Opt-in HF MiniLM path (TKT-106a — default OFF).
 * PII-first: TS `filterPIIAndSafety` runs before any HF call and owns
 * safety; only filtered text reaches the embedder. The vector is
 * discarded (ADR-035 Option G) — only the envelope and confidence ship.
 * Any HF error falls back to the unchanged lexical path.
 */
async function runHfParserPath(
  filteredText: string,
  taxonomyTokens: string[],
  hfThreshold?: number,
): Promise<PipelinePayload> {
  try {
    const hf = await parseIntentWithHF(filteredText, taxonomyTokens, {
      threshold: hfThreshold,
    });
    return {
      structuredEnvelope: {
        ...hf.envelope,
        abuseDetected: false,
      },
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
      'Client pipeline: hf parser unavailable — lexical fallback active.',
    );
    const envelope = lexicalFallbackIntent(taxonomyTokens);
    return {
      structuredEnvelope: {
        ...envelope,
        abuseDetected: false,
      },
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
 *  (confidence 1) render as `$20 (1.00)`. Absent confidence (pre-slice
 *  payloads) falls back to the legacy `service/subject` form.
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
