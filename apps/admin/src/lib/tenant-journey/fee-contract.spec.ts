/**
 * TKT-316f AC6 — booking-fee contract on the frozen admin client.
 *
 * POSITIVE assertions on the fee-field transmission seam: patchTenant sends
 * fee_application / fee_kind / fee_value as canonical decimal strings when
 * supplied, omits them when absent, and getTenant decodes the persisted
 * strings on a fresh reload. No regex-scoped pre-existing spec is relied on;
 * the foreign `api.spec.ts:429` verb-set pin is out of scope.
 */
import { tenantJourneyApi } from './api';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const detailWithFees = {
  id: 'tenant-1',
  slug: 'acme',
  name: 'Acme',
  status: 'active',
  plan: 'starter',
  schema_name: 'tenant_acme',
  created_at: '2026-11-22T00:00:00Z',
  updated_at: '2026-11-22T00:00:00Z',
  fee_application: 'commission',
  fee_kind: 'percent',
  fee_value: '25',
};

describe('booking fee contract (TKT-316f)', () => {
  const realFetch = global.fetch;

  afterEach(() => {
    global.fetch = realFetch;
    jest.restoreAllMocks();
  });

  it('patchTenant sends fee fields as canonical decimal strings', async () => {
    const fetchSpy = jest.fn(async () => jsonResponse(200, detailWithFees));
    global.fetch = fetchSpy as unknown as typeof fetch;

    const out = await tenantJourneyApi.patchTenant('acme', {
      fee_application: 'commission',
      fee_kind: 'percent',
      fee_value: '25',
    });

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants/acme');
    expect(init.method).toBe('PATCH');
    const body = JSON.parse(init.body as string);
    expect(body.fee_application).toBe('commission');
    expect(body.fee_kind).toBe('percent');
    expect(body.fee_value).toBe('25');
    expect(typeof body.fee_value).toBe('string');
    // Decoded response also carries the persisted fee strings.
    expect(out.fee_application).toBe('commission');
    expect(out.fee_kind).toBe('percent');
    expect(out.fee_value).toBe('25');
  });

  it('patchTenant sends a fixed max value without a float artifact', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        ...detailWithFees,
        fee_application: 'surcharge',
        fee_kind: 'fixed',
        fee_value: '999999999.99',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.patchTenant('acme', {
      fee_application: 'surcharge',
      fee_kind: 'fixed',
      fee_value: '999999999.99',
    });

    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    const body = JSON.parse(init.body as string);
    expect(body.fee_value).toBe('999999999.99');
  });

  it('patchTenant omits fee fields when they are absent', async () => {
    const fetchSpy = jest.fn(async () => jsonResponse(200, detailWithFees));
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.patchTenant('acme', { name: 'Acme 2' });

    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    const body = JSON.parse(init.body as string);
    expect(body).toEqual({ name: 'Acme 2' });
    expect('fee_application' in body).toBe(false);
    expect('fee_kind' in body).toBe(false);
    expect('fee_value' in body).toBe(false);
  });

  it('getTenant decodes persisted fee strings after reload', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        ...detailWithFees,
        fee_application: 'surcharge',
        fee_kind: 'fixed',
        fee_value: '2.50',
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const detail = await tenantJourneyApi.getTenant('acme');
    expect(detail.fee_application).toBe('surcharge');
    expect(detail.fee_kind).toBe('fixed');
    expect(detail.fee_value).toBe('2.50');
  });
});
