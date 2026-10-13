/**
 * TKT-106m — C2 search-box wiring spec for the root page's NL search box
 * (`page-pipeline-demo.tsx`, mounted by `page.tsx`).
 *
 * Offline/stubbed only: `runClientPipeline` is mocked (no model download,
 * no WASM parser, no network) and global `fetch` is mocked, so the
 * assertions below describe the real component's own wiring — which
 * fields it puts on the wire and what it renders per response state —
 * without touching the network at all.
 *
 * Cases:
 *  (a) ranked render — the ranked endpoint answers with providers, and
 *      the page renders C2 provider cards (name + availability
 *      indicator) instead of the old single result-text line.
 *  (b) fallback render — the ranked POST fails (404, the expected path
 *      today: no ranked endpoint exists) and the page renders the
 *      TKT-051 direct-supply cards. POSITIVE render assertion; never a
 *      blank page.
 *  (c) both-down — ranked AND direct supply both fail; an explicit
 *      empty-state message is rendered, never a blank page.
 *  (d) wire contract — the posted body carries the four
 *      `PipelinePayload` fields exactly with `int8Vector` array-safe,
 *      zero raw (unfiltered) NL, and no tenant field of any spelling.
 *  (e) safety fail-closed — a `WASM_PARSER_SAFETY_ERROR` rejection is
 *      surfaced verbatim (no rewrite) while the page still renders.
 *  (f) origin (TKT-106o cross-surface F3) — the ranked POST and the
 *      direct-supply GET both resolve through `gatewayBase()`, so they
 *      reach the gateway origin, never a bare relative path on the web
 *      origin (which 404s: `apps/web/next.config.js` has no `/api/v1`
 *      rewrite).
 *  (g) authorization (TKT-106o cross-surface F2) — the ranked POST
 *      carries `Authorization: Bearer <token>` when the session's Core
 *      JWT is in the TKT-070 in-memory token cache; an unauthenticated
 *      visitor (no token in memory) sends no Authorization header at
 *      all — the ranked endpoint's fail-closed 401 then lands on the
 *      same fallback as any other failure. No token is fabricated.
 *
 * Plain DOM assertions only — the workspace ships no jest-dom matchers.
 */
import { render, screen, waitFor, fireEvent } from '@testing-library/react';

import { PipelineDemo } from './page-pipeline-demo';
import {
  LEXICAL_FALLBACK_MODEL_VERSION,
  type PipelinePayload,
} from '../lib/auth/search-pipeline/client-pipeline';
import { WASM_PARSER_SAFETY_ERROR } from '../lib/auth/search-pipeline/wasm-parser';
import { setCachedToken } from '@/lib/token-store';

// ---------------------------------------------------------------------------
// Pipeline mock — the REAL module is replaced so no HF model, no WASM
// parser, and no reference-phrase network is ever touched. The mock
// returns a landed-shaped `PipelinePayload` (four fields + optional
// `intentConfidence`) exactly as `client-pipeline.ts:29-56` defines it.
// ---------------------------------------------------------------------------

const mockRunClientPipeline = jest.fn<Promise<PipelinePayload>, [string]>();
let mockPipelineRejection: Error | null = null;

jest.mock('../lib/auth/search-pipeline/client-pipeline', () => ({
  runClientPipeline: jest.fn(async () => {
    throw new Error('replaced below');
  }),
  formatEnvelopeWithConfidence: () => 'tutoring/math',
  WASM_PARSER_MODEL_VERSION: 'parser-wasm-qwen3-hash-384-v1',
  LEXICAL_FALLBACK_MODEL_VERSION: 'lexical-taxonomy-384-v1',
}));

// ---------------------------------------------------------------------------
// Fetch mock — the ranked POST and the direct-supply GET both land here.
// ---------------------------------------------------------------------------

interface CapturedRequest {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: Record<string, unknown> | null;
}

const capturedRequests: CapturedRequest[] = [];
/** Ranked-endpoint status: 200 answers with providers, anything else fails. */
let rankedStatus = 200;
/** Direct-supply status: 200 answers with providers, anything else fails. */
let directStatus = 200;

