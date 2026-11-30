// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC15 — consent spec. Continue to Settings renders with the
 * pinned data-testid/class/type/label; the disabled grant/revoke
 * controls are untouched (disabled, no handlers); the affordance is
 * push-only; zero network.
 */
import { fireEvent, render, screen } from '@testing-library/react';

import { wzBtnPrimary } from '@/app/onboarding/wizard-ui';

const mockRouter = { push: jest.fn() };
let mockSearch = 'slug=demo-org';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

import ConsentPage from './page';

beforeEach(() => {
  mockRouter.push.mockClear();
  mockSearch = 'slug=demo-org';
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe('tenant-onboard consent (TKT-371 AC15)', () => {
  it('Continue to Settings renders pinned (wzBtnPrimary, type=button) — push-only, zero network', () => {
    const fetchMock = jest.fn();
    global.fetch = fetchMock as unknown as typeof fetch;
    render(<ConsentPage />);
    const continueStep = screen.getByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Settings');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    fireEvent.click(continueStep);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/settings?slug=demo-org',
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('disabled grant/revoke controls are untouched — disabled, unwired', () => {
    render(<ConsentPage />);
    const grant = screen.getByRole('button', {
      name: /Grant consent/,
    }) as HTMLButtonElement;
    const revoke = screen.getByRole('button', {
      name: /Revoke consent/,
    }) as HTMLButtonElement;
    expect(grant.disabled).toBe(true);
    expect(revoke.disabled).toBe(true);
    expect(grant.getAttribute('aria-disabled')).toBeTruthy();
    expect(revoke.getAttribute('aria-disabled')).toBeTruthy();
  });
});
