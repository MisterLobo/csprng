/**
 * @jest-environment node
 *
 * Booking-create BFF proxy spec (TKT-400).
 *
 * The `node` environment is REQUIRED here, and it is per-file on purpose:
 * the app's jest configuration is `testEnvironment: 'jsdom'` with no setup
 * files and no polyfills (`apps/web/jest.config.cts`); jsdom does not
 * expose the Web `Request` global, and `next/server` extends it at import
 * time. The shared jest config is NOT edited by this slice — the
 * per-file docblock is the narrow route (TKT-290a/TKT-399 precedent).
 *
 * Offline only: the global `fetch` is stubbed, so the gateway is never
 * reached. What is asserted is the proxy's own contract: a missing session
 * cookie fails closed without an upstream call; every one of the four path
 * families gets exactly one upstream bearer with no browser-supplied
 * credential or consumer identity forwarded; a POST keeps its raw body,
 * content type and idempotency key; a failed upstream is relayed with its
 * own status and body; a non-JSON 2xx is a 502; an unreachable gateway is
 * a 503; and the credential is never echoed to the browser.
 */
import { NextRequest } from 'next/server';

import { GET, POST } from './route';

/** The session cookie's value — the fixture the no-echo proof anchors on. */
const COOKIE_VALUE = 'session.core.jwt.booking.create';

/** The gateway origin (`gatewayBase()` reads `NEXT_PUBLIC_GATEWAY_URL`). */
const GATEWAY_ORIGIN = 'http://gateway.test:3001';

/** A landed-shaped slots response body. */
const SLOTS_BODY = {
  providerId: 'prov-1',
  slots: [
    {
      provider_id: 'prov-1',
      start_utc: '2099-01-01T10:00:00Z',
      end_utc: '2099-01-01T11:00:00Z',
    },
  ],
};