const RANKED_PROVIDERS = [
  { name: 'Maya Rodriguez', availability: 'Next available: Today' },
  { name: 'James Chen', availability: 'Next available: Tomorrow' },
];

const DIRECT_PROVIDERS = [
  { name: 'Sarah Park', availability: 'Next available: Today' },
  { name: 'David Williams', availability: 'Next available: Wednesday' },
];

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const mockFetch = jest.fn(
  async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? 'GET';
    const body =
      typeof init?.body === 'string'
        ? (JSON.parse(init.body) as Record<string, unknown>)
        : null;
    capturedRequests.push({
      url,
      method,
      headers: (init?.headers ?? {}) as Record<string, string>,
      body,
    });
    if (url.includes('/ranked')) {
      return jsonResponse(
        rankedStatus,
        rankedStatus === 200 ? { providers: RANKED_PROVIDERS } : {},
      );
    }
    if (url.includes('/providers')) {
      return jsonResponse(
        directStatus,
        directStatus === 200 ? { providers: DIRECT_PROVIDERS } : {},
      );
    }
    throw new Error(`unmocked fetch: ${url}`);
  },
);

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

/** Raw NL as typed — contains PII that must never reach the wire. */
const RAW_QUERY = 'john@example.com needs a math tutor for Friday 6pm';

/**
 * Dev gateway origin (`:3001`, `apps/web/scripts/dev.sh:37`). Every
 * discovery call must resolve under this origin via `gatewayBase()` —
 * case (f) asserts the exact URLs.
 */
const GATEWAY_ORIGIN = 'http://gateway.test:3001';

/** A landed-shaped session Core JWT (opaque; only its presence matters). */
const SESSION_JWT = 'session.core.jwt.opaque';

/** The pipeline's output: PII-filtered, envelope + quantized vector. */
function pipelinePayload(): PipelinePayload {
  const vector = new Int8Array(384);
  for (let i = 0; i < vector.length; i++) vector[i] = (i % 128) - 64;
  return {
    PIIFilteredText: 'needs a math tutor for Friday 6pm',
    structuredEnvelope: { serviceType: 'tutoring', subject: 'math' },
    int8Vector: vector,
    modelVersion: LEXICAL_FALLBACK_MODEL_VERSION,
  };
}

/** Type the query, submit, and wait for the first terminal render. */
async function search(): Promise<void> {
  render(<PipelineDemo />);
  fireEvent.change(screen.getByPlaceholderText('Describe your needs...'), {
    target: { value: RAW_QUERY },
  });
  fireEvent.click(screen.getByRole('button', { name: /Search providers/ }));
  await waitFor(() => expect(screen.getByTestId('result-text')).toBeTruthy());
}

function providerNames(): string[] {
  return screen
    .queryAllByTestId('provider-name')
    .map((el) => el.textContent ?? '');
}

beforeEach(() => {
  capturedRequests.length = 0;
  rankedStatus = 200;
  directStatus = 200;
  mockPipelineRejection = null;
  mockRunClientPipeline.mockReset();
  mockRunClientPipeline.mockImplementation(async () => {
    if (mockPipelineRejection !== null) throw mockPipelineRejection;
    return pipelinePayload();
  });
  // The factory above cannot see this module's consts (hoisting), so the
  // real implementation is re-bound here on the mocked export.
  (
    jest.requireMock('../lib/auth/search-pipeline/client-pipeline') as {
      runClientPipeline: typeof mockRunClientPipeline;
    }
  ).runClientPipeline = mockRunClientPipeline;
  global.fetch = mockFetch as unknown as typeof fetch;
  // (f) The dev gateway origin — `gatewayBase()` reads this at call time.
  process.env['NEXT_PUBLIC_GATEWAY_URL'] = GATEWAY_ORIGIN;
  // (g) Unauthenticated by default: no token in the TKT-070 in-memory
  // cache. Authenticated cases set it explicitly.
  setCachedToken(null);
});

