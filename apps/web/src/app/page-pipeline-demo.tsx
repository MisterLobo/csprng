'use client';

import { useState } from 'react';
import {
  runClientPipeline,
  formatEnvelopeWithConfidence,
  type PipelinePayload,
} from '../lib/auth/search-pipeline/client-pipeline';
import { WASM_PARSER_SAFETY_ERROR } from '../lib/auth/search-pipeline/wasm-parser';
import {
  ProviderCards,
  toProviderCards,
  type ProviderCard,
} from './discovery/components/provider-card';

/**
 * TKT-106m — C2 discovery wiring for the root page's NL search box.
 *
 * Flow: query → TKT-106a `runClientPipeline` (on-device envelope/vector,
 * HF opt-in path) → POST of the `PipelinePayload` ONLY to the
 * ranked-results endpoint → ranked providers render as C2 provider cards
 * per the TKT-051b card contract (provider name + availability indicator;
 * visual shape from the TKT-044 `client-discovery.html` mockup).
 *
 * Fallback (never a blank page): a pipeline rejection (safety
 * fail-closed), a ranked-fetch failure (404 / non-ok / malformed — the
 * expected path today, no endpoint exists), or a pipeline hard error
 * renders the TKT-051 direct-supply discovery view instead. When both
 * paths are down, an explicit empty-state message is shown.
 *
 * Privacy: zero raw (unfiltered) NL on the wire. The ranked body carries
 * only `{structuredEnvelope, modelVersion}` (ADR-035 Option G — envelope-only,
 * no text, no vector). The direct-supply fallback posts nothing at all.
 *
 * Origin (TKT-290a): both discovery calls resolve under the WEB origin,
 * at the relative paths `/api/discovery/ranked` and
 * `/api/discovery/providers`. Each is a same-origin Next.js route
 * handler that reads the session cookie server-side and forwards to the
 * gateway's discovery endpoint. The browser no longer resolves the
 * gateway origin for these two calls.
 *
 * Authorization (TKT-290a): the browser sends NO `Authorization` header
 * for these calls. The Core JWT lives in the durable `csprng_auth_token`
 * cookie, which is `HttpOnly` — JavaScript cannot read it, and a hard
 * refresh resets the TKT-070 in-memory token cache that used to hold the
 * bearer, which is why a refreshed page used to send the call
 * header-less, take the gateway's fail-closed 401 and fall back to an
 * empty result. The proxy attaches `Authorization: Bearer <cookie>`
 * server-side instead, so the JWT never reaches the browser and the
 * endpoint's auth is never disabled.
 *
 * Tenant binding is server-side from the authenticated session: this page
 * types no tenant identifier and posts no tenant field.
 */

/**
 * Stub contract (TKT-106m decision 2026-10-10) — placeholder paths.
 * Same-origin relative paths (TKT-290a): each is a Next.js route handler
 * under `app/api/discovery/` that reads the session cookie server-side
 * and forwards to the gateway's discovery endpoint.
 */
const RANKED_RESULTS_ENDPOINT = '/api/discovery/ranked';
const DIRECT_SUPPLY_ENDPOINT = '/api/discovery/providers';

/**
 * POST only the envelope + model version to the ranked-results endpoint
 * (ADR-035 Option G — no text, no vector). Any failure — non-ok status,
 * malformed body, network error — resolves to an empty list so the caller
 * falls back to direct supply.
 */
async function fetchRankedProviders(
  payload: PipelinePayload,
): Promise<ProviderCard[]> {
  try {
    const response = await fetch(RANKED_RESULTS_ENDPOINT, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        structuredEnvelope: payload.structuredEnvelope,
        modelVersion: payload.modelVersion,
        ...(payload.intentConfidence !== undefined
          ? { intentConfidence: payload.intentConfidence }
          : {}),
      }),
    });
    if (!response.ok) return [];
    return toProviderCards(await response.json());
  } catch {
    return [];
  }
}

/**
 * TKT-051 direct-supply discovery read. Carries no query at all — the
 * fallback browses supply rather than searching it, so not even filtered
 * text leaves the page on this path.
 */
async function fetchDirectSupply(): Promise<ProviderCard[]> {
  try {
    const response = await fetch(DIRECT_SUPPLY_ENDPOINT);
    if (!response.ok) return [];
    return toProviderCards(await response.json());
  } catch {
    return [];
  }
}

export function PipelineDemo() {
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(false);
  const [resultText, setResultText] = useState<string | null>(null);
  /** null = nothing fetched yet; [] = fetched, both paths empty. */
  const [cards, setCards] = useState<ProviderCard[] | null>(null);

  async function handleSearch() {
    const text = query.trim();
    if (!text) return;
    setLoading(true);
    setResultText(null);
    setCards(null);

    let payload: PipelinePayload | undefined;
    try {
      payload = await runClientPipeline(text, { useHfParser: true });
    } catch (e) {
      const message = e instanceof Error ? e.message : String(e);
      // Safety fail-closed: surface the exact rejection verbatim (no
      // fallback rewrite). Availability failures keep the generic retry
      // copy. Either way the page still renders the direct-supply view.
      if (message === WASM_PARSER_SAFETY_ERROR) {
        setResultText(message);
      } else {
        setResultText(
          `We couldn't complete the search right now. Please try again shortly.`,
        );
      }
    }

    if (payload !== undefined) {
      console.log(
        'Pipeline result (JSON):',
        JSON.stringify(
          {
            envelope: payload.structuredEnvelope,
            confidence: payload.intentConfidence ?? null,
            modelVersion: payload.modelVersion,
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
          `Results prepared securely (version ${payload.modelVersion}).`,
      );

      const ranked = await fetchRankedProviders(payload);
      if (ranked.length > 0) {
        setCards(ranked);
        setLoading(false);
        return;
      }
    }

    // Fallback: TKT-051 direct-supply discovery view. A both-down page
    // renders the explicit empty state, never a blank surface.
    const direct = await fetchDirectSupply();
    setCards(direct);
    setLoading(false);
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
        <div
          data-testid="result-text"
          className="mt-4 rounded-lg bg-slate-50 px-4 py-3 text-xs text-slate-600 dark:bg-slate-800 dark:text-slate-300"
        >
          <strong>Result:</strong> {resultText}
        </div>
      )}
      {cards !== null && <ProviderCards cards={cards} />}
      <div className="mt-2 text-[11px] text-slate-400">
        Your search stays private. Only filtered, structured results are shared.
      </div>
    </div>
  );
}
