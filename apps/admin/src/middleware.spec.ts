/**
 * @jest-environment node
 */
/**
 * TKT-277e — origin-aware middleware perimeter (ADR-027 amendment D8, AC4).
 *
 * Directly invokes the exported `middleware` with real `NextRequest`
 * objects (host header + cookie header + path) and asserts the actual
 * response: redirect status/location vs `next()` + injected headers.
 * Node environment because `next/server` needs the fetch globals
 * (`Request`) that jsdom does not provide — no production seam edit
 * was needed; the exported function is directly invocable.
 *
 * Deterministic: env overridden per test and restored; no network,
 * no clock, no server.
 *
 * Coverage map (brief bullets):
 * - operator origin: allowlist perimeter (tenant-only routes redirect
 *   to /provisioning; operator routes pass with the operator cookie
 *   namespace, never the tenant one).
 * - tenant origin: tenant-scope perimeter (settings/provisioning
 *   gated on the tenant session cookie); an operator cookie alone
 *   does NOT authorize (cross-origin isolation).
 * - unknown origin: fail-closed default (null classification -> the
 *   narrower tenant perimeter, never operator).
 * - accept route on the tenant origin: reachable without a session
 *   (the session-creation transition). The middleware does not parse
 *   the token; malformed-token collapse lives downstream and is
 *   asserted in admin-accept/api.spec.ts (generic denial).
 * - negatives: missing auth (tenant settings/provisioning without
 *   the tenant cookie), operator-cookie-on-tenant-origin, unknown
 *   origin, spoofed x-admin-origin header, accept with no/garbage
 *   token (still reachable at this layer).
 */
import { NextRequest } from 'next/server';
import { middleware } from './middleware';
import {
  ADMIN_ORIGIN_HEADER,
  OPERATOR_COOKIE_PREFIX,
  TENANT_COOKIE_PREFIX,
} from './lib/origin';

const KEYS = [
  'ADMIN_ORIGIN',
  'ADMIN_OPERATOR_HOSTS',
  'ADMIN_TENANT_HOSTS',
] as const;

const OPERATOR_HOST = 'admin.csprng.io';
const TENANT_HOST = 'tenant.csprng.io';
const OPERATOR_SESSION = `${OPERATOR_COOKIE_PREFIX}session`;
const TENANT_SESSION = `${TENANT_COOKIE_PREFIX}session`;

interface ReqOpts {
  host?: string;
  forwardedHost?: string;
  cookie?: string;
  spoofedOrigin?: string;
}

function req(pathWithQuery: string, opts: ReqOpts = {}): NextRequest {
  const host = opts.host ?? TENANT_HOST;
  const headers: Record<string, string> = { host };
  if (opts.forwardedHost !== undefined) {
    headers['x-forwarded-host'] = opts.forwardedHost;
  }
  if (opts.cookie !== undefined) {
    headers['cookie'] = opts.cookie;
  }
  if (opts.spoofedOrigin !== undefined) {
    headers['x-admin-origin'] = opts.spoofedOrigin;
  }
  return new NextRequest(`https://${host}${pathWithQuery}`, { headers });
}

function expectRedirect(
  res: ReturnType<typeof middleware>,
  expectedPath: string,
  baseUrl: string,
): void {
  expect(res.status).toBe(307);
  const location = res.headers.get('location');
  expect(location).not.toBeNull();
  const locUrl = new URL(location as string);
  expect(locUrl.pathname).toBe(expectedPath);
  expect(`${locUrl.origin}`).toBe(new URL(baseUrl).origin);
  // Redirects carry no injected origin/cookie headers and mint no cookie.
  expect(res.headers.get(ADMIN_ORIGIN_HEADER)).toBeNull();
  expect(res.headers.get('x-admin-session-cookie')).toBeNull();
  expect(res.headers.get('set-cookie')).toBeNull();
}

function expectNext(
  res: ReturnType<typeof middleware>,
  origin: 'operator' | 'tenant',
): void {
  expect(res.status).toBe(200);
  expect(res.headers.get('location')).toBeNull();
  expect(res.headers.get(ADMIN_ORIGIN_HEADER)).toBe(origin);
  const expectedCookie =
    origin === 'operator' ? OPERATOR_SESSION : TENANT_SESSION;
  expect(res.headers.get('x-admin-session-cookie')).toBe(expectedCookie);
  // The middleware never mints a session identifier (D8 fixation rule).
  expect(res.headers.get('set-cookie')).toBeNull();
}