afterAll(() => {
  delete process.env['NEXT_PUBLIC_GATEWAY_URL'];
});

// ---------------------------------------------------------------------------
// (a) Ranked render
// ---------------------------------------------------------------------------

describe('pipeline-demo — C2 ranked render (TKT-106m)', () => {
  it('(a) renders ranked results as C2 provider cards with availability indicators', async () => {
    await search();

    const cards = screen.queryAllByTestId('provider-card');
    expect(cards).toHaveLength(RANKED_PROVIDERS.length);
    expect(providerNames()).toEqual(['Maya Rodriguez', 'James Chen']);
    expect(screen.getByText('Next available: Today')).toBeTruthy();
    expect(screen.getByText('Next available: Tomorrow')).toBeTruthy();

    // The ranked POST happened and the direct-supply fallback did not.
    const rankedPost = capturedRequests.find((r) => r.url.includes('/ranked'));
    expect(rankedPost?.method).toBe('POST');
    expect(
      capturedRequests.filter((r) => r.url.includes('/providers')),
    ).toHaveLength(0);
  });

  // -------------------------------------------------------------------------
  // (b) Fallback render — ranked endpoint down (404 today: none exists)
  // -------------------------------------------------------------------------

  it('(b) fallback: renders direct-supply provider cards when the ranked fetch fails', async () => {
    rankedStatus = 404;

    await search();

    const cards = screen.queryAllByTestId('provider-card');
    expect(cards).toHaveLength(DIRECT_PROVIDERS.length);
    expect(providerNames()).toEqual(['Sarah Park', 'David Williams']);
    expect(screen.getByText('Next available: Today')).toBeTruthy();
    expect(screen.queryByTestId('empty-state')).toBeNull();

    const rankedPost = capturedRequests.find((r) => r.url.includes('/ranked'));
    expect(rankedPost?.method).toBe('POST');
    const directGet = capturedRequests.find((r) =>
      r.url.includes('/providers'),
    );
    expect(directGet?.method).toBe('GET');
  });

  // -------------------------------------------------------------------------
  // (c) Both-down — explicit empty state, never blank
  // -------------------------------------------------------------------------

  it('(c) both-down: renders an explicit empty-state message, never a blank page', async () => {
    rankedStatus = 500;
    directStatus = 500;

    await search();

    expect(screen.queryAllByTestId('provider-card')).toHaveLength(0);
    const empty = screen.getByTestId('empty-state');
    expect(empty.getAttribute('role')).toBe('status');
    expect(empty.textContent).toContain('No providers are available');
  });

  // -------------------------------------------------------------------------
  // (d) Wire contract
  // -------------------------------------------------------------------------

  it('(d) wire contract: posts only the pipeline payload, array-safe vector, no raw NL, no tenant field', async () => {
    await search();

    const post = capturedRequests.find((r) => r.url.includes('/ranked'));
    expect(post).toBeDefined();
    const body = post?.body as Record<string, unknown>;

    // The four fields exactly (intentConfidence optional — absent here).
    expect(Object.keys(body).sort()).toEqual(
      [
        'PIIFilteredText',
        'int8Vector',
        'modelVersion',
        'structuredEnvelope',
      ].sort(),
    );
    expect(body['PIIFilteredText']).toBe('needs a math tutor for Friday 6pm');
    expect(body['modelVersion']).toBe(LEXICAL_FALLBACK_MODEL_VERSION);
    expect(body['structuredEnvelope']).toEqual({
      serviceType: 'tutoring',
      subject: 'math',
    });

    // Array-safe encoding: a bare JSON.stringify of an Int8Array emits an
    // object map, so a number[] is the load-bearing assertion.
    expect(Array.isArray(body['int8Vector'])).toBe(true);
    expect((body['int8Vector'] as unknown[]).length).toBe(384);
    expect(
      JSON.stringify(body).includes('{"0":') ||
        /^\[-?\d/.test(JSON.stringify(body['int8Vector'])),
    ).toBe(true);

    // Zero raw (unfiltered) NL on the wire — the typed email never ships.
    expect(JSON.stringify(body)).not.toContain('john@example.com');
    expect(JSON.stringify(body)).not.toContain(RAW_QUERY);

    // No tenant field, in any spelling.
    for (const key of Object.keys(body)) {
      expect(key.toLowerCase()).not.toContain('tenant');
    }
  });

  // -------------------------------------------------------------------------
  // (e) Safety fail-closed
  // -------------------------------------------------------------------------

  it('(e) safety rejection: surfaces WASM_PARSER_SAFETY_ERROR verbatim and still renders', async () => {
    mockPipelineRejection = new Error(WASM_PARSER_SAFETY_ERROR);

    await search();

    expect(screen.getByTestId('result-text').textContent).toContain(
      WASM_PARSER_SAFETY_ERROR,
    );
    // Direct supply still renders — never a blank page.
    expect(screen.queryAllByTestId('provider-card')).toHaveLength(
      DIRECT_PROVIDERS.length,
    );
  });

  // -------------------------------------------------------------------------
  // (f) Origin routing — gatewayBase() on BOTH discovery calls (TKT-106o F3)
  // -------------------------------------------------------------------------

  it('(f) origin: both discovery calls resolve under the gatewayBase() origin', async () => {
    // Force the fallback so the direct-supply GET also lands in the mock.
    rankedStatus = 404;

    await search();

    const rankedPost = capturedRequests.find((r) => r.url.includes('/ranked'));
    const directGet = capturedRequests.find((r) =>
      r.url.includes('/providers'),
    );

    // gatewayBase() is NEXT_PUBLIC_GATEWAY_URL ?? '' — with the dev
    // origin set, both URLs carry it (never a bare web-origin-relative
    // path, which would 404 before ever reaching the gateway at :3001).
    expect(rankedPost?.url).toBe(`${GATEWAY_ORIGIN}/api/v1/discovery/ranked`);
    expect(directGet?.url).toBe(`${GATEWAY_ORIGIN}/api/v1/discovery/providers`);
  });

  // -------------------------------------------------------------------------
  // (g) Authorization — session bearer on the discovery calls (TKT-106o F2)
  // -------------------------------------------------------------------------

  it('(g) authorization: the discovery calls carry the session Core JWT as Authorization Bearer', async () => {
    setCachedToken(SESSION_JWT);
    // 404 so the direct-supply GET is also captured and asserted below.
    rankedStatus = 404;

    await search();

    const rankedPost = capturedRequests.find((r) => r.url.includes('/ranked'));
    const directGet = capturedRequests.find((r) =>
      r.url.includes('/providers'),
    );
    expect(rankedPost?.headers['Authorization']).toBe(`Bearer ${SESSION_JWT}`);
    expect(rankedPost?.headers['Content-Type']).toBe('application/json');
    // The fallback read rides the same session credential.
    expect(directGet?.headers['Authorization']).toBe(`Bearer ${SESSION_JWT}`);
  });

  it('(g) authorization: unauthenticated visitor sends no Authorization header, and the fail-closed 401 still renders the fallback', async () => {
    // Default beforeEach state: no token in the in-memory cache — this
    // page is a public landing surface. No token is fabricated and the
    // endpoint's auth is never disabled; the gateway's fail-closed 401
    // lands on the same fallback as any other failure.
    setCachedToken(null);
    rankedStatus = 401; // the gateway's readCallerTenantId denial

    await search();

    const rankedPost = capturedRequests.find((r) => r.url.includes('/ranked'));
    expect(rankedPost?.headers['Authorization']).toBeUndefined();
    expect(Object.keys(rankedPost?.headers ?? {})).not.toContain(
      'Authorization',
    );
    // Never a blank page: the 401 renders the TKT-051 direct-supply view.
    expect(providerNames()).toEqual(['Sarah Park', 'David Williams']);
    expect(screen.queryByTestId('empty-state')).toBeNull();
  });
});
