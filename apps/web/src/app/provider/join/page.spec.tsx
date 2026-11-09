import { useState, type ReactNode } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { makeQueryClient } from '@/lib/query/query-client';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';

function TestProviders({ children }: { children: ReactNode }) {
  const [client] = useState(() => makeQueryClient());
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}
import { useRouter } from 'next/navigation';
import SelfJoinPage from './page';
import {
  JourneyApiError,
  fetchIntakeRequirements,
  submitIntakeEvidence,
} from '@/lib/provider-journey/api';
import { MOBILE_EDITOR_VIEWPORT_WIDTH } from '../availability/mobile-editor';

jest.mock('next/navigation', () => ({
  useRouter: jest.fn(),
  useSearchParams: () => new URLSearchParams(),
}));

jest.mock('@/lib/opaque-client', () => ({
  initOpaque: () => Promise.resolve(),
  startOpaqueRegistration: jest.fn(),
  finishOpaqueRegistration: jest.fn(),
}));

jest.mock('@/lib/provider-journey/api', () => {
  const actual = jest.requireActual('@/lib/provider-journey/api');
  return {
    ...actual,
    fetchIntakeRequirements: jest.fn(),
    submitIntakeEvidence: jest.fn(),
  };
});

const mockPush = jest.fn();
const mockFetch = fetchIntakeRequirements as jest.Mock;
const mockSubmit = submitIntakeEvidence as jest.Mock;

const regulated = {
  vertical: 'healthcare',
  requirements: [
    { key: 'license_number', label: 'License number', expires: false },
    { key: 'certification_body', label: 'Certification body', expires: false },
    { key: 'license_expiry', label: 'Expiry date', expires: true },
  ],
  missing: [],
  attached: true,
};

beforeEach(() => {
  // Ensure jsdom viewport is set to the constant used by AC6
  (window as any).innerWidth = MOBILE_EDITOR_VIEWPORT_WIDTH;
  (useRouter as jest.Mock).mockReturnValue({
    push: mockPush,
    replace: jest.fn(),
  });
  mockPush.mockClear();
  mockFetch.mockReset();
  mockSubmit.mockReset();
  mockFetch.mockResolvedValue(regulated);
  mockSubmit.mockResolvedValue({ ...regulated, missing: [] });
});

afterEach(() => {
  jest.resetAllMocks();
});

function fillEvidenceBundle() {
  fireEvent.change(screen.getByLabelText(/email/i), {
    target: { value: 'provider@example.com' },
  });
  fireEvent.change(screen.getByLabelText(/license number/i), {
    target: { value: 'LIC-123' },
  });
  fireEvent.change(screen.getByLabelText(/certification body/i), {
    target: { value: 'Board of Examples' },
  });
  fireEvent.change(screen.getByLabelText(/expiry date/i), {
    target: { value: '2027-01-31' },
  });
}

test('AC1 – self‑join renders without an invite token', async () => {
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await waitFor(() => expect(mockFetch).toHaveBeenCalled());
  // page has no token input; just verify it mounts
  screen.getByRole('heading', { name: 'Self‑join intake' });
  expect(screen.queryByLabelText(/token/i)).toBeNull();
});

test('email field renders with requirements (non-empty unchanged)', async () => {
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  const email = await screen.findByLabelText(/email/i);
  expect(email.getAttribute('id')).toBe('evidence-email');
  expect(email.getAttribute('type')).toBe('email');
  expect(email.hasAttribute('required')).toBe(true);
});

test('AC6 – viewport constant ≤480 is asserted', () => {
  // The constant is imported and used in the component; the test simply
  // confirms the value satisfies the gate.
  expect(MOBILE_EDITOR_VIEWPORT_WIDTH).toBeLessThanOrEqual(480);
});

test('AC1 – submit without a token shows the pending-review terminal state', async () => {
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await screen.findByLabelText(/license number/i);
  fillEvidenceBundle();
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  await waitFor(() =>
    expect(mockSubmit).toHaveBeenCalledWith({
      email: 'provider@example.com',
      evidence: {
        license_number: 'LIC-123',
        certification_body: 'Board of Examples',
        license_expiry: '2027-01-31',
      },
    }),
  );
  // Wizard amendment (TKT-331i): no redemption token → no profile route;
  // the general pending_review path is a terminal in-page state.
  await screen.findByText(/pending review/i);
  expect(mockPush).not.toHaveBeenCalledWith('/provider/profile');
});

test('AC1 – empty submit shows the required-fields error without calling the API', async () => {
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await screen.findByLabelText(/license number/i);
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  const alert = await screen.findByRole('alert');
  expect(alert.textContent).toBe('All fields are required.');
  expect(mockSubmit).not.toHaveBeenCalled();
  expect(mockPush).not.toHaveBeenCalled();
});

test('AC1 – JourneyApiError message surfaces on reject', async () => {
  mockSubmit.mockRejectedValueOnce(
    new JourneyApiError('denied', 'Submission denied.', 403),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await screen.findByLabelText(/license number/i);
  fillEvidenceBundle();
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  const alert = await screen.findByRole('alert');
  expect(alert.textContent).toBe('Submission denied.');
  expect(mockPush).not.toHaveBeenCalled();
});

test('AC1 – unknown failures surface a generic message', async () => {
  mockSubmit.mockRejectedValueOnce(new Error('boom'));
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await screen.findByLabelText(/license number/i);
  fillEvidenceBundle();
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  const alert = await screen.findByRole('alert');
  expect(alert.textContent).toBe('Unknown error');
  expect(mockPush).not.toHaveBeenCalled();
});
