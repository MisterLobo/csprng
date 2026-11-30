/**
 * @jest-environment node
 *
 * Ranked-discovery proxy spec (TKT-290a).
 *
 * The `node` environment is REQUIRED here, and it is per-file on
 * purpose: the app's jest configuration is `testEnvironment: 'jsdom'`
 * with no setup files and no polyfills (`apps/web/jest.config.cts`),
 * jsdom does not expose the Web `Request` global, and `next/server`
 * extends it at import time — so a spec that imports the handler under
 * the default environment dies at import time with
 * `ReferenceError: Request is not defined`. The shared jest config is
 * NOT edited by this slice (changing it would move the environment for
 * every web suite); the per-file docblock is the narrow route.
 *
 * Offline only: the global `fetch` is stubbed, so the gateway is never
 * reached. What is asserted is the proxy's own contract:
 *  - a request with no `csprng_auth_token` cookie is answered 401 with
 *    the generic `{code, message}` envelope, and the gateway is NEVER
 *    called;
 *  - a request WITH the cookie is forwarded with
 *    `Authorization: Bearer <cookie value>` and exactly two upstream
 *    headers — the browser's own `Cookie` header is not forwarded;
 *  - the cookie value never reaches the browser: it is not echoed in the
 *    response body and not written to any response header;
 *  - an unreachable gateway is a 503, a non-JSON 2xx body is a 502, and
 *    a failed upstream is relayed with its own status and body.
 */
import { NextRequest } from 'next/server';

import { POST } from './route';

/** The session cookie's value — the fixture the no-echo proof anchors on. */
const COOKIE_VALUE = 'session.core.jwt.opaque';

/** The gateway origin (`gatewayBase()` reads `NEXT_PUBLIC_GATEWAY_URL`). */
const GATEWAY_ORIGIN = 'http://gateway.test:3001';

/** The upstream path this proxy is contracted to call. */
const RANKED_UPSTREAM_URL = `${GATEWAY_ORIGIN}/api/v1/discovery/ranked`;

/** A landed-shaped ranked response. */
const UPSTREAM_BODY = {
  providers: [
    { name: 'Maya Rodriguez', availability: 'Next available: Today' },
    { name: 'James Chen', availability: 'Next available: Tomorrow' },
  ],
};

interface CapturedCall {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: string | null;
}

const capturedCalls: CapturedCall[] = [];

