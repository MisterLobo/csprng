/**
 * @jest-environment node
 *
 * Session-route contract spec (TKT-112; TKT-416c; TKT-416f AC6).
 *
 * Hermetic: `fetch` is stubbed, so neither the Gateway nor Core is
 * contacted. The `node` environment is per-file because `next/server`
 * extends the Web `Request` global at import time and the shared jest
 * config uses jsdom (see the providers proxy spec for the same reason).
 *
 * Every credential is planted by the server; no script-readable storage
 * appears in either route file. Tenancy is resolved from the mocked
 * validated Gateway response, never from a request field. The TKT-416f
 * refresh fixture is DISTINCT from the access fixture: the refresh cookie
 * must carry the Gateway's `refresh_token`, never a copy of the JWT.
 */
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

import { NextRequest } from 'next/server';

import { DELETE, GET, POST } from './route';

const GATEWAY_ORIGIN = 'http://gateway.test:3001';
const TOKEN_A = 'opaque.login.token.tenant-a';
const TOKEN_B = 'opaque.login.token.tenant-b';
// Distinct refresh credentials — a copy of the access token here would
// make the distinctness assertion pass vacuously.
const REFRESH_A = 'refresh.jwt.tenant-a.distinct';
const REFRESH_B = 'refresh.jwt.tenant-b.distinct';

interface ValidateFixture {
  status: number;
  body: Record<string, unknown>;
}

let fixture: ValidateFixture;

const mockFetch = jest.fn(
  async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    expect(String(input)).toBe(`${GATEWAY_ORIGIN}/api/v1/auth/validate`);
    expect(init?.method).toBe('POST');
    return new Response(JSON.stringify(fixture.body), {
      status: fixture.status,
      headers: { 'Content-Type': 'application/json' },
    });
  },
);

interface PostOptions {
  token?: unknown;
  remember?: unknown;
  /** Explicit TKT-416f refresh fixture; defaults to REFRESH_A when remembered. */
  refreshToken?: unknown;
  /** Suppress the default refresh field to prove the missing-field refusal. */
  omitRefresh?: boolean;
  extra?: Record<string, unknown>;
  host?: string;
  https?: boolean;
  tenantHeader?: string;
}

function sessionPost(options: PostOptions = {}): NextRequest {
  const body: Record<string, unknown> = {
    token: options.token === undefined ? TOKEN_A : options.token,
  };
  if (options.remember !== undefined) body['remember'] = options.remember;
  if (options.remember === true && !options.omitRefresh) {
    if (options.refreshToken !== undefined) {
      body['refresh_token'] = options.refreshToken;
    } else if (
      !Object.prototype.hasOwnProperty.call(
        options.extra ?? {},
        'refresh_token',
      )
    ) {
      body['refresh_token'] = REFRESH_A;
    }
  }
  if (options.extra !== undefined) Object.assign(body, options.extra);
  const headers: Record<string, string> = {
    'content-type': 'application/json',
  };
  if (options.tenantHeader !== undefined) {
    headers['x-tenant-id'] = options.tenantHeader;
  }
  const scheme = options.https === false ? 'http' : 'https';
  return new NextRequest(
    `${scheme}://${options.host ?? 'tenant-a.example.com'}/api/auth/session`,
    { method: 'POST', headers, body: JSON.stringify(body) },
  );
}

/** A JWT-shaped string whose payload carries the given `exp`. */
function jwtWithExp(exp: number): string {
  const header = Buffer.from(
    JSON.stringify({ alg: 'HS256', typ: 'JWT' }),
  ).toString('base64url');
  const payload = Buffer.from(
    JSON.stringify({ sub: 'sub-1', tenant_id: 'tenant-a', exp }),
  ).toString('base64url');
  return `${header}.${payload}.opaque-signature`;
}

