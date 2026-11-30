/**
 * TKT-277e — admin-accept client request shapes (ADR-027 D2/D5/D6(e)).
 *
 * Behaviour assertions with a stubbed fetch: no network, no wall clock.
 * Covers the frozen invitation paths, same-origin credentials, the
 * Idempotency-Key on accept, and the single generic denial for every
 * failure (unknown / expired / consumed indistinguishable).
 */
jest.mock('@serenity-kit/opaque', () => ({
  ready: Promise.resolve(),
  client: {
    startRegistration: ({ password }: { password: string }) => ({
      clientRegistrationState: `state-for-${password.length}`,
      registrationRequest: 'registration-request-bytes',
    }),
    finishRegistration: () => ({
      registrationRecord: 'opaque-record-envelope',
      exportKey: 'export-key',
      serverStaticPublicKey: 'server-key',
    }),
  },
}));

import {
  acceptAdminInvite,
  enrollChallenge,
  GENERIC_ACCEPT_DENIAL,
  getAdminInviteContext,
  produceRegistrationRecord,
} from './api';
import {
  CSRF_COOKIE_NAME,
  JourneyApiError,
  readCsrfToken,
} from '../tenant-journey/api';
import { getBootstrapCredential } from '../tenant-journey/bootstrap-credential';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

