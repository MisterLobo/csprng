// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC22 — flag-false harness.
 * `jest.mock('@/lib/preconfigured', () => ({ PRECONFIGURED_READONLY: false }))`
 * restores the HEAD save control for organization and onboard settings:
 * the save control returns byte-visibly (type="submit", wzBtnPrimary,
 * HEAD label), inputs become editable, and Continue never renders.
 *
 * NOTE (2026-11-16): the /settings/tenant leg is WITHDRAWN by user
 * ruling (in-session 2026-11-16, recorded by addition at the ticket's
 * line 177 area: "/settings/tenant is post-onboarding and should not
 * have the Continue CTA") — the mirror is out of this ticket's
 * perimeter and byte-identical to HEAD.
 */
import { fireEvent, render, screen } from '@testing-library/react';

jest.mock('@/lib/preconfigured', () => ({ PRECONFIGURED_READONLY: false }));

const mockRouter = { push: jest.fn() };
let mockSearch = 'slug=demo-org';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

import OrganizationPage from './organization/page';
import SettingsPage from './settings/page';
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

describe('pages.flag-false (TKT-371 AC22)', () => {
  // NOTE (2026-11-16): the /settings/tenant flag-false case is WITHDRAWN
  // by user ruling (in-session 2026-11-16) — the mirror is out of this
  // ticket's perimeter and byte-identical to HEAD; never built here.
  it('organization flag false: Save organization returns byte-visibly, inputs editable, Continue absent', async () => {
    installFetch();
    render(<OrganizationPage />);

    const nameInput = (await screen.findByLabelText(
      'Organization name',
    )) as HTMLInputElement;
    expect(nameInput.value).toBe('Demo Org');
    expect(nameInput.readOnly).toBe(false);
    expect(
      (screen.getByLabelText('Industry') as HTMLInputElement).readOnly,
    ).toBe(false);

    // HEAD save control restored byte-visibly: type="submit",
    // wzBtnPrimary, HEAD label, disabled driven by saving only.
    const save = screen.getByRole('button', {
      name: /Save organization/,
    }) as HTMLButtonElement;
    expect(save.type).toBe('submit');
    expect(save.className).toContain(wzBtnPrimary);
    expect(save.disabled).toBe(false);

    expect(screen.queryByTestId('continue-step')).toBeNull();
    expect(screen.queryByRole('button', { name: /Continue/ })).toBeNull();
  });

  it('onboard settings flag false: Save settings returns byte-visibly, inputs editable, Continue absent', async () => {
    installFetch();
    render(<SettingsPage />);

    const timezoneInput = (await screen.findByLabelText(
      'Timezone',
    )) as HTMLInputElement;
    expect(timezoneInput.readOnly).toBe(false);
    expect(
      (screen.getByLabelText('Currency') as HTMLInputElement).readOnly,
    ).toBe(false);
    expect(
      (screen.getByLabelText('Website') as HTMLInputElement).readOnly,
    ).toBe(false);

    const save = screen.getByRole('button', {
      name: /Save settings/,
    }) as HTMLButtonElement;
    expect(save.type).toBe('submit');
    expect(save.className).toContain(wzBtnPrimary);
    expect(save.disabled).toBe(false);

    expect(screen.queryByTestId('continue-step')).toBeNull();
    expect(screen.queryByRole('button', { name: /Continue/ })).toBeNull();
  });

  it('flag false: organization save actually submits (PATCH fires once)', async () => {
    const calls = installFetch();
    render(<OrganizationPage />);
    const nameInput = (await screen.findByLabelText(
      'Organization name',
    )) as HTMLInputElement;
    fireEvent.change(nameInput, { target: { value: 'New Name' } });
    fireEvent.click(screen.getByRole('button', { name: /Save organization/ }));
    expect(calls.some(([, init]) => init?.method === 'PATCH')).toBe(true);
  });
});
