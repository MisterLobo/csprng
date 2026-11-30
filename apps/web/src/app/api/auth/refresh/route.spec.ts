/**
 * @jest-environment node
 *
 * Refresh-proxy contract spec (TKT-416c).
 *
 * Hermetic: `fetch` is stubbed, so neither the Gateway nor Core is
 * contacted. The `node` environment is per-file because `next/server`
 * extends the Web `Request` global at import time.
 *
 * What is asserted: POST-only dispatch, the inline same-origin guard on
 * `Origin`/`Referer`, that a cross-site POST performs zero upstream
 * traffic, that a same-site POST forwards exactly `{ token }` from the
 * HttpOnly cookie and plants both rotated HttpOnly cookies, and that
 * errors never enumerate an account or credential.
 */
import { NextRequest } from 'next/server';

import { DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT } from './route';

const GATEWAY_ORIGIN = 'http://gateway.test:3001';
const APP_ORIGIN = 'https://app.example.com';
const REFRESH_CREDENTIAL = 'opaque.refresh.credential.tenant-a';
const ROTATED_ACCESS = 'opaque.rotated.access.tenant-a';
const ROTATED_REFRESH = 'opaque.rotated.refresh.tenant-a';

interface CapturedCall {
  url: string;
  method: string;
  body: string | null;
}

const captured: CapturedCall[] = [];

let upstreamStatus = 200;
let upstreamBody: Record<string, unknown> = {
  token: ROTATED_ACCESS,
  refresh_token: ROTATED_REFRESH,
  token_type: 'Bearer',
  subject: 'sub-a',
  tenant_id: 'tenant-a',
  roles: ['user'],
};

const mockFetch = jest.fn(
  async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    captured.push({
      url: String(input),
      method: init?.method ?? 'GET',
      body: typeof init?.body === 'string' ? init.body : null,
    });
    return new Response(JSON.stringify(upstreamBody), {
      status: upstreamStatus,
      headers: { 'Content-Type': 'application/json' },
    });
  },
);

interface RequestOptions {
  origin?: string | null;
  referer?: string | null;
  credential?: string | null;
}

function refreshRequest(options: RequestOptions = {}): NextRequest {
  const headers: Record<string, string> = {};
  if (options.origin === undefined) headers['origin'] = APP_ORIGIN;
  else if (options.origin !== null) headers['origin'] = options.origin;
  if (options.referer !== undefined && options.referer !== null) {
    headers['referer'] = options.referer;
  }
  if (
    options.credential === undefined ||
    (options.credential !== undefined && options.credential !== null)
  ) {
    headers['cookie'] =
      `csprng_refresh_token=${options.credential ?? REFRESH_CREDENTIAL}`;
  }
  return new NextRequest(`${APP_ORIGIN}/api/auth/refresh`, {
    method: 'POST',
    headers,
  });
}

function setCookies(response: Response): string[] {
  const headers = response.headers as Headers & {
    getSetCookie?: () => string[];
  };
  if (typeof headers.getSetCookie === 'function') return headers.getSetCookie();
  const raw = headers.get('set-cookie') ?? '';
  return raw.length > 0 ? raw.split(/,(?=[^;,]+=)/) : [];
}

function cookieFor(cookies: string[], name: string): string {
  return cookies.find((value) => value.startsWith(`${name}=`)) ?? '';
}

const originalFetch = global.fetch;

beforeEach(() => {
  upstreamStatus = 200;
  upstreamBody = {
    token: ROTATED_ACCESS,
    refresh_token: ROTATED_REFRESH,
    token_type: 'Bearer',
    subject: 'sub-a',
    tenant_id: 'tenant-a',
    roles: ['user'],
  };
  captured.length = 0;
  mockFetch.mockClear();
  global.fetch = mockFetch as unknown as typeof fetch;
  process.env['NEXT_PUBLIC_GATEWAY_URL'] = GATEWAY_ORIGIN;
});

afterAll(() => {
  global.fetch = originalFetch;
  delete process.env['NEXT_PUBLIC_GATEWAY_URL'];
});

