'use client';

import { useState } from 'react';
import {
  runClientPipeline,
  formatEnvelopeWithConfidence,
  type PipelinePayload,
} from '../lib/auth/search-pipeline/client-pipeline';
import { WASM_PARSER_SAFETY_ERROR } from '../lib/auth/search-pipeline/wasm-parser';
import { gatewayBase } from '@/lib/auth/api';
import { getCachedToken } from '@/lib/token-store';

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
 * the four `PipelinePayload` fields exactly, with `int8Vector` encoded
 * array-safe (`Array.from` — a bare `JSON.stringify` of an `Int8Array`
 * emits an object map, not an array). The direct-supply fallback posts
 * nothing at all.
 *
 * Origin (TKT-106o cross-surface F3): the gateway is the ONLY backend
 * origin, so both discovery calls resolve through `gatewayBase()`. A bare
 * relative `/api/v1/...` path has no rewrite on the web origin (verified:
 * `apps/web/next.config.js` carries none) and 404s before ever reaching
 * the gateway at `:3001`.
 *
 * Authorization (TKT-106o cross-surface F2): the ranked endpoint fails
 * closed 401 without a bearer carrying a `tenant_id` claim
 * (`apps/gateway/src/discovery/backends.ts:224`), so the session's Core
 * JWT rides as `Authorization: Bearer <token>` on both calls. The token
 * is read from the TKT-070 in-memory cache (`getCachedToken`,
 * `@/lib/token-store`) — the same accessor every other authenticated
 * client call uses. This landing page can be visited unauthenticated:
 * with no token in memory the request goes out header-less, the gateway
 * 401s, and the page falls back exactly as it does for any other
 * failure. No token is fabricated and the endpoint's auth is never
 * disabled — the ranked path genuinely requires an authenticated session.
 *
 * Tenant binding is server-side from the authenticated session: this page
 * types no tenant identifier and posts no tenant field.
 */

/**
 * Stub contract (TKT-106m decision 2026-10-10) — placeholder paths.
 * Resolved against `gatewayBase()` so they reach the gateway origin
 * (TKT-106o cross-surface F3), never the web origin.
 */
const RANKED_RESULTS_ENDPOINT = '/api/v1/discovery/ranked';
const DIRECT_SUPPLY_ENDPOINT = '/api/v1/discovery/providers';

/**
 * Authorization header for a discovery call (TKT-106o cross-surface F2).
 *
 * The Core JWT lives in the TKT-070 in-memory token cache — set by login
 * (`auth/login/page.tsx:141`) and read by every authenticated client call
 * through this same accessor (`lib/auth/api.ts:333` `getBearerToken`).
 *
 * An unauthenticated visitor has no token in memory (the HttpOnly session
 * cookie is server-side only and is never exposed to JS, per
 * `api/auth/session/route.ts`). That is the honest state: this page is a
 * public landing surface, the ranked endpoint requires an authenticated
 * session, and with no token the call goes out header-less, the gateway
 * answers 401, and the page falls back to direct supply exactly as it
 * does for any other failure. No token is fabricated, and the endpoint's
 * auth is never disabled.
 */
function discoveryHeaders(): Record<string, string> {
  const token = getCachedToken();
  return token !== null ? { Authorization: `Bearer ${token}` } : {};
}

/** C2 provider card — TKT-051b card contract: name + availability indicator. */
interface ProviderCard {
  readonly name: string;
  readonly availability: string;
}

/** Explicit empty state — a both-down page is never blank. */
const EMPTY_STATE_MESSAGE =
  'No providers are available right now. Please try again shortly.';

/** Unwrap the provider list from either response shape (stub adapter). */
function extractList(raw: unknown): unknown[] {
  if (Array.isArray(raw)) return raw;
  if (typeof raw === 'object' && raw !== null) {
    const providers = (raw as { providers?: unknown }).providers;
    if (Array.isArray(providers)) return providers;
  }
  return [];
}

/** Adopt only well-formed entries; malformed entries are dropped, never rendered. */
function toProviderCards(raw: unknown): ProviderCard[] {
  const cards: ProviderCard[] = [];
  for (const entry of extractList(raw)) {
    if (typeof entry !== 'object' || entry === null) continue;
    const name = (entry as { name?: unknown }).name;
    if (typeof name !== 'string' || name.trim() === '') continue;
    const availability = (entry as { availability?: unknown }).availability;
    cards.push({
      name,
      availability:
        typeof availability === 'string' && availability.trim() !== ''
          ? availability
          : 'Availability unknown',
    });
  }
  return cards;
}

/**
 * POST only the `PipelinePayload` (the four fields exactly, plus optional
 * `intentConfidence`) to the ranked-results endpoint. Any failure —
 * non-ok status, malformed body, network error — resolves to an empty
 * list so the caller falls back to direct supply.
 */
async function fetchRankedProviders(
  payload: PipelinePayload,
): Promise<ProviderCard[]> {
  try {
    const response = await fetch(`${gatewayBase()}${RANKED_RESULTS_ENDPOINT}`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        ...discoveryHeaders(),
      },
      body: JSON.stringify({
        PIIFilteredText: payload.PIIFilteredText,
        structuredEnvelope: payload.structuredEnvelope,
        int8Vector: Array.from(payload.int8Vector),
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
    const response = await fetch(`${gatewayBase()}${DIRECT_SUPPLY_ENDPOINT}`, {
      headers: discoveryHeaders(),
    });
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
      {cards !== null &&
        (cards.length > 0 ? (
          <ul
            data-testid="provider-cards"
            className="mt-4 grid gap-3 sm:grid-cols-2"
            aria-label="Providers"
          >
            {cards.map((card) => (
              <li
                key={card.name}
                data-testid="provider-card"
                className="rounded-xl border border-slate-200 bg-white px-4 py-3 shadow-sm dark:border-slate-700 dark:bg-slate-900"
              >
                <div
                  data-testid="provider-name"
                  className="text-sm font-semibold text-slate-800 dark:text-slate-100"
                >
                  {card.name}
                </div>
                <div
                  data-testid="provider-availability"
                  className="mt-1 text-xs text-slate-500 dark:text-slate-400"
                >
                  {card.availability}
                </div>
              </li>
            ))}
          </ul>
        ) : (
          <p
            data-testid="empty-state"
            role="status"
            className="mt-4 rounded-lg bg-slate-50 px-4 py-3 text-xs text-slate-600 dark:bg-slate-800 dark:text-slate-300"
          >
            {EMPTY_STATE_MESSAGE}
          </p>
        ))}
      <div className="mt-2 text-[11px] text-slate-400">
        Your search stays private. Only filtered, structured results are shared.
      </div>
    </div>
  );
}
