/**
 * TKT-308 — Tenant-local audience picker (`/start`) spec.
 *
 * Offline only: global `fetch` is mocked, so the session fetch
 * (`GET /api/auth/session`) answers with a pinned session body per case
 * and no network is touched. The tenant identity resolves from the
 * Host (`window.location.hostname` — `localhost` in jsdom) inside the
 * page's effect; the page returns `null` until then, so every case
 * waits for the picker to appear before asserting.
 *
 * Cases:
 *  (a) default segment is Consumer — `aria-pressed="true"` on Consumer
 *      only, with the Consumer CTAs (`Find a Provider` → `/`,
 *      `Sign Up` → `/auth/register`); signed-out header renders
 *      `Sign in` → `/auth/login` + `Get Started` anchor.
 *  (b) switching to Provider swaps the card + CTAs (`Become a Provider`
 *      → `/provider/join`, `Accept invitation` →
 *      `/auth/provider-invite-accept`) and `aria-pressed` follows;
 *      exactly one segment stays pressed at a time.
 *  (c) switching to Org swaps the card + CTAs (`Start Free Trial` →
 *      `/onboarding/organization`, Book a Demo sales placeholder —
 *      `href="#"` + `data-placeholder="t1-sales-demo"`).
 *  (d) signed-in header — an org admin sees the console link
 *      (`Open workspace` → `/dashboard`) instead of the signed-out pair.
 */
import { render, screen, waitFor, fireEvent } from '@testing-library/react';

import StartPage from './page';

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

async function renderWithPicker(): Promise<void> {
  render(<StartPage />);
  // The tenant guard returns null until the Host effect runs.
  await screen.findByRole('button', { name: 'Consumer' });
}

function pressedButtons(): string[] {
  return screen
    .queryAllByRole('button')
    .filter((b) => b.getAttribute('aria-pressed') === 'true')
    .map((b) => b.textContent ?? '');
}

describe('start — tenant-local picker (TKT-308)', () => {
  it('(a) default segment is Consumer with Consumer CTAs + signed-out header', async () => {
    await renderWithPicker();

    // Segmented picker: exactly one pressed, and it is Consumer.
    expect(pressedButtons()).toEqual(['Consumer']);
    expect(
      screen
        .getByRole('button', { name: 'Consumer' })
        .getAttribute('aria-pressed'),
    ).toBe('true');
    expect(
      screen
        .getByRole('button', { name: 'Provider' })
        .getAttribute('aria-pressed'),
    ).toBe('false');
    expect(
      screen.getByRole('button', { name: 'Org' }).getAttribute('aria-pressed'),
    ).toBe('false');

    // Consumer card + CTAs (C1/C2 discovery/join).
    expect(
      screen
        .getByRole('link', { name: 'Find a Provider' })
        .getAttribute('href'),
    ).toBe('/');
    expect(
      screen.getByRole('link', { name: 'Sign Up' }).getAttribute('href'),
    ).toBe('/auth/register');
    // Per-audience CTAs of the other segments stay hidden.
    expect(
      screen.queryByRole('link', { name: 'Become a Provider' }),
    ).toBeNull();
    expect(screen.queryByRole('link', { name: 'Start Free Trial' })).toBeNull();

    // Signed-out header variant.
    expect(
      screen.getByRole('link', { name: 'Sign in' }).getAttribute('href'),
    ).toBe('/auth/login');
    expect(
      screen.getByRole('link', { name: 'Get Started' }).getAttribute('href'),
    ).toBe('#get-started');

    // The session endpoint was read with the pinned shape.
    expect(mockFetch).toHaveBeenCalledWith('/api/auth/session', {
      method: 'GET',
    });
  });

  it('(b) Provider segment swaps card + CTAs and keeps exactly one pressed', async () => {
    await renderWithPicker();

    fireEvent.click(screen.getByRole('button', { name: 'Provider' }));

    expect(pressedButtons()).toEqual(['Provider']);
    // Both provider branches (organization / independent) carry the P0 CTA.
    const becomeProvider = screen.getAllByRole('link', {
      name: 'Become a Provider',
    });
    expect(becomeProvider).toHaveLength(2);
    for (const link of becomeProvider) {
      expect(link.getAttribute('href')).toBe('/provider/join');
    }
    expect(
      screen
        .getByRole('link', { name: 'Accept invitation' })
        .getAttribute('href'),
    ).toBe('/auth/provider-invite-accept');
    // The Consumer CTAs leave the card with the segment.
    expect(screen.queryByRole('link', { name: 'Sign Up' })).toBeNull();
  });

  it('(c) Org segment swaps card + CTAs with the Book a Demo placeholder', async () => {
    await renderWithPicker();

    fireEvent.click(screen.getByRole('button', { name: 'Org' }));

    expect(pressedButtons()).toEqual(['Org']);
    expect(
      screen
        .getByRole('link', { name: 'Start Free Trial' })
        .getAttribute('href'),
    ).toBe('/onboarding/organization');
    const demo = screen.getByRole('link', { name: 'Book a Demo' });
    expect(demo.getAttribute('href')).toBe('#');
    expect(demo.getAttribute('data-placeholder')).toBe('t1-sales-demo');
  });

  it('(d) signed in as org admin: header renders the console link', async () => {
    sessionBody = {
      authenticated: true,
      subject: 'admin-1',
      roles: ['b2.org_admin'],
    };
    await renderWithPicker();

    await waitFor(() =>
      expect(screen.getByRole('link', { name: 'Open workspace' })).toBeTruthy(),
    );
    expect(
      screen.getByRole('link', { name: 'Open workspace' }).getAttribute('href'),
    ).toBe('/dashboard');
    expect(screen.queryByRole('link', { name: 'Sign in' })).toBeNull();
  });
});
