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
  requestRaw,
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
  // additively; TKT-316q adds saveMarketCatalog; TKT-316r adds
  // storeMarketWrap additively (option-a fold 2026-11-18); this list
  // moves only with a contract-visible change.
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
        'saveMarketCatalog',
        'savePaymentMethod',
        'slugAvailable',
        'storeMarketWrap',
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

describe('market-catalog Save wire (TKT-316q)', () => {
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

  const batch = {
    snapshot_id: '0b1d7c4e-2f5a-4c7b-9d3e-1a2b3c4d5e6f',
    items: [
      {
        rung_key: 'consumer-basic',
        interval: 'month' as const,
        unit_amount_minor: 500,
        currency: 'USD' as const,
      },
    ],
  };

  it('posts exactly once to the pinned path with the pinned byte shape and no Authorization header', async () => {
    setCsrfCookie('csrf-token-mc-save');
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        accepted: true,
        snapshot_id: batch.snapshot_id,
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.saveMarketCatalog('acme', batch, 'intent-key-1');

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants/acme/market-catalog/save');
    expect(url).not.toContain('?');
    expect(init.method).toBe('POST');
    const headers = init.headers as Record<string, string>;
    expect(headers['Content-Type']).toBe('application/json');
    expect(headers['Authorization']).toBeUndefined();
    expect(headers['Idempotency-Key']).toBe('intent-key-1');
    expect(headers['X-CSRF-Token']).toBe('csrf-token-mc-save');
    const body = JSON.parse(init.body as string) as Record<string, unknown>;
    expect(Object.keys(body).sort()).toEqual(['items', 'snapshot_id']);
    const items = body.items as Array<Record<string, unknown>>;
    expect(items).toHaveLength(1);
    expect(Object.keys(items[0]).sort()).toEqual([
      'currency',
      'interval',
      'rung_key',
      'unit_amount_minor',
    ]);
    expect(items[0]).toEqual({
      rung_key: 'consumer-basic',
      interval: 'month',
      unit_amount_minor: 500,
      currency: 'USD',
    });
  });

  it('extra fields on the caller batch are not forwarded (body is pinned byte-shape)', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        accepted: true,
        snapshot_id: batch.snapshot_id,
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const dirty = {
      snapshot_id: batch.snapshot_id,
      items: [{ ...batch.items[0], debug_note: 'no', floor_hint: 1 }],
      tenant_id: 'should-not-leak',
    } as unknown as Parameters<typeof tenantJourneyApi.saveMarketCatalog>[1];
    await tenantJourneyApi.saveMarketCatalog('acme', dirty, 'intent-key-1');

    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    const body = JSON.parse(init.body as string) as Record<string, unknown>;
    expect(Object.keys(body).sort()).toEqual(['items', 'snapshot_id']);
    const items = body.items as Array<Record<string, unknown>>;
    expect(Object.keys(items[0]).sort()).toEqual([
      'currency',
      'interval',
      'rung_key',
      'unit_amount_minor',
    ]);
  });

  it('200 accepted=true resolves with the verbatim snapshot_id echo and null refusal_class', async () => {
    const echo = 'echo-snapshot-verbatim-not-a-uuid';
    global.fetch = jest.fn(async () =>
      jsonResponse(200, { accepted: true, snapshot_id: echo }),
    ) as unknown as typeof fetch;

    const out = await tenantJourneyApi.saveMarketCatalog(
      'acme',
      batch,
      'intent-key-2',
    );
    expect(out.accepted).toBe(true);
    expect(out.snapshot_id).toBe(echo);
    expect(out.refusal_class).toBeNull();
    expect(out.failed_rung).toBeUndefined();
    expect('failed_rung' in out).toBe(false);
  });

  it('200 accepted=false carries refusal_class floor_escalation and failed_rung verbatim', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(200, {
        accepted: false,
        snapshot_id: batch.snapshot_id,
        refusal_class: 'floor_escalation',
        failed_rung: 'consumer-basic',
      }),
    ) as unknown as typeof fetch;

    const out = await tenantJourneyApi.saveMarketCatalog(
      'acme',
      batch,
      'intent-key-3',
    );
    expect(out.accepted).toBe(false);
    expect(out.snapshot_id).toBe(batch.snapshot_id);
    expect(out.refusal_class).toBe('floor_escalation');
    expect(out.failed_rung).toBe('consumer-basic');
  });

  it('200 accepted=false without failed_rung omits the key entirely', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(200, {
        accepted: false,
        snapshot_id: batch.snapshot_id,
        refusal_class: 'shape_check',
      }),
    ) as unknown as typeof fetch;

    const out = await tenantJourneyApi.saveMarketCatalog(
      'acme',
      batch,
      'intent-key-4',
    );
    expect(out.accepted).toBe(false);
    expect(out.refusal_class).toBe('shape_check');
    expect('failed_rung' in out).toBe(false);
  });

  it('400 validation_failed maps to a JourneyApiError consuming code only — never the envelope message', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(400, {
        code: 'validation_failed',
        message: 'validation failed',
        request_id: 'req-validation-1',
      }),
    ) as unknown as typeof fetch;

    const err = await tenantJourneyApi
      .saveMarketCatalog('acme', batch, 'intent-key-5')
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('validation_failed');
    expect((err as JourneyApiError).status).toBe(400);
    expect((err as JourneyApiError).requestId).toBe('req-validation-1');
    // AC1b: the boundary envelope's message is never consumed.
    expect((err as JourneyApiError).message).not.toBe('validation failed');
  });

  it('409 maps to refusal_class snapshot_mismatch via the normal channel (AC5 client half)', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(409, { code: 'snapshot_mismatch', message: 'x' }),
    ) as unknown as typeof fetch;

    const err = await tenantJourneyApi
      .saveMarketCatalog('acme', batch, 'intent-key-6')
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('snapshot_mismatch');
    expect((err as JourneyApiError).status).toBe(409);
  });

  it('422 preserves floor_escalation and shape_check; anything else fails closed to shape_check', async () => {
    for (const wire of ['floor_escalation', 'shape_check'] as const) {
      global.fetch = jest.fn(async () =>
        jsonResponse(422, {
          code: wire,
          message: 'x',
          failed_rung: 'consumer-pro',
        }),
      ) as unknown as typeof fetch;
      const err = await tenantJourneyApi
        .saveMarketCatalog('acme', batch, 'intent-key-7')
        .catch((e: unknown) => e);
      expect((err as JourneyApiError).code).toBe(wire);
      expect((err as JourneyApiError).failed_rung).toBe('consumer-pro');
    }
    global.fetch = jest.fn(async () =>
      jsonResponse(422, { code: 'floor_escalation_typo', message: 'x' }),
    ) as unknown as typeof fetch;
    const err = await tenantJourneyApi
      .saveMarketCatalog('acme', batch, 'intent-key-7')
      .catch((e: unknown) => e);
    expect((err as JourneyApiError).code).toBe('shape_check');
    expect((err as JourneyApiError).failed_rung).toBeUndefined();
  });

  it('503 preserves override_insert_failed and outbox_insert_failed; anything else fails closed to transport', async () => {
    for (const wire of ['override_insert_failed', 'outbox_insert_failed']) {
      global.fetch = jest.fn(async () =>
        jsonResponse(503, { code: wire, message: 'x' }),
      ) as unknown as typeof fetch;
      const err = await tenantJourneyApi
        .saveMarketCatalog('acme', batch, 'intent-key-8')
        .catch((e: unknown) => e);
      expect((err as JourneyApiError).code).toBe(wire);
      expect((err as JourneyApiError).status).toBe(503);
    }
    global.fetch = jest.fn(async () =>
      jsonResponse(503, { code: 'upstream_unavailable', message: 'x' }),
    ) as unknown as typeof fetch;
    const err503 = await tenantJourneyApi
      .saveMarketCatalog('acme', batch, 'intent-key-8')
      .catch((e: unknown) => e);
    expect((err503 as JourneyApiError).code).toBe('transport');

    global.fetch = jest.fn(async () =>
      jsonResponse(500, { code: 'unexpected_error', message: 'x' }),
    ) as unknown as typeof fetch;
    const err500 = await tenantJourneyApi
      .saveMarketCatalog('acme', batch, 'intent-key-8')
      .catch((e: unknown) => e);
    expect((err500 as JourneyApiError).code).toBe('transport');
    expect((err500 as JourneyApiError).status).toBe(500);

    global.fetch = jest.fn(async () => {
      throw new TypeError('fetch failed');
    }) as unknown as typeof fetch;
    const errNet = await tenantJourneyApi
      .saveMarketCatalog('acme', batch, 'intent-key-8')
      .catch((e: unknown) => e);
    expect((errNet as JourneyApiError).code).toBe('transport');
  });

  it('404 maps to subject_rejected with no identifier leakage beyond the closed set', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(404, { code: 'not_found', message: 'Not found' }),
    ) as unknown as typeof fetch;

    const err = await tenantJourneyApi
      .saveMarketCatalog('acme', batch, 'intent-key-9')
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('subject_rejected');
    expect((err as JourneyApiError).message).not.toContain('acme');
    expect((err as JourneyApiError).isBackendAbsent).toBe(false);
  });

  it('an off-contract 200 body is an honest errant, never a fabricated success', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(200, { accepted: true }),
    ) as unknown as typeof fetch;

    const err = await tenantJourneyApi
      .saveMarketCatalog('acme', batch, 'intent-key-10')
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('unexpected_error');
    expect((err as JourneyApiError).status).toBe(200);
  });

  it('the caller-provided idem-key is reused verbatim across retries of the intent — the client never mints one', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        accepted: true,
        snapshot_id: batch.snapshot_id,
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const intentKey = 'intent-shared-0000-1111-2222-333333333333';
    await tenantJourneyApi.saveMarketCatalog('acme', batch, intentKey);
    await tenantJourneyApi.saveMarketCatalog('acme', batch, intentKey);

    expect(fetchSpy).toHaveBeenCalledTimes(2);
    const [firstUrl, firstInit] = fetchSpy.mock.calls[0] as [
      string,
      RequestInit,
    ];
    const [secondUrl, secondInit] = fetchSpy.mock.calls[1] as [
      string,
      RequestInit,
    ];
    expect(firstUrl).toBe(secondUrl);
    // Idempotency-Key and body bytes are byte-identical across the intent;
    // x-request-id is deliberately per-call (D5 caller-wins/minted) and is
    // not part of the intent-stability assertion.
    expect(firstInit.body).toBe(secondInit.body);
    expect(
      (firstInit.headers as Record<string, string>)['Idempotency-Key'],
    ).toBe(intentKey);
    expect(
      (secondInit.headers as Record<string, string>)['Idempotency-Key'],
    ).toBe(intentKey);
  });
});
describe('requestRaw (TKT-316r option-a: binary sibling of request())', () => {
  const realFetch = global.fetch;

  function rawOk(bytes: Uint8Array, contentType: string): Response {
    return {
      ok: true,
      status: 200,
      headers: {
        get: (name: string) =>
          name.toLowerCase() === 'content-type' ? contentType : null,
      },
      arrayBuffer: async () =>
        bytes.buffer.slice(
          bytes.byteOffset,
          bytes.byteOffset + bytes.byteLength,
        ),
    } as unknown as Response;
  }

  afterEach(() => {
    global.fetch = realFetch;
    jest.restoreAllMocks();
  });

  it('returns the body byte-verbatim; never parses 200 as JSON', async () => {
    const bytes = new Uint8Array([1, 2, 3, 250, 251, 0, 255]);
    global.fetch = jest.fn(async () =>
      rawOk(bytes, 'application/octet-stream'),
    ) as unknown as typeof fetch;

    const out = await requestRaw('/tenants/acme/stripe/test');
    expect(new Uint8Array(out)).toEqual(bytes);
  });

  it('accept pin fail-closed-refuses a wrong Content-Type before any byte read', async () => {
    const bytes = new Uint8Array([9, 9]);
    const arrayBufferSpy = jest.fn(async () => bytes.buffer as ArrayBuffer);
    global.fetch = jest.fn(async () => ({
      ok: true,
      status: 200,
      headers: { get: () => 'application/json' },
      arrayBuffer: arrayBufferSpy,
    })) as unknown as typeof fetch;

    await expect(
      requestRaw('/x', { accept: 'application/octet-stream' }),
    ).rejects.toMatchObject({ code: 'unexpected_error', status: 200 });
    expect(arrayBufferSpy).not.toHaveBeenCalled();
  });

  it('accept match is case-insensitive substring (octet-stream; charset=binary)', async () => {
    const bytes = new Uint8Array([7, 77]);
    global.fetch = jest.fn(async () =>
      rawOk(bytes, 'APPLICATION/OCTET-STREAM; charset=binary'),
    ) as unknown as typeof fetch;

    const out = await requestRaw('/x', {
      accept: 'application/octet-stream',
    });
    expect(new Uint8Array(out)).toEqual(bytes);
  });

  it('caller requestId is echoed verbatim; x-request-id is minted otherwise', async () => {
    const callA = jest.fn(async () =>
      rawOk(new Uint8Array([1]), 'application/octet-stream'),
    );
    global.fetch = callA as unknown as typeof fetch;
    await requestRaw('/x', { requestId: 'req-caller-wins-1' });
    expect(
      (callA.mock.calls[0] as [string, RequestInit])[1].headers as Record<
        string,
        string
      >,
    ).toMatchObject({ 'x-request-id': 'req-caller-wins-1' });

    const callB = jest.fn(async () =>
      rawOk(new Uint8Array([1]), 'application/octet-stream'),
    );
    global.fetch = callB as unknown as typeof fetch;
    await requestRaw('/x');
    const headersB = (callB.mock.calls[0] as [string, RequestInit])[1]
      .headers as Record<string, string>;
    expect(typeof headersB['x-request-id']).toBe('string');
    expect(headersB['x-request-id'].length).toBeGreaterThan(0);
    expect('Authorization' in headersB).toBe(false);
  });

  it('GET never carries an Idempotency-Key (safe-method rule pinned)', async () => {
    const spy = jest.fn(async () =>
      rawOk(new Uint8Array([1]), 'application/octet-stream'),
    );
    global.fetch = spy as unknown as typeof fetch;
    await requestRaw('/x');
    const headers = (spy.mock.calls[0] as [string, RequestInit])[1]
      .headers as Record<string, string>;
    expect('Idempotency-Key' in headers).toBe(false);
  });

  it('!res.ok with envelope maps code+request_id, never renders message bytes into the error path', async () => {
    global.fetch = jest.fn(
      async () =>
        ({
          ok: false,
          status: 503,
          json: async () => ({
            code: 'upstream_unavailable',
            message: 'should never be rendered',
            request_id: 'req-pubkey-1',
          }),
        }) as Response,
    ) as unknown as typeof fetch;

    await expect(requestRaw('/x')).rejects.toMatchObject({
      code: 'upstream_unavailable',
      status: 503,
      requestId: 'req-pubkey-1',
    });
  });

  it('!res.ok without envelope falls back to upstream_unavailable on 503', async () => {
    global.fetch = jest.fn(
      async () =>
        ({
          ok: false,
          status: 503,
          json: async () => {
            throw new Error('not json');
          },
        }) as unknown as Response,
    ) as unknown as typeof fetch;

    await expect(requestRaw('/x')).rejects.toMatchObject({
      code: 'upstream_unavailable',
      status: 503,
    });
  });

  it('!res.ok passes a pinned 400 validation_failed envelope verbatim', async () => {
    global.fetch = jest.fn(
      async () =>
        ({
          ok: false,
          status: 400,
          json: async () => ({
            code: 'validation_failed',
            message: 'validation failed',
            request_id: 'req-400',
          }),
        }) as Response,
    ) as unknown as typeof fetch;

    await expect(requestRaw('/x')).rejects.toMatchObject({
      code: 'validation_failed',
      requestId: 'req-400',
    });
  });
});