interface RouteContext {
  params: Promise<{ path: string[] }>;
}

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
  return new Response(JSON.stringify(SLOTS_BODY), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

const mockFetch = jest.fn(defaultUpstream);

/** Build a booking BFF request, optionally carrying the session cookie. */
function bookingRequest(
  segments: string[],
  options: {
    method?: 'GET' | 'POST';
    query?: string;
    cookie?: string;
    browserHeaders?: Record<string, string>;
    body?: string;
  } = {},
): { request: NextRequest; context: RouteContext } {
  const headers = new Headers();
  if (options.cookie !== undefined) {
    headers.set('cookie', `csprng_auth_token=${options.cookie}; theme=dark`);
  }
  // Browser-supplied credentials and identity that must never be forwarded.
  headers.set('authorization', 'Bearer browser-forged');
  headers.set('x-consumer-id', 'browser-forged-consumer');
  for (const [name, value] of Object.entries(options.browserHeaders ?? {})) {
    headers.set(name, value);
  }
  return {
    request: new NextRequest(
      `http://localhost:3000/api/booking/${segments.join('/')}${options.query ?? ''}`,
      { method: options.method ?? 'GET', headers, body: options.body },
    ),
    context: { params: Promise.resolve({ path: segments }) },
  };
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

it('no cookie returns 401 with a generic envelope without calling the gateway', async () => {
  const { request, context } = bookingRequest(['availability', 'slots'], {
    query: '?provider_id=prov-1',
  });

  const response = await GET(request, context);

  expect(response.status).toBe(401);
  await expect(response.json()).resolves.toEqual({
    code: 'unauthenticated',
    message: 'Session expired or invalid. Please sign in again.',
  });
  expect(mockFetch).not.toHaveBeenCalled();
  expect(capturedCalls).toHaveLength(0);
});

it('all four GET paths are proxied with exactly one bearer and no browser Cookie or Authorization', async () => {
  const families: Array<{
    segments: string[];
    query?: string;
    method: 'GET' | 'POST';
    body?: string;
  }> = [
    {
      segments: ['availability', 'slots'],
      query: '?provider_id=prov-1&start_date=2099-01-01&end_date=2099-01-30',
      method: 'GET',
    },
    { segments: ['providers', 'prov-1', 'public'], method: 'GET' },
    { segments: ['providers', 'prov-1', 'pubkey'], method: 'GET' },
    {
      segments: ['bookings'],
      method: 'POST',
      body: JSON.stringify({
        provider_id: 'prov-1',
        slot_start: '2099-01-01T10:00:00Z',
      }),
    },
  ];

  for (const family of families) {
    const { request, context } = bookingRequest(family.segments, {
      method: family.method,
      query: family.query,
      cookie: COOKIE_VALUE,
      body: family.body,
    });
    const response =
      family.method === 'POST'
        ? await POST(request, context)
        : await GET(request, context);
    expect(response.status).toBe(200);
  }

  expect(capturedCalls).toHaveLength(4);
  expect(capturedCalls.map((call) => call.url)).toEqual([
    `${GATEWAY_ORIGIN}/api/v1/availability/slots?provider_id=prov-1&start_date=2099-01-01&end_date=2099-01-30`,
    `${GATEWAY_ORIGIN}/api/v1/providers/prov-1/public`,
    `${GATEWAY_ORIGIN}/api/v1/providers/prov-1/pubkey`,
    `${GATEWAY_ORIGIN}/api/v1/bookings`,
  ]);
  for (const call of capturedCalls) {
    expect(call.method).toBe(call.url.endsWith('/bookings') ? 'POST' : 'GET');
    expect(
      Object.keys(call.headers).filter(
        (name) => name.toLowerCase() === 'authorization',
      ),
    ).toHaveLength(1);
    expect(call.headers['Authorization']).toBe(`Bearer ${COOKIE_VALUE}`);
    expect(call.headers['authorization']).toBeUndefined();
    expect(call.headers['Cookie']).toBeUndefined();
    expect(call.headers['cookie']).toBeUndefined();
    expect(call.headers['x-consumer-id']).toBeUndefined();
    expect(call.headers['x-idempotency-key']).toBeUndefined();
  }
});

it('POST bookings forwards raw body bytes Content-Type and idempotency-key', async () => {
  const rawBody = '{"provider_id":"prov-1","note":"raw ✓ bytes"}';
  const { request, context } = bookingRequest(['bookings'], {
    method: 'POST',
    cookie: COOKIE_VALUE,
    body: rawBody,
    browserHeaders: {
      'idempotency-key': 'idem-tkt400-1',
      'x-idempotency-key': 'browser-wrong-name',
    },
  });

  const response = await POST(request, context);

  expect(response.status).toBe(200);
  expect(capturedCalls).toHaveLength(1);
  const call = capturedCalls[0];
  expect(call.url).toBe(`${GATEWAY_ORIGIN}/api/v1/bookings`);
  expect(call.method).toBe('POST');
  expect(call.body).toBe(rawBody);
  expect(call.headers['Authorization']).toBe(`Bearer ${COOKIE_VALUE}`);
  expect(call.headers['Content-Type']).toBe('application/json');
  expect(call.headers['idempotency-key']).toBe('idem-tkt400-1');
  expect(call.headers['x-idempotency-key']).toBeUndefined();
  expect(call.headers['cookie']).toBeUndefined();
});

it('upstream non-OK status and body are relayed verbatim', async () => {
  mockFetch.mockImplementationOnce(async () => {
    return new Response(
      JSON.stringify({ code: 'forbidden', message: 'nope' }),
      {
        status: 403,
        headers: {
          'Content-Type': 'application/json',
          'x-upstream-only': 'keep-out',
        },
      },
    );
  });
  const json = bookingRequest(['availability', 'slots'], {
    cookie: COOKIE_VALUE,
  });
  const jsonRelay = await GET(json.request, json.context);
  expect(jsonRelay.status).toBe(403);
  await expect(jsonRelay.json()).resolves.toEqual({
    code: 'forbidden',
    message: 'nope',
  });
  expect(jsonRelay.headers.get('x-upstream-only')).toBeNull();

  mockFetch.mockImplementationOnce(async () => {
    return new Response('gateway refused the read', { status: 503 });
  });
  const text = bookingRequest(['bookings'], {
    method: 'POST',
    cookie: COOKIE_VALUE,
    body: '{}',
  });
  const textRelay = await POST(text.request, text.context);
  expect(textRelay.status).toBe(503);
  expect(await textRelay.text()).toBe('gateway refused the read');
});

it('2xx non-JSON body returns 502 and an unreachable gateway returns 503', async () => {
  mockFetch.mockImplementationOnce(async () => {
    return new Response('<html>gateway error page</html>', { status: 200 });
  });
  const nonJson = bookingRequest(['providers', 'prov-1', 'public'], {
    cookie: COOKIE_VALUE,
  });
  const badBody = await GET(nonJson.request, nonJson.context);
  expect(badBody.status).toBe(502);
  await expect(badBody.json()).resolves.toEqual({
    code: 'upstream_error',
    message: 'Booking service returned an unexpected response.',
  });

  mockFetch.mockImplementationOnce(async () => {
    throw new TypeError('fetch failed');
  });
  const unreachable = bookingRequest(['providers', 'prov-1', 'pubkey'], {
    cookie: COOKIE_VALUE,
  });
  const noGateway = await GET(unreachable.request, unreachable.context);
  expect(noGateway.status).toBe(503);
  await expect(noGateway.json()).resolves.toEqual({
    code: 'upstream_unavailable',
    message: 'Booking service is temporarily unavailable.',
  });
});

it('never echoes the token or forwards x-consumer-id', async () => {
  const { request, context } = bookingRequest(['bookings'], {
    method: 'POST',
    cookie: COOKIE_VALUE,
    body: '{}',
  });

  const response = await POST(request, context);

  const body = await response.text();
  expect(body).not.toContain(COOKIE_VALUE);
  response.headers.forEach((value) => {
    expect(value).not.toContain(COOKIE_VALUE);
  });
  expect(response.headers.get('set-cookie')).toBeNull();
  expect(capturedCalls).toHaveLength(1);
  expect(capturedCalls[0].headers['x-consumer-id']).toBeUndefined();
  expect(capturedCalls[0].headers['Authorization']).toBe(
    `Bearer ${COOKIE_VALUE}`,
  );
});
