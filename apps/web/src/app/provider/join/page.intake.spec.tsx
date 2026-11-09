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
  fetchIntakeRequirements,
  submitIntakeEvidence,
  type IntakeResponse,
} from '@/lib/provider-journey/api';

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

function intakeResponse(
  overrides: Partial<IntakeResponse> = {},
): IntakeResponse {
  return {
    vertical: 'general',
    requirements: [],
    missing: [],
    attached: true,
    ...overrides,
  };
}

beforeEach(() => {
  (useRouter as jest.Mock).mockReturnValue({
    push: mockPush,
    replace: jest.fn(),
  });
  mockPush.mockClear();
  mockFetch.mockReset();
  mockSubmit.mockReset();
  mockSubmit.mockResolvedValue(intakeResponse());
});

afterEach(() => {
  jest.resetAllMocks();
});

test('renders no vertical input and submits only the evidence key', async () => {
  mockFetch.mockResolvedValue(
    intakeResponse({
      requirements: [
        {
          key: 'license_number',
          label: 'Professional license number',
          expires: false,
        },
      ],
    }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  const input = await screen.findByLabelText('Professional license number');
  expect(input.getAttribute('name')).toBe('license_number');
  expect(screen.queryByRole('textbox', { name: /vertical/i })).toBeNull();
  for (const el of document.querySelectorAll('input')) {
    expect(el.getAttribute('name')).not.toBe('vertical');
    expect(el.getAttribute('name')).not.toBe('industry');
  }
  fireEvent.change(screen.getByLabelText(/email/i), {
    target: { value: 'provider@example.com' },
  });
  fireEvent.change(input, { target: { value: 'LIC-123' } });
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  await waitFor(() => expect(mockSubmit).toHaveBeenCalled());
  const body = mockSubmit.mock.calls[0][0];
  expect(Object.keys(body)).toEqual(['email', 'evidence']);
  expect(body.email).toBe('provider@example.com');
  expect(body.evidence).toEqual({ license_number: 'LIC-123' });
});

test('renders requirement list inputs by key and label', async () => {
  mockFetch.mockResolvedValue(
    intakeResponse({
      requirements: [
        {
          key: 'license_number',
          label: 'Professional license number',
          expires: true,
        },
      ],
    }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  const input = await screen.findByLabelText('Professional license number');
  expect(input.getAttribute('name')).toBe('license_number');
  const fieldset = input.closest('fieldset');
  expect(fieldset).not.toBeNull();
  expect(fieldset?.querySelector('legend')).not.toBeNull();
});

test('renders date input for expiring requirement', async () => {
  mockFetch.mockResolvedValue(
    intakeResponse({
      requirements: [
        { key: 'license_expiry', label: 'License expiry', expires: true },
      ],
    }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  const input = await screen.findByLabelText('License expiry');
  expect(input.getAttribute('type')).toBe('date');
});

test('renders self-attestation copy when attached with empty requirements', async () => {
  mockFetch.mockResolvedValue(
    intakeResponse({ requirements: [], attached: true }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  const copy = await screen.findByText(/No documents are required/);
  expect(copy).not.toBeNull();
  const email = screen.getByLabelText(/email/i);
  expect(email.getAttribute('id')).toBe('evidence-email');
  expect(email.getAttribute('type')).toBe('email');
  expect(email.hasAttribute('required')).toBe(true);
  expect(document.querySelectorAll('input')).toHaveLength(1);
  fireEvent.change(email, { target: { value: 'provider@example.com' } });
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  await waitFor(() =>
    expect(mockSubmit).toHaveBeenCalledWith({
      email: 'provider@example.com',
      evidence: {},
    }),
  );
});

test('renders unattached copy when unattached with empty requirements', async () => {
  mockFetch.mockResolvedValue(
    intakeResponse({ requirements: [], attached: false }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  const copy = await screen.findByText(
    /requirements are asked once the provider joins a marketplace/,
  );
  expect(copy).not.toBeNull();
  expect(document.querySelectorAll('input')).toHaveLength(0);
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  await waitFor(() =>
    expect(mockSubmit).toHaveBeenCalledWith({ email: '', evidence: {} }),
  );
});

test('submits evidence keyed by requirement key', async () => {
  mockFetch.mockResolvedValue(
    intakeResponse({
      requirements: [
        {
          key: 'license_number',
          label: 'Professional license number',
          expires: false,
        },
        {
          key: 'certification_body',
          label: 'Certification body',
          expires: false,
        },
      ],
    }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  fireEvent.change(await screen.findByLabelText(/email/i), {
    target: { value: 'provider@example.com' },
  });
  fireEvent.change(
    await screen.findByLabelText('Professional license number'),
    {
      target: { value: 'LIC-123' },
    },
  );
  fireEvent.change(screen.getByLabelText('Certification body'), {
    target: { value: 'Board of Examples' },
  });
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  await waitFor(() =>
    expect(mockSubmit).toHaveBeenCalledWith({
      email: 'provider@example.com',
      evidence: {
        license_number: 'LIC-123',
        certification_body: 'Board of Examples',
      },
    }),
  );
});

test('renders missing key in alert region', async () => {
  mockFetch.mockResolvedValue(
    intakeResponse({
      requirements: [
        { key: 'license_expiry', label: 'License expiry', expires: true },
      ],
      missing: ['license_expiry'],
    }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  const alert = await screen.findByRole('alert');
  expect(alert.textContent).toContain('license_expiry');
});

test('auto-release response token advances to the password stage in-page', async () => {
  mockFetch.mockResolvedValue(
    intakeResponse({ requirements: [], attached: true }),
  );
  mockSubmit.mockResolvedValue(
    intakeResponse({
      requirements: [],
      attached: true,
      redemption_token: 'tok auto/1',
    }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  fireEvent.change(await screen.findByLabelText(/email/i), {
    target: { value: 'provider@example.com' },
  });
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  // Wizard amendment (TKT-331i): the token advances the wizard in-page;
  // the link page is no longer the redemption surface for this flow.
  await screen.findByRole('heading', { name: 'Set your password' });
  expect(screen.getByLabelText(/password/i)).toBeTruthy();
  expect(mockPush).not.toHaveBeenCalledWith(
    expect.stringContaining('/auth/provider-invite-accept'),
  );
});

test('general response without a token shows the pending-review state', async () => {
  mockFetch.mockResolvedValue(
    intakeResponse({ requirements: [], attached: true }),
  );
  mockSubmit.mockResolvedValue(
    intakeResponse({ requirements: [], attached: true }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  fireEvent.change(await screen.findByLabelText(/email/i), {
    target: { value: 'provider@example.com' },
  });
  fireEvent.click(screen.getByRole('button', { name: /submit/i }));
  await screen.findByText(/pending review/i);
  expect(mockPush).not.toHaveBeenCalledWith('/provider/profile');
});
