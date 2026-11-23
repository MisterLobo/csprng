// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316f AC6 — live booking-fee page seam spec.
 *
 * POSITIVE fee-field assertions on the seam the live `/tenant-onboard/fees`
 * page consumes: the page renders the two closed-enum fee controls plus the
 * bounded value input; a persisted GET hydrates the store and the values
 * render; Save issues one PATCH with integer minor units and no stub notice
 * is present; and the store's selected values convert to canonical integer
 * minor units at the patchTenant boundary with no float artifact. The
 * stub→live page flip is landed; this is its fee-transmission regression test.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';

import FeesPage from './page';
import {
  createFinanceUiStore,
  FEE_STUB_NOTICE,
  toFeeMinorUnits,
} from './store';
import { tenantJourneyApi } from '@/lib/tenant-journey/api';

let mockSearch = 'slug=demo-org';
const mockRouter = { push: jest.fn() };

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const persistedDetail = {
  id: 'tenant-1',
  slug: 'demo-org',
  name: 'Acme',
  status: 'active',
  plan: 'starter',
  schema_name: 'tenant_demo-org',
  created_at: '2026-11-22T00:00:00Z',
  updated_at: '2026-11-22T00:00:00Z',
  fee_application: 'commission',
  fee_kind: 'percent',
  fee_value: 2500,
};

let fetchMock: jest.Mock;
const realFetch = globalThis.fetch;

beforeEach(() => {
  mockSearch = 'slug=demo-org';
  mockRouter.push.mockClear();
  fetchMock = jest.fn(async () => jsonResponse(200, persistedDetail));
  (globalThis as unknown as { fetch: jest.Mock }).fetch = fetchMock;
});

afterEach(() => {
  (globalThis as unknown as { fetch: typeof fetch }).fetch = realFetch;
  jest.restoreAllMocks();
});

/** Wait for the mount GET to settle (the loading status region disappears). */
async function waitForLoaded() {
  await waitFor(() =>
    expect(screen.queryByText(/loading booking fees/i)).toBeNull(),
  );
}

describe('booking fee page seam (TKT-316f)', () => {
  it('renders the closed-enum fee controls and the bounded value input', () => {
    render(<FeesPage />);
    const commission = screen.getByRole('radio', {
      name: /commission/i,
    }) as HTMLInputElement;
    const surcharge = screen.getByRole('radio', {
      name: /surcharge/i,
    }) as HTMLInputElement;
    expect(commission.value).toBe('commission');
    expect(surcharge.value).toBe('surcharge');
    expect(commission.checked).toBe(true);

    const percent = screen.getByRole('radio', {
      name: /percentage of the booking deposit/i,
    }) as HTMLInputElement;
    const fixed = screen.getByRole('radio', {
      name: /fixed amount/i,
    }) as HTMLInputElement;
    expect(percent.value).toBe('percent');
    expect(fixed.value).toBe('fixed');

    const value = screen.getByLabelText(/^fee value$/i) as HTMLInputElement;
    expect(value.getAttribute('max')).toBe('100'); // default kind = percent
    fireEvent.click(fixed);
    expect(value.getAttribute('max')).toBe('999999999.99');
  });

  it('hydrates the store from a persisted GET and renders the values', async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        ...persistedDetail,
        fee_application: 'surcharge',
        fee_kind: 'fixed',
        fee_value: 250,
      }),
    );
    render(<FeesPage />);
    await waitForLoaded();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(
      (screen.getByRole('radio', { name: /surcharge/i }) as HTMLInputElement)
        .checked,
    ).toBe(true);
    expect(
      (
        screen.getByRole('radio', {
          name: /fixed amount/i,
        }) as HTMLInputElement
      ).checked,
    ).toBe(true);
    expect(
      (screen.getByLabelText(/^fee value$/i) as HTMLInputElement).value,
    ).toBe('2.5');
  });

  it('renders no stub notice after the flip', async () => {
    render(<FeesPage />);
    await waitForLoaded();
    expect(screen.queryByText(FEE_STUB_NOTICE)).toBeNull();
    expect(screen.queryByText(/TKT-316e stub/i)).toBeNull();
    expect(screen.queryByRole('button', { name: /\(stub\)/i })).toBeNull();
  });

  it('clicking Save issues one PATCH with integer minor units', async () => {
    render(<FeesPage />);
    await waitForLoaded();
    fetchMock.mockClear();

    const save = screen.getByRole('button', { name: /^save booking fees$/i });
    expect(save).toHaveProperty('disabled', false);
    fireEvent.click(save);

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants/demo-org');
    expect(init.method).toBe('PATCH');
    const body = JSON.parse(init.body as string);
    expect(body.fee_application).toBe('commission');
    expect(body.fee_kind).toBe('percent');
    expect(body.fee_value).toBe(2500);
    expect(Number.isSafeInteger(body.fee_value)).toBe(true);
    expect(await screen.findByText(/booking fees saved/i)).toBeTruthy();
  });

  it('transmits the selected fee fields as integer minor units on save', async () => {
    const store = createFinanceUiStore();
    store.getState().setApplication('surcharge');
    store.getState().setKind('fixed');
    store.getState().setValue(2.5);
    const s = store.getState();

    // ADR-012f: human-major units -> exact integer minor units at the wire
    // seam. Math.round + Number.isSafeInteger; never a decimal string.
    const feeValue = toFeeMinorUnits(s.value, s.kind);
    await tenantJourneyApi.patchTenant('demo-org', {
      fee_application: s.application,
      fee_kind: s.kind,
      fee_value: feeValue,
    });

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    const body = JSON.parse(init.body as string);
    expect(body.fee_application).toBe('surcharge');
    expect(body.fee_kind).toBe('fixed');
    expect(body.fee_value).toBe(250);
    expect(Number.isSafeInteger(body.fee_value)).toBe(true);
  });

  it('transmits the fixed max as an exact integer, with no float artifact', async () => {
    const store = createFinanceUiStore();
    store.getState().setKind('fixed');
    store.getState().setValue(999999999.99);

    await tenantJourneyApi.patchTenant('demo-org', {
      fee_application: store.getState().application,
      fee_kind: store.getState().kind,
      fee_value: toFeeMinorUnits(store.getState().value, store.getState().kind),
    });

    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(JSON.parse(init.body as string).fee_value).toBe(99999999999);
  });

  it('decodes persisted integer minor units for reload render', async () => {
    const detail = await tenantJourneyApi.getTenant('demo-org');
    expect(detail.fee_application).toBe('commission');
    expect(detail.fee_kind).toBe('percent');
    expect(detail.fee_value).toBe(2500);
    // The live page renders value/100 and hydrates the store from the integer.
    const store = createFinanceUiStore();
    expect(typeof detail.fee_value).toBe('number');
    expect(Number.isSafeInteger(detail.fee_value)).toBe(true);
    expect(store.getState()).toHaveProperty('application');
  });
});
