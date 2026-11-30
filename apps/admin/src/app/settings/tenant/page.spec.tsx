// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-351 page specs. The frozen tenant-journey client is stubbed at
 * the module seam (`tenantJourneyApi.getTenant`), so no network and no
 * wall clock are involved. Assertions cover the three load states of
 * `/settings/tenant?slug=ggwp`:
 *
 * - live (AC3): a resolved `TenantDetail` renders the existing form
 *   (name/industry/timezone/currency/website/plan + Save) and NONE of
 *   the interim copy.
 * - interim (AC2/AC4): a verified 401 renders the pinned interim
 *   state — slug, ADR-041 seam-pending copy, the `/accept/invite`
 *   recovery anchor — with no Save control, no plan select, no
 *   payment fields, no tenant-field values, and zero mutating
 *   (POST/PUT/PATCH) fetch calls.
 * - error (bonus): a 503 lands on the HEAD-identical error alert
 *   (role="alert", the resolved message) and does NOT navigate.
 */
import { render, screen, waitFor } from '@testing-library/react';

// TKT-350: the page lists `useRouter()` in callback dependency arrays;
// the App Router's instance is referentially stable in production, so a
// single module-level stable object is mocked (an inline factory broke
// render stability for pages.spec.tsx).
const mockRouter = { push: jest.fn() };
const mockSearch = 'slug=ggwp';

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

import TenantSettingsPage from './page';
import { tenantJourneyApi, JourneyApiError } from '@/lib/tenant-journey/api';

const getTenantMock = tenantJourneyApi.getTenant as jest.Mock;

const TENANT = {
  id: 't1',
  slug: 'ggwp',
  name: 'Venture Capital',
  plan: 'Free',
  status: 'active',
  schema_name: 'tenant_ggwp',
  industry: 'Venture Capital',
  timezone: 'America/New_York',
  currency: 'USD',
  website: 'https://ggwp.example.test',
  created_at: '2026-11-01T00:00:00Z',
  updated_at: '2026-11-11T00:00:00Z',
};

type FetchCall = [string, RequestInit | undefined];

const realFetch = global.fetch;
let fetchCalls: FetchCall[];

beforeEach(() => {
  getTenantMock.mockReset();
  mockRouter.push.mockClear();
  fetchCalls = [];
  global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
    fetchCalls.push([url, init]);
    return {
      ok: true,
      status: 200,
      json: async () => ({}),
    } as Response;
  }) as unknown as typeof fetch;
});

afterEach(() => {
  global.fetch = realFetch;
});

function mutatingFetchCalls() {
  return fetchCalls.filter(([, init]) => {
    const method = (init?.method ?? 'GET').toUpperCase();
    return method === 'POST' || method === 'PUT' || method === 'PATCH';
  });
}

describe('tenant settings page (TKT-351)', () => {
  it('live: a resolved getTenant renders the form and no interim copy', async () => {
    getTenantMock.mockResolvedValue(TENANT);
    render(<TenantSettingsPage />);

    const nameInput = (await screen.findByLabelText(
      'Organization name',
    )) as HTMLInputElement;
    expect(nameInput.value).toBe('Venture Capital');
    expect(nameInput.readOnly).toBe(true);
    const saveButton = screen.getByRole('button', {
      name: 'Save settings',
    }) as HTMLButtonElement;
    expect(saveButton.disabled).toBe(true);
    expect(screen.queryByText(/Tenant-admin data flows/)).toBeNull();
    expect(screen.queryByText(/ADR-041/)).toBeNull();
  });

  it('interim: a verified 401 renders the pinned interim state with no tenant data and no mutation', async () => {
    getTenantMock.mockRejectedValue(
      new JourneyApiError('invalid_or_expired', 'Authentication failed', 401),
    );
    render(<TenantSettingsPage />);

    expect(await screen.findByText('Slug: ggwp')).toBeTruthy();
    expect(screen.getByText(/Tenant-admin data flows/)).toBeTruthy();
    expect(screen.getByText(/ADR-041/)).toBeTruthy();

    // No Save control, no plan select, no payment fields.
    expect(screen.queryByRole('button', { name: /Save/i })).toBeNull();
    expect(screen.queryByRole('combobox')).toBeNull();
    expect(screen.queryByLabelText(/payment/i)).toBeNull();

    // No tenant-field values render.
    expect(screen.queryByDisplayValue('Venture Capital')).toBeNull();
    expect(screen.queryByDisplayValue('active')).toBeNull();

    // Recovery anchor to the accept page.
    const anchor = screen.getByRole('link', {
      name: 'Re-open the accept page',
    });
    expect(anchor.getAttribute('href')).toBe('/accept/invite');

    // Interim mode issues no mutation across the whole flow.
    await waitFor(() => expect(getTenantMock).toHaveBeenCalledTimes(1));
    expect(mutatingFetchCalls()).toHaveLength(0);
    expect(mockRouter.push).not.toHaveBeenCalled();
  });

  it('error: a 503 lands on the HEAD error alert with the message and does not navigate', async () => {
    getTenantMock.mockRejectedValue(
      new JourneyApiError('upstream_unavailable', 'Unavailable', 503),
    );
    render(<TenantSettingsPage />);

    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('Unavailable');
    expect(mockRouter.push).not.toHaveBeenCalled();
    expect(screen.queryByText(/Tenant-admin data flows/)).toBeNull();
    expect(screen.queryByText(/ADR-041/)).toBeNull();
  });
});
