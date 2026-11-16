// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-371 AC10 — identity spec. Inert stub: the pinned banner renders
 * verbatim (string equality); no verdict, no document upload, no KYC
 * status read (zero inputs rendered); Continue to Branding is
 * push-only, zero network.
 */
import { fireEvent, render, screen } from '@testing-library/react';

const mockRouter = { push: jest.fn() };
let mockSearch = 'slug=demo-org';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

import IdentityPage from './page';
import { wzBtnPrimary } from '@/app/onboarding/wizard-ui';

beforeEach(() => {
  mockRouter.push.mockClear();
  mockSearch = 'slug=demo-org';
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe('tenant-onboard identity (TKT-371 AC10)', () => {
  it('renders the pinned banner verbatim (string equality)', () => {
    render(<IdentityPage />);
    expect(
      screen.getByText(
        'Identity verification is pinned (ADR-041g, reviewed 2026-11-16 — acceptance pending the user). No Identity code is wired yet. Nothing on this page is collected, transmitted or saved.',
      ),
    ).toBeTruthy();
  });

  it('renders no verdict, no document upload, no KYC status read — zero inputs', () => {
    const { container } = render(<IdentityPage />);
    expect(container.querySelector('input')).toBeNull();
    expect(container.querySelector('select')).toBeNull();
    expect(container.querySelector('textarea')).toBeNull();
    expect(container.querySelector('form')).toBeNull();
    // No verdict-shaped copy anywhere.
    expect(container.textContent).not.toMatch(
      /verified|approved|rejected|clearance/i,
    );
  });

  it('Continue to Branding renders pinned (wzBtnPrimary, type=button) — push-only, zero network', () => {
    const fetchMock = jest.fn();
    global.fetch = fetchMock as unknown as typeof fetch;
    render(<IdentityPage />);
    const continueStep = screen.getByTestId('continue-step');
    expect(continueStep.textContent).toBe('Continue to Branding');
    expect((continueStep as HTMLButtonElement).type).toBe('button');
    expect(continueStep.className).toContain(wzBtnPrimary);
    fireEvent.click(continueStep);
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/tenant-onboard/branding?slug=demo-org',
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
