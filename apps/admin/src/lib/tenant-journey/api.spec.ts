/**
 * TKT-277e — tenant-journey ops client request shapes (TKT-049 frozen
 * contract, ADR-027 D4: admin edge serves frozen `/v1/*` paths WITHOUT the
 * gateway `api` prefix, via NEXT_PUBLIC_OPS_URL).
 *
 * Behaviour assertions with a stubbed fetch: no network, no wall clock.
 * opsBase() defaults to same-origin (''), so asserted URLs are `/v1/...`.
 */
import {
  attachCsrfToken,
  CSRF_COOKIE_NAME,
  JourneyApiError,
  opsBase,
  readCsrfToken,
  tenantJourneyApi,
} from './api';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

describe('tenantJourneyApi (ops origin, /v1/*)', () => {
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

  it('opsBase is same-origin by default', () => {
    expect(opsBase()).toBe('');
  });

  it('builds frozen /v1 paths and parses success bodies', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        slug: 'acme',
        available: true,
        reservation_ttl: '24h',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const out = await tenantJourneyApi.slugAvailable('acme');
    expect(out.available).toBe(true);
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/slugs/acme/available');
    expect(init.method).toBe('GET');
  });

  it('encodes path parameters (tenant-scope isolation: slug stays one segment)', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        id: 'x',
        slug: 'acme',
        status: 'active',
        steps: [],
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.getStatus('acme/../other-tenant');
    const [url] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants/acme%2F..%2Fother-tenant/status');
    expect(url).not.toContain('/other-tenant/status');
  });

  it('attaches the bootstrap bearer verbatim and an Idempotency-Key on POSTs', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(201, {
        id: 'x',
        slug: 'acme',
        name: 'Acme',
        status: 'wizard_in_progress',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.createTenant(
      { name: 'Acme', slug: 'acme', admin_email: 'a@b.co' },
      { bearer: 'bootstrap-token', idempotencyKey: 'key-1' },
    );
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants');
    expect(init.method).toBe('POST');
    const headers = init.headers as Record<string, string>;
    expect(headers['Authorization']).toBe('Bearer bootstrap-token');
    expect(headers['Idempotency-Key']).toBe('key-1');
    expect(headers['Content-Type']).toBe('application/json');
  });

  it('never fabricates success: ops 503 surfaces as upstream_unavailable', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(503, {
        code: 'upstream_unavailable',
        message: 'Ops backend unreachable',
      }),
    ) as unknown as typeof fetch;

    const err = await tenantJourneyApi
      .getStatus('acme')
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('upstream_unavailable');
    expect((err as JourneyApiError).isBackendAbsent).toBe(true);
  });

  it('maps connection refusal to gateway_unreachable (honest, retryable)', async () => {
    global.fetch = jest.fn(async () => {
      throw new TypeError('fetch failed');
    }) as unknown as typeof fetch;

    const err = await tenantJourneyApi
      .slugAvailable('acme')
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('gateway_unreachable');
    expect((err as JourneyApiError).isBackendAbsent).toBe(true);
  });

  it('carries frozen error codes (e.g. slug_taken) to the UI', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(409, { code: 'slug_taken', message: 'taken' }),
    ) as unknown as typeof fetch;

    const err = await tenantJourneyApi
      .createTenant({ name: 'Acme', slug: 'acme', admin_email: 'a@b.co' })
      .catch((e: unknown) => e);
    expect((err as JourneyApiError).code).toBe('slug_taken');
    expect((err as JourneyApiError).isBackendAbsent).toBe(false);
  });

  it('echoes the CSRF cookie as X-CSRF-Token on POSTs (double-submit)', async () => {
    setCsrfCookie('csrf-token-abc');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(201, {
        id: 'x',
        slug: 'acme',
        name: 'Acme',
        status: 'wizard_in_progress',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.createTenant(
      { name: 'Acme', slug: 'acme', admin_email: 'a@b.co' },
      { bearer: 'bootstrap-token' },
    );
    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    const headers = init.headers as Record<string, string>;
    expect(headers['X-CSRF-Token']).toBe('csrf-token-abc');
    expect(headers['Authorization']).toBe('Bearer bootstrap-token');
    expect(init.credentials).toBe('same-origin');
  });

  it('echoes the CSRF cookie on PATCH (state-changing)', async () => {
    setCsrfCookie('csrf-token-patch');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        id: 'x',
        slug: 'acme',
        name: 'Acme',
        status: 'active',
        plan: 'pro',
        schema_name: 's',
        created_at: 'now',
        updated_at: 'now',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.patchTenant('acme', { name: 'Acme 2' });
    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(init.method).toBe('PATCH');
    expect((init.headers as Record<string, string>)['X-CSRF-Token']).toBe(
      'csrf-token-patch',
    );
  });

  it('never sends X-CSRF-Token on GET (safe method that issues the cookie)', async () => {
    setCsrfCookie('csrf-token-get');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        slug: 'acme',
        available: true,
        reservation_ttl: '24h',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.slugAvailable('acme');
    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(
      (init.headers as Record<string, string>)['X-CSRF-Token'],
    ).toBeUndefined();
    expect(init.credentials).toBe('same-origin');
  });

  it('omits the CSRF header when no cookie is present (server rejects fail-closed)', async () => {
    expect(readCsrfToken()).toBeNull();
    const fetchSpy = jest.fn(async () =>
      jsonResponse(400, { error: 'csrf-validation-failed' }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const err = await tenantJourneyApi
      .createTenant({ name: 'Acme', slug: 'acme', admin_email: 'a@b.co' })
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(
      (init.headers as Record<string, string>)['X-CSRF-Token'],
    ).toBeUndefined();
  });

  it('attachCsrfToken only attaches for state-changing methods', () => {
    setCsrfCookie('csrf-token-unit');
    for (const method of ['POST', 'PUT', 'PATCH', 'DELETE']) {
      const headers: Record<string, string> = {};
      expect(attachCsrfToken(headers, method)).toBe('csrf-token-unit');
      expect(headers['X-CSRF-Token']).toBe('csrf-token-unit');
    }
    const getHeaders: Record<string, string> = {};
    expect(attachCsrfToken(getHeaders, 'GET')).toBeNull();
    expect(getHeaders['X-CSRF-Token']).toBeUndefined();
  });
});