describe('admin-accept client', () => {
  const realFetch = global.fetch;

  function setCsrfCookie(token: string): void {
    document.cookie = `${CSRF_COOKIE_NAME}=${token}; Path=/`;
  }

  function clearCsrfCookie(): void {
    document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0; Path=/`;
  }

  afterEach(() => {
    global.fetch = realFetch;
    jest.restoreAllMocks();
    clearCsrfCookie();
  });

  it('loads the token-free context from GET /v1/invitations/{token}', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        role: 'b2.org_admin',
        status: 'pending',
        expires_at: '2026-12-01T00:00:00.000Z',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const ctx = await getAdminInviteContext('tok-123');
    expect(ctx.role).toBe('b2.org_admin');
    expect(ctx.status).toBe('pending');
    expect(ctx.expires_at).toBe('2026-12-01T00:00:00.000Z');
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/invitations/tok-123');
    expect(init.credentials).toBe('same-origin');
  });

  it('rejects a missing/unknown role claim with the generic denial (fail closed)', async () => {
    for (const body of [
      { status: 'pending', expires_at: '2026-12-01T00:00:00.000Z' },
      {
        role: 'b1_first_admin',
        status: 'pending',
        expires_at: '2026-12-01T00:00:00.000Z',
      },
      {
        role: 'b1.platform_admin',
        status: 'pending',
        expires_at: '2026-12-01T00:00:00.000Z',
      },
      { role: 42, status: 'pending', expires_at: '2026-12-01T00:00:00.000Z' },
    ]) {
      global.fetch = jest.fn(async () =>
        jsonResponse(200, body),
      ) as unknown as typeof fetch;
      const err = await getAdminInviteContext('tok-123').catch(
        (e: unknown) => e,
      );
      expect(err).toBeInstanceOf(JourneyApiError);
      expect((err as JourneyApiError).message).toBe(GENERIC_ACCEPT_DENIAL);
      expect((err as JourneyApiError).code).toBe('invalid_or_expired');
      expect((err as JourneyApiError).status).toBe(200);
    }
  });

  it('accepts via POST /v1/invitations/{token}/accept with an Idempotency-Key', async () => {
    setCsrfCookie('csrf-token-accept');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, { tenant_slug: 'acme' }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const out = await acceptAdminInvite(
      'tok-123',
      ' Dev@Acme.Example ',
      'opaque-record-envelope',
    );
    expect(out.tenant_slug).toBe('acme');
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/invitations/tok-123/accept');
    expect(init.method).toBe('POST');
    expect(init.credentials).toBe('same-origin');
    expect(init.body).toBe(
      JSON.stringify({
        email: 'dev@acme.example',
        record: 'opaque-record-envelope',
      }),
    );
    const headers = init.headers as Record<string, string>;
    expect(typeof headers['Idempotency-Key']).toBe('string');
    expect(headers['Idempotency-Key'].length).toBeGreaterThan(0);
    expect(headers['X-CSRF-Token']).toBe('csrf-token-accept');
    // The client never sends a session identifier (fixation-safe).
    expect(headers['Authorization']).toBeUndefined();
  });

  it('fails with the generic denial and never sends POST when the CSRF cookie is missing', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, { tenant_slug: 'acme' }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const err = await acceptAdminInvite(
      'tok-123',
      'dev@acme.example',
      'rec',
    ).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).message).toBe(GENERIC_ACCEPT_DENIAL);
    expect((err as JourneyApiError).code).toBe('invalid_or_expired');
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('does not send X-CSRF-Token on the GET context load (issues the cookie)', async () => {
    setCsrfCookie('csrf-token-get');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        role: 'b2.org_admin',
        status: 'pending',
        expires_at: '2026-12-01T00:00:00.000Z',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await getAdminInviteContext('tok-123');
    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(init.headers).toBeUndefined();
    expect(init.credentials).toBe('same-origin');
  });

  it('collapses every failure to the single generic denial (no enumeration)', async () => {
    for (const status of [401, 403, 404, 410, 500]) {
      global.fetch = jest.fn(async () =>
        jsonResponse(status, { code: 'whatever', message: 'leak?' }),
      ) as unknown as typeof fetch;
      const err = await getAdminInviteContext('bad-token').catch(
        (e: unknown) => e,
      );
      expect(err).toBeInstanceOf(JourneyApiError);
      expect((err as JourneyApiError).message).toBe(GENERIC_ACCEPT_DENIAL);
      expect((err as JourneyApiError).code).toBe('invalid_or_expired');
      expect((err as JourneyApiError).status).toBe(status);
    }
  });

  it('rejects a malformed/unknown accept token with the generic denial (negative path)', async () => {
    setCsrfCookie('csrf-token-malformed');
    global.fetch = jest.fn(async () =>
      jsonResponse(404, { code: 'not_found', message: 'missing' }),
    ) as unknown as typeof fetch;

    const err = await acceptAdminInvite('', 'dev@acme.example', 'rec').catch(
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).message).toBe(GENERIC_ACCEPT_DENIAL);
  });

  it('surfaces network failure as gateway_unreachable, never as success', async () => {
    setCsrfCookie('csrf-token-network');
    global.fetch = jest.fn(async () => {
      throw new TypeError('fetch failed');
    }) as unknown as typeof fetch;

    const err = await acceptAdminInvite(
      'tok-123',
      'dev@acme.example',
      'rec',
    ).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('gateway_unreachable');
    expect((err as JourneyApiError).isBackendAbsent).toBe(true);
  });

  it('encodes the token so it cannot break out of the path segment', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        role: 'b2.org_admin',
        status: 'pending',
        expires_at: '2026-12-01T00:00:00.000Z',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await getAdminInviteContext('a/b?c=d');
    const [url] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/invitations/a%2Fb%3Fc%3Dd');
  });

  it('produces a non-empty Record from email and password', async () => {
    setCsrfCookie('csrf-token-record-prod');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, { registration_response: 'registration-response' }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const record = await produceRegistrationRecord(
      'Dev@Acme.Example',
      'correct-horse-9',
      'tok-123',
    );
    expect(typeof record).toBe('string');
    expect(record.length).toBeGreaterThan(0);
    // The enroll challenge carries the normalized sub + registration
    // request, in that order — never the password — to the ops relay.
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/invitations/tok-123/enroll/start');
    const body = JSON.parse(init.body as string) as Record<string, string>;
    expect(body.sub).toBe('dev@acme.example');
    expect(body.registration_request).toBe('registration-request-bytes');
    expect(body.password).toBeUndefined();
  });

  it('EnrollChallenge_RoutesToOpsRelay', async () => {
    setCsrfCookie('csrf-token-enroll');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, { registration_response: 'registration-response' }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const out = await enrollChallenge(
      'dev@acme.example',
      'registration-request-bytes',
      'tok-123',
    );
    expect(out.registration_response).toBe('registration-response');
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    // (a) URL byte-equals the ops relay path — not a prefix match.
    expect(url).toBe('/v1/invitations/tok-123/enroll/start');
    expect(init.method).toBe('POST');
    expect(init.credentials).toBe('same-origin');
    // (b) Body deep-equals { sub, registration_request } — nothing else.
    expect(JSON.parse(init.body as string)).toEqual({
      sub: 'dev@acme.example',
      registration_request: 'registration-request-bytes',
    });
    // The invite token is URL-encoded into the path segment.
    await enrollChallenge(
      'dev@acme.example',
      'registration-request-bytes',
      'tok/with space',
    );
    const [url2] = fetchSpy.mock.calls[1] as [string, RequestInit];
    expect(url2).toBe('/v1/invitations/tok%2Fwith%20space/enroll/start');
    // (c) Headers: X-CSRF-Token echo + x-request-id; never
    // Authorization / Idempotency-Key.
    const headers = init.headers as Record<string, string>;
    expect(headers['X-CSRF-Token']).toBe('csrf-token-enroll');
    expect(typeof headers['x-request-id']).toBe('string');
    expect(headers['x-request-id'].length).toBeGreaterThan(0);
    expect(headers['Authorization']).toBeUndefined();
    expect(headers['Idempotency-Key']).toBeUndefined();
  });

  it('EnrollChallenge_ErrorPathDenies', async () => {
    setCsrfCookie('csrf-token-enroll-err');
    for (const status of [401, 403, 404, 410, 500, 503]) {
      global.fetch = jest.fn(async () =>
        jsonResponse(status, { code: 'whatever', message: 'leak?' }),
      ) as unknown as typeof fetch;
      const err = await enrollChallenge(
        'dev@acme.example',
        'registration-request-bytes',
        'tok-123',
      ).catch((e: unknown) => e);
      expect(err).toBeInstanceOf(JourneyApiError);
      expect((err as JourneyApiError).message).toBe(GENERIC_ACCEPT_DENIAL);
      expect((err as JourneyApiError).code).toBe('invalid_or_expired');
      expect((err as JourneyApiError).status).toBe(status);
    }
  });

  it('EnrollChallenge_NoCsrfCookieFailsClosed', async () => {
    expect(readCsrfToken()).toBeNull();
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, { registration_response: 'registration-response' }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const err = await enrollChallenge(
      'dev@acme.example',
      'registration-request-bytes',
      'tok-123',
    ).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).message).toBe(GENERIC_ACCEPT_DENIAL);
    expect((err as JourneyApiError).code).toBe('invalid_or_expired');
    // Fail closed: nothing left the page.
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('sends Record and email in the accept POST body', async () => {
    setCsrfCookie('csrf-token-record');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, { tenant_slug: 'acme' }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await acceptAdminInvite(
      'tok-123',
      'dev@acme.example',
      'opaque-record-envelope',
    );
    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    const body = JSON.parse(init.body as string) as Record<string, string>;
    expect(body.email).toBe('dev@acme.example');
    expect(body.record).toBe('opaque-record-envelope');
  });

  it('never sends the plaintext password', async () => {
    setCsrfCookie('csrf-token-nopw');
    const bodies: string[] = [];
    global.fetch = jest.fn(async (_url: string, init?: RequestInit) => {
      bodies.push(String(init?.body ?? ''));
      return jsonResponse(200, { tenant_slug: 'acme' });
    }) as unknown as typeof fetch;

    await acceptAdminInvite(
      'tok-123',
      'dev@acme.example',
      'opaque-record-envelope',
    );
    const [body] = bodies;
    expect(body).not.toContain('correct-horse-9');
    expect(JSON.parse(body)).not.toHaveProperty('password');
  });

  it('collapses a 400 envelope rejection to the generic denial', async () => {
    setCsrfCookie('csrf-token-400');
    global.fetch = jest.fn(async () =>
      jsonResponse(400, { code: 'envelope_rejected', message: 'bad record' }),
    ) as unknown as typeof fetch;

    const err = await acceptAdminInvite(
      'tok-123',
      'dev@acme.example',
      'bad-record',
    ).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).message).toBe(GENERIC_ACCEPT_DENIAL);
    expect((err as JourneyApiError).code).toBe('invalid_or_expired');
    expect((err as JourneyApiError).message).not.toContain('envelope');
  });

  it('stores the accept-response bootstrap credential in sessionStorage (TKT-320 Item 2)', async () => {
    setCsrfCookie('csrf-token-bootstrap');
    window.sessionStorage.clear();
    global.fetch = jest.fn(async () =>
      jsonResponse(200, {
        tenant_slug: 'acme',
        bootstrap_credential: 'bootstrap-cred-abc123',
      }),
    ) as unknown as typeof fetch;

    const out = await acceptAdminInvite(
      'tok-123',
      'dev@acme.example',
      'opaque-record-envelope',
    );
    expect(out.bootstrap_credential).toBe('bootstrap-cred-abc123');
    // Positive equality: the exact credential value is readable via the
    // same helper the onboarding wizard reads through.
    expect(window.sessionStorage.getItem('csprng.bootstrap_credential')).toBe(
      'bootstrap-cred-abc123',
    );
    expect(getBootstrapCredential()).toBe('bootstrap-cred-abc123');
    window.sessionStorage.clear();
  });
});
