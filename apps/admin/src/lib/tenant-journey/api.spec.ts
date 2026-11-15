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
  resolveIdempotencyKey,
  tenantJourneyApi,
} from './api';
import { tenantJourneyApi as bootstrapTenantJourneyApi } from '../bootstrap-tenant-journey/api';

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

  it('sends POSTs with an Idempotency-Key and never sends Authorization', async () => {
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
      { idempotencyKey: 'key-1' },
    );
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants');
    expect(init.method).toBe('POST');
    const headers = init.headers as Record<string, string>;
    expect(headers['Authorization']).toBeUndefined();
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

    await tenantJourneyApi.createTenant({
      name: 'Acme',
      slug: 'acme',
      admin_email: 'a@b.co',
    });
    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    const headers = init.headers as Record<string, string>;
    expect(headers['X-CSRF-Token']).toBe('csrf-token-abc');
    expect(headers['Authorization']).toBeUndefined();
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

  it('PatchAutoMintsIdempotencyKey', async () => {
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
    const headers = init.headers as Record<string, string>;
    expect(typeof headers['Idempotency-Key']).toBe('string');
    expect(headers['Idempotency-Key'].length).toBeGreaterThan(0);
  });

  it('IdempotencyKeyPutPatchDeleteMintAtHelperSeam', () => {
    // No public PUT/DELETE verb exists at HEAD; the mint rule is shared
    // code and is exercised at the helper seam.
    for (const method of ['PUT', 'PATCH', 'DELETE']) {
      const minted = resolveIdempotencyKey(method);
      expect(typeof minted).toBe('string');
      expect((minted as string).length).toBeGreaterThan(0);
    }
    // Caller-supplied keys win, and GET without a key stays keyless.
    expect(resolveIdempotencyKey('PUT', 'key-put')).toBe('key-put');
    expect(resolveIdempotencyKey('DELETE', 'key-del')).toBe('key-del');
    expect(resolveIdempotencyKey('GET')).toBeUndefined();
    expect(resolveIdempotencyKey('GET', 'key-get')).toBe('key-get');
  });

  it('XRequestIdOnGet', async () => {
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
    const headers = init.headers as Record<string, string>;
    expect(typeof headers['x-request-id']).toBe('string');
    expect(headers['x-request-id'].length).toBeGreaterThan(0);
  });

  it('XRequestIdOnPatch', async () => {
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
    const headers = init.headers as Record<string, string>;
    expect(typeof headers['x-request-id']).toBe('string');
    expect(headers['x-request-id'].length).toBeGreaterThan(0);
  });

  it('XRequestIdOnPost', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(201, {
        id: 'x',
        slug: 'acme',
        name: 'Acme',
        status: 'wizard_in_progress',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.createTenant({
      name: 'Acme',
      slug: 'acme',
      admin_email: 'a@b.co',
    });
    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    const headers = init.headers as Record<string, string>;
    expect(typeof headers['x-request-id']).toBe('string');
    expect(headers['x-request-id'].length).toBeGreaterThan(0);
  });

  it('XRequestIdCallerWins', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        slug: 'acme',
        available: true,
        reservation_ttl: '24h',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.getTenant('acme', { requestId: 'req-caller-1' });
    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect((init.headers as Record<string, string>)['x-request-id']).toBe(
      'req-caller-1',
    );
  });

  it('tenant-admin-retries-reuse-idempotency-key', async () => {
    // One user intent, two invocations (retry): the stable key threads
    // through and both calls carry it verbatim.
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

    const stableKey = 'intent-acme-plan-change-1';
    await tenantJourneyApi.patchTenant(
      'acme',
      { plan: 'pro' },
      { idempotencyKey: stableKey },
    );
    await tenantJourneyApi.patchTenant(
      'acme',
      { plan: 'pro' },
      { idempotencyKey: stableKey },
    );
    expect(fetchSpy).toHaveBeenCalledTimes(2);
    for (const call of fetchSpy.mock.calls) {
      const [, init] = call as [string, RequestInit];
      expect((init.headers as Record<string, string>)['Idempotency-Key']).toBe(
        stableKey,
      );
    }
  });
});

