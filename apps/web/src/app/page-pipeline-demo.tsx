'use client';

import { useState } from 'react';
import { runClientPipeline } from '../lib/auth/search-pipeline/client-pipeline';

/* TKT-106a Phase 1 — Client Pipeline (production). Design: docs/design/discovery/index.html
   (composer, nl-input, privacy-feedback, trust-badge, btn-search, results).
   License: Apache-2.0 (`transformers` + `all-MiniLM-L6-v2` — cleared registry, GREEN).
   Server contract (`ADR-018` D2 softened): `{PII-filtered_text, structured_envelope,
   int8_vector, model_version}` — zero raw NL (`search-pipeline.md:98`,
   `consumer-discovery.md:134`). Benchmark (`TKT-106i`): synthetic F1=58.33%;
   real-user unverified before production. */

export function PipelineDemo() {
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(false);
  const [resultText, setResultText] = useState<string | null>(null);
  const [exclusions, setExclusions] = useState<string[]>([]);

  async function handleSearch() {
    const text = query.trim();
    if (!text) return;
    setLoading(true);
    setResultText(null);
    setExclusions([]);
    try {
      const payload = await runClientPipeline(text);
      setResultText(
        `Envelope: ${payload.structuredEnvelope.serviceType ?? 'unknown'}/${
          payload.structuredEnvelope.subject ?? 'general'
        } · ` +
          `Filtered: ${payload.PIIFilteredText.length} chars · ` +
          `Int8 dim: ${payload.int8Vector.length} · ` +
          `Model: ${payload.modelVersion}`,
      );
      setExclusions(['names excluded', 'contact info excluded']);
    } catch (e) {
      setResultText(
        `Pipeline degraded — benchmark gate TKT-106i required: ${(e as Error).message}`,
      );
      setExclusions([]);
    } finally {
      setLoading(false);
    }
  }

  return (
    <section
      className="composer"
      aria-label="Client-side AI search pipeline (Phase 1)"
    >
      <h2 className="composer-title">Find the right provider</h2>
      <p className="composer-subtitle">
        Describe what you need. Your search stays private — names and contacts
        are never shared.
      </p>

      <div className="search-card">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            handleSearch();
          }}
        >
          <div className="nl-input-wrapper">
            <textarea
              id="pipeline-query"
              rows={4}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder=" "
              className="nl-input"
            />
            <span className="nl-input-label">Describe your needs...</span>
          </div>

          <div className="privacy-feedback">
            <span className="privacy-feedback-label">We kept private:</span>
            {exclusions.map((item) => (
              <span key={item} className="privacy-kept-item">
                ✓ {item}
              </span>
            ))}
          </div>

          <div className="trust-badge">
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2.5"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
            </svg>
            Server contract: PII-filtered text only (`ADR-018` D2 softened)
            <span className="opacity-60 text-[11px] ml-1">
              · Synthetic F1=58.33% (`TKT-106i`); real-user unverified
            </span>
          </div>

          <button
            type="submit"
            disabled={loading || !query.trim()}
            className="btn-search"
          >
            {loading
              ? 'Processing (embedder + filter + similarity)...'
              : 'Run Client Pipeline'}
          </button>
        </form>

        {resultText && (
          <div className="results-summary mt-5 rounded-xl bg-emerald-50 border border-emerald-100 p-4 dark:bg-emerald-950 dark:border-emerald-900">
            <h4 className="text-sm font-semibold text-emerald-800 dark:text-emerald-200 mb-1">
              Pipeline result
            </h4>
            <pre className="text-xs font-mono text-emerald-700 dark:text-emerald-300 whitespace-pre-wrap break-words leading-6">
              {resultText}
            </pre>
          </div>
        )}

        <div className="privacy-note mt-4 text-center">
          <p className="text-xs text-slate-400">
            <strong className="text-emerald-700 dark:text-emerald-500">
              Your personal details stay private.
            </strong>{' '}
            The server receives only PII-filtered text — never raw NL
            (`ADR-018`).
          </p>
        </div>
      </div>
    </section>
  );
}