describe('middleware perimeter (TKT-277e, D8)', () => {
  const saved: Partial<Record<(typeof KEYS)[number], string | undefined>> = {};

  beforeEach(() => {
    for (const k of KEYS) {
      saved[k] = process.env[k];
      delete process.env[k];
    }
  });

  afterEach(() => {
    for (const k of KEYS) {
      if (saved[k] === undefined) delete process.env[k];
      else process.env[k] = saved[k];
    }
  });

  describe('operator origin: allowlist perimeter', () => {
    it('passes operator routes through with the operator cookie namespace', () => {
      expectNext(
        middleware(req('/provisioning', { host: OPERATOR_HOST })),
        'operator',
      );
      expectNext(
        middleware(req('/settings/tenant?slug=x', { host: OPERATOR_HOST })),
        'operator',
      );
      expectNext(middleware(req('/', { host: OPERATOR_HOST })), 'operator');
    });

    it('uses the operator session cookie name, never the tenant one', () => {
      const res = middleware(req('/provisioning', { host: OPERATOR_HOST }));
      expect(res.headers.get('x-admin-session-cookie')).toBe(OPERATOR_SESSION);
      expect(res.headers.get('x-admin-session-cookie')).not.toBe(
        TENANT_SESSION,
      );
      expect(OPERATOR_SESSION).not.toBe(TENANT_SESSION);
    });

    it('redirects tenant-founder wizard routes to /provisioning', () => {
      expectRedirect(
        middleware(req('/onboarding/organization', { host: OPERATOR_HOST })),
        '/provisioning',
        `https://${OPERATOR_HOST}/onboarding/organization`,
      );
      expectRedirect(
        middleware(req('/onboarding', { host: OPERATOR_HOST })),
        '/provisioning',
        `https://${OPERATOR_HOST}/onboarding`,
      );
    });

    it('redirects the accept route to /provisioning (no accept on operator origin)', () => {
      expectRedirect(
        middleware(req('/accept/invite?token=abc', { host: OPERATOR_HOST })),
        '/provisioning',
        `https://${OPERATOR_HOST}/accept/invite`,
      );
    });

    it('negative: a tenant cookie does not rescue an operator-origin wizard request', () => {
      // Cross-origin isolation: a tenant session cookie presented on
      // the operator origin is meaningless — the tenant-founder work
      // still does not exist there.
      expectRedirect(
        middleware(
          req('/onboarding/team', {
            host: OPERATOR_HOST,
            cookie: `${TENANT_SESSION}=abc`,
          }),
        ),
        '/provisioning',
        `https://${OPERATOR_HOST}/onboarding/team`,
      );
    });

    it('negative: operator origin does not tenant-gate settings/provisioning', () => {
      // No session of either origin: the operator perimeter passes
      // these routes (allowlist enforcement lives downstream); what
      // it never does is apply the tenant accept redirect.
      const settings = middleware(
        req('/settings/tenant', { host: OPERATOR_HOST }),
      );
      expect(settings.status).toBe(200);
      expect(settings.headers.get('location')).toBeNull();
      const provisioning = middleware(
        req('/provisioning/status', { host: OPERATOR_HOST }),
      );
      expect(provisioning.status).toBe(200);
      expect(provisioning.headers.get('location')).toBeNull();
    });
  });

  describe('tenant origin: tenant-scope perimeter + isolation', () => {
    it('gates settings/provisioning on the tenant session cookie (missing auth redirects)', () => {
      expectRedirect(
        middleware(req('/settings/tenant', { host: TENANT_HOST })),
        '/accept/invite',
        `https://${TENANT_HOST}/settings/tenant`,
      );
      expectRedirect(
        middleware(req('/provisioning/status', { host: TENANT_HOST })),
        '/accept/invite',
        `https://${TENANT_HOST}/provisioning/status`,
      );
    });

    it('gates tenant-onboard routes on the tenant session cookie (TKT-316a)', () => {
      expectRedirect(
        middleware(req('/tenant-onboard/welcome', { host: TENANT_HOST })),
        '/accept/invite',
        `https://${TENANT_HOST}/tenant-onboard/welcome`,
      );
      expectRedirect(
        middleware(
          req('/tenant-onboard/complete?slug=x', { host: TENANT_HOST }),
        ),
        '/accept/invite',
        `https://${TENANT_HOST}/tenant-onboard/complete`,
      );
      expectNext(
        middleware(
          req('/tenant-onboard/organization?slug=x', {
            host: TENANT_HOST,
            cookie: `${TENANT_SESSION}=abc`,
          }),
        ),
        'tenant',
      );
    });

    it('negative: an operator cookie alone does NOT authorize (cross-origin isolation)', () => {
      // The core D8 isolation case: a tenant-origin request carrying
      // only an operator-namespace cookie must not be treated as
      // operator-authorized (or tenant-authorized).
      expectRedirect(
        middleware(
          req('/settings/tenant', {
            host: TENANT_HOST,
            cookie: `${OPERATOR_SESSION}=xyz`,
          }),
        ),
        '/accept/invite',
        `https://${TENANT_HOST}/settings/tenant`,
      );
      expectRedirect(
        middleware(
          req('/provisioning/status', {
            host: TENANT_HOST,
            cookie: `${OPERATOR_SESSION}=xyz`,
          }),
        ),
        '/accept/invite',
        `https://${TENANT_HOST}/provisioning/status`,
      );
    });

    it('passes authenticated requests with the tenant cookie namespace', () => {
      expectNext(
        middleware(
          req('/settings/tenant?slug=x', {
            host: TENANT_HOST,
            cookie: `${TENANT_SESSION}=abc`,
          }),
        ),
        'tenant',
      );
      expectNext(
        middleware(
          req('/provisioning/status', {
            host: TENANT_HOST,
            cookie: `${TENANT_SESSION}=abc`,
          }),
        ),
        'tenant',
      );
    });

    it('uses the tenant session cookie name, never the operator one', () => {
      const res = middleware(
        req('/settings/tenant', {
          host: TENANT_HOST,
          cookie: `${TENANT_SESSION}=abc`,
        }),
      );
      expect(res.headers.get('x-admin-session-cookie')).toBe(TENANT_SESSION);
      expect(res.headers.get('x-admin-session-cookie')).not.toBe(
        OPERATOR_SESSION,
      );
    });

    it('does not session-gate the wizard (bootstrap credential is API-enforced)', () => {
      expectNext(
        middleware(req('/onboarding/billing', { host: TENANT_HOST })),
        'tenant',
      );
      // Even with only an operator cookie, the wizard passes — but
      // under the tenant perimeter, never the operator namespace.
      const res = middleware(
        req('/onboarding/team', {
          host: TENANT_HOST,
          cookie: `${OPERATOR_SESSION}=xyz`,
        }),
      );
      expectNext(res, 'tenant');
      expect(res.headers.get('x-admin-session-cookie')).not.toBe(
        OPERATOR_SESSION,
      );
    });

    it('negative: a spoofed x-admin-origin header is ignored (tenant stays tenant)', () => {
      const gated = middleware(
        req('/settings/tenant', {
          host: TENANT_HOST,
          spoofedOrigin: 'operator',
        }),
      );
      expectRedirect(
        gated,
        '/accept/invite',
        `https://${TENANT_HOST}/settings/tenant`,
      );
      const wizard = middleware(
        req('/onboarding/organization', {
          host: TENANT_HOST,
          spoofedOrigin: 'operator',
        }),
      );
      expectNext(wizard, 'tenant');
    });

    it('tenant path-prefix boundary: non-prefixed siblings are not gated', () => {
      // hasPrefix matches exact + `prefix/` only.
      expectNext(
        middleware(req('/settings-foo', { host: TENANT_HOST })),
        'tenant',
      );
      expectNext(
        middleware(req('/provisioning-status', { host: TENANT_HOST })),
        'tenant',
      );
    });
  });

  describe('unknown origin: fail-closed default', () => {
    const UNKNOWN = 'evil.example.test';

    it('unknown host on gated routes redirects to accept (tenant default)', () => {
      expectRedirect(
        middleware(req('/settings/tenant', { host: UNKNOWN })),
        '/accept/invite',
        `https://${UNKNOWN}/settings/tenant`,
      );
      expectRedirect(
        middleware(req('/provisioning/status', { host: UNKNOWN })),
        '/accept/invite',
        `https://${UNKNOWN}/provisioning/status`,
      );
    });

    it('negative: unknown host never resolves to the operator perimeter', () => {
      const wizard = middleware(req('/onboarding/complete', { host: UNKNOWN }));
      expectNext(wizard, 'tenant');
      expect(wizard.headers.get(ADMIN_ORIGIN_HEADER)).not.toBe('operator');
      expect(wizard.headers.get('x-admin-session-cookie')).not.toBe(
        OPERATOR_SESSION,
      );
      const root = middleware(req('/', { host: UNKNOWN }));
      expectNext(root, 'tenant');
    });

    it('unknown host carrying an operator cookie is still tenant-gated', () => {
      expectRedirect(
        middleware(
          req('/settings/tenant', {
            host: UNKNOWN,
            cookie: `${OPERATOR_SESSION}=xyz`,
          }),
        ),
        '/accept/invite',
        `https://${UNKNOWN}/settings/tenant`,
      );
    });
  });

  describe('accept route on the tenant origin (session-creation transition)', () => {
    it('is reachable without a session (no token, no cookie)', () => {
      expectNext(
        middleware(req('/accept/invite', { host: TENANT_HOST })),
        'tenant',
      );
    });

    it('is reachable with a token query (token consumed downstream, not here)', () => {
      expectNext(
        middleware(req('/accept/invite?token=abc123', { host: TENANT_HOST })),
        'tenant',
      );
    });

    it('negative: a malformed token is still reachable at this layer', () => {
      // The middleware never parses the invite token (it is not an
      // auth gate for this route). Malformed/unknown-token collapse
      // to the single generic denial in the accept client
      // (admin-accept/api.spec.ts) — this asserts the middleware
      // layer of that behavior: no redirect, tenant namespace.
      expectNext(
        middleware(req('/accept/invite?token=%E0%A4%A', { host: TENANT_HOST })),
        'tenant',
      );
      expectNext(
        middleware(
          req('/accept/invite?token=not-a-real-token-000', {
            host: TENANT_HOST,
          }),
        ),
        'tenant',
      );
    });

    it('an operator cookie does not change accept reachability (tenant namespace)', () => {
      const res = middleware(
        req('/accept/invite?token=abc123', {
          host: TENANT_HOST,
          cookie: `${OPERATOR_SESSION}=xyz`,
        }),
      );
      expectNext(res, 'tenant');
      expect(res.headers.get('x-admin-session-cookie')).toBe(TENANT_SESSION);
    });
  });

  describe('host classification input', () => {
    it('prefers x-forwarded-host over Host (trusted edge view)', () => {
      // URL host is tenant, edge-forwarded host is operator:
      // the operator perimeter applies.
      expectRedirect(
        middleware(
          req('/onboarding/organization', {
            host: TENANT_HOST,
            forwardedHost: OPERATOR_HOST,
          }),
        ),
        '/provisioning',
        `https://${TENANT_HOST}/onboarding/organization`,
      );
    });

    it('a forwarded tenant host over an operator URL host applies the tenant perimeter', () => {
      expectRedirect(
        middleware(
          req('/settings/tenant', {
            host: OPERATOR_HOST,
            forwardedHost: TENANT_HOST,
          }),
        ),
        '/accept/invite',
        `https://${OPERATOR_HOST}/settings/tenant`,
      );
    });

    it('the trusted env override (ADMIN_ORIGIN) wins over the Host header', () => {
      process.env['ADMIN_ORIGIN'] = 'operator';
      expectRedirect(
        middleware(req('/onboarding/billing', { host: TENANT_HOST })),
        '/provisioning',
        `https://${TENANT_HOST}/onboarding/billing`,
      );
      process.env['ADMIN_ORIGIN'] = 'tenant';
      expectRedirect(
        middleware(req('/settings/tenant', { host: OPERATOR_HOST })),
        '/accept/invite',
        `https://${OPERATOR_HOST}/settings/tenant`,
      );
    });

    it('negative: an unrecognized ADMIN_ORIGIN value is ignored', () => {
      process.env['ADMIN_ORIGIN'] = 'banana';
      expectNext(
        middleware(req('/onboarding/organization', { host: TENANT_HOST })),
        'tenant',
      );
    });
  });
});
