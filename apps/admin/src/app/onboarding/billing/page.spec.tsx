// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316z — billing page spec. The rail renders the three classes
 * from plan_prices verified rows ONLY (the source seam is mocked at
 * the page boundary); no Stripe, no hardcoded amounts, no
 * Starter/Free. The fixture proves the full path: mount → load →
 * render from fixture rows → continue patches the wire plan_key.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';

let mockSearch = 'slug=acme';
const mockRouter = { push: jest.fn() };

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

const fixtureRows = (over) => ({
  verdict: 'verified',
  price_id: 'price_test',
  currency: 'usd',
  interval: 'month',
  created_at: '2026-11-19T00:00:00Z',
  ...over,
});

const FIXTURE = [
  fixtureRows({ plan_key: 'pro', unit_amount_minor: 4900, interval: 'month' }),
  fixtureRows({
    plan_key: 'scale',
    unit_amount_minor: 14900,
    interval: 'month',
  }),
  fixtureRows({
    plan_key: 'enterprise-monthly',
    unit_amount_minor: 49900,
    interval: 'month',
  }),
  fixtureRows({
    plan_key: 'enterprise-annual',
    unit_amount_minor: 499000,
    interval: 'year',
  }),
];

jest.mock('@/lib/plan-prices/source', () => ({
  loadPlanPrices: jest.fn(async () => FIXTURE),
}));

function jsonResponse(status, body) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  };
}

function installFetch() {
  const calls = [];
  const fetchMock = jest.fn(async (url, init) => {
    calls.push([url, init]);
    if (String(url).includes('/complete'))
      return jsonResponse(202, {
        id: 't1',
        slug: 'acme',
        status: 'provisioning',
      });
    if (init?.method === 'PATCH')
      return jsonResponse(200, {
        id: 't1',
        slug: 'acme',
        name: 'Acme',
        status: 'wizard_in_progress',
        plan: 'pro',
        schema_name: 'tenant_acme',
        created_at: '2026-11-19T00:00:00Z',
        updated_at: '2026-11-19T00:00:00Z',
      });
    // GET /v1/tenants/{slug} — prefill path; reply plan=scale so the
    // prefill select exercises the mapping branch.
    return jsonResponse(200, {
      id: 't1',
      slug: 'acme',
      name: 'Acme',
      status: 'wizard_in_progress',
      plan: 'scale',
      schema_name: 'tenant_acme',
      created_at: '2026-11-19T00:00:00Z',
      updated_at: '2026-11-19T00:00:00Z',
    });
  });
  global.fetch = fetchMock;
  return calls;
}

const realFetch = global.fetch;

beforeEach(() => {
  mockRouter.push.mockClear();
  mockSearch = 'slug=acme';
});

afterEach(() => {
  jest.restoreAllMocks();
  global.fetch = realFetch;
});

import BillingStep from './page';

describe('billing page (TKT-316z)', () => {
  it('renders the three classes with verified fixture amounts; no hardcoded mock-era prices', async () => {
    const calls = installFetch();
    const { container, findByText } = render(<BillingStep />);
    // Await the verified-row amount so the catalogue load has flushed.
    await findByText('$149.00');
    expect(container.textContent).toContain('Scale');
    expect(container.textContent).toContain('Pro');
    expect(container.textContent).toContain('Enterprise');
    expect(container.textContent).not.toContain('Starter');
    expect(container.textContent).not.toContain('Free');
    expect(container.textContent).not.toContain('$99');
    expect(container.textContent).not.toContain('$399');
    expect(container.textContent).not.toContain('Custom');

    // Verified fixture amounts render from the rows, not from constants.
    expect(
      container.querySelector('[data-unit-amount-minor="14900"]'),
    ).not.toBeNull();

    // No Stripe egress anywhere at render: zero calls to a Stripe host.
    const urls = calls.map(([url]) => String(url));
    expect(urls.some((u) => /stripe/i.test(u))).toBe(false);
  });

  it('prefills the saved plan class from the tenant record (scale)', async () => {
    installFetch();
    const { findByRole } = render(<BillingStep />);
    // plan='scale' from the stubbed GET — the Scale card is aria-pressed.
    const scaleCard = await findByRole('button', { name: /Scale/ });
    await waitFor(() =>
      expect(scaleCard.getAttribute('aria-pressed')).toBe('true'),
    );
  });

  it('continue patches the wire plan_key verbatim and routes to the contract step', async () => {
    const calls = installFetch();
    const { findByRole } = render(<BillingStep />);
    // Default selection is Pro (prefill flips it to Scale once loaded —
    // pick Scale explicitly so the assertion is deterministic).
    fireEvent.click(await findByRole('button', { name: /Scale/ }));
    fireEvent.click(
      await findByRole('button', { name: /Continue to Contract/ }),
    );

    await screen.findByRole('button', { name: /Continue to Contract/ });

    const patch = calls.find(([, init]) => init?.method === 'PATCH');
    expect(patch).toBeTruthy();
    const body = JSON.parse(String(patch[1].body));
    expect(body.plan).toBe('scale');

    expect(mockRouter.push).toHaveBeenCalledWith(
      '/onboarding/contract?slug=acme',
    );
  });
});
