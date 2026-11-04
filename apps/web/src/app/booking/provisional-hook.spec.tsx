/**
 * TKT-051e — ProvisionalGuestHook on the booking surface (AC3/AC4).
 *
 * Specs the REAL hook from booking/page.tsx: renders only when
 * decided=true (AC3), and the Join CTA links to the TKT-045 enrollment URL
 * preserving the current search context in the return param (AC4).
 *
 * next/navigation is mocked at the module boundary (it exists only inside
 * the App Router); pathname/searchParams are controlled per test by
 * re-defining the mock via a module-level state object.
 */
import React from 'react';
import { render, screen } from '@testing-library/react';

const navState = {
  pathname: '/booking',
  search: 'provider_id=prov-1&provisional=1',
};

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn(), back: jest.fn() }),
  usePathname: () => navState.pathname,
  useSearchParams: () => new URLSearchParams(navState.search),
}));

import { ProvisionalGuestHook } from './page';

describe('TKT-051e — ProvisionalGuestHook render gate (AC3)', () => {
  it('renders nothing when decided=false', () => {
    const { container } = render(<ProvisionalGuestHook decided={false} />);
    expect(container.textContent).toBe('');
  });

  it('renders the guest-access section when decided=true', () => {
    render(<ProvisionalGuestHook decided={true} />);
    expect(screen.getByLabelText('Provisional guest')).toBeTruthy();
    expect(screen.getByText('Guest access')).toBeTruthy();
    expect(screen.getByLabelText('Join')).toBeTruthy();
  });
});

describe('TKT-051e — Join CTA preserves search context (AC4)', () => {
  it('href is the TKT-045 enrollment URL with the current path+search as return', () => {
    render(<ProvisionalGuestHook decided={true} />);

    const join = screen.getByLabelText('Join') as HTMLAnchorElement;
    const expectedReturn = encodeURIComponent(
      '/booking?provider_id=prov-1&provisional=1',
    );
    expect(join.getAttribute('href')).toBe(
      `/auth/register?context=provisional&return=${expectedReturn}`,
    );
  });

  it('return param round-trips the full query string (search context preserved)', () => {
    render(<ProvisionalGuestHook decided={true} />);

    const href = (
      screen.getByLabelText('Join') as HTMLAnchorElement
    ).getAttribute('href')!;
    const params = new URLSearchParams(href.split('?')[1]!);
    expect(params.get('context')).toBe('provisional');
    expect(params.get('return')).toBe(
      '/booking?provider_id=prov-1&provisional=1',
    );
  });

  it('omits the "?" when there is no search string', () => {
    navState.search = '';
    try {
      render(<ProvisionalGuestHook decided={true} />);
      const href = (
        screen.getByLabelText('Join') as HTMLAnchorElement
      ).getAttribute('href')!;
      const params = new URLSearchParams(href.split('?')[1]!);
      expect(params.get('return')).toBe('/booking');
    } finally {
      navState.search = 'provider_id=prov-1&provisional=1';
    }
  });
});
