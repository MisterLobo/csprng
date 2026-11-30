// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: spec files carry no app typings (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316g re-cut (ruling 3) — the tenant-onboard billing page is
 * read-only: it renders the operator-pinned plan from the getTenant
 * projection and carries no control that can re-select or re-confirm a
 * plan. Asserts: the plan renders as text; zero plan-mutating controls
 * render; no state-changing request is ever issued; the module source
 * carries no plan-selection machinery of any kind.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const mockRouter = { push: jest.fn() };
let mockSearch = '';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

import BillingPage from './page';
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
  website: '',
  schema_name: 'tenant_demo',
  created_at: '2026-11-05T00:00:00Z',
  updated_at: '2026-11-05T00:00:00Z',
  subscription_present: false,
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
  const fetchMock = jest.fn(async (url: string, init?: RequestInit) => {
    calls.push([url, init]);
    return jsonResponse(200, TENANT);
  });
  global.fetch = fetchMock as unknown as typeof fetch;
  return calls;
}

afterEach(() => {
  global.fetch = realFetch;
  jest.restoreAllMocks();
  mockSearch = '';
  mockRouter.push.mockClear();
});

describe('tenant-onboard billing (read-only, TKT-316g)', () => {
  it('renders the operator-pinned plan as text', async () => {
    installFetch();
    mockSearch = 'slug=demo-org';
    render(<BillingPage />);
    expect(await screen.findByText('Pro')).toBeTruthy();
    expect(screen.getAllByText(/read-only/i).length).toBeGreaterThan(0);
  });

  it('renders zero plan-mutating controls — exactly one Continue to Fees affordance (TKT-371 fold)', async () => {
    installFetch();
    mockSearch = 'slug=demo-org';
    const { container } = render(<BillingPage />);
    await screen.findByText('Pro');
    expect(container.querySelector('select')).toBeNull();
    expect(container.querySelector('input')).toBeNull();
    expect(container.querySelector('[type="radio"]')).toBeNull();
    expect(container.querySelector('[type="checkbox"]')).toBeNull();
    // TKT-371 fold (:88 inverted) — exactly one `button type="button"`,
    // wzBtnPrimary, data-testid="continue-step", label Continue to Fees.
    const continueStep = container.querySelector(
      '[data-testid="continue-step"]',
    );
    expect(container.querySelectorAll('button')).toHaveLength(1);
    expect(continueStep).not.toBeNull();
    expect(continueStep.tagName).toBe('BUTTON');
    expect(continueStep.getAttribute('type')).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    expect(continueStep.textContent).toBe('Continue to Fees');
    // TKT-371 fold (:89, VERBATIM) — Continue is a <button>, never an anchor.
    expect(container.querySelector('a')).toBeNull();
    expect(screen.queryByRole('combobox')).toBeNull();
    expect(screen.queryByRole('radio')).toBeNull();
    expect(screen.queryByRole('checkbox')).toBeNull();
    // TKT-371 fold (:93 inverted) — exactly one button, the Continue.
    const buttons = screen.getAllByRole('button');
    expect(buttons).toHaveLength(1);
    expect(buttons[0].textContent).toBe('Continue to Fees');
  });

  it('Continue to Fees pushes the pinned target with an encoded slug (TKT-371, push-only)', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    render(<BillingPage />);
    await screen.findByText('Pro');
    fireEvent.click(screen.getByTestId('continue-step'));
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/fees?slug=demo-org',
    );
    const mutations = calls.filter(
      ([, init]) => (init?.method ?? 'GET').toUpperCase() !== 'GET',
    );
    expect(mutations).toHaveLength(0);
  });

  it('issues no plan-mutating request of any kind', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    render(<BillingPage />);
    await screen.findByText('Pro');
    const mutations = calls.filter(
      ([, init]) => (init?.method ?? 'GET').toUpperCase() !== 'GET',
    );
    expect(mutations).toHaveLength(0);
  });

  it('module source carries no plan-selection machinery', () => {
    const source = readFileSync(join(__dirname, 'page.tsx'), 'utf8');
    // Needles are assembled so this spec file itself never carries them.
    const banned = [
      ['PLAN', '_OPTIONS'].join(''),
      ['patch', 'Tenant'].join(''),
      '<' + 'select',
      'on' + 'Change',
      '<' + 'option',
    ];
    for (const needle of banned) {
      expect(source).not.toContain(needle);
    }
    const roleNeedles = [
      new RegExp(['first', '_admin'].join(''), 'i'),
      new RegExp(['aud', 'ience'].join(''), 'i'),
    ];
    for (const needle of roleNeedles) {
      expect(source).not.toMatch(needle);
    }
  });

  it('fails closed with the honest error when the read fails (no fabricated plan)', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(503, {
        code: 'upstream_unavailable',
        message: 'Ops backend unreachable',
      }),
    ) as unknown as typeof fetch;
    mockSearch = 'slug=demo-org';
    render(<BillingPage />);
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.queryByText('Pro')).toBeNull();
  });
});
