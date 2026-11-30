/**
 * @jest-environment node
 *
 * Bookings-list proxy spec (TKT-399).
 *
 * The `node` environment is REQUIRED here, and it is per-file on purpose:
 * the app's jest configuration is `testEnvironment: 'jsdom'` with no setup
 * files and no polyfills (`apps/web/jest.config.cts`); jsdom does not
 * expose the Web `Request` global, and `next/server` extends it at import
 * time. The shared jest config is NOT edited by this slice — the
 * per-file docblock is the narrow route (TKT-290a precedent).
 *
 * Offline only: the global `fetch` is stubbed, so the gateway is never
 * reached. What is asserted is the proxy's own contract: a missing session
 * cookie fails closed without an upstream call; a present cookie yields
 * exactly one upstream bearer and no forwarded cookie header; a failed
 * upstream is relayed with its own status and body; a non-JSON 2xx is a
 * 502; and the credential is never echoed to the browser.
 */
import { NextRequest } from 'next/server';

import { GET } from './route';

/** The session cookie's value — the fixture the no-echo proof anchors on. */
const COOKIE_VALUE = 'session.core.jwt.bookings';

/** The gateway origin (`gatewayBase()` reads `NEXT_PUBLIC_GATEWAY_URL`). */
const GATEWAY_ORIGIN = 'http://gateway.test:3001';

/** The upstream path this proxy is contracted to call. */
const BOOKINGS_UPSTREAM_URL = `${GATEWAY_ORIGIN}/api/v1/bookings`;

/** A landed-shaped bookings-list response body. */
const UPSTREAM_BODY = {
  bookings: [
    {
      booking_id: 'bkg-399-1',
      provider_id: 'prov-399-1',
      status: 'CONFIRMED',
      slot_start_utc: '2099-01-01T10:00:00Z',
      slot_end_utc: '2099-01-01T11:00:00Z',
    },
  ],
  next_cursor: '',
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

/** Build a bookings GET, optionally carrying the session cookie. */
function bookingsRequest(cookie?: string, query = ''): NextRequest {
  const headers = new Headers();
  if (cookie !== undefined) {
    headers.set('cookie', `csprng_auth_token=${cookie}`);
  }
  return new NextRequest(`http://localhost:3000/api/bookings${query}`, {
    method: 'GET',
    headers,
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

it('no cookie returns 401 with a generic envelope without calling the gateway', async () => {
  const response = await GET(bookingsRequest());

  expect(response.status).toBe(401);
  await expect(response.json()).resolves.toEqual({
    code: 'unauthenticated',
    message: 'Session expired or invalid. Please sign in again.',
  });
  expect(mockFetch).not.toHaveBeenCalled();
  expect(capturedCalls).toHaveLength(0);
});

it('cookie present sends exactly one bearer and no Cookie header upstream', async () => {
  const response = await GET(
    bookingsRequest(COOKIE_VALUE, '?cursor=c-399&page_size=100'),
  );

  expect(capturedCalls).toHaveLength(1);
  const call = capturedCalls[0];
  expect(call.url).toBe(`${BOOKINGS_UPSTREAM_URL}?cursor=c-399&page_size=100`);
  expect(call.method).toBe('GET');
  expect(call.body).toBeNull();
  expect(Object.keys(call.headers)).toEqual(['Authorization']);
  expect(call.headers['Authorization']).toBe(`Bearer ${COOKIE_VALUE}`);
  expect(call.headers['Cookie']).toBeUndefined();
  expect(call.headers['cookie']).toBeUndefined();

  expect(response.status).toBe(200);
  await expect(response.json()).resolves.toEqual(UPSTREAM_BODY);
});

it('upstream non-OK status and body are relayed verbatim', async () => {
  mockFetch.mockImplementationOnce(async () => {
    return new Response(
      JSON.stringify({ code: 'forbidden', message: 'nope' }),
      { status: 403, headers: { 'Content-Type': 'application/json' } },
    );
  });

  const jsonRelay = await GET(bookingsRequest(COOKIE_VALUE));
  expect(jsonRelay.status).toBe(403);
  await expect(jsonRelay.json()).resolves.toEqual({
    code: 'forbidden',
    message: 'nope',
  });

  mockFetch.mockImplementationOnce(async () => {
    return new Response('gateway refused the read', { status: 503 });
  });

  const textRelay = await GET(bookingsRequest(COOKIE_VALUE));
  expect(textRelay.status).toBe(503);
  expect(await textRelay.text()).toBe('gateway refused the read');
});

it('2xx non-JSON body returns 502', async () => {
  mockFetch.mockImplementationOnce(async () => {
    return new Response('<html>gateway error page</html>', { status: 200 });
  });

  const response = await GET(bookingsRequest(COOKIE_VALUE));

  expect(response.status).toBe(502);
  await expect(response.json()).resolves.toEqual({
    code: 'upstream_error',
    message: 'Bookings service returned an unexpected response.',
  });
});

it('never echoes the token to the browser', async () => {
  const response = await GET(bookingsRequest(COOKIE_VALUE));

  const body = await response.text();
  expect(body).not.toContain(COOKIE_VALUE);
  response.headers.forEach((value) => {
    expect(value).not.toContain(COOKIE_VALUE);
  });
});
