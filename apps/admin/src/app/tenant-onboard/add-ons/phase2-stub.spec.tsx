// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316ab AC6 — add-ons Phase-2 residue spec. Deliberately distinct from
 * TKT-371's landed `page.spec.tsx`: this one proves the FA surface stays a
 * read-only CONSUMER of the landed catalogue after the stub ruling — zero
 * seed, zero payment-provider artifacts, zero fetch / patch / write calls
 * on render and on interaction. The no-seed law itself lives in the core
 * provisioning files and is checked by AC6's other state, not re-tested here.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { tenantJourneyApi } from '@/lib/tenant-journey/api';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams('slug=demo-org'),
  useRouter: () => ({ push: jest.fn() }),
}));

import AddOnsPage from './page';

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

describe('tenant-onboard add-ons Phase-2 residue (TKT-316ab AC6)', () => {
  it('reuses the landed read-only catalogue with all four corpus-pinned candidates', () => {
    const { container } = render(<AddOnsPage />);
    const catalog = screen.getByTestId('addon-catalog');
    expect(catalog.textContent).toContain('Recording-storage expansion');
    expect(catalog.textContent).toContain('catalog_attestation');
    expect(catalog.textContent).toContain('analytics_dashboard');
    expect(catalog.textContent).toContain('Enterprise admission flags');
    expect(container.textContent).not.toMatch(/\$\s?\d|USD|EUR|GBP/);
  });

  it('renders zero buying controls, inputs or forms', () => {
    const { container } = render(<AddOnsPage />);
    expect(
      screen.queryByRole('button', {
        name: /buy|purchase|checkout|subscribe/i,
      }),
    ).toBeNull();
    expect(container.querySelectorAll('input')).toHaveLength(0);
    expect(container.querySelectorAll('form')).toHaveLength(0);
    // Only the inherited TKT-371 forward affordance remains.
    expect(screen.getAllByRole('button')).toHaveLength(1);
  });

  it('makes zero fetch, patch, write or payment-provider calls on render and interaction', () => {
    const fetchSpy = jest.spyOn(global, 'fetch');
    const patchSpy = jest.spyOn(tenantJourneyApi, 'patchTenant');
    const storageSpy = jest.spyOn(Storage.prototype, 'setItem');
    render(<AddOnsPage />);
    fireEvent.click(screen.getByTestId('continue-step'));
    expect(fetchSpy).toHaveBeenCalledTimes(0);
    expect(patchSpy).toHaveBeenCalledTimes(0);
    expect(storageSpy).toHaveBeenCalledTimes(0);
  });
});
