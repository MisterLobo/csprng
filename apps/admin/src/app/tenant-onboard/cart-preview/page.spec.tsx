// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC9 — cart-preview spec. Inert invoice & cart preview: the
 * pinned banner renders verbatim (string equality); the plan name only
 * via `getTenant`; the static disabled catalogue carries the same
 * corpus-pinned candidates as the Add-ons step; ZERO amount literals
 * anywhere (`/\$|price|USD|month|year/i` non-match); Continue to
 * Identity is push-only.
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

import CartPreviewPage from './page';
import { tenantJourneyApi } from '@/lib/tenant-journey/api';
import { useJourneyStore } from '@/lib/journey-store';
import { wzBtnPrimary } from '@/app/onboarding/wizard-ui';

const getTenantMock = tenantJourneyApi.getTenant as jest.Mock;

const TENANT = {
  id: 'tenant-1',
  slug: 'demo-org',
  name: 'Demo Org',
  status: 'active',
  plan: 'Scale',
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
  getTenantMock.mockResolvedValue(TENANT);
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe('tenant-onboard cart-preview (TKT-371 AC9)', () => {
  it('renders the pinned banner verbatim (string equality)', async () => {
    render(<CartPreviewPage />);
    expect(
      await screen.findByText(
        'Invoice preview is inert — instruments are provisioned with the entitlement-enforcement build. No amounts render here.',
      ),
    ).toBeTruthy();
  });

  it('reads the plan name only via getTenant — no other reads', async () => {
    render(<CartPreviewPage />);
    expect(await screen.findByText('Scale')).toBeTruthy();
    expect(getTenantMock).toHaveBeenCalledWith('demo-org');
    expect(getTenantMock).toHaveBeenCalledTimes(1);
  });

  it('renders the static disabled catalogue — the same corpus-pinned candidates as Add-ons', async () => {
    const { container } = render(<CartPreviewPage />);
    await screen.findByText('Scale');
    const catalog = container.querySelector('[data-testid="addon-catalog"]');
    expect(catalog).not.toBeNull();
    const catalogText = catalog?.textContent ?? '';
    expect(catalogText).toContain('Recording-storage expansion');
    expect(catalogText).toContain('catalog_attestation');
    expect(catalogText).toContain('analytics_dashboard');
    expect(catalogText).toContain('priority_support');
    const disabledRows = catalog?.querySelectorAll('button[disabled]') ?? [];
    expect(disabledRows.length).toBe(4);
  });

  it('renders no amount literals anywhere on the page (/\\$|price|USD|month|year/i)', async () => {
    const { container } = render(<CartPreviewPage />);
    await screen.findByText('Scale');
    expect(container.textContent).not.toMatch(/\$|price|USD|month|year/i);
  });

  it('Continue to Identity renders pinned (wzBtnPrimary, type=button) — push-only, zero writes', async () => {
    const fetchMock = jest.fn();
    global.fetch = fetchMock as unknown as typeof fetch;
    render(<CartPreviewPage />);
    const continueStep = await screen.findByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Identity');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    fireEvent.click(continueStep);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/identity?slug=demo-org',
    );
    expect(fetchMock).not.toHaveBeenCalled();
    expect(getTenantMock).toHaveBeenCalledTimes(1);
  });
});
