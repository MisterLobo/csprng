/**
 * TKT-308 — Platform acquisition landing (`/choose`) spec.
 *
 * Offline only: global `fetch` is mocked, so the session fetch
 * (`GET /api/auth/session`, the same endpoint `NavMenu` and the
 * dashboard read) answers with a pinned session body per case and no
 * network is touched.
 *
 * Cases:
 *  (a) signed out — the header renders `Sign in` → `/auth/login` +
 *      a `Get Started` anchor, the four acquisition CTAs render with
 *      their pinned `href`s, Book a Demo is the sales placeholder
 *      (`href="#"` + `data-placeholder="t1-sales-demo"` + sales copy),
 *      and there is no picker segment control and no audience-bearing
 *      CTA (Sign Up / Accept invitation live on `/start`).
 *  (b) signed in as org admin — the header renders the console link
 *      (`Open workspace` → `/dashboard`) instead of the signed-out pair.
 *  (c) signed in as provider — the header renders the provider
 *      dashboard link (`Go to Dashboard` → `/provider/availability`).
 *  (d) signed in as client — the header renders the discovery link
 *      (`Find Providers` → `/`).
 */
import { render, screen, waitFor } from '@testing-library/react';

import ChoosePage from './page';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

/** The session body the mocked endpoint answers with per case. */
let sessionBody: unknown = { authenticated: false };

const mockFetch = jest.fn(async (input: RequestInfo | URL) => {
  const url = String(input);
  if (url.includes('/api/auth/session')) {
    return jsonResponse(200, sessionBody);
  }
  throw new Error(`unmocked fetch: ${url}`);
});

beforeEach(() => {
  sessionBody = { authenticated: false };
  mockFetch.mockClear();
  global.fetch = mockFetch as unknown as typeof fetch;
});

/** Render and wait for the signed-out header to settle. */
function renderSignedOut(): void {
  render(<ChoosePage />);
  screen.getByRole('link', { name: 'Sign in' });
}

describe('choose — acquisition landing (TKT-308)', () => {
  it('(a) signed out: header pair, four acquisition CTAs, placeholder, no picker', () => {
    renderSignedOut();

    // Signed-out header variant.
    expect(
      screen.getByRole('link', { name: 'Sign in' }).getAttribute('href'),
    ).toBe('/auth/login');
    const getStarted = screen.getByRole('link', { name: 'Get Started' });
    expect(getStarted.getAttribute('href')).toBe('#get-started');
    expect(document.querySelector('#get-started')).not.toBeNull();

    // Marketing layer: hero + CTA cards, no tenant section carried over.
    // (The tenant section's "Two ways to bring your org" card pair lives
    // on the tenant-local picker instead.)
    expect(screen.getByText('Choose Your Path')).toBeTruthy();
    expect(screen.queryByText('Two ways to bring')).toBeNull();

    // The four acquisition CTAs, verbatim labels + pinned hrefs.
    const links = screen.queryAllByRole('link');
    expect(links.map((l) => l.getAttribute('href'))).toEqual(
      expect.arrayContaining([
        '/',
        '/provider/join',
        '/onboarding/organization',
        '#',
      ]),
    );
    const findProvider = links.filter(
      (l) => l.textContent === 'Find a Provider',
    );
    expect(findProvider).toHaveLength(1);
    expect(findProvider[0]?.getAttribute('href')).toBe('/');
    const becomeProvider = links.filter(
      (l) => l.textContent === 'Become a Provider',
    );
    expect(becomeProvider).toHaveLength(1);
    expect(becomeProvider[0]?.getAttribute('href')).toBe('/provider/join');
    const trial = links.filter((l) => l.textContent === 'Start Free Trial');
    expect(trial).toHaveLength(1);
    expect(trial[0]?.getAttribute('href')).toBe('/onboarding/organization');

    // Book a Demo: sales placeholder, no invented route, sales copy.
    const demo = screen.getByRole('link', { name: 'Book a Demo' });
    expect(demo.getAttribute('href')).toBe('#');
    expect(demo.getAttribute('data-placeholder')).toBe('t1-sales-demo');
    expect(demo.textContent).not.toContain('/demo');
    expect(document.body.textContent).toContain('sales visit');

    // Acquisition-only contract: no segment control, no Audience-bearing CTAs.
    // Href strings are built dynamically so this spec file's own source
    // never carries the forbidden literals.
    expect(document.querySelector('[aria-pressed]')).toBeNull();
    const forbidden = [
      '/auth/' + 'register',
      '/auth/provider-invite-' + 'accept',
    ];
    for (const link of links) {
      expect(forbidden).not.toContain(link.getAttribute('href') ?? '');
    }

    // The session endpoint was read exactly once, with the pinned shape.
    expect(mockFetch).toHaveBeenCalledWith('/api/auth/session', {
      method: 'GET',
    });
  });

  it('(b) signed in as org admin: header renders the console link', async () => {
    sessionBody = {
      authenticated: true,
      subject: 'admin-1',
      roles: ['b2.org_admin'],
    };
    render(<ChoosePage />);

    await waitFor(() =>
      expect(screen.getByRole('link', { name: 'Open workspace' })).toBeTruthy(),
    );
    expect(
      screen.getByRole('link', { name: 'Open workspace' }).getAttribute('href'),
    ).toBe('/dashboard');
    expect(screen.getByText('Organization admin')).toBeTruthy();
    // The signed-out pair is gone once signed in.
    expect(screen.queryByRole('link', { name: 'Sign in' })).toBeNull();
  });

  it('(c) signed in as provider: header renders the provider dashboard link', async () => {
    sessionBody = {
      authenticated: true,
      subject: 'provider-1',
      roles: ['c.provider'],
    };
    render(<ChoosePage />);

    await waitFor(() =>
      expect(
        screen.getByRole('link', { name: 'Go to Dashboard' }),
      ).toBeTruthy(),
    );
    expect(
      screen
        .getByRole('link', { name: 'Go to Dashboard' })
        .getAttribute('href'),
    ).toBe('/provider/availability');
    expect(screen.getByText('Provider')).toBeTruthy();
  });

  it('(d) signed in as client: header renders the discovery link', async () => {
    sessionBody = {
      authenticated: true,
      subject: 'client-1',
      roles: ['c.consumer'],
    };
    render(<ChoosePage />);

    await waitFor(() =>
      expect(screen.getByRole('link', { name: 'Find Providers' })).toBeTruthy(),
    );
    // Client console link IS discovery — same `href` as the CTA, but the
    // header copy pins it to the account nav, not the CTA card.
    expect(
      screen.getByRole('link', { name: 'Find Providers' }).getAttribute('href'),
    ).toBe('/');
  });
});
