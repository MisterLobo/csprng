// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC18 — complete spec. Renders the derived existing summary
 * unchanged; outstanding-items CTAs to /settings/tenant unchanged; the
 * defer banner renders verbatim.
 *
 * TKT-316o truing (2026-11-16 amendment, scope widened): the terminus
 * CTA (`Continue to Dashboard`, wzBtnPrimary, type="button",
 * data-testid="continue-step") now wires the /complete rotation seam —
 * one POST to `/v1/tenants/{slug}/complete` same-origin; on success the
 * page pushes `/dashboard`; on ANY failure the page renders the one
 * generic denial and never pushes or claims completion. The TKT-371
 * inert-CTA pin ("zero mutation calls") is superseded by the amendment
 * and is trued here, not deleted.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';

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

function installFetch(opts: { failComplete?: boolean } = {}) {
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
    if (url.endsWith('/complete') && opts.failComplete === true) {
      return jsonResponse(500, {
        code: 'upstream_unavailable',
        message: 'backend unreachable',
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
        'Market catalog authoring arrives with the ADR-041f build lane — deferred 2026-11-16 by user ruling. Nothing on this page provisions, persists or mints anything today.',
      ),
    ).toBeTruthy();
  });

  it('renders the derived summary unchanged — Confirmed rows present', async () => {
    installFetch();
    render(<CompletePage />);
    expect(await screen.findByText(/Confirmed/)).toBeTruthy();
    expect(screen.getByText('Plan: Pro')).toBeTruthy();
  });

  it('CTA wires the /complete rotation seam: one POST, push /dashboard on success (TKT-316o)', async () => {
    const calls = installFetch();
    render(<CompletePage />);
    const cta = await screen.findByTestId('continue-step');
    expect(cta.textContent).toBe('Continue to Dashboard');
    expect((cta as HTMLButtonElement).type).toBe('button');
    expect(cta.className).toContain(wzBtnPrimary);

    fireEvent.click(cta);

    await waitFor(() =>
      expect(mockRouter.push).toHaveBeenCalledWith('/dashboard'),
    );
    const completePosts = calls.filter(([url]) => url.endsWith('/complete'));
    expect(completePosts).toHaveLength(1);
    expect((completePosts[0][1]?.method ?? 'GET').toUpperCase()).toBe('POST');
  });

  it('CTA rotation failure renders the one generic denial and never pushes /dashboard (TKT-316o)', async () => {
    installFetch({ failComplete: true });
    render(<CompletePage />);
    const cta = await screen.findByTestId('continue-step');

    fireEvent.click(cta);

    expect(
      await screen.findByText(
        'Unable to complete onboarding right now. Please try again.',
      ),
    ).toBeTruthy();
    expect(mockRouter.push).not.toHaveBeenCalledWith('/dashboard');
  });

  it('resets the journey store on mount (slice reset on complete)', async () => {
    useJourneyStore.getState().setOrgDraft({ industry: 'Hardware' });
    expect(useJourneyStore.getState().org.industry).toBe('Hardware');
    installFetch();
    render(<CompletePage />);
    await screen.findByText(/Confirmed/);
    expect(useJourneyStore.getState().org.industry).toBe('');
  });

  // TKT-382 — a reachable widened payment state must render as a labeled state
  // with a payment affordance, never as a raw status-only diagnostic, and must
  // not fabricate a paid-at timestamp (the wire carries none).
  it('renders a widened payment state as a labeled state with a payment affordance', async () => {
    global.fetch = jest.fn(async (url: string) => {
      if (url.endsWith('/status')) {
        return jsonResponse(200, {
          id: 'tenant-1',
          slug: 'demo-org',
          status: 'waiting_for_payment',
          steps: [],
        });
      }
      return jsonResponse(200, { ...TENANT, status: 'waiting_for_payment' });
    }) as unknown as typeof fetch;
    render(<CompletePage />);
    expect(
      (await screen.findAllByText(/Waiting for payment/)).length,
    ).toBeGreaterThan(0);
    expect(screen.getByText(/Payment is still required/)).toBeTruthy();
    const link = screen.getByRole('link', {
      name: /Add or update a payment method/i,
    });
    expect(link.getAttribute('href')).toBe(
      '/tenant-onboard/payment?slug=demo-org',
    );
    const body = document.body.textContent ?? '';
    expect(body).not.toContain('status: waiting_for_payment');
    expect(body.toLowerCase()).not.toContain('paid at');
  });
});
