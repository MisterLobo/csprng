// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316z — contract step spec. The page renders only after the team
 * step records completion: pre-team mounts render the refusal and the
 * recovery affordance, never the affirmation (AC16). The affirmation
 * render performs zero network calls, dispatches nothing, and the
 * settlement carrier is never invented (AC17/AC18 deferred to the
 * carrier ruling).
 */
import { fireEvent, render, screen } from '@testing-library/react';

let mockSearch = 'slug=acme';
const mockRouter = { push: jest.fn() };

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

let mockDraft = null;
jest.mock('@/lib/tenant-journey/wizard-state', () => ({
  loadWizardDraft: () => mockDraft,
  saveWizardDraft: jest.fn(),
  clearWizardDraft: jest.fn(),
  stableIdempotencyKey: () => 'idem-test',
}));

beforeEach(() => {
  mockRouter.push.mockClear();
  mockSearch = 'slug=acme';
  mockDraft = null;
});

import ContractStep from './page';

describe('contract step (TKT-316z)', () => {
  it('no slug refuses softly with the Organization affordance', () => {
    mockSearch = '';
    const fetchMock = jest.fn();
    global.fetch = fetchMock;
    render(<ContractStep />);
    expect(screen.getByRole('status').textContent).toContain('No organization');
    expect(
      screen.getByRole('link', { name: /Back to Organization/ }),
    ).toBeTruthy();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('pre-team mount refuses with the recovery affordance, never the affirmation', () => {
    mockDraft = { slug: 'acme', teamStepConfirmed: false };
    const fetchMock = jest.fn();
    global.fetch = fetchMock;
    render(<ContractStep />);
    expect(screen.getByRole('alert').textContent).toContain('team step');
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.getByRole('link', { name: /Back to Team/ })).toBeTruthy();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('post-team mount renders the affirmation; zero network; nothing dispatched', () => {
    mockDraft = { slug: 'acme', teamStepConfirmed: true };
    const fetchMock = jest.fn();
    global.fetch = fetchMock;
    render(<ContractStep />);
    expect(screen.getByRole('checkbox')).toBeTruthy();
    expect(
      screen.getAllByText(/platform-services agreement/i).length,
    ).toBeGreaterThan(0);
    // The page performs zero fetches of any class.
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('the affirmation checkbox toggles local state only', () => {
    mockDraft = { slug: 'acme', teamStepConfirmed: true };
    const fetchMock = jest.fn();
    global.fetch = fetchMock;
    render(<ContractStep />);
    const box = screen.getByRole('checkbox');
    expect(box.checked).toBe(false);
    fireEvent.click(box);
    expect(box.checked).toBe(true);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('continue routes to complete with the slug — no artifact, no carrier', () => {
    mockDraft = { slug: 'acme', teamStepConfirmed: true };
    const fetchMock = jest.fn();
    global.fetch = fetchMock;
    render(<ContractStep />);
    fireEvent.click(
      screen.getByRole('button', { name: /Continue to Complete/ }),
    );
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/onboarding/complete?slug=acme',
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('never renders a doc-signing vendor surface anywhere', () => {
    mockDraft = { slug: 'acme', teamStepConfirmed: true };
    const { container } = render(<ContractStep />);
    const text = container.textContent ?? '';
    for (const word of [
      'docusign',
      'hellosign',
      'envelope',
      'splice',
      'sign_envelope',
    ]) {
      expect(text.toLowerCase()).not.toContain(word);
    }
  });
});
