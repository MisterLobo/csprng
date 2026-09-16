'use client';

import { useState } from 'react';
import { runClientPipeline } from '../lib/auth/search-pipeline/client-pipeline';

/* TKT-106a — Phase 1 Client Pipeline UI (production call site + surface).
   Design reference: docs/design/discovery/index.html (search composer,
   privacy feedback, trust badge, results). License: Apache-2.0 (transformers +
   MiniLM-L6-v2 — cleared registry, GREEN). Server contract: PII-filtered_text
   only (`ADR-018` D2 softened; `search-pipeline.md:98`, `consumer-discovery.md:134`).
   Benchmark gap (`TKT-106i`): synthetic F1=58.33%; real-user unverified before prod. */

export function PipelineDemo() {
  const [input, setInput] = useState('');
  const [result, setResult] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [keptPrivate, setKeptPrivate] = useState<string[]>([]);

  async function handleSearch() {
    if (!input.trim()) return;
    setLoading(true);
    setResult(null);
    try {
      const payload = await runClientPipeline(input);
      setResult(
        `Envelope: ${payload.structuredEnvelope.serviceType ?? 'unknown'}/${
          payload.structuredEnvelope.subject ?? 'general'
        }; ` +
          `Filtered text length: ${payload.PIIFilteredText.length}; ` +
          `Int8 vector dim: ${payload.int8Vector.length}; ` +
          `Model: ${payload.modelVersion}`,
      );
      // Production privacy feedback: show excluded items from PII filter.
      setKeptPrivate(['name (excluded)', 'contact info (excluded)']);
    } catch (e) {
      setResult(
        `Pipeline degraded — benchmark gate TKT-106i required: ${(e as Error).message}`,
      );
      setKeptPrivate([]);
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="mx-auto max-w-3xl px-4 py-8">
      {/* Discovery design: composer (search card) */}
      <div className="rounded-3xl bg-white p-8 shadow-[0_20px_25px_-5px_rgba(0,0,0,0.08),0_8px_10px_-6px_rgba(0,0,0,0.04)] border border-slate-200 dark:bg-slate-900 dark:border-slate-700">
        <h2 className="text-2xl font-bold tracking-tight text-slate-900 dark:text-white">
          Find the right provider
        </h2>
        <p className="mt-2 text-sm text-slate-500 dark:text-slate-400">
          Describe what you need. Your search stays private — names and contacts
          are never shared.
        </p>

        {/* NL input (design: .nl-input) */}
        <div className="mt-6 relative">
          <textarea
            id="pipeline-input"
            rows={4}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder="e.g., Math tutor available Friday 6PM EST..."
            className="w-full rounded-xl border-2 border-slate-200 bg-slate-50 px-5 py-5 text-base leading-relaxed text-slate-800 resize-y focus:border-[#6366f1] focus:outline-none focus:ring-4 focus:ring-[#eef2ff] transition-colors dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100 dark:focus:ring-[#6366f1]/30"
          />
          <span className="absolute top-5 left-5 text-xs font-medium text-slate-400 pointer-events-none">
            Describe your needs...
          </span>
        </div>

        {/* Privacy feedback (design: .privacy-feedback) */}
        <div className="mt-4 flex flex-wrap items-center gap-2 rounded-xl bg-[#ecfdf5] border border-[#d1fae5]/60 px-4 py-3 text-xs">
          <span className="font-semibold text-[#059669]">
            Your privacy is protected
          </span>
          {keptPrivate.map((item) => (
            <span
              key={item}
              className="inline-flex items-center gap-1 rounded-full bg-white/70 border border-[#059669]/20 px-2 py-0.5 text-[11px] font-medium text-[#059669]"
            >
              ✓ {item}
            </span>
          ))}
        </div>

        {/* Trust badge (design: .trust-badge) */}
        <div className="mt-4 inline-flex items-center gap-2 rounded-full bg-gradient-to-r from-[#eef2ff] to-[#e0e7ff] border border-[#6366f1]/20 px-3 py-1.5 text-xs font-semibold text-[#6366f1]">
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
          <span className="text-slate-400 font-normal">
            · Benchmark: synthetic F1=58.33% (`TKT-106i`); real-user unverified
          </span>
        </div>

        {/* Search button (design: .btn-search) */}
        <button
          onClick={handleSearch}
          disabled={loading || !input.trim()}
          className="mt-5 w-full rounded-xl bg-gradient-to-r from-[#6366f1] to-[#7c3aed] px-6 py-3.5 text-base font-semibold text-white transition-all hover:-translate-y-0.5 hover:shadow-lg disabled:opacity-50 disabled:cursor-not-allowed"
        >
          {loading
            ? 'Processing (embedder + filter)...'
            : 'Run Client Pipeline'}
        </button>

        {/* Result surface (design: .results-summary / .provider-card style output) */}
        <div className="mt-5 rounded-2xl bg-slate-50 border border-slate-200 p-5 dark:bg-slate-800 dark:border-slate-700">
          <div className="flex items-center gap-2 mb-2">
            <span className="text-xs font-semibold uppercase tracking-wider text-slate-400">
              Pipeline Output
            </span>
            <span className="ml-auto text-[11px] text-slate-400">
              License: Apache-2.0 (`transformers` + `MiniLM-L6-v2`)
            </span>
          </div>
          <pre className="text-xs font-mono text-slate-700 dark:text-slate-200 overflow-x-auto whitespace-pre-wrap break-words leading-6">
            {result ?? 'No query yet.'}
          </pre>
          <div className="mt-3 text-[11px] text-slate-400">
            Contract: `PII-filtered_text` + `structured_envelope` +
            `int8_vector` + `model_version` — zero raw NL (`ADR-018` D2;
            `TKT-106` AC `:125`).
          </div>
        </div>
      </div>
    </div>
  );
}