function getRequest(token: string): NextRequest {
  return new NextRequest('https://tenant-a.example.com/api/auth/session', {
    method: 'GET',
    headers: { cookie: `csprng_auth_token=${token}` },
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
  fixture = { status: 200, body: { subject: 'sub-a', tenant_id: 'tenant-a' } };
  mockFetch.mockClear();
  global.fetch = mockFetch as unknown as typeof fetch;
  process.env['NEXT_PUBLIC_GATEWAY_URL'] = GATEWAY_ORIGIN;
});

afterAll(() => {
  global.fetch = originalFetch;
  delete process.env['NEXT_PUBLIC_GATEWAY_URL'];
});

describe('POST /api/auth/session cookie contract (TKT-416c)', () => {
  it('cookie_http_only plants both credentials with HttpOnly', async () => {
    const response = await POST(sessionPost({ remember: true }));
    const cookies = setCookies(response);
    expect(response.status).toBe(200);
    expect(cookieFor(cookies, 'csprng_auth_token')).toMatch(/;\s*HttpOnly/i);
    expect(cookieFor(cookies, 'csprng_refresh_token')).toMatch(/;\s*HttpOnly/i);
  });

  it('cookie_path_api_auth scopes the refresh cookie to the auth prefix', async () => {
    const cookies = setCookies(await POST(sessionPost({ remember: true })));
    expect(cookieFor(cookies, 'csprng_refresh_token')).toMatch(
      /;\s*Path=\/api\/auth(?:;|$)/,
    );
    expect(cookieFor(cookies, 'csprng_auth_token')).toMatch(
      /;\s*Path=\/(?:;|$)/,
    );
  });

  it('cookie_samesite_lax pins SameSite=Lax on both cookies', async () => {
    const cookies = setCookies(await POST(sessionPost({ remember: true })));
    expect(cookieFor(cookies, 'csprng_auth_token')).toMatch(
      /;\s*SameSite=Lax/i,
    );
    expect(cookieFor(cookies, 'csprng_refresh_token')).toMatch(
      /;\s*SameSite=Lax/i,
    );
  });

  it('cookie_secure_https pins Secure on HTTPS and omits it on plain http', async () => {
    const secureCookies = setCookies(
      await POST(sessionPost({ remember: true, https: true })),
    );
    expect(cookieFor(secureCookies, 'csprng_refresh_token')).toMatch(
      /;\s*Secure(?:;|$)/i,
    );
    fixture.body = { subject: 'sub-a', tenant_id: 'tenant-a' };
    const plainCookies = setCookies(
      await POST(sessionPost({ remember: true, https: false })),
    );
    expect(cookieFor(plainCookies, 'csprng_refresh_token')).not.toMatch(
      /;\s*Secure(?:;|$)/i,
    );
  });

  it('cookie_no_domain never emits a Domain attribute', async () => {
    const cookies = setCookies(
      await POST(
        sessionPost({
          remember: true,
          host: 'tenant-a.brand.example.com',
        }),
      ),
    );
    for (const cookie of cookies) expect(cookie).not.toMatch(/;\s*Domain=/i);
  });

  it('cookie_host_only_per_tenant keeps each host credential separate', async () => {
    const first = setCookies(
      await POST(
        sessionPost({
          remember: true,
          token: TOKEN_A,
          refreshToken: REFRESH_A,
          host: 'tenant-a.example.com',
        }),
      ),
    );
    const second = setCookies(
      await POST(
        sessionPost({
          remember: true,
          token: TOKEN_B,
          refreshToken: REFRESH_B,
          host: 'tenant-b.example.com',
        }),
      ),
    );
    const firstRefresh = cookieFor(first, 'csprng_refresh_token');
    const secondRefresh = cookieFor(second, 'csprng_refresh_token');
    expect(firstRefresh).toContain(REFRESH_A);
    expect(secondRefresh).toContain(REFRESH_B);
    for (const cookie of [...first, ...second]) {
      expect(cookie).not.toMatch(/;\s*Domain=/i);
    }
  });

  it('no_js_storage leaves neither credential in a JS-readable surface', () => {
    const files = [
      'src/app/api/auth/session/route.ts',
      'src/app/api/auth/refresh/route.ts',
    ];
    for (const file of files) {
      const source = readFileSync(resolve(process.cwd(), file), 'utf8');
      const code = source
        .split('\n')
        .filter((line) => !/^\s*(\*|\/\*|\*\/|\/\/)/.test(line))
        .join('\n');
      expect(code).not.toMatch(/document\.cookie|localStorage|sessionStorage/);
    }
  });

  it('remember_non_boolean_rejected refuses strings and numbers generically', async () => {
    for (const remember of ['yes', 1]) {
      const response = await POST(sessionPost({ remember }));
      expect(response.status).toBe(400);
      const body = (await response.json()) as Record<string, unknown>;
      expect(body).toEqual({
        code: 'invalid_request',
        message: 'Invalid request.',
      });
      expect(JSON.stringify(body)).not.toContain(String(remember));
      expect(setCookies(response)).toHaveLength(0);
    }
    expect(mockFetch).not.toHaveBeenCalled();
  });

  it('client_lifetime_rejected refuses every caller-chosen duration field', async () => {
    for (const extra of [
      { maxAge: 3600 },
      { ttl: 3600 },
      { expiresIn: 3600 },
      { max_age: 3600 },
    ]) {
      const response = await POST(sessionPost({ remember: true, extra }));
      expect(response.status).toBe(400);
      expect(setCookies(response)).toHaveLength(0);
    }
    expect(mockFetch).not.toHaveBeenCalled();
  });

  it('remember_absent_session_only plants no refresh cookie and no expiry', async () => {
    const response = await POST(sessionPost());
    const cookies = setCookies(response);
    expect(response.status).toBe(200);
    expect(cookieFor(cookies, 'csprng_refresh_token')).toBe('');
    expect(cookieFor(cookies, 'csprng_auth_token')).not.toMatch(
      /;\s*Max-Age=/i,
    );
  });

  it('tenancy_absent_no_cookie refuses a validated session with no tenant', async () => {
    fixture = { status: 200, body: { subject: 'sub-a', tenant_id: '' } };
    const response = await POST(sessionPost({ remember: true }));
    expect(response.status).toBe(403);
    expect(setCookies(response)).toHaveLength(0);
  });

  it('tenancy_client_supplied_no_cookie refuses a supplied tenant header', async () => {
    const response = await POST(
      sessionPost({ remember: true, tenantHeader: 'tenant-b' }),
    );
    expect(response.status).toBe(403);
    expect(setCookies(response)).toHaveLength(0);
    expect(mockFetch).not.toHaveBeenCalled();
  });

  it('cross_tenant_cookie_unreadable never shares a credential across hosts', async () => {
    const tenantA = setCookies(
      await POST(
        sessionPost({
          remember: true,
          token: TOKEN_A,
          refreshToken: REFRESH_A,
        }),
      ),
    );
    const tenantB = setCookies(
      await POST(
        sessionPost({
          remember: true,
          token: TOKEN_B,
          refreshToken: REFRESH_B,
          host: 'tenant-b.example.com',
        }),
      ),
    );
    expect(cookieFor(tenantA, 'csprng_refresh_token')).not.toContain(REFRESH_B);
    expect(cookieFor(tenantB, 'csprng_refresh_token')).not.toContain(REFRESH_A);
    expect(cookieFor(tenantA, 'csprng_auth_token')).not.toContain(TOKEN_B);
    expect(cookieFor(tenantB, 'csprng_auth_token')).not.toContain(TOKEN_A);
  });

  it('refresh_cookie_uses_distinct_credential', async () => {
    const response = await POST(sessionPost({ remember: true }));
    const cookies = setCookies(response);
    const refresh = cookieFor(cookies, 'csprng_refresh_token');
    const access = cookieFor(cookies, 'csprng_auth_token');
    expect(response.status).toBe(200);
    expect(refresh).toContain(REFRESH_A);
    expect(refresh).not.toContain(TOKEN_A);
    expect(access).toContain(TOKEN_A);
    expect(access).not.toContain(REFRESH_A);
    // ADR-017c D3: the credential expires on the server; the cookie stays
    // a browser-session cookie with no Max-Age and no Domain.
    expect(refresh).not.toMatch(/;\s*Max-Age=/i);
    expect(refresh).not.toMatch(/;\s*Domain=/i);
  });

  it('refresh_missing_or_malformed_fails_closed_without_cookies', async () => {
    for (const options of [
      { omitRefresh: true },
      { refreshToken: '' },
      { refreshToken: 42 },
      { refreshToken: 'x'.repeat(8193) },
    ]) {
      const response = await POST(sessionPost({ remember: true, ...options }));
      expect(response.status).toBe(400);
      expect(await response.json()).toEqual({
        code: 'invalid_request',
        message: 'Invalid request.',
      });
      expect(setCookies(response)).toHaveLength(0);
    }
    expect(mockFetch).not.toHaveBeenCalled();
  });

  it('refresh_ignored_without_remember plants a session-only cookie', async () => {
    const response = await POST(
      sessionPost({ remember: false, refreshToken: REFRESH_A }),
    );
    const cookies = setCookies(response);
    expect(response.status).toBe(200);
    expect(cookieFor(cookies, 'csprng_auth_token')).toContain(TOKEN_A);
    expect(cookieFor(cookies, 'csprng_refresh_token')).toBe('');
  });
});

describe('GET /api/auth/session expiry discriminator (TKT-416c)', () => {
  it('expiry_401_code marks only an access JWT whose exp is past', async () => {
    fixture = { status: 401, body: { code: 'invalid_or_expired' } };
    const token = jwtWithExp(Math.floor(Date.now() / 1000) - 60);
    const response = await GET(getRequest(token));
    expect(response.status).toBe(401);
    const body = (await response.json()) as Record<string, unknown>;
    expect(body['code']).toBe('access_token_expired');
    expect(Object.keys(body).sort()).toEqual([
      'authenticated',
      'code',
      'message',
    ]);
    expect(JSON.stringify(body)).not.toContain(token);
  });

  it('nonexpiry_401_no_code keeps invalid and unexpired denials generic', async () => {
    fixture = { status: 401, body: { code: 'invalid_or_expired' } };
    for (const token of [
      jwtWithExp(Math.floor(Date.now() / 1000) + 3600),
      'not-a-jwt',
    ]) {
      const response = await GET(getRequest(token));
      expect(response.status).toBe(401);
      const body = (await response.json()) as Record<string, unknown>;
      expect(body['code']).toBe('unauthenticated');
      expect(body).not.toHaveProperty('access_token_expired');
    }
  });

  it('any_403_no_code never carries the expiry trigger', async () => {
    fixture = { status: 403, body: { code: 'invalid_or_expired' } };
    const response = await GET(getRequest(jwtWithExp(1)));
    expect(response.status).not.toBe(403);
    expect(response.status).toBe(401);
    const body = (await response.json()) as Record<string, unknown>;
    expect(body['code']).toBe('unauthenticated');
    expect(JSON.stringify(body)).not.toContain('access_token_expired');
  });
});

describe('DELETE /api/auth/session', () => {
  it('clears both cookies with maxAge 0 and the plant attributes', async () => {
    const response = await DELETE(
      new NextRequest('https://tenant-a.example.com/api/auth/session', {
        method: 'DELETE',
      }),
    );
    const cookies = setCookies(response);
    expect(cookieFor(cookies, 'csprng_auth_token')).toMatch(/Max-Age=0/i);
    expect(cookieFor(cookies, 'csprng_refresh_token')).toMatch(/Max-Age=0/i);
    expect(cookieFor(cookies, 'csprng_refresh_token')).toMatch(
      /;\s*Path=\/api\/auth(?:;|$)/,
    );
    expect(cookieFor(cookies, 'csprng_refresh_token')).toMatch(/;\s*HttpOnly/i);
  });
});