describe('tenant-admin-calls-never-send-authorization (TKT-352c)', () => {
  const realFetch = global.fetch;

  function installFetch() {
    const fetchMock = jest.fn(async () => jsonResponse(200, {}));
    global.fetch = fetchMock as unknown as typeof fetch;
    return fetchMock;
  }

  beforeEach(() => {
    window.sessionStorage.clear();
    window.sessionStorage.setItem(
      'csprng.bootstrap_credential',
      'bootstrap-token-test',
    );
  });

  afterEach(() => {
    global.fetch = realFetch;
    jest.restoreAllMocks();
    window.sessionStorage.clear();
  });

  // Literal snapshot of the exported verb set — drift fails loud.
  // TKT-316g adds createPaymentSetupIntent + savePaymentMethod
  // additively; this list moves only with a contract-visible change.
  it('pins the literal exported verb set of the tenantJourneyApi object', () => {
    expect(Object.keys(tenantJourneyApi).sort()).toEqual(
      [
        'completeTenant',
        'createInvitation',
        'createPaymentSetupIntent',
        'createTenant',
        'getStatus',
        'getTenant',
        'listInvitations',
        'patchTenant',
        'retryTenant',
        'savePaymentMethod',
        'slugAvailable',
      ].sort(),
    );
  });

  it('TenantJourneyApi_NeverSendsAuthorization keeps its ban over the payment verbs', async () => {
    const paymentLeg: Array<[string, () => Promise<unknown>]> = [
      [
        'createPaymentSetupIntent',
        () => tenantJourneyApi.createPaymentSetupIntent('acme'),
      ],
      [
        'savePaymentMethod',
        () => tenantJourneyApi.savePaymentMethod('acme', 'pm_synthetic_123'),
      ],
    ];

    for (const [, run] of paymentLeg) {
      const fetchMock = installFetch();
      await run();
      expect(fetchMock).toHaveBeenCalledTimes(1);
      const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
      const headers = init.headers as Record<string, string>;
      expect(headers['Authorization']).toBeUndefined();
      for (const [key, value] of Object.entries(headers)) {
        expect(key).not.toBe('Authorization');
        expect(value).not.toContain('Bearer');
      }
    }
  });

  it('TenantJourneyApi_NeverSendsAuthorization', async () => {
    const tenantAdminLeg: Array<[string, () => Promise<unknown>]> = [
      ['getTenant', () => tenantJourneyApi.getTenant('acme')],
      [
        'patchTenant',
        () => tenantJourneyApi.patchTenant('acme', { name: 'Acme 2' }),
      ],
      ['getStatus', () => tenantJourneyApi.getStatus('acme')],
      ['listInvitations', () => tenantJourneyApi.listInvitations('acme')],
      [
        'createInvitation',
        () =>
          tenantJourneyApi.createInvitation('acme', {
            email: 'a@b.co',
            role: 'b2.org_member',
          }),
      ],
    ];

    for (const [, run] of tenantAdminLeg) {
      const fetchMock = installFetch();
      await run();
      expect(fetchMock).toHaveBeenCalledTimes(1);
      const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
      const headers = init.headers as Record<string, string>;
      expect(headers['Authorization']).toBeUndefined();
      for (const [key, value] of Object.entries(headers)) {
        expect(key).not.toBe('Authorization');
        expect(value).not.toContain('Bearer');
        expect(value).not.toContain('bootstrap-token-test');
      }
    }

    // The bootstrap-leg module DOES carry the bearer — all nine verbs.
    const bootstrapLeg: Array<[string, () => Promise<unknown>]> = [
      ['slugAvailable', () => bootstrapTenantJourneyApi.slugAvailable('acme')],
      [
        'createTenant',
        () =>
          bootstrapTenantJourneyApi.createTenant({
            name: 'Acme',
            slug: 'acme',
            admin_email: 'a@b.co',
          }),
      ],
      ['getTenant', () => bootstrapTenantJourneyApi.getTenant('acme')],
      [
        'patchTenant',
        () => bootstrapTenantJourneyApi.patchTenant('acme', { name: 'A2' }),
      ],
      ['getStatus', () => bootstrapTenantJourneyApi.getStatus('acme')],
      [
        'completeTenant',
        () => bootstrapTenantJourneyApi.completeTenant('acme'),
      ],
      ['retryTenant', () => bootstrapTenantJourneyApi.retryTenant('acme')],
      [
        'createInvitation',
        () =>
          bootstrapTenantJourneyApi.createInvitation('acme', {
            email: 'a@b.co',
            role: 'b2.org_member',
          }),
      ],
      [
        'listInvitations',
        () => bootstrapTenantJourneyApi.listInvitations('acme'),
      ],
    ];

    for (const [, run] of bootstrapLeg) {
      const fetchMock = installFetch();
      await run();
      expect(fetchMock).toHaveBeenCalledTimes(1);
      const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
      const headers = init.headers as Record<string, string>;
      expect(headers['Authorization']).toBe('Bearer bootstrap-token-test');
    }
  });
});

