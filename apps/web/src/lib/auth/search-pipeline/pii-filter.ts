/**
 * Client-side PII + safety filter (TKT-106a Phase 1 — Stage 1).
 * Deterministic, no ML, runs on raw NL before embedder/intention parser.
 * License: Apache-2.0 (clear, GREEN — docs/architecture/license-policy.md).
 * References: ADR-018 D2 (`search-pipeline.md:98`, `consumer-discovery.md:134`);
 * TKT-106a AC: no text reaches server (`PII-filtered_text` only).
 */
export interface FilterResult {
  filteredText: string;
  exclusions: string[];
  safe: boolean;
  abuseDetected: boolean;
}

// Regex patterns (language-agnostic) for PII detection.
const PII_PATTERNS = {
  email: /[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}/g,
  phone:
    /(?:\+?\d{1,3}[\s.-]?)?(?:\(?\d{2,4}\)?[\s.-]?)?\d{3,4}[\s.-]?\d{3,4}/g,
  url: /https?:\/\/[^\s]+/g,
  address: /(?:\d+\s+[A-Z][a-z]+(?:\s+[A-Z][a-z]+)*)/g,
};

// Multilingual common first names (top-N across platform languages) — placeholder set.
// Expanded dictionary lives in reference-phrase dictionary file.
const COMMON_FIRST_NAMES = new Set([
  'ana',
  'maria',
  'juan',
  'pedro',
  'lucas',
  'sofia',
  'camila',
  'alex',
  'jordan',
  'taylor',
  'morgan',
  'chen',
  'wei',
  'li',
]);

// Safety filter: controlled/abuse topic keywords (placeholder — expanded per policy).
const ABUSE_KEYWORDS = new Set([
  'hate',
  'violence',
  'threat',
  'abuse',
  'harassment',
]);

function detectPII(text: string): { exclusions: string[]; remaining: string } {
  const exclusions: string[] = [];
  let remaining = text;

  for (const [type, pattern] of Object.entries(PII_PATTERNS)) {
    remaining = remaining.replace(pattern, (match: string) => {
      exclusions.push(`${type}:${match.trim()}`);
      return '';
    });
  }

  // Simple name-blinding heuristics: common names + capitalization/co-occurrence.
  // This is a lightweight approximation; full dictionary-based filtering uses
  // reference phrases across taxonomy tokens, not name lists alone.
  const words = remaining.split(/\s+/);
  const blindedWords = words.map((w) => {
    const lower = w.toLowerCase();
    if (COMMON_FIRST_NAMES.has(lower)) {
      exclusions.push(`name:${w}`);
      return '[BLINDED]';
    }
    return w;
  });
  remaining = blindedWords.join(' ');

  return { exclusions, remaining: remaining.trim() };
}

function detectAbuse(text: string): boolean {
  const words = text.toLowerCase().split(/\s+/);
  return words.some((w) => ABUSE_KEYWORDS.has(w));
}

/** Public filter interface for Phase 1. */
export function filterPIIAndSafety(text: string): FilterResult {
  const { exclusions, remaining } = detectPII(text);
  const safe = !detectAbuse(text);
  const abuseDetected = !safe;

  // Post-filter: if PII removal empties text, retain taxonomy-token placeholder.
  const finalFiltered = remaining.length > 0 ? remaining : '[FILTERED]';

  return {
    filteredText: finalFiltered,
    exclusions,
    safe,
    abuseDetected,
  };
}