describe('POST /api/auth/refresh (TKT-416c)', () => {
  it('refresh_post_only returns 405 for every non-POST method', async () => {
    for (const handler of [GET, PUT, PATCH, DELETE, HEAD, OPTIONS]) {
      const response = await handler();
      expect(response.status).toBe(405);
    }
    expect(await POST(refreshRequest())).not.toHaveProperty('status', 405);
    expect(captured).toHaveLength(1);
  });

  it('refresh_same_origin_guard accepts Origin and Referer from this origin only', async () => {
    const byOrigin = await POST(refreshRequest({ origin: APP_ORIGIN }));
    expect(byOrigin.status).toBe(200);

    const byReferer = await POST(
      refreshRequest({ origin: null, referer: `${APP_ORIGIN}/dashboard` }),
    );
    expect(byReferer.status).toBe(200);

    for (const request of [
      refreshRequest({ origin: 'https://evil.example' }),
      refreshRequest({ origin: 'null' }),
      refreshRequest({ origin: null, referer: 'https://evil.example/x' }),
      refreshRequest({ origin: null }),
    ]) {
      const response = await POST(request);
      expect(response.status).toBe(403);
      expect(((await response.json()) as { code: string })['code']).toBe(
        'origin_not_allowed',
      );
    }
    expect(captured).toHaveLength(2);
  });

  it('cross_site_no_rotation drops the request before any upstream call', async () => {
    const response = await POST(
      refreshRequest({
        origin: 'https://evil.example',
        credential: REFRESH_CREDENTIAL,
      }),
    );
    expect(response.status).toBe(403);
    expect(mockFetch).not.toHaveBeenCalled();
    expect(captured).toHaveLength(0);
    expect(setCookies(response)).toHaveLength(0);
  });

  it('refresh_valid_same_site_rotates_cookie proxies the credential and plants both cookies', async () => {
    const response = await POST(refreshRequest());
    expect(response.status).toBe(200);
    expect(captured).toEqual([
      {
        url: `${GATEWAY_ORIGIN}/api/v1/auth/refresh`,
        method: 'POST',
        body: JSON.stringify({ token: REFRESH_CREDENTIAL }),
      },
    ]);

    const cookies = setCookies(response);
    const access = cookieFor(cookies, 'csprng_auth_token');
    const refresh = cookieFor(cookies, 'csprng_refresh_token');
    expect(access).toContain(ROTATED_ACCESS);
    expect(access).toMatch(/;\s*HttpOnly/i);
    expect(access).toMatch(/;\s*Path=\/(?:;|$)/);
    expect(refresh).toContain(ROTATED_REFRESH);
    expect(refresh).toMatch(/;\s*HttpOnly/i);
    expect(refresh).toMatch(/;\s*Path=\/api\/auth(?:;|$)/);
    expect(refresh).toMatch(/;\s*SameSite=Lax/i);
    expect(refresh).toMatch(/;\s*Secure(?:;|$)/i);
    expect(refresh).not.toMatch(/;\s*Domain=/i);

    const body = (await response.json()) as Record<string, unknown>;
    expect(body['subject']).toBe('sub-a');
    expect(JSON.stringify(body)).not.toContain(REFRESH_CREDENTIAL);
    expect(JSON.stringify(body)).not.toContain(ROTATED_REFRESH);
  });

  it('generic_errors_no_enumeration hides upstream and credential detail', async () => {
    upstreamStatus = 401;
    upstreamBody = {
      code: 'invalid_or_expired',
      message: 'Authentication failed',
      email: 'victim@example.test',
      jti: 'secret-rotation-marker',
    };
    const denied = await POST(refreshRequest());
    expect(denied.status).toBe(401);
    const deniedBody = JSON.stringify(await denied.json());
    expect(deniedBody).not.toContain('victim@example.test');
    expect(deniedBody).not.toContain('secret-rotation-marker');
    expect(deniedBody).not.toContain(REFRESH_CREDENTIAL);

    upstreamStatus = 503;
    const unavailable = await POST(refreshRequest());
    expect(unavailable.status).toBe(503);
    expect(setCookies(unavailable)).toHaveLength(0);

    const noCookie = await POST(refreshRequest({ credential: null }));
    expect(noCookie.status).toBe(401);
    expect(mockFetch).toHaveBeenCalledTimes(2);
  });
});
