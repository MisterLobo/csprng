// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC8 — add-ons spec. The pinned banner renders verbatim
 * (string equality); the four corpus-pinned candidates render read-only
 * under `addon-catalog`; zero price figures; zero buying controls;
 * Continue to Cart Preview is push-only.
 */
import { fireEvent, render, screen } from '@testing-library/react';

const mockRouter = { push: jest.fn() };
let mockSearch = 'slug=demo-org';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

import AddOnsPage from './page';
import { wzBtnPrimary } from '@/app/onboarding/wizard-ui';

beforeEach(() => {
  mockRouter.push.mockClear();
  mockSearch = 'slug=demo-org';
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe('tenant-onboard add-ons (TKT-371 AC8)', () => {
  it('renders the pinned banner verbatim (string equality)', () => {
    render(<AddOnsPage />);
    expect(
      screen.getByText(
        "Add-ons are pinned in the corpus but none are instruments at HEAD — they ship with the entitlement-enforcement build and the ADR-012b storage-expansion lane. Buying opens when the instrument exists; every price is product's.",
      ),
    ).toBeTruthy();
  });

  it('renders the four corpus-pinned candidates read-only — Recording-storage expansion, catalog_attestation, analytics_dashboard, Enterprise admission flags', () => {
    const { container } = render(<AddOnsPage />);
    const catalog = container.querySelector('[data-testid="addon-catalog"]');
    expect(catalog).not.toBeNull();
    expect(catalog.textContent).toContain('Recording-storage expansion');
    expect(catalog.textContent).toContain('catalog_attestation');
    expect(catalog.textContent).toContain('analytics_dashboard');
    expect(catalog.textContent).toContain('priority_support');
    expect(catalog.textContent).toContain('dedicated_support');
    expect(catalog.textContent).toContain('sso_sla');
    expect(catalog.textContent).toContain('custom_integrations');
    // Zero price figures anywhere on the page.
    expect(container.textContent).not.toMatch(/\$\s?\d|USD|EUR|GBP/);
  });

  it('renders zero buying controls', () => {
    render(<AddOnsPage />);
    expect(
      screen.queryByRole('button', {
        name: /buy|purchase|add|subscribe|upgrade|checkout/i,
      }),
    ).toBeNull();
    // The only button on the page is the Continue affordance.
    expect(screen.getAllByRole('button')).toHaveLength(1);
  });

  it('Continue to Cart Preview renders pinned (wzBtnPrimary, type=button) — push-only', () => {
    const fetchMock = jest.fn();
    global.fetch = fetchMock as unknown as typeof fetch;
    render(<AddOnsPage />);
    const continueStep = screen.getByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Cart Preview');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    fireEvent.click(continueStep);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/cart-preview?slug=demo-org',
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
