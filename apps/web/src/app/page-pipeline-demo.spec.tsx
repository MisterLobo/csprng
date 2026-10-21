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
 *  (f) origin (TKT-290a) — BOTH discovery calls resolve under the WEB
 *      origin, at the relative paths `/api/discovery/ranked` and
 *      `/api/discovery/providers`. Those are same-origin Next.js route
 *      handlers that read the `csprng_auth_token` cookie server-side
 *      and forward to the gateway with the bearer attached, so the
 *      browser never resolves the gateway origin for these calls — even
 *      with `NEXT_PUBLIC_GATEWAY_URL` set.
 *  (g) authorization (TKT-290a) — the browser sends NO `Authorization`
 *      header at all: the bearer is attached server-side by the
 *      discovery proxy, and the TKT-070 in-memory token cache is off
 *      the discovery path, so a cached token puts nothing back on the
 *      wire. The JWT never reaches JavaScript.
 *  (h) proxy failure — a 401 from the discovery proxy lands on the same
 *      fallback as any other failure: the direct-supply view, never a
 *      blank page.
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
  LEXICAL_FALLBACK_MODEL_VERSION: 'lexical-taxonomy-v1',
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

/**
 * The card fixtures carry the gateway's card shape (TKT-290b): the
 * `availability` is the OBJECT the gateway now sends — `{state,
 * slot_count, slots[]}` — never a pre-rendered label. The card's parser
 * reads that object, and the card renders one of the three pinned lines.
 */
const RANKED_PROVIDERS = [
  {
    name: 'Maya Rodriguez',
    availability: {
      state: 'available',
      slot_count: 3,
      slots: [
        { start_utc: '2026-10-21T09:00:00Z', end_utc: '2026-10-21T10:00:00Z' },
        { start_utc: '2026-10-22T11:00:00Z', end_utc: '2026-10-22T12:00:00Z' },
        { start_utc: '2026-10-24T15:00:00Z', end_utc: '2026-10-24T16:00:00Z' },
      ],
    },
  },
  {
    name: 'James Chen',
    availability: { state: 'unavailable', slot_count: 0, slots: [] },
  },
];

