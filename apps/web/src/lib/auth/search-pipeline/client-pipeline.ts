/**
 * Client pipeline integration (TKT-106a Phase 1 — `in-progress`).
 * Combines PII/safety filter, taxonomy-token extraction, embedder stub,
 * and payload construction for `{PII-filtered_text, structured_envelope, int8_vector, model_version}`.
 * References: ADR-018 D2 (`search-pipeline.md:98`, `consumer-discovery.md:134`);
 * TKT-106 Phase 1 AC (`:125`, `:108` amended to match softened D2);
 * License: `transformers` library (Apache-2.0, cleared) + `all-MiniLM-L6-v2` (Apache-2.0, GREEN).
 */
import { filterPIIAndSafety } from './pii-filter';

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
  int8Vector: number[];
  modelVersion: string;
}

/** Phase 1 stub: produces payload shape per ADR-018 softened invariant. */
export function runClientPipeline(rawNL: string): PipelinePayload {
  // Stage 1: PII/safety filter (deterministic, no ML).
  const filtered = filterPIIAndSafety(rawNL);

  // Stage 2: Taxonomy-token extraction + embedder (stub — full WASM integration deferred to benchmark spike TKT-106i).
  // The embedder produces both int8 vector and intent envelope via cosine similarity.
  const taxonomyTokens = extractTaxonomyTokens(filtered.filteredText);

  // Stage 3: Intent classification (cosine similarity against reference phrases — TKT-106i benchmark gap flagged).
  const envelope = classifyIntent(filtered.filteredText, taxonomyTokens);

  // Stage 4: Quantizer (stub — real int8 quantization requires WASM embedder).
  const int8Stub: number[] = taxonomyTokens.map((t) => (t.length % 128) - 64);

  return {
    PIIFilteredText: filtered.filteredText,
    structuredEnvelope: {
      ...envelope,
      abuseDetected: filtered.abuseDetected,
    },
    int8Vector: int8Stub,
    modelVersion: 'all-MiniLM-L6-v2-v1',
  };
}

function extractTaxonomyTokens(text: string): string[] {
  // Placeholder: closed-vocabulary extraction from reference-phrase dictionary.
  // Full dictionary lives in `reference-phrases.json`; this is a minimal in-tree stub.
  return text.split(/\s+/).filter((w) => w.length > 2);
}

function classifyIntent(
  text: string,
  tokens: string[],
): {
  serviceType?: string;
  subject?: string;
  time?: string;
  language?: string;
  audience?: string;
  urgency?: string;
} {
  // Placeholder: cosine similarity against `reference-phrases.json`.
  // Benchmark gap: accuracy unmeasured (TKT-106i v0.1 synthetic F1=58.33%); production requires verified gate.
  return {
    serviceType: 'tutoring',
    subject: 'math',
    language: 'en',
  };
}
