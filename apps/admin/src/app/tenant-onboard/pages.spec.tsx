// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316a Slice A page specs. The real frozen client is exercised
 * through a stubbed fetch: no network, no wall clock. Assertions
 * cover slug-missing errors, tenant-to-form mapping, the TKT-353
 * read-only posture (PATCH never fires), invitation create, the
 * honest backend-absent error, the honest backend-absent error, the
 * locked identifier, and the roster stub note.
 */
import { fireEvent, render, screen } from '@testing-library/react';

let mockSearch = '';
// TKT-350: the pages call `useRouter` for the 401 → /accept/invite
// redirect. A single stable router object: the App Router's instance is
// referentially stable in production, and the pages list it in their
// `useCallback` dependency arrays.
const mockRouter = { push: jest.fn() };

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

import WelcomePage from './welcome/page';
import OrganizationPage from './organization/page';
import TeamPage from './team/page';
import BillingPage from './billing/page';
import SettingsPage from './settings/page';
import CompletePage from './complete/page';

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

type Handler = (
  url: string,
  init?: RequestInit,
) => Response | Promise<Response>;

function installFetch(handler: Handler) {
  const calls: Array<[string, RequestInit | undefined]> = [];
  const fetchMock = jest.fn(async (url: string, init?: RequestInit) => {
    calls.push([url, init]);
    return handler(url, init);
  });
  global.fetch = fetchMock as unknown as typeof fetch;
  return calls;
}

const realFetch = global.fetch;

afterEach(() => {
  global.fetch = realFetch;
  jest.restoreAllMocks();
  mockSearch = '';
});

describe('tenant-onboard pages (TKT-316a)', () => {
  it('welcome renders the honest error when the slug is missing', async () => {
    installFetch(() => jsonResponse(200, TENANT));
    render(<WelcomePage />);
    expect(await screen.findByText(/Missing tenant slug/)).toBeTruthy();
  });

  it('organization maps the tenant to the form, locks the identifier, and renders preconfigured fields read-only', async () => {
    const calls = installFetch((url, init) => {
      if (init?.method === 'PATCH') return jsonResponse(200, TENANT);
      return jsonResponse(200, TENANT);
    });
    mockSearch = 'slug=demo-org';
    render(<OrganizationPage />);
    const nameInput = (await screen.findByLabelText(
      'Organization name',
    )) as HTMLInputElement;
    expect(nameInput.value).toBe('Demo Org');
    expect(nameInput.readOnly).toBe(true);
    expect(
      (screen.getByLabelText('Industry') as HTMLInputElement).readOnly,
    ).toBe(true);
    const slugInput = screen.getByLabelText(/Tenant slug/) as HTMLInputElement;
    expect(slugInput.value).toBe('demo-org');
    expect(slugInput.readOnly).toBe(true);
    const saveButton = screen.getByRole('button', {
      name: /Save organization/,
    }) as HTMLButtonElement;
    expect(saveButton.disabled).toBe(true);
    fireEvent.click(saveButton);
    expect(calls.some(([, init]) => init?.method === 'PATCH')).toBe(false);
  });

  it('billing disables the plan select and renders no card inputs', async () => {
    const calls = installFetch(() => jsonResponse(200, TENANT));
    mockSearch = 'slug=demo-org';
    const { container } = render(<BillingPage />);
    const select = (await screen.findByLabelText('Plan')) as HTMLSelectElement;
    expect(select.value).toBe('Pro');
    expect(select.disabled).toBe(true);
    expect(container.querySelector('input')).toBeNull();
    const saveButton = screen.getByRole('button', {
      name: /Save plan/,
    }) as HTMLButtonElement;
    expect(saveButton.disabled).toBe(true);
    fireEvent.click(saveButton);
    expect(calls.some(([, init]) => init?.method === 'PATCH')).toBe(false);
  });

  it('settings renders timezone, currency, and website read-only', async () => {
    const calls = installFetch(() => jsonResponse(200, TENANT));
    mockSearch = 'slug=demo-org';
    render(<SettingsPage />);
    const timezoneInput = (await screen.findByLabelText(
      'Timezone',
    )) as HTMLInputElement;
    expect(timezoneInput.readOnly).toBe(true);
    expect(
      (screen.getByLabelText('Currency') as HTMLInputElement).readOnly,
    ).toBe(true);
    expect(
      (screen.getByLabelText('Website') as HTMLInputElement).readOnly,
    ).toBe(true);
    const saveButton = screen.getByRole('button', {
      name: /Save settings/,
    }) as HTMLButtonElement;
    expect(saveButton.disabled).toBe(true);
    fireEvent.click(saveButton);
    expect(calls.some(([, init]) => init?.method === 'PATCH')).toBe(false);
  });

  it('team lists invitations, shows the roster stub note, and creates an invitation', async () => {
    installFetch((url, init) => {
      if (url.includes('/invitations') && init?.method === 'POST') {
        return jsonResponse(201, {
          invitation: {
            id: 'inv-1',
            email: 'teammate@demo.test',
            role: 'b2.org_member',
            status: 'pending',
            expires_at: '2026-11-12T00:00:00Z',
            created_at: '2026-11-05T00:00:00Z',
          },
        });
      }
      return jsonResponse(200, {
        invitations: [
          {
            id: 'inv-0',
            email: 'existing@demo.test',
            role: 'b2.org_admin',
            status: 'accepted',
            expires_at: '2026-11-12T00:00:00Z',
            created_at: '2026-11-05T00:00:00Z',
          },
        ],
      });
    });
    mockSearch = 'slug=demo-org';
    render(<TeamPage />);
    expect(await screen.findByText(/roster unavailable/i)).toBeTruthy();
    expect(screen.getByText('existing@demo.test')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Invitee email'), {
      target: { value: 'teammate@demo.test' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Send invitation/ }));
    expect(await screen.findByText('teammate@demo.test')).toBeTruthy();
  });

  it('complete derives the summary and links outstanding items to tenant settings', async () => {
    installFetch((url) => {
      if (url.endsWith('/status')) {
        return jsonResponse(200, {
          id: 'tenant-1',
          slug: 'demo-org',
          status: 'provisioning',
          steps: [],
        });
      }
      return jsonResponse(200, { ...TENANT, website: '' });
    });
    mockSearch = 'slug=demo-org';
    render(<CompletePage />);
    expect(await screen.findByText(/Confirmed/)).toBeTruthy();
    const link = screen.getByRole('link', {
      name: /add it in tenant settings/i,
    });
    expect(link.getAttribute('href')).toBe('/settings/tenant?slug=demo-org');
  });

  it('renders the honest backend-absent error instead of fabricated success', async () => {
    installFetch(() =>
      jsonResponse(503, {
        code: 'upstream_unavailable',
        message: 'Ops backend unreachable',
      }),
    );
    mockSearch = 'slug=demo-org';
    render(<WelcomePage />);
    expect(await screen.findByText('Ops backend unreachable')).toBeTruthy();
    expect(screen.queryByText(/Demo Org/)).toBeNull();
  });
});
