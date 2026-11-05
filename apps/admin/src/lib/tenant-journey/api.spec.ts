/**
 * TKT-277e — tenant-journey ops client request shapes (TKT-049 frozen
 * contract, ADR-027 D4: admin edge serves frozen `/v1/*` paths WITHOUT the
 * gateway `api` prefix, via NEXT_PUBLIC_OPS_URL).
 *
 * Behaviour assertions with a stubbed fetch: no network, no wall clock.
 * opsBase() defaults to same-origin (''), so asserted URLs are `/v1/...`.
 */
import { JourneyApiError, opsBase, tenantJourneyApi } from './api';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

describe('tenantJourneyApi (ops origin, /v1/*)', () => {
  const realFetch = global.fetch;

  afterEach(() => {
    global.fetch = realFetch;
    jest.restoreAllMocks();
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
});
