/**
 * @jest-environment node
 *
 * Provider-journey proxy spec (TKT-293c).
 *
 * The `node` environment is REQUIRED here (per-file docblock, same reason
 * as the ranked-discovery spec: jsdom does not expose the Web `Request`
 * global that `next/server` extends at import time). The shared jest
 * config is NOT edited by this slice.
 *
 * Offline only: the global `fetch` is stubbed, so the gateway is never
 * reached. What is asserted is the proxy's own contract: cookie-derived
 * bearer, method/body forwarding, `Idempotency-Key` → `x-idempotency-key`
 * rename, `x-request-id` echo/generation, fail-closed 401, per-route
 * unwrap, and deferred-path 404 without forwarding.
 */
import { NextRequest } from 'next/server';

import { DELETE, GET, PATCH, POST, PUT } from './route';

/** The session cookie's value — the fixture the attach/never-echo proofs anchor on. */
const COOKIE_VALUE = 'session.core.jwt.opaque';

/** The gateway origin (`gatewayBase()` reads `NEXT_PUBLIC_GATEWAY_URL`). */
const GATEWAY_ORIGIN = 'http://gateway.test:3001';

interface CapturedCall {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: string | null;
}

const capturedCalls: CapturedCall[] = [];

interface UpstreamPlan {
  status: number;
  body: unknown;
}

/** The default upstream: a 200 with an empty JSON object. */
let upstreamPlan: UpstreamPlan = { status: 200, body: {} };

async function defaultUpstream(
  input: RequestInfo | URL,
  init?: RequestInit,
): Promise<Response> {
  capturedCalls.push({
    url: String(input),
    method: init?.method ?? 'GET',
    headers: { ...((init?.headers ?? {}) as Record<string, string>) },
    body: typeof init?.body === 'string' ? init.body : null,
  });
  return new Response(JSON.stringify(upstreamPlan.body), {
    status: upstreamPlan.status,
    headers: { 'Content-Type': 'application/json' },
  });
}

const mockFetch = jest.fn(defaultUpstream);

interface RequestOpts {
  cookie?: string;
  requestId?: string;
  idempotencyKey?: string;
  body?: unknown;
}

/** Build a provider-journey request + route context for a client path. */
function journeyRequest(
  method: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE',
  clientPath: string,
  opts: RequestOpts = {},
): {
  request: NextRequest;
  context: { params: Promise<{ path: string[] }> };
} {
  const headers = new Headers();
  if (opts.cookie !== undefined) {
    headers.set('cookie', `csprng_auth_token=${opts.cookie}`);
  }
  if (opts.requestId !== undefined) {
    headers.set('x-request-id', opts.requestId);
  }
  if (opts.idempotencyKey !== undefined) {
    headers.set('Idempotency-Key', opts.idempotencyKey);
  }
  const hasBody = method !== 'GET' && method !== 'DELETE';
  const request = new NextRequest(
    `http://localhost:3000/api/provider-journey${clientPath}`,
    {
      method,
      headers,
      body:
        hasBody && opts.body !== undefined
          ? JSON.stringify(opts.body)
          : undefined,
    },
  );
  const path = clientPath.split('/').filter((seg) => seg.length > 0);
  return { request, context: { params: Promise.resolve({ path }) } };
}

const originalFetch = global.fetch;

beforeEach(() => {
  capturedCalls.length = 0;
  upstreamPlan = { status: 200, body: {} };
  mockFetch.mockReset();
  mockFetch.mockImplementation(defaultUpstream);
  global.fetch = mockFetch as unknown as typeof fetch;
  process.env['NEXT_PUBLIC_GATEWAY_URL'] = GATEWAY_ORIGIN;
});

afterAll(() => {
  global.fetch = originalFetch;
  delete process.env['NEXT_PUBLIC_GATEWAY_URL'];
});

