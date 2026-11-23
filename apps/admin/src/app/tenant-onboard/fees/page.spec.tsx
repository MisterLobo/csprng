// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * Booking-fee page/store spec. Store semantics (toggles, bounds for both
 * kinds, empty/NaN = 0, kind-switch re-clamp, restore defaults) and the
 * backward-compatible `FEE_STUB_NOTICE`/`notice` API are retained. The
 * page-level stub assertions (notice rendered, inert disabled Save, no
 * network) are replaced by the live contract: no stub notice in the DOM,
 * GET hydration on mount with a visible status region, an enabled Save that
 * issues one PATCH with integer minor units, and a visible generic error on
 * a failed load. The TKT-371 forward affordance stays pinned.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';

import FeesPage from './page';
import {
  createFinanceUiStore,
  FEE_STUB_NOTICE,
  fromFeeMinorUnits,
  isFeeApplication,
  isFeeKind,
} from './store';
import { wzBtnPrimary } from '@/app/onboarding/wizard-ui';

const PINNED_NOTICE =
  'Not persisted — TKT-316f wires this to the live fee config (this page is the stub).';
const GENERIC_LOAD = /booking fees could not be loaded right now/i;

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

const detail = {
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
  fee_value: 0,
};

const realFetch = globalThis.fetch;
let fetchMock: jest.Mock;

