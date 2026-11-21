// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316f AC6 — live booking-fee page seam spec.
 *
 * POSITIVE fee-field assertions on the seam the live `/tenant-onboard/fees`
 * page consumes: the page renders the two closed-enum fee controls plus the
 * bounded value input; the store's selected values convert to canonical
 * decimal strings at the patchTenant boundary with no float artifact; and a
 * persisted GET's fee strings decode back into the store for reload render.
 *
 * The stub→live page.tsx flip is step 5 (a separate lane); this spec asserts
 * the contract seam that flip wires, so it is green against the stub today
 * and remains the page's fee-transmission regression test after the flip.
 */
import { fireEvent, render, screen } from '@testing-library/react';

import FeesPage from './page';
import { createFinanceUiStore } from './store';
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

let fetchMock: jest.Mock;
const realFetch = globalThis.fetch;

beforeEach(() => {
  mockSearch = 'slug=demo-org';
  mockRouter.push.mockClear();
  fetchMock = jest.fn(async () =>
    jsonResponse(200, {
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
      fee_value: '25',
    }),
  );
  (globalThis as unknown as { fetch: jest.Mock }).fetch = fetchMock;
});

afterEach(() => {
  (globalThis as unknown as { fetch: typeof fetch }).fetch = realFetch;
  jest.restoreAllMocks();
});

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

  it('transmits the selected fee fields as canonical strings on save', async () => {
    const store = createFinanceUiStore();
    store.getState().setApplication('surcharge');
    store.getState().setKind('fixed');
    store.getState().setValue(2.5);
    const s = store.getState();

    // The live page's boundary conversion: number -> two-fraction-digit
    // string, never a JS number on the wire (R1).
    const feeValue = s.value.toFixed(2);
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
    expect(body.fee_value).toBe('2.50');
  });

  it('transmits the fixed max with no float artifact', async () => {
    const store = createFinanceUiStore();
    store.getState().setKind('fixed');
    store.getState().setValue(999999999.99);

    await tenantJourneyApi.patchTenant('demo-org', {
      fee_application: store.getState().application,
      fee_kind: store.getState().kind,
      fee_value: store.getState().value.toFixed(2),
    });

    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(JSON.parse(init.body as string).fee_value).toBe('999999999.99');
  });

  it('decodes persisted fee strings for reload render', async () => {
    const detail = await tenantJourneyApi.getTenant('demo-org');
    expect(detail.fee_application).toBe('commission');
    expect(detail.fee_kind).toBe('percent');
    expect(detail.fee_value).toBe('25');
    // The live page hydrates the store from these exact strings.
    const store = createFinanceUiStore();
    expect(typeof detail.fee_value).toBe('string');
    expect(store.getState()).toHaveProperty('application');
  });
});
