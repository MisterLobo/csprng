'use client';

import { useState } from 'react';
import {
  runClientPipeline,
  formatEnvelopeWithConfidence,
} from '../lib/auth/search-pipeline/client-pipeline';
import { WASM_PARSER_SAFETY_ERROR } from '../lib/auth/search-pipeline/wasm-parser';

export function PipelineDemo() {
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(false);
  const [resultText, setResultText] = useState<string | null>(null);

  async function handleSearch() {
    const text = query.trim();
    if (!text) return;
    setLoading(true);
    setResultText(null);
    try {
      const payload = await runClientPipeline(text, { useHfParser: true });
      console.log(
        'Pipeline result (JSON):',
        JSON.stringify(
          {
            filteredText: payload.PIIFilteredText,
            envelope: payload.structuredEnvelope,
            confidence: payload.intentConfidence ?? null,
            modelVersion: payload.modelVersion,
            vectorLength: payload.int8Vector.length,
            vectorPreview: Array.from(payload.int8Vector.slice(0, 8)),
          },
          null,
          2,
        ),
      );
      const matchSummary = formatEnvelopeWithConfidence(
        payload.structuredEnvelope,
        payload.intentConfidence,
      );
      setResultText(
        `Found matches for: ${matchSummary}; ` +
          `Filtered from ${payload.PIIFilteredText.length} characters; ` +
          `Results prepared securely (version ${payload.modelVersion}).`,
      );
    } catch (e) {
      const message = e instanceof Error ? e.message : String(e);
      // Safety fail-closed: surface the exact rejection verbatim (no fallback,
      // no generic rewrite). Availability failures keep the generic retry copy.
      if (message === WASM_PARSER_SAFETY_ERROR) {
        setResultText(message);
      } else {
        setResultText(
          `We couldn't complete the search right now. Please try again shortly.`,
        );
      }
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="rounded-2xl border border-slate-200 bg-white p-6 shadow-sm dark:border-slate-700 dark:bg-slate-900">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          handleSearch();
        }}
      >
        <textarea
          id="pipeline-query"
          rows={3}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Describe your needs..."
          className="w-full rounded-xl border-2 border-slate-200 bg-slate-50 px-4 py-4 text-sm text-slate-800 shadow-sm transition-colors focus:border-[#6366f1] focus:outline-none focus:ring-4 focus:ring-[#eef2ff] resize-y dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100 dark:focus:ring-[#6366f1]/30"
        />
        <button
          type="submit"
          disabled={loading || !query.trim()}
          className="mt-4 w-full rounded-lg bg-gradient-to-r from-[#6366f1] to-[#7c3aed] px-6 py-2.5 text-sm font-medium text-white transition-all hover:-translate-y-0.5 hover:shadow-lg disabled:opacity-50 disabled:cursor-not-allowed"
        >
          {loading ? 'Searching...' : 'Search providers'}
        </button>
      </form>
      {resultText && (
        <div className="mt-4 rounded-lg bg-slate-50 px-4 py-3 text-xs text-slate-600 dark:bg-slate-800 dark:text-slate-300">
          <strong>Result:</strong> {resultText}
        </div>
      )}
      <div className="mt-2 text-[11px] text-slate-400">
        Your search stays private. Only filtered, structured results are shared.
      </div>
    </div>
  );
}
