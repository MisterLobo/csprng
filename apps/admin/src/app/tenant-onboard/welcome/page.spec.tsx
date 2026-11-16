// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC1 — welcome spec. The entry-step affordance renders
 * unconditionally (before load resolves, and in the missing-slug error
 * state): `Continue to Payment`, wzBtnPrimary, type="button",
 * data-testid="continue-step"; push-only; zero API calls from the
 * affordance (the page's own load-time reads only).
 */
import { fireEvent, render, screen } from '@testing-library/react';

const mockRouter = { push: jest.fn() };
let mockSearch = 'slug=demo-org';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

import WelcomePage from './page';
import { useJourneyStore } from '@/lib/journey-store';
import { wzBtnPrimary } from '@/app/onboarding/wizard-ui';

const TENANT = {
  id: 'tenant-1',
  slug: 'demo-org',
  name: 'Demo Org',
  status: 'provisioning',
  plan: 'Pro',
  industry: 'Education',
  timezone: 'America/New_York',
  currency: 'USD',
  website: 'https://demo.example.test',
  schema_name: 'tenant_demo',
  created_at: '2026-11-05T00:00:00Z',
  updated_at: '2026-11-05T00:00:00Z',
};

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const realFetch = global.fetch;

function installFetch() {
  const calls: Array<[string, RequestInit | undefined]> = [];
  global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
    calls.push([url, init]);
    if (url.endsWith('/status')) {
      return jsonResponse(200, {
        id: 'tenant-1',
        slug: 'demo-org',
        status: 'provisioning',
        steps: [],
      });
    }
    return jsonResponse(200, TENANT);
  }) as unknown as typeof fetch;
  return calls;
}

beforeEach(() => {
  mockRouter.push.mockClear();
  useJourneyStore.getState().resetWorkspace();
  mockSearch = 'slug=demo-org';
});

afterEach(() => {
  global.fetch = realFetch;
  jest.restoreAllMocks();
});

describe('tenant-onboard welcome (TKT-371 AC1)', () => {
  it('renders Continue to Payment unconditionally — before load resolves', () => {
    installFetch();
    render(<WelcomePage />);
    const continueStep = screen.getByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Payment');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
  });

  it('renders Continue to Payment in the missing-slug error state', async () => {
    installFetch();
    mockSearch = '';
    render(<WelcomePage />);
    expect(await screen.findByText(/Missing tenant slug/)).toBeTruthy();
    expect(screen.getByTestId('continue-step').textContent).toBe(
      'Continue to Payment',
    );
  });

  it('clicking Continue to Payment pushes the pinned target — push-only, zero API calls from the affordance', async () => {
    const calls = installFetch();
    render(<WelcomePage />);
    // Let the load-time reads settle (tenant + status GETs only).
    await screen.findByText(/status: provisioning/);
    const beforeClick = calls.length;
    fireEvent.click(screen.getByTestId('continue-step'));
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/payment?slug=demo-org',
    );
    // The click itself performs no read and no write.
    expect(calls.length).toBe(beforeClick);
    expect(
      calls.every(
        ([, init]) => (init?.method ?? 'GET').toUpperCase() === 'GET',
      ),
    ).toBe(true);
  });
});