describe('payment save-intent transport (TKT-316g)', () => {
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

  it('createPaymentSetupIntent posts to the scoped setup-intent path carrying the caller key verbatim', async () => {
    setCsrfCookie('csrf-token-setup');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, { client_secret: 'seti_test_secret_synthetic' }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const out = await tenantJourneyApi.createPaymentSetupIntent('acme', {
      idempotencyKey: 'stable-key-1',
    });
    expect(out.client_secret).toBe('seti_test_secret_synthetic');
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants/acme/payment/setup-intent');
    expect(init.method).toBe('POST');
    const headers = init.headers as Record<string, string>;
    expect(headers['Idempotency-Key']).toBe('stable-key-1');
    expect(headers['X-CSRF-Token']).toBe('csrf-token-setup');
    expect(headers['Authorization']).toBeUndefined();
    expect(init.credentials).toBe('same-origin');
    expect(JSON.parse(init.body as string)).toEqual({});
    // No pm reference rides the setup-intent call.
    expect(init.body as string).not.toContain('payment_method_id');
  });

  it('savePaymentMethod posts the pm reference inbound only, key rides the same stable key', async () => {
    setCsrfCookie('csrf-token-save');
    const fetchSpy = jest.fn(async () => jsonResponse(200, { saved: true }));
    global.fetch = fetchSpy as unknown as typeof fetch;

    const out = await tenantJourneyApi.savePaymentMethod(
      'acme',
      'pm_synthetic_123',
      { idempotencyKey: 'stable-key-1' },
    );
    expect(out.saved).toBe(true);
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants/acme/payment/save-method');
    expect(init.method).toBe('POST');
    const headers = init.headers as Record<string, string>;
    expect(headers['Idempotency-Key']).toBe('stable-key-1');
    expect(headers['X-CSRF-Token']).toBe('csrf-token-save');
    expect(headers['Authorization']).toBeUndefined();
    expect(JSON.parse(init.body as string)).toEqual({
      payment_method_id: 'pm_synthetic_123',
    });
  });

  it('setup-intent and save-method share one stable key across a retry of the same attempt', async () => {
    const fetchSpy = jest.fn(async (url: string) => {
      if (url.endsWith('/setup-intent')) {
        return jsonResponse(200, {
          client_secret: 'seti_test_secret_synthetic',
        });
      }
      return jsonResponse(200, { saved: true });
    });
    global.fetch = fetchSpy as unknown as typeof fetch;

    const stableKey = 'attempt-key-9';
    await tenantJourneyApi.createPaymentSetupIntent('acme', {
      idempotencyKey: stableKey,
    });
    await tenantJourneyApi.savePaymentMethod('acme', 'pm_synthetic_123', {
      idempotencyKey: stableKey,
    });
    for (const call of fetchSpy.mock.calls) {
      const [, init] = call as [string, RequestInit];
      expect((init.headers as Record<string, string>)['Idempotency-Key']).toBe(
        stableKey,
      );
    }
  });

  it('encodes the slug on both payment paths (tenant-scope isolation)', async () => {
    const fetchSpy = jest.fn(async (url: string) =>
      url.endsWith('/setup-intent')
        ? jsonResponse(200, { client_secret: 'seti_test_secret_synthetic' })
        : jsonResponse(200, { saved: true }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.createPaymentSetupIntent('acme/../other', {
      idempotencyKey: 'k',
    });
    await tenantJourneyApi.savePaymentMethod('acme/../other', 'pm_synth', {
      idempotencyKey: 'k',
    });
    const [setupUrl] = fetchSpy.mock.calls[0] as [string];
    const [saveUrl] = fetchSpy.mock.calls[1] as [string];
    expect(setupUrl).toBe('/v1/tenants/acme%2F..%2Fother/payment/setup-intent');
    expect(saveUrl).toBe('/v1/tenants/acme%2F..%2Fother/payment/save-method');
  });

  it('surfaces the generic out-of-window denial (e.g. 404) as a JourneyApiError, never a fabricated ack', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(404, { code: 'not_found', message: 'Not found' }),
    ) as unknown as typeof fetch;

    const err = await tenantJourneyApi
      .savePaymentMethod('acme', 'pm_synthetic_123', {
        idempotencyKey: 'stable-key-1',
      })
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).status).toBe(404);
    expect((err as JourneyApiError).isBackendAbsent).toBe(false);
  });

  it('getTenant projects payment_method_present as a boolean and never a payment_method_id', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(200, {
        id: 'x',
        slug: 'acme',
        name: 'Acme',
        status: 'wizard_in_progress',
        plan: 'pro',
        schema_name: 's',
        created_at: 'now',
        updated_at: 'now',
        subscription_present: false,
        payment_method_present: true,
      }),
    ) as unknown as typeof fetch;

    const detail = await tenantJourneyApi.getTenant('acme');
    expect(detail.payment_method_present).toBe(true);
    expect('payment_method_id' in detail).toBe(false);
  });
});
