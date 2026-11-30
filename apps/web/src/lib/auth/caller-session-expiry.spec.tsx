/**
 * TKT-416d / AC15 — the four production session callers.
 *
 * Hermetic: every HTTP interaction is a recorded fetch fake; no Gateway,
 * Core, cookie or browser storage is touched. Each caller must route its
 * session read through `fetchProtectedSession`, so an expiry-caused 401
 * reaches the named single-flight rotation through the BFF and the caller
 * rehydrates. A 403 and a non-expiry 401 must start no refresh at all.
 */
import { cleanup, render, waitFor } from '@testing-library/react';

import { NavMenu } from '@/components/NavMenu';
import StartPage from '@/app/start/page';
import { AcquisitionCtas } from '@/app/choose/acquisition-ctas';
import VerificationPage from '@/app/dashboard/verification/page';

const mockPush = jest.fn();
const mockRefresh = jest.fn();
jest.mock('next/navigation', () => ({
  usePathname: () => '/',
  useRouter: () => ({ push: mockPush, refresh: mockRefresh }),
}));

jest.mock('next/link', () => ({
  __esModule: true,
  default: (props: React.AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a {...props} />
  ),
}));

jest.mock('@/components/ThemeToggle', () => ({
  ThemeToggle: () => <button type="button">Theme</button>,
}));

jest.mock('@/components/QueryProvider', () => ({
  resetBrowserQueryClient: jest.fn(),
}));

jest.mock('@/app/start/tenant-picker', () => ({
  TenantPicker: () => <div>Tenant picker</div>,
}));

jest.mock('@/components/verification/VerificationInbox', () => ({
  VerificationInbox: () => <div>Verification inbox</div>,
}));

jest.mock('@/lib/token-store', () => {
  const state = { token: null as string | null };
  return {
    __state: state,
    getCachedToken: () => state.token,
    setCachedToken: (token: string | null) => {
      state.token = token;
    },
  };
});
import * as tokenStore from '@/lib/token-store';

const tokenState = (
  tokenStore as unknown as { __state: { token: string | null } }
).__state;

type Surface = 'nav_menu' | 'start_page' | 'acquisition_ctas' | 'verification';

const SURFACES: Surface[] = [
  'nav_menu',
  'start_page',
  'acquisition_ctas',
  'verification',
];

const SIGNED_IN: Record<Surface, string> = {
  nav_menu: 'Dashboard',
  start_page: 'Signed in as',
  acquisition_ctas: 'Signed in as',
  verification: 'Signed in as',
};

const SIGNED_OUT: Record<Surface, string> = {
  nav_menu: 'Sign in',
  start_page: 'Sign in',
  acquisition_ctas: 'Sign in',
  verification: 'Authentication required',
};

const EXPIRY_BODY = { code: 'access_token_expired' };
const SESSION_BODY = {
  authenticated: true,
  subject: 'sub-1',
  roles: ['b2.org_admin'],
  token: 'must-not-be-echoed',
};

interface FetchCall {
  url: string;
  method: string;
}

function jsonResponse(body: unknown, status: number): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

function renderSurface(surface: Surface): HTMLElement {
  switch (surface) {
    case 'nav_menu':
      return render(<NavMenu />).container;
    case 'start_page':
      return render(<StartPage />).container;
    case 'acquisition_ctas':
      return render(<AcquisitionCtas />).container;
    case 'verification':
      return render(<VerificationPage />).container;
  }
}

function refreshCalls(calls: FetchCall[]): FetchCall[] {
  return calls.filter((c) => c.url === '/api/auth/refresh');
}

function sessionGets(calls: FetchCall[]): FetchCall[] {
  return calls.filter(
    (c) => c.url === '/api/auth/session' && c.method === 'GET',
  );
}

const holder = globalThis as { fetch?: typeof fetch };
let originalFetch: typeof fetch | undefined;
let calls: FetchCall[];
let sessionReads: number;
let firstSessionStatus: number;
let firstSessionBody: unknown;

beforeEach(() => {
  originalFetch = holder.fetch;
  calls = [];
  sessionReads = 0;
  firstSessionStatus = 401;
  firstSessionBody = EXPIRY_BODY;
  tokenState.token = null;
  holder.fetch = jest.fn(
    async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      const url = String(input);
      const method = (init?.method ?? 'GET').toUpperCase();
      calls.push({ url, method });
      if (url === '/api/auth/session' && method === 'GET') {
        if (sessionReads === 0) {
          sessionReads += 1;
          return jsonResponse(firstSessionBody, firstSessionStatus);
        }
        return jsonResponse(SESSION_BODY, 200);
      }
      if (url === '/api/auth/refresh' && method === 'POST') {
        return jsonResponse({ rotated: true }, 200);
      }
      if (url === '/api/auth/session' && method === 'DELETE') {
        return jsonResponse({ cleared: true }, 200);
      }
      throw new Error(`unexpected fetch: ${method} ${url}`);
    },
  );
});

afterEach(() => {
  cleanup();
  holder.fetch = originalFetch;
});

async function assertExpiryRotatesAndRehydrates(
  surface: Surface,
): Promise<void> {
  const container = renderSurface(surface);
  await waitFor(() => {
    expect(container.textContent).toContain(SIGNED_IN[surface]);
  });
  expect(refreshCalls(calls)).toHaveLength(1);
  expect(refreshCalls(calls)[0]?.method).toBe('POST');
  expect(sessionGets(calls).length).toBeGreaterThanOrEqual(2);
  expect(calls.some((c) => c.method === 'DELETE')).toBe(false);
}

async function assertNoRefresh(surface: Surface): Promise<void> {
  const container = renderSurface(surface);
  await waitFor(() => {
    expect(container.textContent).toContain(SIGNED_OUT[surface]);
  });
  expect(sessionGets(calls)).toHaveLength(1);
  expect(refreshCalls(calls)).toHaveLength(0);
}

it('nav_menu_expiry_triggers_single_flight', async () => {
  await assertExpiryRotatesAndRehydrates('nav_menu');
});

it('start_page_expiry_triggers_single_flight', async () => {
  await assertExpiryRotatesAndRehydrates('start_page');
});

it('acquisition_ctas_expiry_triggers_single_flight', async () => {
  await assertExpiryRotatesAndRehydrates('acquisition_ctas');
});

it('verification_page_expiry_triggers_single_flight', async () => {
  await assertExpiryRotatesAndRehydrates('verification');
});

it.each(SURFACES)('%s: 403 starts no refresh', async (surface) => {
  firstSessionStatus = 403;
  firstSessionBody = { code: 'forbidden' };
  await assertNoRefresh(surface);
});

it.each(SURFACES)('%s: non-expiry 401 starts no refresh', async (surface) => {
  firstSessionStatus = 401;
  firstSessionBody = { code: 'invalid_credentials' };
  await assertNoRefresh(surface);
});
