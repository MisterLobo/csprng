// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316e Slice E — booking-fee stub spec. Store semantics (toggles,
 * feeValue clamps at bounds for both kinds, empty/NaN = 0, kind-switch
 * re-clamp, restore defaults), inert Save (no network call, spied and
 * asserted never called), and the pinned stub notice text. The stub
 * notice phrase is asserted verbatim; network access is replaced with
 * a mock global and asserted untouched.
 */
import { fireEvent, render, screen } from '@testing-library/react';

import FeesPage from './page';
import { createFinanceUiStore, FEE_STUB_NOTICE } from './store';
import { wzBtnPrimary } from '@/app/onboarding/wizard-ui';

const PINNED_NOTICE =
  'Not persisted — TKT-316f wires this to the live fee config (this page is the stub).';

let mockSearch = 'slug=demo-org';

const mockRouter = { push: jest.fn() };

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

const realFetch = globalThis.fetch;
let fetchMock: jest.Mock;

beforeEach(() => {
  mockSearch = 'slug=demo-org';
  mockRouter.push.mockClear();
  fetchMock = jest.fn();
  (globalThis as unknown as { fetch: jest.Mock }).fetch = fetchMock;
});

afterEach(() => {
  (globalThis as unknown as { fetch: typeof fetch }).fetch = realFetch;
  jest.restoreAllMocks();
});

describe('fees store (TKT-316e)', () => {
  it('pins the stub notice text verbatim and names TKT-316f', () => {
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
});

describe('fees page (TKT-316e)', () => {
  it('renders the pinned stub notice and names TKT-316e and TKT-316f', () => {
    render(<FeesPage />);
    expect(screen.getAllByText(PINNED_NOTICE).length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText(/TKT-316e/)).toBeTruthy();
  });

  it('Save is inert: disabled, aria-disabled, titled for TKT-316f', () => {
    render(<FeesPage />);
    const save = screen.getByRole('button', { name: /save booking fees/i });
    expect(save).toHaveProperty('disabled', true);
    expect(save.getAttribute('aria-disabled')).toBe('true');
    expect(save.getAttribute('title')).toContain('TKT-316f');
    fireEvent.click(save);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('Restore defaults resets the form to commission / percent / 0', () => {
    render(<FeesPage />);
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

  it('never calls the network when rendered', () => {
    render(<FeesPage />);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('Continue to Market catalogue renders pinned (wzBtnPrimary, type=button) and pushes the market-catalog target (TKT-371)', () => {
    render(<FeesPage />);
    const continueStep = screen.getByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Market catalogue');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    fireEvent.click(continueStep);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/market-catalog?slug=demo-org',
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