const DIRECT_PROVIDERS = [
  {
    name: 'Sarah Park',
    availability: { state: 'unavailable', slot_count: 0, slots: [] },
  },
  {
    name: 'David Williams',
    availability: { state: 'unknown', slot_count: 0, slots: [] },
  },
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
 * Dev gateway origin (`:3001`, `apps/web/scripts/dev.sh:37`). The page
 * no longer resolves it — the discovery proxy does, server-side — so
 * case (f) sets it to prove the browser never resolves the gateway
 * origin for these two calls.
 */
const GATEWAY_ORIGIN = 'http://gateway.test:3001';

/**
 * A landed-shaped session Core JWT (opaque; only its presence matters).
 * It stays in the fixture set because case (g) needs it: the page must
 * ignore the in-memory cache, and the proof is that a cached token puts
 * NO `Authorization` header back on the wire.
 */
const SESSION_JWT = 'session.core.jwt.opaque';

/** The pipeline's output: envelope + model version (ADR-035 Option G). */
function pipelinePayload(): PipelinePayload {
  return {
    structuredEnvelope: { serviceType: 'tutoring', subject: 'math' },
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
  // The dev gateway origin is set — and the page must ignore it: the
  // discovery calls are same-origin (case (f)).
  process.env['NEXT_PUBLIC_GATEWAY_URL'] = GATEWAY_ORIGIN;
  // The in-memory token cache starts empty; case (g) fills it to prove
  // the discovery path ignores it.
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
    // The card renders the availability LINE — the pinned copy for each
    // state, asserted by the `provider-availability` test id (never
    // `getByTestId`: two cards render, so it would throw).
    expect(
      screen.getAllByTestId('provider-availability').map((e) => e.textContent),
    ).toEqual(
      expect.arrayContaining([
        expect.stringContaining('Next available: '),
        'No open slots in the search window',
      ]),
    );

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
    // The same pinned copy, asserted by the `provider-availability` test
    // id — the direct-supply view renders the very same card contract.
    expect(
      screen.getAllByTestId('provider-availability').map((e) => e.textContent),
    ).toEqual(
      expect.arrayContaining([
        'No open slots in the search window',
        'Availability unknown',
      ]),
    );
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

  it('(d) wire contract: posts only {envelope, modelVersion} — no text, no vector, no tenant field', async () => {
    await search();

    const post = capturedRequests.find((r) => r.url.includes('/ranked'));
    expect(post).toBeDefined();
    const body = post?.body as Record<string, unknown>;

    // ADR-035 Option G: only {envelope, modelVersion} (intentConfidence optional — absent here).
    expect(Object.keys(body).sort()).toEqual(
      ['modelVersion', 'structuredEnvelope'].sort(),
    );
    expect(body['modelVersion']).toBe(LEXICAL_FALLBACK_MODEL_VERSION);
    expect(body['structuredEnvelope']).toEqual({
      serviceType: 'tutoring',
      subject: 'math',
    });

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
  // (f) Origin routing — the WEB origin's relative paths (TKT-290a)
  // -------------------------------------------------------------------------

  it('(f) origin: both discovery calls resolve under the web origin relative paths', async () => {
    // Force the fallback so the direct-supply GET also lands in the mock.
    rankedStatus = 404;

    await search();

    const rankedPost = capturedRequests.find((r) => r.url.includes('/ranked'));
    const directGet = capturedRequests.find((r) =>
      r.url.includes('/providers'),
    );

    // TKT-290a: the browser calls the same-origin discovery proxy, which
    // attaches the bearer server-side. The gateway origin is never
    // resolved by the browser for these two calls — the dev gateway
    // origin is set in `beforeEach`, and neither URL carries it.
    expect(rankedPost?.url).toBe('/api/discovery/ranked');
    expect(directGet?.url).toBe('/api/discovery/providers');
    expect(rankedPost?.url).not.toContain(GATEWAY_ORIGIN);
    expect(directGet?.url).not.toContain(GATEWAY_ORIGIN);
  });

  // -------------------------------------------------------------------------
  // (g) Authorization — the browser sends NO bearer (TKT-290a)
  // -------------------------------------------------------------------------

  it('(g) authorization: the browser sends no Authorization header — the bearer is attached server-side', async () => {
    // The TKT-070 in-memory token cache is OFF the discovery path: a
    // cached token must NOT put an Authorization header back on the
    // wire. The discovery proxy attaches the bearer server-side, so the
    // JWT never reaches JavaScript.
    setCachedToken(SESSION_JWT);
    // 404 so the direct-supply GET is also captured and asserted below.
    rankedStatus = 404;

    await search();

    const rankedPost = capturedRequests.find((r) => r.url.includes('/ranked'));
    const directGet = capturedRequests.find((r) =>
      r.url.includes('/providers'),
    );
    expect(rankedPost?.headers['Authorization']).toBeUndefined();
    expect(Object.keys(rankedPost?.headers ?? {})).not.toContain(
      'Authorization',
    );
    expect(directGet?.headers['Authorization']).toBeUndefined();
    expect(Object.keys(directGet?.headers ?? {})).not.toContain(
      'Authorization',
    );
    // The ranked POST keeps its JSON content type — the gateway's
    // boundary validator needs it.
    expect(rankedPost?.headers['Content-Type']).toBe('application/json');
  });

  // -------------------------------------------------------------------------
  // (h) Proxy failure — a 401 lands on the fallback, never a blank page
  // -------------------------------------------------------------------------

  it('(h) proxy failure: a 401 from the discovery proxy still renders the direct-supply fallback', async () => {
    // The proxy answers 401 when the session cookie is gone (the
    // browser cannot see that cookie — it is HttpOnly). The page treats
    // it exactly like any other failure.
    rankedStatus = 401;

    await search();

    const rankedPost = capturedRequests.find((r) => r.url.includes('/ranked'));
    expect(rankedPost?.url).toBe('/api/discovery/ranked');
    expect(rankedPost?.headers['Authorization']).toBeUndefined();
    // Never a blank page: the 401 renders the TKT-051 direct-supply view.
    expect(providerNames()).toEqual(['Sarah Park', 'David Williams']);
    expect(screen.queryByTestId('empty-state')).toBeNull();
  });
});