describe('tenantJourneyApi.storeMarketWrap (TKT-316r)', () => {
  const realFetch = global.fetch;

  afterEach(() => {
    global.fetch = realFetch;
    jest.restoreAllMocks();
    document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0; Path=/`;
  });

  it('POSTs exactly {ct, wrap_kid} to the pinned path; carries NO Idempotency-Key; carries CSRF echo', async () => {
    document.cookie = `${CSRF_COOKIE_NAME}=csrf-token-316r; Path=/`;
    const spy = jest.fn(
      async () =>
        ({
          ok: true,
          status: 200,
          headers: { get: () => 'application/json' },
          json: async () => ({ wrapped: true, wrap_kid: 'req-wrapped-kid' }),
        }) as unknown as Response,
    );
    global.fetch = spy as unknown as typeof fetch;

    const out = await tenantJourneyApi.storeMarketWrap('acme', {
      ct: 'Y3Q=',
      wrap_kid: 'tenant/t-1/kek/market/v1',
    });
    expect(out.wrapped).toBe(true);

    const [url, init] = spy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants/acme/stripe/market-wrap');
    expect(init.method).toBe('POST');

    const body = JSON.parse(String(init.body)) as Record<string, unknown>;
    expect(Object.keys(body).sort()).toEqual(['ct', 'wrap_kid']);

    const headers = init.headers as Record<string, string>;
    expect(headers.Authorization).toBeUndefined();
    expect('Idempotency-Key' in headers).toBe(false);
    expect(headers['X-CSRF-Token']).toBe('csrf-token-316r');
    expect(typeof headers['x-request-id']).toBe('string');
    expect(headers['Content-Type']).toBe('application/json');
  });

  it('envelope 504/503 and 400 classes pass through code-verbatim', async () => {
    const envelope = (status: number, code: string, requestId: string) =>
      ({
        ok: status >= 200 && status < 300,
        status,
        headers: { get: () => 'application/json' },
        json: async () => ({
          code,
          message: 'must-never-render',
          request_id: requestId,
        }),
      }) as unknown as Response;

    global.fetch = jest.fn(async () =>
      envelope(503, 'upstream_unavailable', 'req-503'),
    ) as unknown as typeof fetch;
    await expect(
      tenantJourneyApi.storeMarketWrap('acme', {
        ct: 'Y3Q=',
        wrap_kid: 'tenant/t-1/kek/market/v1',
      }),
    ).rejects.toMatchObject({
      code: 'upstream_unavailable',
      requestId: 'req-503',
    });

    global.fetch = jest.fn(async () =>
      envelope(400, 'validation_failed', 'req-400'),
    ) as unknown as typeof fetch;
    await expect(
      tenantJourneyApi.storeMarketWrap('acme', {
        ct: 'Y3Q=',
        wrap_kid: 'tenant/t-1/kek/market/v1',
      }),
    ).rejects.toMatchObject({
      code: 'validation_failed',
      requestId: 'req-400',
    });
  });
});
