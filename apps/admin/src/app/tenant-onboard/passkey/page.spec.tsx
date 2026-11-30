// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316ab AC8 / AC11 — FA PassKey stub spec. The enable / device controls
 * are inert, the enrolled-device list is mock data, and there are zero inputs,
 * zero credentials calls and zero network / patch / write calls on render and
 * on interaction. By addition the Back / Continue walk controls navigate like
 * the sibling FA steps, preserving `slug`. Consumes the design mockup by
 * reference only.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { tenantJourneyApi } from '@/lib/tenant-journey/api';

const mockRouter = { push: jest.fn() };

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams('slug=demo-org'),
  useRouter: () => mockRouter,
}));

import PassKeyPage from './page';

// jest-dom is not a dependency of this app; a local matcher keeps the
// pinned `toBeDisabled` assertion real without adding one.
expect.extend({
  toBeDisabled(element: Element) {
    const pass =
      element instanceof HTMLButtonElement
        ? element.disabled
        : element.hasAttribute('disabled');
    return {
      pass,
      message: () => `expected element ${pass ? 'not ' : ''}to be disabled`,
    };
  },
});

const noCredentials = { create: jest.fn(), get: jest.fn() };
Object.defineProperty(navigator, 'credentials', {
  configurable: true,
  value: noCredentials,
});

const realFetch = global.fetch;

beforeEach(() => {
  if (typeof global.fetch !== 'function') {
    global.fetch = jest.fn() as unknown as typeof fetch;
  }
  noCredentials.create.mockClear();
  noCredentials.get.mockClear();
  mockRouter.push.mockClear();
});

afterEach(() => {
  global.fetch = realFetch;
  jest.restoreAllMocks();
});

describe('tenant-onboard PassKey stub (TKT-316ab AC8)', () => {
  it('renders an inert, disabled enable control', () => {
    render(<PassKeyPage />);
    expect(screen.getByTestId('passkey-enable')).toBeDisabled();
  });

  it('renders a mock enrolled-device list with disabled device actions', () => {
    render(<PassKeyPage />);
    expect(screen.getByTestId('passkey-devices').textContent).toContain(
      'Example laptop',
    );
    expect(screen.getByTestId('passkey-add-device')).toBeDisabled();
    expect(screen.getByTestId('passkey-remove-device')).toBeDisabled();
  });

  it('renders zero value-bearing elements and states the absent values', () => {
    const { container } = render(<PassKeyPage />);
    expect(container.querySelectorAll('input')).toHaveLength(0);
    expect(container.querySelectorAll('code, pre')).toHaveLength(0);
    expect(container.textContent).toContain(
      'No attestation, UV or PRF-salt value is shown',
    );
  });

  it('navigates the FA walk with slug preserved and makes zero fetch, credentials, patch or write calls', () => {
    const fetchSpy = jest.spyOn(global, 'fetch');
    const patchSpy = jest.spyOn(tenantJourneyApi, 'patchTenant');
    const storageSpy = jest.spyOn(Storage.prototype, 'setItem');
    render(<PassKeyPage />);
    fireEvent.click(screen.getByTestId('passkey-enable'));
    fireEvent.click(screen.getByTestId('passkey-add-device'));
    fireEvent.click(screen.getByTestId('passkey-remove-device'));
    const [backControl, continueControl] = [
      screen.getByTestId('passkey-back'),
      screen.getByTestId('passkey-continue'),
    ];
    expect(backControl).not.toBeDisabled();
    expect(continueControl).not.toBeDisabled();
    fireEvent.click(backControl);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/settings?slug=demo-org',
    );
    fireEvent.click(continueControl);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/complete?slug=demo-org',
    );
    expect(fetchSpy).toHaveBeenCalledTimes(0);
    expect(navigator.credentials.create).toHaveBeenCalledTimes(0);
    expect(navigator.credentials.get).toHaveBeenCalledTimes(0);
    expect(patchSpy).toHaveBeenCalledTimes(0);
    expect(storageSpy).toHaveBeenCalledTimes(0);
  });
});