describe('provider-journey proxy (TKT-293c)', () => {
  it('TestProxyAttachesBearerFromCookie — a cookie present ⇒ the upstream request carries Authorization: Bearer <value>', async () => {
    upstreamPlan = { status: 200, body: { blocks: [], overrides: [] } };
    const { request, context } = journeyRequest(
      'GET',
      '/provider/availability',
      { cookie: COOKIE_VALUE },
    );

    const response = await GET(request, context);

    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].url).toBe(
      `${GATEWAY_ORIGIN}/api/v1/provider/availability`,
    );
    expect(capturedCalls[0].headers['Authorization']).toBe(
      `Bearer ${COOKIE_VALUE}`,
    );
    // The cookie value never reaches the browser.
    expect(await response.text()).not.toContain(COOKIE_VALUE);
  });

  it('TestProxyNoCookieIs401 — no cookie ⇒ 401 with invalid_or_expired, gateway never called', async () => {
    const { request, context } = journeyRequest(
      'GET',
      '/provider/availability',
    );

    const response = await GET(request, context);

    expect(response.status).toBe(401);
    await expect(response.json()).resolves.toEqual({
      code: 'invalid_or_expired',
      message: 'Authentication failed',
    });
    expect(mockFetch).not.toHaveBeenCalled();
    expect(capturedCalls).toHaveLength(0);
  });

  it('TestProxyForwardsMethodAndBody — PUT/PATCH/DELETE reach the upstream with the same body', async () => {
    upstreamPlan = {
      status: 200,
      body: { settings: { slot_duration_minutes: 30, timezone: 'UTC' } },
    };
    const settingsBody = { slot_duration_minutes: 30, timezone: 'UTC' };
    const put = journeyRequest('PUT', '/provider/settings', {
      cookie: COOKIE_VALUE,
      body: settingsBody,
    });
    await PUT(put.request, put.context);

    const patchBody = { name: 'Morning', day_of_week: 1 };
    const patch = journeyRequest('PATCH', '/provider/availability/blocks/b1', {
      cookie: COOKIE_VALUE,
      body: patchBody,
    });
    upstreamPlan = { status: 200, body: { block: { id: 'b1', ...patchBody } } };
    await PATCH(patch.request, patch.context);

    const del = journeyRequest('DELETE', '/provider/availability/blocks/b1', {
      cookie: COOKIE_VALUE,
    });
    upstreamPlan = { status: 200, body: { deleted: true } };
    await DELETE(del.request, del.context);

    expect(capturedCalls).toHaveLength(3);
    expect(capturedCalls[0].method).toBe('PUT');
    expect(capturedCalls[0].url).toBe(
      `${GATEWAY_ORIGIN}/api/v1/provider/settings`,
    );
    expect(capturedCalls[0].body).toBe(JSON.stringify(settingsBody));
    expect(capturedCalls[1].method).toBe('PATCH');
    expect(capturedCalls[1].url).toBe(
      `${GATEWAY_ORIGIN}/api/v1/provider/availability/blocks/b1`,
    );
    expect(capturedCalls[1].body).toBe(JSON.stringify(patchBody));
    expect(capturedCalls[2].method).toBe('DELETE');
    expect(capturedCalls[2].url).toBe(
      `${GATEWAY_ORIGIN}/api/v1/provider/availability/blocks/b1`,
    );
  });

  it('TestProxyForwardsIdempotencyKey — the client value reaches the upstream unchanged as x-idempotency-key', async () => {
    upstreamPlan = { status: 201, body: { block: { id: 'b1' } } };
    const { request, context } = journeyRequest(
      'POST',
      '/provider/availability/blocks',
      {
        cookie: COOKIE_VALUE,
        idempotencyKey: 'idem-123',
        body: { name: 'Morning' },
      },
    );

    const response = await POST(request, context);

    expect(response.status).toBe(201);
    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].headers['x-idempotency-key']).toBe('idem-123');
    expect(capturedCalls[0].headers['Idempotency-Key']).toBeUndefined();
  });

  it('TestProxyForwardsRequestId — caller id echoes upstream and response; absent id is generated', async () => {
    upstreamPlan = { status: 200, body: { blocks: [], overrides: [] } };
    const withId = journeyRequest('GET', '/provider/availability', {
      cookie: COOKIE_VALUE,
      requestId: 'caller-req-1',
    });
    const echoed = await GET(withId.request, withId.context);
    expect(capturedCalls[0].headers['x-request-id']).toBe('caller-req-1');
    expect(echoed.headers.get('x-request-id')).toBe('caller-req-1');

    capturedCalls.length = 0;
    const withoutId = journeyRequest('GET', '/provider/availability', {
      cookie: COOKIE_VALUE,
    });
    const generated = await GET(withoutId.request, withoutId.context);
    const generatedId = capturedCalls[0].headers['x-request-id'];
    expect(typeof generatedId).toBe('string');
    expect(generatedId.length).toBeGreaterThan(0);
    expect(generated.headers.get('x-request-id')).toBe(generatedId);
  });

  it('TestProxyUnwrapsSettings — GET /provider/settings gateway {settings} ⇒ proxy returns ProviderSettings', async () => {
    const settings = {
      slot_duration_minutes: 45,
      booking_pending_timeout_minutes: 15,
      confirmation_timeout_hours: 24,
      timezone: 'Europe/Paris',
    };
    upstreamPlan = { status: 200, body: { settings } };
    const { request, context } = journeyRequest('GET', '/provider/settings', {
      cookie: COOKIE_VALUE,
    });

    const response = await GET(request, context);

    expect(response.status).toBe(200);
    await expect(response.json()).resolves.toEqual(settings);
  });

  it('TestProxyUnwrapsBlock — POST /provider/availability/blocks gateway {block} ⇒ proxy returns AvailabilityBlock', async () => {
    const block = {
      id: 'b1',
      name: 'Morning',
      day_of_week: 1,
      start_local: '09:00',
      end_local: '12:00',
      timezone: 'UTC',
      buffer_minutes: 10,
      is_active: true,
    };
    upstreamPlan = { status: 201, body: { block } };
    const { request, context } = journeyRequest(
      'POST',
      '/provider/availability/blocks',
      { cookie: COOKIE_VALUE, body: block },
    );

    const response = await POST(request, context);

    expect(response.status).toBe(201);
    await expect(response.json()).resolves.toEqual(block);
  });

  it('TestProxyUnwrapsOverride — POST /provider/availability/overrides gateway {override} ⇒ proxy returns AvailabilityOverride', async () => {
    const override = {
      id: 'o1',
      start_date: '2026-12-24',
      end_date: '2026-12-26',
      timezone: 'UTC',
      is_blocking: true,
      reason: 'holiday',
    };
    upstreamPlan = { status: 201, body: { override } };
    const { request, context } = journeyRequest(
      'POST',
      '/provider/availability/overrides',
      { cookie: COOKIE_VALUE, body: override },
    );

    const response = await POST(request, context);

    expect(response.status).toBe(201);
    await expect(response.json()).resolves.toEqual(override);
  });

  it('TestProxyDeferredPathIs404WithoutForwarding — /providers/* ⇒ 404 not-yet-served, no upstream call', async () => {
    const deferredPaths = ['/providers/some-route'];
    for (const clientPath of deferredPaths) {
      const { request, context } = journeyRequest('GET', clientPath, {
        cookie: COOKIE_VALUE,
      });
      const response = await GET(request, context);
      expect(response.status).toBe(404);
      const body = (await response.json()) as { code: string };
      expect(body.code).toBe('not_yet_served');
    }
    expect(mockFetch).not.toHaveBeenCalled();
    expect(capturedCalls).toHaveLength(0);
  });

  it('forwards wave-2 paths — context/decline anonymous, profile authenticated', async () => {
    // Context GET + decline POST: anonymous (no cookie), forwarded,
    // no Authorization header upstream.
    for (const [method, clientPath] of [
      ['GET', '/invitations/tok123'],
      ['POST', '/invitations/tok123/decline'],
    ] as const) {
      capturedCalls.length = 0;
      const { request, context } = journeyRequest(method, clientPath);
      const handler = method === 'GET' ? GET : POST;
      const response = await handler(request, context);
      expect(response.status).toBe(200);
      expect(capturedCalls).toHaveLength(1);
      expect(capturedCalls[0].headers['Authorization']).toBeUndefined();
    }
    // Profile GET/PUT: authenticated (cookie required), forwarded
    // with the bearer upstream — never answered 404.
    for (const [method, clientPath] of [
      ['GET', '/provider/profile'],
      ['PUT', '/provider/profile'],
    ] as const) {
      capturedCalls.length = 0;
      const { request, context } = journeyRequest(method, clientPath, {
        cookie: COOKIE_VALUE,
      });
      const handler = method === 'GET' ? GET : PUT;
      const response = await handler(request, context);
      expect(response.status).toBe(200);
      expect(capturedCalls).toHaveLength(1);
      expect(capturedCalls[0].headers['Authorization']).toBe(
        `Bearer ${COOKIE_VALUE}`,
      );
    }
    // Profile with no cookie still 401s (no bypass for profile).
    const anon = journeyRequest('GET', '/provider/profile');
    const anonResponse = await GET(anon.request, anon.context);
    expect(anonResponse.status).toBe(401);
  });

  it('forwards the redemption route — POST /invitations/:token/accept forwards upstream with the bearer, no 404', async () => {
    upstreamPlan = { status: 200, body: { accepted: true } };
    const { request, context } = journeyRequest(
      'POST',
      '/invitations/tok123/accept',
      { cookie: COOKIE_VALUE, body: { record: 'cmVjb3Jk' } },
    );

    const response = await POST(request, context);

    expect(response.status).toBe(200);
    await expect(response.json()).resolves.toEqual({ accepted: true });
    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].method).toBe('POST');
    expect(capturedCalls[0].url).toBe(
      'http://gateway.test:3001/api/v1/invitations/tok123/accept',
    );
    expect(capturedCalls[0].headers['Authorization']).toBe(
      `Bearer ${COOKIE_VALUE}`,
    );
    expect(capturedCalls[0].body).toBe(JSON.stringify({ record: 'cmVjb3Jk' }));
  });

  it('TestProxyEvidencePostNeedsNoCookie — POST providers/join/evidence with no cookie reaches upstream, no Authorization header', async () => {
    upstreamPlan = {
      status: 200,
      body: {
        vertical: 'travel',
        requirements: [],
        missing: [],
        attached: true,
      },
    };
    const { request, context } = journeyRequest(
      'POST',
      '/providers/join/evidence',
      { body: { evidence: { license: 'LIC-1' } } },
    );

    const response = await POST(request, context);

    expect(response.status).toBe(200);
    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].url).toBe(
      `${GATEWAY_ORIGIN}/api/v1/providers/join/evidence`,
    );
    expect(capturedCalls[0].method).toBe('POST');
    expect(capturedCalls[0].headers['Authorization']).toBeUndefined();
  });

  it('TestProxyEvidencePostForwardsBodyAndRequestId — evidence body and x-request-id reach upstream; gateway body returns unchanged', async () => {
    const upstreamBody = {
      vertical: 'travel',
      requirements: [{ key: 'license', label: 'License', expires: false }],
      missing: [],
      attached: true,
    };
    upstreamPlan = { status: 200, body: upstreamBody };
    const evidenceBody = { evidence: { license: 'LIC-1' } };
    const { request, context } = journeyRequest(
      'POST',
      '/providers/join/evidence',
      { requestId: 'evidence-req-1', body: evidenceBody },
    );

    const response = await POST(request, context);

    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].body).toBe(JSON.stringify(evidenceBody));
    expect(capturedCalls[0].headers['x-request-id']).toBe('evidence-req-1');
    expect(response.headers.get('x-request-id')).toBe('evidence-req-1');
    expect(response.status).toBe(200);
    await expect(response.json()).resolves.toEqual(upstreamBody);
  });

  it('TestProxyAuthedPathsStill401WithoutCookie — wave-1 path with no cookie still 401 invalid_or_expired', async () => {
    const { request, context } = journeyRequest(
      'GET',
      '/provider/availability',
    );

    const response = await GET(request, context);

    expect(response.status).toBe(401);
    await expect(response.json()).resolves.toEqual({
      code: 'invalid_or_expired',
      message: 'Authentication failed',
    });
    expect(mockFetch).not.toHaveBeenCalled();
    expect(capturedCalls).toHaveLength(0);
  });

  it('TestProxyIntakeGetNeedsNoCookie — GET providers/join/evidence with no cookie reaches upstream, no Authorization header', async () => {
    upstreamPlan = {
      status: 200,
      body: {
        vertical: 'general',
        requirements: [{ key: 'license', label: 'License', expires: false }],
        missing: ['license'],
        attached: true,
      },
    };
    const { request, context } = journeyRequest(
      'GET',
      '/providers/join/evidence',
    );

    const response = await GET(request, context);

    expect(response.status).toBe(200);
    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].url).toBe(
      `${GATEWAY_ORIGIN}/api/v1/providers/join/evidence`,
    );
    expect(capturedCalls[0].method).toBe('GET');
    expect(capturedCalls[0].headers['Authorization']).toBeUndefined();

    // Even with a cookie present, the GET forwards no bearer (auth `none`).
    capturedCalls.length = 0;
    const withCookie = journeyRequest('GET', '/providers/join/evidence', {
      cookie: COOKIE_VALUE,
    });
    const authedResponse = await GET(withCookie.request, withCookie.context);
    expect(authedResponse.status).toBe(200);
    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].headers['Authorization']).toBeUndefined();
  });

  it('TestProxyIntakeGetForwardsRequestId — GET intake x-request-id reaches upstream and gateway body returns unchanged', async () => {
    const upstreamBody = {
      vertical: 'general',
      requirements: [{ key: 'license', label: 'License', expires: false }],
      missing: ['license'],
      attached: true,
    };
    upstreamPlan = { status: 200, body: upstreamBody };
    const { request, context } = journeyRequest(
      'GET',
      '/providers/join/evidence',
      { requestId: 'intake-req-1' },
    );

    const response = await GET(request, context);

    expect(capturedCalls).toHaveLength(1);
    expect(capturedCalls[0].headers['x-request-id']).toBe('intake-req-1');
    expect(response.headers.get('x-request-id')).toBe('intake-req-1');
    expect(response.status).toBe(200);
    await expect(response.json()).resolves.toEqual(upstreamBody);
  });
});
