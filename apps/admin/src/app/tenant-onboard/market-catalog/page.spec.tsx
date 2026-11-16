// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC7 — market-catalog spec. Both gated branches via
 * `requireActual` spread + `getTenant: jest.fn()` (server-resolved plan
 * cell): Enterprise ⇒ inert readout stub with the four mock tier chips,
 * no price figures anywhere; non-Enterprise ⇒ honest upsell stub
 * (`market-upsell`) naming the Enterprise gate, no price figures.
 * Continue to Add-ons in both branches; zero non-GET calls post-click.
 */
import { fireEvent, render, screen } from '@testing-library/react';

const mockRouter = { push: jest.fn() };
let mockSearch = 'slug=demo-org';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

jest.mock('@/lib/tenant-journey/api', () => {
  const actual = jest.requireActual('@/lib/tenant-journey/api');
  return {
    ...actual,
    tenantJourneyApi: {
      ...actual.tenantJourneyApi,
      getTenant: jest.fn(),
    },
  };
});

import MarketCatalogPage from './page';
import { tenantJourneyApi } from '@/lib/tenant-journey/api';
import { useJourneyStore } from '@/lib/journey-store';
import { wzBtnPrimary } from '@/app/onboarding/wizard-ui';

const getTenantMock = tenantJourneyApi.getTenant as jest.Mock;

const TENANT_BASE = {
  id: 'tenant-1',
  slug: 'demo-org',
  name: 'Demo Org',
  status: 'active',
  industry: 'Education',
  timezone: 'America/New_York',
  currency: 'USD',
  website: 'https://demo.example.test',
  schema_name: 'tenant_demo',
  created_at: '2026-11-05T00:00:00Z',
  updated_at: '2026-11-05T00:00:00Z',
};

beforeEach(() => {
  getTenantMock.mockReset();
  mockRouter.push.mockClear();
  useJourneyStore.getState().resetWorkspace();
  mockSearch = 'slug=demo-org';
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe('tenant-onboard market-catalog (TKT-371 AC7)', () => {
  it('Enterprise plan renders the inert readout stub — four mock tier chips, no price figures', async () => {
    getTenantMock.mockResolvedValue({ ...TENANT_BASE, plan: 'Enterprise' });
    const { container } = render(<MarketCatalogPage />);

    const chips = await screen.findAllByTestId('market-tier-chip');
    expect(chips.map((chip) => chip.textContent)).toEqual([
      'Free',
      'Basic',
      'Starter',
      'Family',
    ]);
    expect(screen.queryByTestId('market-upsell')).toBeNull();
    // Pin-bound rule: no price figures anywhere on the page.
    expect(container.textContent).not.toMatch(/\$|USD|EUR|GBP|month|year/i);
    for (const chip of chips) {
      expect((chip as HTMLButtonElement).disabled).toBe(true);
      expect(chip.getAttribute('aria-disabled')).toBe('true');
      expect(chip.className).toContain('cursor-not-allowed');
    }
    expect(getTenantMock).toHaveBeenCalledWith('demo-org');
  });

  it('enterprise-monthly artefact key renders the inert readout stub — four chips (post-confirm plan cell reality)', async () => {
    getTenantMock.mockResolvedValue({
      ...TENANT_BASE,
      plan: 'enterprise-monthly',
    });
    const { container } = render(<MarketCatalogPage />);

    const chips = await screen.findAllByTestId('market-tier-chip');
    expect(chips.map((chip) => chip.textContent)).toEqual([
      'Free',
      'Basic',
      'Starter',
      'Family',
    ]);
    expect(screen.queryByTestId('market-upsell')).toBeNull();
    expect(container.textContent).not.toMatch(/\$|USD|EUR|GBP|month|year/i);
  });

  it('enterprise-annual artefact key renders the inert readout stub — four chips (post-confirm plan cell reality)', async () => {
    getTenantMock.mockResolvedValue({
      ...TENANT_BASE,
      plan: 'enterprise-annual',
    });
    const { container } = render(<MarketCatalogPage />);

    const chips = await screen.findAllByTestId('market-tier-chip');
    expect(chips.map((chip) => chip.textContent)).toEqual([
      'Free',
      'Basic',
      'Starter',
      'Family',
    ]);
    expect(screen.queryByTestId('market-upsell')).toBeNull();
    expect(container.textContent).not.toMatch(/\$|USD|EUR|GBP|month|year/i);
  });

  it('non-Enterprise plan renders the honest upsell stub — no chips, no price figures', async () => {
    getTenantMock.mockResolvedValue({ ...TENANT_BASE, plan: 'Pro' });
    const { container } = render(<MarketCatalogPage />);

    const upsell = await screen.findByTestId('market-upsell');
    expect(upsell.textContent).toMatch(
      /Market catalogue is an Enterprise feature/,
    );
    expect(screen.queryAllByTestId('market-tier-chip')).toHaveLength(0);
    expect(container.textContent).not.toMatch(/\$|USD|EUR|GBP|month|year/i);
  });

  it('Continue to Add-ons renders in both branches (wzBtnPrimary, type=button) — push-only, zero non-GET calls post-click', async () => {
    for (const plan of ['Enterprise', 'Pro']) {
      getTenantMock.mockResolvedValue({ ...TENANT_BASE, plan });
      const { unmount } = render(<MarketCatalogPage />);

      const continueStep = await screen.findByTestId('continue-step');
      expect(continueStep.textContent).toBe('Continue to Add-ons');
      expect((continueStep as HTMLButtonElement).type).toBe('button');
      expect(continueStep.className).toContain(wzBtnPrimary);

      const callsBefore = getTenantMock.mock.calls.length;
      fireEvent.click(continueStep);
      expect(mockRouter.push).toHaveBeenCalledWith(
        '/tenant-onboard/add-ons?slug=demo-org',
      );
      // Push-only: clicking Continue performs no read or write.
      expect(getTenantMock.mock.calls.length).toBe(callsBefore);
      mockRouter.push.mockClear();
      unmount();
    }
  });
});
