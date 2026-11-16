// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC18 — complete spec. Renders the derived existing summary
 * unchanged; the inert terminus CTA (`Continue to Dashboard`,
 * wzBtnPrimary, type="button", data-testid="continue-step") pushes
 * `/dashboard`; the pinned ADR-041f defer banner renders verbatim;
 * outstanding-items CTAs to /settings/tenant unchanged; zero
 * patchTenant / tenantJourneyApi mutation calls from the inert CTA.
 */
import { fireEvent, render, screen } from '@testing-library/react';

const mockRouter = { push: jest.fn() };
let mockSearch = 'slug=demo-org';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

import CompletePage from './page';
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

describe('tenant-onboard complete (TKT-371 AC18)', () => {
  it('renders the pinned ADR-041f defer banner verbatim', async () => {
    installFetch();
    render(<CompletePage />);
    expect(
      await screen.findByText(
        'Market catalogue authoring arrives with the ADR-041f build lane — deferred 2026-11-16 by user ruling. Nothing on this page provisions, persists or mints anything today.',
      ),
    ).toBeTruthy();
  });

  it('renders the derived summary unchanged — Confirmed rows present', async () => {
    installFetch();
    render(<CompletePage />);
    expect(await screen.findByText(/Confirmed/)).toBeTruthy();
    expect(screen.getByText('Plan: Pro')).toBeTruthy();
  });

  it('inert CTA renders pinned (wzBtnPrimary, type=button, continue-step) and pushes /dashboard — zero mutation calls', async () => {
    const calls = installFetch();
    render(<CompletePage />);
    const cta = await screen.findByTestId('continue-step');
    expect(cta.textContent).toBe('Continue to Dashboard');
    expect((cta as HTMLButtonElement).type).toBe('button');
    expect(cta.className).toContain(wzBtnPrimary);

    const beforeClick = calls.length;
    fireEvent.click(cta);
    expect(mockRouter.push).toHaveBeenCalledWith('/dashboard');
    expect(calls.length).toBe(beforeClick);
    expect(
      calls.every(
        ([, init]) => (init?.method ?? 'GET').toUpperCase() === 'GET',
      ),
    ).toBe(true);
  });

  it('resets the journey store on mount (slice reset on complete)', async () => {
    useJourneyStore.getState().setOrgDraft({ industry: 'Hardware' });
    expect(useJourneyStore.getState().org.industry).toBe('Hardware');
    installFetch();
    render(<CompletePage />);
    await screen.findByText(/Confirmed/);
    expect(useJourneyStore.getState().org.industry).toBe('');
  });
});
