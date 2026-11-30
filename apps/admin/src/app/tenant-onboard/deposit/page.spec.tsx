// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316ab AC7 — booking-deposit Phase-2 stub spec. Asserts the inert
 * readout, zero editable controls and zero network / patch / charge / write
 * calls on render and on interaction. No value or wire field is invented.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { tenantJourneyApi } from '@/lib/tenant-journey/api';

import DepositPage from './page';

const realFetch = global.fetch;

beforeEach(() => {
  if (typeof global.fetch !== 'function') {
    global.fetch = jest.fn() as unknown as typeof fetch;
  }
});

afterEach(() => {
  global.fetch = realFetch;
  jest.restoreAllMocks();
});

describe('tenant-onboard booking-deposit stub (TKT-316ab AC7)', () => {
  it('renders a read-only placeholder readout', () => {
    const { container } = render(<DepositPage />);
    expect(screen.getByTestId('deposit-readout').textContent).toBe(
      'Not configured',
    );
    expect(container.textContent).toContain('read-only placeholder');
  });

  it('renders zero editable inputs and zero save controls', () => {
    const { container } = render(<DepositPage />);
    expect(container.querySelectorAll('input')).toHaveLength(0);
    expect(container.querySelectorAll('form')).toHaveLength(0);
    expect(container.querySelectorAll('button')).toHaveLength(0);
    expect(screen.queryByRole('button', { name: /save|apply/i })).toBeNull();
  });

  it('makes zero fetch, patch, charge or write calls on render and interaction', () => {
    const fetchSpy = jest.spyOn(global, 'fetch');
    const patchSpy = jest.spyOn(tenantJourneyApi, 'patchTenant');
    const storageSpy = jest.spyOn(Storage.prototype, 'setItem');
    const { container } = render(<DepositPage />);
    // No live control exists; a synthetic click on every element is still
    // unable to trigger a request or a mutation.
    container.querySelectorAll('*').forEach((node) => fireEvent.click(node));
    expect(fetchSpy).toHaveBeenCalledTimes(0);
    expect(patchSpy).toHaveBeenCalledTimes(0);
    expect(storageSpy).toHaveBeenCalledTimes(0);
  });
});