beforeEach(() => {
  mockSearch = 'slug=demo-org';
  mockRouter.push.mockClear();
  fetchMock = jest.fn(async () => jsonResponse(200, detail));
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

describe('fees store (TKT-316e semantics, retained)', () => {
  it('pins the stub notice text verbatim for backward API compatibility', () => {
    expect(FEE_STUB_NOTICE).toBe(PINNED_NOTICE);
    const store = createFinanceUiStore();
    expect(store.getState().notice).toBe(PINNED_NOTICE);
  });

  it('defaults to commission / percent / 0', () => {
    const store = createFinanceUiStore();
    const s = store.getState();
    expect(s.application).toBe('commission');
    expect(s.kind).toBe('percent');
    expect(s.value).toBe(0);
  });

  it('percent clamps to 0–100 inclusive', () => {
    const store = createFinanceUiStore();
    const st = () => store.getState();
    st().setKind('percent');
    st().setValue(150);
    expect(st().value).toBe(100);
    st().setValue(100);
    expect(st().value).toBe(100);
    st().setValue(-5);
    expect(st().value).toBe(0);
    st().setValue(42.5);
    expect(st().value).toBe(42.5);
  });

  it('fixed clamps to 0–999,999,999.99 with two decimals', () => {
    const store = createFinanceUiStore();
    const st = () => store.getState();
    st().setKind('fixed');
    st().setValue(1234.567);
    expect(st().value).toBe(1234.57);
    st().setValue(999999999.99);
    expect(st().value).toBe(999999999.99);
    st().setValue(1000000000);
    expect(st().value).toBe(999999999.99);
    st().setValue(-1);
    expect(st().value).toBe(0);
  });

  it('re-clamps the value when the kind switches to percent', () => {
    const store = createFinanceUiStore();
    const st = () => store.getState();
    st().setKind('fixed');
    st().setValue(250);
    expect(st().value).toBe(250);
    st().setKind('percent');
    expect(st().value).toBe(100);
  });

  it('non-finite and empty input coerce to 0', () => {
    const store = createFinanceUiStore();
    const st = () => store.getState();
    st().setValue(Number.NaN);
    expect(st().value).toBe(0);
    st().setValue(Number.POSITIVE_INFINITY);
    expect(st().value).toBe(0);
    st().setValue(0 / 1);
    expect(st().value).toBe(0);
  });

  it('toggles application and kind', () => {
    const store = createFinanceUiStore();
    const st = () => store.getState();
    st().setApplication('surcharge');
    expect(st().application).toBe('surcharge');
    st().setApplication('commission');
    expect(st().application).toBe('commission');
    st().setKind('fixed');
    expect(st().kind).toBe('fixed');
    st().setKind('percent');
    expect(st().kind).toBe('percent');
  });

  it('reset restores commission / percent / 0 and keeps the notice', () => {
    const store = createFinanceUiStore();
    const st = () => store.getState();
    st().setApplication('surcharge');
    st().setKind('fixed');
    st().setValue(12.5);
    st().reset();
    expect(st().application).toBe('commission');
    expect(st().kind).toBe('percent');
    expect(st().value).toBe(0);
    expect(st().notice).toBe(PINNED_NOTICE);
  });

  it('hydrates validated fee values from a persisted GET', () => {
    const store = createFinanceUiStore();
    store.getState().hydrate({
      application: 'surcharge',
      kind: 'fixed',
      value: fromFeeMinorUnits(250, 'fixed'),
    });
    const s = store.getState();
    expect(s.application).toBe('surcharge');
    expect(s.kind).toBe('fixed');
    expect(s.value).toBe(2.5);
  });

  it('refuses unknown fee strings and unsafe integers', () => {
    expect(isFeeApplication('commission')).toBe(true);
    expect(isFeeApplication('foo')).toBe(false);
    expect(isFeeKind('percent')).toBe(true);
    expect(isFeeKind('foo')).toBe(false);
    expect(() => fromFeeMinorUnits(10001, 'percent')).toThrow(RangeError);
    expect(() => fromFeeMinorUnits(99999999999 + 1, 'fixed')).toThrow(
      RangeError,
    );
    expect(() => fromFeeMinorUnits(1.5, 'fixed')).toThrow(RangeError);
  });
});

describe('fees page (TKT-316f live)', () => {
  it('does not render the stub notice or stub phrasing', async () => {
    render(<FeesPage />);
    await waitForLoaded();
    expect(screen.queryByText(PINNED_NOTICE)).toBeNull();
    expect(screen.queryByText(/TKT-316e stub/i)).toBeNull();
    expect(screen.queryByText(/Save booking fees \(stub\)/i)).toBeNull();
  });

  it('GETs the tenant on mount and hydrates the fee controls', async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        ...detail,
        fee_application: 'surcharge',
        fee_kind: 'fixed',
        fee_value: 250,
      }),
    );
    render(<FeesPage />);
    await waitForLoaded();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock.mock.calls[0][1].method).toBe('GET');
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

  it('Save is enabled and PATCHes the three fee fields as integer minor units', async () => {
    render(<FeesPage />);
    await waitForLoaded();
    fetchMock.mockClear();

    const save = screen.getByRole('button', { name: /^save booking fees$/i });
    expect(save).toHaveProperty('disabled', false);
    expect(save.getAttribute('aria-disabled')).toBeNull();
    fireEvent.click(save);

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/v1/tenants/demo-org');
    expect(init.method).toBe('PATCH');
    const body = JSON.parse(init.body as string);
    expect(body.fee_application).toBe('commission');
    expect(body.fee_kind).toBe('percent');
    expect(body.fee_value).toBe(0);
    expect(Number.isSafeInteger(body.fee_value)).toBe(true);
    expect(await screen.findByText(/booking fees saved/i)).toBeTruthy();
  });

  it('shows a visible generic error when the load fails (no fabricated success)', async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(503, {
        error: { code: 'upstream_unavailable', message: 'backend down' },
      }),
    );
    render(<FeesPage />);
    await waitForLoaded();
    expect(screen.getByRole('status').textContent).toMatch(GENERIC_LOAD);
    expect(screen.queryByText(/booking fees saved/i)).toBeNull();
    expect(screen.queryByText('backend down')).toBeNull();
  });

  it('Restore defaults resets the form to commission / percent / 0', async () => {
    render(<FeesPage />);
    await waitForLoaded();
    fireEvent.click(screen.getByRole('radio', { name: /surcharge/i }));
    fireEvent.click(screen.getByRole('radio', { name: /fixed amount/i }));
    const value = screen.getByLabelText(/^fee value$/i);
    fireEvent.change(value, { target: { value: '250' } });
    expect((value as HTMLInputElement).value).toBe('250');
    fireEvent.click(screen.getByRole('button', { name: /restore defaults/i }));
    expect(
      (screen.getByRole('radio', { name: /commission/i }) as HTMLInputElement)
        .checked,
    ).toBe(true);
    expect(
      (
        screen.getByRole('radio', {
          name: /percentage of the booking deposit/i,
        }) as HTMLInputElement
      ).checked,
    ).toBe(true);
    expect(
      (screen.getByLabelText(/^fee value$/i) as HTMLInputElement).value,
    ).toBe('0');
  });

  it('Continue to Market catalog renders pinned (wzBtnPrimary, type=button) and pushes the market-catalog target (TKT-371)', async () => {
    render(<FeesPage />);
    await waitForLoaded();
    fetchMock.mockClear();
    const continueStep = screen.getByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Market catalog');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    fireEvent.click(continueStep);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/market-catalog?slug=demo-org',
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
