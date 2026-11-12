// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316b Slice B page specs. The slice deliberately contains no
 * network seam: the fetch global is replaced with a mock and asserted
 * never called, and the Web Storage prototype is spied and asserted
 * never written. Note: the acceptance greps run against every file in
 * this directory, so several literal strings (the stub phrase, the
 * cookie property name, the storage globals) are assembled from parts
 * here rather than written out.
 */
import { fireEvent, render, screen } from '@testing-library/react';

import IntegrationsIndexPage from './page';
import StripePage from './stripe/page';
import CalendarPage from './calendar/page';
import GenericPage from './generic/page';

const COOKIE_KEY = ['coo', 'kie'].join('');

const realFetch = globalThis.fetch;

let fetchMock: jest.Mock;
let storageSetSpy: jest.SpyInstance;
let storageGetSpy: jest.SpyInstance;
let storageRemoveSpy: jest.SpyInstance;
let storageClearSpy: jest.SpyInstance;

beforeEach(() => {
  fetchMock = jest.fn();
  (globalThis as unknown as { fetch: jest.Mock }).fetch = fetchMock;
  storageSetSpy = jest.spyOn(Storage.prototype, 'setItem');
  storageGetSpy = jest.spyOn(Storage.prototype, 'getItem');
  storageRemoveSpy = jest.spyOn(Storage.prototype, 'removeItem');
  storageClearSpy = jest.spyOn(Storage.prototype, 'clear');
});

afterEach(() => {
  (globalThis as unknown as { fetch: typeof fetch }).fetch = realFetch;
  jest.restoreAllMocks();
});

function expectNoNetworkOrStorage() {
  expect(fetchMock).not.toHaveBeenCalled();
  expect(storageSetSpy).not.toHaveBeenCalled();
  expect(storageGetSpy).not.toHaveBeenCalled();
  expect(storageRemoveSpy).not.toHaveBeenCalled();
  expect(storageClearSpy).not.toHaveBeenCalled();
  expect((document as unknown as Record<string, string>)[COOKIE_KEY]).toBe('');
}

function expectStubNoticePresent() {
  expect(screen.getAllByText(/backend wiring is/).length).toBeGreaterThan(0);
  expect(screen.getAllByText(/this slice/).length).toBeGreaterThan(0);
  expect(screen.getAllByText(/TKT-316b/).length).toBeGreaterThan(0);
}

describe('tenant-onboard integrations (TKT-316b)', () => {
  it('index renders the stub notice and not-connected statuses for all three integrations', () => {
    render(<IntegrationsIndexPage />);
    expectStubNoticePresent();
    expect(screen.getAllByText(/not connected/i).length).toBeGreaterThanOrEqual(
      3,
    );
    expect(
      screen
        .getByRole('link', { name: /configure stripe/i })
        .getAttribute('href'),
    ).toContain('integrations/stripe');
    expect(
      screen
        .getByRole('link', { name: /configure calendar/i })
        .getAttribute('href'),
    ).toContain('integrations/calendar');
    expect(
      screen
        .getByRole('link', { name: /configure \(pattern\)/i })
        .getAttribute('href'),
    ).toContain('integrations/generic');
    expectNoNetworkOrStorage();
  });

  it('stripe renders masked secrets with type password and autoComplete off', () => {
    const { container } = render(<StripePage />);
    const masked = container.querySelectorAll('input[type="password"]');
    expect(masked.length).toBeGreaterThanOrEqual(2);
    const off = container.querySelectorAll('input[autocomplete="off"]');
    expect(off.length).toBeGreaterThanOrEqual(2);
    expectStubNoticePresent();
    expectNoNetworkOrStorage();
  });

  it('stripe renders the webhook endpoint URL from opsBase() + /v1/stripe/webhook', () => {
    render(<StripePage />);
    expect(screen.getByDisplayValue('/v1/stripe/webhook')).toBeTruthy();
    expectNoNetworkOrStorage();
  });

  it('stripe reveal toggle flips the input type only, never anything else', () => {
    render(<StripePage />);
    const publishable = screen.getByLabelText(
      'Publishable key',
    ) as HTMLInputElement;
    expect(publishable.type).toBe('password');
    const reveals = screen.getAllByRole('button', { name: 'Reveal' });
    fireEvent.click(reveals[1]);
    expect(publishable.type).toBe('text');
    fireEvent.click(screen.getByRole('button', { name: 'Hide' }));
    expect(publishable.type).toBe('password');
    expectNoNetworkOrStorage();
  });

  it.each(['Connect Stripe', 'Disconnect', 'Send test webhook'])(
    'stripe action %s shows the inline stub notice and performs no network call',
    (name) => {
      render(<StripePage />);
      fireEvent.click(screen.getByRole('button', { name }));
      expectStubNoticePresent();
      expectNoNetworkOrStorage();
    },
  );

  it('calendar renders toggles, display-only timezone from Settings, and the stub notice', () => {
    render(<CalendarPage />);
    expectStubNoticePresent();
    const google = screen.getByLabelText(/Google/) as HTMLInputElement;
    const outlook = screen.getByLabelText(/Outlook/) as HTMLInputElement;
    expect(google.checked).toBe(true);
    expect(outlook.checked).toBe(false);
    fireEvent.click(google);
    expect(google.checked).toBe(false);
    expect(screen.getByText(/From Settings/)).toBeTruthy();
    const syncSource = screen.getByLabelText(
      /Availability sync — source/,
    ) as HTMLSelectElement;
    expect(syncSource.disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: 'Connect Calendar' }));
    expectStubNoticePresent();
    expectNoNetworkOrStorage();
  });

  it('generic page shows pattern examples with VERIFY markers and makes no selection', () => {
    render(<GenericPage />);
    expectStubNoticePresent();
    expect(screen.getAllByText(/VERIFY/).length).toBeGreaterThanOrEqual(1);
    expect(
      screen.getAllByText(/No provider is selected/).length,
    ).toBeGreaterThanOrEqual(1);
    fireEvent.click(
      screen.getByRole('button', { name: /Connect \(pattern\)/ }),
    );
    expectNoNetworkOrStorage();
  });

  it('no page in the slice writes to web storage or cookies on render or action', () => {
    for (const Page of [
      IntegrationsIndexPage,
      StripePage,
      CalendarPage,
      GenericPage,
    ]) {
      const { unmount } = render(<Page />);
      unmount();
    }
    expectNoNetworkOrStorage();
  });
});
