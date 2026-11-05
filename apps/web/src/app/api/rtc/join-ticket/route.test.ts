/**
 * @jest-environment node
 *
 * Join-ticket mint proxy spec (TKT-207y).
 *
 * The `node` environment is REQUIRED here, and it is per-file on purpose:
 * the app's jest configuration is `testEnvironment: 'jsdom'` with no
 * setup files and no polyfills (`apps/web/jest.config.cts`), jsdom does
 * not expose the Web `Request` global, and `next/server` extends it at
 * import time — so a spec that imports the handler under the default
 * environment dies at import time with `ReferenceError: Request is not
 * defined`. The shared jest config is NOT edited by this slice; the
 * per-file docblock is the narrow route (same as the TKT-290a spec).
 *
 * Offline only: the global `fetch` is stubbed, so the gateway is never
 * reached. What is asserted is this hop's own contract (TKT-207y):
 *  - a missing or foreign inbound `Origin` is dropped BEFORE any
 *    upstream call;
 *  - the outbound fetch names the web app's origin in its `Origin`
 *    header (the RC-2 mechanism the gateway allowlist admits);
 *  - the response body carries EXACTLY the gateway's two fields,
 *    `ticket` and `expires_at`;
 *  - the session cookie and the bearer never appear in any response
 *    header or body.
 */
import { NextRequest } from 'next/server';

import { POST } from './route';

/** The session cookie's value — the fixture the no-leak proof anchors on. */
const COOKIE_VALUE = 'session.core.jwt.opaque';

/** The bearer header value the upstream call must carry. */
const BEARER_VALUE = ['Bearer', COOKIE_VALUE].join(' ');

/** The gateway origin (`gatewayBase()` reads `NEXT_PUBLIC_GATEWAY_URL`). */
const GATEWAY_ORIGIN = 'http://gateway.test:3001';

/** The upstream path this proxy is contracted to call. */
const JOIN_TICKET_UPSTREAM_URL = `${GATEWAY_ORIGIN}/api/v1/auth/join-ticket`;

/** The web app's own origin — the only inbound Origin admitted. */
const WEB_ORIGIN = 'http://localhost:3000';

/** A foreign origin — never admitted by the inbound allowlist. */
const FOREIGN_ORIGIN = 'https://evil.example';

/** A landed-shaped join-ticket response. */
const UPSTREAM_BODY = { ticket: 'opaque-join-ticket', expires_at: 1760000000 };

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

interface JoinTicketRequestOptions {
  origin?: string;
  contentType?: string;
  cookie?: string;
}

/** Build a join-ticket POST, by default fully valid and authenticated. */
function joinTicketRequest(
  options: JoinTicketRequestOptions = {},
): NextRequest {
  const headers = new Headers();
  if (options.origin !== undefined) {
    headers.set('origin', options.origin);
  }
  headers.set('content-type', options.contentType ?? 'application/json');
  headers.set('cookie', `csprng_auth_token=${options.cookie ?? COOKIE_VALUE}`);
  return new NextRequest('http://localhost:3000/api/rtc/join-ticket', {
    method: 'POST',
    headers,
    body: JSON.stringify({ room_id: 'room-1', peer_id: 'peer-1' }),
  });
}

const originalFetch = global.fetch;

beforeEach(() => {
  capturedCalls.length = 0;
  mockFetch.mockReset();
  mockFetch.mockImplementation(defaultUpstream);
  global.fetch = mockFetch as unknown as typeof fetch;
  process.env['NEXT_PUBLIC_GATEWAY_URL'] = GATEWAY_ORIGIN;
  process.env['CORS_ORIGIN'] = WEB_ORIGIN;
});

afterAll(() => {
  global.fetch = originalFetch;
  delete process.env['NEXT_PUBLIC_GATEWAY_URL'];
  delete process.env['CORS_ORIGIN'];
});

describe('POST /api/rtc/join-ticket (TKT-207y)', () => {
  it('rejects a request with no Origin before calling upstream', async () => {
    const response = await POST(joinTicketRequest());

    expect(response.status).toBe(403);
    expect(mockFetch).not.toHaveBeenCalled();
    expect(capturedCalls).toHaveLength(0);
  });

  it('rejects a request with a foreign Origin before calling upstream', async () => {
    const response = await POST(joinTicketRequest({ origin: FOREIGN_ORIGIN }));

    expect(response.status).toBe(403);
    expect(mockFetch).not.toHaveBeenCalled();
    expect(capturedCalls).toHaveLength(0);
  });

  it('sets Origin naming the web app origin on the upstream fetch', async () => {
    await POST(joinTicketRequest({ origin: WEB_ORIGIN }));

    expect(capturedCalls).toHaveLength(1);
    const call = capturedCalls[0];
    expect(call.url).toBe(JOIN_TICKET_UPSTREAM_URL);
    expect(call.method).toBe('POST');
    // The session cookie value rides upstream as the bearer — server-side
    // only — alongside the explicit Origin the gateway allowlist admits.
    expect(call.headers['Authorization']).toBe(BEARER_VALUE);
    expect(call.headers['Origin']).toBe(WEB_ORIGIN);
    expect(call.headers['Content-Type']).toBe('application/json');
    expect(JSON.parse(call.body ?? '{}')).toEqual({
      room_id: 'room-1',
      peer_id: 'peer-1',
    });
  });

  it('returns exactly the ticket and expires_at keys', async () => {
    const response = await POST(joinTicketRequest({ origin: WEB_ORIGIN }));

    expect(response.status).toBe(200);
    const body = (await response.json()) as Record<string, unknown>;
    expect(Object.keys(body).sort()).toEqual(['expires_at', 'ticket']);
    expect(body).toEqual(UPSTREAM_BODY);
  });

  it('never puts the session cookie or bearer in any response header or body', async () => {
    const response = await POST(joinTicketRequest({ origin: WEB_ORIGIN }));

    const headerValues: string[] = [];
    response.headers.forEach((value) => {
      headerValues.push(value);
    });
    for (const value of headerValues) {
      expect(value).not.toContain(COOKIE_VALUE);
      expect(value).not.toContain(BEARER_VALUE);
    }

    const body = await response.text();
    expect(body).not.toContain(COOKIE_VALUE);
    expect(body).not.toContain(BEARER_VALUE);
  });
});