/** The default upstream: a 200 with the landed-shaped body. */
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
  return new Response(JSON.stringify(UPSTREAM_BODY), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

const mockFetch = jest.fn(defaultUpstream);

/** Build a ranked POST, optionally carrying the session cookie. */
function rankedRequest(cookie?: string): NextRequest {
  const headers = new Headers();
  if (cookie !== undefined) {
    headers.set('cookie', `csprng_auth_token=${cookie}`);
  }
  return new NextRequest('http://localhost:3000/api/discovery/ranked', {
    method: 'POST',
    headers,
    body: JSON.stringify({
      structuredEnvelope: { serviceType: 'tutoring', subject: 'math' },
      modelVersion: 'lexical-taxonomy-v1',
    }),
  });
}

const originalFetch = global.fetch;

beforeEach(() => {
  capturedCalls.length = 0;
  mockFetch.mockReset();
  mockFetch.mockImplementation(defaultUpstream);
  global.fetch = mockFetch as unknown as typeof fetch;
  process.env['NEXT_PUBLIC_GATEWAY_URL'] = GATEWAY_ORIGIN;
});

afterAll(() => {
  global.fetch = originalFetch;
  delete process.env['NEXT_PUBLIC_GATEWAY_URL'];
});

describe('POST /api/discovery/ranked (TKT-290a)', () => {
  it('answers 401 with the generic envelope and never calls the gateway when the session cookie is absent', async () => {
    const response = await POST(rankedRequest());

    expect(response.status).toBe(401);
    await expect(response.json()).resolves.toEqual({
      code: 'unauthenticated',
      message: 'Session expired or invalid. Please sign in again.',
    });
    // Fail closed at the edge — no gateway round trip on a request that
    // cannot succeed, and no token is fabricated.
    expect(mockFetch).not.toHaveBeenCalled();
    expect(capturedCalls).toHaveLength(0);
  });

  it('attaches the cookie value as the upstream bearer and relays the upstream body', async () => {
    const response = await POST(rankedRequest(COOKIE_VALUE));

    expect(capturedCalls).toHaveLength(1);
    const call = capturedCalls[0];
    expect(call.url).toBe(RANKED_UPSTREAM_URL);
    expect(call.method).toBe('POST');
    expect(call.headers['Authorization']).toBe(`Bearer ${COOKIE_VALUE}`);
    expect(call.headers['Content-Type']).toBe('application/json');
    // The page's body is relayed verbatim (ADR-035 Option G).
    expect(call.body).toContain('structuredEnvelope');

    expect(response.status).toBe(200);
    await expect(response.json()).resolves.toEqual(UPSTREAM_BODY);
  });

  it('sends EXACTLY two upstream headers — the browser Cookie header is not forwarded', async () => {
    await POST(rankedRequest(COOKIE_VALUE));

    const call = capturedCalls[0];
    expect(Object.keys(call.headers).sort()).toEqual([
      'Authorization',
      'Content-Type',
    ]);
    expect(call.headers['Cookie']).toBeUndefined();
    expect(call.headers['cookie']).toBeUndefined();
  });

  it('never echoes the session cookie into the response body', async () => {
    const response = await POST(rankedRequest(COOKIE_VALUE));

    const body = await response.text();
    expect(body).not.toContain(COOKIE_VALUE);
    // The bearer reached the upstream, and the upstream's answer is the
    // only thing the browser sees.
    expect(capturedCalls[0].headers['Authorization']).toBe(
      `Bearer ${COOKIE_VALUE}`,
    );
  });

  it('does not copy the upstream response headers to the browser', async () => {
    mockFetch.mockImplementationOnce(async () => {
      return new Response(JSON.stringify(UPSTREAM_BODY), {
        status: 200,
        headers: {
          'Content-Type': 'application/json',
          'Set-Cookie': 'gateway_cookie=leaked; Path=/',
          'X-Upstream-Marker': 'gateway',
        },
      });
    });

    const response = await POST(rankedRequest(COOKIE_VALUE));

    expect(response.headers.get('set-cookie')).toBeNull();
    expect(response.headers.get('x-upstream-marker')).toBeNull();
    // The handler builds its own response, with its own content type.
    expect(response.headers.get('content-type')).toContain('application/json');
  });

  it('relays a failed upstream status and body unchanged', async () => {
    mockFetch.mockImplementationOnce(async () => {
      return new Response(
        JSON.stringify({
          code: 'invalid_or_expired',
          message: 'Authentication failed',
        }),
        { status: 401, headers: { 'Content-Type': 'application/json' } },
      );
    });

    const response = await POST(rankedRequest(COOKIE_VALUE));

    expect(response.status).toBe(401);
    await expect(response.json()).resolves.toEqual({
      code: 'invalid_or_expired',
      message: 'Authentication failed',
    });
  });

  it('answers 503 when the gateway cannot be reached', async () => {
    mockFetch.mockRejectedValueOnce(new Error('ECONNREFUSED'));

    const response = await POST(rankedRequest(COOKIE_VALUE));

    expect(response.status).toBe(503);
    await expect(response.json()).resolves.toEqual({
      code: 'upstream_unavailable',
      message: 'Discovery service is temporarily unavailable.',
    });
  });

  it('answers 502 when a 2xx upstream body is not JSON', async () => {
    mockFetch.mockImplementationOnce(async () => {
      return new Response('<html>gateway error page</html>', { status: 200 });
    });

    const response = await POST(rankedRequest(COOKIE_VALUE));

    expect(response.status).toBe(502);
    await expect(response.json()).resolves.toEqual({
      code: 'upstream_error',
      message: 'Discovery service returned an unexpected response.',
    });
  });
});
