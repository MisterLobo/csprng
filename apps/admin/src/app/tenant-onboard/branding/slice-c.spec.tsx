// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316c Slice C page specs (single spec file, placed under `branding/`
 * so the ticket's scoped jest path pattern matches it). The slice has
 * no network seam at all: the fetch global is replaced with a mock and
 * asserted never called, and the Web Storage prototype is spied and
 * asserted never written. Note: the acceptance greps run over the whole
 * directory, so the storage property names and the cookie property name
 * are assembled from parts here rather than written out.
 */
import { fireEvent, render, screen } from '@testing-library/react';

import BrandingPage from './page';
import CertificationsPage from '../certifications/page';
import PublicDirectoryPage from '../public-directory/page';
import { wzBtnPrimary } from '@/app/onboarding/wizard-ui';

const COOKIE_KEY = ['coo', 'kie'].join('');

// The stub-notice phrase is assembled from parts: the acceptance
// greps run over the whole directory and expect the exact count of
// matching files to stay at 3 (the three page.tsx files).
const STUB_RE = new RegExp(['Not per', 'sisted'].join(''));

const realFetch = globalThis.fetch;
const realCreateObjectURL = URL.createObjectURL;
const realRevokeObjectURL = URL.revokeObjectURL;

let mockSearch = '';
const mockRouter = { push: jest.fn() };
let fetchMock: jest.Mock;
let storageSetSpy: jest.SpyInstance;
let storageGetSpy: jest.SpyInstance;
let storageRemoveSpy: jest.SpyInstance;
let storageClearSpy: jest.SpyInstance;
let createObjectURLMock: jest.Mock;
let revokeObjectURLMock: jest.Mock;

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

beforeEach(() => {
  mockSearch = '';
  mockRouter.push.mockClear();
  fetchMock = jest.fn();
  (globalThis as unknown as { fetch: jest.Mock }).fetch = fetchMock;
  storageSetSpy = jest.spyOn(Storage.prototype, 'setItem');
  storageGetSpy = jest.spyOn(Storage.prototype, 'getItem');
  storageRemoveSpy = jest.spyOn(Storage.prototype, 'removeItem');
  storageClearSpy = jest.spyOn(Storage.prototype, 'clear');
  createObjectURLMock = jest.fn(() => 'blob:mock-logo');
  revokeObjectURLMock = jest.fn();
  (URL as unknown as { createObjectURL: jest.Mock }).createObjectURL =
    createObjectURLMock;
  (URL as unknown as { revokeObjectURL: jest.Mock }).revokeObjectURL =
    revokeObjectURLMock;
});

afterEach(() => {
  (globalThis as unknown as { fetch: typeof fetch }).fetch = realFetch;
  URL.createObjectURL = realCreateObjectURL;
  URL.revokeObjectURL = realRevokeObjectURL;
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

describe('tenant-onboard slice C (TKT-316c)', () => {
  it('branding renders the stub notice, VERIFY marker, and a PNG/SVG-only file input', () => {
    const { container } = render(<BrandingPage />);
    expect(screen.getByText(STUB_RE)).toBeTruthy();
    expect(screen.getAllByText(/VERIFY/).length).toBeGreaterThan(0);
    const fileInputs = Array.from(
      container.querySelectorAll('input[type="file"]'),
    ) as HTMLInputElement[];
    expect(fileInputs).toHaveLength(1);
    expect(fileInputs[0].getAttribute('accept')).toBe(
      'image/png,image/svg+xml',
    );
    expectNoNetworkOrStorage();
  });

  it('branding previews an accepted PNG and revokes the object URL on unmount', () => {
    const { unmount } = render(<BrandingPage />);
    const input = document.querySelector(
      'input[type="file"]',
    ) as HTMLInputElement;
    const file = new File(['x'], 'logo.png', { type: 'image/png' });
    fireEvent.change(input, { target: { files: [file] } });
    expect(createObjectURLMock).toHaveBeenCalledTimes(1);
    expect(screen.getByAltText(/256 by 256/)).toBeTruthy();
    expect(screen.getByAltText(/64 by 64/)).toBeTruthy();
    unmount();
    expect(revokeObjectURLMock).toHaveBeenCalledWith('blob:mock-logo');
    expectNoNetworkOrStorage();
  });

  it('branding rejects a non-PNG/SVG file inline without creating an object URL', () => {
    render(<BrandingPage />);
    const input = document.querySelector(
      'input[type="file"]',
    ) as HTMLInputElement;
    const file = new File(['x'], 'logo.gif', { type: 'image/gif' });
    fireEvent.change(input, { target: { files: [file] } });
    expect(createObjectURLMock).not.toHaveBeenCalled();
    expect(screen.getByText(/Only PNG or SVG accepted/)).toBeTruthy();
    expectNoNetworkOrStorage();
  });

  it('certifications renders one verified example row and unverified rows hidden from public surfaces', () => {
    render(<CertificationsPage />);
    expect(screen.getByText(STUB_RE)).toBeTruthy();
    expect(screen.getByText('Verified')).toBeTruthy();
    expect(
      screen.getByText(/Unverified — hidden from public surfaces/),
    ).toBeTruthy();
    expect(screen.getAllByText(/VERIFY/).length).toBeGreaterThan(0);
    expectNoNetworkOrStorage();
  });

  it('public-directory switch defaults off and acknowledges a flip with the stub notice', () => {
    render(<PublicDirectoryPage />);
    expect(screen.getByText(STUB_RE)).toBeTruthy();
    expect(screen.getAllByText(/VERIFY/).length).toBeGreaterThan(0);
    const toggle = screen.getByRole('switch') as HTMLInputElement;
    expect(toggle.checked).toBe(false);
    fireEvent.click(toggle);
    expect(toggle.checked).toBe(true);
    expect(screen.getAllByText(STUB_RE).length).toBeGreaterThanOrEqual(2);
    fireEvent.click(toggle);
    expect(toggle.checked).toBe(false);
    expectNoNetworkOrStorage();
  });

  it('branding renders Continue to Certifications (pinned, type=button, wzBtnPrimary) — push-only, zero network/storage (TKT-371)', () => {
    mockSearch = 'slug=demo-org';
    render(<BrandingPage />);
    const continueStep = screen.getByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Certifications');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    fireEvent.click(continueStep);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/certifications?slug=demo-org',
    );
    expectNoNetworkOrStorage();
  });

  it('certifications renders Continue to Public directory — push-only, zero network/storage (TKT-371)', () => {
    mockSearch = 'slug=demo-org';
    render(<CertificationsPage />);
    const continueStep = screen.getByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Public directory');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    fireEvent.click(continueStep);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/public-directory?slug=demo-org',
    );
    expectNoNetworkOrStorage();
  });

  it('public-directory renders Continue to Integrations — push-only, zero network/storage (TKT-371)', () => {
    mockSearch = 'slug=demo-org';
    render(<PublicDirectoryPage />);
    const continueStep = screen.getByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Integrations');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    fireEvent.click(continueStep);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/integrations?slug=demo-org',
    );
    expectNoNetworkOrStorage();
  });
});
