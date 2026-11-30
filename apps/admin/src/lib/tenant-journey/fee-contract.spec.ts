/**
 * TKT-316f AC6 — booking-fee contract on the frozen admin client, revised
 * under accepted ADR-012f: fee_value is an int64 INTEGER-MINOR-UNIT number
 * on the wire for BOTH modes (fixed = currency minor units, percent =
 * hundredths). POSITIVE assertions on the transmission seam: patchTenant
 * sends integers, omits absent fields, and getTenant decodes persisted
 * integers. No native `fee_value: string` survives. The foreign
 * `api.spec.ts:429` verb-set pin is out of scope.
 */
import { tenantJourneyApi } from './api';
import { toFeeDisplay } from '../../app/tenant-onboard/fees/store';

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
  fee_value: 2500,
};

describe('booking fee contract (TKT-316f / ADR-012f)', () => {
  const realFetch = global.fetch;

  afterEach(() => {
    global.fetch = realFetch;
    jest.restoreAllMocks();
  });

  it('patchTenant sends integer minor units, never a decimal string', async () => {
    const fetchSpy = jest.fn(async () => jsonResponse(200, detailWithFees));
    global.fetch = fetchSpy as unknown as typeof fetch;

    const out = await tenantJourneyApi.patchTenant('acme', {
      fee_application: 'commission',
      fee_kind: 'percent',
      fee_value: 2500,
    });

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants/acme');
    expect(init.method).toBe('PATCH');
    const body = JSON.parse(init.body as string);
    expect(body.fee_application).toBe('commission');
    expect(body.fee_kind).toBe('percent');
    expect(body.fee_value).toBe(2500);
    expect(typeof body.fee_value).toBe('number');
    expect(Number.isSafeInteger(body.fee_value)).toBe(true);
    expect(out.fee_value).toBe(2500);
  });

  it('patchTenant sends the ruled fixed maximum as an exact integer', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        ...detailWithFees,
        fee_application: 'surcharge',
        fee_kind: 'fixed',
        fee_value: 99999999999,
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    await tenantJourneyApi.patchTenant('acme', {
      fee_application: 'surcharge',
      fee_kind: 'fixed',
      fee_value: 99999999999,
    });

    const [, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    const body = JSON.parse(init.body as string);
    expect(body.fee_value).toBe(99999999999);
    expect(Number.isSafeInteger(body.fee_value)).toBe(true);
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

  it('getTenant decodes persisted integer minor units after reload', async () => {
    const fetchSpy = jest.fn(async () =>
      jsonResponse(200, {
        ...detailWithFees,
        fee_application: 'surcharge',
        fee_kind: 'fixed',
        fee_value: 250,
      }),
    );
    global.fetch = fetchSpy as unknown as typeof fetch;

    const detail = await tenantJourneyApi.getTenant('acme');
    expect(detail.fee_application).toBe('surcharge');
    expect(detail.fee_kind).toBe('fixed');
    expect(detail.fee_value).toBe(250);
    expect(Number.isSafeInteger(detail.fee_value)).toBe(true);
  });

  it('renders a real percent value as X% with no currency symbol or division to dollars', () => {
    // ADR-012f D3/F4 N2: the percent value must be PRESENT in the assertion.
    const percentText = toFeeDisplay(1250, 'percent');
    expect(percentText).toBe('12.50%');
    expect(percentText).not.toMatch(/[$]|USD/);
    // The same integer for a fixed fee IS currency-formatted, and the two
    // renderings are deliberately different: fee_kind is consulted first.
    expect(toFeeDisplay(1250, 'fixed')).toBe('$12.50');
  });
});
